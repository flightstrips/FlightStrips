package postgres

import (
	"FlightStrips/internal/database"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// HideAcceptedAirborneStrip finishes a tracking change when the frontend won the
// assumption. A nil strip means the handoff or flight has since changed.
func (r *stripRepository) HideAcceptedAirborneStrip(ctx context.Context, session int32, observed *models.Strip, owner, targetBay string, spacing int32) (*models.Strip, error) {
	var current *models.Strip
	order, err := r.appendToBay(ctx, session, observed.Callsign, targetBay, spacing, func(q *database.Queries) error {
		row, err := q.LockStrip(ctx, database.LockStripParams{Session: session, Callsign: observed.Callsign})
		if err != nil {
			return err
		}
		if row.ID != observed.ID || row.Bay != shared.BAY_AIRBORNE || row.Owner == nil || *row.Owner != owner ||
			row.TrackingController != observed.TrackingController || row.Origin != observed.Origin || row.Destination != observed.Destination {
			return pgx.ErrNoRows
		}
		// Check after acquiring the strip lock. The foreign key blocks new
		// coordination inserts until the bay and sequence have committed.
		_, err = q.GetCoordinationByStripID(ctx, database.GetCoordinationByStripIDParams{Session: session, StripID: row.ID})
		if err == nil {
			return pgx.ErrNoRows
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		current, err = stripToModel(row)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	current.Bay, current.Sequence = targetBay, &order
	current.Version++
	return current, nil
}

// CommitStripAssumption changes the owner and route in one transaction. It
// consumes the selected coordination when present and requires the strip to
// still have no coordination for a direct assumption.
func (r *stripRepository) CommitStripAssumption(ctx context.Context, session int32, strip *models.Strip, coordination *models.Coordination, owner string, nextOwners, previousOwners []string) (bool, error) {
	return r.commitStripAssumption(ctx, session, strip, coordination, owner, nextOwners, previousOwners, nil)
}

// Tracking reports do not increment the strip version. Check the reporting
// controller under the same lock as the handoff, including on a retry.
func (r *stripRepository) CommitTrackedStripAssumption(ctx context.Context, session int32, strip *models.Strip, coordination *models.Coordination, owner string, nextOwners, previousOwners []string) (bool, error) {
	return r.commitStripAssumption(ctx, session, strip, coordination, owner, nextOwners, previousOwners, &strip.TrackingController)
}

func (r *stripRepository) commitStripAssumption(ctx context.Context, session int32, strip *models.Strip, coordination *models.Coordination, owner string, nextOwners, previousOwners []string, tracker *string) (bool, error) {
	next, err := marshalOwners(nextOwners)
	if err != nil {
		return false, err
	}
	previous, err := marshalOwners(previousOwners)
	if err != nil {
		return false, err
	}
	observedNext, err := marshalOwners(strip.NextOwners)
	if err != nil {
		return false, err
	}
	observedPrevious, err := marshalOwners(strip.PreviousOwners)
	if err != nil {
		return false, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var version int32
	// Route recalculation can update station eligibility without bumping the
	// version. Compare the route as well as the revision used for the decision.
	err = tx.QueryRow(ctx, `SELECT version FROM strips
		WHERE session=$1 AND id=$2
		AND COALESCE(NULLIF(next_owners, 'null'::jsonb), '[]'::jsonb)=$3::jsonb
		AND COALESCE(NULLIF(previous_owners, 'null'::jsonb), '[]'::jsonb)=$4::jsonb
		AND ($5::varchar IS NULL OR (tracking_controller=$5 AND owner IS NOT DISTINCT FROM $6::varchar AND bay=$7))
		FOR UPDATE`, session, strip.ID, observedNext, observedPrevious, tracker, strip.Owner, strip.Bay).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if version != strip.Version {
		return false, nil
	}
	if coordination != nil {
		if coordination.StripID != strip.ID {
			return false, nil
		}
		consumed, err := tx.Exec(ctx, `DELETE FROM coordinations
			WHERE id=$1 AND session=$2 AND strip_id=$3 AND from_position=$4 AND to_position=$5`,
			coordination.ID, session, strip.ID, coordination.FromPosition, coordination.ToPosition)
		if err != nil {
			return false, err
		}
		if consumed.RowsAffected() != 1 {
			return false, nil
		}
	} else {
		// The locked strip row also serializes coordination inserts through
		// their foreign key. Recheck for a transfer created after our lookup.
		var pending bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM coordinations WHERE session=$1 AND strip_id=$2
		)`, session, strip.ID).Scan(&pending)
		if err != nil || pending {
			return false, err
		}
	}

	updated, err := tx.Exec(ctx, `UPDATE strips SET owner=$1,
		next_controller_sector=CASE WHEN owner IS DISTINCT FROM $1::varchar THEN NULL ELSE next_controller_sector END,
		next_owners=$2::jsonb, previous_owners=$3::jsonb,
		next_display_label=NULL, next_display_frequency=NULL, version=version+1
		WHERE session=$4 AND id=$5`, owner, next, previous, session, strip.ID)
	if err != nil {
		return false, err
	}
	if updated.RowsAffected() != 1 {
		return false, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
