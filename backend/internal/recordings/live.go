package recordings

import (
	"cmp"
	"context"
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
type liveCursor struct {
	radar   int64
	journal int64
	xmin    uint64
}

func (c liveCursor) String() string {
	return fmt.Sprintf("1.%d.%d.%d", c.radar, c.journal, c.xmin)
}

func parseLiveCursor(value string, startedAt int64) (liveCursor, error) {
	if value == "" {
		return liveCursor{journal: startedAt - 1}, nil
	}
	parts := strings.Split(value, ".")
	if len(parts) != 4 || parts[0] != "1" {
		return liveCursor{}, fmt.Errorf("%w: invalid live cursor", ErrInvalid)
	}
	radar, err1 := strconv.ParseInt(parts[1], 10, 64)
	journal, err2 := strconv.ParseInt(parts[2], 10, 64)
	xmin, err3 := strconv.ParseUint(parts[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || radar < 0 || journal < startedAt-1 {
		return liveCursor{}, fmt.Errorf("%w: invalid live cursor", ErrInvalid)
	}
	return liveCursor{radar: radar, journal: journal, xmin: xmin}, nil
}

// Live returns the part of a recording that the cursor does not yet cover.
// Owner checks match Download: another owner's recording is not found.
func (s *Store) Live(ctx context.Context, owner, id, cursor string) (LivePage, error) {
	return s.live(ctx, owner, id, cursor, LiveRadarPageEvents, LiveJournalPageEvents)
}

func (s *Store) live(ctx context.Context, owner, id, cursorText string, radarLimit, journalLimit int) (LivePage, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return LivePage{}, err
	}
	defer tx.Rollback(ctx)
	p := LivePage{Version: 1, Events: []Event{}}
	var snapshotXmin string
	// The first statement takes the transaction's snapshot, so its xmin
	// describes exactly the rows every later statement can see.
	err = tx.QueryRow(ctx, `SELECT id::text,name,started_at,ended_at,controller_callsign,captured_through,source,
        CASE WHEN interrupted THEN 'interrupted' WHEN ended_at IS NOT NULL THEN 'complete' WHEN updated_at < now()-interval '2 minutes' THEN 'interrupted' ELSE 'recording' END,
        pg_snapshot_xmin(pg_current_snapshot())::text
        FROM controller_recordings WHERE owner_cid=$1 AND id=$2`, owner, id).
		Scan(&p.ID, &p.Name, &p.StartedAt, &p.EndedAt, &p.ControllerCallsign, &p.CapturedThrough, &p.Source, &p.Status, &snapshotXmin)
	if err != nil {
		return p, err
	}
	if p.EndedAt != nil {
		p.CapturedThrough = *p.EndedAt
	}
	cursor, err := parseLiveCursor(cursorText, p.StartedAt)
	if err != nil {
		return p, err
	}
	xmin, err := strconv.ParseUint(snapshotXmin, 10, 64)
	if err != nil {
		return p, err
	}
	if cursor.xmin > xmin {
		// A snapshot's xmin never moves backwards on one cluster, so this
		// cursor came from another database, for example before a restore.
		// Rows committed here with smaller transaction ids would be skipped.
		return p, fmt.Errorf("%w: live cursor is ahead of the database", ErrConflict)
	}
	// pgx reuses named prepared statements, and after five runs Postgres may
	// switch them to a generic plan that cannot use the xact index for the
	// bound transaction ids. Plan each read with its real values.
	if _, err = tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_custom_plan`); err != nil {
		return p, err
	}
	type ordered struct {
		event          Event
		snapshot, from int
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
	next := liveCursor{radar: cursor.radar + int64(len(radar)), journal: cursor.journal, xmin: xmin}
	journalMore := false
	if p.Source == "plugin" {
		var rows []journalRow
		rows, next.journal, journalMore, err = liveJournal(ctx, tx, owner, p.ControllerCallsign, p.StartedAt, p.CapturedThrough, cursor, next.xmin, journalLimit)
		if err != nil {
			return p, err
		}
		// Rows inside the window that this snapshot sees but holds back.
		// Rows from transactions still running are invisible here; they are
		// covered by the client's read after the end (see live.ts).
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_activity_journal
            WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at BETWEEN $3 AND $4 AND xact >= $5::text::xid8)`,
			owner, p.ControllerCallsign, p.StartedAt, next.journal, strconv.FormatUint(next.xmin, 10)).Scan(&p.Pending); err != nil {
			return p, err
		}
		for _, row := range rows {
			o := ordered{event: Event{Time: row.time, Type: "activity", Callsign: row.callsign, Data: row.data}, snapshot: 1, from: 1}
			if row.snapshot {
				o.snapshot = 0
			}
			merged = append(merged, o)
		}
	}
	// Same order as Download within the page.
	slices.SortStableFunc(merged, func(a, b ordered) int {
		return cmp.Or(cmp.Compare(a.event.Time, b.event.Time), cmp.Compare(a.snapshot, b.snapshot), cmp.Compare(a.from, b.from))
	})
	p.Events = make([]Event, len(merged))
	for i, o := range merged {
		p.Events[i] = o.event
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
	rows, err = tx.Query(ctx, `SELECT happened_at,event_type,COALESCE(callsign,''),data FROM controller_recording_events
        WHERE recording_id=$1 ORDER BY id OFFSET $2 LIMIT $3`, id, offset, room+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	tail := 0
	more := false
	for rows.Next() {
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
	if tail == 0 && offset > 0 {
		// A cursor beyond the stored reports belongs to other data, for
		// example a recording deleted and uploaded again under the same id.
		var reached bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_events WHERE recording_id=$1 ORDER BY id OFFSET $2)`, id, offset-1).Scan(&reached); err != nil {
			return nil, false, err
		}
		if !reached {
			return nil, false, fmt.Errorf("%w: live cursor is ahead of the recording", ErrConflict)
		}
	}
	return events, more, nil
}

type journalRow struct {
	time     int64
	callsign string
	data     []byte
	snapshot bool
}

// liveJournal returns the journal rows the cursor does not cover, up to
// windowEnd, and the new journal window end. The client then holds every row
// in [startedAt, end] whose transaction is older than xmin:
//   - rows after the old window end, from transactions older than xmin;
//   - rows inside the old window whose transaction was not yet older than
//     the old xmin but now is.
func liveJournal(ctx context.Context, tx pgx.Tx, owner, callsign string, startedAt, windowEnd int64, cursor liveCursor, xmin uint64, limit int) ([]journalRow, int64, bool, error) {
	end := max(windowEnd, cursor.journal)
	scan := func(query string, args ...any) ([]journalRow, error) {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var result []journalRow
		for rows.Next() {
			var r journalRow
			if err = rows.Scan(&r.time, &r.callsign, &r.data, &r.snapshot); err != nil {
				return nil, err
			}
			result = append(result, r)
		}
		return result, rows.Err()
	}
	const columns = `SELECT happened_at,COALESCE(data->'state'->>'callsign',''),data,COALESCE(data->>'type'='board_snapshot',false) FROM controller_activity_journal`
	xminText := strconv.FormatUint(xmin, 10)
	var late []journalRow
	if cursor.xmin < xmin && cursor.journal >= startedAt {
		var err error
		late, err = scan(columns+` WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at BETWEEN $3 AND $4
            AND xact >= $5::text::xid8 AND xact < $6::text::xid8 ORDER BY happened_at,id`,
			owner, callsign, startedAt, cursor.journal, strconv.FormatUint(cursor.xmin, 10), xminText)
		if err != nil {
			return nil, 0, false, err
		}
	}
	newer := columns + ` WHERE owner_cid=$1 AND controller_callsign=$2 AND happened_at > $3 AND happened_at <= $4
        AND (xact IS NULL OR xact < $5::text::xid8) ORDER BY happened_at,id`
	from := max(cursor.journal, startedAt-1)
	rows, err := scan(newer+` LIMIT $6`, owner, callsign, from, end, xminText, limit+1)
	if err != nil {
		return nil, 0, false, err
	}
	more := false
	if len(rows) > limit {
		// Cut between timestamps: the window end must include every row at
		// its own millisecond.
		cut := rows[limit].time - 1
		if cut <= from {
			// More than a page shares one millisecond; return all of it.
			cut = rows[limit].time
			if rows, err = scan(newer, owner, callsign, from, cut, xminText); err != nil {
				return nil, 0, false, err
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
	return append(late, rows...), end, more, nil
}
