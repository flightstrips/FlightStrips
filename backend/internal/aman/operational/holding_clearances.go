package operational

import (
	"context"
	"log/slog"
	"slices"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
)

// RefreshHoldingClearances updates the route timing in the same revision as
// the accepted clearance. Waiting for the minute-driven reconciliation leaves
// newly cleared traffic without an EAT when its old route has passed the fix.
// Assigned slots and the normal release-order checks remain authoritative.
func (s *Service) RefreshHoldingClearances(ctx context.Context, state *aman.AirportState, callsigns []aman.Callsign) {
	now := s.holdingPlanTime(*state)
	s.captureLegacyApproachReleases(state, now)
	for _, callsign := range callsigns {
		index := flightIndex(state.Flights, callsign)
		if index < 0 {
			continue
		}
		flight := state.Flights[index]
		if flight.State == aman.StateLanded || flight.State == aman.StateRemoved || flight.LatestObservation == nil {
			continue
		}
		observation := *flight.LatestObservation
		if observation.Missing || observation.SourceStatus != aman.DataFresh || observation.Surveillance == nil ||
			observation.Surveillance.ObservedAt == nil || observation.Surveillance.ObservedAt.After(now) ||
			now.Sub(*observation.Surveillance.ObservedAt) > tmaSurveillanceFresh {
			continue
		}
		observation.HoldingClearance = cloneHoldingClearance(flight.HoldingClearance)
		updated, err := s.reconcileFlight(withPredictionRefresh(ctx), *state, flight, observation, now)
		if err != nil {
			// A calculation failure must not discard the controller's fact.
			// The regular reconciliation will retry when inputs recover.
			slog.WarnContext(ctx, "AMAN holding clearance calculation unavailable", "callsign", callsign, "error", err)
			continue
		}
		state.Flights[index] = updated
	}
	s.refreshHoldingPlanTimings(state)
	if slices.ContainsFunc(state.Flights, func(flight aman.AMANFlight) bool {
		return flight.Prediction != nil && flight.Prediction.HoldingPlanBlockedBy != nil
	}) {
		s.resequenceWithAcceptedReleases(state, now, "")
	} else {
		s.applySettledHoldingStackOrders(state, now, "", &sequenceChanges{})
		s.refreshHoldingAdmissions(state, now)
	}

	// Holding-order repair can move slots and invalidate offers calculated for
	// the previous queue. Publish offers from the repaired slots in the same
	// revision so stale candidates cannot reject the clearance and its EAT.
	projected, err := sequence.ProjectQueueOffers(*state, s.sequenceInput(*state), sequence.QueueOfferConfig{Validity: queueOfferValidity}, now)
	if err != nil {
		// Offers are optional opportunities; an unavailable calculation must
		// not prevent publication of the controller's clearance and EAT.
		for index := range state.Flights {
			state.Flights[index].QueueOffers = nil
		}
		slog.WarnContext(ctx, "AMAN holding clearance queue offers unavailable", "airport", state.Airport, "error", err)
		return
	}
	*state = projected
}
