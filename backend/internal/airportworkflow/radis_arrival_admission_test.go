package airportworkflow

import (
	"FlightStrips/internal/config"
	pkg "FlightStrips/pkg/models"
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func bindRADISArrivalFloor(t *testing.T) *Bound {
	t.Helper()
	data, err := os.ReadFile("../config/testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	doc := strings.Replace(string(data), "arrival_initial_bay: PASSIVE_BOTTOM", "arrival_initial_bay: PASSIVE_TOP", 1)
	doc = strings.Replace(doc, "departure_admission_agl_ft: 2100", "departure_admission_agl_ft: 2100\n    arrival_admission_min_altitude_ft: 3500", 1)
	require.Contains(t, doc, "arrival_admission_min_altitude_ft: 3500")
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only", Reader: bytes.NewReader([]byte(doc))}})
	require.NoError(t, err)
	definition, _ := defs.Lookup("EKBI")
	b, err := Bind(definition, RADISDescriptor())
	require.NoError(t, err)
	return b
}

func TestRADISArrivalAdmissionRequiresMinimumAltitude(t *testing.T) {
	b := bindRADISArrivalFloor(t)
	for _, tc := range []struct {
		name         string
		origin, dest string
		alt          int32
		admit        bool
	}{
		{"arrival below the floor", "EKYT", "EKBI", 3499, false},
		{"arrival at the floor", "EKYT", "EKBI", 3500, true},
		{"arrival above the floor", "EKYT", "EKBI", 9000, true},
		{"departure on the ground is unaffected", "EKBI", "EKYT", 100, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := b.Lifecycle(Context{Session: 1}, Lifecycle{Origin: tc.origin, Destination: tc.dest, Altitude: tc.alt})
			require.NoError(t, err)
			require.Equal(t, tc.admit, d.Admit)
			require.Equal(t, "PASSIVE_TOP", *d.Bay)
		})
	}

	// A strip already on the board stays admitted when it descends below the floor.
	d, err := b.Lifecycle(Context{Session: 1, Strip: Snapshot{Exists: true, BoardMember: true, Origin: "EKYT", Destination: "EKBI"}}, Lifecycle{Origin: "EKYT", Destination: "EKBI", Altitude: 1000})
	require.NoError(t, err)
	require.True(t, d.Admit)
}

func TestRADISArrivalsEnterAtTopOfBay(t *testing.T) {
	b := bindRADISArrivalFloor(t)
	arrival, err := b.Observe(Context{Session: 1}, Observation{Kind: FullFlight, Origin: "EKYT", Destination: "EKBI", Altitude: 5000})
	require.NoError(t, err)
	require.Equal(t, "PASSIVE_TOP", *arrival.Bay)
	require.True(t, arrival.PlaceAtTop)

	departure, err := b.Observe(Context{Session: 1}, Observation{Kind: FullFlight, Origin: "EKBI", Destination: "EKYT"})
	require.NoError(t, err)
	require.Equal(t, "PASSIVE_TOP", *departure.Bay)
	require.False(t, departure.PlaceAtTop)

	onBoard, err := b.Observe(Context{Session: 1, Strip: Snapshot{Exists: true, BoardMember: true, Origin: "EKYT", Destination: "EKBI", Bay: "ACTIVE"}}, Observation{Kind: FullFlight, Origin: "EKYT", Destination: "EKBI"})
	require.NoError(t, err)
	require.Equal(t, "ACTIVE", *onBoard.Bay)
	require.False(t, onBoard.PlaceAtTop, "controller placement is never re-ordered by EuroScope")

	connected, err := b.Action(Context{Session: 1, Source: HumanSource}, "strip.admit-connected", pkg.ConnectedFlightCandidate{Origin: "EKYT", Destination: "EKBI"})
	require.NoError(t, err)
	require.True(t, connected.Admission.AtTop)
}

func TestRADISActiveListAdmitsOnlyArrivals(t *testing.T) {
	b := bindRADISArrivalFloor(t)
	c := Context{Session: 1, Source: HumanSource}
	d, err := b.Action(c, "strip.admit-connected", pkg.ConnectedFlightCandidate{Origin: "EKYT", Destination: "EKBI", TargetBay: "ACTIVE"})
	require.NoError(t, err)
	require.Equal(t, "ACTIVE", d.Admission.Bay)
	require.True(t, d.Admission.AtTop)
	_, err = b.Action(c, "strip.admit-connected", pkg.ConnectedFlightCandidate{Origin: "EKBI", Destination: "EKYT", TargetBay: "ACTIVE"})
	require.Error(t, err)
}
