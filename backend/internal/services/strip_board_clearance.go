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

// Keep the paper and the EuroScope flag on the same board revision.
func (s *StripService) applyStripBoardDecisionWithClearance(ctx context.Context, session int32, cid string, b *airportworkflow.Bound, strip *models.Strip, d airportworkflow.Decision) error {
	if d.Cleared == nil {
		return s.applyStripBoardDecision(ctx, session, strip, d)
	}
	store, ok := s.stripReader.(interface {
		UpdateBoardClearance(context.Context, int32, int32, int32, bool, *models.StripBoardState) (bool, error)
	})
	if !ok {
		return shared.RejectAction("board clearance persistence unavailable")
	}
	state := *strip.BoardState
	state.Annotations = *d.Annotations
	if d.Visibility != nil && !d.Visibility.Visible {
		now := s.boardTime()
		state.RemovedAt, state.RemovalReason = &now, d.Visibility.Reason
	}
	if err := shared.ValidateCommandAuthority(ctx, session); err != nil {
		return err
	}
	cleared := *d.Cleared
	updated, err := store.UpdateBoardClearance(ctx, session, strip.ID, strip.Version, cleared, &state)
	if err != nil {
		return err
	}
	if !updated {
		return shared.RejectAction("strip board strip changed; retry from current board")
	}
	defer shared.PublishStripUpdate(ctx, s.publisher, session, strip.Callsign)
	if s.esCommander == nil || !strip.HasFP || strip.EuroscopeSeenAt == nil {
		return nil
	}
	if strip.Cleared != cleared {
		err = shared.DispatchCommand(ctx, session, euroscope.ClearedFlagEvent{Callsign: strip.Callsign, Cleared: cleared}, func() { s.esCommander.SendClearedFlag(session, cid, strip.Callsign, cleared) })
		if err != nil {
			return err
		}
	}
	if !cleared || strip.FlightRules == "V" || valueInt32(strip.ClearedAltitude) > 0 {
		return nil
	}
	// Without a runway only an unambiguous initial altitude is available.
	var altitude int32
	if strip.Runway != nil && *strip.Runway != "" {
		level, _ := workflowInitialCFL(b, *strip.Runway)
		altitude = int32(level)
	} else {
		for _, level := range b.Definition().Document().Geography.InitialCFLFT {
			if altitude != 0 && altitude != int32(level) {
				return nil
			}
			altitude = int32(level)
		}
	}
	if altitude == 0 || valueInt32(strip.ClearedAltitude) == altitude {
		return nil
	}
	return shared.DispatchCommand(ctx, session, euroscope.ClearedAltitudeEvent{Callsign: strip.Callsign, Altitude: altitude}, func() { s.esCommander.SendClearedAltitude(session, cid, strip.Callsign, altitude) })
}

// A EuroScope clearance change updates both values in a single revision.
// A non-nil point is what CLD wrote in the SID/POINT box, stored alongside the mark.
func (s *StripService) reconcileCLDMark(ctx context.Context, session int32, strip *models.Strip, cleared bool, point *string) error {
	store, ok := s.stripReader.(interface {
		UpdateBoardClearance(context.Context, int32, int32, int32, bool, *models.StripBoardState) (bool, error)
	})
	if !ok {
		return shared.RejectAction("board clearance persistence unavailable")
	}
	state := *strip.BoardState
	state.Annotations.CLD = cleared
	if point != nil {
		state.Annotations.ClearedPoint = *point
	}
	updated, err := store.UpdateBoardClearance(ctx, session, strip.ID, strip.Version, cleared, &state)
	if err != nil {
		return err
	}
	if !updated {
		return shared.RejectAction("strip changed during clearance reconciliation")
	}
	return nil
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
