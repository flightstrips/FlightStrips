package recordings

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// journalSettleTime keeps recent activity in the journal, where live
	// playback follows it row by row.
	journalSettleTime = 6 * time.Hour
	// journalForceTime compacts a batch that never fills on a quiet network.
	journalForceTime = 48 * time.Hour
	// journalCompactRows bounds one batch in rows. With a dozen controllers
	// online it holds a few hundred distinct changes. chunkTargetBytes bounds
	// their content, so a batch of large changes stays small in memory.
	journalCompactRows = 5000
	// journalMaxSkips ends a pass when more rows than this cannot be stored:
	// the fault is then not in single rows.
	journalMaxSkips = 10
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

// RunMaintenance moves settled activity into shared chunks, drops deleted
// activity from them, removes expired recordings, radio audio, unsaved sessions and activity
// no session covers and, if enabled, packs older ones, until ctx ends. They alternate batch by batch: a large backlog must not keep deleted or expired
// activity stored until it is worked through.
func (s *Store) RunMaintenance(ctx context.Context) {
	var workers sync.WaitGroup
	defer workers.Wait()
	workers.Go(func() { s.runExpiry(ctx) })
	workers.Go(func() { s.runAudioExpiry(ctx) })
	workers.Go(func() { s.runUnsavedExpiry(ctx) })
	workers.Go(func() { s.runUncovered(ctx) })
	if s.packOldRecordings {
		workers.Go(func() { s.runPacking(ctx) })
	}
	workers.Go(func() {
		repeat(ctx, journalCompactInterval, func() {
			if err := s.scrubChunks(ctx, journalCompactPause); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "Failed to drop deleted activity from chunks", "error", err)
			}
		})
	})
	repeat(ctx, journalCompactInterval, func() {
		moved, err := s.compactJournal(ctx, journalCompactRows, journalCompactPause)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to compact recorded activity", "moved_rows", moved, "error", err)
		} else if moved > 0 {
			slog.InfoContext(ctx, "Compacted recorded activity", "moved_rows", moved)
		}
	})
}

// repeat runs work now and then at every interval until ctx ends.
func repeat(ctx context.Context, interval time.Duration, work func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		work()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// compactJournal runs batches until no full or overdue batch is left. A failing
// batch is retried with fewer rows, down to the row that causes it, which stays
// in the journal and is passed over: it must not block everything after it.
func (s *Store) compactJournal(ctx context.Context, batchRows int, pause time.Duration) (int, error) {
	total, skipped := 0, 0
	after, limit := int64(0), batchRows
	for {
		moved, last, err := s.compactJournalBatch(ctx, after, limit)
		switch {
		case ctx.Err() != nil:
			return total, ctx.Err()
		case err != nil && limit > 1:
			slog.WarnContext(ctx, "Retrying activity compaction with a smaller batch", "after", after, "rows", limit, "error", err)
			limit = max(1, limit/16)
		case err != nil && last > after && skipped < journalMaxSkips:
			slog.ErrorContext(ctx, "Left an activity row in the journal: it cannot be compacted", "id", last, "error", err)
			skipped++
			// Back to full batches, so the rows behind it still wait for one.
			after, limit = last, batchRows
		case err != nil:
			return total, err
		case moved == 0:
			return total, nil
		default:
			total += moved
			// Continue behind the rows just removed instead of scanning over
			// them. Aim for the rows that fit a chunk: reading many more large
			// rows than one batch can take would be wasted work.
			after = last
			limit = min(batchRows, max(2*moved, 2))
		}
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
	xact     uint64 // 0 when unknown
	hash     int64
	size     int
	callsign string
	snapshot bool
}

// compactJournalBatch moves up to limit settled rows with an id above after
// into one chunk, in one transaction. It returns how many it moved and the last
// id it handled, also on an error once the rows are known.
func (s *Store) compactJournalBatch(ctx context.Context, after int64, limit int) (int, int64, error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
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
	// The inner query picks the rows first: hashing reads each row's whole
	// content, which a plan that sorts would otherwise do for every row.
	rows, err := tx.Query(ctx, `SELECT id,happened_at,owner_cid,controller_callsign,COALESCE(xact::text,'0'),jsonb_hash_extended(data,0),octet_length(data::text),
        COALESCE(data->'state'->>'callsign',''),COALESCE(data->>'type'='board_snapshot',false)
        FROM (SELECT id,happened_at,owner_cid,controller_callsign,xact,data FROM controller_activity_journal
            WHERE id>$1 AND happened_at<$2 AND (xact IS NULL OR xact<pg_snapshot_xmin(pg_current_snapshot()))
            ORDER BY id LIMIT $3) picked
        ORDER BY id`, after, now.Add(-journalSettleTime).UnixMilli(), limit)
	if err != nil {
		return 0, after, err
	}
	copies, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c journalCopy, err error) {
		var xact string
		if err = row.Scan(&c.id, &c.at, &c.viewer.owner, &c.viewer.callsign, &xact, &c.hash, &c.size, &c.callsign, &c.snapshot); err != nil {
			return c, err
		}
		c.xact, err = strconv.ParseUint(xact, 10, 64)
		return c, err
	})
	if err != nil || len(copies) == 0 {
		return 0, after, err
	}
	events, viewers, taken := shareCopies(copies)
	full := taken == limit || taken < len(copies)
	copies = copies[:taken]
	last := copies[taken-1].id
	oldest := copies[0].at
	var maxXact uint64
	ids := make([]int64, len(copies))
	for i, c := range copies {
		ids[i] = c.id
		oldest = min(oldest, c.at)
		maxXact = max(maxXact, c.xact)
	}
	if !full && oldest > now.Add(-journalForceTime).UnixMilli() {
		// Wait for more: a small chunk compresses poorly.
		return 0, after, nil
	}
	if err = loadSharedData(ctx, tx, events); err != nil {
		return 0, last, err
	}
	// Compress before the first write: from then on this transaction holds
	// back journal rows from live reads until it commits.
	blob, rawBytes, err := encodeSharedEvents(events)
	if err != nil {
		return 0, last, err
	}
	if err = insertSharedChunk(ctx, tx, events, viewers, maxXact, blob, rawBytes); err != nil {
		return 0, last, err
	}
	removed, err := tx.Exec(ctx, `DELETE FROM controller_activity_journal WHERE id=ANY($1)`, ids)
	if err != nil {
		return 0, last, err
	}
	if removed.RowsAffected() != int64(len(ids)) {
		return 0, last, fmt.Errorf("journal changed during compaction: removed %d of %d rows", removed.RowsAffected(), len(ids))
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, last, err
	}
	return len(ids), last, nil
}

// shareCopies merges the copies one publication wrote for several controllers
// and returns how many leading rows fit one chunk. Rows are copies only when
// the same transaction wrote the same content for the same time, to different
// controllers: a change repeated for one controller stays a separate event.
// Rows without a known transaction must also follow each other directly.
func shareCopies(copies []journalCopy) (events []sharedEvent, viewers []journalViewer, taken int) {
	type key struct {
		xact     uint64
		at, hash int64
		size     int
	}
	type position struct {
		event  int
		lastID int64
	}
	numbers := map[journalViewer]int{}
	latest := map[key]position{}
	first, last, bytes := copies[0].at, copies[0].at, 0
	for i, c := range copies {
		low, high := min(first, c.at), max(last, c.at)
		if high-low > journalChunkSpan.Milliseconds() {
			return events, viewers, i
		}
		number, known := numbers[c.viewer]
		if !known {
			number = len(viewers)
		}
		k := key{c.xact, c.at, c.hash, c.size}
		p, found := latest[k]
		shared := found && (c.xact != 0 || p.lastID == c.id-1) && !slices.Contains(events[p.event].Viewers, number)
		if !shared && i > 0 && bytes+c.size > chunkTargetBytes {
			return events, viewers, i
		}
		first, last = low, high
		if !known {
			numbers[c.viewer] = number
			viewers = append(viewers, c.viewer)
		}
		if shared {
			events[p.event].Viewers = append(events[p.event].Viewers, number)
			latest[k] = position{p.event, c.id}
			continue
		}
		bytes += c.size
		latest[k] = position{len(events), c.id}
		events = append(events, sharedEvent{ID: c.id, Time: c.at, Callsign: c.callsign, Snapshot: c.snapshot, Viewers: []int{number}})
	}
	return events, viewers, len(copies)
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

func insertSharedChunk(ctx context.Context, tx pgx.Tx, events []sharedEvent, viewers []journalViewer, maxXact uint64, blob []byte, rawBytes int) error {
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO controller_activity_chunks(max_xact,event_count,raw_bytes,events) VALUES(NULLIF($1,'0')::xid8,$2,$3,$4) RETURNING id`,
		strconv.FormatUint(maxXact, 10), len(events), rawBytes, blob).Scan(&id); err != nil {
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
		if _, err := tx.Exec(ctx, `INSERT INTO controller_activity_chunk_viewers(chunk_id,viewer,owner_cid,controller_callsign,first_at,last_at,event_count,offsets)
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
		offsets        []int32
	}
	rows, err := tx.Query(ctx, `SELECT chunk_id,first_at,viewer,offsets FROM controller_activity_chunk_viewers
        WHERE owner_cid=$1 AND controller_callsign=$2 AND last_at>=$3 AND first_at<=$4 ORDER BY first_at,chunk_id`, owner, callsign, from, to)
	if err != nil {
		return nil, err
	}
	parts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p part, err error) {
		err = row.Scan(&p.chunk, &p.firstAt, &p.viewer, &p.offsets)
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
		// The viewer's stored times decide what is still visible: a deletion
		// takes effect there before the chunk itself is rewritten.
		visible := visibleTimes(p.firstAt, p.offsets)
		for _, e := range events {
			if e.Time >= from && e.Time <= to && visible[e.Time] && slices.Contains(e.Viewers, p.viewer) {
				result = append(result, journalRow{time: e.Time, callsign: e.Callsign, data: e.Data, snapshot: e.Snapshot, id: e.ID})
			}
		}
	}
	slices.SortFunc(result, compareJournalRows)
	return result, nil
}

func visibleTimes(firstAt int64, offsets []int32) map[int64]bool {
	visible := make(map[int64]bool, len(offsets))
	for _, offset := range offsets {
		visible[firstAt+int64(offset)] = true
	}
	return visible
}

func compareJournalRows(a, b journalRow) int {
	return cmp.Or(cmp.Compare(a.time, b.time), cmp.Compare(a.id, b.id))
}

// deleteChunkedActivity takes the owner out of compacted activity in
// [started, end] that no other remaining session of the callsign needs.
// It takes effect at once, but leaves the chunks as they are: rewriting all of
// a long session would outlast the request. scrubChunks does that afterwards.
func deleteChunkedActivity(ctx context.Context, tx pgx.Tx, owner, callsign, id string, started, end int64) error {
	type interval struct{ from, to int64 }
	rows, err := tx.Query(ctx, `SELECT r.started_at,`+neededUntil("$5")+` FROM `+coveringSessions+`
        WHERE r.id<>$2 AND r.owner_cid=$3 AND r.controller_callsign=$4 AND r.started_at<=$6 AND `+neededUntil("$5")+`>=$5`,
		maxRecordingSpan.Milliseconds(), id, owner, callsign, started, end)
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
	rows, err = tx.Query(ctx, `SELECT chunk_id,first_at,viewer,offsets FROM controller_activity_chunk_viewers
        WHERE owner_cid=$1 AND controller_callsign=$2 AND last_at>=$3 AND first_at<=$4 ORDER BY chunk_id`, owner, callsign, started, end)
	if err != nil {
		return err
	}
	parts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p viewerPart, err error) {
		err = row.Scan(&p.chunk, &p.firstAt, &p.viewer, &p.offsets)
		return p, err
	})
	if err != nil {
		return err
	}
	_, err = trimViewers(ctx, tx, parts, func(_ viewerPart, at int64) bool { return remove(at) })
	return err
}

// viewerPart is what one controller may replay of one chunk.
type viewerPart struct {
	chunk, firstAt int64
	viewer         int
	offsets        []int32
	owner          journalViewer
}

// trimViewers takes the times remove selects away from each viewer and marks
// the chunks for scrubbing. A chunk left without viewers goes at once. It
// returns how many events were taken away, counted once per viewer.
func trimViewers(ctx context.Context, tx pgx.Tx, parts []viewerPart, remove func(viewerPart, int64) bool) (int, error) {
	var touched []int64
	trimmed := 0
	batch := &pgx.Batch{}
	for _, p := range parts {
		var times []int64
		for _, offset := range p.offsets {
			if at := p.firstAt + int64(offset); !remove(p, at) {
				times = append(times, at)
			}
		}
		if len(times) == len(p.offsets) {
			continue
		}
		trimmed += len(p.offsets) - len(times)
		touched = append(touched, p.chunk)
		if len(times) == 0 {
			batch.Queue(`DELETE FROM controller_activity_chunk_viewers WHERE chunk_id=$1 AND viewer=$2`, p.chunk, p.viewer)
			continue
		}
		first, last, offsets := timeOffsets(times)
		batch.Queue(`UPDATE controller_activity_chunk_viewers SET first_at=$3,last_at=$4,event_count=$5,offsets=$6 WHERE chunk_id=$1 AND viewer=$2`,
			p.chunk, p.viewer, first, last, len(offsets), offsets)
	}
	if len(touched) == 0 {
		return 0, nil
	}
	batch.Queue(`DELETE FROM controller_activity_chunks k WHERE id=ANY($1) AND NOT EXISTS(SELECT 1 FROM controller_activity_chunk_viewers v WHERE v.chunk_id=k.id)`, touched)
	batch.Queue(`UPDATE controller_activity_chunks SET needs_scrub=true WHERE id=ANY($1)`, touched)
	return trimmed, tx.SendBatch(ctx, batch).Close()
}

// scrubChunks rewrites chunks after deletions, one transaction each, so that
// changes no controller may replay any more leave the database. A chunk that
// fails is passed over until the next pass.
func (s *Store) scrubChunks(ctx context.Context, pause time.Duration) error {
	var failures []error
	for after := int64(0); ; {
		id, err := s.scrubNextChunk(ctx, after)
		if err != nil {
			failures = append(failures, err)
		}
		if id <= after || len(failures) > journalMaxSkips {
			return errors.Join(failures...)
		}
		after = id
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}

// scrubNextChunk rewrites the first marked chunk with an id above after, and
// returns its id, or after when none is left.
func (s *Store) scrubNextChunk(ctx context.Context, after int64) (int64, error) {
	// Wait before the timeout starts: a running batch may take longer.
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return after, err
	}
	defer tx.Rollback(ctx)
	if err = lockJournalChunks(ctx, tx); err != nil {
		return after, err
	}
	var id int64
	var blob []byte
	err = tx.QueryRow(ctx, `SELECT id,events FROM controller_activity_chunks WHERE needs_scrub AND id>$1 ORDER BY id LIMIT 1`, after).Scan(&id, &blob)
	if errors.Is(err, pgx.ErrNoRows) {
		return after, nil
	}
	if err != nil {
		return after, err
	}
	fail := func(err error) (int64, error) { return id, fmt.Errorf("activity chunk %d: %w", id, err) }
	rows, err := tx.Query(ctx, `SELECT viewer,first_at,offsets FROM controller_activity_chunk_viewers WHERE chunk_id=$1`, id)
	if err != nil {
		return fail(err)
	}
	visible := map[int]map[int64]bool{}
	for rows.Next() {
		var viewer int
		var firstAt int64
		var offsets []int32
		if err = rows.Scan(&viewer, &firstAt, &offsets); err != nil {
			rows.Close()
			return fail(err)
		}
		visible[viewer] = visibleTimes(firstAt, offsets)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return fail(err)
	}
	events, err := decodeSharedEvents(blob)
	if err != nil {
		return fail(err)
	}
	remaining := events[:0]
	for _, e := range events {
		e.Viewers = slices.DeleteFunc(e.Viewers, func(viewer int) bool { return !visible[viewer][e.Time] })
		if len(e.Viewers) > 0 {
			remaining = append(remaining, e)
		}
	}
	blob, rawBytes, err := encodeSharedEvents(remaining)
	if err != nil {
		return fail(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE controller_activity_chunks SET event_count=$2,raw_bytes=$3,events=$4,needs_scrub=false WHERE id=$1`, id, len(remaining), rawBytes, blob); err != nil {
		return fail(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fail(err)
	}
	return id, nil
}
