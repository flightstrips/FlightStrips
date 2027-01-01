package recordings

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool             *pgxpool.Pool
	snapshotProvider SnapshotProvider
	sessionLocks     sync.Map
	// maintenance is held for each compaction, scrub, expiry or packing transaction, so the
	// workers never use more than one pool connection between them. The pool
	// keeps only two back from position updates, and recording writes give up
	// after a few seconds without one.
	maintenance sync.Mutex
	// packOldRecordings turns on packing (see pack.go).
	packOldRecordings bool
	// archiveBacklog reports the acceptance time of the oldest activity this
	// process has accepted but not yet written. Nil without an archiver.
	archiveBacklog func() (int64, bool)
	// now is the server clock; nil means time.Now.
	now func() time.Time
	// audioBytes and ownerAudioBytes limit the radio audio of one recording and
	// of one controller. They are only changed in tests.
	audioBytes, ownerAudioBytes int64
	// afterLiveSnapshot runs in tests right after a live read takes its
	// snapshot, to force a write between the snapshot and the rest of the read.
	afterLiveSnapshot func()
}

func (s *Store) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// SetArchiveBacklog is called once at assembly, before the API starts. Live
// reads report activity still queued in this process as pending. Another
// replica's queue is not visible here.
func (s *Store) SetArchiveBacklog(oldest func() (int64, bool)) { s.archiveBacklog = oldest }

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, audioBytes: maxAudioBytes, ownerAudioBytes: maxOwnerAudioBytes}
}

func (s *Store) Append(ctx context.Context, owner, id string, sequence int64, b Batch) error {
	// Build using the ordinary repositories before acquiring recording locks or
	// holding a connection: SnapshotBuilder itself performs database reads.
	var snapshots []Event
	if sequence == 0 && b.EndedAt == nil {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recordings WHERE id=$1) OR EXISTS(SELECT 1 FROM controller_recording_tombstones WHERE id=$1)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			var err error
			snapshots, err = s.captureBoards(ctx, owner, b.ControllerCallsign, 0)
			if err != nil {
				return err
			}
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockSetting(ctx, tx, owner, false); err != nil {
		return err
	}
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return err
	}
	// A deleted recording accepts and discards the plugin's remaining batches,
	// so a session still recording or recovered later neither retries forever
	// nor recreates it.
	if deleted, err := tombstoned(ctx, tx, owner, id); err != nil || deleted {
		return err
	}
	// The same goes for a session the controller does not want recorded: older
	// plugins upload it regardless.
	if refused, err := refuseUpload(ctx, tx, owner, id, b.StartedAt); err != nil {
		return err
	} else if refused {
		return tx.Commit(ctx)
	}
	if sequence == 0 {
		_, err = tx.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through)
            VALUES($1,$2,$3,$4,$5,$5) ON CONFLICT DO NOTHING`, id, owner, fmt.Sprintf("%s %s", b.ControllerCallsign, time.UnixMilli(b.StartedAt).UTC().Format("2006-01-02 15:04 UTC")), b.ControllerCallsign, b.StartedAt)
		if err != nil {
			return err
		}
		// From here the recording keeps the session's activity.
		if _, err = tx.Exec(ctx, `WITH saved AS (DELETE FROM controller_unsaved_sessions WHERE id=$1 AND owner_cid=$2 RETURNING COALESCE(ended_at,captured_through) AS through)
            UPDATE controller_recordings SET registered_through=saved.through FROM saved WHERE id=$1`, id, owner); err != nil {
			return err
		}
	}
	var started, last, storedCheckpoint int64
	var callsign, source string
	var ended *int64
	err = tx.QueryRow(ctx, `SELECT started_at,controller_callsign,ended_at,last_sequence,source,captured_through FROM controller_recordings WHERE id=$1 AND owner_cid=$2 FOR UPDATE`, id, owner).Scan(&started, &callsign, &ended, &last, &source, &storedCheckpoint)
	if errors.Is(err, pgx.ErrNoRows) && sequence > 0 {
		// Batch 0 never arrived. Another owner's id stays indistinguishable
		// from an unknown one.
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recordings WHERE id=$1)`, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return pgx.ErrNoRows
		}
		return &GapError{Expected: 0}
	}
	if err != nil {
		return err
	}
	if source != "plugin" {
		return ErrConflict
	}
	raw, _ := json.Marshal(b)
	digest := sha256.Sum256(raw)
	if sequence <= last {
		var existing []byte
		if err = tx.QueryRow(ctx, `SELECT digest FROM controller_recording_batches WHERE recording_id=$1 AND sequence=$2`, id, sequence).Scan(&existing); err != nil {
			return err
		}
		if !bytes.Equal(existing, digest[:]) {
			return ErrConflict
		}
		return tx.Commit(ctx)
	}
	if ended != nil {
		return ErrConflict
	}
	// A batch that can never belong to this recording is a conflict even when
	// it also arrives early, so the plugin never fills a gap with it.
	if started != b.StartedAt || callsign != b.ControllerCallsign {
		return ErrConflict
	}
	if sequence > last+1 {
		return &GapError{Expected: last + 1}
	}
	if b.EndedAt != nil {
		// Only client capture checkpoints can extend a recovery terminal batch.
		// A snapshot taken during a later login cannot lengthen this session.
		if storedCheckpoint > *b.EndedAt {
			value := storedCheckpoint
			b.EndedAt = &value
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO controller_recording_batches VALUES($1,$2,$3)`, id, sequence, digest[:])
	if err != nil {
		return err
	}
	rows := make([][]any, 0, len(b.Events))
	for _, event := range b.Events {
		rows = append(rows, []any{id, event.Time, event.Type, event.Callsign, event.Data})
	}
	if len(rows) > 0 {
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"controller_recording_events"}, []string{"recording_id", "happened_at", "event_type", "callsign", "data"}, pgx.CopyFromRows(rows))
		if err != nil {
			return err
		}
	}
	// An ended recording compacts its whole tail; one in progress only once
	// the tail is large enough to compress well.
	if err = compactTail(ctx, tx, id, b.EndedAt != nil); err != nil {
		return err
	}
	checkpoint := b.CapturedThrough
	if checkpoint == 0 {
		checkpoint = b.StartedAt
		for _, e := range b.Events {
			if e.Time > checkpoint {
				checkpoint = e.Time
			}
		}
		if b.EndedAt != nil {
			checkpoint = *b.EndedAt
		}
	}
	for _, snapshot := range snapshots {
		// Current boards belong to the journal at their actual capture time.
		// Each recording joins them only inside its client-declared interval.
		if _, err = tx.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES($1,$2,$3,$4)`, owner, b.ControllerCallsign, snapshot.Time, snapshot.Data); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE controller_recordings SET last_sequence=$2,ended_at=$3,interrupted=$4,captured_through=greatest(captured_through,$5),updated_at=now() WHERE id=$1`, id, sequence, b.EndedAt, b.Interrupted, checkpoint)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) List(ctx context.Context, owner string) ([]Summary, error) {
	return s.ListPage(ctx, owner, 100, 0)
}

// ListCursor is a list position: the next page holds the rows after this one in
// list order (newest first, then by id).
type ListCursor struct {
	StartedAt int64
	ID        string
}

func (s *Store) ListPage(ctx context.Context, owner string, limit, offset int) ([]Summary, error) {
	return s.listPage(ctx, `SELECT * FROM controller_recordings WHERE owner_cid=$1 ORDER BY started_at DESC,id LIMIT $2 OFFSET $3`, owner, limit, offset)
}

// ListBefore returns the rows listed after the cursor. Unlike an offset, the
// position does not move when rows above it are added or deleted, so paging
// through a list that changes never skips or repeats a row.
func (s *Store) ListBefore(ctx context.Context, owner string, limit int, cursor ListCursor) ([]Summary, error) {
	// started_at<=$3 lets the owner index start at the cursor; the second
	// condition then drops the rows at or above it within that millisecond.
	return s.listPage(ctx, `SELECT * FROM controller_recordings WHERE owner_cid=$1 AND started_at<=$3 AND (started_at<$3 OR id>$4::uuid)
        ORDER BY started_at DESC,id LIMIT $2`, owner, limit, cursor.StartedAt, cursor.ID)
}

func (s *Store) listPage(ctx context.Context, page string, args ...any) ([]Summary, error) {
	// Page the rows first so the per-row counts run only for the rows returned,
	// not for every row the page skips.
	rows, err := s.pool.Query(ctx, `SELECT r.id::text,r.name,r.started_at,r.ended_at,
        CASE WHEN r.interrupted THEN 'interrupted' WHEN r.ended_at IS NOT NULL THEN 'complete' WHEN r.updated_at < now()-interval '2 minutes' THEN 'interrupted' ELSE 'recording' END,
        (SELECT count(DISTINCT callsign) FROM (
            SELECT unnest(k.callsigns) AS callsign FROM controller_recording_chunks k WHERE k.recording_id=r.id
            UNION ALL
            SELECT e.callsign FROM controller_recording_events e WHERE e.recording_id=r.id AND e.event_type='position') aircraft),
        (SELECT COALESCE(sum(k.event_count),0) FROM controller_recording_chunks k WHERE k.recording_id=r.id) +
        (SELECT count(*) FROM controller_recording_events e WHERE e.recording_id=r.id) +
        (SELECT count(*) FROM controller_activity_journal a WHERE a.owner_cid=r.owner_cid AND a.controller_callsign=r.controller_callsign
          AND r.source='plugin' AND a.happened_at BETWEEN r.started_at AND COALESCE(r.ended_at,r.captured_through)) +
        (SELECT COALESCE(sum(CASE WHEN v.first_at>=r.started_at AND v.last_at<=COALESCE(r.ended_at,r.captured_through) THEN v.event_count
            ELSE (SELECT count(*) FROM unnest(v.offsets) o WHERE v.first_at+o BETWEEN r.started_at AND COALESCE(r.ended_at,r.captured_through)) END),0)::bigint
          FROM controller_activity_chunk_viewers v WHERE v.owner_cid=r.owner_cid AND v.controller_callsign=r.controller_callsign
          AND r.source='plugin' AND v.last_at>=r.started_at AND v.first_at<=COALESCE(r.ended_at,r.captured_through)),r.source
        FROM (`+page+`) r
        ORDER BY r.started_at DESC,r.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Summary{}
	for rows.Next() {
		var r Summary
		if err = rows.Scan(&r.ID, &r.Name, &r.StartedAt, &r.EndedAt, &r.Status, &r.AircraftCount, &r.EventCount, &r.Source); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
func (s *Store) Download(ctx context.Context, owner, id string) (Download, error) {
	// Repeatable read keeps metadata and events at one consistent point while a
	// controller is still recording. No recording is loaded before owner checks.
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Download{}, err
	}
	defer tx.Rollback(ctx)
	r := Download{Version: 1, Events: []Event{}}
	var capturedThrough int64
	err = tx.QueryRow(ctx, `SELECT id::text,name,started_at,ended_at,controller_callsign,captured_through,source FROM controller_recordings WHERE owner_cid=$1 AND id=$2`, owner, id).Scan(&r.ID, &r.Name, &r.StartedAt, &r.EndedAt, &r.ControllerCallsign, &capturedThrough, &r.Source)
	if err != nil {
		return r, err
	}
	if r.EndedAt != nil {
		capturedThrough = *r.EndedAt
	}
	// Order by time; at one instant board snapshots precede the changes after
	// them, and recorded events precede journal entries. Within each group the
	// stable sort keeps arrival order: compressed chunks, then the raw tail.
	type ordered struct {
		event          Event
		snapshot, from int
	}
	var merged []ordered
	record := func(e Event) {
		if e.Time >= r.StartedAt && e.Time <= capturedThrough {
			merged = append(merged, ordered{event: e, snapshot: 1})
		}
	}
	var blobs [][]byte
	rows, err := tx.Query(ctx, `SELECT events FROM controller_recording_chunks WHERE recording_id=$1 ORDER BY chunk`, id)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var blob []byte
		if err = rows.Scan(&blob); err != nil {
			rows.Close()
			return r, err
		}
		blobs = append(blobs, blob)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return r, err
	}
	for i, blob := range blobs {
		events, err := decodeChunk(blob)
		if err != nil {
			return r, err
		}
		blobs[i] = nil
		for _, e := range events {
			record(e)
		}
	}
	rows, err = tx.Query(ctx, `SELECT happened_at,event_type,COALESCE(callsign,''),data FROM controller_recording_events WHERE recording_id=$1 ORDER BY id`, id)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var e Event
		if err = rows.Scan(&e.Time, &e.Type, &e.Callsign, &e.Data); err != nil {
			rows.Close()
			return r, err
		}
		record(e)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return r, err
	}
	if r.Source == "plugin" {
		// Settled activity is in shared chunks, recent activity in the journal.
		activity, err := chunkedActivity(ctx, tx, owner, r.ControllerCallsign, r.StartedAt, capturedThrough, 0)
		if err != nil {
			return r, err
		}
		rows, err = tx.Query(ctx, `SELECT happened_at,COALESCE(data->'state'->>'callsign',''),data,COALESCE(data->>'type'='board_snapshot',false),id FROM controller_activity_journal
        WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at BETWEEN $3 AND $4`,
			owner, r.ControllerCallsign, r.StartedAt, capturedThrough)
		if err != nil {
			return r, err
		}
		for rows.Next() {
			var row journalRow
			if err = rows.Scan(&row.time, &row.callsign, &row.data, &row.snapshot, &row.id); err != nil {
				rows.Close()
				return r, err
			}
			activity = append(activity, row)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return r, err
		}
		slices.SortFunc(activity, compareJournalRows)
		for _, row := range activity {
			o := ordered{event: Event{Time: row.time, Type: "activity", Callsign: row.callsign, Data: row.data}, snapshot: 1, from: 1}
			if row.snapshot {
				o.snapshot = 0
			}
			merged = append(merged, o)
		}
	}
	slices.SortStableFunc(merged, func(a, b ordered) int {
		return cmp.Or(cmp.Compare(a.event.Time, b.event.Time), cmp.Compare(a.snapshot, b.snapshot), cmp.Compare(a.from, b.from))
	})
	r.Events = make([]Event, len(merged))
	for i, o := range merged {
		r.Events[i] = o.event
	}
	return r, tx.Commit(ctx)
}
