package server

import (
	"context"
	"errors"
	"testing"

	"FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Route sectors describe the ground route itself, so they do not depend on
// which positions staff those sectors. A west-stand departure to runway 12
// never passes the apron, even when its sequencer also owns APRON ARR.
func TestComputeRouteStateRecordsRouteSectors(t *testing.T) {
	session := &models.Session{
		Airport: "EKCH",
		ActiveRunways: pkgModels.ActiveRunways{
			ArrivalRunways:   []string{"12"},
			DepartureRunways: []string{"12"},
		},
	}
	owners := []*models.SectorOwner{
		{Position: "121.730", Sector: []string{"SQ", "AA"}, Identifier: "B"},
		{Position: "121.905", Sector: []string{"AD", "GWD"}, Identifier: "C"},
		{Position: "118.105", Sector: []string{"TW", "TE"}, Identifier: "TW"},
	}

	tests := []struct {
		name  string
		stand string
		want  []string
	}{
		{name: "west stand bypasses the apron", stand: "W1", want: []string{"SQ", "GW", "TW"}},
		{name: "terminal stand passes APRON DEP", stand: "A12"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			strip := &models.Strip{
				Stand:  handoverStringPtr(test.stand),
				Runway: handoverStringPtr("12"),
				Origin: "EKCH",
			}

			state, shouldUpdate, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})

			require.NoError(t, err)
			require.True(t, shouldUpdate)
			if test.want != nil {
				assert.Equal(t, test.want, state.RouteSectors)
			} else {
				assert.Contains(t, state.RouteSectors, "AD")
			}
		})
	}
}

func TestComputeRouteStateKeepsRouteSectorsForManualNextController(t *testing.T) {
	sector := "TW"
	strip := &models.Strip{
		Stand:                handoverStringPtr("A12"),
		Runway:               handoverStringPtr("22R"),
		Origin:               "EKCH",
		NextControllerSector: &sector,
		RouteSectors:         []string{"SQ", "AD", "GW", "TW"},
	}
	owners := []*models.SectorOwner{{Position: "118.105", Sector: []string{"TW"}, Identifier: "TW"}}

	state, shouldUpdate, err := computeRouteStateForStrip(strip, handoverSession(), owners, routeRadioState{})

	require.NoError(t, err)
	require.True(t, shouldUpdate)
	assert.Equal(t, []string{"SQ", "AD", "GW", "TW"}, state.RouteSectors)
}

func TestComputeRouteStateKeepsFullCargoArrivalRoute(t *testing.T) {
	session := &models.Session{
		Airport:       "EKCH",
		ActiveRunways: pkgModels.ActiveRunways{ArrivalRunways: []string{"30"}},
	}
	owners := []*models.SectorOwner{
		{Position: "118.105", Sector: []string{"TE"}},
		{Position: "121.730", Sector: []string{"AA"}},
		{Position: "118.580", Sector: []string{"GWA"}},
		{Position: "121.830", Sector: []string{"GE"}},
	}
	strip := &models.Strip{
		Destination: "EKCH",
		Stand:       stringPtr("G120"),
	}
	wantRoute := []string{"TE", "AA", "GWA", "GE"}

	t.Run("airborne", func(t *testing.T) {
		state, shouldUpdate, err := computeRouteStateForStrip(strip, session, owners, routeRadioState{})
		require.NoError(t, err)
		require.True(t, shouldUpdate)
		assert.Equal(t, wantRoute, state.RouteSectors)
		assert.Equal(t, []string{"118.105", "121.730", "118.580", "121.830"}, state.NextOwners)
	})

	t.Run("in ground west", func(t *testing.T) {
		groundStrip := *strip
		groundStrip.PositionLatitude = float64Ptr(55.6235)
		groundStrip.PositionLongitude = float64Ptr(12.6380)
		groundStrip.Owner = stringPtr("118.580")

		state, shouldUpdate, err := computeRouteStateForStrip(&groundStrip, session, owners, routeRadioState{})
		require.NoError(t, err)
		require.True(t, shouldUpdate)
		assert.Equal(t, wantRoute, state.RouteSectors)
		assert.Equal(t, []string{"121.830"}, state.NextOwners)
	})
}

func TestUpdateRouteForStripPublishesSectorChangeAfterPersistence(t *testing.T) {
	session := &models.Session{
		Airport:       "EKCH",
		ActiveRunways: pkgModels.ActiveRunways{DepartureRunways: []string{"12"}},
	}
	strip := &models.Strip{
		Callsign:     "SAS123",
		Origin:       "EKCH",
		Stand:        stringPtr("W1"),
		Runway:       stringPtr("12"),
		RouteSectors: []string{"SQ", "AD", "TW"},
	}
	wantRoute := []string{"SQ", "GW", "TW"}
	writeErr := errors.New("route state write failed")
	frontendHub := &testutil.MockFrontendHub{}
	repo := &testutil.MockStripRepository{
		SetRouteStateFn: func(_ context.Context, _ int32, _ string, nextOwners []string, nextDisplay *models.NextDisplay, sectors []string) error {
			assert.Empty(t, frontendHub.OwnersUpdates)
			assert.Empty(t, nextOwners)
			assert.Nil(t, nextDisplay)
			assert.Equal(t, wantRoute, sectors)
			return writeErr
		},
	}
	srv := &Server{stripRepo: repo, frontendHub: frontendHub}

	err := srv.updateRouteForStripHelper(t.Context(), strip, session, nil, routeRadioState{}, true)
	require.ErrorIs(t, err, writeErr)
	assert.Equal(t, []string{"SQ", "AD", "TW"}, strip.RouteSectors)
	require.Empty(t, frontendHub.OwnersUpdates)

	writeErr = nil
	require.NoError(t, srv.updateRouteForStripHelper(t.Context(), strip, session, nil, routeRadioState{}, true))
	assert.Equal(t, wantRoute, strip.RouteSectors)
	require.Len(t, frontendHub.OwnersUpdates, 1)
	assert.Equal(t, wantRoute, frontendHub.OwnersUpdates[0].RouteSectors)
}
