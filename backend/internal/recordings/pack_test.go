package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// storeRadar stores a recording that ended at the given time, with its events in
// chunks as the plugin's batches leave them.
func storeRadar(t *testing.T, pool *pgxpool.Pool, id string, ended time.Time, events []Event) {
	t.Helper()
	ctx := context.Background()
	shift := ended.UnixMilli() - events[len(events)-1].Time
	for i := range events {
		events[i].Time += shift
	}
	storeRecording(t, pool, id, "1234567", "EKCH_A_APP", events[0].Time, ended.UnixMilli())
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	require.NoError(t, appendChunks(ctx, tx, id, events, compactAfterEvents))
	require.NoError(t, tx.Commit(ctx))
}

func TestPostgresPackedRecordingReadsTheSame(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	events := simulatedRadar(50, 650, 15)
	// One aircraft appears only at the end, in the last of the merged chunks.
	events = append(events, Event{Time: events[len(events)-1].Time + 1, Type: "position", Callsign: "LATE", Data: json.RawMessage(`{"lat":1,"lon":2}`)})
	storeRadar(t, pool, recordingID, time.Now().Add(-packAfter-time.Hour), events)
	storeRadar(t, pool, otherRecordingID, time.Now().Add(-packAfter+time.Hour), simulatedRadar(5, 500, 6))

	before, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, before.Events, len(events))
	listed, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	// A client that has read part of the recording when it is packed.
	first, err := store.live(ctx, "1234567", recordingID, "", 4321, 100)
	require.NoError(t, err)
	size := func() (n, raw int64) {
		require.NoError(t, pool.QueryRow(ctx, `SELECT sum(octet_length(events)),sum(raw_bytes) FROM controller_recording_chunks WHERE recording_id=$1`, recordingID).Scan(&n, &raw))
		return n, raw
	}
	sizeBefore, rawBefore := size()
	span := func() (first, last int64) {
		require.NoError(t, pool.QueryRow(ctx, `SELECT min(first_at),max(last_at) FROM controller_recording_chunks WHERE recording_id=$1`, recordingID).Scan(&first, &last))
		return first, last
	}
	firstBefore, lastBefore := span()

	packed, err := store.packRecordings(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, 2, packed)
	require.Equal(t, 2, countRows(t, pool, "controller_recording_chunks WHERE packed AND recording_id='"+recordingID+"'"))
	require.Zero(t, countRows(t, pool, "controller_recording_chunks WHERE NOT packed AND recording_id='"+recordingID+"'"))
	// Not old enough yet.
	require.Zero(t, countRows(t, pool, "controller_recording_chunks WHERE packed AND recording_id='"+otherRecordingID+"'"))
	sizeAfter, rawAfter := size()
	require.Less(t, sizeAfter*2, sizeBefore)
	require.Equal(t, rawBefore, rawAfter)
	firstAfter, lastAfter := span()
	require.Equal(t, [2]int64{firstBefore, lastBefore}, [2]int64{firstAfter, lastAfter})

	after, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.NoError(t, sameEvents(before.Events, after.Events))
	listedAfter, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Equal(t, listed, listedAfter)
	followed, page := first.Events, first
	for page.More {
		page, err = store.live(ctx, "1234567", recordingID, page.Cursor, 4321, 100)
		require.NoError(t, err)
		followed = append(followed, page.Events...)
	}
	require.NoError(t, sameEvents(before.Events, followed))

	packed, err = store.packRecordings(ctx, 0)
	require.NoError(t, err)
	require.Zero(t, packed)
}

func TestPostgresPackingKeepsOrderAroundLaterChunks(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	events := simulatedRadar(10, 900, 6)
	ended := time.Now().Add(-packAfter - time.Hour)
	storeRadar(t, pool, recordingID, ended, events)
	_, err := pool.Exec(ctx, `DELETE FROM controller_recording_chunks WHERE recording_id=$1 AND chunk>=2`, recordingID)
	require.NoError(t, err)
	_, err = store.packRecordings(ctx, 0)
	require.NoError(t, err)
	// A plugin that recovers the session late appends behind the packed part.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	require.NoError(t, appendChunks(ctx, tx, recordingID, events[4000:], compactAfterEvents))
	require.NoError(t, tx.Commit(ctx))
	for range 2 {
		download, err := store.Download(ctx, "1234567", recordingID)
		require.NoError(t, err)
		require.NoError(t, sameEvents(events, download.Events))
		_, err = store.packRecordings(ctx, 0)
		require.NoError(t, err)
	}
	require.Equal(t, 2, countRows(t, pool, "controller_recording_chunks WHERE packed"))
	require.Zero(t, countRows(t, pool, "controller_recording_chunks WHERE NOT packed"))
}

func TestPostgresPackingLeavesADamagedRecordingAsItIs(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	old := time.Now().Add(-packAfter - 24*time.Hour)
	storeRadar(t, pool, recordingID, old, simulatedRadar(5, 900, 6))
	storeRadar(t, pool, otherRecordingID, old.Add(time.Hour), simulatedRadar(5, 100, 6))
	_, err := pool.Exec(ctx, `UPDATE controller_recording_chunks SET events='broken' WHERE recording_id=$1 AND chunk=1`, recordingID)
	require.NoError(t, err)
	packed, err := store.packRecordings(ctx, 0)
	require.ErrorContains(t, err, recordingID)
	require.Equal(t, 1, packed)
	require.Equal(t, 3, countRows(t, pool, "controller_recording_chunks WHERE NOT packed AND recording_id='"+recordingID+"'"))
	require.Equal(t, 1, countRows(t, pool, "controller_recording_chunks WHERE packed AND recording_id='"+otherRecordingID+"'"))
}

func TestPostgresPackingIncludesTheTailOfAnAbandonedRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	events := simulatedRadar(5, 100, 6)
	storeRadar(t, pool, recordingID, time.Now().Add(-packAfter-time.Hour), events)
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL,updated_at=now()-interval '31 days'`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `DELETE FROM controller_recording_chunks`)
	require.NoError(t, err)
	for _, e := range events {
		_, err = pool.Exec(ctx, `INSERT INTO controller_recording_events(recording_id,happened_at,event_type,callsign,data) VALUES($1,$2,$3,$4,$5)`, recordingID, e.Time, e.Type, e.Callsign, e.Data)
		require.NoError(t, err)
	}
	before, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	_, err = store.packRecordings(ctx, 0)
	require.NoError(t, err)
	require.Zero(t, countRows(t, pool, "controller_recording_events"))
	require.Equal(t, 1, countRows(t, pool, "controller_recording_chunks WHERE packed"))
	after, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.NoError(t, sameEvents(normalized(t, before.Events), after.Events))
}

func TestPostgresPackingLimitsAChunkAndWaitsForTheRecordingLock(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	storeRadar(t, pool, recordingID, time.Now().Add(-packAfter-time.Hour), simulatedRadar(5, 900, 6))
	chunks := countRows(t, pool, "controller_recording_chunks")
	require.Greater(t, chunks, 1)
	_, err := pool.Exec(ctx, `UPDATE controller_recording_chunks SET raw_bytes=$1`, packChunkBytes/2+1)
	require.NoError(t, err)

	// An upload, a deletion or another backend is working on the recording.
	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer blocker.Rollback(ctx)
	require.NoError(t, lockRecordingID(ctx, blocker, recordingID))
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	_, err = store.packNextChunk(short, recordingID)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	short, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, store.compactAbandonedTail(short, recordingID), context.DeadlineExceeded)
	require.NoError(t, blocker.Rollback(ctx))

	packed, err := store.packRecordings(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, chunks, packed)
}

func TestPostgresPackingIsOffUnlessEnabled(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	storeRadar(t, pool, recordingID, time.Now().Add(-packAfter-time.Hour), simulatedRadar(5, 100, 6))
	run := func(store *Store, seen func() bool) bool {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			store.RunMaintenance(ctx)
		}()
		defer func() { cancel(); <-done }()
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if seen() {
				return true
			}
		}
		return false
	}
	packed := func() bool { return countRows(t, pool, "controller_recording_chunks WHERE packed") > 0 }
	require.False(t, run(NewStore(pool), packed))
	enabled := NewStore(pool)
	enabled.SetPackOldRecordings(true)
	require.True(t, run(enabled, packed))
}
