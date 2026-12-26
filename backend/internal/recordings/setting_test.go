package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func (s *settingStub) Setting(_ context.Context, owner string) (Setting, error) {
	s.owner = owner
	s.calls++
	return Setting{Enabled: true}, nil
}
func (s *settingStub) SetSetting(_ context.Context, owner string, enabled bool) (Setting, error) {
	s.owner, s.set = owner, append(s.set, enabled)
	at := int64(5)
	return Setting{Enabled: enabled, ChangedAt: &at}, nil
}

type settingStub struct {
	archiveStub
	set []bool
}

func TestAPISettingActsOnTheCallerOnly(t *testing.T) {
	store := &settingStub{}
	require.Equal(t, 401, request(t, store, "GET", "/recordings/setting", "", "").Code)
	require.Equal(t, 401, request(t, store, "PUT", "/recordings/setting", "", `{"enabled":false}`).Code)
	require.Equal(t, 403, request(t, store, "GET", "/recordings/setting?owner=7654321", "owner-token", "").Code)
	require.Equal(t, 403, request(t, store, "PUT", "/recordings/setting?owner=7654321", "owner-token", `{"enabled":false}`).Code)
	for _, body := range []string{``, `{}`, `{"enabled":null}`, `{"enabled":"false"}`, `{"enabled":false,"cid":"7654321"}`} {
		require.Equal(t, 400, request(t, store, "PUT", "/recordings/setting", "owner-token", body).Code, body)
	}
	require.Zero(t, store.calls)
	require.Empty(t, store.set)
	response := request(t, store, "GET", "/recordings/setting", "owner-token", "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"enabled":true,"changedAt":null}`, response.Body.String())
	response = request(t, store, "PUT", "/recordings/setting", "owner-token", `{"enabled":false}`)
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"enabled":false,"changedAt":5}`, response.Body.String())
	require.Equal(t, "1234567", store.owner)
	require.Equal(t, []bool{false}, store.set)
}

// liveSession puts both test controllers online at EKCH.
func liveSession(t *testing.T, pool *pgxpool.Pool) (session int32) {
	t.Helper()
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO airports(name) VALUES('EKCH') ON CONFLICT DO NOTHING`)
	require.NoError(t, err)
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO sessions(name,airport) VALUES('LIVE','EKCH') RETURNING id`).Scan(&session))
	_, err = pool.Exec(ctx, `INSERT INTO controllers(session,callsign,position,cid,observer,last_seen_euroscope)
        VALUES($1,'EKCH_A_APP','118.100','1234567',false,now()),($1,'EKCH_DEL','121.900','7654321',false,now())`, session)
	require.NoError(t, err)
	return session
}

func setRecording(t *testing.T, store *Store, enabled bool) Setting {
	t.Helper()
	setting, err := store.SetSetting(context.Background(), "1234567", enabled)
	require.NoError(t, err)
	require.Equal(t, enabled, setting.Enabled)
	return setting
}

func upload(t *testing.T, store *Store, id string, sequence, started int64, ended bool) {
	t.Helper()
	at := started + sequence*10
	batch := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, CapturedThrough: at + 5,
		Events: []Event{{Time: at, Type: "disconnect", Callsign: fmt.Sprintf("SAS%d", sequence), Data: json.RawMessage(`{}`)}}}
	if ended {
		batch.EndedAt = &batch.CapturedThrough
	}
	require.NoError(t, batch.validate(time.Now()))
	require.NoError(t, store.Append(context.Background(), "1234567", id, sequence, batch))
}

func TestPostgresSettingIsOnUntilChangedAndSurvivesRestart(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	require.Equal(t, Setting{Enabled: true}, setRecording(t, store, true), "confirming the default is no change")
	off := setRecording(t, store, false)
	require.NotNil(t, off.ChangedAt)
	time.Sleep(5 * time.Millisecond)
	require.Equal(t, off, setRecording(t, store, false), "repeating a choice keeps its time")
	restarted := NewStore(pool)
	setting, err := restarted.Setting(context.Background(), "1234567")
	require.NoError(t, err)
	require.Equal(t, off, setting)
	setting, err = restarted.Setting(context.Background(), "7654321")
	require.NoError(t, err)
	require.Equal(t, Setting{Enabled: true}, setting)
	require.Greater(t, *setRecording(t, store, true).ChangedAt, *off.ChangedAt)
}

func TestPostgresNoActivityIsStoredWhileRecordingIsOff(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	session := liveSession(t, pool)
	stored := func() (a, b int) {
		return countRows(t, pool, "controller_activity_journal WHERE owner_cid='1234567'"), countRows(t, pool, "controller_activity_journal WHERE owner_cid='7654321'")
	}
	now := time.Now().UnixMilli()
	upload(t, store, recordingID, 0, now-1000, false)
	_, err := pool.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through) VALUES($1,'7654321','n','EKCH_DEL',$2,$2)`, otherRecordingID, now)
	require.NoError(t, err)
	everything := func() {
		t.Helper()
		require.NoError(t, store.RecordAccepted(ctx, session, fe.SetHeadingEvent{Callsign: "SAS123", Heading: 220}))
		require.NoError(t, store.RecordAccepted(ctx, session, fe.ControllerOnlineEvent{Controller: fe.Controller{Callsign: "EKCH_A_APP"}}))
		require.NoError(t, store.RecordBoardAdmission(ctx, session, ""))
		require.NoError(t, store.RecordPeriodicSnapshots(ctx))
	}
	beforeA, beforeB := stored()
	everything()
	onA, onB := stored()
	require.Greater(t, onA, beforeA)
	require.Greater(t, onB, beforeB)

	setRecording(t, store, false)
	everything()
	offA, offB := stored()
	require.Equal(t, onA, offA)
	require.Greater(t, offB, onB)
	// A board built before the change does not slip in after it, nor does
	// activity accepted before recording was turned back on.
	r := SnapshotRequest{SessionID: session, Callsign: "EKCH_A_APP", UserCID: "1234567"}
	require.NoError(t, store.journalBoard(ctx, r, Event{Time: time.Now().UnixMilli(), Data: json.RawMessage(`{}`)}))
	event, ok := OperationalEvent(fe.SetHeadingEvent{Callsign: "SAS123", Heading: 220}, time.Now().Add(-time.Second))
	require.True(t, ok)
	setRecording(t, store, true)
	require.NoError(t, store.recordOperational(ctx, session, fe.SetHeading, event))
	offA, _ = stored()
	require.Equal(t, onA, offA)

	time.Sleep(10 * time.Millisecond)
	require.NoError(t, store.RecordAccepted(ctx, session, fe.SetHeadingEvent{Callsign: "SAS123", Heading: 230}))
	againA, _ := stored()
	require.Equal(t, onA+1, againA)
}

func TestPostgresTurningOffEndsTheRecordingAndDiscardsTheRest(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	upload(t, store, recordingID, 0, now-1000, false)
	upload(t, store, recordingID, 1, now-1000, false)
	page, err := store.Live(ctx, "1234567", recordingID, "")
	require.NoError(t, err)
	require.Len(t, page.Events, 2)
	other := "33333333-3333-4333-8333-333333333333"
	_, err = pool.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through) VALUES($1,'7654321','n','EKCH_DEL',$2,$2)`, otherRecordingID, now)
	require.NoError(t, err)

	setRecording(t, store, false)
	before, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, before.Events, 2)
	require.Equal(t, now-1000+15, *before.EndedAt)
	page, err = store.Live(ctx, "1234567", recordingID, page.Cursor)
	require.NoError(t, err)
	require.NotNil(t, page.EndedAt)
	require.Empty(t, page.Events)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Equal(t, "complete", list[0].Status)

	// An older plugin goes on: later batches, a retry, a gap and its end.
	for _, sequence := range []int64{1, 2, 7} {
		upload(t, store, recordingID, sequence, now-1000, sequence == 7)
	}
	// It reconnects, and recovers a session that never reached the server.
	upload(t, store, other, 0, now-100, false)
	upload(t, store, "44444444-4444-4444-8444-444444444444", 3, now-900, true)
	after, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings WHERE owner_cid='1234567'"))
	require.Equal(t, 1, countRows(t, pool, "controller_recordings WHERE owner_cid='7654321' AND ended_at IS NULL"))
	require.Zero(t, countRows(t, pool, "controller_recording_events"))

	// Turned back on, what began before that stays out and a new session is saved.
	time.Sleep(10 * time.Millisecond)
	setRecording(t, store, true)
	upload(t, store, recordingID, 8, now-1000, false)
	upload(t, store, other, 1, now-100, false)
	upload(t, store, "55555555-5555-4555-8555-555555555555", 0, now, true)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings WHERE owner_cid='1234567'"))
	time.Sleep(10 * time.Millisecond)
	upload(t, store, "66666666-6666-4666-8666-666666666666", 0, time.Now().UnixMilli(), false)
	require.Equal(t, 2, countRows(t, pool, "controller_recordings WHERE owner_cid='1234567'"))
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.Equal(t, 1, countRows(t, pool, "controller_recordings WHERE owner_cid='1234567'"))
}

func TestPostgresOffStillAcceptsRetriesOfEndedRecordingsAndUploadedLogs(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-time.Minute).UnixMilli()
	upload(t, store, recordingID, 0, started, true)
	setRecording(t, store, false)
	// The answer to the last batch was lost, so the plugin sends it again.
	upload(t, store, recordingID, 0, started, true)
	require.Zero(t, countRows(t, pool, "controller_recording_tombstones"))
	require.NoError(t, store.Import(ctx, "1234567", otherRecordingID, historicalImport()))
	require.Equal(t, 2, countRows(t, pool, "controller_recordings"))
	// Another controller's id stays unknown and is not taken over.
	require.Error(t, store.Append(ctx, "7654321", recordingID, 0, validBatch()))
	_, err := store.SetSetting(ctx, "7654321", false)
	require.NoError(t, err)
	require.Error(t, store.Append(ctx, "7654321", recordingID, 0, validBatch()))
	require.Zero(t, countRows(t, pool, "controller_recording_tombstones"))
}

func TestPostgresTurningOffWhileBatchesArriveLeavesNothingOpen(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	started := time.Now().UnixMilli()
	failures := make(chan error, 8)
	for i := range 8 {
		go func() {
			id := fmt.Sprintf("77777777-7777-4777-8777-77777777777%d", i)
			for sequence := range int64(20) {
				batch := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, CapturedThrough: started + sequence}
				if err := store.Append(ctx, "1234567", id, sequence, batch); err != nil {
					failures <- err
					return
				}
			}
			failures <- nil
		}()
	}
	_, err := store.SetSetting(ctx, "1234567", false)
	require.NoError(t, err)
	stopped := countRows(t, pool, "controller_recording_batches")
	for range 8 {
		require.NoError(t, <-failures)
	}
	require.Equal(t, stopped, countRows(t, pool, "controller_recording_batches"))
	require.Zero(t, countRows(t, pool, "controller_recordings WHERE ended_at IS NULL"))
}

func TestPostgresOffDiscardsUploadsThatWouldBeRefused(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	put := func(id, body string) int {
		t.Helper()
		return request(t, store, "PUT", "/recordings/"+id+"/batches/0", "owner-token", body).Code
	}
	batch := func(started time.Time, callsign string) string {
		at := started.UnixMilli()
		return fmt.Sprintf(`{"scope":"LIVE","startedAt":%d,"capturedThrough":%d,"controllerCallsign":"EKCH_A_APP","events":[{"time":%d,"type":"disconnect","callsign":%q,"data":{}}]}`, at, at, at, callsign)
	}
	const second = "33333333-3333-4333-8333-333333333333"
	ahead := batch(time.Now().Add(5*time.Minute+time.Second), "SAS1")
	require.Equal(t, 400, put(recordingID, ahead))
	setRecording(t, store, false)
	// A computer clock far ahead, and an event the server never accepts.
	require.Equal(t, 204, put(recordingID, ahead))
	require.Equal(t, 204, put(second, batch(time.Now(), "NOT A CALLSIGN")))
	setRecording(t, store, true)
	time.Sleep(1500 * time.Millisecond)
	// By now its stamp is acceptable and later than the change.
	require.Equal(t, 204, put(recordingID, ahead))
	require.Equal(t, 204, put(second, batch(time.Now(), "SAS1")))
	require.Zero(t, countRows(t, pool, "controller_recordings"))
	require.Equal(t, 204, put(otherRecordingID, batch(time.Now(), "SAS1")))
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
}

func TestPostgresTurningOffKeepsACrashedSessionInterrupted(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	now := time.Now().UnixMilli()
	upload(t, store, recordingID, 0, now-3600_000, false)
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET updated_at=now()-interval '1 hour'`)
	require.NoError(t, err)
	upload(t, store, otherRecordingID, 0, now, false)
	setRecording(t, store, false)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "complete", list[0].Status)
	require.Equal(t, "interrupted", list[1].Status)
}

func TestPostgresASessionStartingWhenRecordingIsTurnedOnIsSaved(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	setRecording(t, store, false)
	on := setRecording(t, store, true)
	upload(t, store, recordingID, 0, *on.ChangedAt-1, false)
	upload(t, store, otherRecordingID, 0, *on.ChangedAt, false)
	require.Equal(t, 1, countRows(t, pool, "controller_recordings"))
	require.Equal(t, 1, countRows(t, pool, "controller_recordings WHERE id='"+otherRecordingID+"'"))
}
