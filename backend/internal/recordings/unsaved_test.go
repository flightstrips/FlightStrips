package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const dayMs = int64(24 * time.Hour / time.Millisecond)

func unsavedBatch(started, through int64, ended bool) Batch {
	b := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, CapturedThrough: through}
	if ended {
		b.EndedAt = &through
	}
	return b
}

func keep(t *testing.T, store *Store, id string, started, through int64, ended bool) UnsavedStatus {
	t.Helper()
	b := unsavedBatch(started, through, ended)
	require.NoError(t, b.validate(time.Now()))
	status, err := store.KeepUnsaved(context.Background(), "1234567", id, b)
	require.NoError(t, err)
	return status
}

func unsavedIDs(t *testing.T, store *Store, owner string) []string {
	t.Helper()
	sessions, err := store.UnsavedSessions(context.Background(), owner)
	require.NoError(t, err)
	ids := []string{}
	for _, s := range sessions {
		ids = append(ids, s.ID)
	}
	return ids
}

func countTombstones(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	return countRows(t, pool, "controller_recording_tombstones")
}

func TestPostgresUnsavedAPIActsOnTheCallerOnlyAndTakesNoRadar(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	body := fmt.Sprintf(`{"scope":"LIVE","controllerCallsign":"EKCH_A_APP","startedAt":%d,"capturedThrough":%d}`, now-1000, now)
	path := "/recordings/unsaved/" + recordingID
	for _, r := range [][2]string{{"GET", "/recordings/unsaved"}, {"PUT", path}, {"POST", path + "/save"}, {"DELETE", path}} {
		require.Equal(t, 401, request(t, store, r[0], r[1], "", body).Code, r)
		require.Equal(t, 403, request(t, store, r[0], r[1]+"?owner=7654321", "owner-token", body).Code, r)
	}
	for _, invalid := range []string{``, `{}`, strings.Replace(body, "LIVE", "SWEATBOX", 1), strings.Replace(body, "}", `,"events":[]}`, 1), strings.Replace(body, "}", `,"owner":"7654321"}`, 1)} {
		require.Equal(t, 400, request(t, store, "PUT", path, "owner-token", invalid).Code, invalid)
	}
	require.Equal(t, 400, request(t, store, "PUT", "/recordings/unsaved/nonsense", "owner-token", body).Code)
	require.JSONEq(t, `{"sessions":[]}`, request(t, store, "GET", "/recordings/unsaved", "owner-token", "").Body.String())
	require.Equal(t, 404, request(t, store, "POST", path+"/save", "owner-token", "").Code)
	require.Equal(t, 404, request(t, store, "DELETE", path, "owner-token", "").Code)

	response := request(t, store, "PUT", path, "owner-token", body)
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"status":"unsaved"}`, response.Body.String())
	sessions, err := store.UnsavedSessions(context.Background(), "1234567")
	require.NoError(t, err)
	require.InDelta(t, now+30*dayMs, sessions[0].ExpiresAt, 60_000)
	require.JSONEq(t, fmt.Sprintf(`{"sessions":[{"id":%q,"controllerCallsign":"EKCH_A_APP","startedAt":%d,"capturedThrough":%d,"endedAt":null,"saveRequested":false,"expiresAt":%d}]}`,
		recordingID, now-1000, now, sessions[0].ExpiresAt), request(t, store, "GET", "/recordings/unsaved", "owner-token", "").Body.String())
	require.JSONEq(t, `{"status":"save"}`, request(t, store, "POST", path+"/save", "owner-token", "").Body.String())
	require.JSONEq(t, `{"status":"save"}`, request(t, store, "PUT", path, "owner-token", body).Body.String(), "the plugin learns of the request")
	require.Equal(t, 204, request(t, store, "DELETE", path, "owner-token", "").Code)
	require.Equal(t, 204, request(t, store, "DELETE", path, "owner-token", "").Code)
	require.JSONEq(t, `{"status":"discarded"}`, request(t, store, "PUT", path, "owner-token", body).Body.String())
}

func TestPostgresUnsavedSessionsOfOthersLookUnknown(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-1000, now, false))
	const other = "7654321"
	require.Empty(t, unsavedIDs(t, store, other))
	_, err := store.SaveUnsaved(ctx, other, recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.ErrorIs(t, store.DiscardUnsaved(ctx, other, recordingID), pgx.ErrNoRows)
	_, err = store.KeepUnsaved(ctx, other, recordingID, unsavedBatch(now-1000, now, true))
	require.ErrorIs(t, err, pgx.ErrNoRows)
	sessions, err := store.UnsavedSessions(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Nil(t, sessions[0].EndedAt)
	require.False(t, sessions[0].SaveRequested)
	// Neither the library nor shared access shows it.
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Empty(t, list)
	_, err = store.Download(ctx, "1234567", recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	// Once it is a recording, or discarded, it stays unknown to others.
	upload(t, store, recordingID, 0, now-1000, false)
	_, err = store.KeepUnsaved(ctx, other, recordingID, unsavedBatch(now-1000, now, false))
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.ErrorIs(t, store.DiscardUnsaved(ctx, other, recordingID), pgx.ErrNoRows)
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.ErrorIs(t, store.DiscardUnsaved(ctx, other, recordingID), pgx.ErrNoRows)
}

func TestPostgresNobodyTakesOverAnotherControllersUnsavedSession(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	const other = "7654321"
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-1000, now, false))
	batch := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: now - 1000, CapturedThrough: now}
	require.ErrorIs(t, store.Append(ctx, other, recordingID, 0, batch), pgx.ErrNoRows)
	require.ErrorIs(t, store.Import(ctx, other, recordingID, historicalImport()), pgx.ErrNoRows)
	// Nor by leaving a tombstone while their own recording is off.
	_, err := store.SetSetting(ctx, other, false)
	require.NoError(t, err)
	require.ErrorIs(t, store.Append(ctx, other, recordingID, 0, batch), pgx.ErrNoRows)
	_, err = store.DiscardUpload(ctx, other, recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	_, err = store.KeepUnsaved(ctx, other, recordingID, unsavedBatch(now-1000, now, false))
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.Zero(t, countRows(t, pool, "controller_recording_tombstones"))
	// Its owner can still save it.
	upload(t, store, recordingID, 0, now-1000, false)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, list, 1)
}

type uploadedIDs struct {
	Archive
	ids []string
}

func (s *uploadedIDs) DiscardUpload(_ context.Context, _, id string) (bool, error) {
	s.ids = append(s.ids, id)
	return false, nil
}

func (s *uploadedIDs) Append(_ context.Context, _, id string, _ int64, _ Batch) error {
	s.ids = append(s.ids, id)
	return nil
}

// Another spelling of an id would take another lock.
func TestUploadsUseOneSpellingOfTheUnsavedSessionsID(t *testing.T) {
	now := time.Now().UnixMilli()
	raw, err := json.Marshal(Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: now - 1000, CapturedThrough: now})
	require.NoError(t, err)
	const id = "abcdefab-cdef-4abc-8def-abcdefabcdef"
	store := &uploadedIDs{}
	response := accessRequest(t, store, "PUT", "/recordings/"+strings.ToUpper(id)+"/batches/0", "1234567", string(raw))
	require.Equal(t, 204, response.Code, response.Body.String())
	require.Equal(t, []string{id, id}, store.ids)
}

func TestPostgresSessionSavedWeeksLaterReplaysItsBoard(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().UnixMilli() - 29*dayMs
	ended := started + 10_000
	publish(t, pool, started+1, "board_snapshot", "CHUNKED", viewerA, viewerB)
	require.Equal(t, 2, compactAll(t, store, 2))
	publish(t, pool, started+2, "strip_update", "JOURNALED", viewerA)
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, ended, true))
	require.Equal(t, 1, dropUncovered(t, store), "only the controller without a session loses theirs")
	_, err := store.expireUnsaved(ctx)
	require.NoError(t, err)

	status, err := store.SaveUnsaved(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, StatusSave, status)
	require.Equal(t, StatusSave, keep(t, store, recordingID, started, ended, true))
	upload(t, store, recordingID, 0, started, false)
	require.Empty(t, unsavedIDs(t, store, "1234567"))
	require.Equal(t, StatusSaved, keep(t, store, recordingID, started, ended, true))
	status, err = store.SaveUnsaved(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, StatusSaved, status)
	// The backlog is only partly uploaded when the cleanup runs.
	require.Zero(t, dropUncovered(t, store))
	upload(t, store, recordingID, 1, started, true)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"CHUNKED", "JOURNALED"}, labels(download.Events))
	require.Len(t, download.Events, 4)
}

func TestPostgresUnsavedSessionGetsItsOpeningAndPeriodicBoards(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	session := liveSession(t, pool)
	boards := func() int {
		return countRows(t, pool, "controller_activity_journal WHERE data->>'type'='board_snapshot'")
	}
	started := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started, false))
	require.Equal(t, 1, boards())
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started+1, false))
	require.Equal(t, 1, boards(), "only the first registration stores a board")
	require.NoError(t, store.RecordAccepted(ctx, session, fe.SetHeadingEvent{Callsign: "SAS123", Heading: 220}))
	require.NoError(t, store.RecordPeriodicSnapshots(ctx))
	require.Equal(t, 2, boards())
	time.Sleep(2 * time.Millisecond)
	ended := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, ended, true))
	require.NoError(t, store.RecordPeriodicSnapshots(ctx))
	require.Equal(t, 2, boards(), "an ended session gets no more")

	b := unsavedBatch(started, ended, true)
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 0, b))
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 3)
	require.Contains(t, string(download.Events[0].Data), "board_snapshot")
}

func TestPostgresFailedOpeningBoardLeavesNoSession(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	liveSession(t, pool)
	store.SetSnapshotProvider(func(context.Context, SnapshotRequest) (fe.InitialEvent, []fe.OutgoingMessage, error) {
		return fe.InitialEvent{}, nil, errors.New("snapshot unavailable")
	})
	now := time.Now().UnixMilli()
	_, err := store.KeepUnsaved(context.Background(), "1234567", recordingID, unsavedBatch(now, now, false))
	require.Error(t, err)
	require.Empty(t, unsavedIDs(t, store, "1234567"))
	store.SetSnapshotProvider(sampleSnapshot)
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now, now, false))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresDiscardingRemovesActivityNoOtherSessionNeeds(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().UnixMilli() - 3*dayMs
	ended := started + 100
	const third = "33333333-3333-4333-8333-333333333333"
	// Overlaps a recording from 50 and another unsaved session from 80 on.
	storeRecording(t, pool, otherRecordingID, "1234567", "EKCH_A_APP", started+50, started+60)
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, ended, true))
	require.Equal(t, StatusUnsaved, keep(t, store, third, started+80, started+90, false))
	for _, at := range []int64{10, 55, 85, 99} {
		publish(t, pool, started+at, "strip_update", fmt.Sprintf("C%d", at), viewerA, viewerB)
	}
	require.Equal(t, 8, compactAll(t, store, 8))
	for _, at := range []int64{11, 56, 86, 98} {
		publish(t, pool, started+at, "strip_update", fmt.Sprintf("J%d", at), viewerA)
	}
	require.NoError(t, store.DiscardUnsaved(ctx, "1234567", recordingID))
	// An unsaved session without an end keeps what follows it.
	require.Equal(t, []string{"J56", "J86", "J98"}, journalLabels(t, pool, "1234567"))
	require.Equal(t, 3, countRows(t, pool, "controller_activity_chunk_viewers v, unnest(v.offsets) o WHERE owner_cid='1234567'"))
	require.Equal(t, 4, countRows(t, pool, "controller_activity_chunk_viewers v, unnest(v.offsets) o WHERE owner_cid='7654321'"))

	// What the plugin still sends does not bring it back.
	upload(t, store, recordingID, 0, started, false)
	require.Equal(t, StatusDiscarded, keep(t, store, recordingID, started, ended, true))
	_, err := store.SaveUnsaved(ctx, "1234567", recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
	require.Equal(t, []string{third}, unsavedIDs(t, store, "1234567"))
}

func TestPostgresDiscardingARunningSessionCoversActivityAheadOfIt(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-5000, now-4000, false))
	publish(t, pool, now-10, "strip_update", "AHEAD", viewerA)
	require.NoError(t, store.DiscardUnsaved(context.Background(), "1234567", recordingID))
	require.Empty(t, journalLabels(t, pool, "1234567"))
}

func TestPostgresDiscardingKeepsARecordingWhoseUploadsAreBehind(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	const hour = int64(time.Hour / time.Millisecond)
	const older = "33333333-3333-4333-8333-333333333333"
	// Two sessions crashed without an end, then one whose backlog is uploading.
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-5*hour, now-4*hour, false))
	upload(t, store, older, 0, now-5*hour, false)
	require.Equal(t, StatusUnsaved, keep(t, store, otherRecordingID, now-3*hour, now, true))
	upload(t, store, otherRecordingID, 0, now-3*hour, false)
	publish(t, pool, now-hour-1, "strip_update", "CHUNKED", viewerA)
	require.Equal(t, 1, compactAll(t, &Store{pool: pool, now: func() time.Time { return time.Now().Add(10 * time.Hour) }}, 1))
	publish(t, pool, now-hour, "strip_update", "JOURNALED", viewerA)
	require.NoError(t, store.DiscardUnsaved(ctx, "1234567", recordingID))
	require.NoError(t, store.Delete(ctx, "1234567", older))
	end := unsavedBatch(now-3*hour, now, true)
	require.NoError(t, store.Append(ctx, "1234567", otherRecordingID, 1, end))
	download, err := store.Download(ctx, "1234567", otherRecordingID)
	require.NoError(t, err)
	require.Equal(t, []string{"CHUNKED", "JOURNALED"}, labels(download.Events))
}

func TestPostgresAnEarlierCrashedSessionDoesNotKeepActivityOfLaterOnes(t *testing.T) {
	const hour, third = int64(time.Hour / time.Millisecond), "33333333-3333-4333-8333-333333333333"
	for _, crashedRecording := range []bool{true, false} {
		t.Run(fmt.Sprintf("recording=%t", crashedRecording), func(t *testing.T) {
			pool, _ := testdata.SetupTestDB(t)
			ctx := context.Background()
			store := NewStore(pool)
			now := time.Now().UnixMilli()
			if crashedRecording {
				upload(t, store, recordingID, 0, now-30*hour, false)
			} else {
				require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-30*hour, now-30*hour+5, false))
			}
			storeRecording(t, pool, otherRecordingID, "1234567", "EKCH_A_APP", now-10*hour, now-8*hour)
			require.Equal(t, StatusUnsaved, keep(t, store, third, now-6*hour, now-5*hour, true))
			publish(t, pool, now-30*hour+1, "strip_update", "CRASHED", viewerA)
			publish(t, pool, now-9*hour, "strip_update", "DELETED", viewerA)
			publish(t, pool, now-6*hour+1, "strip_update", "DISCARDED", viewerA)
			// The two oldest are compacted, so both places are covered.
			require.Equal(t, 2, compactAll(t, store, 2))
			publish(t, pool, now-9*hour+1, "strip_update", "DELETED", viewerA)
			require.NoError(t, store.Delete(ctx, "1234567", otherRecordingID))
			require.NoError(t, store.DiscardUnsaved(ctx, "1234567", third))
			require.Empty(t, journalLabels(t, pool, "1234567"))
			require.Equal(t, 1, countRows(t, pool, "controller_activity_chunk_viewers v, unnest(v.offsets) o"))
		})
	}
}

func TestPostgresTurningOffWaitsForCompactionOnlyToRemoveActivity(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	compaction, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer compaction.Rollback(ctx)
	require.NoError(t, lockJournalChunks(ctx, compaction))
	turnOff := func() error {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, err := store.SetSetting(ctx, "1234567", false)
		return err
	}
	now := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-1000, now, false))
	require.Error(t, turnOff())
	require.Equal(t, []string{recordingID}, unsavedIDs(t, store, "1234567"))
	require.NoError(t, compaction.Rollback(ctx))
	require.NoError(t, turnOff())
	require.Empty(t, unsavedIDs(t, store, "1234567"))

	setRecording(t, store, true)
	compaction, err = pool.Begin(ctx)
	require.NoError(t, err)
	defer compaction.Rollback(ctx)
	require.NoError(t, lockJournalChunks(ctx, compaction))
	require.NoError(t, turnOff(), "nothing to remove")
}

func TestPostgresDiscardingACrashedSessionStopsAtTheLongestOne(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-20*dayMs, now-20*dayMs+10, false))
	upload(t, store, otherRecordingID, 0, now-10*dayMs, false)
	for _, at := range []int64{now - 20*dayMs + 11, now - 10*dayMs + 11} {
		publish(t, pool, at, "strip_update", "CRASHED", viewerA)
	}
	// Today's session has not been registered yet.
	publish(t, pool, now-60_000, "strip_update", "TODAY", viewerA)
	require.NoError(t, store.DiscardUnsaved(ctx, "1234567", recordingID))
	require.NoError(t, store.Delete(ctx, "1234567", otherRecordingID))
	require.Equal(t, []string{"TODAY"}, journalLabels(t, pool, "1234567"))
}

func TestPostgresASaveRequestOutlastsTheExpiry(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	ended := now.UnixMilli() - 29*dayMs
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, ended-1000, ended, true))
	_, err := store.SaveUnsaved(ctx, "1234567", recordingID)
	require.NoError(t, err)
	sessions, err := store.UnsavedSessions(ctx, "1234567")
	require.NoError(t, err)
	require.True(t, sessions[0].SaveRequested)
	require.InDelta(t, now.UnixMilli()+30*dayMs, sessions[0].ExpiresAt, 60_000)
	now = now.Add(29 * 24 * time.Hour)
	removed, err := store.expireUnsaved(ctx)
	require.NoError(t, err)
	require.Zero(t, removed)
	now = now.Add(25 * time.Hour)
	removed, err = store.expireUnsaved(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
}

func TestPostgresASavedSessionCannotBeDiscarded(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-1000, now, false))
	upload(t, store, recordingID, 0, now-1000, false)
	require.ErrorIs(t, store.DiscardUnsaved(context.Background(), "1234567", recordingID), ErrAlreadySaved)
	require.Equal(t, 409, request(t, store, "DELETE", "/recordings/unsaved/"+recordingID, "owner-token", "").Code)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
	require.Zero(t, countTombstones(t, pool))
}

func TestPostgresDeletingARecordingKeepsActivityOfAnUnsavedSession(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	// A crashed recording without an end counts as running until now.
	upload(t, store, otherRecordingID, 0, now-60_000, false)
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-30_000, now, false))
	publish(t, pool, now-40_000, "strip_update", "CRASHED", viewerA)
	publish(t, pool, now-20_000, "strip_update", "UNSAVED", viewerA)
	require.NoError(t, store.Delete(ctx, "1234567", otherRecordingID))
	require.Equal(t, []string{"UNSAVED"}, journalLabels(t, pool, "1234567"))
}

func TestPostgresUnsavedSessionsExpireThirtyDaysAfterTheirEnd(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now()
	store.now = func() time.Time { return now }
	limit := now.UnixMilli() - 30*dayMs
	const crashed, quiet = "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, limit-dayMs, limit-1, true))
	require.Equal(t, StatusUnsaved, keep(t, store, otherRecordingID, limit-dayMs/2, limit, true))
	// Without an end, both its checkpoint and its last contact must be old.
	require.Equal(t, StatusUnsaved, keep(t, store, crashed, limit-2*dayMs, limit-dayMs-1, false))
	require.Equal(t, StatusUnsaved, keep(t, store, quiet, limit-2*dayMs, limit-dayMs-1, false))
	_, err := pool.Exec(ctx, `UPDATE controller_unsaved_sessions SET updated_at=$2 WHERE id=$1`, crashed, now.Add(-31*24*time.Hour))
	require.NoError(t, err)
	publish(t, pool, limit-dayMs+1, "strip_update", "QUIET", viewerA)
	publish(t, pool, limit-1, "strip_update", "KEPT", viewerA)
	publish(t, pool, limit-dayMs*3, "strip_update", "OLDER", viewerA)

	removed, err := store.expireUnsaved(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, removed)
	require.ElementsMatch(t, []string{otherRecordingID, quiet}, unsavedIDs(t, store, "1234567"))
	require.ElementsMatch(t, []string{"OLDER", "KEPT"}, journalLabels(t, pool, "1234567"), "activity another session needs stays")
	sessions, err := store.UnsavedSessions(ctx, "1234567")
	require.NoError(t, err)
	for _, s := range sessions {
		require.GreaterOrEqual(t, s.ExpiresAt, now.UnixMilli(), "what is still kept is not listed as expired")
	}
	require.Equal(t, StatusDiscarded, keep(t, store, recordingID, limit-dayMs, limit-1, true))
	require.Equal(t, 1, dropUncovered(t, store))
	now = now.Add(time.Second)
	_, err = pool.Exec(ctx, `UPDATE controller_unsaved_sessions SET updated_at=$1`, now.Add(-31*24*time.Hour))
	require.NoError(t, err)
	removed, err = store.expireUnsaved(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, removed)
	require.Zero(t, countRows(t, pool, "controller_activity_journal"))
}

func TestPostgresAnUploadingSessionKeepsItsActivityWhenALaterOneGoes(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().UnixMilli() - 10_000
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started+1000, true))
	require.Equal(t, StatusUnsaved, keep(t, store, otherRecordingID, started+500, started+2000, true))
	// Compacted and journaled activity are removed by separate queries.
	publish(t, pool, started+750, "strip_update", "BOTH", viewerA)
	publish(t, pool, started+1500, "strip_update", "LATER", viewerA)
	require.Equal(t, 2, compactAll(t, &Store{pool: pool, now: func() time.Time { return time.Now().Add(10 * time.Hour) }}, 2))
	publish(t, pool, started+751, "strip_update", "BOTH", viewerA)
	publish(t, pool, started+1501, "strip_update", "LATER", viewerA)
	// Only the first batch has arrived: the checkpoint is far behind the end.
	upload(t, store, recordingID, 0, started, false)
	require.NoError(t, store.DiscardUnsaved(ctx, "1234567", otherRecordingID))
	require.Equal(t, []string{"BOTH"}, journalLabels(t, pool, "1234567"))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunk_viewers v, unnest(v.offsets) o"))
	require.Equal(t, 1, countRows(t, pool, "controller_activity_chunk_viewers v, unnest(v.offsets) o WHERE v.first_at+o<"+fmt.Sprint(started+1000)))
}

func TestPostgresExpiryRemovesActivityDespiteAnEarlierCrashedRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	const hour = int64(time.Hour / time.Millisecond)
	started := time.Now().UnixMilli() - 32*dayMs
	upload(t, store, otherRecordingID, 0, started, false)
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started+2*hour, started+4*hour, true))
	publish(t, pool, started+1, "strip_update", "CRASHED", viewerA)
	publish(t, pool, started+3*hour, "strip_update", "EXPIRED", viewerA)
	removed, err := store.expireUnsaved(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Equal(t, []string{"CRASHED"}, journalLabels(t, pool, "1234567"))
}

func TestPostgresNothingIsKeptUnsavedWhileRecordingIsOff(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	liveSession(t, pool)
	now := time.Now().UnixMilli()
	const third, fourth = "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, now-1000, now, false))
	require.Equal(t, StatusUnsaved, keep(t, store, otherRecordingID, now-20*dayMs, now-20*dayMs+10, true))
	others := unsavedBatch(now-1000, now, false)
	others.ControllerCallsign = "EKCH_DEL"
	_, err := store.KeepUnsaved(ctx, "7654321", fourth, others)
	require.NoError(t, err)
	publish(t, pool, now-20*dayMs+5, "strip_update", "ENDED", viewerA)
	publish(t, pool, now-500, "strip_update", "RUNNING", viewerA)
	stored := countRows(t, pool, "controller_activity_journal WHERE owner_cid='7654321'")
	require.Positive(t, stored)

	setRecording(t, store, false)
	require.Zero(t, countRows(t, pool, "controller_activity_journal WHERE owner_cid='1234567'"), "what was kept for them goes at once")
	require.Empty(t, unsavedIDs(t, store, "1234567"))
	require.Equal(t, []string{fourth}, unsavedIDs(t, store, "7654321"))
	require.Equal(t, StatusDiscarded, keep(t, store, recordingID, now-1000, now, false))
	require.Equal(t, StatusDiscarded, keep(t, store, third, now, now, false))
	require.Empty(t, unsavedIDs(t, store, "1234567"))
	require.Equal(t, stored, countRows(t, pool, "controller_activity_journal"))
	// A session from before recording was turned back on stays out.
	time.Sleep(5 * time.Millisecond)
	setRecording(t, store, true)
	require.Equal(t, StatusDiscarded, keep(t, store, third, now, now, false))
	require.Equal(t, StatusDiscarded, keep(t, store, "55555555-5555-4555-8555-555555555555", now, now, false))
	time.Sleep(5 * time.Millisecond)
	now = time.Now().UnixMilli()
	require.Equal(t, StatusUnsaved, keep(t, store, "66666666-6666-4666-8666-666666666666", now, now, false))
}

func TestPostgresAnUnsavedSessionKeepsItsIdentityAndEnd(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().UnixMilli() - 10_000
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started+500, false))
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started+300, false), "an old checkpoint arrives late")
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started+400, true), "recovery ends it at an older checkpoint")
	require.Equal(t, StatusUnsaved, keep(t, store, recordingID, started, started+900, false))
	sessions, err := store.UnsavedSessions(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, started+500, *sessions[0].EndedAt)
	require.Equal(t, started+500+30*dayMs, sessions[0].ExpiresAt)
	_, err = store.KeepUnsaved(ctx, "1234567", recordingID, unsavedBatch(started+1, started+900, false))
	require.ErrorIs(t, err, ErrConflict)
	other := unsavedBatch(started, started+900, false)
	other.ControllerCallsign = "EKCH_B_APP"
	_, err = store.KeepUnsaved(ctx, "1234567", recordingID, other)
	require.ErrorIs(t, err, ErrConflict)
}

// Saving, discarding, registering and uploading the same session at once must
// end with either a recording or a discarded session, never both or neither.
func TestPostgresSavingAndDiscardingAtOnceLeaveOneOutcome(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store, replica := NewStore(pool), NewStore(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	now := time.Now().UnixMilli()
	saved := 0
	for i := range 20 {
		id := fmt.Sprintf("88888888-8888-4888-8888-8888888888%02d", i)
		require.Equal(t, StatusUnsaved, keep(t, store, id, now-1000, now, false))
		failures := make(chan error, 4)
		go func() { failures <- store.Append(ctx, "1234567", id, 0, unsavedBatch(now-1000, now, false)) }()
		go func() {
			if err := replica.DiscardUnsaved(ctx, "1234567", id); !errors.Is(err, ErrAlreadySaved) {
				failures <- err
				return
			}
			failures <- nil
		}()
		go func() {
			_, err := store.KeepUnsaved(ctx, "1234567", id, unsavedBatch(now-1000, now+1, false))
			failures <- err
		}()
		go func() {
			if _, err := replica.SaveUnsaved(ctx, "1234567", id); !errors.Is(err, pgx.ErrNoRows) {
				failures <- err
				return
			}
			failures <- nil
		}()
		for range 4 {
			require.NoError(t, <-failures)
		}
		recordings := countRows(t, pool, "controller_recordings WHERE id='"+id+"'")
		require.Equal(t, 1, recordings+countRows(t, pool, "controller_recording_tombstones WHERE id='"+id+"'"))
		saved += recordings
	}
	require.Empty(t, unsavedIDs(t, store, "1234567"))
	t.Logf("%d of 20 saved", saved)
}
