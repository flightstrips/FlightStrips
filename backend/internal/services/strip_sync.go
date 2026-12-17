package services

import (
	"FlightStrips/internal/airportworkflow"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/helpers"
	"FlightStrips/pkg/models"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var errWorkflowNotAdmitted = errors.New("workflow declined admission")

// errStripSyncSuperseded reports that a full-sync write lost to a replacement
// strip. The replacement is already observed, so SyncStrip must not reconcile
// visibility from the superseded EuroScope payload.
var errStripSyncSuperseded = errors.New("full-sync write superseded by a replacement strip")

// SyncStrip creates or updates a strip from an EuroScope sync/strip-update event.
// The strip parameter must be of type euroscope.Strip.
func (s *StripService) SyncStrip(ctx context.Context, session int32, cid string, strip interface{}, airport string) error {
	_, err := s.SyncStripAdmission(ctx, session, cid, strip, airport)
	return err
}

// SyncStripAdmission is SyncStrip that also reports whether the airport
// workflow admitted the strip. A declined strip is not on the board, so the
// caller must re-evaluate the next update even if only its position changed.
func (s *StripService) SyncStripAdmission(ctx context.Context, session int32, cid string, strip interface{}, airport string) (bool, error) {
	esStrip, ok := strip.(euroscope.Strip)
	if !ok {
		return false, fmt.Errorf("SyncStrip: unexpected strip type %T", strip)
	}
	err := s.syncAdmittedStrip(ctx, session, cid, esStrip, airport)
	if errors.Is(err, errWorkflowNotAdmitted) {
		return false, nil
	}
	return err == nil, err
}

func (s *StripService) syncAdmittedStrip(ctx context.Context, session int32, cid string, esStrip euroscope.Strip, airport string) error {
	firstEuroscopeObservation := true
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		if existing := syncState.ExistingStrips[esStrip.Callsign]; existing != nil {
			firstEuroscopeObservation = existing.EuroscopeSeenAt == nil
		}
	} else if existing, found, _ := s.getCachedStrip(ctx, session, esStrip.Callsign); found && existing != nil {
		firstEuroscopeObservation = existing.EuroscopeSeenAt == nil
	}
	superseded := false
	if err := s.syncEuroscopeStrip(ctx, session, cid, esStrip, airport); err != nil {
		if errors.Is(err, errWorkflowNotAdmitted) {
			return err
		}
		if !errors.Is(err, errStripSyncSuperseded) {
			return err
		}
		superseded = true
	}
	if err := s.initializeStripBoardState(ctx, session, airport, esStrip.Callsign); err != nil {
		return err
	}
	if sourceStore, ok := s.lifecycleStore.(interface {
		MarkEuroscopeSeen(context.Context, int32, string) error
	}); ok {
		if err := sourceStore.MarkEuroscopeSeen(ctx, session, esStrip.Callsign); err != nil {
			return err
		}
		// The first update may have been withheld by the frontend until the
		// EuroScope marker was persisted. Publish it now, or defer it to the
		// full-sync finalizer so an otherwise unchanged strip becomes visible.
		if firstEuroscopeObservation {
			if syncState := shared.GetSyncState(ctx); syncState != nil {
				syncState.MarkStripUpdate(esStrip.Callsign)
			} else if s.publisher != nil {
				shared.PublishStripUpdate(ctx, s.publisher, session, esStrip.Callsign)
			}
		}
	}
	if esStrip.Position != nil && !superseded {
		return s.reconcileStripVisibility(ctx, session, airport, esStrip.Callsign, airportworkflow.Observation{Kind: airportworkflow.FullFlight, Origin: esStrip.Origin, Destination: esStrip.Destination, Latitude: esStrip.Position.Lat, Longitude: esStrip.Position.Lon, Altitude: esStrip.Position.Altitude})
	}
	return nil
}

type syncRouteComputer interface {
	ComputeNextOwnersForStripContext(ctx context.Context, strip *internalModels.Strip, sessionId int32) ([]string, bool, error)
}

func (s *StripService) syncEuroscopeStrip(ctx context.Context, session int32, cid string, strip euroscope.Strip, airport string) error {
	positionLatitude := strip.GetPosition().GetLat()
	positionLongitude := strip.GetPosition().GetLon()
	positionAltitude := strip.GetPosition().GetAltitude()
	routeRecalculator := s.getRouteRecalculator()
	routeComputer := s.getRouteComputer()

	syncState := shared.GetSyncState(ctx)

	// Fetch the session so we can read ActiveRunways for runway auto-assignment.
	sessionObj := (*internalModels.Session)(nil)
	if syncState != nil {
		sessionObj = syncState.Session
	}
	if sessionObj == nil {
		var err error
		sessionObj, err = s.getCachedSession(ctx, session)
		if err != nil {
			return err
		}
	}

	var (
		existingStrip *internalModels.Strip
		err           error
		ok            bool
	)
	if syncState != nil && syncState.ExistingStrips != nil {
		existingStrip, ok = syncState.ExistingStrips[strip.Callsign]
		if !ok {
			err = pgx.ErrNoRows
		}
	} else {
		existingStrip, ok, err = s.getCachedStrip(ctx, session, strip.Callsign)
		if !ok {
			err = pgx.ErrNoRows
		}
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	preserveHoldingAltitude := false
	if sender, authenticated := shared.StripSyncController(ctx); authenticated {
		trackingController := strip.TrackingController
		if existingStrip != nil {
			trackingController = existingStrip.TrackingController
		}
		if !shared.IsTrackingController(sender, trackingController) {
			// A master still synchronizes other strip fields, but another
			// controller's snapshot must not replace or clear holding facts.
			strip.HoldSupported = false
			strip.Hold, strip.HoldType, strip.HoldEat = "", "", ""
			if existingStrip != nil && strings.TrimSpace(existingStrip.Hold) != "" && strings.TrimSpace(trackingController) != "" {
				// Keep the level paired with the authoritative hold. A master's
				// snapshot of another controller's aircraft can contain a local
				// stale/unset CFL, even while its other strip fields are current.
				strip.ClearedAltitude = helpers.ValueOrDefault(existingStrip.ClearedAltitude)
				preserveHoldingAltitude = true
			}
		}
	}

	bound, workflowErr := s.workflowFor(ctx, session, airport)
	if workflowErr != nil {
		return workflowErr
	}
	if sessionObj != nil && sessionObj.Airport != "" && sessionObj.Airport != airport {
		return fmt.Errorf("workflow airport/session mismatch")
	}
	lifecycle, workflowErr := bound.Lifecycle(airportworkflow.Context{Session: session, Strip: workflowSnapshot(existingStrip)}, airportworkflow.Lifecycle{Origin: strip.Origin, Destination: strip.Destination, GroundState: strip.GroundState, Cleared: strip.Cleared, Latitude: positionLatitude, Longitude: positionLongitude, Altitude: positionAltitude})
	if workflowErr != nil {
		return workflowErr
	}
	if !lifecycle.Admit {
		return errWorkflowNotAdmitted
	}
	var bay string
	gndOnline := s.isGndOnline(ctx, session)
	if syncState != nil {
		gndOnline = syncState.GndOnline
	}

	decisionStrip := existingStrip
	if lifecycle.Restart {
		decisionStrip = nil
	}
	workflowDecision, workflowErr := s.observeWorkflow(ctx, session, airport, decisionStrip, airportworkflow.Observation{Kind: airportworkflow.FullFlight, Origin: strip.Origin, Destination: strip.Destination, GroundState: strip.GroundState, Cleared: strip.Cleared, Latitude: positionLatitude, Longitude: positionLongitude, Altitude: positionAltitude}, gndOnline)
	if workflowErr != nil {
		return workflowErr
	}
	if workflowDecision.Bay == nil {
		return fmt.Errorf("full-flight workflow omitted bay")
	}
	var validationStrip *internalModels.Strip
	var amanStrip *internalModels.Strip
	createdStrip := false
	routeNeedsUpdate := false
	needsStripBroadcast := false
	needsPdcValidation := false
	squawkMembershipChanged := false
	restartLifecycle := lifecycle.Restart
	correctedEobt := ""
	eobtClamped := false
	observedPushback := false
	initialPushbackTiming := snapshotPushbackTransitionTiming(existingStrip)
	previousBay := ""
	if existingStrip != nil {
		previousBay = existingStrip.Bay
	}

	if errors.Is(err, pgx.ErrNoRows) {
		// Strip doesn't exist, so insert
		bay = *workflowDecision.Bay
		observedPushback = bay == shared.BAY_PUSH && isLocalCdmDeparture(strip.Origin, airport)

		isArrival := strip.Destination == airport
		runwayForStrip := strip.Runway
		if runwayForStrip == "" {
			runwayForStrip = autoAssignRunway(isArrival, sessionObj.ActiveRunways)
		}

		newClearedAlt := strip.ClearedAltitude
		if newClearedAlt == 0 && (bay == shared.BAY_NOT_CLEARED || bound.BoardStatePolicy().Revisioned && strip.Origin == airport && strip.HasFp && strip.FlightRules != "V") {
			if autoCfl, ok := workflowInitialCFL(bound, runwayForStrip); ok {
				newClearedAlt = int32(autoCfl)
			}
		}

		cdmData := internalModels.NewLegacyCdmData(&strip.Eobt, nil, nil, nil, nil, nil, &strip.Eobt, nil)
		if isLocalCdmDeparture(strip.Origin, airport) {
			var normalizedEobt string
			cdmData, normalizedEobt, eobtClamped = s.prepareEuroscopeLogonSync(session, &internalModels.CdmData{}, strip.Eobt, time.Now().UTC())
			if eobtClamped && normalizedEobt != strings.TrimSpace(strip.Eobt) {
				correctedEobt = normalizedEobt
			} else {
				eobtClamped = false
			}
		}

		newStrip := &internalModels.Strip{
			FlightPlanEET:      strip.GetEnrouteDuration(),
			Version:            1,
			Callsign:           strip.Callsign,
			Session:            session,
			Origin:             strip.Origin,
			Destination:        strip.Destination,
			Hold:               strip.Hold,
			HoldType:           strip.HoldType,
			HoldEat:            strip.HoldEat,
			Alternative:        &strip.Alternate,
			Route:              &strip.Route,
			Remarks:            &strip.Remarks,
			Runway:             &runwayForStrip,
			Squawk:             &strip.Squawk,
			AssignedSquawk:     &strip.AssignedSquawk,
			Sid:                &strip.Sid,
			Star:               &strip.Star,
			Cleared:            strip.Cleared,
			State:              &strip.GroundState,
			ClearedAltitude:    &newClearedAlt,
			RequestedAltitude:  &strip.RequestedAltitude,
			Heading:            &strip.Heading,
			AircraftType:       &strip.AircraftType,
			AircraftCategory:   &strip.AircraftCategory,
			PositionLatitude:   &positionLatitude,
			PositionLongitude:  &positionLongitude,
			PositionAltitude:   &positionAltitude,
			Stand:              &strip.Stand,
			Capabilities:       &strip.Capabilities,
			CommunicationType:  &strip.CommunicationType,
			CdmData:            cdmData,
			Bay:                bay,
			TrackingController: strip.TrackingController,
			EngineType:         strip.EngineType,
			SpokenCallsign:     &strip.SpokenCallsign,
			HasFP:              strip.HasFp,
			FlightRules:        strip.FlightRules,
			StartReq:           false,
		}
		if bound.BoardStatePolicy().Revisioned {
			observed := time.Now().UTC()
			newStrip.EuroscopeSeenAt = &observed
			created := s.boardTime()
			newStrip.BoardState = &internalModels.StripBoardState{CreatedAt: &created, Annotations: s.initialBoardAnnotations(bound, strip.Callsign, strip.AircraftType, s.filedEndurance(ctx, session, strip.Callsign, strip.Origin, strip.Destination), models.StripAnnotations{})}
			newStrip.Owner = nil
		}
		validationStrip = newStrip
		amanStrip = newStrip
		amanStrip.FlightPlanEOBT = strip.GetEobt()
		sequence, err := s.nextSequenceForBayEntry(ctx, session, bay, workflowDecision.PlaceAtTop)
		if err != nil {
			return err
		}
		newStrip.Sequence = &sequence
		reg := ParseRegistration(strip.Callsign, strip.Remarks)
		newStrip.Registration = &reg
		if routeComputer != nil {
			nextOwners, handled, err := routeComputer.ComputeNextOwnersForStripContext(ctx, newStrip, session)
			if err != nil {
				return err
			}
			if handled {
				newStrip.NextOwners = nextOwners
				if s.routeDisplayComputer != nil {
					newStrip.NextDisplay, err = s.routeDisplayComputer.ComputeNextDisplayForStripContext(ctx, newStrip, session)
					if err != nil {
						return err
					}
				}
			}
		} else {
			routeNeedsUpdate = true
		}
		if persisted, persistErr := s.persistBayEntry(ctx, newStrip, true, workflowDecision.PlaceAtTop); persisted {
			err = persistErr
		} else {
			err = s.lifecycleStore.Create(ctx, newStrip)
		}
		if err != nil {
			return err
		}
		shared.AddDBOperations(ctx, 1)
		if observedPushback {
			logPushbackTransition(ctx, session, strip.Callsign, "euroscope_sync", previousBay, initialPushbackTiming, newStrip)
		}
		s.cacheStrip(ctx, newStrip)
		if syncState != nil {
			syncState.ChangedStrips++
			if syncState.ExistingStrips != nil {
				syncState.ExistingStrips[strip.Callsign] = newStrip
			}
		}
		if err := s.applyBayChangeEffects(ctx, session, strip.Callsign, "", bay, false); err != nil {
			return err
		}
		slog.DebugContext(ctx, "Inserted strip",
			slog.String("callsign", strip.Callsign),
			slog.String("origin", strip.Origin),
			slog.String("destination", strip.Destination),
			slog.String("bay", bay),
		)
		if newClearedAlt != strip.ClearedAltitude && s.esCommander != nil {
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.ClearedAltitudeEvent{Callsign: strip.Callsign, Altitude: newClearedAlt}, func() { s.esCommander.SendClearedAltitude(session, cid, strip.Callsign, newClearedAlt) }); dispatchErr != nil {
				return dispatchErr
			}
		}
		if bound.WantsDepartureSquawk(departureSquawkRequest(strip.Origin, strip.AssignedSquawk, positionAltitude, bay, decisionStrip, workflowDecision)) && s.esCommander != nil {
			slog.InfoContext(ctx, "Triggering automatic squawk generation",
				slog.Int("session", int(session)),
				slog.String("callsign", strip.Callsign),
				slog.String("trigger", "new_strip"),
			)
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.GenerateSquawkEvent{Callsign: strip.Callsign}, func() { s.esCommander.SendGenerateSquawk(session, "", strip.Callsign) }); dispatchErr != nil {
				return dispatchErr
			}
		}
		createdStrip = true
		needsStripBroadcast = true
		needsPdcValidation = true
	} else {
		// Strip exists, update it
		restartLifecycle = lifecycle.Restart
		if restartLifecycle {
			slog.InfoContext(ctx, "Restarting strip lifecycle for refilled aircraft",
				slog.String("callsign", strip.Callsign),
				slog.String("from_origin", existingStrip.Origin),
				slog.String("from_destination", existingStrip.Destination),
				slog.String("from_bay", existingStrip.Bay),
				slog.String("to_origin", strip.Origin),
				slog.String("to_destination", strip.Destination),
			)
		}

		effectiveGroundState := strip.GroundState
		if workflowDecision.ReconciledGroundState != nil {
			effectiveGroundState = *workflowDecision.ReconciledGroundState
		}
		effectiveCleared := strip.Cleared
		if workflowDecision.ReconciledCleared != nil {
			effectiveCleared = *workflowDecision.ReconciledCleared
		}

		stand := existingStrip.Stand
		if strip.Stand != "" {
			stand = &strip.Stand
		}

		origin := strip.Origin
		if origin == "" {
			origin = existingStrip.Origin
		}

		destination := strip.Destination
		if destination == "" {
			destination = existingStrip.Destination
		}

		var runway *string
		if restartLifecycle {
			runwayForStrip := strip.Runway
			if runwayForStrip == "" {
				isArrivalUpdate := strings.EqualFold(strings.TrimSpace(destination), strings.TrimSpace(airport))
				runwayForStrip = autoAssignRunway(isArrivalUpdate, sessionObj.ActiveRunways)
			}
			runway = &runwayForStrip
			bay = *workflowDecision.Bay
		} else {
			bay = *workflowDecision.Bay
			observedPushback = existingStrip.Bay != shared.BAY_PUSH && bay == shared.BAY_PUSH &&
				isLocalCdmDeparture(origin, airport)

			runway = existingStrip.Runway
			if strip.Runway != "" {
				runway = &strip.Runway
			} else if runway == nil || *runway == "" {
				isArrivalUpdate := strings.EqualFold(strings.TrimSpace(destination), strings.TrimSpace(airport))
				if assigned := autoAssignRunway(isArrivalUpdate, sessionObj.ActiveRunways); assigned != "" {
					runway = &assigned
				}
			}
		}
		shouldClearOwnerForNotCleared := !restartLifecycle &&
			bay == shared.BAY_NOT_CLEARED &&
			existingStrip.Bay != "" &&
			existingStrip.Bay != shared.BAY_NOT_CLEARED

		flightRules := strip.FlightRules
		if flightRules == "" && !restartLifecycle {
			// Older plugin snapshots do not include flight rules.
			flightRules = existingStrip.FlightRules
		}
		updateHeading := strip.Heading
		updateClearedAlt := strip.ClearedAltitude
		if restartLifecycle {
			updateHeading = 0
			updateClearedAlt = 0
		}
		if updateClearedAlt == 0 && (bay == shared.BAY_NOT_CLEARED || bound.BoardStatePolicy().Revisioned && strip.Origin == airport && strip.HasFp && flightRules != "V" && (!existingStrip.HasFP || existingStrip.Runway == nil || *existingStrip.Runway == "")) {
			existingCfl := int32(0)
			if !restartLifecycle && existingStrip.ClearedAltitude != nil {
				existingCfl = *existingStrip.ClearedAltitude
			}
			if existingCfl == 0 {
				runwayForAutoSet := ""
				if runway != nil {
					runwayForAutoSet = *runway
				}
				if autoCfl, ok := workflowInitialCFL(bound, runwayForAutoSet); ok {
					updateClearedAlt = int32(autoCfl)
				}
			}
		}

		cdmData := existingStrip.CdmData.Clone()
		pdcData := existingStrip.PdcData.Clone()
		nextOwners := slices.Clone(existingStrip.NextOwners)
		previousOwners := slices.Clone(existingStrip.PreviousOwners)
		registration := existingStrip.Registration
		owner := existingStrip.Owner
		startReq := existingStrip.StartReq
		unexpectedChangeFields := slices.Clone(existingStrip.UnexpectedChangeFields)
		validationStatus := existingStrip.ValidationStatus
		releasePoint := existingStrip.ReleasePoint
		marked := existingStrip.Marked
		runwayCleared := existingStrip.RunwayCleared
		runwayConfirmed := existingStrip.RunwayConfirmed
		controllerModifiedFields := slices.Clone(existingStrip.ControllerModifiedFields)
		isManual := existingStrip.IsManual
		personsOnBoard := existingStrip.PersonsOnBoard
		fplType := existingStrip.FplType
		language := existingStrip.Language
		vatsimCID := existingStrip.VatsimCID
		vatsimRevision := existingStrip.VatsimRevision
		vatsimSeenAt := existingStrip.VatsimSeenAt
		euroscopeSeenAt := existingStrip.EuroscopeSeenAt
		if bound.BoardStatePolicy().Revisioned {
			observed := time.Now().UTC()
			euroscopeSeenAt = &observed
		}

		if restartLifecycle {
			cdmData = internalModels.NewLegacyCdmData(&strip.Eobt, nil, nil, nil, nil, nil, &strip.Eobt, nil)
			if isLocalCdmDeparture(origin, airport) {
				var normalizedEobt string
				cdmData, normalizedEobt, eobtClamped = s.prepareEuroscopeLogonSync(session, &internalModels.CdmData{}, strip.Eobt, time.Now().UTC())
				if eobtClamped && normalizedEobt != strings.TrimSpace(strip.Eobt) {
					correctedEobt = normalizedEobt
				} else {
					eobtClamped = false
				}
			}
			pdcData = (&internalModels.PdcData{}).Normalize()
			nextOwners = []string{}
			previousOwners = []string{}
			registration = nil
			owner = nil
			startReq = false
			unexpectedChangeFields = []string{}
			validationStatus = nil
			releasePoint = nil
			marked = false
			runwayCleared = false
			runwayConfirmed = false
			controllerModifiedFields = []string{}
			isManual = false
			personsOnBoard = nil
			fplType = nil
			language = nil
		} else if strip.Eobt != "" {
			if isLocalCdmDeparture(origin, airport) {
				var normalizedEobt string
				if existingStrip.EuroscopeSeenAt == nil {
					cdmData, normalizedEobt, eobtClamped = s.prepareEuroscopeLogonSync(session, cdmData, strip.Eobt, time.Now().UTC())
				} else {
					cdmData, normalizedEobt, eobtClamped = s.prepareEuroscopeEobtSync(session, cdmData, strip.Eobt, time.Now().UTC())
				}
				if eobtClamped && normalizedEobt != strings.TrimSpace(strip.Eobt) {
					correctedEobt = normalizedEobt
				} else {
					eobtClamped = false
				}
			} else {
				cdmData = prepareEuroscopeEobtWithoutCdm(cdmData, strip.Eobt, time.Now().UTC())
			}
		}

		sequence := existingStrip.Sequence
		if restartLifecycle {
			newSequence, err := s.nextSequenceAtEndOfBay(ctx, session, bay)
			if err != nil {
				return err
			}
			sequence = &newSequence
		}

		// Older EuroScope plugins omit hold_supported and the TopSky hold fields.
		// Keep the stored hold for those payloads. A supported plugin's empty hold
		// is authoritative, so a cancellation made while disconnected is reconciled.
		hold := existingStrip.Hold
		holdType := existingStrip.HoldType
		holdEat := existingStrip.HoldEat
		if strip.HoldSupported || strip.Hold != "" || strip.HoldType != "" || strip.HoldEat != "" {
			hold = strip.Hold
			holdType = strip.HoldType
			holdEat = strip.HoldEat
		}

		flightPlanEET := strip.GetEnrouteDuration()
		if flightPlanEET == "" && !restartLifecycle {
			flightPlanEET = existingStrip.FlightPlanEET
		}
		updateStrip := &internalModels.Strip{
			FlightPlanEET:            flightPlanEET,
			ID:                       existingStrip.ID,
			Callsign:                 strip.Callsign,
			Session:                  session,
			Origin:                   origin,
			Destination:              destination,
			Hold:                     hold,
			HoldType:                 holdType,
			HoldEat:                  holdEat,
			FsScratchPad:             existingStrip.FsScratchPad,
			Alternative:              &strip.Alternate,
			Route:                    &strip.Route,
			Remarks:                  &strip.Remarks,
			AssignedSquawk:           &strip.AssignedSquawk,
			Squawk:                   &strip.Squawk,
			Sid:                      &strip.Sid,
			Star:                     &strip.Star,
			ClearedAltitude:          &updateClearedAlt,
			Heading:                  &updateHeading,
			AircraftType:             &strip.AircraftType,
			Runway:                   runway,
			RequestedAltitude:        &strip.RequestedAltitude,
			Capabilities:             &strip.Capabilities,
			CommunicationType:        &strip.CommunicationType,
			AircraftCategory:         &strip.AircraftCategory,
			Stand:                    stand,
			Cleared:                  effectiveCleared,
			State:                    &effectiveGroundState,
			PositionLatitude:         &positionLatitude,
			PositionLongitude:        &positionLongitude,
			PositionAltitude:         &positionAltitude,
			Sequence:                 sequence,
			Bay:                      bay,
			CdmData:                  cdmData,
			PdcData:                  pdcData,
			NextOwners:               nextOwners,
			PreviousOwners:           previousOwners,
			NextDisplay:              cloneStripNextDisplay(existingStrip.NextDisplay),
			NextControllerSector:     existingStrip.NextControllerSector,
			Registration:             registration,
			Owner:                    owner,
			PdcState:                 pdcData.State,
			PdcRequestRemarks:        pdcData.RequestRemarks,
			PdcRequestedAt:           pdcData.RequestedAt,
			PdcMessageSequence:       pdcData.MessageSequence,
			PdcMessageSent:           pdcData.MessageSent,
			TrackingController:       strip.TrackingController,
			EngineType:               strip.EngineType,
			SpokenCallsign:           &strip.SpokenCallsign,
			StartReq:                 startReq,
			UnexpectedChangeFields:   unexpectedChangeFields,
			ValidationStatus:         validationStatus,
			HasFP:                    strip.HasFp,
			FlightRules:              flightRules,
			ReleasePoint:             releasePoint,
			Marked:                   marked,
			RunwayCleared:            runwayCleared,
			RunwayConfirmed:          runwayConfirmed,
			ControllerModifiedFields: controllerModifiedFields,
			IsManual:                 isManual,
			PersonsOnBoard:           personsOnBoard,
			FplType:                  fplType,
			Language:                 language,
			VatsimCID:                vatsimCID,
			VatsimRevision:           vatsimRevision,
			VatsimSeenAt:             vatsimSeenAt,
			EuroscopeSeenAt:          euroscopeSeenAt,
		}
		if preserveHoldingAltitude && !restartLifecycle {
			updateStrip.ClearedAltitude = cloneSyncPointer(existingStrip.ClearedAltitude)
		}
		validationStrip = updateStrip
		amanStrip = updateStrip
		amanStrip.FlightPlanEOBT = strip.GetEobt()
		registrationNeedsUpdate := restartLifecycle
		registrationValue := ""
		if restartLifecycle || existingStrip.Registration == nil || remarksContainsRegService(strip.Remarks) {
			registrationValue = ParseRegistration(strip.Callsign, strip.Remarks)
			registrationNeedsUpdate = restartLifecycle || existingStrip.Registration == nil || registrationValue != *existingStrip.Registration
		}
		if registrationNeedsUpdate {
			updateStrip.Registration = &registrationValue
		}
		if shouldClearOwnerForNotCleared {
			updateStrip.Owner = nil
			updateStrip.PreviousOwners = []string{}
		}
		if restartLifecycle || helpers.ValueOrDefault(updateStrip.Owner) != helpers.ValueOrDefault(existingStrip.Owner) {
			updateStrip.NextControllerSector = nil
		}

		unexpectedStandChange := !restartLifecycle && strip.Stand != "" && existingStrip.Stand != nil && *existingStrip.Stand != "" && *existingStrip.Stand != strip.Stand
		unexpectedRunwayChange := !restartLifecycle && strip.Runway != "" && existingStrip.Runway != nil && *existingStrip.Runway != "" && *existingStrip.Runway != strip.Runway && isApronBay(bay)
		if unexpectedStandChange {
			updateStrip.UnexpectedChangeFields = appendUnexpectedChangeField(updateStrip.UnexpectedChangeFields, "stand")
		}
		if unexpectedRunwayChange {
			updateStrip.UnexpectedChangeFields = appendUnexpectedChangeField(updateStrip.UnexpectedChangeFields, "runway")
		}
		bayChanged := existingStrip.Bay != updateStrip.Bay
		if bayChanged && !restartLifecycle {
			sequence, err := s.nextSequenceForBayEntry(ctx, session, bay, workflowDecision.PlaceAtTop)
			if err != nil {
				return err
			}
			updateStrip.Sequence = &sequence
		}
		if bayChanged && shouldResetStartReqOnMove(existingStrip.Bay, updateStrip.Bay) {
			updateStrip.StartReq = false
		}
		if shouldResetStartReqOnStandChange(existingStrip.Bay, existingStrip.Stand, updateStrip.Stand) {
			updateStrip.StartReq = false
		}
		validationInputsChanged := syncStripChangedIgnoringPosition(existingStrip, updateStrip)
		routeNeedsUpdate = restartLifecycle || syncStripRouteChanged(existingStrip, updateStrip) || shouldClearOwnerForNotCleared
		if routeNeedsUpdate && routeComputer != nil {
			nextOwners, handled, err := routeComputer.ComputeNextOwnersForStripContext(ctx, updateStrip, session)
			if err != nil {
				return err
			}
			if handled {
				updateStrip.NextOwners = nextOwners
				if s.routeDisplayComputer != nil {
					updateStrip.NextDisplay, err = s.routeDisplayComputer.ComputeNextDisplayForStripContext(ctx, updateStrip, session)
					if err != nil {
						return err
					}
				}
			}
			routeNeedsUpdate = false
		}
		primaryChange := syncStripChanged(existingStrip, updateStrip)
		squawkMembershipChanged = !reflect.DeepEqual(existingStrip.AssignedSquawk, updateStrip.AssignedSquawk) ||
			!reflect.DeepEqual(existingStrip.Squawk, updateStrip.Squawk)
		firstEuroscopeSyncNeedsSquawk := existingStrip.EuroscopeSeenAt == nil &&
			bound.WantsDepartureSquawk(departureSquawkRequest(strip.Origin, strip.AssignedSquawk, positionAltitude, bay, decisionStrip, workflowDecision))

		// A VATSIM-created strip can already match every EuroScope field. The first
		// EuroScope observation is still the point at which the operational strip
		// becomes eligible for a locally assigned departure squawk.
		if firstEuroscopeSyncNeedsSquawk && s.esCommander != nil {
			slog.InfoContext(ctx, "Triggering automatic squawk generation",
				slog.Int("session", int(session)),
				slog.String("callsign", strip.Callsign),
				slog.String("trigger", "first_euroscope_sync"),
			)
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.GenerateSquawkEvent{Callsign: strip.Callsign}, func() { s.esCommander.SendGenerateSquawk(session, "", strip.Callsign) }); dispatchErr != nil {
				return dispatchErr
			}
		}

		if !primaryChange {
			amanStrip.Version = existingStrip.Version
			s.sendCorrectedEuroscopeEobt(ctx, session, cid, strip.Callsign, correctedEobt, eobtClamped)
			return s.observeSyncedStrip(ctx, amanStrip, existingStrip)
		}

		if primaryChange {
			previousStrip := *existingStrip
			writeCtx := shared.WithStripSyncWriteBasis(ctx, &previousStrip)
			writeCtx = shared.WithStripSyncLifecycleRestart(writeCtx, restartLifecycle)
			persisted := false
			handled := false
			if bayChanged || restartLifecycle {
				handled, err = s.persistBayEntry(writeCtx, updateStrip, false, workflowDecision.PlaceAtTop && bayChanged && !restartLifecycle)
				if errors.Is(err, pgx.ErrNoRows) {
					err = nil
				} else {
					persisted = handled && err == nil
				}
			}
			if !handled {
				var rows int64
				rows, err = s.lifecycleStore.Update(writeCtx, updateStrip)
				persisted = rows == 1
			}
			if err != nil {
				return err
			}
			shared.AddDBOperations(ctx, 1)
			if !persisted {
				// This input still contained the callsign. Queue the actual strip
				// if it was replaced so the full snapshot does not remove it from AMAN.
				current, err := s.stripReader.GetByCallsign(ctx, session, strip.Callsign)
				shared.AddDBOperations(ctx, 1)
				if err != nil {
					return fmt.Errorf("reload strip %s after full-sync write conflict: %w", strip.Callsign, err)
				}
				if current == nil {
					return fmt.Errorf("strip %s missing after full-sync write conflict", strip.Callsign)
				}
				if syncState != nil && syncState.ExistingStrips != nil {
					syncState.ExistingStrips[strip.Callsign] = current
				}
				s.cacheStrip(ctx, current)
				if err := s.observeSyncedStrip(ctx, current, current); err != nil {
					return err
				}
				return errStripSyncSuperseded
			}
			if observedPushback {
				logPushbackTransition(ctx, session, strip.Callsign, "euroscope_sync", previousBay, initialPushbackTiming, updateStrip)
			}
			if syncState != nil {
				syncState.ChangedStrips++
				applySyncStripUpdate(existingStrip, updateStrip)
			}
			s.cacheStrip(ctx, updateStrip)
			if err := s.handleObservedDepartureTransition(ctx, session, &previousStrip, updateStrip, airport, restartLifecycle); err != nil {
				return err
			}
		}
		if bayChanged {
			if err := s.applyBayChangeEffects(ctx, session, strip.Callsign, existingStrip.Bay, bay, false); err != nil {
				return err
			}
		}
		slog.DebugContext(ctx, "Updated strip", slog.String("callsign", strip.Callsign))
		if primaryChange && updateClearedAlt != strip.ClearedAltitude && updateStrip.ClearedAltitude != nil &&
			*updateStrip.ClearedAltitude == updateClearedAlt && s.esCommander != nil {
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.ClearedAltitudeEvent{Callsign: strip.Callsign, Altitude: updateClearedAlt}, func() { s.esCommander.SendClearedAltitude(session, cid, strip.Callsign, updateClearedAlt) }); dispatchErr != nil {
				return dispatchErr
			}
		}
		if primaryChange && updateHeading != strip.Heading && s.esCommander != nil {
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.HeadingEvent{Callsign: strip.Callsign, Heading: updateHeading}, func() { s.esCommander.SendHeading(session, cid, strip.Callsign, updateHeading) }); dispatchErr != nil {
				return dispatchErr
			}
		}
		needsStripBroadcast = true
		needsPdcValidation = validationInputsChanged
		if !validationInputsChanged {
			// Position is persisted and may still affect routing, but it cannot
			// change departure validation or CDM state unless it also changed the
			// derived bay (which is included above).
			validationStrip = nil
		}
	}

	if observedPushback && s.cdmService != nil {
		if err := s.cdmService.SyncAsatForGroundState(ctx, session, strip.Callsign, euroscope.GroundStatePush); err != nil {
			return err
		}
	}
	if restartLifecycle {
		if resetter, ok := s.departureObserver.(departureStandReleaseResetter); ok {
			if err := resetter.ResetDepartureStandRelease(ctx, session, strip.Callsign); err != nil {
				return err
			}
		}
	}
	if observedPushback {
		departure := &internalModels.Strip{Callsign: strip.Callsign, Origin: airport}
		if err := s.releaseDepartureStandOnPush(ctx, session, departure, euroscope.GroundStatePush, airport); err != nil {
			return err
		}
	}
	s.sendCorrectedEuroscopeEobt(ctx, session, cid, strip.Callsign, correctedEobt, eobtClamped)

	if syncState != nil {
		if routeNeedsUpdate {
			syncState.MarkRouteRecalc(strip.Callsign)
		}
		if needsPdcValidation {
			syncState.MarkPdcValidation(strip.Callsign)
		}
		if createdStrip || validationStrip != nil {
			syncState.SquawkValidation = true
		}
		if s.cdmService != nil && validationStrip != nil && strings.EqualFold(strings.TrimSpace(validationStrip.Origin), strings.TrimSpace(airport)) {
			syncState.CdmRecalculation = true
		}
		if needsStripBroadcast {
			syncState.MarkStripUpdate(strip.Callsign)
		}
		return s.observeSyncedStrip(ctx, amanStrip, validationStrip)
	}

	if routeNeedsUpdate {
		if routeRecalculator != nil {
			if err := routeRecalculator.UpdateRouteForStripContext(ctx, strip.Callsign, session, false); err != nil {
				slog.ErrorContext(ctx, "Error updating route for strip", slog.String("callsign", strip.Callsign), slog.Any("error", err))
			}
		}
	}

	if needsPdcValidation {
		if err := s.ReevaluatePdcRequestValidationsForStrip(ctx, session, validationStrip, sessionObj.ActiveRunways.DepartureRunways, true, false); err != nil {
			return err
		}
	}

	if createdStrip || squawkMembershipChanged {
		if err := s.reevaluateSquawkValidationsForSession(ctx, session, true); err != nil {
			return err
		}
	} else if validationStrip != nil {
		// A routine strip update can contain a new aircraft position without
		// changing any squawk membership. Revalidating every strip in the session
		// for each such update makes the cost grow with traffic volume. Only the
		// changed strip can have a different validation result in this case.
		if err := s.reevaluateDepartureValidation(ctx, session, validationStrip.Callsign, true, false); err != nil {
			return err
		}
	}

	if s.cdmService != nil && validationStrip != nil && strings.EqualFold(strings.TrimSpace(validationStrip.Origin), strings.TrimSpace(airport)) {
		s.cdmService.TriggerRecalculate(ctx, session, airport)
	}

	if needsStripBroadcast {
		shared.PublishStripUpdate(ctx, s.publisher, session, strip.Callsign)
	}

	return s.observeSyncedStrip(ctx, amanStrip, validationStrip)
}

type euroScopeAMANStripBatchObserver interface {
	ObserveEuroScopeStrips(context.Context, int32, []shared.EuroScopeStripObservation) error
}

func (s *StripService) observeSyncedStrip(ctx context.Context, amanStrip, holdingStrip *internalModels.Strip) error {
	if err := s.observeEuroScopeAMANStrip(ctx, amanStrip); err != nil {
		return err
	}
	return s.observeHoldingClearance(ctx, holdingStrip)
}

func (s *StripService) observeEuroScopeAMANStrip(ctx context.Context, strip *internalModels.Strip) error {
	if s.amanStripObserver == nil || strip == nil {
		return nil
	}
	if state := shared.GetSyncState(ctx); state != nil {
		if _, ok := s.amanStripObserver.(euroScopeAMANStripBatchObserver); ok {
			if state.AMANStrips == nil {
				state.AMANStrips = make(map[string]shared.EuroScopeStripObservation)
			}
			snapshot := snapshotEuroScopeAMANStrip(strip)
			state.AMANStrips[strip.Callsign] = shared.EuroScopeStripObservation{Strip: snapshot, ObservedAt: time.Now().UTC()}
			return nil
		}
	}
	return s.amanStripObserver.ObserveEuroScopeStrip(ctx, strip)
}

func snapshotEuroScopeAMANStrip(strip *internalModels.Strip) *internalModels.Strip {
	snapshot := *strip
	snapshot.Route = cloneSyncPointer(strip.Route)
	snapshot.AircraftType = cloneSyncPointer(strip.AircraftType)
	snapshot.RequestedAltitude = cloneSyncPointer(strip.RequestedAltitude)
	snapshot.ClearedAltitude = cloneSyncPointer(strip.ClearedAltitude)
	snapshot.VatsimRevision = cloneSyncPointer(strip.VatsimRevision)
	return &snapshot
}

func cloneSyncPointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

// FlushEuroScopeAMANStrips publishes a full replacement snapshot, including
// an empty snapshot, so the observer can retract flights absent from a sync.
func (s *StripService) FlushEuroScopeAMANStrips(ctx context.Context, session int32) error {
	state := shared.GetSyncState(ctx)
	if state == nil || s.amanStripObserver == nil {
		return nil
	}
	observer, ok := s.amanStripObserver.(euroScopeAMANStripBatchObserver)
	if !ok {
		return fmt.Errorf("EuroScope AMAN strip batch observer is unavailable")
	}
	callsigns := make([]string, 0, len(state.AMANStrips))
	for callsign := range state.AMANStrips {
		callsigns = append(callsigns, callsign)
	}
	slices.Sort(callsigns)
	strips := make([]shared.EuroScopeStripObservation, 0, len(callsigns))
	for _, callsign := range callsigns {
		strips = append(strips, state.AMANStrips[callsign])
	}
	if err := observer.ObserveEuroScopeStrips(ctx, session, strips); err != nil {
		return err
	}
	state.AMANStrips = nil
	return nil
}

type holdingClearanceBatchObserver interface {
	ObserveHoldingClearances(context.Context, []shared.HoldingClearanceObservation) error
}

func canObserveHoldingClearance(ctx context.Context, strip *internalModels.Strip) bool {
	if strip == nil {
		return false
	}
	sender, authenticated := shared.StripSyncController(ctx)
	return !authenticated || shared.IsTrackingController(sender, strip.TrackingController)
}

func (s *StripService) observeHoldingClearance(ctx context.Context, strip *internalModels.Strip) error {
	if s.holdingObserver == nil || !canObserveHoldingClearance(ctx, strip) {
		return nil
	}
	if state := shared.GetSyncState(ctx); state != nil {
		if _, ok := s.holdingObserver.(holdingClearanceBatchObserver); ok {
			if state.HoldingClearanceStrips == nil {
				state.HoldingClearanceStrips = make(map[string]shared.HoldingClearanceObservation)
			}
			// Snapshot the fields consumed by the observer; later strip processing
			// must not mutate a queued authoritative clearance.
			snapshot := *strip
			if strip.ClearedAltitude != nil {
				altitude := *strip.ClearedAltitude
				snapshot.ClearedAltitude = &altitude
			}
			if strip.VatsimCID != nil {
				cid := *strip.VatsimCID
				snapshot.VatsimCID = &cid
			}
			state.HoldingClearanceStrips[strip.Callsign] = shared.HoldingClearanceObservation{Strip: &snapshot, ObservedAt: time.Now().UTC()}
			return nil
		}
	}
	return s.holdingObserver.ObserveHoldingClearance(ctx, strip)
}

// FlushHoldingClearances also runs when a later strip fails: earlier strip
// writes have already committed and their holding facts must still be applied.
func (s *StripService) FlushHoldingClearances(ctx context.Context) error {
	state := shared.GetSyncState(ctx)
	if state == nil || len(state.HoldingClearanceStrips) == 0 {
		return nil
	}
	observer, ok := s.holdingObserver.(holdingClearanceBatchObserver)
	if !ok {
		return fmt.Errorf("holding-clearance batch observer is unavailable")
	}
	callsigns := make([]string, 0, len(state.HoldingClearanceStrips))
	for callsign := range state.HoldingClearanceStrips {
		callsigns = append(callsigns, callsign)
	}
	slices.Sort(callsigns)
	strips := make([]shared.HoldingClearanceObservation, 0, len(callsigns))
	for _, callsign := range callsigns {
		strips = append(strips, state.HoldingClearanceStrips[callsign])
	}
	if err := observer.ObserveHoldingClearances(ctx, strips); err != nil {
		return err
	}
	state.HoldingClearanceStrips = nil
	return nil
}

func (s *StripService) prepareEuroscopeEobtSync(session int32, data *internalModels.CdmData, eobt string, now time.Time) (*internalModels.CdmData, string, bool) {
	if s.cdmService != nil {
		return s.cdmService.PrepareEuroscopeEobtSync(session, data, eobt, now)
	}
	return prepareEuroscopeEobtWithoutCdm(data, eobt, now), strings.TrimSpace(eobt), false
}

func (s *StripService) prepareEuroscopeLogonSync(session int32, data *internalModels.CdmData, eobt string, now time.Time) (*internalModels.CdmData, string, bool) {
	if service, ok := s.cdmService.(interface {
		PrepareEuroscopeLogonSync(*internalModels.CdmData, string, time.Time) *internalModels.CdmData
	}); ok {
		updated := service.PrepareEuroscopeLogonSync(data, eobt, now)
		normalizedEobt := helpers.ValueOrDefault(updated.EffectiveEobt())
		return updated, normalizedEobt, normalizedEobt != strings.TrimSpace(eobt)
	}
	return s.prepareEuroscopeEobtSync(session, data, eobt, now)
}

func prepareEuroscopeEobtWithoutCdm(data *internalModels.CdmData, eobt string, now time.Time) *internalModels.CdmData {
	updated := data.Clone()
	normalizedEobt := strings.TrimSpace(eobt)
	previousEobt := helpers.ValueOrDefault(updated.EffectiveEobt())
	previousTobt := helpers.ValueOrDefault(updated.Tobt)
	updated.Eobt = &normalizedEobt
	if shouldSyncUpdatedEobtToTobt(normalizedEobt, previousTobt) && !hasProtectedSyncedTobt(updated, previousEobt) {
		updated.Tobt = &normalizedEobt
		updated.TobtSetBy = nil
		updated.TobtConfirmedBy = nil
		updated.TobtAutoSynced = true
		updated.TobtManuallyConfirmed = false
		updated.Recalculate = true
	}
	if shouldForceSyncStripRecalculation(updated, now) {
		updated.Recalculate = true
	}
	return updated
}

func hasProtectedSyncedTobt(data *internalModels.CdmData, previousEobt string) bool {
	if data == nil || data.TobtAutoSynced {
		return false
	}
	currentTobt := strings.TrimSpace(helpers.ValueOrDefault(data.EffectiveTobt()))
	confirmedBy := strings.TrimSpace(helpers.ValueOrDefault(data.TobtConfirmedBy))
	if currentTobt == "" || confirmedBy == "" {
		return false
	}
	if data.TobtManuallyConfirmed {
		return true
	}
	return !(confirmedBy == internalModels.TobtConfirmedByATC && currentTobt == strings.TrimSpace(previousEobt))
}

func (s *StripService) sendCorrectedEuroscopeEobt(ctx context.Context, session int32, cid string, callsign string, correctedEobt string, clamped bool) {
	if !clamped || correctedEobt == "" || s.esCommander == nil {
		return
	}
	if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.EobtEvent{Callsign: callsign, Eobt: correctedEobt}, func() { s.esCommander.SendEobt(session, cid, callsign, correctedEobt) }); dispatchErr != nil {
		slog.WarnContext(ctx, "Command binding unavailable", slog.Any("error", dispatchErr))
		return
	}
}

func isLocalCdmDeparture(origin string, airport string) bool {
	normalizedAirport := strings.TrimSpace(airport)
	return normalizedAirport != "" && strings.EqualFold(strings.TrimSpace(origin), normalizedAirport)
}

func shouldSyncUpdatedEobtToTobt(eobt string, currentTobt string) bool {
	eobtSeconds, ok := parseClockToSeconds(eobt)
	if !ok {
		return false
	}

	currentTobtSeconds, ok := parseClockToSeconds(currentTobt)
	if !ok {
		return true
	}

	diffMinutes := float64(eobtSeconds-currentTobtSeconds) / 60.0
	if diffMinutes <= -720 {
		diffMinutes += 1440
	} else if diffMinutes > 720 {
		diffMinutes -= 1440
	}

	return diffMinutes > 0
}

func shouldForceSyncStripRecalculation(data *internalModels.CdmData, now time.Time) bool {
	if data == nil {
		return false
	}

	if helpers.ValueOrDefault(data.EffectivePhase()) == "I" {
		return true
	}

	tsatSeconds, ok := parseClockToSeconds(helpers.ValueOrDefault(data.EffectiveTsat()))
	if !ok {
		return false
	}

	nowSeconds, ok := parseClockToSeconds(now.UTC().Format("150405"))
	if !ok {
		return false
	}

	diffMinutes := float64(nowSeconds-tsatSeconds) / 60.0
	if diffMinutes <= -720 {
		diffMinutes += 1440
	} else if diffMinutes > 720 {
		diffMinutes -= 1440
	}

	return diffMinutes > 5
}

func syncStripChanged(existingStrip, updateStrip *internalModels.Strip) bool {
	if existingStrip == nil || updateStrip == nil {
		return true
	}

	return existingStrip.FlightPlanEET != updateStrip.FlightPlanEET ||
		existingStrip.Origin != updateStrip.Origin ||
		existingStrip.Destination != updateStrip.Destination ||
		!reflect.DeepEqual(existingStrip.Alternative, updateStrip.Alternative) ||
		!reflect.DeepEqual(existingStrip.Route, updateStrip.Route) ||
		!reflect.DeepEqual(existingStrip.Remarks, updateStrip.Remarks) ||
		!reflect.DeepEqual(existingStrip.AssignedSquawk, updateStrip.AssignedSquawk) ||
		!reflect.DeepEqual(existingStrip.Squawk, updateStrip.Squawk) ||
		!reflect.DeepEqual(existingStrip.Sid, updateStrip.Sid) ||
		!reflect.DeepEqual(existingStrip.Star, updateStrip.Star) ||
		!reflect.DeepEqual(existingStrip.ClearedAltitude, updateStrip.ClearedAltitude) ||
		!reflect.DeepEqual(existingStrip.Heading, updateStrip.Heading) ||
		!reflect.DeepEqual(existingStrip.AircraftType, updateStrip.AircraftType) ||
		!reflect.DeepEqual(existingStrip.Runway, updateStrip.Runway) ||
		!reflect.DeepEqual(existingStrip.RequestedAltitude, updateStrip.RequestedAltitude) ||
		!reflect.DeepEqual(existingStrip.Capabilities, updateStrip.Capabilities) ||
		!reflect.DeepEqual(existingStrip.CommunicationType, updateStrip.CommunicationType) ||
		!reflect.DeepEqual(existingStrip.AircraftCategory, updateStrip.AircraftCategory) ||
		!reflect.DeepEqual(existingStrip.Stand, updateStrip.Stand) ||
		!reflect.DeepEqual(existingStrip.Sequence, updateStrip.Sequence) ||
		existingStrip.Cleared != updateStrip.Cleared ||
		!reflect.DeepEqual(existingStrip.State, updateStrip.State) ||
		!reflect.DeepEqual(existingStrip.Owner, updateStrip.Owner) ||
		!reflect.DeepEqual(existingStrip.PositionLatitude, updateStrip.PositionLatitude) ||
		!reflect.DeepEqual(existingStrip.PositionLongitude, updateStrip.PositionLongitude) ||
		!reflect.DeepEqual(existingStrip.PositionAltitude, updateStrip.PositionAltitude) ||
		existingStrip.Bay != updateStrip.Bay ||
		!reflect.DeepEqual(existingStrip.CdmData, updateStrip.CdmData) ||
		!reflect.DeepEqual(existingStrip.PdcData, updateStrip.PdcData) ||
		!reflect.DeepEqual(existingStrip.NextOwners, updateStrip.NextOwners) ||
		!reflect.DeepEqual(existingStrip.PreviousOwners, updateStrip.PreviousOwners) ||
		!reflect.DeepEqual(existingStrip.ReleasePoint, updateStrip.ReleasePoint) ||
		existingStrip.Marked != updateStrip.Marked ||
		!reflect.DeepEqual(existingStrip.Registration, updateStrip.Registration) ||
		existingStrip.TrackingController != updateStrip.TrackingController ||
		!reflect.DeepEqual(existingStrip.SpokenCallsign, updateStrip.SpokenCallsign) ||
		existingStrip.RunwayCleared != updateStrip.RunwayCleared ||
		existingStrip.RunwayConfirmed != updateStrip.RunwayConfirmed ||
		existingStrip.EngineType != updateStrip.EngineType ||
		existingStrip.StartReq != updateStrip.StartReq ||
		!reflect.DeepEqual(existingStrip.UnexpectedChangeFields, updateStrip.UnexpectedChangeFields) ||
		!reflect.DeepEqual(existingStrip.ControllerModifiedFields, updateStrip.ControllerModifiedFields) ||
		existingStrip.IsManual != updateStrip.IsManual ||
		!reflect.DeepEqual(existingStrip.PersonsOnBoard, updateStrip.PersonsOnBoard) ||
		!reflect.DeepEqual(existingStrip.FplType, updateStrip.FplType) ||
		!reflect.DeepEqual(existingStrip.Language, updateStrip.Language) ||
		existingStrip.HasFP != updateStrip.HasFP ||
		existingStrip.FlightRules != updateStrip.FlightRules ||
		existingStrip.Hold != updateStrip.Hold ||
		existingStrip.HoldType != updateStrip.HoldType ||
		existingStrip.HoldEat != updateStrip.HoldEat ||
		!reflect.DeepEqual(existingStrip.ValidationStatus, updateStrip.ValidationStatus)
}

func syncStripChangedIgnoringPosition(existingStrip, updateStrip *internalModels.Strip) bool {
	if existingStrip == nil || updateStrip == nil {
		return true
	}

	withoutPosition := *updateStrip
	withoutPosition.PositionLatitude = existingStrip.PositionLatitude
	withoutPosition.PositionLongitude = existingStrip.PositionLongitude
	withoutPosition.PositionAltitude = existingStrip.PositionAltitude
	return syncStripChanged(existingStrip, &withoutPosition)
}

func syncStripRouteChanged(existingStrip, updateStrip *internalModels.Strip) bool {
	if existingStrip == nil || updateStrip == nil {
		return true
	}

	return existingStrip.Origin != updateStrip.Origin ||
		existingStrip.Destination != updateStrip.Destination ||
		!reflect.DeepEqual(existingStrip.Sid, updateStrip.Sid) ||
		!reflect.DeepEqual(existingStrip.Runway, updateStrip.Runway) ||
		!reflect.DeepEqual(existingStrip.Stand, updateStrip.Stand)
}

func cloneStripNextDisplay(display *internalModels.NextDisplay) *internalModels.NextDisplay {
	if display == nil {
		return nil
	}
	return &internalModels.NextDisplay{Label: display.Label, Frequency: display.Frequency}
}

func applySyncStripUpdate(existingStrip, updateStrip *internalModels.Strip) {
	if existingStrip == nil || updateStrip == nil {
		return
	}

	existingStrip.ID, existingStrip.Version = updateStrip.ID, updateStrip.Version
	existingStrip.FlightPlanEET = updateStrip.FlightPlanEET
	existingStrip.Origin = updateStrip.Origin
	existingStrip.Destination = updateStrip.Destination
	existingStrip.Alternative = updateStrip.Alternative
	existingStrip.Route = updateStrip.Route
	existingStrip.Remarks = updateStrip.Remarks
	existingStrip.AssignedSquawk = updateStrip.AssignedSquawk
	existingStrip.Squawk = updateStrip.Squawk
	existingStrip.Sid = updateStrip.Sid
	existingStrip.Star = updateStrip.Star
	existingStrip.ClearedAltitude = updateStrip.ClearedAltitude
	existingStrip.Heading = updateStrip.Heading
	existingStrip.AircraftType = updateStrip.AircraftType
	existingStrip.Runway = updateStrip.Runway
	existingStrip.RequestedAltitude = updateStrip.RequestedAltitude
	existingStrip.Capabilities = updateStrip.Capabilities
	existingStrip.CommunicationType = updateStrip.CommunicationType
	existingStrip.AircraftCategory = updateStrip.AircraftCategory
	existingStrip.Stand = updateStrip.Stand
	existingStrip.State = updateStrip.State
	existingStrip.Cleared = updateStrip.Cleared
	existingStrip.Bay = updateStrip.Bay
	existingStrip.Sequence = updateStrip.Sequence
	existingStrip.PositionLatitude = updateStrip.PositionLatitude
	existingStrip.PositionLongitude = updateStrip.PositionLongitude
	existingStrip.PositionAltitude = updateStrip.PositionAltitude
	existingStrip.CdmData = updateStrip.CdmData
	existingStrip.PdcData = updateStrip.PdcData
	existingStrip.NextOwners = slices.Clone(updateStrip.NextOwners)
	existingStrip.NextControllerSector = updateStrip.NextControllerSector
	existingStrip.PreviousOwners = slices.Clone(updateStrip.PreviousOwners)
	existingStrip.ReleasePoint = updateStrip.ReleasePoint
	existingStrip.Marked = updateStrip.Marked
	existingStrip.Registration = updateStrip.Registration
	existingStrip.Owner = updateStrip.Owner
	existingStrip.PdcState = updateStrip.PdcState
	existingStrip.PdcRequestRemarks = updateStrip.PdcRequestRemarks
	existingStrip.PdcRequestedAt = updateStrip.PdcRequestedAt
	existingStrip.PdcMessageSequence = updateStrip.PdcMessageSequence
	existingStrip.PdcMessageSent = updateStrip.PdcMessageSent
	existingStrip.TrackingController = updateStrip.TrackingController
	existingStrip.SpokenCallsign = updateStrip.SpokenCallsign
	existingStrip.RunwayCleared = updateStrip.RunwayCleared
	existingStrip.RunwayConfirmed = updateStrip.RunwayConfirmed
	existingStrip.EngineType = updateStrip.EngineType
	existingStrip.StartReq = updateStrip.StartReq
	existingStrip.UnexpectedChangeFields = slices.Clone(updateStrip.UnexpectedChangeFields)
	existingStrip.ControllerModifiedFields = slices.Clone(updateStrip.ControllerModifiedFields)
	existingStrip.IsManual = updateStrip.IsManual
	existingStrip.PersonsOnBoard = updateStrip.PersonsOnBoard
	existingStrip.FplType = updateStrip.FplType
	existingStrip.Language = updateStrip.Language
	existingStrip.HasFP = updateStrip.HasFP
	existingStrip.FlightRules = updateStrip.FlightRules
	existingStrip.Hold = updateStrip.Hold
	existingStrip.HoldType = updateStrip.HoldType
	existingStrip.HoldEat = updateStrip.HoldEat
	existingStrip.ValidationStatus = updateStrip.ValidationStatus
}

func appendUnexpectedChangeField(fields []string, field string) []string {
	if field == "" || slices.Contains(fields, field) {
		return fields
	}
	return append(fields, field)
}

// departureSquawkRequest describes a synced flight for the workflow's
// automatic departure squawk rule. An ATD reconciled from this observation
// counts as departed.
func departureSquawkRequest(origin, assignedSquawk string, altitude int32, bay string, existing *internalModels.Strip, decision airportworkflow.Decision) airportworkflow.DepartureSquawk {
	atd := workflowSnapshot(existing).Annotations.ATD
	if decision.ReconciledATD != nil {
		atd = *decision.ReconciledATD
	}
	return airportworkflow.DepartureSquawk{Origin: origin, Bay: bay, AssignedSquawk: assignedSquawk, ATD: atd, Altitude: altitude}
}

var remarksRegReService = regexp.MustCompile(`\bREG/([A-Z0-9-]+)`)

func remarksContainsRegService(remarks string) bool {
	return remarksRegReService.MatchString(strings.ToUpper(remarks))
}

// isApronBay returns true if the bay is managed by the apron controller
// (i.e., not CLX/DEL bays and not the TWR departure lineup bay).
// Runway unexpected-change marking is only applied for apron bays.
func isApronBay(bay string) bool {
	switch bay {
	case shared.BAY_PUSH, shared.BAY_TAXI, shared.BAY_TAXI_LWR, shared.BAY_TAXI_TWR,
		shared.BAY_TWY_ARR, shared.BAY_STAND:
		return true
	default:
		return false
	}
}

// autoAssignRunway returns the first active runway for the strip's direction,
// or "" if no active runways are configured.
func autoAssignRunway(isArrival bool, activeRunways models.ActiveRunways) string {
	if isArrival {
		if len(activeRunways.ArrivalRunways) > 0 {
			return activeRunways.ArrivalRunways[0]
		}
	} else {
		if len(activeRunways.DepartureRunways) > 0 {
			return activeRunways.DepartureRunways[0]
		}
	}
	return ""
}
