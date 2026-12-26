package recordings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	// LiveRadarPageEvents bounds the radar reports in one live read. Opening a
	// long recording still in progress takes several pages.
	LiveRadarPageEvents = 20000
	// LiveJournalPageEvents bounds the FlightStrips activity rows in one live
	// read. Board snapshots are large, so this limit is much lower.
	LiveJournalPageEvents = 2000
)

// ErrStaleCursor reports a live cursor that no longer describes this
// recording, for example one from before a restore or a cursor the client
// made up. The client reopens the recording from the start.
var ErrStaleCursor = fmt.Errorf("%w: live cursor no longer matches this recording", ErrConflict)

// LivePage is one incremental read of a recording, normally one still being
// written. Events holds only what earlier pages did not return; Cursor asks
// for the next part. More means the page was cut short and the next page is
// already available. Pending means activity inside the returned window is
// already stored but held back until older transactions finish: a client
// that has seen the recording end keeps reading while Pending is set.
type LivePage struct {
	Version            int     `json:"version"`
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	StartedAt          int64   `json:"startedAt"`
	EndedAt            *int64  `json:"endedAt"`
	ControllerCallsign string  `json:"controllerCallsign,omitempty"`
	Source             string  `json:"source"`
	Status             string  `json:"status"`
	CapturedThrough    int64   `json:"capturedThrough"`
	Events             []Event `json:"events"`
	Cursor             string  `json:"cursor"`
	More               bool    `json:"more"`
	Pending            bool    `json:"pending"`
	// ServerTime is the server's clock (Unix ms) when the page was read, so
	// clients judge how long ago a recording ended or stalled by server time.
	ServerTime int64 `json:"serverTime"`
}

// liveCursor records what a client already holds.
//
// Radar reports are counted in storage order: compressed chunks by number,
// then the raw tail by id. Appends to one recording are serialised and
// compaction moves the whole tail, in id order, into the next chunk, so the
// first n stored reports never change and n survives compaction.
//
// Journal rows are neither written in timestamp nor in id order. The client
// holds every row with happened_at in [startedAt, journal] whose writing
// transaction is older than xmin. Every such transaction had finished when the
// earlier read took its snapshot, so none of these rows can appear later.
//
// When the rows that became visible inside the old window do not fit one page,
// the cursor keeps xmin and journal and adds the last delivered (xact, id).
// Those rows are delivered in (xact, id) order. Every row up to that key was
// visible to the read that delivered it, because its transaction was older
// than that read's xmin, so no row can later appear before the key.
type liveCursor struct {
	// generation identifies the stored recording the cursor belongs to. It
	// stays the same through appends and compaction, and changes when a
	// deleted recording is uploaded again under the same id.
	generation string
	radar      int64
	journal    int64
	xmin       uint64
	// late is set while catching up on rows inside [startedAt, journal].
	late     bool
	lateXact uint64
	lateID   int64
}

func (c liveCursor) String() string {
	if c.late {
		return fmt.Sprintf("2.%s.%d.%d.%d.%d.%d", c.generation, c.radar, c.journal, c.xmin, c.lateXact, c.lateID)
	}
	return fmt.Sprintf("2.%s.%d.%d.%d", c.generation, c.radar, c.journal, c.xmin)
}

// validGeneration accepts what recordingGeneration produces.
func validGeneration(value string) bool {
	if value == "" || len(value) > 16 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && r != 'p' {
			return false
		}
	}
	return true
}

func parseLiveCursor(value string, startedAt int64) (liveCursor, error) {
	if value == "" {
		return liveCursor{journal: startedAt - 1}, nil
	}
	invalid := fmt.Errorf("%w: invalid live cursor", ErrInvalid)
	parts := strings.Split(value, ".")
	if (len(parts) != 5 && len(parts) != 7) || parts[0] != "2" || !validGeneration(parts[1]) {
		return liveCursor{}, invalid
	}
	radar, err1 := strconv.ParseInt(parts[2], 10, 64)
	journal, err2 := strconv.ParseInt(parts[3], 10, 64)
	xmin, err3 := strconv.ParseUint(parts[4], 10, 64)
	if err := errors.Join(err1, err2, err3); err != nil || radar < 0 || journal < startedAt-1 {
		return liveCursor{}, invalid
	}
	c := liveCursor{generation: parts[1], radar: radar, journal: journal, xmin: xmin}
	if len(parts) == 7 {
		lateXact, err4 := strconv.ParseUint(parts[5], 10, 64)
		lateID, err5 := strconv.ParseInt(parts[6], 10, 64)
		if err := errors.Join(err4, err5); err != nil || lateXact < xmin || lateID < 0 {
			return liveCursor{}, invalid
		}
		c.late, c.lateXact, c.lateID = true, lateXact, lateID
	}
	return c, nil
}

// Live returns the part of a recording that the cursor does not yet cover.
// Owner checks match Download: another owner's recording is not found.
func (s *Store) Live(ctx context.Context, owner, id, cursor string) (LivePage, error) {
	return s.live(ctx, owner, id, cursor, LiveRadarPageEvents, LiveJournalPageEvents)
}

func (s *Store) live(ctx context.Context, owner, id, cursorText string, radarLimit, journalLimit int) (LivePage, error) {
	// Look at this process's archive queue before the snapshot exists. A job
	// still queued now is reported as pending below. A job that leaves the
	// queue before this check has committed, so the snapshot taken after it
	// sees the row (or holds it back, which the xact rule reports). Checked
	// after the snapshot instead, a job committing in between would be in
	// neither.
	//
	// The clock is read before the queue: the archiver stamps a job under the
	// queue's lock, so a job enqueued after this look is stamped at or after
	// checkedAt.
	checkedAt := s.clock().UnixMilli()
	var backlogOldest int64
	backlogQueued := false
	if s.archiveBacklog != nil {
		backlogOldest, backlogQueued = s.archiveBacklog()
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return LivePage{}, err
	}
	defer tx.Rollback(ctx)
	p := LivePage{Version: 1, Events: []Event{}}
	var snapshotXmin, planMode, generation string
	// The first statement takes the transaction's snapshot, so its xmin
	// describes exactly the rows every later statement can see.
	//
	// pgx reuses named prepared statements, and after five runs Postgres may
	// switch them to a generic plan that cannot use the xact index for the
	// bound transaction ids. set_config(..., true) plans every later statement
	// in this transaction with its real values, without another round trip.
	err = tx.QueryRow(ctx, `SELECT id::text,name,started_at,ended_at,controller_callsign,captured_through,source,
        CASE WHEN interrupted THEN 'interrupted' WHEN ended_at IS NOT NULL THEN 'complete' WHEN updated_at < now()-interval '2 minutes' THEN 'interrupted' ELSE 'recording' END,
        pg_snapshot_xmin(pg_current_snapshot())::text,
        COALESCE(encode(substring(import_digest from 1 for 6),'hex'),'p'),
        set_config('plan_cache_mode','force_custom_plan',true)
        FROM controller_recordings WHERE owner_cid=$1 AND id=$2`, owner, id).
		Scan(&p.ID, &p.Name, &p.StartedAt, &p.EndedAt, &p.ControllerCallsign, &p.CapturedThrough, &p.Source, &p.Status, &snapshotXmin, &generation, &planMode)
	if err != nil {
		return p, err
	}
	// Read after the pool and the first statement, so waiting for a connection
	// does not make the server's clock look behind.
	p.ServerTime = s.clock().UnixMilli()
	if s.afterLiveSnapshot != nil {
		s.afterLiveSnapshot()
	}
	if p.EndedAt != nil {
		p.CapturedThrough = *p.EndedAt
	}
	cursor, err := parseLiveCursor(cursorText, p.StartedAt)
	if err != nil {
		return p, err
	}
	if cursorText != "" && cursor.generation != generation {
		// The recording was deleted and uploaded again under the same id: the
		// cursor counts reports of the old data.
		return p, ErrStaleCursor
	}
	xmin, err := strconv.ParseUint(snapshotXmin, 10, 64)
	if err != nil {
		return p, err
	}
	if cursor.xmin > xmin || (cursor.late && cursor.lateXact >= xmin) {
		// A snapshot's xmin never moves backwards on one cluster, so this
		// cursor came from another database, for example before a restore.
		// Rows committed here with smaller transaction ids would be skipped.
		return p, ErrStaleCursor
	}
	if cursor.journal > p.CapturedThrough {
		// A real cursor never passes the recording's checkpoint, which only
		// grows. A larger one would widen the journal read past this session.
		return p, ErrStaleCursor
	}
	type ordered struct {
		event          Event
		snapshot, from int
		// id breaks ties between journal rows, as in Download (by id).
		id int64
	}
	var merged []ordered
	radar, radarMore, err := liveRadar(ctx, tx, id, cursor.radar, radarLimit)
	if err != nil {
		return p, err
	}
	for _, e := range radar {
		if e.Time >= p.StartedAt && e.Time <= p.CapturedThrough {
			merged = append(merged, ordered{event: e, snapshot: 1})
		}
	}
	next := liveCursor{generation: generation, radar: cursor.radar + int64(len(radar)), journal: cursor.journal, xmin: xmin}
	journalMore := false
	if p.Source == "plugin" {
		var rows []journalRow
		var window liveCursor
		rows, window, journalMore, err = liveJournal(ctx, tx, owner, p.ControllerCallsign, p.StartedAt, p.CapturedThrough, cursor, xmin, journalLimit)
		if err != nil {
			return p, err
		}
		next.journal, next.xmin, next.late, next.lateXact, next.lateID = window.journal, window.xmin, window.late, window.lateXact, window.lateID
		// Rows inside the window that this snapshot sees but holds back.
		// Rows from transactions still running are invisible here; they are
		// covered by the client's read after the end (see live.ts). While a
		// catch-up page is cut, More already makes the client read on.
		if !next.late {
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_activity_journal
            WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at BETWEEN $3 AND $4 AND xact >= $5::text::xid8)`,
				owner, p.ControllerCallsign, p.StartedAt, next.journal, strconv.FormatUint(next.xmin, 10)).Scan(&p.Pending); err != nil {
				return p, err
			}
		}
		for _, row := range rows {
			o := ordered{event: Event{Time: row.time, Type: "activity", Callsign: row.callsign, Data: row.data}, snapshot: 1, from: 1, id: row.id}
			if row.snapshot {
				o.snapshot = 0
			}
			merged = append(merged, o)
		}
	}
	// Same order as Download within the page.
	slices.SortStableFunc(merged, func(a, b ordered) int {
		// Late rows arrive in (xact, id) order; radar keeps its stored order.
		return cmp.Or(cmp.Compare(a.event.Time, b.event.Time), cmp.Compare(a.snapshot, b.snapshot), cmp.Compare(a.from, b.from), cmp.Compare(a.id, b.id))
	})
	p.Events = make([]Event, len(merged))
	for i, o := range merged {
		p.Events[i] = o.event
	}
	// Activity the hub accepted inside the window but the archiver has not
	// written yet is not in the journal at all. Report it as pending so a
	// client that has seen the end keeps reading until it is stored. Activity
	// accepted after the check is stamped at or after checkedAt, so it can
	// still fall inside the window only while checkedAt has not passed the
	// window's end (a plugin clock slightly ahead of the server's).
	if p.Source == "plugin" && !p.Pending && s.archiveBacklog != nil {
		if (backlogQueued && backlogOldest <= p.CapturedThrough) || checkedAt <= p.CapturedThrough {
			p.Pending = true
		}
	}
	p.Cursor = next.String()
	p.More = radarMore || journalMore
	return p, tx.Commit(ctx)
}

// liveRadar returns up to limit stored radar events from ordinal skip on.
func liveRadar(ctx context.Context, tx pgx.Tx, id string, skip int64, limit int) ([]Event, bool, error) {
	type meta struct {
		chunk int
		count int64
	}
	var chunks []meta
	var chunked int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(event_count),0) FROM controller_recording_chunks WHERE recording_id=$1`, id).Scan(&chunked); err != nil {
		return nil, false, err
	}
	var rows pgx.Rows
	var err error
	if skip >= chunked {
		// A client past the compressed part skips it as a whole.
		chunks = []meta{{chunk: -1, count: chunked}}
	} else {
		rows, err = tx.Query(ctx, `SELECT chunk,event_count FROM controller_recording_chunks WHERE recording_id=$1 ORDER BY chunk`, id)
		if err != nil {
			return nil, false, err
		}
		for rows.Next() {
			var m meta
			if err = rows.Scan(&m.chunk, &m.count); err != nil {
				rows.Close()
				return nil, false, err
			}
			chunks = append(chunks, m)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, false, err
		}
	}
	events := []Event{}
	var position int64
	for _, m := range chunks {
		if position+m.count <= skip {
			position += m.count
			continue
		}
		if len(events) >= limit {
			return events, true, nil
		}
		var blob []byte
		if err = tx.QueryRow(ctx, `SELECT events FROM controller_recording_chunks WHERE recording_id=$1 AND chunk=$2`, id, m.chunk).Scan(&blob); err != nil {
			return nil, false, err
		}
		decoded, err := decodeChunk(blob)
		if err != nil {
			return nil, false, err
		}
		if int64(len(decoded)) != m.count {
			return nil, false, fmt.Errorf("recording chunk %d holds %d events, expected %d", m.chunk, len(decoded), m.count)
		}
		from := max(0, skip-position)
		take := decoded[from:]
		if room := limit - len(events); len(take) > room {
			return append(events, take[:room]...), true, nil
		}
		events = append(events, take...)
		position += m.count
	}
	room := limit - len(events)
	if room <= 0 {
		var more bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_events WHERE recording_id=$1 OFFSET $2)`, id, max(0, skip-position)).Scan(&more)
		return events, more, err
	}
	offset := skip - position
	if offset < 0 {
		offset = 0
	}
	// With a cursor inside the tail, also read the last report the client
	// already holds. If it is missing, the cursor is ahead of the stored
	// reports and belongs to other data, for example a recording deleted and
	// uploaded again under the same id. This avoids a second query on every
	// caught-up read.
	anchor := int64(0)
	if offset > 0 {
		anchor = 1
	}
	rows, err = tx.Query(ctx, `SELECT happened_at,event_type,COALESCE(callsign,''),data FROM controller_recording_events
        WHERE recording_id=$1 ORDER BY id OFFSET $2 LIMIT $3`, id, offset-anchor, int64(room)+1+anchor)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	tail := 0
	more := false
	reached := anchor == 0
	for rows.Next() {
		if !reached {
			reached = true
			continue
		}
		if tail == room {
			more = true
			break
		}
		var e Event
		if err = rows.Scan(&e.Time, &e.Type, &e.Callsign, &e.Data); err != nil {
			return nil, false, err
		}
		events = append(events, e)
		tail++
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	if !reached {
		return nil, false, fmt.Errorf("%w: radar is behind the cursor", ErrStaleCursor)
	}
	return events, more, nil
}

type journalRow struct {
	time     int64
	callsign string
	data     []byte
	snapshot bool
	xact     string
	id       int64
}

// liveJournal returns the journal rows the cursor does not cover, up to
// windowEnd, and the cursor's new journal fields. The client then holds every
// row in [startedAt, journal] whose transaction is older than xmin:
//   - rows inside the old window whose transaction was not yet older than
//     the old xmin but now is ("late" rows), in (xact, id) order;
//   - rows after the old window end, from transactions older than xmin.
//
// Late rows come first. If they do not fit the page, the page holds only late
// rows and the cursor keeps the old window and xmin plus the last delivered
// (xact, id), so the next read continues the catch-up.
func liveJournal(ctx context.Context, tx pgx.Tx, owner, callsign string, startedAt, windowEnd int64, cursor liveCursor, xmin uint64, limit int) ([]journalRow, liveCursor, bool, error) {
	next := liveCursor{journal: cursor.journal, xmin: xmin}
	scan := func(query string, args ...any) ([]journalRow, error) {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []journalRow
		for rows.Next() {
			var r journalRow
			if err = rows.Scan(&r.time, &r.callsign, &r.data, &r.snapshot, &r.xact, &r.id); err != nil {
				return nil, err
			}
			result = append(result, r)
		}
		return result, rows.Err()
	}
	const columns = `SELECT happened_at,COALESCE(data->'state'->>'callsign',''),data,COALESCE(data->>'type'='board_snapshot',false),COALESCE(xact::text,''),id FROM controller_activity_journal`
	xminText := strconv.FormatUint(xmin, 10)
	var late []journalRow
	if cursor.xmin < xmin && cursor.journal >= startedAt {
		// A client away for hours may still be owed late rows that compaction
		// has since moved into chunks, which do not keep each row's
		// transaction. It starts over instead of missing them.
		var compacted bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_activity_chunk_viewers v JOIN controller_activity_chunks k ON k.id=v.chunk_id
            WHERE v.owner_cid=$1 AND v.controller_callsign=$2 AND v.last_at>=$3 AND v.first_at<=$4 AND k.max_xact>=$5::text::xid8)`,
			owner, callsign, startedAt, cursor.journal, strconv.FormatUint(cursor.xmin, 10)).Scan(&compacted); err != nil {
			return nil, next, false, err
		}
		if compacted {
			return nil, next, false, fmt.Errorf("%w: activity behind the cursor was compacted", ErrStaleCursor)
		}
		after, afterID := "0", int64(0)
		if cursor.late {
			after, afterID = strconv.FormatUint(cursor.lateXact, 10), cursor.lateID
		}
		var err error
		late, err = scan(columns+` WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at BETWEEN $3 AND $4
            AND xact >= $5::text::xid8 AND xact < $6::text::xid8 AND (xact,id) > ($7::text::xid8,$8)
            ORDER BY xact,id LIMIT $9`,
			owner, callsign, startedAt, cursor.journal, strconv.FormatUint(cursor.xmin, 10), xminText, after, afterID, limit+1)
		if err != nil {
			return nil, next, false, err
		}
		if len(late) > limit {
			late = late[:limit]
			last := late[len(late)-1]
			lateXact, err := strconv.ParseUint(last.xact, 10, 64)
			if err != nil {
				return nil, next, false, err
			}
			// Keep the old xmin: rows between it and this snapshot's xmin
			// after the key are still owed.
			return late, liveCursor{journal: cursor.journal, xmin: cursor.xmin, late: true, lateXact: lateXact, lateID: last.id}, true, nil
		}
	}
	// The page limit covers late and newer rows together. A page filled by
	// late rows finishes the catch-up and leaves the window where it was.
	if limit -= len(late); limit <= 0 {
		return late, next, cursor.journal < windowEnd, nil
	}
	end := windowEnd
	newerQuery := columns + ` WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at > $3 AND happened_at <= $4
        AND (xact IS NULL OR xact < $5::text::xid8) ORDER BY happened_at,id`
	// Compacted rows all come from transactions older than this snapshot's
	// xmin, so they join the committed rows of the journal.
	newer := func(from, to int64, limit int) ([]journalRow, error) {
		chunked, err := chunkedActivity(ctx, tx, owner, callsign, from+1, to, limit)
		if err != nil {
			return nil, err
		}
		query, args := newerQuery, []any{owner, callsign, from, to, xminText}
		if limit > 0 {
			query, args = query+` LIMIT $6`, append(args, limit)
		}
		recent, err := scan(query, args...)
		if err != nil || len(chunked) == 0 {
			return recent, err
		}
		rows := append(chunked, recent...)
		slices.SortFunc(rows, compareJournalRows)
		if limit > 0 && len(rows) > limit {
			rows = rows[:limit]
		}
		return rows, nil
	}
	from := max(cursor.journal, startedAt-1)
	rows, err := newer(from, end, limit+1)
	if err != nil {
		return nil, next, false, err
	}
	more := false
	if len(rows) > limit {
		// Cut between timestamps: the window end must include every row at
		// its own millisecond.
		cut := rows[limit].time - 1
		if cut <= from {
			// More than a page shares one millisecond; return all of it.
			cut = rows[limit].time
			if rows, err = newer(from, cut, 0); err != nil {
				return nil, next, false, err
			}
		} else {
			kept := rows[:0]
			for _, r := range rows {
				if r.time <= cut {
					kept = append(kept, r)
				}
			}
			rows = kept
		}
		end = cut
		more = end < windowEnd
	}
	next.journal = end
	return append(late, rows...), next, more, nil
}
