package postgres

import (
	"context"
	"encoding/json"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/compatibility"
	"FlightStrips/internal/models"

	"github.com/jackc/pgx/v5/pgtype"
)

// ProjectAMANArrivalETAs returns EuroScope-visible callsigns changed by one
// committed batch and reports whether concurrent changes or locks prevented
// part of the batch from being applied.
func (r *stripRepository) ProjectAMANArrivalETAs(writeCtx, commitCtx context.Context, session int32, airport string, revision aman.SequenceRevision, updates map[int32]models.ArrivalETA, now func() time.Time) ([]string, bool, error) {
	if len(updates) == 0 {
		return nil, false, nil
	}
	payload, err := json.Marshal(updates)
	if err != nil {
		return nil, false, err
	}
	tx, err := r.pool.Begin(writeCtx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(commitCtx)

	// Sample the application clock after waiting for a connection. PostgreSQL
	// also counts the elapsed time since the start of the statement.
	freshFor := pgtype.Interval{Microseconds: compatibility.FreshFor.Microseconds(), Valid: true}
	var changed []string
	var retry bool
	err = tx.QueryRow(writeCtx, projectAMANArrivalETAsSQL, session, airport, revision, payload, now().UTC(), freshFor, compatibility.ArrivalETASource).
		Scan(&changed, &retry)
	if err != nil {
		return nil, false, err
	}
	if err := writeCtx.Err(); err != nil {
		return nil, false, err
	}
	// Once commit starts, a gate change must not interrupt confirmation of
	// committed changes. Session removal and shutdown can still cancel it.
	if err := tx.Commit(commitCtx); err != nil {
		return nil, false, err
	}
	return changed, retry, nil
}

// Skip locks held by other workflows, including the stand timing revision
// the strip trigger updates. Reading the AMAN state revision does not lock
// the command aggregate.
const projectAMANArrivalETAsSQL = `
WITH candidates AS (
    SELECT strip_id::integer AS id, eta, (eta->>'calculated_at')::timestamptz AS calculated_at
    FROM jsonb_each($4::jsonb) AS payload(strip_id, eta)
),
matching AS MATERIALIZED (
    SELECT s.id, c.eta, c.calculated_at, s.arrival_eta AS previous_eta
    FROM candidates c
    JOIN strips s ON s.id = c.id AND s.session = $1
    WHERE EXISTS (
        SELECT 1 FROM aman_session_states
        WHERE session_id = $1 AND airport = $2 AND revision = $3
    )
      AND c.eta->>'source' = $7
      AND c.calculated_at >= $5::timestamptz - $6::interval
      AND s.arrival_eta IS DISTINCT FROM c.eta
      AND NOT COALESCE(
          s.arrival_eta->>'source' = $7 AND (
              (s.arrival_eta->>'calculated_at')::timestamptz > c.calculated_at
              -- Preserve the original precision in JSON. Distinct times that
              -- round to the same PostgreSQL timestamp are retried on a later
              -- prediction rather than overwriting a potentially newer value.
              OR ((s.arrival_eta->>'calculated_at')::timestamptz = c.calculated_at
                  AND s.arrival_eta->>'calculated_at' <> c.eta->>'calculated_at')
              OR (s.arrival_eta->>'time' = c.eta->>'time'
                  AND (s.arrival_eta->>'calculated_at')::timestamptz >= $5::timestamptz - $6::interval / 2)
          ),
          false
      )
),
locked AS MATERIALIZED (
    SELECT m.id, m.eta, m.calculated_at
    FROM matching m
    JOIN strips s ON s.id = m.id AND s.session = $1
    WHERE s.arrival_eta IS NOT DISTINCT FROM m.previous_eta
    ORDER BY m.id
    FOR NO KEY UPDATE OF s SKIP LOCKED
),
timing_revision AS MATERIALIZED (
    SELECT session_id
    FROM arrival_eta_revisions
    WHERE session_id = $1 AND EXISTS (SELECT 1 FROM locked)
    FOR NO KEY UPDATE SKIP LOCKED
),
changed AS (
    UPDATE strips s
    SET arrival_eta = e.eta, version = s.version + 1
    FROM locked e, timing_revision
    WHERE s.id = e.id
      AND e.calculated_at >= $5::timestamptz - $6::interval + (clock_timestamp() - statement_timestamp())
    RETURNING s.callsign, s.euroscope_seen_at IS NOT NULL AS visible
)
SELECT ARRAY(SELECT callsign FROM changed WHERE visible ORDER BY callsign),
       (SELECT count(*) FROM locked) < (SELECT count(*) FROM matching)
       OR (EXISTS (SELECT 1 FROM locked) AND NOT EXISTS (SELECT 1 FROM timing_revision))`
