package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestPostgresExpiryRemovesRecordingsAfterAYear(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	cutoff := now.Add(-recordingLifetime).UnixMilli()
	const hour = int64(time.Hour / time.Millisecond)
	const (
		abandoned  = "33333333-3333-4333-8333-333333333333"
		keptUpload = "44444444-4444-4444-8444-444444444444"
		oldUpload  = "55555555-5555-4555-8555-555555555555"
		slowClock  = "66666666-6666-4666-8666-666666666666"
	)
	// Expired by a moment, and still inside its lifetime although it started before.
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", cutoff-3*hour, cutoff-1)
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", cutoff-47*hour, cutoff)
	storeRecording(t, pool, abandoned, "1234567", "EKCH_A_APP", cutoff-5*hour, cutoff-4*hour)
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL,updated_at=$2 WHERE id=$1`, abandoned, now.Add(-recordingLifetime-time.Minute))
	require.NoError(t, err)
	// Still receiving batches, from a computer whose clock is far behind.
	storeRecording(t, pool, slowClock, "1234567", "EKCH_A_APP", cutoff-5*hour, cutoff-4*hour)
	_, err = pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL WHERE id=$1`, slowClock)
	require.NoError(t, err)
	// A log keeps its full lifetime from the upload, however old its content.
	upload := historicalImport()
	require.Less(t, upload.EndedAt, cutoff)
	require.NoError(t, store.Import(ctx, "1234567", keptUpload, upload))
	require.NoError(t, store.Import(ctx, "1234567", oldUpload, upload))
	_, err = pool.Exec(ctx, `UPDATE controller_recordings SET updated_at=$2 WHERE id=$1`, oldUpload, now.Add(-recordingLifetime-time.Minute))
	require.NoError(t, err)

	removed, err := store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, 3, removed)
	rows, err := pool.Query(ctx, `SELECT id::text FROM controller_recordings ORDER BY 1`)
	require.NoError(t, err)
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	require.Equal(t, []string{otherRecordingID, keptUpload, slowClock}, left)
	require.Zero(t, countRows(t, pool, "controller_recording_chunks WHERE recording_id='"+oldUpload+"'"))
	require.NotZero(t, countRows(t, pool, "controller_recording_chunks WHERE recording_id='"+keptUpload+"'"))

	// A plugin that still holds data for a removed session has it accepted and
	// discarded, like after a deletion.
	batch := validBatch()
	require.NoError(t, batch.validate(time.Now()))
	for _, sequence := range []int64{0, 7} {
		require.NoError(t, store.Append(ctx, "1234567", recordingID, sequence, batch))
	}
	require.Zero(t, countRows(t, pool, "controller_recordings WHERE id='"+recordingID+"'"))
	// The same log can be uploaded again.
	require.NoError(t, store.Import(ctx, "1234567", oldUpload, upload))
	removed, err = store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	require.Zero(t, removed)
}

func TestPostgresExpiryLeavesARecordingThatChangedSinceItWasListed(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	cutoff := time.Now().Add(-recordingLifetime)
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", cutoff.UnixMilli()-10, cutoff.UnixMilli()-1)
	ids, err := store.expiredRecordings(ctx, cutoff)
	require.NoError(t, err)
	require.Equal(t, []string{recordingID}, ids)
	_, err = pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=$2 WHERE id=$1`, recordingID, cutoff.UnixMilli()+1)
	require.NoError(t, err)
	expired, err := store.expireRecording(ctx, recordingID, cutoff)
	require.NoError(t, err)
	require.False(t, expired)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
	require.Zero(t, countRows(t, pool, "controller_recording_tombstones"))
}

func TestPostgresUploadingTheSameLogAgainRenewsIt(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	require.NoError(t, store.Import(ctx, "1234567", recordingID, historicalImport()))
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET updated_at=$1`, time.Now().Add(-recordingLifetime-time.Hour))
	require.NoError(t, err)
	require.NoError(t, store.Import(ctx, "1234567", recordingID, historicalImport()))
	removed, err := store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	require.Zero(t, removed)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
}

func TestPostgresExpiryKeepsAChunkOneViewerStillReplays(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	cutoff := now.Add(-recordingLifetime).UnixMilli()
	limit := cutoff - maxRecordingSpan.Milliseconds()
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", limit+1, cutoff)
	// Everything A saw in the chunk is too old, but B's part is not.
	publish(t, pool, limit-10, "strip_update", "ONLY-A", viewerA)
	publish(t, pool, limit+20, "strip_update", "KEPT", viewerB)
	require.Equal(t, 2, compactAll(t, store, journalCompactRows))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunks"))
	_, err := store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	download, err := store.Download(ctx, "7654321", otherRecordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"KEPT"}, labels(download.Events))
}

func TestPostgresExpiryRemovesOnlyUnreachableActivity(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	const hour = int64(time.Hour / time.Millisecond)
	cutoff := now.Add(-recordingLifetime).UnixMilli()
	limit := cutoff - maxRecordingSpan.Milliseconds()
	// B's session ends inside its lifetime and shares activity with A's
	// expired one. Its first change is as old as a kept change can be.
	started := limit + 1
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", started, started+2*hour)
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", started, cutoff)

	compact := func() {
		t.Helper()
		require.NotZero(t, compactAll(t, store, journalCompactRows))
	}
	publish(t, pool, limit-30*hour, "strip_update", "GONE", viewerA, viewerB)
	compact()
	// No recording ever covered this controller.
	publish(t, pool, limit-20*hour, "strip_update", "ORPHAN", "1111111/EKCH_DEL")
	compact()
	// One chunk with a change on each side of the limit stays whole.
	publish(t, pool, limit-1, "strip_update", "STRADDLES", viewerA)
	publish(t, pool, started, "strip_update", "FIRST", viewerA, viewerB)
	publish(t, pool, started+hour, "strip_update", "SHARED", viewerA, viewerB)
	compact()
	publish(t, pool, limit-10*hour, "strip_update", "STUCK", viewerA)
	publish(t, pool, started+3*hour, "strip_update", "JOURNAL", viewerB)
	publish(t, pool, now.UnixMilli(), "strip_update", "TODAY", viewerA)
	require.Equal(t, 3, countRows(t, pool, "controller_activity_chunks"))

	before, err := store.Download(ctx, "7654321", otherRecordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"FIRST", "SHARED", "JOURNAL"}, labels(before.Events))

	removed, err := store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunks"))
	require.Zero(t, countRows(t, pool, "controller_activity_chunk_viewers WHERE owner_cid='1111111'"))
	require.Equal(t, 2, countRows(t, pool, "controller_activity_journal"))
	after, err := store.Download(ctx, "7654321", otherRecordingID)
	require.NoError(t, err)
	require.Equal(t, before, after)

	// Two days on, B's session is gone and nothing of the old activity is left.
	now = now.Add(maxRecordingSpan + time.Hour)
	removed, err = store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Zero(t, countRows(t, pool, "controller_activity_chunks"))
	require.Zero(t, countRows(t, pool, "controller_activity_chunk_viewers"))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresExpiryWorksThroughMoreThanOnePortion(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	old := time.Now().Add(-recordingLifetime - 30*24*time.Hour).UnixMilli()
	for i := range int64(expiryActivityChunks + 1) {
		publish(t, pool, old+i, "strip_update", "OLD", viewerA)
		require.Equal(t, 1, compactAll(t, store, journalCompactRows))
	}
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT '1234567','EKCH_A_APP',$1::bigint+n,'{}' FROM generate_series(1,$2::int) n`, old, expiryJournalRows+1)
	require.NoError(t, err)
	_, err = store.expireRecordings(ctx, 0)
	require.NoError(t, err)
	require.Zero(t, countRows(t, pool, "controller_activity_chunks"))
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresExpiryPassesOverARecordingThatFails(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	old := time.Now().Add(-recordingLifetime - time.Hour).UnixMilli()
	storeRecording(t, pool, recordingID, "1234567", "EKCH_A_APP", old-10, old)
	storeRecording(t, pool, otherRecordingID, "7654321", "EKDK_CTR", old, old)
	_, err := pool.Exec(ctx, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$;
        CREATE TRIGGER refuse BEFORE DELETE ON controller_recordings FOR EACH ROW WHEN (OLD.owner_cid='1234567') EXECUTE FUNCTION refuse()`)
	require.NoError(t, err)
	removed, err := store.expireRecordings(ctx, 0)
	require.ErrorContains(t, err, recordingID)
	require.Equal(t, 1, removed)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
	require.Equal(t, 1, countRows(t, pool, "controller_recording_tombstones"))
}
