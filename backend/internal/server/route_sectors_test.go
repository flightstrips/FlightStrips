package server

import (
	"testing"

	"FlightStrips/internal/models"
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
