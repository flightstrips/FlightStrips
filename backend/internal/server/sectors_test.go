package server

import (
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestComputeSectorChanges_UsesPublicSectorNameForVariants(t *testing.T) {
	t.Parallel()

	changes := computeSectorChanges(
		[]*models.SectorOwner{
			{Sector: []string{"GWA"}, Position: frequencyForPosition(t, "EKCH_A_TWR")},
		},
		[]*models.SectorOwner{
			{Sector: []string{"GWA"}, Position: frequencyForPosition(t, "EKCH_D_TWR")},
		},
	)

	require.Len(t, changes, 1)
	assert.Equal(t, "GW", changes[0].SectorName)
	assert.Equal(t, "EKCH_A_TWR", changes[0].FromPosition)
	assert.Equal(t, "EKCH_D_TWR", changes[0].ToPosition)
}

func TestGetControllersForUpdate_ReusesMessageSnapshot(t *testing.T) {
	listCalls := 0
	repo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, session int32) ([]*models.Controller, error) {
			listCalls++
			return []*models.Controller{{Session: session, Callsign: "EKCH_APP"}}, nil
		},
	}
	state := &shared.WebsocketMessageState{MessageType: "aircraft_position_update"}
	ctx := shared.WithWebsocketMessageState(context.Background(), state)

	first, err := getControllersForUpdate(ctx, repo, 42)
	require.NoError(t, err)
	second, err := getControllersForUpdate(ctx, repo, 42)
	require.NoError(t, err)

	assert.Equal(t, first, second)
	assert.Equal(t, 1, listCalls)
	assert.Equal(t, 1, state.DBOperations)
	assert.Same(t, first[0], state.ExistingControllers["EKCH_APP"])
}

func TestComputeSectorChanges_ReportsBothGWVariantsWithPublicName(t *testing.T) {
	t.Parallel()

	changes := computeSectorChanges(
		[]*models.SectorOwner{
			{
				Sector:   []string{"GWA"},
				Position: frequencyForPosition(t, "EKCH_A_TWR"),
			},
			{
				Sector:   []string{"GWD"},
				Position: frequencyForPosition(t, "EKCH_GW_TWR"),
			},
		},
		[]*models.SectorOwner{
			{
				Sector:   []string{"GWA"},
				Position: frequencyForPosition(t, "EKCH_D_TWR"),
			},
			{
				Sector:   []string{"GWD"},
				Position: frequencyForPosition(t, "EKCH_D_TWR"),
			},
		},
	)

	require.Len(t, changes, 2)
	assert.ElementsMatch(t, []string{"GW", "GW"}, []string{changes[0].SectorName, changes[1].SectorName})
	assert.ElementsMatch(t,
		[]string{"EKCH_A_TWR", "EKCH_GW_TWR"},
		[]string{changes[0].FromPosition, changes[1].FromPosition},
	)
	assert.ElementsMatch(t,
		[]string{"EKCH_D_TWR", "EKCH_D_TWR"},
		[]string{changes[0].ToPosition, changes[1].ToPosition},
	)
}

func TestComputeSectorChanges_UnknownSectorNamePassesThrough(t *testing.T) {
	t.Parallel()

	changes := computeSectorChanges(
		nil,
		[]*models.SectorOwner{
			{Sector: []string{"CUSTOM"}, Position: frequencyForPosition(t, "EKCH_A_TWR")},
		},
	)

	require.Len(t, changes, 1)
	assert.Equal(t, "CUSTOM", changes[0].SectorName)
	assert.Equal(t, "", changes[0].FromPosition)
	assert.Equal(t, "EKCH_A_TWR", changes[0].ToPosition)
}

func TestEkchGwArrivalVariantMatchesEkchConfig(t *testing.T) {
	t.Parallel()

	assertEkchGwOwner(t, []string{"22L", "22R"}, "GWA", "EKCH_A_TWR")
	assertEkchGwOwner(t, []string{"04L", "04R"}, "GWA", "EKCH_A_TWR")
	assertEkchGwOwner(t, []string{"12"}, "GWA", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"30"}, "GWA", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"12", "22R"}, "GWA", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"30", "22R"}, "GWA", "EKCH_D_TWR")
}

func TestEkchGwDepartureVariantAlwaysAssignsToDTower(t *testing.T) {
	t.Parallel()

	assertEkchGwOwner(t, []string{"22L", "22R"}, "GWD", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"04L", "04R"}, "GWD", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"12"}, "GWD", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"30"}, "GWD", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"12", "22R"}, "GWD", "EKCH_D_TWR")
	assertEkchGwOwner(t, []string{"30", "22R"}, "GWD", "EKCH_D_TWR")
}

func TestEkchGeCanCoverAllTerminalSectors(t *testing.T) {
	t.Parallel()

	geTower, err := config.GetPositionByName("EKCH_GE_TWR")
	require.NoError(t, err)

	controllerSectors := config.GetControllerSectors([]*config.Position{geTower}, []string{"22L", "22R"})

	assert.ElementsMatch(t,
		[]string{"DEL", "SQ", "AA", "AD", "GE", "TE", "TW", "GWA", "GWD"},
		sectorKeys(controllerSectors[geTower.Frequency]),
	)
}

func TestEkchGwRetainsFallbackPriorityOverGe(t *testing.T) {
	t.Parallel()

	gwTower, err := config.GetPositionByName("EKCH_GW_TWR")
	require.NoError(t, err)
	geTower, err := config.GetPositionByName("EKCH_GE_TWR")
	require.NoError(t, err)

	controllerSectors := config.GetControllerSectors(
		[]*config.Position{geTower, gwTower},
		[]string{"22L", "22R"},
	)

	assert.Contains(t, sectorKeys(controllerSectors[gwTower.Frequency]), "DEL")
	assert.NotContains(t, sectorKeys(controllerSectors[geTower.Frequency]), "DEL")
}

func sectorKeys(sectors []config.Sector) []string {
	keys := make([]string, 0, len(sectors))
	for _, sector := range sectors {
		keys = append(keys, sector.KeyOrName())
	}
	return keys
}

func assertEkchGwOwner(t *testing.T, active []string, sectorKey string, expectedPositionName string) {
	t.Helper()

	aTower, err := config.GetPositionByName("EKCH_A_TWR")
	require.NoError(t, err)
	dTower, err := config.GetPositionByName("EKCH_D_TWR")
	require.NoError(t, err)

	sectors := config.GetControllerSectors([]*config.Position{aTower, dTower}, active)

	expectedFrequency := frequencyForPosition(t, expectedPositionName)
	actualFrequency := ownerOfSectorKey(sectors, sectorKey)
	require.NotEmpty(t, actualFrequency, "expected %s to be assigned for active runways %v", sectorKey, active)
	assert.Equal(t, expectedFrequency, actualFrequency)
}

func ownerOfSectorKey(sectors map[string][]config.Sector, sectorKey string) string {
	for frequency, ownedSectors := range sectors {
		for _, sector := range ownedSectors {
			if sector.KeyOrName() == sectorKey {
				return frequency
			}
		}
	}

	return ""
}

func TestRefreshSessionSectors_UpdatesEverySession(t *testing.T) {
	t.Parallel()

	sessionRepo := &testutil.MockSessionRepository{
		ListFn: func(_ context.Context) ([]*models.Session, error) {
			return []*models.Session{
				{ID: 11},
				{ID: 42},
			}, nil
		},
	}

	var updated []int32
	err := refreshSessionSectors(context.Background(), sessionRepo, func(sessionID int32) error {
		updated = append(updated, sessionID)
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, []int32{11, 42}, updated)
}

func TestChangedSectorOwnerPositionsIgnoresOrdering(t *testing.T) {
	previous := []*models.SectorOwner{
		{Session: 1, Position: "118.100", Identifier: "TWR", Sector: []string{"TW", "GW"}},
		{Session: 1, Position: "119.805", Identifier: "APP", Sector: []string{"AE", "AW"}},
	}
	current := []*models.SectorOwner{
		{Session: 1, Position: "119.805", Identifier: "APP", Sector: []string{"AW", "AE"}},
		{Session: 1, Position: "118.100", Identifier: "TWR", Sector: []string{"GW", "TW"}},
	}

	assert.Empty(t, changedSectorOwnerPositions(previous, current))
}

func TestChangedSectorOwnerPositionsReturnsOnlyChangedFrequencies(t *testing.T) {
	previous := []*models.SectorOwner{
		{Session: 1, Position: "118.100", Identifier: "TWR", Sector: []string{"TW"}},
		{Session: 1, Position: "119.805", Identifier: "APP", Sector: []string{"AE"}},
	}
	current := []*models.SectorOwner{
		{Session: 1, Position: "118.100", Identifier: "TWR-2", Sector: []string{"TW"}},
		{Session: 1, Position: "119.805", Identifier: "APP", Sector: []string{"AE"}},
	}

	assert.Equal(t, map[string]struct{}{"118.100": {}}, changedSectorOwnerPositions(previous, current))
}

func TestTransceiverRefreshSkipsUnchangedEffectiveRouteInputs(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))
	t.Cleanup(config.SetSectorsForTest([]config.Sector{
		{Name: "Tower", Key: "TW", Active: []string{"22L"}, Owner: []string{"EKCH_A_TWR"}},
	}))

	session := &models.Session{
		ID:      42,
		Airport: "EKCH",
		ActiveRunways: pkgModels.ActiveRunways{
			DepartureRunways: []string{"22L"},
			ArrivalRunways:   []string{"22L"},
		},
	}
	owners := []*models.SectorOwner{
		{Session: session.ID, Position: "118.100", Sector: []string{"TW"}},
	}
	provider := routeTransceiverStub{
		"EKCH_A_TWR": {"118.100"},
	}
	reads := struct {
		session     int
		owners      int
		controllers int
		strips      int
	}{}

	srv := &Server{workflows: testWorkflows,
		frequencyProviders: []TransceiverLookup{provider},
		sessionRepo: &testutil.MockSessionRepository{
			GetByIDFn: func(_ context.Context, _ int32) (*models.Session, error) {
				reads.session++
				return session, nil
			},
		},
		controllerRepo: &testutil.MockControllerRepository{
			ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
				reads.controllers++
				return []*models.Controller{{Callsign: "EKCH_A_TWR", Position: "118.100"}}, nil
			},
		},
		sectorRepo: &testutil.MockSectorOwnerRepository{
			ListBySessionFn: func(_ context.Context, _ int32) ([]*models.SectorOwner, error) {
				reads.owners++
				return owners, nil
			},
		},
		stripRepo: &testutil.MockStripRepository{
			ListFn: func(_ context.Context, _ int32) ([]*models.Strip, error) {
				reads.strips++
				return nil, nil
			},
		},
	}

	require.NoError(t, srv.refreshRoutesForTransceiverUpdate(context.Background(), session.ID))
	reads.session = 0
	reads.owners = 0
	reads.controllers = 0
	reads.strips = 0

	require.NoError(t, srv.refreshRoutesForTransceiverUpdate(context.Background(), session.ID))
	assert.Equal(t, 2, reads.session, "sector update and fingerprint should each load the session once")
	assert.Equal(t, 2, reads.owners, "sector update and fingerprint should each load owners once")
	assert.Equal(t, 2, reads.controllers, "sector update and fingerprint should each load controllers once")
	assert.Zero(t, reads.strips, "unchanged effective inputs should not scan strips")

	reads.session = 0
	reads.owners = 0
	reads.controllers = 0
	reads.strips = 0

	provider["EKCH_A_TWR"] = []string{"118.100", "121.830"}
	require.NoError(t, srv.refreshRoutesForTransceiverUpdate(context.Background(), session.ID))
	assert.Equal(t, 2, reads.session, "route recalculation should reuse the session loaded for its fingerprint")
	assert.Equal(t, 2, reads.owners, "route recalculation should reuse the owners loaded for its fingerprint")
	assert.Equal(t, 2, reads.controllers, "route recalculation should reuse the radio state loaded for its fingerprint")
	assert.Equal(t, 1, reads.strips, "changed effective coverage should scan strips once")
}

func TestGetCurrentControllerCoverage_IgnoresControllersWithoutMatchingPrefix(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
		{Name: "EKDK_I_CTR", Frequency: "119.805"},
	}))

	controllerRepo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "ESMS_TWR", Position: "118.100"},
				{Callsign: "EKCH_S_TWR", Position: "118.100"},
				{Callsign: "EKDK_OBS", Position: "119.805", Observer: true},
				{Callsign: "EKDK_W_CTR", Position: "119.805"},
			}, nil
		},
	}

	coverage, err := getCurrentControllerCoverage(context.Background(), controllerRepo, 1, nil)
	require.NoError(t, err)
	require.Len(t, coverage, 2)
	assert.ElementsMatch(t, []config.ControllerCoverage{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
		{Name: "EKDK_I_CTR", Frequency: "119.805"},
	}, coverage)
}

func TestSendControllerUpdates_DoesNotAssignSectorsToWrongPrefix(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
	}))

	frontendHub := &testutil.MockFrontendHub{}
	controllerRepo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "ESMS_TWR", Position: "118.100"},
				{Callsign: "EKCH_S_TWR", Position: "118.100"},
			}, nil
		},
	}

	server := &Server{workflows: testWorkflows,frontendHub: frontendHub}
	err := server.sendControllerUpdates(1, []*models.SectorOwner{{
		Session:    1,
		Position:   "118.100",
		Sector:     []string{"TW"},
		Identifier: "EKCH_S_TWR",
	}}, controllerRepo)
	require.NoError(t, err)
	require.Len(t, frontendHub.ControllerUpdates, 2)
	assert.Empty(t, frontendHub.ControllerOnlines)

	assert.Equal(t, "ESMS_TWR", frontendHub.ControllerUpdates[0].Callsign)
	assert.Empty(t, frontendHub.ControllerUpdates[0].Identifier)
	assert.Empty(t, frontendHub.ControllerUpdates[0].OwnedSectors)

	assert.Equal(t, "EKCH_S_TWR", frontendHub.ControllerUpdates[1].Callsign)
	assert.Equal(t, "EKCH_S_TWR", frontendHub.ControllerUpdates[1].Identifier)
	assert.Equal(t, []string{"TW"}, frontendHub.ControllerUpdates[1].OwnedSectors)
}

func TestSendControllerUpdatesForPositionsSkipsUnaffectedControllers(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
		{Name: "EKCH_W_APP", Frequency: "119.805"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))

	frontendHub := &testutil.MockFrontendHub{}
	controllerRepo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "EKCH_A_TWR", Position: "118.100"},
				{Callsign: "EKCH_W_APP", Position: "119.805"},
			}, nil
		},
	}

	server := &Server{workflows: testWorkflows,frontendHub: frontendHub}
	err := server.sendControllerUpdatesForPositions(1, []*models.SectorOwner{
		{Session: 1, Position: "118.100", Sector: []string{"TW"}, Identifier: "EKCH_A_TWR"},
		{Session: 1, Position: "119.805", Sector: []string{"AW"}, Identifier: "EKCH_W_APP"},
	}, controllerRepo, map[string]struct{}{"118.100": {}})

	require.NoError(t, err)
	require.Len(t, frontendHub.ControllerUpdates, 1)
	assert.Equal(t, "EKCH_A_TWR", frontendHub.ControllerUpdates[0].Callsign)
}

func TestGetCurrentControllerCoverage_UsesSyncStateControllers(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))

	ctx := shared.WithSyncState(context.Background(), &shared.SyncState{
		ExistingControllers: map[string]*models.Controller{
			"EKCH_A_TWR": {Callsign: "EKCH_A_TWR", Position: "118.100"},
		},
	})

	controllerRepo := &testutil.MockControllerRepository{}

	coverage, err := getCurrentControllerCoverage(ctx, controllerRepo, 1, nil)
	require.NoError(t, err)
	assert.Equal(t, []config.ControllerCoverage{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
	}, coverage)
}

func TestGetCurrentControllerCoverage_UsesCallsignRoleAtActualPrimedFrequency(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
		{Name: "EKCH_W_APP", Frequency: "119.805"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))

	controllerRepo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "EKCH_A_TWR", Position: "119.805"},
			}, nil
		},
	}

	coverage, err := getCurrentControllerCoverage(context.Background(), controllerRepo, 1, nil)
	require.NoError(t, err)
	assert.Equal(t, []config.ControllerCoverage{
		{Name: "EKCH_A_TWR", Frequency: "119.805"},
	}, coverage)
}

func TestGetCurrentControllerCoverage_UsesNormalizedFrequencyForGenericControllers(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_AA_GND", Frequency: "121.600"},
		{Name: "EKCH_GW_TWR", Frequency: "118.580"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))

	controllerRepo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "EKCH_APN", Position: "121.6"},
				{Callsign: "EKCH_M_TWR", Position: "118.58"},
			}, nil
		},
	}

	coverage, err := getCurrentControllerCoverage(context.Background(), controllerRepo, 1, nil)
	require.NoError(t, err)
	assert.ElementsMatch(t, []config.ControllerCoverage{
		{Name: "EKCH_AA_GND", Frequency: "121.600"},
		{Name: "EKCH_GW_TWR", Frequency: "118.580"},
	}, coverage)
}

func TestUpdateSectorsContext_UsesSyncStateWithoutReloadingSessionOrControllers(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))
	t.Cleanup(config.SetSectorsForTest([]config.Sector{
		{Name: "Tower", Key: "TW", Owner: []string{"EKCH_A_TWR"}, Active: []string{"22L"}},
	}))

	ctx := shared.WithSyncState(context.Background(), &shared.SyncState{
		Session: &models.Session{
			ID: 1,
			ActiveRunways: pkgModels.ActiveRunways{
				DepartureRunways: []string{"22L"},
				ArrivalRunways:   []string{"22L"},
			},
		},
		ExistingControllers: map[string]*models.Controller{
			"EKCH_A_TWR": {Callsign: "EKCH_A_TWR", Position: "118.100"},
		},
	})

	server := &Server{workflows: testWorkflows,
		sessionRepo:    &testutil.MockSessionRepository{},
		controllerRepo: &testutil.MockControllerRepository{},
		sectorRepo: &testutil.MockSectorOwnerRepository{
			ListBySessionFn: func(_ context.Context, session int32) ([]*models.SectorOwner, error) {
				assert.Equal(t, int32(1), session)
				return []*models.SectorOwner{
					{Session: 1, Position: "118.100", Sector: []string{"TW"}},
				}, nil
			},
		},
	}

	changes, err := server.UpdateSectorsContext(ctx, 1)
	require.NoError(t, err)
	assert.Empty(t, changes)
}

func TestSendControllerUpdates_UsesCallsignResolvedPositionForOwnedSectors(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.100"},
		{Name: "EKCH_W_APP", Frequency: "119.805"},
	}))
	t.Cleanup(config.SetOwnerCallsignPrefixesForTest([]string{"EKCH"}))

	frontendHub := &testutil.MockFrontendHub{}
	controllerRepo := &testutil.MockControllerRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Callsign: "EKCH_A_TWR", Position: "119.805"},
			}, nil
		},
	}

	server := &Server{workflows: testWorkflows,frontendHub: frontendHub}
	err := server.sendControllerUpdates(1, []*models.SectorOwner{{
		Session:    1,
		Position:   "119.805",
		Sector:     []string{"TW"},
		Identifier: "EKCH_A_TWR",
	}}, controllerRepo)
	require.NoError(t, err)
	require.Len(t, frontendHub.ControllerUpdates, 1)
	assert.Equal(t, "EKCH_A_TWR", frontendHub.ControllerUpdates[0].Callsign)
	assert.Equal(t, "119.805", frontendHub.ControllerUpdates[0].Position)
	assert.Equal(t, "EKCH_A_TWR", frontendHub.ControllerUpdates[0].Identifier)
	assert.Equal(t, []string{"TW"}, frontendHub.ControllerUpdates[0].OwnedSectors)
}
