package services

import (
	"context"
	"errors"

	"FlightStrips/internal/config"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"
)

func (s *StripService) AuthorizeOffBlock(ctx context.Context, session int32, callsign, cid, airport, position string, revision pkg.StripRevision) error {
	bound, strip, err := s.authorizeStripBoard(ctx, session, callsign, cid, airport, position, revision)
	if err != nil {
		return err
	}
	definition := bound.Definition()
	if !definition.ServiceEnabled("cdm") || definition.DomainConfig().Cdm.Viff != "ctot_only" || strip.Origin != airport || !strip.HasFP || strip.EuroscopeSeenAt == nil || strip.BoardState.RemovedAt != nil {
		return shared.RejectAction("off-block requires an associated regional CDM departure")
	}
	// Even when this bay already requests PUSH, the click must consume
	// its observed revision before any milestone can be reported.
	updated, err := s.commitStripVisibility(ctx, session, strip, strip.BoardState)
	if err != nil {
		return err
	}
	if !updated {
		return shared.RejectAction("stale off-block revision")
	}
	return nil
}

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
		settings, ok := bound.Definition().Document().Workflow.Settings.(config.RADISSettings)
		if !ok {
			return shared.RejectAction("regional ground states unavailable")
		}
		states, ok := settings.BayGroundStates[strip.Bay]
		if !ok {
			return shared.RejectAction("invalid regional bay")
		}
		state = states.Departure
	}
	if state == current {
		return nil
	}
	rows, err := s.fieldStore.UpdateGroundState(ctx, session, callsign, &state, strip.Bay, &strip.Version)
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
