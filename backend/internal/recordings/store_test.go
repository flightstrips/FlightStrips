package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestPostgresDurabilityIdempotencyAndLifecycle(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	batch := validBatch()
	require.NoError(t, batch.validate(time.Now()))
	var group sync.WaitGroup
	failures := make(chan error, 8)
	for range 8 {
		group.Go(func() { failures <- store.Append(ctx, "1234567", recordingID, 0, batch) })
	}
	group.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	// New Store instance reads committed PostgreSQL data without memory state.
	store = NewStore(pool)
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 1)
	_, err = store.Download(ctx, "7654321", recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.ErrorIs(t, store.Append(ctx, "7654321", recordingID, 0, batch), pgx.ErrNoRows)
	changed := batch
	changed.Events = append([]Event{}, batch.Events...)
	changed.Events[0].Callsign = "OTHER1"
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 0, changed), ErrConflict)
	// A later sequence before the next one is a gap, not a conflict.
	var gap *GapError
	require.ErrorAs(t, store.Append(ctx, "1234567", recordingID, 2, batch), &gap)
	require.Equal(t, int64(1), gap.Expected)
	require.NotErrorIs(t, gap, ErrConflict)
	ended := batch.StartedAt + 500
	final := batch
	final.Events = nil
	final.EndedAt = &ended
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, final))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, final))
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 2, batch), ErrConflict)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, int64(1), list[0].AircraftCount)
	require.Equal(t, int64(1), list[0].EventCount)
	require.Equal(t, "complete", list[0].Status)
	other, err := store.List(ctx, "7654321")
	require.NoError(t, err)
	require.Empty(t, other)
}
func TestPostgresAcceptedActivityScopeAndPrivacy(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	store.SetSnapshotProvider(sampleSnapshot)
	_, err := pool.Exec(ctx, `INSERT INTO airports(name) VALUES('EKCH') ON CONFLICT DO NOTHING`)
	require.NoError(t, err)
	var live, exercise int32
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO sessions(name,airport) VALUES('LIVE','EKCH') RETURNING id`).Scan(&live))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO sessions(name,airport) VALUES('SWEATBOX','EKCH') RETURNING id`).Scan(&exercise))
	_, err = pool.Exec(ctx, `INSERT INTO controllers(session,callsign,position,cid,observer,last_seen_euroscope) VALUES($1,'EKCH_A_APP','APP','1234567',false,now()),($2,'EKCH_A_APP','APP','1234567',false,now())`, live, exercise)
	require.NoError(t, err)
	batch := validBatch()
	event := fe.ClearedAltitudeEvent{Callsign: "SAS123", Altitude: 8000}
	require.NoError(t, store.RecordAccepted(ctx, exercise, event))
	require.NoError(t, store.RecordAccepted(ctx, live, event))
	// Activity committed before the initial HTTP request is still in the
	// authenticated owner's time window when its delayed batch arrives.
	batch.CapturedThrough = time.Now().UnixMilli()
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 0, batch))
	// Unknown/auth/private event types never enter the archive.
	require.NoError(t, store.RecordAccepted(ctx, live, rawMessage{kind: fe.SendPrivateMessage, payload: `{"message":"PRIVATE SECRET"}`}))
	require.NoError(t, store.RecordAccepted(ctx, live, rawMessage{kind: fe.Token, payload: `{"token":"PRIVATE TOKEN"}`}))
	heartbeat := batch
	heartbeat.Events = nil
	heartbeat.CapturedThrough = time.Now().UnixMilli()
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, heartbeat))
	download, err := store.Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 3) // position, initial snapshot and accepted live change
	raw, _ := json.Marshal(download)
	require.NotContains(t, string(raw), "PRIVATE")
	require.NotContains(t, string(raw), "1234567")
	require.Contains(t, string(raw), "cleared_altitude")
	_, err = pool.Exec(ctx, `UPDATE controller_recordings SET updated_at=now()-interval '3 minutes' WHERE id=$1`, recordingID)
	require.NoError(t, err)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Equal(t, "interrupted", list[0].Status)
	// Airport session deletion leaves the owner's archive intact.
	_, err = pool.Exec(ctx, `DELETE FROM sessions WHERE id=$1`, live)
	require.NoError(t, err)
	download, err = NewStore(pool).Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Len(t, download.Events, 3)
}

type rawMessage struct {
	kind    fe.EventType
	payload string
}

func (m rawMessage) GetType() fe.EventType    { return m.kind }
func (m rawMessage) Marshal() ([]byte, error) { return []byte(m.payload), nil }
func TestOperationalSanitization(t *testing.T) {
	_, accepted := OperationalEvent(fe.AMANStateEvent{Version: 1}, time.Now())
	require.True(t, accepted, "real AMAN replacement publications must be archived")
	event, ok := OperationalEvent(rawMessage{kind: fe.StripUpdate, payload: `{"callsign":"SAS123","cid":"1234567","nested":{"access_token":"SECRET","authorization":"SECRET","owner_cid":"1234567","ground_state":"TAXI"}}`}, time.Now())
	require.True(t, ok)
	require.Contains(t, string(event.Data), "TAXI")
	require.NotContains(t, string(event.Data), "SECRET")
	// Controller CIDs are kept so replay shows who did what.
	require.Contains(t, string(event.Data), `"owner_cid":"1234567"`)
	require.Contains(t, string(event.Data), `"cid":"1234567"`)
}

func TestPostgresGapsAreDistinctFromConflicts(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	batch := validBatch()
	require.NoError(t, batch.validate(time.Now()))
	// Batch 0 never arrived: the server asks for it.
	var gap *GapError
	require.ErrorAs(t, store.Append(ctx, "1234567", recordingID, 3, batch), &gap)
	require.Equal(t, int64(0), gap.Expected)
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 0, batch))
	// Another owner's recording stays a 404, never a gap that reveals it.
	require.ErrorIs(t, store.Append(ctx, "7654321", recordingID, 3, batch), pgx.ErrNoRows)
	// Changed metadata at the next sequence is still a conflict.
	moved := batch
	moved.StartedAt--
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 1, moved), ErrConflict)
	// Wrong metadata that also arrives early is a conflict, not a gap, so the
	// plugin never writes placeholders with it.
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 3, moved), ErrConflict)
	renamed := batch
	renamed.ControllerCallsign = "EKCH_B_APP"
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 3, renamed), ErrConflict)
	// Filling the gap lets the later batch through.
	empty := Batch{Scope: "LIVE", ControllerCallsign: batch.ControllerCallsign, StartedAt: batch.StartedAt, CapturedThrough: batch.StartedAt, Events: []Event{}}
	require.NoError(t, empty.validate(time.Now()))
	require.ErrorAs(t, store.Append(ctx, "1234567", recordingID, 2, batch), &gap)
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 1, empty))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 2, batch))
}

type gapStub struct{ archiveStub }

func (s *gapStub) Append(context.Context, string, string, int64, Batch) error {
	return &GapError{Expected: 4}
}

func TestAPIGapAnswers412WithExpectedSequence(t *testing.T) {
	raw, err := json.Marshal(validBatch())
	require.NoError(t, err)
	response := request(t, &gapStub{}, "PUT", "/recordings/"+recordingID+"/batches/6", "owner-token", string(raw))
	require.Equal(t, 412, response.Code)
	require.Equal(t, "expected sequence 4\n", response.Body.String())
}
