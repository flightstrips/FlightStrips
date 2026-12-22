package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"time"
)

func (s *Service) swapAndInterleave(state aman.AirportState, auth aman.CommandContext, command aman.SwapFlightsCommand) (sequence.Decision, error) {
	decision, err := sequence.ApplySwap(s.reorderInput(state, auth), command)
	if err == nil {
		s.interleaveAfterReorder(state, &decision, command.Callsign, auth)
	}
	return decision, err
}

func (s *Service) interleaveAfterReorder(state aman.AirportState, decision *sequence.Decision, target aman.Callsign, auth aman.CommandContext) {
	at := s.prepareReorderTiming(state, decision, auth)
	decision.InterleaveAfterReorder(target, at)
}

// A release can fall due while waiting for the airport lock. Older snapshots
// can carry an imminent published release without a reservation.
func (s *Service) prepareReorderTiming(state aman.AirportState, decision *sequence.Decision, auth aman.CommandContext) time.Time {
	at := maxTime(auth.ReceivedAt, s.holdingPlanTime(state))
	for i := range decision.Input.Flights {
		f := &decision.Input.Flights[i]
		index := flightIndex(state.Flights, f.Callsign)
		if index < 0 {
			f.UsePhysicalTimeForGaps = false
			continue
		}
		if r := s.captureLegacyApproachRelease(state.Flights[index], state.Airport, at).ApproachRelease; r != nil {
			f.UsePhysicalTimeForGaps = false
			if r.HoldingID == f.HoldingQueueID {
				f.HoldingReleaseAt = &r.ReleaseAt
			}
		}
		f.AllowSuperstableRespace = auth.HasFMPAuthority() && f.CurrentSlot != nil && f.CurrentSlot.Time.After(at)
	}
	return at
}
