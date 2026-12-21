package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
)

func (s *Service) swapAndInterleave(state aman.AirportState, auth aman.CommandContext, command aman.SwapFlightsCommand) (sequence.Decision, error) {
	decision, err := sequence.ApplySwap(s.reorderInput(state, auth), command)
	if err == nil {
		s.interleaveAfterReorder(state, &decision, command.Callsign, auth)
	}
	return decision, err
}

// Check the pre-command release plan before refreshing any holdings. Older
// snapshots can carry an imminent published release without a reservation.
func (s *Service) interleaveAfterReorder(state aman.AirportState, decision *sequence.Decision, target aman.Callsign, auth aman.CommandContext) {
	for i := range decision.Input.Flights {
		f := &decision.Input.Flights[i]
		if !f.UsePhysicalTimeForGaps {
			continue
		}
		index := flightIndex(state.Flights, f.Callsign)
		if index < 0 || s.captureLegacyApproachRelease(state.Flights[index], state.Airport, auth.ReceivedAt).ApproachRelease != nil {
			f.UsePhysicalTimeForGaps = false
		}
		f.AllowSuperstableRespace = auth.HasFMPAuthority() && f.CurrentSlot != nil && f.CurrentSlot.Time.After(auth.ReceivedAt)
	}
	decision.InterleaveAfterReorder(target, auth.ReceivedAt)
}
