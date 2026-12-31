package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"FlightStrips/internal/cdm"
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/helpers"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type syncRouteComputerTestServer struct {
	*testutil.MockServer
	computeNextOwnersFn func(ctx context.Context, strip *models.Strip, sessionId int32) ([]string, bool, error)
}

func TestSyncStripChangedIgnoringPosition(t *testing.T) {
	latitude := 55.6
	longitude := 12.6
	altitude := int32(1000)
	existing := &models.Strip{
		Callsign: "SAS123", Origin: "EKCH", Destination: "ESSA",
		PositionLatitude: &latitude, PositionLongitude: &longitude, PositionAltitude: &altitude,
	}

	moved := *existing
	newLatitude := 55.7
	newLongitude := 12.7
	newAltitude := int32(2000)
	moved.PositionLatitude = &newLatitude
	moved.PositionLongitude = &newLongitude
	moved.PositionAltitude = &newAltitude
	assert.False(t, syncStripChangedIgnoringPosition(existing, &moved))
	assert.False(t, syncStripRouteChanged(existing, &moved))

	changedRoute := moved
	changedRoute.Destination = "ENGM"
	assert.True(t, syncStripChangedIgnoringPosition(existing, &changedRoute))
	assert.True(t, syncStripRouteChanged(existing, &changedRoute))

	changedRules := moved
	changedRules.FlightRules = "V"
	assert.True(t, syncStripChangedIgnoringPosition(existing, &changedRules))
}

func (s *syncRouteComputerTestServer) ComputeNextOwnersForStripContext(ctx context.Context, strip *models.Strip, sessionId int32) ([]string, bool, error) {
	if s.computeNextOwnersFn == nil {
		return nil, false, nil
	}
	return s.computeNextOwnersFn(ctx, strip, sessionId)
}

func TestSyncEuroscopeStrip_NewLocalDepartureWithoutPositionStartsInNotCleared(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS123"

	var createdStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		FlightRules: "V",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, createdStrip)
	assert.Equal(t, callsign, createdStrip.Callsign)
	assert.Equal(t, shared.BAY_NOT_CLEARED, createdStrip.Bay)
	assert.Equal(t, "V", createdStrip.FlightRules)
}

func TestSyncEuroscopeStrip_NewStripPersistsHold(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	var createdStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: "SAS126",
		Origin:   "EKCH",
		Hold:     "OLPIB",
		HoldType: "enroute",
		HoldEat:  "1422",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, createdStrip)
	assert.Equal(t, "OLPIB", createdStrip.Hold)
	assert.Equal(t, "enroute", createdStrip.HoldType)
	assert.Equal(t, "1422", createdStrip.HoldEat)
}

func TestSyncEuroscopeStrip_ExistingStripPreservesHoldWhenPluginOmitsHoldFields(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	sequence := int32(301)
	oldRemarks := "old remarks"

	existingStrip := &models.Strip{
		Callsign:             "SAS127",
		Origin:               "EKCH",
		Destination:          "EGLL",
		Bay:                  shared.BAY_PUSH,
		Sequence:             &sequence,
		Remarks:              &oldRemarks,
		Hold:                 "OLPIB",
		HoldType:             "enroute",
		HoldEat:              "1422",
		NextDisplay:          &models.NextDisplay{Label: "AD", Frequency: "121.730"},
		NextControllerSector: ptr("TW"),
		FlightRules:          "V",
	}
	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	// An old plugin omits the hold fields, which arrive here as empty strings.
	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    existingStrip.Callsign,
		Origin:      existingStrip.Origin,
		Destination: existingStrip.Destination,
		Remarks:     "new remarks",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Equal(t, existingStrip.Hold, updatedStrip.Hold)
	assert.Equal(t, existingStrip.HoldType, updatedStrip.HoldType)
	assert.Equal(t, existingStrip.HoldEat, updatedStrip.HoldEat)
	assert.Equal(t, "V", updatedStrip.FlightRules)
	require.Equal(t, existingStrip.NextDisplay, updatedStrip.NextDisplay)
	assert.NotSame(t, existingStrip.NextDisplay, updatedStrip.NextDisplay)
	assert.Equal(t, existingStrip.NextControllerSector, updatedStrip.NextControllerSector)
}

func TestSyncEuroscopeStrip_ExistingStripClearsHoldWhenSupportedPluginReportsEmpty(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	sequence := int32(303)

	existingStrip := &models.Strip{
		Callsign:    "SAS129",
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_PUSH,
		Sequence:    &sequence,
		Hold:        "OLPIB",
		HoldType:    "enroute",
		HoldEat:     "1422",
	}
	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:      existingStrip.Callsign,
		Origin:        existingStrip.Origin,
		Destination:   existingStrip.Destination,
		HoldSupported: true,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Empty(t, updatedStrip.Hold)
	assert.Empty(t, updatedStrip.HoldType)
	assert.Empty(t, updatedStrip.HoldEat)
}

func TestSyncEuroscopeStrip_ExistingStripAcceptsActiveHoldAndUpdatesSyncState(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	sequence := int32(302)
	oldRemarks := "old remarks"

	existingStrip := &models.Strip{
		Callsign:    "SAS128",
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_PUSH,
		Sequence:    &sequence,
		Remarks:     &oldRemarks,
	}
	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	syncState := &shared.SyncState{
		Session:             &models.Session{ID: session},
		ExistingControllers: map[string]*models.Controller{},
		ExistingStrips: map[string]*models.Strip{
			existingStrip.Callsign: existingStrip,
		},
	}
	ctx = shared.WithSyncState(ctx, syncState)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    existingStrip.Callsign,
		Origin:      existingStrip.Origin,
		Destination: existingStrip.Destination,
		Remarks:     "new remarks",
		Hold:        "OLPIB",
		HoldType:    "enroute",
		HoldEat:     "1422",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Equal(t, "OLPIB", updatedStrip.Hold)
	assert.Equal(t, "enroute", updatedStrip.HoldType)
	assert.Equal(t, "1422", updatedStrip.HoldEat)
	assert.Equal(t, updatedStrip.Hold, existingStrip.Hold)
	assert.Equal(t, updatedStrip.HoldType, existingStrip.HoldType)
	assert.Equal(t, updatedStrip.HoldEat, existingStrip.HoldEat)
}

func TestSyncEuroscopeStrip_PreparesInitialEobtBeforePersistingWithoutAmendingFlightPlan(t *testing.T) {
	ctx := context.Background()
	const (
		session       = int32(1)
		callsign      = "SAS130"
		cid           = "1234567"
		rawEobt       = "1200"
		correctedEobt = "1030"
	)

	var createdStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, nil, stripRepo)
	cdmService := &spyStripCdmService{
		prepareEobtSyncFn: func(gotSession int32, data *models.CdmData, eobt string, _ time.Time) *models.CdmData {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, rawEobt, eobt)
			updated := data.Clone()
			correctedEobtValue := correctedEobt
			correctedTobtValue := correctedEobt
			updated.Eobt = &correctedEobtValue
			updated.Tobt = &correctedTobtValue
			updated.TobtAutoSynced = true
			updated.TobtConfirmedBy = nil
			updated.TobtManuallyConfirmed = false
			return updated
		},
	}
	svc.SetCdmService(cdmService)

	err := svc.syncEuroscopeStrip(ctx, session, cid, euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Eobt:     rawEobt,
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, createdStrip)
	require.NotNil(t, createdStrip.CdmData)
	assert.Equal(t, correctedEobt, helpers.ValueOrDefault(createdStrip.CdmData.Eobt))
	assert.Equal(t, correctedEobt, helpers.ValueOrDefault(createdStrip.CdmData.Tobt))
	assert.True(t, createdStrip.CdmData.TobtAutoSynced)
	assert.Empty(t, helpers.ValueOrDefault(createdStrip.CdmData.TobtConfirmedBy))
	assert.False(t, createdStrip.CdmData.TobtManuallyConfirmed)
	assert.Equal(t, 1, cdmService.prepareEobtSyncCalls)
	assert.Empty(t, esHub.Eobts, "VATSIM locks the pilot out of a plan amended by ATC")
}

// Runs the real CDM rules through strip persistence: the pilot's plan keeps its
// EOBT, so every later sync reports the same far-future value.
func TestSyncEuroscopeStrip_KeepsAdjustedEobtWhileFlightPlanIsUnchanged(t *testing.T) {
	ctx := context.Background()
	filed := time.Now().UTC().Add(2 * time.Hour).Format("1504")
	var stored *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			if stored == nil {
				return nil, pgx.ErrNoRows
			}
			current := *stored
			current.CdmData = stored.CdmData.Clone()
			return &current, nil
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error { stored = strip; return nil },
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) { stored = strip; return 1, nil },
	}
	svc, frontendHub, esHub := newSyncTestFixture(t, nil, stripRepo)
	cdmService, err := cdm.NewCdmService(cdm.ServiceDependencies{
		Client: cdm.NewClient(), Strips: stripRepo, Sessions: &testutil.MockSessionRepository{},
		Frontend: frontendHub, Euroscope: esHub, ValidationReevaluator: svc,
	})
	require.NoError(t, err)
	svc.SetCdmService(&syncTimingCdmService{service: cdmService})
	sync := func(route string) {
		require.NoError(t, svc.syncEuroscopeStrip(ctx, 1, "1234567", euroscope.Strip{
			Callsign: "SAS123", Origin: "EKCH", Destination: "ESSA", Eobt: filed, Route: route,
		}, "EKCH"))
	}

	sync("NEXEN")
	require.NotNil(t, stored)
	adjusted := helpers.ValueOrDefault(stored.CdmData.Eobt)
	require.NotEqual(t, filed, adjusted)
	require.Equal(t, filed, helpers.ValueOrDefault(stored.CdmData.FiledEobt))

	sync("NEXEN DCT")
	assert.Equal(t, "NEXEN DCT", helpers.ValueOrDefault(stored.Route))
	assert.Equal(t, adjusted, helpers.ValueOrDefault(stored.CdmData.Eobt))
	assert.Equal(t, adjusted, helpers.ValueOrDefault(stored.CdmData.Tobt))

	stored.EuroscopeSeenAt = nil // the aircraft disconnected and its strip was retained
	sync("NEXEN DCT")
	assert.Equal(t, adjusted, helpers.ValueOrDefault(stored.CdmData.Eobt))
	assert.Equal(t, adjusted, helpers.ValueOrDefault(stored.CdmData.Tobt))
	assert.Empty(t, esHub.Eobts)
}

// syncTimingCdmService uses the real EOBT rules without starting recalculation.
type syncTimingCdmService struct {
	spyStripCdmService
	service *cdm.Service
}

func (s *syncTimingCdmService) PrepareEuroscopeEobtSync(session int32, data *models.CdmData, eobt string, now time.Time) *models.CdmData {
	return s.service.PrepareEuroscopeEobtSync(session, data, eobt, now)
}

func (s *syncTimingCdmService) PrepareEuroscopeLogonSync(data *models.CdmData, eobt string, now time.Time) *models.CdmData {
	return s.service.PrepareEuroscopeLogonSync(data, eobt, now)
}

func TestPrepareEuroscopeEobtWithoutCdm_PreservesManualConfirmation(t *testing.T) {
	now := time.Date(2026, time.July, 13, 9, 0, 0, 0, time.UTC)
	previousEobt := "1000"
	confirmedTobt := "1015"
	confirmedBy := models.TobtConfirmedByPilot
	setBy := "PILOT"

	updated := prepareEuroscopeEobtWithoutCdm(&models.CdmData{
		Eobt:                  &previousEobt,
		Tobt:                  &confirmedTobt,
		TobtSetBy:             &setBy,
		TobtConfirmedBy:       &confirmedBy,
		TobtManuallyConfirmed: true,
	}, "1030", now)

	assert.Equal(t, "1030", helpers.ValueOrDefault(updated.Eobt))
	assert.Equal(t, confirmedTobt, helpers.ValueOrDefault(updated.Tobt))
	assert.Equal(t, confirmedBy, helpers.ValueOrDefault(updated.TobtConfirmedBy))
	assert.Equal(t, setBy, helpers.ValueOrDefault(updated.TobtSetBy))
	assert.True(t, updated.TobtManuallyConfirmed)
	assert.False(t, updated.TobtAutoSynced)
}

func TestSyncEuroscopeStrip_NewStripWithFlightPlanDoesNotCallSeparateHasFPUpdate(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS124"

	var (
		createdStrip  *models.Strip
		setHasFPCalls int
	)
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
		SetHasFPFn: func(_ context.Context, _ int32, _ string, _ bool) error {
			setHasFPCalls++
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		HasFp:    true,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, createdStrip)
	assert.True(t, createdStrip.HasFP)
	assert.Zero(t, setHasFPCalls)
}

func TestSyncEuroscopeStrip_ExistingStripWritesRouteAndHasFPInPrimaryUpdate(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS125"
	sequence := int32(300)

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_PUSH,
		Sequence:    &sequence,
		HasFP:       false,
	}

	var (
		updatedStrip     *models.Strip
		setHasFPCalls    int
		routeUpdateCalls int
	)
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		SetHasFPFn: func(_ context.Context, _ int32, _ string, _ bool) error {
			setHasFPCalls++
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	routeServer := &syncRouteComputerTestServer{
		MockServer: &testutil.MockServer{
			UpdateRouteForStripFn: func(_ string, _ int32, _ bool) error {
				routeUpdateCalls++
				return nil
			},
			ComputeNextDisplayForStripContextFn: func(_ context.Context, _ *models.Strip, sessionID int32) (*models.NextDisplay, error) {
				require.Equal(t, session, sessionID)
				return &models.NextDisplay{Label: "TW", Frequency: "118.105"}, nil
			},
		},
		computeNextOwnersFn: func(_ context.Context, strip *models.Strip, sessionId int32) ([]string, bool, error) {
			require.Equal(t, session, sessionId)
			require.Equal(t, callsign, strip.Callsign)
			return []string{"EKCH_TWR"}, true, nil
		},
	}
	svc.SetRouteRecalculator(routeServer)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Runway:      "22L",
		HasFp:       true,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Equal(t, []string{"EKCH_TWR"}, updatedStrip.NextOwners)
	require.Equal(t, &models.NextDisplay{Label: "TW", Frequency: "118.105"}, updatedStrip.NextDisplay)
	assert.True(t, updatedStrip.HasFP)
	assert.Zero(t, setHasFPCalls)
	assert.Zero(t, routeUpdateCalls)
}

func TestSyncEuroscopeStrip_NewStripPersistsSpokenCallsign(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	var createdStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       "WLF166",
		Origin:         "EKCH",
		SpokenCallsign: "WOLFAIR",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, createdStrip)
	require.NotNil(t, createdStrip.SpokenCallsign)
	assert.Equal(t, "WOLFAIR", *createdStrip.SpokenCallsign)
}

func TestSyncEuroscopeStrip_NewArrivalPersistsStar(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	var createdStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    "SAS101",
		Origin:      "ESSA",
		Destination: "EKCH",
		Star:        "LUXAL2A",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, createdStrip)
	require.NotNil(t, createdStrip.Star)
	assert.Equal(t, "LUXAL2A", *createdStrip.Star)
}

func TestSyncEuroscopeStrip_ExistingArrivalUpdatesStar(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	sequence := int32(300)
	existingStar := "LUXAL1A"

	existingStrip := &models.Strip{
		Callsign:    "SAS102",
		Origin:      "ESSA",
		Destination: "EKCH",
		Bay:         shared.BAY_FINAL,
		Sequence:    &sequence,
		Star:        &existingStar,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    "SAS102",
		Origin:      "ESSA",
		Destination: "EKCH",
		Star:        "LUXAL2A",
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.Star)
	assert.Equal(t, "LUXAL2A", *updatedStrip.Star)
}

func TestSyncEuroscopeStrip_ExistingStripUpdatesSpokenCallsign(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "WLF166"
	sequence := int32(300)
	existingSpokenCallsign := "OLDAIR"

	existingStrip := &models.Strip{
		Callsign:       callsign,
		Origin:         "EKCH",
		Destination:    "EGLL",
		Bay:            shared.BAY_PUSH,
		Sequence:       &sequence,
		SpokenCallsign: &existingSpokenCallsign,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       callsign,
		Origin:         "EKCH",
		Destination:    "EGLL",
		Runway:         "22L",
		SpokenCallsign: "WOLFAIR",
		HasFp:          true,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.SpokenCallsign)
	assert.Equal(t, "WOLFAIR", *updatedStrip.SpokenCallsign)
}

func TestSyncEuroscopeStrip_ParkedArrivalRefilesAsDepartureResetsLifecycleState(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS126"
	parkedState := euroscope.GroundStateParked
	existingStand := "A12"
	existingOwner := "EKCH_APP"
	existingReleasePoint := "NIKDA"
	existingRegistration := "OLDREG"
	existingTobt := "1010"
	existingAldt := "1020"
	pdcRemark := "OLD PDC"
	personsOnBoard := int32(87)
	fplType := "V"
	language := "EN"

	existingStrip := &models.Strip{
		Callsign:                 callsign,
		Origin:                   "ESSA",
		Destination:              "EKCH",
		Bay:                      shared.BAY_STAND,
		Sequence:                 func() *int32 { v := int32(900); return &v }(),
		State:                    &parkedState,
		Stand:                    &existingStand,
		Owner:                    &existingOwner,
		NextOwners:               []string{"EKCH_APN"},
		PreviousOwners:           []string{"EKCH_APP"},
		ReleasePoint:             &existingReleasePoint,
		Marked:                   true,
		Registration:             &existingRegistration,
		TrackingController:       "OLD_TRACK",
		RunwayCleared:            true,
		RunwayConfirmed:          true,
		UnexpectedChangeFields:   []string{"stand"},
		ControllerModifiedFields: []string{"route"},
		EngineType:               "J",
		IsManual:                 true,
		PersonsOnBoard:           &personsOnBoard,
		FplType:                  &fplType,
		Language:                 &language,
		HasFP:                    true,
		CdmData: (&models.CdmData{
			Tobt: &existingTobt,
			Aldt: &existingAldt,
		}).Normalize(),
		PdcData: (&models.PdcData{
			State:          "REQUESTED",
			RequestRemarks: &pdcRemark,
		}).Normalize(),
		ValidationStatus: &models.ValidationStatus{
			IssueType:      "PDC INVALID",
			Message:        "Old validation",
			OwningPosition: "EKCH_CL_DEL",
			Active:         true,
			ActivationKey:  "old-key",
		},
		Heading:         func() *int32 { v := int32(195); return &v }(),
		ClearedAltitude: func() *int32 { v := int32(3000); return &v }(),
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, hub, esHub := newSyncTestFixture(t, existingStrip, stripRepo)
	routeServer := &syncRouteComputerTestServer{
		MockServer: &testutil.MockServer{},
		computeNextOwnersFn: func(_ context.Context, strip *models.Strip, sessionID int32) ([]string, bool, error) {
			require.Equal(t, session, sessionID)
			require.Equal(t, callsign, strip.Callsign)
			return []string{"EKCH_CL_DEL"}, true, nil
		},
	}
	svc.SetRouteRecalculator(routeServer)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:        callsign,
		Origin:          "EKCH",
		Destination:     "EGLL",
		Remarks:         "REG/OYABC",
		Runway:          "04R",
		Eobt:            "1230",
		GroundState:     euroscope.GroundStateParked,
		Stand:           "B7",
		Heading:         195,
		ClearedAltitude: 3000,
		HasFp:           true,
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	assert.Equal(t, "EKCH", updatedStrip.Origin)
	assert.Equal(t, "EGLL", updatedStrip.Destination)
	assert.Equal(t, shared.BAY_NOT_CLEARED, updatedStrip.Bay)
	require.NotNil(t, updatedStrip.Sequence)
	assert.Equal(t, int32(InitialOrderSpacing), *updatedStrip.Sequence)
	require.NotNil(t, updatedStrip.State)
	assert.Equal(t, euroscope.GroundStateParked, *updatedStrip.State)
	assert.Nil(t, updatedStrip.Owner)
	assert.Equal(t, []string{"EKCH_CL_DEL"}, updatedStrip.NextOwners)
	assert.Empty(t, updatedStrip.PreviousOwners)
	assert.Nil(t, updatedStrip.ReleasePoint)
	assert.False(t, updatedStrip.Marked)
	assert.False(t, updatedStrip.RunwayCleared)
	assert.False(t, updatedStrip.RunwayConfirmed)
	assert.Empty(t, updatedStrip.UnexpectedChangeFields)
	assert.Empty(t, updatedStrip.ControllerModifiedFields)
	assert.False(t, updatedStrip.IsManual)
	assert.Nil(t, updatedStrip.PersonsOnBoard)
	assert.Nil(t, updatedStrip.FplType)
	assert.Nil(t, updatedStrip.Language)
	assert.Nil(t, updatedStrip.ValidationStatus)
	assert.False(t, updatedStrip.StartReq)
	require.NotNil(t, updatedStrip.Runway)
	assert.Equal(t, "04R", *updatedStrip.Runway)
	require.NotNil(t, updatedStrip.Heading)
	assert.Zero(t, *updatedStrip.Heading)
	require.NotNil(t, updatedStrip.ClearedAltitude)
	assert.Equal(t, int32(7000), *updatedStrip.ClearedAltitude)
	require.NotNil(t, updatedStrip.Registration)
	assert.Equal(t, "OYABC", *updatedStrip.Registration)
	require.NotNil(t, updatedStrip.CdmData)
	require.NotNil(t, updatedStrip.CdmData.Tobt)
	require.NotNil(t, updatedStrip.CdmData.Eobt)
	assert.Equal(t, "1230", *updatedStrip.CdmData.Tobt)
	assert.Equal(t, "1230", *updatedStrip.CdmData.Eobt)
	assert.Nil(t, updatedStrip.CdmData.Aldt)
	require.NotNil(t, updatedStrip.PdcData)
	assert.Equal(t, models.PdcStateNone, updatedStrip.PdcData.State)
	assert.Nil(t, updatedStrip.PdcData.RequestRemarks)
	require.Len(t, esHub.Headings, 1)
	assert.Equal(t, callsign, esHub.Headings[0].Callsign)
	assert.Zero(t, esHub.Headings[0].Heading)
	require.Len(t, esHub.ClearedAltitudes, 1)
	assert.Equal(t, callsign, esHub.ClearedAltitudes[0].Callsign)
	assert.Equal(t, int32(7000), esHub.ClearedAltitudes[0].Altitude)
	require.Len(t, hub.StripUpdates, 1)
	assert.Equal(t, callsign, hub.StripUpdates[0].Callsign)
}

func TestSyncEuroscopeStrip_ArrivalRefilesAsTaxiDepartureDoesNotStayHidden(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS127"
	parkedState := euroscope.GroundStateParked

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "ESSA",
		Destination: "EKCH",
		Bay:         shared.BAY_HIDDEN,
		State:       &parkedState,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		GroundState: euroscope.GroundStateTaxi,
		Position:    &euroscope.Position{},
		HasFp:       true,
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	assert.NotEqual(t, shared.BAY_HIDDEN, updatedStrip.Bay)
	assert.NotEqual(t, shared.BAY_ARR_HIDDEN, updatedStrip.Bay)
	assert.Contains(t, []string{shared.BAY_TAXI, shared.BAY_TAXI_LWR}, updatedStrip.Bay)
	require.NotNil(t, updatedStrip.State)
	assert.Equal(t, euroscope.GroundStateTaxi, *updatedStrip.State)
}

func TestSyncEuroscopeStrip_BlankFailoverSyncPreservesAdvancedDepartureBay(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS515"
	pushState := euroscope.GroundStatePush
	stand := "D4"

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_PUSH,
		State:       &pushState,
		Stand:       &stand,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, _ int32) (int64, error) {
			existingStrip.Bay = bay
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Equal(t, "EKCH", updatedStrip.Origin)
	assert.Equal(t, "EGLL", updatedStrip.Destination)
	assert.Equal(t, pushState, *updatedStrip.State)
	assert.Equal(t, shared.BAY_PUSH, updatedStrip.Bay)
}

func TestSyncEuroscopeStrip_DepartIgnoresStaleTaxiGroundState(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS516"
	departState := euroscope.GroundStateDepart

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_DEPART,
		State:       &departState,
	}

	var updatedStrip *models.Strip
	bayMoveCalls := 0
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			bayMoveCalls++
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		GroundState: euroscope.GroundStateTaxi,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.State)
	assert.Equal(t, departState, *updatedStrip.State)
	assert.Equal(t, shared.BAY_DEPART, updatedStrip.Bay)
	assert.Zero(t, bayMoveCalls, "stale TAXI sync must not resequence a DEPART strip")
}

func TestSyncEuroscopeStrip_DepartWithoutStateTreatsStaleTaxiAsLineup(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS517"

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_DEPART,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		GroundState: euroscope.GroundStateTaxi,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.State)
	assert.Equal(t, euroscope.GroundStateLineup, *updatedStrip.State)
	assert.Equal(t, shared.BAY_DEPART, updatedStrip.Bay)
}

func TestSyncEuroscopeStrip_AirborneTransitionInitiatesHandover(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "incremental"
		if batch {
			name = "full-sync"
		}
		t.Run(name, func(t *testing.T) {
			const session = int32(1)
			const callsign = "SAS123"
			owner, sid, cid := "118.105", "NEXEN2A", "123456"
			current := &models.Strip{
				ID: 1, Session: session, Callsign: callsign, Origin: "EKCH", Destination: "ESSA",
				Bay: shared.BAY_DEPART, Owner: &owner, Sid: &sid,
			}
			stripRepo := &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
					return current, nil
				},
				UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
					copy := *strip
					current = &copy
					return 1, nil
				},
				UpdateAircraftPositionAndBayFn: func(_ context.Context, _ int32, _ string, lat, lon *float64, alt *int32, bay string, _ int32, _ int32) (int64, error) {
					current.PositionLatitude, current.PositionLongitude, current.PositionAltitude = lat, lon, alt
					current.Bay = bay
					return 1, nil
				},
			}
			svc, frontend, es := newSyncTestFixture(t, current, stripRepo)
			svc.SetControllerRepo(&testutil.MockControllerRepository{
				ListBySessionFn: func(context.Context, int32) ([]*models.Controller, error) {
					return []*models.Controller{
						{Callsign: "EKCH_A_TWR", Position: owner, Cid: &cid},
						{Callsign: "EKCH_K_DEP", Position: "124.980"},
					}, nil
				},
			})
			var created []*models.Coordination
			svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
				GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) {
					if len(created) > 0 {
						return created[0], nil
					}
					return nil, pgx.ErrNoRows
				},
				CreateFn: func(_ context.Context, coordination *models.Coordination) error {
					created = append(created, coordination)
					return nil
				},
			})
			ctx := context.Background()
			if batch {
				ctx = shared.WithSyncState(ctx, &shared.SyncState{
					Session:        &models.Session{ID: session, Airport: "EKCH"},
					ExistingStrips: map[string]*models.Strip{callsign: current},
				})
			}
			incoming := euroscope.Strip{
				Callsign: callsign, Origin: "EKCH", Destination: "ESSA", Cleared: true, Sid: sid,
				Position: &euroscope.Position{Lat: shared.AirportLatitude, Lon: shared.AirportLongitude, Altitude: 250},
			}
			require.NoError(t, svc.syncEuroscopeStrip(ctx, session, "", incoming, "EKCH"))
			require.Equal(t, shared.BAY_AIRBORNE, current.Bay)
			require.Len(t, created, 1)
			assert.Equal(t, owner, created[0].FromPosition)
			assert.Equal(t, "124.980", created[0].ToPosition)
			require.Len(t, frontend.CoordinationTransfers, 1)
			require.Len(t, es.CoordinationHandovers, 1)
			assert.Equal(t, cid, es.CoordinationHandovers[0].Cid)
			assert.Equal(t, "EKCH_K_DEP", es.CoordinationHandovers[0].TargetCallsign)

			require.NoError(t, svc.syncEuroscopeStrip(ctx, session, "", incoming, "EKCH"))
			assert.Len(t, created, 1, "subsequent airborne observations must not initiate another handover")
			assert.Len(t, es.CoordinationHandovers, 1)
			require.NoError(t, svc.UpdateAircraftPosition(context.Background(), session, callsign, shared.AirportLatitude, shared.AirportLongitude, 300, "EKCH"))
			assert.Len(t, created, 1, "later position updates must not initiate another handover")
			assert.Len(t, es.CoordinationHandovers, 1)
		})
	}
}

func TestSyncEuroscopeStrip_AirborneTransitionRespectsExistingCoordination(t *testing.T) {
	const callsign = "SAS123"
	owner, sid, cid := "118.105", "NEXEN2A", "123456"
	current := &models.Strip{
		ID: 1, Session: 1, Callsign: callsign, Origin: "EKCH", Destination: "ESSA",
		Bay: shared.BAY_DEPART, Owner: &owner, Sid: &sid,
	}
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return current, nil },
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			copy := *strip
			current = &copy
			return 1, nil
		},
	}
	svc, frontend, es := newSyncTestFixture(t, current, stripRepo)
	svc.SetControllerRepo(&testutil.MockControllerRepository{
		ListBySessionFn: func(context.Context, int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "EKCH_A_TWR", Position: owner, Cid: &cid},
				{Callsign: "EKCH_K_DEP", Position: "124.980"},
			}, nil
		},
	})
	svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
		GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) {
			return &models.Coordination{ToPosition: "120.255"}, nil
		},
		CreateFn: func(context.Context, *models.Coordination) error {
			t.Fatal("must not replace pending coordination")
			return nil
		},
	})
	require.NoError(t, svc.syncEuroscopeStrip(context.Background(), 1, "", euroscope.Strip{
		Callsign: callsign, Origin: "EKCH", Destination: "ESSA", Cleared: true, Sid: sid,
		Position: &euroscope.Position{Lat: shared.AirportLatitude, Lon: shared.AirportLongitude, Altitude: 250},
	}, "EKCH"))
	assert.Equal(t, shared.BAY_AIRBORNE, current.Bay)
	assert.Empty(t, frontend.CoordinationTransfers)
	assert.Empty(t, es.CoordinationHandovers)
}

func TestSyncEuroscopeStrip_AirborneTransitionDoesNotTransferWhenPersistenceFails(t *testing.T) {
	owner, sid := "118.105", "NEXEN2A"
	current := &models.Strip{
		ID: 1, Session: 1, Callsign: "SAS123", Origin: "EKCH", Destination: "ESSA",
		Bay: shared.BAY_DEPART, Owner: &owner, Sid: &sid,
	}
	writeErr := errors.New("strip write failed")
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return current, nil },
		UpdateFn: func(context.Context, *models.Strip) (int64, error) {
			return 0, writeErr
		},
	}
	svc, frontend, es := newSyncTestFixture(t, current, stripRepo)
	err := svc.syncEuroscopeStrip(context.Background(), 1, "", euroscope.Strip{
		Callsign: current.Callsign, Origin: "EKCH", Destination: "ESSA", Cleared: true, Sid: sid,
		Position: &euroscope.Position{Lat: shared.AirportLatitude, Lon: shared.AirportLongitude, Altitude: 250},
	}, "EKCH")
	require.ErrorIs(t, err, writeErr)
	assert.Empty(t, frontend.CoordinationTransfers)
	assert.Empty(t, es.CoordinationHandovers)
}

func TestUpdateAircraftPosition_AirborneTransitionInitiatesHandover(t *testing.T) {
	const session = int32(1)
	const callsign = "SAS123"
	owner, sid, cid := "118.105", "NEXEN2A", "123456"
	current := &models.Strip{
		ID: 1, Session: session, Callsign: callsign, Origin: "EKCH", Destination: "ESSA",
		Bay: shared.BAY_DEPART, Owner: &owner, Sid: &sid,
	}
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			return current, nil
		},
		UpdateAircraftPositionAndBayFn: func(_ context.Context, _ int32, _ string, lat, lon *float64, altitude *int32, bay string, _ int32, _ int32) (int64, error) {
			current.PositionLatitude, current.PositionLongitude, current.PositionAltitude = lat, lon, altitude
			current.Bay = bay
			return 1, nil
		},
	}
	svc, frontend, es := newSyncTestFixture(t, current, stripRepo)
	svc.SetControllerRepo(&testutil.MockControllerRepository{
		ListBySessionFn: func(context.Context, int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "EKCH_A_TWR", Position: owner, Cid: &cid},
				{Callsign: "EKCH_K_DEP", Position: "124.980"},
			}, nil
		},
	})
	var created []*models.Coordination
	svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
		GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) {
			if len(created) > 0 {
				return created[0], nil
			}
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, coordination *models.Coordination) error {
			created = append(created, coordination)
			return nil
		},
	})

	require.NoError(t, svc.UpdateAircraftPosition(context.Background(), session, callsign, shared.AirportLatitude, shared.AirportLongitude, 5000, "EKCH"))

	assert.Equal(t, shared.BAY_AIRBORNE, current.Bay)
	require.Len(t, created, 1)
	assert.Equal(t, owner, created[0].FromPosition)
	assert.Equal(t, "124.980", created[0].ToPosition)
	require.Len(t, frontend.CoordinationTransfers, 1)
	require.Len(t, es.CoordinationHandovers, 1)
}

func TestSyncEuroscopeStrip_AirborneIgnoresStaleTaxiGroundState(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS518"

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_AIRBORNE,
	}

	var updatedStrip *models.Strip
	bayMoveCalls := 0
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			bayMoveCalls++
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		GroundState: euroscope.GroundStateTaxi,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.State)
	assert.Equal(t, euroscope.GroundStateUnknown, *updatedStrip.State)
	assert.Equal(t, shared.BAY_AIRBORNE, updatedStrip.Bay)
	assert.Zero(t, bayMoveCalls, "stale TAXI sync must not resequence an AIRBORNE strip")
}

func TestSyncEuroscopeStrip_AirborneWithStoredTaxiTreatsStaleTaxiAsUnknown(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS519"
	taxiState := euroscope.GroundStateTaxi

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		Bay:         shared.BAY_AIRBORNE,
		State:       &taxiState,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	strip := euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EKCH",
		Destination: "EGLL",
		GroundState: euroscope.GroundStateTaxi,
		Position:    &euroscope.Position{},
	}
	strip.Position.Lat = shared.AirportLatitude
	strip.Position.Lon = shared.AirportLongitude
	strip.Position.Altitude = shared.AirportElevation + 700

	err := svc.syncEuroscopeStrip(ctx, session, "", strip, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.State)
	assert.Equal(t, euroscope.GroundStateUnknown, *updatedStrip.State)
	assert.Equal(t, shared.BAY_AIRBORNE, updatedStrip.Bay)
}

func TestSyncEuroscopeStrip_ExistingHiddenNonArrivalBecomesArrivalStartsInArrHidden(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "DLH8LL"

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "EDDF",
		Destination: "ESSA",
		Bay:         shared.BAY_HIDDEN,
	}

	var updatedStrip *models.Strip
	var movedToBay string

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, _ int32) (int64, error) {
			movedToBay = bay
			return 1, nil
		},
	}

	svc, hub, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "EDDF",
		Destination: "EKCH",
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	assert.Equal(t, "EKCH", updatedStrip.Destination)
	assert.Equal(t, shared.BAY_ARR_HIDDEN, updatedStrip.Bay)
	assert.Empty(t, movedToBay)
	require.Len(t, hub.StripUpdates, 1)
	assert.Equal(t, callsign, hub.StripUpdates[0].Callsign)
}

func TestSyncEuroscopeStrip_ExistingArrivalAutoHiddenRemainsHidden(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS432"
	sequence := int32(500)

	existingStrip := &models.Strip{
		Callsign:    callsign,
		Origin:      "ESSA",
		Destination: "EKCH",
		Bay:         shared.BAY_HIDDEN,
		Sequence:    &sequence,
	}

	var updatedStrip *models.Strip
	var movedToBay string

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, _ int32) (int64, error) {
			movedToBay = bay
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    callsign,
		Origin:      "ESSA",
		Destination: "EKCH",
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	assert.Equal(t, shared.BAY_HIDDEN, updatedStrip.Bay)
	require.NotNil(t, updatedStrip.Sequence)
	assert.Equal(t, sequence, *updatedStrip.Sequence)
	assert.Empty(t, movedToBay)
}

func TestSyncEuroscopeStrip_LocalDepartureTriggersCdmRecalculation(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)
	cdmService := &spyStripCdmService{}
	svc.SetCdmService(cdmService)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: "SAS123",
		Origin:   "EKCH",
	}, "EKCH")
	require.NoError(t, err)
	assert.True(t, cdmService.recalcTriggered)
	assert.Equal(t, session, cdmService.recalcSession)
	assert.Equal(t, "EKCH", cdmService.recalcAirport)
}

func TestSyncEuroscopeStrip_LaterEobtSyncsTobtAndMarksRecalculation(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS125"

	currentTobt := "1015"
	laterEobt := "1030"

	existingStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_NOT_CLEARED,
		CdmData: (&models.CdmData{
			Tobt: &currentTobt,
		}).Normalize(),
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Eobt:     laterEobt,
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.CdmData)
	require.NotNil(t, updatedStrip.CdmData.Eobt)
	require.NotNil(t, updatedStrip.CdmData.Tobt)
	assert.Equal(t, laterEobt, *updatedStrip.CdmData.Eobt)
	assert.Equal(t, laterEobt, *updatedStrip.CdmData.Tobt)
	assert.True(t, updatedStrip.CdmData.Recalculate)
}

func TestSyncEuroscopeStrip_EarlierEobtDoesNotSyncTobtOrMarkRecalculation(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS126"

	currentTobt := "1030"
	earlierEobt := "1015"

	existingStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_NOT_CLEARED,
		CdmData: (&models.CdmData{
			Tobt: &currentTobt,
		}).Normalize(),
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Eobt:     earlierEobt,
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.CdmData)
	require.NotNil(t, updatedStrip.CdmData.Eobt)
	require.NotNil(t, updatedStrip.CdmData.Tobt)
	assert.Equal(t, earlierEobt, *updatedStrip.CdmData.Eobt)
	assert.Equal(t, currentTobt, *updatedStrip.CdmData.Tobt)
	assert.False(t, updatedStrip.CdmData.Recalculate)
}

func TestSyncEuroscopeStrip_PhaseInvalidEobtUpdateMarksRecalculationWithoutSyncingTobt(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS127"

	currentTobt := "1030"
	earlierEobt := "1015"
	phase := "I"

	existingStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_NOT_CLEARED,
		CdmData: (&models.CdmData{
			Tobt:  &currentTobt,
			Phase: &phase,
		}).Normalize(),
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Eobt:     earlierEobt,
	}, "EKCH")
	require.NoError(t, err)

	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.CdmData)
	require.NotNil(t, updatedStrip.CdmData.Eobt)
	require.NotNil(t, updatedStrip.CdmData.Tobt)
	assert.Equal(t, earlierEobt, *updatedStrip.CdmData.Eobt)
	assert.Equal(t, currentTobt, *updatedStrip.CdmData.Tobt)
	assert.True(t, updatedStrip.CdmData.Recalculate)
}

func TestSyncEuroscopeStrip_ArrivalDoesNotTriggerCdmRecalculation(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	var createdStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdStrip = strip
			return nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, nil, stripRepo)
	cdmService := &spyStripCdmService{}
	svc.SetCdmService(cdmService)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    "DLH432",
		Origin:      "EDDF",
		Destination: "EKCH",
	}, "EKCH")
	require.NoError(t, err)
	assert.False(t, cdmService.recalcTriggered)
	assert.Zero(t, cdmService.prepareEobtSyncCalls)
	require.NotNil(t, createdStrip)
	require.NotNil(t, createdStrip.CdmData)
	assert.Empty(t, helpers.ValueOrDefault(createdStrip.CdmData.Eobt))
	assert.Empty(t, helpers.ValueOrDefault(createdStrip.CdmData.Tobt))
	assert.Empty(t, esHub.Eobts)
}

func TestSyncEuroscopeStrip_NewStrip_TaxiNoGndOnline_InsertsTaxiLwr(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	var createdBay string
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, strip *models.Strip) error {
			createdBay = strip.Bay
			return nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, nil, stripRepo)
	svc.SetControllerRepo(&testutil.MockControllerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Position: "118.105"}, // EKCH_A_TWR — no GND
			}, nil
		},
	})

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    "SAS500",
		Origin:      "EKCH",
		GroundState: "TAXI",
	}, "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_TAXI_LWR, createdBay, "no GND online → new TAXI strip should be inserted at TAXI_LWR")
}

func TestSyncEuroscopeStrip_ExistingStrip_TaxiNoGndOnline_UpdatesTaxiLwr(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	pushState := "PUSH"
	existingStrip := &models.Strip{
		Callsign: "SAS501",
		Origin:   "EKCH",
		Bay:      shared.BAY_PUSH,
		State:    &pushState,
	}

	var updatedBay string
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedBay = strip.Bay
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	svc.SetControllerRepo(&testutil.MockControllerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Position: "118.105"}, // EKCH_A_TWR — no GND
			}, nil
		},
	})

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    "SAS501",
		Origin:      "EKCH",
		GroundState: "TAXI",
	}, "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_TAXI_LWR, updatedBay, "no GND online → PUSH→TAXI transition should land in TAXI_LWR")
}

func TestSyncEuroscopeStrip_WithSyncState_DefersBayAndValidationFollowUp(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	pushState := euroscope.GroundStatePush
	existingStrip := &models.Strip{
		Callsign: "SAS599",
		Origin:   "EKCH",
		Bay:      shared.BAY_PUSH,
		State:    &pushState,
	}

	var updateCalls int
	var bayMoveCalls int
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updateCalls++
			assert.Equal(t, shared.BAY_TAXI_LWR, strip.Bay)
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			bayMoveCalls++
			return 1, nil
		},
	}

	svc, hub, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	syncState := &shared.SyncState{
		Session:             &models.Session{ID: session},
		ExistingControllers: map[string]*models.Controller{},
		ExistingStrips: map[string]*models.Strip{
			existingStrip.Callsign: existingStrip,
		},
	}
	ctx = shared.WithSyncState(ctx, syncState)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:    "SAS599",
		Origin:      "EKCH",
		GroundState: euroscope.GroundStateTaxi,
	}, "EKCH")
	require.NoError(t, err)

	assert.Equal(t, 1, updateCalls)
	assert.Zero(t, bayMoveCalls, "sync-mode should not issue a separate bay resequencing write")
	assert.Empty(t, syncState.BayUpdates)
	assert.True(t, syncState.SquawkValidation, "sync-mode should batch session validation work")
	assert.Contains(t, syncState.SortedStripUpdates(), "SAS599")
	assert.Empty(t, hub.StripUpdates, "sync-mode should defer frontend strip updates until finalization")
}

func TestSyncStrip_FirstEuroscopeObservationQueuesFullSyncFrontendUpdate(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS597"
	seedStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_NOT_CLEARED,
	}
	incoming := euroscope.Strip{Callsign: callsign, Origin: "EKCH"}
	var existingStrip *models.Strip
	seedRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return seedStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			existingStrip = strip
			return 1, nil
		},
	}
	seedService, _, _ := newSyncTestFixture(t, seedStrip, seedRepo)
	require.NoError(t, seedService.syncEuroscopeStrip(ctx, session, "", incoming, "EKCH"))
	require.NotNil(t, existingStrip)
	existingStrip.EuroscopeSeenAt = nil

	marked := false
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, _ *models.Strip) (int64, error) {
			t.Fatal("an otherwise unchanged first observation must not require a strip update")
			return 0, nil
		},
		MarkEuroscopeSeenFn: func(_ context.Context, gotSession int32, gotCallsign string) error {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			marked = true
			return nil
		},
	}

	svc, hub, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	syncState := &shared.SyncState{
		Session:             &models.Session{ID: session},
		ExistingControllers: map[string]*models.Controller{},
		ExistingStrips: map[string]*models.Strip{
			callsign: existingStrip,
		},
	}
	ctx = shared.WithSyncState(ctx, syncState)

	err := svc.SyncStrip(ctx, session, "", incoming, "EKCH")

	require.NoError(t, err)
	assert.True(t, marked)
	assert.Contains(t, syncState.SortedStripUpdates(), callsign)
	assert.Empty(t, hub.StripUpdates, "full sync must defer publication until finalization")
}

func TestSyncEuroscopeStrip_WithSyncState_SameBayPreservesSequenceAndSkipsBayUpdate(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS598"
	sequence := int32(600)
	existingStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_CLEARED,
		PdcState: "CONFIRMED",
		Cleared:  true,
		Sequence: &sequence,
	}

	var updatedStrip *models.Strip
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
	}

	svc, hub, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	syncState := &shared.SyncState{
		Session:             &models.Session{ID: session},
		ExistingControllers: map[string]*models.Controller{},
		ExistingStrips: map[string]*models.Strip{
			existingStrip.Callsign: existingStrip,
		},
	}
	ctx = shared.WithSyncState(ctx, syncState)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Cleared:  false,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	require.NotNil(t, updatedStrip.Sequence)
	assert.Equal(t, sequence, *updatedStrip.Sequence)
	assert.Empty(t, syncState.BayUpdates, "same-bay sync updates must not schedule MoveToBay")
	assert.Contains(t, syncState.SortedStripUpdates(), callsign)
	assert.Empty(t, hub.StripUpdates, "sync-mode should defer frontend strip updates until finalization")
}

func TestSyncEuroscopeStrip_ExistingPendingPdcStrip_DoesNotFallBackToNotCleared(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS502"
	sequence := int32(700)

	existingStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_CLEARED,
		PdcState: "CLEARED",
		Cleared:  false,
		Sequence: &sequence,
	}

	var updatedStrip *models.Strip
	var movedToBay string
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, _ int32) (int64, error) {
			movedToBay = bay
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Cleared:  false,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Equal(t, shared.BAY_CLEARED, updatedStrip.Bay)
	assert.False(t, updatedStrip.Cleared)
	require.NotNil(t, updatedStrip.Sequence)
	assert.Equal(t, sequence, *updatedStrip.Sequence)
	assert.Empty(t, movedToBay)
}

func TestSyncEuroscopeStrip_ExistingConfirmedPdcStrip_PreservesClearedFlagUntilSyncCatchesUp(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS503"
	sequence := int32(800)

	existingStrip := &models.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Bay:      shared.BAY_CLEARED,
		PdcState: "CONFIRMED",
		Cleared:  true,
		Sequence: &sequence,
	}

	var updatedStrip *models.Strip
	var movedToBay string
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, _ int32) (int64, error) {
			movedToBay = bay
			return 1, nil
		},
	}

	svc, _, _ := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Cleared:  false,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.True(t, updatedStrip.Cleared)
	assert.Equal(t, shared.BAY_CLEARED, updatedStrip.Bay)
	require.NotNil(t, updatedStrip.Sequence)
	assert.Equal(t, sequence, *updatedStrip.Sequence)
	assert.Empty(t, movedToBay)
}

func TestSyncEuroscopeStrip_MoveBackToNotCleared_ClearsOwner(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS504"
	owner := "EKCH_GND"
	getByCallsignCalls := 0
	var routeUpdateCallsign string
	var routeUpdateSession int32
	var routeUpdateSendUpdate bool

	existingStrip := &models.Strip{
		Callsign:       callsign,
		Origin:         "EKCH",
		Bay:            shared.BAY_PUSH,
		Cleared:        false,
		Owner:          &owner,
		Version:        int32(7),
		NextOwners:     []string{"EKCH_TWR"},
		PreviousOwners: []string{"EKCH_CL_DEL"},
	}

	var updatedStrip *models.Strip
	var movedToBay string
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			getByCallsignCalls++
			if getByCallsignCalls == 1 {
				return existingStrip, nil
			}

			return &models.Strip{
				Callsign:       callsign,
				Origin:         "EKCH",
				Bay:            shared.BAY_NOT_CLEARED,
				Cleared:        false,
				Owner:          nil,
				Version:        int32(8),
				NextOwners:     []string{"EKCH_TWR"},
				PreviousOwners: []string{},
			}, nil
		},
		UpdateFn: func(_ context.Context, strip *models.Strip) (int64, error) {
			updatedStrip = strip
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, _ int32) (int64, error) {
			movedToBay = bay
			return 1, nil
		},
		SetPreviousOwnersFn: func(_ context.Context, _ int32, _ string, previousOwners []string) error {
			assert.Empty(t, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, newOwner *string, version int32) (int64, error) {
			assert.Nil(t, newOwner)
			assert.Equal(t, int32(8), version)
			return 1, nil
		},
	}

	svc, hub, _ := newSyncTestFixture(t, existingStrip, stripRepo)
	svc.SetRouteRecalculator(&testutil.MockServer{
		UpdateRouteForStripFn: func(cs string, sess int32, sendUpdate bool) error {
			routeUpdateCallsign = cs
			routeUpdateSession = sess
			routeUpdateSendUpdate = sendUpdate
			return nil
		},
	})

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign: callsign,
		Origin:   "EKCH",
		Cleared:  false,
	}, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, updatedStrip)
	assert.Equal(t, shared.BAY_NOT_CLEARED, updatedStrip.Bay)
	assert.Nil(t, updatedStrip.Owner)
	assert.Empty(t, updatedStrip.PreviousOwners)
	assert.Empty(t, movedToBay)
	require.Len(t, hub.StripUpdates, 1)
	assert.Equal(t, callsign, hub.StripUpdates[0].Callsign)
	assert.Equal(t, callsign, routeUpdateCallsign)
	assert.Equal(t, session, routeUpdateSession)
	assert.False(t, routeUpdateSendUpdate)
}

func TestShouldRestartStripLifecycle_ReusedCompletedDepartureOnGround(t *testing.T) {
	existing := &models.Strip{
		Origin:      "EKCH",
		Destination: "ENGM",
		Bay:         shared.BAY_HIDDEN_DEP,
	}
	incoming := euroscope.Strip{Origin: "EKCH", Destination: "ENGM", Position: &euroscope.Position{}}
	incoming.Position = &euroscope.Position{}
	incoming.Position.Lat = shared.AirportLatitude
	incoming.Position.Lon = shared.AirportLongitude
	incoming.Position.Altitude = shared.AirportElevation

	assert.True(t, shouldRestartStripLifecycle(existing, incoming, "EKCH"))
}

func TestShouldRestartStripLifecycle_AirborneCompletedDepartureDoesNotRestart(t *testing.T) {
	existing := &models.Strip{
		Origin:      "EKCH",
		Destination: "ENGM",
		Bay:         shared.BAY_HIDDEN_DEP,
	}
	incoming := euroscope.Strip{Origin: "EKCH", Destination: "ENGM", Position: &euroscope.Position{}}
	incoming.Position = &euroscope.Position{}
	incoming.Position.Lat = shared.AirportLatitude
	incoming.Position.Lon = shared.AirportLongitude
	incoming.Position.Altitude = int32(shared.AirportElevation) + int32(config.GetAirborneAltitudeAGL()) + 1

	assert.False(t, shouldRestartStripLifecycle(existing, incoming, "EKCH"))
}

func TestSyncEuroscopeStrip_NewLocalDepartureWithReservedAssignedSquawk_GeneratesSquawk(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, _ *models.Strip) error {
			return nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       "SAS777",
		Origin:         "EKCH",
		AssignedSquawk: "2000",
	}, "EKCH")
	require.NoError(t, err)
	require.Len(t, esHub.GenerateSquawks, 1)
	assert.Equal(t, session, esHub.GenerateSquawks[0].Session)
	assert.Equal(t, "SAS777", esHub.GenerateSquawks[0].Callsign)
	assert.Equal(t, "", esHub.GenerateSquawks[0].Cid)
}

func TestSyncEuroscopeStrip_FirstEuroscopeSyncOfVatsimDepartureWithReservedAssignedSquawk_GeneratesSquawk(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	reservedSquawk := "2000"
	existingStrip := &models.Strip{
		Callsign:       "SAS780",
		Origin:         "EKCH",
		Destination:    "EGLL",
		Bay:            "DEP_HIDDEN",
		AssignedSquawk: &reservedSquawk,
		HasFP:          true,
	}
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, _ *models.Strip) (int64, error) {
			return 1, nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       existingStrip.Callsign,
		Origin:         "EKCH",
		Destination:    "EGLL",
		AssignedSquawk: reservedSquawk,
		HasFp:          true,
	}, "EKCH")
	require.NoError(t, err)
	require.Len(t, esHub.GenerateSquawks, 1)
	assert.Equal(t, session, esHub.GenerateSquawks[0].Session)
	assert.Equal(t, existingStrip.Callsign, esHub.GenerateSquawks[0].Callsign)
	assert.Equal(t, "", esHub.GenerateSquawks[0].Cid)
}

func TestSyncEuroscopeStrip_RepeatEuroscopeSyncOfVatsimDepartureDoesNotGenerateSquawk(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	reservedSquawk := "2000"
	euroscopeSeenAt := time.Now().UTC()
	existingStrip := &models.Strip{
		Callsign:        "SAS781",
		Origin:          "EKCH",
		Destination:     "EGLL",
		Bay:             "DEP_HIDDEN",
		AssignedSquawk:  &reservedSquawk,
		EuroscopeSeenAt: &euroscopeSeenAt,
		HasFP:           true,
	}
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return existingStrip, nil
		},
		UpdateFn: func(_ context.Context, _ *models.Strip) (int64, error) {
			return 1, nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, existingStrip, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       existingStrip.Callsign,
		Origin:         "EKCH",
		Destination:    "EGLL",
		AssignedSquawk: reservedSquawk,
		HasFp:          true,
	}, "EKCH")
	require.NoError(t, err)
	assert.Empty(t, esHub.GenerateSquawks)
}

func TestSyncEuroscopeStrip_NewLocalDepartureWithReservedAssignedSquawkAndCleared_DoesNotGenerateSquawk(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, _ *models.Strip) error {
			return nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       "SAS778",
		Origin:         "EKCH",
		AssignedSquawk: "2000",
		Cleared:        true,
	}, "EKCH")
	require.NoError(t, err)
	assert.Empty(t, esHub.GenerateSquawks)
}

func TestSyncEuroscopeStrip_NewLocalDepartureWithReservedAssignedSquawkAndTaxiState_DoesNotGenerateSquawk(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, _ *models.Strip) error {
			return nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       "SAS779",
		Origin:         "EKCH",
		AssignedSquawk: "2000",
		GroundState:    euroscope.GroundStateTaxi,
	}, "EKCH")
	require.NoError(t, err)
	assert.Empty(t, esHub.GenerateSquawks)
}

func TestSyncEuroscopeStrip_NewArrivalWithReservedAssignedSquawk_DoesNotGenerateSquawk(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
		CreateFn: func(_ context.Context, _ *models.Strip) error {
			return nil
		},
	}

	svc, _, esHub := newSyncTestFixture(t, nil, stripRepo)

	err := svc.syncEuroscopeStrip(ctx, session, "", euroscope.Strip{
		Callsign:       "DLH777",
		Origin:         "EDDF",
		Destination:    "EKCH",
		AssignedSquawk: "2000",
	}, "EKCH")
	require.NoError(t, err)
	assert.Empty(t, esHub.GenerateSquawks)
}
