package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// syntheticTraffic resembles a busy sector: aircraft report every five seconds
// with slowly changing positions and a correlated flight plan.
func syntheticTraffic(start int64, aircraft, sweeps int) []Event {
	events := make([]Event, 0, aircraft*sweeps)
	for sweep := range sweeps {
		for a := range aircraft {
			step := float64(sweep)
			position := Position{
				Lat: 55.6 + float64(a%17)*0.11 + step*0.0021*math.Sin(float64(a)), Lon: 12.6 + float64(a%13)*0.09 + step*0.0024*math.Cos(float64(a)),
				Altitude: float64(2000 + (a*1300+sweep*40)%34000), Speed: float64(180 + (a*7)%300), Heading: float64((a*29 + sweep/10) % 360),
				Squawk: fmt.Sprintf("%04o", 01000+a), FlightPlan: &FlightPlan{Aircraft: "A20N/M-SDE2E3FGHIJ1RWXY/LB1", Departure: "EKCH", Destination: "ESSA",
					Route: "LANGO DCT KOSEB T317 BEDLA", CruiseAltitude: "F360"},
			}
			pressure := position.Altitude + 120
			position.PressureAltitude = &pressure
			data, _ := json.Marshal(position)
			events = append(events, Event{Time: start + int64(sweep)*5000 + int64(a)*20, Type: "position", Callsign: fmt.Sprintf("SAS%03d", a), Data: data})
		}
	}
	return events
}

func TestChunksRoundTripAndShrinkRadar(t *testing.T) {
	events := syntheticTraffic(time.Now().Add(-time.Hour).UnixMilli(), 120, 50)
	chunks, err := splitChunks(events, compactAfterEvents)
	require.NoError(t, err)
	require.Len(t, chunks, 3)
	var raw, stored int
	var decoded []Event
	for _, c := range chunks {
		part, err := decodeChunk(c.blob)
		require.NoError(t, err)
		require.Len(t, part, c.count)
		require.LessOrEqual(t, c.firstAt, c.lastAt)
		decoded = append(decoded, part...)
		raw += c.rawBytes
		stored += len(c.blob)
	}
	require.Len(t, decoded, len(events))
	for i := range events {
		require.Equal(t, events[i].Time, decoded[i].Time)
		require.Equal(t, events[i].Callsign, decoded[i].Callsign)
		require.JSONEq(t, string(events[i].Data), string(decoded[i].Data))
	}
	ratio := float64(raw) / float64(stored)
	t.Logf("%d radar reports: %d bytes JSON -> %d bytes stored (%.1fx)", len(events), raw, stored, ratio)
	require.Greater(t, ratio, 5.0)
	_, err = decodeChunk([]byte("not zstd"))
	require.Error(t, err)
}

func TestChunksSplitBySizeWithoutEscapingHTML(t *testing.T) {
	// 300 reports of about 60 KiB each: far fewer than the event limit, but
	// together beyond one chunk's byte budget.
	route := strings.Repeat("<A&B> ", 10000)
	events := make([]Event, 300)
	for i := range events {
		// As jsonb returns it: literal characters, not \u escapes.
		events[i] = Event{Time: int64(i), Type: "activity", Callsign: "SAS1", Data: json.RawMessage(`{"route":"` + route + `"}`)}
	}
	chunks, err := splitChunks(events, compactAfterEvents)
	require.NoError(t, err)
	require.Greater(t, len(chunks), 2)
	total := 0
	for _, c := range chunks {
		require.LessOrEqual(t, c.rawBytes, chunkTargetBytes)
		require.Empty(t, c.callsigns)
		part, err := decodeChunk(c.blob)
		require.NoError(t, err)
		require.Contains(t, string(part[0].Data), "<A&B>")
		total += len(part)
	}
	require.Equal(t, len(events), total)
}

func TestPostgresTailCompactsIntoChunksWithoutChangingDownloads(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := time.Now().Add(-10 * time.Minute).UnixMilli()
	traffic := syntheticTraffic(started+1, 50, 50) // 2,500 reports
	count := func(query string) (n int) {
		require.NoError(t, pool.QueryRow(ctx, query, recordingID).Scan(&n))
		return n
	}
	for sequence := range 5 {
		part := append([]Event(nil), traffic[sequence*500:(sequence+1)*500]...)
		batch := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, CapturedThrough: part[len(part)-1].Time, Events: part}
		require.NoError(t, batch.validate(time.Now()))
		require.NoError(t, store.Append(ctx, "1234567", recordingID, int64(sequence), batch))
	}
	// 2,000 reports compacted after the fourth batch; the fifth waits in the tail.
	require.Equal(t, 1, count(`SELECT count(*) FROM controller_recording_chunks WHERE recording_id=$1`))
	require.Equal(t, 500, count(`SELECT count(*) FROM controller_recording_events WHERE recording_id=$1`))
	assertDownload := func() {
		download, err := NewStore(pool).Download(ctx, "1234567", recordingID)
		require.NoError(t, err)
		require.Len(t, download.Events, len(traffic))
		for i := range traffic {
			require.Equal(t, traffic[i].Time, download.Events[i].Time)
			require.Equal(t, traffic[i].Callsign, download.Events[i].Callsign)
			require.Equal(t, traffic[i].Type, download.Events[i].Type)
			require.JSONEq(t, string(traffic[i].Data), string(download.Events[i].Data))
		}
		list, err := store.List(ctx, "1234567")
		require.NoError(t, err)
		require.Equal(t, int64(len(traffic)), list[0].EventCount)
		require.Equal(t, int64(50), list[0].AircraftCount)
	}
	assertDownload()
	ended := traffic[len(traffic)-1].Time + 1
	final := Batch{Scope: "LIVE", ControllerCallsign: "EKCH_A_APP", StartedAt: started, EndedAt: &ended, Events: []Event{}}
	require.NoError(t, final.validate(time.Now()))
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 5, final))
	// Ending the recording compacts the remaining tail.
	require.Equal(t, 2, count(`SELECT count(*) FROM controller_recording_chunks WHERE recording_id=$1`))
	require.Zero(t, count(`SELECT count(*) FROM controller_recording_events WHERE recording_id=$1`))
	assertDownload()
	// A retried final batch must not compact or duplicate anything.
	require.NoError(t, store.Append(ctx, "1234567", recordingID, 5, final))
	require.Equal(t, 2, count(`SELECT count(*) FROM controller_recording_chunks WHERE recording_id=$1`))
	assertDownload()
}

type downloadStub struct{ archiveStub }

func (s *downloadStub) Download(context.Context, string, string) (Download, error) {
	return Download{Version: 1, ID: recordingID, Name: "EKCH_A_APP", Events: syntheticTraffic(1, 5, 5), Source: "plugin"}, nil
}

func TestAPIDownloadIsGzippedWhenAccepted(t *testing.T) {
	mux := http.NewServeMux()
	NewAPI(authStub{}, &downloadStub{}).RegisterRoutes(mux)
	get := func(encoding string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/recordings/"+recordingID, nil)
		req.Header.Set("Authorization", "Bearer owner-token")
		if encoding != "" {
			req.Header.Set("Accept-Encoding", encoding)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		require.Equal(t, 200, response.Code)
		require.Contains(t, response.Header().Values("Vary"), "Accept-Encoding")
		return response
	}
	plain := get("")
	require.Empty(t, plain.Header().Get("Content-Encoding"))
	for _, refused := range []string{"identity", "gzip;q=0", "gzip; Q=0.000", "gzip;q=0;x=1", "br"} {
		require.Empty(t, get(refused).Header().Get("Content-Encoding"), refused)
	}
	compressed := get("br, GZIP;q=0.8")
	require.Equal(t, "gzip", compressed.Header().Get("Content-Encoding"))
	reader, err := gzip.NewReader(compressed.Body)
	require.NoError(t, err)
	body, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.JSONEq(t, plain.Body.String(), string(body))
}
