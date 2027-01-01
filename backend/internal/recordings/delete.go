package recordings

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// lockRecordingID serializes Append, Import and Delete for one recording id,
// including before its row exists or after it was deleted.
func lockRecordingID(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "recording:"+id)
	return err
}

// tombstoned reports whether id was deleted. An id with another owner's
// tombstone or unsaved session is reported as not found, like any other
// recording of another owner, so nobody can take it over. The caller holds the
// id's lock.
func tombstoned(ctx context.Context, tx pgx.Tx, owner, id string) (bool, error) {
	var deleted, foreign bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_tombstones WHERE id=$1 AND owner_cid=$2),
        EXISTS(SELECT 1 FROM controller_recording_tombstones WHERE id=$1 AND owner_cid<>$2)
            OR EXISTS(SELECT 1 FROM controller_unsaved_sessions WHERE id=$1 AND owner_cid<>$2)`, id, owner).Scan(&deleted, &foreign)
	if err == nil && foreign {
		err = pgx.ErrNoRows
	}
	return deleted, err
}

// Delete removes one of owner's recordings. For plugin recordings it also
// removes the owner's activity, journaled or compacted, inside the recording's interval that no
// other remaining session of the same controller callsign needs.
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
		end = runningEnd(started, end, time.Now())
	}
	if source == "plugin" {
		if err = removeActivity(ctx, tx, owner, callsign, id, started, end); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM controller_recordings WHERE id=$1`, id); err != nil {
		return err
	}
	if err = bury(ctx, tx, owner, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// bury leaves the tombstone of a removed session, so that what its plugin still
// sends counts as delivered and does not bring it back.
func bury(ctx context.Context, tx pgx.Tx, owner, id string) error {
	_, err := tx.Exec(ctx, `INSERT INTO controller_recording_tombstones(id,owner_cid) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, owner)
	return err
}

// runningEnd is the last moment whose activity can belong to a session without
// an end: now, but never more than the longest session after its start. One
// that crashed long ago does not reach into later sessions.
func runningEnd(started, checkpoint int64, now time.Time) int64 {
	return max(checkpoint, min(now.UnixMilli(), started+maxRecordingSpan.Milliseconds()))
}

// coveringSessions are the sessions whose activity must stay: plugin recordings,
// and unsaved sessions until they are saved, discarded or expire. One that was
// saved later still reaches as far as it was registered.
const coveringSessions = `(SELECT id,owner_cid,controller_callsign,started_at,greatest(captured_through,registered_through) AS captured_through,ended_at FROM controller_recordings WHERE source='plugin'
    UNION ALL SELECT id,owner_cid,controller_callsign,started_at,captured_through,ended_at FROM controller_unsaved_sessions) r`

// recordingEnd is the last moment such a session can show. One still open may
// yet be extended by a delayed upload, up to the longest span allowed ($1).
const recordingEnd = `COALESCE(r.ended_at,r.started_at+$1::bigint)`

// neededUntil is the last moment a session needs when another one, starting at
// removed (an SQL expression), goes. A controller has one session at a time at
// a callsign, so an earlier one without an end stopped before that: it needs no
// more than its checkpoint, or it would keep the other's activity for a year.
// This trusts the order of the start times, which come from the computer's clock.
func neededUntil(removed string) string {
	return `CASE WHEN r.ended_at IS NULL AND r.started_at<` + removed + ` THEN r.captured_through ELSE ` + recordingEnd + ` END`
}

// removeActivity removes owner's activity at callsign in [started, end],
// journaled or compacted, that no session other than id needs. The caller holds
// the lock of lockJournalChunks.
func removeActivity(ctx context.Context, tx pgx.Tx, owner, callsign, id string, started, end int64) error {
	if err := deleteChunkedActivity(ctx, tx, owner, callsign, id, started, end); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM controller_activity_journal j
        WHERE j.owner_cid=$2 AND j.controller_callsign=$3 AND j.happened_at BETWEEN $4 AND $5
          AND NOT EXISTS (SELECT 1 FROM `+coveringSessions+`
            WHERE r.id<>$6 AND r.owner_cid=$2 AND r.controller_callsign=$3 AND j.happened_at BETWEEN r.started_at AND `+neededUntil("$4")+`)`,
		maxRecordingSpan.Milliseconds(), owner, callsign, started, end, id)
	return err
}
