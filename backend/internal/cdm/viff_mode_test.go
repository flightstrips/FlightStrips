package cdm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	"github.com/stretchr/testify/require"
)

// A ctot_only airport (EKBI, EKYT) must never act as vIFF CDM master: it sends
// AOBT and takes CTOTs, nothing else.
func TestCtotOnlyAirportSendsOnlyAobtAndTakesCtot(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	aobt := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := r.URL.Path + " " + r.URL.Query().Get("value")
		mu.Lock()
		sent = append(sent, request)
		mu.Unlock()
		if strings.HasPrefix(r.URL.Query().Get("value"), "AOBT/") {
			aobt <- r.URL.Query().Get("value")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	tobt, tsat, ttot := "1200", "1205", "1213"
	var data atomic.Pointer[models.CdmData]
	data.Store(&models.CdmData{Tobt: &tobt, Tsat: &tsat, Ttot: &ttot})
	strip := &models.Strip{Callsign: "SAS779", Origin: "EKBI", Session: 5}
	repo := &testutil.MockStripRepository{
		GetByCallsignFn:         func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
		GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return data.Load().Clone(), nil },
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, updated *models.CdmData) (int64, error) {
			data.Store(updated.Clone())
			return 1, nil
		},
	}
	sessions := &testutil.MockSessionRepository{GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
		return &models.Session{ID: id, Name: "LIVE", Airport: "EKBI"}, nil
	}}
	service := newTestCdmService(NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)), withConcurrentMilestoneAcknowledgements(repo, &data), sessions, &testutil.MockControllerRepository{})
	setTestCdmFrontend(service, &testutil.MockFrontendHub{})
	store := NewAirportConfigStore([]AirportConfigInput{{Config: &CdmAirportConfig{Airport: "EKBI", DefaultRate: 30, DefaultTaxiMinutes: 8, ViffCtotOnly: true}}}, time.Minute, server.Client())
	store.refresh(t.Context())
	service.SetConfigProvider(store)
	markSessionLive(service, 5)
	ctx := context.Background()
	require.True(t, service.airportEnabled("EKBI"))
	require.True(t, service.viffCtotOnly("EKBI"))

	// No master registration, and no TOBT/TSAT/TTOT or TOBT export.
	service.masterViffSync.registerMasterAsync(ctx, 5, "EKBI")
	require.NoError(t, service.DeregisterMasterAirport(ctx, "EKBI"))
	require.NoError(t, service.pushViffAfterRecalc(ctx, "SAS779", strip, data.Load()))
	require.NoError(t, service.masterViffSync.pushAuthoritativeViffState(ctx, "SAS779", strip, data.Load()))
	require.NoError(t, service.actionService.PushTobt(ctx, 5, "SAS779", "1210"))

	// AOBT still goes to vIFF.
	require.NoError(t, service.RecordAobtForTransfer(ctx, 5, "SAS779"))
	select {
	case value := <-aobt:
		require.Equal(t, "AOBT/"+*data.Load().Aobt, value)
	case <-time.After(time.Second):
		t.Fatal("AOBT was not sent to vIFF")
	}

	// The CTOT is taken from vIFF; its TOBT request is ignored.
	row := IFPSData{Callsign: "SAS779", Departure: "EKBI", CTOT: "1230", ReqTOBT: "1215"}
	row.CDMData.ReqTOBT = "1215"
	current, err := service.syncService.syncCtotOnlyFlight(ctx, &models.Session{ID: 5, Name: "LIVE", Airport: "EKBI"}, row, data.Load(), "1230", models.CtotSourceATFCM)
	require.NoError(t, err)
	require.Equal(t, "1230", *current.Ctot)
	require.Equal(t, "1200", *data.Load().Tobt)

	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	for _, request := range sent {
		require.Contains(t, request, "AOBT/", "ctot_only airport sent %q to vIFF", request)
	}
}
