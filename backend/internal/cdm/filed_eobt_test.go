package cdm

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VATSIM locks a flight plan for its pilot once ATC amends it, so automatic
// CDM adjustments must never reach EuroScope as flight-plan commands.
func assertNoFlightPlanAmendment(t *testing.T, hub *testutil.MockEuroscopeHub) {
	t.Helper()
	assert.Empty(t, hub.Eobts)
	for _, message := range hub.Broadcasts {
		_, amendment := message.(euroscopeEvents.EobtEvent)
		assert.False(t, amendment, "unexpected flight-plan EOBT command %#v", message)
	}
}

func TestUnchangedFiledEobtKeepsAdjustedEstimate(t *testing.T) {
	logon := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	action := &ActionService{}
	adjusted := action.PrepareEuroscopeLogonSync(&models.CdmData{}, "1400", logon)
	require.Equal(t, "1230", valueOrEmpty(adjusted.Eobt))
	require.Equal(t, "1400", valueOrEmpty(adjusted.FiledEobt))

	for name, data := range map[string]*models.CdmData{
		"logon":    adjusted,
		"periodic": action.PrepareEuroscopeEobtSync(1, &models.CdmData{}, "1400", logon),
	} {
		t.Run(name, func(t *testing.T) {
			for minute := range 25 {
				data = action.PrepareEuroscopeEobtSync(1, data, "1400", logon.Add(time.Duration(minute)*time.Minute))
				require.Equal(t, "1230", valueOrEmpty(data.Eobt), "minute %d", minute)
				require.Equal(t, "1230", valueOrEmpty(data.Tobt), "minute %d", minute)
			}
		})
	}

	t.Run("pilot files a new EOBT", func(t *testing.T) {
		near := action.PrepareEuroscopeEobtSync(1, adjusted, "1240", logon)
		assert.Equal(t, "1240", valueOrEmpty(near.Eobt))
		assert.Equal(t, "1240", valueOrEmpty(near.Tobt))
		assert.Equal(t, "1240", valueOrEmpty(near.FiledEobt))

		far := action.PrepareEuroscopeEobtSync(1, adjusted, "1500", logon.Add(5*time.Minute))
		assert.Equal(t, "1235", valueOrEmpty(far.Eobt))
		assert.Equal(t, "1500", valueOrEmpty(far.FiledEobt))
	})
}

func TestReconnectWithUnchangedFiledEobt(t *testing.T) {
	logon := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	action := &ActionService{}
	adjusted := action.PrepareEuroscopeLogonSync(&models.CdmData{}, "1400", logon)

	soon := action.PrepareEuroscopeLogonSync(adjusted, "1400", logon.Add(10*time.Minute))
	assert.Equal(t, "1230", valueOrEmpty(soon.Eobt))
	assert.Equal(t, "1230", valueOrEmpty(soon.Tobt))

	// An estimate that passed while the pilot was away is no longer useful.
	late := action.PrepareEuroscopeLogonSync(adjusted, "1400", logon.Add(50*time.Minute))
	assert.Equal(t, "1320", valueOrEmpty(late.Eobt))
	assert.Equal(t, "1320", valueOrEmpty(late.Tobt))
}

func TestControllerEobtIsNotReappliedWhenEuroscopeReportsIt(t *testing.T) {
	typed := time.Now().UTC().Add(2 * time.Hour).Format("1504")
	stored := &models.CdmData{}
	writes := 0
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			return &models.Strip{Callsign: "SAS123", Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return stored.Clone(), nil },
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			stored = data.Clone()
			writes++
			return 1, nil
		},
	}
	hub := &testutil.MockEuroscopeHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), repo, &testutil.MockSessionRepository{}, nil)
	service.client.isValid = false
	setTestCdmEuroscope(service, hub)
	markSessionNonLive(service, 7)

	require.NoError(t, service.HandleEobtUpdate(context.Background(), 7, "SAS123", typed, "EKCH_CL_DEL", "ATC"))
	require.Equal(t, 1, writes)
	assert.Equal(t, typed, valueOrEmpty(stored.FiledEobt))
	capped := valueOrEmpty(stored.Eobt)
	assert.InDelta(t, 30, minutesBetween(time.Now().UTC().Format("1504"), capped), 1)

	echoed := service.PrepareEuroscopeEobtSync(7, stored, typed, time.Now().UTC().Add(5*time.Minute))
	assert.Equal(t, capped, valueOrEmpty(echoed.Eobt))
	assertNoFlightPlanAmendment(t, hub)
}

func TestPeriodicEobtCheckOnlyAdjustsLocalDepartures(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	strips := []*models.Strip{
		{Callsign: "DEP", Origin: "EKCH", Destination: "EGLL", CdmData: &models.CdmData{Eobt: stringPtr("1400")}},
		{Callsign: "ARR", Origin: "EGLL", Destination: "EKCH", CdmData: &models.CdmData{Eobt: stringPtr("1400")}},
		{Callsign: "NOPLAN", CdmData: &models.CdmData{}},
	}
	updated := map[string]string{}
	repo := &testutil.MockStripRepository{
		ListByOriginFn: func(_ context.Context, _ int32, origin string) ([]*models.Strip, error) {
			var matches []*models.Strip
			for _, strip := range strips {
				if strip.Origin == origin {
					matches = append(matches, strip)
				}
			}
			return matches, nil
		},
		GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return &models.CdmData{}, nil },
		SetCdmDataFn: func(_ context.Context, _ int32, callsign string, data *models.CdmData) (int64, error) {
			updated[callsign] = valueOrEmpty(data.Eobt)
			return 1, nil
		},
	}
	hub := &testutil.MockEuroscopeHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), repo, &testutil.MockSessionRepository{}, nil)
	service.client.isValid = false
	setTestCdmEuroscope(service, hub)

	normalized, err := service.normalizeExistingMasterSessionEobts(context.Background(), 7, "EKCH", now)
	require.NoError(t, err)
	assert.True(t, normalized)
	assert.Equal(t, map[string]string{"DEP": "1230"}, updated)
	assertNoFlightPlanAmendment(t, hub)
}
