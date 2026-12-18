package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/database"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/testutil"
	es "FlightStrips/pkg/events/euroscope"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// RADIS departures get an automatic squawk when they reach the board, as EKCH
// departures do. EKBI is bound from its production configuration: elevation
// 247 ft and an automatic ATD at 500 ft AGL.
func TestRADISDepartureGetsAutomaticSquawk(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	data, err := os.ReadFile("config/airports/ekbi.airport.yaml")
	require.NoError(t, err)
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "fixture", Reader: strings.NewReader(string(data))}})
	require.NoError(t, err)
	registry, err := airportworkflow.NewRegistry(defs, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	live, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	esHub := &testutil.MockEuroscopeHub{}
	repo := postgres.NewStripRepository(pool)
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithEuroscopeCommander(esHub))

	sync := func(callsign, origin, destination, squawk string, altitude int32) {
		t.Helper()
		admitted, err := s.SyncStripAdmission(ctx, live, "MASTER", es.Strip{Callsign: callsign, Origin: origin, Destination: destination, AssignedSquawk: squawk, HasFp: true, Position: &es.Position{Lat: 55.74, Lon: 9.15, Altitude: altitude}}, "EKBI")
		require.NoError(t, err)
		require.True(t, admitted, callsign)
	}
	requested := func() []string {
		callsigns := []string{}
		for _, call := range esHub.GenerateSquawks {
			require.Equal(t, live, call.Session)
			require.Empty(t, call.Cid, "automatic requests are routed by the hub, not a controller")
			callsigns = append(callsigns, call.Callsign)
		}
		return callsigns
	}

	sync("DEP1", "EKBI", "EKYT", "", 247)
	sync("DEP2", "EKBI", "EKYT", "2000", 247)
	require.Equal(t, []string{"DEP1", "DEP2"}, requested())

	sync("DEP3", "EKBI", "EKYT", "4521", 247)
	sync("DEP4", "EKBI", "EKYT", "", 3000)
	sync("ARR1", "EKYT", "EKBI", "", 5000)
	require.Equal(t, []string{"DEP1", "DEP2"}, requested(), "valid squawk, airborne departure and arrival get none")

	// Later observations do not repeat the request.
	sync("DEP1", "EKBI", "EKYT", "", 247)
	require.Equal(t, []string{"DEP1", "DEP2"}, requested())

	// A departure the VATSIM feed created first gets its squawk on the first
	// EuroScope observation.
	require.NoError(t, repo.Create(ctx, &models.Strip{Callsign: "FEED1", Session: live, Origin: "EKBI", Destination: "EKYT", Bay: "DEP_HIDDEN", HasFP: true}))
	sync("FEED1", "EKBI", "EKYT", "", 247)
	require.Equal(t, []string{"DEP1", "DEP2", "FEED1"}, requested())
	sync("FEED1", "EKBI", "EKYT", "", 247)
	require.Equal(t, []string{"DEP1", "DEP2", "FEED1"}, requested())
}
