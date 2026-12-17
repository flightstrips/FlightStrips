package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/app"
	"FlightStrips/internal/config"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/services"
	front "FlightStrips/internal/testing/frontend"
	es "FlightStrips/pkg/events/euroscope"
	fe "FlightStrips/pkg/events/frontend"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFirstCenterSyncReleasesWaitingClients(t *testing.T) {
	t.Chdir("../../..")
	t.Setenv("TEST_MODE", "true")
	aircraft, err := filepath.Abs("config/test/ICAO_Aircraft.json")
	require.NoError(t, err)
	t.Setenv("GRPLUGIN_ICAO_AIRCRAFT_JSON", aircraft)
	require.NoError(t, config.InitEKCHTestConfig())
	// Other harness tests run with AMAN disabled. Keep this deployment's
	// capabilities local to this app instead of rebinding the process registry.
	airports, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/ekch.airport.yaml"},
		config.AirportLoadOptions{RepositoryRoot: "..", NavigationAirport: "EKCH", DeploymentServices: map[string]bool{"aman": true}})
	require.NoError(t, err)
	for _, scenario := range []struct {
		name    string
		corrupt bool
	}{
		{name: "before first AMAN state"},
		{name: "corrupt AMAN state", corrupt: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			pool, _ := testdata.SetupTestDB(t)
			_, err := pool.Exec(t.Context(), "INSERT INTO airports (name) VALUES ('EKCH') ON CONFLICT DO NOTHING")
			require.NoError(t, err)
			suite := newAMANSuite()
			defer suite.close()
			suite.config.Airports = airports
			suite.config.EKCH, _ = airports.Lookup("EKCH")
			suite.config.EnableVATSIM = false
			suite.config.AMAN.SourceMode = aman.ObservationSourceEuroScope
			// Keep periodic AMAN reconciliation outside the login window.
			suite.config.AMAN.ReconciliationInterval = time.Hour
			suite.config.AMAN.SurveillanceInterval = time.Hour
			suite.dependencies.DBPool = pool
			suite.dependencies.AuthenticationService = browserIdentity{}
			application, err := app.Build(t.Context(), suite.config, suite.dependencies)
			require.NoError(t, err)
			defer application.Close(context.Background())
			server := httptest.NewServer(application.Handler())
			defer server.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			application.StartWorkers(ctx)

			base := "ws" + strings.TrimPrefix(server.URL, "http")
			login := &es.LoginEvent{Airport: "EKCH", Connection: "LIVE", Callsign: "EKDK_CTR", Position: "136.555", Range: 300}
			var send func(proto.Message, es.EventType) error
			conn, err := connectFixtureControllerProtocol(ctx, base+"/euroscopeEvents", services.TestToken, login,
				nil, nil, uuid.NewString(), nil, func(fn func(proto.Message, es.EventType) error) { send = fn })
			require.NoError(t, err)
			defer conn.Close()

			open := func() *front.Client {
				t.Helper()
				client := front.NewClient(front.Config{ServerURL: base + "/frontEndEvents", Token: services.TestToken})
				require.NoError(t, client.Connect(ctx))
				client.ReadMessages(ctx, nil)
				return client
			}
			wait := func(client *front.Client, kind fe.EventType) []byte {
				t.Helper()
				var data []byte
				require.Eventually(t, func() bool {
					for _, event := range client.GetReceivedMessages() {
						if event.EventType == string(kind) {
							data = event.Data
							return true
						}
					}
					return false
				}, 5*time.Second, 10*time.Millisecond, "waiting for %s", kind)
				return data
			}
			first := open()
			defer func() {
				if first != nil {
					first.Close()
				}
			}()
			second := open()
			defer second.Close()
			wait(first, fe.Disconnect)
			wait(second, fe.Disconnect)

			var session int32
			require.NoError(t, pool.QueryRow(ctx, "SELECT id FROM sessions WHERE airport='EKCH' AND name='LIVE'").Scan(&session))
			// The AMAN worker also reconciles once at startup. Establish the
			// intended state for this session just before its first snapshot.
			if scenario.corrupt {
				_, err = pool.Exec(ctx, `INSERT INTO aman_session_states(session_id,airport,revision,payload)
					VALUES ($1,'EKCH',1,'{}') ON CONFLICT (session_id,airport)
					DO UPDATE SET payload=EXCLUDED.payload`, session)
				require.NoError(t, err)
			} else {
				var exists bool
				require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (
					SELECT 1 FROM aman_session_states WHERE session_id=$1 AND airport='EKCH'
				)`, session).Scan(&exists))
				require.False(t, exists, "the first snapshot must precede AMAN state creation")
			}
			// One tracked arrival exercises the AMAN holding-clearance batch.
			require.NoError(t, send(&es.SyncEvent{
				Controllers: []*es.Controller{{Callsign: login.Callsign, Position: login.Position}},
				Strips: []*es.Strip{{
					Callsign: "SAS123", Origin: "ENGM", Destination: "EKCH", AircraftType: "A320",
					TrackingController: login.Callsign, HasFp: true, Position: &es.Position{Lat: 56, Lon: 12, Altitude: 9000},
				}},
			}, es.Sync))

			assertReady := func(client *front.Client) {
				t.Helper()
				var initial fe.InitialEvent
				require.NoError(t, json.Unmarshal(wait(client, fe.Initial), &initial))
				require.Equal(t, session, initial.SessionID)
				require.Equal(t, login.Callsign, initial.MasterCallsign)
				require.Equal(t, login.Callsign, initial.Callsign)
				require.True(t, initial.OwnPluginReady)
				require.False(t, initial.ReadOnly)
				require.False(t, initial.Observer)
				require.Len(t, initial.Strips, 1)
				require.Equal(t, "SAS123", initial.Strips[0].Callsign)
			}
			assertReady(first)
			assertReady(second)
			err = first.Close()
			first = nil
			require.NoError(t, err)
			reconnected := open()
			defer reconnected.Close()
			assertReady(reconnected)
		})
	}
}
