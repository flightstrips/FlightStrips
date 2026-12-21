package operational

import (
	"encoding/json"
	"slices"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
)

func holdingRateBounds(state aman.AirportState, group aman.RunwayGroupID, now time.Time) map[aman.Callsign]time.Time {
	bounds := make(map[aman.Callsign]time.Time)
	for _, flight := range state.Flights {
		if flight.Slot == nil || flight.Slot.RunwayGroupID != group || !flight.OnHoldingList(state.Airport) || activeHoldingSince(flight) == nil ||
			retainedTimingUnavailable(flight) || flight.ApproachRelease != nil || flight.ManualOrder != nil ||
			flight.ManualPosition != nil || flight.FreezeReason == aman.FreezeManual {
			continue
		}
		if transit := holdingTransit(flight); transit > 0 {
			// A confirmed holder can still receive a new target after its
			// planned EAT has passed.
			bounds[flight.Callsign] = now.Add(transit + time.Second)
		}
	}
	return bounds
}

func applyRateDecision(state aman.AirportState, group aman.RunwayGroupID, decision sequence.Decision, now time.Time) aman.AirportState {
	if decision.RateReplanDeferred == "" {
		// applySequenceDecision copies freeze and order fields from the
		// input as well as assigning the candidate slots.
		decision.Input.Flights = slices.DeleteFunc(decision.Input.Flights, func(f sequence.Flight) bool {
			return f.RunwayGroupID != group
		})
		decision.Candidate.Entries = slices.DeleteFunc(decision.Candidate.Entries, func(entry sequence.CandidateEntry) bool {
			return entry.RunwayGroupID != group
		})
		state = applySequenceDecision(state, decision)
	}
	state.RunwayGroups = slices.Clone(state.RunwayGroups)
	groupIndex := slices.IndexFunc(state.RunwayGroups, func(candidate aman.RunwayGroupPolicy) bool { return candidate.ID == group })
	policyIndex := slices.IndexFunc(decision.Input.Policies, func(policy sequence.Policy) bool { return policy.RunwayGroupID == group })
	state.RunwayGroups[groupIndex].RateSchedule = slices.Clone(decision.Input.Policies[policyIndex].Rates)
	updateActiveRates(state.RunwayGroups, now)
	return state
}

func (s *Service) retryDeferredRateReplans(state *aman.AirportState, now time.Time) []aman.AuditRecord {
	var records []aman.AuditRecord
	for _, group := range state.RunwayGroups {
		for _, rate := range group.RateSchedule {
			if rate.ReplanFromRate == 0 {
				continue
			}
			decision, err := sequence.RetryDeferredRate(s.sequenceInput(*state), group.ID, rate, holdingRateBounds(*state, group.ID, now))
			if err != nil || !decision.Changed {
				continue
			}
			*state = applyRateDecision(*state, group.ID, decision, now)
			payload, _ := json.Marshal(map[string]any{
				"runway_group_id": group.ID, "effective_at": rate.EffectiveAt, "arrivals_per_hour": rate.ArrivalsPerHour,
			})
			records = append(records, aman.AuditRecord{Airport: state.Airport, Category: "aman.rate_replanned", Payload: payload, RecordedAt: now})
		}
	}
	return records
}
