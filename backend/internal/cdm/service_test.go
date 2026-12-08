package cdm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newFailingHTTPClient() *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("unexpected outbound HTTP request during test: %s %s", r.Method, r.URL.String())
		}),
	}
}

func newTestClientWithAirportMasters(masters []AirportMaster) *Client {
	client := NewClient(
		WithAPIKey("test-key"),
		WithHTTPClient(newFailingHTTPClient()),
		WithAirportMasterCacheTTL(time.Minute),
	)
	client.storeAirportMasters(time.Now(), masters)
	return client
}

func markSessionLive(service *Service, sessionID int32) {
	service.sessionUsesViff.Store(sessionID, true)
}

func markSessionNonLive(service *Service, sessionID int32) {
	service.sessionUsesViff.Store(sessionID, false)
}

func TestHandleReadyRequest_UsesReadyFlow(t *testing.T) {
	const sessionID = int32(11)
	const callsign = "EZY456"
	var (
		requestMu     sync.Mutex
		requestValues []string
		readCount     int
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ifps/dpi":
			assert.Equal(t, callsign, r.URL.Query().Get("callsign"))
			requestMu.Lock()
			requestValues = append(requestValues, r.URL.Query().Get("value"))
			requestMu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/ifps/callsign":
			assert.Equal(t, callsign, r.URL.Query().Get("callsign"))
			requestMu.Lock()
			readCount++
			requestMu.Unlock()
			_, _ = w.Write([]byte(`{"callsign":"EZY456","departure":"EKCH","ctot":"1040","cdmData":{"reason":"REGUL"}}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
			if persisted != nil {
				return persisted.Clone(), nil
			}
			return (&models.CdmData{}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	euroscopeHub := &testutil.MockEuroscopeHub{}

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
	)

	service := newTestCdmService(
		client,
		stripRepo,
		&testutil.MockSessionRepository{
			GetByIDFn: func(context.Context, int32) (*models.Session, error) {
				t.Fatalf("HandleReadyRequest should not resolve a target master position")
				return nil, nil
			},
		},
		&testutil.MockControllerRepository{
			GetByCallsignFn: func(context.Context, int32, string) (*models.Controller, error) {
				t.Fatalf("HandleReadyRequest should not target an individual controller")
				return nil, nil
			},
		},
	)
	setTestCdmFrontend(service, frontendHub)
	setTestCdmEuroscope(service, euroscopeHub)
	markSessionLive(service, sessionID)
	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Status)
	assert.Equal(t, "REA", *persisted.Status)
	require.NotNil(t, persisted.Eobt)
	assert.Equal(t, *persisted.Tobt, *persisted.Eobt)
	require.NotNil(t, persisted.Tobt)
	require.Eventually(t, func() bool {
		requestMu.Lock()
		defer requestMu.Unlock()
		return len(requestValues) == 2
	}, time.Second, 10*time.Millisecond)
	requestMu.Lock()
	require.Equal(t, "REA/1", requestValues[0], "REA must be acknowledged before READY-derived TOBT export")
	assert.True(t, strings.HasPrefix(requestValues[1], "OBT/"))
	requestMu.Unlock()

	require.NotEmpty(t, frontendHub.CdmUpdates)
	assert.Equal(t, callsign, frontendHub.CdmUpdates[len(frontendHub.CdmUpdates)-1].Callsign)
	assert.Equal(t, "REA", frontendHub.CdmUpdates[len(frontendHub.CdmUpdates)-1].Event.Status)
	require.Len(t, frontendHub.CdmWaits, 1)
	assert.Equal(t, callsign, frontendHub.CdmWaits[0].Callsign)
	assert.Zero(t, readCount, "READY synchronization must not wait for a vIFF readback")
}

func TestHandleReadyRequest_RetriesReaBeforeExportAndClearsPending(t *testing.T) {
	const sessionID = int32(216)
	const callsign = "SAS216"

	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ifps/dpi" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		value := r.URL.Query().Get("value")
		requests = append(requests, value)
		if len(requests) == 1 {
			http.Error(w, "temporary failure", http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	stored := (&models.CdmData{}).Normalize()
	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
		&testutil.MockStripRepository{
			GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
				return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) {
				return stored.Clone(), nil
			},
			SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
				stored = data.Clone()
				return 1, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	markSessionLive(service, sessionID)

	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	require.Error(t, err)
	assert.True(t, stored.ReadySyncPending)
	require.Equal(t, []string{"REA/1"}, requests)

	require.NoError(t, service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC"))
	require.Len(t, requests, 3)
	assert.Equal(t, "REA/1", requests[1])
	assert.True(t, strings.HasPrefix(requests[2], "OBT/"))
	assert.False(t, stored.ReadySyncPending)
}

func TestHandleReadyRequest_DoesNotRequireAtcEobtUpdate(t *testing.T) {
	const sessionID = int32(12)
	const callsign = "EZY457"
	const masterCallsign = "EKCH_M_TWR"
	const masterCid = "10000005"
	currentTobt := time.Now().UTC().Add(45 * time.Minute).Format("1504")
	futureEobt := time.Now().UTC().Add(60 * time.Minute).Format("1504")

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
			if persisted != nil {
				return persisted.Clone(), nil
			}
			return (&models.CdmData{Eobt: stringPtr(futureEobt), Tobt: stringPtr(currentTobt)}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	euroscopeHub := &testutil.MockEuroscopeHub{
		GetMasterCallsignFn: func(session int32) string {
			assert.Equal(t, sessionID, session)
			return masterCallsign
		},
	}
	controllerRepo := &testutil.MockControllerRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Controller, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, masterCallsign, callsign)
			return &models.Controller{Cid: stringPtr(masterCid)}, nil
		},
	}

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, controllerRepo)
	setTestCdmFrontend(service, frontendHub)
	setTestCdmEuroscope(service, euroscopeHub)
	markSessionNonLive(service, sessionID)

	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Eobt)
	assert.Empty(t, euroscopeHub.Eobts)
}

func TestHandleReadyRequest_WithoutValidClient_StillRecalculatesLocally(t *testing.T) {
	const callsign = "SAS123"
	const sessionID = int32(7)
	runway := "22R"
	nowTobt := time.Now().UTC().Format("1504")
	phase := "I"

	stored := (&models.CdmData{
		Tobt:  stringPtr(nowTobt),
		Phase: stringPtr(phase),
	}).Normalize()
	var storedMu sync.RWMutex
	loadStored := func() *models.CdmData {
		storedMu.RLock()
		defer storedMu.RUnlock()
		return stored.Clone()
	}
	saveStored := func(data *models.CdmData) {
		storedMu.Lock()
		defer storedMu.Unlock()
		stored = data.Clone()
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  loadStored(),
			}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
			return loadStored(), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			saveStored(data)
			return 1, nil
		},
		ListByOriginFn: func(_ context.Context, _ int32, origin string) ([]*models.Strip, error) {
			assert.Equal(t, "EKCH", origin)
			return []*models.Strip{{
				Callsign: callsign,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  loadStored(),
			}}, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			assert.Equal(t, sessionID, id)
			return &models.Session{
				ID: id,
				ActiveRunways: pkgModels.ActiveRunways{
					DepartureRunways: []string{runway},
				},
			}, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	euroscopeHub := &testutil.MockEuroscopeHub{}
	configStore := NewCdmConfigStore("", "", "", time.Minute, CdmConfigDefaults{}, newFailingHTTPClient())
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, frontendHub, euroscopeHub)

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)
	setTestCdmEuroscope(service, euroscopeHub)
	service.SetConfigProvider(configStore)
	service.SetSequenceService(sequenceService)

	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		current := loadStored()
		return current.Tsat != nil &&
			*current.Tsat != "" &&
			current.Status != nil &&
			*current.Status == "REA" &&
			(current.Phase == nil || *current.Phase == "") &&
			!current.NeedsLocalRecalculation()
	}, time.Second, 10*time.Millisecond)
	require.Len(t, frontendHub.CdmWaits, 1)
	assert.Equal(t, callsign, frontendHub.CdmWaits[0].Callsign)
}

func stringPtr(value string) *string {
	return &value
}

func TestHandleTobtUpdate_PersistsAuthoritativeOverride(t *testing.T) {
	const sessionID = int32(31)
	const callsign = "EIN123"
	updatedTobt := time.Now().UTC().Add(20 * time.Minute).Format("1504")

	existing := &models.CdmData{
		Eobt: stringPtr("1000"),
		Tobt: stringPtr("1005"),
	}

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return existing.Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleTobtUpdate(context.Background(), sessionID, callsign, updatedTobt, "EKCH_SP_GND", "master")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Tobt)
	assert.Equal(t, updatedTobt, *persisted.Tobt)
	require.NotNil(t, persisted.TobtSetBy)
	assert.Equal(t, "EKCH_SP_GND", *persisted.TobtSetBy)
	require.NotNil(t, persisted.TobtConfirmedBy)
	assert.Equal(t, models.TobtConfirmedByATC, *persisted.TobtConfirmedBy)
	assert.True(t, persisted.TobtManuallyConfirmed)
	assert.False(t, persisted.TobtAutoSynced)
	assert.True(t, persisted.Recalculate)

	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, updatedTobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestPilotTobtUpdateSurvivesMasterViffSynchronization(t *testing.T) {
	const sessionID = int32(31)
	const callsign = "SAS123"
	flight := &models.CdmData{Tobt: stringPtr("1935"), Tsat: stringPtr("1940"), Ttot: stringPtr("1952")}
	strip := &models.Strip{Callsign: callsign, Origin: "EKCH"}
	service := newTestCdmService(NewClient(), &testutil.MockStripRepository{
		GetByCallsignFn:         func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
		GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return flight.Clone(), nil },
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			flight = data.Clone()
			return 1, nil
		},
	}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	require.NoError(t, service.HandleTobtUpdate(context.Background(), sessionID, callsign, "2000", "EFB:1234567", "PILOT"))
	require.Equal(t, "2000", valueOrEmpty(flight.Tobt))
	require.Equal(t, "EFB:1234567", valueOrEmpty(flight.TobtSetBy))
	require.Equal(t, models.TobtConfirmedByPilot, valueOrEmpty(flight.TobtConfirmedBy))

	remote := IFPSData{Callsign: callsign, TOBT: "1935", CDMData: CDMData{TOBT: "1935", TSAT: "194000", TTOT: "195200"}}
	updated, _, err := service.mergeMasterViffFlight(context.Background(), sessionID, callsign, flight, remote, "", "")
	require.NoError(t, err)
	require.Equal(t, "2000", valueOrEmpty(updated.Tobt), "a stale remote TOBT must not replace the pilot's authoritative update")
	require.True(t, updated.NeedsLocalRecalculation())
	updated.Tsat, updated.Ttot = stringPtr("2000"), stringPtr("2012")
	updated.ClearLocalRecalculationPending()
	state, ok := buildViffPushState(callsign, strip, updated)
	require.True(t, ok)
	require.Equal(t, "200000", state.Params.Tobt, "master synchronization must export the new pilot TOBT, never the previous local value")
}

func TestHandleTobtUpdate_EarlierValueRequestsImprovement(t *testing.T) {
	const sessionID = int32(142)
	const callsign = "SAS124"

	pastTobt := time.Now().UTC().Add(-20 * time.Minute).Format("1504")
	currentTobt := "1030"
	tsat := time.Now().UTC().Add(20 * time.Minute).Format("1504")

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Tobt: &currentTobt,
				Tsat: &tsat,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleTobtUpdate(context.Background(), sessionID, callsign, pastTobt, "EKCH_SP_GND", "master")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Tobt)
	assert.Equal(t, pastTobt, *persisted.Tobt)
	assert.True(t, persisted.TobtManuallyConfirmed)
	assert.False(t, persisted.TobtAutoSynced)
	assert.True(t, persisted.Recalculate)
	assert.Equal(t, models.CdmRecalculationImproveOnly, persisted.RecalculationMode)
	require.NotNil(t, persisted.Tsat)
	assert.Equal(t, tsat, *persisted.Tsat)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, pastTobt, frontendHub.CdmUpdates[0].Tobt)
	assert.Equal(t, tsat, frontendHub.CdmUpdates[0].Tsat)
}

func TestHandleEobtUpdate_SyncsLaterFutureTobtAndMarksRecalculation(t *testing.T) {
	const sessionID = int32(143)
	const callsign = "SAS125"

	currentEobt := "1000"
	currentTobt := time.Now().UTC().Add(10 * time.Minute).Format("1504")
	futureEobt := time.Now().UTC().Add(20 * time.Minute).Format("1504")

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Eobt: &currentEobt,
				Tobt: &currentTobt,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, futureEobt, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Eobt)
	require.NotNil(t, persisted.Tobt)
	assert.Equal(t, futureEobt, *persisted.Eobt)
	assert.Equal(t, futureEobt, *persisted.Tobt)
	assert.Nil(t, persisted.TobtSetBy)
	assert.Nil(t, persisted.TobtConfirmedBy)
	assert.True(t, persisted.TobtAutoSynced)
	assert.False(t, persisted.TobtManuallyConfirmed)
	assert.True(t, persisted.Recalculate)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, futureEobt, frontendHub.CdmUpdates[0].Eobt)
	assert.Equal(t, futureEobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestHandleEobtUpdate_EarlierFutureValueStillSyncsTobtAndMarksRecalculation(t *testing.T) {
	const sessionID = int32(144)
	const callsign = "SAS126"

	currentEobt := "1000"
	currentTobt := time.Now().UTC().Add(30 * time.Minute).Format("1504")
	earlierFutureEobt := time.Now().UTC().Add(20 * time.Minute).Format("1504")

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Eobt: &currentEobt,
				Tobt: &currentTobt,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, earlierFutureEobt, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Eobt)
	require.NotNil(t, persisted.Tobt)
	assert.Equal(t, earlierFutureEobt, *persisted.Eobt)
	assert.Equal(t, earlierFutureEobt, *persisted.Tobt)
	assert.True(t, persisted.TobtAutoSynced)
	assert.False(t, persisted.TobtManuallyConfirmed)
	assert.True(t, persisted.Recalculate)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, earlierFutureEobt, frontendHub.CdmUpdates[0].Eobt)
	assert.Equal(t, earlierFutureEobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestHandleEobtUpdate_PastValueDoesNotSyncTobtOrMarkRecalculation(t *testing.T) {
	const sessionID = int32(144)
	const callsign = "SAS126"

	currentEobt := "1000"
	currentTobt := "1015"
	pastEobt := time.Now().UTC().Add(-20 * time.Minute).Format("1504")

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Eobt: &currentEobt,
				Tobt: &currentTobt,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, pastEobt, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Eobt)
	require.NotNil(t, persisted.Tobt)
	assert.Equal(t, pastEobt, *persisted.Eobt)
	assert.Equal(t, currentTobt, *persisted.Tobt)
	assert.False(t, persisted.Recalculate)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, pastEobt, frontendHub.CdmUpdates[0].Eobt)
	assert.Equal(t, currentTobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestHandleEobtUpdate_ExpiredTsatMarksRecalculationAndStillSyncsTobt(t *testing.T) {
	const sessionID = int32(145)
	const callsign = "SAS127"

	currentEobt := "1000"
	currentTobt := time.Now().UTC().Add(20 * time.Minute).Format("1504")
	earlierFutureEobt := time.Now().UTC().Add(10 * time.Minute).Format("1504")
	expiredTsat := time.Now().UTC().Add(-10 * time.Minute).Format("1504")

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Eobt: &currentEobt,
				Tobt: &currentTobt,
				Tsat: &expiredTsat,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, earlierFutureEobt, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Eobt)
	require.NotNil(t, persisted.Tobt)
	assert.Equal(t, earlierFutureEobt, *persisted.Eobt)
	assert.Equal(t, earlierFutureEobt, *persisted.Tobt)
	assert.True(t, persisted.TobtAutoSynced)
	assert.False(t, persisted.TobtManuallyConfirmed)
	assert.True(t, persisted.Recalculate)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, earlierFutureEobt, frontendHub.CdmUpdates[0].Eobt)
	assert.Equal(t, earlierFutureEobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestHandleEobtUpdate_MasterSession_ClampsFarFutureValueSyncsBackAndMarksReason(t *testing.T) {
	const sessionID = int32(146)
	const callsign = "SAS128"
	const masterCid = "123456"
	now := time.Now().UTC()
	currentEobt := "1000"
	currentTobt := addMinutes(timeToClock(now), 20)
	rawFutureEobt := truncateCDMClockValue(addMinutes(timeToClock(now), 60))
	expectedClamped := truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget))

	initial := (&models.CdmData{
		Eobt: &currentEobt,
		Tobt: testStringPtr(currentTobt),
	}).Normalize()
	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			if persisted != nil {
				return persisted.Clone(), nil
			}
			return initial.Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	controllerRepo := &testutil.MockControllerRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Controller, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, "EKCH_A_TWR", callsign)
			return &models.Controller{Cid: testStringPtr(masterCid)}, nil
		},
	}
	euroscopeHub := &testutil.MockEuroscopeHub{
		GetMasterCallsignFn: func(int32) string {
			return "EKCH_A_TWR"
		},
	}

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, controllerRepo)
	service.client.isValid = false
	setTestCdmEuroscope(service, euroscopeHub)
	markSessionNonLive(service, sessionID)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, rawFutureEobt, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	assert.Equal(t, expectedClamped, valueOrEmpty(persisted.Eobt))
	assert.Equal(t, expectedClamped, valueOrEmpty(persisted.Tobt))
	assert.True(t, persisted.TobtAutoSynced)
	assert.False(t, persisted.TobtManuallyConfirmed)
	assert.Empty(t, valueOrEmpty(persisted.TobtConfirmedBy))
	assert.True(t, persisted.Recalculate)
	require.NotNil(t, persisted.Calculation)
	require.Len(t, persisted.Calculation.ReasonMarkers, 1)
	assert.Equal(t, eobtCappedReasonKind, persisted.Calculation.ReasonMarkers[0].Kind)
	assert.Equal(t, eobtCappedReasonMessage, persisted.Calculation.ReasonMarkers[0].Message)
	require.Len(t, euroscopeHub.Eobts, 1)
	assert.Equal(t, masterCid, euroscopeHub.Eobts[0].Cid)
	assert.Equal(t, expectedClamped, euroscopeHub.Eobts[0].Eobt)
}

func TestPrepareEuroscopeEobtSync_MasterSessionClampsBeforeInitialSequenceAndLeavesTobtUnconfirmed(t *testing.T) {
	const sessionID = int32(146)
	now := time.Date(2026, time.July, 13, 10, 0, 0, 0, time.UTC)
	rawFutureEobt := truncateCDMClockValue(addMinutes(timeToClock(now), 60))
	expectedClamped := truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget))

	service := newTestCdmService(newTestClientWithAirportMasters(nil), &testutil.MockStripRepository{}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})

	updated, corrected, clamped := service.PrepareEuroscopeEobtSync(sessionID, &models.CdmData{}, rawFutureEobt, now)

	require.True(t, clamped)
	assert.Equal(t, expectedClamped, corrected)
	assert.Equal(t, expectedClamped, valueOrEmpty(updated.Eobt))
	assert.Equal(t, expectedClamped, valueOrEmpty(updated.Tobt))
	assert.True(t, updated.TobtAutoSynced)
	assert.False(t, updated.TobtManuallyConfirmed)
	assert.Empty(t, valueOrEmpty(updated.TobtConfirmedBy))
	assert.Empty(t, valueOrEmpty(updated.TobtSetBy))
	assert.True(t, updated.Recalculate)
	require.NotNil(t, updated.Calculation)
	require.Len(t, updated.Calculation.ReasonMarkers, 1)
	assert.Equal(t, eobtCappedReasonKind, updated.Calculation.ReasonMarkers[0].Kind)
}

func TestPrepareEuroscopeEobtSync_MasterSessionClampsSweatboxZeroEobt(t *testing.T) {
	const sessionID = int32(147)
	now := time.Date(2026, time.July, 24, 21, 37, 58, 0, time.UTC)
	expectedClamped := truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget))

	service := newTestCdmService(newTestClientWithAirportMasters(nil), &testutil.MockStripRepository{}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})

	updated, corrected, clamped := service.PrepareEuroscopeEobtSync(sessionID, &models.CdmData{}, "0", now)

	require.True(t, clamped)
	assert.Equal(t, "2207", expectedClamped)
	assert.Equal(t, expectedClamped, corrected)
	assert.Equal(t, expectedClamped, valueOrEmpty(updated.Eobt))
	assert.Equal(t, expectedClamped, valueOrEmpty(updated.Tobt))
	assert.True(t, updated.TobtAutoSynced)
	assert.True(t, updated.Recalculate)
}

func TestPrepareEuroscopeEobtSync_ClearsLegacyAutoConfirmationButPreservesManualConfirmation(t *testing.T) {
	const sessionID = int32(149)
	now := time.Date(2026, time.July, 13, 10, 0, 0, 0, time.UTC)
	previousEobt := truncateCDMClockValue(addMinutes(timeToClock(now), 15))
	rawFutureEobt := truncateCDMClockValue(addMinutes(timeToClock(now), 60))
	expectedClamped := truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget))
	atc := models.TobtConfirmedByATC
	pilot := models.TobtConfirmedByPilot
	setBy := "EKCH_CL_DEL"

	service := newTestCdmService(newTestClientWithAirportMasters(nil), &testutil.MockStripRepository{}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})

	t.Run("legacy auto-follow metadata is cleared", func(t *testing.T) {
		updated, corrected, clamped := service.PrepareEuroscopeEobtSync(sessionID, &models.CdmData{
			Eobt:            &previousEobt,
			Tobt:            &previousEobt,
			TobtSetBy:       &setBy,
			TobtConfirmedBy: &atc,
		}, rawFutureEobt, now)

		require.True(t, clamped)
		assert.Equal(t, expectedClamped, corrected)
		assert.Equal(t, expectedClamped, valueOrEmpty(updated.Tobt))
		assert.True(t, updated.TobtAutoSynced)
		assert.False(t, updated.TobtManuallyConfirmed)
		assert.Empty(t, valueOrEmpty(updated.TobtConfirmedBy))
		assert.Empty(t, valueOrEmpty(updated.TobtSetBy))
	})

	t.Run("manual confirmation remains protected", func(t *testing.T) {
		updated, corrected, clamped := service.PrepareEuroscopeEobtSync(sessionID, &models.CdmData{
			Eobt:                  &previousEobt,
			Tobt:                  &previousEobt,
			TobtSetBy:             &setBy,
			TobtConfirmedBy:       &pilot,
			TobtManuallyConfirmed: true,
		}, rawFutureEobt, now)

		require.True(t, clamped)
		assert.Equal(t, expectedClamped, corrected)
		assert.Equal(t, expectedClamped, valueOrEmpty(updated.Eobt))
		assert.Equal(t, previousEobt, valueOrEmpty(updated.Tobt))
		assert.False(t, updated.TobtAutoSynced)
		assert.True(t, updated.TobtManuallyConfirmed)
		assert.Equal(t, models.TobtConfirmedByPilot, valueOrEmpty(updated.TobtConfirmedBy))
		assert.Equal(t, setBy, valueOrEmpty(updated.TobtSetBy))
	})
}

func TestHandleEobtUpdate_MasterSession_ClampsEmptyValueToNowPlus30(t *testing.T) {
	const sessionID = int32(149)
	const callsign = "SAS131"
	const masterCid = "123457"
	now := time.Now().UTC()
	currentEobt := "1000"
	currentTobt := addMinutes(timeToClock(now), 20)
	expectedClamped := truncateCDMClockValue(addMinutes(timeToClock(now), masterEobtClampTarget))

	initial := (&models.CdmData{
		Eobt: &currentEobt,
		Tobt: testStringPtr(currentTobt),
	}).Normalize()
	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			if persisted != nil {
				return persisted.Clone(), nil
			}
			return initial.Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	controllerRepo := &testutil.MockControllerRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Controller, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, "EKCH_A_TWR", callsign)
			return &models.Controller{Cid: testStringPtr(masterCid)}, nil
		},
	}
	euroscopeHub := &testutil.MockEuroscopeHub{
		GetMasterCallsignFn: func(int32) string {
			return "EKCH_A_TWR"
		},
	}

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, controllerRepo)
	service.client.isValid = false
	setTestCdmEuroscope(service, euroscopeHub)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, "", "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	assert.Equal(t, expectedClamped, valueOrEmpty(persisted.Eobt))
	assert.Equal(t, expectedClamped, valueOrEmpty(persisted.Tobt))
	assert.True(t, persisted.TobtAutoSynced)
	assert.False(t, persisted.TobtManuallyConfirmed)
	assert.Empty(t, valueOrEmpty(persisted.TobtConfirmedBy))
	assert.True(t, persisted.Recalculate)
	require.NotNil(t, persisted.Calculation)
	require.Len(t, persisted.Calculation.ReasonMarkers, 1)
	assert.Equal(t, eobtCappedReasonKind, persisted.Calculation.ReasonMarkers[0].Kind)
	assert.Equal(t, eobtCappedReasonMessage, persisted.Calculation.ReasonMarkers[0].Message)
	require.Len(t, euroscopeHub.Eobts, 1)
	assert.Equal(t, masterCid, euroscopeHub.Eobts[0].Cid)
	assert.Equal(t, expectedClamped, euroscopeHub.Eobts[0].Eobt)
}

func TestHandleEobtUpdate_DoesNotOverwriteConfirmedTobt(t *testing.T) {
	testCases := []struct {
		name              string
		confirmedBy       string
		currentTobt       string
		expectRecalculate bool
	}{
		{
			name:              "pilot confirmed",
			confirmedBy:       models.TobtConfirmedByPilot,
			currentTobt:       time.Now().UTC().Add(10 * time.Minute).Format("1504"),
			expectRecalculate: true,
		},
		{
			name:              "atc confirmed",
			confirmedBy:       models.TobtConfirmedByATC,
			currentTobt:       time.Now().UTC().Add(10 * time.Minute).Format("1504"),
			expectRecalculate: true,
		},
		{
			name:              "pilot confirmed midnight",
			confirmedBy:       models.TobtConfirmedByPilot,
			currentTobt:       "0000",
			expectRecalculate: true,
		},
		{
			name:              "atc confirmed midnight",
			confirmedBy:       models.TobtConfirmedByATC,
			currentTobt:       "0000",
			expectRecalculate: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			const sessionID = int32(148)
			const callsign = "SAS130"

			currentEobt := "1000"
			currentTobt := tc.currentTobt
			futureEobt := time.Now().UTC().Add(20 * time.Minute).Format("1504")
			confirmedBy := tc.confirmedBy

			var persisted *models.CdmData
			stripRepo := &testutil.MockStripRepository{
				GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
					assert.Equal(t, sessionID, session)
					assert.Equal(t, callsign, cs)
					return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
				},
				GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
					assert.Equal(t, sessionID, session)
					assert.Equal(t, callsign, cs)
					return (&models.CdmData{
						Eobt:                  &currentEobt,
						Tobt:                  &currentTobt,
						TobtConfirmedBy:       &confirmedBy,
						TobtManuallyConfirmed: true,
					}).Normalize(), nil
				},
				SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
					assert.Equal(t, sessionID, session)
					assert.Equal(t, callsign, cs)
					persisted = data.Clone()
					return 1, nil
				},
			}

			frontendHub := &testutil.MockFrontendHub{}
			service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
			service.client.isValid = false
			setTestCdmFrontend(service, frontendHub)

			err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, futureEobt, "EKCH_CL_DEL", "ATC")
			require.NoError(t, err)

			require.NotNil(t, persisted)
			assert.Equal(t, futureEobt, valueOrEmpty(persisted.Eobt))
			assert.Equal(t, currentTobt, valueOrEmpty(persisted.Tobt))
			assert.Equal(t, tc.confirmedBy, valueOrEmpty(persisted.TobtConfirmedBy))
			assert.True(t, persisted.TobtManuallyConfirmed)
			assert.False(t, persisted.TobtAutoSynced)
			assert.Equal(t, tc.expectRecalculate, persisted.Recalculate)
			require.Len(t, frontendHub.CdmUpdates, 1)
			assert.Equal(t, futureEobt, frontendHub.CdmUpdates[0].Eobt)
			assert.Equal(t, currentTobt, frontendHub.CdmUpdates[0].Tobt)
		})
	}
}

func TestHandleEobtUpdate_LegacyAutoSyncedTobtContinuesFollowingEobt(t *testing.T) {
	const sessionID = int32(151)
	const callsign = "SAS133"

	currentEobt := time.Now().UTC().Add(25 * time.Minute).Format("1504")
	currentTobt := currentEobt
	nextEobt := time.Now().UTC().Add(15 * time.Minute).Format("1504")
	confirmedBy := models.TobtConfirmedByATC
	setBy := "EKCH_CL_DEL"

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Eobt:            &currentEobt,
				Tobt:            &currentTobt,
				TobtSetBy:       &setBy,
				TobtConfirmedBy: &confirmedBy,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleEobtUpdate(context.Background(), sessionID, callsign, nextEobt, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	assert.Equal(t, nextEobt, valueOrEmpty(persisted.Eobt))
	assert.Equal(t, nextEobt, valueOrEmpty(persisted.Tobt))
	assert.True(t, persisted.TobtAutoSynced)
	assert.False(t, persisted.TobtManuallyConfirmed)
	assert.Empty(t, valueOrEmpty(persisted.TobtConfirmedBy))
	assert.True(t, persisted.Recalculate)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, nextEobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestHandleTobtUpdate_SameValueConvertsAutoSyncedTobtToManualConfirmation(t *testing.T) {
	const sessionID = int32(152)
	const callsign = "SAS134"

	currentTobt := time.Now().UTC().Add(-20 * time.Minute).Format("1504")
	currentEobt := currentTobt

	var persisted *models.CdmData
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Eobt:           &currentEobt,
				Tobt:           &currentTobt,
				TobtAutoSynced: true,
			}).Normalize(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			persisted = data.Clone()
			return 1, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleTobtUpdate(context.Background(), sessionID, callsign, currentTobt, "EKCH_SP_GND", "master")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	assert.Equal(t, currentTobt, valueOrEmpty(persisted.Tobt))
	assert.Equal(t, "EKCH_SP_GND", valueOrEmpty(persisted.TobtSetBy))
	assert.Equal(t, models.TobtConfirmedByATC, valueOrEmpty(persisted.TobtConfirmedBy))
	assert.True(t, persisted.TobtManuallyConfirmed)
	assert.False(t, persisted.TobtAutoSynced)
	assert.True(t, persisted.Recalculate)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, currentTobt, frontendHub.CdmUpdates[0].Tobt)
}

func TestHandleClxTobtUpdate_BroadcastsFinalCalculatedCdmData(t *testing.T) {
	const sessionID = int32(44)
	const callsign = "SAS654"
	const airport = "EKCH"
	runway := "22L"
	tobt := time.Now().UTC().Add(20 * time.Minute).Format("1504")

	eobt := "1000"
	stored := (&models.CdmData{Eobt: &eobt}).Normalize()
	stripForState := func() *models.Strip {
		return &models.Strip{
			Callsign: callsign,
			Session:  sessionID,
			Origin:   airport,
			Runway:   &runway,
			CdmData:  stored.Clone(),
		}
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return stripForState(), nil
		},
		ListByOriginFn: func(_ context.Context, session int32, origin string) ([]*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, airport, origin)
			return []*models.Strip{stripForState()}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return stored.Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			stored = data.Clone()
			return 1, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			assert.Equal(t, sessionID, id)
			return &models.Session{
				ID: id,
				ActiveRunways: pkgModels.ActiveRunways{
					DepartureRunways: []string{runway},
				},
			}, nil
		},
	}
	frontendHub := &testutil.MockFrontendHub{}
	configStore := NewCdmConfigStore("", "", "", time.Minute, CdmConfigDefaults{}, newFailingHTTPClient())
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, frontendHub, nil)

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)
	service.SetConfigProvider(configStore)
	service.SetSequenceService(sequenceService)

	err := service.HandleClxTobtUpdate(context.Background(), sessionID, callsign, tobt, "EKCH_SP_GND", "ATC")
	require.NoError(t, err)

	assert.Equal(t, tobt, *stored.Tobt)
	assert.False(t, stored.NeedsLocalRecalculation())
	require.NotNil(t, stored.Tsat)
	require.NotNil(t, stored.Ttot)

	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, callsign, frontendHub.CdmUpdates[0].Callsign)
	assert.Equal(t, tobt, frontendHub.CdmUpdates[0].Tobt)
	assert.Equal(t, truncateCDMClockValue(*stored.Tsat), frontendHub.CdmUpdates[0].Tsat)
	assert.Equal(t, truncateCDMClockValue(*stored.Ttot), frontendHub.CdmUpdates[0].Event.Ttot)
}

func TestHandleClxTobtUpdate_BroadcastsOtherFlightsMovedByRecalculation(t *testing.T) {
	const sessionID = int32(45)
	const airport = "EKCH"
	const runway = "22L"
	const editedCallsign = "SASEDIT"
	const pendingCallsign = "SASPENDING"

	now := time.Now().UTC().Truncate(time.Minute)
	editedTobt := now.Add(20 * time.Minute).Format("1504")
	pendingTobt := now.Add(21 * time.Minute).Format("1504")
	euroscopeSeenAt := now
	stored := map[string]*models.CdmData{
		editedCallsign:  (&models.CdmData{Eobt: stringPtr(editedTobt)}).Normalize(),
		pendingCallsign: (&models.CdmData{Tobt: stringPtr(pendingTobt), Recalculate: true, RecalculationMode: models.CdmRecalculationRequired}).Normalize(),
	}
	stripForState := func(callsign string) *models.Strip {
		return &models.Strip{
			Callsign:        callsign,
			Session:         sessionID,
			Origin:          airport,
			Runway:          stringPtr(runway),
			EuroscopeSeenAt: &euroscopeSeenAt,
			CdmData:         stored[callsign].Clone(),
		}
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, callsign string) (*models.Strip, error) {
			return stripForState(callsign), nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, callsign string) (*models.CdmData, error) {
			return stored[callsign].Clone(), nil
		},
		ListByOriginFn: func(context.Context, int32, string) ([]*models.Strip, error) {
			return []*models.Strip{stripForState(editedCallsign), stripForState(pendingCallsign)}, nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, callsign string, data *models.CdmData) (int64, error) {
			stored[callsign] = data.Clone()
			return 1, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{GetByIDFn: func(context.Context, int32) (*models.Session, error) {
		return &models.Session{ID: sessionID, Airport: airport, ActiveRunways: pkgModels.ActiveRunways{DepartureRunways: []string{runway}}}, nil
	}}
	frontendHub := &testutil.MockFrontendHub{}
	euroscopeHub := &testutil.MockEuroscopeHub{}
	configStore := NewCdmConfigStore("", "", "", 0, CdmConfigDefaults{}, nil)
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, frontendHub, euroscopeHub)
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)
	setTestCdmEuroscope(service, euroscopeHub)
	service.SetConfigProvider(configStore)
	service.SetSequenceService(sequenceService)

	if err := service.HandleClxTobtUpdate(context.Background(), sessionID, editedCallsign, editedTobt, "EKCH_SP_GND", "ATC"); err != nil {
		t.Fatalf("HandleClxTobtUpdate returned error: %v", err)
	}
	if len(frontendHub.CdmUpdates) != 2 {
		t.Fatalf("expected both recalculated flights to be published, got %#v", frontendHub.CdmUpdates)
	}
	if len(euroscopeHub.Broadcasts) != 2 {
		t.Fatalf("expected both recalculated flights to reach EuroScope, got %#v", euroscopeHub.Broadcasts)
	}
}

func TestHandleManualCtot_BroadcastsEffectiveFrontendCtot(t *testing.T) {
	const sessionID = int32(43)
	const callsign = "SAS321"

	stored := (&models.CdmData{}).Normalize()
	frontendHub := &testutil.MockFrontendHub{}
	service := newTestCdmService(
		newTestClientWithAirportMasters(nil),
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				return &models.Strip{Callsign: cs, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				return stored.Clone(), nil
			},
			SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				stored = data.Clone()
				return 1, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	setTestCdmFrontend(service, frontendHub)

	err := service.HandleManualCtot(context.Background(), sessionID, callsign, "1045")
	require.NoError(t, err)

	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, "1045", frontendHub.CdmUpdates[0].Ctot)
	assert.True(t, stored.Recalculate)
	assert.NotNil(t, stored.Ctot)
	assert.Equal(t, "1045", *stored.Ctot)
	assert.NotNil(t, stored.CtotSource)
	assert.Equal(t, models.CtotSourceManual, *stored.CtotSource)
}

func TestSyncAsatForGroundState_SetsAndClearsCanonicalAsat(t *testing.T) {
	const sessionID = int32(42)
	const callsign = "SAS123"

	var stored = (&models.CdmData{}).Normalize()
	euroscopeHub := &testutil.MockEuroscopeHub{}
	service := newTestCdmService(
		newTestClientWithAirportMasters(nil),
		withMilestoneAcknowledgements(&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				return &models.Strip{Callsign: cs, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				return stored.Clone(), nil
			},
			SetCdmDataFn: func(_ context.Context, session int32, cs string, data *models.CdmData) (int64, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				stored = data.Clone()
				return 1, nil
			},
		}),
		milestoneTestSessions(),
		&testutil.MockControllerRepository{},
	)
	setTestCdmEuroscope(service, euroscopeHub)
	markSessionNonLive(service, sessionID)

	err := service.SyncAsatForGroundState(context.Background(), sessionID, callsign, "PUSH")
	require.NoError(t, err)
	require.NotNil(t, stored.Asat)
	assert.Regexp(t, `^\d{4}$`, *stored.Asat)

	err = service.SyncAsatForGroundState(context.Background(), sessionID, callsign, "AIRB")
	require.NoError(t, err)
	assert.Nil(t, stored.Asat)

	require.Len(t, euroscopeHub.Broadcasts, 2)
	lastEvent, ok := euroscopeHub.Broadcasts[len(euroscopeHub.Broadcasts)-1].(euroscopeEvents.CdmUpdateEvent)
	require.True(t, ok)
	assert.Equal(t, "", lastEvent.Asat)
}

func TestPushTobt_UsesTaxiMinutesWithoutResolvingMasterPosition(t *testing.T) {
	const sessionID = int32(32)
	const callsign = "EIN456"

	var requestPath string
	var requestQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath = r.URL.Path
		requestQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("true"))
	}))
	defer server.Close()

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
	)

	service := newTestCdmService(
		client,
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				return &models.Strip{Callsign: cs, Origin: "EKCH", Runway: stringPtr("22R")}, nil
			},
		},
		&testutil.MockSessionRepository{
			GetByIDFn: func(context.Context, int32) (*models.Session, error) {
				t.Fatalf("PushTobt should not resolve an airport master position")
				return nil, nil
			},
		},
		&testutil.MockControllerRepository{},
	)

	service.SetConfigProvider(&stubConfigProvider{
		config: &CdmAirportConfig{
			Airport:            "EKCH",
			DefaultTaxiMinutes: 10,
			TaxiZones: []CdmTaxiZone{
				{Airport: "EKCH", Runway: "22R", Minutes: 12},
			},
		},
	})
	markSessionLive(service, sessionID)

	err := service.PushTobt(context.Background(), sessionID, callsign, "1030")
	require.NoError(t, err)
	assert.Equal(t, "/ifps/dpi", requestPath)
	assert.Contains(t, requestQuery, "callsign=EIN456")
	assert.Contains(t, requestQuery, "value=OBT%2F1030%2F12")
}

func TestPushTobt_UsesPersistedCalculationTaxiMinutes(t *testing.T) {
	const sessionID = int32(33)
	const callsign = "SAS789"
	taxiMinutes := 14
	zero := 0.0

	var requestQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("true"))
	}))
	defer server.Close()

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
	)

	service := newTestCdmService(
		client,
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
				assert.Equal(t, sessionID, session)
				assert.Equal(t, callsign, cs)
				return &models.Strip{
					Callsign: callsign,
					Origin:   "EKCH",
					Runway:   stringPtr("22R"),
					CdmData: (&models.CdmData{
						Calculation: &models.CdmCalculation{
							TaxiMinutes: &taxiMinutes,
							TaxiRunway:  stringPtr("22R"),
						},
					}).Normalize(),
					PositionLatitude:  &zero,
					PositionLongitude: &zero,
				}, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)

	service.SetConfigProvider(&stubConfigProvider{
		config: &CdmAirportConfig{
			Airport:            "EKCH",
			DefaultTaxiMinutes: 10,
			TaxiZones: []CdmTaxiZone{
				{Airport: "EKCH", Runway: "22R", Minutes: 12},
			},
		},
	})
	markSessionLive(service, sessionID)

	err := service.PushTobt(context.Background(), sessionID, callsign, "1030")
	require.NoError(t, err)
	assert.Contains(t, requestQuery, "value=OBT%2F1030%2F14")
}

func TestSchedulePeriodicRecalculate_TriggersAllAirportSessions(t *testing.T) {
	const ekchSessionID = int32(7)
	const sweatboxSessionID = int32(8)

	sessions := map[int32]*models.Session{
		ekchSessionID:     {ID: ekchSessionID, Name: "LIVE", Airport: "EKCH"},
		sweatboxSessionID: {ID: sweatboxSessionID, Name: "SWEATBOX", Airport: "EKCH"},
	}

	var (
		mu           sync.Mutex
		recalculated = map[int32]int{}
	)

	stripRepo := &testutil.MockStripRepository{
		ListByOriginFn: func(_ context.Context, session int32, origin string) ([]*models.Strip, error) {
			mu.Lock()
			defer mu.Unlock()
			recalculated[session]++
			assert.Equal(t, "EKCH", origin)
			return nil, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		ListFn: func(context.Context) ([]*models.Session, error) {
			return []*models.Session{
				sessions[ekchSessionID],
				sessions[sweatboxSessionID],
				{ID: 9, Name: "PLAYBACK", Airport: ""},
			}, nil
		},
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			return sessions[id], nil
		},
	}

	configStore := NewCdmConfigStore("", "", "", 0, CdmConfigDefaults{}, nil)
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, &testutil.MockFrontendHub{}, &testutil.MockEuroscopeHub{})

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	service.debouncer = newRecalcDebouncer(time.Millisecond)
	service.SetSequenceService(sequenceService)

	// Mark both sessions as master so TriggerRecalculate proceeds.

	err := service.schedulePeriodicRecalculate(context.Background())
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return recalculated[ekchSessionID] == 1 && recalculated[sweatboxSessionID] == 1
	}, time.Second, 10*time.Millisecond)
}

func TestHandleReadyRequest_WithoutValidClient_PersistsReadyWhenNoTobtChangeNeeded(t *testing.T) {
	const callsign = "NOZ938"
	const sessionID = int32(44)

	pastTobt := time.Now().UTC().Add(-5 * time.Minute).Format("1504")
	var persisted *models.CdmData

	service := newTestCdmService(
		newTestClientWithAirportMasters(nil),
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
				return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
				if persisted != nil {
					return persisted.Clone(), nil
				}
				return (&models.CdmData{Tobt: stringPtr(pastTobt)}).Normalize(), nil
			},
			SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
				persisted = data.Clone()
				return 1, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	service.client.isValid = false
	frontendHub := &testutil.MockFrontendHub{}
	setTestCdmFrontend(service, frontendHub)

	beforeNow := time.Now().UTC().Format("1504")
	require.NoError(t, service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC"))
	afterNow := time.Now().UTC().Format("1504")

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Status)
	assert.Equal(t, "REA", *persisted.Status)
	require.NotNil(t, persisted.Tobt)
	assert.Contains(t, []string{beforeNow, afterNow}, *persisted.Tobt)
	require.Len(t, frontendHub.CdmUpdates, 1)
	assert.Equal(t, "REA", frontendHub.CdmUpdates[len(frontendHub.CdmUpdates)-1].Event.Status)
	require.Len(t, frontendHub.CdmWaits, 1)
	assert.Equal(t, callsign, frontendHub.CdmWaits[0].Callsign)
}

func TestHandleReadyRequest_UpdatesFutureTobtToNow(t *testing.T) {
	const callsign = "SAS211"
	const sessionID = int32(211)

	futureTobt := time.Now().UTC().Add(15 * time.Minute).Format("1504")
	var persisted *models.CdmData

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
				return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
				if persisted != nil {
					return persisted.Clone(), nil
				}
				return (&models.CdmData{Tobt: stringPtr(futureTobt)}).Normalize(), nil
			},
			SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
				persisted = data.Clone()
				return 1, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	setTestCdmFrontend(service, &testutil.MockFrontendHub{})
	markSessionLive(service, sessionID)

	beforeNow := time.Now().UTC().Format("1504")
	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	afterNow := time.Now().UTC().Format("1504")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Tobt)
	assert.Contains(t, []string{beforeNow, afterNow}, *persisted.Tobt)
	require.NotNil(t, persisted.Status)
	assert.Equal(t, "REA", *persisted.Status)
	require.NotNil(t, persisted.TobtSetBy)
	assert.Equal(t, "EKCH_CL_DEL", *persisted.TobtSetBy)
	require.NotNil(t, persisted.TobtConfirmedBy)
	assert.Equal(t, models.TobtConfirmedByATC, *persisted.TobtConfirmedBy)
	assert.True(t, persisted.TobtManuallyConfirmed)
	assert.False(t, persisted.TobtAutoSynced)
}

func TestHandleReadyRequest_PreservesTobtWithinTsatWindow(t *testing.T) {
	const callsign = "SAS210"
	const sessionID = int32(210)

	previousTobt := time.Now().UTC().Add(15 * time.Minute).Format("1504")
	activeTsat := time.Now().UTC().Add(5 * time.Minute).Format("1504")
	var persisted *models.CdmData

	service := newTestCdmService(
		newTestClientWithAirportMasters(nil),
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
				return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
				if persisted != nil {
					return persisted.Clone(), nil
				}
				return (&models.CdmData{Tobt: stringPtr(previousTobt), Tsat: stringPtr(activeTsat)}).Normalize(), nil
			},
			SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
				persisted = data.Clone()
				return 1, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	service.client.isValid = false
	setTestCdmFrontend(service, &testutil.MockFrontendHub{})

	beforeNow := time.Now().UTC().Format("1504")
	require.NoError(t, service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC"))
	afterNow := time.Now().UTC().Format("1504")
	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Tobt)
	assert.Contains(t, []string{beforeNow, afterNow}, *persisted.Tobt)
	assert.Equal(t, activeTsat, valueOrEmpty(persisted.Tsat))
	require.NotNil(t, persisted.Status)
	assert.Equal(t, "REA", *persisted.Status)
}

func TestHandleReadyRequest_UpdatesPastTobtToNowWithActiveTsat(t *testing.T) {
	const callsign = "SAS212"
	const sessionID = int32(212)

	pastTobt := time.Now().UTC().Add(-5 * time.Minute).Format("1504")
	activeTsat := time.Now().UTC().Add(10 * time.Minute).Format("1504")
	previousAsrt := time.Now().UTC().Add(-5 * time.Minute).Format("1504")
	readyStatus := "REA"
	var persisted *models.CdmData

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
		&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
				return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
				if persisted != nil {
					return persisted.Clone(), nil
				}
				return (&models.CdmData{
					Tobt:   stringPtr(pastTobt),
					Tsat:   stringPtr(activeTsat),
					Asrt:   stringPtr(previousAsrt),
					Status: stringPtr(readyStatus),
				}).Normalize(), nil
			},
			SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
				persisted = data.Clone()
				return 1, nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	setTestCdmFrontend(service, &testutil.MockFrontendHub{})
	markSessionLive(service, sessionID)

	beforeNow := time.Now().UTC().Format("1504")
	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	afterNow := time.Now().UTC().Format("1504")
	require.NoError(t, err)

	require.NotNil(t, persisted)
	require.NotNil(t, persisted.Tobt)
	assert.Contains(t, []string{beforeNow, afterNow}, *persisted.Tobt)
	require.NotNil(t, persisted.Asrt)
	assert.Equal(t, previousAsrt, *persisted.Asrt)
	require.NotNil(t, persisted.Status)
	assert.Equal(t, "REA", *persisted.Status)
}

func TestHandleReadyRequest_AdoptsEarlierCandidate(t *testing.T) {
	const callsign = "SAS215"
	const sessionID = int32(215)
	runway := "22R"
	previousTobt := time.Now().UTC().Add(15 * time.Minute).Format("1504")
	previousTsat := previousTobt
	previousTtot := time.Now().UTC().Add(25 * time.Minute).Format("1504")

	stored := (&models.CdmData{
		Tobt: stringPtr(previousTobt),
		Tsat: stringPtr(previousTsat),
		Ttot: stringPtr(previousTtot),
	}).Normalize()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ifps/dpi", "/ifps/setCdmData":
			w.WriteHeader(http.StatusOK)
		case "/ifps/callsign":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("true"))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  stored.Clone(),
			}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
			return stored.Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			stored = data.Clone()
			return 1, nil
		},
		ListByOriginFn: func(_ context.Context, _ int32, origin string) ([]*models.Strip, error) {
			assert.Equal(t, "EKCH", origin)
			return []*models.Strip{{
				Callsign: callsign,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  stored.Clone(),
			}}, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			assert.Equal(t, sessionID, id)
			return &models.Session{
				ID: id,
				ActiveRunways: pkgModels.ActiveRunways{
					DepartureRunways: []string{runway},
				},
			}, nil
		},
	}

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
	)
	frontendHub := &testutil.MockFrontendHub{}
	configStore := NewCdmConfigStore("", "", "", time.Minute, CdmConfigDefaults{}, newFailingHTTPClient())
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, frontendHub, &testutil.MockEuroscopeHub{})

	service := newTestCdmService(client, stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	setTestCdmFrontend(service, frontendHub)
	service.SetConfigProvider(configStore)
	service.SetSequenceService(sequenceService)
	markSessionLive(service, sessionID)

	beforeNow := time.Now().UTC().Format("1504")
	require.NoError(t, service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC"))
	afterNow := time.Now().UTC().Format("1504")

	require.NotNil(t, stored.Tobt)
	assert.Contains(t, []string{beforeNow, afterNow}, *stored.Tobt)
	require.NotNil(t, stored.Eobt)
	assert.Equal(t, *stored.Tobt, *stored.Eobt)
	require.NotNil(t, stored.Tsat)
	assert.True(t, isEarlierClock(*stored.Tsat, previousTsat))
	require.NotNil(t, stored.Ttot)
	assert.True(t, isEarlierClock(*stored.Ttot, previousTtot))
	require.NotNil(t, stored.Status)
	assert.Equal(t, "REA", *stored.Status)
	assert.False(t, stored.NeedsLocalRecalculation())
	require.NotEmpty(t, frontendHub.CdmUpdates)
	lastUpdate := frontendHub.CdmUpdates[len(frontendHub.CdmUpdates)-1]
	assert.NotEmpty(t, lastUpdate.Tsat)
	assert.Equal(t, "REA", lastUpdate.Event.Status)
}

func TestHandleReadyRequest_MasterSessionUsesNextFreeGapWithoutMovingExistingFlights(t *testing.T) {
	const callsign = "SAS500"
	const sessionID = int32(500)
	runway := "22R"
	beforeNow := time.Now().UTC().Format("1504")
	afterNow := beforeNow

	firstTsat := beforeNow
	secondTsat := addMinutes(firstTsat, 2)
	thirdTsat := addMinutes(firstTsat, 4)

	stored := map[string]*models.CdmData{
		"SAS123": (&models.CdmData{
			Tobt:                  stringPtr(firstTsat),
			Tsat:                  stringPtr(firstTsat),
			Ttot:                  stringPtr(addMinutes(firstTsat, 10)),
			TobtManuallyConfirmed: true,
		}).Normalize(),
		"SAS456": (&models.CdmData{
			Tobt:                  stringPtr(secondTsat),
			Tsat:                  stringPtr(secondTsat),
			Ttot:                  stringPtr(addMinutes(secondTsat, 10)),
			TobtManuallyConfirmed: true,
		}).Normalize(),
		"SAS400": (&models.CdmData{
			Tobt:                  stringPtr(thirdTsat),
			Tsat:                  stringPtr(thirdTsat),
			Ttot:                  stringPtr(addMinutes(thirdTsat, 10)),
			TobtManuallyConfirmed: true,
		}).Normalize(),
		callsign: (&models.CdmData{
			Tobt: stringPtr(addMinutes(firstTsat, 20)),
			Tsat: stringPtr(addMinutes(firstTsat, 20)),
			Ttot: stringPtr(addMinutes(firstTsat, 30)),
		}).Normalize(),
	}
	var storedMu sync.RWMutex
	loadStored := func(callsign string) *models.CdmData {
		storedMu.RLock()
		defer storedMu.RUnlock()
		return stored[callsign].Clone()
	}
	saveStored := func(callsign string, data *models.CdmData) {
		storedMu.Lock()
		defer storedMu.Unlock()
		stored[callsign] = data.Clone()
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, cs string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: cs,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  loadStored(cs),
			}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, cs string) (*models.CdmData, error) {
			return loadStored(cs), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, cs string, data *models.CdmData) (int64, error) {
			saveStored(cs, data)
			return 1, nil
		},
		ListByOriginFn: func(_ context.Context, _ int32, origin string) ([]*models.Strip, error) {
			assert.Equal(t, "EKCH", origin)
			return []*models.Strip{
				{Callsign: "SAS123", Session: sessionID, Origin: "EKCH", Runway: &runway, CdmData: loadStored("SAS123")},
				{Callsign: "SAS456", Session: sessionID, Origin: "EKCH", Runway: &runway, CdmData: loadStored("SAS456")},
				{Callsign: "SAS400", Session: sessionID, Origin: "EKCH", Runway: &runway, CdmData: loadStored("SAS400")},
				{Callsign: callsign, Session: sessionID, Origin: "EKCH", Runway: &runway, CdmData: loadStored(callsign)},
			}, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			assert.Equal(t, sessionID, id)
			return &models.Session{
				ID: id,
				ActiveRunways: pkgModels.ActiveRunways{
					DepartureRunways: []string{runway},
				},
			}, nil
		},
	}

	frontendHub := &testutil.MockFrontendHub{}
	configStore := NewCdmConfigStore("", "", "", time.Minute, CdmConfigDefaults{}, newFailingHTTPClient())
	configStore.configs["EKCH"] = &CdmAirportConfig{
		Airport:            "EKCH",
		DefaultRate:        30,
		DefaultTaxiMinutes: 10,
	}
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, frontendHub, &testutil.MockEuroscopeHub{})

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	setTestCdmFrontend(service, frontendHub)
	service.SetConfigProvider(configStore)
	service.SetSequenceService(sequenceService)

	require.NoError(t, service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC"))
	afterNow = time.Now().UTC().Format("150405")
	require.Eventually(t, func() bool {
		return !loadStored(callsign).NeedsLocalRecalculation()
	}, time.Second, time.Millisecond)

	expectedTsats := []string{addMinutes(beforeNow, 6), addMinutes(afterNow, 6)}
	expectedTtots := []string{addMinutes(beforeNow, 16), addMinutes(afterNow, 16)}

	first := loadStored("SAS123")
	second := loadStored("SAS456")
	third := loadStored("SAS400")
	ready := loadStored(callsign)
	assert.Equal(t, firstTsat, *first.Tsat)
	assert.Equal(t, addMinutes(firstTsat, 10), *first.Ttot)
	assert.Equal(t, secondTsat, *second.Tsat)
	assert.Equal(t, addMinutes(secondTsat, 10), *second.Ttot)
	assert.Equal(t, thirdTsat, *third.Tsat)
	assert.Equal(t, addMinutes(thirdTsat, 10), *third.Ttot)
	assert.Contains(t, expectedTsats, *ready.Tsat)
	assert.Contains(t, expectedTtots, *ready.Ttot)
	assert.Equal(t, "REA", *ready.Status)
	assert.False(t, ready.NeedsLocalRecalculation())
}

func TestHandleReadyRequest_UpdatesTobtToNowWhenTsatExpiredOrPhaseInvalid(t *testing.T) {
	tests := []struct {
		name string
		data *models.CdmData
	}{
		{
			name: "expired tsat",
			data: (&models.CdmData{
				Tobt: stringPtr(time.Now().UTC().Add(-15 * time.Minute).Format("1504")),
				Tsat: stringPtr(time.Now().UTC().Add(-10 * time.Minute).Format("1504")),
			}).Normalize(),
		},
		{
			name: "invalid phase",
			data: (&models.CdmData{
				Tobt:  stringPtr(time.Now().UTC().Add(-5 * time.Minute).Format("1504")),
				Phase: stringPtr("I"),
			}).Normalize(),
		},
		{
			name: "expired tsat with current tobt",
			data: (&models.CdmData{
				Tobt: stringPtr(time.Now().UTC().Format("1504")),
				Tsat: stringPtr(time.Now().UTC().Add(-10 * time.Minute).Format("1504")),
			}).Normalize(),
		},
		{
			name: "invalid phase with current tobt",
			data: (&models.CdmData{
				Tobt:  stringPtr(time.Now().UTC().Format("1504")),
				Phase: stringPtr("I"),
			}).Normalize(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const callsign = "SAS213"
			const sessionID = int32(213)
			var persisted *models.CdmData

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()

			service := newTestCdmService(
				NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
				&testutil.MockStripRepository{
					GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
						return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
					},
					GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
						if persisted != nil {
							return persisted.Clone(), nil
						}
						return tt.data.Clone(), nil
					},
					SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
						persisted = data.Clone()
						return 1, nil
					},
				},
				&testutil.MockSessionRepository{},
				&testutil.MockControllerRepository{},
			)
			setTestCdmFrontend(service, &testutil.MockFrontendHub{})
			markSessionLive(service, sessionID)

			beforeNow := time.Now().UTC().Format("1504")
			err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
			afterNow := time.Now().UTC().Format("1504")
			require.NoError(t, err)

			require.NotNil(t, persisted)
			require.NotNil(t, persisted.Tobt)
			if strings.HasPrefix(tt.name, "expired tsat") {
				assert.Contains(t, []string{
					truncateCDMClockValue(addMinutes(toHHMMSS(beforeNow), 10)),
					truncateCDMClockValue(addMinutes(toHHMMSS(afterNow), 10)),
				}, *persisted.Tobt)
			} else {
				assert.Contains(t, []string{beforeNow, afterNow}, *persisted.Tobt)
			}
			require.NotNil(t, persisted.Status)
			assert.Equal(t, "REA", *persisted.Status)
			assert.True(t, persisted.Recalculate)
		})
	}
}

func TestHandleReadyRequest_PhaseInvalidEventuallyProducesNewTsat(t *testing.T) {
	const callsign = "SAS214"
	const sessionID = int32(214)
	runway := "22R"
	nowTobt := time.Now().UTC().Format("1504")
	phase := "I"

	stored := (&models.CdmData{
		Tobt:  stringPtr(nowTobt),
		Phase: stringPtr(phase),
	}).Normalize()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("true"))
	}))
	defer server.Close()

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return &models.Strip{
				Callsign: callsign,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  stored.Clone(),
			}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
			return stored.Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			stored = data.Clone()
			return 1, nil
		},
		ListByOriginFn: func(_ context.Context, _ int32, origin string) ([]*models.Strip, error) {
			assert.Equal(t, "EKCH", origin)
			return []*models.Strip{{
				Callsign: callsign,
				Session:  sessionID,
				Origin:   "EKCH",
				Runway:   &runway,
				CdmData:  stored.Clone(),
			}}, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			assert.Equal(t, sessionID, id)
			return &models.Session{
				ID: id,
				ActiveRunways: pkgModels.ActiveRunways{
					DepartureRunways: []string{runway},
				},
			}, nil
		},
	}

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
	)
	frontendHub := &testutil.MockFrontendHub{}
	configStore := NewCdmConfigStore("", "", "", time.Minute, CdmConfigDefaults{}, newFailingHTTPClient())
	sequenceService := newTestSequenceService(stripRepo, sessionRepo, configStore, frontendHub, &testutil.MockEuroscopeHub{})

	service := newTestCdmService(client, stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	setTestCdmFrontend(service, frontendHub)
	service.SetConfigProvider(configStore)
	service.SetSequenceService(sequenceService)
	markSessionLive(service, sessionID)
	service.debouncer = newRecalcDebouncer(time.Millisecond)

	err := service.HandleReadyRequest(context.Background(), sessionID, callsign, "EKCH_CL_DEL", "ATC")
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		return stored.Tsat != nil &&
			*stored.Tsat != "" &&
			(stored.Phase == nil || *stored.Phase == "") &&
			!stored.NeedsLocalRecalculation()
	}, time.Second, 10*time.Millisecond)
}

func TestPrepareTobtUpdate_SameValueMarksRecalculationWhenTsatExpired(t *testing.T) {
	const sessionID = int32(214)
	const callsign = "SAS214"

	now := time.Date(2026, 5, 10, 18, 0, 0, 0, time.UTC)
	currentTobt := "1800"
	expiredTsat := "1749"

	service := newTestCdmService(newTestClientWithAirportMasters(nil), &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, cs string) (*models.Strip, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return &models.Strip{Callsign: cs, Session: sessionID, Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, session int32, cs string) (*models.CdmData, error) {
			assert.Equal(t, sessionID, session)
			assert.Equal(t, callsign, cs)
			return (&models.CdmData{
				Tobt: &currentTobt,
				Tsat: &expiredTsat,
			}).Normalize(), nil
		},
	}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})

	strip, _, updated, previousTobt, changed, shouldTriggerRecalculate, err := service.prepareTobtUpdate(context.Background(), sessionID, callsign, currentTobt, "EKCH_CL_DEL", now)
	require.NoError(t, err)
	require.NotNil(t, strip)
	require.NotNil(t, updated)
	assert.Equal(t, currentTobt, previousTobt)
	assert.True(t, changed)
	assert.True(t, shouldTriggerRecalculate)
	assert.True(t, updated.Recalculate)
}

func TestSyncAsatForGroundState_SetsAobtLocallyAndPushesToViff(t *testing.T) {
	t.Parallel()
	const callsign = "EZY789"
	const sessionID = int32(8)

	var stored atomic.Pointer[models.CdmData]
	stored.Store((&models.CdmData{}).Normalize())
	aobtCh := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.URL.Query().Get("value")
		if strings.HasPrefix(value, "AOBT/") {
			aobtCh <- value
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
		withConcurrentMilestoneAcknowledgements(&testutil.MockStripRepository{
			GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
				return &models.Strip{Callsign: callsign, Origin: "EKCH"}, nil
			},
			GetCdmDataForCallsignFn: func(_ context.Context, _ int32, _ string) (*models.CdmData, error) {
				return stored.Load().Clone(), nil
			},
			SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
				stored.Store(data.Clone())
				return 1, nil
			},
		}, &stored),
		milestoneTestSessions(),
		&testutil.MockControllerRepository{},
	)

	setTestCdmEuroscope(service, &testutil.MockEuroscopeHub{})
	markSessionLive(service, sessionID)

	// Ground state → PUSH: ASAT and AOBT should be set
	require.NoError(t, service.SyncAsatForGroundState(context.Background(), sessionID, callsign, "PUSH"))
	require.NotNil(t, stored.Load().Asat)
	require.NotNil(t, stored.Load().Aobt)
	assert.Regexp(t, `^\d{4}$`, *stored.Load().Aobt)

	require.Eventually(t, func() bool {
		select {
		case v := <-aobtCh:
			return strings.HasPrefix(v, "AOBT/") && v != "AOBT/NULL"
		default:
			return false
		}
	}, time.Second, 10*time.Millisecond, "expected AOBT/<time> to be sent")

	// Ground state → airborne: ASAT clears, but the first AOBT remains recorded.
	require.NoError(t, service.SyncAsatForGroundState(context.Background(), sessionID, callsign, "AIRB"))
	assert.Nil(t, stored.Load().Asat)
	assert.NotNil(t, stored.Load().Aobt)
	select {
	case v := <-aobtCh:
		t.Fatalf("unexpected duplicate AOBT write: %s", v)
	default:
	}
}

func TestPushViffAfterRecalcAsync_SendsSetCdmDataWhenTsatPresent(t *testing.T) {
	t.Parallel()

	setCdmCh := make(chan url.Values, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ifps/setCdmData" {
			setCdmCh <- r.URL.Query()
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	tobt := "1525"
	tsat := "153000"
	ttot := "154000"
	ecfmp := "REGUL"
	data := &models.CdmData{
		Tobt:    stringPtr(tobt),
		Tsat:    stringPtr(tsat),
		Ttot:    stringPtr(ttot),
		EcfmpID: stringPtr(ecfmp),
	}

	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
		nil, nil, nil,
	)
	markSessionLive(service, 1)

	service.pushViffAfterRecalcAsync(1, "BAW999", nil, data)

	require.Eventually(t, func() bool {
		select {
		case q := <-setCdmCh:
			return q.Get("tobt") == "152500" && q.Get("tsat") == tsat && q.Get("ttot") == ttot && q.Get("reason") == ecfmp
		default:
			return false
		}
	}, time.Second, 10*time.Millisecond)
}

func TestPushViffAfterRecalcAsync_ExportsLatestQueuedProposal(t *testing.T) {
	for _, firstResponse := range []string{"true", "false"} {
		t.Run(firstResponse, func(t *testing.T) {
			requests := make(chan string, 3)
			release := make(chan struct{})
			var releaseOnce sync.Once
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tsat := r.URL.Query().Get("tsat")
				requests <- tsat
				if tsat == "120000" {
					<-release
					fmt.Fprint(w, firstResponse)
					return
				}
				fmt.Fprint(w, "true")
			}))
			defer server.Close()
			defer releaseOnce.Do(func() { close(release) })
			service := newTestCdmService(NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)), nil, nil, nil)
			markSessionLive(service, 1)
			push := func(tsat string) {
				service.pushViffAfterRecalcAsync(1, "SAS1", nil, &models.CdmData{
					Tobt: stringPtr("1150"), Tsat: stringPtr(tsat), Ttot: stringPtr("1410"),
				})
			}
			receive := func() string {
				select {
				case tsat := <-requests:
					return tsat
				case <-time.After(2 * time.Second):
					t.Fatal("expected queued proposal to be exported without another sync")
					return ""
				}
			}
			push("120000")
			require.Equal(t, "120000", receive())
			push("130000")
			push("140000")
			releaseOnce.Do(func() { close(release) })
			require.Equal(t, "140000", receive())
			require.Eventually(t, func() bool {
				tracker := &service.masterViffSync.pushRetries
				tracker.mu.Lock()
				defer tracker.mu.Unlock()
				entry := tracker.entries[viffPushKey(1, "SAS1")]
				return entry.inFlight == nil && entry.confirmed != nil && entry.confirmed.Params.Tsat == "140000"
			}, 2*time.Second, time.Millisecond)
			require.Empty(t, requests, "intermediate proposal is superseded")
		})
	}
}

func TestPushViffDataAfterRecalc_DoesNotBypassPendingReadyOrdering(t *testing.T) {
	const sessionID = int32(81)
	const callsign = "SASORDER"
	tobt, tsat, ttot := "1525", "153000", "154000"

	service := newTestCdmService(
		newTestClientWithAirportMasters(nil),
		&testutil.MockStripRepository{
			GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) {
				return (&models.CdmData{
					Tobt:             &tobt,
					Tsat:             &tsat,
					Ttot:             &ttot,
					ReadySyncPending: true,
				}).Normalize(), nil
			},
		},
		&testutil.MockSessionRepository{},
		&testutil.MockControllerRepository{},
	)
	markSessionLive(service, sessionID)

	service.pushViffDataAfterRecalc(context.Background(), sessionID, callsign)
	service.masterViffSync.pushRetries.mu.Lock()
	defer service.masterViffSync.pushRetries.mu.Unlock()
	if _, queued := service.masterViffSync.pushRetries.entries[viffPushKey(sessionID, callsign)]; queued {
		t.Fatal("expected pending READY state to wait for its own REA/1")
	}
}

func TestPushViffAfterRecalcAsync_SendsSuspWhenPhaseInvalid(t *testing.T) {
	t.Parallel()

	suspCh := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ifps/dpi" && r.URL.Query().Get("value") == "SUSP" {
			suspCh <- "SUSP"
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	phase := "I"
	data := &models.CdmData{Phase: stringPtr(phase)}

	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)),
		nil, nil, nil,
	)
	markSessionLive(service, 1)

	service.pushViffAfterRecalcAsync(1, "EIN001", nil, data)

	require.Eventually(t, func() bool {
		select {
		case v := <-suspCh:
			return v == "SUSP"
		default:
			return false
		}
	}, time.Second, 10*time.Millisecond)
}

type stubConfigProvider struct {
	config *CdmAirportConfig
}

func (s *stubConfigProvider) ConfigForAirport(string) *CdmAirportConfig {
	return s.config
}

func (s *stubConfigProvider) SetLvo(string, bool) {}

func (s *stubConfigProvider) SetDelay(CdmDelay) {}

func (s *stubConfigProvider) ClearDelay(string, string) {}

type trackingConfigProvider struct {
	stubConfigProvider
	airport string
	active  bool
	called  bool
}

func (s *trackingConfigProvider) SetLvo(airport string, active bool) {
	s.airport = airport
	s.active = active
	s.called = true
}

func TestTriggerRecalculate_RunsForEverySession(t *testing.T) {
	listByOriginCalled := make(chan struct{}, 1)
	stripRepo := &testutil.MockStripRepository{
		ListByOriginFn: func(_ context.Context, _ int32, _ string) ([]*models.Strip, error) {
			select {
			case listByOriginCalled <- struct{}{}:
			default:
			}
			return nil, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			return &models.Session{ID: id, Airport: "EKCH"}, nil
		},
	}

	seqSvc := newTestSequenceService(stripRepo, sessionRepo, &stubConfigProvider{}, &testutil.MockFrontendHub{}, &testutil.MockEuroscopeHub{})
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})

	service.debouncer = newRecalcDebouncer(time.Millisecond)
	service.SetSequenceService(seqSvc)

	const sessionID = int32(55)

	service.TriggerRecalculate(context.Background(), sessionID, "EKCH")

	select {
	case <-listByOriginCalled:
		// success — RecalculateAirport was invoked
	case <-time.After(time.Second):
		t.Fatal("expected RecalculateAirport to be called for master session")
	}
}

func TestTriggerRecalculate_DetachesFromCanceledCallerContext(t *testing.T) {
	listByOriginCalled := make(chan struct{}, 1)
	stripRepo := &testutil.MockStripRepository{
		ListByOriginFn: func(ctx context.Context, _ int32, _ string) ([]*models.Strip, error) {
			require.NoError(t, ctx.Err())
			select {
			case listByOriginCalled <- struct{}{}:
			default:
			}
			return nil, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			return &models.Session{ID: id, Airport: "EKCH"}, nil
		},
	}

	seqSvc := newTestSequenceService(stripRepo, sessionRepo, &stubConfigProvider{}, &testutil.MockFrontendHub{}, &testutil.MockEuroscopeHub{})
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.debouncer = newRecalcDebouncer(time.Millisecond)
	service.SetSequenceService(seqSvc)

	const sessionID = int32(56)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	service.TriggerRecalculate(ctx, sessionID, "EKCH")

	select {
	case <-listByOriginCalled:
	case <-time.After(time.Second):
		t.Fatal("expected RecalculateAirport to run even after caller context cancellation")
	}
}

func TestTriggerRecalculateForAirport_RunsAllMatchingSessions(t *testing.T) {
	listByOriginCalled := make(chan int32, 2)
	stripRepo := &testutil.MockStripRepository{
		ListByOriginFn: func(_ context.Context, session int32, _ string) ([]*models.Strip, error) {
			select {
			case listByOriginCalled <- session:
			default:
			}
			return nil, nil
		},
	}

	sessions := map[int32]*models.Session{
		55: {ID: 55, Airport: "EKCH"},
		56: {ID: 56, Airport: "ESSA"},
		57: {ID: 57, Airport: "EKCH"},
	}
	sessionRepo := &testutil.MockSessionRepository{
		ListFn: func(_ context.Context) ([]*models.Session, error) {
			return []*models.Session{sessions[55], sessions[56], sessions[57]}, nil
		},
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			return sessions[id], nil
		},
	}

	seqSvc := newTestSequenceService(stripRepo, sessionRepo, &stubConfigProvider{}, &testutil.MockFrontendHub{}, &testutil.MockEuroscopeHub{})
	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})

	service.debouncer = newRecalcDebouncer(time.Millisecond)
	service.SetSequenceService(seqSvc)

	require.NoError(t, service.TriggerRecalculateForAirport(context.Background(), "EKCH"))

	select {
	case sessionID := <-listByOriginCalled:
		assert.Contains(t, []int32{55, 57}, sessionID)
	case <-time.After(time.Second):
		t.Fatal("expected airport recalculation to be scheduled for matching master session")
	}

	select {
	case sessionID := <-listByOriginCalled:
		assert.Contains(t, []int32{55, 57}, sessionID)
	case <-time.After(time.Second):
		t.Fatal("expected every matching session to be recalculated")
	}
}

func TestPushViffAfterRecalcAsync_NonLiveSessionSkipsViff(t *testing.T) {
	t.Parallel()

	const sessionID = int32(222)
	data := &models.CdmData{Tsat: stringPtr("153000")}
	service := newTestCdmService(
		NewClient(WithAPIKey("test-key"), WithHTTPClient(newFailingHTTPClient())),
		nil, nil, nil,
	)
	markSessionNonLive(service, sessionID)

	service.pushViffAfterRecalcAsync(sessionID, "SAS222", nil, data)
}

// ---- syncSessions ----

func TestSyncSessions_TriggersImmediateRecalculateForPersistedMasterSession(t *testing.T) {
	const sessionID = int32(13)
	const airport = "EKCH"

	recalcTriggered := make(chan struct{}, 1)
	stripRepo := &testutil.MockStripRepository{
		GetCdmDataFn: func(_ context.Context, _ int32) ([]*models.CdmDataRow, error) {
			return nil, nil
		},
		ListByOriginFn: func(_ context.Context, gotSession int32, gotAirport string) ([]*models.Strip, error) {
			assert.Equal(t, sessionID, gotSession)
			assert.Equal(t, airport, gotAirport)
			select {
			case recalcTriggered <- struct{}{}:
			default:
			}
			return nil, nil
		},
	}
	sessionRepo := &testutil.MockSessionRepository{
		ListFn: func(_ context.Context) ([]*models.Session, error) {
			return []*models.Session{
				{ID: sessionID, Name: "SWEATBOX", Airport: airport},
			}, nil
		},
		GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
			return &models.Session{ID: id, Name: "SWEATBOX", Airport: airport}, nil
		},
	}

	service := newTestCdmService(newTestClientWithAirportMasters(nil), stripRepo, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	service.debouncer = newRecalcDebouncer(time.Millisecond)
	service.SetSequenceService(newTestSequenceService(
		stripRepo,
		sessionRepo,
		&stubConfigProvider{},
		&testutil.MockFrontendHub{},
		&testutil.MockEuroscopeHub{},
	))

	err := service.syncSessions(context.Background())
	require.NoError(t, err)

	select {
	case <-recalcTriggered:
	case <-time.After(time.Second):
		t.Fatal("expected persisted master session to trigger recalculation during startup sync")
	}
}

func TestSyncSessions_DoesNotUseViffForNonLiveMasterSession(t *testing.T) {
	const sessionID = int32(12)

	sessionRepo := &testutil.MockSessionRepository{
		ListFn: func(_ context.Context) ([]*models.Session, error) {
			return []*models.Session{
				{ID: sessionID, Name: "SWEATBOX", Airport: "EKCH"},
			}, nil
		},
	}

	client := NewClient(WithAPIKey("test-key"), WithHTTPClient(newFailingHTTPClient()))
	service := newTestCdmService(client, &testutil.MockStripRepository{}, sessionRepo, &testutil.MockControllerRepository{})

	err := service.syncSessions(context.Background())
	require.NoError(t, err)

	live, ok := service.sessionUsesViff.Load(sessionID)
	assert.True(t, ok)
	assert.False(t, live.(bool), "non-LIVE session must not be marked as vIFF-enabled")
}

func TestSyncSessions_SynchronizesLvoFromRunwayStatus(t *testing.T) {
	const sessionID = int32(12)

	sessionRepo := &testutil.MockSessionRepository{
		ListFn: func(_ context.Context) ([]*models.Session, error) {
			return []*models.Session{
				{
					ID:      sessionID,
					Name:    "LIVE",
					Airport: "EKCH",
					ActiveRunways: pkgModels.ActiveRunways{
						RunwayStatus: map[string]string{"04L/22L": "LOW_VIS"},
					},
				},
			}, nil
		},
	}

	client := NewClient(WithAPIKey("test-key"), WithHTTPClient(newFailingHTTPClient()))
	service := newTestCdmService(client, &testutil.MockStripRepository{}, sessionRepo, &testutil.MockControllerRepository{})
	service.client.isValid = false
	provider := &trackingConfigProvider{}
	service.SetConfigProvider(provider)

	err := service.syncSessions(context.Background())
	require.NoError(t, err)
	assert.True(t, provider.called)
	assert.Equal(t, "EKCH", provider.airport)
	assert.True(t, provider.active)
}
