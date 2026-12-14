package services

import (
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

func isMissedApproachReturn(fromPosition string, assumingPosition string) bool {
	fromPos, fromErr := config.GetPositionBasedOnFrequency(fromPosition)
	assumingPos, assumingErr := config.GetPositionBasedOnFrequency(assumingPosition)
	return fromErr == nil && assumingErr == nil && fromPos.Section == "TWR" && assumingPos.Section == "APP"
}

// MissedApproach leaves the configured APP as recipient if nobody is online.
// A configured alternative may subsequently take the tag in EuroScope.
func (s *StripService) isMissedApproachFallbackTracker(ctx context.Context, session int32, strip *internalModels.Strip, coord *internalModels.Coordination, tracker *internalModels.Controller) (bool, error) {
	if coord.FromEs || coord.IsTagRequest || strip.Bay != shared.BAY_AIRBORNE ||
		strip.Owner == nil || *strip.Owner != coord.FromPosition || !shared.IsOperationalController(tracker) ||
		!isMissedApproachReturn(coord.FromPosition, coord.ToPosition) {
		return false, nil
	}
	primary, err := config.GetPositionBasedOnFrequency(coord.ToPosition)
	if err != nil {
		return false, nil
	}
	actual, err := config.GetPositionBasedOnFrequency(tracker.Position)
	if err != nil || !slices.Contains(config.GetMissedApproachFallback(primary.Name), actual.Name) {
		return false, nil
	}
	sess, err := s.getCachedSession(ctx, session)
	if err != nil || sess == nil || !strings.EqualFold(strings.TrimSpace(strip.Destination), strings.TrimSpace(sess.Airport)) {
		return false, err
	}
	controllers, err := s.controllerRepo.ListBySession(ctx, session)
	if err != nil {
		return false, err
	}
	for _, controller := range controllers {
		if shared.IsOperationalController(controller) && controller.Position == coord.ToPosition {
			return false, nil
		}
	}
	return true, nil
}

// applyMissedApproachOwnerFix cleans up owners after a missed-approach assume:
//   - removes towerPosition from PreviousOwners (TWR should become next controller again)
//   - recalculates NextOwners via UpdateRouteForStrip
func (s *StripService) applyMissedApproachOwnerFix(ctx context.Context, session int32, callsign string, assumingPosition string, towerPosition string) {
	updated, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		slog.WarnContext(ctx, "missed approach owner fix: failed to re-fetch strip", slog.String("callsign", callsign), slog.Any("error", err))
		return
	}

	cleanedPrev := slices.DeleteFunc(slices.Clone(updated.PreviousOwners), func(p string) bool {
		return p == towerPosition
	})
	if len(cleanedPrev) != len(updated.PreviousOwners) {
		if setErr := s.ownerStore.SetPreviousOwners(ctx, session, callsign, cleanedPrev); setErr != nil {
			slog.WarnContext(ctx, "missed approach owner fix: failed to clear TWR from previous owners", slog.String("callsign", callsign), slog.Any("error", setErr))
		} else {
			s.publisher.SendOwnersUpdate(session, callsign, assumingPosition, updated.NextOwners, cleanedPrev, nil)
		}
	}

	if routeRecalculator := s.getRouteRecalculator(); routeRecalculator != nil {
		_ = routeRecalculator.UpdateRouteForStrip(callsign, session, true)
	}
}

// MissedApproach handles the frontend "missed approach" action for an aircraft on final.
// The requesting controller must own the strip, which must be in FINAL or RWY_ARR.
// The strip is moved to AIRBORNE and a coordination transfer is initiated to the
// approach controller configured for the active arrival runway.
func (s *StripService) MissedApproach(ctx context.Context, session int32, callsign string, position string) error {
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}

	if strip.Bay != shared.BAY_FINAL && strip.Bay != shared.BAY_RWY_ARR {
		return errors.New("missed approach: strip is not in FINAL or RWY_ARR bay")
	}

	if strip.Owner == nil || *strip.Owner == "" || *strip.Owner != position {
		return errors.New("missed approach: strip is not owned by you")
	}

	if s.publisher == nil {
		return errors.New("missed approach: frontend hub not configured")
	}
	sessionRepo := s.getSessionRepository()
	if sessionRepo == nil {
		return errors.New("missed approach: session reader not configured")
	}

	// Get the active arrival runway from the session.
	sessionObj, err := sessionRepo.GetByID(ctx, session)
	if err != nil {
		return fmt.Errorf("missed approach: failed to get session: %w", err)
	}

	// Find the first configured arrival runway that has a handover mapping.
	toPositionName := ""
	for _, runway := range sessionObj.ActiveRunways.ArrivalRunways {
		if pos, ok := config.GetMissedApproachHandoverPosition(runway); ok {
			toPositionName = pos
			break
		}
	}
	if toPositionName == "" {
		return errors.New("missed approach: no approach controller configured for the active arrival runway")
	}

	controllerRepo := s.getControllerRepository()
	if controllerRepo == nil {
		return errors.New("missed approach: controller reader not configured")
	}
	coordRepo := s.getCoordinationRepository()
	if coordRepo == nil {
		return errors.New("missed approach: coordination store not configured")
	}

	// Convert the configured position name to its frequency.
	posConfig, configErr := config.GetPositionByName(toPositionName)
	if configErr != nil {
		return fmt.Errorf("missed approach: approach controller %q not found in config: %w", toPositionName, configErr)
	}
	configuredFrequency := posConfig.Frequency

	// Look up staffed controllers to resolve the handover target.
	controllers, err := controllerRepo.ListBySession(ctx, session)
	if err != nil {
		return fmt.Errorf("missed approach: failed to list controllers: %w", err)
	}

	// Build a quick lookup: frequency → controller.
	controllerByFreq := make(map[string]*internalModels.Controller, len(controllers))
	for _, c := range controllers {
		if shared.IsOperationalController(c) {
			controllerByFreq[c.Position] = c
		}
	}

	var ownerCid *string
	toPosition := configuredFrequency
	var targetCallsign string

	// Find the strip owner's CID.
	if c, ok := controllerByFreq[position]; ok && c.Cid != nil && *c.Cid != "" {
		ownerCid = c.Cid
	}

	// Prefer the runway's configured approach position, then try its fallback list.
	if c, ok := controllerByFreq[configuredFrequency]; ok {
		targetCallsign = c.Callsign
	} else {
		for _, posName := range config.GetMissedApproachFallback(toPositionName) {
			p, posErr := config.GetPositionByName(posName)
			if posErr != nil {
				continue
			}
			if c, ok := controllerByFreq[p.Frequency]; ok {
				targetCallsign = c.Callsign
				toPosition = p.Frequency
				slog.InfoContext(ctx, "missed approach: using configured fallback controller",
					slog.String("callsign", callsign),
					slog.String("configured_position", toPositionName),
					slog.String("fallback_position_name", posName),
					slog.String("fallback_callsign", targetCallsign),
				)
				break
			}
		}
	}

	// Move strip to AIRBORNE, keeping the current owner.
	if err := s.MoveToBay(ctx, session, callsign, shared.BAY_AIRBORNE, true); err != nil {
		return fmt.Errorf("missed approach: failed to move strip to AIRBORNE: %w", err)
	}

	// Create the coordination record and notify frontends.
	coord := &internalModels.Coordination{
		Session:      session,
		StripID:      strip.ID,
		FromPosition: position,
		ToPosition:   toPosition,
	}
	if err := coordRepo.Create(ctx, coord); err != nil {
		return fmt.Errorf("missed approach: failed to create coordination record: %w", err)
	}
	s.publisher.SendCoordinationTransfer(session, callsign, position, toPosition)

	// Send ES coordination handover to the TWR controller's ES client.
	if s.esCommander != nil && ownerCid != nil && targetCallsign != "" {
		slog.InfoContext(ctx, "missed approach: sending ES coordination handover",
			slog.String("callsign", callsign),
			slog.String("owner_cid", *ownerCid),
			slog.String("target_callsign", targetCallsign),
		)
		if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.CoordinationHandoverEvent{Callsign: callsign, TargetCallsign: targetCallsign}, func() { s.esCommander.SendCoordinationHandover(session, *ownerCid, callsign, targetCallsign) }); dispatchErr != nil {
			return dispatchErr
		}
	} else {
		slog.WarnContext(ctx, "missed approach: ES handover skipped",
			slog.String("callsign", callsign),
			slog.Bool("euroscope_hub_present", s.esCommander != nil),
			slog.Bool("owner_cid_found", ownerCid != nil),
			slog.String("target_callsign", targetCallsign),
		)
	}

	return nil
}
