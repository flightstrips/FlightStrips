package euroscope

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	eventseuroscope "FlightStrips/pkg/events/euroscope"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

type aircraftAliveStripService struct {
	noOpStripService
	syncCalls     atomic.Int32
	positionCalls atomic.Int32
	assignedCalls atomic.Int32
	deleteCalls   atomic.Int32
	positionMu    sync.Mutex
	lastPosition  cachedAircraftPosition
	lastMotion    shared.PositionMotion
}

type blockingPositionStripService struct {
	noOpStripService
	firstEntered chan struct{}
	releaseFirst chan struct{}
}

func (s *blockingPositionStripService) UpdateAircraftPosition(_ context.Context, _ int32, callsign string, _, _ float64, _ int32, _ string) error {
	if callsign == "SAS123" {
		close(s.firstEntered)
		<-s.releaseFirst
	}
	return nil
}

func (s *aircraftAliveStripService) SyncStrip(_ context.Context, _ int32, _ string, _ interface{}, _ string) error {
	s.syncCalls.Add(1)
	return nil
}

func (s *aircraftAliveStripService) UpdateAircraftPosition(ctx context.Context, _ int32, _ string, lat, lon float64, altitude int32, _ string) error {
	s.positionMu.Lock()
	s.lastPosition = cachedAircraftPosition{lat: lat, lon: lon, altitude: altitude}
	s.lastMotion = shared.PositionMotionFromContext(ctx)
	s.positionMu.Unlock()
	s.positionCalls.Add(1)
	return nil
}

func (s *aircraftAliveStripService) position() cachedAircraftPosition {
	s.positionMu.Lock()
	defer s.positionMu.Unlock()
	return s.lastPosition
}

func (s *aircraftAliveStripService) UpdateAssignedSquawk(_ context.Context, _ int32, _ string, _ string) error {
	s.assignedCalls.Add(1)
	return nil
}

func (s *aircraftAliveStripService) DeleteStrip(_ context.Context, _ int32, _ string) error {
	s.deleteCalls.Add(1)
	return nil
}

func newAircraftDisconnectTestHub(stripService shared.StripService) *Hub {
	frontendHub := &testutil.MockFrontendHub{}
	return &Hub{
		stripService:             stripService,
		master:                   make(map[int32]*Client),
		aircraftDisconnectTimers: make(map[string]*aircraftDisconnectEntry),
		server: &testutil.MockServer{
			FrontendHubVal: frontendHub,
			StripRepoVal: &testutil.MockStripRepository{
				GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) { return nil, nil },
			},
		},
	}
}

func TestReturnedAircraftGetsItsCdmDataBack(t *testing.T) {
	eobt, filed, tsat := "1230", "1400", "1235"
	stripUpdate := func(client *Client) error {
		return handleStripUpdateEvent(context.Background(), client, Message{Message: mustMarshalMessage(t, &eventseuroscope.StripUpdateEvent{
			Strip: &eventseuroscope.Strip{Callsign: "SAS123"},
		})})
	}
	for name, handle := range map[string]func(*Client) error{
		"strip update": stripUpdate,
		"unchanged strip update": func(client *Client) error {
			client.rememberOperationalStrip(eventseuroscope.Strip{Callsign: "SAS123"})
			return stripUpdate(client)
		},
		"position update": func(client *Client) error {
			return client.processAircraftPosition(context.Background(), "SAS123", cachedAircraftPosition{lat: 55.6})
		},
	} {
		for _, retained := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s retained=%t", name, retained), func(t *testing.T) {
				hub := newAircraftDisconnectTestHub(&aircraftAliveStripService{})
				hub.send = make(chan internalMessage, 2)
				hub.server.(*testutil.MockServer).StripRepoVal = &testutil.MockStripRepository{
					GetCdmDataForCallsignFn: func(_ context.Context, session int32, callsign string) (*models.CdmData, error) {
						assert.Equal(t, int32(42), session)
						assert.Equal(t, "SAS123", callsign)
						return &models.CdmData{Eobt: &eobt, FiledEobt: &filed, Tobt: &eobt, Tsat: &tsat}, nil
					},
				}
				client := &Client{hub: hub, session: 42, airport: "EKCH"}
				hub.master[42] = client
				t.Cleanup(client.stopPendingPositionUpdates)
				if retained {
					hub.aircraftDisconnects = map[string]struct{}{"42:SAS123": {}}
				} else {
					hub.scheduleAircraftDisconnect(42, "SAS123", time.Minute)
				}

				require.NoError(t, handle(client))
				require.Len(t, hub.send, 1)
				sent := <-hub.send
				assert.Equal(t, int32(42), sent.session)
				assert.Nil(t, sent.cid, "every EuroScope client dropped the CDM data")
				update := sent.message.(eventseuroscope.CdmUpdateEvent)
				assert.Equal(t, "SAS123", update.Callsign)
				assert.Equal(t, eobt, update.Eobt)
				assert.Equal(t, tsat, update.Tsat)
				assert.Len(t, hub.server.GetFrontendHub().(*testutil.MockFrontendHub).StripUpdates, 1)

				require.NoError(t, handle(client))
				assert.Empty(t, hub.send, "CDM data is only resent after a disconnect")
			})
		}
	}

	t.Run("full sync", func(t *testing.T) {
		hub := newAircraftDisconnectTestHub(&aircraftAliveStripService{})
		hub.send = make(chan internalMessage, 2)
		hub.server.(*testutil.MockServer).StripRepoVal = &testutil.MockStripRepository{
			GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) {
				return &models.CdmData{Eobt: &eobt, FiledEobt: &filed}, nil
			},
		}
		client := &Client{hub: hub, session: 42, airport: "EKCH"}
		hub.scheduleAircraftDisconnect(42, "SAS123", time.Minute)
		service := newEuroscopeSyncServiceForClient(client)
		require.NoError(t, service.syncStripsFromEvent(context.Background(), EuroscopeSyncRequest{Session: 42, Airport: "EKCH"},
			[]eventseuroscope.Strip{{Callsign: "SAS123"}}))
		require.Len(t, hub.send, 1)
		assert.Equal(t, eobt, (<-hub.send).message.(eventseuroscope.CdmUpdateEvent).Eobt)
	})
}

func TestReturnedAircraftWithoutReadableCdmDataStillReturns(t *testing.T) {
	hub := newAircraftDisconnectTestHub(&aircraftAliveStripService{})
	hub.server.(*testutil.MockServer).StripRepoVal = &testutil.MockStripRepository{
		GetCdmDataForCallsignFn: func(context.Context, int32, string) (*models.CdmData, error) {
			return nil, errors.New("database unavailable")
		},
	}
	client := &Client{hub: hub, session: 42, airport: "EKCH"}
	hub.master[42] = client
	hub.scheduleAircraftDisconnect(42, "SAS123", time.Minute)
	require.NoError(t, client.processAircraftPosition(context.Background(), "SAS123", cachedAircraftPosition{lat: 55.6}))
	assert.Len(t, hub.server.GetFrontendHub().(*testutil.MockFrontendHub).StripUpdates, 1)
}

func mustMarshalMessage(t *testing.T, payload proto.Message) []byte {
	t.Helper()

	data, err := proto.Marshal(payload)
	require.NoError(t, err)

	return data
}

func TestHandleStripUpdateEvent_CancelsPendingAircraftDisconnect(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(stripService)
	client := &Client{hub: hub, session: 42, airport: "EKCH"}

	hub.scheduleAircraftDisconnect(client.session, "BAW819K", 25*time.Millisecond)

	err := handleStripUpdateEvent(context.Background(), client, Message{
		Message: mustMarshalMessage(t, &eventseuroscope.StripUpdateEvent{
			Strip: &eventseuroscope.Strip{
				Callsign: "BAW819K",
			},
		}),
	})
	require.NoError(t, err)

	hub.aircraftDisconnectMu.Lock()
	timerCount := len(hub.aircraftDisconnectTimers)
	hub.aircraftDisconnectMu.Unlock()

	time.Sleep(50 * time.Millisecond)

	assert.Equal(t, 0, timerCount, "strip update should cancel a pending disconnect timer")
	assert.Equal(t, int32(1), stripService.syncCalls.Load(), "strip update should still be processed")
	assert.Equal(t, int32(0), stripService.deleteCalls.Load(), "cancelled disconnect timer must not delete the strip")
	frontendHub := hub.server.GetFrontendHub().(*testutil.MockFrontendHub)
	require.Len(t, frontendHub.StripUpdates, 1)
	assert.Equal(t, "BAW819K", frontendHub.StripUpdates[0].Callsign)
}

func TestHandleStripUpdateEvent_DeduplicatesPositionOnlyCallbacks(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(stripService)
	client := &Client{hub: hub, session: 42, airport: "EKCH", positionCoalesceDelay: 10 * time.Millisecond}
	hub.master[client.session] = client
	t.Cleanup(client.stopPendingPositionUpdates)

	strip := eventseuroscope.Strip{
		Callsign:       "SAS123",
		Origin:         "EKCH",
		Destination:    "ESSA",
		Route:          "NEXEN",
		AssignedSquawk: "1234",
		Position:       &eventseuroscope.Position{},
	}
	strip.Position.Lat = 55.6
	strip.Position.Lon = 12.6
	strip.Position.Altitude = 1000

	sendStrip := func(value eventseuroscope.Strip) {
		t.Helper()
		require.NoError(t, handleStripUpdateEvent(context.Background(), client, Message{
			Message: mustMarshalMessage(t, &eventseuroscope.StripUpdateEvent{
				Strip: &value,
			}),
		}))
	}

	sendStrip(strip)
	moved := *proto.Clone(&strip).(*eventseuroscope.Strip)
	moved.Position.Lat = 55.7
	moved.Position.Lon = 12.7
	moved.Position.Altitude = 2000
	sendStrip(moved)
	movedAgain := *proto.Clone(&moved).(*eventseuroscope.Strip)
	movedAgain.Position.Lat = 55.8
	movedAgain.Position.Lon = 12.8
	movedAgain.Position.Altitude = 3000
	sendStrip(movedAgain)
	require.Eventually(t, func() bool {
		return stripService.positionCalls.Load() == 1
	}, 100*time.Millisecond, time.Millisecond)
	assert.Equal(t, cachedAircraftPosition{lat: 55.8, lon: 12.8, altitude: 3000}, stripService.position(),
		"coalescing should retain the newest position")
	slave := &Client{hub: hub, session: client.session, airport: client.airport, positionCoalesceDelay: time.Millisecond}
	slave.rememberOperationalStrip(movedAgain)
	slavePosition := *proto.Clone(&movedAgain).(*eventseuroscope.Strip)
	slavePosition.Position.Lat = 55.9
	require.NoError(t, handleStripUpdateEvent(context.Background(), slave, Message{
		Message: mustMarshalMessage(t, &eventseuroscope.StripUpdateEvent{
			Strip: &slavePosition,
		}),
	}))
	time.Sleep(5 * time.Millisecond)
	assert.Equal(t, int32(1), stripService.positionCalls.Load(), "slave position-only callbacks must be ignored")

	changed := movedAgain
	changed.Route = "NEXEN DCT"
	sendStrip(changed)

	assert.Equal(t, int32(2), stripService.syncCalls.Load(),
		"position-only callbacks should be dropped while operational changes still sync")

	sendAssigned := func(squawk string) {
		t.Helper()
		require.NoError(t, handleAssignedSquawk(context.Background(), client, Message{
			Message: mustMarshalMessage(t, &eventseuroscope.AssignedSquawkEvent{
				Callsign: strip.Callsign,
				Squawk:   squawk,
			}),
		}))
	}

	sendAssigned("1234")
	sendAssigned("5670")
	sendAssigned("5670")
	assert.Equal(t, int32(1), stripService.assignedCalls.Load(),
		"the full-strip snapshot should seed assigned-squawk deduplication")
}

func TestProcessAircraftPosition_DifferentCallsignsDoNotBlockEachOther(t *testing.T) {
	stripService := &blockingPositionStripService{
		firstEntered: make(chan struct{}),
		releaseFirst: make(chan struct{}),
	}
	client := &Client{hub: newAircraftDisconnectTestHub(stripService), session: 42, airport: "EKCH"}
	client.hub.master[client.session] = client
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)
	released := false
	defer func() {
		if !released {
			close(stripService.releaseFirst)
		}
	}()

	go func() {
		firstDone <- client.processAircraftPosition(context.Background(), "SAS123", cachedAircraftPosition{lat: 55.6})
	}()
	select {
	case <-stripService.firstEntered:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("first callsign did not enter position processing")
	}

	go func() {
		secondDone <- client.processAircraftPosition(context.Background(), "SAS456", cachedAircraftPosition{lat: 55.7})
	}()
	select {
	case err := <-secondDone:
		require.NoError(t, err)
	case <-time.After(100 * time.Millisecond):
		t.Fatal("second callsign was blocked by unrelated position processing")
	}

	close(stripService.releaseFirst)
	released = true
	require.NoError(t, <-firstDone)
}

func TestHandlePositionUpdate_CancelsPendingAircraftDisconnect(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(stripService)
	client := &Client{hub: hub, session: 42, airport: "EKCH"}
	hub.master[client.session] = client

	hub.scheduleAircraftDisconnect(client.session, "DLH9HV", 25*time.Millisecond)

	err := handlePositionUpdate(context.Background(), client, Message{
		Message: mustMarshalMessage(t, &eventseuroscope.AircraftPositionUpdateEvent{
			Callsign: "DLH9HV",
			Lat:      55.62583,
			Lon:      12.64562,
			Altitude: 19,
		}),
	})
	require.NoError(t, err)

	hub.aircraftDisconnectMu.Lock()
	timerCount := len(hub.aircraftDisconnectTimers)
	hub.aircraftDisconnectMu.Unlock()

	time.Sleep(50 * time.Millisecond)

	assert.Equal(t, 0, timerCount, "position update should cancel a pending disconnect timer")
	assert.Equal(t, int32(1), stripService.positionCalls.Load(), "position update should still be processed")
	assert.Equal(t, int32(0), stripService.deleteCalls.Load(), "cancelled disconnect timer must not delete the strip")
	frontendHub := hub.server.GetFrontendHub().(*testutil.MockFrontendHub)
	require.Len(t, frontendHub.StripUpdates, 1)
	assert.Equal(t, "DLH9HV", frontendHub.StripUpdates[0].Callsign)

	slave := &Client{hub: hub, session: 42, airport: "EKCH"}
	err = handlePositionUpdate(context.Background(), slave, Message{
		Message: mustMarshalMessage(t, &eventseuroscope.AircraftPositionUpdateEvent{
			Callsign: "DLH9HV", Lat: 56, Lon: 13, Altitude: 100,
		}),
	})
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, int32(1), stripService.positionCalls.Load(), "slave position updates must be fenced")
}

func TestPositionWireMotionReachesPositionService(t *testing.T) {
	service := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(service)
	client := &Client{hub: hub, session: 42, airport: "EKCH"}
	hub.master[42] = client
	gs, age := 420.0, int64(5500)
	err := handlePositionUpdate(t.Context(), client, Message{Message: mustMarshalMessage(t, &eventseuroscope.AircraftPositionUpdateEvent{Callsign: "SAS123", Lat: 55, Lon: 12, Altitude: 30000, GroundspeedKnots: &gs, PositionAgeMs: &age})})
	require.NoError(t, err)
	service.positionMu.Lock()
	defer service.positionMu.Unlock()
	require.NotNil(t, service.lastMotion.GroundspeedKnots)
	require.Equal(t, gs, *service.lastMotion.GroundspeedKnots)
	require.Equal(t, age, *service.lastMotion.PositionAgeMS)
}

func TestScheduleAircraftDisconnectResetsExistingWorker(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(stripService)
	const callsign = "SAS811"
	const session = int32(42)
	key := fmt.Sprintf("%d:%s", session, callsign)

	hub.scheduleAircraftDisconnect(session, callsign, 20*time.Millisecond)
	hub.aircraftDisconnectMu.Lock()
	original := hub.aircraftDisconnectTimers[key]
	hub.aircraftDisconnectMu.Unlock()
	require.NotNil(t, original)

	hub.scheduleAircraftDisconnect(session, callsign, time.Second)
	hub.aircraftDisconnectMu.Lock()
	current := hub.aircraftDisconnectTimers[key]
	hub.aircraftDisconnectMu.Unlock()

	assert.Same(t, original, current)
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, int32(0), stripService.deleteCalls.Load(), "reset deadline must replace the original short deadline")
	hub.cancelAircraftDisconnect(session, callsign)
}

func TestAircraftDisconnectTimerRetainsStripOwnedByAnotherSource(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(stripService)
	hub.server = &testutil.MockServer{
		FrontendHubVal: &testutil.MockFrontendHub{},
		StripRepoVal: &testutil.MockStripRepository{
			ClearEuroscopeSeenFn: func(context.Context, int32, string) error { return nil },
		},
	}
	hub.SetAircraftDisconnectRetainer(func(_ context.Context, session int32, callsign string) bool {
		return session == 42 && callsign == "SAS808"
	})

	hub.scheduleAircraftDisconnect(42, "SAS808", 10*time.Millisecond)
	time.Sleep(30 * time.Millisecond)

	assert.Equal(t, int32(0), stripService.deleteCalls.Load(), "VATSIM or an active SAT assignment must retain the strip")
	assert.True(t, hub.IsAircraftDisconnectPending(42, "SAS808"), "the completed disconnect remains tombstoned until EuroScope reports the strip again")
	assert.True(t, hub.cancelAircraftDisconnect(42, "SAS808"))
	assert.False(t, hub.IsAircraftDisconnectPending(42, "SAS808"))
}

func TestAircraftDisconnectTimerKeepsPendingStateWhenClearingProvenanceFails(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	frontendHub := &testutil.MockFrontendHub{}
	var clearAttempts atomic.Int32
	hub := newAircraftDisconnectTestHub(stripService)
	hub.server = &testutil.MockServer{
		FrontendHubVal: frontendHub,
		StripRepoVal: &testutil.MockStripRepository{
			ClearEuroscopeSeenFn: func(context.Context, int32, string) error {
				clearAttempts.Add(1)
				return errors.New("database unavailable")
			},
		},
	}
	hub.SetAircraftDisconnectRetainer(func(context.Context, int32, string) bool { return true })

	hub.scheduleAircraftDisconnect(42, "SAS809", time.Millisecond)
	t.Cleanup(func() { hub.cancelAircraftDisconnect(42, "SAS809") })
	require.Eventually(t, func() bool {
		return clearAttempts.Load() > 0
	}, 100*time.Millisecond, time.Millisecond)

	assert.True(t, hub.IsAircraftDisconnectPending(42, "SAS809"), "failed provenance clearing must remain pending for retry")
	assert.Empty(t, frontendHub.AircraftDisconnects)
	assert.Equal(t, int32(0), stripService.deleteCalls.Load())
}

func TestCancelAircraftDisconnectJoinsInFlightProvenanceClear(t *testing.T) {
	stripService := &aircraftAliveStripService{}
	frontendHub := &testutil.MockFrontendHub{}
	clearStarted := make(chan struct{})
	clearStopped := make(chan struct{})
	hub := newAircraftDisconnectTestHub(stripService)
	hub.server = &testutil.MockServer{
		FrontendHubVal: frontendHub,
		StripRepoVal: &testutil.MockStripRepository{
			ClearEuroscopeSeenFn: func(ctx context.Context, _ int32, _ string) error {
				close(clearStarted)
				<-ctx.Done()
				close(clearStopped)
				return ctx.Err()
			},
		},
	}
	hub.SetAircraftDisconnectRetainer(func(context.Context, int32, string) bool { return true })
	hub.scheduleAircraftDisconnect(42, "SAS810", time.Millisecond)

	select {
	case <-clearStarted:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("disconnect worker did not start provenance clearing")
	}

	assert.True(t, hub.cancelAircraftDisconnect(42, "SAS810"))
	select {
	case <-clearStopped:
	default:
		t.Fatal("cancellation returned before the provenance clear stopped")
	}
	assert.False(t, hub.IsAircraftDisconnectPending(42, "SAS810"))
	assert.Empty(t, frontendHub.AircraftDisconnects)
}

func TestPositionFenceRejectsWorkAfterMasterRegained(t *testing.T) {
	service := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(service)
	client := &Client{hub: hub, session: 42, airport: "EKCH"}
	replacement := &Client{hub: hub, session: 42, airport: "EKCH"}
	hub.master[42] = client
	old := client.PositionFence()(context.Background())
	hub.election(42).gate.Lock()
	hub.masterMu.Lock()
	hub.clearMasterClientLocked(42)
	hub.master[42] = replacement
	hub.masterMu.Unlock()
	hub.election(42).gate.Unlock()
	hub.election(42).gate.Lock()
	hub.masterMu.Lock()
	hub.master[42] = client
	hub.masterMu.Unlock()
	hub.election(42).gate.Unlock()
	require.ErrorIs(t, client.processAircraftPosition(old, "SAS123", cachedAircraftPosition{}), context.Canceled)
	require.Zero(t, service.positionCalls.Load())
	require.NoError(t, client.processAircraftPosition(client.PositionFence()(context.Background()), "SAS123", cachedAircraftPosition{}))
	require.Equal(t, int32(1), service.positionCalls.Load())
}

func TestPositionFenceRejectsSlaveReceiptAfterPromotion(t *testing.T) {
	service := &aircraftAliveStripService{}
	hub := newAircraftDisconnectTestHub(service)
	client := &Client{hub: hub, session: 42, airport: "EKCH"}
	old := client.PositionFence()(context.Background())
	hub.master[42] = client
	require.ErrorIs(t, client.processAircraftPosition(old, "SAS123", cachedAircraftPosition{}), context.Canceled)
	require.Zero(t, service.positionCalls.Load())
}

func TestQueuedPositionsAreFencedOnDisconnectAndReplacement(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		t.Run(fmt.Sprintf("disconnect=%t", disconnect), func(t *testing.T) {
			service := &aircraftAliveStripService{}
			hub := newAircraftDisconnectTestHub(service)
			hub.positionBudget = make(chan struct{}, 1)
			hub.positionBudget <- struct{}{}
			client := &Client{hub: hub, session: 42, airport: "EKCH", closed: make(chan struct{})}
			replacement := &Client{hub: hub, session: 42, airport: "EKCH"}
			hub.master[42] = client
			dispatcher := client.PositionDispatcher()
			fence := client.PositionFence()
			results := make(chan error, 2)
			for i := 0; i < 2; i++ {
				require.NoError(t, dispatcher.Submit(context.Background(), "42/SAS123", func(ctx context.Context) {
					results <- client.processAircraftPosition(fence(ctx), "SAS123", cachedAircraftPosition{})
				}))
			}
			if disconnect {
				require.NoError(t, client.Close())
			} else {
				hub.election(42).gate.Lock()
				hub.masterMu.Lock()
				hub.clearMasterClientLocked(42)
				hub.master[42] = replacement
				hub.masterMu.Unlock()
				hub.election(42).gate.Unlock()
			}
			<-hub.positionBudget
			require.NoError(t, dispatcher.Close(context.Background()))
			require.ErrorIs(t, <-results, context.Canceled)
			require.ErrorIs(t, <-results, context.Canceled)
			require.Zero(t, service.positionCalls.Load())
		})
	}
}
