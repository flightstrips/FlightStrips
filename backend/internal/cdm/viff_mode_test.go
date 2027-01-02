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
// AOBT and ATOT and takes CTOTs, nothing else.
func TestCtotOnlyAirportSendsOnlyMilestonesAndTakesCtot(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	aobt := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := r.URL.Path + " " + r.URL.Query().Get("value")
		mu.Lock()
		sent = append(sent, request)
		mu.Unlock()
		if strings.HasPrefix(r.URL.Query().Get("value"), "AOBT/") || strings.HasPrefix(r.URL.Query().Get("value"), "ATOT/") {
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
	require.False(t, store.IsCdmMaster("EKBI"))

	// No master registration, and no TOBT/TSAT/TTOT or TOBT export.
	service.masterViffSync.registerMasterAsync(ctx, 5, "EKBI")
	require.NoError(t, service.DeregisterMasterAirport(ctx, "EKBI"))
	require.NoError(t, service.pushViffAfterRecalc(ctx, "SAS779", strip, data.Load()))
	require.NoError(t, service.masterViffSync.pushAuthoritativeViffState(ctx, "SAS779", strip, data.Load()))
	require.NoError(t, service.actionService.PushTobt(ctx, 5, "SAS779", "1210"))

	require.Error(t, service.HandleReadyRequest(ctx, 5, "SAS779", "", ""))
	require.False(t, data.Load().ReadySyncPending)
	require.True(t, service.viffCtotOnlyFlight(5, &models.Strip{Origin: "EKCH"}))
	// AOBT still goes to vIFF.
	require.NoError(t, service.RecordAobtForTransfer(ctx, 5, "SAS779"))
	select {
	case value := <-aobt:
		require.Equal(t, "AOBT/"+*data.Load().Aobt, value)
	case <-time.After(time.Second):
		t.Fatal("AOBT was not sent to vIFF")
	}

	require.NoError(t, service.RecordTakeoffClearanceAtot(ctx, 5, "SAS779"))
	select {
	case value := <-aobt:
		require.Equal(t, "ATOT/"+*data.Load().Atot, value)
	case <-time.After(time.Second):
		t.Fatal("ATOT was not sent to vIFF")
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
		require.True(t, strings.Contains(request, "AOBT/") || strings.Contains(request, "ATOT/"), "ctot_only airport sent %q to vIFF", request)
	}
}

func TestCtotOnlyBroadcastRetainsTaxiCalculation(t *testing.T) {
	hub := &testutil.MockFrontendHub{}
	minutes, runway, ctot := 8, "09", "1150"
	data := &models.CdmData{Calculation: &models.CdmCalculation{TaxiMinutes: &minutes, TaxiRunway: &runway}}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), &testutil.MockStripRepository{GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return data, nil }}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	setTestCdmFrontend(service, hub)
	before := snapshotCdm(data)
	data.Ctot = &ctot
	service.broadcastIfChanged(1, "DEP1", before, snapshotCdm(data))
	require.Len(t, hub.CdmUpdates, 1)
	require.Equal(t, 8, hub.CdmUpdates[0].Event.TaxiMinutes)
	require.Equal(t, "09", hub.CdmUpdates[0].Event.TaxiRunway)
}

func TestIsCdmMaster(t *testing.T) {
	store := NewAirportConfigStore([]AirportConfigInput{
		{Config: &CdmAirportConfig{Airport: "EKCH"}},
		{Config: &CdmAirportConfig{Airport: "EKBI", ViffCtotOnly: true}},
	}, time.Minute, nil)

	require.True(t, store.IsCdmMaster("ekch"))
	require.False(t, store.IsCdmMaster("EKBI"), "ctot_only")
	require.False(t, store.IsCdmMaster("EKYT"), "no CDM configured")
	require.False(t, store.IsCdmMaster(""))
	require.False(t, (*CdmConfigStore)(nil).IsCdmMaster("EKCH"), "CDM disabled")
}
