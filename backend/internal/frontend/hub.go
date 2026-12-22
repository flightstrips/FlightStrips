package frontend

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/clx"
	"FlightStrips/internal/config"
	"FlightStrips/internal/coordinationrequest"
	"FlightStrips/internal/dependencies"
	"FlightStrips/internal/metrics"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/rnav"
	"FlightStrips/internal/sat"
	internalServer "FlightStrips/internal/server"
	"FlightStrips/internal/services"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events"
	esCommands "FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/events/frontend"
	"FlightStrips/pkg/helpers"
	pkgModels "FlightStrips/pkg/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	gorilla "github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
)

type internalMessage struct {
	board   *events.BoardContext
	session int32
	airport string
	message frontend.OutgoingMessage
	cid     *string
}

const (
	hubSendQueueSize        = 256
	clientSendQueueSize     = 256
	snapshotRefreshInterval = 5 * time.Second

	// hubSource labels this hub's dispatch and back-pressure metrics.
	hubSource = "frontend"
)

type layoutUpdateMessage struct {
	session        int32
	layoutMap      map[string]string
	resetLayoutMap map[string]string
}

type cidOnlineMessage struct {
	session int32
	cid     string
}

type cidDisconnectMessage struct {
	cid        string
	session    int32
	instance   string
	membership string
}

type Hub struct {
	recordAccepted        func(context.Context, int32, frontend.OutgoingMessage) error
	recordSnapshot        func(context.Context, int32, string) error
	snapshotBuilderMu     sync.Mutex
	removedSessions       sync.Map
	server                shared.Server
	stripService          shared.StripService
	boardActions          stripBoardOperations
	validationService     validationStatusAcknowledger
	stripUpdateService    frontendStripUpdateUseCase
	pdcService            shared.PdcService
	authenticationService shared.AuthenticationService
	clients               map[*Client]bool

	send          chan internalMessage
	layoutUpdates chan layoutUpdateMessage

	register         chan *Client
	snapshotRequests chan *Client
	unregister       chan *Client
	cidOnline        chan cidOnlineMessage
	cidDisconnect    chan cidDisconnectMessage
	sessionSynced    chan int32
	amanRefresh      chan string
	// amanAuthorityRefresh carries sessions whose FMP authority changed.
	amanAuthorityRefresh *sessionRefreshQueue

	handlers shared.MessageHandlers[frontend.EventType, *Client]

	msgMu             sync.Mutex
	msgCounter        int64 // accessed atomically
	messages          map[int32][]frontend.MessageReceivedEvent
	messageDeliveries map[int32]map[int64]messageDelivery

	metarMu          sync.RWMutex
	metarCache       map[int32]string // session ID -> latest METAR string
	arrAtisCodeCache map[int32]string // session ID -> latest arrival ATIS code
	depAtisCodeCache map[int32]string // session ID -> latest departure ATIS code

	clxMu        sync.RWMutex
	clxOverrides map[int32]map[string]bool

	snapshotBuilder      *SnapshotBuilder
	standActionService   *services.StandActionService
	standCapabilities    *sat.StandCapabilityRegistry
	standSnapshotLocks   sync.Map
	airports             *config.AirportRegistry
	textPilotInputs      func(string) *pkgModels.TextPilotInputs
	amanStateProvider    AMANStateProvider
	amanTimelineMu       sync.Mutex
	amanTimelineFamilies map[int32]map[string]bool
	amanCommandService   aman.CommandService
	amanCoordination     *coordinationrequest.Service
	amanMutations        bool
	amanNow              func() time.Time
	amanRoleForPosition  func(string) string
	forcedFMP            *forcedFMPRegistry
}

// AMANStateProvider returns the latest complete persisted replacement event
// for an authenticated airport session. It has no subscribe or resnapshot
// operation; reconnect calls this same read path again.
type AMANStateProvider interface {
	CurrentAMANState(context.Context, string) (frontend.AMANStateEvent, error)
}

type nextDisplayComputer interface {
	ComputeNextDisplayForStripContext(ctx context.Context, strip *internalModels.Strip, sessionId int32) (*internalModels.NextDisplay, error)
}

type nextDisplayBatchComputer interface {
	ComputeNextDisplaysForStripsContext(ctx context.Context, strips []*internalModels.Strip, sessionId int32) error
}

type validationStatusAcknowledger interface {
	AcknowledgeValidationStatus(ctx context.Context, session int32, callsign string, activationKey string, requestingPosition string) error
	ReconcileStandAssignmentValidation(ctx context.Context, session int32, callsign string, direction string, blockedBy []string, conflictReason string, assignments internalModels.StandValidationAssignments) error
}

type HubDependencies struct {
	// Now timestamps AMAN commands. Nil uses real time.
	Now              func() time.Time
	Strips           shared.StripService
	Authentication   shared.AuthenticationService
	AMANState        AMANStateProvider
	AMANCommands     aman.CommandService
	AMANCoordination *coordinationrequest.Service
	AMANMutations    bool
}

func NewHub(deps HubDependencies) (*Hub, error) {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if dependencies.IsNil(deps.Strips) {
		return nil, errors.New("frontend hub requires strip service")
	}
	if dependencies.IsNil(deps.Authentication) {
		return nil, errors.New("frontend hub requires authentication service")
	}

	handlers := shared.NewMessageHandlers[frontend.EventType, *Client]()

	handlers.Add(frontend.Token, handleTokenEvent)
	handlers.Add(frontend.ActionReconciliation, handleActionReconciliation)
	handlers.Add(frontend.GenerateSquawk, handleGenerateSquawk)
	handlers.Add(frontend.StripRemove, handleStripRemoval)
	handlers.Add(frontend.StripRestore, handleStripRestoration)
	handlers.Add(frontend.StripCreateLocal, handleLocalStripCreation)
	handlers.Add(frontend.FindConnectedFlights, handleConnectedFlightSearch)
	handlers.Add(frontend.StripAdmitConnected, handleConnectedFlightAdmission)
	handlers.Add(frontend.StripAnnotate, handleStripAnnotation)
	handlers.Add(frontend.Move, handleMove)
	handlers.Add(frontend.UpdateStripData, handleStripUpdate)
	handlers.Add(frontend.CoordinationTransferRequestType, handleCoordinationTransferRequest)
	handlers.Add(frontend.NextControllerSelect, handleNextControllerSelect)
	handlers.Add(frontend.CoordinationAssumeRequestType, handleCoordinationAssumeRequest)
	handlers.Add(frontend.CoordinationRejectRequestType, handleCoordinationRejectRequest)
	handlers.Add(frontend.CoordinationFreeRequestType, handleCoordinationFreeRequest)
	handlers.Add(frontend.CoordinationCancelTransferRequest, handleCoordinationCancelTransferRequest)
	handlers.Add(frontend.CoordinationForceAssumeRequestType, handleCoordinationForceAssumeRequest)
	handlers.Add(frontend.CoordinationTagRequestType, handleCoordinationTagRequest)
	handlers.Add(frontend.CoordinationAcceptTagRequestType, handleCoordinationAcceptTagRequest)
	handlers.Add(frontend.UpdateOrder, handleUpdateOrder)
	handlers.Add(frontend.SendMessage, handleSendMessage)
	handlers.Add(frontend.AcknowledgeMessage, handleAcknowledgeMessage)
	handlers.Add(frontend.CdmReady, handleCdmReady)
	handlers.Add(frontend.CdmDeicePlatformUpdate, handleCdmDeicePlatformUpdate)
	handlers.Add(frontend.CdmOffBlock, handleCdmOffBlock)
	handlers.Add(frontend.ReleasePoint, handleReleasePoint)
	handlers.Add(frontend.StartReq, handleStartReq)
	handlers.Add(frontend.Marked, handleMarked)
	handlers.Add(frontend.RunwayClearance, handleRunwayClearance)
	handlers.Add(frontend.RunwayConfirmation, handleRunwayConfirmation)
	handlers.Add(frontend.ResetRunwayClearance, handleResetRunwayClearance)
	handlers.Add(frontend.AcknowledgeUnexpectedChange, handleAcknowledgeUnexpectedChange)
	handlers.Add(frontend.ActionCreateTacticalStrip, handleCreateTacticalStrip)
	handlers.Add(frontend.ActionDeleteTacticalStrip, handleDeleteTacticalStrip)
	handlers.Add(frontend.ActionConfirmTacticalStrip, handleConfirmTacticalStrip)
	handlers.Add(frontend.ActionForceAssumeTacticalStrip, handleForceAssumeTacticalStrip)
	handlers.Add(frontend.ActionMarkTacticalStrip, handleMarkTacticalStrip)
	handlers.Add(frontend.ActionStartTacticalTimer, handleStartTacticalTimer)
	handlers.Add(frontend.ActionMoveTacticalStrip, handleMoveTacticalStrip)
	handlers.Add(frontend.MissedApproachRequestType, handleMissedApproach)
	handlers.Add(frontend.ActionCreateManualFPL, handleCreateManualFPL)
	handlers.Add(frontend.SendPrivateMessage, handleSendPrivateMessage)
	handlers.Add(frontend.SubmitPrivateMessage, handleSubmitPrivateMessage)
	handlers.Add(frontend.SendFrequencyMessage, handleSendFrequencyMessage)
	handlers.Add(frontend.VacsRequest, handleVacsRequest)
	handlers.Add(frontend.ActionCreateVFRFPL, handleCreateVFRFPL)
	handlers.Add(frontend.UpdateRunwayStatus, handleUpdateRunwayStatus)
	handlers.Add(frontend.AcknowledgeValidationStatus, handleAcknowledgeValidationStatus)
	handlers.Add(frontend.ClxOverrideValidation, handleClxOverrideValidation)
	handlers.Add(frontend.ClxUpdateTobt, handleClxUpdateTobt)

	hub := &Hub{
		send:                  make(chan internalMessage, hubSendQueueSize),
		layoutUpdates:         make(chan layoutUpdateMessage),
		register:              make(chan *Client),
		snapshotRequests:      make(chan *Client, 128),
		unregister:            make(chan *Client),
		cidOnline:             make(chan cidOnlineMessage),
		cidDisconnect:         make(chan cidDisconnectMessage),
		sessionSynced:         make(chan int32),
		amanRefresh:           make(chan string, 16),
		amanAuthorityRefresh:  newSessionRefreshQueue(),
		forcedFMP:             newForcedFMPRegistry(),
		clients:               make(map[*Client]bool),
		handlers:              handlers,
		stripService:          deps.Strips,
		boardActions:          bindStripBoardOperations(deps.Strips),
		authenticationService: deps.Authentication,
		amanStateProvider:     deps.AMANState,
		amanCommandService:    deps.AMANCommands,
		amanCoordination:      deps.AMANCoordination,
		amanMutations:         deps.AMANMutations,
		amanNow:               deps.Now,
		messages:              make(map[int32][]frontend.MessageReceivedEvent),
		messageDeliveries:     make(map[int32]map[int64]messageDelivery),
		metarCache:            make(map[int32]string),
		arrAtisCodeCache:      make(map[int32]string),
		depAtisCodeCache:      make(map[int32]string),
		clxOverrides:          make(map[int32]map[string]bool),
	}
	hub.forcedFMP.validateGrant = hub.forcedFMPStillValid
	if deps.AMANCommands != nil {
		registerAMANCommandHandlers(&hub.handlers)
	}
	if deps.AMANCoordination != nil {
		hub.handlers.Add(frontend.AMANSubmitCoordinationType, handleAMANSubmitCoordination)
		hub.handlers.Add(frontend.AMANAcceptCoordinationType, handleAMANAcceptCoordination)
		hub.handlers.Add(frontend.AMANRejectCoordinationType, handleAMANRejectCoordination)
	}

	return hub, nil
}

func (hub *Hub) RegisterPDCHandlers(service shared.PdcService) error {
	if dependencies.IsNil(service) {
		return errors.New("frontend hub requires PDC service when registering PDC handlers")
	}
	hub.pdcService = service
	hub.handlers.Add(frontend.IssuePdcClearance, handleIssuePdcClearance)
	hub.handlers.Add(frontend.PdcManualStateChange, handlePdcManualStateChange)
	hub.handlers.Add(frontend.RevertToVoice, handleRevertToVoice)
	return nil
}

// SetStandActionService enables SAT commands only after SAT readiness has been
// established during application startup.
func (hub *Hub) SetStandActionService(service *services.StandActionService) {
	hub.standActionService = service
	if service == nil {
		return
	}
	hub.handlers.Add(frontend.ActionStandAutomaticRequest, handleStandAutomaticRequest)
	hub.handlers.Add(frontend.ActionStandManualRequest, handleStandManualRequest)
	hub.handlers.Add(frontend.ActionStandConfirmedOverride, handleStandConfirmedOverride)
	hub.handlers.Add(frontend.ActionStandAcknowledge, handleStandAcknowledge)
	hub.handlers.Add(frontend.ActionStandOccupy, handleStandOccupy)
	hub.handlers.Add(frontend.ActionStandVacate, handleStandVacate)
}

func (hub *Hub) Unregister(client *Client) {
	hub.unregister <- client
}

func (hub *Hub) GetMessageHandlers() shared.MessageHandlers[frontend.EventType, *Client] {
	return hub.handlers
}

func (hub *Hub) DecodeAuthentication(frameType int, message []byte) (events.AuthenticationEvent, error) {
	if frameType != gorilla.TextMessage {
		return events.AuthenticationEvent{}, fmt.Errorf("frontend authentication must use a text websocket frame")
	}
	var event events.AuthenticationEvent
	if err := json.Unmarshal(message, &event); err != nil {
		return events.AuthenticationEvent{}, err
	}
	return event, nil
}

func (hub *Hub) Broadcast(session int32, message frontend.OutgoingMessage) {
	hub.publish(internalMessage{
		session: session,
		message: message,
		cid:     nil,
	})
}

// PublishAMANStateEvent broadcasts one already-projected complete replacement
// to authenticated frontend clients for the event airport.
func (hub *Hub) PublishAMANStateEvent(event frontend.AMANStateEvent, session ...int32) {
	if len(session) > 0 && session[0] > 0 {
		hub.publish(internalMessage{session: session[0], message: event})
		return
	}
	if event.Data.SessionID > 0 {
		hub.publish(internalMessage{session: event.Data.SessionID, message: event})
	}
}

// SendToPluginMembership routes own-instance presentation data, such as runway
// mismatches, to matching tabs without broadcasting it to another own instance.
func (hub *Hub) SendToPluginMembership(cid string, board events.BoardContext, message frontend.OutgoingMessage) {
	hub.publish(internalMessage{session: board.SessionID, cid: &cid, board: &board, message: message})
}
func matchesOwnBoard(selected, target *events.BoardContext) bool {
	return target == nil || (selected != nil && selected.SessionID == target.SessionID && selected.InstanceID == target.InstanceID && selected.MembershipID == target.MembershipID && selected.Generation == target.Generation && selected.TransportGeneration == target.TransportGeneration)
}
func (hub *Hub) Send(session int32, cid string, message frontend.OutgoingMessage) {
	hub.publish(internalMessage{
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
	hub.publishContext(context.Background(), message)
}

func (hub *Hub) publishContext(ctx context.Context, message internalMessage) {
	if hub.recordAccepted != nil && message.cid == nil && message.session > 0 {
		if err := hub.recordAccepted(ctx, message.session, message.message); err != nil {
			slog.Error("Failed to archive accepted controller activity", "session", message.session, "error", err)
		}
	}
	select {
	case hub.send <- message:
		return
	case <-ctx.Done():
		return
	default:
	}

	started := time.Now()
	select {
	case hub.send <- message:
	case <-ctx.Done():
	}
	metrics.RecordHubPublishBlocked(ctx, hubSource, time.Since(started))
}

// SetRecordingSink is configured during assembly, before any publishers start.
func (hub *Hub) SetRecordingSink(sink func(context.Context, int32, frontend.OutgoingMessage) error) {
	hub.recordAccepted = sink
}

func (hub *Hub) GetServer() shared.Server {
	return hub.server
}

func (hub *Hub) SetServer(server shared.Server) {
	hub.server = server
	hub.snapshotBuilder = nil
	hub.stripUpdateService = hub.newStripUpdateService()
}

func (hub *Hub) SetValidationService(validationService validationStatusAcknowledger) {
	hub.validationService = validationService
}

func (hub *Hub) getStripUpdateService() frontendStripUpdateUseCase {
	if hub.stripUpdateService != nil {
		return hub.stripUpdateService
	}
	hub.stripUpdateService = hub.newStripUpdateService()
	return hub.stripUpdateService
}

func (hub *Hub) newStripUpdateService() frontendStripUpdateUseCase {
	if hub.server == nil {
		return nil
	}

	var standUpdater frontendStripUpdateStandUpdater
	if hub.stripService != nil {
		standUpdater = hub.stripService
	}

	var pdcReevaluator pdcInvalidValidationStripReevaluator
	if reevaluator, ok := hub.stripService.(pdcInvalidValidationStripReevaluator); ok {
		pdcReevaluator = reevaluator
	}

	var departureReevaluator departureValidationStripReevaluator
	if reevaluator, ok := hub.stripService.(departureValidationStripReevaluator); ok {
		departureReevaluator = reevaluator
	}

	return NewFrontendStripUpdateService(
		hub.server.GetStripRepository(),
		hub.server.GetSessionRepository(),
		hub.server.GetEuroscopeHub(),
		hub.server.GetCdmService(),
		standUpdater,
		pdcReevaluator,
		departureReevaluator,
		hub,
	)
}

func (hub *Hub) HandleNewConnection(conn *gorilla.Conn, user shared.AuthenticatedUser, authenticationEvent events.AuthenticationEvent) (*Client, error) {
	sessionRepo := hub.server.GetSessionRepository()

	selected, err := selectionFromAuthentication(authenticationEvent)
	if err != nil {
		return nil, err
	}
	if _, production := hub.server.GetEuroscopeHub().(frontendBoardSource); production && selected.explicit() && selected.board == nil {
		return nil, shared.RejectAction("complete board context required")
	}
	controller, err := hub.controllerForSelection(user.GetCid(), selected)

	var session int32
	var sessionName, position, airport, callsign string
	readOnly := false
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}

		session = WaitingForEuroscopeConnectionSessionId
		sessionName = ""
		position = WaitingForEuroscopeConnectionPosition
		airport = WaitingForEuroscopeConnectionAirport
		callsign = WaitingForEuroscopeConnectionCallsign
	} else {
		dbSession, err := sessionRepo.GetByID(context.Background(), controller.Session)

		if err != nil {
			// this should not really happen due to the foreign key constraint on the controller table
			return nil, err
		}

		if selected.board != nil && (dbSession.ID != selected.board.SessionID || dbSession.Airport != selected.board.Airport || dbSession.Name != selected.board.Environment) {
			return nil, shared.RejectAction("selected board does not match its airport environment")
		}
		session = dbSession.ID
		sessionName = dbSession.Name
		position = controller.Position
		airport = dbSession.Airport
		callsign = controller.Callsign
		if esHub := hub.server.GetEuroscopeHub(); esHub != nil {
			readOnly = hub.controllerReadOnly(controller, user.GetCid())
			if source, ok := esHub.(frontendBoardSource); ok && selected.board != nil {
				_, _, readOnly, err = source.AuthorizeFrontendBoard(user.GetCid(), *selected.board)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	// If no EuroScope client is currently online for this airport, or the session has not yet
	// completed its first full sync, put the frontend client into the waiting state.
	// CidOnline will associate it with the session when ES connects and syncs.
	if airport != WaitingForEuroscopeConnectionAirport {
		esHub := hub.server.GetEuroscopeHub()
		if esHub != nil && (!esHub.HasActiveClientForAirport(airport) || !esHub.IsSessionSynced(session)) {
			slog.Info("No EuroScope client online or session not yet synced; frontend will wait",
				slog.String("cid", user.GetCid()),
				slog.String("airport", airport),
			)
			session = WaitingForEuroscopeConnectionSessionId
			sessionName = ""
			position = WaitingForEuroscopeConnectionPosition
			airport = WaitingForEuroscopeConnectionAirport
			callsign = WaitingForEuroscopeConnectionCallsign
		}
	}

	// Create and return the client
	client := &Client{
		selection:   selected,
		conn:        conn,
		user:        user,
		session:     session,
		sessionName: sessionName,
		send:        make(chan events.OutgoingMessage, clientSendQueueSize),
		closed:      make(chan struct{}),
		hub:         hub,
		position:    position,
		airport:     airport,
		callsign:    callsign,
		version:     strings.TrimSpace(authenticationEvent.Version),
		readOnly:    readOnly,
	}

	hub.register <- client

	return client, nil
}

func (hub *Hub) sendInitialEvent(ctx context.Context, client *Client) {
	client.initialPending = true
	builder := hub.getSnapshotBuilder()

	event, cachedAtis, err := builder.Build(ctx, InitialSnapshotRequest{
		Board:     client.selection.board,
		SessionID: client.session,
		Position:  client.position,
		Airport:   client.airport,
		Callsign:  client.callsign,
		UserCID:   client.GetCid(),
		ReadOnly:  client.readOnly,
	})
	if err != nil {
		slog.Error("Failed to build initial frontend snapshot", slog.Any("error", err), slog.Int("session", int(client.session)))
		return
	}
	if source, ok := hub.server.GetEuroscopeHub().(frontendBoardSource); ok && client.selection.board != nil {
		controller, definition, readOnly, authErr := source.AuthorizeFrontendBoard(client.GetCid(), *client.selection.board)
		if authErr != nil {
			// Only this already-authorized live socket can retain/read its board
			// after own loss. A new socket still requires live authorization.
			if !client.readOnly || client.boardDefinition == nil {
				return
			}
			definition = *client.boardDefinition
			readOnly = true
			event.Observer = client.boardObserver
		} else {
			client.boardDefinition = &definition
			client.boardObserver = controller.Observer
			event.Observer = controller.Observer
		}
		event.Definition = &definition
		event.TransitionAltitude = definition.TransitionAltitudeFT
		if readiness, ok := source.(frontendBoardReadinessSource); ok {
			event.OwnPluginReady = readiness.FrontendBoardReady(client.GetCid(), *client.selection.board)
		}
		event.ReadOnly = readOnly
		client.SetReadOnly(readOnly)
	}
	if provider, ok := hub.server.GetEuroscopeHub().(interface {
		CurrentAircraftSelection(string, events.BoardContext) *frontend.AircraftSelection
	}); ok && client.selection.board != nil {
		event.AircraftSelection = provider.CurrentAircraftSelection(client.GetCid(), *client.selection.board)
	}
	event.Capabilities.AMANFMP = !event.ReadOnly && hub.hasAMANFMPAuthority(client)
	if provider, ok := hub.server.GetCdmService().(interface {
		CurrentInboundDepartures(int32, string) frontend.InboundDeparturesEvent
	}); ok {
		snapshot := provider.CurrentInboundDepartures(client.session, client.airport)
		event.InboundDepartures = &snapshot
	}

	if !client.Enqueue(event) {
		return
	}
	client.boardReady = event.OwnPluginReady
	client.initialPending = false
	var availableFamilies map[string]bool
	if hub.amanStateProvider != nil {
		amanState, stateErr := hub.amanStateProvider.CurrentAMANState(aman.WithSession(ctx, client.session), client.airport)
		if stateErr != nil {
			slog.Error("Failed to load initial AMAN state", slog.Any("error", stateErr), slog.String("airport", client.airport))
		} else {
			client.Enqueue(amanState)
			availableFamilies = availableSTARFamilies(amanState.Data)
		}
	}
	if hub.amanCommandService != nil {
		hub.sendAMANFMPAuthority(ctx, client, availableFamilies)
	}
	if hub.amanCoordination != nil {
		hub.sendAMANCoordinationSnapshot(ctx, client)
	}
	if cachedAtis != nil {
		client.Enqueue(*cachedAtis)
	}
}

func (hub *Hub) sendAMANCoordinationSnapshot(ctx context.Context, client *Client) {
	identity := client.messageIdentity(ctx)
	result, err := hub.amanCoordination.Snapshot(ctx, coordinationrequest.CommandContext{
		SessionID: identity.session, Airport: identity.airport, Actor: client.GetCid(), Role: hub.amanRoleForIdentity(identity), ReceivedAt: hub.amanNow().UTC(),
		Controller: coordinationrequest.ControllerID(strings.TrimSpace(identity.callsign)), FMPAuthority: hub.holdsForcedFMP(identity, client.GetCid()),
	})
	if err != nil {
		slog.Error("Failed to project AMAN coordination", slog.Any("error", err))
		return
	}
	client.Enqueue(frontend.AMANCoordinationStateEvent{Type: frontend.AMANCoordinationStateType, Version: frontend.AMANWireVersion, Revision: result.Revision, Requests: result.Requests})
}

func (hub *Hub) refreshAMANCoordination(airport string) {
	select {
	case hub.amanRefresh <- airport:
	default:
		slog.Warn("Dropping duplicate AMAN coordination refresh", slog.String("airport", airport))
	}
}

func (hub *Hub) RefreshAMANCoordination(airport string) { hub.refreshAMANCoordination(airport) }

func MapTacticalStripToPayload(ts *internalModels.TacticalStrip) frontend.TacticalStripPayload {
	aircraft := ""
	if ts.Aircraft != nil {
		aircraft = *ts.Aircraft
	}
	confirmedBy := ""
	if ts.ConfirmedBy != nil {
		confirmedBy = *ts.ConfirmedBy
	}
	return frontend.TacticalStripPayload{
		ID:          ts.ID,
		SessionID:   ts.SessionID,
		Type:        ts.Type,
		Bay:         ts.Bay,
		Label:       ts.Label,
		Aircraft:    aircraft,
		ProducedBy:  ts.ProducedBy,
		Owner:       ts.Owner,
		Marked:      ts.Marked,
		TimerStart:  ts.TimerStart,
		Sequence:    ts.Sequence,
		Confirmed:   ts.Confirmed,
		ConfirmedBy: confirmedBy,
		CreatedAt:   ts.CreatedAt,
	}
}

func MapStripToFrontendModel(strip *internalModels.Strip) frontend.Strip {
	return MapStripToFrontendModelWithClx(strip, clx.Context{})
}

func MapStripToFrontendModelWithClx(strip *internalModels.Strip, clxContext clx.Context) frontend.Strip {
	cdm := strip.CdmData
	if cdm == nil {
		cdm = (&internalModels.CdmData{}).Normalize()
	}
	cdmEvent := shared.BuildFrontendCdmDataEvent(strip.Callsign, cdm)

	return frontend.Strip{
		ID: strip.ID, BoardState: strip.BoardState,
		Callsign:                  strip.Callsign,
		Origin:                    strip.Origin,
		Destination:               strip.Destination,
		Alternate:                 helpers.ValueOrDefault(strip.Alternative),
		Route:                     helpers.ValueOrDefault(strip.Route),
		Remarks:                   helpers.ValueOrDefault(strip.Remarks),
		Runway:                    helpers.ValueOrDefault(strip.Runway),
		Squawk:                    helpers.ValueOrDefault(strip.Squawk),
		AssignedSquawk:            helpers.ValueOrDefault(strip.AssignedSquawk),
		Sid:                       helpers.ValueOrDefault(strip.Sid),
		Star:                      helpers.ValueOrDefault(strip.Star),
		ClearedAltitude:           helpers.ValueOrDefault(strip.ClearedAltitude),
		Hold:                      strip.Hold,
		HoldType:                  strip.HoldType,
		HoldEat:                   strip.HoldEat,
		RequestedAltitude:         helpers.ValueOrDefault(strip.RequestedAltitude),
		Heading:                   helpers.ValueOrDefault(strip.Heading),
		PositionAltitude:          helpers.ValueOrDefault(strip.PositionAltitude),
		AircraftType:              helpers.ValueOrDefault(strip.AircraftType),
		AircraftCategory:          helpers.ValueOrDefault(strip.AircraftCategory),
		SpokenCallsign:            helpers.ValueOrDefault(strip.SpokenCallsign),
		Stand:                     helpers.ValueOrDefault(strip.Stand),
		Capabilities:              rnav.EffectiveCapability(helpers.ValueOrDefault(strip.AircraftType), helpers.ValueOrDefault(strip.Remarks)),
		CommunicationType:         internalModels.NormalizeCommunicationType(helpers.ValueOrDefault(strip.CommunicationType)),
		Bay:                       strip.Bay,
		ReleasePoint:              helpers.ValueOrDefault(strip.ReleasePoint),
		Version:                   strip.Version,
		Sequence:                  helpers.ValueOrDefault(strip.Sequence),
		NextControllers:           strip.NextOwners,
		PreviousControllers:       strip.PreviousOwners,
		RouteSectors:              routeSectorsOrEmpty(strip.RouteSectors),
		NextDisplay:               mapNextDisplayToDTO(strip.NextDisplay),
		Owner:                     helpers.ValueOrDefault(strip.Owner),
		Eobt:                      cdmEvent.Eobt,
		FlightPlanEET:             strip.FlightPlanEET,
		Tobt:                      cdmEvent.Tobt,
		TobtSetBy:                 cdmEvent.TobtSetBy,
		Tsat:                      cdmEvent.Tsat,
		Ttot:                      cdmEvent.Ttot,
		Ctot:                      cdmEvent.Ctot,
		TaxiMinutes:               cdmEvent.TaxiMinutes,
		TaxiRunway:                cdmEvent.TaxiRunway,
		Aobt:                      cdmEvent.Aobt,
		StartupGiven:              cdmEvent.StartupGiven,
		Asat:                      cdmEvent.Asat,
		Asrt:                      cdmEvent.Asrt,
		Tsac:                      cdmEvent.Tsac,
		Status:                    cdmEvent.Status,
		DeicePlatform:             cdmEvent.DeicePlatform,
		DeicePlatformAcknowledged: cdmEvent.DeicePlatformAcknowledged,
		MostPenalizingAirspace:    cdmEvent.MostPenalizingAirspace,
		EcfmpID:                   cdmEvent.EcfmpID,
		CtotSource:                cdmEvent.CtotSource,
		Phase:                     cdmEvent.Phase,
		EcfmpRestrictions:         cdmEvent.EcfmpRestrictions,
		PdcState:                  strip.PdcState,
		PdcRequestRemarks:         helpers.ValueOrDefault(strip.PdcRequestRemarks),
		StartReq:                  strip.StartReq,
		Marked:                    strip.Marked,
		Registration:              helpers.ValueOrDefault(strip.Registration),
		TrackingController:        strip.TrackingController,
		RunwayCleared:             strip.RunwayCleared,
		RunwayConfirmed:           strip.RunwayConfirmed,
		Aldt:                      truncateFrontendClockValue(helpers.ValueOrDefault(strip.EffectiveAldt())),
		UnexpectedChangeFields:    strip.UnexpectedChangeFields,
		ControllerModifiedFields:  strip.ControllerModifiedFields,
		IsManual:                  strip.IsManual,
		PersonsOnBoard:            helpers.ValueOrDefault(strip.PersonsOnBoard),
		FplType:                   helpers.ValueOrDefault(strip.FplType),
		FlightRules:               strip.FlightRules,
		Language:                  helpers.ValueOrDefault(strip.Language),
		HasFP:                     strip.HasFP,
		ValidationStatus:          mapValidationStatusToDTO(strip.ValidationStatus),
		ClxValidation:             mapClxValidationToDTO(clx.Validate(strip, clxContext)),
	}
}

func mapClxValidationToDTO(validation *clx.Validation) *frontend.ClxValidation {
	if validation == nil || len(validation.Faults) == 0 {
		return nil
	}
	faults := make([]frontend.ClxValidationFault, 0, len(validation.Faults))
	for _, fault := range validation.Faults {
		faults = append(faults, frontend.ClxValidationFault{
			Code:        fault.Code,
			Message:     fault.Message,
			NitosRemark: fault.NitosRemark,
			Fields:      append([]string(nil), fault.Fields...),
			OverrideKey: fault.OverrideKey,
		})
	}
	return &frontend.ClxValidation{Faults: faults}
}

func mapValidationStatusToDTO(vs *internalModels.ValidationStatus) *frontend.ValidationStatus {
	if vs == nil {
		return nil
	}
	dto := &frontend.ValidationStatus{
		IssueType:      vs.IssueType,
		Message:        vs.Message,
		OwningPosition: vs.OwningPosition,
		Active:         vs.Active,
		ActivationKey:  vs.ActivationKey,
	}
	if vs.CustomAction != nil {
		dto.CustomAction = &frontend.ValidationAction{
			Label:      vs.CustomAction.Label,
			ActionKind: vs.CustomAction.ActionKind,
			Payload:    vs.CustomAction.Payload,
		}
	}
	return dto
}

func truncateFrontendClockValue(value string) string {
	if len(value) > 4 {
		return value[:4]
	}
	return value
}

func (hub *Hub) CidOnline(session int32, cid string) {
	hub.recordBoardSnapshot(session, cid)
	hub.cidOnline <- cidOnlineMessage{session: session, cid: cid}
}

// SessionSynced releases every frontend that was connected while the session
// was still waiting for its first complete EuroScope sync. A session becomes
// ready as a unit; tying that transition to only the CID that supplied the sync
// leaves the other already-connected controllers waiting indefinitely.
func (hub *Hub) SessionSynced(session int32) {
	hub.sessionSynced <- session
}

func (hub *Hub) CidDisconnect(cid string) {
	hub.cidDisconnect <- cidDisconnectMessage{cid: cid}
}

func (hub *Hub) MembershipDisconnected(session int32, cid string) {
	hub.cidDisconnect <- cidDisconnectMessage{cid: cid, session: session}
}

func (hub *Hub) PluginMembershipDisconnected(session int32, cid, instance, membership string) {
	hub.cidDisconnect <- cidDisconnectMessage{cid: cid, session: session, instance: instance, membership: membership}
}

func (hub *Hub) associateCidOnlineClients(msg cidOnlineMessage) []*Client {
	initial := []*Client{}
	for client := range hub.clients {
		if client.GetCid() != msg.cid {
			continue
		}
		controller, err := hub.controllerForSelection(msg.cid, client.selection)
		if err != nil || controller.Session != msg.session {
			continue
		}
		session, err := hub.server.GetSessionRepository().GetByID(context.Background(), controller.Session)
		if err != nil {
			continue
		}
		if hub.associateClientWithSession(client, msg.session, controller, session, hub.controllerReadOnly(controller, msg.cid)) {
			initial = append(initial, client)
		}
	}
	return initial
}

func (hub *Hub) associateSessionSyncedClients(session int32) []*Client {
	controllerRepo := hub.server.GetControllerRepository()
	sessionRepo := hub.server.GetSessionRepository()

	controllers, err := controllerRepo.ListBySession(context.Background(), session)
	if err != nil {
		slog.Error("Failed to list controllers for synced frontend session",
			slog.Int("session", int(session)), slog.Any("error", err))
		return nil
	}
	dbSession, err := sessionRepo.GetByID(context.Background(), session)
	if err != nil {
		slog.Error("Failed to get synced frontend session",
			slog.Int("session", int(session)), slog.Any("error", err))
		return nil
	}

	controllersByCID := make(map[string]*internalModels.Controller, len(controllers))
	for _, controller := range controllers {
		if controller == nil || controller.Cid == nil {
			continue
		}
		cid := strings.TrimSpace(*controller.Cid)
		if cid != "" {
			controllersByCID[cid] = controller
		}
	}

	initialClients := make([]*Client, 0)
	for client := range hub.clients {
		if client.session != WaitingForEuroscopeConnectionSessionId {
			continue
		}
		controller := controllersByCID[strings.TrimSpace(client.GetCid())]
		if _, live := hub.server.GetEuroscopeHub().(liveFrontendControllerSource); live || client.selection.explicit() {
			selected, err := hub.controllerForSelection(client.GetCid(), client.selection)
			if err != nil || selected.Session != session {
				continue
			}
			controller = selected
		}
		if controller == nil {
			continue
		}
		readOnly := false
		if esHub := hub.server.GetEuroscopeHub(); esHub != nil {
			readOnly = hub.controllerReadOnly(controller, client.GetCid())
		}
		if hub.associateClientWithSession(client, session, controller, dbSession, readOnly) {
			initialClients = append(initialClients, client)
		}
	}
	return initialClients
}

func (hub *Hub) associateWaitingClientIfSessionReady(client *Client) bool {
	if client == nil || client.session != WaitingForEuroscopeConnectionSessionId || hub.server == nil {
		return false
	}

	controller, err := hub.controllerForSelection(client.GetCid(), client.selection)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.Error("Failed to recheck controller for waiting frontend client",
				slog.String("cid", client.GetCid()), slog.Any("error", err))
		}
		return false
	}

	dbSession, err := hub.server.GetSessionRepository().GetByID(context.Background(), controller.Session)
	if err != nil {
		slog.Error("Failed to recheck session for waiting frontend client",
			slog.String("cid", client.GetCid()), slog.Any("error", err))
		return false
	}

	esHub := hub.server.GetEuroscopeHub()
	if esHub == nil || !esHub.HasActiveClientForAirport(dbSession.Airport) || !esHub.IsSessionSynced(controller.Session) {
		return false
	}

	return hub.associateClientWithSession(client, controller.Session, controller, dbSession, hub.controllerReadOnly(controller, client.GetCid()))
}

type liveFrontendControllerSource interface {
	GetFrontendController(string) *internalModels.Controller
}

func (hub *Hub) frontendController(cid string) (*internalModels.Controller, error) {
	if source, ok := hub.server.GetEuroscopeHub().(liveFrontendControllerSource); ok {
		if controller := source.GetFrontendController(cid); controller != nil {
			return controller, nil
		}
		return nil, pgx.ErrNoRows
	}
	return hub.server.GetControllerRepository().GetByCid(context.Background(), cid)
}

// Recover missed online notifications and transient snapshot failures without
// requiring the user to reload or reconnect EuroScope.
func (hub *Hub) retryPendingInitializations(ctx context.Context) {
	for client := range hub.clients {
		select {
		case <-client.closed:
			continue
		default:
		}
		if client.session == WaitingForEuroscopeConnectionSessionId {
			if !hub.associateWaitingClientIfSessionReady(client) {
				continue
			}
			client.initialPending = true
		}
		// A complete read-only snapshot can precede this membership's readiness.
		// Reconcile the exact subscription even when its online notification was
		// missed or discovery never observed the intervening unavailable state.
		if client.selection.board != nil && client.boardDefinition != nil {
			if source, ok := hub.server.GetEuroscopeHub().(frontendBoardReadinessSource); ok {
				ready := source.FrontendBoardReady(client.GetCid(), *client.selection.board)
				if ready != client.boardReady {
					client.initialPending = true
					if !ready {
						client.SetReadOnly(true)
					}
				}
			}
		}
		if client.initialPending {
			hub.sendInitialEvent(ctx, client)
		}
	}
}

func (hub *Hub) associateClientWithSession(client *Client, session int32, controller *internalModels.Controller, dbSession *internalModels.Session, readOnly bool) bool {
	if client == nil || controller == nil || dbSession == nil {
		return false
	}
	if _, ok := hub.server.GetEuroscopeHub().(liveFrontendControllerSource); ok {
		liveController, err := hub.controllerForSelection(client.GetCid(), client.selection)
		if err != nil || liveController == nil || liveController.Session != session {
			return false
		}
		controller = liveController
	}
	oldSession := client.session
	oldSessionName := client.sessionName
	oldAirport := client.airport
	oldCallsign := client.callsign
	oldPosition := client.position
	oldReadOnly := client.readOnly
	oldAMANFMPAuthority := hub.hasAMANFMPAuthority(client)
	wasWaiting := oldSession == WaitingForEuroscopeConnectionSessionId

	slog.Debug("Associating frontend client with session",
		slog.String("cid", client.GetCid()),
		slog.Int("session", int(session)))
	client.setIdentity(session, dbSession.Name, controller.Position, dbSession.Airport, controller.Callsign, readOnly)

	switch {
	case oldSession == WaitingForEuroscopeConnectionSessionId && client.sessionName != "":
		metrics.ConnectionClosed(context.Background(), "", "", "frontend", "", client.version)
		metrics.ConnectionOpened(context.Background(), client.sessionName, client.airport, "frontend", client.callsign, client.version)
	case oldSession != WaitingForEuroscopeConnectionSessionId &&
		(oldSessionName != client.sessionName || oldAirport != client.airport || oldCallsign != client.callsign):
		metrics.ConnectionClosed(context.Background(), oldSessionName, oldAirport, "frontend", oldCallsign, client.version)
		metrics.ConnectionOpened(context.Background(), client.sessionName, client.airport, "frontend", client.callsign, client.version)
	}

	return wasWaiting || oldSession != session || oldAirport != client.airport ||
		oldCallsign != client.callsign || oldPosition != client.position ||
		oldReadOnly != client.readOnly || oldAMANFMPAuthority != hub.hasAMANFMPAuthority(client)
}

func (hub *Hub) handleSessionSynced(session int32) {
	hub.refreshAMANFMPAuthority(session)
	hasWaitingClients := false
	for client := range hub.clients {
		if client.session == WaitingForEuroscopeConnectionSessionId {
			hasWaitingClients = true
			break
		}
	}
	if !hasWaitingClients {
		return
	}

	clients := hub.associateSessionSyncedClients(session)
	if len(clients) > 0 {
		slog.Info("EuroScope session synced; releasing waiting frontend clients",
			slog.Int("session", int(session)),
			slog.Int("client_count", len(clients)))
	}
	for _, client := range clients {
		hub.sendInitialEvent(context.Background(), client)
	}
}

func (hub *Hub) handleCidOnline(msg cidOnlineMessage) {
	hub.refreshAMANFMPAuthority(msg.session)
	for _, client := range hub.associateCidOnlineClients(msg) {
		hub.sendInitialEvent(context.Background(), client)
	}
}

func (hub *Hub) handleCidDisconnect(cid string) {
	hub.handleMembershipDisconnected(cid, 0)
}
func (hub *Hub) handleMembershipDisconnected(cid string, session int32) {
	hub.handlePluginMembershipDisconnected(cidDisconnectMessage{cid: cid, session: session})
}
func (hub *Hub) handlePluginMembershipDisconnected(msg cidDisconnectMessage) {
	cid, session := msg.cid, msg.session
	if session != 0 {
		hub.refreshAMANFMPAuthority(session)
	}
	for client := range hub.clients {
		if client.GetCid() == cid && (session == 0 || client.session == session) {
			if msg.membership != "" && client.selection.explicit() && (client.selection.instance != msg.instance || client.selection.membership != msg.membership) {
				continue
			}
			if session == 0 {
				hub.refreshAMANFMPAuthority(client.session)
			}
			if client.selection.board != nil {
				client.initialPending = client.boardDefinition != nil
				client.SetReadOnly(true)
				client.Enqueue(frontend.DisconnectEvent{ReadOnly: true})
				continue
			}
			readOnly := false
			if esHub := hub.server.GetEuroscopeHub(); esHub != nil {
				readOnly = observerInSession(esHub, client.session, cid)
			}
			if client.session != WaitingForEuroscopeConnectionSessionId &&
				(client.sessionName != "" || client.callsign != "" || client.airport != "") {
				metrics.ConnectionClosed(context.Background(), client.sessionName, client.airport, "frontend", client.callsign, client.version)
				metrics.ConnectionOpened(context.Background(), "", "", "frontend", "", client.version)
			}
			client.initialPending = false
			client.setIdentity(WaitingForEuroscopeConnectionSessionId, "", WaitingForEuroscopeConnectionPosition, WaitingForEuroscopeConnectionAirport, WaitingForEuroscopeConnectionCallsign, readOnly)
			client.Enqueue(frontend.DisconnectEvent{ReadOnly: readOnly})
		}
	}
}

func (hub *Hub) SendStripUpdate(session int32, callsign string) {
	hub.SendStripUpdateContext(context.Background(), session, callsign)
}

func (hub *Hub) SendStripUpdateContext(ctx context.Context, session int32, callsign string) {
	hub.sendStripUpdate(ctx, session, callsign, hub.publish)
}

func (hub *Hub) SendAMANArrivalETAUpdate(ctx context.Context, session int32, callsign string) {
	hub.sendStripUpdate(ctx, session, callsign, func(message internalMessage) { hub.publishContext(ctx, message) })
}

func (hub *Hub) sendStripUpdate(ctx context.Context, session int32, callsign string, publish func(internalMessage)) {
	pendingDisconnect := false
	if esHub := hub.server.GetEuroscopeHub(); esHub != nil {
		if checker, ok := esHub.(pendingEuroscopeStripChecker); ok && checker.IsAircraftDisconnectPending(session, callsign) {
			pendingDisconnect = true
		}
	}
	stripRepo := hub.server.GetStripRepository()
	var strip *internalModels.Strip
	var publication *internalModels.StripPublicationSnapshot
	var err error
	if reader, ok := stripRepo.(interface {
		GetStripPublicationSnapshot(context.Context, int32, string) (*internalModels.StripPublicationSnapshot, error)
	}); ok {
		publication, err = reader.GetStripPublicationSnapshot(ctx, session, callsign)
		if err == nil {
			strip = publication.Strip
			ctx = shared.WithStripPublication(ctx, publication)
		}
	} else {
		strip, err = stripRepo.GetByCallsign(ctx, session, callsign)
	}
	if err != nil {
		return
	}
	hub.reportRunwayOccupancy(session, callsign, strip)
	if pendingDisconnect && strip.BoardState == nil {
		return
	}
	if strip.EuroscopeSeenAt == nil && strip.BoardState == nil {
		// VATSIM and SAT maintain planning records in the same table. They must
		// not become frontend flight strips before EuroScope has observed them.
		return
	}

	hub.populateNextDisplayContext(ctx, strip, session)
	model := MapStripToFrontendModelWithClx(strip, hub.makeClxValidationContext(session))
	if repo := hub.server.GetStandAssignmentRepository(); repo != nil {
		var assignment *internalModels.StandAssignment
		var all []*internalModels.StandAssignment
		if publication != nil {
			all = publication.Assignments
			for _, item := range all {
				if item.Callsign == callsign {
					assignment = item
					break
				}
			}
		} else {
			assignment, err = repo.GetAssignment(ctx, session, callsign)
			if err == nil && assignment != nil {
				all, _ = repo.ListAssignments(ctx, session)
			}
		}
		if assignment != nil && standAssignmentFrontendVisible(assignment) {
			entry := mapStandAssignmentEntry(assignment)
			entries := make([]frontend.StandAssignmentEntry, 0, len(all))
			for _, item := range all {
				if standAssignmentFrontendVisible(item) {
					entries = append(entries, mapStandAssignmentEntry(item))
				}
			}
			entry = enrichPublishedStandAssignment(entry, entries, clientAirport(strip, assignment.Direction), hub.standCapabilities)
			model.StandAssignment = &entry
		}
	}

	event := frontend.StripUpdateEvent{
		Strip: model,
	}

	publish(internalMessage{session: session, message: event})
}

// reportRunwayOccupancy tells the EuroScope hub that a strip changed, or is gone
// when strip is nil, so that it can update the plugins that show occupied runways.
func (hub *Hub) reportRunwayOccupancy(session int32, callsign string, strip *internalModels.Strip) {
	if reporter, ok := hub.server.GetEuroscopeHub().(runwayOccupancyReporter); ok {
		reporter.StripRunwayOccupancyChanged(session, callsign, strip)
	}
}

func (hub *Hub) makeClxValidationContext(session int32) clx.Context {
	return clx.Context{
		Now:       time.Now().UTC(),
		Overrides: hub.clxOverrideSnapshot(session),
		Rules:     config.GetClxValidationConfig(),
	}
}

func (hub *Hub) clxOverrideSnapshot(session int32) map[string]bool {
	hub.clxMu.RLock()
	defer hub.clxMu.RUnlock()

	source := hub.clxOverrides[session]
	if len(source) == 0 {
		return nil
	}
	result := make(map[string]bool, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func (hub *Hub) setClxOverride(session int32, overrideKey string) {
	if overrideKey == "" {
		return
	}
	hub.clxMu.Lock()
	defer hub.clxMu.Unlock()
	if hub.sessionRemoved(session) {
		return
	}

	if hub.clxOverrides[session] == nil {
		hub.clxOverrides[session] = make(map[string]bool)
	}
	hub.clxOverrides[session][overrideKey] = true
}

func (hub *Hub) SendControllerOnline(session int32, callsign string, position string, identifier string, ownedSectors []string) {
	hub.controllerAMANPresenceChanged(session)
	hub.broadcastController(session, frontend.ControllerOnlineEvent{
		Controller: hub.controllerPayload(session, callsign, position, identifier, ownedSectors),
	})
}

func (hub *Hub) SendControllerUpdate(session int32, callsign string, position string, identifier string, ownedSectors []string) {
	hub.broadcastController(session, frontend.ControllerUpdateEvent{
		Controller: hub.controllerPayload(session, callsign, position, identifier, ownedSectors),
	})
}

func (hub *Hub) controllerPayload(session int32, callsign string, position string, identifier string, ownedSectors []string) frontend.Controller {
	payload := frontend.Controller{
		Callsign:     callsign,
		Position:     position,
		Identifier:   identifier,
		OwnedSectors: slices.Clone(ownedSectors),
	}

	if hub.server != nil {
		controllerRepo := hub.server.GetControllerRepository()
		if controllerRepo != nil {
			controller, err := controllerRepo.GetByCallsign(context.Background(), session, callsign)
			if err == nil && controller != nil {
				payload.Observer = controller.Observer
			}
		}
	}

	if pos, err := config.GetPositionBasedOnFrequency(position); err == nil {
		payload.Section = pos.Section
	}

	if (payload.Identifier != "" || len(payload.OwnedSectors) > 0) || hub.server == nil {
		return payload
	}

	sectorRepo := hub.server.GetSectorOwnerRepository()
	if sectorRepo == nil {
		return payload
	}

	sectors, err := sectorRepo.ListBySession(context.Background(), session)
	if err != nil {
		slog.Warn("Failed to load sector ownership for controller payload",
			slog.String("callsign", callsign),
			slog.Int("session", int(session)),
			slog.Any("error", err))
		return payload
	}

	sectorsMap := make(map[string]*internalModels.SectorOwner, len(sectors))
	for _, sector := range sectors {
		if sector == nil {
			continue
		}
		sectorsMap[sector.Position] = sector
	}

	enriched := buildFrontendController(callsign, position, sectorsMap)
	if payload.Identifier == "" {
		payload.Identifier = enriched.Identifier
	}
	if len(payload.OwnedSectors) == 0 {
		payload.OwnedSectors = enriched.OwnedSectors
	}
	if payload.Section == "" {
		payload.Section = enriched.Section
	}

	return payload
}

func (hub *Hub) broadcastController(session int32, event frontend.OutgoingMessage) {
	hub.Broadcast(session, event)
}

func (hub *Hub) SendControllerOffline(session int32, callsign string, position string, identifier string) {
	hub.controllerAMANPresenceChanged(session)
	section := ""
	if pos, err := config.GetPositionBasedOnFrequency(position); err == nil {
		section = pos.Section
	}
	event := frontend.ControllerOfflineEvent{
		Controller: frontend.Controller{
			Callsign:   callsign,
			Position:   position,
			Identifier: identifier,
			Section:    section,
		},
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendAssignedSquawkEvent(session int32, callsign string, squawk string) {
	event := frontend.AssignedSquawkEvent{
		Callsign: callsign,
		Squawk:   squawk,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendSquawkEvent(session int32, callsign string, squawk string) {
	event := frontend.SquawkEvent{
		Callsign: callsign,
		Squawk:   squawk,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendRequestedAltitudeEvent(session int32, callsign string, altitude int32) {
	event := frontend.RequestedAltitudeEvent{
		Callsign: callsign,
		Altitude: altitude,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendClearedAltitudeEvent(session int32, callsign string, altitude int32) {
	event := frontend.ClearedAltitudeEvent{
		Callsign: callsign,
		Altitude: altitude,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendHoldEvent(session int32, callsign string, hold string, holdType string, holdEat string) {
	event := frontend.HoldEvent{
		Callsign: callsign,
		Hold:     hold,
		HoldType: holdType,
		HoldEat:  holdEat,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendBayEvent(session int32, callsign string, bay string, sequence int32) {
	event := frontend.BayEvent{
		Callsign: callsign,
		Bay:      bay,
		Sequence: sequence,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendBulkBayEvent(session int32, bay string, strips []frontend.BulkBayEntry) {
	hub.Broadcast(session, frontend.BulkBayEvent{Bay: bay, Strips: strips})
	for _, strip := range strips {
		hub.publishRevisionedStrip(session, strip.Callsign)
	}
}

func (hub *Hub) SendAircraftDisconnect(session int32, callsign string) {
	hub.reportRunwayOccupancy(session, callsign, nil)
	event := frontend.AircraftDisconnectEvent{
		Callsign: callsign,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendStandEvent(session int32, callsign string, stand string) {
	event := frontend.StandEvent{
		Callsign: callsign,
		Stand:    stand,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendStandAssignmentBroadcast(session int32, entry frontend.StandAssignmentEntry) {
	hub.Broadcast(session, frontend.StandAssignmentUpdateEvent{
		Assignment: entry,
	})
}

func (hub *Hub) SendStandAssignmentRemoved(session int32, callsign string) {
	hub.Broadcast(session, frontend.StandAssignmentRemovedEvent{Callsign: callsign})
}

func (hub *Hub) enrichedStandAssignmentEntry(sessionID int32, assignment *internalModels.StandAssignment) frontend.StandAssignmentEntry {
	entry := mapStandAssignmentEntry(assignment)
	session, err := hub.server.GetSessionRepository().GetByID(context.Background(), sessionID)
	if err != nil {
		return entry
	}
	all, err := hub.server.GetStandAssignmentRepository().ListAssignments(context.Background(), sessionID)
	if err != nil {
		return entry
	}
	entries := make([]frontend.StandAssignmentEntry, 0, len(all))
	for _, item := range all {
		if standAssignmentFrontendVisible(item) {
			entries = append(entries, mapStandAssignmentEntry(item))
		}
	}
	enrichStandAssignmentBlocking(entries, session.Airport, hub.standCapabilities)
	for _, candidate := range entries {
		if strings.EqualFold(candidate.Callsign, assignment.Callsign) {
			return candidate
		}
	}
	return entry
}

func (hub *Hub) PublishStandAllocation(ctx context.Context, result services.StandAllocationResult) error {
	sessionID := result.Assignment.SessionID
	publishEntries := []frontend.StandAssignmentEntry{}
	if !result.Removed && standAssignmentFrontendVisible(&result.Assignment) {
		publishEntries = append(publishEntries, mapStandAssignmentEntry(&result.Assignment))
	}
	var hiddenArrivals []frontend.StandAssignmentEntry
	var assignmentRevisions map[int64]int32
	blockEntries := []frontend.StandBlockEntry{}
	assignmentStatusReady := false
	snapshotReady := false

	session, err := hub.server.GetSessionRepository().GetByID(ctx, sessionID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to enrich committed stand allocation publication", slog.Int("session", int(sessionID)), slog.Any("error", err))
	} else if repo := hub.server.GetStandAssignmentRepository(); repo != nil {
		all, assignmentsErr := repo.ListAssignments(ctx, sessionID)
		if assignmentsErr != nil {
			slog.ErrorContext(ctx, "Failed to list committed stand assignments for publication", slog.Int("session", int(sessionID)), slog.Any("error", assignmentsErr))
		} else {
			publishEntries = make([]frontend.StandAssignmentEntry, 0, len(all))
			assignmentRevisions = make(map[int64]int32, len(all))
			for _, item := range all {
				if item == nil {
					continue
				}
				assignmentRevisions[item.ID] = item.Version
				entry := mapStandAssignmentEntry(item)
				if standAssignmentFrontendVisible(item) {
					publishEntries = append(publishEntries, entry)
				} else {
					// Reconcile strip warnings for hidden estimates too. Only a
					// blocked pin should carry a warning at this stage.
					if !services.HasPinnedArrivalPromotionConflict(item) {
						entry.ConflictReason = nil
					}
					hiddenArrivals = append(hiddenArrivals, entry)
				}
			}
			enrichStandAssignmentBlocking(publishEntries, session.Airport, hub.standCapabilities)
			assignmentStatusReady = true
		}

		blocks, blocksErr := repo.ListBlocks(ctx, sessionID)
		if blocksErr != nil {
			slog.ErrorContext(ctx, "Failed to list committed stand blocks for publication", slog.Int("session", int(sessionID)), slog.Any("error", blocksErr))
		} else {
			blockEntries = make([]frontend.StandBlockEntry, 0, len(blocks))
			for _, block := range blocks {
				if block != nil {
					blockEntries = append(blockEntries, mapStandBlockEntry(block, session.Airport, hub.standCapabilities))
				}
			}
			snapshotReady = assignmentStatusReady
		}
	}

	publicationMode := "assignment_fallback"
	if snapshotReady {
		publicationMode = "snapshot"
	} else if assignmentStatusReady {
		publicationMode = "block_fallback"
	}
	metrics.RecordStandPublication(ctx, publicationMode, len(publishEntries))

	if assignmentStatusReady && hub.validationService != nil {
		for _, published := range slices.Concat(publishEntries, hiddenArrivals) {
			conflictReason := ""
			if published.ConflictReason != nil {
				conflictReason = *published.ConflictReason
			}
			assignments := internalModels.StandValidationAssignments{
				Target: internalModels.StandAssignmentRevision{ID: published.ID, Version: published.Version}, Session: assignmentRevisions,
			}
			if err := hub.validationService.ReconcileStandAssignmentValidation(ctx, sessionID, published.Callsign, published.Direction, published.BlockedBy, conflictReason, assignments); err != nil {
				slog.ErrorContext(ctx, "Failed to reconcile stand assignment validation", slog.String("callsign", published.Callsign), slog.Any("error", err))
			}
		}
	}
	for _, published := range publishEntries {
		// A successful reload is followed by one authoritative snapshot below.
		// Sending every assignment individually as well turns one lifecycle
		// change into O(assignments * clients) queued websocket messages and can
		// disconnect otherwise healthy clients during a short burst. Keep the
		// incremental event only as the degraded fallback when a snapshot could
		// not be assembled.
		if !snapshotReady {
			hub.SendStandAssignmentBroadcast(sessionID, published)
		}
	}

	removed := make([]internalModels.StandAssignment, 0, len(result.RemovedAssignments)+1)
	seenRemoved := map[string]struct{}{}
	addRemoved := func(assignment internalModels.StandAssignment) {
		key := strings.ToUpper(strings.TrimSpace(assignment.Callsign))
		if key == "" {
			return
		}
		if _, exists := seenRemoved[key]; exists {
			return
		}
		seenRemoved[key] = struct{}{}
		removed = append(removed, assignment)
	}
	if result.Removed {
		addRemoved(result.Assignment)
	}
	for _, assignment := range result.RemovedAssignments {
		addRemoved(assignment)
	}
	for _, assignment := range removed {
		if hub.validationService != nil {
			if err := hub.validationService.ReconcileStandAssignmentValidation(ctx, sessionID, assignment.Callsign, assignment.Direction, nil, "", internalModels.StandValidationAssignments{}); err != nil {
				slog.ErrorContext(ctx, "Failed to clear removed stand assignment validation", slog.String("callsign", assignment.Callsign), slog.Any("error", err))
			}
		}
		if !snapshotReady {
			hub.SendStandAssignmentRemoved(sessionID, assignment.Callsign)
		}
	}

	var publicationErr error
	if snapshotReady {
		publicationErr = hub.publishCurrentStandSnapshot(ctx, sessionID, session.Airport)
		if publicationErr != nil && ctx.Err() == nil {
			// Retry a fresh, serialized read. The earlier assembled snapshot may
			// already have been superseded by a concurrent publication.
			publicationErr = hub.publishCurrentStandSnapshot(ctx, sessionID, session.Airport)
		}
		if publicationErr != nil {
			slog.ErrorContext(ctx, "Failed to publish current stand snapshot", slog.Int("session", int(sessionID)), slog.Any("error", publicationErr))
		}
	}

	euroscopeHub := hub.server.GetEuroscopeHub()
	removedStandChanges := make(map[string]struct{}, len(result.RemovedStandChanges)+1)
	if result.Removed && result.StandChanged {
		removedStandChanges[strings.ToUpper(strings.TrimSpace(result.Assignment.Callsign))] = struct{}{}
	}
	for _, assignment := range result.RemovedStandChanges {
		removedStandChanges[strings.ToUpper(strings.TrimSpace(assignment.Callsign))] = struct{}{}
	}
	for _, assignment := range removed {
		_, standChanged := removedStandChanges[strings.ToUpper(strings.TrimSpace(assignment.Callsign))]
		if standChanged {
			hub.SendStandEvent(sessionID, assignment.Callsign, "")
		}
		if standChanged {
			hub.sendAllocatedStandToEuroscope(ctx, euroscopeHub, assignment, "")
		}
	}
	if !result.Removed && result.StandChanged {
		hub.SendStandEvent(sessionID, result.Assignment.Callsign, result.Assignment.Stand)
	}
	if !result.Removed && result.NotifyEuroscope {
		hub.sendAllocatedStandToEuroscope(ctx, euroscopeHub, result.Assignment, result.Assignment.Stand)
	}
	return publicationErr
}

func (hub *Hub) sendAllocatedStandToEuroscope(ctx context.Context, euroscopeHub shared.EuroscopeHub, assignment internalModels.StandAssignment, stand string) {
	if euroscopeHub == nil {
		return
	}
	if strings.EqualFold(assignment.Direction, string(sat.AssignmentDirectionArrival)) && assignment.Stage != services.StageConfirmed {
		return
	}

	if _, human := shared.HumanCommand(ctx); human {
		if err := shared.DispatchCommand(ctx, assignment.SessionID, esCommands.StandEvent{Callsign: assignment.Callsign, Stand: stand}, nil); err != nil {
			slog.WarnContext(ctx, "Stand command binding unavailable", slog.Any("error", err))
		}
		return
	}
	cid := hub.standUpdateRecipient(ctx, assignment)
	if cid == "" {
		cid = strings.TrimSpace(euroscopeHub.GetMasterCid(assignment.SessionID))
	}
	if cid == "" {
		return
	}
	if err := shared.DispatchEuroscopeCommand(ctx, euroscopeHub, assignment.SessionID, cid, esCommands.StandEvent{Callsign: assignment.Callsign, Stand: stand}, func() { euroscopeHub.SendStand(assignment.SessionID, cid, assignment.Callsign, stand) }); err != nil {
		slog.WarnContext(ctx, "Automatic stand executor unavailable", slog.Any("error", err))
	}
}

func (hub *Hub) standUpdateRecipient(ctx context.Context, assignment internalModels.StandAssignment) string {
	if hub.server == nil || hub.server.GetStripRepository() == nil || hub.server.GetControllerRepository() == nil {
		return ""
	}

	strip, err := hub.server.GetStripRepository().GetByCallsign(ctx, assignment.SessionID, assignment.Callsign)
	if err != nil || strip == nil || strings.TrimSpace(strip.TrackingController) == "" {
		return ""
	}
	controller, err := hub.server.GetControllerRepository().GetByCallsign(ctx, assignment.SessionID, strip.TrackingController)
	if err != nil || controller == nil || controller.Cid == nil {
		return ""
	}
	return strings.TrimSpace(*controller.Cid)
}

func clientAirport(strip *internalModels.Strip, direction string) string {
	if direction == "DEPARTURE" {
		return strip.Origin
	}
	return strip.Destination
}

func (hub *Hub) SendStandBlockBroadcast(session int32, stand string, block *frontend.StandBlockEntry, blockID ...int64) {
	id := int64(0)
	if len(blockID) > 0 {
		id = blockID[0]
	}
	hub.Broadcast(session, frontend.StandBlockUpdateEvent{
		Stand:   stand,
		Block:   block,
		BlockID: id,
	})
}

func (hub *Hub) PublishStandBlockRemoval(_ context.Context, block internalModels.StandBlock) error {
	hub.SendStandBlockBroadcast(block.SessionID, block.Stand, nil, block.ID)
	return nil
}

func (hub *Hub) publishCurrentStandSnapshot(ctx context.Context, session int32, airport string) error {
	value, _ := hub.standSnapshotLocks.LoadOrStore(session, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	repo := hub.server.GetStandAssignmentRepository()
	all, err := repo.ListAssignments(ctx, session)
	if err != nil {
		return err
	}
	blocks, err := repo.ListBlocks(ctx, session)
	if err != nil {
		return err
	}
	assignments := make([]frontend.StandAssignmentEntry, 0, len(all))
	for _, assignment := range all {
		if standAssignmentFrontendVisible(assignment) {
			assignments = append(assignments, mapStandAssignmentEntry(assignment))
		}
	}
	enrichStandAssignmentBlocking(assignments, airport, hub.standCapabilities)
	entries := make([]frontend.StandBlockEntry, 0, len(blocks))
	for _, block := range blocks {
		if block != nil {
			entries = append(entries, mapStandBlockEntry(block, airport, hub.standCapabilities))
		}
	}
	hub.SendStandStatusSnapshot(session, assignments, entries)
	return nil
}

func (hub *Hub) SendStandStatusSnapshot(session int32, assignments []frontend.StandAssignmentEntry, blocks []frontend.StandBlockEntry) {
	hub.Broadcast(session, frontend.StandStatusSnapshotEvent{
		Assignments: assignments,
		Blocks:      blocks,
	})
}

func (hub *Hub) SendSetHeadingEvent(session int32, callsign string, heading int32) {
	event := frontend.SetHeadingEvent{
		Callsign: callsign,
		Heading:  heading,
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendSetHeadingEventWithStrip(session int32, callsign string, heading int32, strip *internalModels.Strip) {
	event := frontend.SetHeadingEvent{Callsign: callsign, Heading: heading}
	if strip != nil {
		event.Version = strip.Version
		event.ClxValidation = mapClxValidationToDTO(clx.Validate(strip, hub.makeClxValidationContext(session)))
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendCommunicationTypeEvent(session int32, callsign string, communicationType string) {
	event := frontend.CommunicationTypeEvent{
		Callsign:          callsign,
		CommunicationType: internalModels.NormalizeCommunicationType(communicationType),
	}
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, callsign)
}

func (hub *Hub) SendCoordinationTransfer(session int32, callsign, from, to string) {
	event := frontend.CoordinationTransferBroadcastEvent{
		Callsign: callsign,
		From:     from,
		To:       to,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendCoordinationAssume(session int32, callsign, position string) {
	event := frontend.CoordinationAssumeBroadcastEvent{
		Callsign: callsign,
		Position: position,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendCoordinationReject(session int32, callsign, position string) {
	event := frontend.CoordinationRejectBroadcastEvent{
		Callsign: callsign,
		Position: position,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendCoordinationFree(session int32, callsign string) {
	event := frontend.CoordinationFreeBroadcastEvent{
		Callsign: callsign,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendOwnersUpdate(session int32, callsign, owner string, nextOwners []string, previousOwners []string, nextDisplay *internalModels.NextDisplay) {
	hub.sendOwnersUpdate(session, callsign, owner, nextOwners, previousOwners, nextDisplay, nil)
}

// SendRouteOwnersUpdate is SendOwnersUpdate after a route recalculation: it also
// carries the sectors of the recomputed ground route.
func (hub *Hub) SendRouteOwnersUpdate(session int32, callsign, owner string, nextOwners []string, previousOwners []string, nextDisplay *internalModels.NextDisplay, routeSectors []string) {
	sectors := routeSectorsOrEmpty(routeSectors)
	hub.sendOwnersUpdate(session, callsign, owner, nextOwners, previousOwners, nextDisplay, &sectors)
}

func (hub *Hub) sendOwnersUpdate(session int32, callsign, owner string, nextOwners []string, previousOwners []string, nextDisplay *internalModels.NextDisplay, routeSectors *[]string) {
	event := frontend.OwnersUpdateEvent{
		Callsign:       callsign,
		Owner:          owner,
		NextOwners:     nextOwners,
		PreviousOwners: previousOwners,
		NextDisplay:    mapNextDisplayToDTO(hub.resolveOwnersUpdateNextDisplay(session, callsign, nextDisplay)),
		RouteSectors:   routeSectors,
	}
	hub.Broadcast(session, event)
}

func routeSectorsOrEmpty(sectors []string) []string {
	if sectors == nil {
		return []string{}
	}
	return sectors
}

func (hub *Hub) resolveOwnersUpdateNextDisplay(session int32, callsign string, nextDisplay *internalModels.NextDisplay) *internalModels.NextDisplay {
	if nextDisplay != nil || hub.server == nil {
		return nextDisplay
	}

	stripRepo := hub.server.GetStripRepository()
	if stripRepo == nil {
		return nil
	}

	strip, err := stripRepo.GetByCallsign(context.Background(), session, callsign)
	if err != nil {
		slog.Warn("Failed to reload strip for owners update next display",
			slog.String("callsign", callsign),
			slog.Int("session", int(session)),
			slog.Any("error", err))
		return nil
	}

	hub.populateNextDisplay(strip, session)
	return strip.NextDisplay
}

func (hub *Hub) populateNextDisplay(strip *internalModels.Strip, session int32) {
	hub.populateNextDisplayContext(context.Background(), strip, session)
}

func (hub *Hub) populateNextDisplayContext(ctx context.Context, strip *internalModels.Strip, session int32) {
	if strip == nil {
		return
	}

	computer, ok := hub.server.(nextDisplayComputer)
	if !ok {
		return
	}

	nextDisplay, err := computer.ComputeNextDisplayForStripContext(ctx, strip, session)
	if err != nil {
		slog.Warn("Failed to compute next display data for strip",
			slog.String("callsign", strip.Callsign),
			slog.Int("session", int(session)),
			slog.Any("error", err))
		return
	}

	strip.NextDisplay = nextDisplay
}

func (hub *Hub) populateNextDisplays(strips []*internalModels.Strip, session int32) {
	hub.populateNextDisplaysContext(context.Background(), strips, session)
}

func (hub *Hub) populateNextDisplaysContext(ctx context.Context, strips []*internalModels.Strip, session int32) {
	if len(strips) == 0 {
		return
	}

	if computer, ok := hub.server.(nextDisplayBatchComputer); ok {
		if err := computer.ComputeNextDisplaysForStripsContext(ctx, strips, session); err != nil {
			slog.Warn("Failed to compute next display data for strip batch",
				slog.Int("session", int(session)),
				slog.Int("strip_count", len(strips)),
				slog.Any("error", err))
			return
		}
		return
	}

	for _, strip := range strips {
		hub.populateNextDisplayContext(ctx, strip, session)
	}
}

var _ nextDisplayComputer = (*internalServer.Server)(nil)
var _ nextDisplayBatchComputer = (*internalServer.Server)(nil)

func mapNextDisplayToDTO(nextDisplay *internalModels.NextDisplay) *frontend.NextDisplay {
	if nextDisplay == nil {
		return nil
	}

	return &frontend.NextDisplay{
		Label:     nextDisplay.Label,
		Frequency: nextDisplay.Frequency,
	}
}

func (hub *Hub) SendLayoutUpdates(session int32, layoutMap, resetLayoutMap map[string]string) {
	hub.recordBoardSnapshot(session, "")
	hub.layoutUpdates <- layoutUpdateMessage{
		session:        session,
		layoutMap:      layoutMap,
		resetLayoutMap: resetLayoutMap,
	}
}

func (hub *Hub) SendCdmUpdate(session int32, event frontend.CdmDataEvent) {
	hub.Broadcast(session, event)
	hub.publishRevisionedStrip(session, event.Callsign)
}

func (hub *Hub) SendCdmUpdates(session int32, events []frontend.CdmDataEvent) {
	switch len(events) {
	case 0:
		return
	case 1:
		hub.Broadcast(session, events[0])
	default:
		hub.Broadcast(session, frontend.CdmDataBatchEvent{Updates: events})
	}
	for _, event := range events {
		hub.publishRevisionedStrip(session, event.Callsign)
	}
}

func (hub *Hub) SendCdmWait(session int32, callsign string) {
	event := frontend.CdmWaitEvent{
		Callsign: callsign,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendInboundDepartures(session int32, event frontend.InboundDeparturesEvent) {
	hub.Broadcast(session, event)
}

func (hub *Hub) SendPdcStateChange(session int32, callsign, state, remarks string) {
	event := frontend.PdcStateChangeEvent{
		Callsign:          callsign,
		State:             state,
		PdcRequestRemarks: remarks,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendRunwayConfiguration(session int32, departure, arrival []string, status map[string]string) {
	event := frontend.RunwayConfigurationEvent{
		RunwaySetup: frontend.RunwayConfiguration{
			Departure:    departure,
			Arrival:      arrival,
			RunwayStatus: status,
		},
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendTacticalStripCreated(session int32, strip frontend.TacticalStripPayload) {
	hub.Broadcast(session, frontend.TacticalStripCreatedEvent{Strip: strip})
}

func (hub *Hub) SendTacticalStripDeleted(session int32, id int64, bay string) {
	hub.Broadcast(session, frontend.TacticalStripDeletedEvent{
		ID:        id,
		SessionID: session,
		Bay:       bay,
	})
}

func (hub *Hub) SendTacticalStripUpdated(session int32, strip frontend.TacticalStripPayload) {
	hub.Broadcast(session, frontend.TacticalStripUpdatedEvent{Strip: strip})
}

func (hub *Hub) SendTacticalStripMoved(session int32, id int64, bay string, sequence int32) {
	hub.Broadcast(session, frontend.TacticalStripMovedEvent{
		ID:        id,
		SessionID: session,
		Bay:       bay,
		Sequence:  sequence,
	})
}

func (hub *Hub) SendBroadcast(session int32, message string, from string) {
	event := frontend.BroadcastEvent{
		Message: message,
		From:    from,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendMessage(session int32, sender, text string, recipients []string) {
	if recipients == nil {
		recipients = []string{}
	}

	msg := frontend.MessageReceivedEvent{
		ID:          hub.NextMessageID(),
		Sender:      sender,
		Text:        text,
		IsBroadcast: len(recipients) == 0,
		Recipients:  recipients,
	}

	hub.storeMessage(session, msg)
	hub.dispatchMessage(session, msg, "")
}

func (hub *Hub) SendGoAround(session int32, callsign string) {
	hub.Broadcast(session, frontend.GoAroundEvent{
		Callsign: callsign,
	})
}

func (hub *Hub) SendServerMessage(session int32, message string) {
	event := frontend.BroadcastEvent{
		Message: message,
		From:    "SERVER",
	}
	hub.Broadcast(session, event)
}
func (hub *Hub) SendToPosition(session int32, position string, message frontend.OutgoingMessage) {
	for client := range hub.clients {
		if client.session == session && client.position == position {
			client.Enqueue(message)
		}
	}
}
func (hub *Hub) SendCoordinationTagRequest(session int32, callsign, from, to string) {
	event := frontend.CoordinationTagRequestBroadcastEvent{
		Callsign: callsign,
		From:     from,
		To:       to,
	}
	hub.Broadcast(session, event)
}

func (hub *Hub) SendAvailableSids(session int32, sids pkgModels.AvailableSids) {
	hub.Broadcast(session, frontend.AvailableSidsEvent{Sids: sids})
}

func (hub *Hub) OnRegister(client *Client) {
	slog.Debug("Client registered", slog.String("cid", client.GetCid()))
	metrics.ConnectionOpened(context.Background(), client.sessionName, client.airport, "frontend", client.callsign, client.version)
	if client.session != WaitingForEuroscopeConnectionSessionId {
		hub.sendInitialEvent(context.Background(), client)
		return
	}
	if hub.associateWaitingClientIfSessionReady(client) {
		hub.sendInitialEvent(context.Background(), client)
		return
	}

	client.Enqueue(frontend.DisconnectEvent{ReadOnly: client.readOnly})
}

func (hub *Hub) OnUnregister(client *Client) {
	slog.Debug("Client unregistered", slog.String("cid", client.GetCid()))
	metrics.ConnectionClosed(context.Background(), client.sessionName, client.airport, "frontend", client.callsign, client.version)
}

func (hub *Hub) getSnapshotBuilder() *SnapshotBuilder {
	hub.snapshotBuilderMu.Lock()
	defer hub.snapshotBuilderMu.Unlock()
	if hub.snapshotBuilder != nil {
		return hub.snapshotBuilder
	}

	hub.snapshotBuilder = NewSnapshotBuilder(SnapshotBuilderDependencies{
		ControllerRepo:         hub.server.GetControllerRepository(),
		StripRepo:              hub.server.GetStripRepository(),
		SectorRepo:             hub.server.GetSectorOwnerRepository(),
		SessionRepo:            hub.server.GetSessionRepository(),
		CoordinationRepo:       hub.server.GetCoordinationRepository(),
		TacticalStripRepo:      hub.server.GetTacticalStripRepository(),
		StandAssignmentRepo:    hub.server.GetStandAssignmentRepository(),
		StandAssignmentEnabled: hub.server.GetStandAssignmentRepository() != nil,
		StandCapabilities:      hub.standCapabilities,
		Airports:               hub.airports,
		TextPilotInputs:        hub.textPilotInputs,
		EuroscopeHub:           hub.server.GetEuroscopeHub(),
		BuildClxContext:        hub.makeClxValidationContext,
		PopulateNextStrips:     hub.populateNextDisplaysContext,
		LoadMessages:           hub.snapshotMessages,
		LoadCachedAtis:         hub.cachedAtisEvent,
	})

	return hub.snapshotBuilder
}

func (hub *Hub) snapshotMessages(session int32) []frontend.MessageReceivedEvent {
	hub.msgMu.Lock()
	defer hub.msgMu.Unlock()

	storedMsgs := make([]frontend.MessageReceivedEvent, len(hub.messages[session]))
	copy(storedMsgs, hub.messages[session])
	return storedMsgs
}

func (hub *Hub) cachedAtisEvent(session int32) *frontend.AtisUpdateEvent {
	hub.metarMu.RLock()
	defer hub.metarMu.RUnlock()

	metar := hub.metarCache[session]
	if metar == "" {
		return nil
	}

	return &frontend.AtisUpdateEvent{
		Metar:       metar,
		ArrAtisCode: hub.arrAtisCodeCache[session],
		DepAtisCode: hub.depAtisCodeCache[session],
	}
}

func (hub *Hub) Run(ctx context.Context) {
	stopRetries := context.AfterFunc(ctx, hub.forcedFMP.stopClearRetries)
	defer func() {
		stopRetries()
		hub.forcedFMP.stopClearRetries()
	}()
	retryTicker := time.NewTicker(5 * time.Second)
	defer retryTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retryTicker.C:
			hub.retryPendingInitializations(ctx)
		case client := <-hub.register:
			hub.clients[client] = true
			hub.OnRegister(client)
		case client := <-hub.snapshotRequests:
			hub.handleSnapshotRequest(ctx, client)
		case client := <-hub.unregister:
			if _, ok := hub.clients[client]; ok {
				delete(hub.clients, client)
				client.Close()
				hub.OnUnregister(client)
			}
		case msg := <-hub.cidOnline:
			hub.handleCidOnline(msg)
		case msg := <-hub.cidDisconnect:
			hub.handlePluginMembershipDisconnected(msg)
		case session := <-hub.sessionSynced:
			hub.handleSessionSynced(session)
		case <-hub.amanAuthorityRefresh.wake():
			for _, session := range hub.amanAuthorityRefresh.drain() {
				hub.publishAMANFMPAuthority(ctx, session)
			}
		case airport := <-hub.amanRefresh:
			for client := range hub.clients {
				if client.airport == airport {
					hub.sendAMANCoordinationSnapshot(ctx, client)
				}
			}
		case message := <-hub.send:
			// Sampled before the fan-out so the depth reflects the backlog this
			// dispatch is working through rather than what arrived during it.
			depth := len(hub.send)
			started := time.Now()
			fanout := 0
			kind := "broadcast"
			if message.cid != nil {
				kind = "direct"
				for client := range hub.clients {
					if message.session == client.session && *message.cid == client.GetCid() && matchesOwnBoard(client.selection.board, message.board) {
						client.Enqueue(message.message)
						fanout++
					}
				}
			} else {
				if message.airport != "" {
					kind = "airport"
				}
				for client := range hub.clients {
					if (message.airport != "" && message.airport == client.airport) || (message.airport == "" && message.session == client.session) {
						client.Enqueue(message.message)
						fanout++
					}
				}
			}
			if state, ok := message.message.(frontend.AMANStateEvent); ok {
				hub.refreshAMANAuthorityOnTimelineChange(message.session, state.Data)
			}
			metrics.RecordHubDispatch(ctx, hubSource, kind, depth, fanout, time.Since(started))
			metrics.RecordStandWebsocketFanout(ctx, string(message.message.GetType()), fanout)
		case msg := <-hub.layoutUpdates:
			depth := len(hub.layoutUpdates)
			started := time.Now()
			fanout := 0
			for client := range hub.clients {
				if client.session != msg.session {
					continue
				}
				layout, hasLayout := msg.layoutMap[client.position]
				resetLayout, hasResetLayout := msg.resetLayoutMap[client.position]
				if hasLayout || hasResetLayout {
					client.Enqueue(frontend.LayoutUpdateEvent{
						Layout:      layout,
						ResetLayout: resetLayout,
					})
					fanout++
				}
			}
			metrics.RecordHubDispatch(ctx, hubSource, "layout", depth, fanout, time.Since(started))
		}
	}
}

func buildFrontendController(callsign string, position string, sectorsMap map[string]*internalModels.SectorOwner) frontend.Controller {
	identifier := ""
	if sector, ok := sectorsMap[position]; ok {
		identifier = sector.Identifier
	}

	section := ""
	if pos, err := config.GetPositionBasedOnFrequency(position); err == nil {
		section = pos.Section
	}

	ownedSectors := []string{}
	if sector, ok := sectorsMap[position]; ok {
		ownedSectors = slices.Clone(sector.Sector)
	}

	return frontend.Controller{
		Callsign:     callsign,
		Position:     position,
		Identifier:   identifier,
		Section:      section,
		OwnedSectors: ownedSectors,
	}
}

func isObserverController(controller *internalModels.Controller, _ shared.EuroscopeHub) bool {
	return controller != nil && controller.Observer
}

func observerInSession(hub shared.EuroscopeHub, session int32, cid string) bool {
	if source, ok := hub.(interface{ IsObserverInSession(int32, string) bool }); ok {
		return source.IsObserverInSession(session, cid)
	}
	return hub.IsObserverCid(cid)
}

func (hub *Hub) SetStandCapabilities(stands *sat.StandCapabilityRegistry) {
	hub.standCapabilities = stands
	hub.snapshotBuilder = nil
}

func (hub *Hub) SetAirportRegistry(registry *config.AirportRegistry) {
	hub.airports = registry
	hub.snapshotBuilder = nil
}

func (hub *Hub) SetTextPilotInputs(lookup func(string) *pkgModels.TextPilotInputs) {
	hub.textPilotInputs = lookup
}

// Incremental legacy notifications omit some strip revisions. Revisioned boards
// receive the committed replacement as well, so a service result cannot leave
// their next action carrying an obsolete version. EKCH retains its event path.
func (hub *Hub) publishRevisionedStrip(session int32, callsign string) {
	policy, ok := hub.stripService.(interface {
		UsesRevisionedStripState(context.Context, int32) bool
	})
	if ok && policy.UsesRevisionedStripState(context.Background(), session) {
		hub.SendStripUpdate(session, callsign)
	}
}

// RequestSnapshot schedules a read on the hub loop, preserving its single writer.
func (hub *Hub) RequestSnapshot(client *Client) {
	if client == nil || !client.snapshotRefreshPending.CompareAndSwap(false, true) {
		return
	}
	if next := client.snapshotRefreshNotBefore.Load(); next != nil {
		if delay := time.Until(*next); delay > 0 {
			// Keep the pending flag set while delayed so repeated requests create
			// only one timer and the latest state is still eventually refreshed.
			time.AfterFunc(delay, func() { hub.enqueueSnapshotRequest(client) })
			return
		}
	}
	hub.enqueueSnapshotRequest(client)
}

func (hub *Hub) enqueueSnapshotRequest(client *Client) {
	select {
	case <-client.closed:
		client.snapshotRefreshPending.Store(false)
		return
	default:
	}
	select {
	case hub.snapshotRequests <- client:
	default:
		client.snapshotRefreshPending.Store(false)
	}
}

func (hub *Hub) handleSnapshotRequest(ctx context.Context, client *Client) {
	if !hub.clients[client] {
		client.snapshotRefreshPending.Store(false)
		return
	}
	next := time.Now().Add(snapshotRefreshInterval)
	client.snapshotRefreshNotBefore.Store(&next)
	// Allow one queued or delayed follow-up during this build, without clearing
	// its pending flag on completion. Publish the cooldown before accepting it.
	client.snapshotRefreshPending.Store(false)
	hub.OnRegisterSnapshot(ctx, client)
}

func (hub *Hub) OnRegisterSnapshot(ctx context.Context, client *Client) {
	if hub.associateWaitingClientIfSessionReady(client) || client.GetSession() != WaitingForEuroscopeConnectionSessionId {
		hub.sendInitialEvent(ctx, client)
		return
	}
	client.Enqueue(frontend.DisconnectEvent{ReadOnly: true})
}
