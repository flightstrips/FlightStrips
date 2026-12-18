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
	"FlightStrips/internal/vatsim"
	es "FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRegionalRADISPersistsATDAndManualAdmissionWithRealDefinitions(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	definitions, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/ekbi.airport.yaml", "backend/config/airports/ekyt.airport.yaml"}, config.AirportLoadOptions{RepositoryRoot: "..", LookupEnv: func(string) (string, bool) { return "backend/config/test/ICAO_Aircraft.json", true }})
	require.NoError(t, err)
	workflows, err := airportworkflow.NewRegistry(definitions, airportworkflow.RADISDescriptor())
	require.NoError(t, err)
	repo := postgres.NewStripRepository(pool)
	sessions := postgres.NewSessionRepository(pool)
	commander := &testutil.MockEuroscopeHub{}
	newService := func() *StripService {
		return NewStripService(repo, WithAirportWorkflows(workflows), WithSessionReader(sessions), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(commander))
	}
	s := newService()
	now := time.Now().UTC().Add(time.Second)
	for _, airport := range []string{"EKBI", "EKYT"} {
		t.Run(airport, func(t *testing.T) {
			require.NoError(t, q.InsertAirport(ctx, airport))
			session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: airport, Name: "LIVE"})
			require.NoError(t, err)
			definition, _ := definitions.Lookup(airport)
			geo := definition.Document().Geography
			binding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "OWN"}
			own, err := shared.WithHumanCommand(ctx, binding)
			require.NoError(t, err)
			source := vatsim.NewSyntheticSource()
			s.SetConnectedFlightSource(source, time.Minute, func() time.Time { return now })
			unassociated := es.Strip{Callsign: "NOFP", Origin: airport, Destination: "EGLL", Runway: geo.Runways[0], Position: &es.Position{Lat: geo.Latitude, Lon: geo.Longitude}}
			commandsBefore := len(commander.ClearedAltitudes)
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", unassociated, airport))
			require.Len(t, commander.ClearedAltitudes, commandsBefore, "no automatic ES amendment without a flight plan")
			unassociated.HasFp = true
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", unassociated, airport))
			associated, err := repo.GetByCallsign(ctx, session, "NOFP")
			require.NoError(t, err)
			require.Zero(t, valueInt32(associated.ClearedAltitude), "the initial level waits for the ATC clearance")
			require.Len(t, commander.ClearedAltitudes, commandsBefore, "no initial level is written to EuroScope before CLD")
			cldRevision := pkg.StripRevision{StripID: associated.ID, Version: associated.Version, Definition: definition.Revision()}
			cldBinding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "OWN"}
			cld, err := shared.WithHumanCommand(ctx, cldBinding)
			require.NoError(t, err)
			require.NoError(t, s.AnnotateStrip(cld, session, "NOFP", "OWN", airport, "", cldRevision, airportworkflow.StripAnnotation{Field: "cld", Enabled: true}))
			require.Equal(t, []es.OutgoingMessage{es.ClearedFlagEvent{Callsign: "NOFP", Cleared: true}, es.ClearedAltitudeEvent{Callsign: "NOFP", Altitude: int32(geo.InitialCFLFT[unassociated.Runway])}}, cldBinding.Sent(), "CLD writes the runway's initial level")
			vfr := unassociated
			vfr.Callsign, vfr.Destination, vfr.FlightRules = "CIRCUIT", airport, "V"
			commandsBefore = len(commander.ClearedAltitudes)
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", vfr, airport))
			require.Len(t, commander.ClearedAltitudes, commandsBefore, "local VFR circuit must not receive an IFR FL60/FL120 clearance")
			legacyVFR := vfr
			legacyVFR.Callsign, legacyVFR.HasFp = "LEGACYVFR", false
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", legacyVFR, airport))
			legacyVFR.HasFp, legacyVFR.FlightRules = true, ""
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", legacyVFR, airport))
			storedVFR, err := repo.GetByCallsign(ctx, session, legacyVFR.Callsign)
			require.NoError(t, err)
			require.Equal(t, "V", storedVFR.FlightRules)
			require.Zero(t, valueInt32(storedVFR.ClearedAltitude))
			require.Len(t, commander.ClearedAltitudes, commandsBefore, "omitted flight rules must preserve the stored VFR classification")
			delayedRunway := unassociated
			delayedRunway.Callsign, delayedRunway.Runway, delayedRunway.FlightRules = "LATERWY", "", "I"
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", delayedRunway, airport))
			withoutRunway, err := repo.GetByCallsign(ctx, session, delayedRunway.Callsign)
			require.NoError(t, err)
			require.True(t, withoutRunway.HasFP)
			require.Zero(t, valueInt32(withoutRunway.ClearedAltitude))
			require.Len(t, commander.ClearedAltitudes, commandsBefore)
			delayedRunway.Runway = geo.Runways[0]
			require.NoError(t, s.SyncStrip(ctx, session, "MASTER", delayedRunway, airport))
			withRunway, err := repo.GetByCallsign(ctx, session, delayedRunway.Callsign)
			require.NoError(t, err)
			require.Zero(t, valueInt32(withRunway.ClearedAltitude))
			require.Len(t, commander.ClearedAltitudes, commandsBefore, "a newly known runway does not write the initial level before CLD")
			for _, departure := range []bool{true, false} {
				callsign, origin, destination := "ARR1", "EGLL", airport
				if departure {
					callsign, origin, destination = "DEP1", airport, "EGLL"
				}
				read := func() *models.Strip {
					v, err := repo.GetByCallsign(ctx, session, callsign)
					require.NoError(t, err)
					return v
				}
				event := es.Strip{Callsign: callsign, Origin: origin, Destination: destination, Runway: geo.Runways[0], HasFp: true, Position: &es.Position{Lat: geo.Latitude, Lon: geo.Longitude, Altitude: int32(geo.ElevationFT) + 499}}
				if !departure {
					event.ClearedAltitude = 9000
					admitted, err := s.SyncStripAdmission(ctx, session, "MASTER", event, airport)
					require.NoError(t, err)
					require.False(t, admitted, "arrivals below the 3500 ft admission floor stay off the board")
					// Admission at the floor must not stamp an arrival as departed.
					event.Position.Altitude = 3500
				}
				require.NoError(t, s.SyncStrip(ctx, session, "MASTER", event, airport))
				if departure {
					require.Zero(t, valueInt32(read().ClearedAltitude), "an uncleared departure has no initial level")
					require.Len(t, commander.ClearedAltitudes, commandsBefore)
				}
				require.Empty(t, read().BoardState.Annotations.ATD)
				if departure {
					taxiing := read()
					moveBinding := &testutil.MockCommandBinding{SessionID: session, CIDValue: "OWN"}
					moveCommand, err := shared.WithHumanCommand(ctx, moveBinding)
					require.NoError(t, err)
					moveCtx := WithWorkflowRevision(moveCommand, WorkflowRevision{StripID: taxiing.ID, Version: taxiing.Version, Definition: definition.Revision()})
					require.NoError(t, s.MoveFrontendStrip(moveCtx, session, callsign, "ACTIVE", "OWN", airport, "TWR", false, false))
					require.Len(t, moveBinding.Sent(), 1)
					taxiing = read()
					taxiRevision := pkg.StripRevision{StripID: taxiing.ID, Version: taxiing.Version, Definition: definition.Revision()}
					require.NoError(t, s.AnnotateStrip(own, session, callsign, "OWN", airport, "", taxiRevision, airportworkflow.StripAnnotation{Field: "taxi", Value: "K/N"}))
					require.Equal(t, "K/N", read().BoardState.Annotations.Taxi)
				}
				require.NoError(t, s.UpdateAircraftPosition(ctx, session, callsign, geo.Latitude, geo.Longitude, int32(geo.ElevationFT)+500, airport))
				require.Empty(t, read().BoardState.Annotations.Taxi, "the taxi routing clears once airborne")
				// Only the departure is stamped: the arrival is airborne before it reaches the board.
				stamp := ""
				if departure {
					stamp = now.Format("1504")
				}
				require.Equal(t, stamp, read().BoardState.Annotations.ATD)
				require.Nil(t, read().BoardState.Annotations.ATA)
				now = now.Add(time.Minute)
				require.NoError(t, s.UpdateAircraftPosition(ctx, session, callsign, 0, 0, 40000, airport))
				require.Equal(t, stamp, read().BoardState.Annotations.ATD, "the first timestamp stays frozen")
				require.Nil(t, read().BoardState.RemovedAt)
				current := read()
				revision := pkg.StripRevision{StripID: current.ID, Version: current.Version, Definition: definition.Revision()}
				require.NoError(t, s.AnnotateStrip(own, session, callsign, "OWN", airport, "", revision, airportworkflow.StripAnnotation{Field: "atd", Value: ""}))
				restarted := newService()
				restarted.SetConnectedFlightSource(source, time.Minute, func() time.Time { return now })
				require.NoError(t, restarted.UpdateAircraftPosition(ctx, session, callsign, geo.Latitude, geo.Longitude, 1000, airport))
				require.Empty(t, read().BoardState.Annotations.ATD)
				require.True(t, read().BoardState.ATDManual)
				// FIND also pins a previously automatic, already-associated strip.
				source.Upsert(vatsim.Flight{Callsign: callsign, CID: "123", State: vatsim.FlightStateOnline, LogonTime: now, FlightPlan: vatsim.FlightPlan{Origin: origin, Destination: destination, Revision: 1}})
				s.SetConnectedFlightSource(source, time.Hour, func() time.Time { return now })
				flights, err := s.FindConnectedFlights(own, session, "OWN", airport, definition.Revision(), callsign)
				require.NoError(t, err)
				require.Len(t, flights, 1)
				require.NoError(t, s.AdmitConnectedFlight(own, session, "OWN", airport, definition.Revision(), flights[0]))
				require.True(t, read().BoardState.ManualAdmission)
				require.True(t, read().BoardState.ATDManual)
				require.NoError(t, s.DeleteStrip(ctx, session, callsign))
				require.Nil(t, read().BoardState.RemovedAt, "FIND strip survives aircraft disconnect")
			}
			delay, override, err := s.AircraftDisconnectDelay(ctx, session)
			require.NoError(t, err)
			require.True(t, override)
			require.Equal(t, time.Minute, delay)
			require.Empty(t, binding.Sent(), "paper annotations and FIND do not issue ES commands")
			// CDM follows the deployment switch (off here) and only exchanges AOBT and CTOT with vIFF.
			require.False(t, definition.ServiceEnabled("cdm"))
			require.Equal(t, "ctot_only", definition.DomainConfig().Cdm.Viff)
		})
	}
}
