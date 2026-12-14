package postgres

import (
	"FlightStrips/internal/database"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"context"
	"errors"
	"reflect"

	"github.com/jackc/pgx/v5"
)

func (r *stripRepository) UpdateRunwayClearance(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.applyRunwayAction(ctx, session, callsign, shared.GrantRunwayClearance, nil)
}

func (r *stripRepository) UpdateRunwayClearanceAtEndOfBay(ctx context.Context, session int32, callsign string, spacing int32) (int64, error) {
	return r.applyRunwayAction(ctx, session, callsign, shared.GrantRunwayClearance, &spacing)
}

func (r *stripRepository) SetRwyArrRunwayStatusOnEntry(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.applyRunwayAction(ctx, session, callsign, shared.EnterArrivalRunway, nil)
}

func (r *stripRepository) UpdateArrivalRunwayConfirmation(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.applyRunwayAction(ctx, session, callsign, shared.ConfirmArrival, nil)
}

func (r *stripRepository) UpdateRunwayConfirmation(ctx context.Context, session int32, callsign string) (int64, error) {
	return r.applyRunwayAction(ctx, session, callsign, shared.ConfirmDeparture, nil)
}

// Runway assignments and confirmations must use the same session lock so that
// the traffic snapshot stays valid until the change commits.
func (r *stripRepository) withLockedRunwayStrip(ctx context.Context, session int32, callsign string, write func(*database.Queries, database.Strip) (int64, error)) (int64, error) {
	tx, bound := r.db.(pgx.Tx)
	if !bound {
		var err error
		tx, err = r.pool.Begin(ctx)
		if err != nil {
			return 0, err
		}
		defer tx.Rollback(ctx)
	}
	if _, err := tx.Exec(ctx, "SELECT id FROM sessions WHERE id=$1 FOR UPDATE", session); err != nil {
		return 0, err
	}
	q := database.New(tx)
	strip, err := q.LockStrip(ctx, database.LockStripParams{Session: session, Callsign: callsign})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	affected, err := write(q, strip)
	if err != nil || bound {
		return affected, err
	}
	return affected, tx.Commit(ctx)
}

func (r *stripRepository) UpdateRunway(ctx context.Context, session int32, callsign string, runway *string, version *int32) (int64, error) {
	return r.withLockedRunwayStrip(ctx, session, callsign, func(q *database.Queries, strip database.Strip) (int64, error) {
		confirmed := strip.RunwayConfirmed
		if shared.IsRunwayBay(strip.Bay) && confirmed {
			var err error
			confirmed, err = recheckRunwayConfirmation(ctx, q, strip, strip.Bay, runway)
			if err != nil {
				return 0, err
			}
		}
		return q.UpdateStripRunwayByID(ctx, database.UpdateStripRunwayByIDParams{
			Session: session, Callsign: callsign, Version: version, Runway: runway, RunwayConfirmed: confirmed,
		})
	})
}

func listRunwayTraffic(ctx context.Context, q *database.Queries, session int32, callsign string) ([]database.ListRunwayTrafficRow, error) {
	return q.ListRunwayTraffic(ctx, database.ListRunwayTrafficParams{
		Session: session, Callsign: callsign, Bays: []string{shared.BAY_RWY_ARR, shared.BAY_DEPART},
	})
}

// Only recheck a proposed green strip when the locked strip did not
// already hold that confirmation. Routine position updates need no traffic read.
func recheckRunwayConfirmation(ctx context.Context, q *database.Queries, strip database.Strip, bay string, runway *string) (bool, error) {
	if strip.Bay == bay && strip.RunwayConfirmed && reflect.DeepEqual(strip.Runway, runway) {
		return true, nil
	}
	traffic, err := listRunwayTraffic(ctx, q, strip.Session, strip.Callsign)
	if err != nil {
		return false, err
	}
	return shared.CanConfirmRunway(bay, runway, traffic, false), nil
}

func (r *stripRepository) updateRunwayStrip(ctx context.Context, strip *models.Strip) (int64, error) {
	next := *strip
	affected, err := r.withLockedRunwayStrip(ctx, strip.Session, strip.Callsign, func(q *database.Queries, current database.Strip) (int64, error) {
		// A full sync carries the clearance it read earlier. Keep any intervening
		// controller decision and don't replay an unchanged, stale assignment.
		if basis := shared.StripSyncWriteBasis(ctx); basis != nil && !shared.StripSyncLifecycleRestart(ctx) {
			next.RunwayCleared = current.RunwayCleared
			next.RunwayConfirmed = current.RunwayConfirmed
			if reflect.DeepEqual(next.Runway, basis.Runway) {
				next.Runway = current.Runway
			}
		}
		if next.RunwayConfirmed {
			var err error
			next.RunwayConfirmed, err = recheckRunwayConfirmation(ctx, q, current, next.Bay, next.Runway)
			if err != nil {
				return 0, err
			}
		}
		return updateStrip(ctx, q, &next)
	})
	if err == nil && affected == 1 {
		*strip = next
	}
	return affected, err
}

func (r *stripRepository) applyRunwayAction(ctx context.Context, session int32, callsign string, action shared.RunwayAction, spacing *int32) (int64, error) {
	return r.withLockedRunwayStrip(ctx, session, callsign, func(q *database.Queries, strip database.Strip) (int64, error) {
		return applyRunwayAction(ctx, q, strip, action, spacing)
	})
}

func applyRunwayAction(ctx context.Context, q *database.Queries, strip database.Strip, action shared.RunwayAction, spacing *int32) (int64, error) {
	session, callsign := strip.Session, strip.Callsign
	traffic, err := listRunwayTraffic(ctx, q, session, callsign)
	if err != nil {
		return 0, err
	}
	var hasTactical bool
	if action.IsArrivalEntry(strip.Bay) {
		tactical, err := q.ListTacticalStripBaySequences(ctx, database.ListTacticalStripBaySequencesParams{
			SessionID: session, Bay: shared.BAY_RWY_ARR,
		})
		if err != nil {
			return 0, err
		}
		hasTactical = len(tactical) > 0
	}

	previousBay, cleared, confirmed := strip.Bay, strip.RunwayCleared, strip.RunwayConfirmed
	if !action.Apply(&strip, traffic, hasTactical) {
		return 0, nil
	}
	if previousBay == strip.Bay && cleared == strip.RunwayCleared && confirmed == strip.RunwayConfirmed {
		// The requested state already matches the locked strip. Report success
		// without advancing its version or changing its position in the bay.
		return 1, nil
	}
	if spacing != nil && strip.Bay != previousBay {
		last, err := q.GetMaxSequenceInBayUnified(ctx, database.GetMaxSequenceInBayUnifiedParams{Session: session, Bay: strip.Bay})
		if err != nil {
			return 0, err
		}
		next := last + *spacing
		strip.Sequence = &next
	}
	return q.UpdateRunwayClearance(ctx, database.UpdateRunwayClearanceParams{
		Session: session, Callsign: callsign, Bay: strip.Bay, Sequence: strip.Sequence,
		RunwayCleared: strip.RunwayCleared, RunwayConfirmed: strip.RunwayConfirmed,
	})
}
