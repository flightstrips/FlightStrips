package recordings

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// lockRecordingID serializes Append, Import and Delete for one recording id,
// including before its row exists or after it was deleted.
func lockRecordingID(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "recording:"+id)
	return err
}

// tombstoned reports whether id was deleted. A tombstone of another owner is
// reported as not found, like any other recording of another owner.
func tombstoned(ctx context.Context, tx pgx.Tx, owner, id string) (bool, error) {
	var tombstoneOwner string
	err := tx.QueryRow(ctx, `SELECT owner_cid FROM controller_recording_tombstones WHERE id=$1`, id).Scan(&tombstoneOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if tombstoneOwner != owner {
		return false, pgx.ErrNoRows
	}
	return true, nil
}

// Delete removes one of owner's recordings. For plugin recordings it also
// removes the owner's activity, journaled or compacted, inside the recording's interval that no
// other remaining recording of the same controller callsign covers.
func (s *Store) Delete(ctx context.Context, owner, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return err
	}
	// Wait for a running compaction before the row lock below gives this
	// transaction an id, which would hold back live reads meanwhile.
	if err = lockJournalChunks(ctx, tx); err != nil {
		return err
	}
	var source, callsign string
	var started, end int64
	var open bool
	err = tx.QueryRow(ctx, `SELECT source,controller_callsign,started_at,COALESCE(ended_at,captured_through),ended_at IS NULL
        FROM controller_recordings WHERE id=$1 AND owner_cid=$2 FOR UPDATE`, id, owner).Scan(&source, &callsign, &started, &end, &open)
	if err != nil {
		return err
	}
	if open {
		// The journal runs ahead of the plugin's uploads: a recording still in
		// progress covers activity up to now, not just its last checkpoint.
		end = max(end, time.Now().UnixMilli())
	}
	if source == "plugin" {
		if err = deleteChunkedActivity(ctx, tx, owner, callsign, id, started, end); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM controller_activity_journal j
            WHERE j.owner_cid=$1 AND j.controller_callsign=$2 AND j.happened_at BETWEEN $3 AND $4
              AND NOT EXISTS (SELECT 1 FROM controller_recordings r
                WHERE r.id<>$5 AND r.owner_cid=$1 AND r.controller_callsign=$2 AND r.source='plugin'
                  AND j.happened_at BETWEEN r.started_at AND COALESCE(r.ended_at,r.captured_through))`,
			owner, callsign, started, end, id)
		if err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM controller_recordings WHERE id=$1`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO controller_recording_tombstones(id,owner_cid) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, owner); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
