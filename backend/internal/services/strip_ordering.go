package services

import (
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/events/frontend"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"

	"github.com/jackc/pgx/v5"
)

func primeSyncBayMaxSequence(syncState *shared.SyncState) {
	if syncState == nil {
		return
	}
	if syncState.BayMaxSequence == nil {
		syncState.BayMaxSequence = make(map[string]int32)
	}
	if syncState.ExistingStrips == nil {
		return
	}
	for _, strip := range syncState.ExistingStrips {
		if strip == nil || strip.Sequence == nil {
			continue
		}
		if *strip.Sequence > syncState.BayMaxSequence[strip.Bay] {
			syncState.BayMaxSequence[strip.Bay] = *strip.Sequence
		}
	}
}

// calculateOrderBetween calculates the order value for a strip being inserted between two existing strips.
// prevOrder is the order of the strip before the insertion point (use 0 if inserting at the beginning).
// nextOrder is the order of the strip after the insertion point (use nil if inserting at the end).
// Returns the new order value and a boolean indicating if recalculation of all orders is needed.
func (s *StripService) calculateOrderBetween(prevOrder int32, nextOrder *int32) (int32, bool) {
	// If inserting at the end
	if nextOrder == nil {
		return prevOrder + InitialOrderSpacing, false
	}

	// Calculate the midpoint between the two strips
	gap := *nextOrder - prevOrder

	// Check if we need to recalculate due to insufficient gap
	if gap <= MinOrderGap {
		return 0, true
	}

	newOrder := prevOrder + (gap / 2)
	return newOrder, false
}

// needsRecalculation checks if the gap between two order values is too small
// and requires recalculation of all strip orders.
func (s *StripService) needsRecalculation(prevOrder, nextOrder int32) bool {
	gap := nextOrder - prevOrder
	return gap <= MinOrderGap
}

// updateStripSequence updates the sequence of a single strip in the database.
func (s *StripService) updateStripSequence(ctx context.Context, session int32, callsign string, sequence int32, bay string, sendNotification bool) error {
	_, err := s.orderingStore.UpdateBayAndSequence(ctx, session, callsign, bay, sequence)
	if err != nil {
		return fmt.Errorf("failed to update strip sequence: %w", err)
	}
	shared.AddDBOperations(ctx, 1)

	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		if strip := syncState.ExistingStrips[callsign]; strip != nil {
			strip.Bay = bay
			strip.Sequence = &sequence
			strip.Version++
		}
	}
	if state := shared.GetWebsocketMessageState(ctx); state != nil {
		if strip := state.ExistingStrips[normalizedCallsignKey(callsign)]; strip != nil {
			strip.Bay = bay
			strip.Sequence = &sequence
			strip.Version++
		}
	}

	if sendNotification {
		slog.DebugContext(ctx, "Strip moved to bay", slog.String("callsign", callsign), slog.String("bay", bay), slog.Int("sequence", int(sequence)))
		// Send update notification
		s.sendStripUpdate(session, callsign, sequence, bay)
	}
	return nil
}

func (s *StripService) getStripForMoveToBay(ctx context.Context, session int32, callsign string) (strip *internalModels.Strip, available bool, err error) {
	available = true
	defer func() {
		if recover() != nil {
			strip = nil
			err = nil
			available = false
		}
	}()

	return s.getCachedStrip(ctx, session, callsign)
}

func (s *StripService) nextSequenceAtEndOfBay(ctx context.Context, session int32, bay string) (int32, error) {
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		primeSyncBayMaxSequence(syncState)
		if s.tacticalRepo != nil && !syncState.TacticalStripsLoaded {
			tacticalStrips, err := s.tacticalRepo.ListBySession(ctx, session)
			if err != nil {
				return 0, fmt.Errorf("failed to list tactical strips for sync ordering: %w", err)
			}
			shared.AddDBOperations(ctx, 1)
			for _, tacticalStrip := range tacticalStrips {
				if tacticalStrip != nil && tacticalStrip.Sequence > syncState.BayMaxSequence[tacticalStrip.Bay] {
					syncState.BayMaxSequence[tacticalStrip.Bay] = tacticalStrip.Sequence
				}
			}
			syncState.TacticalStripsLoaded = true
		}

		maxInBay := syncState.BayMaxSequence[bay]
		order, _ := s.calculateOrderBetween(maxInBay, nil)
		syncState.BayMaxSequence[bay] = order
		return order, nil
	}

	var maxInBay int32
	var err error
	if s.tacticalRepo != nil {
		maxInBay, err = s.tacticalRepo.GetMaxSequenceInBayUnified(ctx, session, bay)
	} else {
		maxInBay, err = s.orderingStore.GetMaxSequenceInBay(ctx, session, bay)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to get max sequence in bay: %w", err)
	}

	order, _ := s.calculateOrderBetween(maxInBay, nil)
	return order, nil
}

// nextSequenceForBayEntry returns the sequence for a strip entering bay: above
// every strip already there when atTop, otherwise after them.
func (s *StripService) nextSequenceForBayEntry(ctx context.Context, session int32, bay string, atTop bool) (int32, error) {
	if !atTop {
		return s.nextSequenceAtEndOfBay(ctx, session, bay)
	}
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		found := false
		var minInBay int32
		for _, strip := range syncState.ExistingStrips {
			if strip == nil || strip.Sequence == nil || strip.Bay != bay {
				continue
			}
			if !found || *strip.Sequence < minInBay {
				minInBay, found = *strip.Sequence, true
			}
		}
		if !found {
			return InitialOrderSpacing, nil
		}
		return minInBay - InitialOrderSpacing, nil
	}
	reader, ok := s.orderingStore.(interface {
		GetMinSequenceInBay(context.Context, int32, string) (int32, error)
	})
	if !ok {
		return 0, fmt.Errorf("strip ordering store cannot place a strip at the top of a bay")
	}
	minInBay, err := reader.GetMinSequenceInBay(ctx, session, bay)
	if err != nil {
		return 0, fmt.Errorf("failed to get min sequence in bay: %w", err)
	}
	return minInBay - InitialOrderSpacing, nil
}

// persistBayEntry writes a strip entering its bay with a sequence computed under
// the store's ordering lock. It reports false when the store has no such
// operation, so the caller persists the precomputed sequence instead.
func (s *StripService) persistBayEntry(ctx context.Context, strip *internalModels.Strip, create, atTop bool) (bool, error) {
	if atTop {
		store, ok := s.lifecycleStore.(interface {
			PersistAtTopOfBay(context.Context, *internalModels.Strip, bool, int32) error
		})
		if !ok {
			return false, nil
		}
		return true, store.PersistAtTopOfBay(ctx, strip, create, InitialOrderSpacing)
	}
	store, ok := s.lifecycleStore.(interface {
		PersistAtEndOfBay(context.Context, *internalModels.Strip, bool, int32) error
	})
	if !ok {
		return false, nil
	}
	return true, store.PersistAtEndOfBay(ctx, strip, create, InitialOrderSpacing)
}

type rwyArrRunwayStatusSetter interface {
	SetRwyArrRunwayStatusOnEntry(ctx context.Context, session int32, callsign string) (int64, error)
}

func (s *StripService) updateRwyArrClearanceOnMove(
	ctx context.Context,
	session int32,
	callsign string,
	previousBay string,
	targetBay string,
	wasRunwayCleared bool,
) (bool, error) {
	if previousBay == targetBay || previousBay == "" {
		return false, nil
	}
	// Runway status is best-effort during a bay move: a failure must not reject
	// placement that the caller may already have persisted.
	if targetBay == shared.BAY_RWY_ARR {
		setter, ok := s.fieldStore.(rwyArrRunwayStatusSetter)
		if !ok {
			slog.ErrorContext(ctx, "RWY ARR runway status store is not configured", slog.String("callsign", callsign))
			return false, nil
		}
		affected, err := setter.SetRwyArrRunwayStatusOnEntry(ctx, session, callsign)
		if err != nil || affected != 1 {
			slog.ErrorContext(ctx, "Failed to initialize RWY ARR runway status",
				slog.String("callsign", callsign), slog.Int64("affected", affected), slog.Any("error", err))
			return false, nil
		}
		return true, nil
	}
	if previousBay == shared.BAY_RWY_ARR && wasRunwayCleared {
		affected, err := s.fieldStore.ResetRunwayClearance(ctx, session, callsign)
		if err != nil || affected != 1 {
			slog.ErrorContext(ctx, "Failed to reset RWY ARR runway status",
				slog.String("callsign", callsign), slog.Int64("affected", affected), slog.Any("error", err))
			return false, nil
		}
		return true, nil
	}
	return false, nil
}

func (s *StripService) MoveToBay(ctx context.Context, session int32, callsign string, bay string, sendNotification bool) error {
	strip, stripAvailable, err := s.getStripForMoveToBay(ctx, session, callsign)
	if err != nil {
		return err
	}
	initialPushbackTiming := snapshotPushbackTransitionTiming(strip)
	if bay == shared.BAY_PUSH && stripAvailable && strip != nil && strip.Bay != shared.BAY_PUSH && strip.CdmData != nil && !pushbackWasValidated(ctx, session, callsign) {
		latest, err := s.stripReader.GetByCallsign(ctx, session, callsign)
		if err != nil {
			return err
		}
		owner := ""
		if latest.Owner != nil {
			owner = *latest.Owner
		}
		if err := s.validatePushbackTiming(ctx, session, latest, owner); err != nil {
			return err
		}
		strip, err = s.stripReader.GetByCallsign(ctx, session, callsign)
		if err != nil {
			return err
		}
	}

	previousBay := ""
	if stripAvailable && strip != nil {
		previousBay = strip.Bay
	}

	if stripAvailable && strip != nil && strip.StartReq && shouldResetStartReqOnMove(previousBay, bay) {
		if err := s.setStartReqState(ctx, session, callsign, false, false, strip); err != nil {
			return err
		}
	}

	if appender, ok := s.orderingStore.(interface {
		AppendToBay(context.Context, int32, string, string, int32) (int32, error)
	}); ok && shared.GetSyncState(ctx) == nil {
		order, err := appender.AppendToBay(ctx, session, callsign, bay, InitialOrderSpacing)
		if err != nil {
			return err
		}
		if strip != nil {
			strip.Bay = bay
			strip.Sequence = &order
			strip.Version++
			s.cacheStrip(ctx, strip)
		}
		if sendNotification {
			s.sendStripUpdate(session, callsign, order, bay)
		}
	} else {
		order, err := s.nextSequenceAtEndOfBay(ctx, session, bay)
		if err != nil {
			return err
		}
		if err := s.updateStripSequence(ctx, session, callsign, order, bay, sendNotification); err != nil {
			return err
		}
	}

	wasRunwayCleared := strip != nil && strip.RunwayCleared
	updatedRwyArrStatus, err := s.updateRwyArrClearanceOnMove(ctx, session, callsign, previousBay, bay, wasRunwayCleared)
	if err != nil {
		return err
	}
	if updatedRwyArrStatus {
		shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}

	if bay == shared.BAY_PUSH && previousBay != shared.BAY_PUSH && strip != nil && ctx.Value(pushbackTransitionLoggedContextKey{}) != true {
		source := "bay_move"
		if provenance, ok := ctx.Value(pushbackTransitionContextKey{}).(pushbackTransitionContext); ok {
			source, initialPushbackTiming = provenance.source, provenance.initial
		}
		logPushbackTransition(ctx, session, callsign, source, previousBay, initialPushbackTiming, strip)
	}
	if bay == shared.BAY_PUSH && previousBay != shared.BAY_PUSH && strip != nil && strip.CdmData != nil && s.cdmService != nil {
		if err := s.cdmService.SyncAsatForGroundState(ctx, session, callsign, euroscope.GroundStatePush); err != nil {
			return err
		}
	}
	if bay == shared.BAY_PUSH && strip != nil && ctx.Value(pushbackTransitionLoggedContextKey{}) != true {
		if _, ok := s.departureObserver.(departureStandReleaser); ok {
			sessionRepo := s.getSessionRepository()
			if sessionRepo == nil {
				return errors.New("session repository required to release departure stand")
			}
			currentSession, err := sessionRepo.GetByID(ctx, session)
			if err != nil {
				return err
			}
			if currentSession == nil {
				return errors.New("session not found while releasing departure stand")
			}
			if err := s.releaseDepartureStandOnPush(ctx, session, strip, euroscope.GroundStatePush, currentSession.Airport); err != nil {
				return err
			}
		}
	}
	if err := s.acknowledgeDeicePlatformInBay(ctx, session, callsign, bay); err != nil {
		return err
	}
	return s.applyBayChangeEffects(ctx, session, callsign, previousBay, bay, sendNotification)
}

func (s *StripService) acknowledgeDeicePlatformInBay(ctx context.Context, session int32, callsign string, bay string) error {
	if bay != shared.BAY_TAXI_TWR {
		return nil
	}
	service, ok := s.cdmService.(interface {
		AcknowledgeDeicePlatform(context.Context, int32, string) error
	})
	if !ok {
		return nil
	}
	return service.AcknowledgeDeicePlatform(ctx, session, callsign)
}

func (s *StripService) applyBayChangeEffects(ctx context.Context, session int32, callsign string, previousBay string, bay string, sendNotification bool) error {
	ctx = withValidationReadState(ctx)
	pdcValidationRelevantBay := pdcRequestValidationAppliesInBay(previousBay) || pdcRequestValidationAppliesInBay(bay)
	if syncState := shared.GetSyncState(ctx); syncState != nil {
		syncState.SquawkValidation = true
		if pdcValidationRelevantBay {
			syncState.MarkPdcValidation(callsign)
		}
		if landingClearanceValidationRelevantBay(previousBay) || landingClearanceValidationRelevantBay(bay) {
			syncState.LandingValidation = true
		}
	} else {
		if err := s.reevaluateStripValidationPrecedence(ctx, session, callsign, sendNotification, true); err != nil {
			return err
		}

		if pdcValidationRelevantBay {
			if err := s.ReevaluatePdcRequestValidations(ctx, session, callsign, sendNotification, false); err != nil {
				return err
			}
		}

		if landingClearanceValidationRelevantBay(previousBay) || landingClearanceValidationRelevantBay(bay) {
			if err := s.ReevaluateLandingClearanceValidationsForSession(ctx, session, sendNotification, false); err != nil {
				return err
			}
		}
	}

	if previousBay != shared.BAY_TWY_ARR && bay == shared.BAY_TWY_ARR {
		s.scheduleLandingClearanceValidation(session)
	}

	if bay == shared.BAY_STAND {
		s.scheduleStandAutoHide(session, callsign)
	}

	return nil
}

// resolveRefSequence returns the current sequence of any strip type.
// Returns 0 (and nil error) when ref is nil, meaning "insert at top of bay".
func (s *StripService) resolveRefSequence(ctx context.Context, session int32, bay string, ref *frontend.StripRef) (int32, error) {
	if ref == nil {
		return 0, nil
	}
	switch ref.Kind {
	case "flight":
		if ref.Callsign == nil {
			return 0, fmt.Errorf("flight strip ref missing callsign")
		}
		return s.orderingStore.GetSequence(ctx, session, *ref.Callsign, bay)
	case "tactical":
		if ref.ID == nil {
			return 0, fmt.Errorf("tactical strip ref missing id")
		}
		if s.tacticalRepo == nil {
			return 0, fmt.Errorf("tactical strip repository not configured")
		}
		return s.tacticalRepo.GetSequenceByID(ctx, *ref.ID, session)
	default:
		return 0, fmt.Errorf("unknown strip ref kind: %s", ref.Kind)
	}
}

// MoveStripBetween moves a flight strip so it appears immediately after insertAfter.
// insertAfter = nil → move to top of bay (no predecessor).
// insertAfter = X   → move immediately after X (X is the predecessor).
func (s *StripService) MoveStripBetween(ctx context.Context, session int32, callsign string, insertAfter *frontend.StripRef, bay string) error {
	previousBay := ""
	strip, stripAvailable, err := s.getStripForMoveToBay(ctx, session, callsign)
	if err != nil {
		return err
	}
	if stripAvailable && strip != nil {
		previousBay = strip.Bay
	}

	if strip != nil && strip.BoardState != nil {
		return s.reorderBoardStrip(ctx, session, strip, insertAfter, bay)
	}

	var prev int32
	if insertAfter != nil {
		seq, err := s.resolveRefSequence(ctx, session, bay, insertAfter)
		if err != nil {
			return fmt.Errorf("failed to resolve ref sequence: %w", err)
		}
		prev = seq
	}

	// next = smallest sequence > prev across all strip types
	var next *int32
	if s.tacticalRepo != nil {
		nextSeq, err := s.tacticalRepo.GetNextSequenceUnified(ctx, session, bay, prev)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to get next sequence: %w", err)
		} else if err == nil {
			next = &nextSeq
		}
	} else {
		nextSeq, err := s.orderingStore.GetNextSequence(ctx, session, bay, prev)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("failed to get next sequence: %w", err)
		} else if err == nil {
			next = &nextSeq
		}
	}

	slog.DebugContext(ctx, "Moving strip", slog.String("callsign", callsign), slog.String("bay", bay), slog.Int("prev", int(prev)), slog.Any("next", next))

	newOrder, needsRecalc := s.calculateOrderBetween(prev, next)
	if needsRecalc {
		if err := s.updateStripSequence(ctx, session, callsign, newOrder, bay, false); err != nil {
			return err
		}
		if err := s.acknowledgeDeicePlatformInBay(ctx, session, callsign, bay); err != nil {
			return err
		}
		if err := s.recalculateAllStripSequences(ctx, session, bay); err != nil {
			return err
		}
		wasRunwayCleared := strip != nil && strip.RunwayCleared
		updatedRwyArrStatus, err := s.updateRwyArrClearanceOnMove(ctx, session, callsign, previousBay, bay, wasRunwayCleared)
		if err != nil {
			return err
		}
		if updatedRwyArrStatus {
			shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
		}
		if landingClearanceValidationRelevantBay(bay) {
			return s.ReevaluateLandingClearanceValidationsForSession(ctx, session, true, false)
		}
		return nil
	}
	if err := s.updateStripSequence(ctx, session, callsign, newOrder, bay, true); err != nil {
		return err
	}
	if err := s.acknowledgeDeicePlatformInBay(ctx, session, callsign, bay); err != nil {
		return err
	}
	wasRunwayCleared := strip != nil && strip.RunwayCleared
	updatedRwyArrStatus, err := s.updateRwyArrClearanceOnMove(ctx, session, callsign, previousBay, bay, wasRunwayCleared)
	if err != nil {
		return err
	}
	if updatedRwyArrStatus {
		shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}
	if landingClearanceValidationRelevantBay(bay) {
		return s.ReevaluateLandingClearanceValidationsForSession(ctx, session, true, false)
	}
	return nil
}

// MoveTacticalStripBetween moves a tactical strip so it appears immediately after insertAfter.
// insertAfter = nil → move to top of bay.
// insertAfter = X   → move immediately after X.
func (s *StripService) MoveTacticalStripBetween(ctx context.Context, session int32, id int64, insertAfter *frontend.StripRef, bay string) error {
	if s.tacticalRepo == nil {
		return fmt.Errorf("tactical strip repository not configured")
	}

	var prev int32
	if insertAfter != nil {
		seq, err := s.resolveRefSequence(ctx, session, bay, insertAfter)
		if err != nil {
			return fmt.Errorf("failed to resolve ref sequence: %w", err)
		}
		prev = seq
	}

	var next *int32
	nextSeq, err := s.tacticalRepo.GetNextSequenceUnified(ctx, session, bay, prev)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("failed to get next sequence: %w", err)
	} else if err == nil {
		next = &nextSeq
	}

	slog.DebugContext(ctx, "Moving tactical strip", slog.Int64("id", id), slog.String("bay", bay), slog.Int("prev", int(prev)), slog.Any("next", next))

	newOrder, needsRecalc := s.calculateOrderBetween(prev, next)
	if needsRecalc {
		_, err := s.tacticalRepo.UpdateBayAndSequence(ctx, id, session, bay, newOrder)
		if err != nil {
			return fmt.Errorf("failed to update tactical strip sequence: %w", err)
		}
		return s.recalculateAllStripSequences(ctx, session, bay)
	}

	_, err = s.tacticalRepo.UpdateBayAndSequence(ctx, id, session, bay, newOrder)
	if err != nil {
		return fmt.Errorf("failed to update tactical strip sequence: %w", err)
	}
	s.publisher.SendTacticalStripMoved(session, id, bay, newOrder)
	return nil
}

// recalculateAllStripSequences recalculates sequences for all strips (both flight and tactical)
// in a bay, spacing them InitialOrderSpacing apart based on their current order.
func (s *StripService) recalculateAllStripSequences(ctx context.Context, session int32, bay string) error {
	if s.tacticalRepo == nil {
		// Fallback: single-table recalculation
		return s.recalculateFlightStripsOnly(ctx, session, bay)
	}

	// Fetch sequences for both tables
	flightSeqs, err := s.orderingStore.ListSequences(ctx, session, bay)
	if err != nil {
		return fmt.Errorf("failed to list flight strip sequences: %w", err)
	}
	tacticalSeqs, err := s.tacticalRepo.ListBaySequences(ctx, session, bay)
	if err != nil {
		return fmt.Errorf("failed to list tactical strip sequences: %w", err)
	}

	// Build a unified sorted list
	type entry struct {
		isFlght   bool
		callsign  string
		tactialID int64
		sequence  int32
	}
	entries := make([]entry, 0, len(flightSeqs)+len(tacticalSeqs))
	for _, s := range flightSeqs {
		if s.Sequence != nil {
			entries = append(entries, entry{isFlght: true, callsign: s.Callsign, sequence: *s.Sequence})
		}
	}
	for _, t := range tacticalSeqs {
		entries = append(entries, entry{isFlght: false, tactialID: t.ID, sequence: t.Sequence})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].sequence < entries[j].sequence
	})

	// Assign new sequences
	newFlightCallsigns := make([]string, 0)
	newFlightSeqs := make([]int32, 0)

	for i, e := range entries {
		newSeq := int32((i + 1) * InitialOrderSpacing)
		if e.isFlght {
			newFlightCallsigns = append(newFlightCallsigns, e.callsign)
			newFlightSeqs = append(newFlightSeqs, newSeq)
		} else {
			_, err := s.tacticalRepo.UpdateSequence(ctx, e.tactialID, session, newSeq)
			if err != nil {
				return fmt.Errorf("failed to update tactical strip sequence during recalc: %w", err)
			}
			s.publisher.SendTacticalStripMoved(session, e.tactialID, bay, newSeq)
		}
	}

	if len(newFlightCallsigns) > 0 {
		if err := s.orderingStore.UpdateSequenceBulk(ctx, session, newFlightCallsigns, newFlightSeqs); err != nil {
			return fmt.Errorf("failed to bulk update flight strip sequences during recalc: %w", err)
		}
		s.sendBulkSequenceUpdate(session, newFlightCallsigns, newFlightSeqs, bay)
	}

	return nil
}

func (s *StripService) recalculateFlightStripsOnly(ctx context.Context, session int32, bay string) error {
	err := s.orderingStore.RecalculateSequences(ctx, session, bay, InitialOrderSpacing)
	if err != nil {
		return fmt.Errorf("failed to recalculate strip sequences: %w", err)
	}

	sequences, err := s.orderingStore.ListSequences(ctx, session, bay)
	if err != nil {
		return fmt.Errorf("failed to list strip sequences: %w", err)
	}

	callsigns := make([]string, 0, len(sequences))
	seqs := make([]int32, 0, len(sequences))
	for _, seq := range sequences {
		if seq.Sequence != nil {
			callsigns = append(callsigns, seq.Callsign)
			seqs = append(seqs, *seq.Sequence)
		}
	}

	s.sendBulkSequenceUpdate(session, callsigns, seqs, bay)
	return nil
}

func (s *StripService) sendStripUpdate(session int32, callsign string, sequence int32, bay string) {
	if s.publisher != nil {
		s.publisher.SendBayEvent(session, callsign, bay, sequence)
	}
}

func (s *StripService) sendBulkSequenceUpdate(session int32, callsigns []string, sequences []int32, bay string) {
	if len(callsigns) != len(sequences) {
		return
	}

	// Send a single atomic bulk event so all frontends apply all sequence changes
	// in one setState call, preventing transient ordering inconsistencies.
	entries := make([]frontend.BulkBayEntry, len(callsigns))
	for i, callsign := range callsigns {
		entries[i] = frontend.BulkBayEntry{Callsign: callsign, Sequence: sequences[i]}
	}
	s.publisher.SendBulkBayEvent(session, bay, entries)
}
