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

	// The pilot still filed 1400, but the aircraft was planned for 1230.
	late := action.PrepareEuroscopeLogonSync(adjusted, "1400", logon.Add(35*time.Minute))
	assert.Equal(t, "1230", valueOrEmpty(late.Eobt))
	assert.Equal(t, "1230", valueOrEmpty(late.Tobt))

	refiled := action.PrepareEuroscopeLogonSync(adjusted, "1240", logon.Add(10*time.Minute))
	assert.Equal(t, "1240", valueOrEmpty(refiled.Eobt))
	assert.Equal(t, "1240", valueOrEmpty(refiled.Tobt))
}

func TestReconnectKeepsSlotAfterEstimatePassed(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 17, 0, 0, time.UTC)
	for name, data := range map[string]*models.CdmData{
		"valid TSAT":     {Tobt: stringPtr("1215"), Tsat: stringPtr("1216"), Ttot: stringPtr("1226")},
		"CTOT":           {Tobt: stringPtr("1215"), Tsat: stringPtr("1235"), Ctot: stringPtr("1245")},
		"off block":      {Tobt: stringPtr("1215"), Tsat: stringPtr("1215"), Aobt: stringPtr("1216")},
		"confirmed TOBT": {Tobt: stringPtr("1220"), TobtConfirmedBy: stringPtr("PILOT"), TobtManuallyConfirmed: true},
	} {
		t.Run(name, func(t *testing.T) {
			data.Eobt = stringPtr("1215")
			data.FiledEobt = stringPtr("1400")
			assert.Equal(t, data, (&ActionService{}).PrepareEuroscopeLogonSync(data, "1400", now))
		})
	}
}

func TestReadyTobtSurvivesUnchangedFiledEobt(t *testing.T) {
	now := time.Now().UTC()
	at := func(minutes int) *string {
		return stringPtr(now.Add(time.Duration(minutes) * time.Minute).Format("1504"))
	}
	stored := &models.CdmData{Eobt: at(4), Tobt: at(4), FiledEobt: at(4), Tsat: at(5), Ctot: at(20)}
	tobt := *stored.Tobt
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			return &models.Strip{Callsign: "SAS123", Origin: "EKCH"}, nil
		},
		GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return stored.Clone(), nil },
		SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
			stored = data.Clone()
			return 1, nil
		},
	}
	hub := &testutil.MockEuroscopeHub{}
	service := newTestCdmService(newTestClientWithAirportMasters(nil), withMilestoneAcknowledgements(repo), milestoneTestSessions(), nil)
	service.client.isValid = false
	setTestCdmEuroscope(service, hub)
	markSessionNonLive(service, 7)

	require.NoError(t, service.HandleReadyRequest(context.Background(), 7, "SAS123", "EKCH_CL_DEL", "ATC"))
	require.Equal(t, tobt, valueOrEmpty(stored.Tobt))
	require.NotEqual(t, tobt, valueOrEmpty(stored.Eobt), "an early READY moves only the EOBT")

	synced := service.PrepareEuroscopeEobtSync(7, stored, valueOrEmpty(stored.FiledEobt), time.Now().UTC())
	assert.Equal(t, tobt, valueOrEmpty(synced.Tobt))
	assert.Equal(t, valueOrEmpty(stored.Eobt), valueOrEmpty(synced.Eobt))
	assertNoFlightPlanAmendment(t, hub)
}

func TestFiledEobtIsRecordedForDataStoredBeforeItExisted(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	stored := &models.CdmData{Eobt: stringPtr("1230"), Tobt: stringPtr("1230"), Tsat: stringPtr("1232"), TobtAutoAdjusted: true}
	synced := (&ActionService{}).PrepareEuroscopeEobtSync(1, stored, "1230", now)
	assert.Equal(t, "1230", valueOrEmpty(synced.FiledEobt))
	synced.FiledEobt = nil
	assert.Equal(t, stored, synced)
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

func TestAdjustmentBeforeFirstSyncKeepsDataStoredBeforeFiledEobtExisted(t *testing.T) {
	now := time.Now().UTC()
	at := func(minutes int) *string {
		return stringPtr(now.Add(time.Duration(minutes) * time.Minute).Format("1504"))
	}
	for name, tc := range map[string]struct {
		data   *models.CdmData
		adjust func(*testing.T, *Service, **models.CdmData)
	}{
		"clearance": {
			data: &models.CdmData{Eobt: at(40), Tobt: at(40)},
			adjust: func(t *testing.T, service *Service, _ **models.CdmData) {
				require.NoError(t, service.HandleClearanceTobt(context.Background(), 7, "SAS123"))
			},
		},
		"READY": {
			data: &models.CdmData{Eobt: at(4), Tobt: at(4), Tsat: at(5), Ctot: at(20)},
			adjust: func(t *testing.T, service *Service, _ **models.CdmData) {
				require.NoError(t, service.HandleReadyRequest(context.Background(), 7, "SAS123", "EKCH_CL_DEL", "ATC"))
			},
		},
		"periodic check": {
			data: &models.CdmData{Eobt: at(120), Tobt: at(120)},
			adjust: func(t *testing.T, service *Service, stored **models.CdmData) {
				_, err := service.normalizeMasterFlightEobt(context.Background(), 7, "SAS123", *stored, now)
				require.NoError(t, err)
			},
		},
		"expired TSAT": {
			data: &models.CdmData{Eobt: at(-15), Tobt: at(-15), Tsat: at(-12)},
			adjust: func(t *testing.T, _ *Service, stored **models.CdmData) {
				strip := &models.Strip{Callsign: "SAS123", CdmData: *stored}
				require.True(t, recoverExpiredTsat(strip, now))
				*stored = strip.CdmData
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			stored := tc.data
			filed := valueOrEmpty(stored.Eobt)
			repo := &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
					return &models.Strip{Callsign: "SAS123", Origin: "EKCH"}, nil
				},
				GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return stored.Clone(), nil },
				SetCdmDataFn: func(_ context.Context, _ int32, _ string, data *models.CdmData) (int64, error) {
					stored = data.Clone()
					return 1, nil
				},
			}
			service := newTestCdmService(newTestClientWithAirportMasters(nil), withMilestoneAcknowledgements(repo), milestoneTestSessions(), nil)
			service.client.isValid = false
			markSessionNonLive(service, 7)

			tc.adjust(t, service, &stored)
			require.NotEqual(t, filed, valueOrEmpty(stored.Eobt))
			require.Equal(t, filed, valueOrEmpty(stored.FiledEobt))

			synced := service.PrepareEuroscopeEobtSync(7, stored, filed, time.Now().UTC())
			assert.Equal(t, valueOrEmpty(stored.Eobt), valueOrEmpty(synced.Eobt))
			assert.Equal(t, valueOrEmpty(stored.Tobt), valueOrEmpty(synced.Tobt))
		})
	}
}
