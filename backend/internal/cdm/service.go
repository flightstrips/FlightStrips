package cdm

import (
	"FlightStrips/internal/dependencies"
	"FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/shared"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Service struct {
	deferredAuthorities    sync.Map // opaque token -> deferredAuthority
	inbound                *inboundDepartures
	actionService          *ActionService
	syncService            *SyncService
	masterViffSync         *MasterViffSync
	broadcaster            *CdmBroadcaster
	recalculationScheduler *RecalculationScheduler
	client                 *Client
	stripRepo              CdmStripStore
	sessionRepo            repository.SessionRepository
	controllerRepo         repository.ControllerRepository
	publisher              shared.CdmEventPublisher
	euroscopeHub           CdmEuroscope
	configProvider         ConfigProvider
	sequenceService        *SequenceService
	validationReevaluator  StripValidationReevaluator
	debouncer              *recalcDebouncer
	// sessionUsesViff tracks whether a session is allowed to exchange data with the vIFF network.
	// Populated from session.Name during syncSessions and refreshed on demand for later runtime calls.
	sessionUsesViff  sync.Map // map[int32]bool
	atotPushInFlight sync.Map // map[session:callsign]struct{}
	aobtPushInFlight sync.Map // map[session:callsign]struct{}
	sessionWork      sync.Map // map[int32]*sessionWork; cancelled entries reject stale snapshots
}

type StripValidationReevaluator interface {
	ReevaluateCtotValidation(ctx context.Context, session int32, callsign string, publish bool, forceReactivate bool) error
	ReevaluateCtotValidationsForSession(ctx context.Context, session int32, publish bool) error
}

type CdmEuroscope interface {
	Broadcast(session int32, message euroscopeEvents.OutgoingMessage)
	BroadcastCdmUpdates(session int32, events []euroscopeEvents.CdmUpdateEvent)
	GetMasterCallsign(session int32) string
	SendEobt(session int32, cid string, callsign string, eobt string)
}

type ServiceDependencies struct {
	Client                *Client
	Strips                CdmStripStore
	Sessions              repository.SessionRepository
	Controllers           repository.ControllerRepository
	Frontend              shared.CdmEventPublisher
	Euroscope             CdmEuroscope
	ValidationReevaluator StripValidationReevaluator
}

const DefaultMasterPosition = "FlightStrips"

const (
	cdmSyncInterval           = 30 * time.Second
	cdmPeriodicRecalcInterval = time.Minute
	masterEobtClampThreshold  = 45.0
	masterEobtClampTarget     = 30.0
)

func NewCdmService(deps ServiceDependencies) (*Service, error) {
	required := []struct {
		name  string
		value any
	}{
		{"client", deps.Client},
		{"strip store", deps.Strips},
		{"session repository", deps.Sessions},
		{"controller repository", deps.Controllers},
		{"frontend publisher", deps.Frontend},
		{"EuroScope publisher", deps.Euroscope},
		{"validation reevaluator", deps.ValidationReevaluator},
	}
	for _, dependency := range required {
		if dependencies.IsNil(dependency.value) {
			return nil, fmt.Errorf("CDM service requires %s", dependency.name)
		}
	}

	return newCdmService(
		deps.Client,
		deps.Strips,
		deps.Sessions,
		deps.Controllers,
		deps.Frontend,
		deps.Euroscope,
		deps.ValidationReevaluator,
	), nil
}

func newCdmService(client *Client, stripRepo CdmStripStore, sessionRepo repository.SessionRepository, controllerRepo repository.ControllerRepository, publisher shared.CdmEventPublisher, euroscopeHub CdmEuroscope, validationReevaluator StripValidationReevaluator) *Service {
	service := &Service{
		client:                client,
		stripRepo:             stripRepo,
		sessionRepo:           sessionRepo,
		controllerRepo:        controllerRepo,
		publisher:             publisher,
		euroscopeHub:          euroscopeHub,
		validationReevaluator: validationReevaluator,
		debouncer:             newRecalcDebouncer(500 * time.Millisecond),
	}
	service.actionService = &ActionService{service: service}
	service.inbound = &inboundDepartures{service: service, airports: make(map[string]*inboundAirport)}
	service.syncService = &SyncService{service: service}
	service.masterViffSync = &MasterViffSync{service: service}
	service.broadcaster = &CdmBroadcaster{service: service}
	service.recalculationScheduler = &RecalculationScheduler{service: service}
	return service
}

func detachedContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return context.WithoutCancel(ctx)
}

// Facade methods delegate to focused collaborators while preserving the public Service API.
func (s *Service) TriggerRecalculate(ctx context.Context, session int32, airport string) {
	s.recalculationScheduler.TriggerRecalculate(ctx, session, airport)
}

func (s *Service) SyncAirportLvoFromRunwayStatus(ctx context.Context, airport string, runwayStatus map[string]string) {
	s.syncService.SyncAirportLvoFromRunwayStatus(ctx, airport, runwayStatus)
}

func (s *Service) DeregisterMasterAirport(ctx context.Context, airport string) error {
	return s.masterViffSync.deregisterMaster(ctx, airport)
}

func (s *Service) TriggerRecalculateForAirport(ctx context.Context, airport string) error {
	return s.recalculationScheduler.TriggerRecalculateForAirport(ctx, airport)
}

func (s *Service) HandleTobtUpdate(ctx context.Context, session int32, callsign string, tobt string, sourcePosition string, sourceRole string) error {
	return s.actionService.HandleTobtUpdate(ctx, session, callsign, tobt, sourcePosition, sourceRole)
}

func (s *Service) HandleEobtUpdate(ctx context.Context, session int32, callsign string, eobt string, sourcePosition string, sourceRole string) error {
	return s.actionService.HandleEobtUpdate(ctx, session, callsign, eobt, sourcePosition, sourceRole)
}

func (s *Service) PrepareEuroscopeEobtSync(session int32, data *models.CdmData, eobt string, now time.Time) (*models.CdmData, string, bool) {
	return s.actionService.PrepareEuroscopeEobtSync(session, data, eobt, now)
}

func (s *Service) PrepareEuroscopeLogonSync(data *models.CdmData, eobt string, now time.Time) *models.CdmData {
	return s.actionService.PrepareEuroscopeLogonSync(data, eobt, now)
}

func (s *Service) HandleClearanceTobt(ctx context.Context, session int32, callsign string) error {
	return s.actionService.HandleClearanceTobt(ctx, session, callsign)
}

func (s *Service) normalizeMasterEobtValue(session int32, eobt string, now time.Time) (string, bool) {
	return s.actionService.normalizeMasterEobtValue(session, eobt, now)
}

func (s *Service) normalizeExistingMasterSessionEobts(ctx context.Context, session int32, airport string, now time.Time) (bool, error) {
	return s.actionService.normalizeExistingMasterSessionEobts(ctx, session, airport, now)
}

func (s *Service) normalizeMasterLookupEobts(ctx context.Context, session int32, lookup map[string]*models.CdmData, now time.Time) (bool, error) {
	return s.actionService.normalizeMasterLookupEobts(ctx, session, lookup, now)
}

func (s *Service) normalizeMasterFlightEobt(ctx context.Context, session int32, callsign string, data *models.CdmData, now time.Time) (bool, error) {
	return s.actionService.normalizeMasterFlightEobt(ctx, session, callsign, data, now)
}

func (s *Service) HandleClxTobtUpdate(ctx context.Context, session int32, callsign string, tobt string, sourcePosition string, sourceRole string) error {
	return s.actionService.HandleClxTobtUpdate(ctx, session, callsign, tobt, sourcePosition, sourceRole)
}

func (s *Service) HandleDeiceUpdate(ctx context.Context, session int32, callsign string, deiceType string) error {
	return s.actionService.HandleDeiceUpdate(ctx, session, callsign, deiceType)
}

func (s *Service) HandleDeicePlatformUpdate(ctx context.Context, session int32, callsign string, platform string) error {
	return s.actionService.HandleDeicePlatformUpdate(ctx, session, callsign, platform)
}

func (s *Service) AcknowledgeDeicePlatform(ctx context.Context, session int32, callsign string) error {
	return s.actionService.AcknowledgeDeicePlatform(ctx, session, callsign)
}

func (s *Service) HandleAsrtToggle(ctx context.Context, session int32, callsign string, asrt string) error {
	return s.actionService.HandleAsrtToggle(ctx, session, callsign, asrt)
}

func (s *Service) HandleTsacUpdate(ctx context.Context, session int32, callsign string, tsac string) error {
	return s.actionService.HandleTsacUpdate(ctx, session, callsign, tsac)
}

func (s *Service) HandleManualCtot(ctx context.Context, session int32, callsign string, ctot string) error {
	return s.actionService.HandleManualCtot(ctx, session, callsign, ctot)
}

func (s *Service) HandleCtotRemove(ctx context.Context, session int32, callsign string) error {
	return s.actionService.HandleCtotRemove(ctx, session, callsign)
}

func (s *Service) HandleReadyRequest(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	return s.actionService.HandleReadyRequest(ctx, session, callsign, sourcePosition, sourceRole)
}

func (s *Service) HandleReadyTransfer(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string, allowOverride bool) error {
	return s.actionService.HandleReadyTransfer(ctx, session, callsign, sourcePosition, sourceRole, allowOverride)
}

func (s *Service) HandleReaRequest(ctx context.Context, session int32, callsign string, sourcePosition string, sourceRole string) error {
	return s.actionService.HandleReaRequest(ctx, session, callsign, sourcePosition, sourceRole)
}

func (s *Service) RequestBetterTobt(ctx context.Context, session int32, callsign string) error {
	return s.actionService.RequestBetterTobt(ctx, session, callsign)
}

func (s *Service) PushTobt(ctx context.Context, session int32, callsign string, tobt string) error {
	return s.actionService.PushTobt(ctx, session, callsign, tobt)
}

func (s *Service) Start(ctx context.Context) {
	if s.client.isValid {
		s.inbound.start(ctx)
	}
	s.syncService.Start(ctx)
}

func (s *Service) syncSessions(ctx context.Context) error {
	return s.syncService.syncSessions(ctx)
}

func (s *Service) schedulePeriodicRecalculate(ctx context.Context) error {
	return s.recalculationScheduler.schedulePeriodicRecalculate(ctx)
}

func (s *Service) syncCdmData(ctx context.Context, session *models.Session) error {
	return s.syncService.syncCdmData(ctx, session)
}

func (s *Service) ensureMasterFlightExport(ctx context.Context, session int32, callsign string, local *models.CdmData, remote IFPSData) {
	s.masterViffSync.ensureMasterFlightExport(ctx, session, callsign, local, remote)
}

func (s *Service) mergeMasterViffFlight(ctx context.Context, session int32, callsign string, flight *models.CdmData, row IFPSData, nextCtot string, nextCtotSource string) (*models.CdmData, bool, error) {
	return s.masterViffSync.mergeMasterViffFlight(ctx, session, callsign, flight, row, nextCtot, nextCtotSource)
}

func (s *Service) reevaluateCtotValidationAsync(ctx context.Context, session int32, callsign string, before, after cdmSnapshot) {
	s.syncService.reevaluateCtotValidationAsync(ctx, session, callsign, before, after)
}

func (s *Service) schedulePeriodicCtotValidationReevaluation(ctx context.Context) error {
	return s.syncService.schedulePeriodicCtotValidationReevaluation(ctx)
}

func (s *Service) broadcastIfChanged(session int32, callsign string, before, after cdmSnapshot) {
	s.broadcaster.broadcastIfChanged(session, callsign, before, after)
}

func (s *Service) pushViffDataAfterRecalc(ctx context.Context, session int32, callsign string) {
	s.masterViffSync.pushViffDataAfterRecalc(ctx, session, callsign)
}

func (s *Service) pushCdmDataAfterRecalc(ctx context.Context, session int32, callsign string) {
	s.masterViffSync.pushCdmDataAfterRecalc(ctx, session, callsign)
}

func (s *Service) pushViffAfterRecalcAsync(session int32, callsign string, strip *models.Strip, data *models.CdmData) {
	s.masterViffSync.pushViffAfterRecalcAsync(context.Background(), session, callsign, strip, data)
}

func (s *Service) pushViffAfterRecalc(ctx context.Context, callsign string, strip *models.Strip, data *models.CdmData) error {
	return s.masterViffSync.pushViffAfterRecalc(ctx, callsign, strip, data)
}

func (s *Service) pushViffState(ctx context.Context, callsign string, state viffPushState) error {
	return s.masterViffSync.pushViffState(ctx, callsign, state)
}

func (s *Service) pushLatestMasterCdmDataToViff(ctx context.Context, session int32, callsign string, strip *models.Strip) error {
	return s.masterViffSync.pushLatestMasterCdmDataToViff(ctx, session, callsign, strip)
}

func (s *Service) refreshMasterFlightFromViff(ctx context.Context, session int32, callsign string, airport string) error {
	return s.masterViffSync.refreshMasterFlightFromViff(ctx, session, callsign, airport)
}

func (s *Service) loadCdmActionTarget(ctx context.Context, session int32, callsign string) (*models.Strip, *models.CdmData, error) {
	return s.actionService.loadCdmActionTarget(ctx, session, callsign)
}

func (s *Service) prepareTobtUpdate(ctx context.Context, session int32, callsign string, tobt string, sourcePosition string, now time.Time) (*models.Strip, cdmSnapshot, *models.CdmData, string, bool, bool, error) {
	return s.actionService.prepareTobtUpdate(ctx, session, callsign, tobt, sourcePosition, "ATC", now)
}

func (s *Service) SyncAsatForGroundState(ctx context.Context, session int32, callsign string, groundState string) error {
	return s.actionService.SyncAsatForGroundState(ctx, session, callsign, groundState)
}

func (s *Service) RecordAobtForTransfer(ctx context.Context, session int32, callsign string) error {
	return s.actionService.RecordAobtForTransfer(ctx, session, callsign)
}

// ClearAobt withdraws a controller-stamped AOBT on the board. vIFF has no AOBT
// cancellation, so a time it already received stays there until a new AOBT.
func (s *Service) ClearAobt(ctx context.Context, session int32, callsign string) error {
	return s.actionService.ClearAobt(ctx, session, callsign)
}

func (s *Service) RecordTakeoffClearanceAtot(ctx context.Context, session int32, callsign string) error {
	return s.actionService.RecordTakeoffClearanceAtot(ctx, session, callsign)
}

func (s *Service) PreparePushback(ctx context.Context, session int32, callsign string) (string, string, bool, error) {
	return s.actionService.PreparePushback(ctx, session, callsign)
}

func (s *Service) ReadPushbackCtot(ctx context.Context, session int32, callsign string) (string, error) {
	return s.actionService.ReadPushbackCtot(ctx, session, callsign)
}

func (s *Service) pushAobtAsync(session int32, callsign, aobt string) {
	s.actionService.pushAobtAsync(context.Background(), session, callsign, aobt)
}

func (s *Service) pushCorrectedEobtToEuroscope(session int32, callsign, eobt string) {
	s.actionService.pushCorrectedEobtToEuroscope(context.Background(), session, callsign, eobt)
}

func (s *Service) persistCdmUpdate(ctx context.Context, session int32, callsign string, before cdmSnapshot, updated *models.CdmData) error {
	return s.broadcaster.persistCdmUpdate(ctx, session, callsign, before, updated)
}

func (s *Service) persistCdmUpdateSilently(ctx context.Context, session int32, callsign string, updated *models.CdmData) error {
	return s.broadcaster.persistCdmUpdateSilently(ctx, session, callsign, updated)
}

func (s *Service) masterPosition() string {
	return s.masterViffSync.masterPosition()
}

func (s *Service) finalizeClxTobtUpdate(ctx context.Context, session int32, callsign string, airport string, shouldTriggerRecalculate bool) error {
	return s.actionService.finalizeClxTobtUpdate(ctx, session, callsign, airport, shouldTriggerRecalculate)
}

func (s *Service) canRunLocalRecalculation(session int32) bool {
	return s.recalculationScheduler.canRunLocalRecalculation(session)
}

func (s *Service) pushTobtAsync(session int32, callsign string, previousTobt string, tobt string) {
	s.actionService.pushTobtAsync(context.Background(), session, callsign, previousTobt, tobt)
}

func (s *Service) resolveTaxiMinutes(strip *models.Strip) int {
	return s.actionService.resolveTaxiMinutes(strip)
}

func (s *Service) SetConfigProvider(configProvider ConfigProvider) {
	s.configProvider = configProvider
}

func (s *Service) SetSequenceService(sequenceService *SequenceService) {
	s.sequenceService = sequenceService
	if sequenceService != nil {
		sequenceService.captureAuthority = s.captureViffAuthority
	}
	if s.sequenceService != nil {
		s.sequenceService.SetAfterPersist(func(ctx context.Context, session int32, callsign string) {
			s.pushViffDataAfterRecalc(ctx, session, callsign)
		})
	}
}

func isViffEnabledSession(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "LIVE")
}

func (s *Service) usesViffSession(sessionID int32) bool {
	if s.isSessionRemoved(sessionID) {
		return false
	}
	v, ok := s.sessionUsesViff.Load(sessionID)
	if ok {
		return v.(bool)
	}
	session, err := s.sessionRepo.GetByID(context.Background(), sessionID)
	if err != nil || session == nil {
		return false
	}
	usesViff := isViffEnabledSession(session.Name) && s.airportEnabled(session.Airport)
	s.sessionUsesViff.Store(sessionID, usesViff)
	return usesViff
}

func truncateCDMClockValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 4 {
		return value[:4]
	}

	return value
}
