package euroscope

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	"FlightStrips/internal/metrics"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events"
	eventseuroscope "FlightStrips/pkg/events/euroscope"
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	gorilla "github.com/gorilla/websocket"
)

type Client struct {
	aircraftSelectionMu sync.Mutex
	aircraftSelection   *aircraftSelectionState

	privateMessageResults atomic.Bool

	announced    atomic.Bool
	roleEligible atomic.Bool
	// occupancySent is set once this client was sent runway occupancy.
	occupancySent     atomic.Bool
	executionMu       sync.Mutex
	executions        map[string]commandExecution
	registered        chan struct{}
	registrationOnce  sync.Once
	transport         *pluginTransport
	membership        *eventseuroscope.MembershipContext // immutable incarnation; epoch is captured separately
	applyMu           sync.RWMutex
	workflow          *airportworkflow.Bound
	definition        *config.AirportDefinition
	frequencyMessages atomic.Bool
	vacsRelay         atomic.Bool
	draining          atomic.Bool
	positionEpoch     atomic.Uint64
	dispatcherMu      sync.Mutex
	dispatcherOnce    sync.Once
	dispatcher        *shared.PositionDispatcher
	conn              *gorilla.Conn
	session           int32
	sessionName       string
	send              chan events.OutgoingMessage
	closeOnce         sync.Once
	closed            chan struct{}
	peerClosing       atomic.Bool
	hub               *Hub
	userMu            sync.RWMutex
	user              shared.AuthenticatedUser

	identityMu sync.RWMutex
	position   string
	callsign   string
	airport    string
	version    string
	observer   bool
	localIP    string

	flightPlanCacheMu     sync.Mutex
	positionProcessLocks  map[string]*sync.Mutex
	declinedStrips        map[string]*eventseuroscope.Strip
	stripUpdateCache      map[string]eventseuroscope.Strip
	assignedSquawkCache   map[string]string
	positionUpdateCache   map[string]cachedAircraftPosition
	pendingPositions      map[string]*pendingPositionUpdate
	positionCoalesceDelay time.Duration
}

type clientIdentity struct {
	position string
	callsign string
	observer bool
	localIP  string
}

func (c *Client) registrationComplete() {
	if c.registered != nil {
		c.registrationOnce.Do(func() { close(c.registered) })
	}
}

const defaultPositionCoalesceDelay = time.Second

type cachedAircraftPosition struct {
	lat      float64
	lon      float64
	altitude int32
}

type pendingPositionUpdate struct {
	fence      func(context.Context) context.Context
	receivedAt time.Time
	callsign   string
	position   cachedAircraftPosition
	timer      *time.Timer
}

func (c *Client) identitySnapshot() clientIdentity {
	c.identityMu.RLock()
	defer c.identityMu.RUnlock()
	return clientIdentity{
		position: c.position,
		callsign: c.callsign,
		observer: c.observer,
		localIP:  c.localIP,
	}
}

func (c *Client) updateIdentity(position, callsign string, observer bool, localIP string) {
	c.identityMu.Lock()
	c.position = position
	c.callsign = callsign
	c.observer = observer
	c.localIP = localIP
	c.identityMu.Unlock()
}

func (c *Client) GetSendChannel() chan events.OutgoingMessage {
	return c.send
}

// StopSending stops outbound messages after a peer close while accepted
// inbound commands still have authority to finish.
func (c *Client) StopSending() {
	c.peerClosing.Store(true)
}

func (c *Client) Enqueue(message events.OutgoingMessage) bool {
	if c.peerClosing.Load() {
		return false
	}
	if _, ok := message.(eventseuroscope.SessionInfoEvent); ok {
		c.announced.Store(true)
	}
	if c.membership != nil {
		if c.isClosed() {
			return false
		}
		typed, ok := message.(eventseuroscope.OutgoingMessage)
		if !ok {
			return false
		}
		return c.transport.root.Enqueue(eventseuroscope.NewScopedMessage(c.wireContext(), typed))
	}
	select {
	case <-c.closed:
		return false
	case c.send <- message:
		return true
	default:
		if !c.peerClosing.Load() {
			c.disconnectSlowConsumer()
		}
		return false
	}
}

func (c *Client) disconnectSlowConsumer() {
	shouldUnregister := false
	c.closeOnce.Do(func() {
		close(c.closed)
		c.positionEpoch.Add(1)
		shouldUnregister = true
	})
	if !shouldUnregister {
		return
	}

	// sessionName and airport are only ever set when the client is constructed,
	// so they are safe to read here. callsign is rewritten by handleLoginEvent on
	// the client's own read goroutine and must not be read from the hub goroutine.
	metrics.RecordSlowConsumerDisconnect(context.Background(), c.sessionName, c.airport, c.GetSource())
	slog.Warn("Disconnecting slow websocket client",
		slog.String("source", c.GetSource()),
		slog.String("cid", c.GetCid()),
		slog.Int("session", int(c.session)),
		slog.Int("queue_capacity", cap(c.send)),
	)

	if c.hub != nil {
		go c.hub.Unregister(c)
		return
	}

	_ = c.Close()
}

func (c *Client) Close() error {
	if c.closed != nil {
		c.closeOnce.Do(func() {
			close(c.closed)
			c.positionEpoch.Add(1)
		})
	}
	c.stopPendingPositionUpdates()
	if c.transport != nil && c.membership != nil {
		return nil
	}
	c.dispatcherMu.Lock()
	if c.dispatcher != nil {
		c.dispatcher.Cancel()
	}
	c.dispatcherMu.Unlock()
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *Client) GetCid() string {
	c.userMu.RLock()
	defer c.userMu.RUnlock()
	return c.user.GetCid()
}

func (c *Client) GetCallsign() string {
	return c.identitySnapshot().callsign
}

func (c *Client) GetAirport() string {
	return c.airport
}

func (c *Client) GetPosition() string {
	return c.identitySnapshot().position
}

func (c *Client) GetSession() int32 {
	return c.session
}

func (c *Client) GetSessionName() string {
	return c.sessionName
}

func (c *Client) GetSource() string {
	return "euroscope"
}

func (c *Client) GetVersion() string {
	return c.version
}

func (c *Client) GetConnection() *gorilla.Conn {
	return c.conn
}

func (c *Client) IsAuthenticated() bool {
	if c.transport != nil && c.transport.root != c {
		return c.transport.root.IsAuthenticated()
	}
	c.userMu.RLock()
	defer c.userMu.RUnlock()
	return c.user.IsValid()
}

func (c *Client) SetUser(user shared.AuthenticatedUser) {
	c.userMu.Lock()
	defer c.userMu.Unlock()
	c.user = user
}

func (c *Client) CanHandleMessage(messageType string) error {
	if c.transport != nil && c.membership == nil {
		if messageType == "token" || messageType == "control" {
			return nil
		}
		return shared.RejectAction("operational message requires an airport membership")
	}
	if !c.identitySnapshot().observer || messageType == "token" || messageType == "login" || messageType == "runway" || messageType == "aircraft_selection" {
		return nil
	}

	return shared.RejectAction("observer Euroscope clients cannot publish operational data")
}

// HandlePong handles pong messages from the client
func (c *Client) HandlePong(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.transport != nil && !c.IsAuthenticated() {
		return errors.New("physical transport authentication expired")
	}
	if c.transport != nil && c.membership == nil {
		// Use registered members so an admission holding the transport lock
		// cannot block refreshes for existing memberships.
		clients := c.hub.clientsSnapshot()
		var refreshes sync.WaitGroup
		errs := make([]error, len(clients))
		for i, member := range clients {
			if member.transport == c.transport && member.membership != nil {
				refreshes.Go(func() { errs[i] = member.HandlePong(ctx) })
			}
		}
		refreshes.Wait()
		return errors.Join(errs...)
	}
	if err := waitForPresenceLock(ctx, c.applyMu.TryRLock); err != nil {
		return err
	}
	defer c.applyMu.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.isClosed() {
		return nil
	}
	if c.transport != nil && !c.IsAuthenticated() {
		return errors.New("physical transport authentication expired")
	}
	if c.membership != nil && c.identitySnapshot().observer {
		return nil
	}
	// Update the last seen timestamp in the database
	controllerRepo := c.hub.server.GetControllerRepository()
	if c.membership != nil {
		if writer, ok := controllerRepo.(membershipControllerWriter); ok {
			rowLock := c.hub.controllerRowLock(c.airport, c.sessionName, c.GetCallsign())
			if err := waitForPresenceLock(ctx, rowLock.TryLock); err != nil {
				return err
			}
			defer rowLock.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			if !c.IsAuthenticated() {
				return errors.New("physical transport authentication expired")
			}
			projection, exists := c.hub.controllerPresence(c.airport, c.sessionName, c.GetCallsign(), nil)
			if !exists {
				return nil
			}
			return writer.UpsertMembershipController(ctx, presenceRow(c.session, c.GetCallsign(), projection), true)
		}
	}
	now := time.Now().UTC()
	var count int64
	var err error
	if repo, ok := controllerRepo.(interface {
		SetEuroscopeMembershipSeen(context.Context, string, int32, string, *time.Time) (int64, error)
	}); ok {
		count, err = repo.SetEuroscopeMembershipSeen(ctx, c.GetCid(), c.session, c.GetCallsign(), &now)
	} else {
		count, err = controllerRepo.SetEuroscopeSeen(ctx, c.GetCid(), c.session, &now)
	}

	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("failed to update last seen timestamp")
	}
	return nil
}

// RecordMessage records an incoming message if recording is enabled
func (c *Client) RecordMessage(rawMessage []byte) {
	c.hub.recordMessage(c.session, rawMessage)
}

func cachedOperationalStrip(strip eventseuroscope.Strip) eventseuroscope.Strip {
	normalized := proto.Clone(&strip).(*eventseuroscope.Strip)
	if normalized.Position != nil {
		normalized.Position.Lat = 0
		normalized.Position.Lon = 0
		normalized.Position.Altitude = 0
	}
	return *normalized
}

func flightPlanCacheKey(callsign string) string {
	return strings.ToUpper(strings.TrimSpace(callsign))
}

func (c *Client) positionProcessLock(callsign string) *sync.Mutex {
	key := flightPlanCacheKey(callsign)
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	if c.positionProcessLocks == nil {
		c.positionProcessLocks = make(map[string]*sync.Mutex)
	}
	if lock := c.positionProcessLocks[key]; lock != nil {
		return lock
	}
	lock := &sync.Mutex{}
	c.positionProcessLocks[key] = lock
	return lock
}

func (c *Client) hasCachedOperationalStrip(strip eventseuroscope.Strip) bool {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	cached, ok := c.stripUpdateCache[flightPlanCacheKey(strip.Callsign)]
	normalized := cachedOperationalStrip(strip)
	return ok && proto.Equal(&cached, &normalized)
}

// Position messages contain no flight plan. Retain the latest declined plan
// until it can be admitted, a flight disconnects or the master changes.
func (c *Client) recordAdmission(strip eventseuroscope.Strip, admitted bool) {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()
	key := flightPlanCacheKey(strip.Callsign)
	if admitted {
		delete(c.declinedStrips, key)
		return
	}
	delete(c.stripUpdateCache, key)
	if c.declinedStrips == nil {
		c.declinedStrips = make(map[string]*eventseuroscope.Strip)
	}
	c.declinedStrips[key] = proto.Clone(&strip).(*eventseuroscope.Strip)
}

func (c *Client) rememberOperationalStrip(strip eventseuroscope.Strip) {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	if c.stripUpdateCache == nil {
		c.stripUpdateCache = make(map[string]eventseuroscope.Strip)
	}
	if c.assignedSquawkCache == nil {
		c.assignedSquawkCache = make(map[string]string)
	}
	if c.positionUpdateCache == nil {
		c.positionUpdateCache = make(map[string]cachedAircraftPosition)
	}
	key := flightPlanCacheKey(strip.Callsign)
	if pending := c.pendingPositions[key]; pending != nil {
		pending.timer.Stop()
		delete(c.pendingPositions, key)
	}
	c.stripUpdateCache[key] = cachedOperationalStrip(strip)
	c.assignedSquawkCache[key] = strip.AssignedSquawk
	c.positionUpdateCache[key] = cachedPositionFromStrip(strip)
}

func (c *Client) hasCachedAssignedSquawk(callsign, squawk string) bool {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	cached, ok := c.assignedSquawkCache[flightPlanCacheKey(callsign)]
	return ok && cached == squawk
}

func (c *Client) rememberAssignedSquawk(callsign, squawk string) {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	if c.assignedSquawkCache == nil {
		c.assignedSquawkCache = make(map[string]string)
	}
	c.assignedSquawkCache[flightPlanCacheKey(callsign)] = squawk
}

func (c *Client) resetObservationCaches() {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()
	for _, pending := range c.pendingPositions {
		pending.timer.Stop()
	}
	c.pendingPositions = nil
	c.stripUpdateCache = nil
	c.declinedStrips = nil
	c.assignedSquawkCache = nil
	c.positionUpdateCache = nil
}

func (c *Client) forgetFlightPlanCache(callsign string) {
	processLock := c.positionProcessLock(callsign)
	processLock.Lock()
	defer processLock.Unlock()

	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	key := flightPlanCacheKey(callsign)
	if pending := c.pendingPositions[key]; pending != nil {
		pending.timer.Stop()
		delete(c.pendingPositions, key)
	}
	delete(c.declinedStrips, key)
	delete(c.stripUpdateCache, key)
	delete(c.assignedSquawkCache, key)
	delete(c.positionUpdateCache, key)
}

func (c *Client) rememberAircraftPosition(callsign string, position cachedAircraftPosition) {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()

	if c.positionUpdateCache == nil {
		c.positionUpdateCache = make(map[string]cachedAircraftPosition)
	}
	c.positionUpdateCache[flightPlanCacheKey(callsign)] = position
}

func (c *Client) processAircraftPosition(ctx context.Context, callsign string, position cachedAircraftPosition) error {
	resume := shared.SuspendPositionExecutionFor(ctx, "session_gate")
	endWait := shared.TracePositionWait(ctx, "session_gate")
	var release func()
	ctx, release = c.hub.enterSessionApplication(ctx, c.session)
	endWait()
	resume()
	defer release()
	if c.isClosed() || ctx.Err() != nil || !c.validPositionFence(ctx) {
		return context.Canceled
	}
	if c.hub.getMasterClient(c.session) != c {
		return context.Canceled
	}
	processLock := c.positionProcessLock(callsign)
	resumeProcess := shared.SuspendPositionExecutionFor(ctx, "aircraft_lock")
	endWait = shared.TracePositionWait(ctx, "aircraft_lock")
	processLock.Lock()
	endWait()
	resumeProcess()
	defer processLock.Unlock()

	key := flightPlanCacheKey(callsign)
	c.flightPlanCacheMu.Lock()
	if pending := c.pendingPositions[key]; pending != nil {
		pending.timer.Stop()
		delete(c.pendingPositions, key)
	}
	declined := c.declinedStrips[key]
	c.flightPlanCacheMu.Unlock()

	recoveredFromDisconnect := c.hub.cancelAircraftDisconnect(c.session, callsign)
	if syncer, ok := c.hub.stripService.(stripAdmissionSyncer); ok && declined != nil {
		strip := proto.Clone(declined).(*eventseuroscope.Strip)
		strip.Position = &eventseuroscope.Position{Lat: position.lat, Lon: position.lon, Altitude: position.altitude}
		ctx = shared.WithStripSyncController(shared.WithoutPositionBatching(ctx), c.GetCallsign())
		admitted, err := syncer.SyncStripAdmission(ctx, c.session, c.GetCid(), *strip, c.airport)
		if err != nil || !admitted {
			return err
		}
		c.recordAdmission(*strip, true)
		c.rememberOperationalStrip(*strip)
	} else if err := c.hub.stripService.UpdateAircraftPosition(
		ctx, c.session, callsign, position.lat, position.lon, position.altitude, c.airport,
	); err != nil {
		return err
	}
	c.rememberAircraftPosition(callsign, position)
	if recoveredFromDisconnect && c.hub.server != nil && c.hub.server.GetFrontendHub() != nil {
		shared.PublishStripUpdate(ctx, c.hub.server.GetFrontendHub(), c.session, callsign)
	}
	return nil
}

func (c *Client) queuePositionOnlyUpdate(ctx context.Context, strip eventseuroscope.Strip) {
	key := flightPlanCacheKey(strip.Callsign)
	position := cachedPositionFromStrip(strip)

	c.flightPlanCacheMu.Lock()
	if cached, ok := c.positionUpdateCache[key]; ok && cached == position {
		c.flightPlanCacheMu.Unlock()
		return
	}
	if pending := c.pendingPositions[key]; pending != nil {
		pending.position = position
		pending.receivedAt = shared.ReceiptTime(ctx, time.Now)
		pending.fence = c.PositionFence()
		c.flightPlanCacheMu.Unlock()
		return
	}
	if c.pendingPositions == nil {
		c.pendingPositions = make(map[string]*pendingPositionUpdate)
	}
	delay := c.positionCoalesceDelay
	if delay <= 0 {
		delay = defaultPositionCoalesceDelay
	}
	pending := &pendingPositionUpdate{callsign: strip.Callsign, position: position, receivedAt: shared.ReceiptTime(ctx, time.Now), fence: c.PositionFence()}
	pending.timer = time.AfterFunc(delay, func() { c.flushPositionOnlyUpdate(key) })
	c.pendingPositions[key] = pending
	c.flightPlanCacheMu.Unlock()
}

func cachedPositionFromStrip(strip eventseuroscope.Strip) cachedAircraftPosition {
	if strip.Position == nil {
		return cachedAircraftPosition{}
	}
	return cachedAircraftPosition{
		lat: strip.Position.Lat, lon: strip.Position.Lon, altitude: strip.Position.Altitude,
	}
}

func (c *Client) PositionReceived(callsign string) {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()
	key := flightPlanCacheKey(callsign)
	if pending := c.pendingPositions[key]; pending != nil {
		pending.timer.Stop()
		delete(c.pendingPositions, key)
	}
}

func (c *Client) flushPositionOnlyUpdate(key string) {
	c.flightPlanCacheMu.Lock()
	pending := c.pendingPositions[key]
	c.flightPlanCacheMu.Unlock()
	if pending == nil {
		return
	}
	dispatcher := c.PositionDispatcher()
	_ = dispatcher.Submit(context.Background(), strconv.Itoa(int(c.session))+"/"+key, func(ctx context.Context) { c.applyPendingPosition(ctx, key, pending) })
}

func (c *Client) applyPendingPosition(ctx context.Context, key string, expected *pendingPositionUpdate) {
	if expected.fence != nil {
		ctx = expected.fence(ctx)
	}
	resume := shared.SuspendPositionExecutionFor(ctx, "session_gate")
	endWait := shared.TracePositionWait(ctx, "session_gate")
	var release func()
	ctx, release = c.hub.enterSessionApplication(ctx, c.session)
	endWait()
	resume()
	defer release()
	if c.hub.getMasterClient(c.session) != c || c.isClosed() || ctx.Err() != nil || !c.validPositionFence(ctx) {
		return
	}
	processLock := c.positionProcessLock(key)
	resumeProcess := shared.SuspendPositionExecutionFor(ctx, "aircraft_lock")
	endWait = shared.TracePositionWait(ctx, "aircraft_lock")
	processLock.Lock()
	endWait()
	resumeProcess()
	defer processLock.Unlock()

	c.flightPlanCacheMu.Lock()
	pending := c.pendingPositions[key]
	if pending == nil || pending != expected {
		c.flightPlanCacheMu.Unlock()
		return
	}
	delete(c.pendingPositions, key)
	if cached, ok := c.positionUpdateCache[key]; ok && cached == pending.position {
		c.flightPlanCacheMu.Unlock()
		return
	}
	c.flightPlanCacheMu.Unlock()

	if c.hub == nil || c.hub.stripService == nil || c.isClosed() {
		return
	}
	ctx = shared.WithReceiptTime(ctx, pending.receivedAt)
	ctx = shared.WithWebsocketMessageState(ctx, &shared.WebsocketMessageState{MessageType: "coalesced_position"})
	if err := c.hub.stripService.UpdateAircraftPosition(
		ctx, c.session, pending.callsign,
		pending.position.lat, pending.position.lon, pending.position.altitude, c.airport,
	); err != nil {
		slog.WarnContext(ctx, "Failed to process coalesced full-strip position update",
			slog.String("callsign", pending.callsign), slog.Any("error", err))
		return
	}
	c.rememberAircraftPosition(pending.callsign, pending.position)
}

func (c *Client) stopPendingPositionUpdates() {
	c.flightPlanCacheMu.Lock()
	defer c.flightPlanCacheMu.Unlock()
	for key, pending := range c.pendingPositions {
		pending.timer.Stop()
		delete(c.pendingPositions, key)
	}
}

func (c *Client) isClosed() bool {
	if c.transport != nil && c.membership != nil && c.transport.root.isClosed() {
		return true
	}
	if c.closed == nil {
		return false
	}
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

// PositionDispatcher is lazily created after authentication. Database batching
// is the default while lifecycle execution remains serial; operators can set
// POSITION_DB_BATCHING_ENABLED=false for an immediate per-report rollback.
func (c *Client) PositionDispatcher() *shared.PositionDispatcher {
	if c.transport != nil && c.membership != nil {
		return c.transport.root.PositionDispatcher()
	}
	c.dispatcherMu.Lock()
	defer c.dispatcherMu.Unlock()
	c.dispatcherOnce.Do(func() {
		workers := 1
		if os.Getenv("POSITION_CONCURRENCY_ENABLED") == "true" {
			workers = 4
		}
		if raw := os.Getenv("POSITION_WORKERS_PER_CLIENT"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 8 {
				workers = n
			}
		}
		if os.Getenv("POSITION_DB_BATCHING_ENABLED") != "false" {
			c.dispatcher = shared.NewBatchPositionDispatcher(workers, 256, c.hub.positionBudget, postgres.NewPositionBatch)
		} else {
			c.dispatcher = shared.NewPositionDispatcher(workers, 256, c.hub.positionBudget)
		}
		if c.isClosed() {
			c.dispatcher.Cancel()
		}
	})
	return c.dispatcher
}

// Capture the authority epoch at receipt, so losing and regaining master status
// cannot resurrect work accepted under an earlier election.
type positionFenceKey struct{}
type positionFence struct {
	master  bool
	epoch   uint64
	session int32
}

func (c *Client) PositionFence() func(context.Context) context.Context {
	c.hub.masterMu.RLock()
	f := positionFence{c.hub.master[c.session] == c, c.positionEpoch.Load(), c.session}
	c.hub.masterMu.RUnlock()
	return func(ctx context.Context) context.Context { return context.WithValue(ctx, positionFenceKey{}, f) }
}
func (c *Client) validPositionFence(ctx context.Context) bool {
	f, ok := ctx.Value(positionFenceKey{}).(positionFence)
	return !ok || (f.master && f.epoch == c.positionEpoch.Load() && f.session == c.session)
}

func (c *Client) IsDraining() bool {
	return c.draining.Load() || (c.hub != nil && c.hub.draining.Load())
}

func (c *Client) userSnapshot() shared.AuthenticatedUser {
	c.userMu.RLock()
	defer c.userMu.RUnlock()
	return c.user
}

func (c *Client) PrepareControllerActionContext(ctx context.Context) (context.Context, error) {
	if c == nil {
		return ctx, nil
	}
	if c.hub == nil {
		return ctx, shared.RejectAction("own plugin binding is unavailable")
	}
	binding := &commandBinding{hub: c.hub, client: c, session: c.session, cid: c.GetCid(), requireReady: true}
	return shared.WithHumanCommand(ctx, binding)
}

// The hub publication queue captures the epoch before fan-out. A delayed hub
// dispatch cannot stamp an old observation with the replacement master's epoch.
func (c *Client) enqueueAtEpoch(message eventseuroscope.OutgoingMessage, epoch uint64, fixed bool) bool {
	if c.membership == nil || !fixed {
		return c.Enqueue(message)
	}
	if c.isClosed() {
		return false
	}
	scope := c.wireContext()
	scope.MasterEpoch = epoch
	return c.transport.root.Enqueue(eventseuroscope.NewScopedMessage(scope, message))
}
