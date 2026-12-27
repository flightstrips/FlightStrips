package server

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/vatsim"
	"FlightStrips/pkg/helpers"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// This is dumb please optimize

type computedRouteState struct {
	NextOwners  []string
	NextDisplay *models.NextDisplay
	// RouteSectors are the sectors of the computed ground route, in order and
	// before trimming to the current owner. They say which sectors the flight
	// passes through, independent of who staffs them.
	RouteSectors []string
}

type resolvedRouteStage struct {
	Identifier     string
	Owner          string
	Display        *models.NextDisplay
	LogicalCarried bool
}

type routeOwnership struct {
	sectorToOwner   map[string]string
	ownerIdentifier map[string]string
}

type routeRadioState struct {
	workflow      *airportworkflow.Bound
	session       int32
	coverage      map[string]map[string]struct{}
	roleByPrimary map[string]string
}

func (s *Server) SelectNextControllerContext(ctx context.Context, sessionID int32, callsign, owner, sector string) error {
	sector = normalizeRouteSectorRef(sector)
	switch sector {
	case "AA", "GE", "GW", "TE", "TW":
	default:
		return errors.New("invalid next controller sector")
	}
	strip, err := routeStripForCallsign(ctx, s.stripRepo, sessionID, callsign)
	if err != nil {
		return err
	}
	if strip.Owner == nil || *strip.Owner != owner {
		return errors.New("cannot select next controller for a strip which is not assumed")
	}
	if strip.IsValidationLocked() {
		return errors.New("strip is locked by an active validation")
	}
	session, err := routeSessionByID(ctx, s.sessionRepo, sessionID)
	if err != nil {
		return err
	}
	owners, err := routeSectorOwners(ctx, s.sectorRepo, sessionID)
	if err != nil {
		return err
	}
	radio, err := s.workflowRadioStateForSession(ctx, session, s.controllerRepo, sessionID, s.frequencyProviders)
	if err != nil {
		return err
	}
	isArrival, _ := stripDirectionForSession(strip, session)
	stage, ok := resolveRouteStage(strip, session, sector, buildRouteOwnership(owners), nil, radio, isArrival)
	if !ok || stage.Owner == owner {
		return errors.New("requested next controller is not available")
	}
	nextOwners := []string{stage.Owner}
	rows, err := s.stripRepo.SetNextControllerSelection(ctx, sessionID, callsign, owner, sector, nextOwners, stage.Display)
	if err != nil {
		return err
	}
	if rows == 0 {
		return errors.New("cannot change next controller: ownership changed or coordination is pending")
	}
	strip.NextControllerSector = &sector
	strip.NextOwners = nextOwners
	strip.NextDisplay = cloneNextDisplay(stage.Display)
	s.frontendHub.SendOwnersUpdate(sessionID, callsign, owner, nextOwners, strip.PreviousOwners, cloneNextDisplay(stage.Display))
	return nil
}

func (s *Server) UpdateRouteForStrip(callsign string, sessionId int32, sendUpdate bool) error {
	return s.UpdateRouteForStripContext(context.Background(), callsign, sessionId, sendUpdate)
}

func (s *Server) UpdateRouteForStripContext(ctx context.Context, callsign string, sessionId int32, sendUpdate bool) error {
	stripRepo := s.stripRepo
	sessionRepo := s.sessionRepo

	slog.Debug("Route recalculation requested for strip",
		slog.Int("session", int(sessionId)),
		slog.String("callsign", callsign),
		slog.Bool("send_update", sendUpdate))

	strip, err := routeStripForCallsign(ctx, stripRepo, sessionId, callsign)
	if err != nil {
		return err
	}
	if s.coordRepo != nil {
		_, err := s.coordRepo.GetByStripID(ctx, sessionId, strip.ID)
		shared.AddDBOperations(ctx, 1)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
	}

	session, err := routeSessionByID(ctx, sessionRepo, sessionId)
	if err != nil {
		return err
	}

	owners, err := routeSectorOwners(ctx, s.sectorRepo, sessionId)
	if err != nil {
		return err
	}

	radio, err := s.workflowRadioStateForSession(ctx, session, s.controllerRepo, sessionId, s.frequencyProviders)
	if err != nil {
		return err
	}

	err = s.updateRouteForStripHelper(ctx, strip, session, owners, radio, sendUpdate)
	if err == nil {
		slog.Debug("Route recalculation finished for strip",
			slog.Int("session", int(sessionId)),
			slog.String("callsign", callsign),
			slog.Bool("send_update", sendUpdate))
	}
	return err
}

func (s *Server) ComputeNextOwnersForStripContext(ctx context.Context, strip *models.Strip, sessionId int32) ([]string, bool, error) {
	if strip == nil {
		return nil, false, nil
	}
	if s.coordRepo != nil && strip.ID != 0 {
		_, err := s.coordRepo.GetByStripID(ctx, sessionId, strip.ID)
		switch {
		case err == nil:
			return slices.Clone(strip.NextOwners), true, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, false, err
		}
	}

	session, err := routeSessionByID(ctx, s.sessionRepo, sessionId)
	if err != nil {
		return nil, false, err
	}

	owners, err := routeSectorOwners(ctx, s.sectorRepo, sessionId)
	if err != nil {
		return nil, false, err
	}

	radio, err := s.workflowRadioStateForSession(ctx, session, s.controllerRepo, sessionId, s.frequencyProviders)
	if err != nil {
		return nil, false, err
	}

	result, shouldUpdate, err := computeRouteStateForStrip(strip, session, owners, radio)
	if err != nil {
		return nil, false, err
	}

	return result.NextOwners, shouldUpdate, nil
}

func (s *Server) ComputeNextDisplayForStripContext(ctx context.Context, strip *models.Strip, sessionId int32) (*models.NextDisplay, error) {
	if strip == nil {
		return nil, nil
	}
	preserveRoute := false
	if s.coordRepo != nil {
		var err error
		if snapshot := shared.StripPublication(ctx, sessionId); snapshot != nil && snapshot.Strip.ID == strip.ID {
			if !snapshot.CoordinationPending {
				err = pgx.ErrNoRows
			}
		} else {
			_, err = s.coordRepo.GetByStripID(ctx, sessionId, strip.ID)
		}
		switch {
		case err == nil:
			if strip.NextDisplay != nil || len(strip.NextOwners) == 0 {
				return cloneNextDisplay(strip.NextDisplay), nil
			}
			// Rows created before route-display persistence may still have a pending
			// coordination and no stored display. Rebuild only the display below; the
			// pending coordination must continue to protect NextOwners from retargeting.
			preserveRoute = true
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, err
		}
	}

	session, err := routeSessionByID(ctx, s.sessionRepo, sessionId)
	if err != nil {
		return nil, err
	}

	owners, err := routeSectorOwners(ctx, s.sectorRepo, sessionId)
	if err != nil {
		return nil, err
	}

	radio, err := s.workflowRadioStateForSession(ctx, session, s.controllerRepo, sessionId, s.frequencyProviders)
	if err != nil {
		return nil, err
	}

	if preserveRoute {
		display, reliable := reconstructNextDisplayForPreservedRoute(strip, session, owners, radio)
		if reliable && display != nil && s.stripRepo != nil {
			if err := s.stripRepo.SetRouteState(ctx, sessionId, strip.Callsign, strip.NextOwners, display, strip.RouteSectors); err != nil {
				return nil, err
			}
			shared.AddDBOperations(ctx, 1)
			strip.NextDisplay = cloneNextDisplay(display)
		}
		return display, nil
	}

	result, _, err := computeRouteStateForStrip(strip, session, owners, radio)
	if err != nil {
		return nil, err
	}

	return cloneNextDisplay(result.NextDisplay), nil
}

// ComputeDepartureFrequencyForStripContext resolves the SID-specific airborne
// handover frequency for EFB. It deliberately does not use the strip's next
// ground-route display: that display represents the next controller on the
// airport route, while the EFB prompt is for the post-take-off controller.
func (s *Server) ComputeDepartureFrequencyForStripContext(ctx context.Context, strip *models.Strip, sessionID int32) (*string, error) {
	if strip == nil || strip.Sid == nil || strings.TrimSpace(*strip.Sid) == "" {
		return nil, nil
	}

	priority, err := config.GetAirborneControllerPriority(strings.TrimSpace(*strip.Sid))
	if err != nil {
		if errors.Is(err, config.ErrUnknownAirborneRoute) {
			return nil, nil
		}
		return nil, err
	}

	coverage, err := getCurrentControllerCoverage(ctx, s.controllerRepo, sessionID, s.frequencyProviders)
	if err != nil {
		return nil, err
	}

	onlineFrequencies := make(map[string]struct{})
	for _, controller := range coverage {
		if frequency := vatsim.NormalizeFrequency(controller.Frequency); frequency != "" {
			onlineFrequencies[frequency] = struct{}{}
		}
		for _, frequency := range controller.CoveredFrequencies {
			if frequency = vatsim.NormalizeFrequency(frequency); frequency != "" {
				onlineFrequencies[frequency] = struct{}{}
			}
		}
	}

	for _, positionName := range priority {
		position, err := config.GetPositionByName(positionName)
		if err != nil {
			continue
		}
		frequency := strings.TrimSpace(position.Frequency)
		if !isEfbAutoHandoverFrequency(frequency) {
			continue
		}
		if _, online := onlineFrequencies[vatsim.NormalizeFrequency(frequency)]; online {
			return &frequency, nil
		}
	}

	return nil, nil
}

func isEfbAutoHandoverFrequency(frequency string) bool {
	switch vatsim.NormalizeFrequency(frequency) {
	case vatsim.NormalizeFrequency("124.980"), vatsim.NormalizeFrequency("120.255"):
		return true
	default:
		return false
	}
}

func (s *Server) ComputeNextDisplaysForStripsContext(ctx context.Context, strips []*models.Strip, sessionId int32) error {
	if len(strips) == 0 {
		return nil
	}

	pendingStripIDs := make(map[int32]struct{})
	if s.coordRepo != nil {
		coordinations, err := s.coordRepo.ListBySession(ctx, sessionId)
		if err != nil {
			return err
		}
		for _, coordination := range coordinations {
			if coordination != nil {
				pendingStripIDs[coordination.StripID] = struct{}{}
			}
		}
	}

	needsRouteState := false
	for _, strip := range strips {
		if strip == nil {
			continue
		}
		_, pending := pendingStripIDs[strip.ID]
		if !pending || (strip.NextDisplay == nil && len(strip.NextOwners) > 0) {
			needsRouteState = true
			break
		}
	}
	if !needsRouteState {
		return nil
	}

	session, err := routeSessionByID(ctx, s.sessionRepo, sessionId)
	if err != nil {
		return err
	}

	owners, err := routeSectorOwners(ctx, s.sectorRepo, sessionId)
	if err != nil {
		return err
	}

	radio, err := s.workflowRadioStateForSession(ctx, session, s.controllerRepo, sessionId, s.frequencyProviders)
	if err != nil {
		return err
	}

	for _, strip := range strips {
		if strip == nil {
			continue
		}
		if _, pending := pendingStripIDs[strip.ID]; pending {
			if strip.NextDisplay == nil && len(strip.NextOwners) > 0 {
				display, reliable := reconstructNextDisplayForPreservedRoute(strip, session, owners, radio)
				if reliable && display != nil && s.stripRepo != nil {
					if err := s.stripRepo.SetRouteState(ctx, sessionId, strip.Callsign, strip.NextOwners, display, strip.RouteSectors); err != nil {
						return err
					}
					shared.AddDBOperations(ctx, 1)
				}
				strip.NextDisplay = display
			}
			continue
		}

		result, _, err := computeRouteStateForStrip(strip, session, owners, radio)
		if err != nil {
			return err
		}

		strip.NextDisplay = cloneNextDisplay(result.NextDisplay)
	}

	return nil
}

func reconstructNextDisplayForPreservedRoute(strip *models.Strip, session *models.Session, owners []*models.SectorOwner, radio routeRadioState) (*models.NextDisplay, bool) {
	if strip == nil || session == nil || len(strip.NextOwners) == 0 {
		return nil, false
	}

	preservedOwner := strip.NextOwners[0]
	result, shouldUpdate, err := computeRouteStateForStrip(strip, session, owners, radio)
	if err == nil && shouldUpdate && len(result.NextOwners) > 0 &&
		vatsim.NormalizeFrequency(result.NextOwners[0]) == vatsim.NormalizeFrequency(preservedOwner) {
		return cloneNextDisplay(result.NextDisplay), true
	}

	return buildConfiguredOwnerDisplay(strip, session, preservedOwner, buildRouteOwnership(owners), radio), false
}

// UpdateRoutesForSession recalculates routes for all strips in the session.
// sendUpdate controls whether frontend clients are notified of the updated route ownership.
func (s *Server) UpdateRoutesForSession(sessionId int32, sendUpdate bool) error {
	unlock := s.sessionLocks.lock(sessionId)
	defer unlock()

	return s.updateRoutesForSessionContextUnlocked(context.Background(), sessionId, sendUpdate)
}

func (s *Server) updateRoutesForSessionContextUnlocked(ctx context.Context, sessionId int32, sendUpdate bool) error {
	return s.updateRoutesForSessionWithInputsContextUnlocked(ctx, sessionId, sendUpdate, nil)
}

func (s *Server) updateRoutesForSessionWithInputsContextUnlocked(ctx context.Context, sessionId int32, sendUpdate bool, inputs *routeSessionInputs) error {
	stripRepo := s.stripRepo

	slog.Debug("Route recalculation requested for session",
		slog.Int("session", int(sessionId)),
		slog.Bool("send_update", sendUpdate))

	strips, err := stripRepo.List(ctx, sessionId)
	if err != nil {
		return err
	}

	if inputs == nil {
		loaded, err := s.loadRouteSessionInputs(ctx, sessionId)
		if err != nil {
			return err
		}
		inputs = &loaded
	}

	pendingStripIDs := make(map[int32]struct{})
	if s.coordRepo != nil {
		coordinations, err := s.coordRepo.ListBySession(ctx, sessionId)
		if err != nil {
			return err
		}
		for _, coordination := range coordinations {
			if coordination != nil {
				pendingStripIDs[coordination.StripID] = struct{}{}
			}
		}
	}

	slog.Debug("Route recalculation loaded strips for session",
		slog.Int("session", int(sessionId)),
		slog.Int("strip_count", len(strips)),
		slog.Bool("send_update", sendUpdate))

	for _, strip := range strips {
		if _, pending := pendingStripIDs[strip.ID]; pending {
			continue
		}
		err := s.updateRouteForStripHelper(ctx, strip, inputs.session, inputs.owners, inputs.radio, sendUpdate)
		if err != nil {
			return err
		}
	}

	fingerprint, err := buildRouteInputFingerprint(inputs.session, inputs.owners, inputs.radio)
	if err != nil {
		return err
	}
	s.storeRouteInputs(sessionId, fingerprint)

	slog.Debug("Route recalculation completed for session",
		slog.Int("session", int(sessionId)),
		slog.Int("strip_count", len(strips)),
		slog.Bool("send_update", sendUpdate))

	return nil
}

func (s *Server) updateRouteForStripHelper(ctx context.Context, strip *models.Strip, session *models.Session, owners []*models.SectorOwner, radio routeRadioState, sendUpdate bool) error {
	result, shouldUpdate, err := computeRouteStateForStrip(strip, session, owners, radio)
	if err != nil {
		return err
	}
	if !shouldUpdate {
		return nil
	}

	nextOwnersChanged := !slices.Equal(strip.NextOwners, result.NextOwners)
	nextDisplayChanged := !nextDisplaysEqual(strip.NextDisplay, result.NextDisplay)
	routeSectorsChanged := !slices.Equal(strip.RouteSectors, result.RouteSectors)
	if !nextOwnersChanged && !nextDisplayChanged && !routeSectorsChanged {
		slog.Debug("Route recalculation produced no route-display change",
			slog.Int("session", int(session.ID)),
			slog.String("callsign", strip.Callsign),
			slog.Any("next_owners", result.NextOwners),
			slog.Any("next_display", result.NextDisplay))
		return nil
	}

	slog.Debug("Route recalculation updated route display",
		slog.Int("session", int(session.ID)),
		slog.String("callsign", strip.Callsign),
		slog.Any("previous_next_owners", strip.NextOwners),
		slog.Any("next_owners", result.NextOwners),
		slog.Any("previous_next_display", strip.NextDisplay),
		slog.Any("next_display", result.NextDisplay))

	if err := s.stripRepo.SetRouteState(ctx, session.ID, strip.Callsign, result.NextOwners, result.NextDisplay, result.RouteSectors); err != nil {
		return err
	}
	strip.NextOwners = slices.Clone(result.NextOwners)
	strip.NextDisplay = cloneNextDisplay(result.NextDisplay)
	strip.RouteSectors = slices.Clone(result.RouteSectors)

	shared.AddDBOperations(ctx, 1)
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		if existing := syncState.ExistingStrips[strip.Callsign]; existing != nil {
			existing.NextOwners = slices.Clone(result.NextOwners)
			existing.NextDisplay = cloneNextDisplay(result.NextDisplay)
			existing.RouteSectors = slices.Clone(result.RouteSectors)
		}
	}
	if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil && messageState.ExistingStrips != nil {
		if existing := messageState.ExistingStrips[strings.ToUpper(strings.TrimSpace(strip.Callsign))]; existing != nil {
			existing.NextOwners = slices.Clone(result.NextOwners)
			existing.NextDisplay = cloneNextDisplay(result.NextDisplay)
			existing.RouteSectors = slices.Clone(result.RouteSectors)
		}
	}

	if sendUpdate {
		owner := ""
		if strip.Owner != nil {
			owner = *strip.Owner
		}
		s.frontendHub.SendRouteOwnersUpdate(session.ID, strip.Callsign, owner, result.NextOwners, strip.PreviousOwners, cloneNextDisplay(result.NextDisplay), result.RouteSectors)
	}

	return nil
}

func computeNextOwnersForStrip(strip *models.Strip, session *models.Session, owners []*models.SectorOwner) ([]string, bool, error) {
	result, shouldUpdate, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
	if err != nil {
		return nil, false, err
	}

	return result.NextOwners, shouldUpdate, nil
}

func computeRouteStateForStrip(strip *models.Strip, session *models.Session, owners []*models.SectorOwner, radio routeRadioState) (computedRouteState, bool, error) {
	isArrival, isLocal := stripDirectionForSession(strip, session)
	currentOwner := helpers.ValueOrDefault(strip.Owner)
	currentStand := helpers.ValueOrDefault(strip.Stand)
	currentRunway := helpers.ValueOrDefault(strip.Runway)

	slog.Debug("Recalculating strip route",
		slog.Int("session", int(session.ID)),
		slog.String("callsign", strip.Callsign),
		slog.Bool("is_arrival", isArrival),
		slog.String("owner", currentOwner),
		slog.String("stand", currentStand),
		slog.String("runway", currentRunway),
		slog.Any("current_next_owners", strip.NextOwners))

	// A shared VATSIM feed can contain traffic that neither departs from nor
	// arrives at this session's airport. It has no local ground route.
	if !isLocal {
		slog.Debug("Clearing route for traffic unrelated to session airport",
			slog.Int("session", int(session.ID)),
			slog.String("callsign", strip.Callsign),
			slog.String("origin", strip.Origin),
			slog.String("destination", strip.Destination))
		return computedRouteState{}, true, nil
	}

	// A completed departure can remain in the shared EuroScope feed after it has
	// left the airport, and its stand field may then refer to the destination
	// airport. It no longer has a local ground route. Apply this in the central
	// route computer so initial strip syncs and every later recalculation path use
	// the same guard as the bay/stand lifecycle.
	if !isArrival && departureIsOutsideRouteArea(strip) {
		slog.Debug("Clearing route for departure outside session airport",
			slog.Int("session", int(session.ID)),
			slog.String("callsign", strip.Callsign),
			slog.Float64("latitude", helpers.ValueOrDefault(strip.PositionLatitude)),
			slog.Float64("longitude", helpers.ValueOrDefault(strip.PositionLongitude)))
		return computedRouteState{}, true, nil
	}

	if strip.NextControllerSector != nil {
		stage, ok := resolveRouteStage(strip, session, *strip.NextControllerSector, buildRouteOwnership(owners), nil, radio, isArrival)
		// A manual next-controller selection does not change the ground route.
		routeSectors := slices.Clone(strip.RouteSectors)
		if ok && stage.Owner != currentOwner {
			return computedRouteState{NextOwners: []string{stage.Owner}, NextDisplay: cloneNextDisplay(stage.Display), RouteSectors: routeSectors}, true, nil
		}
		return computedRouteState{RouteSectors: routeSectors}, true, nil
	}

	// Departures require a runway to compute a route.
	if !isArrival && (strip.Runway == nil || *strip.Runway == "") {
		slog.Debug("Skipping route recalculation for departure without runway",
			slog.Int("session", int(session.ID)),
			slog.String("callsign", strip.Callsign))
		return computedRouteState{}, true, nil
	}
	if !isArrival && strings.TrimSpace(currentStand) == "" {
		slog.Debug("Skipping route recalculation for departure without stand",
			slog.Int("session", int(session.ID)),
			slog.String("callsign", strip.Callsign))
		return computedRouteState{}, true, nil
	}

	var route config.ResolvedRoute
	ownership := buildRouteOwnership(owners)
	arrivalRunways := arrivalRouteRunwaysForStrip(strip, session, ownership)

	if !isArrival {
		departureRunways := departureRouteRunways(strip, session)
		var success bool
		route, success = config.ComputeDepartureRoute(
			departureRunways,
			currentStand,
			currentRunway,
		)
		if !success {
			_, _, routeDiagnostics := config.ComputeDepartureRouteWithDiagnostics(
				departureRunways,
				currentStand,
				currentRunway,
			)
			slog.Warn("Could not compute complete departure route for strip",
				slog.Int("session", int(session.ID)),
				slog.String("session_name", session.Name),
				slog.String("airport", session.Airport),
				slog.String("callsign", strip.Callsign),
				slog.Int("strip_id", int(strip.ID)),
				slog.Int("strip_version", int(strip.Version)),
				slog.String("origin", strip.Origin),
				slog.String("destination", strip.Destination),
				slog.String("sid", helpers.ValueOrDefault(strip.Sid)),
				slog.String("owner", currentOwner),
				slog.String("runway", currentRunway),
				slog.String("stand", currentStand),
				slog.Any("active_runways", departureRunways),
				slog.Any("active_departure_runways", session.ActiveRunways.DepartureRunways),
				slog.Any("active_arrival_runways", session.ActiveRunways.ArrivalRunways),
				slog.Any("runway_status", session.ActiveRunways.RunwayStatus),
				slog.String("route_failure_reason", routeDiagnostics.FailureReason),
				slog.String("normalized_runway", routeDiagnostics.NormalizedRunway),
				slog.Int("candidate_route_count", routeDiagnostics.CandidateCount),
				slog.String("stand_parse_error", routeDiagnostics.StandParseError),
				slog.Any("route_candidates", routeDiagnostics.Candidates),
				slog.Any("previous_owners", strip.PreviousOwners),
				slog.Any("next_owners", strip.NextOwners))
			return computedRouteState{}, false, nil
		}
	} else if strip.Stand == nil || *strip.Stand == "" {
		// No stand yet: use the receiving tower sector so the strip always has
		// at least the tower controller as its next owner.
		towerSector, ok := config.GetArrivalTowerSector(arrivalRunways)
		if !ok {
			if len(session.ActiveRunways.ArrivalRunways) == 0 {
				slog.Debug("Skipping arrival route recalculation until arrival runways are configured",
					slog.Int("session", int(session.ID)),
					slog.String("callsign", strip.Callsign))
				return computedRouteState{}, true, nil
			}
			slog.Warn("Skipping arrival route recalculation because no arrival tower sector is configured",
				slog.Int("session", int(session.ID)),
				slog.String("callsign", strip.Callsign))
			return computedRouteState{}, false, nil
		}
		slog.Debug("Arrival route recalculation is using tower fallback because stand is empty",
			slog.Int("session", int(session.ID)),
			slog.String("callsign", strip.Callsign))
		route.Path = []string{towerSector}
	} else if ownerRoute, ok := arrivalRouteFollowingOwner(strip, session, arrivalRunways, ownership, radio); ok {
		route = ownerRoute
	} else {
		region, err := config.GetRegionForPosition(helpers.ValueOrDefault(strip.PositionLatitude), helpers.ValueOrDefault(strip.PositionLongitude))
		if errors.Is(err, config.ErrUnsupportedRegion) {
			// Arrival is still airborne (outside known ground regions) but already has
			// a stand assigned. Use the receiving tower sector as the start of the
			// stand route so the route can still continue onward to apron/ground.
			towerSector, ok := config.GetArrivalTowerSector(arrivalRunways)
			if !ok {
				slog.Warn("Skipping arrival route recalculation because no arrival tower sector is configured for airborne fallback",
					slog.Int("session", int(session.ID)),
					slog.String("callsign", strip.Callsign),
					slog.String("stand", currentStand))
				return computedRouteState{}, false, nil
			}

			slog.Debug("Arrival route recalculation is using tower fallback as route start because aircraft position is outside supported regions",
				slog.Int("session", int(session.ID)),
				slog.String("callsign", strip.Callsign),
				slog.String("stand", currentStand),
				slog.String("tower_sector", towerSector))

			var success bool
			route, success = config.ComputeToStand(arrivalRunways, towerSector, currentStand)
			if !success {
				slog.Warn("Arrival route recalculation could not build full route from tower fallback start; using tower-only fallback",
					slog.Int("session", int(session.ID)),
					slog.String("callsign", strip.Callsign),
					slog.String("stand", currentStand),
					slog.String("tower_sector", towerSector))
				route.Path = []string{towerSector}
			}
		} else if err != nil {
			return computedRouteState{}, false, err
		} else {
			sector, err := config.GetSectorFromRegion(region, isArrival)
			if err != nil {
				slog.Warn("Sector not found based on region", slog.String("callsign", strip.Callsign), slog.String("region", region.Name))
				return computedRouteState{}, false, nil
			}

			// Use only arrival runways to select the correct arrival route.
			// Mixing in departure runways can cause the wrong cargo route to match.
			var success bool
			route, success = config.ComputeToStand(arrivalRunways, sector, helpers.ValueOrDefault(strip.Stand))
			if !success {
				// The aircraft can be in a sector that its own runway's route does
				// not pass through. The session's routes may still cover it.
				route, success = config.ComputeToStand(session.ActiveRunways.ArrivalRunways, sector, helpers.ValueOrDefault(strip.Stand))
			}

			if !success {
				runway := helpers.ValueOrDefault(strip.Runway)
				stand := helpers.ValueOrDefault(strip.Stand)
				slog.Warn("Could not compute route for strip",
					slog.String("callsign", strip.Callsign),
					slog.String("sector", sector),
					slog.Bool("is_arrival", isArrival),
					slog.String("runway", runway),
					slog.String("stand", stand))

				// Fall back to the tower sector so arrivals always have at least
				// the receiving tower controller, even when the full route fails.
				if towerSector, ok := config.GetArrivalTowerSector(arrivalRunways); ok {
					route = config.ResolvedRoute{Path: []string{towerSector}}
				} else {
					return computedRouteState{}, false, nil
				}
			}
		}
	}

	stages := make([]resolvedRouteStage, 0, len(route.Path)+1)
	for _, sector := range route.Path {
		stage, ok := resolveRouteStage(strip, session, sector, ownership, route.OwnerOverrides, radio, isArrival)
		if !ok {
			continue
		}
		if len(stages) > 0 && vatsim.NormalizeFrequency(stages[len(stages)-1].Owner) == vatsim.NormalizeFrequency(stage.Owner) {
			previous := &stages[len(stages)-1]
			if strings.EqualFold(previous.Identifier, "SQ") &&
				strings.EqualFold(stage.Identifier, "AD") &&
				previous.LogicalCarried &&
				stage.LogicalCarried &&
				previous.Display != nil {
				previous.Identifier = "AD"
				previous.Display.Label = config.GetSectorDisplayName("AD")
			}
			continue
		}
		stages = append(stages, stage)
	}

	if !isArrival && strip.Sid != nil && *strip.Sid != "" {
		as, err := config.GetAirborneSector(*strip.Sid)
		if err != nil {
			slog.Debug("Error getting airborne frequency", slog.String("sid", *strip.Sid), slog.Any("error", err))
		} else if owner, ok := ownership.sectorToOwner[normalizeRouteSectorRef(as)]; ok {
			if !slices.ContainsFunc(stages, func(stage resolvedRouteStage) bool {
				return vatsim.NormalizeFrequency(stage.Owner) == vatsim.NormalizeFrequency(owner)
			}) {
				stages = append(stages, resolvedRouteStage{
					Owner:   owner,
					Display: buildRouteNextDisplay(strip, session, as, owner, radio.coverage[vatsim.NormalizeFrequency(owner)], isArrival),
				})
			}
		}
	}

	if currentOwner != "" {
		index := resolveCurrentRouteStageIndex(stages, currentOwner, strip.PreviousOwners)
		if index != -1 {
			// Trim everything up to and including the current owner.
			// The owner already holds the strip, so neither the owner nor any earlier
			// position in the route should appear in next_owners.
			stages = stages[index+1:]
		}
	}

	actualRoute := make([]string, 0, len(stages))
	for _, stage := range stages {
		actualRoute = append(actualRoute, stage.Owner)
	}
	var nextDisplay *models.NextDisplay
	if len(stages) > 0 {
		nextDisplay = stages[0].Display
	}

	routeSectors := route.FullPath
	if routeSectors == nil {
		// A tower-only fallback has no configured route.
		routeSectors = route.Path
	}
	return computedRouteState{
		NextOwners:   actualRoute,
		NextDisplay:  cloneNextDisplay(nextDisplay),
		RouteSectors: slices.Clone(routeSectors),
	}, true, nil
}

// arrivalRouteFollowingOwner returns the route of an arrival whose route is
// configured to follow its owner. The landing runway can lie in the area of a
// later sector, so the position does not show how far the strip has come. The
// complete route is returned for trimming by owner. Once the aircraft has
// vacated and nobody on the route has the strip, the tower is done with it and
// the position decides which later step comes next, if it is in one of them.
func arrivalRouteFollowingOwner(strip *models.Strip, session *models.Session, runways []string, ownership routeOwnership, radio routeRadioState) (config.ResolvedRoute, bool) {
	towerSector, ok := config.GetArrivalTowerSector(runways)
	if !ok {
		return config.ResolvedRoute{}, false
	}
	route, ok := config.ComputeToStand(runways, towerSector, helpers.ValueOrDefault(strip.Stand))
	if !ok || !route.FollowOwner {
		return config.ResolvedRoute{}, false
	}
	if strip.Bay != shared.BAY_TWY_ARR && strip.Bay != shared.BAY_STAND {
		return route, true
	}
	owner := vatsim.NormalizeFrequency(helpers.ValueOrDefault(strip.Owner))
	onRoute := owner != "" && slices.ContainsFunc(route.Path, func(sector string) bool {
		stage, ok := resolveRouteStage(strip, session, sector, ownership, route.OwnerOverrides, radio, true)
		return ok && vatsim.NormalizeFrequency(stage.Owner) == owner
	})
	if !onRoute && len(route.Path) > 1 {
		route.Path = route.Path[1:]
		region, err := config.GetRegionForPosition(helpers.ValueOrDefault(strip.PositionLatitude), helpers.ValueOrDefault(strip.PositionLongitude))
		if err == nil {
			if sector, err := config.GetSectorFromRegion(region, true); err == nil {
				if index := slices.Index(route.Path, sector); index >= 0 {
					route.Path = route.Path[index:]
				}
			}
		}
	}
	return route, true
}

func departureIsOutsideRouteArea(strip *models.Strip) bool {
	if strip == nil || strip.PositionLatitude == nil || strip.PositionLongitude == nil ||
		(*strip.PositionLatitude == 0 && *strip.PositionLongitude == 0) {
		return false
	}

	airportLatitude, airportLongitude := config.GetAirportCoordinates()
	return shared.GetDistance(
		*strip.PositionLatitude,
		*strip.PositionLongitude,
		airportLatitude,
		airportLongitude,
	) > shared.RelevantDistance
}

func resolveRouteStage(
	strip *models.Strip,
	session *models.Session,
	sector string,
	ownership routeOwnership,
	ownerOverrides map[string]string,
	radio routeRadioState,
	isArrival bool,
) (resolvedRouteStage, bool) {
	normalizedSector := normalizeRouteSectorRef(sector)
	if normalizedSector == "" {
		return resolvedRouteStage{}, false
	}
	// Keep route trimming aligned with clearance assignment, including CLR DEL
	// carrying the planner role. Legacy callers without radio state still use
	// the configured sector ownership below.
	if !isArrival && normalizedSector == "SQ" && radio.workflow != nil && radio.coverage != nil {
		if resolution, handled := resolveWorkflowSequenceTarget(radio); handled {
			if resolution == nil {
				return resolvedRouteStage{}, false
			}
			return resolvedRouteStage{Identifier: resolution.Identifier, Owner: resolution.Owner, Display: cloneNextDisplay(resolution.Display), LogicalCarried: resolution.LogicalCarried}, true
		}
	}

	if overrideTarget, ok := ownerOverrides[normalizedSector]; ok {
		owner, ok := ownership.sectorToOwner[normalizeRouteSectorRef(overrideTarget)]
		if !ok {
			return resolvedRouteStage{}, false
		}
		return resolvedRouteStage{
			Identifier: sector,
			Owner:      owner,
			Display:    buildRouteNextDisplay(strip, session, overrideTarget, owner, radio.coverage[vatsim.NormalizeFrequency(owner)], isArrival),
		}, true
	}

	resolution := resolveOwnedHandoverTarget(sector, strip, session, ownership, radio)
	if resolution == nil {
		return resolvedRouteStage{}, false
	}
	return resolvedRouteStage{
		Identifier:     resolution.Identifier,
		Owner:          resolution.Owner,
		Display:        cloneNextDisplay(resolution.Display),
		LogicalCarried: resolution.LogicalCarried,
	}, true
}

func buildConfiguredOwnerDisplay(strip *models.Strip, session *models.Session, owner string, ownership routeOwnership, radio routeRadioState) *models.NextDisplay {
	normalizedOwner := vatsim.NormalizeFrequency(owner)
	identifier := ""
	if role := strings.TrimSpace(radio.roleByPrimary[normalizedOwner]); role != "" {
		isArrival, isLocal := stripDirectionForSession(strip, session)
		if !isLocal {
			return nil
		}
		active := routeActiveRunwaysForStrip(strip, session, isArrival)
		if resolved, ok := config.GetPositionLogicalIdentifier(active, role, isArrival); ok {
			identifier = resolved
		}
	}
	if identifier == "" {
		identifier = strings.TrimSpace(ownership.ownerIdentifier[normalizedOwner])
	}
	if identifier == "" {
		return nil
	}

	frequency, ok := resolveLogicalSectorFrequency(identifier, strip, session)
	if !ok {
		return nil
	}
	if !ownerCarriesFrequency(owner, frequency, radio.coverage) {
		return nil
	}
	return &models.NextDisplay{
		Label:     config.GetSectorDisplayName(identifier),
		Frequency: frequency,
	}
}

func stripDirectionForSession(strip *models.Strip, session *models.Session) (isArrival bool, isLocal bool) {
	if strip == nil || session == nil {
		return false, false
	}
	airport := strings.TrimSpace(session.Airport)
	if airport == "" {
		return false, false
	}
	if strings.EqualFold(strings.TrimSpace(strip.Destination), airport) {
		return true, true
	}
	if strings.EqualFold(strings.TrimSpace(strip.Origin), airport) {
		return false, true
	}
	return false, false
}

func resolveCurrentRouteStageIndex(stages []resolvedRouteStage, currentOwner string, previousOwners []string) int {
	normalizedCurrent := vatsim.NormalizeFrequency(currentOwner)
	if normalizedCurrent == "" {
		return -1
	}

	history := make([]string, 0, len(previousOwners)+1)
	for _, owner := range previousOwners {
		normalized := vatsim.NormalizeFrequency(owner)
		if normalized != "" {
			history = append(history, normalized)
		}
	}
	history = append(history, normalizedCurrent)
	// Freeing and assuming a strip again records the same owner twice. That is
	// one visit, not a second pass through a sector the route visits twice.
	history = slices.Compact(history)

	bestIndex := -1
	bestMatched := -1
	for candidate, stage := range stages {
		if vatsim.NormalizeFrequency(stage.Owner) != normalizedCurrent {
			continue
		}

		matched := 1
		stageIndex := candidate - 1
		for historyIndex := len(history) - 2; historyIndex >= 0 && stageIndex >= 0; historyIndex-- {
			for stageIndex >= 0 && vatsim.NormalizeFrequency(stages[stageIndex].Owner) != history[historyIndex] {
				stageIndex--
			}
			if stageIndex >= 0 {
				matched++
				stageIndex--
			}
		}
		if matched > bestMatched {
			bestMatched = matched
			bestIndex = candidate
		}
	}
	return bestIndex
}

func resolveRouteSectorOwner(sector string, sectorToOwner map[string]string, ownerOverrides map[string]string) (string, bool) {
	normalizedSector := normalizeRouteSectorRef(sector)
	if normalizedSector == "" {
		return "", false
	}

	if overrideTarget, ok := ownerOverrides[normalizedSector]; ok {
		if owner, ok := sectorToOwner[normalizeRouteSectorRef(overrideTarget)]; ok {
			return owner, true
		}
	}

	owner, ok := sectorToOwner[normalizedSector]
	return owner, ok
}

func normalizeRouteSectorRef(sector string) string {
	return strings.ToUpper(strings.TrimSpace(sector))
}

func buildRouteNextDisplay(strip *models.Strip, session *models.Session, sectorRef string, owner string, coveredFrequencies map[string]struct{}, isArrival bool) *models.NextDisplay {
	active := routeActiveRunwaysForStrip(strip, session, isArrival)

	if frequency, ok := config.GetSectorDisplayFrequency(active, sectorRef, isArrival); ok {
		normalizedFrequency := vatsim.NormalizeFrequency(frequency)
		normalizedOwner := vatsim.NormalizeFrequency(owner)
		if normalizedFrequency != normalizedOwner {
			if coveredFrequencies == nil {
				return nil
			}
			if _, ok := coveredFrequencies[normalizedFrequency]; !ok {
				return nil
			}
		}

		return &models.NextDisplay{
			Label:     config.GetSectorDisplayName(sectorRef),
			Frequency: frequency,
		}
	}

	return nil
}

func routeRadioStateForSession(ctx context.Context, controllerRepo repository.ControllerRepository, sessionId int32, frequencyProviders []TransceiverLookup) (routeRadioState, error) {
	if controllerRepo == nil {
		return routeRadioState{
			coverage:      map[string]map[string]struct{}{},
			roleByPrimary: map[string]string{},
		}, nil
	}

	controllerCoverage, err := getCurrentControllerCoverage(ctx, controllerRepo, sessionId, frequencyProviders)
	if err != nil {
		return routeRadioState{}, err
	}

	result := routeRadioState{
		coverage:      make(map[string]map[string]struct{}, len(controllerCoverage)),
		roleByPrimary: make(map[string]string, len(controllerCoverage)),
	}
	for _, controller := range controllerCoverage {
		primaryFrequency := vatsim.NormalizeFrequency(controller.Frequency)
		if primaryFrequency == "" {
			continue
		}

		covered := make(map[string]struct{}, len(controller.CoveredFrequencies))
		for _, coveredFrequency := range controller.CoveredFrequencies {
			normalizedCoveredFrequency := vatsim.NormalizeFrequency(coveredFrequency)
			if normalizedCoveredFrequency == "" {
				continue
			}
			covered[normalizedCoveredFrequency] = struct{}{}
		}
		result.coverage[primaryFrequency] = covered
		result.roleByPrimary[primaryFrequency] = controller.Name
	}

	return result, nil
}

func cloneNextDisplay(nextDisplay *models.NextDisplay) *models.NextDisplay {
	if nextDisplay == nil {
		return nil
	}

	clone := *nextDisplay
	return &clone
}

func nextDisplaysEqual(left, right *models.NextDisplay) bool {
	if left == nil || right == nil {
		return left == right
	}

	return left.Label == right.Label && left.Frequency == right.Frequency
}

type routeStripReader interface {
	GetByCallsign(ctx context.Context, session int32, callsign string) (*models.Strip, error)
}

func routeStripForCallsign(ctx context.Context, stripRepo routeStripReader, sessionId int32, callsign string) (*models.Strip, error) {
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.ExistingStrips != nil {
		if strip := syncState.ExistingStrips[callsign]; strip != nil {
			return strip, nil
		}
	}
	if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil && messageState.ExistingStrips != nil {
		if strip := messageState.ExistingStrips[strings.ToUpper(strings.TrimSpace(callsign))]; strip != nil {
			return strip, nil
		}
	}
	strip, err := stripRepo.GetByCallsign(ctx, sessionId, callsign)
	if err == nil {
		shared.AddDBOperations(ctx, 1)
		if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil {
			if messageState.ExistingStrips == nil {
				messageState.ExistingStrips = make(map[string]*models.Strip)
			}
			messageState.ExistingStrips[strings.ToUpper(strings.TrimSpace(callsign))] = strip
		}
	}
	return strip, err
}

func routeSessionByID(ctx context.Context, sessionRepo repository.SessionRepository, sessionId int32) (*models.Session, error) {
	if snapshot := shared.StripPublication(ctx, sessionId); snapshot != nil {
		return snapshot.Session, nil
	}
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.Session != nil && syncState.Session.ID == sessionId {
		return syncState.Session, nil
	}
	if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil && messageState.Session != nil && messageState.Session.ID == sessionId {
		return messageState.Session, nil
	}
	session, err := sessionRepo.GetByID(ctx, sessionId)
	if err == nil {
		shared.AddDBOperations(ctx, 1)
		if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil {
			messageState.Session = session
		}
	}
	return session, err
}

func routeSectorOwners(ctx context.Context, sectorRepo repository.SectorOwnerRepository, sessionId int32) ([]*models.SectorOwner, error) {
	if snapshot := shared.StripPublication(ctx, sessionId); snapshot != nil {
		return snapshot.SectorOwners, nil
	}
	if syncState := shared.GetSyncState(ctx); syncState != nil && syncState.SectorOwners != nil {
		owners := make([]*models.SectorOwner, 0, len(syncState.SectorOwners))
		for _, owner := range syncState.SectorOwners {
			owners = append(owners, owner)
		}
		return owners, nil
	}
	if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil && messageState.SectorOwners != nil {
		owners := make([]*models.SectorOwner, 0, len(messageState.SectorOwners))
		for _, owner := range messageState.SectorOwners {
			owners = append(owners, owner)
		}
		return owners, nil
	}

	owners, err := sectorRepo.ListBySession(ctx, sessionId)
	if err != nil {
		return nil, err
	}
	shared.AddDBOperations(ctx, 1)
	if syncState := shared.GetSyncState(ctx); syncState != nil {
		syncState.SectorOwners = make(map[string]*models.SectorOwner, len(owners))
		for _, owner := range owners {
			syncState.SectorOwners[owner.Position] = owner
		}
	}
	if messageState := shared.GetWebsocketMessageState(ctx); messageState != nil {
		messageState.SectorOwners = make(map[string]*models.SectorOwner, len(owners))
		for _, owner := range owners {
			messageState.SectorOwners[owner.Position] = owner
		}
	}
	return owners, nil
}

func (s *Server) workflowRadioStateForSession(ctx context.Context, model *models.Session, controllers repository.ControllerRepository, session int32, providers []TransceiverLookup) (routeRadioState, error) {
	radio, err := routeRadioStateForSession(ctx, controllers, session, providers)
	if err != nil {
		return radio, err
	}
	if s.workflows == nil {
		return radio, nil
	}
	bound, ok := s.workflows.Lookup(model.Airport)
	if !ok {
		return radio, fmt.Errorf("no workflow for session airport %s", model.Airport)
	}
	radio.workflow, radio.session = bound, session
	return radio, nil
}
