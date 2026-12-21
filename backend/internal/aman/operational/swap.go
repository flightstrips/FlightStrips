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
		decision, err := s.swapAndInterleave(state, auth, command)
		if err != nil {
			return sequence.CommandChange{}, err
		}
		change, err := s.movedSequenceChange(s.applyDecision(state, decision), decision, nil, "swap_flights", command.Callsign, map[string]any{
			"other_callsign": command.OtherCallsign, "actor": auth.Actor, "role": auth.Role,
		})
		if err != nil {
			return sequence.CommandChange{}, err
		}
		// A release can fall due while the command waits for the airport lock.
		at := maxTime(auth.ReceivedAt, s.holdingPlanTime(change.State))
		if err := s.validateReorderReleases(state, change.State, at, "swap"); err != nil {
			return sequence.CommandChange{}, err
		}
		return change, nil
	}, nil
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
