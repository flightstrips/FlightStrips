package frontend

import (
	"context"
	"testing"

	"FlightStrips/internal/aman"
	internalModels "FlightStrips/internal/models"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

type fixedAMANState struct{ state frontendEvents.AMANState }

func (s fixedAMANState) CurrentAMANState(context.Context, string) (frontendEvents.AMANStateEvent, error) {
	return frontendEvents.AMANStateEvent{Version: frontendEvents.AMANWireVersion, Data: s.state}, nil
}

func stringRef(value string) *string { return &value }

func sequencingState() frontendEvents.AMANState {
	flight := func(callsign, family string) frontendEvents.AMANFlight {
		return frontendEvents.AMANFlight{Callsign: callsign, STARFamily: stringRef(family)}
	}
	return frontendEvents.AMANState{
		Airport: "EKCH", Revision: 7,
		Flights: []frontendEvents.AMANFlight{flight("SAS1", "TUDLO"), flight("SAS2", "TUDLO"), flight("SAS3", "MONAK"), flight("SAS4", "TESPI")},
		TimelineConfig: &frontendEvents.AMANTimelineConfig{Mappings: []frontendEvents.AMANTimelineMapping{
			{ID: 1, Left: stringRef("TUDLO"), Right: stringRef("MONAK")},
			{ID: 2, Left: stringRef("TESPI"), Right: stringRef("TIDVU")},
			{ID: 3, Left: stringRef("ERNOV"), Right: nil},
		}},
	}
}

func newSequencingTestHub(t *testing.T, callsign string, online []*internalModels.Controller) (*Hub, *Client, *recordingAMANCommandService) {
	t.Helper()
	hub, client, service := newForcedFMPTestHub(t, callsign, &online)
	hub.amanStateProvider = fixedAMANState{state: sequencingState()}
	return hub, client, service
}

func sendSequence(t *testing.T, hub *Hub, client *Client, eventType frontendEvents.EventType, data string) {
	t.Helper()
	payload := `{"type":"` + string(eventType) + `","version":1,"data":{"command_id":"seq-1","expected_revision":7,` + data + `}}`
	require.NoError(t, hub.handlers.Handle(context.Background(), client, Message{Type: eventType, Message: []byte(payload)}))
}

func TestControllerSequencingFamiliesFollowAirportConfig(t *testing.T) {
	hub := &Hub{airports: loadEKCHSequencingConfig(t)}
	available := map[string]bool{"TUDLO": true, "MONAK": true, "TESPI": true, "TIDVU": true, "ERNOV": true}
	all := map[string]bool{"EKDK_B_CTR": true, "EKDK_D_CTR": true, "EKDK_E_CTR": true, "EKDK_I_CTR": true}
	tests := []struct {
		position string
		online   map[string]bool
		want     []string
	}{
		{"EKDK_D_CTR", all, []string{"TUDLO"}},
		{"EKDK_D_CTR", map[string]bool{}, []string{"MONAK", "TESPI", "TUDLO"}},
		{"EKCH_W_APP", map[string]bool{}, []string{"ERNOV", "TESPI", "TUDLO"}},
		{"EKDK_UC_CTR", map[string]bool{}, []string{"MONAK", "TESPI", "TUDLO"}},
		{"EKCH_A_TWR", map[string]bool{}, nil},
	}
	for _, test := range tests {
		identity := clientIdentity{airport: "EKCH", position: sequencingTestFrequency(hub, test.position)}
		require.ElementsMatch(t, test.want, hub.controllerSequencingFamilies(identity, test.online, available), test.position)
	}
}

func TestControllerCanSwapFlightsOnOwnSTARFamily(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKDK_D_CTR", []*internalModels.Controller{
		{Callsign: "EKDK_B_CTR", Position: "119.555"}, {Callsign: "EKDK_E_CTR", Position: "123.730"}, {Callsign: "EKDK_I_CTR", Position: "121.380"},
	})

	sendSequence(t, hub, client, frontendEvents.AMANSwapFlightsType, `"callsign":"SAS1","other_callsign":"SAS2"`)

	require.Equal(t, "swap", service.operation)
	require.Equal(t, "EKDK_D_CTR", service.auth.Role)
	require.True(t, service.auth.ControllerSequencing)
	require.False(t, service.auth.HasFMPAuthority(), "sequencing never grants FMP authority")
}

func TestControllerCannotSequenceOtherSTARFamilies(t *testing.T) {
	online := []*internalModels.Controller{{Callsign: "EKDK_B_CTR", Position: "119.555"}, {Callsign: "EKDK_E_CTR", Position: "123.730"}, {Callsign: "EKDK_I_CTR", Position: "121.380"}}
	tests := []struct {
		name string
		kind frontendEvents.EventType
		data string
	}{
		{"swap with another family", frontendEvents.AMANSwapFlightsType, `"callsign":"SAS1","other_callsign":"SAS3"`},
		{"move behind another family", frontendEvents.AMANMoveFlightType, `"callsign":"SAS1","runway_group_id":"ARRIVAL-22L","after_callsign":"SAS4"`},
		{"later target outside family", frontendEvents.AMANMoveFlightType, `"callsign":"SAS1","runway_group_id":"ARRIVAL-22L","after_callsign":"SAS2","additional_moves":[{"callsign":"SAS3","before_callsign":"SAS2"}]`},
		{"later anchor outside family", frontendEvents.AMANMoveFlightType, `"callsign":"SAS1","runway_group_id":"ARRIVAL-22L","after_callsign":"SAS2","additional_moves":[{"callsign":"SAS2","before_callsign":"SAS4"}]`},
		{"lock another family", frontendEvents.AMANLockFlightType, `"callsign":"SAS3"`},
		{"insert onto another family", frontendEvents.AMANInsertFlightAfterType, `"callsign":"SAS1","after_callsign":"SAS2","star_family":"MONAK"`},
		{"unknown flight", frontendEvents.AMANUnlockFlightType, `"callsign":"NOPE"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			hub, client, service := newSequencingTestHub(t, "EKDK_D_CTR", online)
			sendSequence(t, hub, client, test.kind, test.data)
			require.Empty(t, service.operation)
			rejection := lastRejection(t, client)
			require.Equal(t, string(aman.ErrorUnauthorized), rejection.Data.Code)
			require.Contains(t, rejection.Data.Message, "TUDLO")
		})
	}
}

func TestControllerSequencingAllowsOrderCommandsOnly(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKDK_D_CTR", nil)

	for kind, data := range map[frontendEvents.EventType]string{
		frontendEvents.AMANMoveFlightType:        `"callsign":"SAS1","runway_group_id":"ARRIVAL-22L","before_callsign":"SAS2"`,
		frontendEvents.AMANInsertFlightAfterType: `"callsign":"SAS1","after_callsign":"SAS2"`,
		frontendEvents.AMANPlaceFlightAtTimeType: `"callsign":"SAS1","runway_group_id":"ARRIVAL-22L","slot_time":"2026-11-23T12:30:00Z","allow_gap":true`,
		frontendEvents.AMANLockFlightType:        `"callsign":"SAS1"`,
		frontendEvents.AMANUnlockFlightType:      `"callsign":"SAS1"`,
	} {
		service.operation = ""
		sendSequence(t, hub, client, kind, data)
		require.NotEmpty(t, service.operation, kind)
	}

	service.operation = ""
	sendSequence(t, hub, client, frontendEvents.AMANExpediteFlightType, `"callsign":"SAS1"`)
	require.Empty(t, service.operation, "expedite stays FMP-only")
	require.Equal(t, string(aman.ErrorUnauthorized), lastRejection(t, client).Data.Code)
}

func TestControllerWithoutSTARFamiliesCannotSequence(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKCH_A_TWR", nil)

	sendSequence(t, hub, client, frontendEvents.AMANSwapFlightsType, `"callsign":"SAS1","other_callsign":"SAS2"`)

	require.Empty(t, service.operation)
	require.Contains(t, lastRejection(t, client).Data.Message, "FMP authority is required")
}

func TestControllerSequencingRejectsObservers(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKDK_D_CTR", nil)
	client.readOnly = true

	sendSequence(t, hub, client, frontendEvents.AMANSwapFlightsType, `"callsign":"SAS1","other_callsign":"SAS2"`)

	require.Empty(t, service.operation)
}

func TestFMPSequencesAnyFamily(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKDK_FMP", nil)

	sendSequence(t, hub, client, frontendEvents.AMANSwapFlightsType, `"callsign":"SAS1","other_callsign":"SAS3"`)

	require.Equal(t, "swap", service.operation)
	require.False(t, service.auth.ControllerSequencing)
}

func TestControllerSequencingUsesFrequencyForActorAndNeighbor(t *testing.T) {
	neighbors := []*internalModels.Controller{{Callsign: "ALTERNATE_CTR", Position: "133.155"}}
	hub, client, service := newSequencingTestHub(t, "EKDK_E_CTR", neighbors)
	// The actor's callsign suggests FMP. Its configured frequency is sector E.
	client.callsign = "EKDK_FMP"
	require.False(t, hub.hasAMANFMPAuthority(client))
	online, err := hub.amanOnlinePositions(context.Background(), client.session, client.airport)
	require.NoError(t, err)
	authority := hub.amanFMPAuthorityEvent(client, amanFMPAuthoritySnapshot{online: online, grantKnown: true}, availableSTARFamilies(sequencingState()))
	require.Equal(t, []string{"TESPI"}, authority.Data.ControllerSequencingFamilies)
	sendSequence(t, hub, client, frontendEvents.AMANLockFlightType, `"callsign":"SAS1"`)
	require.Empty(t, service.operation, "a staffed D retains TUDLO")
	require.Equal(t, string(aman.ErrorUnauthorized), lastRejection(t, client).Data.Code)

	neighbors[0].Observer = true
	sendSequence(t, hub, client, frontendEvents.AMANLockFlightType, `"callsign":"SAS1"`)
	require.Equal(t, "EKDK_E_CTR", service.auth.Role)
	require.True(t, service.auth.ControllerSequencing)

	client.position = "122.800"
	service.operation = ""
	sendSequence(t, hub, client, frontendEvents.AMANLockFlightType, `"callsign":"SAS1"`)
	require.Empty(t, service.operation, "an unconfigured frequency cannot inherit callsign authority")
	require.Equal(t, string(aman.ErrorUnauthorized), lastRejection(t, client).Data.Code)
}

func TestControllerSequencingRejectsRevisionDifferentFromAuthorizationSnapshot(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKDK_D_CTR", nil)
	state := sequencingState()
	state.Revision = 6
	hub.amanStateProvider = fixedAMANState{state: state}

	sendSequence(t, hub, client, frontendEvents.AMANLockFlightType, `"callsign":"SAS1"`)

	require.Empty(t, service.operation)
	require.Equal(t, string(aman.ErrorRevisionConflict), lastRejection(t, client).Data.Code)
}

func TestAMANStatePublicationRefreshesChangedTimelineFamilies(t *testing.T) {
	hub, client, _ := newSequencingTestHub(t, "EKDK_D_CTR", nil)
	hub.send = make(chan internalMessage, 1)
	hub.clients = map[*Client]bool{client: true}
	state := sequencingState()
	state.TimelineConfig = &frontendEvents.AMANTimelineConfig{Mappings: []frontendEvents.AMANTimelineMapping{
		{ID: 1, Left: stringRef("TUDLO")},
	}}
	hub.amanStateProvider = fixedAMANState{state: state}

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		hub.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})
	hub.PublishAMANStateEvent(frontendEvents.AMANStateEvent{Data: state}, forcedFMPTestSession)
	require.IsType(t, frontendEvents.AMANStateEvent{}, waitForOutgoingMessage(t, client.send))
	event, ok := waitForOutgoingMessage(t, client.send).(frontendEvents.AMANFMPAuthorityEvent)
	require.True(t, ok)
	require.Equal(t, []string{"TUDLO"}, event.Data.ControllerSequencingFamilies)
}
