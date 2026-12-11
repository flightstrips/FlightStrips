package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/database"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	es "FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// radisArrivalFloorWorkflows binds EKBI as production does: arrivals start in
// PASSIVE_TOP and need 3500 ft to be admitted automatically, and a departure
// moved to PASSIVE_BOTTOM gets push approval.
func radisArrivalFloorWorkflows(t *testing.T) *airportworkflow.Registry {
	t.Helper()
	data, err := os.ReadFile("internal/config/testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	doc := strings.Replace(string(data), "arrival_initial_bay: PASSIVE_BOTTOM", "arrival_initial_bay: PASSIVE_TOP", 1)
	doc = strings.Replace(doc, "departure_admission_agl_ft: 2100", "departure_admission_agl_ft: 2100\n    arrival_admission_min_altitude_ft: 3500", 1)
	require.Contains(t, doc, "arrival_admission_min_altitude_ft: 3500")
	pushOnBottom := regexp.MustCompile(`(PASSIVE_BOTTOM:\r?\n\s+departure: )''`)
	require.Len(t, pushOnBottom.FindAllString(doc, -1), 1)
	doc = pushOnBottom.ReplaceAllString(doc, "${1}PUSH")
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "synthetic-only-ekbi", Reader: strings.NewReader(doc)}})
	require.NoError(t, err)
	registry, err := airportworkflow.NewRegistry(defs, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	return registry
}

func TestRADISArrivalsAreAdmittedAboveTheFloorAtTheTopOfPassive(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	registry := radisArrivalFloorWorkflows(t)
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	live, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	repo := postgres.NewStripRepository(pool)
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))

	bayOrder := func(bay string) []string {
		t.Helper()
		strips, err := repo.List(ctx, live)
		require.NoError(t, err)
		sort.Slice(strips, func(i, j int) bool { return *strips[i].Sequence < *strips[j].Sequence })
		order := []string{}
		for _, strip := range strips {
			if strip.Bay == bay {
				order = append(order, strip.Callsign)
			}
		}
		return order
	}
	passive := func() []string { return bayOrder("PASSIVE_TOP") }
	sync := func(callsign, origin, destination string, lat float64, altitude int32) bool {
		t.Helper()
		admitted, err := s.SyncStripAdmission(ctx, live, "MASTER", es.Strip{Callsign: callsign, Origin: origin, Destination: destination, HasFp: true, Position: &es.Position{Lat: lat, Altitude: altitude}}, "EKBI")
		require.NoError(t, err)
		return admitted
	}

	require.True(t, sync("DEP1", "EKBI", "EKYT", 0, 100))
	require.False(t, sync("ARR1", "EKYT", "EKBI", 20, 10000), "outside the admission range")
	require.False(t, sync("ARR1", "EKYT", "EKBI", 0, 2000), "below the arrival floor")
	require.Equal(t, []string{"DEP1"}, passive())

	require.True(t, sync("ARR1", "EKYT", "EKBI", 0, 5000))
	require.True(t, sync("ARR2", "EKYT", "EKBI", 0, 4000))
	require.True(t, sync("DEP2", "EKBI", "EKYT", 0, 100))
	require.Equal(t, []string{"ARR2", "ARR1", "DEP1", "DEP2"}, passive())

	// Once on the board an arrival keeps its place as it descends.
	require.True(t, sync("ARR1", "EKYT", "EKBI", 0, 1000))
	require.Equal(t, []string{"ARR2", "ARR1", "DEP1", "DEP2"}, passive())

	// Arrivals admitted by hand also enter at the top.
	binding := &testutil.MockCommandBinding{SessionID: live, CIDValue: "OWN"}
	own, err := shared.WithHumanCommand(ctx, binding)
	require.NoError(t, err)
	bound, _ := registry.Lookup("EKBI")
	require.NoError(t, s.CreateLocalStrip(own, live, "OWN", "EKBI", pkg.LocalStripCreation{Definition: bound.Definition().Revision(), Callsign: "LOCAL1", Origin: "EKYT", Destination: "EKBI", Aircraft: "C172"}))
	require.Equal(t, []string{"LOCAL1", "ARR2", "ARR1", "DEP1", "DEP2"}, passive())

	// Departures keep entering as the lowest strip, arrivals above everything.
	require.True(t, sync("DEP3", "EKBI", "EKYT", 0, 100))
	require.True(t, sync("ARR3", "EKYT", "EKBI", 0, 6000))
	require.Equal(t, []string{"ARR3", "LOCAL1", "ARR2", "ARR1", "DEP1", "DEP2", "DEP3"}, passive())

	// Moving a departure to the bottom of the passive bay approves its pushback.
	dep1, err := repo.GetByCallsign(ctx, live, "DEP1")
	require.NoError(t, err)
	moveCtx := WithWorkflowRevision(own, WorkflowRevision{StripID: dep1.ID, Version: dep1.Version, Definition: bound.Definition().Revision()})
	require.NoError(t, s.MoveFrontendStrip(moveCtx, live, "DEP1", "PASSIVE_BOTTOM", "OWN", "EKBI", "TWR", false, false))
	require.Equal(t, []string{"DEP1"}, bayOrder("PASSIVE_BOTTOM"))
	require.Contains(t, binding.Sent(), es.OutgoingMessage(es.GroundStateEvent{Callsign: "DEP1", GroundState: es.GroundStatePush}))
}
