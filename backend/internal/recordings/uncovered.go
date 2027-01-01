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
	// uncoveredInterval spaces the passes that remove uncovered activity.
	uncoveredInterval = time.Hour
	// uncoveredGrace leaves recent activity alone. It is journaled before the
	// plugin's first upload arrives, which a stuck upload queue or a crash can
	// delay by a day or more, and what is removed cannot be restored.
	uncoveredGrace = 48 * time.Hour
	// uncoveredJournalRows and uncoveredChunkViewers bound one transaction.
	uncoveredJournalRows  = 5000
	uncoveredChunkViewers = 200
)

// uncovered is the condition that no covering session r matches. It asks each
// table on its own: PostgreSQL does not use their indexes for an anti-join with
// coveringSessions, and sorts both tables instead.
func uncovered(match string) string {
	return `NOT EXISTS (SELECT 1 FROM controller_recordings r WHERE r.source='plugin' AND ` + match + `)
        AND NOT EXISTS (SELECT 1 FROM controller_unsaved_sessions r WHERE ` + match + `)`
}

// dropUncoveredActivity removes the activity of controllers that none of their
// sessions can show: they were not recording, or deleted or discarded the
// session while it went on. It returns how much it removed, counted once per controller. A
// fault in the journal does not keep compacted activity stored.
func (s *Store) dropUncoveredActivity(ctx context.Context, pause time.Duration) (int, error) {
	before := s.clock().Add(-uncoveredGrace).UnixMilli()
	wait := func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
			return nil
		}
	}
	journal, journalErr := s.dropAllUncoveredJournal(ctx, before, wait)
	if ctx.Err() != nil {
		return journal, ctx.Err()
	}
	chunked, chunkErr := s.dropAllUncoveredViewers(ctx, before, wait)
	return journal + chunked, errors.Join(journalErr, chunkErr)
}

func (s *Store) dropAllUncoveredJournal(ctx context.Context, before int64, wait func() error) (total int, err error) {
	for after := int64(0); ; {
		removed, last, err := s.dropUncoveredJournal(ctx, after, before)
		if err != nil {
			return total, fmt.Errorf("journal: %w", err)
		}
		total += removed
		if last == 0 {
			return total, nil
		}
		after = last
		if err = wait(); err != nil {
			return total, err
		}
	}
}

func (s *Store) dropAllUncoveredViewers(ctx context.Context, before int64, wait func() error) (total int, err error) {
	for chunk, viewer := int64(0), -1; ; {
		removed, last, err := s.dropUncoveredViewers(ctx, chunk, viewer, before)
		if err != nil {
			return total, fmt.Errorf("chunks: %w", err)
		}
		total += removed
		if last == nil {
			return total, nil
		}
		chunk, viewer = last.chunk, last.viewer
		if err = wait(); err != nil {
			return total, err
		}
	}
}

// dropUncoveredJournal looks at the next journal rows from before the given
// time with an id above after. It returns the last id it looked at, or 0 when
// none is left.
func (s *Store) dropUncoveredJournal(ctx context.Context, after, before int64) (removed int, last int64, err error) {
	err = s.uncoveredTransaction(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// Find the rows before the first write: from then on this transaction
		// holds back live reads until it commits.
		var ids []int64
		if err := tx.QueryRow(ctx, `WITH picked AS MATERIALIZED (
                SELECT id,owner_cid,controller_callsign,happened_at FROM controller_activity_journal
                WHERE id>$2 AND happened_at<$3 ORDER BY id LIMIT $4)
            SELECT COALESCE(max(id),0),COALESCE(array_agg(id) FILTER (WHERE `+uncovered(`r.owner_cid=p.owner_cid AND r.controller_callsign=p.controller_callsign
                AND p.happened_at BETWEEN r.started_at AND `+recordingEnd)+`),'{}') FROM picked p`,
			maxRecordingSpan.Milliseconds(), after, before, uncoveredJournalRows).Scan(&last, &ids); err != nil || len(ids) == 0 {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM controller_activity_journal WHERE id=ANY($1)`, ids)
		removed = int(tag.RowsAffected())
		return err
	})
	return removed, last, err
}

// dropUncoveredViewers does the same for compacted activity, for the next
// controllers' parts of chunks behind the given one that no single recording
// covers whole. It returns the last part it looked at, or nil when none is left.
func (s *Store) dropUncoveredViewers(ctx context.Context, chunk int64, viewer int, before int64) (removed int, last *viewerPart, err error) {
	err = s.uncoveredTransaction(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT v.chunk_id,v.first_at,v.viewer,v.offsets,v.owner_cid,v.controller_callsign FROM controller_activity_chunk_viewers v
            WHERE (v.chunk_id,v.viewer)>($2,$3) AND v.first_at<$5 AND `+uncovered(`r.owner_cid=v.owner_cid AND r.controller_callsign=v.controller_callsign
                AND r.started_at<=v.first_at AND `+recordingEnd+`>=v.last_at`)+`
            ORDER BY v.chunk_id,v.viewer LIMIT $4`, maxRecordingSpan.Milliseconds(), chunk, viewer, uncoveredChunkViewers, before)
		if err != nil {
			return err
		}
		parts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p viewerPart, err error) {
			err = row.Scan(&p.chunk, &p.firstAt, &p.viewer, &p.offsets, &p.owner.owner, &p.owner.callsign)
			return p, err
		})
		if err != nil || len(parts) == 0 {
			return err
		}
		last = &parts[len(parts)-1]
		covered, err := recordedIntervals(ctx, tx, parts)
		if err != nil {
			return err
		}
		removed, err = trimViewers(ctx, tx, parts, func(p viewerPart, at int64) bool {
			if at >= before {
				return false
			}
			for _, i := range covered[p.owner] {
				if at >= i[0] && at <= i[1] {
					return false
				}
			}
			return true
		})
		return err
	})
	return removed, last, err
}

// recordedIntervals returns when the controllers of parts were recording.
func recordedIntervals(ctx context.Context, tx pgx.Tx, parts []viewerPart) (map[journalViewer][][2]int64, error) {
	owners := make([]string, len(parts))
	from, to := parts[0].firstAt, parts[0].firstAt
	for i, p := range parts {
		owners[i] = p.owner.owner
		from = min(from, p.firstAt)
		// Offsets are not negative and a chunk spans at most this long.
		to = max(to, p.firstAt+journalChunkSpan.Milliseconds())
	}
	rows, err := tx.Query(ctx, `SELECT r.owner_cid,r.controller_callsign,r.started_at,`+recordingEnd+` FROM `+coveringSessions+`
        WHERE r.owner_cid=ANY($2) AND r.started_at<=$4 AND `+recordingEnd+`>=$3`,
		maxRecordingSpan.Milliseconds(), owners, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	covered := map[journalViewer][][2]int64{}
	for rows.Next() {
		var v journalViewer
		var i [2]int64
		if err = rows.Scan(&v.owner, &v.callsign, &i[0], &i[1]); err != nil {
			return nil, err
		}
		covered[v] = append(covered[v], i)
	}
	return covered, rows.Err()
}

// uncoveredTransaction runs one bounded removal, never beside a compaction or
// deletion.
func (s *Store) uncoveredTransaction(ctx context.Context, work func(context.Context, pgx.Tx) error) error {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockJournalChunks(ctx, tx); err != nil {
		return err
	}
	if err = work(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// runUncovered removes uncovered activity until ctx ends.
func (s *Store) runUncovered(ctx context.Context) {
	repeat(ctx, uncoveredInterval, func() {
		removed, err := s.dropUncoveredActivity(ctx, journalCompactPause)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to remove activity no recording covers", "removed", removed, "error", err)
		} else if removed > 0 {
			slog.InfoContext(ctx, "Removed activity no recording covers", "removed", removed)
		}
	})
}
