package euroscope

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	es "FlightStrips/pkg/events/euroscope"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestSessionElectionUsesBoundAirportPreemptionPolicy(t *testing.T) {
	data, err := os.ReadFile("../../config/airports/ekch.airport.yaml")
	require.NoError(t, err)
	definitions := func(preempt bool) *config.AirportDefinition {
		text := string(data)
		if !preempt {
			text = strings.Replace(text, "preempt_higher_priority: true", "preempt_higher_priority: false", 1)
		}
		registry, err := config.NewAirportRegistry(config.ProductionAirportCatalog(), []config.AirportInput{{Source: "preemption-fixture", Reader: strings.NewReader(text)}})
		require.NoError(t, err)
		definition, ok := registry.Lookup("EKCH")
		require.True(t, ok)
		return definition
	}
	retain, preempt := definitions(false), definitions(true)
	hub := &Hub{}
	towerA, fmpA := masterTestClient(1, "EKCH_A_TWR", "tower-a"), masterTestClient(1, "EKDK_FMP", "fmp-a")
	towerB, fmpB := masterTestClient(2, "EKCH_A_TWR", "tower-b"), masterTestClient(2, "EKDK_FMP", "fmp-b")
	towerA.definition = retain
	fmpA.definition = retain
	towerB.definition = preempt
	fmpB.definition = preempt
	hub.setMasterClient(towerA)
	hub.setMasterClient(towerB)
	require.False(t, hub.promoteMasterIfPreferred(fmpA, true))
	require.True(t, hub.promoteMasterIfPreferred(fmpB, true))
	require.Same(t, towerA, hub.getMasterClient(1))
	require.Same(t, fmpB, hub.getMasterClient(2))
	require.Equal(t, uint64(1), hub.election(1).epoch.Load())
	require.Equal(t, uint64(2), hub.election(2).epoch.Load())
}

func TestSwedishControllersReceiveEKCHGainLossWithoutMasterEligibility(t *testing.T) {
	const session = int32(42)
	backendWorkflowFixture()
	hub := membershipTestHub()
	hub.airports = backendFixtureDefinitions
	workflows, err := airportworkflow.NewRegistry(hub.airports, airportworkflow.EKCHDescriptor())
	require.NoError(t, err)
	hub.workflows = workflows
	hub.server = &testutil.MockServer{
		ControllerRepoVal: &coverageControllerRepo{},
		FrontendHubVal:    &presenceFrontend{},
		StripRepoVal:      &testutil.MockStripRepository{ListFn: func(context.Context, int32) ([]*models.Strip, error) { return nil, nil }},
		GetOrCreateSessionFn: func(airport, environment string) (shared.Session, error) {
			return shared.Session{Id: session, Airport: airport, Name: environment}, nil
		},
	}
	hub.amanGainLoss = &gainLossProviderStub{event: es.AMANGainLossEvent{Airport: "EKCH", Revision: 7}}
	hub.send = make(chan internalMessage, 4)
	go hub.Run(t.Context())

	join := func(cid, callsign, frequency string) (*Client, *Client) {
		t.Helper()
		root := membershipTestRoot(hub, cid, callsign)
		t.Cleanup(func() { _ = root.Close() })
		root.transport.evidence = es.ControlEvent{Environment: "LIVE", Callsign: callsign, PrimaryFrequency: frequency}
		member, err := hub.JoinMembership(root, "EKCH")
		require.NoError(t, err)
		return root, member
	}
	waitFor := func(root *Client, match func(*es.Envelope) bool) {
		t.Helper()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			select {
			case message := <-root.send:
				wire, err := message.Marshal()
				require.NoError(t, err)
				var envelope es.Envelope
				require.NoError(t, proto.Unmarshal(wire, &envelope))
				if match(&envelope) {
					return
				}
			case <-timer.C:
				t.Fatalf("timed out waiting for %s", root.transport.instance)
			}
		}
	}

	approach, _ := join("123", "ESMS_APP", "134.980")
	center, _ := join("456", "ESMM_2_CTR", "127.755")
	for _, root := range []*Client{approach, center} {
		waitFor(root, func(event *es.Envelope) bool {
			return event.GetAmanGainLoss().GetRevision() == 7 && event.GetContext().GetSessionId() == session
		})
		waitFor(root, func(event *es.Envelope) bool {
			if role := event.GetSessionInfo(); role != nil {
				require.Equal(t, es.SessionInfoSlave, role.GetRole())
				return true
			}
			return false
		})
	}
	require.Nil(t, hub.getMasterClient(session), "excluded positions cannot master an otherwise empty session")

	tower, towerMember := join("789", "EKCH_D_TWR", "119.355")
	waitFor(tower, func(event *es.Envelope) bool {
		return event.GetSessionInfo().GetRole() == es.SessionInfoMaster
	})
	require.Same(t, towerMember, hub.getMasterClient(session))
	hub.RemoveMembership(towerMember, "test master disconnected")
	require.Nil(t, hub.getMasterClient(session), "excluded positions cannot take over from a departing master")

	hub.PublishAMANGainLoss(es.AMANGainLossEvent{Airport: "EKCH", Revision: 8}, session)
	for _, root := range []*Client{approach, center} {
		waitFor(root, func(event *es.Envelope) bool {
			return event.GetAmanGainLoss().GetRevision() == 8 && event.GetContext().GetSessionId() == session
		})
	}
}
