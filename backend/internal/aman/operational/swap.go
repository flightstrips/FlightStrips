package operational

import (
	"fmt"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
)

func (s *Service) SwapFlights(auth aman.CommandContext, command aman.SwapFlightsCommand) (sequence.CommandMutation, error) {
	return func(state aman.AirportState) (sequence.CommandChange, error) {
		state.Flights = append([]aman.AMANFlight(nil), state.Flights...)
		invalidateHoldingRebuild(&state, command.Callsign)
		invalidateHoldingRebuild(&state, command.OtherCallsign)
		at := maxTime(auth.ReceivedAt, s.holdingPlanTime(state))
		pair := s.holdingSwapPair(state, command, at)
		var decision sequence.Decision
		var err error
		if pair != nil {
			input := s.reorderInput(state, auth)
			// Without a captured fix-to-runway basis the legacy release
			// planner needs a slot strictly after raw TETA to publish an EAT.
			for i := range input.Flights {
				candidate := &input.Flights[i]
				if candidate.Callsign != command.Callsign && candidate.Callsign != command.OtherCallsign {
					continue
				}
				f := state.Flights[flightIndex(state.Flights, candidate.Callsign)]
				if activeHoldingReleaseBasis(f) == nil {
					lower := f.Prediction.RawTETA.Add(time.Nanosecond)
					if candidate.SlotNotBefore == nil || candidate.SlotNotBefore.Before(lower) {
						candidate.SlotNotBefore = &lower
					}
				}
			}
			decision, err = sequence.ApplyHoldingSwap(input, command, at)
		} else {
			decision, err = s.swapAndInterleave(state, auth, command)
		}
		if err != nil {
			return sequence.CommandChange{}, err
		}
		candidate := applySequenceDecision(state, decision)
		if pair != nil {
			// A future admission belongs to the old order. Remove its legacy
			// plan too so refresh cannot restore it on the wrong aircraft.
			for _, i := range pair {
				f := &candidate.Flights[i]
				f.ApproachRelease = nil
				p := *f.Prediction
				p.HoldingPlan = nil
				f.Prediction = &p
			}
		}
		s.refreshHoldingPlans(&candidate)
		change, err := s.movedSequenceChange(candidate, decision, nil, "swap_flights", command.Callsign, map[string]any{
			"other_callsign": command.OtherCallsign, "actor": auth.Actor, "role": auth.Role,
		})
		if err != nil {
			return sequence.CommandChange{}, err
		}
		// A release can fall due while the command waits for the airport lock.
		at = maxTime(at, s.holdingPlanTime(change.State))
		if pair != nil && s.holdingSwapPair(state, command, at) == nil {
			return sequence.CommandChange{}, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "swap cannot change a committed holding release"}
		}
		if err := s.validateReorderReleases(state, change.State, at, "swap"); err != nil {
			return sequence.CommandChange{}, err
		}
		return change, nil
	}, nil
}

// Both established holders can use the same path from the fix. Start the
// swap at their published positions even if a future approach reservation
// normally prevents using physical timing for an automatic promotion.
func (s *Service) holdingSwapPair(state aman.AirportState, command aman.SwapFlightsCommand, at time.Time) []int {
	pair := []int{flightIndex(state.Flights, command.Callsign), flightIndex(state.Flights, command.OtherCallsign)}
	for _, i := range pair {
		if i < 0 {
			return nil
		}
		f := state.Flights[i]
		since := activeHoldingSince(f)
		if f.Slot == nil || !f.Slot.Time.After(at) || f.DataStatus != aman.DataFresh || retainedTimingUnavailable(f) ||
			since == nil || since.After(at) || holdingQueueTime(f, state.Airport) == nil || holdingTransit(f) <= 0 {
			return nil
		}
		r := s.captureLegacyApproachRelease(f, state.Airport, at).ApproachRelease
		if r != nil && (r.ReleasedAt != nil || !r.ReleaseAt.After(at)) {
			return nil
		}
	}
	a, b := state.Flights[pair[0]], state.Flights[pair[1]]
	if holdingQueueID(a) != holdingQueueID(b) || operationalHoldingClearanceFix(a) != operationalHoldingClearanceFix(b) {
		return nil
	}
	return pair
}

// Slot allocation uses nominal transit. Check the actual release order after
// approach planning restores irrevocable admissions. Only newly crossed pairs
// in the same holding queue are constrained, regardless of feeder transit.
func (s *Service) validateReorderReleases(before, after aman.AirportState, at time.Time, action string) error {
	inQueue := func(i int) bool {
		f := &after.Flights[i]
		return before.Flights[i].Slot != nil && f.Slot != nil && f.SequenceDisposition.Participates() &&
			holdingQueueTime(*f, after.Airport) != nil
	}
	for i := range after.Flights {
		follower := &after.Flights[i]
		r := follower.ApproachRelease
		if r == nil || r.ReleasedAt == nil && r.ReleaseAt.After(at) || r.HoldingID != holdingQueueID(*follower) || !inQueue(i) {
			continue
		}
		for j := range after.Flights {
			leader := &after.Flights[j]
			if holdingQueueID(*leader) != r.HoldingID || !inQueue(j) || leader.Slot.RunwayGroupID != follower.Slot.RunwayGroupID ||
				leader.Slot.Sequence >= follower.Slot.Sequence || before.Flights[j].Slot.Sequence <= before.Flights[i].Slot.Sequence {
				continue
			}
			// A shorter runway wait can backdate a new release. Only an
			// existing admission or published legacy plan can precede a due one.
			prior := s.captureLegacyApproachRelease(before.Flights[j], before.Airport, at)
			if swapReleasePrecedes(prior.ApproachRelease, r) && swapReleasePrecedes(leader.ApproachRelease, r) {
				continue
			}
			return &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: fmt.Sprintf(
				"%s cannot put %s ahead of the committed holding release for %s", action, leader.Callsign, follower.Callsign)}
		}
	}
	return nil
}

func swapReleasePrecedes(leader, follower *aman.ApproachReleaseReservation) bool {
	if leader == nil || leader.HoldingID != follower.HoldingID ||
		!leader.ReleaseAt.Truncate(time.Minute).Before(follower.ReleaseAt.Truncate(time.Minute)) {
		return false
	}
	// A late observed departure also constrains the following release.
	if leader.ReleasedAt == nil {
		return true
	}
	next := follower.ReleaseAt
	if follower.ReleasedAt != nil {
		next = *follower.ReleasedAt
	}
	return leader.ReleasedAt.Truncate(time.Minute).Before(next.Truncate(time.Minute))
}

// Only an FMP may shift other automatic captures to make room for an
// explicit reorder. Never release a manual lock, TMA or accepted admission.
func (s *Service) reorderInput(state aman.AirportState, auth aman.CommandContext) sequence.Input {
	input := s.sequenceInput(state)
	if !auth.HasFMPAuthority() {
		return input
	}
	for i := range input.Flights {
		f := &input.Flights[i]
		f.AllowSuperstableRespace = f.CurrentSlot != nil && f.CurrentSlot.Time.After(auth.ReceivedAt)
	}
	return input
}
