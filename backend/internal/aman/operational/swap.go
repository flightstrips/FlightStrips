package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
)

func (s *Service) SwapFlights(auth aman.CommandContext, command aman.SwapFlightsCommand) (sequence.CommandMutation, error) {
	return func(state aman.AirportState) (sequence.CommandChange, error) {
		state.Flights = append([]aman.AMANFlight(nil), state.Flights...)
		invalidateHoldingRebuild(&state, command.Callsign)
		invalidateHoldingRebuild(&state, command.OtherCallsign)
		decision, err := sequence.ApplySwap(s.reorderInput(state, auth), command)
		if err != nil {
			return sequence.CommandChange{}, err
		}
		return s.movedSequenceChange(s.applyDecision(state, decision), decision, nil, "swap_flights", command.Callsign, map[string]any{
			"other_callsign": command.OtherCallsign, "actor": auth.Actor, "role": auth.Role,
		})
	}, nil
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
