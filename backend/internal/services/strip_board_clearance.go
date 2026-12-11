package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// applyStripBoardDecisionWithClearance applies a board decision that may also
// carry a clearance command (RADIS CLD, or binning a cleared strip). The cleared
// flag is stored first so the board-state write is the last version bump the
// board sees, then EuroScope is told once the board state is saved.
func (s *StripService) applyStripBoardDecisionWithClearance(ctx context.Context, session int32, cid string, strip *models.Strip, d airportworkflow.Decision) error {
	if d.Cleared == nil || *d.Cleared == strip.Cleared {
		return s.applyStripBoardDecision(ctx, session, strip, d)
	}
	cleared := *d.Cleared
	version := strip.Version
	count, err := s.fieldStore.UpdateClearedFlag(ctx, session, strip.Callsign, cleared, strip.Bay, &version)
	if err != nil {
		return err
	}
	if count != 1 {
		return shared.RejectAction("strip board strip changed; retry from current board")
	}
	updated, err := s.stripReader.GetByCallsign(ctx, session, strip.Callsign)
	if err != nil {
		return err
	}
	if err := s.applyStripBoardDecision(ctx, session, updated, d); err != nil {
		return err
	}
	if s.esCommander == nil {
		return nil
	}
	return shared.DispatchCommand(ctx, session, euroscope.ClearedFlagEvent{Callsign: strip.Callsign, Cleared: cleared}, func() { s.esCommander.SendClearedFlag(session, cid, strip.Callsign, cleared) })
}

// reconcileCLDMark mirrors a EuroScope clearance-flag change onto the strip's
// CLD mark.
func (s *StripService) reconcileCLDMark(ctx context.Context, session int32, callsign string, cld bool) error {
	return s.reconcileBoardAnnotations(ctx, session, callsign, func(a *pkg.StripAnnotations) { a.CLD = cld })
}

// reconcileBoardAnnotations applies a server-side change to a strip's board
// annotations, retrying once if the strip changes underneath.
func (s *StripService) reconcileBoardAnnotations(ctx context.Context, session int32, callsign string, update func(*pkg.StripAnnotations)) error {
	for range 2 {
		strip, err := s.stripReader.GetByCallsign(ctx, session, callsign)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if strip.BoardState == nil {
			return nil
		}
		state := *strip.BoardState
		update(&state.Annotations)
		if state.Annotations == strip.BoardState.Annotations {
			return nil
		}
		ok, err := s.commitStripVisibility(ctx, session, strip, &state)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return shared.RejectAction("strip board strip changed during annotation reconciliation; retry")
}

// applyMoveAnnotations stores the board annotations a move retires. Only the
// runway mark is taken from the move's decision, so a concurrent edit to any
// other annotation is kept.
func (s *StripService) applyMoveAnnotations(ctx context.Context, session int32, callsign string, annotations pkg.StripAnnotations) error {
	return s.reconcileBoardAnnotations(ctx, session, callsign, func(a *pkg.StripAnnotations) { a.RunwayMark = annotations.RunwayMark })
}
