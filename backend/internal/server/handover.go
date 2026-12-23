package server

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/vatsim"
	"context"
	"slices"
	"strings"
)

// ResolveCoordinationTargetContext maps either a primary or cross-coupled
// logical frequency to the controller that is actually carrying it.
func (s *Server) ResolveCoordinationTargetContext(ctx context.Context, sessionID int32, targetPosition string) (string, string, bool, error) {
	targetFrequency := vatsim.NormalizeFrequency(targetPosition)
	if targetFrequency == "" || s.controllerRepo == nil {
		return "", "", false, nil
	}

	controllers, err := getControllersForUpdate(ctx, s.controllerRepo, sessionID)
	if err != nil {
		return "", "", false, err
	}

	// Prefer a controller primed directly on the target frequency.
	for _, controller := range controllers {
		position, ok := resolveOperationalPosition(controller)
		if !ok || !shared.IsOperationalControllerForPosition(controller, position) {
			continue
		}
		primary := controllerPrimaryFrequency(controller, position)
		if vatsim.NormalizeFrequency(primary) == targetFrequency {
			return primary, controller.Callsign, true, nil
		}
	}

	for _, controller := range controllers {
		position, ok := resolveOperationalPosition(controller)
		if !ok || !shared.IsOperationalControllerForPosition(controller, position) {
			continue
		}
		for _, provider := range s.frequencyProviders {
			for _, frequency := range provider.GetFrequencies(controller.Callsign) {
				if vatsim.NormalizeFrequency(frequency) == targetFrequency {
					return controllerPrimaryFrequency(controller, position), controller.Callsign, true, nil
				}
			}
		}
	}

	return "", "", false, nil
}

type resolvedHandover struct {
	Identifier     string
	Owner          string
	Display        *models.NextDisplay
	LogicalCarried bool
}

func (s *Server) ResolveClearedStripOwnerContext(ctx context.Context, strip *models.Strip, sessionID int32) (string, bool, error) {
	if strip == nil {
		return "", false, nil
	}

	session, err := routeSessionByID(ctx, s.sessionRepo, sessionID)
	if err != nil {
		return "", false, err
	}
	owners, err := routeSectorOwners(ctx, s.sectorRepo, sessionID)
	if err != nil {
		return "", false, err
	}
	radio, err := s.workflowRadioStateForSession(ctx, session, s.controllerRepo, sessionID, s.frequencyProviders)
	if err != nil {
		return "", false, err
	}

	route, ok := config.ComputeDepartureRoute(
		departureRouteRunways(strip, session),
		sharedValue(strip.Stand),
		sharedValue(strip.Runway),
	)
	if !ok {
		return "", false, nil
	}
	resolution := resolveClearedRouteTarget(route.Path, strip, session, buildRouteOwnership(owners), radio)
	if resolution == nil {
		return "", false, nil
	}
	return resolution.Owner, true, nil
}

func resolveClearedRouteTarget(path []string, strip *models.Strip, session *models.Session, ownership routeOwnership, radio routeRadioState) *resolvedHandover {
	if len(path) >= 2 && strings.EqualFold(path[0], "SQ") && strings.EqualFold(path[1], "AD") {
		sequence := resolveOwnedHandoverTarget(path[0], strip, session, ownership, radio)
		apronDeparture := resolveOwnedHandoverTarget(path[1], strip, session, ownership, radio)
		if sequence != nil && apronDeparture != nil &&
			sequence.LogicalCarried && apronDeparture.LogicalCarried &&
			vatsim.NormalizeFrequency(sequence.Owner) == vatsim.NormalizeFrequency(apronDeparture.Owner) {
			sequence.Identifier = "AD"
			sequence.Display.Label = config.GetSectorDisplayName("AD")
			return sequence
		}
	}

	for _, identifier := range path {
		if resolution := resolveOwnedHandoverTarget(identifier, strip, session, ownership, radio); resolution != nil {
			return resolution
		}
	}
	return nil
}

func resolveOwnedHandoverTarget(identifier string, strip *models.Strip, session *models.Session, ownership routeOwnership, radio routeRadioState) *resolvedHandover {
	if strings.EqualFold(identifier, "SQ") && radio.workflow != nil {
		if target, handled := resolveWorkflowSequenceTarget(radio); handled {
			return target
		}
	}
	ownerSector := resolveConfiguredRouteSector(identifier, strip, session)
	owner, ok := resolveRouteSectorOwner(ownerSector, ownership.sectorToOwner, nil)
	if !ok {
		return nil
	}
	resolution := resolveHandoverTargetForOwner(identifier, owner, strip, session, ownership, radio)
	if strings.EqualFold(identifier, "SQ") && !resolution.LogicalCarried {
		// Generic sector fallback is not sequencing staffing. Delivery is the
		// intentional exception: it sequences departures on its own frequency.
		deliveryFrequency, ok := resolveLogicalSectorFrequency("DEL", strip, session)
		if !ok || !ownerCarriesFrequency(owner, deliveryFrequency, radio.coverage) {
			return nil
		}
	}
	return resolution
}

// SQ can be inherited by apron or tower without either planner frequency being
// staffed. Only actual radio coverage qualifies for clearance assignment.
func resolveWorkflowSequenceTarget(radio routeRadioState) (*resolvedHandover, bool) {
	if radio.workflow == nil {
		return nil, false
	}
	coverage := map[string][]string{}
	for primary, covered := range radio.coverage {
		coverage[primary] = []string{}
		for frequency := range covered {
			coverage[primary] = append(coverage[primary], frequency)
		}
	}
	decision, err := radio.workflow.Coordinate(airportworkflow.Context{Session: radio.session}, airportworkflow.Coordination{Sequence: true, Coverage: coverage})
	if err != nil || !decision.SequenceSupported {
		return nil, false
	}
	if decision.SequenceOwner == "" {
		return nil, true
	}
	return &resolvedHandover{Identifier: "SQ", Owner: decision.SequenceOwner, LogicalCarried: true, Display: &models.NextDisplay{Label: config.GetSectorDisplayName("SQ"), Frequency: decision.SequenceFrequency}}, true
}

func resolveHandoverTargetForOwner(identifier string, owner string, strip *models.Strip, session *models.Session, ownership routeOwnership, radio routeRadioState) *resolvedHandover {
	frequency, ok := resolveLogicalSectorFrequency(identifier, strip, session)
	if ok && ownerCarriesFrequency(owner, frequency, radio.coverage) {
		return &resolvedHandover{
			Identifier:     strings.ToUpper(strings.TrimSpace(identifier)),
			Owner:          owner,
			LogicalCarried: true,
			Display: &models.NextDisplay{
				Label:     config.GetSectorDisplayName(identifier),
				Frequency: frequency,
			},
		}
	}

	return &resolvedHandover{
		Identifier: ownership.ownerIdentifier[vatsim.NormalizeFrequency(owner)],
		Owner:      owner,
		Display:    buildConfiguredOwnerDisplay(strip, session, owner, ownership, radio),
	}
}

func resolveLogicalSectorFrequency(identifier string, strip *models.Strip, session *models.Session) (string, bool) {
	isArrival, isLocal := stripDirectionForSession(strip, session)
	if !isLocal {
		return "", false
	}
	active := routeActiveRunwaysForStrip(strip, session, isArrival)
	return config.GetSectorDisplayFrequency(active, identifier, isArrival)
}

func resolveConfiguredRouteSector(identifier string, strip *models.Strip, session *models.Session) string {
	isArrival, isLocal := stripDirectionForSession(strip, session)
	if !isLocal {
		return identifier
	}
	active := routeActiveRunwaysForStrip(strip, session, isArrival)
	if resolved, ok := config.GetSectorIdentifier(active, identifier, isArrival); ok {
		return resolved
	}
	return identifier
}

// routeActiveRunwaysForStrip returns the runway configuration that should be
// used while resolving a strip's route. Departures are pathing-specific: when
// a strip's assigned runway differs from the session configuration, its own
// runway is the effective active runway for route selection and sector lookup.
// Arrivals use the session's active arrival runways for sector lookup; their
// route is selected with arrivalRouteRunwaysForStrip.
func routeActiveRunwaysForStrip(strip *models.Strip, session *models.Session, isArrival bool) []string {
	if session == nil {
		return nil
	}
	if isArrival {
		return session.ActiveRunways.ArrivalRunways
	}
	if strip == nil || strip.Runway == nil || strings.TrimSpace(*strip.Runway) == "" {
		return session.ActiveRunways.DepartureRunways
	}
	return []string{strings.TrimSpace(*strip.Runway)}
}

// arrivalRouteRunwaysForStrip returns the runways used to select an arrival's
// ground route. The assigned runway decides which tower receives the aircraft.
// The session's arrival runways apply when no runway is assigned, or when the
// receiving tower for the assigned runway has no owner in this configuration.
//
// Sector ownership and display frequencies follow the session configuration, so
// they keep using routeActiveRunwaysForStrip.
func arrivalRouteRunwaysForStrip(strip *models.Strip, session *models.Session, ownership routeOwnership) []string {
	active := session.ActiveRunways.ArrivalRunways
	runway := strings.ToUpper(strings.TrimSpace(sharedValue(strip.Runway)))
	if runway == "" || len(active) == 0 {
		return active
	}
	assigned := []string{runway}
	towerSector, ok := config.GetArrivalTowerSector(assigned)
	if !ok {
		return active
	}
	if _, owned := ownership.sectorToOwner[normalizeRouteSectorRef(towerSector)]; !owned {
		return active
	}
	return assigned
}

// departureRouteRunways returns the runways used to select a departure's ground
// route. The landing runways can block the usual taxi route, so a route may
// require one of them in addition to the strip's own departure runway.
func departureRouteRunways(strip *models.Strip, session *models.Session) []string {
	return slices.Concat(routeActiveRunwaysForStrip(strip, session, false), session.ActiveRunways.ArrivalRunways)
}

func ownerCarriesFrequency(owner string, frequency string, coverage map[string]map[string]struct{}) bool {
	normalizedOwner := vatsim.NormalizeFrequency(owner)
	normalizedFrequency := vatsim.NormalizeFrequency(frequency)
	if normalizedOwner == "" || normalizedFrequency == "" {
		return false
	}
	if normalizedOwner == normalizedFrequency {
		return true
	}
	_, ok := coverage[normalizedOwner][normalizedFrequency]
	return ok
}

func buildRouteOwnership(owners []*models.SectorOwner) routeOwnership {
	ownership := routeOwnership{
		sectorToOwner:   make(map[string]string),
		ownerIdentifier: make(map[string]string),
	}
	for _, owner := range owners {
		if owner == nil {
			continue
		}
		normalizedOwner := vatsim.NormalizeFrequency(owner.Position)
		identifier := strings.TrimSpace(owner.Identifier)
		if identifier == "" && len(owner.Sector) > 0 {
			identifier = config.GetSectorDisplayName(owner.Sector[0])
		}
		if _, exists := ownership.ownerIdentifier[normalizedOwner]; !exists || strings.TrimSpace(ownership.ownerIdentifier[normalizedOwner]) == "" {
			ownership.ownerIdentifier[normalizedOwner] = identifier
		}
		for _, sector := range owner.Sector {
			ownership.sectorToOwner[normalizeRouteSectorRef(sector)] = owner.Position
		}
	}
	return ownership
}

func sharedValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
