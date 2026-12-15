package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func historicalImport() Import {
	start := time.Date(2018, 7, 5, 12, 0, 0, 0, time.UTC).UnixMilli()
	return Import{Version: 1, Name: "EuroScope July 5", StartedAt: start, EndedAt: start + 1000, Events: []Event{
		{Time: start, Type: "position", Callsign: "SAS123", Data: json.RawMessage(`{"lat":55.6,"lon":12.6,"altitude":5000,"speed":230,"heading":180,"flightPlan":{"cruiseAltitude":"F350"}}`)},
		{Time: start + 1000, Type: "disconnect", Callsign: "SAS123", Data: json.RawMessage(`{}`)},
	}}
}

func TestAPIImportHistoricalNoPluginRequired(t *testing.T) {
	store := &archiveStub{}
	raw, _ := json.Marshal(historicalImport())
	for _, token := range []string{"", "invalid"} {
		response := request(t, store, "POST", "/recordings/imports/"+recordingID, token, string(raw))
		require.Equal(t, 401, response.Code)
	}
	require.Zero(t, store.calls)
	response := request(t, store, "POST", "/recordings/imports/"+recordingID, "owner-token", string(raw))
	require.Equal(t, 204, response.Code, response.Body.String())
	require.Equal(t, "/api/recordings/"+recordingID, response.Header().Get("Location"))
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, "1234567", store.owner)
	require.Equal(t, historicalImport().StartedAt, store.upload.StartedAt)
	for _, tc := range []struct {
		err    error
		status int
	}{{ErrConflict, 409}, {pgx.ErrNoRows, 404}, {errors.New("offline"), 503}} {
		store.importError = tc.err
		require.Equal(t, tc.status, request(t, store, "POST", "/recordings/imports/"+recordingID, "owner-token", string(raw)).Code)
	}
}

func TestAPIImportValidationAndBounds(t *testing.T) {
	raw, _ := json.Marshal(historicalImport())
	cases := map[string]func(map[string]any){
		"owner spoof":  func(b map[string]any) { b["ownerCid"] = "9999999" },
		"version":      func(b map[string]any) { b["version"] = 2 },
		"blank name":   func(b map[string]any) { b["name"] = "  " },
		"missing date": func(b map[string]any) { delete(b, "startedAt") },
		"future":       func(b map[string]any) { b["endedAt"] = time.Now().Add(time.Hour).UnixMilli() },
		"duration": func(b map[string]any) {
			b["endedAt"] = historicalImport().StartedAt + int64(49*time.Hour/time.Millisecond)
		},
		"activity": func(b map[string]any) { b["events"].([]any)[0].(map[string]any)["type"] = "activity" },
		"private data": func(b map[string]any) {
			b["events"].([]any)[0].(map[string]any)["data"].(map[string]any)["messages"] = []any{"PRIVATE"}
		},
		"disconnect private": func(b map[string]any) {
			b["events"].([]any)[1].(map[string]any)["data"] = map[string]any{"state": "forged board"}
		},
		"missing latitude": func(b map[string]any) {
			delete(b["events"].([]any)[0].(map[string]any)["data"].(map[string]any), "lat")
		},
		"null position": func(b map[string]any) { b["events"].([]any)[0].(map[string]any)["data"] = nil },
		"event time": func(b map[string]any) {
			b["events"].([]any)[0].(map[string]any)["time"] = historicalImport().StartedAt - 1
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			var b map[string]any
			require.NoError(t, json.Unmarshal(raw, &b))
			change(b)
			bad, _ := json.Marshal(b)
			store := &archiveStub{}
			response := request(t, store, "POST", "/recordings/imports/"+recordingID, "owner-token", string(bad))
			require.Equal(t, 400, response.Code, response.Body.String())
			require.Zero(t, store.calls)
		})
	}
	store := &archiveStub{}
	require.Equal(t, 413, request(t, store, "POST", "/recordings/imports/"+recordingID, "owner-token", `{"version":1,"events":[`+strings.Repeat(`{},`, MaxImportEvents)+`{}]}`).Code)
	require.Equal(t, 413, request(t, store, "POST", "/recordings/imports/"+recordingID, "owner-token", strings.Repeat(" ", MaxImportBytes+1)).Code)
	require.Zero(t, store.calls)
}

func TestRadarAltitudeNormalizationAndSharedSpeedLimit(t *testing.T) {
	for _, altitude := range []string{`"F350"`, `35000`, `"35000"`} {
		u := historicalImport()
		u.Events[0].Data = json.RawMessage(fmt.Sprintf(`{"lat":55,"lon":12,"altitude":5000,"speed":2500,"heading":0,"flightPlan":{"cruiseAltitude":%s}}`, altitude))
		require.NoError(t, u.validate(time.Now()))
		var p map[string]any
		require.NoError(t, json.Unmarshal(u.Events[0].Data, &p))
		require.IsType(t, "", p["flightPlan"].(map[string]any)["cruiseAltitude"])
	}
}

func TestImportStoresOnlyPlausibleRadarReports(t *testing.T) {
	for _, glitchFirst := range []bool{true, false} {
		u := historicalImport()
		good := u.Events[0]
		glitch := good
		glitch.Data = json.RawMessage(`{"lat":55,"lon":12,"altitude":5000,"speed":2800,"heading":0}`)
		u.Events = []Event{good, glitch}
		if glitchFirst {
			u.Events = []Event{glitch, good}
		}
		require.NoError(t, u.validate(time.Now()))
		require.Len(t, u.Events, 1)
		require.NotContains(t, string(u.Events[0].Data), "2800")
	}
	u := historicalImport()
	glitch := u.Events[0]
	glitch.Data = json.RawMessage(`{"lat":55,"lon":12,"altitude":5000,"speed":2800,"heading":0}`)
	u.Events = []Event{glitch}
	require.ErrorIs(t, u.validate(time.Now()), ErrInvalid)
}

func TestImplausibleRadarReportsAreDroppedNotRejected(t *testing.T) {
	b := validBatch()
	good := b.Events[0]
	glitch := good
	glitch.Data = json.RawMessage(`{"lat":55,"lon":12,"altitude":5000,"speed":2800,"heading":0}`)
	high := good
	high.Data = json.RawMessage(`{"lat":55,"lon":12,"altitude":120000,"speed":400,"heading":0}`)
	cleaned := good
	cleaned.Data = json.RawMessage(`{"lat":55,"lon":12,"altitude":5000,"pressureAltitude":103000,"speed":250,"heading":90,"squawk":"7999","flightPlan":{"cruiseAltitude":"F350/M082"}}`)
	b.Events = []Event{glitch, cleaned, high}
	require.NoError(t, b.validate(time.Now()))
	require.Len(t, b.Events, 1, "only the plausible report is kept")
	var p map[string]any
	require.NoError(t, json.Unmarshal(b.Events[0].Data, &p))
	require.NotContains(t, p, "pressureAltitude")
	require.NotContains(t, p, "squawk")
	require.Equal(t, "F350/M082", p["flightPlan"].(map[string]any)["cruiseAltitude"])

	for _, altitude := range []string{`"FL 350 PLEASE CLIMB LATER"`, `150000`} {
		b := validBatch()
		b.Events[0].Data = json.RawMessage(fmt.Sprintf(`{"lat":55,"lon":12,"altitude":5000,"speed":250,"heading":0,"flightPlan":{"cruiseAltitude":%s}}`, altitude))
		require.NoError(t, b.validate(time.Now()))
		require.NotContains(t, string(b.Events[0].Data), "cruiseAltitude")
	}

	// Structural problems are still refused.
	b = validBatch()
	b.Events[0].Data = json.RawMessage(`{"lat":55,"lon":12,"altitude":5000,"speed":250,"heading":0,"flightPlan":{"cruiseAltitude":true}}`)
	require.Error(t, b.validate(time.Now()))
}

func TestPostgresImportAtomicIdempotencyOwnershipAndNoJournal(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	u := historicalImport()
	var group sync.WaitGroup
	failures := make(chan error, 8)
	for range 8 {
		group.Go(func() { failures <- store.Import(ctx, "1234567", recordingID, historicalImport()) })
	}
	group.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	// An overlapping operational journal, even with exactly matching metadata,
	// must not fabricate a board or leak activity into an external radar log.
	_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES('1234567','',$1,'{"type":"board_snapshot","state":{"strips":["FORGED"]}}')`, u.StartedAt)
	require.NoError(t, err)
	download, err := NewStore(pool).Download(ctx, "1234567", recordingID)
	require.NoError(t, err)
	require.Equal(t, "upload", download.Source)
	require.Len(t, download.Events, 2)
	require.Equal(t, u.StartedAt, download.StartedAt)
	require.Equal(t, u.EndedAt, *download.EndedAt)
	list, err := store.List(ctx, "1234567")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, int64(2), list[0].EventCount)
	require.Equal(t, "complete", list[0].Status)
	_, err = store.Download(ctx, "other", recordingID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.ErrorIs(t, store.Import(ctx, "other", recordingID, u), pgx.ErrNoRows)
	u.Name = "Changed"
	require.ErrorIs(t, store.Import(ctx, "1234567", recordingID, u), ErrConflict)
	require.ErrorIs(t, store.Append(ctx, "1234567", recordingID, 0, validBatch()), ErrConflict)
	other, err := store.List(ctx, "other")
	require.NoError(t, err)
	require.Empty(t, other)
	page, err := store.ListPage(ctx, "1234567", 1, 1)
	require.NoError(t, err)
	require.Empty(t, page)
	// Force a database rejection on the second chunk. Neither the metadata nor
	// the first chunk can survive the failed transaction.
	_, err = pool.Exec(ctx, `ALTER TABLE controller_recording_chunks ADD CONSTRAINT test_chunk_failure CHECK(chunk<1)`)
	require.NoError(t, err)
	id := "11111111-1111-4111-8111-111111111111"
	long := historicalImport()
	long.Events = syntheticTraffic(long.StartedAt, 60, 100) // two chunks
	long.EndedAt = long.Events[len(long.Events)-1].Time
	require.Error(t, store.Import(ctx, "1234567", id, long))
	_, err = store.Download(ctx, "1234567", id)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_chunks WHERE recording_id=$1`, id).Scan(&count))
	require.Zero(t, count)
	_, err = pool.Exec(ctx, `ALTER TABLE controller_recording_chunks DROP CONSTRAINT test_chunk_failure`)
	require.NoError(t, err)
	require.NoError(t, store.Import(ctx, "1234567", id, long))
	download, err = store.Download(ctx, "1234567", id)
	require.NoError(t, err)
	require.Len(t, download.Events, len(long.Events))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_chunks WHERE recording_id=$1`, id).Scan(&count))
	require.Equal(t, 2, count)
	u = historicalImport()
	u.Events[1].Type = "activity"
	id = "22222222-2222-4222-8222-222222222222"
	require.ErrorIs(t, store.Import(ctx, "1234567", id, u), ErrInvalid)
	_, err = store.Download(ctx, "1234567", id)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}

func TestPostgresImportQuotaIsAtomicAndRetriesRemainAvailable(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	require.NoError(t, store.Import(ctx, "1234567", recordingID, historicalImport()))
	_, err := pool.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through,ended_at,source)
		SELECT md5(n::text)::uuid,'1234567','Existing','','1000000000000','1000000000000','1000000000000','upload' FROM generate_series(1,$1) n`, MaxImportsPerOwner-1)
	require.NoError(t, err)
	require.NoError(t, store.Import(ctx, "1234567", recordingID, historicalImport()))
	require.ErrorIs(t, store.Import(ctx, "1234567", "22222222-2222-4222-8222-222222222222", historicalImport()), ErrTooLarge)
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recordings WHERE owner_cid='1234567'`).Scan(&count))
	require.Equal(t, MaxImportsPerOwner, count)
}
