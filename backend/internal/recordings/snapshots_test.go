package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func sampleSnapshot(_ context.Context, request SnapshotRequest) (fe.InitialEvent, []fe.OutgoingMessage, error) {
	me := fe.Controller{Callsign: request.Callsign, Position: request.Position, Identifier: "APP"}
	return fe.InitialEvent{
		SessionID: request.SessionID, Airport: request.Airport, Callsign: request.Callsign, Me: me, Layout: "CLX",
		Definition:  &fe.BoardDefinition{DefinitionRevision: "recorded-config", View: "ekch", Actions: []string{"strip.move"}, Capabilities: fe.BoardCapabilities{CDM: true}},
		Contsollers: []fe.Controller{me}, Strips: []fe.Strip{{Callsign: "SAS123", Stand: "A18"}},
		RunwaySetup: fe.RunwayConfiguration{Departure: []string{"22R"}, Arrival: []string{"22L"}},
		LocalIP:     "PRIVATE_IP", OwnPluginReady: true, Capabilities: fe.FrontendCapabilities{AMANFMP: true},
	}, []fe.OutgoingMessage{fe.AtisUpdateEvent{Metar: "EKCH 141200Z 22010KT 9999 SCT030 05/02 Q1013", ArrAtisCode: "A", DepAtisCode: "B"}}, nil
}

func TestFullBoardSnapshotRetainsRenderingAndRemovesAuthority(t *testing.T) {
	store := NewStore(nil)
	store.SetSnapshotProvider(sampleSnapshot)
	before := time.Now().UnixMilli()
	event, err := store.captureBoard(context.Background(), SnapshotRequest{SessionID: 42, Position: "118.100", Airport: "EKCH", Callsign: "EKCH_DEL", UserCID: "1234567"})
	require.NoError(t, err)
	require.GreaterOrEqual(t, event.Time, before)
	require.LessOrEqual(t, event.Time, time.Now().UnixMilli())
	var data map[string]any
	require.NoError(t, json.Unmarshal(event.Data, &data))
	require.Equal(t, "board_snapshot", data["type"])
	require.EqualValues(t, 42, data["sessionId"])
	state := data["state"].(map[string]any)
	require.Equal(t, "initial", state["type"])
	require.Equal(t, true, state["read_only"])
	require.Equal(t, true, state["observer"])
	require.Equal(t, false, state["own_plugin_ready"])
	require.Equal(t, false, state["capabilities"].(map[string]any)["aman_fmp"])
	require.Equal(t, "recorded-config", state["definition"].(map[string]any)["definition_revision"])
	require.Empty(t, state["definition"].(map[string]any)["actions"])
	require.Equal(t, "A18", state["strips"].([]any)[0].(map[string]any)["stand"])
	require.Equal(t, []any{"22R"}, state["runway_setup"].(map[string]any)["departure"])
	require.Equal(t, []any{}, state["tactical_strips"])
	require.Equal(t, []any{}, state["coordinations"])
	require.NotContains(t, string(event.Data), "PRIVATE_IP")
	require.NotContains(t, state, "messages")
	atis := data["atis"].(map[string]any)
	require.Equal(t, "EKCH 141200Z 22010KT 9999 SCT030 05/02 Q1013", atis["metar"])
	require.Equal(t, "A", atis["arr_atis_code"])
	require.Equal(t, "B", atis["dep_atis_code"])
}

func TestFullBoardSnapshotIncludesCurrentAMANInitialization(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/events/frontend/testdata/aman-state-v1.json")
	require.NoError(t, err)
	var aman fe.AMANStateEvent
	require.NoError(t, json.Unmarshal(raw, &aman))
	store := NewStore(nil)
	store.SetSnapshotProvider(func(ctx context.Context, request SnapshotRequest) (fe.InitialEvent, []fe.OutgoingMessage, error) {
		state, auxiliary, err := sampleSnapshot(ctx, request)
		return state, append(auxiliary, aman, fe.AMANCoordinationStateEvent{Type: fe.AMANCoordinationStateType, Version: 1, Revision: 3}), err
	})
	event, err := store.captureBoard(context.Background(), SnapshotRequest{SessionID: 1, Airport: "EKCH"})
	require.NoError(t, err)
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(event.Data, &payload))
	var captured fe.AMANStateEvent
	require.NoError(t, json.Unmarshal(payload["aman"], &captured))
	require.Equal(t, uint64(7), captured.Data.Revision)
	require.Equal(t, "SAS123", captured.Data.Flights[0].Callsign)
	var coordination fe.AMANCoordinationStateEvent
	require.NoError(t, json.Unmarshal(payload["amanCoordination"], &coordination))
	require.EqualValues(t, 3, coordination.Revision)
}

func seedRecordingMember(t *testing.T, store *Store, airport string) int32 {
	t.Helper()
	ctx := context.Background()
	_, err := store.pool.Exec(ctx, `INSERT INTO airports(name) VALUES($1) ON CONFLICT DO NOTHING`, airport)
	require.NoError(t, err)
	var session int32
	require.NoError(t, store.pool.QueryRow(ctx, `INSERT INTO sessions(name,airport) VALUES('LIVE',$1) RETURNING id`, airport).Scan(&session))
	_, err = store.pool.Exec(ctx, `INSERT INTO controllers(session,callsign,position,cid,observer,last_seen_euroscope) VALUES($1,'EKCH_A_APP','118.100','1234567',false,now())`, session)
	require.NoError(t, err)
	return session
}

func TestPostgresBoardSnapshotCheckpointAndLateAirportAdmission(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	batch := validBatch()
	batch.CapturedThrough = batch.StartedAt + 100
	require.NoError(t, store.Append(context.Background(), "1234567", recordingID, 0, batch))
	session := seedRecordingMember(t, store, "EKCH")
	require.NoError(t, store.RecordBoardAdmission(context.Background(), session, "1234567"))
	download, err := store.Download(context.Background(), "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 1, "server snapshots cannot advance the client capture window")
	// Another airport joining the same physical controller gets a separately scoped snapshot.
	other := seedRecordingMember(t, store, "EKBI")
	require.NoError(t, store.RecordBoardAdmission(context.Background(), other, "1234567"))
	heartbeat := batch
	heartbeat.Events = nil
	heartbeat.CapturedThrough = time.Now().UnixMilli() + 1
	require.NoError(t, store.Append(context.Background(), "1234567", recordingID, 1, heartbeat))
	download, err = store.Download(context.Background(), "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 3)
	require.Contains(t, string(download.Events[2].Data), "EKBI")
	end := heartbeat.CapturedThrough
	terminal := heartbeat
	terminal.Events = nil
	terminal.EndedAt = &end
	require.NoError(t, store.Append(context.Background(), "1234567", recordingID, 2, terminal))
	download, err = store.Download(context.Background(), "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, end, *download.EndedAt)
	require.Len(t, download.Events, 3)
}

func TestPostgresSnapshotFailureDoesNotCommitPartialRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	seedRecordingMember(t, store, "EKCH")
	store.SetSnapshotProvider(func(context.Context, SnapshotRequest) (fe.InitialEvent, []fe.OutgoingMessage, error) {
		return fe.InitialEvent{}, nil, errors.New("snapshot unavailable")
	})
	require.Error(t, store.Append(context.Background(), "1234567", recordingID, 0, validBatch()))
	var count int
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT count(*) FROM controller_recordings`).Scan(&count))
	require.Zero(t, count)
	store.SetSnapshotProvider(sampleSnapshot)
	batch := validBatch()
	require.NoError(t, store.Append(context.Background(), "1234567", recordingID, 0, batch))
	batch.Events = nil
	batch.CapturedThrough = time.Now().UnixMilli() + 1
	require.NoError(t, store.Append(context.Background(), "1234567", recordingID, 1, batch))
	download, err := store.Download(context.Background(), "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 2)
}

func TestPostgresDelayedRecoveryNeverIncludesLaterLogin(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	ctx := context.Background()
	session := seedRecordingMember(t, store, "EKCH")
	old := validBatch()
	old.StartedAt -= int64(24 * time.Hour / time.Millisecond)
	old.CapturedThrough -= int64(24 * time.Hour / time.Millisecond)
	old.Events[0].Time -= int64(24 * time.Hour / time.Millisecond)
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 0, old))
	current := validBatch()
	currentID := "26eddd0a-bf34-4f82-a89f-a21fbe55f1fc"
	require.NoError(t, store.Append(ctx, "1234567", currentID, 0, current))
	require.NoError(t, store.RecordBoardAdmission(ctx, session, "1234567"))
	require.NoError(t, store.RecordAccepted(ctx, session, fe.MarkedEvent{Callsign: "TODAY", Marked: true}))
	require.NoError(t, store.RecordAccepted(ctx, session, fe.InboundDeparturesEvent{SessionID: session, Airport: "EKCH", Enabled: true,
		CtotFlights: []fe.InboundCtotFlight{{Callsign: "TODAY", Ctot: "1230", Status: "pending"}}}))
	// An unfinished recording has just been updated by recovery. Today's
	// admission/publications must still not extend its yesterday-only interval.
	end := old.CapturedThrough
	old.Events = nil
	old.EndedAt = &end
	old.Interrupted = true
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, old))
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, end, *download.EndedAt)
	require.Len(t, download.Events, 1)
	require.Equal(t, "position", download.Events[0].Type)
	current.Events = nil
	current.CapturedThrough = time.Now().UnixMilli() + 1
	require.NoError(t, store.Append(ctx, "1234567", currentID, 1, current))
	download, err = store.Download(ctx, "1234567", currentID)
	require.NoError(t, err)
	raw, err := json.Marshal(download)
	require.NoError(t, err)
	require.Contains(t, string(raw), "TODAY")
	require.Contains(t, string(raw), "board_snapshot")
	require.Contains(t, string(raw), `"ctot":"1230"`)
}

func TestPostgresPeriodicSnapshotsOnlyWhileRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	ctx := context.Background()
	session := seedRecordingMember(t, store, "EKCH")
	_, err := pool.Exec(ctx, `INSERT INTO controllers(session,callsign,position,cid,observer,last_seen_euroscope) VALUES($1,'EKCH_DEL','121.900','7654321',false,now())`, session)
	require.NoError(t, err)
	count := func() (n int) {
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_activity_journal WHERE data->>'type'='board_snapshot'`).Scan(&n))
		return n
	}
	// No recording in progress: nothing to snapshot.
	require.NoError(t, store.RecordPeriodicSnapshots(ctx))
	require.Zero(t, count())
	batch := validBatch()
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 0, batch))
	opening := count()
	require.NoError(t, store.RecordPeriodicSnapshots(ctx))
	// Only the recording controller (1234567), not EKCH_DEL without a recording.
	require.Equal(t, opening+1, count())
	var owner string
	require.NoError(t, pool.QueryRow(ctx, `SELECT owner_cid FROM controller_activity_journal ORDER BY id DESC LIMIT 1`).Scan(&owner))
	require.Equal(t, "1234567", owner)
	end := time.Now().UnixMilli()
	final := batch
	final.Events = nil
	final.EndedAt = &end
	final.CapturedThrough = 0
	require.NoError(t, final.validate(time.Now()))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, final))
	require.NoError(t, store.RecordPeriodicSnapshots(ctx))
	require.Equal(t, opening+1, count(), "an ended recording gets no more snapshots")
}
