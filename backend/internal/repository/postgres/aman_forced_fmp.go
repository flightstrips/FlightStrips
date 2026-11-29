package postgres

import (
	"context"
	"errors"

	"FlightStrips/internal/aman"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type amanForcedFMPStore struct {
	pool *pgxpool.Pool
}

// NewAMANForcedFMPStore persists forced FMP grants per session.
func NewAMANForcedFMPStore(pool *pgxpool.Pool) aman.ForcedFMPStore {
	return &amanForcedFMPStore{pool: pool}
}

func (s *amanForcedFMPStore) LoadForcedFMP(ctx context.Context, sessionID int32) (aman.ForcedFMPGrant, bool, error) {
	grant := aman.ForcedFMPGrant{SessionID: sessionID}
	err := s.pool.QueryRow(ctx, `SELECT airport, callsign, cid, granted_at, controller_id FROM aman_forced_fmp WHERE session_id=$1`, sessionID).
		Scan(&grant.Airport, &grant.Callsign, &grant.CID, &grant.GrantedAt, &grant.ControllerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return aman.ForcedFMPGrant{}, false, nil
	}
	if err != nil {
		return aman.ForcedFMPGrant{}, false, err
	}
	grant.GrantedAt = grant.GrantedAt.UTC()
	return grant, true, nil
}

func (s *amanForcedFMPStore) SaveForcedFMP(ctx context.Context, grant aman.ForcedFMPGrant, holderFrequency string, fmpFrequencies []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// The controller presence trigger takes the same lock. The next statement
	// then reads presence committed by any writer that held it first.
	var session int32
	err = tx.QueryRow(ctx, `SELECT id FROM sessions WHERE id=$1 AND airport=$2 FOR NO KEY UPDATE`, grant.SessionID, grant.Airport).Scan(&session)
	if errors.Is(err, pgx.ErrNoRows) {
		return aman.ErrForcedFMPPresenceChanged
	}
	if err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, `
INSERT INTO aman_forced_fmp (session_id, airport, callsign, cid, granted_at, controller_id, fmp_frequencies)
SELECT $1::integer, $2::text, $3::text, $4::text, $5::timestamptz, $6::integer, $7::text[]
WHERE EXISTS (
    SELECT 1 FROM controllers
    WHERE session=$1 AND id=$6 AND callsign=$3 AND cid=$4 AND NOT observer
      AND aman_normalize_frequency(position) = aman_normalize_frequency($8)
) AND NOT EXISTS (
    SELECT 1 FROM controllers
    WHERE session=$1 AND NOT observer AND aman_normalize_frequency(position) = ANY($7)
)
ON CONFLICT (session_id) DO UPDATE SET airport=EXCLUDED.airport, callsign=EXCLUDED.callsign,
cid=EXCLUDED.cid, granted_at=EXCLUDED.granted_at, controller_id=EXCLUDED.controller_id,
fmp_frequencies=EXCLUDED.fmp_frequencies`,
		session, grant.Airport, grant.Callsign, grant.CID, grant.GrantedAt.UTC(), grant.ControllerID, fmpFrequencies, holderFrequency)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return aman.ErrForcedFMPPresenceChanged
	}
	return tx.Commit(ctx)
}

func (s *amanForcedFMPStore) ClearForcedFMP(ctx context.Context, grant aman.ForcedFMPGrant) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
DELETE FROM aman_forced_fmp WHERE session_id=$1 AND controller_id=$2 AND granted_at=$3 AND cid=$4`,
		grant.SessionID, grant.ControllerID, grant.GrantedAt, grant.CID)
	return tag.RowsAffected() != 0, err
}
