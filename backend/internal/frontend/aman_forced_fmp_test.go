package frontend

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/config"
	"FlightStrips/internal/coordinationrequest"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	"FlightStrips/pkg/events"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

const forcedFMPTestSession int32 = 42

type memoryForcedFMPStore struct {
	grants map[int32]aman.ForcedFMPGrant
}

func (s *memoryForcedFMPStore) LoadForcedFMP(_ context.Context, session int32) (aman.ForcedFMPGrant, bool, error) {
	grant, ok := s.grants[session]
	return grant, ok, nil
}

func (s *memoryForcedFMPStore) SaveForcedFMP(_ context.Context, grant aman.ForcedFMPGrant, _ string, _ []string) error {
	s.grants[grant.SessionID] = grant
	return nil
}

func (s *memoryForcedFMPStore) ClearForcedFMP(_ context.Context, grant aman.ForcedFMPGrant) (bool, error) {
	if current, ok := s.grants[grant.SessionID]; !ok || current != grant {
		return false, nil
	}
	delete(s.grants, grant.SessionID)
	return true, nil
}

func forcedFMPController(id int32, callsign, frequency string) *internalModels.Controller {
	cid := "1234567"
	return &internalModels.Controller{ID: id, Session: forcedFMPTestSession, Callsign: callsign, Position: frequency, Cid: &cid}
}

// newForcedFMPTestHub returns a hub whose controllers list is online and a
// client on the configured frequency of the named test position.
func newForcedFMPTestHub(t *testing.T, callsign string, online *[]*internalModels.Controller) (*Hub, *Client, *recordingAMANCommandService) {
	t.Helper()
	service := &recordingAMANCommandService{}
	hub, client := newAMANCommandTestClient(service, time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	hub.amanRoleForPosition = nil
	hub.airports = loadEKCHSequencingConfig(t)
	hub.amanAuthorityRefresh = newSessionRefreshQueue()
	hub.forcedFMP = newForcedFMPRegistry()
	t.Cleanup(hub.forcedFMP.stopClearRetries)
	hub.forcedFMP.validateGrant = hub.forcedFMPStillValid
	hub.server = &testutil.MockServer{
		SessionRepoVal: &testutil.MockSessionRepository{GetByIDFn: func(_ context.Context, id int32) (*internalModels.Session, error) {
			return &internalModels.Session{ID: id, Airport: "EKCH"}, nil
		}},
		ControllerRepoVal: &testutil.MockControllerRepository{
			ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) { return *online, nil },
		}}
	client.session = forcedFMPTestSession
	client.callsign = callsign
	client.position = sequencingTestFrequency(hub, callsign)
	client.send = make(chan events.OutgoingMessage, 16)
	return hub, client, service
}

func loadEKCHSequencingConfig(t *testing.T) *config.AirportRegistry {
	t.Helper()
	airports, err := config.LoadAirportFiles(config.ProductionAirportCatalog(), []string{"backend/config/airports/ekch.airport.yaml"}, config.AirportLoadOptions{RepositoryRoot: "../../.."})
	require.NoError(t, err)
	return airports
}

func sequencingTestFrequency(hub *Hub, position string) string {
	definition, _ := hub.airports.Lookup("EKCH")
	for _, configured := range definition.Document().Positions {
		if configured.Name == position {
			return configured.Frequency
		}
	}
	return ""
}

func newForcedFMPPeer(hub *Hub, callsign string) *Client {
	_, peer := newAMANCommandTestClient(nil, time.Time{})
	peer.hub = hub
	peer.session = forcedFMPTestSession
	peer.callsign = callsign
	peer.position = sequencingTestFrequency(hub, callsign)
	peer.send = make(chan events.OutgoingMessage, 16)
	return peer
}

func sendForcedFMP(t *testing.T, hub *Hub, client *Client, eventType frontendEvents.EventType) {
	t.Helper()
	payload := `{"type":"` + string(eventType) + `","version":1,"data":{"command_id":"force-1"}}`
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: eventType, Message: []byte(payload)}))
}

func swapAs(t *testing.T, hub *Hub, client *Client) {
	t.Helper()
	payload := `{"type":"aman.swap_flights","version":1,"data":{"command_id":"swap-1","expected_revision":7,"callsign":"flight-1","other_callsign":"flight-2"}}`
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: frontendEvents.AMANSwapFlightsType, Message: []byte(payload)}))
}

func lastRejection(t *testing.T, client *Client) frontendEvents.AMANCommandRejectedEvent {
	t.Helper()
	for {
		select {
		case message := <-client.send:
			if rejection, ok := message.(frontendEvents.AMANCommandRejectedEvent); ok {
				return rejection
			}
		default:
			t.Fatal("expected an AMAN command rejection")
		}
	}
}

func TestForceFMPGivesApproachControllerFMPAuthority(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, client, service := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.amanStateProvider = fixedAMANState{state: sequencingState()}

	swapAs(t, hub, client)
	require.Empty(t, service.operation, "without FMP authority a controller cannot swap flights outside its STAR families")
	require.Equal(t, string(aman.ErrorUnauthorized), lastRejection(t, client).Data.Code)

	sendForcedFMP(t, hub, client, frontendEvents.AMANForceFMPType)
	require.True(t, hub.hasAMANFMPAuthority(client))
	require.Equal(t, []int32{forcedFMPTestSession}, hub.amanAuthorityRefresh.drain())

	swapAs(t, hub, client)
	require.Equal(t, "swap", service.operation)
	require.Equal(t, "EKCH_W_APP", service.auth.Role, "audit keeps the controller's own role")
	require.True(t, service.auth.FMPAuthority)
	require.True(t, service.auth.HasFMPAuthority())
}

func TestForceFMPIsLimitedToApproachAndAreaControllers(t *testing.T) {
	for callsign, allowed := range map[string]bool{"EKCH_W_APP": true, "EKDK_V_CTR": true, "EKCH_A_TWR": false, "EKCH_CL_DEL": false, "EKDK_FMP": false} {
		t.Run(callsign, func(t *testing.T) {
			var online []*internalModels.Controller
			hub, client, _ := newForcedFMPTestHub(t, callsign, &online)
			online = append(online, forcedFMPController(7, callsign, client.position))
			sendForcedFMP(t, hub, client, frontendEvents.AMANForceFMPType)
			_, held, err := hub.forcedFMP.get(context.Background(), forcedFMPTestSession)
			require.NoError(t, err)
			require.Equal(t, allowed, held)
			if !allowed {
				lastRejection(t, client)
			}
		})
	}
}

func TestForceFMPRejectedWhileFMPOnline(t *testing.T) {
	online := []*internalModels.Controller{{Session: forcedFMPTestSession, Callsign: "EKDK_FMP", Position: "131.040"}}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)

	sendForcedFMP(t, hub, client, frontendEvents.AMANForceFMPType)

	require.Equal(t, string(aman.ErrorInvalidTransition), lastRejection(t, client).Data.Code)
	require.False(t, hub.hasAMANFMPAuthority(client))
	hub.sendAMANFMPAuthority(context.Background(), client, nil)
	event := (<-client.send).(frontendEvents.AMANFMPAuthorityEvent)
	require.False(t, event.Data.CanForce)
	require.True(t, event.Data.FMPOnline)
}

func TestForceFMPCanBeTakenOverByAnotherController(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, first, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	second := newForcedFMPPeer(hub, "EKDK_V_CTR")
	online = append(online, forcedFMPController(8, second.callsign, second.position))

	sendForcedFMP(t, hub, first, frontendEvents.AMANForceFMPType)
	require.True(t, hub.hasAMANFMPAuthority(first))
	sendForcedFMP(t, hub, second, frontendEvents.AMANForceFMPType)

	require.False(t, hub.hasAMANFMPAuthority(first), "only one controller holds forced FMP")
	require.True(t, hub.hasAMANFMPAuthority(second))
	require.IsType(t, frontendEvents.AMANForcedFMPResultEvent{}, <-first.send)
	hub.sendAMANFMPAuthority(context.Background(), first, nil)
	holder := (<-first.send).(frontendEvents.AMANFMPAuthorityEvent).Data
	require.Equal(t, "EKDK_V_CTR", *holder.ForcedHolder)
	require.True(t, holder.CanForce, "the previous holder can take it back")
}

func TestForcedFMPReleasedByHolderOnly(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	other := newForcedFMPPeer(hub, "EKCH_O_APP")
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)

	sendForcedFMP(t, hub, other, frontendEvents.AMANReleaseForcedFMPType)
	require.Equal(t, string(aman.ErrorInvalidTransition), lastRejection(t, other).Data.Code)
	require.True(t, hub.hasAMANFMPAuthority(holder))

	sendForcedFMP(t, hub, holder, frontendEvents.AMANReleaseForcedFMPType)
	require.False(t, hub.hasAMANFMPAuthority(holder))
}

func TestForcedFMPEndsWhenFMPLogsOnOrHolderLogsOff(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)

	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	online = append(online, forcedFMPController(8, "EKCH_O_APP", "118.455"))
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.True(t, hub.hasAMANFMPAuthority(holder), "a non-FMP logon keeps the grant")
	online = append(online, forcedFMPController(9, "EKDK_FMP", "131.040"))
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.False(t, hub.hasAMANFMPAuthority(holder), "FMP logon resets forced FMP")

	online = online[:2]
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	online = online[:1]
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.True(t, hub.hasAMANFMPAuthority(holder), "another controller's logoff keeps the grant")
	online = nil
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.False(t, hub.hasAMANFMPAuthority(holder), "holder logoff resets forced FMP")
}

func TestForcedFMPIsTiedToCallsignAndSession(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)

	otherSession := newForcedFMPPeer(hub, "EKCH_W_APP")
	otherSession.session = forcedFMPTestSession + 1
	require.False(t, hub.hasAMANFMPAuthority(otherSession))

	observer := newForcedFMPPeer(hub, "EKCH_W_APP")
	observer.readOnly = true
	require.False(t, hub.hasAMANFMPAuthority(observer))
}

func TestForcedFMPGrantSurvivesRestartThroughStore(t *testing.T) {
	store := &memoryForcedFMPStore{grants: map[int32]aman.ForcedFMPGrant{}}
	// The holder is still logged on, so the stored grant is kept.
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.Contains(t, store.grants, forcedFMPTestSession)

	restarted, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	restarted.SetAMANForcedFMPStore(store)
	require.True(t, restarted.hasAMANFMPAuthority(client))
}

func TestForcedFMPAuthorityReachesCoordinationContext(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)

	auth, err := hub.coordinationContext(holder)
	require.NoError(t, err)
	require.Equal(t, coordinationrequest.CommandContext{
		SessionID: forcedFMPTestSession, Airport: "EKCH", Actor: holder.GetCid(), Role: "EKCH_W_APP",
		Controller: "EKCH_W_APP", ReceivedAt: auth.ReceivedAt, FMPAuthority: true,
	}, auth)
	require.True(t, auth.HasFMPAuthority())
}
