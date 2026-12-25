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
	var left, other int
	require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(sum(event_count) FILTER (WHERE owner_cid='1234567'),0),COALESCE(sum(event_count) FILTER (WHERE owner_cid='7654321'),0) FROM controller_activity_chunk_viewers`).Scan(&left, &other))
	require.Zero(t, left)
	require.Equal(t, 300, other)
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
}
