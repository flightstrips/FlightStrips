package cdm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSyncCdmData_FailedFlightDoesNotBlockCtotImport(t *testing.T) {
	const missingAuthority = "binding-from-before-restart"
	tests := []struct {
		name         string
		failing      models.CdmData
		dpiStatus    int
		dpiBody      string
		wantError    string
		wantDpiCalls int
	}{
		{
			name:      "controller authority is gone",
			failing:   models.CdmData{ViffAuthority: missingAuthority},
			dpiStatus: http.StatusOK, dpiBody: "true",
			wantError: "deferred CDM work is unavailable",
		},
		{
			name:      "READY authority is gone",
			failing:   models.CdmData{ReadySyncPending: true, ReadyViffAuthority: missingAuthority},
			dpiStatus: http.StatusOK, dpiBody: "true",
			wantError: "deferred CDM work is unavailable",
		},
		{
			name:      "vIFF rejects the update",
			dpiStatus: http.StatusOK, dpiBody: "false",
			wantError: "vIFF did not confirm update", wantDpiCalls: 2,
		},
		{
			name:      "vIFF is unavailable",
			dpiStatus: http.StatusServiceUnavailable, dpiBody: "down",
			wantError: "cdm api error (503)", wantDpiCalls: 1,
		},
		{
			name:      "vIFF is rate limiting",
			dpiStatus: http.StatusTooManyRequests, dpiBody: "slow down",
			wantError: "cdm api error (429)", wantDpiCalls: 1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dpiCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ifps/depAirport" {
					_, _ = w.Write([]byte(`[
						{"callsign":"BAD1","ctot":"1900","cdmData":{"reqTobt":"1850","reqTobtType":"PILOT"}},
						{"callsign":"BAD2","ctot":"1902","cdmData":{"reqTobt":"1850","reqTobtType":"PILOT"}},
						{"callsign":"GOOD","ctot":"1905","cdmData":{}}
					]`))
					return
				}
				dpiCalls++
				w.WriteHeader(test.dpiStatus)
				_, _ = w.Write([]byte(test.dpiBody))
			}))
			defer server.Close()

			newFlight := func(base models.CdmData) *models.CdmData {
				base.Eobt = testStringPtr("1850")
				base.Tobt = testStringPtr("1850")
				base.TobtSetBy = testStringPtr("vIFF")
				base.TobtConfirmedBy = testStringPtr("PILOT")
				base.TobtManuallyConfirmed = true
				return base.Clone()
			}
			stored := map[string]*models.CdmData{
				"BAD1": newFlight(test.failing),
				"BAD2": newFlight(test.failing),
				"GOOD": newFlight(models.CdmData{}),
			}
			service := newTestCdmService(NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)), &testutil.MockStripRepository{
				GetCdmDataFn: func(context.Context, int32) ([]*models.CdmDataRow, error) {
					rows := make([]*models.CdmDataRow, 0, len(stored))
					for callsign, data := range stored {
						rows = append(rows, &models.CdmDataRow{Callsign: callsign, Data: data.Clone()})
					}
					return rows, nil
				},
				GetCdmDataForCallsignFn: func(_ context.Context, _ int32, callsign string) (*models.CdmData, error) {
					return stored[callsign].Clone(), nil
				},
				SetCdmDataFn: func(_ context.Context, _ int32, callsign string, data *models.CdmData) (int64, error) {
					stored[callsign] = data.Clone()
					return 1, nil
				},
				GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
					return &models.Strip{ID: 1, Session: session, Callsign: callsign, Origin: "EKCH"}, nil
				},
			}, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
			markSessionLive(service, 1)

			err := service.syncCdmData(context.Background(), &models.Session{ID: 1, Name: "LIVE", Airport: "EKCH"})

			require.ErrorContains(t, err, test.wantError)
			assert.ErrorContains(t, err, "BAD1")
			assert.Equal(t, "1900", valueOrEmpty(stored["BAD1"].Ctot), "failing flight")
			assert.Equal(t, "1902", valueOrEmpty(stored["BAD2"].Ctot), "second failing flight")
			assert.Equal(t, "1905", valueOrEmpty(stored["GOOD"].Ctot), "healthy flight")
			assert.Equal(t, test.wantDpiCalls, dpiCalls)
		})
	}
}

func TestSyncCdmData_ReportsEveryFailedFlight(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ifps/depAirport" {
			_, _ = w.Write([]byte(`[
				{"callsign":"BAD1","ctot":"1900","cdmData":{"reqTobt":"1850","reqTobtType":"PILOT"}},
				{"callsign":"BAD2","ctot":"1902","cdmData":{"reqTobt":"1850","reqTobtType":"PILOT"}},
				{"callsign":"GOOD","ctot":"1905","cdmData":{}}
			]`))
			return
		}
		_, _ = w.Write([]byte("false"))
	}))
	defer server.Close()
	stored := isolationFlights()
	repo := isolationRepository(stored)
	repo.SetCdmDataFn = func(_ context.Context, _ int32, callsign string, data *models.CdmData) (int64, error) {
		if callsign == "BAD1" {
			return 0, errors.New("database unavailable")
		}
		stored[callsign] = data.Clone()
		return 1, nil
	}
	service := newTestCdmService(NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL)), repo, &testutil.MockSessionRepository{}, &testutil.MockControllerRepository{})
	markSessionLive(service, 1)

	err := service.syncCdmData(context.Background(), &models.Session{ID: 1, Name: "LIVE", Airport: "EKCH"})

	require.ErrorContains(t, err, "BAD1")
	assert.ErrorContains(t, err, "database unavailable")
	assert.ErrorContains(t, err, "BAD2")
	assert.Equal(t, "1902", valueOrEmpty(stored["BAD2"].Ctot))
	assert.Equal(t, "1905", valueOrEmpty(stored["GOOD"].Ctot), "a local error for one flight must not stop the others")
}

func TestSyncCdmData_StopsMilestoneExportsWhenViffIsUnavailable(t *testing.T) {
	const session = int32(779)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ifps/depAirport" {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		value := r.URL.Query().Get("value")
		if strings.HasPrefix(value, "AOBT/") || strings.HasPrefix(value, "ATOT/") {
			requests++
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	stored := map[string]*models.CdmData{}
	for _, callsign := range []string{"SAS1", "SAS2", "SAS3"} {
		aobt, atot := "1810", "1815"
		stored[callsign] = &models.CdmData{Aobt: &aobt, AobtViffPending: true, Atot: &atot, AtotViffPending: true}
	}
	repo := isolationRepository(stored)
	repo.GetByCallsignFn = func(_ context.Context, _ int32, callsign string) (*models.Strip, error) {
		return &models.Strip{Origin: "EKCH", Callsign: callsign}, nil
	}
	service := newTestCdmService(NewClient(WithAPIKey("test"), WithBaseURL(server.URL)), withMilestoneAcknowledgements(repo), milestoneTestSessions(), &testutil.MockControllerRepository{})
	markSessionLive(service, session)

	require.NoError(t, service.syncCdmData(context.Background(), &models.Session{ID: session, Name: "LIVE", Airport: "EKCH"}))
	assert.Equal(t, 1, requests, "no further milestones are sent once vIFF rate limits")
}

func TestClient_TruncatedResponseIsUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("true"))
	}))
	defer server.Close()
	err := NewClient(WithAPIKey("test"), WithBaseURL(server.URL)).IFPSDpi(context.Background(), "SAS1", "AOBT/1810")
	require.Error(t, err)
	assert.True(t, isViffUnavailable(err), "got %v", err)
}

func isolationFlights() map[string]*models.CdmData {
	flights := map[string]*models.CdmData{}
	for _, callsign := range []string{"BAD1", "BAD2", "GOOD"} {
		data := models.CdmData{Eobt: testStringPtr("1850"), Tobt: testStringPtr("1850"), TobtSetBy: testStringPtr("vIFF"), TobtConfirmedBy: testStringPtr("PILOT"), TobtManuallyConfirmed: true}
		flights[callsign] = data.Clone()
	}
	return flights
}

func isolationRepository(stored map[string]*models.CdmData) *testutil.MockStripRepository {
	return &testutil.MockStripRepository{
		GetCdmDataFn: func(context.Context, int32) ([]*models.CdmDataRow, error) {
			rows := make([]*models.CdmDataRow, 0, len(stored))
			for callsign, data := range stored {
				rows = append(rows, &models.CdmDataRow{Callsign: callsign, Data: data.Clone()})
			}
			return rows, nil
		},
		GetCdmDataForCallsignFn: func(_ context.Context, _ int32, callsign string) (*models.CdmData, error) {
			return stored[callsign].Clone(), nil
		},
		SetCdmDataFn: func(_ context.Context, _ int32, callsign string, data *models.CdmData) (int64, error) {
			stored[callsign] = data.Clone()
			return 1, nil
		},
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			return &models.Strip{ID: 1, Session: session, Callsign: callsign, Origin: "EKCH"}, nil
		},
	}
}
