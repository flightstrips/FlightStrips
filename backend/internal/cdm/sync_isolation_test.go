package cdm

import (
	"context"
	"net/http"
	"net/http/httptest"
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
