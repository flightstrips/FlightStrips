package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/events/frontend"
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
)

func shouldResetRunwayClearanceOnMove(currentBay string, targetBay string) bool {
	if currentBay == shared.BAY_DEPART {
		return targetBay != shared.BAY_DEPART && targetBay != shared.BAY_AIRBORNE
	}

	return currentBay == shared.BAY_RWY_ARR && targetBay == shared.BAY_FINAL
}

func shouldResetStartReqOnMove(currentBay string, targetBay string) bool {
	return currentBay == shared.BAY_STAND && targetBay != shared.BAY_STAND
}

func shouldResetStartReqOnStandChange(currentBay string, currentStand *string, nextStand *string) bool {
	if currentBay != shared.BAY_STAND || nextStand == nil || *nextStand == "" {
		return false
	}

	if currentStand == nil {
		return true
	}

	return *currentStand != *nextStand
}

func (s *StripService) setStartReqState(ctx context.Context, session int32, callsign string, startReq bool, publish bool, strip *internalModels.Strip) error {
	if strip == nil {
		cachedStrip, _, err := s.getCachedStrip(ctx, session, callsign)
		if err != nil {
			return err
		}
		strip = cachedStrip
	}

	if strip != nil && strip.StartReq == startReq {
		return nil
	}

	affected, err := s.fieldStore.UpdateStartReq(ctx, session, callsign, startReq, nil)
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("failed to update start req flag")
	}
	shared.AddDBOperations(ctx, 1)

	if strip != nil {
		strip.StartReq = startReq
		strip.Version++
		s.cacheStrip(ctx, strip)
	}

	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		if cachedStrip := syncState.ExistingStrips[callsign]; cachedStrip != nil && cachedStrip != strip {
			cachedStrip.StartReq = startReq
			cachedStrip.Version++
		}
	}

	s.queueOrSendStripUpdate(ctx, session, callsign, publish)
	return nil
}

// UpdateAssignedSquawk updates the assigned squawk for a strip and notifies the frontend.
func (s *StripService) UpdateAssignedSquawk(ctx context.Context, session int32, callsign string, squawk string) error {
	previous, count, targeted, err := s.updateSquawkWithPrevious(ctx, session, callsign, squawk, true)
	if err != nil {
		return err
	}
	shared.AddDBOperations(ctx, 1)
	if count != 1 {
		slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "AssignedSquawk"))
	} else {
		s.publisher.SendAssignedSquawkEvent(session, callsign, squawk)
		if err := s.reevaluateChangedSquawk(ctx, session, callsign, previous, squawk, targeted); err != nil {
			return err
		}
	}
	return nil
}

// UpdateSquawk updates the current squawk for a strip and notifies the frontend.
func (s *StripService) UpdateSquawk(ctx context.Context, session int32, callsign string, squawk string) error {
	previous, count, targeted, err := s.updateSquawkWithPrevious(ctx, session, callsign, squawk, false)
	if err != nil {
		return err
	}
	shared.AddDBOperations(ctx, 1)
	if count != 1 {
		slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "Squawk"))
	} else {
		s.publisher.SendSquawkEvent(session, callsign, squawk)
		if err := s.reevaluateChangedSquawk(ctx, session, callsign, previous, squawk, targeted); err != nil {
			return err
		}
	}
	return nil
}

// UpdateRequestedAltitude updates the requested altitude for a strip and notifies the frontend.
func (s *StripService) UpdateRequestedAltitude(ctx context.Context, session int32, callsign string, altitude int32) error {
	count, err := s.fieldStore.UpdateRequestedAltitude(ctx, session, callsign, &altitude, nil)
	if err != nil {
		return err
	}
	if count != 1 {
		slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "RequestedAltitude"))
	} else {
		s.publisher.SendRequestedAltitudeEvent(session, callsign, altitude)
		shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}
	return nil
}

// UpdateClearedAltitude updates the cleared altitude and immediately refreshes
// AMAN's arrival clearance and holding facts from the persisted strip.
func (s *StripService) UpdateClearedAltitude(ctx context.Context, session int32, callsign string, altitude int32) error {
	count, err := s.fieldStore.UpdateClearedAltitude(ctx, session, callsign, &altitude, nil)
	if err != nil {
		return err
	}
	if count != 1 {
		slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "ClearedAltitude"))
	} else {
		s.publisher.SendClearedAltitudeEvent(session, callsign, altitude)
		if s.holdingObserver != nil {
			strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
			shared.AddDBOperations(ctx, 1)
			if err != nil {
				return err
			}
			if canObserveHoldingClearance(ctx, strip) {
				return s.holdingObserver.ObserveClearedAltitude(ctx, strip)
			}
		}
	}
	return nil
}

// UpdateHold updates the holding clearance for a strip and notifies the frontend.
func (s *StripService) UpdateHold(ctx context.Context, session int32, callsign string, hold string, holdType string, holdEat string) error {
	count, err := s.fieldStore.UpdateHold(ctx, session, callsign, hold, holdType, holdEat, nil)
	if err != nil {
		return err
	}
	if count != 1 {
		slog.DebugContext(ctx, "Hold update skipped: strip not found or hold unchanged", slog.String("callsign", callsign))
		// The strip may have learned this clearance from a full sync before the
		// aircraft existed in the AMAN aggregate. Re-observe the persisted strip
		// even when the field update is a no-op so the authoritative holding read
		// model can catch up when the dedicated TopSky event arrives.
		if count == 0 && s.holdingObserver != nil {
			strip, readErr := s.stripReader.GetByCallsign(ctx, session, callsign)
			shared.AddDBOperations(ctx, 1)
			if errors.Is(readErr, pgx.ErrNoRows) {
				return nil
			}
			if readErr != nil {
				return readErr
			}
			return s.observeHoldingClearance(ctx, strip)
		}
		return nil
	}
	s.publisher.SendHoldEvent(session, callsign, hold, holdType, holdEat)
	if s.holdingObserver == nil {
		return nil
	}
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	shared.AddDBOperations(ctx, 1)
	if err != nil {
		return err
	}
	return s.observeHoldingClearance(ctx, strip)
}

// UpdateCommunicationType updates the communication type for a strip and notifies the frontend.
func (s *StripService) UpdateCommunicationType(ctx context.Context, session int32, callsign string, commType string) error {
	count, err := s.fieldStore.UpdateCommunicationType(ctx, session, callsign, &commType, nil)
	if err != nil {
		return err
	}
	if count != 1 {
		slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "CommunicationType"))
		return nil
	}
	s.publisher.SendCommunicationTypeEvent(session, callsign, commType)
	return nil
}

// UpdateHeading updates the heading for a strip and notifies the frontend.
func (s *StripService) UpdateHeading(ctx context.Context, session int32, callsign string, heading int32) error {
	var count int64
	var updatedStrip *internalModels.Strip
	var err error
	if store, ok := s.fieldStore.(interface {
		UpdateHeadingAndGetStrip(context.Context, int32, string, *int32, *int32) (*internalModels.Strip, int64, error)
	}); ok {
		updatedStrip, count, err = store.UpdateHeadingAndGetStrip(ctx, session, callsign, &heading, nil)
	} else {
		count, err = s.fieldStore.UpdateHeading(ctx, session, callsign, &heading, nil)
	}
	if err != nil {
		return err
	}
	if count != 1 {
		slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "SetHeading"))
		return nil
	}
	if publisher, ok := s.publisher.(interface {
		SendSetHeadingEventWithStrip(int32, string, int32, *internalModels.Strip)
	}); ok && updatedStrip != nil {
		publisher.SendSetHeadingEventWithStrip(session, callsign, heading, updatedStrip)
		return nil
	}
	s.publisher.SendSetHeadingEvent(session, callsign, heading)
	shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	return nil
}

// UpdateGroundState updates the ground state for a strip, recomputes the bay, and moves
// the strip if the bay changed.
func (s *StripService) UpdateGroundState(ctx context.Context, session int32, callsign string, groundState string, airport string) error {
	existingStrip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "GroundState"))
			return nil
		}
		return err
	}

	if existingStrip.State != nil && *existingStrip.State == groundState {
		return s.releaseDepartureStandOnPush(ctx, session, existingStrip, groundState, airport)
	}

	if groundState == euroscope.GroundStatePush && existingStrip.Bay != shared.BAY_PUSH && strings.EqualFold(existingStrip.Origin, airport) {
		// EuroScope reports a push already initiated by the controller. Accept
		// the observation without applying the FlightStrips TSAT action gate.
		ctx = withValidatedPushback(ctx, session, callsign)
	}

	if existingStrip.BoardState != nil {
		defer shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}

	decision, err := s.observeWorkflow(ctx, session, airport, existingStrip, airportworkflow.Observation{Kind: airportworkflow.GroundState, GroundState: groundState}, s.isGndOnline(ctx, session))
	if err != nil {
		return err
	}
	if decision.Ignore {
		return nil
	}
	if decision.Bay == nil {
		return errors.New("ground-state workflow omitted bay")
	}
	bay := *decision.Bay

	initialPushbackTiming := snapshotPushbackTransitionTiming(existingStrip)
	previousBay := existingStrip.Bay
	rows, err := s.fieldStore.UpdateGroundState(ctx, session, callsign, &groundState, bay, nil)
	if err != nil {
		return err
	}
	if rows == 1 && previousBay != shared.BAY_PUSH && bay == shared.BAY_PUSH {
		logPushbackTransition(ctx, session, callsign, "euroscope", previousBay, initialPushbackTiming, existingStrip)
		ctx = context.WithValue(ctx, pushbackTransitionLoggedContextKey{}, true)
	}
	if existingStrip.Bay != bay {
		if err := s.MoveToBay(ctx, session, callsign, bay, true); err != nil {
			return err
		}
	}

	if s.cdmService != nil {
		if err := s.cdmService.SyncAsatForGroundState(ctx, session, callsign, groundState); err != nil {
			return err
		}
	}
	if err := s.releaseDepartureStandOnPush(ctx, session, existingStrip, groundState, airport); err != nil {
		return err
	}

	return nil
}

// UpdateClearedFlag updates the cleared flag for a strip, recomputes the bay,
// triggers auto-assumption if cleared, and moves the strip if the bay changed.
func (s *StripService) UpdateClearedFlag(ctx context.Context, session int32, callsign string, cleared bool) error {
	existingStrip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "FlightStripOnline"))
			return nil
		}
		return err
	}

	// A cleared flag received from EuroScope is authoritative voice/manual
	// clearance. Clear any pending or failed PDC state before moving the strip so
	// the cleared bay cannot retain a misleading PDC background or keep waiting
	// for a pilot acknowledgement. Preserve only an already-confirmed PDC exchange.
	if existingStrip.BoardState != nil {
		defer shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}

	decision, err := s.observeWorkflow(ctx, session, "", existingStrip, airportworkflow.Observation{Kind: airportworkflow.ClearedFlag, Cleared: cleared}, false)
	if err != nil {
		return err
	}
	if decision.ConfirmVoiceClearance {
		pdcService := s.getPdcService()
		if pdcService == nil {
			return errors.New("PDC service not available")
		}
		if err := pdcService.ConfirmVoiceClearance(ctx, callsign, session); err != nil {
			return err
		}
	}

	if decision.Ignore {
		return nil
	}

	if decision.Bay == nil {
		return errors.New("cleared-flag workflow omitted bay")
	}
	bay := *decision.Bay

	if decision.ReconciledCLD != nil && existingStrip.BoardState != nil {
		if err := s.reconcileCLDMark(ctx, session, existingStrip, cleared, decision.ReconciledClearedPoint); err != nil {
			return err
		}
	} else if _, err = s.fieldStore.UpdateClearedFlag(ctx, session, callsign, cleared, bay, nil); err != nil {
		return err
	}

	if cleared {
		// Skip auto-assume if PDC clearance is pending pilot WILCO (strip is in CLEARED pdc state)
		if decision.AutoAssume {
			if err := s.AutoAssumeForClearedStrip(ctx, session, callsign); err != nil {
				slog.ErrorContext(ctx, "Failed to auto-assume cleared strip from EuroScope", slog.Any("error", err))
			}
		}
	}

	if existingStrip.Bay != bay {
		if err := s.MoveToBay(ctx, session, callsign, bay, true); err != nil {
			return err
		}
	}
	if cleared {
		return s.adjustTobtForClearance(ctx, session, callsign)
	}
	return nil
}

func (s *StripService) adjustTobtForClearance(ctx context.Context, session int32, callsign string) error {
	if service, ok := s.cdmService.(interface {
		HandleClearanceTobt(context.Context, int32, string) error
	}); ok {
		return service.HandleClearanceTobt(ctx, session, callsign)
	}
	return nil
}

func shouldConfirmVoiceClearanceForEuroscopeClear(strip *internalModels.Strip, cleared bool) bool {
	if !cleared || strip == nil {
		return false
	}

	switch strip.PdcState {
	case "", internalModels.PdcStateNone, "CONFIRMED":
		return false
	default:
		return true
	}
}

// UpdateStand updates the stand for a strip, notifies the frontend, and triggers route recalculation.
func (s *StripService) UpdateStand(ctx context.Context, session int32, callsign string, stand string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	ignore, err := s.shouldIgnoreRemoteDepartureStand(ctx, session, strip)
	if err != nil {
		return err
	}
	if ignore {
		slog.DebugContext(ctx, "Ignoring EuroScope stand update for departure outside its origin airport",
			slog.Int("session", int(session)),
			slog.String("callsign", callsign),
			slog.String("origin", strip.Origin),
			slog.String("destination", strip.Destination),
			slog.String("received_stand", stand))
		return nil
	}

	count, err := s.fieldStore.UpdateStand(ctx, session, callsign, &stand, nil)
	if err != nil {
		return err
	}
	if count != 1 {
		slog.DebugContext(ctx, "Stand update skipped: strip not found or stand already set to same value", slog.String("callsign", callsign))
		return nil
	}
	s.publisher.SendStandEvent(session, callsign, stand)

	if shouldResetStartReqOnStandChange(strip.Bay, strip.Stand, &stand) {
		if err := s.setStartReqState(ctx, session, callsign, false, true, strip); err != nil {
			return err
		}
	}

	if routeRecalculator := s.getRouteRecalculator(); routeRecalculator != nil {
		if err := routeRecalculator.UpdateRouteForStripContext(ctx, callsign, session, true); err != nil {
			slog.ErrorContext(ctx, "Error updating route after stand assignment", slog.String("callsign", callsign), slog.Any("error", err))
		}
	}
	if err := s.reevaluateStripValidationPrecedence(ctx, session, callsign, true, false); err != nil {
		return err
	}
	return nil
}

func (s *StripService) shouldIgnoreRemoteDepartureStand(ctx context.Context, sessionID int32, strip *internalModels.Strip) (bool, error) {
	if strip == nil || s.sessionRepo == nil {
		return false, nil
	}

	session, err := s.sessionRepo.GetByID(ctx, sessionID)
	shared.AddDBOperations(ctx, 1)
	if err != nil {
		return false, err
	}
	if session == nil || !strings.EqualFold(strings.TrimSpace(strip.Origin), strings.TrimSpace(session.Airport)) ||
		strings.EqualFold(strings.TrimSpace(strip.Destination), strings.TrimSpace(session.Airport)) {
		return false, nil
	}
	if strip.Bay == shared.BAY_AIRBORNE || strip.Bay == shared.BAY_HIDDEN_DEP {
		return true, nil
	}
	if strip.PositionLatitude == nil || strip.PositionLongitude == nil ||
		(*strip.PositionLatitude == 0 && *strip.PositionLongitude == 0) {
		return false, nil
	}

	airportLatitude, airportLongitude := config.GetAirportCoordinates()
	return shared.GetDistance(*strip.PositionLatitude, *strip.PositionLongitude, airportLatitude, airportLongitude) > shared.RelevantDistance, nil
}

// notifyStripUpdate broadcasts a strip_update to frontend clients.
func (s *StripService) notifyStripUpdate(ctx context.Context, session int32, callsign string) {
	if s.publisher == nil {
		return
	}
	shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
}

// UpdateClearedFlagForMove handles the frontend "move to cleared/not-cleared bay" action.
// It updates the cleared flag and bay in the DB, triggers auto-assumption, and notifies EuroScope.
func (s *StripService) UpdateClearedFlagForMove(ctx context.Context, session int32, callsign string, isCleared bool, bay string, cid string) error {
	return s.applyClearedFlagForMove(ctx, session, callsign, isCleared, bay, bay == shared.BAY_NOT_CLEARED, cid, false)
}

// ConfirmPdcClearance marks a strip cleared as part of pilot confirmation.
// EuroScope notification is handled by the PDC service so it can send the
// confirmed state before the cleared flag.
func (s *StripService) ConfirmPdcClearance(ctx context.Context, session int32, callsign string, bay string, cid string) error {
	return s.applyClearedFlagForMoveWithOptions(ctx, session, callsign, true, bay, false, cid, false, false)
}

func (s *StripService) applyClearedFlagForMove(ctx context.Context, session int32, callsign string, isCleared bool, persistedBay string, clearOwnerForNotCleared bool, cid string, forceEuroscopeNotification bool) error {
	return s.applyClearedFlagForMoveWithOptions(ctx, session, callsign, isCleared, persistedBay, clearOwnerForNotCleared, cid, forceEuroscopeNotification, true)
}

func (s *StripService) applyClearedFlagForMoveWithOptions(ctx context.Context, session int32, callsign string, isCleared bool, persistedBay string, clearOwnerForNotCleared bool, cid string, forceEuroscopeNotification bool, autoAssumeOnClear bool) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	count, err := s.fieldStore.UpdateClearedFlag(ctx, session, callsign, isCleared, persistedBay, nil)
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("failed to update strip cleared flag")
	}

	if !isCleared && clearOwnerForNotCleared {
		if err := s.clearOwnerForNotCleared(ctx, session, callsign); err != nil {
			return err
		}
	}

	// Only trigger side-effects when the cleared flag actually changed value.
	if strip.Cleared != isCleared {
		if isCleared {
			if autoAssumeOnClear {
				if err := s.AutoAssumeForClearedStripByCid(ctx, session, callsign, cid); err != nil {
					slog.ErrorContext(ctx, "Failed to auto-assume cleared strip", slog.Any("error", err))
				}
			}
		}
	}
	if (strip.Cleared != isCleared || forceEuroscopeNotification) && s.esCommander != nil {
		if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.ClearedFlagEvent{Callsign: callsign, Cleared: isCleared}, func() { s.esCommander.SendClearedFlag(session, cid, callsign, isCleared) }); dispatchErr != nil {
			return dispatchErr
		}
	}
	return nil
}

// UpdateGroundStateForMove handles the frontend "move to general bay" action.
// It computes the new ground state, updates the DB, and notifies EuroScope.
func (s *StripService) UpdateGroundStateForMove(ctx context.Context, session int32, callsign string, bay string, cid string, airport string) error {
	var authorityErr error
	ctx, authorityErr = shared.EnsureHumanCommand(ctx, s.esCommander, session, cid)
	if authorityErr != nil {
		return authorityErr
	}
	if bay == shared.BAY_PUSH {
		strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
		if err != nil {
			return err
		}
		if strip.Bay != shared.BAY_PUSH && strings.EqualFold(strip.Origin, airport) {
			owner := ""
			if strip.Owner != nil {
				owner = *strip.Owner
			}
			if err := s.validatePushbackTiming(ctx, session, strip, owner); err != nil {
				return err
			}
		}
	}
	state, err := s.updateGroundStateForMoveWithOptions(ctx, session, callsign, bay, cid, airport, bay, true)
	if err != nil {
		return err
	}
	s.syncAsatForGroundStateBestEffort(ctx, session, callsign, state)
	return nil
}

func (s *StripService) updateGroundStateForMoveWithOptions(ctx context.Context, session int32, callsign string, targetBay string, cid string, airport string, persistedBay string, reevaluate bool) (*string, error) {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return nil, err
	}

	if strip.StartReq && shouldResetStartReqOnMove(strip.Bay, targetBay) {
		if err := s.setStartReqState(ctx, session, callsign, false, false, strip); err != nil {
			return nil, err
		}
	}

	state := strip.State
	intended, supplied := ctx.Value(workflowGroundStateKey{}).(*string)
	if !supplied {
		bound, err := s.workflowFor(ctx, session, airport)
		if err != nil {
			return nil, err
		}
		decision, err := bound.Action(airportworkflow.Context{Session: session, Source: airportworkflow.HumanSource, Strip: workflowSnapshot(strip)}, "strip.state-for-move", airportworkflow.Move{Bay: targetBay})
		if err != nil {
			return nil, err
		}
		intended = decision.GroundState
	}
	if intended != nil {
		state = intended
	}

	var expected *int32
	if revision, ok := ctx.Value(workflowRevisionKey{}).(WorkflowRevision); ok {
		expected = &revision.Version
	}
	count, err := s.fieldStore.UpdateGroundState(ctx, session, callsign, state, persistedBay, expected)
	if err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, errors.New("failed to update strip bay/ground state")
	}
	if state != nil {
		if err := s.releaseDepartureStandOnPush(ctx, session, strip, *state, airport); err != nil {
			return nil, err
		}
	}

	if state != strip.State && state != nil && s.esCommander != nil {
		if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.GroundStateEvent{Callsign: callsign, GroundState: *state}, func() { s.esCommander.SendGroundState(session, cid, callsign, *state) }); dispatchErr != nil {
			return nil, dispatchErr
		}
	}

	// Moving backward out of a runway-cleared bay must clear the runway status so the next runway
	// action behaves like a fresh clearance instead of a confirmation.
	if strip.RunwayCleared && shouldResetRunwayClearanceOnMove(strip.Bay, targetBay) {
		if _, err := s.fieldStore.ResetRunwayClearance(ctx, session, callsign); err != nil {
			return nil, err
		}
		shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}

	if reevaluate {
		if err := s.reevaluateStripValidationPrecedence(ctx, session, callsign, true, true); err != nil {
			return nil, err
		}
	}

	return state, nil
}

func (s *StripService) syncAsatForGroundStateBestEffort(ctx context.Context, session int32, callsign string, state *string) {
	if state == nil || s.cdmService == nil {
		return
	}
	if err := s.cdmService.SyncAsatForGroundState(ctx, session, callsign, *state); err != nil {
		slog.WarnContext(ctx, "Failed to synchronize ASAT after strip move",
			slog.Int("session", int(session)),
			slog.String("callsign", callsign),
			slog.String("ground_state", *state),
			slog.Any("error", err),
		)
	}
}

// UpdateReleasePoint updates the release point for a strip and broadcasts to all frontend clients.
func (s *StripService) UpdateReleasePoint(ctx context.Context, session int32, callsign string, releasePoint string) error {
	affected, err := s.fieldStore.UpdateReleasePoint(ctx, session, callsign, &releasePoint)
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("failed to update release point")
	}
	s.publisher.Broadcast(session, frontend.ReleasePointEvent{
		Callsign:     callsign,
		ReleasePoint: releasePoint,
	})
	return s.reevaluateTaxiwayTypeAndCtotValidation(ctx, session, callsign, true, true)
}

func (s *StripService) UpdateStartReq(ctx context.Context, session int32, callsign string, startReq bool) error {
	return s.setStartReqState(ctx, session, callsign, startReq, true, nil)
}

// ApplyReleasePoint updates the release point with ownership enforcement and broadcasts.
// Non-owners may overwrite an existing value (marks the cell yellow for both controllers).
// Non-owners setting a value on a strip that has none are rejected.
func (s *StripService) ApplyReleasePoint(ctx context.Context, session int32, callsign string, releasePoint string, clientPosition string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	isOwner := strip.Owner == nil || *strip.Owner == "" || *strip.Owner == clientPosition
	unexpectedChange := false

	if !isOwner {
		hasExisting := strip.ReleasePoint != nil && *strip.ReleasePoint != ""
		if hasExisting && *strip.ReleasePoint != releasePoint {
			// Non-owner overwriting existing value — allow, mark as unexpected change.
			if err := s.fieldStore.AppendUnexpectedChangeField(ctx, session, callsign, "release_point"); err != nil {
				return err
			}
			unexpectedChange = true
		} else if !hasExisting {
			// Non-owner setting a value that didn't exist — reject.
			return shared.RejectAction("cannot modify holding point on unowned strip")
		}
		// Non-owner setting same value as existing — silently allow.
	}

	if err := s.UpdateReleasePoint(ctx, session, callsign, releasePoint); err != nil {
		return err
	}

	if unexpectedChange {
		shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	}
	return nil
}

// UpdateMarked updates the marked flag for a strip and broadcasts to all frontend clients.
func (s *StripService) UpdateMarked(ctx context.Context, session int32, callsign string, marked bool) error {
	affected, err := s.fieldStore.UpdateMarked(ctx, session, callsign, marked, nil)
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("failed to update marked flag")
	}
	s.publisher.Broadcast(session, frontend.MarkedEvent{
		Callsign: callsign,
		Marked:   marked,
	})
	return nil
}
