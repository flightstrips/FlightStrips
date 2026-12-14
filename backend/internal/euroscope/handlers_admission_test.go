package euroscope

import (
	"context"
	"sync/atomic"
	"testing"

	eventseuroscope "FlightStrips/pkg/events/euroscope"

	"github.com/stretchr/testify/require"
)

type admissionStripService struct {
	noOpStripService
	admit     atomic.Bool
	syncCalls atomic.Int32
}

func (s *admissionStripService) SyncStripAdmission(_ context.Context, _ int32, _ string, _ interface{}, _ string) (bool, error) {
	s.syncCalls.Add(1)
	return s.admit.Load(), nil
}

// An arrival first seen outside the admission range must be re-evaluated when
// a later update only moves it closer: caching the declined strip would send
// those updates down the position-only path and it would never be admitted.
func TestHandleStripUpdateEvent_ReevaluatesDeclinedStrip(t *testing.T) {
	stripService := &admissionStripService{}
	hub := newAircraftDisconnectTestHub(stripService)
	client := &Client{hub: hub, session: 42, airport: "EKBI"}
	hub.master[client.session] = client
	update := func(lat float64, altitude int32) {
		t.Helper()
		err := handleStripUpdateEvent(context.Background(), client, Message{
			Message: mustMarshalMessage(t, &eventseuroscope.StripUpdateEvent{Strip: &eventseuroscope.Strip{
				Callsign: "SAS123", Origin: "EKCH", Destination: "EKBI", HasFp: true,
				Position: &eventseuroscope.Position{Lat: lat, Lon: 9, Altitude: altitude},
			}}),
		})
		require.NoError(t, err)
	}

	update(60, 30000)
	update(58, 28000)
	require.Equal(t, int32(2), stripService.syncCalls.Load(), "a declined strip must not be cached as operational")

	stripService.admit.Store(true)
	update(56, 12000)
	require.Equal(t, int32(3), stripService.syncCalls.Load())

	update(55.8, 9000)
	require.Equal(t, int32(3), stripService.syncCalls.Load(), "an admitted strip takes the position-only path")
}

func TestPositionOnlyMessageRetriesInitialAdmission(t *testing.T) {
	for _, full := range []bool{false, true} {
		service := &admissionStripService{}
		hub := newAircraftDisconnectTestHub(service)
		client := &Client{hub: hub, session: 42, airport: "EKBI"}
		hub.master[42] = client
		strip := eventseuroscope.Strip{Callsign: "ARR123", Origin: "EKCH", Destination: "EKBI", HasFp: true, Position: &eventseuroscope.Position{Lat: 60, Lon: 9, Altitude: 30000}}
		ctx := context.Background()
		if full {
			s := newEuroscopeSyncServiceForClient(client)
			require.NoError(t, s.syncStripsFromEvent(ctx, EuroscopeSyncRequest{Session: 42, Airport: "EKBI"}, []eventseuroscope.Strip{strip}))
		} else {
			require.NoError(t, handleStripUpdateEvent(ctx, client, Message{Message: mustMarshalMessage(t, &eventseuroscope.StripUpdateEvent{Strip: &strip})}))
		}
		service.admit.Store(true)
		require.NoError(t, handlePositionUpdate(ctx, client, Message{Message: mustMarshalMessage(t, &eventseuroscope.AircraftPositionUpdateEvent{Callsign: "ARR123", Lat: 56, Lon: 9, Altitude: 8000})}))
		require.Equal(t, int32(2), service.syncCalls.Load())
		require.Empty(t, client.declinedStrips)
		require.True(t, client.hasCachedOperationalStrip(strip))
	}
}
