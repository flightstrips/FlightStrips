package airportworkflow

import (
	"FlightStrips/internal/config"
	"FlightStrips/internal/shared"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func bindProductionAirport(t *testing.T, file, airport string, descriptor Descriptor) *Bound {
	t.Helper()
	data, err := os.ReadFile("../../config/airports/" + file)
	require.NoError(t, err)
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "fixture", Reader: strings.NewReader(string(data))}})
	require.NoError(t, err)
	definition, ok := defs.Lookup(airport)
	require.True(t, ok)
	b, err := Bind(definition, descriptor)
	require.NoError(t, err)
	return b
}

func TestRADISDepartureSquawkUntilDeparted(t *testing.T) {
	// EKBI: elevation 247 ft, automatic ATD at 500 ft AGL.
	b := bindProductionAirport(t, "ekbi.airport.yaml", "EKBI", RADISDescriptor())
	for _, tc := range []struct {
		name string
		r    DepartureSquawk
		want bool
	}{
		{"departure without squawk", DepartureSquawk{Origin: "EKBI", Bay: "PASSIVE_TOP", Altitude: 247}, true},
		{"departure with reserved squawk", DepartureSquawk{Origin: "EKBI", Bay: "PASSIVE_TOP", AssignedSquawk: "2000", Altitude: 247}, true},
		{"departure in an active bay", DepartureSquawk{Origin: "ekbi", Bay: "ACTIVE", Altitude: 300}, true},
		{"departure just below the ATD height", DepartureSquawk{Origin: "EKBI", Bay: "RUNWAY", Altitude: 746}, true},
		{"departure with a valid squawk", DepartureSquawk{Origin: "EKBI", Bay: "PASSIVE_TOP", AssignedSquawk: "4521", Altitude: 247}, false},
		{"departure with an ATD", DepartureSquawk{Origin: "EKBI", Bay: "ACTIVE", ATD: "1234", Altitude: 247}, false},
		{"departure at the ATD height", DepartureSquawk{Origin: "EKBI", Bay: "ACTIVE", Altitude: 747}, false},
		{"arrival", DepartureSquawk{Origin: "EKYT", Bay: "PASSIVE_TOP", Altitude: 3000}, false},
		{"overflight", DepartureSquawk{Origin: "ESSA", Bay: "PASSIVE_TOP", Altitude: 30000}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, b.WantsDepartureSquawk(tc.r))
		})
	}
}

func TestEKCHDepartureSquawkOnlyWhileNotCleared(t *testing.T) {
	b := bindProductionAirport(t, "ekch.airport.yaml", "EKCH", EKCHDescriptor())
	for _, tc := range []struct {
		name string
		r    DepartureSquawk
		want bool
	}{
		{"not cleared departure", DepartureSquawk{Origin: "EKCH", Bay: shared.BAY_NOT_CLEARED}, true},
		{"not cleared with reserved squawk", DepartureSquawk{Origin: "EKCH", Bay: shared.BAY_NOT_CLEARED, AssignedSquawk: "2000"}, true},
		{"not cleared with a valid squawk", DepartureSquawk{Origin: "EKCH", Bay: shared.BAY_NOT_CLEARED, AssignedSquawk: "4521"}, false},
		{"cleared departure", DepartureSquawk{Origin: "EKCH", Bay: shared.BAY_CLEARED}, false},
		{"hidden departure", DepartureSquawk{Origin: "EKCH", Bay: shared.BAY_DEP_HIDDEN}, false},
		{"arrival", DepartureSquawk{Origin: "EGLL", Bay: shared.BAY_NOT_CLEARED}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, b.WantsDepartureSquawk(tc.r))
		})
	}
}

func TestDepartureSquawkNeedsAWorkflowPolicy(t *testing.T) {
	b := &Bound{definition: definition(t), handler: contractHandler{}}
	require.False(t, b.WantsDepartureSquawk(DepartureSquawk{Origin: "EKCH", Bay: shared.BAY_NOT_CLEARED}))
}
