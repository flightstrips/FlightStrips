package frontend

import (
	"FlightStrips/internal/aman"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	fe "FlightStrips/pkg/events/frontend"
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
)

type recordingDefinitionHub struct{ *testutil.MockEuroscopeHub }

func (*recordingDefinitionHub) RecordingBoardDefinition(int32, string, string) (fe.BoardDefinition, error) {
	return fe.BoardDefinition{DefinitionRevision: "recorded", View: "ekch", Actions: []string{}, TransitionAltitudeFT: 5000}, nil
}

func recordingSnapshotHub(t *testing.T, provider AMANStateProvider, weather *fe.AtisUpdateEvent) *Hub {
	t.Helper()
	return &Hub{
		amanStateProvider: provider,
		server:            &testutil.MockServer{EuroscopeHubVal: &recordingDefinitionHub{&testutil.MockEuroscopeHub{}}},
		snapshotBuilder: NewSnapshotBuilder(SnapshotBuilderDependencies{
			ControllerRepo: &testutil.MockControllerRepository{ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) { return nil, nil }},
			StripRepo:      &testutil.MockStripRepository{ListFn: func(context.Context, int32) ([]*internalModels.Strip, error) { return nil, nil }},
			SectorRepo:     &testutil.MockSectorOwnerRepository{ListBySessionFn: func(context.Context, int32) ([]*internalModels.SectorOwner, error) { return nil, nil }},
			SessionRepo: &testutil.MockSessionRepository{GetByIDFn: func(context.Context, int32) (*internalModels.Session, error) {
				return &internalModels.Session{ID: 42, Name: "LIVE", Airport: "EKCH"}, nil
			}},
			CoordinationRepo: &testutil.MockCoordinationRepository{ListBySessionFn: func(context.Context, int32) ([]*internalModels.Coordination, error) { return nil, nil }},
			LoadCachedAtis: func(session int32) *fe.AtisUpdateEvent {
				require.Equal(t, int32(42), session)
				return weather
			},
		}),
	}
}

var recordingSnapshotRequest = InitialSnapshotRequest{SessionID: 42, Airport: "EKCH", Callsign: "EKCH_DEL", Position: "118.100", UserCID: "1234567"}

func TestRecordingSnapshotIncludesCachedWeatherWithoutOpenBrowser(t *testing.T) {
	weather := &fe.AtisUpdateEvent{Metar: "EKCH 141200Z 22010KT 9999 SCT030 05/02 Q1013", ArrAtisCode: "A", DepAtisCode: "B"}
	hub := recordingSnapshotHub(t, &reconnectAMANProvider{revision: 7}, weather)
	state, auxiliary, err := hub.BuildRecordingSnapshot(context.Background(), recordingSnapshotRequest)
	require.NoError(t, err)
	require.Equal(t, "recorded", state.Definition.DefinitionRevision)
	require.Len(t, auxiliary, 2)
	require.Equal(t, *weather, auxiliary[0])
	require.Equal(t, uint64(7), auxiliary[1].(fe.AMANStateEvent).Data.Revision)
}

type failingAMANProvider struct{ err error }

func (p failingAMANProvider) CurrentAMANState(context.Context, string) (fe.AMANStateEvent, error) {
	return fe.AMANStateEvent{}, p.err
}

func TestRecordingSnapshotOmitsAMANAtAirportsOutsideRuntime(t *testing.T) {
	hub := recordingSnapshotHub(t, failingAMANProvider{err: &aman.DomainError{Class: aman.ErrorReadOnly, Message: "AMAN is disabled for this airport"}}, nil)
	state, auxiliary, err := hub.BuildRecordingSnapshot(context.Background(), recordingSnapshotRequest)
	require.NoError(t, err)
	require.Equal(t, "recorded", state.Definition.DefinitionRevision)
	require.Empty(t, auxiliary)
}

func TestRecordingSnapshotFailsOnTransientAMANError(t *testing.T) {
	hub := recordingSnapshotHub(t, failingAMANProvider{err: errors.New("database unavailable")}, nil)
	_, _, err := hub.BuildRecordingSnapshot(context.Background(), recordingSnapshotRequest)
	require.ErrorContains(t, err, "recording AMAN snapshot")
}

func TestRecordingSinkUsesAcceptedPublicationsIncludingOtherControllers(t *testing.T) {
	hub := &Hub{send: make(chan internalMessage, 8)}
	var captured []fe.OutgoingMessage
	hub.SetRecordingSink(func(_ context.Context, session int32, message fe.OutgoingMessage) error {
		require.Equal(t, int32(42), session)
		captured = append(captured, message)
		return nil
	})
	// Production methods used by accepted frontend commands, EuroScope changes,
	// and workers must all pass through the same recording publication hook.
	hub.SendClearedAltitudeEvent(42, "SAS123", 8000)
	hub.SendBayEvent(42, "SAS123", "AIR", 5)
	hub.Broadcast(42, fe.MarkedEvent{Callsign: "SAS123", Marked: true})
	hub.SendInboundDepartures(42, fe.InboundDeparturesEvent{SessionID: 42, Airport: "EKCH", Enabled: true})
	hub.Send(42, "1234567", fe.MarkedEvent{Callsign: "PRIVATE", Marked: true})
	require.Len(t, captured, 4)
	require.Equal(t, fe.ClearedAltitude, captured[0].GetType())
	require.Equal(t, fe.Bay, captured[1].GetType())
	require.Equal(t, fe.Marked, captured[2].GetType())
	require.Equal(t, fe.EventType("inbound_departures"), captured[3].GetType())
}
