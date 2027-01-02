package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/database"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	es "FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"
	"bytes"
	"github.com/stretchr/testify/require"
	"os"
	"strings"
	"sync"
	"testing"
)

func radisWorkflowFixtures(t *testing.T) *airportworkflow.Registry {
	t.Helper()
	inputs := []config.AirportInput{}
	for _, airport := range []string{"ekbi", "ekyt"} {
		data, err := os.ReadFile("internal/config/testdata/radis-" + airport + ".yaml")
		require.NoError(t, err)
		inputs = append(inputs, config.AirportInput{Source: "synthetic-only-" + airport, Reader: bytes.NewReader(data)})
	}
	defs, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), inputs)
	require.NoError(t, err)
	registry, err := airportworkflow.NewRegistry(defs, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	return registry
}

func TestRADISProductionSharedStateOwnAuthorityAndIsolation(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	registry := radisWorkflowFixtures(t)
	repo := postgres.NewStripRepository(pool)
	sessions := postgres.NewSessionRepository(pool)
	pub := &productionWorkflowPublisher{}
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(sessions), WithStripEventPublisher(pub), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))
	ids := []int32{}
	for _, scope := range []struct{ airport, env string }{{"EKBI", "LIVE"}, {"EKYT", "LIVE"}, {"EKBI", "SWEATBOX"}} {
		if scope.env == "LIVE" {
			require.NoError(t, q.InsertAirport(ctx, scope.airport))
		}
		id, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: scope.airport, Name: scope.env})
		require.NoError(t, err)
		ids = append(ids, id)
		event := es.Strip{Callsign: "SAME123", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateTaxi, Position: &es.Position{Lat: 0, Lon: 0, Altitude: 100}}
		require.NoError(t, s.SyncStrip(ctx, id, "MASTER", event, scope.airport))
	}
	live := ids[0]
	bound, _ := registry.Lookup("EKBI")
	read := func() *models.Strip {
		v, err := repo.GetByCallsign(ctx, live, "SAME123")
		require.NoError(t, err)
		return v
	}
	revision := func(v *models.Strip) pkg.StripRevision {
		return pkg.StripRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}
	}
	one := &testutil.MockCommandBinding{SessionID: live, CIDValue: "ONE"}
	two := &testutil.MockCommandBinding{SessionID: live, CIDValue: "TWO"}
	oneCtx, err := shared.WithHumanCommand(ctx, one)
	require.NoError(t, err)
	twoCtx, err := shared.WithHumanCommand(ctx, two)
	require.NoError(t, err)
	original := read()
	require.Nil(t, original.Owner)
	require.NoError(t, s.AnnotateStrip(oneCtx, live, "SAME123", "ONE", "EKBI", "", revision(original), airportworkflow.StripAnnotation{Field: "notes", Value: "shared paper note"}))
	current := read()
	require.Equal(t, "shared paper note", current.BoardState.Annotations.Notes)
	require.Error(t, s.AnnotateStrip(twoCtx, live, "SAME123", "TWO", "EKBI", "", revision(original), airportworkflow.StripAnnotation{Field: "notes", Value: "stale overwrite"}))
	for _, edit := range []airportworkflow.StripAnnotation{{Field: "deicing", Enabled: true}, {Field: "rea", Enabled: true}, {Field: "ata", Enabled: true}, {Field: "rnav", Value: "NON"}, {Field: "vfr", Enabled: true}, {Field: "atd", Value: "1234"}, {Field: "endurance_pob", Value: "3.5/4"}, {Field: "qnh", Value: "Q0999"}} {
		require.NoError(t, s.AnnotateStrip(twoCtx, live, "SAME123", "TWO", "EKBI", "", revision(read()), edit))
	}
	current = read()
	require.True(t, current.BoardState.Annotations.Deicing)
	require.NotNil(t, current.BoardState.Annotations.REA)
	require.NotNil(t, current.BoardState.Annotations.ATA)
	// A second service instance reads identical durable state (process restart).
	otherRepo := postgres.NewStripRepository(pool)
	afterRestart, err := otherRepo.GetByCallsign(ctx, live, "SAME123")
	require.NoError(t, err)
	require.Equal(t, current.BoardState, afterRestart.BoardState)
	for _, id := range ids[1:] {
		v, err := repo.GetByCallsign(ctx, id, "SAME123")
		require.NoError(t, err)
		require.Empty(t, v.BoardState.Annotations.Notes)
		require.False(t, v.BoardState.Annotations.Deicing)
	}
	one.Unavailable.Store(true)
	require.Error(t, s.AnnotateStrip(oneCtx, live, "SAME123", "ONE", "EKBI", "", revision(read()), airportworkflow.StripAnnotation{Field: "notes", Value: "offline"}))
	require.Error(t, s.AnnotateStrip(ctx, live, "SAME123", "TWO", "EKBI", "", revision(read()), airportworkflow.StripAnnotation{Field: "notes", Value: "unbound"}))
	// Another participant remains writable, without acquiring strip ownership.
	require.NoError(t, s.MoveFrontendStrip(WithWorkflowRevision(twoCtx, WorkflowRevision{StripID: read().ID, Version: read().Version, Definition: bound.Definition().Revision()}), live, "SAME123", "RUNWAY", "TWO", "EKBI", "TWR", false, false))
	require.Equal(t, []es.OutgoingMessage{es.GroundStateEvent{Callsign: "SAME123", GroundState: es.GroundStateLineup}}, two.Sent())
	require.Empty(t, one.Sent())
	require.NoError(t, s.AnnotateStrip(twoCtx, live, "SAME123", "TWO", "EKBI", "", revision(read()), airportworkflow.StripAnnotation{Field: "taxi", Value: "K/N"}))
	current = read()
	require.Equal(t, "K/N", current.BoardState.Annotations.Taxi)
	// Full and incremental ES reconciliation preserve controller placement and annotations.
	require.NoError(t, s.SyncStrip(ctx, live, "MASTER", es.Strip{Callsign: "SAME123", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateTaxi, Position: &es.Position{Lat: 0, Lon: 0, Altitude: 100}}, "EKBI"))
	require.NoError(t, s.UpdateGroundState(ctx, live, "SAME123", es.GroundStatePush, "EKBI"))
	require.Equal(t, "RUNWAY", read().Bay)
	require.Equal(t, current.BoardState, read().BoardState)

	// Ordering is serialized in the DB and revision checked; another session is untouched.
	require.NoError(t, s.SyncStrip(ctx, live, "MASTER", es.Strip{Callsign: "ORDER2", Origin: "EKBI", Destination: "EKYT", HasFp: true, Position: &es.Position{}}, "EKBI"))
	orderCtx := WithWorkflowRevision(twoCtx, WorkflowRevision{StripID: read().ID, Version: read().Version, Definition: bound.Definition().Revision()})
	require.NoError(t, s.MoveStripBetween(orderCtx, live, "SAME123", nil, "RUNWAY"))
	require.Equal(t, map[string]int32{"position": read().Version}, read().BoardState.EditVersions)
	require.Error(t, s.MoveStripBetween(ctx, live, "SAME123", nil, "RUNWAY"))
	// Two writers with the same observed version cannot silently overwrite each other.
	before := read()
	rev := revision(before)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, note := range []string{"first", "second"} {
		wg.Add(1)
		go func(note string) {
			defer wg.Done()
			results <- s.AnnotateStrip(twoCtx, live, "SAME123", "TWO", "EKBI", "", rev, airportworkflow.StripAnnotation{Field: "notes", Value: note})
		}(note)
	}
	wg.Wait()
	close(results)
	wins := 0
	for e := range results {
		if e == nil {
			wins++
		}
	}
	require.Equal(t, 1, wins)
}

func TestRADISFeedFirstFlightAdmitsExistingPlanningIdentity(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	workflows := radisWorkflowFixtures(t)
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	repo := postgres.NewStripRepository(pool)
	require.NoError(t, repo.Create(ctx, &models.Strip{Callsign: "FEEDFIRST", Session: session, Origin: "EKBI", Destination: "EKYT", Bay: "DEP_HIDDEN", HasFP: true}))
	before, err := repo.GetByCallsign(ctx, session, "FEEDFIRST")
	require.NoError(t, err)
	service := NewStripService(repo, WithAirportWorkflows(workflows), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))
	require.NoError(t, service.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "FEEDFIRST", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateTaxi, Position: &es.Position{Lat: 0, Lon: 0, Altitude: 100}}, "EKBI"))
	after, err := repo.GetByCallsign(ctx, session, "FEEDFIRST")
	require.NoError(t, err)
	require.Equal(t, before.ID, after.ID)
	require.Equal(t, "PASSIVE_TOP", after.Bay)
	require.NotNil(t, after.BoardState)
	require.NotNil(t, after.EuroscopeSeenAt)
	changed, err := repo.UpdatePlanningBayAndSequence(ctx, session, "FEEDFIRST", "DEP_HIDDEN", 9000)
	require.NoError(t, err)
	require.Zero(t, changed)
	current, err := repo.GetByCallsign(ctx, session, "FEEDFIRST")
	require.NoError(t, err)
	require.Equal(t, "PASSIVE_TOP", current.Bay)
}

type failedClearanceBinding struct{ *testutil.MockCommandBinding }

func (b *failedClearanceBinding) Send(es.OutgoingMessage) error {
	return shared.RejectAction("plugin disconnected")
}

func TestRADISClearanceSyncsWithEuroScope(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	registry := radisWorkflowFixtures(t)
	repo := postgres.NewStripRepository(pool)
	hub := &testutil.MockEuroscopeHub{}
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(hub))
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "CLR1", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateStartup, Position: &es.Position{Altitude: 100}}, "EKBI"))
	bound, _ := registry.Lookup("EKBI")
	read := func() *models.Strip {
		v, err := repo.GetByCallsign(ctx, session, "CLR1")
		require.NoError(t, err)
		return v
	}
	revision := func() pkg.StripRevision {
		v := read()
		return pkg.StripRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}
	}
	binding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"}
	human, err := shared.WithHumanCommand(ctx, binding)
	require.NoError(t, err)

	failed, err := shared.WithHumanCommand(ctx, &failedClearanceBinding{binding})
	require.NoError(t, err)
	require.Error(t, s.AnnotateStrip(failed, session, "CLR1", "ONE", "EKBI", "", revision(), airportworkflow.StripAnnotation{Field: "cld", Enabled: true}))
	// Match EKCH: surface the send failure and reconcile from the next EuroScope snapshot.
	require.True(t, read().Cleared)
	require.True(t, read().BoardState.Annotations.CLD)
	require.Empty(t, binding.Sent())
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "CLR1", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateStartup, Position: &es.Position{Altitude: 100}}, "EKBI"))
	require.False(t, read().Cleared)
	require.False(t, read().BoardState.Annotations.CLD)

	// CLD stores the mark and the flag, and tells EuroScope.
	require.NoError(t, s.AnnotateStrip(human, session, "CLR1", "ONE", "EKBI", "", revision(), airportworkflow.StripAnnotation{Field: "cld", Enabled: true}))
	require.True(t, read().Cleared)
	require.True(t, read().BoardState.Annotations.CLD)
	require.Equal(t, []es.OutgoingMessage{es.ClearedFlagEvent{Callsign: "CLR1", Cleared: true}, es.ClearedAltitudeEvent{Callsign: "CLR1", Altitude: 3000}}, binding.Sent())

	// EuroScope echoing the flag back changes nothing, not even the version.
	before := read().Version
	require.NoError(t, s.UpdateClearedFlag(ctx, session, "CLR1", true))
	require.Equal(t, before, read().Version)

	// Unticking the flag in EuroScope clears the mark; ticking it sets it again.
	require.NoError(t, s.UpdateClearedFlag(ctx, session, "CLR1", false))
	require.False(t, read().BoardState.Annotations.CLD)
	require.NoError(t, s.UpdateClearedFlag(ctx, session, "CLR1", true))
	require.True(t, read().BoardState.Annotations.CLD)

	// The bin withdraws the clearance on the board and in EuroScope.
	require.NoError(t, s.RemoveStripBoardEntry(human, session, "CLR1", "ONE", "EKBI", "", revision()))
	removed := read()
	require.NotNil(t, removed.BoardState.RemovedAt)
	require.False(t, removed.Cleared)
	require.False(t, removed.BoardState.Annotations.CLD)
	sent := binding.Sent()
	require.Len(t, sent, 3)
	require.Equal(t, es.ClearedFlagEvent{Callsign: "CLR1", Cleared: false}, sent[2])
}

func TestRADISClearanceKeepsALevelSetInEuroScopeBeforeCLD(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	registry := radisWorkflowFixtures(t)
	repo := postgres.NewStripRepository(pool)
	hub := &testutil.MockEuroscopeHub{}
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(hub))
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "OWNCFL", Origin: "EKBI", Destination: "EKYT", HasFp: true, ClearedAltitude: 5000, GroundState: es.GroundStateStartup, Position: &es.Position{Altitude: 100}}, "EKBI"))
	require.Empty(t, hub.ClearedAltitudes)
	bound, _ := registry.Lookup("EKBI")
	strip, err := repo.GetByCallsign(ctx, session, "OWNCFL")
	require.NoError(t, err)
	require.Equal(t, int32(5000), valueInt32(strip.ClearedAltitude))
	binding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"}
	human, err := shared.WithHumanCommand(ctx, binding)
	require.NoError(t, err)
	revision := pkg.StripRevision{StripID: strip.ID, Version: strip.Version, Definition: bound.Definition().Revision()}
	require.NoError(t, s.AnnotateStrip(human, session, "OWNCFL", "ONE", "EKBI", "", revision, airportworkflow.StripAnnotation{Field: "cld", Enabled: true}))
	require.Equal(t, []es.OutgoingMessage{es.ClearedFlagEvent{Callsign: "OWNCFL", Cleared: true}}, binding.Sent(), "CLD keeps the controller's level")
	cleared, err := repo.GetByCallsign(ctx, session, "OWNCFL")
	require.NoError(t, err)
	require.Equal(t, int32(5000), valueInt32(cleared.ClearedAltitude))
}

func TestRADISRunwayMarkClearsWhenLeavingRunway(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	registry := radisWorkflowFixtures(t)
	repo := postgres.NewStripRepository(pool)
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "RWY1", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateTaxi, Position: &es.Position{Altitude: 100}}, "EKBI"))
	bound, _ := registry.Lookup("EKBI")
	read := func() *models.Strip {
		v, err := repo.GetByCallsign(ctx, session, "RWY1")
		require.NoError(t, err)
		return v
	}
	human, err := shared.WithHumanCommand(ctx, &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"})
	require.NoError(t, err)
	move := func(bay string) {
		v := read()
		require.NoError(t, s.MoveFrontendStrip(WithWorkflowRevision(human, WorkflowRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}), session, "RWY1", bay, "ONE", "EKBI", "TWR", false, false))
	}
	move("RUNWAY")
	v := read()
	require.NoError(t, s.AnnotateStrip(human, session, "RWY1", "ONE", "EKBI", "", pkg.StripRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}, airportworkflow.StripAnnotation{Field: "runway_mark", Value: "GREEN"}))
	require.Equal(t, "GREEN", read().BoardState.Annotations.RunwayMark)
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "RWY2", Origin: "EKBI", Destination: "EKYT", HasFp: true, Position: &es.Position{Altitude: 100}}, "EKBI"))
	other, err := repo.GetByCallsign(ctx, session, "RWY2")
	require.NoError(t, err)
	require.NoError(t, s.MoveFrontendStrip(WithWorkflowRevision(human, WorkflowRevision{StripID: other.ID, Version: other.Version, Definition: bound.Definition().Revision()}), session, "RWY2", "RUNWAY", "ONE", "EKBI", "TWR", false, false))
	v = read()
	require.NoError(t, s.AnnotateStrip(human, session, "RWY1", "ONE", "EKBI", "", pkg.StripRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}, airportworkflow.StripAnnotation{Field: "runway_mark", Value: "GREEN"}))
	require.Equal(t, "RED", read().BoardState.Annotations.RunwayMark, "a client cannot choose the mark")
	move("ACTIVE")
	require.Equal(t, "ACTIVE", read().Bay)
	require.Empty(t, read().BoardState.Annotations.RunwayMark)
}

func TestRADISMoveBetweenActiveSectionsKeepsEuroScopeState(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	definitions, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/ekbi.airport.yaml"}, config.AirportLoadOptions{RepositoryRoot: "..", LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
	require.NoError(t, err)
	registry, err := airportworkflow.NewRegistry(definitions, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	repo := postgres.NewStripRepository(pool)
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	airport, _ := definitions.Lookup("EKBI")
	geo := airport.Document().Geography
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "ACT1", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateStartup, Position: &es.Position{Lat: geo.Latitude, Lon: geo.Longitude, Altitude: 100}}, "EKBI"))
	read := func() *models.Strip {
		v, err := repo.GetByCallsign(ctx, session, "ACT1")
		require.NoError(t, err)
		return v
	}
	binding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"}
	human, err := shared.WithHumanCommand(ctx, binding)
	require.NoError(t, err)
	move := func(bay string) {
		v := read()
		require.NoError(t, s.MoveFrontendStrip(WithWorkflowRevision(human, WorkflowRevision{StripID: v.ID, Version: v.Version, Definition: airport.Revision()}), session, "ACT1", bay, "ONE", "EKBI", "TWR", false, false))
	}

	move("ACTIVE")
	require.Equal(t, es.GroundStateTaxi, *read().State)
	require.Equal(t, []es.OutgoingMessage{es.GroundStateEvent{Callsign: "ACT1", GroundState: es.GroundStateTaxi}}, binding.Sent())
	// EuroScope moves on while the strip stays in ACTIVE.
	require.NoError(t, s.UpdateGroundState(ctx, session, "ACT1", es.GroundStateLineup, "EKBI"))
	for _, bay := range []string{"ACTIVE_BOTTOM", "ACTIVE"} {
		move(bay)
		require.Equal(t, bay, read().Bay)
		require.Equal(t, es.GroundStateLineup, *read().State, "the other ACTIVE section keeps the EuroScope state")
		require.Len(t, binding.Sent(), 1, "moving between the ACTIVE sections sends nothing to EuroScope")
	}
	move("RUNWAY")
	require.Equal(t, es.GroundStateTakeoff, *read().State)
	require.Equal(t, es.GroundStateEvent{Callsign: "ACT1", GroundState: es.GroundStateTakeoff}, binding.Sent()[1])
}

// An arrival moved to RUNWAY must never send LAND to EuroScope: LAND is not a
// ground state, so the plugin would write it into the scratchpad, where it reads
// as the LAND waypoint. Departures keep TKOFF.
func TestRADISRunwayMoveNeverSendsLANDToEuroScope(t *testing.T) {
	for _, airport := range []string{"EKBI", "EKYT"} {
		t.Run(airport, func(t *testing.T) {
			pool, q := testdata.SetupTestDB(t)
			ctx := t.Context()
			definitions, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/" + strings.ToLower(airport) + ".airport.yaml"}, config.AirportLoadOptions{RepositoryRoot: "..", LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
			require.NoError(t, err)
			registry, err := airportworkflow.NewRegistry(definitions, airportworkflow.RADISDescriptor())
			require.NoError(t, err)
			repo := postgres.NewStripRepository(pool)
			s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))
			require.NoError(t, q.InsertAirport(ctx, airport))
			session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: airport, Name: "LIVE"})
			require.NoError(t, err)
			definition, _ := definitions.Lookup(airport)
			geo := definition.Document().Geography
			// The arrival sits above the 3500 ft arrival admission floor so it reaches the board.
			for _, flight := range []struct {
				callsign, origin, destination string
				altitude                      int32
			}{{"ARR1", "EGLL", airport, 5000}, {"DEP1", airport, "EGLL", 100}} {
				require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: flight.callsign, Origin: flight.origin, Destination: flight.destination, HasFp: true, GroundState: es.GroundStateTaxi, Position: &es.Position{Lat: geo.Latitude, Lon: geo.Longitude, Altitude: flight.altitude}}, airport))
			}
			binding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"}
			human, err := shared.WithHumanCommand(ctx, binding)
			require.NoError(t, err)
			read := func(callsign string) *models.Strip {
				v, err := repo.GetByCallsign(ctx, session, callsign)
				require.NoError(t, err)
				return v
			}
			move := func(callsign, bay string) {
				v := read(callsign)
				require.NoError(t, s.MoveFrontendStrip(WithWorkflowRevision(human, WorkflowRevision{StripID: v.ID, Version: v.Version, Definition: definition.Revision()}), session, callsign, bay, "ONE", airport, "TWR", false, false))
			}

			move("ARR1", "ACTIVE")
			move("ARR1", "RUNWAY")
			require.Equal(t, "RUNWAY", read("ARR1").Bay)
			move("DEP1", "ACTIVE")
			move("DEP1", "RUNWAY")
			require.Equal(t, "RUNWAY", read("DEP1").Bay)
			// The arrival's RUNWAY move carries no ground-state text (never LAND);
			// departures keep TKOFF to avoid EuroScope's takeoff-without-clearance warning.
			groundStates := map[string][]string{}
			for _, sent := range binding.Sent() {
				if event, ok := sent.(es.GroundStateEvent); ok {
					groundStates[event.Callsign] = append(groundStates[event.Callsign], event.GroundState)
				}
			}
			require.Equal(t, map[string][]string{
				"ARR1": {es.GroundStateTaxi, es.GroundStateUnknown},
				"DEP1": {es.GroundStateTaxi, es.GroundStateTakeoff},
			}, groundStates)
			// The placement is durable: a fresh repository (another client or a reconnect) reads the same bay.
			restored, err := postgres.NewStripRepository(pool).GetByCallsign(ctx, session, "ARR1")
			require.NoError(t, err)
			require.Equal(t, "RUNWAY", restored.Bay)
		})
	}
}

func TestRADISOffBlockSetsAndUndoesPushInEuroScope(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	definitions, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/ekbi.airport.yaml", "backend/config/airports/ekyt.airport.yaml"}, config.AirportLoadOptions{DeploymentServices: map[string]bool{"cdm": true}, RepositoryRoot: "..", LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
	require.NoError(t, err)
	registry, err := airportworkflow.NewRegistry(definitions, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	repo := postgres.NewStripRepository(pool)
	hub := &testutil.MockEuroscopeHub{}
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(hub))
	require.NoError(t, q.InsertAirport(ctx, "EKBI"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKBI", Name: "LIVE"})
	require.NoError(t, err)
	airport, _ := definitions.Lookup("EKBI")
	geo := airport.Document().Geography
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", es.Strip{Callsign: "OBT1", Origin: "EKBI", Destination: "EKYT", HasFp: true, GroundState: es.GroundStateStartup, Position: &es.Position{Lat: geo.Latitude, Lon: geo.Longitude, Altitude: 100}}, "EKBI"))
	read := func() *models.Strip {
		v, err := repo.GetByCallsign(ctx, session, "OBT1")
		require.NoError(t, err)
		return v
	}
	bay := read().Bay
	binding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"}
	human, err := shared.WithHumanCommand(ctx, binding)
	require.NoError(t, err)

	require.NoError(t, s.SetOffBlockGroundState(human, session, "OBT1", "ONE", "EKBI", true))
	require.Equal(t, es.GroundStatePush, *read().State)
	require.Equal(t, bay, read().Bay, "PUSH does not move the paper strip")
	require.Equal(t, []es.OutgoingMessage{es.GroundStateEvent{Callsign: "OBT1", GroundState: es.GroundStatePush}}, binding.Sent())

	// EuroScope echoing PUSH changes nothing.
	before := read().Version
	require.NoError(t, s.UpdateGroundState(ctx, session, "OBT1", es.GroundStatePush, "EKBI"))
	require.Equal(t, before, read().Version)

	// Undo restores the bay's ground state.
	require.NoError(t, s.SetOffBlockGroundState(human, session, "OBT1", "ONE", "EKBI", false))
	require.NotEqual(t, es.GroundStatePush, *read().State)
	require.Len(t, binding.Sent(), 2)
	require.Equal(t, bay, read().Bay)

	for _, tc := range []struct{ bay, expected string }{{"ACTIVE", "TAXI"}, {"PASSIVE_BOTTOM", "PUSH"}} {
		v := read()
		bound, _ := registry.Lookup("EKBI")
		require.NoError(t, s.MoveFrontendStrip(WithWorkflowRevision(human, WorkflowRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}), session, "OBT1", tc.bay, "ONE", "EKBI", "TWR", false, false))
		require.NoError(t, s.SetOffBlockGroundState(human, session, "OBT1", "ONE", "EKBI", true))
		require.NoError(t, s.SetOffBlockGroundState(human, session, "OBT1", "ONE", "EKBI", false))
		require.Equal(t, tc.expected, *read().State)
		v = read()
		clicked := pkg.StripRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}
		require.NoError(t, s.AuthorizeOffBlock(human, session, "OBT1", "ONE", "EKBI", "TWR", clicked))
		require.Error(t, s.AuthorizeOffBlock(human, session, "OBT1", "ONE", "EKBI", "TWR", clicked))
	}
}
