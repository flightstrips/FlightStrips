package services

import (
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/sat"
	"FlightStrips/internal/shared"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	ErrStandActionUnauthorized = errors.New("stand action requires an authenticated controller position")
	ErrStandActionStaleVersion = errors.New("stand assignment version is stale")
	ErrStandBlockNotOwned      = errors.New("stand block is not owned by this controller")
)

// StandActionService translates authenticated controller intent into allocator
// commands. Compatibility, occupancy, override and transaction policy remain in
// StandAllocationService.
type StandActionService struct {
	allocations *StandAllocationService
	assignments repository.StandAssignmentRepository
	strips      repository.StripRepository
	aircraft    *sat.AircraftRegistry
	engines     *sat.AircraftEngineRegistry
	borders     *sat.AirportCountryRegistry
}

func NewStandActionService(allocations *StandAllocationService, assignments repository.StandAssignmentRepository, strips repository.StripRepository, aircraft *sat.AircraftRegistry, engines *sat.AircraftEngineRegistry, borders *sat.AirportCountryRegistry) *StandActionService {
	if allocations == nil || assignments == nil || strips == nil {
		return nil
	}
	return &StandActionService{allocations: allocations, assignments: assignments, strips: strips, aircraft: aircraft, engines: engines, borders: borders}
}

func (s *StandActionService) Allocate(ctx context.Context, session int32, airport, position, callsign string, version int32, assignmentID ...*int64) (*StandAllocationResult, error) {
	req, err := s.request(ctx, session, airport, position, callsign, version, assignmentID...)
	if err != nil {
		s.recordRequestFailure(AutomaticStandAllocation, session, airport, callsign, "", err)
		return nil, err
	}
	// A controller's explicit automatic request is a deliberate retry. It may
	// restart an allocation that the feed-driven lifecycle has suppressed.
	s.allocations.clearAutomaticTerminalFailure(req)
	return s.allocations.Allocate(ctx, req)
}

// Preview explains the currently selectable automatic stands without changing
// an assignment. It deliberately uses the same request facts as a controller
// action, but does not require a controller position or a version mutation.
func (s *StandActionService) Preview(ctx context.Context, session int32, airport, callsign string) (StandAllocationPreview, error) {
	if s == nil || s.allocations == nil {
		return StandAllocationPreview{}, errors.New("stand allocation preview is unavailable")
	}
	version := int32(0)
	if existing, err := s.assignments.GetAssignment(ctx, session, strings.TrimSpace(callsign)); err == nil && existing != nil {
		version = existing.Version
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return StandAllocationPreview{}, fmt.Errorf("load stand assignment: %w", err)
	}
	req, err := s.request(ctx, session, airport, "SAT_STATUS", callsign, version)
	if err != nil {
		return StandAllocationPreview{}, err
	}
	return s.allocations.Preview(ctx, req)
}

// AvailableForPilot returns the live, time-aware availability of each
// configured stand for an authenticated EFB flight.
func (s *StandActionService) AvailableForPilot(ctx context.Context, session int32, airport, cid, callsign string) ([]StandAvailability, error) {
	if s == nil || s.allocations == nil {
		return nil, errors.New("stand availability is unavailable")
	}
	version := int32(0)
	if existing, err := s.assignments.GetAssignment(ctx, session, strings.TrimSpace(callsign)); err == nil && existing != nil {
		version = existing.Version
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("load stand assignment: %w", err)
	}
	req, err := s.request(ctx, session, airport, "PILOT_AVAILABILITY", callsign, version)
	if err != nil {
		return nil, err
	}
	req = s.withAuthenticatedPilotScenery(ctx, req, cid)
	if req.Direction == sat.AssignmentDirectionDeparture {
		expiry := time.Now().UTC().Add(pilotStandHold)
		req.ExpiresAt, req.Stage, req.ProtectReservations = &expiry, StageReserved, true
	}
	return s.allocations.AvailableStands(ctx, req)
}

func (s *StandActionService) AssignManually(ctx context.Context, session int32, airport, position, callsign, stand string, version int32, assignmentID ...*int64) (*StandAllocationResult, error) {
	req, err := s.request(ctx, session, airport, position, callsign, version, assignmentID...)
	if err != nil {
		s.recordRequestFailure(CompatibleManualStand, session, airport, callsign, stand, err)
		return nil, err
	}
	req.Stand = stand
	if req.Direction == sat.AssignmentDirectionArrival {
		req.Stage, req.ExpiresAt = StageAssigned, nil
	}
	return s.allocations.AssignManually(ctx, req)
}

// AssignForPilot permits confirmed suitability exceptions, but never bypasses
// occupancy, controller blocks, or optimistic concurrency.
func (s *StandActionService) AssignForPilot(ctx context.Context, session int32, airport, cid, callsign, stand string, version int32, allowUnsuitable bool) (*StandAllocationResult, error) {
	if strings.TrimSpace(cid) == "" {
		s.recordRequestFailure(CompatibleManualStand, session, airport, callsign, stand, ErrStandActionUnauthorized)
		return nil, ErrStandActionUnauthorized
	}
	req, err := s.request(ctx, session, airport, "PILOT:"+strings.TrimSpace(cid), callsign, version)
	if err != nil {
		s.recordRequestFailure(CompatibleManualStand, session, airport, callsign, stand, err)
		return nil, err
	}
	req.Stand, req.RequestStandSync = stand, true
	req.AllowUnsuitable, req.ProtectReservations = allowUnsuitable, true
	req = s.withAuthenticatedPilotScenery(ctx, req, cid)
	if req.Direction == sat.AssignmentDirectionArrival {
		req.Stage, req.ExpiresAt = StageAssigned, nil
	}
	return s.allocations.AssignManually(ctx, req)
}

// withAuthenticatedPilotScenery resolves the pilot's declared scenery with the authenticated CID
// when the strip has none: a strip can reach the pilot before reconciliation gives it a VATSIM CID.
// Availability and selection both use it, so a stand the scenery lacks is neither offered nor accepted.
func (s *StandActionService) withAuthenticatedPilotScenery(ctx context.Context, req StandAllocationRequest, cid string) StandAllocationRequest {
	if req.VatsimCID != nil {
		return req
	}
	parsed := parseCID(cid)
	if parsed == nil {
		return req
	}
	lookup := req
	lookup.VatsimCID = parsed
	resolved := s.allocations.withPilotScenery(ctx, lookup)
	req.SceneryExcludedStands, req.SceneryName = resolved.SceneryExcludedStands, resolved.SceneryName
	return req
}

func (s *StandActionService) Override(ctx context.Context, session int32, airport, position, callsign, stand, reason string, version int32, assignmentID ...*int64) (*StandAllocationResult, error) {
	req, err := s.request(ctx, session, airport, position, callsign, version, assignmentID...)
	if err != nil {
		s.recordRequestFailure(IncompatibleManualOverride, session, airport, callsign, stand, err)
		return nil, err
	}
	req.Stand, req.ConflictReason = stand, strings.TrimSpace(reason)
	if req.Direction == sat.AssignmentDirectionArrival {
		req.Stage, req.ExpiresAt = StageAssigned, nil
	}
	if req.ConflictReason == "" {
		err := errors.New("confirmed override requires a reason")
		s.allocations.recordAllocationFailure(IncompatibleManualOverride, req, "invalid_request", err, 0)
		return nil, err
	}
	return s.allocations.OverrideManually(ctx, req)
}

func (s *StandActionService) recordRequestFailure(command StandAllocationCommand, session int32, airport, callsign, stand string, err error) {
	if s == nil || s.allocations == nil {
		return
	}
	outcome := "request_error"
	switch {
	case errors.Is(err, ErrStandActionUnauthorized):
		outcome = "unauthorized"
	case errors.Is(err, ErrStandActionStaleVersion):
		outcome = "stale_version"
	}
	s.allocations.recordAllocationFailure(command, StandAllocationRequest{
		SessionID: session,
		Airport:   strings.ToUpper(strings.TrimSpace(airport)),
		Callsign:  strings.ToUpper(strings.TrimSpace(callsign)),
		Stand:     strings.ToUpper(strings.TrimSpace(stand)),
	}, outcome, err, 0)
}

func (s *StandActionService) request(ctx context.Context, session int32, airport, position, callsign string, version int32, assignmentID ...*int64) (StandAllocationRequest, error) {
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return StandAllocationRequest{}, err
	}
	if strings.TrimSpace(position) == "" {
		return StandAllocationRequest{}, ErrStandActionUnauthorized
	}
	strip, err := s.strips.GetByCallsign(ctx, session, strings.TrimSpace(callsign))
	if err != nil {
		return StandAllocationRequest{}, fmt.Errorf("load strip: %w", err)
	}
	existing, err := s.assignments.GetAssignment(ctx, session, strip.Callsign)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return StandAllocationRequest{}, fmt.Errorf("load stand assignment: %w", err)
		}
		if version != 0 {
			return StandAllocationRequest{}, ErrStandActionStaleVersion
		}
		existing = nil
	} else if existing != nil && existing.Version != version {
		return StandAllocationRequest{}, ErrStandActionStaleVersion
	}
	if len(assignmentID) > 0 && assignmentID[0] != nil && existing.Revision().ID != *assignmentID[0] {
		return StandAllocationRequest{}, ErrStandActionStaleVersion
	}
	direction := sat.AssignmentDirectionArrival
	compatDirection := sat.Arrival
	if strings.EqualFold(strip.Origin, airport) {
		direction, compatDirection = sat.AssignmentDirectionDeparture, sat.Departure
	}
	aircraft, engines, borders := s.allocations.referencesForAirport(airport, s.aircraft, s.engines, s.borders)
	facts := sat.ResolveFlightCompatibilityFacts(sat.FlightCompatibilityInput{Direction: compatDirection, Origin: strip.Origin, Destination: strip.Destination, AircraftType: valueString(strip.AircraftType), LiveEngineType: strip.EngineType}, aircraft, engines, borders)
	stage := StageConfirmed
	var expiresAt *time.Time
	if direction == sat.AssignmentDirectionDeparture {
		stage = StageReserved
		expires := time.Now().UTC().Add(defaultDepartureHoldDuration)
		expiresAt = &expires
	}
	if existing != nil && existing.Stage != "" {
		stage = existing.Stage
		expiresAt = existing.ExpiresAt
	}
	if HasPinnedArrivalPromotionConflict(existing) {
		// A controller's explicit reassignment replaces the blocked pin with
		// an operational stand, including when the controller chooses AUTO.
		stage, expiresAt = StageAssigned, nil
	}
	vatsimCID, vatsimRevision := resolvedVatsimIdentity(strip, "", 0)
	var observedStand *string
	if direction == sat.AssignmentDirectionArrival {
		if stand, found := parkedArrivalStandAtPosition(s.allocations.stands, strip, airport); found {
			observedStand = &stand
		}
	}
	expected := existing.Revision()
	return StandAllocationRequest{SessionID: session, Callsign: strip.Callsign, Airport: strings.ToUpper(airport), Direction: direction, Stage: stage,
		expectedAssignment: &expected,
		FlightFacts:        facts, AssignmentFacts: sat.AssignmentFlightFacts{Remarks: valueString(strip.Remarks), Callsign: strip.Callsign, AircraftType: valueString(strip.AircraftType), AircraftUse: facts.Aircraft.UseCode, BorderStatus: facts.BorderStatus, Direction: direction}, ETA: arrivalETATime(strip), ETASource: existingETASource(existing), ExpiresAt: expiresAt, DepartureTOBT: departureTobtTime(strip, time.Now().UTC()), DepartureTSAT: departureTsatTime(strip, time.Now().UTC()), DepartureStartupRequestedAt: departureStartupRequestTime(strip, time.Now().UTC()), DepartureReady: departureExpectedToVacate(strip), VatsimCID: vatsimCID, VatsimRevision: vatsimRevision, ObservedStand: observedStand}, nil
}

func (s *StandActionService) Acknowledge(ctx context.Context, session int32, position, callsign string, version int32) (*models.StandAssignment, error) {
	if strings.TrimSpace(position) == "" {
		return nil, ErrStandActionUnauthorized
	}
	a, err := s.assignments.GetAssignment(ctx, session, callsign)
	if err != nil {
		return nil, err
	}
	if a.Version != version {
		return nil, ErrStandActionStaleVersion
	}
	now := time.Now().UTC()
	a.Acknowledged, a.AcknowledgedAt, a.AcknowledgedBy = true, &now, &position
	count, err := s.assignments.UpdateAssignment(ctx, a)
	if err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, ErrStandActionStaleVersion
	}
	a.Version++
	return a, nil
}

func (s *StandActionService) CreateBlock(ctx context.Context, session int32, airport, position, stand, reason string) (*models.StandBlock, error) {
	if strings.TrimSpace(position) == "" {
		return nil, ErrStandActionUnauthorized
	}
	b := &models.StandBlock{SessionID: session, Stand: strings.ToUpper(strings.TrimSpace(stand)), BlockType: "MANUAL", Source: "CONTROLLER", Reason: &reason, CreatedBy: &position, Manual: true}
	if err := s.allocations.CreateManualBlock(ctx, airport, b); err != nil {
		return nil, err
	}
	return b, nil
}

func (s *StandActionService) RemoveBlock(ctx context.Context, session int32, position string, id int64, version int32) (*models.StandBlock, error) {
	if strings.TrimSpace(position) == "" {
		return nil, ErrStandActionUnauthorized
	}
	b, err := s.assignments.GetBlock(ctx, session, id)
	if err != nil {
		return nil, err
	}
	if b.CreatedBy == nil || !strings.EqualFold(*b.CreatedBy, position) {
		return nil, ErrStandBlockNotOwned
	}
	if b.Version != version {
		return nil, ErrStandActionStaleVersion
	}
	count, err := s.allocations.DeleteManualBlock(ctx, session, id, version)
	if err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, ErrStandActionStaleVersion
	}
	return b, nil
}

func valueString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func existingETASource(a *models.StandAssignment) *string {
	if a == nil {
		return nil
	}
	return a.ETASource
}
