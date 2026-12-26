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
	// packAfter is the age from which a recording's radar is packed.
	packAfter = 30 * 24 * time.Hour
	// packInterval spaces the passes.
	packInterval = time.Hour
	// packChunkEvents and packChunkBytes bound one packed chunk. Larger ones
	// barely compress better, and a live read decodes a whole chunk per page.
	packChunkEvents = 25000
	packChunkBytes  = 16 << 20
)

// SetPackOldRecordings is called once at assembly, before the workers start.
// Every backend with this code reads packed radar; older ones cannot.
func (s *Store) SetPackOldRecordings(enabled bool) { s.packOldRecordings = enabled }

// runPacking packs recordings as they reach packAfter, until ctx ends.
func (s *Store) runPacking(ctx context.Context) {
	repeat(ctx, packInterval, func() {
		packed, err := s.packRecordings(ctx, journalCompactPause)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to pack older recordings", "packed_chunks", packed, "error", err)
		} else if packed > 0 {
			slog.InfoContext(ctx, "Packed older recordings", "packed_chunks", packed)
		}
	})
}

// packRecordings packs the radar of every recording older than packAfter, one
// new chunk per transaction, and returns how many it wrote. A recording that
// fails keeps its chunks as they are and is passed over until the next pass.
func (s *Store) packRecordings(ctx context.Context, pause time.Duration) (packed int, err error) {
	ids, err := s.unpackedRecordings(ctx, s.clock().Add(-packAfter))
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, id := range ids {
		if err := s.compactAbandonedTail(ctx, id); err != nil {
			failures = append(failures, fmt.Errorf("recording %s: %w", id, err))
			continue
		}
		for {
			more, err := s.packNextChunk(ctx, id)
			if ctx.Err() != nil {
				return packed, ctx.Err()
			}
			if err != nil {
				failures = append(failures, fmt.Errorf("recording %s: %w", id, err))
			}
			if err != nil || !more {
				break
			}
			packed++
			select {
			case <-ctx.Done():
				return packed, ctx.Err()
			case <-time.After(pause):
			}
		}
	}
	return packed, errors.Join(failures...)
}

func (s *Store) unpackedRecordings(ctx context.Context, before time.Time) ([]string, error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM controller_recordings r WHERE `+recordingEndedBefore+`
        AND (EXISTS(SELECT 1 FROM controller_recording_chunks k WHERE k.recording_id=r.id AND NOT k.packed)
          OR EXISTS(SELECT 1 FROM controller_recording_events e WHERE e.recording_id=r.id)) ORDER BY started_at,id`, before, before.UnixMilli())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// compactAbandonedTail moves the last reports of a recording that never ended
// into a chunk. Those of one that did are moved when it ends.
func (s *Store) compactAbandonedTail(ctx context.Context, id string) error {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return err
	}
	if err = compactTail(ctx, tx, id, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// packNextChunk replaces a recording's first run of unpacked chunks with one
// packed chunk in their place, and reports whether it found any. The order of
// the reports stays the same, so a live cursor, which counts them, stays valid.
func (s *Store) packNextChunk(ctx context.Context, id string) (bool, error) {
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
	rows, err := tx.Query(ctx, `SELECT chunk,event_count,raw_bytes,packed FROM controller_recording_chunks
        WHERE recording_id=$1 AND chunk>=(SELECT min(chunk) FROM controller_recording_chunks WHERE recording_id=$1 AND NOT packed) ORDER BY chunk`, id)
	if err != nil {
		return false, err
	}
	type meta struct {
		chunk, count, rawBytes int
		packed                 bool
	}
	metas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m meta, err error) {
		err = row.Scan(&m.chunk, &m.count, &m.rawBytes, &m.packed)
		return m, err
	})
	if err != nil || len(metas) == 0 {
		return false, err
	}
	var numbers []int
	count, rawBytes := 0, 0
	for _, m := range metas {
		if m.packed || len(numbers) > 0 && (count+m.count > packChunkEvents || rawBytes+m.rawBytes > packChunkBytes) {
			break
		}
		numbers = append(numbers, m.chunk)
		count += m.count
		rawBytes += m.rawBytes
	}
	events := make([]Event, 0, count)
	for _, number := range numbers {
		var blob []byte
		if err = tx.QueryRow(ctx, `SELECT events FROM controller_recording_chunks WHERE recording_id=$1 AND chunk=$2`, id, number).Scan(&blob); err != nil {
			return false, err
		}
		part, err := decodeChunk(blob)
		if err != nil {
			return false, fmt.Errorf("chunk %d: %w", number, err)
		}
		events = append(events, part...)
	}
	if len(events) != count {
		return false, fmt.Errorf("chunks from %d hold %d events, expected %d", numbers[0], len(events), count)
	}
	// All of this happens before the first write: from then on the transaction
	// holds back new activity from live reads until it commits.
	blob, err := packExactly(events, encodePackedChunk)
	if err != nil {
		return false, fmt.Errorf("chunks from %d would not read back unchanged: %w", numbers[0], err)
	}
	removed, err := tx.Exec(ctx, `DELETE FROM controller_recording_chunks WHERE recording_id=$1 AND chunk=ANY($2) AND chunk<>$3`, id, numbers, numbers[0])
	if err != nil {
		return false, err
	}
	if removed.RowsAffected() != int64(len(numbers)-1) {
		return false, fmt.Errorf("chunks changed while packing: removed %d of %d", removed.RowsAffected(), len(numbers)-1)
	}
	c := describeEvents(events)
	if _, err = tx.Exec(ctx, `UPDATE controller_recording_chunks SET first_at=$3,last_at=$4,event_count=$5,raw_bytes=$6,callsigns=$7,events=$8,packed=true
        WHERE recording_id=$1 AND chunk=$2`, id, numbers[0], c.firstAt, c.lastAt, c.count, rawBytes, c.callsigns, blob); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
