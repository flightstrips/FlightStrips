package frontend

import (
	"FlightStrips/internal/clx"
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/repository"
	"FlightStrips/internal/sat"
	"FlightStrips/internal/services"
	"FlightStrips/internal/shared"
	"FlightStrips/pkg/events"
	frontendEvents "FlightStrips/pkg/events/frontend"
	pkgModels "FlightStrips/pkg/models"
	"context"
	"fmt"
	"log/slog"
	"strings"
)

type InitialSnapshotRequest struct {
	Board     *events.BoardContext
	SessionID int32
	Position  string
	Airport   string
	Callsign  string
	UserCID   string
	ReadOnly  bool
}

type SnapshotBuilderDependencies struct {
	Airports               *config.AirportRegistry
	TextPilotInputs        func(string) *pkgModels.TextPilotInputs
	ControllerRepo         repository.ControllerRepository
	StripRepo              SnapshotStripStore
	SectorRepo             repository.SectorOwnerRepository
	SessionRepo            repository.SessionRepository
	CoordinationRepo       repository.CoordinationRepository
	TacticalStripRepo      repository.TacticalStripRepository
	StandAssignmentRepo    repository.StandAssignmentRepository
	StandAssignmentEnabled bool
	StandCapabilities      *sat.StandCapabilityRegistry
	EuroscopeHub           shared.EuroscopeHub
	BuildClxContext        func(sessionID int32) clx.Context
	PopulateNextStrips     func(ctx context.Context, strips []*internalModels.Strip, sessionID int32)
	LoadMessages           func(sessionID int32) []frontendEvents.MessageReceivedEvent
	LoadCachedAtis         func(sessionID int32) *frontendEvents.AtisUpdateEvent
}

type SnapshotBuilder struct {
	airports               *config.AirportRegistry
	textPilotInputs        func(string) *pkgModels.TextPilotInputs
	controllerRepo         repository.ControllerRepository
	stripRepo              SnapshotStripStore
	sectorRepo             repository.SectorOwnerRepository
	sessionRepo            repository.SessionRepository
	coordinationRepo       repository.CoordinationRepository
	tacticalStripRepo      repository.TacticalStripRepository
	standAssignmentRepo    repository.StandAssignmentRepository
	standAssignmentEnabled bool
	standCapabilities      *sat.StandCapabilityRegistry
	euroscopeHub           shared.EuroscopeHub
	buildClxContext        func(sessionID int32) clx.Context
	populateNextStrips     func(ctx context.Context, strips []*internalModels.Strip, sessionID int32)
	loadMessages           func(sessionID int32) []frontendEvents.MessageReceivedEvent
	loadCachedAtis         func(sessionID int32) *frontendEvents.AtisUpdateEvent
}

type pendingEuroscopeStripChecker interface {
	IsAircraftDisconnectPending(session int32, callsign string) bool
}

func NewSnapshotBuilder(deps SnapshotBuilderDependencies) *SnapshotBuilder {
	return &SnapshotBuilder{
		airports:               deps.Airports,
		textPilotInputs:        deps.TextPilotInputs,
		controllerRepo:         deps.ControllerRepo,
		stripRepo:              deps.StripRepo,
		sectorRepo:             deps.SectorRepo,
		sessionRepo:            deps.SessionRepo,
		coordinationRepo:       deps.CoordinationRepo,
		tacticalStripRepo:      deps.TacticalStripRepo,
		standAssignmentRepo:    deps.StandAssignmentRepo,
		standAssignmentEnabled: deps.StandAssignmentEnabled,
		standCapabilities:      deps.StandCapabilities,
		euroscopeHub:           deps.EuroscopeHub,
		buildClxContext:        deps.BuildClxContext,
		populateNextStrips:     deps.PopulateNextStrips,
		loadMessages:           deps.LoadMessages,
		loadCachedAtis:         deps.LoadCachedAtis,
	}
}

func (b *SnapshotBuilder) Build(ctx context.Context, request InitialSnapshotRequest) (frontendEvents.InitialEvent, *frontendEvents.AtisUpdateEvent, error) {
	return b.build(ctx, request, false)
}

// Reconciliation replaces existing operational state, so incomplete collections
// must fail the refresh rather than erase data from the live board.
func (b *SnapshotBuilder) BuildForReconciliation(ctx context.Context, request InitialSnapshotRequest) (frontendEvents.InitialEvent, *frontendEvents.AtisUpdateEvent, error) {
	return b.build(ctx, request, true)
}

func (b *SnapshotBuilder) build(ctx context.Context, request InitialSnapshotRequest, requireComplete bool) (frontendEvents.InitialEvent, *frontendEvents.AtisUpdateEvent, error) {
	if b.controllerRepo == nil || b.stripRepo == nil || b.sectorRepo == nil || b.sessionRepo == nil || b.coordinationRepo == nil {
		return frontendEvents.InitialEvent{}, nil, fmt.Errorf("snapshot builder missing required repository dependencies")
	}

	controllers, err := b.controllerRepo.ListBySession(ctx, request.SessionID)
	if err != nil {
		return frontendEvents.InitialEvent{}, nil, fmt.Errorf("list controllers: %w", err)
	}

	dbSession, err := b.sessionRepo.GetByID(ctx, request.SessionID)
	if err != nil {
		return frontendEvents.InitialEvent{}, nil, fmt.Errorf("get session: %w", err)
	}

	strips, err := b.stripRepo.List(ctx, request.SessionID)
	if err != nil {
		return frontendEvents.InitialEvent{}, nil, fmt.Errorf("list strips: %w", err)
	}
	if checker, ok := b.euroscopeHub.(pendingEuroscopeStripChecker); ok {
		current := strips[:0]
		for _, strip := range strips {
			if strip == nil || (strip.BoardState == nil && (strip.EuroscopeSeenAt == nil || checker.IsAircraftDisconnectPending(request.SessionID, strip.Callsign))) {
				continue
			}
			current = append(current, strip)
		}
		strips = current
	} else {
		current := strips[:0]
		for _, strip := range strips {
			if strip != nil && (strip.EuroscopeSeenAt != nil || strip.BoardState != nil) {
				current = append(current, strip)
			}
		}
		strips = current
	}

	sectors, err := b.sectorRepo.ListBySession(ctx, request.SessionID)
	if err != nil {
		return frontendEvents.InitialEvent{}, nil, fmt.Errorf("list sectors: %w", err)
	}

	sectorsMap := make(map[string]*internalModels.SectorOwner, len(sectors))
	for _, sector := range sectors {
		sectorsMap[sector.Position] = sector
	}

	controllerModels, me, layout, positionAvailable := b.buildControllerModels(request, controllers, sectorsMap)
	resetLayout := b.buildFrequencyLayout(request.Position, controllers, dbSession.ActiveRunways.GetAllActiveRunways())

	if b.populateNextStrips != nil {
		b.populateNextStrips(ctx, strips, request.SessionID)
	}

	stripModels := make([]frontendEvents.Strip, 0, len(strips))
	clxContext := clx.Context{}
	if b.buildClxContext != nil {
		clxContext = b.buildClxContext(request.SessionID)
	}
	for _, strip := range strips {
		stripModels = append(stripModels, MapStripToFrontendModelWithClx(strip, clxContext))
	}

	if request.ReadOnly {
		me = buildFrontendController(request.Callsign, request.Position, sectorsMap)
	}

	coordinations, err := b.coordinationRepo.ListBySession(ctx, request.SessionID)
	if err != nil {
		return frontendEvents.InitialEvent{}, nil, fmt.Errorf("list coordinations: %w", err)
	}

	coordinationModels := buildCoordinationModels(strips, coordinations)
	tacticalStripModels, err := b.loadTacticalStrips(ctx, request.SessionID)
	if err != nil {
		if requireComplete {
			return frontendEvents.InitialEvent{}, nil, fmt.Errorf("list tactical strips: %w", err)
		}
		slog.Error("Failed to list tactical strips", slog.Any("error", err), slog.Int("session", int(request.SessionID)))
	}
	storedMessages := b.snapshotMessages(request.SessionID)
	availableSids := b.loadAvailableSIDs(ctx, request.SessionID)
	initialCFLByRunway := buildInitialCFLByRunway()
	departureMismatch, arrivalMismatch, localIP := b.loadClientRuntimeState(request)

	event := frontendEvents.InitialEvent{
		SessionID:      request.SessionID,
		Contsollers:    controllerModels,
		Strips:         stripModels,
		TacticalStrips: tacticalStripModels,
		Me:             me,
		Callsign:       request.Callsign,
		Airport:        request.Airport,
		Layout:         layout,
		ResetLayout:    resetLayout,
		OnlineLayouts:  b.onlineLayouts(request.Position, controllers),
		RunwaySetup: frontendEvents.RunwayConfiguration{
			Departure:         cloneStringSlice(dbSession.ActiveRunways.DepartureRunways),
			Arrival:           cloneStringSlice(dbSession.ActiveRunways.ArrivalRunways),
			RunwayStatus:      dbSession.ActiveRunways.RunwayStatus,
			DepartureMismatch: departureMismatch,
			ArrivalMismatch:   arrivalMismatch,
		},
		Coordinations:      coordinationModels,
		Messages:           storedMessages,
		AvailableSids:      availableSids,
		InitialCFLByRunway: initialCFLByRunway,
		TransitionAltitude: int32(airportTransitionAltitude(b.airports, request.Airport)),
		ReadOnly:           request.ReadOnly,
		PositionAvailable:  positionAvailable,
		LocalIP:            localIP,
	}
	event.StandArrivalRestrictions = make([]frontendEvents.StandArrivalRestrictionEntry, 0)
	if b.standCapabilities != nil {
		for _, stand := range b.standCapabilities.Stands(request.Airport) {
			if stand.ArrivalRestrictionReason != "" {
				event.StandArrivalRestrictions = append(event.StandArrivalRestrictions, frontendEvents.StandArrivalRestrictionEntry{
					Stand:  stand.Name,
					Reason: stand.ArrivalRestrictionReason,
				})
			}
		}
	}
	if b.textPilotInputs != nil {
		event.TextPilot = b.textPilotInputs(request.Airport)
	}
	if b.euroscopeHub != nil {
		event.MasterCallsign = b.euroscopeHub.GetMasterCallsign(request.SessionID)
	}

	if b.standAssignmentEnabled && b.standAssignmentRepo != nil && (b.standCapabilities == nil || len(b.standCapabilities.Stands(request.Airport)) > 0) {
		event.StandAssignmentEnabled = true
		assignments, blocks, err := b.loadStandStatus(ctx, request.SessionID, request.Airport)
		if err != nil {
			if requireComplete {
				return frontendEvents.InitialEvent{}, nil, fmt.Errorf("load stand status: %w", err)
			}
			slog.Error("Failed to load stand status for snapshot", slog.Any("error", err), slog.Int("session", int(request.SessionID)))
		} else {
			enrichStandAssignmentBlocking(assignments, request.Airport, b.standCapabilities)
			event.StandAssignments = assignments
			event.StandBlocks = blocks
			byCallsign := make(map[string]frontendEvents.StandAssignmentEntry, len(assignments))
			for _, assignment := range assignments {
				byCallsign[assignment.Callsign] = assignment
			}
			for i := range event.Strips {
				if assignment, ok := byCallsign[event.Strips[i].Callsign]; ok {
					copy := assignment
					event.Strips[i].StandAssignment = &copy
				}
			}
		}
	}

	return event, b.cachedAtisEvent(request.SessionID), nil
}

// onlineLayouts lists the stored layouts of the other operational controllers.
func (b *SnapshotBuilder) onlineLayouts(position string, controllers []*internalModels.Controller) []string {
	layouts := make(map[string]string, len(controllers))
	for _, controller := range controllers {
		if controller == nil || controller.Layout == nil || isObserverController(controller, b.euroscopeHub) {
			continue
		}
		layouts[controller.Position] = *controller.Layout
	}
	return otherControllerLayouts(layouts, position)
}

func (b *SnapshotBuilder) buildFrequencyLayout(position string, controllers []*internalModels.Controller, activeRunways []string) string {
	positions := make([]*config.Position, 0, len(controllers))
	for _, controller := range controllers {
		if controller == nil || isObserverController(controller, b.euroscopeHub) {
			continue
		}

		role, err := config.GetPositionBasedOnFrequency(controller.Position)
		if err != nil {
			role, err = config.GetPositionByName(controller.Callsign)
		}
		if err != nil {
			continue
		}

		primary := *role
		if controller.Position != "" {
			primary.Frequency = controller.Position
		}
		positions = append(positions, &primary)
	}

	layouts := config.GetLayoutsByFrequency(positions, activeRunways)
	if layout := layouts[position]; layout != nil {
		return *layout
	}
	return ""
}

func (b *SnapshotBuilder) buildControllerModels(request InitialSnapshotRequest, controllers []*internalModels.Controller, sectorsMap map[string]*internalModels.SectorOwner) ([]frontendEvents.Controller, frontendEvents.Controller, string, bool) {
	controllerModels := make([]frontendEvents.Controller, 0, len(controllers))
	me := frontendEvents.Controller{}
	layout := ""
	positionAvailable := !request.ReadOnly

	for _, controller := range controllers {
		if isObserverController(controller, b.euroscopeHub) {
			continue
		}

		model := buildFrontendController(controller.Callsign, controller.Position, sectorsMap)
		controllerModels = append(controllerModels, model)

		if controller.Position == request.Position {
			positionAvailable = true
		}

		switch {
		case !request.ReadOnly && controller.Callsign == request.Callsign:
			me = model
			if controller.Layout != nil {
				layout = *controller.Layout
			}
		case controller.Position == request.Position && layout == "" && controller.Layout != nil:
			// Dual-login fallback: reuse the layout already stored for the position.
			layout = *controller.Layout
		}
	}

	return controllerModels, me, layout, positionAvailable
}

func buildCoordinationModels(strips []*internalModels.Strip, coordinations []*internalModels.Coordination) []frontendEvents.SyncCoordination {
	stripCallsignByID := make(map[int32]string, len(strips))
	for _, strip := range strips {
		stripCallsignByID[strip.ID] = strip.Callsign
	}

	models := make([]frontendEvents.SyncCoordination, 0, len(coordinations))
	for _, coord := range coordinations {
		callsign, ok := stripCallsignByID[coord.StripID]
		if !ok {
			continue
		}

		models = append(models, frontendEvents.SyncCoordination{
			Callsign:     callsign,
			From:         coord.FromPosition,
			To:           coord.ToPosition,
			IsTagRequest: coord.IsTagRequest,
		})
	}

	return models
}

func (b *SnapshotBuilder) loadTacticalStrips(ctx context.Context, sessionID int32) ([]frontendEvents.TacticalStripPayload, error) {
	if b.tacticalStripRepo == nil {
		return nil, nil
	}

	tacticalStrips, err := b.tacticalStripRepo.ListBySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	models := make([]frontendEvents.TacticalStripPayload, 0, len(tacticalStrips))
	for _, strip := range tacticalStrips {
		models = append(models, MapTacticalStripToPayload(strip))
	}
	return models, nil
}

func (b *SnapshotBuilder) loadAvailableSIDs(ctx context.Context, sessionID int32) pkgModels.AvailableSids {
	sids, err := b.sessionRepo.GetSessionSids(ctx, sessionID)
	if err != nil {
		slog.Error("Failed to load available SIDs on connect", slog.Any("error", err), slog.Int("session", int(sessionID)))
		return pkgModels.AvailableSids{}
	}
	return sids
}

func airportTransitionAltitude(airports *config.AirportRegistry, airport string) int {
	if definition, ok := airports.Lookup(airport); ok {
		return definition.TransitionAltitude()
	}
	return config.GetTransitionAltitude()
}

func buildInitialCFLByRunway() map[string]int32 {
	initialCFLByRunway := make(map[string]int32)
	for runway, cfl := range config.GetInitialCFLByRunway() {
		initialCFLByRunway[runway] = int32(cfl)
	}
	return initialCFLByRunway
}

func (b *SnapshotBuilder) loadClientRuntimeState(request InitialSnapshotRequest) (bool, bool, string) {
	if b.euroscopeHub == nil {
		return false, false, ""
	}

	if source, ok := b.euroscopeHub.(interface {
		FrontendBoardRuntimeState(string, events.BoardContext) (bool, bool, string)
	}); ok && request.Board != nil {
		return source.FrontendBoardRuntimeState(request.UserCID, *request.Board)
	}
	departureMismatch, arrivalMismatch := b.euroscopeHub.GetRunwayMismatchStatus(request.SessionID, request.UserCID)
	localIP := b.euroscopeHub.GetClientLocalIP(request.SessionID, request.UserCID)
	return departureMismatch, arrivalMismatch, localIP
}

func (b *SnapshotBuilder) snapshotMessages(sessionID int32) []frontendEvents.MessageReceivedEvent {
	if b.loadMessages == nil {
		return nil
	}
	return b.loadMessages(sessionID)
}

func (b *SnapshotBuilder) cachedAtisEvent(sessionID int32) *frontendEvents.AtisUpdateEvent {
	if b.loadCachedAtis == nil {
		return nil
	}
	return b.loadCachedAtis(sessionID)
}

func (b *SnapshotBuilder) loadStandStatus(ctx context.Context, sessionID int32, airport string) ([]frontendEvents.StandAssignmentEntry, []frontendEvents.StandBlockEntry, error) {
	assignments, err := b.standAssignmentRepo.ListAssignments(ctx, sessionID)
	if err != nil {
		return nil, nil, fmt.Errorf("list stand assignments: %w", err)
	}

	blocks, err := b.standAssignmentRepo.ListBlocks(ctx, sessionID)
	if err != nil {
		return nil, nil, fmt.Errorf("list stand blocks: %w", err)
	}

	assignmentEntries := make([]frontendEvents.StandAssignmentEntry, 0, len(assignments))
	for _, a := range assignments {
		if !standAssignmentFrontendVisible(a) {
			continue
		}
		entry := mapStandAssignmentEntry(a)
		assignmentEntries = append(assignmentEntries, entry)
	}

	blockEntries := make([]frontendEvents.StandBlockEntry, 0, len(blocks))
	for _, blk := range blocks {
		if blk == nil {
			continue
		}
		blockEntries = append(blockEntries, mapStandBlockEntry(blk, airport, b.standCapabilities))
	}

	return assignmentEntries, blockEntries, nil
}

func mapStandBlockEntry(blk *internalModels.StandBlock, airport string, registries ...*sat.StandCapabilityRegistry) frontendEvents.StandBlockEntry {
	return frontendEvents.StandBlockEntry{
		ID:        blk.ID,
		Stand:     blk.Stand,
		BlockType: blk.BlockType,
		Blocks:    standBlockNeighborsFromRegistry(selectedStandRegistry(registries), airport, blk.Stand),
		Reason:    blk.Reason,
		Callsign:  blk.Callsign,
		CreatedBy: blk.CreatedBy,
		ExpiresAt: blk.ExpiresAt,
		Version:   blk.Version,
	}
}

func standBlockNeighbors(airport, blockedStand string) []string {
	return standBlockNeighborsFromRegistry(config.GetStandCapabilities(), airport, blockedStand)
}

func standBlockNeighborsFromRegistry(registry *sat.StandCapabilityRegistry, airport, blockedStand string) []string {
	seen := map[string]struct{}{}
	neighbors := []string{}
	add := func(stand string) {
		stand = strings.TrimSpace(stand)
		if stand == "" || strings.EqualFold(stand, blockedStand) {
			return
		}
		key := strings.ToUpper(stand)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		neighbors = append(neighbors, stand)
	}
	for _, stand := range registry.Stands(airport) {
		if strings.EqualFold(stand.Name, blockedStand) {
			for _, neighbor := range stand.Blocks {
				add(neighbor)
			}
			continue
		}
		if containsStandName(stand.Blocks, blockedStand) {
			add(stand.Name)
		}
	}
	return neighbors
}

func mapStandAssignmentEntry(a *internalModels.StandAssignment) frontendEvents.StandAssignmentEntry {
	entry := frontendEvents.StandAssignmentEntry{ID: a.ID, Callsign: a.Callsign, Stand: a.Stand,
		Direction: a.Direction, Stage: a.Stage, Source: a.Source, Manual: a.Manual,
		RuleID: a.RuleID, Tier: a.Tier, MatchedVariant: a.MatchedVariant,
		ConflictReason: a.ConflictReason, PendingAcknowledgement: !a.Acknowledged,
		ETA: a.ETA, ExpiresAt: a.ExpiresAt, Version: a.Version}
	return entry
}

// standAssignmentFrontendVisible reports whether an assignment appears in
// controller-facing events. ESTIMATED arrivals are EFB-only soft reservations:
// they carry no planning weight for controllers, so they are excluded from
// snapshots, publications, and conflict enrichment.
func standAssignmentFrontendVisible(a *internalModels.StandAssignment) bool {
	if a == nil {
		return false
	}
	return !strings.EqualFold(a.Direction, string(sat.AssignmentDirectionArrival)) ||
		!strings.EqualFold(a.Stage, services.StageEstimated)
}

func enrichStandAssignmentBlocking(entries []frontendEvents.StandAssignmentEntry, airport string, registries ...*sat.StandCapabilityRegistry) {
	registry := selectedStandRegistry(registries)
	for i := range entries {
		if stand, ok := registry.Lookup(airport, entries[i].Stand); ok {
			entries[i].Blocks = append([]string(nil), stand.Blocks...)
		}
		if entries[i].Blocks == nil {
			entries[i].Blocks = []string{}
		}
		entries[i].BlockedBy = []string{}
	}
	for i := range entries {
		for j := range entries {
			if i == j {
				continue
			}
			if standAssignmentsOperationallyConflict(entries[i], entries[j]) {
				entries[i].BlockedBy = append(entries[i].BlockedBy, entries[j].Callsign)
			}
		}
	}
}

// Single-strip publications only need this entry's conflicts. The full
// snapshot still enriches every pair, but doing that here would be quadratic
// work for each heading/altitude update.
func enrichPublishedStandAssignment(entry frontendEvents.StandAssignmentEntry, all []frontendEvents.StandAssignmentEntry, airport string, registries ...*sat.StandCapabilityRegistry) frontendEvents.StandAssignmentEntry {
	registry := selectedStandRegistry(registries)
	withBlocks := func(value frontendEvents.StandAssignmentEntry) frontendEvents.StandAssignmentEntry {
		if stand, ok := registry.Lookup(airport, value.Stand); ok {
			value.Blocks = append([]string(nil), stand.Blocks...)
		}
		if value.Blocks == nil {
			value.Blocks = []string{}
		}
		return value
	}
	entry = withBlocks(entry)
	entry.BlockedBy = []string{}
	for _, other := range all {
		if other.Callsign == entry.Callsign {
			continue
		}
		if standAssignmentsOperationallyConflict(entry, withBlocks(other)) {
			entry.BlockedBy = append(entry.BlockedBy, other.Callsign)
		}
	}
	return entry
}

func standAssignmentsOperationallyConflict(left, right frontendEvents.StandAssignmentEntry) bool {
	leftStand, rightStand := strings.TrimSpace(left.Stand), strings.TrimSpace(right.Stand)
	if leftStand == "" || rightStand == "" {
		return false
	}
	overlaps := strings.EqualFold(leftStand, rightStand) ||
		containsStandName(right.Blocks, left.Stand) || containsStandName(left.Blocks, right.Stand)
	if !overlaps {
		return false
	}
	var arrival, departure *frontendEvents.StandAssignmentEntry
	if strings.EqualFold(left.Direction, "ARRIVAL") && strings.EqualFold(right.Direction, "DEPARTURE") {
		arrival, departure = &left, &right
	} else if strings.EqualFold(right.Direction, "ARRIVAL") && strings.EqualFold(left.Direction, "DEPARTURE") {
		arrival, departure = &right, &left
	}
	if arrival == nil || !strings.EqualFold(arrival.Stage, "CONFIRMED") {
		return true
	}
	return departure.ConflictReason != nil && strings.HasPrefix(*departure.ConflictReason, "observed departure conflicts with confirmed arrival:")
}

func containsStandName(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(wanted)) {
			return true
		}
	}
	return false
}

func cloneStringSlice(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}

	result := make([]string, len(values))
	copy(result, values)
	return result
}

func selectedStandRegistry(registries []*sat.StandCapabilityRegistry) *sat.StandCapabilityRegistry {
	if len(registries) > 0 {
		return registries[0]
	}
	return config.GetStandCapabilities() // legacy pure-function fixtures
}
