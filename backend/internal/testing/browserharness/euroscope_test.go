package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	es "FlightStrips/pkg/events/euroscope"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestFixtureControllerUsesIssuedTransportAndMembership(t *testing.T) {
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		read := func() (*es.Envelope, error) {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return nil, err
			}
			var envelope es.Envelope
			err = proto.Unmarshal(data, &envelope)
			return &envelope, err
		}
		send := func(scope *es.MembershipContext, event es.OutgoingMessage) error {
			data, err := es.NewScopedMessage(scope, event).Marshal()
			if err != nil {
				return err
			}
			return conn.WriteMessage(websocket.BinaryMessage, data)
		}
		token, err := read()
		if err != nil {
			result <- err
			return
		}
		if token.GetToken() == nil || token.GetToken().InstanceId == "" {
			result <- fmt.Errorf("missing plugin instance ID")
			return
		}
		transport := &es.MembershipContext{InstanceId: token.GetToken().InstanceId, TransportGeneration: 123}
		if err = send(transport, es.ControlEvent{}); err != nil {
			result <- err
			return
		}
		control, err := read()
		if err != nil {
			result <- err
			return
		}
		if !proto.Equal(transport, control.Context) || control.GetControl() == nil || control.GetControl().RelevantAirport != "EKCH" {
			result <- fmt.Errorf("invalid physical control evidence")
			return
		}
		member := &es.MembershipContext{InstanceId: transport.InstanceId, TransportGeneration: 123, MembershipId: "issued-member", SessionId: 42, Airport: "EKCH", Environment: "LIVE", Generation: 9, MasterEpoch: 17}
		if err = send(member, es.SessionInfoEvent{Role: es.SessionInfoMaster}); err != nil {
			result <- err
			return
		}
		snapshot, err := read()
		if err != nil {
			result <- err
			return
		}
		if snapshot.GetSync() == nil || !proto.Equal(member, snapshot.Context) {
			result <- fmt.Errorf("snapshot did not retain assigned membership and master epoch")
			return
		}
		result <- nil
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn, err := connectFixtureController(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), "fixture-token", &es.LoginEvent{Airport: "EKCH", Connection: "LIVE", Position: "118.105", Callsign: "EKCH_A_TWR"}, &es.SyncEvent{}, nil)
	require.NoError(t, err)
	defer conn.Close()
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestFixtureControllerRefreshesTransportControlAfterMembershipAdmission(t *testing.T) {
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			result <- err
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(13 * time.Second))
		read := func() (*es.Envelope, error) {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return nil, err
			}
			var e es.Envelope
			err = proto.Unmarshal(data, &e)
			return &e, err
		}
		send := func(scope *es.MembershipContext, event es.OutgoingMessage) error {
			data, err := es.NewScopedMessage(scope, event).Marshal()
			if err != nil {
				return err
			}
			return conn.WriteMessage(websocket.BinaryMessage, data)
		}
		token, err := read()
		if err != nil {
			result <- err
			return
		}
		transport := &es.MembershipContext{InstanceId: token.GetToken().InstanceId, TransportGeneration: 123}
		if err = send(transport, es.ControlEvent{}); err != nil {
			result <- err
			return
		}
		first, err := read()
		if err != nil {
			result <- err
			return
		}
		if first.GetControl() == nil || !proto.Equal(transport, first.Context) {
			result <- fmt.Errorf("initial control is not transport scoped")
			return
		}
		member := &es.MembershipContext{InstanceId: transport.InstanceId, TransportGeneration: 123, MembershipId: "issued-member", SessionId: 42, Airport: "EKCH", Environment: "LIVE", Generation: 9, MasterEpoch: 17}
		if err = send(member, es.SessionInfoEvent{Role: es.SessionInfoSlave}); err != nil {
			result <- err
			return
		}
		updated, err := read()
		if err != nil {
			result <- err
			return
		}
		replayed, err := read()
		if err != nil {
			result <- err
			return
		}
		heartbeat, err := read()
		if err != nil {
			result <- err
			return
		}
		initial := first.GetControl().GetVisibleStaffing()
		latest := updated.GetControl().GetVisibleStaffing()
		stale := replayed.GetControl().GetVisibleStaffing()
		refreshed := heartbeat.GetControl().GetVisibleStaffing()
		if initial.GetRevision() == 0 || latest.GetRevision() <= initial.GetRevision() ||
			stale.GetRevision() != initial.GetRevision() || refreshed.GetRevision() <= latest.GetRevision() {
			result <- fmt.Errorf("unexpected roster revisions: initial=%d updated=%d replay=%d heartbeat=%d",
				initial.GetRevision(), latest.GetRevision(), stale.GetRevision(), refreshed.GetRevision())
			return
		}
		if len(latest.GetControllers()) != 2 || len(stale.GetControllers()) != 1 {
			result <- fmt.Errorf("fixture did not send the updated and stale rosters")
			return
		}
		latest.Revision = 0
		refreshed.Revision = 0
		if !proto.Equal(transport, heartbeat.Context) || !proto.Equal(updated.GetControl(), heartbeat.GetControl()) {
			result <- fmt.Errorf("heartbeat did not retain the updated roster and transport context: %v", heartbeat)
			return
		}
		result <- nil
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var send func(proto.Message, es.EventType) error
	conn, err := connectFixtureControllerProtocol(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), "fixture-token",
		&es.LoginEvent{Airport: "EKCH", Connection: "LIVE", Position: "118.105", Callsign: "EKCH_A_TWR"}, nil, nil,
		"fixture-instance", nil, func(fn func(proto.Message, es.EventType) error) { send = fn })
	require.NoError(t, err)
	defer conn.Close()

	self := &es.VisibleController{Callsign: "EKCH_A_TWR", PrimaryFrequency: "118.105"}
	peer := &es.VisibleController{Callsign: "EKCH_APP", PrimaryFrequency: "119.800"}
	report := &es.ControlEvent{Environment: "LIVE", Callsign: self.Callsign, PrimaryFrequency: self.PrimaryFrequency, RelevantAirport: "EKCH",
		VisibleStaffing: &es.VisibleStaffing{Complete: true, Controllers: []*es.VisibleController{self, peer}}}
	require.NoError(t, send(report, es.Control))
	stale := proto.Clone(report).(*es.ControlEvent)
	stale.VisibleStaffing = &es.VisibleStaffing{Complete: true, Revision: 1, ObservationAgeMs: time.Minute.Milliseconds(), Controllers: []*es.VisibleController{self}}
	require.NoError(t, send(stale, es.Control))
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
