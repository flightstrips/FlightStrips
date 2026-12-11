package services

import (
	"context"
	"errors"

	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
)

// SetOffBlockGroundState mirrors the RADIS EOBT/AOBT box into EuroScope: off-block
// sets PUSH, and undoing it restores the ground state of the strip's bay. The
// state is stored first, so EuroScope's echo is recognised as already applied.
func (s *StripService) SetOffBlockGroundState(ctx context.Context, session int32, callsign, cid, airport string, offBlock bool) error {
	strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
	if err != nil {
		return err
	}
	current := ""
	if strip.State != nil {
		current = *strip.State
	}
	state := euroscope.GroundStatePush
	if !offBlock {
		if current != euroscope.GroundStatePush {
			return nil
		}
		bound, err := s.workflowFor(ctx, session, airport)
		if err != nil {
			return err
		}
		decision, err := bound.Action(airportworkflow.Context{Session: session, Source: airportworkflow.HumanSource, Strip: workflowSnapshot(strip)}, "strip.state-for-move", airportworkflow.Move{Bay: strip.Bay})
		if err != nil {
			return err
		}
		state = ""
		if decision.GroundState != nil {
			state = *decision.GroundState
		}
	}
	if state == current {
		return nil
	}
	rows, err := s.fieldStore.UpdateGroundState(ctx, session, callsign, &state, strip.Bay, nil)
	if err != nil {
		return err
	}
	if rows != 1 {
		return errors.New("failed to update off-block ground state")
	}
	if s.esCommander == nil {
		return nil
	}
	return shared.DispatchCommand(ctx, session, euroscope.GroundStateEvent{Callsign: callsign, GroundState: state}, func() { s.esCommander.SendGroundState(session, cid, callsign, state) })
}
