package euroscope

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/aman"
	"FlightStrips/internal/config"
	"FlightStrips/internal/dependencies"
	"FlightStrips/internal/metrics"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testing/recorder"
	"FlightStrips/internal/websocket"
	"FlightStrips/pkg/events"
	"FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gorilla "github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
)

type internalMessage struct {
	epoch      uint64
	fixedEpoch bool
	target     *Client
	session    int32
	airport    string
	message    euroscope.OutgoingMessage
	cid        *string
}

const (
	hubSendQueueSize    = 256
	clientSendQueueSize = 256

	// hubSource labels this hub's dispatch and back-pressure metrics.
	hubSource = "euroscope"
)

type Hub struct {
	coverage              *CoverageCoordinator // application-owned, installed before workers start
	controllerRows        sync.Map             // airport/environment/callsign admission and detach
	workflows             *airportworkflow.Registry
	airports              *config.AirportRegistry
	done                  chan struct{}
	draining              atomic.Bool
	positionBudget        chan struct{}
	server                shared.Server
	stripService          shared.StripService
	controllerService     shared.ControllerService
	pdcService            shared.PdcService
	authenticationService shared.AuthenticationService
	clientsMu             sync.RWMutex
	clients               map[*Client]bool
	transports            map[*Client]bool

	// airportClientsMu guards airportClientCount for concurrent reads from other goroutines.
	airportClientsMu   sync.RWMutex
	airportClientCount map[string]int // airport → number of connected ES clients
	observerCidMu      sync.RWMutex
	observerByCid      map[string]bool
	localIPMu          sync.RWMutex
	localIPByClient    map[string]string // key: "<sessionID>:<cid>"

	send chan internalMessage

	register   chan *Client
	unregister chan *Client

	masterMu         sync.RWMutex
	sessionElections sync.Map // int32 -> *sessionElection; no operational I/O under global locks
	master           map[int32]*Client
	masterCallsigns  sync.Map // map[int32]string — concurrent-safe callsign of master per session
	masterCids       sync.Map // map[int32]string — concurrent-safe CID of master per session

	handlers shared.MessageHandlers[euroscope.EventType, *Client]

	// Recording support
	recorders map[int32]*recorder.Recorder // One recorder per session

	// Offline timer support — cancellable per-position delayed offline processing
	offlineMu     sync.Mutex
	offlineTimers map[string]*offlineTimerEntry // key: "<sessionID>:<positionName>"

	// Aircraft disconnect timer support — delays strip removal to survive master transitions
	aircraftDisconnectMu       sync.Mutex
	aircraftDisconnectTimers   map[string]*aircraftDisconnectEntry // key: "<sessionID>:<callsign>"
	aircraftDisconnects        map[string]struct{}                 // completed retained-strip tombstones
	aircraftDisconnectRetainer func(context.Context, int32, string) bool

	// Session update debouncer — batches UpdateSectors/UpdateLayouts/UpdateRoutes calls
	// so concurrent offline timers produce a single recalculation per session.
	sessionUpdateMu     sync.Mutex
	sessionUpdateTimers map[int32]*sessionUpdatePending

	pendingOnlineMu             sync.Mutex
	pendingOnlineOrchestrations map[string]struct{}

	// syncedSessions tracks sessions that have completed at least one full EuroScope sync.
	// Frontends connecting before the first sync see a waiting screen instead of stale data.
	syncedSessions sync.Map // map[int32]struct{}

	runwayStateMu sync.RWMutex
	runwayStates  map[string]*clientRunwayState

	squawkThrottle *squawkThrottle
	amanGainLoss   AMANGainLossProvider
	amanHoldingEAT AMANHoldingEATProvider
	amanRouteFacts AMANRouteFactReporter
}

// AMANGainLossProvider returns the latest complete persisted tag replacement.
// Reconnect uses this same read path; there is no subscription or resnapshot
// protocol.
type AMANGainLossProvider interface {
	CurrentAMANGainLoss(context.Context, string) (euroscope.AMANGainLossEvent, error)
}

// AMANHoldingEATProvider returns the currently required TopSky holding EAT
// pulses for an airport. It is used both for live updates and reconnect repair.
type AMANHoldingEATProvider interface {
	CurrentAMANHoldingEAT(context.Context, string) ([]euroscope.HoldEvent, error)
}

type AMANRouteFactReporter interface {
	ReportDirectTo(context.Context, int32, string, string, string, *string, time.Time) error
	ReportSpeed(context.Context, int32, string, string, string, string, time.Time) error
}

// SetAircraftDisconnectRetainer installs an optional source-of-truth check
// used by the delayed EuroScope disconnect cleanup.
func (hub *Hub) SetAircraftDisconnectRetainer(retainer func(context.Context, int32, string) bool) {
	hub.aircraftDisconnectMu.Lock()
	hub.aircraftDisconnectRetainer = retainer
	hub.aircraftDisconnectMu.Unlock()
}

func (hub *Hub) markEuroscopeSeen(ctx context.Context, session int32, callsign string) {
	if hub.server == nil || hub.server.GetStripRepository() == nil {
		return
	}
	err := hub.server.GetStripRepository().MarkEuroscopeSeen(ctx, session, callsign)
	shared.AddDBOperations(ctx, 1)
	if err != nil {
		slog.WarnContext(ctx, "Failed to record EuroScope strip presence",
			slog.String("callsign", callsign),
			slog.Int("session", int(session)),
			slog.Any("error", err))
	}
}

type HubDependencies struct {
	Strips         shared.StripService
	Controllers    shared.ControllerService
	Authentication shared.AuthenticationService
	AMANGainLoss   AMANGainLossProvider
	AMANHoldingEAT AMANHoldingEATProvider
	AMANRouteFacts AMANRouteFactReporter
}

func NewHub(deps HubDependencies) (*Hub, error) {
	if dependencies.IsNil(deps.Strips) {
		return nil, errors.New("EuroScope hub requires strip service")
	}
	if dependencies.IsNil(deps.Controllers) {
		return nil, errors.New("EuroScope hub requires controller service")
	}
	if dependencies.IsNil(deps.Authentication) {
		return nil, errors.New("EuroScope hub requires authentication service")
	}

	handlers := shared.NewMessageHandlers[euroscope.EventType, *Client]()

	handlers.Add(euroscope.AircraftSelection, handleAircraftSelection)
	handlers.Add(euroscope.Control, handleControlEvent)
	handlers.Add(euroscope.Authentication, handleTokenEvent)
	handlers.Add(euroscope.ControllerOnline, handleControllerOnline)
	handlers.Add(euroscope.ControllerOffline, handleControllerOffline)
	handlers.Add(euroscope.CommunicationType, handleCommunicationType)
	handlers.Add(euroscope.AssignedSquawk, handleAssignedSquawk)
	handlers.Add(euroscope.Squawk, handleSquawk)
	handlers.Add(euroscope.GroundState, handleGroundState)
	handlers.Add(euroscope.ClearedFlag, handleClearedFlag)
	handlers.Add(euroscope.Stand, handleStand)
	handlers.Add(euroscope.Hold, handleHold)
	handlers.Add(euroscope.FsScratchPad, handleFsScratchPad)
	handlers.Add(euroscope.RequestedAltitude, handleRequestedAltitude)
	handlers.Add(euroscope.ClearedAltitude, handleClearedAltitude)
	handlers.Add(euroscope.PositionUpdate, handlePositionUpdate)
	handlers.Add(euroscope.SetHeading, handleSetHeading)
	handlers.Add(euroscope.AircraftDisconnected, handleAircraftDisconnected)
	handlers.Add(euroscope.Sync, handleSync)
	handlers.Add(euroscope.StripUpdate, handleStripUpdateEvent)
	handlers.Add(euroscope.RunwayType, handleRunways)
	handlers.AddAction(euroscope.CdmTobtUpdate, handleCdmTobtUpdate)
	handlers.AddAction(euroscope.CdmDeiceUpdate, handleCdmDeiceUpdate)
	handlers.AddAction(euroscope.CdmManualCtot, handleCdmManualCtot)
	handlers.AddAction(euroscope.CdmCtotRemove, handleCdmCtotRemove)
	handlers.AddAction(euroscope.CdmReady, handleCdmReady)
	handlers.AddAction(euroscope.CdmAsrtToggle, handleCdmAsrtToggle)
	handlers.AddAction(euroscope.CdmTsacUpdate, handleCdmTsacUpdate)
	handlers.Add(euroscope.TrackingControllerChanged, handleTrackingControllerChanged)
	handlers.Add(euroscope.CoordinationReceived, handleCoordinationReceived)
	handlers.AddAction(euroscope.SendPrivateMessage, handleSendPrivateMessage)
	handlers.Add(euroscope.FrequencyMessageResult, handleFrequencyMessageResult)
	handlers.Add(euroscope.PrivateMessageResult, handlePrivateMessageResult)
	handlers.Add(euroscope.VacsResult, handleVacsResult)
	if deps.AMANRouteFacts != nil {
		handlers.Add(euroscope.AMANRouteFact, handleAMANRouteFact)
	}

	hub := &Hub{
		register:                    make(chan *Client),
		unregister:                  make(chan *Client),
		done:                        make(chan struct{}),
		clients:                     make(map[*Client]bool),
		send:                        make(chan internalMessage, hubSendQueueSize),
		master:                      make(map[int32]*Client),
		handlers:                    handlers,
		stripService:                deps.Strips,
		controllerService:           deps.Controllers,
		authenticationService:       deps.Authentication,
		amanGainLoss:                deps.AMANGainLoss,
		amanHoldingEAT:              deps.AMANHoldingEAT,
		amanRouteFacts:              deps.AMANRouteFacts,
		recorders:                   make(map[int32]*recorder.Recorder),
		offlineTimers:               make(map[string]*offlineTimerEntry),
		aircraftDisconnectTimers:    make(map[string]*aircraftDisconnectEntry),
		aircraftDisconnects:         make(map[string]struct{}),
		sessionUpdateTimers:         make(map[int32]*sessionUpdatePending),
		pendingOnlineOrchestrations: make(map[string]struct{}),
		airportClientCount:          make(map[string]int),
		observerByCid:               make(map[string]bool),
		localIPByClient:             make(map[string]string),
		runwayStates:                make(map[string]*clientRunwayState),
	}
	hub.squawkThrottle = newSquawkThrottle(defaultSquawkRequestInterval, hub.readAssignedSquawk, hub.dispatchGenerateSquawkRequest)

	return hub, nil
}

func (hub *Hub) RegisterPDCHandlers(service shared.PdcService) error {
	if dependencies.IsNil(service) {
		return errors.New("EuroScope hub requires PDC service when registering PDC handlers")
	}
	hub.pdcService = service
	hub.handlers.AddAction(euroscope.IssuePdcClearance, handleIssuePdcClearance)
	hub.handlers.AddAction(euroscope.PdcRevertToVoice, handlePdcRevertToVoice)
	return nil
}

func (hub *Hub) Register(client *Client) {
	select {
	case hub.register <- client:
	case <-hub.done:
		_ = client.Close()
	}
}

func (hub *Hub) Unregister(client *Client) {
	select {
	case hub.unregister <- client:
	case <-hub.done:
		_ = client.Close()
	}
}

func (hub *Hub) Broadcast(session int32, message euroscope.OutgoingMessage) {
	hub.publish(internalMessage{
		session: session,
		message: message,
		cid:     nil,
	})
}

// PublishAMANGainLoss broadcasts a complete replacement only to authenticated
// EuroScope connections for the event airport.
func (hub *Hub) PublishAMANGainLoss(event euroscope.AMANGainLossEvent, session ...int32) {
	if len(session) > 0 && session[0] > 0 {
		hub.publish(internalMessage{session: session[0], message: event})
		return
	}
	hub.publish(internalMessage{airport: event.Airport, message: event})
}

// PublishAMANHoldingEAT sends authoritative holding release times to all
// operational EuroScope clients for the airport. Each plugin independently
// verifies that it is tracking the aircraft before producing the TopSky pulse.
func (hub *Hub) PublishAMANHoldingEAT(airport string, updates []euroscope.HoldEvent, session ...int32) {
	for _, update := range updates {
		if len(session) > 0 && session[0] > 0 {
			hub.publish(internalMessage{session: session[0], message: update})
		} else {
			hub.publish(internalMessage{airport: airport, message: update})
		}
	}
}

func (hub *Hub) Send(session int32, cid string, message euroscope.OutgoingMessage) {
	var target *Client
	for _, client := range hub.clientsSnapshot() {
		if client.session == session && client.GetCid() == cid && !client.isClosed() {
			if target != nil {
				return
			}
			target = client
		}
	}
	if target == nil {
		return
	}
	hub.publish(internalMessage{
		target:  target,
		session: session,
		message: message,
		cid:     &cid,
	})
}

// publish hands a message to the dispatch loop, measuring only the case where
// the queue is full. A publisher that has to wait here is being stalled by hub
// dispatch, so the wait is worth a metric while the common unblocked path stays
// a plain channel send.
func (hub *Hub) publish(message internalMessage) {
	if message.session > 0 {
		message.epoch = hub.election(message.session).epoch.Load()
		message.fixedEpoch = true
	}
	select {
	case <-hub.done:
		return
	case hub.send <- message:
		return
	default:
	}

	started := time.Now()
	select {
	case hub.send <- message:
	case <-hub.done:
		return
	}
	metrics.RecordHubPublishBlocked(context.Background(), hubSource, time.Since(started))
}

func (hub *Hub) OnRegister(client *Client) {
	hub.broadcastMasterInfo(client.session)
	identity := client.identitySnapshot()
	metrics.ConnectionOpened(context.Background(), client.sessionName, client.airport, "euroscope", identity.callsign, client.version)
	hub.setObserverCid(client.GetCid(), identity.observer)
	hub.setClientLocalIP(client.session, client.GetCid(), identity.localIP)
	hub.adjustAirportClientCount(client.airport, identity.observer, 1)
	hub.sendInitialAMANGainLoss(client)
	hub.sendInitialAMANHoldingEAT(client)
	go hub.sendInitialRunwayOccupancy(client)
	// Start recording if in record mode and not already recording this session
	if config.IsRecordMode() && !hub.IsRecording(client.session) {
		err := hub.StartRecording(client.session, client.airport, "LIVE", "Auto-recorded session")
		if err != nil {
			slog.Error("Failed to start recording", slog.Any("error", err))
		} else {
			// Set login info in the recorder
			if rec, ok := hub.recorders[client.session]; ok {
				rec.SetLoginInfo(identity.position, identity.callsign, 0) // range not stored in client
			}
		}
	}

	// Send BackendSync first, then delay, then SessionInfo
	go func() {
		if client.identitySnapshot().observer {
			client.roleEligible.Store(true)
			client.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoObserver})
			if hub.hasOperationalClientForSession(client.session) {
				hub.server.GetFrontendHub().CidOnline(client.session, client.GetCid())
			}
			return
		}

		for !hub.sendBackendSyncIfNeeded(client) {
			if client.isClosed() {
				return
			}
			select {
			case <-client.closed:
				return
			case <-time.After(2 * time.Second):
			}
		}
		time.Sleep(2 * time.Second)
		client.roleEligible.Store(true)
		isMaster, stillRegistered := hub.promoteRegisteredMasterIfPreferred(client)
		if !stillRegistered {
			return
		}
		if isMaster {
			hub.notifyObserverFrontendsOnline(client.session)
		} else {
			// For slaves, layouts are already calculated by the master; notify the frontend now.
			hub.server.GetFrontendHub().CidOnline(client.session, client.GetCid())
		}
	}()
}

func (hub *Hub) sendInitialAMANGainLoss(client *Client) {
	if hub.amanGainLoss != nil {
		event, err := hub.amanGainLoss.CurrentAMANGainLoss(aman.WithSession(context.Background(), client.session), client.airport)
		if err != nil {
			slog.Error("Failed to load initial AMAN gain/loss", slog.String("airport", client.airport), slog.Any("error", err))
		} else {
			client.Enqueue(event)
		}
	}
}

func (hub *Hub) sendInitialAMANHoldingEAT(client *Client) {
	if hub.amanHoldingEAT == nil || client.identitySnapshot().observer {
		return
	}
	ctx, release := hub.enterSessionApplication(context.Background(), client.session)
	defer release()
	events, err := hub.amanHoldingEAT.CurrentAMANHoldingEAT(aman.WithSession(ctx, client.session), client.airport)
	if err != nil {
		slog.Error("Failed to load initial AMAN holding EAT", slog.String("airport", client.airport), slog.Any("error", err))
		return
	}
	for _, event := range events {
		client.Enqueue(event)
	}
}

// sendBackendSyncIfNeeded fetches all existing strips for the client's session
// and sends a BackendSyncEvent to the client so it can apply the backend-authoritative
// state to EuroScope before assuming master or slave duties.
func (hub *Hub) sendBackendSyncIfNeeded(client *Client) bool {
	ctx, release := hub.enterSessionApplication(context.Background(), client.session)
	defer release()
	// The snapshot and every queued restoration message retain one election.
	// Shared text is ordered within this session without delaying other airports.
	election := hub.election(client.session)
	election.scratchPadMu.Lock()
	defer election.scratchPadMu.Unlock()
	stripRepo := hub.server.GetStripRepository()
	strips, err := stripRepo.List(ctx, client.session)
	if err != nil {
		slog.Error("Failed to fetch strips for backend sync", slog.Any("error", err))
		return false
	}

	if client.workflow == nil {
		slog.Warn("Backend sync requires a bound workflow", slog.Int("session", int(client.session)))
		return false
	}
	syncStrips := make([]*euroscope.BackendSyncStrip, 0, len(strips))
	for _, strip := range strips {
		if strip == nil {
			continue
		}
		scope := airportworkflow.Context{Session: client.session, Strip: airportworkflow.SnapshotOf(strip)}
		admission, decisionErr := client.workflow.Lifecycle(scope, airportworkflow.Lifecycle{Kind: airportworkflow.BackendAdmission})
		if decisionErr != nil {
			slog.Error("Backend sync workflow admission failed", slog.Any("error", decisionErr))
			return false
		}
		if !admission.Admit {
			if strip != nil {
				client.Enqueue(euroscope.FsScratchPadEvent{Callsign: strip.Callsign, Text: strip.FsScratchPad})
			}
			continue
		}
		entry := euroscope.BackendSyncStrip{
			Callsign:     strip.Callsign,
			Cleared:      strip.Cleared,
			Hold:         strip.Hold,
			HoldType:     strip.HoldType,
			HoldEat:      strip.HoldEat,
			FsScratchPad: strip.FsScratchPad,
		}
		if strip.AssignedSquawk != nil {
			entry.AssignedSquawk = *strip.AssignedSquawk
		}
		state, decisionErr := client.workflow.Observe(scope, airportworkflow.Observation{Kind: airportworkflow.BackendState})
		if decisionErr != nil {
			slog.Error("Backend sync workflow failed", slog.Any("error", decisionErr))
			return false
		}
		if state.ReconciledGroundState != nil {
			entry.GroundState = *state.ReconciledGroundState
		}
		if strip.Stand != nil {
			entry.Stand = *strip.Stand
		}
		if strip.PdcRequestRemarks != nil {
			entry.PdcRequestRemarks = *strip.PdcRequestRemarks
		}
		if strip.CdmData != nil {
			cdm := shared.BuildEuroscopeBackendSyncCdmData(strip.CdmData)
			entry.Cdm = &cdm
		}
		if strip.PdcState != "" {
			entry.PdcState = strip.PdcState
		}
		syncStrips = append(syncStrips, &entry)
	}

	lat, lon := config.GetAirportCoordinates()
	if hub.airports != nil {
		definition, ok := hub.airports.Lookup(client.airport)
		if !ok {
			return false
		}
		lat, lon = definition.Coordinates()
	}
	sent := client.Enqueue(euroscope.BackendSyncEvent{
		Strips:    syncStrips,
		Latitude:  lat,
		Longitude: lon,
	})
	slog.Debug("Sent backend sync to connecting EuroScope client",
		slog.String("cid", client.GetCid()),
		slog.Int("session", int(client.session)),
		slog.Int("strips", len(syncStrips)),
	)
	return sent
}

func (hub *Hub) GetMessageHandlers() shared.MessageHandlers[euroscope.EventType, *Client] {
	return hub.handlers
}

func (hub *Hub) DecodeAuthentication(frameType int, message []byte) (events.AuthenticationEvent, error) {
	if frameType != gorilla.BinaryMessage {
		return events.AuthenticationEvent{}, fmt.Errorf("EuroScope authentication must use a binary websocket frame")
	}
	var event euroscope.TokenEvent
	if err := euroscope.UnmarshalEvent(message, euroscope.Authentication, &event); err != nil {
		return events.AuthenticationEvent{}, err
	}
	return events.AuthenticationEvent{Token: event.Token, Version: event.Version, FrequencyMessages: event.FrequencyMessages, PrivateMessageResults: event.PrivateMessageResults, VacsRelay: event.VacsRelay, InstanceID: event.InstanceId}, nil
}

func (hub *Hub) GetServer() shared.Server {
	return hub.server
}

func (hub *Hub) SetServer(server shared.Server) {
	hub.server = server
	capacity := 8
	if pool := server.GetDatabasePool(); pool != nil {
		capacity = min(capacity, max(1, int(pool.Config().MaxConns)-2))
	}
	hub.positionBudget = make(chan struct{}, capacity)
}

// SetAirportRegistry binds immutable startup metadata before workers start.
func (hub *Hub) SetAirportRegistry(registry *config.AirportRegistry)    { hub.airports = registry }
func (hub *Hub) SetWorkflowRegistry(registry *airportworkflow.Registry) { hub.workflows = registry }

func (hub *Hub) SetControllerService(controllerService shared.ControllerService) {
	hub.controllerService = controllerService
}

func (hub *Hub) HandleNewConnection(conn *gorilla.Conn, user shared.AuthenticatedUser, authenticationEvent events.AuthenticationEvent) (*Client, error) {
	if hub.draining.Load() {
		return nil, context.Canceled
	}
	if strings.TrimSpace(authenticationEvent.InstanceID) == "" {
		return nil, errors.New("plugin instance identity is required")
	}
	client := &Client{conn: conn, send: make(chan events.OutgoingMessage, clientSendQueueSize), closed: make(chan struct{}), hub: hub, user: user, version: strings.TrimSpace(authenticationEvent.Version)}
	client.registered = make(chan struct{})
	client.frequencyMessages.Store(authenticationEvent.FrequencyMessages)
	client.privateMessageResults.Store(authenticationEvent.PrivateMessageResults)
	client.vacsRelay.Store(authenticationEvent.VacsRelay)
	client.transport = &pluginTransport{root: client, instance: authenticationEvent.InstanceID, generation: newGeneration(), members: make(map[string]*Client), connectionLogAttrs: websocket.ConnectionIdentityLogAttrs(conn)}
	hub.Register(client)
	select {
	case <-client.registered:
		if client.isClosed() {
			return nil, context.Canceled
		}
	case <-hub.done:
		client.Close()
		return nil, context.Canceled
	}
	return client, nil
}

func (hub *Hub) handleLogin(msg []byte, user shared.AuthenticatedUser) (event euroscope.LoginEvent, sessionID int32, err error) {
	err = proto.Unmarshal(msg, &event)
	if err != nil {
		return
	}

	sessionName := strings.ToUpper(strings.TrimSpace(event.Connection))
	if sessionName == "" {
		sessionName = "LIVE"
	}
	if sessionName == "PLAYBACK" {
		sessionName = sessionName + "_" + strconv.Itoa(rand.Int())
	}

	slog.Debug("Euroscope client logged in", slog.String("cid", user.GetCid()), slog.String("session", sessionName))
	event.Connection = sessionName

	session, err := hub.server.GetOrCreateSession(event.Airport, sessionName)
	if err != nil {
		return
	}

	// Since the login is sent on first logon and when a position is changed we need to check if the controller is
	// already in the database. It may also already be in the database if the master have synced it before a new
	// controller connects to FlightStrips

	controllerRepo := hub.server.GetControllerRepository()
	controller, err := controllerRepo.Get(context.Background(), event.Callsign, session.Id)

	cid := user.GetCid()
	now := time.Now().UTC()
	if errors.Is(err, pgx.ErrNoRows) {
		newController := &internalModels.Controller{
			Callsign:          event.Callsign,
			Session:           session.Id,
			Position:          event.Position,
			Observer:          event.Observer,
			Cid:               &cid,
			LastSeenEuroscope: &now,
		}

		err = controllerRepo.Create(context.Background(), newController)

		if err != nil {
			return event, session.Id, err
		}

		return event, session.Id, nil
	} else if err != nil {
		return event, session.Id, err
	} else {
		// Set CID
		if _, err = controllerRepo.SetCid(context.Background(), session.Id, event.Callsign, &cid); err != nil {
			return event, session.Id, err
		}
		if _, err = controllerRepo.SetObserver(context.Background(), session.Id, event.Callsign, event.Observer); err != nil {
			return event, session.Id, err
		}
	}

	if controller.Position != event.Position {
		_, err = controllerRepo.SetPosition(context.TODO(), session.Id, event.Callsign, event.Position)

		if err != nil {
			return event, session.Id, err
		}
	}

	return event, session.Id, err
}

func (hub *Hub) markPendingOnlineOrchestration(session int32, callsign string) {
	key := pendingOnlineOrchestrationKey(session, callsign)
	if key == "" {
		return
	}

	hub.pendingOnlineMu.Lock()
	if hub.pendingOnlineOrchestrations == nil {
		hub.pendingOnlineOrchestrations = make(map[string]struct{})
	}
	hub.pendingOnlineOrchestrations[key] = struct{}{}
	hub.pendingOnlineMu.Unlock()
}

func (hub *Hub) consumePendingOnlineOrchestration(session int32, callsign string) bool {
	key := pendingOnlineOrchestrationKey(session, callsign)
	if key == "" {
		return false
	}

	hub.pendingOnlineMu.Lock()
	defer hub.pendingOnlineMu.Unlock()

	if _, ok := hub.pendingOnlineOrchestrations[key]; !ok {
		return false
	}

	delete(hub.pendingOnlineOrchestrations, key)
	return true
}

func pendingOnlineOrchestrationKey(session int32, callsign string) string {
	callsign = strings.ToUpper(strings.TrimSpace(callsign))
	if callsign == "" {
		return ""
	}

	return fmt.Sprintf("%d:%s", session, callsign)
}

func (hub *Hub) OnUnregister(client *Client) {
	client.stopPendingPositionUpdates()
	identity := client.identitySnapshot()
	metrics.ConnectionClosed(context.Background(), client.sessionName, client.airport, "euroscope", identity.callsign, client.version)
	hub.clearMembershipRunwayState(client)
	hub.clearObserverCid(client.GetCid())
	hub.clearClientLocalIP(client.session, client.GetCid())
	hub.adjustAirportClientCount(client.airport, identity.observer, -1)
	if !identity.observer && !hub.hasOperationalClientForSession(client.session) {
		// A completed sync belongs to the current operational connection set.
		// Keep frontends waiting until a future master completes a fresh sync.
		hub.syncedSessions.Delete(client.session)
	}

	if err := hub.clearClientCid(client); err != nil {
		slog.Error("Failed to remove CID for client", slog.String("callsign", identity.callsign), slog.String("cid", client.GetCid()), slog.Any("error", err))
	}

	clients := hub.clientsSnapshot()
	newMaster := preferredMasterClient(clients, client.session, nil)
	if !hub.replaceMasterIfCurrent(client, newMaster) {
		return
	}
	if newMaster == nil {
		hub.notifyObserverFrontendsOffline(client.session)
		return
	}

	// Extend pending offline and aircraft-disconnect timers so the new master has
	// time to send a SyncEvent that cancels them before they fire.
	hub.extendSessionTimers(client.session)
}

func (hub *Hub) clearClientCid(client *Client) error {
	rowLock := hub.controllerRowLock(client.airport, client.sessionName, client.GetCallsign())
	rowLock.Lock()
	defer rowLock.Unlock()
	if writer, ok := hub.server.GetControllerRepository().(membershipControllerWriter); ok {
		if projection, exists := hub.controllerPresence(client.airport, client.sessionName, client.GetCallsign(), nil); exists {
			return writer.UpsertMembershipController(context.Background(), presenceRow(client.session, client.GetCallsign(), projection), false)
		}
	}
	for _, other := range hub.clientsSnapshot() {
		if other != client && other.session == client.session && other.GetCallsign() == client.GetCallsign() && !other.isClosed() {
			return nil
		}
	}
	controllerRepo := hub.server.GetControllerRepository()
	callsign := client.GetCallsign()
	if repo, ok := controllerRepo.(interface {
		DetachMembership(context.Context, string, int32, string) (int64, error)
	}); ok {
		_, err := repo.DetachMembership(context.Background(), client.GetCid(), client.session, callsign)
		return err
	}
	count, err := controllerRepo.SetCid(context.Background(), client.session, callsign, nil)
	if err != nil {
		return err
	}
	if count == 0 {
		slog.Debug("Controller row already removed before CID cleanup",
			slog.String("callsign", callsign),
			slog.String("cid", client.GetCid()),
			slog.Int("session", int(client.session)),
		)
		return nil
	}
	if count != 1 {
		return fmt.Errorf("unexpected controller CID cleanup row count: %d", count)
	}
	return nil
}

func (hub *Hub) setMasterClient(client *Client) {
	if client == nil || !client.allowsMasterRole() {
		return
	}
	defer hub.broadcastMasterInfo(client.session)
	election := hub.election(client.session)
	election.gate.Lock()
	defer election.gate.Unlock()
	hub.masterMu.Lock()
	defer hub.masterMu.Unlock()
	hub.setMasterClientLocked(client)
}

// setMasterClientLocked updates the master and its metrics while masterMu is held.
func (hub *Hub) setMasterClientLocked(client *Client) {
	if hub.master == nil {
		hub.master = make(map[int32]*Client)
	}

	identity := client.identitySnapshot()
	if current, ok := hub.master[client.session]; ok && current == client {
		storedCallsign := hub.GetMasterCallsign(client.session)
		if strings.EqualFold(strings.TrimSpace(storedCallsign), strings.TrimSpace(identity.callsign)) {
			return
		}

		if strings.TrimSpace(storedCallsign) != "" {
			metrics.MasterClientCleared(context.Background(), current.sessionName, current.airport, storedCallsign, current.version)
		}

		hub.masterCallsigns.Store(client.session, identity.callsign)
		hub.masterCids.Store(client.session, client.GetCid())
		metrics.MasterClientAssigned(context.Background(), client.sessionName, client.airport, identity.callsign, client.version)
		return
	}

	if current, ok := hub.master[client.session]; ok && current != nil {
		current.positionEpoch.Add(1)
		current.resetObservationCaches()
		currentIdentity := current.identitySnapshot()
		metrics.MasterClientCleared(context.Background(), current.sessionName, current.airport, currentIdentity.callsign, current.version)
	}

	hub.election(client.session).epoch.Add(1)
	hub.invalidateSessionAbsence(client.session)
	client.positionEpoch.Add(1)
	client.resetObservationCaches()
	if client.membership != nil {
		hub.syncedSessions.Delete(client.session)
	}
	hub.master[client.session] = client
	slog.Info("EuroScope master changed", append(masterConnectionLogAttrs(client), "session", client.session, "airport", client.airport, "callsign", identity.callsign, "cid", client.GetCid(), "master_epoch", hub.election(client.session).epoch.Load())...)
	hub.masterCallsigns.Store(client.session, identity.callsign)
	hub.masterCids.Store(client.session, client.GetCid())
	metrics.MasterClientAssigned(context.Background(), client.sessionName, client.airport, identity.callsign, client.version)
}

const (
	fmpMasterPriority = iota
	bCtrMasterPriority
	dCtrMasterPriority
	ucCtrMasterPriority
	aTowerMasterPriority
	defaultMasterPriority
)

// masterClientPriority ranks eligible candidates. EKCH prefers FMP, then the
// listed EKDK control positions, then EKCH_A_TWR.
func masterClientPriority(client *Client) int {
	if client == nil {
		return defaultMasterPriority
	}

	identity := client.identitySnapshot()
	if client.definition != nil {
		return client.definition.MasterPriority(identity.callsign, identity.position)
	}
	callsign := strings.ToUpper(strings.TrimSpace(identity.callsign))
	frequency := strings.TrimSpace(identity.position)
	if callsign == "EKDK_FMP" || frequency == "131.040" {
		return fmpMasterPriority
	}

	positionName := callsign
	if position, err := config.GetPositionBasedOnFrequency(frequency); err == nil {
		positionName = strings.ToUpper(strings.TrimSpace(position.Name))
	}
	switch positionName {
	case "EKDK_B_CTR":
		return bCtrMasterPriority
	case "EKDK_D_CTR":
		return dCtrMasterPriority
	case "EKDK_UC_CTR":
		return ucCtrMasterPriority
	case "EKCH_A_TWR":
		return aTowerMasterPriority
	}
	return defaultMasterPriority
}

func preferredMasterClient(clients []*Client, session int32, current *Client) *Client {
	best := current
	if !best.canBeMasterFor(session) {
		best = nil
	}

	for _, candidate := range clients {
		if !candidate.canBeMasterFor(session) {
			continue
		}
		if best == nil || (mayPreemptMaster(candidate) && masterClientPriority(candidate) < masterClientPriority(best)) {
			best = candidate
		}
	}
	return best
}

// promoteMasterIfPreferred atomically orders the election and its role messages.
// When notifyCandidate is true, the candidate receives its resulting master or
// slave role before another master transition can begin.
func (hub *Hub) promoteMasterIfPreferred(candidate *Client, notifyCandidate bool) bool {
	if candidate == nil || candidate.identitySnapshot().observer {
		return false
	}
	defer hub.broadcastMasterInfo(candidate.session)
	return hub.promoteMasterCandidate(candidate, notifyCandidate)
}

func (hub *Hub) promoteMasterCandidate(candidate *Client, notifyCandidate bool) bool {
	election := hub.election(candidate.session)
	election.gate.Lock()
	defer election.gate.Unlock()

	return hub.promoteMasterCandidateLocked(candidate, notifyCandidate)
}
func (hub *Hub) promoteMasterCandidateLocked(candidate *Client, notifyCandidate bool) bool {
	if !candidate.readyForMasterElection() {
		return false
	}
	if !candidate.allowsMasterRole() {
		if notifyCandidate && !candidate.identitySnapshot().observer {
			candidate.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoSlave})
		}
		return false
	}
	hub.masterMu.Lock()
	if hub.master == nil {
		hub.master = make(map[int32]*Client)
	}
	current := hub.master[candidate.session]
	if current == candidate {
		hub.setMasterClientLocked(candidate)
		hub.masterMu.Unlock()
		if notifyCandidate {
			candidate.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoMaster})
		}
		return true
	}
	if current.canBeMasterFor(candidate.session) && (!mayPreemptMaster(candidate) || masterClientPriority(candidate) >= masterClientPriority(current)) {
		hub.masterMu.Unlock()
		if notifyCandidate {
			candidate.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoSlave})
		}
		return false
	}
	hub.setMasterClientLocked(candidate)
	hub.masterMu.Unlock()

	if current != nil {
		current.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoSlave})
	}
	slog.Info("Euroscope master selected",
		slog.String("callsign", candidate.identitySnapshot().callsign),
		slog.String("cid", candidate.GetCid()),
		slog.Int("session", int(candidate.session)))
	if notifyCandidate {
		candidate.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoMaster})
	}
	return true
}

// promoteRegisteredMasterIfPreferred keeps the client registered for the full
// transition. Unregister removes it under clientsMu before replacing the master,
// so a readiness goroutine cannot promote a client after it has disconnected.
func (hub *Hub) promoteRegisteredMasterIfPreferred(candidate *Client) (isMaster, stillRegistered bool) {
	if candidate == nil {
		return false, false
	}
	defer func() {
		if stillRegistered {
			hub.broadcastMasterInfo(candidate.session)
		}
	}()

	election := hub.election(candidate.session)
	election.gate.Lock()
	defer election.gate.Unlock()
	hub.clientsMu.RLock()
	defer hub.clientsMu.RUnlock()
	if !hub.clients[candidate] || candidate.isClosed() {
		return false, false
	}
	if candidate.identitySnapshot().observer {
		return false, true
	}
	return hub.promoteMasterCandidateLocked(candidate, true), true
}

// reconsiderMasterAfterLogin handles position changes on an existing websocket.
// It refreshes master metadata and lets the best connected preferred position
// preempt a lower-priority master without disturbing equally ranked clients.
func (hub *Hub) reconsiderMasterAfterLogin(client *Client) {
	current := hub.getMasterClient(client.session)
	clients := hub.clientsSnapshot()
	// Initial login is elected by OnRegister. This guard also keeps direct login
	// handler calls from changing master state for an unregistered connection.
	registered := false
	for _, candidate := range clients {
		if candidate == client {
			registered = true
			break
		}
	}
	if !registered {
		if current == client {
			hub.refreshMasterClientIfCurrent(client)
		}
		return
	}

	best := preferredMasterClient(clients, client.session, current)
	if best == current {
		if current == client {
			hub.refreshMasterClientIfCurrent(client)
		}
		return
	}
	if best == nil {
		hub.replaceMasterIfCurrent(current, nil)
		return
	}
	hub.promoteRegisteredMasterIfPreferred(best)
}

func (hub *Hub) refreshMasterClientIfCurrent(client *Client) bool {
	if client == nil {
		return false
	}
	defer hub.broadcastMasterInfo(client.session)

	election := hub.election(client.session)
	election.gate.Lock()
	defer election.gate.Unlock()
	hub.masterMu.Lock()
	defer hub.masterMu.Unlock()
	if hub.master[client.session] != client {
		return false
	}
	if !client.allowsMasterRole() {
		hub.clearMasterClientLocked(client.session)
		return false
	}
	hub.setMasterClientLocked(client)
	return true
}

// replaceMasterIfCurrent atomically replaces expected. It returns false when
// another goroutine already changed the session master.
func (hub *Hub) replaceMasterIfCurrent(expected, replacement *Client) bool {
	if expected == nil {
		return false
	}
	defer hub.broadcastMasterInfo(expected.session)

	election := hub.election(expected.session)
	election.gate.Lock()
	defer election.gate.Unlock()

	hub.masterMu.Lock()
	if hub.master[expected.session] != expected {
		hub.masterMu.Unlock()
		return false
	}
	if replacement == nil || !replacement.allowsMasterRole() {
		hub.clearMasterClientLocked(expected.session)
		hub.masterMu.Unlock()
		return true
	}
	hub.setMasterClientLocked(replacement)
	hub.masterMu.Unlock()
	replacement.Enqueue(euroscope.SessionInfoEvent{Role: euroscope.SessionInfoMaster})
	return true
}

func (hub *Hub) clearMasterClient(session int32) {
	defer hub.broadcastMasterInfo(session)
	election := hub.election(session)
	election.gate.Lock()
	defer election.gate.Unlock()
	hub.masterMu.Lock()
	defer hub.masterMu.Unlock()
	hub.clearMasterClientLocked(session)
}

func masterConnectionLogAttrs(client *Client) []any {
	if attrs := websocket.ConnectionLogAttrs(client.GetConnection()); len(attrs) > 0 {
		return attrs
	}
	if client.transport != nil {
		return client.transport.connectionLogAttrs
	}
	return nil
}

func (hub *Hub) clearMasterClientLocked(session int32) {
	if current, ok := hub.master[session]; ok && current != nil {
		slog.Info("EuroScope master lost", append(masterConnectionLogAttrs(current), "session", session, "callsign", current.GetCallsign(), "cid", current.GetCid())...)
		current.positionEpoch.Add(1)
		identity := current.identitySnapshot()
		metrics.MasterClientCleared(context.Background(), current.sessionName, current.airport, identity.callsign, current.version)
	}

	if hub.master[session] != nil {
		hub.election(session).epoch.Add(1)
		hub.invalidateSessionAbsence(session)
		hub.syncedSessions.Delete(session)
	}
	delete(hub.master, session)
	hub.masterCallsigns.Delete(session)
	hub.masterCids.Delete(session)
}

func (hub *Hub) getMasterClient(session int32) *Client {
	hub.masterMu.RLock()
	defer hub.masterMu.RUnlock()
	return hub.master[session]
}

func (hub *Hub) GetMasterCallsign(session int32) string {
	if v, ok := hub.masterCallsigns.Load(session); ok {
		return v.(string)
	}
	return ""
}

// Serialize publishers before reading the current master so a slower publisher
// cannot overwrite newer metadata. Release registry and election locks before
// the potentially blocking frontend broadcast so its dispatch loop can look up
// controllers and the EuroScope hub can continue registration and election.
func (hub *Hub) broadcastMasterInfo(session int32) {
	election := hub.election(session)
	election.infoMu.Lock()
	defer election.infoMu.Unlock()
	election.gate.RLock()
	hub.clientsMu.RLock()
	callsign := hub.GetMasterCallsign(session)
	for client := range hub.clients {
		if client.session == session {
			client.Enqueue(euroscope.MasterInfoEvent{MasterCallsign: callsign})
			// A plugin drops what it receives between an election and its
			// master info, so repeat the runway occupancy after it. A new
			// client reads the strips first: this may be from before it.
			if election.occupancy != nil && client.occupancySent.Load() {
				client.Enqueue(election.occupancy)
			}
		}
	}
	election.gate.RUnlock()
	hub.clientsMu.RUnlock()
	if hub.server != nil && hub.server.GetFrontendHub() != nil {
		hub.server.GetFrontendHub().Broadcast(session, frontendEvents.MasterInfoEvent{MasterCallsign: callsign})
	}
}

func (hub *Hub) GetMasterCid(session int32) string {
	if v, ok := hub.masterCids.Load(session); ok {
		return v.(string)
	}
	return ""
}

func (hub *Hub) GetClientLocalIP(session int32, cid string) string {
	var selected *Client
	for _, client := range hub.clientsSnapshot() {
		if client.session == session && client.GetCid() == cid && !client.isClosed() {
			if selected != nil {
				return ""
			}
			selected = client
		}
	}
	if selected != nil {
		return selected.identitySnapshot().localIP
	}
	hub.localIPMu.RLock()
	defer hub.localIPMu.RUnlock()
	return hub.localIPByClient[clientLocalIPKey(session, cid)]
}

func (hub *Hub) IsObserverCid(cid string) bool {
	hub.observerCidMu.RLock()
	defer hub.observerCidMu.RUnlock()
	return hub.observerByCid[cid]
}

func (hub *Hub) IsObserverInSession(session int32, cid string) bool {
	var selected *Client
	for _, client := range hub.clientsSnapshot() {
		if client.session != session || client.GetCid() != cid || client.isClosed() {
			continue
		}
		if selected != nil {
			return true
		}
		selected = client
	}
	return selected != nil && selected.identitySnapshot().observer
}

func (hub *Hub) setObserverCid(cid string, observer bool) {
	hub.observerCidMu.Lock()
	defer hub.observerCidMu.Unlock()
	if hub.observerByCid == nil {
		hub.observerByCid = make(map[string]bool)
	}
	hub.observerByCid[cid] = observer
}

func (hub *Hub) clearObserverCid(cid string) {
	hub.observerCidMu.Lock()
	defer hub.observerCidMu.Unlock()
	delete(hub.observerByCid, cid)
}

func clientLocalIPKey(session int32, cid string) string {
	return fmt.Sprintf("%d:%s", session, cid)
}

func (hub *Hub) setClientLocalIP(session int32, cid, localIP string) {
	key := clientLocalIPKey(session, cid)
	trimmed := strings.TrimSpace(localIP)

	hub.localIPMu.Lock()
	defer hub.localIPMu.Unlock()

	if hub.localIPByClient == nil {
		hub.localIPByClient = make(map[string]string)
	}

	if trimmed == "" {
		delete(hub.localIPByClient, key)
		return
	}

	hub.localIPByClient[key] = trimmed
}

func (hub *Hub) clearClientLocalIP(session int32, cid string) {
	hub.localIPMu.Lock()
	defer hub.localIPMu.Unlock()
	delete(hub.localIPByClient, clientLocalIPKey(session, cid))
}

func (hub *Hub) SendGenerateSquawk(session int32, cid string, callsign string) {
	if cid != "" {
		binding, err := hub.CaptureCommandBinding(session, cid)
		if err != nil {
			return
		}
		hub.squawkThrottle.Enqueue(session, queuedSquawkRequest{cid: cid, callsign: callsign, binding: binding})
		return
	}
	binding, err := hub.resolveGenerateSquawkBinding(context.Background(), session)
	if err != nil {
		return
	}
	hub.squawkThrottle.Enqueue(session, queuedSquawkRequest{callsign: callsign, binding: binding})
}

func (hub *Hub) resolveGenerateSquawkCid(ctx context.Context, session int32) string {
	binding, err := hub.resolveGenerateSquawkBinding(ctx, session)
	if err != nil {
		return ""
	}
	return binding.CID()
}

func (hub *Hub) resolveGenerateSquawkBinding(ctx context.Context, session int32) (shared.CommandBinding, error) {
	if hub.server != nil {
		sectorRepo := hub.server.GetSectorOwnerRepository()
		controllerRepo := hub.server.GetControllerRepository()
		if sectorRepo != nil && controllerRepo != nil {
			owners, err := sectorRepo.ListBySession(ctx, session)
			if err != nil {
				slog.Warn("Failed to load sector owners for squawk generation",
					slog.Int("session", int(session)),
					slog.Any("error", err),
				)
			} else {
				for _, owner := range owners {
					if !slices.Contains(owner.Sector, "DEL") {
						continue
					}

					controllers, err := controllerRepo.GetByPosition(ctx, session, owner.Position)
					if err != nil {
						slog.Warn("Failed to load DEL controllers for squawk generation",
							slog.Int("session", int(session)),
							slog.String("position", owner.Position),
							slog.Any("error", err),
						)
						continue
					}

					for _, controller := range controllers {
						if !shared.IsOperationalPositionController(controller) {
							continue
						}
						if controller.Cid != nil && *controller.Cid != "" {
							if binding, err := hub.ResolveAutomaticCommandBinding(session, *controller.Cid); err == nil {
								return binding, nil
							}
						}
					}
				}
			}
		}
	}

	return hub.ResolveAutomaticCommandBinding(session, "")
}

// SendPrivateMessageFromDelivery routes an automated pilot message through an
// operational DEL client when available, falling back to the session master.
func (hub *Hub) SendPrivateMessageFromDelivery(session int32, callsign, message string) bool {
	binding, err := hub.resolveGenerateSquawkBinding(context.Background(), session)
	if err != nil {
		return false
	}
	return binding.Send(euroscope.SendPrivateMessageEvent{Callsign: callsign, Message: message}) == nil
}

func (hub *Hub) SendGroundState(session int32, cid string, callsign string, state string) {
	event := euroscope.GroundStateEvent{
		Callsign:    callsign,
		GroundState: state,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendClearedFlag(session int32, cid string, callsign string, flag bool) {
	event := euroscope.ClearedFlagEvent{
		Callsign: callsign,
		Cleared:  flag,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendStand(session int32, cid string, callsign string, stand string) {
	event := euroscope.StandEvent{
		Callsign: callsign,
		Stand:    stand,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendEobt(session int32, cid string, callsign string, eobt string) {
	event := euroscope.EobtEvent{
		Callsign: callsign,
		Eobt:     eobt,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendRoute(session int32, cid string, callsign string, route string) {
	event := euroscope.RouteEvent{
		Callsign: callsign,
		Route:    route,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendRemarks(session int32, cid string, callsign string, remarks string) {
	event := euroscope.RemarksEvent{
		Callsign: callsign,
		Remarks:  remarks,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendAircraftInfo(session int32, cid string, callsign string, aircraftType string) {
	event := euroscope.AircraftInfoEvent{
		Callsign:     callsign,
		AircraftType: aircraftType,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendAircraftInfoAndRemarks(session int32, cid string, callsign string, aircraftType string, remarks string) {
	event := euroscope.AircraftInfoRemarksEvent{
		Callsign:     callsign,
		AircraftType: aircraftType,
		Remarks:      remarks,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendSid(session int32, cid string, callsign string, sid string) {
	event := euroscope.SidEvent{
		Callsign: callsign,
		Sid:      sid,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendAssignedSquawk(session int32, cid string, callsign string, squawk string) {
	event := euroscope.AssignedSquawkEvent{
		Callsign: callsign,
		Squawk:   squawk,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendRunway(session int32, cid string, callsign string, runway string) {
	event := euroscope.AircraftRunwayEvent{
		Callsign: callsign,
		Runway:   runway,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendClearedAltitude(session int32, cid string, callsign string, altitude int32) {
	event := euroscope.ClearedAltitudeEvent{
		Callsign: callsign,
		Altitude: altitude,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendHeading(session int32, cid string, callsign string, heading int32) {
	event := euroscope.HeadingEvent{
		Callsign: callsign,
		Heading:  heading,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendAssumeAndDrop(session int32, cid string, callsign string) {
	hub.Send(session, cid, euroscope.AssumeAndDropEvent{Callsign: callsign})
}

func (hub *Hub) SendAssumeOnly(session int32, cid string, callsign string) {
	hub.Send(session, cid, euroscope.AssumeOnlyEvent{Callsign: callsign})
}

func (hub *Hub) SendDropTracking(session int32, cid string, callsign string) {
	hub.Send(session, cid, euroscope.DropTrackingEvent{Callsign: callsign})
}

// HasActiveClientForAirport returns true if at least one ES client is currently
// connected for the given airport. This is safe to call from any goroutine.
func (hub *Hub) HasActiveClientForAirport(airport string) bool {
	hub.airportClientsMu.RLock()
	defer hub.airportClientsMu.RUnlock()
	return hub.airportClientCount[airport] > 0
}

// IsSessionSynced returns true if the session has completed at least one full
// EuroScope sync. Safe to call from any goroutine.
func (hub *Hub) IsSessionSynced(sessionId int32) bool {
	_, ok := hub.syncedSessions.Load(sessionId)
	return ok
}

// GetFrontendController resolves a CID from the live connections rather than
// historical controller rows, which can contain the same CID in several sessions.
func (hub *Hub) GetFrontendController(cid string) *internalModels.Controller {
	var selected *internalModels.Controller
	for _, client := range hub.clientsSnapshot() {
		if client.GetCid() != cid || client.isClosed() {
			continue
		}
		if selected != nil {
			return nil
		}
		identity := client.identitySnapshot()
		selected = &internalModels.Controller{Session: client.session, Callsign: identity.callsign, Position: identity.position, Observer: identity.observer, Cid: &cid}
	}
	return selected
}

// IsAircraftDisconnectPending reports whether the latest master sync omitted
// a strip and its disconnect grace period has not completed yet.
func (hub *Hub) IsAircraftDisconnectPending(session int32, callsign string) bool {
	key := fmt.Sprintf("%d:%s", session, callsign)
	hub.aircraftDisconnectMu.Lock()
	defer hub.aircraftDisconnectMu.Unlock()
	_, running := hub.aircraftDisconnectTimers[key]
	_, disconnected := hub.aircraftDisconnects[key]
	return running || disconnected
}

func (hub *Hub) markSessionSynced(sessionId int32) {
	hub.syncedSessions.Store(sessionId, struct{}{})
}

func (hub *Hub) adjustAirportClientCount(airport string, observer bool, delta int) {
	if observer || airport == "" || delta == 0 {
		return
	}

	hub.airportClientsMu.Lock()
	defer hub.airportClientsMu.Unlock()

	hub.airportClientCount[airport] += delta
	if hub.airportClientCount[airport] <= 0 {
		delete(hub.airportClientCount, airport)
	}
}

func (hub *Hub) hasOperationalClientForSession(session int32) bool {
	for _, client := range hub.clientsSnapshot() {
		if client.session == session && !client.identitySnapshot().observer {
			return true
		}
	}
	return false
}

func (hub *Hub) notifyObserverFrontendsOnline(session int32) {
	if hub.server == nil || hub.server.GetFrontendHub() == nil {
		return
	}

	for _, client := range hub.clientsSnapshot() {
		if client.session == session && client.identitySnapshot().observer {
			hub.server.GetFrontendHub().CidOnline(session, client.GetCid())
		}
	}
}

func (hub *Hub) notifyObserverFrontendsOffline(session int32) {
	if hub.server == nil || hub.server.GetFrontendHub() == nil {
		return
	}

	for _, client := range hub.clientsSnapshot() {
		if client.session == session && client.identitySnapshot().observer {
			hub.membershipDisconnected(client.session, client.GetCid())
		}
	}
}

func (hub *Hub) clientsSnapshot() []*Client {
	hub.clientsMu.RLock()
	defer hub.clientsMu.RUnlock()
	clients := make([]*Client, 0, len(hub.clients))
	for client := range hub.clients {
		clients = append(clients, client)
	}
	return clients
}

func (hub *Hub) isObserverController(controller *internalModels.Controller) bool {
	return controller != nil && controller.Observer
}

func (hub *Hub) SendCoordinationHandover(session int32, cid string, callsign string, targetCallsign string) {
	event := euroscope.CoordinationHandoverEvent{
		Callsign:       callsign,
		TargetCallsign: targetCallsign,
	}

	hub.Send(session, cid, event)
}

func (hub *Hub) SendCreateFPL(session int32, cid string, event euroscope.CreateFPLEvent) {
	hub.Send(session, cid, event)
}

func (hub *Hub) SendPdcStateChange(session int32, callsign, state, remarks string) {
	hub.Broadcast(session, euroscope.PdcStateChangeEvent{
		Callsign:          callsign,
		State:             state,
		PdcRequestRemarks: remarks,
	})
}

func (hub *Hub) BroadcastCdmUpdates(session int32, events []euroscope.CdmUpdateEvent) {
	switch len(events) {
	case 0:
		return
	case 1:
		hub.Broadcast(session, events[0])
	default:
		updates := make([]*euroscope.CdmUpdateEvent, 0, len(events))
		for i := range events {
			updates = append(updates, &events[i])
		}
		hub.Broadcast(session, euroscope.CdmUpdateBatchEvent{Updates: updates})
	}
}

func (hub *Hub) Run(ctx context.Context) {
	if hub.done != nil {
		defer close(hub.done)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case client := <-hub.register:
			if hub.draining.Load() {
				_ = client.Close()
				client.registrationComplete()
				continue
			}
			if client.transport != nil && client.membership == nil {
				hub.clientsMu.Lock()
				if hub.transports == nil {
					hub.transports = make(map[*Client]bool)
				}
				var old []*Client
				for root := range hub.transports {
					if root.GetCid() == client.GetCid() && root.transport.instance == client.transport.instance {
						old = append(old, root)
					}
				}
				hub.transports[client] = true
				hub.clientsMu.Unlock()
				for _, root := range old {
					root.Close()
					hub.scheduleTransportRemoval(root)
				}
				client.Enqueue(euroscope.NewScopedMessage(client.wireContext(), hub.transportWelcome()))
				client.registrationComplete()
				continue
			}
			hub.clientsMu.Lock()
			hub.clients[client] = true
			hub.clientsMu.Unlock()
			hub.OnRegister(client)
		case client := <-hub.unregister:
			if client.transport != nil && client.membership == nil {
				client.Close()
				hub.scheduleTransportRemoval(client)
				continue
			}
			hub.clientsMu.Lock()
			removed := false
			if _, ok := hub.clients[client]; ok {
				delete(hub.clients, client)
				removed = true
			}
			hub.clientsMu.Unlock()
			if removed {
				client.Close()
			}
			hub.OnUnregister(client)
			hub.membershipDisconnected(client.session, client.GetCid())
		case message := <-hub.send:
			// Sampled before the fan-out so the depth reflects the backlog this
			// dispatch is working through rather than what arrived during it.
			depth := len(hub.send)
			started := time.Now()
			fanout := 0
			kind := "broadcast"
			clients := hub.clientsSnapshot()
			if message.cid != nil {
				kind = "direct"
				for _, client := range clients {
					if message.session == client.session && *message.cid == client.GetCid() && message.target == client {
						client.enqueueAtEpoch(message.message, message.epoch, message.fixedEpoch)
						fanout++
					}
				}
			} else {
				for _, client := range clients {
					if (message.airport != "" && strings.EqualFold(message.airport, client.airport)) ||
						(message.airport == "" && message.session == client.session) {
						client.enqueueAtEpoch(message.message, message.epoch, message.fixedEpoch)
						fanout++
					}
				}
			}
			metrics.RecordHubDispatch(ctx, hubSource, kind, depth, fanout, time.Since(started))
		}
	}
}

// RecordEvent records an event if recording is enabled for the session
func (hub *Hub) RecordEvent(sessionID int32, eventType string, payload interface{}) error {
	if rec, ok := hub.recorders[sessionID]; ok {
		return rec.RecordEvent(eventType, payload)
	}
	return nil // Not recording, no error
}

func (hub *Hub) RecordProtobufEvent(sessionID int32, eventType string, envelope []byte) error {
	if rec, ok := hub.recorders[sessionID]; ok {
		return rec.RecordProtobufEvent(eventType, envelope)
	}
	return nil
}

// StartRecording starts recording for a session
func (hub *Hub) StartRecording(sessionID int32, airport, connection, description string) error {
	if _, ok := hub.recorders[sessionID]; ok {
		return fmt.Errorf("recording already active for session %d", sessionID)
	}

	rec := recorder.NewRecorder(airport, connection, description)
	rec.Start()
	hub.recorders[sessionID] = rec

	slog.Info("Started recording", slog.Int("session", int(sessionID)), slog.String("airport", airport))
	return nil
}

// StopRecording stops recording for a session
func (hub *Hub) StopRecording(sessionID int32) error {
	rec, ok := hub.recorders[sessionID]
	if !ok {
		return fmt.Errorf("no active recording for session %d", sessionID)
	}

	if err := rec.Stop(); err != nil {
		return fmt.Errorf("failed to stop recording: %w", err)
	}

	delete(hub.recorders, sessionID)
	slog.Info("Stopped recording", slog.Int("session", int(sessionID)), slog.String("path", rec.GetOutputPath()))
	return nil
}

// IsRecording returns true if the session is being recorded
func (hub *Hub) IsRecording(sessionID int32) bool {
	_, ok := hub.recorders[sessionID]
	return ok
}

// DrainPositions stops socket ingestion and drains all clients under one shared
// five-second deadline, while the hub and database remain available.
func (hub *Hub) DrainPositions(ctx context.Context) error {
	hub.draining.Store(true)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var workers sync.WaitGroup
	roots := map[*Client]bool{}
	hub.clientsMu.RLock()
	for root := range hub.transports {
		roots[root] = true
	}
	hub.clientsMu.RUnlock()
	for _, client := range hub.clientsSnapshot() {
		client.draining.Store(true)
		client.stopPendingPositionUpdates()
		if client.transport != nil {
			roots[client.transport.root] = true
		} else {
			roots[client] = true
		}
	}
	for client := range roots {
		client.draining.Store(true)
		workers.Add(1)
		go func(c *Client) { defer workers.Done(); _ = c.PositionDispatcher().Close(ctx); _ = c.Close() }(client)
	}
	workers.Wait()
	return ctx.Err()
}
