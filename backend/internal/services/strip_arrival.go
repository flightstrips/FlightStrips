package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	"context"
	"errors"
	"log/slog"

	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel"
)

func (s *StripService) maybeDropArrivalTrackingInEuroscope(ctx context.Context, session int32, callsign string, ownerPosition string) {
	if s.esCommander == nil {
		return
	}

	controllerRepo := s.getControllerRepository()
	if controllerRepo == nil {
		return
	}

	if ownerPosition == "" {
		return
	}

	controllers, err := controllerRepo.ListBySession(ctx, session)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list controllers for ALDT EuroScope drop",
			slog.String("callsign", callsign),
			slog.Any("error", err))
		return
	}

	sent := false
	for _, controller := range controllers {
		if controller.Position != ownerPosition || controller.Cid == nil || *controller.Cid == "" {
			continue
		}
		if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.DropTrackingEvent{Callsign: callsign}, func() { s.esCommander.SendDropTracking(session, *controller.Cid, callsign) }); dispatchErr != nil {
			slog.WarnContext(ctx, "Command binding unavailable", slog.Any("error", dispatchErr))
			return
		}
		sent = true
	}

	if !sent {
		slog.DebugContext(ctx, "No matching EuroScope client found for ALDT drop",
			slog.String("callsign", callsign),
			slog.String("owner", ownerPosition))
	}
}

// UpdateAircraftPosition updates the aircraft position and moves the strip to a new bay if needed.
func (s *StripService) UpdateAircraftPosition(ctx context.Context, session int32, callsign string, lat, lon float64, altitude int32, airport string) (resultErr error) {
	ctx, span := otel.Tracer("position").Start(ctx, "position.update")
	defer span.End()
	defer func() {
		if resultErr == nil {
			_, phase := otel.Tracer("position").Start(ctx, "position.visibility")
			defer phase.End()
			resultErr = s.reconcileStripVisibility(ctx, session, airport, callsign, airportworkflow.Observation{Kind: airportworkflow.Position, Latitude: lat, Longitude: lon, Altitude: altitude})
		}
	}()
	routeRefreshKey := newPositionRouteRefreshKey(session, callsign)
	var existingStrip *internalModels.Strip
	var observedStrip internalModels.Strip
	var previousStrip internalModels.Strip
	var previousBay string
	var bay string
	positionStored := false
	routeRefreshNeeded := false
	var unlockTransition func()
	ensureTransitionLock := func() {
		if unlockTransition == nil {
			ctx = shared.WithoutPositionBatching(ctx)
			unlockTransition = s.positionTransition(ctx, session)
		}
	}
	defer func() {
		if unlockTransition != nil {
			unlockTransition()
		}
	}()

	// A controller move and an EuroScope position update can arrive concurrently.
	// Guard the combined position/bay write with the strip version, then reload
	// and recompute once on conflict. The retry is deliberately bounded so a hot
	// strip cannot create an unbounded read loop.
	for attempt := 0; attempt < 2; attempt++ {
		var err error
		_, snapshotSpan := otel.Tracer("position").Start(ctx, "position.snapshot")
		if reader, ok := s.stripReader.(interface {
			GetPositionSnapshot(context.Context, int32, string) (*internalModels.PositionSnapshot, error)
		}); ok {
			var snapshot *internalModels.PositionSnapshot
			snapshot, err = reader.GetPositionSnapshot(ctx, session, callsign)
			if err == nil {
				existingStrip = snapshot.Strip
				shared.CachePositionAssignment(ctx, session, callsign, snapshot.Assignment)
			}
		} else {
			existingStrip, err = s.stripReader.GetByCallsign(ctx, session, callsign)
		}
		snapshotSpan.End()
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				slog.DebugContext(ctx, "Strip being updated does not exist in database", slog.String("callsign", callsign), slog.String("event", "FlightStripOffline"))
				return err
			}
			return err
		}
		shared.AddDBOperations(ctx, 1)
		// Seed the per-message snapshot before invoking route, stand and
		// coordination helpers. Those stages all need the same strip version and
		// must not independently reload it for one surveillance report.
		s.cacheStrip(ctx, existingStrip)

		_, decisionSpan := otel.Tracer("position").Start(ctx, "position.decide")
		decision, err := s.observeWorkflow(ctx, session, airport, existingStrip, airportworkflow.Observation{Kind: airportworkflow.Position, Latitude: lat, Longitude: lon, Altitude: altitude}, false)
		if err != nil {
			decisionSpan.End()
			return err
		}
		if decision.Bay == nil {
			decisionSpan.End()
			return errors.New("position workflow omitted bay")
		}
		previousBay = existingStrip.Bay
		previousStrip = *existingStrip
		bay = *decision.Bay
		routeRefreshNeeded = positionMayChangeRoute(existingStrip, airport, previousBay, bay, lat, lon)
		decisionSpan.End()

		existingState := "<nil>"
		if existingStrip.State != nil {
			existingState = *existingStrip.State
		}
		slog.DebugContext(ctx, "UpdateAircraftPosition",
			slog.String("callsign", callsign),
			slog.String("current_bay", previousBay),
			slog.String("current_state", existingState),
			slog.Int("altitude", int(altitude)),
			slog.Int64("airborne_threshold_agl", config.GetAirborneAltitudeAGL()),
			slog.String("computed_bay", bay),
			slog.Int("attempt", attempt+1),
		)

		if previousBay != bay {
			ensureTransitionLock()
		}
		sequence := int32(0)
		if existingStrip.Sequence != nil {
			sequence = *existingStrip.Sequence
		}
		var updated int64
		if appender, ok := s.fieldStore.(interface {
			UpdateAircraftPositionAndAppendBay(context.Context, int32, string, *float64, *float64, *int32, string, int32, int32) (int64, int32, error)
		}); ok && previousBay != bay {
			updated, sequence, err = appender.UpdateAircraftPositionAndAppendBay(ctx, session, callsign, &lat, &lon, &altitude, bay, existingStrip.Version, InitialOrderSpacing)
		} else {
			if previousBay != bay {
				sequence, err = s.nextSequenceAtEndOfBay(ctx, session, bay)
				if err != nil {
					return err
				}
			}
			updated, err = s.fieldStore.UpdateAircraftPositionAndBay(ctx, session, callsign, &lat, &lon, &altitude, bay, sequence, existingStrip.Version)
		}
		if err != nil {
			return err
		}
		shared.AddDBOperations(ctx, 1)
		if updated == 0 {
			slog.DebugContext(ctx, "Aircraft position update conflicted with a newer strip version",
				slog.String("callsign", callsign),
				slog.Int("attempt", attempt+1),
				slog.Int("version", int(existingStrip.Version)),
			)
			continue
		}

		now := time.Now().UTC()
		existingStrip.EuroscopeSeenAt = &now
		observedStrip = *existingStrip
		existingStrip.PositionLatitude = &lat
		existingStrip.PositionLongitude = &lon
		existingStrip.PositionAltitude = &altitude
		if previousBay != bay {
			existingStrip.Bay = bay
			existingStrip.Sequence = &sequence
			existingStrip.Version++
			s.sendStripUpdate(session, callsign, sequence, bay)
			if err := s.applyBayChangeEffects(ctx, session, callsign, previousBay, bay, true); err != nil {
				return err
			}
		}
		s.cacheStrip(ctx, existingStrip)
		positionStored = true
		break
	}

	if !positionStored {
		slog.WarnContext(ctx, "Aircraft position update abandoned after repeated version conflicts",
			slog.String("callsign", callsign),
			slog.Int("max_attempts", 2),
		)
		return &pgconn.PgError{Code: "40001", Message: "position update exhausted version retries"}
	}
	// Route ownership can depend on aircraft position. Recalculate it from this
	// coalesced position stream instead of every full EuroScope flight-plan
	// callback, which may arrive many times for the same radar update.
	if _, pending := s.routeRefreshPending.Load(routeRefreshKey); pending {
		routeRefreshNeeded = true
	}
	if routeRecalculator := s.getRouteRecalculator(); routeRecalculator != nil && routeRefreshNeeded {
		ensureTransitionLock()
		_, phase := otel.Tracer("position").Start(ctx, "position.route")
		if err := routeRecalculator.UpdateRouteForStripContext(ctx, callsign, session, true); err != nil {
			s.routeRefreshPending.Store(routeRefreshKey, struct{}{})
			// The position is already persisted and drives safety-critical lifecycle
			// observations below. A route refresh failure must not prevent those
			// transitions; a later position update will retry the recalculation.
			slog.WarnContext(ctx, "Failed to recalculate route after aircraft position update",
				slog.String("callsign", callsign),
				slog.Any("error", err),
			)
		} else {
			s.routeRefreshPending.Delete(routeRefreshKey)
		}
		phase.End()
	}

	// An EuroScope position is authoritative evidence that the operational
	// departure strip exists. Feed it into the stand lifecycle even when VATSIM
	// has only supplied a prefile; prefile provenance must not suppress the
	// EuroScope-first transition to a departure block.
	if s.departureObserver != nil &&
		strings.EqualFold(strings.TrimSpace(observedStrip.Origin), strings.TrimSpace(airport)) {
		err := func() error {
			ensureTransitionLock()
			_, phase := otel.Tracer("position").Start(ctx, "position.departure")
			defer phase.End()
			if err := s.departureObserver.ObserveDeparturePosition(ctx, session, &observedStrip, lat, lon); err != nil {
				return err
			}
			if observedStrip.State != nil {
				if err := s.releaseDepartureStandOnPush(ctx, session, &observedStrip, *observedStrip.State, airport); err != nil {
					return err
				}
			}
			return nil
		}()
		if err != nil {
			return err
		}
	}
	if s.arrivalObserver != nil && strings.EqualFold(strings.TrimSpace(observedStrip.Destination), strings.TrimSpace(airport)) {
		_, phase := otel.Tracer("position").Start(ctx, "position.aman")
		err := s.arrivalObserver.ObserveEuroScopePosition(ctx, session, &observedStrip, lat, lon, altitude)
		phase.End()
		if err != nil {
			return err
		}
	}

	if previousBay != bay {
		slog.DebugContext(ctx, "UpdateAircraftPosition: bay changed",
			slog.String("callsign", callsign),
			slog.String("from_bay", previousBay),
			slog.String("to_bay", bay),
		)
		assignedSquawk := ""
		if existingStrip.AssignedSquawk != nil {
			assignedSquawk = *existingStrip.AssignedSquawk
		}
		bound, err := s.workflowFor(ctx, session, airport)
		if err != nil {
			return err
		}
		request := airportworkflow.DepartureSquawk{Origin: existingStrip.Origin, Bay: bay, AssignedSquawk: assignedSquawk, ATD: workflowSnapshot(existingStrip).Annotations.ATD, Altitude: altitude}
		if bound.WantsDepartureSquawk(request) && s.esCommander != nil {
			slog.InfoContext(ctx, "Triggering automatic squawk generation",
				slog.Int("session", int(session)),
				slog.String("callsign", callsign),
				slog.String("trigger", "entered_not_cleared"),
			)
			if dispatchErr := shared.DispatchCommand(ctx, session, euroscope.GenerateSquawkEvent{Callsign: callsign}, func() { s.esCommander.SendGenerateSquawk(session, "", callsign) }); dispatchErr != nil {
				return dispatchErr
			}
		}
		if previousBay == shared.BAY_DEPART && bay == shared.BAY_AIRBORNE {
			return s.handleObservedDepartureTransition(ctx, session, &previousStrip, existingStrip, airport, false)
		}
	}

	if observedStrip.Destination == airport {
		ensureTransitionLock()
		_, phase := otel.Tracer("position").Start(ctx, "position.arrival")
		defer phase.End()
		return s.handleArrivalPositionUpdate(ctx, session, callsign, lat, lon, int64(altitude), &observedStrip)
	}

	return nil
}

type positionRouteRefreshKey struct {
	session  int32
	callsign string
}

func newPositionRouteRefreshKey(session int32, callsign string) positionRouteRefreshKey {
	return positionRouteRefreshKey{session: session, callsign: strings.ToUpper(strings.TrimSpace(callsign))}
}

// refreshRouteAfterArrivalBayChange recalculates a route that can depend on
// whether the arrival has vacated. The bay change is already stored, so a
// failure is retried on the next position update instead of being returned.
func (s *StripService) refreshRouteAfterArrivalBayChange(ctx context.Context, session int32, callsign string) {
	routeRecalculator := s.getRouteRecalculator()
	if routeRecalculator == nil {
		return
	}
	if err := routeRecalculator.UpdateRouteForStripContext(ctx, callsign, session, true); err != nil {
		s.routeRefreshPending.Store(newPositionRouteRefreshKey(session, callsign), struct{}{})
		slog.WarnContext(ctx, "Failed to recalculate route after arrival bay change",
			slog.String("callsign", callsign),
			slog.Any("error", err),
		)
	}
}

// positionMayChangeRoute reports whether a surveillance update changed an input
// used by route ownership. Departures do not use aircraft coordinates, and an
// arrival's route changes only when it crosses into a different ground sector
// (or its bay changes). Avoiding a full route reload for movement within the
// same sector removes several database reads from the high-frequency position
// path without delaying runway, stand, or lifecycle observations.
func positionMayChangeRoute(strip *internalModels.Strip, airport, previousBay, nextBay string, lat, lon float64) bool {
	if strip == nil || previousBay != nextBay {
		return true
	}
	if !strings.EqualFold(strings.TrimSpace(strip.Destination), strings.TrimSpace(airport)) {
		return false
	}
	if strip.PositionLatitude == nil || strip.PositionLongitude == nil {
		return true
	}
	if strip.Stand == nil || strings.TrimSpace(*strip.Stand) == "" {
		return false
	}
	if *strip.PositionLatitude == lat && *strip.PositionLongitude == lon {
		return false
	}

	previousRegion, previousErr := config.GetRegionForPosition(*strip.PositionLatitude, *strip.PositionLongitude)
	nextRegion, nextErr := config.GetRegionForPosition(lat, lon)
	previousUnsupported := errors.Is(previousErr, config.ErrUnsupportedRegion)
	nextUnsupported := errors.Is(nextErr, config.ErrUnsupportedRegion)
	if previousUnsupported && nextUnsupported {
		return false
	}
	if previousErr != nil || nextErr != nil {
		return true
	}

	previousSector, previousErr := config.GetSectorFromRegion(previousRegion, true)
	nextSector, nextErr := config.GetSectorFromRegion(nextRegion, true)
	if previousErr != nil || nextErr != nil {
		return true
	}
	return !strings.EqualFold(previousSector, nextSector)
}

// handleArrivalPositionUpdate detects landing and runway-vacated transitions for
// arrival strips using S2 runway polygon containment + altitude threshold.
func (s *StripService) handleArrivalPositionUpdate(ctx context.Context, session int32, callsign string, lat, lon float64, altitude int64, strip *internalModels.Strip) error {
	bound, err := s.workflowFor(ctx, session, "")
	if err != nil {
		return err
	}
	decision, err := bound.Observe(airportworkflow.Context{Session: session, Strip: workflowSnapshot(strip)}, airportworkflow.Observation{Kind: airportworkflow.ArrivalPosition, Latitude: lat, Longitude: lon, Altitude: int32(altitude)})
	if err != nil {
		return err
	}
	if decision.Bay != nil && *decision.Bay != strip.Bay {
		if err := s.MoveToBay(ctx, session, callsign, *decision.Bay, true); err != nil {
			return err
		}
		strip.Bay = *decision.Bay
		// The route was refreshed for this position before the bay changed, and
		// the remaining route can depend on whether the arrival has vacated.
		s.refreshRouteAfterArrivalBayChange(ctx, session, callsign)
	}
	if decision.Touchdown {
		aldt := time.Now().UTC().Format("1504")
		newCdm := strip.CdmData.Clone()
		newCdm.Aldt = &aldt
		if _, err := s.cdmStore.SetCdmData(ctx, session, callsign, newCdm); err != nil {
			return err
		}
		shared.PublishStripUpdate(ctx, s.publisher, session, callsign)
		if strip.Owner != nil {
			s.maybeDropArrivalTrackingInEuroscope(ctx, session, callsign, *strip.Owner)
		}
		s.autoAcceptPendingCoordination(ctx, session, strip)
	}
	return nil
}

// HandleTrackingControllerChanged processes a tracking controller change event,
// potentially accepting a coordination and moving the strip if it becomes airborne.
func (s *StripService) HandleTrackingControllerChanged(ctx context.Context, session int32, callsign string, trackingController string) error {
	if s.getControllerRepository() == nil {
		return errors.New("controller repository not configured")
	}
	if s.getCoordinationRepository() == nil {
		return errors.New("coordination repository not configured")
	}

	if _, err := s.fieldStore.UpdateTrackingController(ctx, session, callsign, trackingController); err != nil {
		return err
	}
	shared.AddDBOperations(ctx, 1)

	// Only act on assumption (non-empty tracking controller).
	if trackingController == "" {
		return nil
	}

	strip, available, err := s.getCachedStrip(ctx, session, callsign)
	if err != nil {
		return err
	}
	if !available {
		return nil
	}
	strip.TrackingController = trackingController

	// Resolve the assuming controller's position.
	assumingController, controllerAvailable, err := s.getCachedControllerByCallsign(ctx, session, trackingController)
	if err != nil {
		return err
	}
	assumingPosition := ""
	if controllerAvailable {
		assumingPosition = assumingController.Position
	}

	// Check for a pending coordination on this strip.
	coordination, err := s.coordRepo.GetByStripID(ctx, session, strip.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	coordFromPosition := ""
	acceptanceRejected := false
	if err == nil && coordination != nil {
		// The sender may assume the tag to initiate the handover.
		if assumingPosition == coordination.FromPosition {
			return nil
		}
		if assumingPosition != coordination.ToPosition && (coordination.FromEs || assumingPosition != "") {
			allowed, err := s.isMissedApproachFallbackTracker(ctx, session, strip, coordination, assumingController)
			if err != nil || !allowed {
				return err
			}
		}
		coordFromPosition = coordination.FromPosition
		if assumingPosition != "" {
			if err := s.acceptTrackedCoordination(ctx, session, strip, coordination, assumingPosition); err != nil {
				var rejected *shared.ActionRejection
				if !errors.As(err, &rejected) {
					slog.ErrorContext(ctx, "Failed to accept coordination on tracking controller change", slog.String("callsign", callsign), slog.Any("error", err))
					return nil
				}
				if coordination.FromEs || coordination.IsTagRequest || coordination.ToPosition != assumingPosition {
					return nil
				}
				acceptanceRejected = true
			}
		}
	}

	if strip.Bay != shared.BAY_AIRBORNE {
		return nil
	}

	// Arrivals that go AIRBORNE normally land in ARR_HIDDEN so the APP controller can
	// work them again. For missed-approach TWR->APP assumptions, restore the strip to
	// FINAL so TWR becomes the next controller again. Completed departures use HIDDEN_DEP.
	if s.getSessionRepository() == nil {
		return errors.New("session repository not configured")
	}
	sess, err := s.getCachedSession(ctx, session)
	if err != nil {
		return err
	}
	if sess == nil {
		return errors.New("session not found")
	}

	targetBay := shared.BAY_HIDDEN
	switch {
	case strings.EqualFold(strings.TrimSpace(strip.Destination), strings.TrimSpace(sess.Airport)):
		targetBay = shared.BAY_ARR_HIDDEN
	case strings.EqualFold(strings.TrimSpace(strip.Origin), strings.TrimSpace(sess.Airport)):
		targetBay = shared.BAY_HIDDEN_DEP
	}
	if targetBay == shared.BAY_ARR_HIDDEN && coordFromPosition != "" && isMissedApproachReturn(coordFromPosition, assumingPosition) {
		targetBay = shared.BAY_FINAL
	}
	if acceptanceRejected {
		// The frontend handles FINAL itself. Tracking still needs to hide
		// completed departures and arrivals accepted by fallback controllers.
		if targetBay != shared.BAY_HIDDEN_DEP && targetBay != shared.BAY_ARR_HIDDEN {
			return nil
		}
		hidden, err := s.orderingStore.HideAcceptedAirborneStrip(ctx, session, strip, assumingPosition, targetBay, InitialOrderSpacing)
		if err != nil || hidden == nil {
			return err
		}
		s.cacheStrip(ctx, hidden)
		s.sendStripUpdate(session, callsign, *hidden.Sequence, hidden.Bay)
		return s.applyBayChangeEffects(ctx, session, callsign, strip.Bay, hidden.Bay, true)
	}
	count, err := s.fieldStore.UpdateBay(ctx, session, callsign, targetBay, nil)
	if err != nil {
		return err
	}
	shared.AddDBOperations(ctx, 1)
	if count != 1 {
		return errors.New("failed to move airborne strip after tracking controller assumption")
	}

	if err := s.MoveToBay(ctx, session, callsign, targetBay, true); err != nil {
		return err
	}

	if targetBay == shared.BAY_FINAL && coordFromPosition != "" {
		s.applyMissedApproachOwnerFix(ctx, session, callsign, assumingPosition, coordFromPosition)
	}

	return nil
}

// isGndOnline returns true if at least one GND-section controller is active in the
// session, or if controllerRepo is not configured (safe default: no promotion).
func (s *StripService) isGndOnline(ctx context.Context, session int32) bool {
	if s.controllerRepo == nil {
		return true
	}
	controllers, err := s.listCachedControllers(ctx, session)
	if err != nil {
		return true
	}
	for _, c := range controllers {
		pos, posErr := config.GetPositionBasedOnFrequency(c.Position)
		if posErr == nil && pos.Section == "GND" {
			return true
		}
	}
	return false
}

// maybeMoveToLowerTwyDepOnTowerTransfer moves a departure strip from TAXI (upper TWY DEP)
// to TAXI_LWR (lower TWY DEP) when a transfer to a tower position is started. This must
// never run for arrivals, even if bad state somehow places them in the TAXI bay.
func (s *StripService) maybeMoveToLowerTwyDepOnTowerTransfer(ctx context.Context, session int32, strip *internalModels.Strip, targetPosition string) {
	if strip == nil || strip.Bay != shared.BAY_TAXI {
		return
	}

	sessionData, err := s.getCachedSession(ctx, session)
	if err != nil || sessionData == nil {
		return
	}
	bound, err := s.workflowFor(ctx, session, sessionData.Airport)
	if err != nil {
		return
	}
	targetIsTower := bound.Definition().PositionSection(targetPosition) == "TWR"
	decision, err := bound.Coordinate(airportworkflow.Context{Session: session, Strip: workflowSnapshot(strip)}, airportworkflow.Coordination{To: targetPosition, TargetIsTower: targetIsTower})
	if err != nil || !decision.PromoteTaxi {
		return
	}

	if err := s.MoveToBay(ctx, session, strip.Callsign, shared.BAY_TAXI_LWR, true); err != nil {
		slog.ErrorContext(ctx, "Failed to move strip from TAXI to TAXI_LWR on tower transfer",
			slog.String("callsign", strip.Callsign), slog.Any("error", err))
	}
}
