package services

import (
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/vatsim"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/helpers"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *StripService) maybeSyncEsCoordinationAcceptance(ctx context.Context, session int32, callsign string, coordination *internalModels.Coordination, assumingPosition string) {
	if coordination == nil || !coordination.FromEs || coordination.EsHandoverCid == nil || *coordination.EsHandoverCid == "" || s.esCommander == nil {
		return
	}

	if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.AssumeOnlyEvent{Callsign: callsign}, func() { s.esCommander.SendAssumeOnly(session, *coordination.EsHandoverCid, callsign) }); dispatchErr != nil {
		slog.WarnContext(ctx, "Command binding unavailable", slog.Any("error", dispatchErr))
		return
	}
}

func (s *StripService) maybeAcceptOwnedEsArrivalCoordination(ctx context.Context, session int32, callsign string, strip *internalModels.Strip, targetController *internalModels.Controller) bool {
	if strip == nil || targetController == nil || strip.Owner == nil || *strip.Owner != targetController.Position {
		return false
	}
	if s.esCommander == nil || targetController.Cid == nil || *targetController.Cid == "" {
		slog.DebugContext(ctx, "Target already owns strip, but ES assume-only is unavailable; falling back to backend coordination",
			slog.String("callsign", callsign),
			slog.String("target_position", targetController.Position),
		)
		return false
	}

	slog.DebugContext(ctx, "Target already owns strip, acknowledging ES arrival handover without creating backend coordination",
		slog.String("callsign", callsign),
		slog.String("target_position", targetController.Position),
	)
	if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.AssumeOnlyEvent{Callsign: callsign}, func() { s.esCommander.SendAssumeOnly(session, *targetController.Cid, callsign) }); dispatchErr != nil {
		return false
	}
	return true
}

func (s *StripService) clearOwnerForOwnedEsArrivalCoordination(ctx context.Context, session int32, callsign string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip.Owner == nil || *strip.Owner == "" {
		return nil
	}

	count, err := s.setOwnerAndReevaluateDuplicateSquawkValidation(ctx, session, callsign, nil, strip.Version)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("failed to clear strip owner before creating arrival coordination")
	}

	s.publisher.SendOwnersUpdate(session, callsign, "", strip.NextOwners, strip.PreviousOwners, nil)
	return nil
}

func (s *StripService) CreateCoordinationTransfer(ctx context.Context, session int32, callsign string, from string, to string) error {
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination store not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	// A route may identify the logical frequency while that frequency is
	// cross-coupled to another controller's primary position. Store and publish
	// the carrying position so that the receiving controller can accept the
	// coordination, and retain its callsign for the EuroScope handover below.
	var resolvedTargetCallsign string
	if s.coordTargetResolver != nil {
		resolvedPosition, targetCallsign, ok, resolveErr := s.coordTargetResolver.ResolveCoordinationTargetContext(ctx, session, to)
		if resolveErr != nil {
			slog.WarnContext(ctx, "Failed to resolve coordination target from radio coverage",
				slog.String("callsign", callsign),
				slog.String("target_position", to),
				slog.Any("error", resolveErr))
		} else if ok {
			to = resolvedPosition
			resolvedTargetCallsign = targetCallsign
		}
	}

	coord := &internalModels.Coordination{
		Session:      session,
		StripID:      strip.ID,
		FromPosition: from,
		ToPosition:   to,
	}

	if err := coordRepo.Create(ctx, coord); err != nil {
		return err
	}

	if strip.StartReq && strip.Bay == shared.BAY_STAND {
		if err := s.setStartReqState(ctx, session, callsign, false, true, strip); err != nil {
			return err
		}
	}
	s.maybeMoveToLowerTwyDepOnTowerTransfer(ctx, session, strip, to)
	s.publisher.SendCoordinationTransfer(session, callsign, from, to)

	// For strips in the AIRBORNE bay, also send an ES handover so the owning
	// EuroScope client initiates the transfer to the target controller.
	if strip.Bay == shared.BAY_AIRBORNE && s.esCommander != nil {
		controllerRepo := s.getControllerRepository()
		if controllerRepo == nil {
			return nil
		}
		controllers, err := controllerRepo.ListBySession(ctx, session)
		if err == nil {
			var ownerCid *string
			targetCallsign := resolvedTargetCallsign
			for _, c := range controllers {
				if c.Position == from && c.Cid != nil && *c.Cid != "" {
					ownerCid = c.Cid
				}
				if resolvedTargetCallsign == "" && c.Position == to {
					targetCallsign = c.Callsign
				}
			}
			if ownerCid != nil && targetCallsign != "" {
				if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.CoordinationHandoverEvent{Callsign: callsign, TargetCallsign: targetCallsign}, func() { s.esCommander.SendCoordinationHandover(session, *ownerCid, callsign, targetCallsign) }); dispatchErr != nil {
					return dispatchErr
				}
			}
		}
	}

	return nil
}

func (s *StripService) CreateEsArrivalCoordination(ctx context.Context, session int32, callsign string, from string, to string, esHandoverCid *string) error {
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination store not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	coord := &internalModels.Coordination{
		Session:       session,
		StripID:       strip.ID,
		FromPosition:  from,
		ToPosition:    to,
		FromEs:        true,
		EsHandoverCid: esHandoverCid,
	}

	if err := coordRepo.Create(ctx, coord); err != nil {
		return err
	}

	s.publisher.SendCoordinationTransfer(session, callsign, from, to)
	return nil
}

// AcceptCoordination accepts a pending coordination for a strip by the given assumingPosition.
// It deletes the coordination, updates the next/previous owners, sets the strip owner, and
// sends frontend notifications. Returns nil without error if no coordination exists.
func (s *StripService) AcceptCoordination(ctx context.Context, session int32, callsign string, assumingPosition string) error {
	return s.acceptCoordination(ctx, session, callsign, assumingPosition, nil)
}

// Callers that already observed a handoff must pass it through so the commit
// cannot consume a replacement. Only the public lookup-based API passes nil.
func (s *StripService) acceptCoordination(ctx context.Context, session int32, callsign string, assumingPosition string, coordination *internalModels.Coordination) error {
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination store not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if coordination == nil {
		coordination, err = coordRepo.GetByStripID(ctx, session, strip.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	} else {
		if coordination.StripID != strip.ID || coordination.ToPosition != assumingPosition {
			return shared.RejectAction("validated coordination does not target this strip and position")
		}
		if strip.IsValidationLocked() && helpers.ValueOrDefault(strip.Owner) != "" {
			return errors.New("strip is locked by an active validation")
		}
	}

	return s.commitCoordination(ctx, session, strip, coordination, assumingPosition, s.ownerStore.CommitStripAssumption)
}

// A tracking report is only sent when the tracker changes. Retry one conflict
// using the latest route, but never substitute another handoff for the original.
func (s *StripService) acceptTrackedCoordination(ctx context.Context, session int32, strip *internalModels.Strip, coord *internalModels.Coordination, position string) error {
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}
	if coord.StripID != strip.ID {
		return shared.RejectAction("coordination does not target this strip")
	}
	commit := func(current *internalModels.Strip) error {
		if current.IsValidationLocked() && helpers.ValueOrDefault(current.Owner) != "" {
			return errors.New("strip is locked by an active validation")
		}
		return s.commitCoordination(ctx, session, current, coord, position, s.ownerStore.CommitTrackedStripAssumption)
	}
	conflict := commit(strip)
	var rejected *shared.ActionRejection
	if !errors.As(conflict, &rejected) {
		return conflict
	}

	current, err := s.stripReader.GetByCallsign(ctx, session, strip.Callsign)
	if err != nil {
		return err
	}
	if current.ID != strip.ID || current.Bay != strip.Bay || current.TrackingController != strip.TrackingController ||
		helpers.ValueOrDefault(current.Owner) != helpers.ValueOrDefault(strip.Owner) ||
		current.Origin != strip.Origin || current.Destination != strip.Destination {
		return conflict
	}
	pending, err := s.coordRepo.GetByStripID(ctx, session, strip.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if pending == nil || pending.ID != coord.ID || pending.FromPosition != coord.FromPosition || pending.ToPosition != coord.ToPosition {
		return conflict
	}
	return commit(current)
}

type stripAssumptionCommit func(context.Context, int32, *internalModels.Strip, *internalModels.Coordination, string, []string, []string) (bool, error)

func (s *StripService) commitCoordination(ctx context.Context, session int32, strip *internalModels.Strip, coord *internalModels.Coordination, position string, commit stripAssumptionCommit) error {
	previousOwners := append(slices.Clone(strip.PreviousOwners), coord.FromPosition)
	return s.commitStripAssumption(ctx, session, strip, coord, position, previousOwners, shouldRefreshRouteAfterCoordinationAssume(strip.Bay), commit)
}

func (s *StripService) commitStripAssumption(ctx context.Context, session int32, strip *internalModels.Strip, coordination *internalModels.Coordination, position string, previousOwners []string, refreshRoute bool, commit stripAssumptionCommit) error {
	callsign := strip.Callsign
	nextOwners := strip.NextOwners
	if index := slices.Index(nextOwners, position); index >= 0 {
		nextOwners = nextOwners[index+1:]
	}
	accepted, err := commit(ctx, session, strip, coordination, position, nextOwners, previousOwners)
	if err != nil {
		return err
	}
	if !accepted {
		return shared.RejectAction("coordination or strip changed before acceptance")
	}
	// Publish the committed state to request-local readers before validation.
	// Replace snapshots so sync callers retain their original owner for diffs.
	committed := *strip
	if helpers.ValueOrDefault(strip.Owner) != position {
		committed.NextControllerSector = nil
	}
	strip = &committed
	strip.Owner = &position
	strip.NextOwners = slices.Clone(nextOwners)
	strip.PreviousOwners = slices.Clone(previousOwners)
	strip.NextDisplay = nil
	strip.Version++
	if syncState := shared.GetSyncState(ctx); syncState != nil {
		for key := range syncState.ExistingStrips {
			if normalizedCallsignKey(key) == normalizedCallsignKey(callsign) {
				syncState.ExistingStrips[key] = strip
			}
		}
	}
	s.cacheStrip(ctx, strip)
	if snapshot := shared.StripPublication(ctx, session); snapshot != nil && snapshot.Strip.Callsign == callsign {
		snapshot.Strip = strip
	}
	if err := s.reevaluateAfterOwnerChange(ctx, session, callsign, &position); err != nil {
		// Send the committed owner even if validation refresh fails.
		slog.ErrorContext(ctx, "Failed to reevaluate validations after strip assumption",
			slog.Int("session", int(session)),
			slog.String("callsign", callsign),
			slog.String("position", position),
			slog.Any("error", err))
	}

	var nextDisplay *internalModels.NextDisplay
	if routeRecalculator := s.getRouteRecalculator(); routeRecalculator != nil && refreshRoute {
		if err := routeRecalculator.UpdateRouteForStripContext(ctx, callsign, session, false); err != nil {
			slog.ErrorContext(ctx, "Error updating route after strip assumption",
				slog.String("callsign", callsign),
				slog.Any("error", err))
		} else if refreshed, err := s.syncStripByCallsign(ctx, session, callsign); err == nil {
			nextOwners = refreshed.NextOwners
			nextDisplay = refreshed.NextDisplay
			if s.routeDisplayComputer != nil {
				if computed, err := s.routeDisplayComputer.ComputeNextDisplayForStripContext(ctx, refreshed, session); err == nil {
					nextDisplay = computed
				}
			}
		}
	}

	s.publisher.SendCoordinationAssume(session, callsign, position)
	s.publisher.SendOwnersUpdate(session, callsign, position, nextOwners, previousOwners, nextDisplay)
	return nil
}

func shouldRefreshRouteAfterCoordinationAssume(bay string) bool {
	switch bay {
	case shared.BAY_CLEARED, shared.BAY_TAXI_LWR, shared.BAY_TWY_ARR:
		return true
	default:
		return false
	}
}

func (s *StripService) handleObservedDepartureTransition(ctx context.Context, session int32, previous, updated *internalModels.Strip, airport string, restartLifecycle bool) error {
	if previous == nil || updated == nil || restartLifecycle ||
		previous.Bay != shared.BAY_DEPART || updated.Bay != shared.BAY_AIRBORNE ||
		!isLocalCdmDeparture(updated.Origin, airport) ||
		strings.EqualFold(strings.TrimSpace(updated.Destination), strings.TrimSpace(airport)) {
		return nil
	}
	return s.AutoTransferAirborneStrip(ctx, session, updated.Callsign)
}

func (s *StripService) AutoTransferAirborneStrip(ctx context.Context, session int32, callsign string) error {
	slog.DebugContext(ctx, "Attempting automatic AIRBORNE transfer", slog.String("callsign", callsign), slog.Int("session", int(session)))
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if strip.Bay != shared.BAY_AIRBORNE {
		slog.DebugContext(ctx, "Skipping automatic AIRBORNE transfer because strip is not in AIRBORNE bay", slog.String("callsign", callsign))
		return nil
	}

	if strip.Owner == nil || *strip.Owner == "" {
		slog.DebugContext(ctx, "Skipping automatic AIRBORNE transfer without strip owner", slog.String("callsign", callsign))
		return nil
	}

	controllerRepo := s.getControllerRepository()
	if controllerRepo == nil {
		return errors.New("controller reader not configured")
	}

	// fetch controllers once
	controllers, err := controllerRepo.ListBySession(ctx, session)
	if err != nil {
		return err
	}

	targetController, err := s.resolveAirborneController(ctx, session, strip, controllers)
	if err != nil {
		return err
	}
	if targetController == nil {
		slog.DebugContext(ctx, "No suitable target controller found for automatic AIRBORNE transfer", slog.String("callsign", callsign))
		return nil
	}

	var ownerController *internalModels.Controller
	for _, c := range controllers {
		if shared.IsOperationalPositionController(c) && vatsim.NormalizeFrequency(c.Position) == vatsim.NormalizeFrequency(*strip.Owner) {
			ownerController = c
			break
		}
	}

	if ownerController == nil || ownerController.Cid == nil || *ownerController.Cid == "" {
		slog.DebugContext(ctx, "Owner controller CID not available; skipping euroscope handover send", slog.String("callsign", callsign))
		return nil
	}

	if vatsim.NormalizeFrequency(ownerController.Position) == vatsim.NormalizeFrequency(targetController.Position) {
		slog.DebugContext(ctx, "Skipping automatic AIRBORNE transfer because target controller is the same as strip owner", slog.String("callsign", callsign))
		return nil
	}

	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination store not configured")
	}

	coordination, err := coordRepo.GetByStripID(ctx, session, strip.ID)
	if err == nil {
		slog.DebugContext(ctx, "Skipping automatic AIRBORNE transfer because coordination already exists",
			slog.String("callsign", callsign),
			slog.String("existing_to", coordination.ToPosition))
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	if err := s.CreateCoordinationTransfer(ctx, session, callsign, ownerController.Position, targetController.Position); err != nil {
		slog.ErrorContext(ctx, "Failed to create coordination transfer for automatic AIRBORNE transfer", slog.String("callsign", callsign), slog.String("from", *strip.Owner), slog.String("to", targetController.Position), slog.Any("error", err))
		return err
	}

	return nil
}

func (s *StripService) resolveAirborneController(ctx context.Context, session int32, strip *internalModels.Strip, controllers []*internalModels.Controller) (*internalModels.Controller, error) {
	if strip.Sid == nil || *strip.Sid == "" {
		return nil, nil
	}

	controllerPriority, err := config.GetAirborneControllerPriority(*strip.Sid)
	if err != nil {
		if errors.Is(err, config.ErrUnknownAirborneRoute) {
			slog.Debug("Unknown SID for AIRBORNE transfer; no controller priority defined", slog.String("sid", *strip.Sid))
			return nil, nil
		}
		return nil, err
	}

	slog.Debug("Resolving airborne controller",
		slog.String("sid", *strip.Sid),
		slog.Any("priority_list", controllerPriority),
	)

	for _, callsign := range controllerPriority {
		position, err := config.GetPositionByName(callsign)
		if err != nil {
			continue
		}
		// Resolve each logical frequency before advancing to the next fallback.
		// A controller carrying DEP must win over a lower-priority APP primary.
		if s.coordTargetResolver != nil {
			primary, targetCallsign, ok, err := s.coordTargetResolver.ResolveCoordinationTargetContext(ctx, session, position.Frequency)
			if err != nil {
				return nil, err
			}
			if ok {
				slog.DebugContext(ctx, "Matched airborne controller",
					slog.String("sid", *strip.Sid),
					slog.String("matched_callsign", targetCallsign),
					slog.String("controller_position", primary))
				return &internalModels.Controller{Position: primary, Callsign: targetCallsign}, nil
			}
			continue
		}
		for _, controller := range controllers {
			if shared.IsOperationalControllerForPosition(controller, position) && vatsim.NormalizeFrequency(controller.Position) == vatsim.NormalizeFrequency(position.Frequency) {
				slog.Debug("Matched airborne controller",
					slog.String("sid", *strip.Sid),
					slog.String("matched_callsign", callsign),
					slog.String("controller_position", controller.Position),
				)
				return controller, nil
			}
		}
	}

	slog.Debug("No controller found for AIRBORNE transfer", slog.String("sid", *strip.Sid))
	return nil, nil
}

func prepareOwnersForAutomaticTransfer(strip *internalModels.Strip, newOwner string, additionalPreviousOwners ...string) ([]string, []string) {
	nextOwners := strip.NextOwners
	if index := slices.Index(nextOwners, newOwner); index >= 0 {
		nextOwners = nextOwners[index+1:]
	}

	previousOwners := make([]string, 0, len(strip.PreviousOwners)+1+len(additionalPreviousOwners))
	appendPreviousOwner := func(position string) {
		if position == "" || position == newOwner || slices.Contains(previousOwners, position) {
			return
		}
		previousOwners = append(previousOwners, position)
	}

	for _, owner := range strip.PreviousOwners {
		if owner == newOwner {
			continue
		}
		if strip.Owner != nil && *strip.Owner == owner {
			continue
		}
		previousOwners = append(previousOwners, owner)
	}

	if strip.Owner != nil && *strip.Owner != "" && *strip.Owner != newOwner {
		appendPreviousOwner(*strip.Owner)
	}
	for _, owner := range additionalPreviousOwners {
		appendPreviousOwner(owner)
	}

	return nextOwners, previousOwners
}

// autoAcceptPendingCoordination accepts any pending coordination for the strip automatically,
// e.g. when the aircraft is detected landing on the runway.
func (s *StripService) autoAcceptPendingCoordination(ctx context.Context, session int32, strip *internalModels.Strip) {
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return
	}
	coordination, err := coordRepo.GetByStripID(ctx, session, strip.ID)
	if err != nil {
		return // no coordination pending
	}

	if err := s.acceptCoordination(ctx, session, strip.Callsign, coordination.ToPosition, coordination); err != nil {
		slog.ErrorContext(ctx, "autoAcceptPendingCoordination: failed to accept", slog.String("callsign", strip.Callsign), slog.Any("error", err))
		return
	}

	s.maybeSyncEsCoordinationAcceptance(ctx, session, strip.Callsign, coordination, coordination.ToPosition)
}

// HandleCoordinationReceived processes a EuroScope coordination-received event,
// ensuring the strip is visible in FINAL and creating a backend coordination only
// when FlightStrips still needs to represent the handoff.
func (s *StripService) HandleCoordinationReceived(ctx context.Context, session int32, callsign string, sourceControllerCallsign string, targetControllerCallsign string) error {
	if s.controllerRepo == nil {
		return errors.New("controller repository not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			slog.DebugContext(ctx, "Strip not found for coordination_received event", slog.String("callsign", callsign))
			return nil
		}
		return err
	}

	if strip.Bay != shared.BAY_ARR_HIDDEN && strip.Bay != shared.BAY_FINAL && strip.Bay != shared.BAY_RWY_ARR {
		slog.DebugContext(ctx, "coordination_received on strip not in arrival bay, ignoring", slog.String("callsign", callsign), slog.String("bay", strip.Bay))
		return nil
	}

	targetController, err := s.controllerRepo.GetByCallsign(ctx, session, targetControllerCallsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			slog.DebugContext(ctx, "Target controller not found for coordination_received event", slog.String("target_controller_callsign", targetControllerCallsign))
			return nil
		}
		return err
	}

	originalBay := strip.Bay
	if strip.Bay == shared.BAY_ARR_HIDDEN {
		if _, err := s.fieldStore.UpdateBay(ctx, session, callsign, shared.BAY_FINAL, nil); err != nil {
			return err
		}

		if err := s.MoveToBay(ctx, session, callsign, shared.BAY_FINAL, true); err != nil {
			return err
		}
		strip.Bay = shared.BAY_FINAL
	}

	fromPosition := ""
	if strip.Owner != nil {
		fromPosition = *strip.Owner
	}

	if sourceControllerCallsign != "" {
		sourceController, err := s.controllerRepo.GetByCallsign(ctx, session, sourceControllerCallsign)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			slog.DebugContext(ctx, "Source controller not found for coordination_received event, falling back to strip owner",
				slog.String("callsign", callsign),
				slog.String("source_controller_callsign", sourceControllerCallsign),
			)
		} else {
			fromPosition = sourceController.Position
		}
	}

	slog.DebugContext(ctx, "Received coordination received event",
		slog.String("callsign", callsign),
		slog.String("source_controller_callsign", sourceControllerCallsign),
		slog.String("target_controller_callsign", targetControllerCallsign),
		slog.String("from_position", fromPosition),
		slog.String("to_position", targetController.Position),
	)

	targetAlreadyOwnsStrip := strip.Owner != nil && *strip.Owner == targetController.Position
	if targetAlreadyOwnsStrip {
		if (originalBay == shared.BAY_FINAL || originalBay == shared.BAY_ARR_HIDDEN) && fromPosition != "" && fromPosition != targetController.Position {
			if err := s.clearOwnerForOwnedEsArrivalCoordination(ctx, session, callsign); err != nil {
				return err
			}
			strip.Owner = nil
		} else if s.maybeAcceptOwnedEsArrivalCoordination(ctx, session, callsign, strip, targetController) {
			return nil
		}
	}

	return s.CreateEsArrivalCoordination(ctx, session, callsign, fromPosition, targetController.Position, targetController.Cid)
}

// AssumeStripCoordination handles the full frontend assume flow:
// accepts a pending coordination, or directly assumes an unowned strip.
func (s *StripService) AssumeStripCoordination(ctx context.Context, session int32, callsign string, position string) error {
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	if position == "" {
		return shared.RejectAction("cannot assume strip without a controller position")
	}
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination repository not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	owner := helpers.ValueOrDefault(strip.Owner)
	if strip.IsValidationLocked() && owner != "" {
		return errors.New("strip is locked by an active validation")
	}

	coordination, err := coordRepo.GetByStripID(ctx, session, strip.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		coordination = nil
	} else if err != nil {
		return err
	}
	// A current owner may still need to accept an incoming ES coordination.
	// Completed assumptions must leave newer outgoing coordinations untouched.
	if owner == position && (coordination == nil || coordination.ToPosition != position || coordination.FromPosition == position) {
		return nil
	}

	if coordination != nil && coordination.ToPosition == position {
		// Approach can also take a departure from Tower. Only a local arrival
		// should return to FINAL when the frontend accepts first.
		returnToFinal := false
		if strip.Bay == shared.BAY_AIRBORNE && isMissedApproachReturn(coordination.FromPosition, position) {
			sess, err := s.getCachedSession(ctx, session)
			if err != nil {
				return err
			}
			returnToFinal = sess != nil && strings.EqualFold(strings.TrimSpace(strip.Destination), strings.TrimSpace(sess.Airport))
		}
		if err := s.acceptCoordination(ctx, session, callsign, position, coordination); err != nil {
			return err
		}

		if returnToFinal {
			if moveErr := s.MoveToBay(ctx, session, callsign, shared.BAY_FINAL, true); moveErr != nil {
				slog.WarnContext(ctx, "missed approach assume: failed to auto-move strip to FINAL",
					slog.String("callsign", callsign),
					slog.Any("error", moveErr))
			} else {
				s.applyMissedApproachOwnerFix(ctx, session, callsign, position, coordination.FromPosition)
			}
		}

		s.maybeSyncEsCoordinationAcceptance(ctx, session, callsign, coordination, position)
		return nil
	}

	if owner != "" {
		return shared.RejectAction("cannot assume strip which is not transferred to you")
	}
	if !slices.Contains(strip.NextOwners, position) {
		return shared.RejectAction("cannot assume strip outside your controller route")
	}
	// If a stale coordination targets a different position, consume that
	// exact row together with the owner and route change.
	return s.commitStripAssumption(ctx, session, strip, coordination, position, strip.PreviousOwners, true, s.ownerStore.CommitStripAssumption)
}

// ForceAssumeStrip forcibly takes ownership of a strip, overriding any existing owner.
// Unlike AssumeStripCoordination it does not check NextOwners — any controller
// may force-assume any strip regardless of current ownership or active coordination.
//
// After assuming:
//   - The route is recalculated starting from the new owner.
//   - The displaced owner is removed from previous controllers.
//   - Any controllers that appear in the recalculated next owners are removed from previous controllers.
func (s *StripService) ForceAssumeStrip(ctx context.Context, session int32, callsign string, position string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	// Clear any active coordination first so the forced assume wins even when a transfer is in progress.
	if s.coordRepo != nil {
		coord, err := s.coordRepo.GetByStripID(ctx, session, strip.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			slog.WarnContext(ctx, "force assume: failed to load coordination",
				slog.String("callsign", callsign),
				slog.String("position", position),
				slog.Any("error", err),
			)
		case coord == nil:
		default:
			if deleteErr := s.coordRepo.Delete(ctx, coord.ID); deleteErr != nil && !errors.Is(deleteErr, pgx.ErrNoRows) {
				slog.WarnContext(ctx, "force assume: failed to clear coordination",
					slog.String("callsign", callsign),
					slog.String("position", position),
					slog.Int("coordination_id", int(coord.ID)),
					slog.Any("error", deleteErr),
				)
			}
		}
	}

	// Trim NextOwners: remove the new owner and all positions before it.
	nextOwners := strip.NextOwners
	index := slices.Index(nextOwners, position)
	isExpectedHandoff := index >= 0
	if isExpectedHandoff {
		nextOwners = nextOwners[index+1:]
	}

	// Build the new previous owners list.
	// Filter out the displaced owner first (avoids duplicates), then — for an
	// expected handoff — append them so they appear as a past controller.
	previousOwners := make([]string, 0, len(strip.PreviousOwners)+1)
	for _, p := range strip.PreviousOwners {
		if strip.Owner == nil || *strip.Owner != p {
			previousOwners = append(previousOwners, p)
		}
	}
	if isExpectedHandoff && strip.Owner != nil && *strip.Owner != "" {
		previousOwners = append(previousOwners, *strip.Owner)
	}

	if err := s.ownerStore.SetNextAndPreviousOwners(ctx, session, callsign, nextOwners, previousOwners); err != nil {
		return err
	}

	count, err := s.setOwnerAndReevaluateDuplicateSquawkValidation(ctx, session, callsign, &position, strip.Version)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("failed to set strip owner")
	}

	// Recalculate the route starting from the new owner. This updates NextOwners in the
	// DB. We pass sendUpdate=false because we send the owners update ourselves below with
	// the fully cleaned previous owners.
	if routeRecalculator := s.getRouteRecalculator(); routeRecalculator != nil {
		_ = routeRecalculator.UpdateRouteForStrip(callsign, session, false)

		// Re-read to pick up the recalculated NextOwners.
		if updated, err := s.stripReader.GetByCallsign(ctx, session, callsign); err == nil {
			nextOwners = updated.NextOwners
		}
	}

	// Any controller that now appears in NextOwners must be removed from PreviousOwners
	// — they are upcoming controllers, not past ones.
	cleanedPrevious := make([]string, 0, len(previousOwners))
	for _, p := range previousOwners {
		if !slices.Contains(nextOwners, p) {
			cleanedPrevious = append(cleanedPrevious, p)
		}
	}
	if !slices.Equal(cleanedPrevious, previousOwners) {
		if err := s.ownerStore.SetPreviousOwners(ctx, session, callsign, cleanedPrevious); err != nil {
			return err
		}
		previousOwners = cleanedPrevious
	}

	s.publisher.SendCoordinationAssume(session, callsign, position)
	s.publisher.SendOwnersUpdate(session, callsign, position, nextOwners, previousOwners, nil)
	return nil
}

// RejectCoordination rejects a pending coordination transfer.
func (s *StripService) RejectCoordination(ctx context.Context, session int32, callsign string, position string) error {
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination repository not configured")
	}

	coordination, err := coordRepo.GetByStripCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if coordination.ToPosition != position {
		return errors.New("cannot reject strip which is not transferred to you")
	}

	return s.endCoordinationWithoutAcceptance(ctx, session, callsign, position, coordination)
}

// endCoordinationWithoutAcceptance removes a pending coordination and catches up
// on route changes. A pending coordination protects its target from route
// recalculation, so stand and runway edits made meanwhile only apply here.
func (s *StripService) endCoordinationWithoutAcceptance(ctx context.Context, session int32, callsign string, position string, coordination *internalModels.Coordination) error {
	if err := s.coordRepo.Delete(ctx, coordination.ID); err != nil {
		return err
	}
	s.publisher.SendCoordinationReject(session, callsign, position)

	// The transfer has already ended, so a failed refresh must not report the
	// reject or cancel itself as failed.
	if err := s.refreshRouteAfterEndedCoordination(ctx, session, callsign); err != nil {
		slog.ErrorContext(ctx, "Error updating route after coordination ended without acceptance",
			slog.String("callsign", callsign),
			slog.Int("session", int(session)),
			slog.Any("error", err))
	}
	return nil
}

func (s *StripService) refreshRouteAfterEndedCoordination(ctx context.Context, session int32, callsign string) error {
	routeRecalculator := s.getRouteRecalculator()
	if routeRecalculator == nil {
		return nil
	}
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip.Bay == shared.BAY_AIRBORNE {
		// An airborne departure has left the airport route, and its owner may not
		// be on it. Recalculating could offer the aircraft to the ground positions
		// again. An arrival on a missed approach still has its route ahead.
		sess, err := s.getCachedSession(ctx, session)
		if err != nil {
			return err
		}
		if sess != nil && !strings.EqualFold(strings.TrimSpace(strip.Destination), strings.TrimSpace(sess.Airport)) {
			return nil
		}
	}
	return routeRecalculator.UpdateRouteForStripContext(ctx, callsign, session, true)
}

// CreateTagRequest creates a tag-request coordination, allowing a non-owner to request the strip tag from the current owner.
func (s *StripService) CreateTagRequest(ctx context.Context, session int32, callsign string, requesterPosition string) error {
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if strip.Owner == nil || *strip.Owner == "" {
		return errors.New("cannot request tag of an unowned strip")
	}

	if *strip.Owner == requesterPosition {
		return errors.New("cannot request tag of a strip you already own")
	}

	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination store not configured")
	}

	// Check no active coordination already exists
	if _, err := coordRepo.GetByStripCallsign(ctx, session, callsign); err == nil {
		return errors.New("an active coordination already exists for this strip")
	}

	coord := &internalModels.Coordination{
		Session:      session,
		StripID:      strip.ID,
		FromPosition: *strip.Owner,
		ToPosition:   requesterPosition,
		IsTagRequest: true,
	}

	if err := coordRepo.Create(ctx, coord); err != nil {
		return err
	}

	s.publisher.SendCoordinationTagRequest(session, callsign, *strip.Owner, requesterPosition)
	return nil
}

// AcceptTagRequest allows the strip owner to accept a pending tag request, transferring ownership to the requester.
func (s *StripService) AcceptTagRequest(ctx context.Context, session int32, callsign string, ownerPosition string) error {
	if s.publisher == nil {
		return errors.New("frontend hub not configured")
	}

	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if strip.Owner == nil || *strip.Owner != ownerPosition {
		return errors.New("only the strip owner can accept a tag request")
	}

	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination store not configured")
	}

	coordination, err := coordRepo.GetByStripCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if !coordination.IsTagRequest {
		return errors.New("no pending tag request for this strip")
	}

	requesterPosition := coordination.ToPosition

	if err := coordRepo.Delete(ctx, coordination.ID); err != nil {
		return err
	}

	// Trim next owners: remove the requester and all positions before it.
	nextOwners := strip.NextOwners
	index := slices.Index(nextOwners, requesterPosition)
	isExpectedHandoff := index >= 0
	if isExpectedHandoff {
		nextOwners = nextOwners[index+1:]
	}

	// Build the new previous owners list.
	// Filter out the displaced owner first (avoids duplicates), then — for an
	// expected handoff — append them so they appear as a past controller.
	previousOwners := make([]string, 0, len(strip.PreviousOwners)+1)
	for _, p := range strip.PreviousOwners {
		if p != ownerPosition {
			previousOwners = append(previousOwners, p)
		}
	}
	if isExpectedHandoff {
		previousOwners = append(previousOwners, ownerPosition)
	}

	if err := s.ownerStore.SetNextAndPreviousOwners(ctx, session, callsign, nextOwners, previousOwners); err != nil {
		return err
	}

	count, err := s.setOwnerAndReevaluateDuplicateSquawkValidation(ctx, session, callsign, &requesterPosition, strip.Version)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("failed to set strip owner after accepting tag request")
	}

	// Recalculate route from the new owner (same as ForceAssumeStrip).
	if routeRecalculator := s.getRouteRecalculator(); routeRecalculator != nil {
		_ = routeRecalculator.UpdateRouteForStrip(callsign, session, false)

		if updated, err := s.stripReader.GetByCallsign(ctx, session, callsign); err == nil {
			nextOwners = updated.NextOwners
		}
	}

	// Remove from previous owners anyone who now appears in next owners.
	cleanedPrevious := make([]string, 0, len(previousOwners))
	for _, p := range previousOwners {
		if !slices.Contains(nextOwners, p) {
			cleanedPrevious = append(cleanedPrevious, p)
		}
	}
	if !slices.Equal(cleanedPrevious, previousOwners) {
		if err := s.ownerStore.SetPreviousOwners(ctx, session, callsign, cleanedPrevious); err != nil {
			return err
		}
		previousOwners = cleanedPrevious
	}

	s.publisher.SendCoordinationAssume(session, callsign, requesterPosition)
	s.publisher.SendOwnersUpdate(session, callsign, requesterPosition, nextOwners, previousOwners, nil)
	return nil
}

// CancelCoordinationTransfer cancels a pending coordination transfer initiated by the caller.
func (s *StripService) CancelCoordinationTransfer(ctx context.Context, session int32, callsign string, position string) error {
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("coordination repository not configured")
	}

	coordination, err := coordRepo.GetByStripCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if coordination.FromPosition != position {
		return errors.New("cannot cancel a transfer that you did not initiate")
	}

	return s.endCoordinationWithoutAcceptance(ctx, session, callsign, position, coordination)
}

// FreeStrip releases ownership of a strip and notifies all frontend clients.
func (s *StripService) FreeStrip(ctx context.Context, session int32, callsign string, position string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if strip.Owner == nil || *strip.Owner != position {
		return errors.New("cannot free strip which is not owned by you")
	}

	previousOwners := append(strip.PreviousOwners, position)

	if err := s.ownerStore.SetPreviousOwners(ctx, session, callsign, previousOwners); err != nil {
		return err
	}

	count, err := s.setOwnerAndReevaluateDuplicateSquawkValidation(ctx, session, callsign, nil, strip.Version)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("failed to set strip owner")
	}

	s.publisher.SendCoordinationFree(session, callsign)
	s.publisher.SendOwnersUpdate(session, callsign, "", strip.NextOwners, previousOwners, nil)
	return nil
}
