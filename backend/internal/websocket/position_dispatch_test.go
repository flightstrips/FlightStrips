package websocket

import (
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events"
	es "FlightStrips/pkg/events/euroscope"
	"context"
	gorilla "github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type dispatchClient struct {
	testClient
	conn       *gorilla.Conn
	dispatcher *shared.PositionDispatcher
	auth       func() bool
	receipt    func()
	pong       func(context.Context) error
}

func (c *dispatchClient) GetConnection() *gorilla.Conn                   { return c.conn }
func (c *dispatchClient) PositionDispatcher() *shared.PositionDispatcher { return c.dispatcher }
func (c *dispatchClient) IsAuthenticated() bool {
	if c.auth != nil {
		return c.auth()
	}
	return true
}
func (c *dispatchClient) HandlePong(ctx context.Context) error {
	if c.pong != nil {
		return c.pong(ctx)
	}
	return nil
}
func (c *dispatchClient) PositionFence() func(context.Context) context.Context {
	if c.receipt != nil {
		c.receipt()
	}
	return func(ctx context.Context) context.Context { return ctx }
}

type dispatchHub struct {
	handlers shared.MessageHandlers[es.EventType, *dispatchClient]
	done     chan struct{}
}

func TestEuroscopeHeartbeatContinuesDuringCommandAndPresenceWork(t *testing.T) {
	h := &dispatchHub{handlers: shared.NewMessageHandlers[es.EventType, *dispatchClient](), done: make(chan struct{})}
	commandStarted, presenceStarted, presenceStopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	markPresenceStarted := sync.OnceFunc(func() { close(presenceStarted) })
	markPresenceStopped := sync.OnceFunc(func() { close(presenceStopped) })
	serverConn := make(chan *gorilla.Conn, 1)
	var commands atomic.Int32
	h.handlers.Add(es.SetHeading, func(ctx context.Context, _ *dispatchClient, _ shared.Message[es.EventType]) error {
		if commands.Add(1) != 1 {
			return nil
		}
		close(commandStarted)
		<-ctx.Done()
		return ctx.Err()
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&gorilla.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		client := &dispatchClient{conn: conn, pong: func(ctx context.Context) error {
			markPresenceStarted()
			<-ctx.Done()
			markPresenceStopped()
			return ctx.Err()
		}}
		serverConn <- conn
		ReadPump[es.EventType](h, client)
	}))
	defer server.Close()
	conn, _, err := gorilla.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()
	receivedPong := make(chan string, 1)
	conn.SetPongHandler(func(payload string) error {
		receivedPong <- payload
		return nil
	})
	go func() { _, _, _ = conn.ReadMessage() }()
	waitFor := func(signal <-chan struct{}, failure string) {
		t.Helper()
		select {
		case <-signal:
		case <-time.After(2 * time.Second):
			t.Fatal(failure)
		}
	}
	frame, err := es.MarshalEnvelope(&es.HeadingEvent{Callsign: "A"}, es.SetHeading)
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(gorilla.BinaryMessage, frame))
	waitFor(commandStarted, "command did not start")
	require.NoError(t, conn.WriteMessage(gorilla.BinaryMessage, frame))
	require.NoError(t, (<-serverConn).WriteControl(gorilla.PingMessage, nil, time.Now().Add(time.Second)))
	waitFor(presenceStarted, "presence refresh could not start during the command")
	require.NoError(t, conn.WriteControl(gorilla.PingMessage, []byte("probe"), time.Now().Add(time.Second)))
	select {
	case payload := <-receivedPong:
		require.Equal(t, "probe", payload)
	case <-time.After(2 * time.Second):
		t.Fatal("transport ping was blocked by the command or presence refresh")
	}
	require.NoError(t, conn.Close())
	waitFor(h.done, "socket closure did not cancel the stalled command")
	waitFor(presenceStopped, "socket closure did not cancel the presence refresh")
	require.EqualValues(t, 1, commands.Load(), "queued commands must not run after disconnect")
}

func TestEuroscopeHeartbeatTimesOutSilentPeerDuringCommand(t *testing.T) {
	h := &dispatchHub{handlers: shared.NewMessageHandlers[es.EventType, *dispatchClient](), done: make(chan struct{})}
	commandStarted := make(chan struct{})
	h.handlers.Add(es.SetHeading, func(ctx context.Context, _ *dispatchClient, _ shared.Message[es.EventType]) error {
		close(commandStarted)
		<-ctx.Done()
		return ctx.Err()
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&gorilla.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		readPump(h, &dispatchClient{conn: conn}, time.Second)
	}))
	defer server.Close()
	conn, _, err := gorilla.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()
	frame, err := es.MarshalEnvelope(&es.HeadingEvent{Callsign: "A"}, es.SetHeading)
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(gorilla.BinaryMessage, frame))
	select {
	case <-commandStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("command did not start")
	}

	select {
	case <-h.done:
	case <-time.After(3 * time.Second):
		t.Fatal("silent peer did not time out during the command")
	}
}

func TestEuroscopeGracefulCloseDrainsCommandsAndPositionBarrier(t *testing.T) {
	h := &dispatchHub{handlers: shared.NewMessageHandlers[es.EventType, *dispatchClient](), done: make(chan struct{})}
	commandStarted, positionStarted := make(chan struct{}), make(chan struct{})
	commandRelease, positionRelease := make(chan struct{}), make(chan struct{})
	releaseCommand := sync.OnceFunc(func() { close(commandRelease) })
	releasePosition := sync.OnceFunc(func() { close(positionRelease) })
	defer releaseCommand()
	defer releasePosition()
	applied := make(chan string, 4)
	h.handlers.Add(es.SetHeading, func(ctx context.Context, _ *dispatchClient, _ shared.Message[es.EventType]) error {
		close(commandStarted)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-commandRelease:
		}
		applied <- "heading"
		return nil
	})
	h.handlers.Add(es.PositionUpdate, func(ctx context.Context, _ *dispatchClient, msg shared.Message[es.EventType]) error {
		var position es.AircraftPositionUpdateEvent
		if err := msg.ProtoUnmarshal(&position); err != nil {
			return err
		}
		if position.Altitude == 1 {
			close(positionStarted)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-positionRelease:
			}
			applied <- "earlier position"
		} else {
			applied <- "later position"
		}
		return nil
	})
	h.handlers.Add(es.AircraftDisconnected, func(context.Context, *dispatchClient, shared.Message[es.EventType]) error {
		applied <- "disconnect"
		return nil
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&gorilla.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		ReadPump[es.EventType](h, &dispatchClient{conn: conn, dispatcher: shared.NewPositionDispatcher(1, 16, nil)})
	}))
	defer server.Close()
	conn, _, err := gorilla.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()
	send := func(message proto.Message, kind es.EventType) {
		t.Helper()
		frame, err := es.MarshalEnvelope(message, kind)
		require.NoError(t, err)
		require.NoError(t, conn.WriteMessage(gorilla.BinaryMessage, frame))
	}
	waitFor := func(signal <-chan struct{}, failure string) {
		t.Helper()
		select {
		case <-signal:
		case <-time.After(2 * time.Second):
			t.Fatal(failure)
		}
	}
	send(&es.HeadingEvent{Callsign: "A"}, es.SetHeading)
	waitFor(commandStarted, "command did not start")
	send(&es.AircraftPositionUpdateEvent{Callsign: "A", Altitude: 1}, es.PositionUpdate)
	send(&es.AircraftDisconnectEvent{Callsign: "A"}, es.AircraftDisconnected)
	send(&es.AircraftPositionUpdateEvent{Callsign: "A", Altitude: 2}, es.PositionUpdate)
	require.NoError(t, conn.WriteControl(gorilla.CloseMessage,
		gorilla.FormatCloseMessage(gorilla.CloseGoingAway, ""), time.Now().Add(time.Second)))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	_, _, err = conn.ReadMessage()
	require.True(t, gorilla.IsCloseError(err, gorilla.CloseGoingAway), "close handshake failed: %v", err)

	releaseCommand()
	waitFor(positionStarted, "graceful close dropped the earlier position")
	releasePosition()
	waitFor(h.done, "graceful close did not finish draining accepted work")
	require.Len(t, applied, 4)
	require.Equal(t, []string{"heading", "earlier position", "disconnect", "later position"},
		[]string{<-applied, <-applied, <-applied, <-applied})
}

func TestEuroscopeReaderFencesPositionsBeforeWakingReadPump(t *testing.T) {
	for _, test := range []struct {
		name     string
		graceful bool
	}{
		{name: "transport failure"},
		{name: "close drain timeout", graceful: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			dispatcher := shared.NewPositionDispatcher(1, 16, nil)
			positionStarted := make(chan context.Context, 1)
			positionRelease := make(chan struct{})
			releasePosition := sync.OnceFunc(func() { close(positionRelease) })
			defer func() {
				dispatcher.Cancel()
				releasePosition()
				require.NoError(t, dispatcher.Close(context.Background()))
			}()
			require.NoError(t, dispatcher.Submit(ctx, "A", func(jobCtx context.Context) {
				positionStarted <- jobCtx
				<-positionRelease
			}))
			var activePosition context.Context
			select {
			case activePosition = <-positionStarted:
			case <-ctx.Done():
				t.Fatal("position did not start")
			}
			queuedPosition := make(chan error, 1)
			require.NoError(t, dispatcher.Submit(ctx, "A", func(jobCtx context.Context) {
				queuedPosition <- jobCtx.Err()
			}))

			fencedAtWake := make(chan error, 1)
			wakeReadPump := func() {
				// Observe the dispatcher context before allowing ReadPump
				// cleanup to run, independent of goroutine scheduling.
				fencedAtWake <- activePosition.Err()
				cancel()
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := (&gorilla.Upgrader{}).Upgrade(w, r, nil)
				if err != nil {
					return
				}
				startEuroscopeReader(ctx, wakeReadPump, &dispatchClient{conn: conn}, dispatcher, time.Minute, 20*time.Millisecond)
			}))
			defer server.Close()
			conn, _, err := gorilla.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			require.NoError(t, err)
			defer conn.Close()
			if test.graceful {
				require.NoError(t, conn.WriteControl(gorilla.CloseMessage,
					gorilla.FormatCloseMessage(gorilla.CloseGoingAway, ""), time.Now().Add(time.Second)))
				require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
				_, _, err = conn.ReadMessage()
				require.True(t, gorilla.IsCloseError(err, gorilla.CloseGoingAway), "close handshake failed: %v", err)
			} else {
				require.NoError(t, conn.Close())
			}
			select {
			case err := <-fencedAtWake:
				require.ErrorIs(t, err, context.Canceled, "positions must be fenced before waking ReadPump")
			case <-time.After(2 * time.Second):
				t.Fatal("reader did not wake the read pump")
			}
			releasePosition()
			select {
			case err := <-queuedPosition:
				require.ErrorIs(t, err, context.Canceled)
			case <-time.After(2 * time.Second):
				t.Fatal("queued position did not complete")
			}
		})
	}
}

func TestQueuedFrameRechecksAuthenticationAtApplication(t *testing.T) {
	h := &dispatchHub{handlers: shared.NewMessageHandlers[es.EventType, *dispatchClient](), done: make(chan struct{})}
	var valid atomic.Bool
	valid.Store(true)
	var received, writes atomic.Int32
	entered, release, queued, expired := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var expiredOnce sync.Once
	h.handlers.Add(es.PositionUpdate, func(_ context.Context, _ *dispatchClient, m shared.Message[es.EventType]) error {
		var event es.AircraftPositionUpdateEvent
		if err := m.ProtoUnmarshal(&event); err != nil {
			return err
		}
		if event.Altitude == 1 {
			close(entered)
			<-release
		} else {
			writes.Add(1)
		}
		return nil
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&gorilla.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		client := &dispatchClient{conn: conn, dispatcher: shared.NewPositionDispatcher(1, 16, nil), auth: func() bool {
			v := valid.Load()
			if !v {
				expiredOnce.Do(func() { close(expired) })
			}
			return v
		}, receipt: func() {
			if received.Add(1) == 2 {
				close(queued)
			}
		}}
		ReadPump[es.EventType](h, client)
	}))
	defer server.Close()
	conn, _, err := gorilla.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()
	for _, altitude := range []int64{1, 2} {
		frame, err := es.MarshalEnvelope(&es.AircraftPositionUpdateEvent{Callsign: "SAS123", Altitude: altitude}, es.PositionUpdate)
		require.NoError(t, err)
		require.NoError(t, conn.WriteMessage(gorilla.BinaryMessage, frame))
		if altitude == 1 {
			<-entered
		}
	}
	<-queued
	valid.Store(false)
	close(release)
	select {
	case <-expired:
	case <-time.After(time.Second):
		t.Fatal("queued frame did not validate expired authentication")
	}
	conn.Close()
	select {
	case <-h.done:
	case <-time.After(time.Second):
		t.Fatal("reader did not finish")
	}
	require.Zero(t, writes.Load(), "expired queued authority must never reach its handler")
}

func (h *dispatchHub) Unregister(*dispatchClient) { close(h.done) }
func (h *dispatchHub) GetMessageHandlers() shared.MessageHandlers[es.EventType, *dispatchClient] {
	return h.handlers
}
func (*dispatchHub) DecodeAuthentication(int, []byte) (events.AuthenticationEvent, error) {
	return events.AuthenticationEvent{}, nil
}
func (*dispatchHub) HandleNewConnection(*gorilla.Conn, shared.AuthenticatedUser, events.AuthenticationEvent) (*dispatchClient, error) {
	panic("unused")
}

func TestReadPumpOnlyDispatchesPositionsAndPreservesLifecycleOrdering(t *testing.T) {
	h := &dispatchHub{handlers: shared.NewMessageHandlers[es.EventType, *dispatchClient](), done: make(chan struct{})}
	entered, release, other, operational, disconnected, finished := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var mu sync.Mutex
	var order []string
	add := func(s string) { mu.Lock(); order = append(order, s); mu.Unlock() }
	h.handlers.Add(es.PositionUpdate, func(ctx context.Context, c *dispatchClient, m shared.Message[es.EventType]) error {
		var p es.AircraftPositionUpdateEvent
		if err := m.ProtoUnmarshal(&p); err != nil {
			return err
		}
		if p.Callsign == "A" && p.Altitude == 1 {
			close(entered)
			<-release
		}
		add(p.Callsign + string(rune('0'+p.Altitude)))
		if p.Callsign == "B" {
			close(other)
		}
		if p.Altitude == 3 {
			close(finished)
		}
		return nil
	})
	h.handlers.Add(es.SetHeading, func(context.Context, *dispatchClient, shared.Message[es.EventType]) error {
		add("heading")
		close(operational)
		return nil
	})
	h.handlers.Add(es.AircraftDisconnected, func(context.Context, *dispatchClient, shared.Message[es.EventType]) error {
		add("disconnect")
		close(disconnected)
		return nil
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&gorilla.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c := &dispatchClient{conn: conn, dispatcher: shared.NewPositionDispatcher(4, 256, nil)}
		ReadPump[es.EventType](h, c)
	}))
	defer server.Close()
	conn, _, err := gorilla.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer conn.Close()
	send := func(m proto.Message, kind es.EventType) {
		raw, err := es.MarshalEnvelope(m, kind)
		require.NoError(t, err)
		require.NoError(t, conn.WriteMessage(gorilla.BinaryMessage, raw))
	}
	send(&es.AircraftPositionUpdateEvent{Callsign: "A", Altitude: 1}, es.PositionUpdate)
	<-entered
	send(&es.AircraftPositionUpdateEvent{Callsign: "A", Altitude: 2}, es.PositionUpdate)
	send(&es.AircraftPositionUpdateEvent{Callsign: "B", Altitude: 1}, es.PositionUpdate)
	send(&es.HeadingEvent{Callsign: "A"}, es.SetHeading)
	select {
	case <-other:
	case <-time.After(time.Second):
		t.Fatal("B blocked behind A")
	}
	select {
	case <-operational:
	case <-time.After(time.Second):
		t.Fatal("operational message blocked behind position backlog")
	}
	mu.Lock()
	require.Contains(t, order, "B1")
	require.Contains(t, order, "heading")
	require.NotContains(t, order, "A1")
	mu.Unlock()
	send(&es.AircraftDisconnectEvent{Callsign: "A"}, es.AircraftDisconnected)
	send(&es.AircraftPositionUpdateEvent{Callsign: "A", Altitude: 3}, es.PositionUpdate)
	select {
	case <-disconnected:
		t.Fatal("disconnect overtook an earlier position")
	case <-finished:
		t.Fatal("later position overtook the disconnect barrier")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("disconnect did not run after the position backlog drained")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("reader did not finish")
	}
	mu.Lock()
	var aircraftA []string
	for _, item := range order {
		if strings.HasPrefix(item, "A") {
			aircraftA = append(aircraftA, item)
		}
	}
	require.Equal(t, []string{"A1", "A2", "A3"}, aircraftA)
	require.Less(t, slices.Index(order, "A2"), slices.Index(order, "disconnect"))
	require.Less(t, slices.Index(order, "disconnect"), slices.Index(order, "A3"))
	mu.Unlock()
	conn.Close()
	select {
	case <-h.done:
	case <-time.After(time.Second):
		t.Fatal("workers did not clean up")
	}
}
