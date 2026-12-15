package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestPostgresDeleteRemovesOnlyUncoveredJournalAndTombstones(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	other := "22222222-2222-4222-8222-222222222222"
	_, err := pool.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through,ended_at,source)
        VALUES($1,'1234567','A','EKCH_A_APP',1000,5000,5000,'plugin'),($2,'1234567','B','EKCH_A_APP',4000,8000,8000,'plugin')`, recordingID, other)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES
        ('1234567','EKCH_A_APP',2000,'{}'),('1234567','EKCH_A_APP',4500,'{}'),('1234567','EKCH_A_APP',9000,'{}'),
        ('1234567','EKCH_B_APP',2000,'{}'),('7654321','EKCH_A_APP',2000,'{}')`)
	require.NoError(t, err)

	require.ErrorIs(t, store.Delete(ctx, "7654321", recordingID), pgx.ErrNoRows)
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.ErrorIs(t, store.Delete(ctx, "1234567", recordingID), pgx.ErrNoRows)
	_, err = store.Download(ctx, "1234567", recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	rows, err := pool.Query(ctx, `SELECT owner_cid||'/'||controller_callsign||'/'||happened_at FROM controller_activity_journal ORDER BY 1`)
	require.NoError(t, err)
	remaining, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	// 2000 was covered only by A; 4500 is still inside B; 9000 is outside both;
	// other callsigns and owners are untouched.
	require.Equal(t, []string{"1234567/EKCH_A_APP/4500", "1234567/EKCH_A_APP/9000", "1234567/EKCH_B_APP/2000", "7654321/EKCH_A_APP/2000"}, remaining)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, other, list[0].ID)

	// A plugin still recording or recovering the deleted session: its batches
	// are accepted and discarded, and never recreate the recording.
	batch := validBatch()
	require.NoError(t, batch.validate(time.Now()))
	for _, sequence := range []int64{0, 7} {
		require.NoError(t, store.Append(ctx, "1234567", recordingID, sequence, batch))
	}
	require.ErrorIs(t, store.Append(ctx, "7654321", recordingID, 0, batch), pgx.ErrNoRows)
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recordings WHERE id=$1`, recordingID).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_events WHERE recording_id=$1`, recordingID).Scan(&count))
	require.Zero(t, count)
	// Another owner cannot use the id; the owner uploading the same content
	// again clears the tombstone, and the plugin can no longer append to it.
	require.ErrorIs(t, store.Import(ctx, "7654321", recordingID, historicalImport()), pgx.ErrNoRows)
	require.NoError(t, store.Import(ctx, "1234567", recordingID, historicalImport()))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_tombstones WHERE id=$1`, recordingID).Scan(&count))
	require.Zero(t, count)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, "upload", download.Source)
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 0, batch), ErrConflict)
}

func TestPostgresDeleteInProgressRemovesJournalUpToNow(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	started, checkpoint := now-60*60*1000, now-30*60*1000
	other := "22222222-2222-4222-8222-222222222222"
	// The deleted recording is still open: its last checkpoint lags the journal.
	// An earlier, ended recording of the same controller keeps its own rows.
	_, err := pool.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through,ended_at,source)
        VALUES($1,'1234567','A','EKCH_A_APP',$3,$4,NULL,'plugin'),($2,'1234567','B','EKCH_A_APP',$5,$6,$6,'plugin')`,
		recordingID, other, started, checkpoint, started-10*60*1000, started+60*1000)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES
        ('1234567','EKCH_A_APP',$1,'{}'),('1234567','EKCH_A_APP',$2,'{}'),('1234567','EKCH_A_APP',$3,'{}'),('1234567','EKCH_A_APP',$4,'{}')`,
		started+30*1000, checkpoint-1000, checkpoint+10*60*1000, now-1000)
	require.NoError(t, err)
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	rows, err := pool.Query(ctx, `SELECT happened_at FROM controller_activity_journal ORDER BY 1`)
	require.NoError(t, err)
	remaining, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	require.NoError(t, err)
	// Only the row the ended recording still covers remains; activity after the
	// open recording's last checkpoint is removed too.
	require.Equal(t, []int64{started + 30*1000}, remaining)
}

func TestPostgresDeleteUploadKeepsJournal(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	upload := historicalImport()
	require.NoError(t, store.Import(ctx, "1234567", recordingID, upload))
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES('1234567','',$1,'{}')`, upload.StartedAt)
	require.NoError(t, err)
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_activity_journal`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_chunks`).Scan(&count))
	require.Zero(t, count)
}

func TestAPIDeleteRequiresOwnerAndValidID(t *testing.T) {
	store := &archiveStub{}
	require.Equal(t, 401, request(t, store, "DELETE", "/recordings/"+recordingID, "", "").Code)
	require.Equal(t, 404, request(t, store, "DELETE", "/recordings/not-a-uuid", "owner-token", "").Code)
	require.Zero(t, store.calls)
	require.Equal(t, 404, request(t, store, "DELETE", "/recordings/"+recordingID, "owner-token", "").Code)
	require.Equal(t, "1234567", store.owner)
}

func TestCheckpointBehindItsEventsIsRaisedNotRefused(t *testing.T) {
	batch := validBatch()
	// A clock step back between the event and the flush.
	batch.CapturedThrough = batch.Events[0].Time - 300
	require.NoError(t, batch.validate(time.Now()))
	require.Equal(t, batch.Events[0].Time, batch.CapturedThrough)
	ended := batch.Events[0].Time - 1
	final := validBatch()
	final.EndedAt = &ended
	final.CapturedThrough = 0
	require.Error(t, final.validate(time.Now()), "an event after the recording's end is still refused")
}
