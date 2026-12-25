package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

type liveReader struct {
	t      *testing.T
	store  *Store
	cursor string
	radar  int
	pages  int
}

// poll reads pages until the server has nothing more right now and returns
// everything new.
func (r *liveReader) poll(radarLimit, journalLimit int) ([]Event, LivePage) {
	r.t.Helper()
	var events []Event
	for {
		page, err := r.store.live(context.Background(), "1234567", recordingID, r.cursor, radarLimit, journalLimit)
		require.NoError(r.t, err)
		r.pages++
		r.cursor = page.Cursor
		events = append(events, page.Events...)
		if !page.More {
			return events, page
		}
	}
}

func appendTraffic(t *testing.T, store *Store, sequence int64, started int64, part []Event) {
	t.Helper()
	batch := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, CapturedThrough: part[len(part)-1].Time, Events: part}
	require.NoError(t, batch.validate(time.Now()))
	require.NoError(t, store.Append(context.Background(), "1234567", recordingID, sequence, batch))
}

func requireSameRadar(t *testing.T, want, got []Event) {
	t.Helper()
	require.Len(t, got, len(want))
	for i := range want {
		require.Equal(t, want[i].Time, got[i].Time, i)
		require.Equal(t, want[i].Callsign, got[i].Callsign, i)
		require.JSONEq(t, string(want[i].Data), string(got[i].Data), i)
	}
}

func TestPostgresLiveRadarSurvivesCompactionAndEnding(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 50, 60) // 3,000 reports
	reader := &liveReader{t: t, store: store}

	for sequence := range 3 {
		appendTraffic(t, store, int64(sequence), started, traffic[sequence*500:(sequence+1)*500])
	}
	got, page := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	requireSameRadar(t, traffic[:1500], got)
	require.Equal(t, "recording", page.Status)
	require.InDelta(t, time.Now().UnixMilli(), page.ServerTime, 60_000)
	require.Nil(t, page.EndedAt)
	require.Equal(t, traffic[1499].Time, page.CapturedThrough)

	// The fourth batch compacts the 2,000 report tail into a chunk between
	// two reads: the cursor still points after report 1,500.
	appendTraffic(t, store, 3, started, traffic[1500:2000])
	var chunks int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_chunks WHERE recording_id=$1`, recordingID).Scan(&chunks))
	require.Equal(t, 1, chunks)
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	requireSameRadar(t, traffic[1500:2000], got)

	appendTraffic(t, store, 4, started, traffic[2000:2500])
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	requireSameRadar(t, traffic[2000:2500], got)
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Empty(t, got)

	// The recording ends between two reads; ending compacts the tail.
	appendTraffic(t, store, 5, started, traffic[2500:])
	ended := traffic[len(traffic)-1].Time + 1
	final := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, EndedAt: &ended, Events: []Event{}}
	require.NoError(t, final.validate(time.Now()))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 6, final))
	got, page = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	requireSameRadar(t, traffic[2500:], got)
	require.Equal(t, "complete", page.Status)
	require.Equal(t, ended, *page.EndedAt)
	require.Equal(t, ended, page.CapturedThrough)

	// Opening from scratch in small pages crosses chunk boundaries and the
	// result equals the full download.
	fresh := &liveReader{t: t, store: store}
	got, _ = fresh.poll(700, LiveJournalPageEvents)
	require.Equal(t, 5, fresh.pages)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	requireSameRadar(t, download.Events, got)
	requireSameRadar(t, traffic, got)
}

// settle waits until no running transaction anywhere on the server is older
// than the newest committed journal row, so the next live read may release
// every committed row. The live read holds rows back while an older
// transaction runs, and that horizon is cluster wide: in CI other test
// packages write to their own databases on the same server. Waiting here
// keeps the assertions exact instead of depending on that traffic. Call it
// only when the test itself holds no transaction older than a committed row.
func settle(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		var passed bool
		require.NoError(t, pool.QueryRow(context.Background(), `SELECT pg_snapshot_xmin(pg_current_snapshot()) > coalesce((SELECT xact FROM controller_activity_journal WHERE xact IS NOT NULL ORDER BY xact DESC LIMIT 1), '0'::xid8)`).Scan(&passed))
		if passed {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a transaction on the test server stayed open for 15 s and holds journal rows back")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func journal(t *testing.T, ctx context.Context, exec func(context.Context, string, ...any) error, at int64, label string) {
	t.Helper()
	data := fmt.Sprintf(`{"type":"strip_update","description":"strip update","sessionId":1,"state":{"callsign":%q}}`, label)
	require.NoError(t, exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES('1234567','EKCH_A_APP',$1,$2)`, at, data))
}

func poolExec(pool *pgxpool.Pool) func(context.Context, string, ...any) error {
	return func(ctx context.Context, sql string, args ...any) error {
		_, err := pool.Exec(ctx, sql, args...)
		return err
	}
}

func txExec(tx pgx.Tx) func(context.Context, string, ...any) error {
	return func(ctx context.Context, sql string, args ...any) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	}
}

func labels(events []Event) []string {
	result := []string{}
	for _, e := range events {
		if e.Type == "activity" {
			result = append(result, e.Callsign)
		}
	}
	return result
}

func TestPostgresLiveJournalReturnsLateCommitsExactlyOnce(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 2, 100) // reports every 5 s for ~8 minutes
	appendTraffic(t, store, 0, started, traffic[:100])
	reader := &liveReader{t: t, store: store}

	journal(t, ctx, poolExec(pool), started+1000, "A")
	// Rows written before the transaction column existed count as committed.
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data,xact) VALUES('1234567','EKCH_A_APP',$1,'{"type":"strip_update","description":"x","state":{"callsign":"OLD"}}',NULL)`, started+500)
	require.NoError(t, err)
	settle(t, pool)
	got, _ := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, []string{"OLD", "A"}, labels(got))

	// A slow writer stamps its row inside the window already returned and
	// commits after the next read. A faster writer commits meanwhile.
	slow, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer slow.Rollback(ctx)
	journal(t, ctx, txExec(slow), started+2000, "LATE")
	journal(t, ctx, poolExec(pool), started+3000, "B")
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	// B committed, but the slow transaction is older: B waits so that no row
	// can slip behind the cursor.
	require.Empty(t, labels(got))
	require.NoError(t, slow.Commit(ctx))
	settle(t, pool)
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, []string{"LATE", "B"}, labels(got))
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Empty(t, labels(got))

	// Activity after the radar checkpoint waits until the plugin's upload
	// covers it, as in a download.
	journal(t, ctx, poolExec(pool), traffic[150].Time, "AHEAD")
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Empty(t, labels(got))
	appendTraffic(t, store, 1, started, traffic[100:])
	settle(t, pool)
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, []string{"AHEAD"}, labels(got))
	requireSameRadar(t, traffic[100:], radarOnly(got))

	// Everything read live equals a fresh read and the download.
	fresh := &liveReader{t: t, store: store}
	all, _ := fresh.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, labels(download.Events), labels(all))
	require.ElementsMatch(t, []string{"A", "LATE", "B", "AHEAD", "OLD"}, labels(all))
}

func newMux(store Archive) *http.ServeMux {
	mux := http.NewServeMux()
	NewAPI(authStub{}, store).RegisterRoutes(mux)
	return mux
}

func radarOnly(events []Event) []Event {
	var result []Event
	for _, e := range events {
		if e.Type == "position" {
			result = append(result, e)
		}
	}
	return result
}

func TestPostgresLiveJournalPagesBetweenTimestamps(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 1, 100)
	appendTraffic(t, store, 0, started, traffic)
	for i, at := range []int64{10, 20, 20, 20, 30, 40} {
		journal(t, ctx, poolExec(pool), started+at, fmt.Sprintf("J%d", i))
	}
	reader := &liveReader{t: t, store: store}
	settle(t, pool)
	got, _ := reader.poll(LiveRadarPageEvents, 2)
	require.Equal(t, []string{"J0", "J1", "J2", "J3", "J4", "J5"}, labels(got))
	// J0 | J1-J3 share a millisecond and stay together although the page
	// limit is 2 | J4 J5.
	require.Equal(t, 3, reader.pages)
}

func TestPostgresLiveOwnerCursorAndRoute(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	appendTraffic(t, store, 0, started, syntheticTraffic(started+1, 1, 10))
	_, err := store.Live(ctx, "7654321", recordingID, "")
	require.ErrorIs(t, err, pgx.ErrNoRows)
	for _, bad := range []string{"x", "1.2.3", "2.p.0.0", fmt.Sprintf("1.0.%d.0", started), fmt.Sprintf("2.P.0.%d.0", started), fmt.Sprintf("2..0.%d.0", started), "2.p.-1.0.0", "2.p.0.0.x", fmt.Sprintf("2.p.0.%d.0", started-5)} {
		_, err = store.Live(ctx, "1234567", recordingID, bad)
		require.ErrorIs(t, err, ErrInvalid, bad)
	}
	_, err = store.Live(ctx, "1234567", recordingID, fmt.Sprintf("2.p.50.%d.0", started))
	require.ErrorIs(t, err, ErrConflict)

	mux := newMux(store)
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer owner-token")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		return response
	}
	response := get("/recordings/" + recordingID + "/live")
	require.Equal(t, 200, response.Code, response.Body.String())
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	var page LivePage
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Len(t, page.Events, 10)
	require.Equal(t, "recording", page.Status)
	response = get("/recordings/" + recordingID + "/live?cursor=" + page.Cursor)
	require.Equal(t, 200, response.Code)
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Empty(t, page.Events)
	require.Equal(t, 400, get("/recordings/"+recordingID+"/live?cursor=a&cursor=b").Code)
	require.Equal(t, 400, get("/recordings/"+recordingID+"/live?cursor=nonsense").Code)
	// Pairs URL.Query would silently drop.
	require.Equal(t, 400, get("/recordings/"+recordingID+"/live?cursor=%zz").Code)
	require.Equal(t, 400, get("/recordings/"+recordingID+"/live?cursor="+page.Cursor+"&cursor=%zz").Code)
	require.Equal(t, 200, get("/recordings/"+recordingID+"/live?cursor=").Code)
	require.Equal(t, 409, get("/recordings/"+recordingID+fmt.Sprintf("/live?cursor=2.p.50.%d.0", started)).Code)
	require.Equal(t, 404, get("/recordings/not-a-uuid/live").Code)
	require.Equal(t, 404, get("/recordings/00000000-0000-0000-0000-000000000000/live").Code)
}

func TestPostgresLiveReportsHeldBackActivityAfterTheEnd(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 2, 50)
	appendTraffic(t, store, 0, started, traffic)
	reader := &liveReader{t: t, store: store}
	_, page := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.False(t, page.Pending)

	// An unrelated older transaction holds the snapshot xmin back while the
	// archiver commits the last activity and the recording ends.
	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer blocker.Rollback(ctx)
	_, err = blocker.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES('7654321','EKDK_CTR',$1,'{}')`, started)
	require.NoError(t, err)
	journal(t, ctx, poolExec(pool), traffic[40].Time, "HELD")
	ended := traffic[len(traffic)-1].Time + 1
	final := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, EndedAt: &ended, Events: []Event{}}
	require.NoError(t, final.validate(time.Now()))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, final))

	got, page := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Empty(t, labels(got))
	require.Equal(t, "complete", page.Status)
	require.True(t, page.Pending, "the ended page must say activity is still held back")

	require.NoError(t, blocker.Rollback(ctx))
	settle(t, pool)
	got, page = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, []string{"HELD"}, labels(got))
	require.False(t, page.Pending)
}

func TestPostgresLiveRejectsCursorFromAnotherDatabase(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	appendTraffic(t, store, 0, started, syntheticTraffic(started+1, 1, 10))
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	// The same cursor with an xmin far beyond this cluster's.
	_, err = store.Live(ctx, "1234567", recordingID, fmt.Sprintf("2.p.10.%d.%d", started, uint64(1)<<60))
	require.ErrorIs(t, err, ErrConflict)
	_, err = store.Live(ctx, "1234567", recordingID, page.Cursor)
	require.NoError(t, err)
}

// pagedPoll reads like liveReader.poll but also checks that no page holds
// more activity rows than the journal limit.
func (r *liveReader) pagedPoll(journalLimit int) []Event {
	r.t.Helper()
	var events []Event
	for {
		page, err := r.store.live(context.Background(), "1234567", recordingID, r.cursor, LiveRadarPageEvents, journalLimit)
		require.NoError(r.t, err)
		r.pages++
		require.LessOrEqual(r.t, len(labels(page.Events)), journalLimit, "page %d", r.pages)
		r.cursor = page.Cursor
		events = append(events, page.Events...)
		if !page.More {
			return events
		}
	}
}

func TestPostgresLiveJournalPagesLateRowsAndNewerRows(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 2, 100)
	appendTraffic(t, store, 0, started, traffic[:100])
	reader := &liveReader{t: t, store: store}
	require.Empty(t, labels(reader.pagedPoll(2)))

	// A slow writer holds five rows inside the returned window while faster
	// writers commit three more there: all eight become visible together.
	slow, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer slow.Rollback(ctx)
	for i := range 5 {
		journal(t, ctx, txExec(slow), started+int64(1000+i), fmt.Sprintf("L%d", i))
	}
	for i := range 3 {
		journal(t, ctx, poolExec(pool), started+int64(2000+i), fmt.Sprintf("F%d", i))
	}
	require.Empty(t, labels(reader.pagedPoll(2)))
	require.NoError(t, slow.Commit(ctx))

	// New radar extends the window, with three newer rows after the old one.
	appendTraffic(t, store, 1, started, traffic[100:])
	for i := range 3 {
		journal(t, ctx, poolExec(pool), traffic[150+i].Time, fmt.Sprintf("N%d", i))
	}
	reader.pages = 0
	settle(t, pool)
	got := reader.pagedPoll(2)
	// Late rows first, in transaction order, then the newer rows; every row
	// once, at most two per page.
	require.Equal(t, []string{"L0", "L1", "L2", "L3", "L4", "F0", "F1", "F2", "N0", "N1", "N2"}, labels(got))
	require.GreaterOrEqual(t, reader.pages, 6)
	requireSameRadar(t, traffic[100:], radarOnly(got))
	require.Empty(t, labels(reader.pagedPoll(2)))

	// A fresh reader in small pages gets the same rows as the download.
	fresh := &liveReader{t: t, store: store}
	all := fresh.pagedPoll(2)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, labels(download.Events), labels(all))
}

func TestPostgresLiveCutLateCatchUpSurvivesNewLateRows(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	appendTraffic(t, store, 0, started, syntheticTraffic(started+1, 2, 100))
	reader := &liveReader{t: t, store: store}
	reader.pagedPoll(2)

	first, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer first.Rollback(ctx)
	for i := range 4 {
		journal(t, ctx, txExec(first), started+int64(1000+i), fmt.Sprintf("A%d", i))
	}
	second, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer second.Rollback(ctx)
	journal(t, ctx, txExec(second), started+500, "B0")
	reader.pagedPoll(2)
	require.NoError(t, first.Commit(ctx))
	// The test's own second transaction is newer than first's rows, so the
	// horizon can pass them while it stays open.
	settle(t, pool)

	// One cut page of the catch-up, then a row from a newer transaction with
	// an earlier timestamp commits before the next read.
	page, err := store.live(ctx, "1234567", recordingID, reader.cursor, LiveRadarPageEvents, 2)
	require.NoError(t, err)
	require.True(t, page.More)
	require.Equal(t, []string{"A0", "A1"}, labels(page.Events))
	reader.cursor = page.Cursor
	require.NoError(t, second.Commit(ctx))
	settle(t, pool)
	got := reader.pagedPoll(2)
	require.Equal(t, []string{"A2", "A3", "B0"}, labels(got))
	require.Empty(t, labels(reader.pagedPoll(2)))
}

func TestPostgresLiveRejectsJournalCursorAheadOfTheWindow(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 1, 10)
	appendTraffic(t, store, 0, started, traffic)
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	captured := traffic[len(traffic)-1].Time
	_, err = store.Live(ctx, "1234567", recordingID, fmt.Sprintf("2.p.10.%d.0", captured+1))
	require.ErrorIs(t, err, ErrStaleCursor)
	require.ErrorIs(t, err, ErrConflict)
	// A late key below the cursor's xmin is malformed.
	_, err = store.Live(ctx, "1234567", recordingID, fmt.Sprintf("2.p.10.%d.100.99.1", captured))
	require.ErrorIs(t, err, ErrInvalid)
	_, err = store.Live(ctx, "1234567", recordingID, page.Cursor)
	require.NoError(t, err)

	req := httptest.NewRequest("GET", "/recordings/"+recordingID+fmt.Sprintf("/live?cursor=2.p.10.%d.0", captured+1), nil)
	req.Header.Set("Authorization", "Bearer owner-token")
	response := httptest.NewRecorder()
	newMux(store).ServeHTTP(response, req)
	require.Equal(t, 409, response.Code)
	require.Contains(t, response.Body.String(), "live cursor no longer matches this recording")
}

func TestPostgresLiveWorksBeforeTheXactIndex(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	_, err := pool.Exec(ctx, `DROP INDEX controller_activity_journal_owner_xact`)
	require.NoError(t, err)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	appendTraffic(t, store, 0, started, syntheticTraffic(started+1, 1, 10))
	journal(t, ctx, poolExec(pool), started+100, "A")
	settle(t, pool)
	reader := &liveReader{t: t, store: store}
	got, _ := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, []string{"A"}, labels(got))
}

func TestPostgresLiveCursorBelongsToOneGenerationOfTheRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	first := historicalImport()
	require.NoError(t, store.Import(ctx, "1234567", recordingID, first))
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	// Deleted and uploaded again under the same id with other reports, as many
	// as before and with the same start and end.
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	replacement := historicalImport()
	replacement.Events[0].Callsign = "NAX1"
	replacement.Events[1].Callsign = "NAX1"
	require.NoError(t, store.Import(ctx, "1234567", recordingID, replacement))
	_, err = store.Live(ctx, "1234567", recordingID, page.Cursor)
	require.ErrorIs(t, err, ErrStaleCursor)
	fresh, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.Equal(t, "NAX1", fresh.Events[0].Callsign)
	_, err = store.Live(ctx, "1234567", recordingID, fresh.Cursor)
	require.NoError(t, err)
}

func TestPostgresLiveReportsActivityStillQueuedForTheArchiveAsPending(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 1, 10)
	appendTraffic(t, store, 0, started, traffic)
	captured := traffic[len(traffic)-1].Time
	var oldest int64
	var queued bool
	store.SetArchiveBacklog(func() (int64, bool) { return oldest, queued })
	settle(t, pool)
	read := func() bool {
		page, err := store.Live(ctx, "1234567", recordingID, "")
		require.NoError(t, err)
		return page.Pending
	}
	require.False(t, read())
	oldest, queued = captured, true
	require.True(t, read(), "accepted at the checkpoint, not yet written")
	oldest = captured + 1
	require.False(t, read(), "accepted after the window")
	oldest, queued = started, false
	require.False(t, read())
}

func TestPostgresLiveChecksTheArchiveQueueBeforeItsSnapshot(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 1, 10)
	appendTraffic(t, store, 0, started, traffic)
	captured := traffic[len(traffic)-1].Time
	settle(t, pool)
	// One job inside the window is queued. Right after the read's snapshot,
	// the archiver commits it and removes it from the queue: the snapshot
	// cannot see the row, and the queue is empty by the end of the read.
	queued := true
	store.SetArchiveBacklog(func() (int64, bool) { return captured, queued })
	store.afterLiveSnapshot = func() {
		journal(t, ctx, poolExec(pool), captured-500, "QUEUED")
		queued = false
	}
	reader := &liveReader{t: t, store: store}
	got, page := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Empty(t, labels(got))
	require.True(t, page.Pending, "the job was queued when the read checked, before its snapshot")
	store.afterLiveSnapshot = nil
	settle(t, pool)
	got, page = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Equal(t, []string{"QUEUED"}, labels(got))
	require.False(t, page.Pending)
}

func TestPostgresLiveStaysPendingWhileActivityCanStillLandInTheWindow(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 1, 10)
	appendTraffic(t, store, 0, started, traffic)
	captured := traffic[len(traffic)-1].Time
	store.SetArchiveBacklog(func() (int64, bool) { return 0, false })
	settle(t, pool)
	read := func() bool {
		page, err := store.Live(ctx, "1234567", recordingID, "")
		require.NoError(t, err)
		return page.Pending
	}
	// The plugin's checkpoint is ahead of the server clock: activity the hub
	// accepts from now on can still be stamped inside the window.
	store.now = func() time.Time { return time.UnixMilli(captured - 1000) }
	require.True(t, read())
	store.now = func() time.Time { return time.UnixMilli(captured) }
	require.True(t, read())
	store.now = func() time.Time { return time.UnixMilli(captured + 1) }
	require.False(t, read())
}

func TestPostgresLiveReadsTheServerTimeAfterItsFirstQuery(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 1, 10)
	appendTraffic(t, store, 0, started, traffic)
	captured := traffic[len(traffic)-1].Time
	store.SetArchiveBacklog(func() (int64, bool) { return 0, false })
	settle(t, pool)
	// The first reading decides pending before the snapshot; the page reports
	// the clock read after the first query (the connection wait is behind it).
	readings := []int64{captured, captured + 7000}
	store.now = func() time.Time {
		at := readings[0]
		if len(readings) > 1 {
			readings = readings[1:]
		}
		return time.UnixMilli(at)
	}
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.True(t, page.Pending, "pending uses the reading taken before the queue check")
	require.Equal(t, captured+7000, page.ServerTime)
}

func TestPostgresLiveOrdersSameTimeLateRowsLikeTheDownload(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	appendTraffic(t, store, 0, started, syntheticTraffic(started+1, 1, 10))
	reader := &liveReader{t: t, store: store}
	// The older transaction writes the row with the larger id: (xact, id)
	// order and id order disagree.
	older, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer older.Rollback(ctx)
	_, err = older.Exec(ctx, `SELECT pg_current_xact_id()`)
	require.NoError(t, err)
	journal(t, ctx, poolExec(pool), started+1000, "FIRST_ID")
	journal(t, ctx, txExec(older), started+1000, "SECOND_ID")
	got, _ := reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	require.Empty(t, labels(got))
	require.NoError(t, older.Commit(ctx))
	settle(t, pool)
	got, _ = reader.poll(LiveRadarPageEvents, LiveJournalPageEvents)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"FIRST_ID", "SECOND_ID"}, labels(download.Events))
	require.Equal(t, labels(download.Events), labels(got))
}
