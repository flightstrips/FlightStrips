package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func journalLabels(t *testing.T, pool *pgxpool.Pool, owner string) (result []string) {
	t.Helper()
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT COALESCE(array_agg(data->'state'->>'callsign' ORDER BY happened_at,id),'{}') FROM controller_activity_journal WHERE owner_cid=$1`, owner).Scan(&result))
	return result
}

func dropUncovered(t *testing.T, store *Store) int {
	t.Helper()
	removed, err := store.dropUncoveredActivity(context.Background(), 0)
	require.NoError(t, err)
	return removed
}

func TestPostgresUncoveredJournalIsRemovedAfterTheGrace(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	const minute = int64(time.Minute / time.Millisecond)
	settled := now.Add(-uncoveredGrace).UnixMilli()
	base := settled - 60*minute
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+10*minute)
	for label, at := range map[string]int64{"BEFORE": base - 1, "START": base, "END": base + 10*minute, "AFTER": base + 10*minute + 1, "RECENT": settled} {
		publish(t, pool, at, "strip_update", label, viewerA)
	}
	// The same person at another position, and someone who never recorded.
	publish(t, pool, base+1, "strip_update", "OTHER-POSITION", "1234567/EKCH_B_TWR")
	publish(t, pool, base+1, "strip_update", "NEVER", "1111111/EKCH_DEL")
	// An uploaded log never shows activity.
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", base, base+10*minute)
	_, err := pool.Exec(context.Background(), `UPDATE controller_recordings SET source='upload' WHERE id=$1`, otherRecordingID)
	require.NoError(t, err)
	publish(t, pool, base+1, "strip_update", "UPLOAD", viewerB)

	require.Equal(t, 5, dropUncovered(t, store))
	require.Equal(t, []string{"START", "END", "RECENT"}, journalLabels(t, pool, "1234567"))
	require.Equal(t, 3, countRows(t, pool, "controller_activity_journal"))
	require.Zero(t, dropUncovered(t, store))
}

func TestPostgresUncoveredKeepsActivityADelayedUploadCanStillShow(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-70 * time.Hour).UnixMilli()
	checkpoint, late := started+1000, started+10*time.Hour.Milliseconds()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", started, checkpoint)
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL`)
	require.NoError(t, err)
	publish(t, pool, late, "strip_update", "LATE", viewerA)
	require.Zero(t, dropUncovered(t, store))
	require.Equal(t, 1, compactAll(t, store, 1))
	require.Zero(t, dropUncovered(t, store))
	// The uploads catch up and reach it.
	_, err = pool.Exec(ctx, `UPDATE controller_recordings SET captured_through=$1,ended_at=$1`, late)
	require.NoError(t, err)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"LATE"}, labels(download.Events))
}

func TestPostgresUncoveredWaitsForAFirstUploadADayLate(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-uncoveredGrace + time.Hour).UnixMilli()
	publish(t, pool, started+1, "strip_update", "CHUNKED", viewerA)
	require.Equal(t, 1, compactAll(t, store, 1))
	publish(t, pool, started+2, "strip_update", "JOURNALED", viewerA)
	require.Zero(t, dropUncovered(t, store))
	ended := started + 10
	batch := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, CapturedThrough: ended, EndedAt: &ended}
	require.NoError(t, batch.validate(time.Now()))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 0, batch))
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"CHUNKED", "JOURNALED"}, labels(download.Events))
}

func TestPostgresUncoveredChunkStraddlingTheGraceKeepsItsRecentPart(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	limit := now.Add(-uncoveredGrace).UnixMilli()
	publish(t, pool, limit-1, "strip_update", "OLD", viewerA)
	publish(t, pool, limit, "strip_update", "RECENT", viewerA)
	require.Equal(t, 2, compactAll(t, store, 2))
	require.Equal(t, 1, dropUncovered(t, store))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunk_viewers WHERE event_count=1"))
	now = now.Add(time.Second)
	require.Equal(t, 1, dropUncovered(t, store))
	require.Zero(t, countRows(t, pool, "controller_activity_chunks"))
}

func TestPostgresUncoveredCleansChunksWhenTheJournalFails(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	old := time.Now().Add(-72 * time.Hour).UnixMilli()
	publish(t, pool, old, "strip_update", "CHUNKED", viewerA)
	require.Equal(t, 1, compactAll(t, store, 1))
	publish(t, pool, old, "strip_update", "STUCK", viewerA)
	_, err := pool.Exec(ctx, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
        CREATE TRIGGER refuse BEFORE DELETE ON controller_activity_journal FOR EACH ROW EXECUTE FUNCTION refuse()`)
	require.NoError(t, err)
	removed, err := store.dropUncoveredActivity(ctx, 0)
	require.ErrorContains(t, err, "refused")
	require.Equal(t, 1, removed)
	require.Zero(t, countRows(t, pool, "controller_activity_chunks"))
}

func TestPostgresUncoveredRemovalKeepsALiveCursorValid(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+10)
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL`)
	require.NoError(t, err)
	publish(t, pool, base-1, "strip_update", "BEFORE", viewerA)
	publish(t, pool, base+1, "strip_update", "ONE", viewerA)
	publish(t, pool, base+20, "strip_update", "TWO", viewerA)
	settle(t, pool)
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.Equal(t, []string{"ONE"}, labels(page.Events))
	require.Equal(t, 1, dropUncovered(t, store))
	_, err = pool.Exec(ctx, `UPDATE controller_recordings SET captured_through=$1`, base+30)
	require.NoError(t, err)
	settle(t, pool)
	page, err = store.Live(ctx, "1234567", recordingID, page.Cursor)
	require.NoError(t, err)
	require.Equal(t, []string{"TWO"}, labels(page.Events))
}

func TestPostgresUncoveredChunksLoseOnlyWhatNoRecordingShows(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	const second = "33333333-3333-4333-8333-333333333333"
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base, base+20)
	storeRecording(t, pool, second, "1234567", "EKCH_A_APP", base+40, base+60)
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", base, base+100)
	publish(t, pool, base+10, "strip_update", "FIRST", viewerA, viewerB, "1111111/EKCH_DEL")
	publish(t, pool, base+30, "strip_update", "GAP", viewerA)
	publish(t, pool, base+31, "strip_update", "ONLY-B", viewerA, viewerB)
	publish(t, pool, base+50, "strip_update", "SECOND", viewerA, viewerB)
	require.Equal(t, 8, compactAll(t, store, journalCompactRows))
	publish(t, pool, base+11, "strip_update", "ORPHAN", "1111111/EKCH_DEL")
	require.Equal(t, 1, compactAll(t, store, 1))
	require.Equal(t, 2, countRows(t, pool, "controller_activity_chunks"))
	read := func() (result [3]Download) {
		for i, r := range [][2]string{{"1234567", recordingID}, {"1234567", second}, {"7654321", otherRecordingID}} {
			var err error
			result[i], err = store.Download(ctx, r[0], r[1])
			require.NoError(t, err)
		}
		return result
	}
	before := read()
	require.Equal(t, []string{"FIRST", "ONLY-B", "SECOND"}, labels(before[2].Events))

	// GAP and ONLY-B from A, FIRST and ORPHAN from the controller who never recorded.
	require.Equal(t, 4, dropUncovered(t, store))
	require.Equal(t, before, read())
	require.Zero(t, countRows(t, pool, "controller_activity_chunk_viewers WHERE owner_cid='1111111'"))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunks"))
	require.Zero(t, dropUncovered(t, store))

	// The content itself leaves the database with the next scrub.
	require.NoError(t, store.scrubChunks(ctx, 0))
	require.Equal(t, before, read())
	var blob []byte
	require.NoError(t, pool.QueryRow(ctx, `SELECT events FROM controller_activity_chunks`).Scan(&blob))
	events, err := decodeSharedEvents(blob)
	require.NoError(t, err)
	stored := []string{}
	for _, e := range events {
		stored = append(stored, e.Callsign)
	}
	require.Equal(t, []string{"FIRST", "ONLY-B", "SECOND"}, stored)
}

func TestPostgresUncoveredActivityAfterDeletingARunningRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	started := now.Add(-time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", started, started+1000)
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL`)
	require.NoError(t, err)
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	publish(t, pool, now.Add(time.Minute).UnixMilli(), "strip_update", "LATER", viewerA)
	require.Zero(t, dropUncovered(t, store))
	now = now.Add(uncoveredGrace + 2*time.Minute)
	require.Equal(t, 1, dropUncovered(t, store))
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresUncoveredWorksThroughMoreThanOnePortion(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	base := time.Now().Add(-72 * time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", base+uncoveredJournalRows+1, base+uncoveredJournalRows+1)
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT '1234567','EKCH_A_APP',$1::bigint+n,'{}' FROM generate_series(1,$2::int) n`, base, uncoveredJournalRows+1)
	require.NoError(t, err)
	// One chunk with more viewers than one portion holds.
	viewers := make([]string, uncoveredChunkViewers+1)
	for i := range viewers {
		viewers[i] = string(rune('a'+i%26)) + string(rune('a'+i/26)) + "/EKCH_DEL"
	}
	require.Equal(t, uncoveredJournalRows+1, compactAll(t, store, 2*uncoveredJournalRows))
	publish(t, pool, base, "strip_update", "MANY", viewers...)
	require.Equal(t, len(viewers), compactAll(t, store, len(viewers)))
	_, err = pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT '1234567','EKCH_A_APP',$1::bigint+n,'{}' FROM generate_series(1,$2::int) n`, base, uncoveredJournalRows+1)
	require.NoError(t, err)
	require.Equal(t, 2*uncoveredJournalRows+len(viewers), dropUncovered(t, store))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_journal"))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunk_viewers"))
}
