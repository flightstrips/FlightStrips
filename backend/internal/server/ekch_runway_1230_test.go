package server

import (
	"context"
	"strings"
	"testing"

	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ekchPositions(t *testing.T, names ...string) []*config.Position {
	t.Helper()
	positions := make([]*config.Position, 0, len(names))
	for _, name := range names {
		position, err := config.GetPositionByName(name)
		require.NoError(t, err)
		positions = append(positions, position)
	}
	return positions
}

func ekchSectorOwners(positions []*config.Position, active []string) []*models.SectorOwner {
	owners := make([]*models.SectorOwner, 0)
	for frequency, sectors := range config.GetControllerSectors(positions, active) {
		owner := &models.SectorOwner{Position: frequency}
		for _, sector := range sectors {
			owner.Sector = append(owner.Sector, sector.KeyOrName())
		}
		owners = append(owners, owner)
	}
	return owners
}

// Runway 12/30 belongs to TE. TW is only in use when 22R is also active.
func TestEKCHRunway1230TowerStaffing(t *testing.T) {
	const aTower, dTower = "EKCH_A_TWR", "EKCH_D_TWR"
	tests := []struct {
		name               string
		arrival, departure string
		online             []string
		wantTE, wantTW     string
	}{
		{"12/12", "12", "12", []string{aTower, dTower}, aTower, ""},
		{"30/30", "30", "30", []string{aTower, dTower}, aTower, ""},
		{"12/12 without A tower", "12", "12", []string{dTower}, dTower, ""},
		{"30/30 without A tower", "30", "30", []string{dTower}, dTower, ""},
		{"12/22R", "12", "22R", []string{aTower, dTower}, aTower, dTower},
		{"30/22R", "30", "22R", []string{aTower, dTower}, aTower, dTower},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			active := pkgModels.ActiveRunways{ArrivalRunways: []string{test.arrival}, DepartureRunways: []string{test.departure}}
			sectors := config.GetControllerSectors(ekchPositions(t, test.online...), active.GetAllActiveRunways())

			assert.Equal(t, frequencyForPosition(t, test.wantTE), ownerOfSectorKey(sectors, "TE"))
			if test.wantTW == "" {
				assert.Empty(t, ownerOfSectorKey(sectors, "TW"))
			} else {
				assert.Equal(t, frequencyForPosition(t, test.wantTW), ownerOfSectorKey(sectors, "TW"))
			}
		})
	}
}

func TestEKCHRunway1230BothTowersGetTowerLayout(t *testing.T) {
	positions := ekchPositions(t, "EKCH_A_TWR", "EKCH_D_TWR")
	for _, active := range [][]string{{"12", "12"}, {"30", "30"}, {"22R", "12"}, {"22R", "30"}} {
		t.Run(strings.Join(active, "/"), func(t *testing.T) {
			for frequency, layout := range config.GetLayouts(positions, active) {
				require.NotNil(t, layout, "no layout for %s", frequency)
				assert.Equal(t, "TWTE", *layout)
			}
		})
	}
}

func TestEKCHRunway1230SingleTowerLayouts(t *testing.T) {
	for _, tower := range []string{"EKCH_A_TWR", "EKCH_D_TWR"} {
		for _, runway := range []string{"12", "30"} {
			t.Run(tower+" "+runway, func(t *testing.T) {
				active := []string{runway, runway}
				frequency := frequencyForPosition(t, tower)

				withGround := config.GetLayouts(ekchPositions(t, tower, "EKCH_AA_GND"), active)[frequency]
				require.NotNil(t, withGround)
				assert.Equal(t, "TWTE", *withGround)

				alone := config.GetLayouts(ekchPositions(t, tower), active)[frequency]
				require.NotNil(t, alone)
				assert.Equal(t, "TWRGND", *alone)
			})
		}
	}
}

func TestEKCHRunway1230StripsReachTE(t *testing.T) {
	staffing := []struct {
		name   string
		towers []string
		wantTE string
	}{
		{"both towers", []string{"EKCH_D_TWR", "EKCH_A_TWR"}, "EKCH_A_TWR"},
		{"D tower only", []string{"EKCH_D_TWR"}, "EKCH_D_TWR"},
	}
	for _, runway := range []string{"12", "30"} {
		for _, staff := range staffing {
			session := &models.Session{
				Airport:       "EKCH",
				ActiveRunways: pkgModels.ActiveRunways{ArrivalRunways: []string{runway}, DepartureRunways: []string{runway}},
			}
			online := append([]string{"EKCH_AA_GND", "EKCH_SP_GND", "EKCH_AD_GND", "EKCH_GW_TWR", "EKCH_GE_TWR"}, staff.towers...)
			owners := ekchSectorOwners(ekchPositions(t, online...), session.ActiveRunways.GetAllActiveRunways())
			tower := frequencyForPosition(t, staff.wantTE)

			for _, stand := range []string{"A12", "G120", "262", "W1"} {
				t.Run(staff.name+" departure "+runway+" from "+stand, func(t *testing.T) {
					strip := &models.Strip{Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr(runway), Stand: handoverStringPtr(stand)}
					state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
					require.NoError(t, err)
					require.True(t, updated)
					require.NotEmpty(t, state.NextOwners)
					assert.Equal(t, tower, state.NextOwners[len(state.NextOwners)-1])
					assert.NotContains(t, state.RouteSectors, "TW")
				})
			}
			t.Run(staff.name+" arrival "+runway+" without stand", func(t *testing.T) {
				strip := &models.Strip{Origin: "ESSA", Destination: "EKCH", Runway: handoverStringPtr(runway)}
				state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
				require.NoError(t, err)
				require.True(t, updated)
				assert.Equal(t, []string{"TE"}, state.RouteSectors)
				assert.Equal(t, []string{tower}, state.NextOwners)
			})
		}
	}
}

// Runway 12/30 is a taxiway unless it is used for landing. East stands then
// reach 22R via the apron, which only adds APRON DEP to their route.
func TestEKCHEastDeparturesTo22RAvoidLandingRunway1230(t *testing.T) {
	north := []string{"SQ", "AD", "GW", "TW"}
	ground := []string{"SQ", "GE", "GW", "TW"}
	apron := []string{"SQ", "GE", "AD", "GW", "TW"}
	west := []string{"SQ", "GW", "TW"}
	tests := []struct {
		landing []string
		want    map[string][]string
	}{
		{[]string{"22L"}, map[string][]string{"A12": north, "G120": ground, "G15": ground, "262": ground, "W1": west}},
		{[]string{"22R"}, map[string][]string{"A12": north, "G120": ground, "G15": ground, "262": ground, "W1": west}},
		{[]string{"12"}, map[string][]string{"A12": north, "G120": apron, "G15": apron, "262": ground, "W1": west}},
		{[]string{"30"}, map[string][]string{"A12": north, "G120": apron, "G15": apron, "262": ground, "W1": west}},
	}
	for _, test := range tests {
		for stand, want := range test.want {
			t.Run("landing "+test.landing[0]+" from "+stand, func(t *testing.T) {
				session := &models.Session{Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
					ArrivalRunways: test.landing, DepartureRunways: []string{"22R"},
				}}
				owners := ekchSectorOwners(ekchPositions(t, "EKCH_SP_GND", "EKCH_AD_GND", "EKCH_GE_TWR", "EKCH_GW_TWR", "EKCH_D_TWR", "EKCH_A_TWR"), session.ActiveRunways.GetAllActiveRunways())
				strip := &models.Strip{Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr("22R"), Stand: handoverStringPtr(stand)}

				state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})

				require.NoError(t, err)
				require.True(t, updated)
				assert.Equal(t, want, state.RouteSectors)
				positions := map[string]string{"SQ": "EKCH_SP_GND", "AD": "EKCH_AD_GND", "GE": "EKCH_GE_TWR", "GW": "EKCH_GW_TWR", "TW": "EKCH_D_TWR"}
				wantOwners := make([]string, 0, len(want))
				for _, sector := range want {
					wantOwners = append(wantOwners, frequencyForPosition(t, positions[sector]))
				}
				assert.Equal(t, wantOwners, state.NextOwners)
			})
		}
	}
}

func TestEKCHDeparturesToOtherRunwaysIgnoreTheLandingRunway(t *testing.T) {
	for _, stand := range []string{"A12", "G120", "262", "W1"} {
		for _, runway := range []string{"04L", "04R", "12", "22L", "30"} {
			want, ok := config.ComputeDepartureRoute([]string{runway}, stand, runway)
			require.True(t, ok)
			for _, landing := range []string{"04L", "04R", "12", "22L", "22R", "30"} {
				session := &models.Session{Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
					ArrivalRunways: []string{landing}, DepartureRunways: []string{runway},
				}}
				strip := &models.Strip{Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr(runway), Stand: handoverStringPtr(stand)}
				state, _, err := computeRouteStateForStrip(strip, session, nil, routeRadioState{})
				require.NoError(t, err)
				assert.Equal(t, want.Path, state.RouteSectors, "%s to %s while landing %s", stand, runway, landing)
			}
		}
	}
}

// Without a separate ground west, ground east works the strip both before and
// after APRON DEP. Each owner must see the remaining steps, not a repeated one.
func TestEKCHEastDepartureViaApronWithCombinedGround(t *testing.T) {
	session := &models.Session{Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
		ArrivalRunways: []string{"30"}, DepartureRunways: []string{"22R"},
	}}
	owners := ekchSectorOwners(ekchPositions(t, "EKCH_SP_GND", "EKCH_AD_GND", "EKCH_GE_TWR", "EKCH_D_TWR", "EKCH_A_TWR"), session.ActiveRunways.GetAllActiveRunways())
	planner := frequencyForPosition(t, "EKCH_SP_GND")
	apron := frequencyForPosition(t, "EKCH_AD_GND")
	ground := frequencyForPosition(t, "EKCH_GE_TWR")
	tower := frequencyForPosition(t, "EKCH_D_TWR")
	tests := []struct {
		name     string
		owner    string
		previous []string
		want     []string
	}{
		{"before the first handover", planner, nil, []string{ground, apron, ground, tower}},
		{"ground east", ground, []string{planner}, []string{apron, ground, tower}},
		{"apron", apron, []string{planner, ground}, []string{ground, tower}},
		{"ground again", ground, []string{planner, ground, apron}, []string{tower}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			strip := &models.Strip{Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr("22R"), Stand: handoverStringPtr("G120"), Owner: &test.owner, PreviousOwners: test.previous}
			state, updated, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
			require.NoError(t, err)
			require.True(t, updated)
			assert.Equal(t, test.want, state.NextOwners)
		})
	}
}

// Another active departure runway must not put a strip on the apron route.
func TestDepartureRouteRunwaysUseTheStripAndLandingRunways(t *testing.T) {
	session := &models.Session{Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
		ArrivalRunways: []string{"22L"}, DepartureRunways: []string{"22R", "30"},
	}}
	strip := &models.Strip{Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr("22R"), Stand: handoverStringPtr("G120")}

	runways := departureRouteRunways(strip, session)

	assert.Equal(t, []string{"22R", "22L"}, runways)
	route, ok := config.ComputeDepartureRoute(runways, "G120", "22R")
	require.True(t, ok)
	assert.Equal(t, []string{"SQ", "GE", "GW", "TW"}, route.Path)
	assert.Equal(t, []string{"22R", "30"}, session.ActiveRunways.DepartureRunways)
}

func TestLandingRunwayChangePublishesEastDepartureRoute(t *testing.T) {
	session := &models.Session{ID: 42, Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
		ArrivalRunways: []string{"22L"}, DepartureRunways: []string{"22R"},
	}}
	strip := &models.Strip{Callsign: "SAS123", Session: 42, Origin: "EKCH", Destination: "ESSA", Runway: handoverStringPtr("22R"), Stand: handoverStringPtr("G120")}
	positions := ekchPositions(t, "EKCH_SP_GND", "EKCH_AD_GND", "EKCH_GE_TWR", "EKCH_GW_TWR", "EKCH_D_TWR", "EKCH_A_TWR")
	frontendHub := &testutil.MockFrontendHub{}
	srv := &Server{
		workflows:   testWorkflows,
		frontendHub: frontendHub,
		stripRepo: &testutil.MockStripRepository{
			ListFn:          func(context.Context, int32) ([]*models.Strip, error) { return []*models.Strip{strip}, nil },
			SetRouteStateFn: func(context.Context, int32, string, []string, *models.NextDisplay, []string) error { return nil },
		},
		sessionRepo: &testutil.MockSessionRepository{
			GetByIDFn: func(context.Context, int32) (*models.Session, error) { return session, nil },
		},
		sectorRepo: &testutil.MockSectorOwnerRepository{
			ListBySessionFn: func(context.Context, int32) ([]*models.SectorOwner, error) {
				return ekchSectorOwners(positions, session.ActiveRunways.GetAllActiveRunways()), nil
			},
		},
	}

	require.NoError(t, srv.UpdateRoutesForSession(42, true))
	session.ActiveRunways.ArrivalRunways = []string{"30"}
	require.NoError(t, srv.UpdateRoutesForSession(42, true))

	require.Len(t, frontendHub.OwnersUpdates, 2)
	assert.Equal(t, []string{"SQ", "GE", "GW", "TW"}, frontendHub.OwnersUpdates[0].RouteSectors)
	assert.Equal(t, []string{"SQ", "GE", "AD", "GW", "TW"}, frontendHub.OwnersUpdates[1].RouteSectors)
}
