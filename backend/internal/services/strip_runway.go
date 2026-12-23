package services

import (
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/models"
	"context"
	"errors"
	"log/slog"
	"slices"
)

func validationAllowsRunwayClearance(strip *internalModels.Strip) bool {
	return strip != nil && strip.ValidationStatus != nil && strip.ValidationStatus.Active && isLandingClearanceValidation(strip.ValidationStatus)
}

// RunwayClearance marks a strip as runway-cleared, moving it from TAXI_LWR to DEPART (if applicable),
// then broadcasts the full updated strip to all clients in the session.
// For departures from this airport in TAXI_LWR or DEPART bay, the ground state is set to 'DEPA'
// and sent to EuroScope.
func (s *StripService) RunwayClearance(ctx context.Context, session int32, callsign string, cid string, airport string) error {
	var authorityErr error
	ctx, authorityErr = shared.EnsureHumanCommand(ctx, s.esCommander, session, cid)
	if authorityErr != nil {
		return authorityErr
	}
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip.IsValidationLocked() && !validationAllowsRunwayClearance(strip) {
		return errors.New("strip is locked by an active validation")
	}

	if updater, ok := s.fieldStore.(interface {
		UpdateRunwayClearanceAtEndOfBay(context.Context, int32, string, int32) (int64, error)
	}); ok {
		n, err := updater.UpdateRunwayClearanceAtEndOfBay(ctx, session, callsign, InitialOrderSpacing)
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("failed to update runway clearance")
		}
	} else {
		targetBay := shared.RunwayClearanceTargetBay(strip.Bay)
		var targetSequence *int32
		if targetBay != strip.Bay {
			sequence, err := s.nextSequenceAtEndOfBay(ctx, session, targetBay)
			if err != nil {
				return err
			}
			targetSequence = &sequence
		}

		affected, err := s.fieldStore.UpdateRunwayClearance(ctx, session, callsign)
		if err != nil {
			return err
		}
		if affected != 1 {
			return errors.New("failed to update runway clearance")
		}
		if targetSequence != nil {
			if err := s.updateStripSequence(ctx, session, callsign, *targetSequence, targetBay, false); err != nil {
				return err
			}
		}
		if strip.Bay == shared.BAY_FINAL {
			if _, err := s.updateRwyArrClearanceOnMove(ctx, session, callsign, strip.Bay, shared.BAY_RWY_ARR, strip.RunwayCleared); err != nil {
				return err
			}
		}
	}
	// For departures moving to or already at rwy-dep, set state to DEPA and notify ES.
	isAtOrMovingToDepart := strip.Bay == shared.BAY_DEPART || strip.Bay == shared.BAY_TAXI_LWR
	if isAtOrMovingToDepart && strip.Origin == airport {
		state := euroscope.GroundStateDepart
		if _, err := s.fieldStore.UpdateGroundState(ctx, session, callsign, &state, shared.BAY_DEPART, nil); err != nil {
			return err
		}
		if service, ok := s.cdmService.(interface {
			RecordTakeoffClearanceAtot(context.Context, int32, string) error
		}); ok {
			if err := service.RecordTakeoffClearanceAtot(ctx, session, callsign); err != nil {
				return err
			}
		}
		if s.esCommander != nil {
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.GroundStateEvent{Callsign: callsign, GroundState: state}, func() { s.esCommander.SendGroundState(session, cid, callsign, state) }); dispatchErr != nil {
				return dispatchErr
			}
		}
	}

	if err := s.ReevaluateLandingClearanceValidationsForSession(ctx, session, true, false); err != nil {
		return err
	}

	shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	return nil
}

// RunwayConfirmation marks a cleared strip as runway-confirmed (green) and broadcasts the update.
// In RWY ARR this also restores a previously removed landing clearance.
func (s *StripService) RunwayConfirmation(ctx context.Context, session int32, callsign string, clientPosition string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}
	var affected int64
	if strip.Bay == shared.BAY_RWY_ARR {
		if strip.Owner == nil || *strip.Owner != clientPosition {
			return errors.New("not authorized: runway confirmation requires strip ownership")
		}
		affected, err = s.fieldStore.UpdateArrivalRunwayConfirmation(ctx, session, callsign)
	} else {
		affected, err = s.fieldStore.UpdateRunwayConfirmation(ctx, session, callsign)
	}
	if err != nil {
		return err
	}
	if affected > 1 {
		return errors.New("failed to update runway confirmation")
	}
	// A conflict or stale bay leaves the strip unchanged. Publish its
	// persisted state to the requesting controller in either case.
	shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	return nil
}

func (s *StripService) ResetRunwayClearance(ctx context.Context, session int32, callsign string, clientPosition string) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	if strip.Bay != shared.BAY_RWY_ARR {
		return errors.New("runway clearance can only be reset in RWY ARR")
	}
	if strip.Owner == nil || *strip.Owner != clientPosition {
		return errors.New("not authorized: runway clearance reset requires strip ownership")
	}
	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}

	affected, err := s.fieldStore.ResetRunwayClearance(ctx, session, callsign)
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("failed to reset runway clearance")
	}
	shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
	return nil
}

// PropagateRunwayChange updates the runway on strips that had an auto-assigned runway
// matching the old active runways.
func (s *StripService) PropagateRunwayChange(ctx context.Context, session int32, airport string, oldRunways models.ActiveRunways, newRunways models.ActiveRunways) error {
	strips, err := s.stripReader.List(ctx, session)
	if err != nil {
		return err
	}

	for _, strip := range strips {
		if strip.Runway == nil || *strip.Runway == "" {
			continue
		}
		currentRunway := *strip.Runway
		isArrival := strip.Destination == airport

		var oldList []string
		var newList []string
		if isArrival {
			oldList = oldRunways.ArrivalRunways
			newList = newRunways.ArrivalRunways
		} else {
			oldList = oldRunways.DepartureRunways
			newList = newRunways.DepartureRunways
		}

		if !slices.Contains(oldList, currentRunway) {
			continue
		}
		if len(newList) == 0 {
			continue
		}

		// Several arrival runways can be active at once. Keep an arrival on its
		// assigned runway while that runway is still in use.
		if isArrival && slices.Contains(newList, currentRunway) {
			continue
		}

		newRunway := newList[0]
		if newRunway == currentRunway {
			continue
		}

		affected, err := s.fieldStore.UpdateRunway(ctx, session, strip.Callsign, &newRunway, nil)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to update auto-assigned runway on strip",
				slog.String("callsign", strip.Callsign),
				slog.String("old_runway", currentRunway),
				slog.String("new_runway", newRunway),
				slog.Any("error", err))
			continue
		}
		if affected == 0 {
			continue
		}
		if shared.IsRunwayBay(strip.Bay) {
			shared.PublishStripUpdate(ctx, s.publisher, session, strip.Callsign)
		}

		if err := s.ReevaluatePdcInvalidValidation(ctx, session, strip.Callsign, true, false); err != nil {
			return err
		}
		if err := s.reevaluateDepartureValidation(ctx, session, strip.Callsign, true, false); err != nil {
			return err
		}
	}
	return nil
}
