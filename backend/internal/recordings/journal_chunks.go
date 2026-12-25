package recordings

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// journalSettleTime keeps recent activity in the journal, where live
	// playback follows it row by row.
	journalSettleTime = 6 * time.Hour
	// journalForceTime compacts a batch that never fills on a quiet network.
	journalForceTime = 48 * time.Hour
	// journalCompactRows bounds one compaction transaction. With a dozen
	// controllers online it holds a few hundred distinct changes.
	journalCompactRows = 5000
	// journalChunkSpan bounds the time one batch covers, so an event's offset
	// inside its chunk always fits an integer.
	journalChunkSpan = 24 * time.Hour
	// journalCompactInterval spaces the compaction passes.
	journalCompactInterval = 10 * time.Minute
	// journalCompactPause leaves the database room between two batches while a
	// large backlog is worked through.
	journalCompactPause = 200 * time.Millisecond
)

type journalViewer struct{ owner, callsign string }

// sharedEvent is one stored change and the controllers who may replay it.
type sharedEvent struct {
	// ID is the lowest journal id of the copies it replaces. It keeps the
	// order of changes that share a millisecond.
	ID       int64           `json:"i"`
	Time     int64           `json:"t"`
	Callsign string          `json:"c,omitempty"`
	Snapshot bool            `json:"s,omitempty"`
	Viewers  []int           `json:"v"`
	Data     json.RawMessage `json:"d"`
}

func encodeSharedEvents(events []sharedEvent) (blob []byte, rawBytes int, err error) {
	var raw bytes.Buffer
	encoder := json.NewEncoder(&raw)
	encoder.SetEscapeHTML(false)
	if err = encoder.Encode(events); err != nil {
		return nil, 0, err
	}
	if raw.Len() > maxChunkBytes {
		return nil, 0, fmt.Errorf("activity chunk of %d bytes exceeds the limit", raw.Len())
	}
	return chunkEncoder.EncodeAll(raw.Bytes(), make([]byte, 0, raw.Len()/16)), raw.Len(), nil
}

func decodeSharedEvents(blob []byte) ([]sharedEvent, error) {
	raw, err := chunkDecoder.DecodeAll(blob, nil)
	if err != nil {
		return nil, fmt.Errorf("decompress activity chunk: %w", err)
	}
	var events []sharedEvent
	if err = json.Unmarshal(raw, &events); err != nil {
		return nil, fmt.Errorf("decode activity chunk: %w", err)
	}
	return events, nil
}

// lockJournalChunks serializes compaction and deletion, so an entry is never
// moved into a chunk while a deletion looks for it, on any backend replica.
func lockJournalChunks(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('recording-activity-chunks',0))`)
	return err
}

// RunJournalCompaction moves settled activity into shared chunks until ctx ends.
func (s *Store) RunJournalCompaction(ctx context.Context) {
	ticker := time.NewTicker(journalCompactInterval)
	defer ticker.Stop()
	for {
		moved, err := s.compactJournal(ctx, journalCompactRows, journalCompactPause)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to compact recorded activity", "moved_rows", moved, "error", err)
		} else if moved > 0 {
			slog.InfoContext(ctx, "Compacted recorded activity", "moved_rows", moved)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// compactJournal runs batches until no full or overdue batch is left.
func (s *Store) compactJournal(ctx context.Context, batchRows int, pause time.Duration) (int, error) {
	total := 0
	after := int64(0)
	for {
		moved, last, err := s.compactJournalBatch(ctx, after, batchRows)
		total += moved
		if err != nil || moved == 0 {
			return total, err
		}
		// Continue behind the rows just removed instead of scanning over them.
		after = last
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-time.After(pause):
		}
	}
}

// journalCopy is one journal row without its data.
type journalCopy struct {
	id, at   int64
	viewer   journalViewer
	xact     string
	hash     int64
	callsign string
	snapshot bool
}

// compactJournalBatch moves up to limit settled rows with an id above after
// into chunks, in one transaction. It returns how many it moved and the last id.
func (s *Store) compactJournalBatch(ctx context.Context, after int64, limit int) (int, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, after, err
	}
	defer tx.Rollback(ctx)
	if err = lockJournalChunks(ctx, tx); err != nil {
		return 0, after, err
	}
	now := s.clock()
	// Only rows older than every running transaction move: a live reader has
	// either received them or is told to start over (see liveJournal).
	rows, err := tx.Query(ctx, `SELECT id,happened_at,owner_cid,controller_callsign,COALESCE(xact::text,''),jsonb_hash_extended(data,0),
        COALESCE(data->'state'->>'callsign',''),COALESCE(data->>'type'='board_snapshot',false)
        FROM controller_activity_journal
        WHERE id>$1 AND happened_at<$2 AND (xact IS NULL OR xact<pg_snapshot_xmin(pg_current_snapshot()))
        ORDER BY id LIMIT $3`, after, now.Add(-journalSettleTime).UnixMilli(), limit)
	if err != nil {
		return 0, after, err
	}
	copies, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c journalCopy, err error) {
		err = row.Scan(&c.id, &c.at, &c.viewer.owner, &c.viewer.callsign, &c.xact, &c.hash, &c.callsign, &c.snapshot)
		return c, err
	})
	if err != nil || len(copies) == 0 {
		return 0, after, err
	}
	full := len(copies) == limit
	first, last := copies[0].at, copies[0].at
	for i, c := range copies {
		low, high := min(first, c.at), max(last, c.at)
		if high-low > journalChunkSpan.Milliseconds() {
			copies, full = copies[:i], true
			break
		}
		first, last = low, high
	}
	if !full && first > now.Add(-journalForceTime).UnixMilli() {
		// Wait for more: a small chunk compresses poorly.
		return 0, after, nil
	}
	events, viewers := shareCopies(copies)
	if err = loadSharedData(ctx, tx, events); err != nil {
		return 0, after, err
	}
	var maxXact *string
	ids := make([]int64, len(copies))
	for i, c := range copies {
		ids[i] = c.id
	}
	if err = tx.QueryRow(ctx, `SELECT max(xact)::text FROM controller_activity_journal WHERE id=ANY($1)`, ids).Scan(&maxXact); err != nil {
		return 0, after, err
	}
	for start := 0; start < len(events); {
		end, size := start, 0
		for end < len(events) && (end == start || size+len(events[end].Data) <= chunkTargetBytes) {
			size += len(events[end].Data)
			end++
		}
		if err = insertSharedChunk(ctx, tx, events[start:end], viewers, maxXact); err != nil {
			return 0, after, err
		}
		start = end
	}
	removed, err := tx.Exec(ctx, `DELETE FROM controller_activity_journal WHERE id=ANY($1)`, ids)
	if err != nil {
		return 0, after, err
	}
	if removed.RowsAffected() != int64(len(ids)) {
		return 0, after, fmt.Errorf("journal changed during compaction: removed %d of %d rows", removed.RowsAffected(), len(ids))
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, after, err
	}
	return len(ids), ids[len(ids)-1], nil
}

// shareCopies merges the copies one publication wrote for several controllers.
// Rows are copies only when the same transaction wrote the same content for the
// same time, to different controllers: a change repeated for one controller
// stays a separate event.
func shareCopies(copies []journalCopy) ([]sharedEvent, []journalViewer) {
	type key struct {
		xact     string
		at, hash int64
	}
	numbers := map[journalViewer]int{}
	latest := map[key]int{}
	var events []sharedEvent
	var viewers []journalViewer
	for _, c := range copies {
		number, known := numbers[c.viewer]
		if !known {
			number = len(viewers)
			numbers[c.viewer] = number
			viewers = append(viewers, c.viewer)
		}
		k := key{c.xact, c.at, c.hash}
		if i, ok := latest[k]; ok && c.xact != "" && !slices.Contains(events[i].Viewers, number) {
			events[i].Viewers = append(events[i].Viewers, number)
			continue
		}
		latest[k] = len(events)
		events = append(events, sharedEvent{ID: c.id, Time: c.at, Callsign: c.callsign, Snapshot: c.snapshot, Viewers: []int{number}})
	}
	return events, viewers
}

// loadSharedData reads the content of each event once, from its first copy.
func loadSharedData(ctx context.Context, tx pgx.Tx, events []sharedEvent) error {
	ids := make([]int64, len(events))
	for i, e := range events {
		ids[i] = e.ID
	}
	rows, err := tx.Query(ctx, `SELECT id,data FROM controller_activity_journal WHERE id=ANY($1) ORDER BY id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	i := 0
	for ; rows.Next(); i++ {
		var id int64
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		if i >= len(events) || events[i].ID != id {
			return fmt.Errorf("journal changed during compaction: unexpected row %d", id)
		}
		events[i].Data = data
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if i != len(events) {
		return fmt.Errorf("journal changed during compaction: read %d of %d changes", i, len(events))
	}
	return nil
}

func insertSharedChunk(ctx context.Context, tx pgx.Tx, events []sharedEvent, viewers []journalViewer, maxXact *string) error {
	blob, rawBytes, err := encodeSharedEvents(events)
	if err != nil {
		return err
	}
	var id int64
	if err = tx.QueryRow(ctx, `INSERT INTO controller_activity_chunks(max_xact,event_count,raw_bytes,events) VALUES($1::text::xid8,$2,$3,$4) RETURNING id`,
		maxXact, len(events), rawBytes, blob).Scan(&id); err != nil {
		return err
	}
	times := make([][]int64, len(viewers))
	for _, e := range events {
		for _, v := range e.Viewers {
			times[v] = append(times[v], e.Time)
		}
	}
	for number, viewer := range viewers {
		if len(times[number]) == 0 {
			continue
		}
		first, last, offsets := timeOffsets(times[number])
		if _, err = tx.Exec(ctx, `INSERT INTO controller_activity_chunk_viewers(chunk_id,viewer,owner_cid,controller_callsign,first_at,last_at,event_count,offsets)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, number, viewer.owner, viewer.callsign, first, last, len(offsets), offsets); err != nil {
			return err
		}
	}
	return nil
}

func timeOffsets(times []int64) (first, last int64, offsets []int32) {
	first, last = slices.Min(times), slices.Max(times)
	offsets = make([]int32, len(times))
	for i, at := range times {
		offsets[i] = int32(at - first)
	}
	return first, last, offsets
}

// chunkedActivity returns the owner's compacted activity in [from, to], ordered
// by time and journal id. With a limit it may stop once it holds more than
// limit rows and no unread chunk can precede them.
func chunkedActivity(ctx context.Context, tx pgx.Tx, owner, callsign string, from, to int64, limit int) ([]journalRow, error) {
	type part struct {
		chunk, firstAt int64
		viewer         int
	}
	rows, err := tx.Query(ctx, `SELECT chunk_id,first_at,viewer FROM controller_activity_chunk_viewers
        WHERE owner_cid=$1 AND controller_callsign=$2 AND last_at>=$3 AND first_at<=$4 ORDER BY first_at,chunk_id`, owner, callsign, from, to)
	if err != nil {
		return nil, err
	}
	parts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p part, err error) {
		err = row.Scan(&p.chunk, &p.firstAt, &p.viewer)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	var result []journalRow
	for _, p := range parts {
		if limit > 0 && len(result) > limit {
			slices.SortFunc(result, compareJournalRows)
			if result[limit].time < p.firstAt {
				break
			}
		}
		var blob []byte
		if err = tx.QueryRow(ctx, `SELECT events FROM controller_activity_chunks WHERE id=$1`, p.chunk).Scan(&blob); err != nil {
			return nil, err
		}
		events, err := decodeSharedEvents(blob)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			if e.Time >= from && e.Time <= to && slices.Contains(e.Viewers, p.viewer) {
				result = append(result, journalRow{time: e.Time, callsign: e.Callsign, data: e.Data, snapshot: e.Snapshot, id: e.ID})
			}
		}
	}
	slices.SortFunc(result, compareJournalRows)
	return result, nil
}

func compareJournalRows(a, b journalRow) int {
	return cmp.Or(cmp.Compare(a.time, b.time), cmp.Compare(a.id, b.id))
}

// deleteChunkedActivity takes the owner out of compacted activity in
// [started, end] that no other remaining recording of the callsign covers.
// Events nobody may replay any more are dropped from the chunk.
func deleteChunkedActivity(ctx context.Context, tx pgx.Tx, owner, callsign, recordingID string, started, end int64) error {
	type interval struct{ from, to int64 }
	rows, err := tx.Query(ctx, `SELECT started_at,COALESCE(ended_at,captured_through) FROM controller_recordings
        WHERE id<>$1 AND owner_cid=$2 AND controller_callsign=$3 AND source='plugin'
          AND started_at<=$5 AND COALESCE(ended_at,captured_through)>=$4`, recordingID, owner, callsign, started, end)
	if err != nil {
		return err
	}
	kept, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i interval, err error) {
		err = row.Scan(&i.from, &i.to)
		return i, err
	})
	if err != nil {
		return err
	}
	remove := func(at int64) bool {
		return at >= started && at <= end && !slices.ContainsFunc(kept, func(i interval) bool { return at >= i.from && at <= i.to })
	}
	type part struct {
		chunk  int64
		viewer int
	}
	rows, err = tx.Query(ctx, `SELECT chunk_id,viewer FROM controller_activity_chunk_viewers
        WHERE owner_cid=$1 AND controller_callsign=$2 AND last_at>=$3 AND first_at<=$4 ORDER BY chunk_id`, owner, callsign, started, end)
	if err != nil {
		return err
	}
	parts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p part, err error) {
		err = row.Scan(&p.chunk, &p.viewer)
		return p, err
	})
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err = removeChunkViewer(ctx, tx, p.chunk, p.viewer, remove); err != nil {
			return err
		}
	}
	return nil
}

func removeChunkViewer(ctx context.Context, tx pgx.Tx, chunk int64, viewer int, remove func(int64) bool) error {
	var blob []byte
	if err := tx.QueryRow(ctx, `SELECT events FROM controller_activity_chunks WHERE id=$1`, chunk).Scan(&blob); err != nil {
		return err
	}
	events, err := decodeSharedEvents(blob)
	if err != nil {
		return err
	}
	var times []int64
	changed := false
	remaining := events[:0]
	for _, e := range events {
		if i := slices.Index(e.Viewers, viewer); i >= 0 {
			if remove(e.Time) {
				changed = true
				e.Viewers = slices.Delete(e.Viewers, i, i+1)
			} else {
				times = append(times, e.Time)
			}
		}
		if len(e.Viewers) > 0 {
			remaining = append(remaining, e)
		}
	}
	if !changed {
		return nil
	}
	if len(remaining) == 0 {
		_, err = tx.Exec(ctx, `DELETE FROM controller_activity_chunks WHERE id=$1`, chunk)
		return err
	}
	blob, rawBytes, err := encodeSharedEvents(remaining)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE controller_activity_chunks SET event_count=$2,raw_bytes=$3,events=$4 WHERE id=$1`, chunk, len(remaining), rawBytes, blob); err != nil {
		return err
	}
	if len(times) == 0 {
		_, err = tx.Exec(ctx, `DELETE FROM controller_activity_chunk_viewers WHERE chunk_id=$1 AND viewer=$2`, chunk, viewer)
		return err
	}
	first, last, offsets := timeOffsets(times)
	_, err = tx.Exec(ctx, `UPDATE controller_activity_chunk_viewers SET first_at=$3,last_at=$4,event_count=$5,offsets=$6 WHERE chunk_id=$1 AND viewer=$2`,
		chunk, viewer, first, last, len(offsets), offsets)
	return err
}
