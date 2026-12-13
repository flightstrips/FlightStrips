// Package holdingclearance owns durable replacement of authoritative strip
// holding facts on the AMAN flight aggregate.
package holdingclearance

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

const maxCommitAttempts = 3

type Repository interface {
	aman.AirportStateReader
	aman.StateCommitter
}

type Planner interface {
	RefreshHoldingClearances(context.Context, *aman.AirportState, []aman.Callsign)
}

type Dependencies struct {
	Repository        Repository
	Publisher         sequence.FullStatePublisher
	Planner           Planner
	ReconcileSavedCFL func(context.Context, string)
	Now               func() time.Time
}

type Service struct{ deps Dependencies }

func New(deps Dependencies) (*Service, error) {
	if deps.Repository == nil || deps.Publisher == nil {
		return nil, errors.New("AMAN holding clearances require repository and publisher")
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{deps: deps}, nil
}

func (s *Service) ObserveHoldingClearance(ctx context.Context, fact aman.HoldingClearanceFact) error {
	return s.ObserveHoldingClearances(ctx, []aman.HoldingClearanceFact{fact})
}

// ObserveHoldingClearances applies a sync's facts with one aggregate revision and
// publication per airport. A conflict reloads and reapplies the entire batch.
func (s *Service) ObserveHoldingClearances(ctx context.Context, facts []aman.HoldingClearanceFact) error {
	byAirport := make(map[string][]aman.HoldingClearanceFact)
	var airports []string
	for _, fact := range facts {
		fact.Destination = strings.ToUpper(strings.TrimSpace(fact.Destination))
		if fact.Callsign == "" || fact.Destination == "" || fact.ObservedAt.IsZero() || fact.ObservedAt.Location() != time.UTC {
			return &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "AMAN holding clearance fact is incomplete"}
		}
		if _, exists := byAirport[fact.Destination]; !exists {
			airports = append(airports, fact.Destination)
		}
		byAirport[fact.Destination] = append(byAirport[fact.Destination], fact)
	}
	slices.Sort(airports)
	for _, airport := range airports {
		if err := s.observeAirportClearances(ctx, airport, byAirport[airport]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) observeAirportClearances(ctx context.Context, airport string, facts []aman.HoldingClearanceFact) error {
	acceptedAt := s.deps.Now()
	if reader, ok := s.deps.Repository.(aman.HoldingFactReader); ok {
		ids := make([]aman.Callsign, len(facts))
		for i, fact := range facts {
			ids[i] = fact.Callsign
		}
		snapshots, err := reader.LoadHoldingFactSnapshots(ctx, airport, ids)
		if err != nil {
			return err
		}
		byID := make(map[aman.Callsign]aman.HoldingFactSnapshot, len(snapshots))
		for _, snapshot := range snapshots {
			byID[snapshot.Callsign] = snapshot
		}
		changed := false
		for _, fact := range facts {
			current, exists := byID[fact.Callsign]
			if !exists {
				continue
			}
			if shouldApplyClearance(current.Clearance, NormalizeStripFact(fact), fact.DedicatedClearedAltitude) {
				changed = true
				break
			}
		}
		if !changed {
			return nil
		}
	}
	for attempt := 0; attempt < maxCommitAttempts; attempt++ {
		state, err := s.deps.Repository.LoadAirportState(ctx, airport)
		if err != nil {
			var domainErr *aman.DomainError
			if errors.As(err, &domainErr) && domainErr.Class == aman.ErrorNotFound {
				return nil
			}
			return err
		}
		state.Flights = append([]aman.AMANFlight(nil), state.Flights...)
		indices := make(map[aman.Callsign]int, len(state.Flights))
		for index, flight := range state.Flights {
			indices[flight.Callsign] = index
		}
		changed := false
		var replan []aman.Callsign
		for _, fact := range facts {
			index, exists := indices[fact.Callsign]
			if !exists {
				continue
			}
			normalized := NormalizeStripFact(fact)
			flight := &state.Flights[index]
			applied, planChanged := ApplyStripFact(flight, normalized, fact.DedicatedClearedAltitude, acceptedAt)
			if !applied {
				continue
			}
			if planChanged && !slices.Contains(replan, fact.Callsign) {
				replan = append(replan, fact.Callsign)
			}
			changed = true
			if fact.ObservedAt.After(state.GeneratedAt) {
				state.GeneratedAt = fact.ObservedAt
			}
		}
		if !changed {
			return nil
		}
		if len(replan) > 0 && s.deps.Planner != nil {
			s.deps.Planner.RefreshHoldingClearances(ctx, &state, replan)
		}
		expectedRevision := state.Revision
		advanceRevision(&state)
		committed, err := s.deps.Repository.Commit(ctx, aman.StateCommit{ExpectedRevision: expectedRevision, State: state})
		if err == nil {
			return s.deps.Publisher.PublishAMANState(context.WithoutCancel(ctx), committed.State)
		}
		var domainErr *aman.DomainError
		if !errors.As(err, &domainErr) || domainErr.Class != aman.ErrorRevisionConflict {
			return err
		}
		if s.deps.ReconcileSavedCFL != nil && aman.SessionID(ctx) > 0 &&
			len(facts) == 1 && facts[0].DedicatedClearedAltitude && facts[0].StripRevision.Known() {
			// The strip already saved this level. The worker reloads its latest
			// value, including any later clearance, before trying another plan.
			s.deps.ReconcileSavedCFL(ctx, airport)
			return nil
		}
	}
	return &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: "AMAN holding clearance conflicted with concurrent updates"}
}

// ApplyStripFact accepts only a newer strip clearance and reports whether its
// holding plan needs recalculation.
func ApplyStripFact(flight *aman.AMANFlight, next *aman.HoldingClearance, dedicatedCFL bool, acceptedAt time.Time) (applied, planChanged bool) {
	current := flight.HoldingClearance
	if !shouldApplyClearance(current, next, dedicatedCFL) || next.ConflictsWithNewerCFL(flight.LatestObservation) {
		return false, false
	}
	if !sameClearance(current, next) {
		flight.ReplaceHoldingClearanceAt(next, acceptedAt)
		return true, holdingPlanChanged(current, next)
	}
	// Preserve the holding observation when only its strip version advanced.
	reaffirmed := *current
	if next.ObservedAt.After(reaffirmed.ArrivalClearedAltitudeAt) {
		reaffirmed.ArrivalClearedAltitudeAt = next.ObservedAt
	}
	if next.StripRevision.Known() {
		reaffirmed.StripRevision = next.StripRevision
		reaffirmed.PreviousStripRevision = aman.StripRevision{}
	}
	flight.HoldingClearance = &reaffirmed
	return true, false
}

func advanceRevision(state *aman.AirportState) {
	state.Revision++
	for index := range state.Flights {
		flight := &state.Flights[index]
		if flight.Slot != nil {
			flight.Slot.Revision = state.Revision
		}
		for offerIndex := range flight.QueueOffers {
			flight.QueueOffers[offerIndex].AirportRevision = state.Revision
			flight.QueueOffers[offerIndex].CandidateSlot.Revision = state.Revision
		}
	}
}

// NormalizeStripFact retains both the holding clearance and the strip's arrival CFL.
func NormalizeStripFact(fact aman.HoldingClearanceFact) *aman.HoldingClearance {
	hold := strings.ToUpper(strings.TrimSpace(fact.Hold))
	holdType := aman.HoldingClearanceType(strings.ToLower(strings.TrimSpace(string(fact.HoldType))))
	holdEAT := strings.TrimSpace(fact.HoldEAT)
	altitude := cloneAltitude(fact.ClearedAltitude)
	arrivalAltitude := int32(0)
	if altitude != nil {
		arrivalAltitude = max(0, *altitude)
	}
	if hold == "" {
		holdType = ""
		holdEAT = ""
		altitude = nil
	}
	return &aman.HoldingClearance{
		Hold: hold, HoldType: holdType, HoldEAT: holdEAT,
		ClearedAltitude: altitude, ObservedAt: fact.ObservedAt, ArrivalClearedAltitude: &arrivalAltitude,
		StripRevision: fact.StripRevision,
	}
}

func sameClearance(current, next *aman.HoldingClearance) bool {
	if current == nil || next == nil {
		return current == next
	}
	return current.Hold == next.Hold && current.HoldType == next.HoldType && current.HoldEAT == next.HoldEAT &&
		equalAltitude(current.ClearedAltitude, next.ClearedAltitude) &&
		equalAltitude(current.ArrivalClearedAltitude, next.ArrivalClearedAltitude)
}

func shouldApplyClearance(current, next *aman.HoldingClearance, dedicatedClearedAltitude bool) bool {
	return current.PredatesStripSnapshot(next.StripRevision, next.ObservedAt) &&
		(dedicatedClearedAltitude || next.StripRevision.Known() || !sameClearance(current, next))
}

// EAT writeback echoes do not change the holding journey.
func holdingPlanChanged(current, next *aman.HoldingClearance) bool {
	return current == nil || current.Hold != next.Hold || current.HoldType != next.HoldType ||
		!equalAltitude(current.ClearedAltitude, next.ClearedAltitude)
}

func equalAltitude(left, right *int32) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func cloneAltitude(value *int32) *int32 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
