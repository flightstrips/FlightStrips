package recordings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// recordingLifetime is how long a recording is kept: from its end, or for
	// an uploaded log from the upload, since the log itself may be years old.
	recordingLifetime = 365 * 24 * time.Hour
	// maxRecordingSpan is the longest recording a batch may describe (see
	// Batch.validate). One that ended inside its lifetime started at most this
	// long before, so older activity belongs to no remaining recording.
	maxRecordingSpan = 48 * time.Hour
	// expiryInterval spaces the expiry passes.
	expiryInterval = time.Hour
	// expiryActivityChunks and expiryJournalRows bound one activity removal.
	expiryActivityChunks = 20
	expiryJournalRows    = 1000
)

// expireRecordings removes every recording past its lifetime, and then the
// activity too old for any remaining one. A recording that cannot be removed is
// passed over until the next pass.
func (s *Store) expireRecordings(ctx context.Context, pause time.Duration) (removed int, err error) {
	cutoff := s.clock().Add(-recordingLifetime)
	ids, err := s.expiredRecordings(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	wait := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
			return nil
		}
	}
	var failures []error
	for _, id := range ids {
		expired, err := s.expireRecording(ctx, id, cutoff)
		if err != nil {
			failures = append(failures, fmt.Errorf("recording %s: %w", id, err))
		} else if expired {
			removed++
		}
		if err = wait(); err != nil {
			return removed, err
		}
	}
	for {
		more, err := s.expireActivity(ctx, cutoff.Add(-maxRecordingSpan))
		if err != nil {
			failures = append(failures, fmt.Errorf("activity: %w", err))
		}
		if err != nil || !more {
			return removed, errors.Join(failures...)
		}
		if err = wait(); err != nil {
			return removed, err
		}
	}
}

// recordingEndedBefore selects recordings by age: $1 is the limit as a timestamp
// and $2 the same in milliseconds. For an upload, updated_at is the time of the
// upload. A recording without an end was abandoned at its last checkpoint, but
// only if no batch arrived since: the checkpoint is the controller's clock, which
// can be wrong.
const recordingEndedBefore = `CASE WHEN source='upload' THEN updated_at<$1
    ELSE COALESCE(ended_at,captured_through)<$2 AND (ended_at IS NOT NULL OR updated_at<$1) END`

func (s *Store) expiredRecordings(ctx context.Context, cutoff time.Time) ([]string, error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM controller_recordings WHERE `+recordingEndedBefore+` ORDER BY started_at,id`, cutoff, cutoff.UnixMilli())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// expireRecording removes one recording unless it changed since it was listed.
// Like a deletion it leaves a tombstone, so a plugin that still holds data for
// it neither retries forever nor recreates it.
func (s *Store) expireRecording(ctx context.Context, id string, cutoff time.Time) (bool, error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return false, err
	}
	var owner string
	err = tx.QueryRow(ctx, `DELETE FROM controller_recordings WHERE id=$3 AND `+recordingEndedBefore+` RETURNING owner_cid`, cutoff, cutoff.UnixMilli(), id).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO controller_recording_tombstones(id,owner_cid) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, owner); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// expireActivity removes one portion of the activity from before the given
// time, and reports whether more may be left. A chunk goes as a whole, once
// none of its viewers may still replay a part of it.
func (s *Store) expireActivity(ctx context.Context, before time.Time) (more bool, err error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err = lockJournalChunks(ctx, tx); err != nil {
		return false, err
	}
	// Find the chunks before the first write: from then on this transaction
	// holds back live reads until it commits.
	rows, err := tx.Query(ctx, `SELECT chunk_id FROM controller_activity_chunk_viewers GROUP BY chunk_id HAVING max(last_at)<$1 ORDER BY chunk_id LIMIT $2`,
		before.UnixMilli(), expiryActivityChunks)
	if err != nil {
		return false, err
	}
	chunks, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}
	// Only a row that could not be compacted is still in the journal by now, at
	// its low end. No index leads with the time, so look at those rows only.
	rows, err = tx.Query(ctx, `SELECT id FROM (SELECT id,happened_at FROM controller_activity_journal ORDER BY id LIMIT $2) oldest WHERE happened_at<$1`,
		before.UnixMilli(), expiryJournalRows)
	if err != nil {
		return false, err
	}
	entries, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}
	if len(chunks) == 0 && len(entries) == 0 {
		return false, nil
	}
	if _, err = tx.Exec(ctx, `DELETE FROM controller_activity_chunks WHERE id=ANY($1)`, chunks); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM controller_activity_journal WHERE id=ANY($1)`, entries); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// runExpiry removes what is past its lifetime until ctx ends.
func (s *Store) runExpiry(ctx context.Context) {
	repeat(ctx, expiryInterval, func() {
		removed, err := s.expireRecordings(ctx, journalCompactPause)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to remove expired recordings", "removed", removed, "error", err)
		} else if removed > 0 {
			slog.InfoContext(ctx, "Removed expired recordings", "removed", removed)
		}
	})
}
