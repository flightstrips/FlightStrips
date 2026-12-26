package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const otherRecordingID = "22222222-2222-4222-8222-222222222222"

// publish writes one change the way the archiver does: one statement, one copy
// per controller ("cid/callsign").
func publish(t *testing.T, pool *pgxpool.Pool, at int64, kind, label string, viewers ...string) {
	t.Helper()
	data := fmt.Sprintf(`{"type":%q,"description":"<x> & y","sessionId":1,"state":{"callsign":%q}}`, kind, label)
	_, err := pool.Exec(context.Background(), `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT split_part(v,'/',1),split_part(v,'/',2),$2,$3::jsonb FROM unnest($1::text[]) v`, viewers, at, data)
	require.NoError(t, err)
}

func storeRecording(t *testing.T, pool *pgxpool.Pool, id, owner, callsign string, started, ended int64) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through,ended_at)
        VALUES($1,$2,'n',$3,$4,$5,$5)`, id, owner, callsign, started, ended)
	require.NoError(t, err)
}

func compactAll(t *testing.T, store *Store, batchRows int) int {
	t.Helper()
	settle(t, store.pool)
	moved, err := store.compactJournal(context.Background(), batchRows, 0)
	require.NoError(t, err)
	return moved
}

// normalized drops the insignificant whitespace jsonb prints.
func normalized(t *testing.T, events []Event) []Event {
	t.Helper()
	result := make([]Event, len(events))
	for i, e := range events {
		var data bytes.Buffer
		require.NoError(t, json.Compact(&data, e.Data))
		e.Data = data.Bytes()
		result[i] = e
	}
	return result
}

func countRows(t *testing.T, pool *pgxpool.Pool, table string) (n int) {
	t.Helper()
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n))
	return n
}

const (
	viewerA = "1234567/EKCH_A_APP"
	viewerB = "7654321/EKDK_CTR"
)

func TestPostgresCompactedActivityReplaysTheSame(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base+10, base+60)
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", base, base+100)
	publish(t, pool, base+5, "strip_update", "BEFORE", viewerA, viewerB)
	for i := range int64(12) {
		publish(t, pool, base+10+i*5, "strip_update", fmt.Sprintf("S%d", i), viewerA, viewerB)
	}
	// One instant: a repeated change, a snapshot stored after it, and activity
	// only one of the two may see.
	publish(t, pool, base+40, "strip_update", "SAME", viewerA, viewerB)
	publish(t, pool, base+40, "strip_update", "SAME", viewerA, viewerB)
	publish(t, pool, base+40, "board_snapshot", "", viewerA)
	publish(t, pool, base+41, "strip_update", "ONLY-B", viewerB)
	publish(t, pool, base+41, "strip_update", "OTHER-POSITION", "1234567/EKCH_B_TWR")

	read := func() (a, b Download, counts [2]int) {
		a, err := store.Download(ctx, "1234567", recordingID)
		require.NoError(t, err)
		b, err = store.Download(ctx, "7654321", otherRecordingID)
		require.NoError(t, err)
		for i, owner := range []string{"1234567", "7654321"} {
			list, err := store.List(ctx, owner)
			require.NoError(t, err)
			require.Len(t, list, 1)
			counts[i] = int(list[0].EventCount)
		}
		a.Events, b.Events = normalized(t, a.Events), normalized(t, b.Events)
		return a, b, counts
	}
	beforeA, beforeB, beforeCounts := read()
	require.Len(t, beforeA.Events, 14)
	require.NotContains(t, labels(beforeA.Events), "ONLY-B")
	require.NotContains(t, labels(beforeA.Events), "OTHER-POSITION")
	require.Equal(t, [2]int{len(beforeA.Events), len(beforeB.Events)}, beforeCounts)

	rows := countRows(t, pool, "controller_activity_journal")
	// Batches cut through the copies of one publication.
	require.Equal(t, rows, compactAll(t, store, 7))
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
	require.Greater(t, countRows(t, pool, "controller_activity_chunks"), 1)
	afterA, afterB, afterCounts := read()
	require.Equal(t, beforeA, afterA)
	require.Equal(t, beforeB, afterB)
	require.Equal(t, beforeCounts, afterCounts)

	_, err := store.Download(ctx, "7654321", recordingID)
	require.Error(t, err)
}

func TestPostgresCompactionStoresACopiedChangeOnce(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	publish(t, pool, base, "strip_update", "X", viewerA, viewerB, "1111111/EKCH_DEL")
	// The same controller twice is two changes, not two copies.
	publish(t, pool, base, "strip_update", "X", viewerA)
	require.Equal(t, 4, compactAll(t, store, journalCompactRows))
	var events, viewers int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT sum(event_count),(SELECT sum(event_count) FROM controller_activity_chunk_viewers) FROM controller_activity_chunks`).Scan(&events, &viewers))
	require.Equal(t, 2, events)
	require.Equal(t, 4, viewers)
}

func TestPostgresCompactionLeavesRecentAndUnsettledActivity(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	publish(t, pool, now.Add(-time.Hour).UnixMilli(), "strip_update", "RECENT", viewerA)
	publish(t, pool, now.Add(-10*time.Hour).UnixMilli(), "strip_update", "SETTLED", viewerA)
	// A partial batch waits for more until it is overdue.
	require.Zero(t, compactAll(t, store, 100))
	require.Equal(t, 1, compactAll(t, store, 1))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_journal"))

	// A row whose transaction is not older than every running one stays.
	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer blocker.Rollback(ctx)
	_, err = blocker.Exec(ctx, `SELECT pg_current_xact_id()`)
	require.NoError(t, err)
	publish(t, pool, now.Add(-72*time.Hour).UnixMilli(), "strip_update", "UNSETTLED", viewerA)
	moved, err := store.compactJournal(ctx, 100, 0)
	require.NoError(t, err)
	require.Zero(t, moved)
	require.NoError(t, blocker.Rollback(ctx))
	require.Equal(t, 1, compactAll(t, store, 100))
}

func TestPostgresCompactionSplitsBatchesSpanningDays(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	now := time.Now()
	for _, days := range []int{90, 60, 3} {
		publish(t, pool, now.AddDate(0, 0, -days).UnixMilli(), "strip_update", "X", viewerA)
	}
	require.Equal(t, 3, compactAll(t, store, 100))
	require.Equal(t, 3, countRows(t, pool, "controller_activity_chunks"))
}

func TestPostgresDeleteTakesOnlyTheOwnerOutOfChunks(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	overlapping, foreign := "33333333-3333-4333-8333-333333333333", otherRecordingID
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+50)
	storeRecording(t, pool, overlapping, "1234567", "EKCH_A_APP", base+40, base+80)
	storeRecording(t, pool, foreign, "7654321", "EKDK_CTR", base, base+100)
	for _, at := range []int64{10, 20, 45, 70, 90} {
		publish(t, pool, base+at, "strip_update", fmt.Sprintf("S%d", at), viewerA, viewerB)
	}
	publish(t, pool, base+30, "strip_update", "PRIVATE", viewerA)
	require.Equal(t, 11, compactAll(t, store, journalCompactRows))

	stored := func(label string) (found bool) {
		rows, err := pool.Query(ctx, `SELECT events FROM controller_activity_chunks`)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var blob []byte
			require.NoError(t, rows.Scan(&blob))
			events, err := decodeSharedEvents(blob)
			require.NoError(t, err)
			for _, e := range events {
				found = found || e.Callsign == label
			}
		}
		require.NoError(t, rows.Err())
		return found
	}
	activity := func(owner, id string) []string {
		download, err := store.Download(ctx, owner, id)
		require.NoError(t, err)
		list, err := store.List(ctx, owner)
		require.NoError(t, err)
		for _, r := range list {
			if r.ID == id {
				require.EqualValues(t, len(download.Events), r.EventCount)
			}
		}
		return labels(download.Events)
	}
	require.True(t, stored("PRIVATE"))
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	// Not reachable from the moment it is deleted, before the chunk changes.
	storeRecording(t, pool, "55555555-5555-4555-8555-555555555555", "1234567", "EKCH_A_APP", base, base+35)
	require.Empty(t, activity("1234567", "55555555-5555-4555-8555-555555555555"))
	require.Equal(t, []string{"S45", "S70"}, activity("1234567", overlapping))
	require.NoError(t, store.scrubChunks(ctx, 0))
	// Nobody else could replay it, so its content is gone.
	require.False(t, stored("PRIVATE"))
	require.Equal(t, []string{"S45", "S70"}, activity("1234567", overlapping))
	require.Equal(t, []string{"S10", "S20", "S45", "S70", "S90"}, activity("7654321", foreign))
	// Reopening the interval shows the deleted part is not reachable.
	storeRecording(t, pool, "44444444-4444-4444-8444-444444444444", "1234567", "EKCH_A_APP", base, base+100)
	require.Equal(t, []string{"S45", "S70", "S90"}, activity("1234567", "44444444-4444-4444-8444-444444444444"))
}

func TestPostgresDeletingEveryViewerRemovesTheChunk(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+50)
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", base, base+50)
	publish(t, pool, base+10, "strip_update", "S", viewerA, viewerB)
	require.Equal(t, 2, compactAll(t, store, journalCompactRows))
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunk_viewers"))
	require.NoError(t, store.Delete(ctx, "7654321", otherRecordingID))
	require.Zero(t, countRows(t, pool, "controller_activity_chunks"))
	require.Zero(t, countRows(t, pool, "controller_activity_chunk_viewers"))
}

func TestPostgresLiveReadsAcrossCompactedActivity(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-10 * time.Hour).UnixMilli()
	hour := time.Hour.Milliseconds()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+9*hour)
	var want []string
	for i := range int64(40) {
		label := fmt.Sprintf("S%02d", i)
		want = append(want, label)
		// Pairs share a millisecond; the last ones are too recent to move.
		publish(t, pool, base+(i/2)*(hour/3), "strip_update", label, viewerA, viewerB)
	}
	settle(t, pool)

	upToDate := &liveReader{t: t, store: store}
	got, page := upToDate.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, want, labels(got))
	partial, err := store.live(ctx, "1234567", recordingID, "", LiveRadarPageEvents, 5)
	require.NoError(t, err)
	require.True(t, partial.More)

	moved := compactAll(t, store, 6)
	require.Positive(t, moved)
	require.Positive(t, countRows(t, pool, "controller_activity_journal"))

	// A follower that is up to date sees nothing twice; one in the middle of
	// opening continues where it was; a new one reads everything once.
	again, err := store.live(ctx, "1234567", recordingID, page.Cursor, LiveRadarPageEvents, LiveJournalPageEvents)
	require.NoError(t, err)
	require.Empty(t, again.Events)
	rest := labels(partial.Events)
	for cursor, more := partial.Cursor, true; more; {
		next, err := store.live(ctx, "1234567", recordingID, cursor, LiveRadarPageEvents, 5)
		require.NoError(t, err)
		rest = append(rest, labels(next.Events)...)
		cursor, more = next.Cursor, next.More
	}
	require.Equal(t, want, rest)
	for _, limit := range []int{1, 3, 7, LiveJournalPageEvents} {
		fresh := &liveReader{t: t, store: store}
		got, _ = fresh.poll(LiveRadarPageEvents, limit)
		require.Equal(t, want, labels(got), "page limit %d", limit)
	}
}

func TestPostgresLiveCursorOwedCompactedRowsIsStale(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+100)
	publish(t, pool, base+50, "strip_update", "FIRST", viewerA)
	settle(t, pool)
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.Equal(t, []string{"FIRST"}, labels(page.Events))
	// Written after that read, inside the window it already covered.
	publish(t, pool, base+20, "strip_update", "LATE", viewerA)
	require.Equal(t, 2, compactAll(t, store, journalCompactRows))
	_, err = store.Live(ctx, "1234567", recordingID, page.Cursor)
	require.ErrorIs(t, err, ErrStaleCursor)
	page, err = store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.Equal(t, []string{"LATE", "FIRST"}, labels(page.Events))
}

// A deletion and a compaction of the same rows run one after the other, so a
// deleted controller's activity never survives inside a chunk.
func TestPostgresDeletionAndCompactionDoNotRace(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+1000)
	for i := range int64(300) {
		publish(t, pool, base+i, "strip_update", "S", viewerA, viewerB)
	}
	settle(t, pool)
	done := make(chan error, 1)
	go func() {
		_, err := store.compactJournal(ctx, 20, 0)
		done <- err
	}()
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.NoError(t, <-done)
	compactAll(t, store, 20)
	require.NoError(t, store.scrubChunks(ctx, 0))
	require.Zero(t, countRows(t, pool, "controller_activity_chunks WHERE needs_scrub"))
	var left, other int
	require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(sum(event_count) FILTER (WHERE owner_cid='1234567'),0),COALESCE(sum(event_count) FILTER (WHERE owner_cid='7654321'),0) FROM controller_activity_chunk_viewers`).Scan(&left, &other))
	require.Zero(t, left)
	require.Equal(t, 300, other)
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresCompactionBoundsChunkSize(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	// 30 distinct changes of 1 MB, in one batch by row count.
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT '1234567','EKCH_A_APP',$1::bigint+g,jsonb_build_object('type','strip_update','state',jsonb_build_object('callsign',g::text,'x',repeat(md5(g::text),32768))) FROM generate_series(1,30) g`, base)
	require.NoError(t, err)
	require.Equal(t, 30, compactAll(t, store, journalCompactRows))
	var largest, events int
	require.NoError(t, pool.QueryRow(ctx, `SELECT max(raw_bytes),sum(event_count) FROM controller_activity_chunks`).Scan(&largest, &events))
	require.Equal(t, 30, events)
	require.LessOrEqual(t, largest, chunkTargetBytes+(1<<20))
	require.GreaterOrEqual(t, countRows(t, pool, "controller_activity_chunks"), 4)
}

func TestPostgresCompactionPassesOverARowItCannotStore(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	publish(t, pool, base, "strip_update", "A", viewerA)
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        VALUES('1234567','EKCH_A_APP',$1,jsonb_build_object('x',repeat('x',70000000)))`, base+1)
	require.NoError(t, err)
	for i := range int64(20) {
		publish(t, pool, base+2+i, "strip_update", "B", viewerA)
	}
	require.Equal(t, 21, compactAll(t, store, 100))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_journal"))

	// Settled activity behind it still waits for a full batch.
	for i := range int64(20) {
		publish(t, pool, time.Now().Add(-10*time.Hour).UnixMilli()+i, "strip_update", "C", viewerA)
	}
	require.Zero(t, compactAll(t, store, 100))
}

func TestPostgresCompactionSharesCopiesWithoutATransaction(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	for i := range int64(10) {
		publish(t, pool, base+i, "strip_update", "S", viewerA, viewerB, "1111111/EKCH_DEL")
	}
	_, err := pool.Exec(ctx, `UPDATE controller_activity_journal SET xact=NULL`)
	require.NoError(t, err)
	require.Equal(t, 30, compactAll(t, store, journalCompactRows))
	var events int
	var unknown bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT sum(event_count),bool_and(max_xact IS NULL) FROM controller_activity_chunks`).Scan(&events, &unknown))
	require.Equal(t, 10, events)
	require.True(t, unknown)
}

// Reads during compaction return every change once, in order.
func TestPostgresReadsDuringCompactionAreComplete(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+1000)
	var want []string
	for i := range int64(200) {
		want = append(want, fmt.Sprintf("S%03d", i))
		publish(t, pool, base+i, "strip_update", want[i], viewerA, viewerB)
	}
	settle(t, pool)
	done := make(chan error, 1)
	go func() {
		_, err := store.compactJournal(ctx, 10, 0)
		done <- err
	}()
	for running := true; running; {
		select {
		case err := <-done:
			require.NoError(t, err)
			running = false
		default:
		}
		download, err := store.Download(ctx, "1234567", recordingID)
		require.NoError(t, err)
		require.Equal(t, want, labels(download.Events))
	}
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresCompactionShrinksABusySessionTenfold(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	// 12 controllers; each change repeats a list of 60 assignments, one of
	// them different, like the stand list does.
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT (1000000+v)::text,'EKCH_'||v,$1::bigint+c.g,c.data FROM (
            SELECT g,(SELECT jsonb_build_object('type','stand_status_snapshot','state',jsonb_agg(jsonb_build_object('stand',s,'callsign',md5(s::text),'version',(g+s)/60,'eta',md5(((g+s)/60*100+s)::text)))) FROM generate_series(1,60) s) AS data
            FROM generate_series(1,400) g) c, generate_series(1,12) v`, base)
	require.NoError(t, err)
	var before, after int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT pg_total_relation_size('controller_activity_journal')`).Scan(&before))
	require.Equal(t, 4800, compactAll(t, store, journalCompactRows))
	require.NoError(t, pool.QueryRow(ctx, `SELECT pg_total_relation_size('controller_activity_chunks')+pg_total_relation_size('controller_activity_chunk_viewers')`).Scan(&after))
	require.Less(t, after*10, before)
}

// Compaction and scrubbing both make progress, but never take more than one
// pool connection between them, also while they wait for another replica.
func TestPostgresMaintenanceUsesOneConnection(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+50)
	publish(t, pool, base+10, "strip_update", "DELETED", viewerA, viewerB)
	require.Equal(t, 2, compactAll(t, store, journalCompactRows))
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunks WHERE needs_scrub"))
	publish(t, pool, base+20, "strip_update", "BACKLOG", viewerB)
	old := time.Now().Add(-recordingLifetime - time.Hour).UnixMilli()
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", old, old)
	storeRadar(t, pool, recordingID, time.Now().Add(-packAfter-time.Hour), simulatedRadar(5, 10, 6))
	store.SetPackOldRecordings(true)
	settle(t, pool)

	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer blocker.Rollback(context.Background())
	// Every kind of work now waits for the blocker once it has a connection.
	require.NoError(t, lockJournalChunks(ctx, blocker))
	require.NoError(t, lockRecordingID(ctx, blocker, recordingID))
	require.NoError(t, lockRecordingID(ctx, blocker, otherRecordingID))
	done := make(chan struct{})
	go func() {
		defer close(done)
		store.RunMaintenance(ctx)
	}()
	// The blocker's connection and one for maintenance.
	require.Eventually(t, func() bool { return pool.Stat().AcquiredConns() == 2 }, 10*time.Second, 5*time.Millisecond)
	require.Never(t, func() bool { return pool.Stat().AcquiredConns() > 2 }, 500*time.Millisecond, 5*time.Millisecond)

	require.NoError(t, blocker.Rollback(ctx))
	require.Eventually(t, func() bool {
		var left int
		err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM controller_activity_journal)+(SELECT count(*) FROM controller_activity_chunks WHERE needs_scrub)+(SELECT count(*) FROM controller_recordings WHERE owner_cid='7654321')+(SELECT count(*) FROM controller_recording_chunks WHERE NOT packed)`).Scan(&left)
		return err == nil && left == 0
	}, 20*time.Second, 20*time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("maintenance did not stop")
	}
}
