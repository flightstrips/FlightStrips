package websocket

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"FlightStrips/internal/shared"
	"FlightStrips/pkg/constants"

	"github.com/gorilla/websocket"
)

const (
	maxPendingEuroscopeFrames = 1024
	maxPendingEuroscopeBytes  = 16 << 20
	euroscopeCloseDrainWait   = 5 * time.Second
)

type inboundFrame struct {
	kind       int
	payload    []byte
	receivedAt time.Time
}

func readFrame(client Client) (inboundFrame, error) {
	kind, payload, err := client.GetConnection().ReadMessage()
	if err != nil {
		logReadError(client, err)
		return inboundFrame{}, err
	}
	return inboundFrame{kind: kind, payload: payload, receivedAt: time.Now()}, nil
}

func clientIsDraining(client Client) bool {
	state, ok := client.(interface{ IsDraining() bool })
	return ok && state.IsDraining()
}

func setPongHandler(conn *websocket.Conn, pongWait time.Duration, onPong func() error) {
	conn.SetPongHandler(func(string) error {
		now := time.Now()
		if d := diagnostics(conn); d != nil {
			d.lastPong.Store(now.UnixNano())
		}
		if err := conn.SetReadDeadline(now.Add(pongWait)); err != nil {
			return err
		}
		return onPong()
	})
}

func isGracefulCloseCode(code int) bool {
	return code == websocket.CloseNormalClosure || code == websocket.CloseGoingAway || code == websocket.CloseNoStatusReceived
}

// Gorilla handles ping and pong frames while reading. Keep that reader free
// while the caller applies data frames in order, even during a slow command.
func startEuroscopeReader(ctx context.Context, cancel context.CancelFunc, client Client, dispatcher *shared.PositionDispatcher, pongWait, closeDrainWait time.Duration) func() (inboundFrame, bool) {
	conn := client.GetConnection()
	frames := make(chan inboundFrame, maxPendingEuroscopeFrames)
	var pendingBytes atomic.Int64
	if sender, ok := client.(interface{ StopSending() }); ok {
		replyToClose := conn.CloseHandler()
		conn.SetCloseHandler(func(code int, text string) error {
			if isGracefulCloseCode(code) {
				sender.StopSending()
			}
			return replyToClose(code, text)
		})
	}

	pongs := make(chan struct{}, 1)
	setPongHandler(conn, pongWait, func() error {
		if !client.IsAuthenticated() {
			return errors.New("physical transport authentication expired")
		}
		select {
		case pongs <- struct{}{}:
		default:
		}
		return nil
	})
	// Presence writes can contend for the same database or locks as commands.
	// Coalesce them independently of both socket I/O and data frame processing.
	presenceCtx, stopPresence := context.WithCancel(ctx)
	go func() {
		for {
			select {
			case <-presenceCtx.Done():
				return
			case <-pongs:
				refreshCtx, stop := context.WithTimeout(presenceCtx, constants.PingPeriod)
				err := client.HandlePong(refreshCtx)
				stop()
				if err != nil && presenceCtx.Err() == nil {
					slog.Warn("Failed to refresh EuroScope presence after pong", "cid", client.GetCid(), "error", err)
				}
			}
		}
	}()
	go func() {
		err := readEuroscopeFrames(ctx, client, frames, &pendingBytes)
		stopPresence()
		_ = conn.Close()
		var closeErr *websocket.CloseError
		if !clientIsDraining(client) && errors.As(err, &closeErr) && isGracefulCloseCode(closeErr.Code) {
			// A close control frame follows the data frames already read from
			// the peer. Keep their authority until ordered processing finishes.
			timer := time.NewTimer(closeDrainWait)
			defer timer.Stop()
			close(frames)
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				slog.Warn("EuroScope websocket close drain timed out", "cid", client.GetCid())
			}
		} else {
			defer close(frames)
		}
		draining := clientIsDraining(client)
		// Fence position jobs before waking ReadPump, whose cleanup can flush
		// queued work. Application shutdown owns its separate position drain.
		if !draining && dispatcher != nil {
			dispatcher.Cancel()
		}
		cancel()
		if !draining {
			_ = client.Close()
		}
	}()
	return func() (inboundFrame, bool) {
		select {
		case frame, ok := <-frames:
			pendingBytes.Add(-int64(len(frame.payload)))
			return frame, ok
		case <-ctx.Done():
			return inboundFrame{}, false
		}
	}
}

func readEuroscopeFrames(ctx context.Context, client Client, frames chan<- inboundFrame, pendingBytes *atomic.Int64) error {
	for {
		frame, err := readFrame(client)
		if err != nil {
			return err
		}
		if ctx.Err() != nil || clientIsDraining(client) {
			return nil
		}
		size := int64(len(frame.payload))
		// Allow a single large frame, such as a full sync. Bound the total
		// backlog alongside the frame count while a handler is busy.
		pending := pendingBytes.Add(size)
		if pending <= maxPendingEuroscopeBytes || pending == size {
			select {
			case frames <- frame:
				continue
			default:
			}
		}
		slog.Warn("EuroScope websocket receive backlog full", append(ConnectionLogAttrs(client.GetConnection()), "cid", client.GetCid(), "queued_frames", len(frames), "queued_bytes", pending-size)...)
		return nil
	}
}
