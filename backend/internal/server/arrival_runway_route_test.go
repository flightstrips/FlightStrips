package server

import (
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testTowerWest  = "119.355"
	testTowerEast  = "118.105"
	testGroundWest = "118.580"
	testApron      = "121.630"
)

func arrivalRunwaySession(arrival ...string) *models.Session {
	return &models.Session{ID: 42, Airport: "EKCH", ActiveRunways: pkgModels.ActiveRunways{
		ArrivalRunways: arrival, DepartureRunways: []string{"22R"},
	}}
}

func arrivalRunwayOwners() []*models.SectorOwner {
	return []*models.SectorOwner{
		{Position: testTowerWest, Sector: []string{"TW"}, Identifier: "TW"},
		{Position: testTowerEast, Sector: []string{"TE"}, Identifier: "TE"},
		{Position: testGroundWest, Sector: []string{"GWA", "GWD"}, Identifier: "GW"},
		{Position: testApron, Sector: []string{"AA"}, Identifier: "AA"},
	}
}

// airborneArrival is outside every ground region.
func airborneArrival(runway, stand string) *models.Strip {
	return &models.Strip{
		Callsign: "SAS123", Session: 42, Origin: "ENGM", Destination: "EKCH",
		Runway: stringPtr(runway), Stand: stringPtr(stand),
		PositionLatitude: float64Ptr(55.9), PositionLongitude: float64Ptr(12.9),
	}
}

func TestArrivalNextOwnerFollowsAssignedRunway(t *testing.T) {
	towers := map[string]struct{ label, frequency string }{
		"22L": {"TE", testTowerEast},
		"22R": {"TW", testTowerWest},
	}
	for _, active := range [][]string{{"22L"}, {"22R"}, {"22L", "22R"}, {"22R", "22L"}} {
		for runway, tower := range towers {
			for _, stand := range []string{"", "A12", "A18", "W1", "G120"} {
				t.Run(runway+"_"+stand, func(t *testing.T) {
					route, updated, err := computeRouteStateForStrip(airborneArrival(runway, stand), arrivalRunwaySession(active...), arrivalRunwayOwners(), routeRadioState{})
					require.NoError(t, err)
					require.True(t, updated)
					require.NotEmpty(t, route.NextOwners)
					assert.Equal(t, tower.frequency, route.NextOwners[0], "active %v", active)
					assert.Equal(t, &models.NextDisplay{Label: tower.label, Frequency: tower.frequency}, route.NextDisplay, "active %v", active)
				})
			}
		}
	}
}

func TestArrivalNextOwnerFallsBackToActiveRunways(t *testing.T) {
	for name, test := range map[string]struct {
		runway string
		owners []*models.SectorOwner
	}{
		"no assigned runway":            {"", arrivalRunwayOwners()},
		"unknown runway":                {"09", arrivalRunwayOwners()},
		"assigned runway tower unowned": {"22R", arrivalRunwayOwners()[1:]},
	} {
		t.Run(name, func(t *testing.T) {
			for _, stand := range []string{"", "A18"} {
				route, updated, err := computeRouteStateForStrip(airborneArrival(test.runway, stand), arrivalRunwaySession("22L"), test.owners, routeRadioState{})
				require.NoError(t, err)
				require.True(t, updated)
				require.NotEmpty(t, route.NextOwners)
				assert.Equal(t, testTowerEast, route.NextOwners[0])

				route, _, err = computeRouteStateForStrip(airborneArrival(test.runway, stand), arrivalRunwaySession("22L", "22R"), test.owners, routeRadioState{})
				require.NoError(t, err)
				require.NotEmpty(t, route.NextOwners)
				assert.Equal(t, testTowerEast, route.NextOwners[0], "both runways active")
			}
		})
	}
}

func TestArrivalToW1GoesFromLandingTowerToGroundWest(t *testing.T) {
	for runway, tower := range map[string]string{"22L": "TE", "04R": "TE", "22R": "TW", "04L": "TW"} {
		t.Run(runway, func(t *testing.T) {
			session := arrivalRunwaySession(runway)
			owners := arrivalRunwayOwners()
			frequency, ok := config.GetSectorDisplayFrequency([]string{runway}, tower, true)
			require.True(t, ok)
			if runway[0] == '0' {
				// A_TWR and D_TWR swap sides in the 04 configuration.
				owners[0].Position, owners[1].Position = testTowerEast, testTowerWest
			}
			route, _, err := computeRouteStateForStrip(airborneArrival(runway, "W1"), session, owners, routeRadioState{})
			require.NoError(t, err)
			assert.Equal(t, []string{frequency, testGroundWest}, route.NextOwners)
			require.NotNil(t, route.NextDisplay)
			assert.Equal(t, tower, route.NextDisplay.Label)

			landed := airborneArrival(runway, "W1")
			landed.Owner = &frequency
			route, _, err = computeRouteStateForStrip(landed, session, owners, routeRadioState{})
			require.NoError(t, err)
			assert.Equal(t, []string{testGroundWest}, route.NextOwners)
			require.NotNil(t, route.NextDisplay)
			assert.Equal(t, "GW", route.NextDisplay.Label)

			// GW stays next when the aircraft vacates into ground east.
			position := regionInteriorPoint(t, "GROUND_EAST")
			landed.PositionLatitude, landed.PositionLongitude = &position[0], &position[1]
			withGroundEast := append(slices.Clone(owners), &models.SectorOwner{Position: "121.830", Sector: []string{"GE"}, Identifier: "GE"})
			route, _, err = computeRouteStateForStrip(landed, session, withGroundEast, routeRadioState{})
			require.NoError(t, err)
			assert.Equal(t, []string{testGroundWest}, route.NextOwners)
			assert.Equal(t, &models.NextDisplay{Label: "GW", Frequency: testGroundWest}, route.NextDisplay)

			// GW covering GE's frequency must not make GE the displayed controller.
			covered := routeRadioState{coverage: map[string]map[string]struct{}{testGroundWest: {testGroundWest: {}, "121.830": {}}}}
			route, _, err = computeRouteStateForStrip(landed, session, owners, covered)
			require.NoError(t, err)
			assert.Equal(t, &models.NextDisplay{Label: "GW", Frequency: testGroundWest}, route.NextDisplay)
		})
	}
}

func TestArrivalRunwayChangePublishesNewTower(t *testing.T) {
	strip := airborneArrival("22L", "A18")
	hub := &testutil.MockFrontendHub{}
	s := &Server{workflows: testWorkflows, frontendHub: hub,
		stripRepo: &testutil.MockStripRepository{
			GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
			SetRouteStateFn: func(context.Context, int32, string, []string, *models.NextDisplay, []string) error { return nil },
		},
		sessionRepo: &testutil.MockSessionRepository{GetByIDFn: func(context.Context, int32) (*models.Session, error) {
			return arrivalRunwaySession("22L"), nil
		}},
		sectorRepo: &testutil.MockSectorOwnerRepository{ListBySessionFn: func(context.Context, int32) ([]*models.SectorOwner, error) {
			return arrivalRunwayOwners(), nil
		}},
	}
	require.NoError(t, s.UpdateRouteForStrip("SAS123", 42, true))
	strip.Runway = stringPtr("22R")
	require.NoError(t, s.UpdateRouteForStrip("SAS123", 42, true))

	require.Len(t, hub.OwnersUpdates, 2)
	assert.Equal(t, testTowerEast, hub.OwnersUpdates[0].NextOwners[0])
	assert.Equal(t, testTowerWest, hub.OwnersUpdates[1].NextOwners[0])
	assert.Equal(t, &models.NextDisplay{Label: "TW", Frequency: testTowerWest}, hub.OwnersUpdates[1].NextDisplay)
}

// Landing aircraft stay on their own runway's route while inside a tower region.
func TestArrivalInTowerRegionFollowsAssignedRunway(t *testing.T) {
	positions := map[string][2]float64{
		"TOWER_EAST": regionInteriorPoint(t, "TOWER_EAST"),
		"TOWER_WEST": regionInteriorPoint(t, "TOWER_WEST"),
	}
	for region, position := range positions {
		for runway, tower := range map[string]string{"22L": testTowerEast, "22R": testTowerWest} {
			for _, active := range []string{"22L", "22R"} {
				for _, stand := range []string{"A12", "A18", "W1"} {
					t.Run(region+"_"+runway+"_active_"+active+"_"+stand, func(t *testing.T) {
						strip := airborneArrival(runway, stand)
						strip.PositionLatitude, strip.PositionLongitude = &position[0], &position[1]
						route, updated, err := computeRouteStateForStrip(strip, arrivalRunwaySession(active), arrivalRunwayOwners(), routeRadioState{})
						require.NoError(t, err)
						require.True(t, updated)
						require.NotEmpty(t, route.NextOwners)
						assert.Equal(t, tower, route.NextOwners[0])
						require.NotNil(t, route.NextDisplay)
						assert.Equal(t, tower, route.NextDisplay.Frequency)

						// One controller covering both towers still shows the landing tower.
						owners := arrivalRunwayOwners()
						owners[0].Position, owners[1].Position = tower, tower
						covered := routeRadioState{coverage: map[string]map[string]struct{}{tower: {testTowerWest: {}, testTowerEast: {}}}}
						route, _, err = computeRouteStateForStrip(strip, arrivalRunwaySession(active), owners, covered)
						require.NoError(t, err)
						require.NotNil(t, route.NextDisplay)
						assert.Equal(t, tower, route.NextDisplay.Frequency)
					})
				}
			}
		}
	}

	// The 22R cargo route skips TE, so the active 22L route covers the aircraft.
	strip := airborneArrival("22R", "G120")
	position := positions["TOWER_EAST"]
	strip.PositionLatitude, strip.PositionLongitude = &position[0], &position[1]
	route, _, err := computeRouteStateForStrip(strip, arrivalRunwaySession("22L"), arrivalRunwayOwners(), routeRadioState{})
	require.NoError(t, err)
	require.NotEmpty(t, route.NextOwners)
	assert.Equal(t, testTowerEast, route.NextOwners[0])
}

func regionInteriorPoint(t *testing.T, name string) [2]float64 {
	t.Helper()
	for lat := 55.58; lat < 55.66; lat += 0.0005 {
		for lon := 12.60; lon < 12.70; lon += 0.0005 {
			if region, err := config.GetRegionForPosition(lat, lon); err == nil && region.Name == name {
				return [2]float64{lat, lon}
			}
		}
	}
	t.Fatalf("no position found in region %s", name)
	return [2]float64{}
}
