// Package operational assembles the pure AMAN components into the durable,
// minute-driven AMAN-CPH reconciliation owner.
package operational

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/diagnostics"
	"FlightStrips/internal/aman/groundplanning"
	"FlightStrips/internal/aman/lifecycle"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/prediction"
	"FlightStrips/internal/aman/predictor"
	"FlightStrips/internal/aman/release"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/terminal"
	"FlightStrips/internal/aman/trajectory"
	"FlightStrips/internal/metrics"
	"FlightStrips/internal/sat"
)

const (
	policyVersion = "aman-cph-v3"
	modelVersion  = "aman-cph-teta-v3"
	// v6 validates ambiguous route fixes and stores each geometry revision under
	// its own immutable key, including later corrections to partial routes.
	routeResolverVersion       = "airacnet-route-v6"
	routeRepairRetryEvery      = time.Minute
	defaultArrivalRate         = uint32(20)
	ekchDefaultArrivalRate     = uint32(40)
	trafficPredictionLookback  = 15 * time.Minute
	weatherRefreshEvery        = 30 * time.Minute
	queueOfferValidity         = 2 * time.Minute
	euroScopeSurveillanceFresh = 30 * time.Second
	tmaSurveillanceFresh       = aman.ArrivalSurveillanceFreshness
	wtcLightRETAPolicyReason   = "wtc_light_reta_policy"
	wtcLightRETAMissingReason  = "wtc_light_reta_unavailable"
	maxReconciliationAttempts  = 5
)

type NavigationMaterializer interface {
	MaterializeRoute(context.Context, navdata.RouteQuery, string) (navdata.RouteKey, error)
}

type GeometryCache interface {
	navdata.GeometryReader
	navdata.GeometrySnapshotReader
}

type Repository interface {
	aman.AirportStateReader
	aman.StateCommitter
}

type authorityPublisher interface {
	PublishAMANAuthority(context.Context, aman.AirportState) error
}

// ActiveArrivalRunwaySource supplies the runway selected by the active airport
// session. The value is a runway identifier (for example "22L"), not an AMAN
// group identifier; the terminal configuration is the sole mapping authority.
type ActiveArrivalRunwaySource interface {
	ActiveArrivalRunway(context.Context, string) (string, error)
}

// AircraftEngineReference is retained as an assembly compatibility seam for
// the TopSky ICAO lookup. Engine type is deliberately not a sequencing input;
// the accepted observation WTC controls the RETA and separation policies.
type AircraftEngineReference interface {
	Lookup(string) (sat.EngineType, bool)
	LookupWTC(string) (string, bool)
}

type Dependencies struct {
	Repository                 Repository
	ClearedAltitudes           ClearedAltitudeSource
	Materializer               NavigationMaterializer
	Geometry                   GeometryCache
	Wind                       predictor.WindProfileReader
	Runways                    ActiveArrivalRunwaySource
	AircraftEngines            AircraftEngineReference
	Terminal                   terminal.Configuration
	TMAVolumePath              string
	Airports                   []string
	Mode                       aman.RolloutMode
	SourceMode                 aman.ObservationSourceMode
	Publisher                  sequence.FullStatePublisher
	Now                        func() time.Time
	Sessions                   SessionSource
	DisablePredictionFiltering bool
}

type Session struct {
	ID      int32
	Airport string
	Live    bool
}

type SessionSource interface {
	AMANSessions(context.Context) ([]Session, error)
}

type Service struct {
	deps             Dependencies
	goAroundDetector lifecycle.GoAroundDetector
	tmaVolume        *terminal.TMAVolume
	tmaGeometryErr   error

	mu                  sync.Mutex
	observed            map[string]map[aman.Callsign]aman.FlightObservation
	observedSources     map[string]map[aman.Callsign]map[aman.ObservationProvider]aman.FlightObservation
	destinationFacts    map[string]map[aman.ObservationProvider]aman.FlightObservation
	lastWeatherRefresh  map[string]time.Time
	health              serviceHealth
	sessionSourceHealth map[int32]aman.ComponentHealth
	liveSessions        map[int32]bool
	pendingReconciles   map[reconciliationTarget]struct{}
	reconcileWake       chan struct{}
}

type reconciliationTarget struct {
	session int32
	airport string
}

type serviceHealth struct {
	vatsim, euroScope, navigation, weather, repository, predictor, replay aman.ComponentHealth
}

func New(deps Dependencies) (*Service, error) {
	if deps.Repository == nil || deps.Materializer == nil || deps.Geometry == nil || deps.Wind == nil || deps.Publisher == nil {
		return nil, errors.New("AMAN operational service requires repository, navigation, wind, and publisher dependencies")
	}
	if deps.Terminal.Airport == "" || len(deps.Terminal.RunwayGroups) == 0 {
		return nil, errors.New("AMAN operational service requires terminal configuration")
	}
	if deps.Terminal.ApproachRelease != nil {
		if err := deps.Terminal.ApproachRelease.Validate(); err != nil {
			return nil, fmt.Errorf("configure approach releases: %w", err)
		}
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if len(deps.Airports) == 0 {
		return nil, errors.New("AMAN operational service requires enabled airports")
	}
	if deps.SourceMode == "" {
		deps.SourceMode = aman.ObservationSourceHybrid
	}
	if !deps.SourceMode.Valid() {
		return nil, errors.New("AMAN operational service requires a valid observation source mode")
	}
	detector, err := lifecycle.NewGoAroundDetector(liveGoAroundConfig())
	if err != nil {
		return nil, fmt.Errorf("configure AMAN go-around detector: %w", err)
	}
	var tmaVolume *terminal.TMAVolume
	var tmaGeometryErr error
	if deps.TMAVolumePath != "" {
		volume, loadErr := terminal.LoadTMAVolume(deps.TMAVolumePath)
		if loadErr != nil {
			tmaGeometryErr = loadErr
			slog.Error("AMAN TMA geometry unavailable", "path", deps.TMAVolumePath, "error", loadErr)
		} else {
			tmaVolume = &volume
		}
	}
	now := deps.Now().UTC()
	pending := func(reason string) aman.ComponentHealth {
		return componentHealth(aman.HealthUnavailable, reason, now)
	}
	return &Service{
		deps: deps, goAroundDetector: detector, tmaVolume: tmaVolume, tmaGeometryErr: tmaGeometryErr,
		observed:            map[string]map[aman.Callsign]aman.FlightObservation{},
		observedSources:     map[string]map[aman.Callsign]map[aman.ObservationProvider]aman.FlightObservation{},
		lastWeatherRefresh:  map[string]time.Time{},
		sessionSourceHealth: map[int32]aman.ComponentHealth{},
		liveSessions:        map[int32]bool{},
		pendingReconciles:   map[reconciliationTarget]struct{}{},
		reconcileWake:       make(chan struct{}, 1),
		health: serviceHealth{
			vatsim: pending("source_not_observed"), euroScope: pending("source_not_observed"), navigation: pending("navigation_not_refreshed"),
			weather: pending("weather_not_observed"), repository: pending("repository_not_checked"),
			predictor: componentHealth(aman.HealthReady, "", now), replay: componentHealth(aman.HealthReady, "", now),
		},
	}, nil
}

func (*Service) Name() string { return "AMAN-CPH operational service" }

func (s *Service) TechnicalHealth(ctx context.Context) aman.TechnicalHealth {
	s.mu.Lock()
	health := s.health
	if id := aman.SessionID(ctx); id > 0 {
		health.euroScope = s.sessionSourceHealth[id]
		if health.euroScope.Status == "" {
			health.euroScope = componentHealth(aman.HealthUnavailable, "source_not_observed", s.deps.Now().UTC())
		}
		if !s.liveSessions[id] {
			health.vatsim = componentHealth(aman.HealthUnavailable, "session_has_no_network_source", s.deps.Now().UTC())
		}
	}
	s.mu.Unlock()
	health.euroScope = expireSourceHealth(health.euroScope, s.deps.Now().UTC(), euroScopeSurveillanceFresh)
	return aman.EvaluateTechnicalHealth(s.deps.Mode, selectedSourceHealth(s.deps.SourceMode, health), health.navigation, health.weather, health.repository, health.predictor, health.replay)
}

func (s *Service) Observe(ctx context.Context, observation aman.FlightObservation) error {
	if err := observation.Validate(); err != nil {
		return err
	}
	observation.Callsign = strings.ToUpper(strings.TrimSpace(observation.Callsign))
	observation.Origin = strings.ToUpper(strings.TrimSpace(observation.Origin))
	observation.Destination = strings.ToUpper(strings.TrimSpace(observation.Destination))
	observation.TakeoffDetected = takeoffAfterGroundReport(observation.TakeoffDetected, observation)
	owner := observationOwner(observation)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !observation.Missing {
		if s.destinationFacts == nil {
			s.destinationFacts = map[string]map[aman.ObservationProvider]aman.FlightObservation{}
		}
		key := aman.SessionAirportKey(ctx, observation.Callsign)
		if s.destinationFacts[key] == nil {
			s.destinationFacts[key] = map[aman.ObservationProvider]aman.FlightObservation{}
		}
		if previous, found := s.destinationFacts[key][owner]; found {
			if observationPrecedes(observation, previous) {
				return nil
			}
			if owner == aman.ObservationProviderEuroScope && observationFactTime(observation).Before(observationFactTime(previous)) {
				// Accept newer clearance revisions without rolling back the plan watermark.
				observation = mergeSurveillanceObservation(previous, observation)
			}
		}
		s.destinationFacts[key][owner] = observation
	}
	if !s.enabledAirport(observation.Destination) {
		return nil
	}
	airport := aman.SessionAirportKey(ctx, observation.Destination)
	if s.observed[airport] == nil {
		s.observed[airport] = map[aman.Callsign]aman.FlightObservation{}
	}
	if s.observedSources == nil {
		s.observedSources = map[string]map[aman.Callsign]map[aman.ObservationProvider]aman.FlightObservation{}
	}
	if s.observedSources[airport] == nil {
		s.observedSources[airport] = map[aman.Callsign]map[aman.ObservationProvider]aman.FlightObservation{}
	}
	sources := s.observedSources[airport][observation.Callsign]
	if sources == nil {
		sources = map[aman.ObservationProvider]aman.FlightObservation{}
		if previous, known := s.observed[airport][observation.Callsign]; known && !previous.Missing {
			sources[observationOwner(previous)] = previous
		}
		s.observedSources[airport][observation.Callsign] = sources
	}
	if observation.Missing {
		delete(sources, owner)
		if len(sources) == 0 {
			s.observed[airport][observation.Callsign] = observation
		} else {
			s.observed[airport][observation.Callsign] = combineSourceObservations(sources)
		}
	} else {
		if previous, known := sources[owner]; known {
			observation = mergeSurveillanceObservation(previous, observation)
		}
		sources[owner] = observation
		s.observed[airport][observation.Callsign] = combineSourceObservations(sources)
	}
	switch owner {
	case aman.ObservationProviderEuroScope:
		if observation.UsesEuroScopeSurveillance() && observation.Surveillance != nil {
			s.health.euroScope = sourceComponentHealth(observation.SourceStatus, observation.ReconciledAt)
			if id := aman.SessionID(ctx); id > 0 {
				if s.sessionSourceHealth == nil {
					s.sessionSourceHealth = make(map[int32]aman.ComponentHealth)
				}
				s.sessionSourceHealth[id] = s.health.euroScope
			}
		}
	case aman.ObservationProviderVATSIM:
		s.health.vatsim = sourceComponentHealth(observation.SourceStatus, observation.ReconciledAt)
	}
	return nil
}

func observationOwner(observation aman.FlightObservation) aman.ObservationProvider {
	if observation.Provider != "" {
		return observation.Provider
	}
	if observation.SurveillanceSource == aman.SurveillanceSourceEuroScope {
		return aman.ObservationProviderEuroScope
	}
	if observation.SurveillanceSource == aman.SurveillanceSourceVATSIM {
		return aman.ObservationProviderVATSIM
	}
	return ""
}

func observationPrecedes(incoming, previous aman.FlightObservation) bool {
	if !observationFactTime(incoming).Before(observationFactTime(previous)) {
		return false
	}
	if observationOwner(incoming) == aman.ObservationProviderEuroScope && observationOwner(previous) == aman.ObservationProviderEuroScope &&
		incoming.ClearedAltitudeStripRevision.Known() && previous.ClearedAltitudeStripRevision.Known() {
		if previous.ClearedAltitudeStripRevision.IsOlderThan(incoming.ClearedAltitudeStripRevision) {
			return false
		}
		if incoming.ClearedAltitudeStripRevision == previous.ClearedAltitudeStripRevision && incoming.HoldingClearance != nil &&
			previous.HoldingClearance.PredatesStripSnapshot(incoming.HoldingClearance.StripRevision, incoming.HoldingClearance.ObservedAt) {
			return false
		}
	}
	return true
}

func combineSourceObservations(sources map[aman.ObservationProvider]aman.FlightObservation) aman.FlightObservation {
	combined, found := sources[aman.ObservationProviderVATSIM]
	if legacy, ok := sources[""]; ok && !found {
		combined, found = legacy, true
	}
	if euroScope, ok := sources[aman.ObservationProviderEuroScope]; ok {
		if found {
			combined = mergeSurveillanceObservation(combined, euroScope)
		} else {
			combined = euroScope
		}
	}
	return combined
}

// EuroScope owns flight-plan facts once observed. Network metadata and
// surveillance may supplement them, but cannot change the controller's plan.
func mergeSurveillanceObservation(previous, incoming aman.FlightObservation) aman.FlightObservation {
	if incoming.Missing && !(observationOwner(incoming) == aman.ObservationProviderVATSIM && observationOwner(previous) == aman.ObservationProviderEuroScope) {
		return incoming
	}
	if observationOwner(incoming) == aman.ObservationProviderEuroScope {
		retainNewerClearedAltitude(previous, &incoming)
		merged := previous
		merged.Callsign = incoming.Callsign
		if observationOwner(previous) != aman.ObservationProviderEuroScope || !observationFactTime(incoming).Before(observationFactTime(previous)) {
			merged.Origin, merged.Destination = incoming.Origin, incoming.Destination
			if incoming.AircraftType != nil {
				if !strings.EqualFold(stringValue(previous.AircraftType), *incoming.AircraftType) {
					merged.WakeCategory = nil
				}
				merged.AircraftType = incoming.AircraftType
			}
			if incoming.WakeCategory != nil {
				merged.WakeCategory = incoming.WakeCategory
			}
			if incoming.RequestedLevel != nil {
				merged.RequestedLevel = incoming.RequestedLevel
			}
			if incoming.FiledRoute != nil {
				merged.FiledRoute = incoming.FiledRoute
			}
			merged.FlightPlan = incoming.FlightPlan
			if merged.FlightPlan.ObservedAt == nil {
				at := observationFactTime(incoming)
				merged.FlightPlan.ObservedAt = &at
			}
			merged.AssignedSTAR = incoming.AssignedSTAR
			if incoming.PlannedTiming != nil {
				timing := *incoming.PlannedTiming
				if previous.PlannedTiming != nil {
					if timing.EstimatedOffBlockTime == nil {
						timing.EstimatedOffBlockTime = previous.PlannedTiming.EstimatedOffBlockTime
					}
					if timing.EstimatedEnrouteTime == nil {
						timing.EstimatedEnrouteTime = previous.PlannedTiming.EstimatedEnrouteTime
					}
				}
				merged.PlannedTiming = &timing
			}
		}
		// EuroScope owns the CFL; its strip revision is independent of plan time.
		merged.ClearedAltitude = incoming.ClearedAltitude
		merged.ClearedAltitudeStripRevision = incoming.ClearedAltitudeStripRevision
		if clearance := incoming.HoldingClearance; clearance != nil &&
			previous.HoldingClearance.PredatesStripSnapshot(clearance.StripRevision, clearance.ObservedAt) {
			merged.HoldingClearance = incoming.HoldingClearance
		}
		if incoming.Surveillance != nil && (previous.SurveillanceSource != aman.SurveillanceSourceEuroScope ||
			previous.Surveillance == nil || previous.Surveillance.ObservedAt == nil ||
			incoming.Surveillance.ObservedAt != nil && !incoming.Surveillance.ObservedAt.Before(*previous.Surveillance.ObservedAt)) {
			merged.Surveillance, merged.SurveillanceSource = incoming.Surveillance, aman.SurveillanceSourceEuroScope
		}
		if incoming.TakeoffDetected != nil {
			merged.TakeoffDetected = incoming.TakeoffDetected
		}
		merged.TakeoffDetected = takeoffAfterGroundReport(merged.TakeoffDetected, incoming)
		merged.Provider = incoming.Provider
		merged.ReconciledAt = incoming.ReconciledAt
		if previous.ReconciledAt.After(merged.ReconciledAt) {
			merged.ReconciledAt = previous.ReconciledAt
		}
		merged.SourceStatus, merged.Missing = aman.DataFresh, false
		return merged
	}
	if !incoming.Missing && freshEuroScopeSurveillance(previous, incoming.ReconciledAt) {
		incoming.Surveillance = previous.Surveillance
		incoming.SurveillanceSource = aman.SurveillanceSourceEuroScope
		incoming.SourceStatus, incoming.Missing = aman.DataFresh, false
	}
	if observationOwner(previous) == aman.ObservationProviderEuroScope {
		incoming.Origin, incoming.Destination = previous.Origin, previous.Destination
		incoming.FlightPlan = previous.FlightPlan
		if incoming.FlightPlan.ObservedAt == nil {
			at := observationFactTime(previous)
			incoming.FlightPlan.ObservedAt = &at
		}
		if previous.FiledRoute != nil {
			incoming.FiledRoute = previous.FiledRoute
		}
		if previous.RequestedLevel != nil {
			incoming.RequestedLevel = previous.RequestedLevel
		}
		if previous.PlannedTiming != nil {
			incoming.PlannedTiming = previous.PlannedTiming
		}
		incoming.AssignedSTAR = previous.AssignedSTAR
		incoming.ClearedAltitude = previous.ClearedAltitude
		incoming.ClearedAltitudeStripRevision = previous.ClearedAltitudeStripRevision
		incoming.Provider = aman.ObservationProviderEuroScope
	}
	return incoming
}

func retainNewerClearedAltitude(previous aman.FlightObservation, incoming *aman.FlightObservation) {
	if incoming.ClearedAltitudeStripRevision.IsOlderThan(previous.ClearedAltitudeStripRevision) {
		incoming.ClearedAltitude = previous.ClearedAltitude
		incoming.ClearedAltitudeStripRevision = previous.ClearedAltitudeStripRevision
	}
}

// destinationObservation also sees unsupported airports. Network observations
// are shared only with live sessions; EuroScope facts remain session-local.
func (s *Service) destinationObservation(ctx context.Context, callsign string, _ time.Time) (aman.FlightObservation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	local := s.destinationFacts[aman.SessionAirportKey(ctx, callsign)]
	network := local[aman.ObservationProviderVATSIM]
	if s.liveSessions[aman.SessionID(ctx)] {
		if shared := s.destinationFacts[callsign][aman.ObservationProviderVATSIM]; observationFactTime(shared).After(observationFactTime(network)) {
			network = shared
		}
	}
	es, exists := local[aman.ObservationProviderEuroScope]
	if exists {
		return es, true
	}
	if !network.ReconciledAt.IsZero() {
		return network, true
	}
	legacy, exists := local[""]
	return legacy, exists
}

func applyDestinationObservation(observation, fact aman.FlightObservation) aman.FlightObservation {
	if observation.Destination == fact.Destination && observationOwner(observation) == observationOwner(fact) &&
		!observationFactTime(fact).After(observationFactTime(observation)) {
		return observation
	}
	// Missing reports must retain disappearance semantics. Replaying the last
	// known fact for the same destination would otherwise revive disconnected flights.
	if observation.Missing && observation.Destination == fact.Destination &&
		!observationFactTime(fact).After(observationFactTime(observation)) {
		return observation
	}
	if observationOwner(fact) == aman.ObservationProviderEuroScope {
		merged := mergeSurveillanceObservation(observation, fact)
		// Replaying controller facts does not establish source presence. Only a
		// current live ES report or fresh ES surveillance can improve freshness.
		if fact.SourceStatus != aman.DataFresh || (fact.ReconciledAt.Before(observation.ReconciledAt) &&
			!freshEuroScopeSurveillance(fact, observation.ReconciledAt)) {
			merged.SourceStatus, merged.Missing = observation.SourceStatus, observation.Missing
		}
		return merged
	}
	return fact
}

func observationFactTime(observation aman.FlightObservation) time.Time {
	if observation.FlightPlan.ObservedAt != nil {
		return *observation.FlightPlan.ObservedAt
	}
	return observation.ReconciledAt
}

func freshEuroScopeSurveillance(observation aman.FlightObservation, at time.Time) bool {
	if !observation.UsesEuroScopeSurveillance() || observation.Surveillance == nil || observation.Surveillance.ObservedAt == nil {
		return false
	}
	return !at.After(observation.Surveillance.ObservedAt.Add(euroScopeSurveillanceFresh))
}

func (s *Service) ObserveSourceHealth(_ context.Context, status aman.DataStatus, observedAt time.Time) error {
	s.mu.Lock()
	s.health.vatsim = sourceComponentHealth(status, observedAt)
	s.mu.Unlock()
	return nil
}

func (s *Service) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	s.reconcileAll(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reconcileAll(ctx)
		case <-s.reconcileWake:
			s.mu.Lock()
			pending := s.pendingReconciles
			s.pendingReconciles = make(map[reconciliationTarget]struct{})
			s.mu.Unlock()
			for target := range pending {
				if ctx.Err() != nil {
					return
				}
				s.ReconcileSession(aman.WithSession(ctx, target.session), target.airport)
			}
		}
	}
}

// RequestSessionReconciliation coalesces durable controller facts for the
// runtime worker. It never keeps the caller's transaction or read scope.
func (s *Service) RequestSessionReconciliation(ctx context.Context, airport string) {
	session := aman.SessionID(ctx)
	if session <= 0 || !s.enabledAirport(airport) {
		return
	}
	s.mu.Lock()
	s.pendingReconciles[reconciliationTarget{session: session, airport: airport}] = struct{}{}
	s.mu.Unlock()
	select {
	case s.reconcileWake <- struct{}{}:
	default:
	}
}

// Reconcile performs one complete AMAN reconciliation cycle. It is used by
// deterministic replay/validation tooling; the runtime worker calls the same
// internal operation on its configured interval.
func (s *Service) Reconcile(ctx context.Context) { s.reconcileAll(ctx) }

// ReconcileSession performs the complete synchronous replan caused by a
// controller fact. Other sessions have independent aggregates and observations;
// they are reconciled by the periodic worker, not by this event.
func (s *Service) ReconcileSession(ctx context.Context, airport string) {
	if aman.SessionID(ctx) <= 0 || !s.enabledAirport(airport) {
		return
	}
	if session, ok := aman.ReadSessionSnapshot(ctx); ok && session.Airport == airport {
		s.mu.Lock()
		s.liveSessions[session.ID] = session.Live
		s.mu.Unlock()
	} else if s.deps.Sessions != nil {
		sessions, err := s.deps.Sessions.AMANSessions(ctx)
		if err != nil {
			slog.WarnContext(ctx, "AMAN sessions unavailable", "error", err)
			return
		}
		found := false
		for _, session := range sessions {
			if session.ID == aman.SessionID(ctx) && session.Airport == airport {
				s.mu.Lock()
				s.liveSessions[session.ID] = session.Live
				s.mu.Unlock()
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	s.observeNavigationCache(ctx, airport)
	s.refreshWeather(ctx, airport, s.deps.Now().UTC())
	if err := s.reconcileAirport(ctx, airport); err != nil {
		slog.WarnContext(ctx, "AMAN session reconciliation failed", "session", aman.SessionID(ctx), "airport", airport, "error", err)
	}
}

func (s *Service) reconcileAll(ctx context.Context) {
	if s.deps.Sessions != nil {
		sessions, err := s.deps.Sessions.AMANSessions(ctx)
		if err != nil {
			slog.WarnContext(ctx, "AMAN sessions unavailable", "error", err)
			return
		}
		s.mu.Lock()
		s.liveSessions = make(map[int32]bool, len(sessions))
		for _, session := range sessions {
			s.liveSessions[session.ID] = session.Live
		}
		s.mu.Unlock()
		for _, session := range sessions {
			if session.ID <= 0 || !s.enabledAirport(session.Airport) {
				continue
			}
			scoped := aman.WithSession(ctx, session.ID)
			s.observeNavigationCache(scoped, session.Airport)
			s.refreshWeather(scoped, session.Airport, s.deps.Now().UTC())
			if err := s.reconcileAirport(scoped, session.Airport); err != nil {
				slog.WarnContext(ctx, "AMAN session reconciliation failed", "session", session.ID, "airport", session.Airport, "error", err)
			}
		}
		return
	}
	for _, airport := range s.deps.Airports {
		airport = strings.ToUpper(strings.TrimSpace(airport))
		s.observeNavigationCache(ctx, airport)
		s.refreshWeather(ctx, airport, s.deps.Now().UTC())
		if err := s.reconcileAirport(ctx, airport); err != nil {
			slog.WarnContext(ctx, "AMAN reconciliation failed", "airport", airport, "error", err)
		}
	}
}

// refreshWeather observes the airport wind profile independently of the
// current arrival set. Waiting for an aircraft with resolvable geometry left
// weather permanently "not observed" during quiet or degraded operations.
func (s *Service) refreshWeather(ctx context.Context, airport string, now time.Time) {
	s.mu.Lock()
	last := s.lastWeatherRefresh[airport]
	if !last.IsZero() && now.Sub(last) < weatherRefreshEvery {
		s.mu.Unlock()
		return
	}
	s.lastWeatherRefresh[airport] = now
	s.mu.Unlock()

	request, err := weatherProbeRequest(s.deps.Terminal, airport, now)
	if err != nil {
		s.setHealthComponent("weather", aman.HealthUnavailable, "weather_probe_location_unconfigured", now)
		return
	}
	profile, err := s.deps.Wind.WindProfile(ctx, request)
	if err != nil {
		s.setHealthComponent("weather", aman.HealthUnavailable, "weather_refresh_failed", now)
		return
	}
	// The provider records when the fetch starts, which is necessarily after the
	// cycle timestamp used by the request. Validate against the clock after the
	// fetch so a fresh profile is not rejected as a few milliseconds "future".
	validatedAt := s.deps.Now().UTC()
	if !observedWeatherProfile(profile, request, validatedAt) {
		s.setHealthComponent("weather", aman.HealthUnavailable, "weather_profile_invalid", now)
		return
	}
	s.setHealthComponent("weather", aman.HealthReady, "", now)
}

func weatherProbeRequest(config terminal.Configuration, airport string, at time.Time) (predictor.WindProfileRequest, error) {
	if navdata.AirportID(strings.ToUpper(strings.TrimSpace(airport))) != config.Airport {
		return predictor.WindProfileRequest{}, errors.New("weather probe airport does not match terminal configuration")
	}
	for _, group := range config.RunwayGroups {
		for _, approach := range group.FinalApproaches {
			position := approach.Threshold.Position
			if position.LatitudeDeg < -90 || position.LatitudeDeg > 90 || position.LongitudeDeg < -180 || position.LongitudeDeg > 180 || (position.LatitudeDeg == 0 && position.LongitudeDeg == 0) {
				continue
			}
			return predictor.WindProfileRequest{Samples: []predictor.WindSampleRequest{{
				Position: predictor.WindCoordinate{LatitudeDegrees: position.LatitudeDeg, LongitudeDegrees: position.LongitudeDeg},
				At:       at.UTC(), AltitudeFeet: 10000,
			}}}, nil
		}
	}
	return predictor.WindProfileRequest{}, errors.New("terminal configuration has no weather probe coordinate")
}

func observedWeatherProfile(profile predictor.WindProfile, request predictor.WindProfileRequest, now time.Time) bool {
	if strings.TrimSpace(profile.SourceID) == "" || profile.ObservedAt.IsZero() || profile.ExpiresAt.IsZero() || profile.ObservedAt.After(now) || profile.ExpiresAt.Before(now) || len(profile.Samples) != len(request.Samples) {
		return false
	}
	for index, sample := range profile.Samples {
		want := request.Samples[index]
		if sample.At.UTC() != want.At.UTC() || sample.Position != want.Position || len(sample.Levels) == 0 {
			return false
		}
	}
	return true
}

// A failed refresh leaves the previous manifest on disk. Check it before
// reusing a route, projecting onto the terminal or reporting readiness.
func (s *Service) checkNavigationVersion(airport navdata.AirportID, version navdata.DatasetVersion, now time.Time) error {
	if now.Before(version.EffectiveFrom) {
		return fmt.Errorf("active navigation dataset %s is not yet effective", version.Cycle)
	}
	if !s.deps.Terminal.CoversDataset(airport, version) {
		return fmt.Errorf("active navigation dataset %s is incompatible with configured terminal", version.Cycle)
	}
	return nil
}

func (s *Service) observeNavigationCache(ctx context.Context, airport string) {
	updatedAt := s.deps.Now().UTC()
	if s.tmaGeometryErr != nil {
		s.mu.Lock()
		s.health.navigation = componentHealth(aman.HealthUnavailable, "terminal_geometry_invalid", updatedAt)
		s.mu.Unlock()
		return
	}
	snapshot, err := s.deps.Geometry.ActiveGeometrySnapshot(ctx, navdata.AirportID(airport))
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.health.navigation = componentHealth(aman.HealthUnavailable, "navigation_cache_unavailable", updatedAt)
		return
	}
	version := snapshot.Manifest.Version
	if s.deps.Terminal.Airport == navdata.AirportID(airport) && len(snapshot.TerminalPaths) == 0 {
		s.health.navigation = componentHealth(aman.HealthUnavailable, "terminal_geometry_invalid", updatedAt)
		return
	}
	if s.checkNavigationVersion(navdata.AirportID(airport), version, updatedAt) != nil {
		s.health.navigation = componentHealth(aman.HealthUnavailable, "navigation_dataset_incompatible", updatedAt)
		return
	}
	reason := ""
	if !updatedAt.Before(version.EffectiveUntil) {
		reason = "AIRAC_EXPIRED"
	}
	s.health.navigation = componentHealth(aman.HealthReady, reason, updatedAt)
}

func (s *Service) reconcileAirport(ctx context.Context, airport string) error {
	ctx = context.WithValue(ctx, routeMaterializationCacheKey{}, &reconciliationRoutes{
		materialized: make(map[routeMaterializationInput]navdata.RouteKey),
	})
	for attempt := 0; attempt < maxReconciliationAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := s.reconcileAirportOnce(ctx, airport)
		if err == nil {
			return nil
		}
		if !isRevisionConflict(err) {
			return err
		}
		if attempt+1 < maxReconciliationAttempts {
			if err := waitForReconciliationRetry(ctx, attempt+1); err != nil {
				return err
			}
		}
	}
	s.setHealthComponent("repository", aman.HealthUnavailable, "repository_commit_failed", s.deps.Now().UTC())
	return &aman.DomainError{Class: aman.ErrorRevisionConflict, Message: "airport revision changed during all reconciliation attempts"}
}

func waitForReconciliationRetry(ctx context.Context, attempt int) error {
	delay := 10 * time.Millisecond * time.Duration(1<<min(max(attempt-1, 0), 3))
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Service) reconcileAirportOnce(ctx context.Context, airport string) error {
	now := s.deps.Now().UTC().Truncate(time.Second)
	initializing := false
	current, err := s.deps.Repository.LoadAirportState(ctx, airport)
	if err != nil {
		var domain *aman.DomainError
		if !errors.As(err, &domain) || domain.Class != aman.ErrorNotFound {
			s.setHealthComponent("repository", aman.HealthUnavailable, "repository_load_failed", now)
			return err
		}
		s.setHealthComponent("repository", aman.HealthReady, "", now)
		current = s.initialState(airport, now)
		current.SessionID = aman.SessionID(ctx)
		initializing = true
	} else {
		s.setHealthComponent("repository", aman.HealthReady, "", now)
	}
	ctx = s.reconciliationGeometry(ctx, current)
	if err := s.restoreDestinationAuthority(ctx, current); err != nil {
		return err
	}
	observations := s.reconciliationObservations(ctx, airport, current.Flights)
	clearances, err := s.persistedClearedAltitudes(ctx, airport)
	if err != nil {
		return fmt.Errorf("load saved AMAN cleared levels: %w", err)
	}
	// Compare observation timestamps with a precise clock sampled after the
	// complete snapshot, including destination authority. Reading live facts
	// again after this clock sample can make a later report appear future-dated.
	now = s.deps.Now().UTC()
	next := current
	s.populateInsertionOptions(&next)
	next.Mode = s.deps.Mode
	next.Authoritative = s.deps.Mode == aman.ModeAuthoritative
	next.PolicyVersion = policyVersion
	next.Flights = slices.Clone(current.Flights)
	s.prepareApproachCommitments(&next, now)
	if !s.deps.DisablePredictionFiltering {
		for i := range next.Flights {
			next.Flights[i] = prediction.ExpireFilter(next.Flights[i], now)
		}
	}
	next.RunwayGroups = slices.Clone(current.RunwayGroups)
	if !runwayGroupsMatchTerminal(next.RunwayGroups, s.deps.Terminal.RunwayGroups) {
		initial := s.initialState(airport, now)
		next.RunwayGroups = initial.RunwayGroups
		next.SetWakeSpacing(current.WakeSpacing())
		next.ActiveRunwayGroups = initial.ActiveRunwayGroups
		resetFlightsForRunwayConfiguration(&next)
	}
	if legacySelected, reset := discardLegacyRunwayGroupSelections(next.RunwayGroups); reset {
		next.ActiveRunwayGroups = []aman.RunwayGroupID{legacySelected}
		reassignFlightsToGroup(&next, legacySelected)
	}
	var activationWarnings []sequence.Warning
	if s.deps.Runways != nil && !hasRunwayGroupSelectionSchedule(next.RunwayGroups) {
		selectedGroup, selectionChanged, selectionErr := s.selectSessionRunwayGroup(ctx, airport, next.RunwayGroups)
		if selectionErr != nil {
			return selectionErr
		}
		if selectionChanged {
			next.ActiveRunwayGroups = []aman.RunwayGroupID{selectedGroup}
			reassignFlightsToGroup(&next, selectedGroup)
		}
	} else {
		selectedGroup, selectionChanged := selectedRunwayGroupAt(next.RunwayGroups, now)
		if selectionChanged {
			var selectionErr error
			activationWarnings, selectionErr = s.activateRunwayGroup(&next, selectedGroup)
			if selectionErr != nil {
				setRunwayGroupSelectionConflict(next.RunwayGroups, selectedGroup, selectionErr.Error())
			}
		} else {
			clearRunwayGroupSelectionConflicts(next.RunwayGroups)
		}
	}
	updateActiveRates(next.RunwayGroups, now)
	auditRecords, err := expireRunwayClosures(&next, now)
	if err != nil {
		return err
	}
	indexes := make(map[aman.Callsign]int, len(next.Flights))
	for i := range next.Flights {
		flight := &next.Flights[i]
		applySavedClearedAltitude(flight, clearances[flight.Callsign], observations[flight.Callsign], now)
		indexes[flight.Callsign] = i
	}

	for _, observation := range observations {
		index, found := indexes[observation.Callsign]
		if !found {
			// Removed flights are excluded from subsequent repository reads.
			// Cached missing/stale records must not recreate them and reserve
			// capacity again; require a current fresh observation to re-enter.
			if observation.Destination != airport || observation.Missing || observation.SourceStatus != aman.DataFresh ||
				!observation.ReconciledAt.After(now.Add(-lifecycle.DefaultConfig().RemovalTimeout)) {
				continue
			}
			excluded, err := s.manuallyExcludedElsewhere(ctx, airport, observation.Callsign)
			if err != nil {
				return err
			}
			if excluded {
				continue
			}
			next.Flights = append(next.Flights, newFlight(observation, now))
			index = len(next.Flights) - 1
			indexes[observation.Callsign] = index
			applySavedClearedAltitude(&next.Flights[index], clearances[observation.Callsign], observation, now)
		}
		flight := next.Flights[index]
		fact := clearances[observation.Callsign]
		if flight.HoldingClearance == nil || !fact.StripRevision.IsOlderThan(flight.HoldingClearance.StripRevision) {
			applySavedAltitudeToObservation(&observation, fact)
		}
		updated, updateErr := s.reconcileFlight(ctx, next, flight, observation, now)
		if updateErr != nil {
			slog.WarnContext(ctx, "AMAN flight prediction degraded", "scope", "flight", "session", aman.SessionID(ctx), "airport", airport, "callsign", observation.Callsign, "error", updateErr)
			// Reconciliation retains takeoff history and authoritative source
			// facts. Do not overwrite them with the original report on failure.
			if updated.LatestObservation != nil {
				observation = *updated.LatestObservation
			}
			updated = applyUnavailablePrediction(updated, observation, now, updateErr)
		}
		next.Flights[index] = updated
		if flight.FreezeReason != aman.FreezeSuperstable && updated.FreezeReason == aman.FreezeSuperstable {
			record, auditErr := superstableAuditRecord(airport, updated, now)
			if auditErr != nil {
				return auditErr
			}
			auditRecords = append(auditRecords, record)
		}
		if flight.FreezeReason != aman.FreezeTMA && updated.FreezeReason == aman.FreezeTMA {
			record, auditErr := tmaFreezeAuditRecord(airport, updated, now)
			if auditErr != nil {
				return auditErr
			}
			auditRecords = append(auditRecords, record)
		}
		if pendingCreated(flight.GoAroundConfirmation, updated.GoAroundConfirmation) {
			payload, marshalErr := json.Marshal(map[string]any{
				"callsign": updated.Callsign, "episode_id": updated.GoAroundConfirmation.EpisodeID,
				"reason": updated.GoAroundConfirmation.Reason, "detected_at": updated.GoAroundConfirmation.DetectedAt,
				"evidence_times": updated.GoAroundConfirmation.EvidenceTimes,
			})
			if marshalErr != nil {
				return marshalErr
			}
			auditRecords = append(auditRecords, aman.AuditRecord{Airport: airport, Category: "aman.go_around_confirmation_pending", Payload: payload, RecordedAt: now})
		}
	}
	for i := range next.Flights {
		if next.Flights[i].State == aman.StateRemoved {
			continue
		}
		observation, seen := observations[next.Flights[i].Callsign]
		if seen && !observation.Missing && observation.SourceStatus != aman.DataDisconnected {
			// Only a current observation can cancel an existing disappearance.
			// Stale source updates must not leave the removal timer suspended.
			if next.Flights[i].Lifecycle == nil || next.Flights[i].Lifecycle.Absence == nil {
				continue
			}
		}
		if !seen && next.Flights[i].LatestObservation == nil && next.Flights[i].DataStatus != aman.DataDisconnected {
			continue
		}
		previousSlot := next.Flights[i].Slot
		markMissing(&next.Flights[i], now)
		if next.Flights[i].State == aman.StateRemoved {
			payload, marshalErr := json.Marshal(map[string]any{
				"callsign": next.Flights[i].Callsign, "missing_since": next.Flights[i].Lifecycle.Absence.MissingSince,
				"removed_at": now, "released_slot": previousSlot,
			})
			if marshalErr != nil {
				return marshalErr
			}
			auditRecords = append(auditRecords, aman.AuditRecord{Airport: airport, Category: "aman.disconnected_flight_removed", Payload: payload, RecordedAt: now})
		}
	}
	for i := range next.Flights {
		repairSuperstableFreeze(&next.Flights[i])
		if next.Flights[i].State == aman.StateLanded || next.Flights[i].State == aman.StateRemoved {
			expireActiveRouteFact(&next.Flights[i])
		}
	}
	repairIneligibleSequencingState(&next)
	auditRecords = append(auditRecords, s.retryDeferredRateReplans(&next, now)...)

	promotions := s.resequenceWithOptions(&next, now, "", true)
	promotions.ExposedTMASpacing = append(activationWarnings, promotions.ExposedTMASpacing...)
	previousInput, currentInput := s.sequenceInput(current), s.sequenceInput(next)
	previousSpacing := sequence.SpacingDiagnostics(previousInput)
	currentSpacing := sequence.SpacingDiagnostics(currentInput)
	if !reflect.DeepEqual(previousSpacing, currentSpacing) {
		promotions.Spacing, promotions.PreviousSpacing = currentSpacing, previousSpacing
	}
	for _, conflict := range sequence.NewTMAWakeSpacingConflicts(previousInput, currentInput) {
		payload, err := json.Marshal(conflict)
		if err != nil {
			return err
		}
		auditRecords = append(auditRecords, aman.AuditRecord{Airport: airport, Category: "aman.tma_wake_spacing_conflict", Payload: payload, RecordedAt: now})
	}
	if !initializing && statesEqual(current, next) {
		if publisher, ok := s.deps.Publisher.(authorityPublisher); ok {
			return publisher.PublishAMANAuthority(context.WithoutCancel(ctx), current)
		}
		return nil
	}
	next.Revision = current.Revision + 1
	next.GeneratedAt = now
	for index := range auditRecords {
		auditRecords[index].Revision = next.Revision
	}
	for i := range next.Flights {
		if next.Flights[i].State == aman.StateLanded || next.Flights[i].State == aman.StateRemoved {
			next.Flights[i].Slot = nil
			next.Flights[i].Order = nil
			next.Flights[i].ManualOrder = nil
			next.Flights[i].ManualPosition = nil
		}
		if next.Flights[i].Slot != nil {
			next.Flights[i].Slot.Revision = next.Revision
		}
		capturePendingTMAFreeze(&next.Flights[i], now)
	}
	s.refreshHoldingPlanTimings(&next)
	s.refreshHoldingAdmissions(&next, now)
	queueInput := s.sequenceInput(next)
	next, err = sequence.ProjectQueueOffers(next, queueInput, sequence.QueueOfferConfig{Validity: queueOfferValidity}, now)
	if err != nil {
		return fmt.Errorf("project AMAN queue offers: %w", err)
	}
	auditRecords = append(auditRecords, vacancyPromotionAuditRecords(next, promotions, now)...)
	auditRecords = append(auditRecords, sequence.ApproachReleaseAuditRecords(current, next, now)...)
	committed, err := s.deps.Repository.Commit(ctx, aman.StateCommit{
		ExpectedRevision: current.Revision,
		State:            next,
		AuditRecords:     auditRecords,
	})
	if err != nil {
		// A command or another reconciliation worker may commit after this
		// cycle loads its input. Reload and recompute rather than revoking AMAN
		// authority for an expected optimistic-concurrency collision.
		if isRevisionConflict(err) {
			return err
		}
		s.setHealthComponent("repository", aman.HealthUnavailable, "repository_commit_failed", now)
		return err
	}
	s.setHealthComponent("repository", aman.HealthReady, "", now)
	diagnostics.LogCommittedChanges(ctx, current, committed.State, auditRecords, "")
	return s.deps.Publisher.PublishAMANState(context.WithoutCancel(ctx), committed.State)
}

func isRevisionConflict(err error) bool {
	var domain *aman.DomainError
	return errors.As(err, &domain) && domain.Class == aman.ErrorRevisionConflict
}

func (s *Service) enabledAirport(airport string) bool {
	if len(s.deps.Airports) == 0 {
		return true
	}
	for _, enabled := range s.deps.Airports {
		if strings.EqualFold(strings.TrimSpace(enabled), airport) {
			return true
		}
	}
	return false
}

func hasRunwayGroupSelectionSchedule(groups []aman.RunwayGroupPolicy) bool {
	for _, group := range groups {
		for _, selection := range group.SelectionSchedule {
			if selection.Source == aman.RunwayGroupSelectionSourceFMPCommand {
				return true
			}
		}
	}
	return false
}

func discardLegacyRunwayGroupSelections(groups []aman.RunwayGroupPolicy) (aman.RunwayGroupID, bool) {
	removed := false
	for index := range groups {
		filtered := make([]aman.RunwayGroupSelectionPoint, 0, len(groups[index].SelectionSchedule))
		for _, selection := range groups[index].SelectionSchedule {
			if selection.Source == aman.RunwayGroupSelectionSourceFMPCommand {
				filtered = append(filtered, selection)
			} else {
				removed = true
			}
		}
		groups[index].SelectionSchedule = filtered
	}
	if removed && !hasRunwayGroupSelectionSchedule(groups) {
		for index := range groups {
			groups[index].Selected = index == 0
			groups[index].SelectionConflict = nil
		}
		if len(groups) > 0 {
			return groups[0].ID, true
		}
	}
	return "", false
}

func (s *Service) observations(airport string) map[aman.Callsign]aman.FlightObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make(map[aman.Callsign]aman.FlightObservation, len(s.observed[airport]))
	for id, observation := range s.observed[airport] {
		result[id] = observation
	}
	return result
}

func (s *Service) sessionObservations(ctx context.Context, airport string) map[aman.Callsign]aman.FlightObservation {
	key := aman.SessionAirportKey(ctx, airport)
	result := s.observations(key)
	s.mu.Lock()
	live := s.liveSessions[aman.SessionID(ctx)]
	s.mu.Unlock()
	if !live || key == airport {
		return result
	}
	// Network traffic belongs only to LIVE sessions. Never inject real flights
	// into training sessions, nor share another session's EuroScope facts.
	for id, observation := range s.observations(airport) {
		if observationOwner(observation) != aman.ObservationProviderVATSIM {
			continue
		}
		if local, found := result[id]; found && !local.Missing {
			result[id] = combineSourceObservations(map[aman.ObservationProvider]aman.FlightObservation{
				aman.ObservationProviderVATSIM: observation, observationOwner(local): local,
			})
		} else {
			// A session-local withdrawal only removes EuroScope as a source.
			// Current network presence must still keep a LIVE arrival visible.
			// Reconciliation reapplies the retained controller flight-plan facts.
			result[id] = observation
		}
	}
	return result
}

// Finish all reads of live aircraft facts before sampling the reconciliation
// clock. Reports received during calculation belong to the next update.
func (s *Service) reconciliationObservations(ctx context.Context, airport string, flights []aman.AMANFlight) map[aman.Callsign]aman.FlightObservation {
	observations := s.sessionObservations(ctx, airport)
	for _, flight := range flights {
		if _, seen := observations[flight.Callsign]; seen {
			continue
		}
		if fact, known := s.destinationObservation(ctx, flight.Callsign, time.Time{}); known && fact.Destination != airport {
			observations[flight.Callsign] = fact
		}
	}
	for callsign, observation := range observations {
		if fact, known := s.destinationObservation(ctx, callsign, time.Time{}); known {
			observations[callsign] = applyDestinationObservation(observation, fact)
		}
	}
	return observations
}

func (s *Service) initialState(airport string, now time.Time) aman.AirportState {
	rate := defaultRateForAirport(airport)
	groups := make([]aman.RunwayGroupPolicy, 0, len(s.deps.Terminal.RunwayGroups))
	for index, configured := range s.deps.Terminal.RunwayGroups {
		// The first traffic-prediction overload window starts one bucket before
		// the displayed range. Backdate the configured default by whole rate
		// intervals so it covers that lookback without shifting the landing grid
		// that starts at initialization time.
		effective := initialRateEffectiveAt(now, rate)
		group := aman.RunwayGroupPolicy{
			ID: configured.ID, Selected: index == 0, ActiveRatePerHour: rate, RateEffectiveAt: &effective,
			RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: effective, ArrivalsPerHour: rate}},
		}
		if spacing := configured.SameSTARSpacing; spacing != nil {
			group.SameSTARSpacing = &aman.SameSTARSpacingPolicy{Enabled: spacing.Enabled, ActivationRatePerHour: spacing.ActivationRatePerHour, MinimumEmptySlots: spacing.MinimumEmptySlots}
		}
		groups = append(groups, group)
	}
	return aman.AirportState{
		Airport: airport, GeneratedAt: now, PolicyVersion: policyVersion, Mode: s.deps.Mode,
		Authoritative: s.deps.Mode == aman.ModeAuthoritative, Flights: []aman.AMANFlight{}, RunwayGroups: groups,
		ActiveRunwayGroups: activeRunwayGroupsFromSelected(groups),
	}
}

func initialRateEffectiveAt(now time.Time, rate uint32) time.Time {
	lookbackStart := now.Truncate(15 * time.Minute).Add(-trafficPredictionLookback)
	interval := time.Duration((uint64(time.Hour) + uint64(rate) - 1) / uint64(rate))
	span := now.Sub(lookbackStart)
	intervals := span / interval
	if span%interval != 0 {
		intervals++
	}
	return now.Add(-intervals * interval)
}

func activeRunwayGroupsFromSelected(groups []aman.RunwayGroupPolicy) []aman.RunwayGroupID {
	for index := range groups {
		if groups[index].Selected {
			return []aman.RunwayGroupID{groups[index].ID}
		}
	}
	return nil
}

func defaultRateForAirport(airport string) uint32 {
	if strings.EqualFold(strings.TrimSpace(airport), "EKCH") {
		return ekchDefaultArrivalRate
	}
	return defaultArrivalRate
}

func newFlight(observation aman.FlightObservation, now time.Time) aman.AMANFlight {
	state := aman.StatePlanned
	if observation.TakeoffDetected != nil && !groundedSurveillance(observation.Surveillance) {
		state = aman.StateAirborne
	}
	discardConflictingHoldingClearance(&observation)
	copy := observation
	return aman.AMANFlight{
		Callsign: observation.Callsign,
		State:    state, SequenceDisposition: aman.SequenceDispositionActive,
		DataStatus: observation.SourceStatus, LatestObservation: &copy, HoldingClearance: cloneHoldingClearance(observation.HoldingClearance),
		FreezeReason: aman.FreezeNone, UpdatedAt: now,
	}
}

func discardConflictingHoldingClearance(observation *aman.FlightObservation) {
	if clearance := observation.HoldingClearance; clearance != nil && clearance.ConflictsWithNewerCFL(observation) {
		observation.HoldingClearance = nil
	}
}

// Restore session-wide controller facts before processing network arrivals.
// Loading only the current airport would allow admission at another airport
// after a restart, before the original airport has been reconciled.
func (s *Service) restoreDestinationAuthority(ctx context.Context, current aman.AirportState) error {
	states := []aman.AirportState{current}
	for _, airport := range s.deps.Airports {
		if airport == current.Airport {
			continue
		}
		state, err := s.deps.Repository.LoadAirportState(ctx, airport)
		if err != nil {
			var domain *aman.DomainError
			if errors.As(err, &domain) && domain.Class == aman.ErrorNotFound {
				continue
			}
			return err
		}
		states = append(states, state)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, state := range states {
		if state.SessionID != aman.SessionID(ctx) {
			continue
		}
		for _, flight := range state.Flights {
			if flight.LatestObservation == nil || observationOwner(*flight.LatestObservation) != aman.ObservationProviderEuroScope {
				continue
			}
			fact := *flight.LatestObservation
			key := aman.SessionAirportKey(ctx, flight.Callsign)
			if previous, found := s.destinationFacts[key][aman.ObservationProviderEuroScope]; found &&
				!observationFactTime(fact).After(observationFactTime(previous)) {
				continue
			}
			// Restore control facts, not old surveillance or disappearance reports.
			at := observationFactTime(fact)
			fact.FlightPlan.ObservedAt = &at
			fact.Surveillance, fact.TakeoffDetected = nil, nil
			fact.Missing = false
			fact.SourceStatus = aman.DataStale
			if s.destinationFacts == nil {
				s.destinationFacts = map[string]map[aman.ObservationProvider]aman.FlightObservation{}
			}
			if s.destinationFacts[key] == nil {
				s.destinationFacts[key] = map[aman.ObservationProvider]aman.FlightObservation{}
			}
			s.destinationFacts[key][aman.ObservationProviderEuroScope] = fact
		}
	}
	return nil
}

func (s *Service) manuallyExcludedElsewhere(ctx context.Context, airport, callsign string) (bool, error) {
	for _, other := range s.deps.Airports {
		if other == airport {
			continue
		}
		state, err := s.deps.Repository.LoadAirportState(ctx, other)
		if err != nil {
			var domain *aman.DomainError
			if errors.As(err, &domain) && domain.Class == aman.ErrorNotFound {
				continue
			}
			return false, err
		}
		for _, flight := range state.Flights {
			if flight.Callsign == callsign && flight.State == aman.StateRemoved && flight.Lifecycle != nil && flight.Lifecycle.Reason == aman.LifecycleReasonManualRemoval {
				return true, nil
			}
		}
	}
	return false, nil
}

func (s *Service) reconcileFlightPrimary(ctx context.Context, state aman.AirportState, flight aman.AMANFlight, observation aman.FlightObservation, now time.Time) (aman.AMANFlight, error) {
	discardAutomaticPreliminarySlot(&flight)
	prediction.ReleaseTMAFreezeForHolding(&flight)
	flight = s.captureLegacyApproachRelease(flight, state.Airport, now)
	if previous := flight.LatestObservation; previous != nil {
		incomingOwner, previousOwner := observationOwner(observation), observationOwner(*previous)
		if incomingOwner == aman.ObservationProviderVATSIM && previousOwner == aman.ObservationProviderEuroScope {
			// Persisted EuroScope facts remain authoritative after source caches reset.
			observation = mergeSurveillanceObservation(*previous, observation)
		} else if incomingOwner == aman.ObservationProviderEuroScope {
			if previousOwner == aman.ObservationProviderEuroScope && observationPrecedes(observation, *previous) {
				return flight, nil
			}
			if previousOwner == aman.ObservationProviderEuroScope &&
				observationFactTime(observation).Before(observationFactTime(*previous)) {
				observation = mergeSurveillanceObservation(*previous, observation)
			}
			retainNewerClearedAltitude(*previous, &observation)
		} else if observation.ReconciledAt.Before(previous.ReconciledAt) ||
			(observation.Destination != previous.Destination && observationFactTime(observation).Before(observationFactTime(*previous))) {
			return flight, nil
		}
	}
	discardConflictingHoldingClearance(&observation)
	if flight.State == aman.StateRemoved && flight.Lifecycle != nil && flight.Lifecycle.Reason == aman.LifecycleReasonManualRemoval {
		copy := observation
		flight.LatestObservation, flight.DataStatus, flight.UpdatedAt = &copy, observation.SourceStatus, now
		return flight, nil
	}
	if observation.Destination != state.Airport && state.Airport != "" && !observation.Missing && observation.SourceStatus == aman.DataFresh {
		copy := observation
		flight.LatestObservation, flight.DataStatus, flight.UpdatedAt = &copy, observation.SourceStatus, now
		flight.State = aman.StateRemoved
		flight.ControllerSTARFamily = nil
		clearSequencingState(&flight)
		expireActiveRouteFact(&flight)
		invalidateLiveGoAroundEpisode(&flight)
		if flight.Lifecycle == nil || flight.Lifecycle.Reason != aman.LifecycleReasonDiverted {
			flight.Lifecycle = &aman.LifecycleState{EnteredAt: now, Reason: aman.LifecycleReasonDiverted,
				LastEventID: fmt.Sprintf("diverted-%d", now.UnixNano()), LastEventFingerprint: modelVersion, LastEventAt: now}
		}
		return flight, nil
	}
	// A new observation after automatic expiry may recreate the aircraft, with
	// a new slot. Manual removals and replayed old observations remain terminal.
	if flight.State == aman.StateRemoved {
		boundary := time.Time{}
		reappearedAt := observation.ReconciledAt
		if flight.Lifecycle != nil {
			boundary = flight.Lifecycle.EnteredAt
			if flight.Lifecycle.Reason == aman.LifecycleReasonDiverted && flight.LatestObservation != nil {
				boundary = observationFactTime(*flight.LatestObservation)
				reappearedAt = observationFactTime(observation)
			}
		}
		if flight.Lifecycle == nil || (flight.Lifecycle.Reason != aman.LifecycleReasonSourceDisappearance && flight.Lifecycle.Reason != aman.LifecycleReasonDiverted) ||
			observation.Missing || observation.SourceStatus != aman.DataFresh || !reappearedAt.After(boundary) {
			return flight, nil
		}
		groundedAt := flight.LastGroundedAt
		flight = newFlight(observation, now)
		flight.LastGroundedAt = groundedAt
	}
	if previous := flight.LatestObservation; previous != nil {
		// Bootstrap aggregates persisted before the ground boundary was explicit.
		recordGroundReport(&flight, *previous, previous.ReconciledAt)
	}
	if flight.State == aman.StateLanded && (!hasFreshLandedRadar(observation, now) ||
		!observation.Surveillance.ObservedAt.After(landedRecoveryWatermark(flight))) {
		// LatestObservation is also the persisted recovery watermark. Rejected
		// or replayed radar must not replace the last validated ground report.
		return flight, nil
	}
	if canRecoverLandedFlight(flight, observation, now) {
		// Reconnecting aircraft can retain a landing from an earlier source
		// episode. Start again from current radar evidence rather than reusing
		// its old takeoff, baseline, route progress or sequencing decisions.
		observation.TakeoffDetected = observation.Surveillance.ObservedAt
		groundedAt := flight.LastGroundedAt
		flight = newFlight(observation, now)
		flight.LastGroundedAt = groundedAt
		updateLifecycle(&flight, aman.StateLanded, aman.StateAirborne, now)
	}
	previousObservation := flight.LatestObservation
	flight.PredictionFailureReason = nil
	if !s.deps.DisablePredictionFiltering {
		flight = prediction.ExpireFilter(flight, now)
	}
	observedSTARChanged := previousObservation != nil && stringValue(previousObservation.AssignedSTAR) != stringValue(observation.AssignedSTAR)
	starChanged := flight.ControllerSTARFamily == nil && observedSTARChanged
	routeChanged := previousObservation != nil && stringValue(previousObservation.FiledRoute) != stringValue(observation.FiledRoute)
	if observedSTARChanged || routeChanged {
		group, _ := s.selectedGroup(flight, state.RunwayGroups)
		previous := s.resolveFlightSTAR(flight, *previousObservation, group)
		current := s.resolveFlightSTAR(flight, observation, group)
		entryVariantChanged := previous.atFeederEntry != current.atFeederEntry
		if previous.feeder != current.feeder || previous.reason != current.reason {
			flight.ArrivalPathChanged = true
		} else if current.reason == "" && (routeChanged || entryVariantChanged) {
			starChanged = starChanged || observedSTARChanged && entryVariantChanged
			path, err := s.deps.Geometry.TerminalPath(ctx, navdata.AirportID(observation.Destination), current.feeder, group)
			if err != nil {
				// The join cannot be verified. Expire the direct and keep the
				// path invalidated until a projection accepts the amended route.
				flight.ArrivalPathChanged = true
			} else {
				previousEntry := previous.filedTerminalEntry(stringValue(previousObservation.FiledRoute), path)
				currentEntry := current.filedTerminalEntry(stringValue(observation.FiledRoute), path)
				if (previousEntry == nil) != (currentEntry == nil) || previousEntry != nil && *previousEntry != *currentEntry {
					flight.ArrivalPathChanged = true
				}
			}
		}
	}
	// Takeoff is confirmed history, including while the source is missing or
	// stale. Preserve it before storing a report that may return early below.
	observation.TakeoffDetected = takeoffAfterGroundedAt(observation.TakeoffDetected, flight.LastGroundedAt)
	if observation.TakeoffDetected == nil && previousObservation != nil {
		observation.TakeoffDetected = takeoffAfterGroundedAt(previousObservation.TakeoffDetected, flight.LastGroundedAt)
	}
	copy := observation
	flight.LatestObservation = &copy
	flight.Climbing = observedClimb(previousObservation, observation, flight.Climbing)
	flight.ApproachEntry = nil
	flight.Callsign, flight.DataStatus = observation.Callsign, observation.SourceStatus
	if clearance := observation.HoldingClearance; clearance != nil &&
		flight.HoldingClearance.PredatesStripSnapshot(clearance.StripRevision, clearance.ObservedAt) {
		flight.ReplaceHoldingClearanceAt(cloneHoldingClearance(observation.HoldingClearance), now)
	}
	if activeHoldingReleaseBasis(flight) == nil {
		flight.HoldingReleaseBasis = nil
	}
	flight.UpdatedAt = now
	if observation.Missing || observation.SourceStatus != aman.DataFresh {
		invalidateLiveGoAroundEpisode(&flight)
		return flight, nil
	}
	if flight.Lifecycle != nil && flight.Lifecycle.Absence != nil && observation.ReconciledAt.Before(flight.Lifecycle.Absence.MissingSince) {
		flight.DataStatus = aman.DataDisconnected
		return flight, nil
	}
	flight.Lifecycle = clearAbsence(flight.Lifecycle)
	if flight.ArrivalPathChanged {
		invalidateArrivalPath(&flight)
	} else if flight.RunwayChangePending {
		invalidateRunwayPath(&flight)
	}
	if groundedSurveillance(observation.Surveillance) {
		invalidateLiveGoAroundEpisode(&flight)
		return applyGroundedObservation(flight, observation, now), nil
	}
	observation.TakeoffDetected = takeoffEvidence(flight, previousObservation, observation, now)
	copy.TakeoffDetected = observation.TakeoffDetected
	if observation.TakeoffDetected == nil && flight.State != aman.StateLanded &&
		(flight.State == aman.StatePlanned || observationOwner(observation) == aman.ObservationProviderEuroScope) {
		// Elevated departure airports can exceed the low-and-slow altitude
		// cutoff. Recover their old physical slots too: neither a filed ETA
		// nor a persisted lifecycle transition proves the flight is airborne.
		invalidateLiveGoAroundEpisode(&flight)
		return applyPredepartureObservation(flight, observation, now), nil
	}
	// Takeoff is lifecycle evidence even when the filed flight duration is
	// absent. Baseline timing must not decide whether an observed aircraft is
	// still Planned.
	if flight.State == aman.StatePlanned && observation.TakeoffDetected != nil {
		updateLifecycle(&flight, aman.StatePlanned, aman.StateAirborne, now)
	}
	applyBaseline(&flight, observation, now)
	applyPreliminaryPrediction(&flight, observation, now)
	if observation.Surveillance == nil || observation.Surveillance.GroundspeedKnots == nil || observation.Surveillance.AltitudeFeet == nil {
		if flight.State != aman.StatePlanned {
			markPredictionNonPublishable(&flight, unavailablePredictionReason(observation, missingEssentialReason(observation)))
		}
		return flight, nil
	}
	if invalid := invalidEssentialReason(*observation.Surveillance); invalid != "" {
		if flight.State != aman.StatePlanned {
			markPredictionNonPublishable(&flight, unavailablePredictionReason(observation, invalid))
		}
		return flight, nil
	}
	if degraded := s.observeTMAEntry(&flight, observation, now); degraded != "" {
		markPredictionDegraded(&flight, degraded)
		return flight, nil
	}
	group, ok := s.selectedGroup(flight, state.RunwayGroups)
	if !ok {
		return flight, fmt.Errorf("terminal has no configured runway group")
	}
	previousGroup := flight.SelectedRunwayGroup
	groupChanged := previousGroup != nil && *previousGroup != group
	if groupChanged {
		flight.RunwayChangePending = true
		invalidateRunwayPath(&flight)
	}
	flight.SelectedRunwayGroup = &group
	if err := s.detectLiveGoAround(&flight, observation, group, liveDetectorRouteChanged(flight, previousObservation, observation), groupChanged, now); err != nil {
		return flight, err
	}
	if observation.FiledRoute == nil {
		if flight.State != aman.StatePlanned {
			markPredictionNonPublishable(&flight, missingEssentialReason(observation))
		}
		return flight, nil
	}
	resolved := s.resolveFlightSTAR(flight, observation, group)
	hasCurrentPath := flight.RouteProgress != nil && flight.RouteProgress.RunwayGroupID == group ||
		flight.FallbackRouteProgress != nil && flight.FallbackRouteProgress.RunwayGroupID == group
	// A successful basic join has no route anchor. Its accepted prediction and
	// resolved identity still establish this path until an actual path change.
	hasCurrentFallback := flight.Prediction != nil && flight.Prediction.Basis == aman.PredictionBasisFallback &&
		!flight.RunwayChangePending && !flight.ArrivalPathChanged
	if resolved.inferred && ((!hasCurrentPath && !hasCurrentFallback) || flight.STARFamilyIdentity() != string(resolved.feeder)) {
		// Also recover persisted aircraft that failed resolution before this
		// fallback existed, without filtering their new runway as an ETA spike.
		// Use path identity: filter expiry and calculation failures can replace
		// the prediction's inference diagnostic without changing its route.
		flight.RunwayChangePending = true
		invalidateRunwayPath(&flight)
	}
	if flight.ArrivalPathChanged || flight.RunwayChangePending || flight.Prediction == nil || starChanged ||
		resolved.reason != "" && stringValue(flight.Prediction.DegradationReason) != resolved.reason {
		outcome := "resolved"
		if resolved.reason != "" {
			outcome = "unavailable"
		} else if resolved.inferred {
			outcome = "inferred"
		}
		slog.InfoContext(ctx, "AMAN STAR resolution evaluated", "session", aman.SessionID(ctx), "airport", state.Airport,
			"callsign", flight.Callsign, "assigned_star", stringValue(observation.AssignedSTAR),
			"star_family", string(resolved.feeder), "runway_group", string(group), "outcome", outcome, "reason", resolved.reason)
	}
	if resolved.reason != "" {
		markUnresolvedSTARFamily(&flight, resolved.reason, now)
		return flight, nil
	}
	feeder := resolved.feeder
	version, err := s.deps.Geometry.ActiveVersion(ctx, navdata.AirportID(observation.Destination))
	if err != nil {
		return flight, err
	}
	if err := s.checkNavigationVersion(navdata.AirportID(observation.Destination), version, now); err != nil {
		return flight, err
	}
	terminalPath, err := s.deps.Geometry.TerminalPath(ctx, navdata.AirportID(observation.Destination), feeder, group)
	if err != nil {
		return flight, err
	}
	if !terminalPath.Version.Equal(version) {
		return flight, fmt.Errorf("terminal path dataset does not match active navigation version")
	}
	applyResolvedTerminalIdentity(&flight, terminalPath)
	query := navdata.RouteQuery{Version: version, Origin: navdata.AirportID(observation.Origin), Destination: navdata.AirportID(observation.Destination), FiledRoute: *observation.FiledRoute, RunwayGroup: &group}
	query.Callsign = observation.Callsign
	query.TerminalEntry = resolved.filedTerminalEntry(*observation.FiledRoute, terminalPath)
	var sourceRefresh time.Duration
	if source, ok := s.deps.Materializer.(interface{ RouteRefreshInterval() time.Duration }); ok && flight.FreezeReason != aman.FreezeTMA {
		sourceRefresh = source.RouteRefreshInterval()
	}
	revision := revisionValue(observation.FlightPlan.Revision)
	projectionRevision := routeProjectionRevision(flight, revision)
	datasetID := navigationDatasetID(version)
	semanticKey, err := query.Key()
	if err != nil {
		return flight, err
	}
	var key navdata.RouteKey
	reusable := canReuseActiveRoute(flight, projectionRevision, group, datasetID) || flight.ActiveRouteKey != nil && flight.ActiveRouteQueryKey == string(semanticKey) && flight.ActiveRouteDatasetID != nil && *flight.ActiveRouteDatasetID == datasetID
	if sourceRefresh > 0 && flight.ActiveRouteQueryKey != string(semanticKey) {
		reusable = false
	}
	var cached navdata.RouteGeometry
	if reusable {
		key = navdata.RouteKey(*flight.ActiveRouteKey)
		cached, err = s.deps.Geometry.Route(ctx, key)
		if err != nil || !hasResolvedRouteFixes(ctx, s.deps.Geometry, navdata.AirportID(observation.Destination), key) {
			key = ""
		}
	}
	if flight.RouteRefreshQueryKey != string(semanticKey) {
		flight.RouteRefreshAfter = nil
	}
	flight.RouteRefreshQueryKey = string(semanticKey)
	due := flight.RouteRefreshAfter == nil || !now.Before(*flight.RouteRefreshAfter)
	if key == "" && !due {
		return flight, fmt.Errorf("route repair retry pending: unusable source geometry")
	}
	if key == "" || (navdata.HasRouteGaps(cached) || sourceRefresh > 0) && due {
		retryEvery := routeRepairRetryEvery
		if sourceRefresh > 0 {
			retryEvery = sourceRefresh
		}
		retryAt := now.Add(retryEvery)
		flight.RouteRefreshAfter = &retryAt
		newKey, materializeErr := s.materializeRoute(ctx, query, semanticKey)
		if materializeErr != nil {
			if key == "" {
				return flight, materializeErr
			}
		} else {
			key = newKey
			activeKey := string(key)
			flight.ActiveRouteKey, flight.ActiveRouteDatasetID = &activeKey, &datasetID
			flight.ActiveRouteQueryKey = string(semanticKey)
			if rebuilt, readErr := s.deps.Geometry.Route(ctx, key); readErr == nil && !navdata.HasRouteGaps(rebuilt) && sourceRefresh == 0 {
				flight.RouteRefreshAfter = nil
			}
		}
	}
	feederFix, legacySTARFamily := flight.TerminalPathIdentity()
	route, err := s.deps.Geometry.Route(ctx, key)
	if err != nil {
		return flight, err
	}
	snapshot, err := s.deps.Geometry.ActiveGeometrySnapshot(ctx, navdata.AirportID(observation.Destination))
	if err != nil {
		return flight, err
	}
	projectionInput := trajectory.Input{
		Airport: navdata.AirportID(observation.Destination), RouteKey: key,
		FeederFix: navdata.FixID(feederFix), Feeder: navdata.FeederID(legacySTARFamily), RunwayGroup: group,
		FlightPlanRevision: projectionRevision, Observation: *observation.Surveillance, RouteFact: flight.ActiveRouteFact, Prior: flight.RouteProgress, Recovery: flight.RouteRecovery,
		HoldingClearanceFix: operationalHoldingClearanceFix(flight),
	}
	// Cached-route fallback may have the latest accepted physical report.
	// Select it only after checking compatibility with the recovered geometry.
	prior := trajectory.NewestCompatibleProgress(snapshot, route, projectionInput, flight.FallbackRouteProgress)
	if prior != nil && prior.ObservedAt == nil && flight.Prediction != nil && !flight.Prediction.InputObservedAt.IsZero() {
		// Legacy aggregates predate the progress timestamp. Their retained
		// prediction supplies the last accepted observation until reprojection.
		copy := *prior
		copy.ObservedAt = &flight.Prediction.InputObservedAt
		prior = &copy
	}
	projectionInput.Prior = prior
	projection := trajectory.Reduce(snapshot, route, projectionInput, trajectory.Config{ReferenceTime: now, MaxObservationAge: tmaSurveillanceFresh})
	flight.RouteRecovery = projection.Recovery
	if projection.DistanceToGoNM == nil || len(projection.Remaining) == 0 || projection.Completeness == trajectory.Unresolved || projection.Completeness == trajectory.OffRoute {
		return flight, projectionFailure(projection)
	}
	directChanged := confirmedDirectChanged(flight.ActiveRouteFact, prior, projection)
	return s.applyProjectedPrediction(ctx, state, flight, observation, now, projectedPrediction{projection: projection, version: version, key: key, resolved: resolved, prior: prior, previousObservation: previousObservation, directChanged: directChanged, groupChanged: groupChanged, starChanged: starChanged})
}

// A route fact changes timing only when it is new to accepted progress and
// geometry has validated the direct-to leg. Unresolved facts retain filtering.
func confirmedDirectChanged(fact *aman.RouteFact, prior *aman.RouteProgress, projection trajectory.Result) bool {
	return fact != nil && fact.State == aman.RouteFactActive && (prior == nil || prior.RouteFactID != fact.ID) &&
		slices.ContainsFunc(projection.Remaining, func(leg trajectory.RemainingLeg) bool { return leg.ID == "DIRECT_TO:"+fact.Fix })
}

type projectedPrediction struct {
	projection                               trajectory.Result
	version                                  navdata.DatasetVersion
	key                                      navdata.RouteKey
	resolved                                 starResolution
	prior                                    *aman.RouteProgress
	previousObservation                      *aman.FlightObservation
	directChanged, groupChanged, starChanged bool
	fallbackReason                           string
	terminalDigest                           string
}

func (s *Service) applyProjectedPrediction(ctx context.Context, state aman.AirportState, flight aman.AMANFlight, observation aman.FlightObservation, now time.Time, route projectedPrediction) (aman.AMANFlight, error) {
	projection, version, key, resolved, prior := route.projection, route.version, route.key, route.resolved, route.prior
	previousObservation := route.previousObservation
	directChanged, groupChanged, starChanged := route.directChanged, route.groupChanged, route.starChanged
	feederFix, _ := flight.TerminalPathIdentity()
	var err error
	descentPrior := prior
	if evidence := flight.FallbackDescent; evidence != nil {
		descentPrior = &aman.RouteProgress{DescentConfirmed: evidence.Confirmed, DescentEvidenceSamples: evidence.Samples}
	}
	descentConfirmed, descentEvidenceSamples := descentStateForRoute(descentPrior, previousObservation, observation, projection.InTMA)
	if route.fallbackReason != "" {
		flight.FallbackDescent = &aman.DescentEvidence{Confirmed: descentConfirmed, Samples: descentEvidenceSamples}
	}
	if projection.Progress != nil {
		projection.Progress.DescentConfirmed = descentConfirmed
		projection.Progress.DescentEvidenceSamples = descentEvidenceSamples
	}
	// Remaining distance belongs to the observed position, not the time this
	// update happens to be processed. Reprocessing one position must not keep
	// pushing its ETA back, particularly during source delays.
	predictionAt := observedAt(observation.Surveillance, now)
	input := predictor.PerformanceWindInput{
		PredictionAt: predictionAt, AircraftICAO: stringValue(observation.AircraftType), WakeTurbulenceCategory: category(observation.WakeCategory),
		WeatherEvaluationAt: now,
		AltitudeFeet:        float64(*observation.Surveillance.AltitudeFeet), CruiseAltitudeFeet: predictionCruiseAltitudeForRoute(observation, projection.InTMA, descentConfirmed), CurrentGroundspeedKnots: *observation.Surveillance.GroundspeedKnots,
		CurrentTrackTrueDegrees:         observation.Surveillance.TrackTrueDegrees,
		UseObservedGroundspeedBeforeTOD: useObservedGroundspeedForRoute(observation, projection.InTMA, flight.Climbing),
		Climbing:                        flight.Climbing,
		DescentConfirmed:                descentConfirmed,
		Remaining:                       predictorLegs(projection.Remaining),
	}
	var raw aman.Prediction
	var weatherRevision string
	var legDurations []time.Duration
	if input.WakeTurbulenceCategory == predictor.CategoryLight {
		reta, retaErr := predictor.EstimateRETA(input, predictor.PerformanceWindConfig{})
		if retaErr != nil {
			markPredictionNonPublishable(&flight, wtcLightRETAMissingReason)
			return flight, nil
		}
		dtg, rawRETA := reta.DistanceToGoNM, reta.RawRETA
		degradations := []string{wtcLightRETAPolicyReason}
		if fallback := offRouteFallbackReason(projection.Reasons); fallback != "" {
			degradations = append(degradations, fallback)
		}
		reason := strings.Join(degradations, ",")
		raw = aman.Prediction{
			RawTETA: rawRETA, RawRETA: &rawRETA, GeneratedAt: now, InputObservedAt: observedAt(observation.Surveillance, now),
			Confidence: aman.ConfidenceLow, Publishable: true, DegradationReason: &reason,
			DatasetVersion: version.Cycle, GeometryDigest: projection.GeometryDigest, DistanceToGoNM: &dtg,
			ModelVersion: reta.ModelVersion, ConfigVersion: s.deps.Terminal.ConfigVersion, Basis: aman.PredictionBasisRETA,
			Sources: []string{surveillanceRETASource(observation), "airacnet:route-distance", "terminal-config:" + s.deps.Terminal.ConfigVersion},
		}
		legDurations = reta.LegDurations
	} else {
		estimate, estimateErr := predictor.EstimatePerformanceWind(ctx, nil, s.deps.Wind, input, predictor.PerformanceWindConfig{})
		if estimateErr != nil {
			return flight, estimateErr
		}
		confidence := estimate.Confidence
		weatherRevision = stringValue(estimate.WeatherSourceRevision)
		degradations := slices.Clone(estimate.DegradationReasons)
		if fallback := offRouteFallbackReason(projection.Reasons); fallback != "" {
			confidence = aman.ConfidenceMedium
			degradations = append([]string{fallback}, degradations...)
		}
		rawRETA, dtg := estimate.RawRETA, estimate.DistanceToGoNM
		raw = aman.Prediction{
			RawTETA: estimate.RawTETA, RawRETA: &rawRETA, GeneratedAt: now, InputObservedAt: observedAt(observation.Surveillance, now),
			Confidence: confidence, Publishable: true, DatasetVersion: version.Cycle, GeometryDigest: projection.GeometryDigest,
			DistanceToGoNM: &dtg, ModelVersion: estimate.ModelVersion, ConfigVersion: s.deps.Terminal.ConfigVersion, Basis: aman.PredictionBasisPerformanceWind,
			PerformanceProfileID: estimate.PerformanceProfileID, WeatherSource: estimate.WeatherSource,
			Sources: []string{"vatsim", "airacnet", "terminal-config:" + s.deps.Terminal.ConfigVersion},
			Calculation: &aman.PredictionCalculation{
				NoWindDuration: estimate.NoWindDuration, Duration: estimate.Duration,
				Legs: calculationLegs(projection.Remaining, estimate.NoWindLegDurations, estimate.LegDurations), Segments: calculationSegments(estimate.Segments),
			},
		}
		if len(degradations) > 0 {
			reason := strings.Join(degradations, ",")
			raw.DegradationReason = &reason
		}
		legDurations = estimate.LegDurations
	}
	if route.fallbackReason != "" {
		if len(projection.Remaining) > 0 && projection.Remaining[0].ID == "BASIC_JOIN" && len(legDurations) > 0 {
			duration := time.Duration(projection.Remaining[0].DistanceNM / *observation.Surveillance.GroundspeedKnots * float64(time.Hour))
			delta := duration - legDurations[0]
			raw.RawTETA = raw.RawTETA.Add(delta)
			legDurations[0] = duration
			if raw.Calculation != nil {
				calculation := raw.Calculation
				calculation.Duration += delta
				calculation.NoWindDuration += duration - calculation.Legs[0].NoWindDuration
				calculation.Legs[0].Duration, calculation.Legs[0].NoWindDuration = duration, duration
				segments := []aman.PredictionSegment{{RouteLegIndex: 0, PhaseID: "basic_join", PhaseName: "Basic estimate to STAR entry", PhaseFormula: "distance / observed groundspeed", DistanceNM: projection.Remaining[0].DistanceNM, CourseTrueDegrees: projection.Remaining[0].CourseTrueDegrees, GroundspeedKnots: input.CurrentGroundspeedKnots, NoWindGroundspeedKnots: input.CurrentGroundspeedKnots, Duration: duration, NoWindDuration: duration}}
				for _, segment := range calculation.Segments {
					if segment.RouteLegIndex != 0 {
						segments = append(segments, segment)
					}
				}
				calculation.Segments = segments
			}
		}
		raw.Basis = aman.PredictionBasisFallback
		if reta, retaErr := predictor.EstimateRETA(input, predictor.PerformanceWindConfig{MinimumGroundspeedKnots: 1}); retaErr == nil {
			raw.RawRETA = &reta.RawRETA
		}
		raw.Confidence = aman.ConfidenceLow
		reason := "basic_terminal_estimate:" + route.fallbackReason
		raw.DegradationReason = &reason
		raw.Sources = []string{surveillanceRETASource(observation), "cached-terminal-fallback", "terminal-config:" + s.deps.Terminal.ConfigVersion}
	}
	if !now.Before(version.EffectiveUntil) {
		reason := "AIRAC_EXPIRED"
		if raw.DegradationReason != nil && *raw.DegradationReason != "" {
			reason += "," + *raw.DegradationReason
		}
		raw.DegradationReason = &reason
		if raw.Confidence == aman.ConfidenceHigh {
			raw.Confidence = aman.ConfidenceMedium
		}
	}
	if resolved.inferred {
		reason := aman.STARRunwayInferred
		if raw.DegradationReason != nil && *raw.DegradationReason != "" {
			reason += "," + *raw.DegradationReason
		}
		raw.DegradationReason = &reason
		if raw.Confidence == aman.ConfidenceHigh {
			raw.Confidence = aman.ConfidenceMedium
		}
	}
	if raw.Calculation == nil {
		raw.RouteEstimate = calculationLegs(projection.Remaining, nil, legDurations)
	}
	raw.RemainingRouteFixes = make([]string, len(projection.Remaining))
	for i, leg := range projection.Remaining {
		raw.RemainingRouteFixes[i] = string(leg.To)
	}
	// These deterministic calculations consume one flight's inputs. A rejected
	// input degrades that flight, never the shared predictor's technical health.
	// Workload follows the fresh physical path even if landing ETA filtering
	// retains an older scheduling prediction.
	s.captureApproachEntry(&flight, raw)
	derivedFeeder := routeFeederETA(predictionAt, legDurations, projection.Remaining, navdata.FixID(feederFix), projection.FeederProgress)
	var candidateFeeder *time.Time
	if derivedFeeder != nil && derivedFeeder.Source == aman.FeederETASourceRoute {
		candidateFeeder = derivedFeeder.ETA
	}
	rejoined := prior != nil && prior.RecoveryCandidateFix != "" && projection.Progress != nil && projection.Progress.RecoveryCandidateFix == ""
	directCleared := flight.Prediction != nil && flight.Prediction.RouteProjectionPending &&
		flight.ActiveRouteFact != nil && flight.ActiveRouteFact.State == aman.RouteFactCleared
	bypassFilter := flight.Prediction == nil || isPreliminaryPrediction(flight.Prediction) || flight.ArrivalPathChanged || flight.RunwayChangePending || starChanged ||
		directChanged || directCleared || groupChanged || flight.State == aman.StateGoAround || projection.ReacquiredProgress || rejoined || predictionRefreshRequested(ctx) || flight.Prediction != nil && flight.Prediction.Basis != raw.Basis
	filtered, accepted, filterOutcome := prediction.Filter(flight, raw, candidateFeeder, bypassFilter, s.deps.DisablePredictionFiltering)
	flight = filtered
	metrics.RecordAMANPredictionFilter(ctx, filterOutcome)
	if filterOutcome != "duplicate" && filterOutcome != "accepted" && filterOutcome != "bypass" {
		slog.InfoContext(ctx, "AMAN prediction filter evaluated", "session", aman.SessionID(ctx), "airport", state.Airport,
			"callsign", flight.Callsign, "outcome", filterOutcome, "candidate_eta", raw.RawTETA,
			"candidate_feeder_eta", candidateFeeder, "accepted_eta", predictionTimeValue(flight.Prediction),
			"prediction_unreliable", flight.PredictionFilter != nil && flight.PredictionFilter.Unreliable,
			"distance_nm", raw.DistanceToGoNM, "previous_distance_nm", predictionDistanceValue(flight.Prediction),
			"accepted_calculation", predictionCalculationContext(flight.Prediction), "candidate_calculation", predictionCalculationContext(&raw),
			"observed_at", raw.InputObservedAt, "groundspeed", input.CurrentGroundspeedKnots,
			"groundspeed_source", observation.Surveillance.GroundspeedSource, "surveillance_source", string(observation.SurveillanceSource),
			"altitude", input.AltitudeFeet, "cruise_altitude", input.CruiseAltitudeFeet, "descent_confirmed", descentConfirmed,
			"observed_speed_before_tod", input.UseObservedGroundspeedBeforeTOD,
			"route_key", string(key), "weather_source", stringValue(raw.WeatherSource), "weather_revision", weatherRevision,
			"model", raw.ModelVersion, "config", raw.ConfigVersion, "geometry_digest", raw.GeometryDigest,
			"phase_durations", predictionPhaseDurations(raw))
	}
	// Holding entry, occupancy and route progress are physical facts even
	// while the timing calculation is being filtered.
	if projection.SelectedHolding != nil {
		holding := string(projection.SelectedHolding.ID)
		flight.SelectedHolding = &holding
		raw.HoldingFixETA = holdingETA(predictionAt, legDurations, projection.Remaining, projection.SelectedHolding.Fix)
		if raw.HoldingFixETA != nil && derivedFeeder != nil && derivedFeeder.ETA != nil {
			transit := derivedFeeder.ETA.Sub(*raw.HoldingFixETA)
			if transit >= 0 {
				raw.HoldingToFeederTransit = &transit
			}
		}
	}
	observeHoldingEpisode(&flight, projection, observation, now)
	if operationalHoldingClearanceFix(flight) == "" && raw.HoldingFixETA == nil {
		// Prediction timestamps are rounded to seconds; entry evidence is not.
		aman.EndHoldingEpisodeFromObservation(&flight, predictionAt)
	}
	flight.HoldingStack = updateFlightHoldingStack(flight, projection, predictionAt)
	prediction.ReleaseTMAFreezeForHolding(&flight)
	flight.RouteProgress = projection.Progress
	if !accepted {
		return flight, nil
	}
	// INITIAL ETA-FF is RETA at the feeder, before holding/manual timing can
	// replace the current model estimate. Preserve it across later updates.
	if flight.InitialTiming == nil || flight.InitialTiming.FeederETA == nil {
		if reta, retaErr := predictor.EstimateRETA(input, predictor.PerformanceWindConfig{}); retaErr == nil {
			if feeder := routeFeederETA(predictionAt, reta.LegDurations, projection.Remaining, navdata.FixID(feederFix), projection.FeederProgress); feeder != nil && feeder.ETA != nil {
				initial := aman.FlightInitialTiming{}
				if flight.InitialTiming != nil {
					initial = *flight.InitialTiming
				}
				initial.FeederETA = feeder.ETA
				flight.InitialTiming = &initial
			}
		}
	}
	if previous := flight.Prediction; previous != nil && !previous.RawTETA.IsZero() && !isPreliminaryPrediction(previous) {
		movement := raw.RawTETA.Sub(previous.RawTETA)
		if movement >= 10*time.Minute || movement <= -10*time.Minute {
			slog.Log(ctx, predictionMovementLogLevel(*previous, raw, flight.ArrivalPathChanged || directChanged), "AMAN physical prediction moved by at least ten minutes",
				"callsign", flight.Callsign, "previous_eta", previous.RawTETA, "eta", raw.RawTETA,
				"previous_distance_nm", previous.DistanceToGoNM, "distance_nm", raw.DistanceToGoNM,
				"observed_at", raw.InputObservedAt, "model", raw.ModelVersion, "weather_source", raw.WeatherSource,
				"route_key", key, "star_family", flight.STARFamilyIdentity(), "slot", flight.Slot)
		}
	}
	applyDerivedFeederETA(&flight, derivedFeeder)
	raw.RouteFeederETA = derivedFeeder
	raw.TerminalDigest = route.terminalDigest
	if flight.ArrivalPathChanged {
		queueCandidate := flight
		queueCandidate.Prediction = &raw
		if holdingQueueTime(queueCandidate, state.Airport) != nil {
			clearSequencingState(&flight)
		}
	}
	// A confirmed downstream direct with publishable physical progress can
	// supersede the holding journey; an unavailable route cannot.
	if directChanged && flight.ActiveRouteFact.State == aman.RouteFactActive && raw.HoldingFixETA == nil && projection.HoldingCandidate == nil {
		aman.EndHoldingEpisode(&flight, now)
		flight.HoldingStack = nil
		flight.HoldingReleaseBasis = nil
	}
	if err := s.captureHoldingReleaseBasis(ctx, &flight, projection, input); err != nil {
		return flight, fmt.Errorf("holding fix-to-landing prediction: %w", err)
	}
	previousState := flight.State
	previousFreeze := flight.FreezeReason
	raw.HoldingPlan = holdingPlanForFlight(flight, raw)
	updateHoldingFeederTiming(state.Authoritative, &flight, raw, s.deps.Terminal)
	nextState := lifecycleState(lifecycle.DefaultConfig(), flight, raw.RawTETA, now)
	reduced, err := prediction.Reduce(prediction.DefaultConfig(), flight, prediction.Input{
		RefreshCalculation:           bypassFilter || s.deps.DisablePredictionFiltering,
		Raw:                          raw,
		State:                        nextState,
		RouteRevision:                flight.ArrivalPathChanged || directChanged,
		RunwayGroupChanged:           groupChanged || flight.RunwayChangePending,
		ReacquiredRoute:              projection.ReacquiredProgress,
		Slot:                         flight.Slot,
		ReplacePreliminaryPrediction: isPreliminaryPrediction(flight.Prediction),
	})
	if err != nil {
		return flight, err
	}
	updated := reduced.Flight
	updated.ArrivalPathChanged = false
	updated.RunwayChangePending = false
	updateLifecycle(&updated, previousState, nextState, now)
	applySuperstable(lifecycle.DefaultConfig(), &updated, previousFreeze, now)
	return updated, nil
}

func selectedSourceHealth(mode aman.ObservationSourceMode, health serviceHealth) aman.ComponentHealth {
	switch mode {
	case aman.ObservationSourceEuroScope:
		return health.euroScope
	case aman.ObservationSourceVATSIM:
		return health.vatsim
	default:
		if health.euroScope.Status == aman.HealthReady {
			return health.euroScope
		}
		return health.vatsim
	}
}

func expireSourceHealth(health aman.ComponentHealth, now time.Time, freshFor time.Duration) aman.ComponentHealth {
	if health.Status != aman.HealthReady || health.UpdatedAt == nil || now.Before(*health.UpdatedAt) || now.Sub(*health.UpdatedAt) <= freshFor {
		return health
	}
	health.Status = aman.HealthDegraded
	health.Reason = "source_stale"
	return health
}

func cloneHoldingClearance(value *aman.HoldingClearance) *aman.HoldingClearance {
	if value == nil {
		return nil
	}
	copy := *value
	copy.ClearedAltitude = cloneInt32(value.ClearedAltitude)
	copy.ArrivalClearedAltitude = cloneInt32(value.ArrivalClearedAltitude)
	return &copy
}

// observeTMAEntry accepts only a fresh surveillance fact into the persisted
// containment cursor. Route progress is deliberately irrelevant: the
// operator-approved volume is the sole entry authority.
func (s *Service) observeTMAEntry(flight *aman.AMANFlight, observation aman.FlightObservation, now time.Time) string {
	if s.tmaVolume == nil || observation.Surveillance == nil || observation.Surveillance.AltitudeFeet == nil {
		return ""
	}
	fact := observation.Surveillance
	if observation.SourceStatus != aman.DataFresh || fact.ObservedAt == nil || fact.ObservedAt.After(now) || now.Sub(*fact.ObservedAt) > tmaSurveillanceFresh {
		return "tma_entry_surveillance_stale"
	}
	if math.IsNaN(fact.LatitudeDegrees) || math.IsInf(fact.LatitudeDegrees, 0) ||
		math.IsNaN(fact.LongitudeDegrees) || math.IsInf(fact.LongitudeDegrees, 0) ||
		fact.LatitudeDegrees < -90 || fact.LatitudeDegrees > 90 || fact.LongitudeDegrees < -180 || fact.LongitudeDegrees > 180 ||
		*fact.AltitudeFeet < 0 {
		return "tma_entry_surveillance_invalid"
	}
	contained := s.tmaVolume.Contains(fact.LatitudeDegrees, fact.LongitudeDegrees, float64(*fact.AltitudeFeet))
	next, entered, err := aman.ObserveTMAContainment(flight.TMAEntry, contained, fact.ObservedAt.UTC())
	if err != nil {
		return "tma_entry_surveillance_invalid"
	}
	if contained && (entered || next.FreezeTriggered) && flight.FreezeReason == aman.FreezeNone {
		// Timing may not exist yet on the entry observation. Persist the
		// trigger and continue prediction/sequencing rather than deadlocking
		// the very calculation needed to make the capture possible.
		captureTMAFreeze(flight, fact.ObservedAt.UTC())
	}
	flight.TMAEntry = &next
	return ""
}

func capturePendingTMAFreeze(flight *aman.AMANFlight, now time.Time) {
	if flight.State == aman.StateLanded || flight.State == aman.StateRemoved || flight.DataStatus != aman.DataFresh ||
		flight.TMAEntry == nil || !flight.TMAEntry.FreezeTriggered || flight.TMAEntry.LastContainment != aman.TMAInside ||
		now.Sub(flight.TMAEntry.LastObservedAt) > tmaSurveillanceFresh {
		return
	}
	captureTMAFreeze(flight, now)
}

func captureTMAFreeze(flight *aman.AMANFlight, capturedAt time.Time) bool {
	if flight.FreezeReason != aman.FreezeNone || flight.Prediction == nil || isPreliminaryPrediction(flight.Prediction) || !flight.Prediction.Publishable || flight.Slot == nil ||
		activeHoldingSince(*flight) != nil {
		return false
	}
	frozenTETA, frozenSlot := flight.Prediction.OperationalTETA, *flight.Slot
	flight.FreezeReason, flight.FrozenAt = aman.FreezeTMA, &capturedAt
	flight.FrozenOperationalTETA, flight.FrozenSlot = &frozenTETA, &frozenSlot
	prediction := *flight.Prediction
	prediction.OperationalReason = aman.OperationalReasonTMAFreeze
	flight.Prediction = &prediction
	return true
}

func markPredictionDegraded(flight *aman.AMANFlight, reason string) {
	markPredictionNonPublishable(flight, reason)
}

// applySuperstable runs after feeder-based lifecycle evaluation and prediction
// acceptance. This keeps the Stable transition and its current slot/TETA
// capture in the single airport reconciliation commit owned by the caller.
func applySuperstable(config lifecycle.Config, flight *aman.AMANFlight, previousFreeze aman.FreezeReason, now time.Time) bool {
	if flight.State != aman.StateStable || previousFreeze != aman.FreezeNone || flight.Slot == nil || flight.Prediction == nil ||
		isPreliminaryPrediction(flight.Prediction) ||
		(flight.FreezeReason != aman.FreezeNone && flight.FreezeReason != aman.FreezeTMA) ||
		!lifecycle.SuperstableFeederEligible(flight.FeederETA, now, config.SuperstableHorizon) {
		return false
	}
	frozenAt := now
	frozenTETA := flight.Prediction.OperationalTETA
	frozenSlot := *flight.Slot
	flight.FreezeReason = aman.FreezeSuperstable
	flight.FrozenAt = &frozenAt
	flight.FrozenOperationalTETA = &frozenTETA
	flight.FrozenSlot = &frozenSlot
	flight.Prediction.OperationalReason = aman.OperationalReasonSuperstableFreeze
	return true
}

func superstableAuditRecord(airport string, flight aman.AMANFlight, recordedAt time.Time) (aman.AuditRecord, error) {
	payload, err := json.Marshal(map[string]any{
		"callsign": flight.Callsign, "state": flight.State, "freeze_reason": flight.FreezeReason,
		"feeder_eta": flight.FeederETA, "frozen_at": flight.FrozenAt,
		"frozen_operational_teta": flight.FrozenOperationalTETA, "frozen_slot": flight.FrozenSlot,
	})
	if err != nil {
		return aman.AuditRecord{}, fmt.Errorf("marshal Superstable audit result: %w", err)
	}
	return aman.AuditRecord{Airport: airport, Category: "aman.superstable_applied", Payload: payload, RecordedAt: recordedAt}, nil
}

func tmaFreezeAuditRecord(airport string, flight aman.AMANFlight, recordedAt time.Time) (aman.AuditRecord, error) {
	payload, err := json.Marshal(map[string]any{
		"callsign": flight.Callsign, "freeze_reason": flight.FreezeReason, "tma_entry": flight.TMAEntry,
		"frozen_at": flight.FrozenAt, "frozen_operational_teta": flight.FrozenOperationalTETA, "frozen_slot": flight.FrozenSlot,
	})
	if err != nil {
		return aman.AuditRecord{}, fmt.Errorf("marshal TMA freeze audit result: %w", err)
	}
	return aman.AuditRecord{Airport: airport, Category: "aman.tma_freeze_applied", Payload: payload, RecordedAt: recordedAt}, nil
}

func (s *Service) feeder(route string, runwayGroup aman.RunwayGroupID) (navdata.FeederID, bool) {
	tokens := strings.FieldsFunc(strings.ToUpper(route), func(r rune) bool {
		return !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	})
	// Prefer an explicitly filed feeder or configured alias.
	for _, configured := range s.deps.Terminal.Feeders {
		for _, token := range tokens {
			if token == string(configured.ID) || slices.Contains(configured.Aliases, navdata.FeederID(token)) {
				return configured.ID, true
			}
		}
	}
	// A flight may join a STAR downstream of its named feeder. Walk the filed
	// route backwards and use the first waypoint that belongs uniquely to one
	// configured path for the active runway group. Shared merge fixes are
	// deliberately ignored instead of guessing a family.
	for tokenIndex := len(tokens) - 1; tokenIndex >= 0; tokenIndex-- {
		token := navdata.FixID(tokens[tokenIndex])
		matches := map[navdata.FeederID]struct{}{}
		for _, path := range s.deps.Terminal.Paths {
			if path.RunwayGroup == runwayGroup && slices.Contains(path.Fixes, token) {
				matches[path.Feeder] = struct{}{}
			}
		}
		if len(matches) == 1 {
			for feeder := range matches {
				return feeder, true
			}
		}
	}
	return "", false
}

func invalidateArrivalPath(flight *aman.AMANFlight) {
	invalidateRunwayPath(flight)
	expireActiveRouteFact(flight)
}

// A runway rebuild invalidates geometry and timing, but keeps controller route
// facts. Projection validates a direct against the rebuilt forward path.
func invalidateRunwayPath(flight *aman.AMANFlight) {
	flight.ApproachEntry = nil
	flight.RawTETASamples = nil
	flight.PredictionFilter = nil
	flight.SelectedFeeder, flight.SelectedSTARFamily, flight.SelectedFeederFix = nil, nil, nil
	flight.ActiveRouteKey, flight.ActiveRouteDatasetID, flight.RouteProgress = nil, nil, nil
	clearFallbackPredictionProgress(flight)
	flight.RouteRecovery, flight.RouteRefreshAfter, flight.ActiveRouteQueryKey, flight.RouteRefreshQueryKey = nil, nil, "", ""
	flight.FeederETA, flight.DerivedFeederETA = nil, nil
	flight.SelectedHolding, flight.HoldingStack, flight.HoldingReleaseBasis = nil, nil, nil
	if flight.Prediction != nil {
		copy := *flight.Prediction
		copy.HoldingFixETA, copy.HoldingPlan = nil, nil
		flight.Prediction = &copy
	}
}

// applyResolvedTerminalIdentity keeps the deployed SelectedFeeder field as a
// STAR-family alias while persisting the two explicit operational identities.
// A legacy terminal path can identify its family, but an empty FeederFix is
// intentionally retained as unknown rather than inferred from path geometry.
func applyResolvedTerminalIdentity(flight *aman.AMANFlight, path navdata.TerminalPath) {
	flight.STARSelectionRequired = false
	starFamily := string(path.STARFamily)
	if starFamily == "" {
		starFamily = string(path.Feeder)
	}
	feederFix := string(path.FeederFix)
	if flight.SelectedFeederFix == nil || *flight.SelectedFeederFix != feederFix {
		flight.FeederETA = nil
		flight.DerivedFeederETA = nil
		// A failed route refresh can retain the slotted prediction. Keep its
		// release, but neither the crossing nor the transit belongs to the new fix.
		if flight.Prediction != nil {
			prediction := *flight.Prediction
			prediction.HoldingToFeederTransit = nil
			if prediction.HoldingPlan != nil {
				plan := *prediction.HoldingPlan
				plan.FeederEAT = nil
				prediction.HoldingPlan = &plan
			}
			flight.Prediction = &prediction
		}
	}
	flight.SelectedFeeder = stringPointer(starFamily)
	flight.SelectedSTARFamily = stringPointer(starFamily)
	flight.SelectedFeederFix = nil
	if feederFix != "" {
		flight.SelectedFeederFix = stringPointer(feederFix)
	}
}

type sequenceChanges struct {
	ReleaseWakeConflicts []release.WakeConflict
	Promotions           []sequence.VacancyPromotion
	Operations           []sequence.Operation
	STAROrder            []sequence.STAROrderSnapshot
	Spacing              []sequence.SpacingSnapshot
	PreviousSpacing      []sequence.SpacingSnapshot
	ExposedTMASpacing    []sequence.Warning
}

func (s *Service) resequence(state *aman.AirportState, now time.Time) sequenceChanges {
	s.prepareApproachCommitments(state, now)
	return s.resequenceWithAcceptedReleases(state, now, "")
}

func (s *Service) resequencePreservingTMA(state *aman.AirportState, now time.Time, group aman.RunwayGroupID) sequenceChanges {
	s.prepareApproachCommitments(state, now)
	return s.resequenceWithAcceptedReleases(state, now, group)
}

// The caller captures published releases before refreshing predictions or slot timings.
func (s *Service) resequenceWithAcceptedReleases(state *aman.AirportState, now time.Time, group aman.RunwayGroupID) sequenceChanges {
	// Commands may have already rebased the published sequence.
	// Reserve cross-hold balancing for routine observation updates.
	return s.resequenceWithOptions(state, now, group, false)
}

func (s *Service) resequenceWithOptions(state *aman.AirportState, now time.Time, group aman.RunwayGroupID, balanceHolds bool) sequenceChanges {
	// At settlement, recognize an already bottom-up schedule before entry
	// order can displace it. A stack that cannot validate its existing slots
	// gets normal repair and the usual full stack pass afterwards.
	var settled sequenceChanges
	if slices.ContainsFunc(state.Flights, func(f aman.AMANFlight) bool {
		return f.PendingHoldingLevel != nil && !holdingLevelSettling(f, now)
	}) {
		s.applyHoldingStackOrders(state, now, group, &settled, true)
	}
	changes, _ := s.allocateCurrent(state, now, nil, group, balanceHolds)
	changes.Operations = append(settled.Operations, changes.Operations...)
	s.applySettledHoldingStackOrders(state, now, group, &changes)
	// Only the accepted slot and stack order can create new reservations.
	changes.ReleaseWakeConflicts = s.refreshHoldingAdmissions(state, now)
	s.refreshGroundArrivalPlans(state, now)
	for i := range state.Flights {
		aman.CaptureInitialTiming(&state.Flights[i])
	}
	return changes
}

func (s *Service) resequenceCurrent(state *aman.AirportState, now time.Time, scope *holdingStackScope, runwayGroup aman.RunwayGroupID) (sequenceChanges, bool) {
	return s.allocateCurrent(state, now, scope, runwayGroup, scope == nil && runwayGroup == "")
}

func (s *Service) allocateCurrent(state *aman.AirportState, now time.Time, scope *holdingStackScope, runwayGroup aman.RunwayGroupID, balanceHolds bool) (sequenceChanges, bool) {
	if scope == nil {
		releaseGroundReservationsAheadOfHolding(state)
		for i := range state.Flights {
			discardAutomaticPreliminarySlot(&state.Flights[i])
		}
	}
	defer s.refreshHoldingPlanTimings(state)
	input := s.sequenceInput(*state)
	if balanceHolds {
		for i := range input.Policies {
			input.Policies[i].BalanceHoldsAt = now
		}
	}
	// Early tolerance can otherwise put a displaced arrival one second
	// before the GAP on the very next refresh. Keep the bound local to
	// automatic sequencing, and release it if the estimate moves earlier.
	for _, group := range state.RunwayGroups {
		for _, gap := range group.Gaps {
			for i := range input.Flights {
				f := &input.Flights[i]
				if f.RunwayGroupID != group.ID || f.CurrentSlot == nil || f.CurrentSlot.Time.Before(gap.End) ||
					f.OperationalTETA.Before(gap.Start) || !f.OperationalTETA.Before(gap.End) {
					continue
				}
				// A fresh physical estimate can open an earlier vacancy, but
				// early tolerance must never round below that readiness time.
				lower := gap.End
				if f.UsePhysicalTimeForGaps && f.PromotionNotBefore != nil && f.PromotionNotBefore.Before(gap.Start) {
					lower = *f.PromotionNotBefore
				}
				if f.SlotNotBefore == nil || f.SlotNotBefore.Before(lower) {
					f.SlotNotBefore = &lower
				}
			}
		}
	}
	sequence.PreserveTMASlots(&input, "")
	if runwayGroup != "" {
		sequence.PreserveTMASlots(&input, runwayGroup)
	}
	var runways map[aman.RunwayGroupID]bool
	if scope != nil {
		runways = scope.runways
		input = scope.input(input)
	}
	if len(input.Flights) == 0 || len(input.Policies) == 0 {
		setProtectedSpacingWarnings(state.RunwayGroups, nil, runways)
		return sequenceChanges{}, false
	}
	offers := make([]aman.QueueOffer, 0)
	for _, flight := range state.Flights {
		if !flight.SequenceDisposition.Participates() {
			continue
		}
		offers = append(offers, flight.QueueOffers...)
	}
	repaired := make(map[aman.Callsign]bool)
	if scope != nil && len(scope.advance) > 0 {
		for i := range input.Flights {
			flight := &input.Flights[i]
			if !scope.advance[flight.Callsign] {
				if flight.CurrentSlot != nil && flight.FreezeReason == aman.FreezeNone {
					flight.ProtectCurrentSlot = true
				}
				continue
			}
			earliest := now.Add(flight.HoldingTransit + time.Nanosecond)
			if flight.PromotionNotBefore != nil && flight.PromotionNotBefore.After(earliest) {
				earliest = *flight.PromotionNotBefore
			}
			if flight.SlotNotBefore != nil && flight.SlotNotBefore.After(earliest) {
				earliest = *flight.SlotNotBefore
			}
			flight.OperationalTETA, flight.SlotNotBefore = earliest, &earliest
			flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA, flight.CapturedSlot = aman.FreezeNone, nil, nil, nil
			flight.ProtectCurrentSlot = false
			repaired[flight.Callsign] = true
		}
	}
	canCommit := func(result sequence.Result) bool {
		if scope != nil {
			return scope.retainedSpacing.Allows(result)
		}
		return result.CanCommit()
	}
	allocate := func(input *sequence.Input, repaired map[aman.Callsign]bool) (sequence.Result, []sequence.VacancyPromotion, error) {
		var beforeRepair sequence.Input
		var baseline sequence.Result
		var baselinePromotions []sequence.VacancyPromotion
		var baselineRepaired map[aman.Callsign]bool
		deferred := make(map[aman.Callsign]bool)
		for pass := 0; ; pass++ {
			var result sequence.Result
			var promotions []sequence.VacancyPromotion
			var err error
			if input.Revision == 0 || scope != nil {
				result, err = sequence.Generate(*input)
			} else {
				result, promotions, err = sequence.GenerateWithVacancyPromotions(*input, offers, now)
			}
			if err != nil || !canCommit(result) || pass > len(input.Flights) {
				if scope == nil && beforeRepair.Flights != nil {
					slog.Debug("AMAN holding order repair deferred", "airport", state.Airport, "revision", input.Revision,
						"warnings", result.Warnings, "error", err, "attempts", pass+1)
					*input = beforeRepair
					clear(repaired)
					maps.Copy(repaired, baselineRepaired)
					return baseline, baselinePromotions, nil
				}
				if err == nil && pass > len(input.Flights) {
					err = errors.New("holding-order repair exhausted")
				}
				return result, promotions, err
			}
			if scope == nil && pass > 0 && len(result.DistantHoldingRepairs) > 0 {
				// Retry independent repairs from the original slots. A rejected
				// release must not set the lower bound for its followers.
				for _, id := range result.DistantHoldingRepairs {
					deferred[id] = true
				}
				input.Flights = slices.Clone(beforeRepair.Flights)
				clear(repaired)
				maps.Copy(repaired, baselineRepaired)
				result, promotions = baseline, baselinePromotions
			}
			conflicts := holdingOrderConflicts(*input, result, *state, now, scope, deferred)
			if scope == nil && pass == 0 {
				trials := holdingLeaderTrials(*input, conflicts, now)
				for _, hold := range slices.Sorted(maps.Keys(trials)) {
					trial := trials[hold].input(*input)
					candidate, moves, err := sequence.GenerateWithVacancyPromotions(trial, offers, now)
					if err != nil || !candidate.CanCommit() || !trials[hold].valid(*input, result, candidate) {
						continue
					}
					remaining := holdingOrderConflicts(trial, candidate, *state, now, nil, nil)
					if slices.ContainsFunc(remaining, func(c holdingOrderConflict) bool {
						_, leading := trials[hold][c.leader]
						_, following := trials[hold][c.follower]
						return leading || following
					}) {
						continue
					}
					*input, result, promotions, conflicts = trial, candidate, moves, remaining
				}
				beforeRepair = *input
				beforeRepair.Flights = slices.Clone(input.Flights)
				baseline, baselinePromotions, baselineRepaired = result, promotions, maps.Clone(repaired)
			}
			if !enforceHoldingOrder(input, conflicts, repaired) {
				return result, promotions, nil
			}
		}
	}
	result, promotions, err := allocate(&input, repaired)
	var spacingRepairs map[aman.Callsign]*aman.Slot
	var committedWarnings []sequence.Warning
	var warningErr error
	if err != nil || !canCommit(result) {
		committed := s.sequenceInput(*state)
		if scope != nil {
			committed = scope.input(committed)
		}
		committedWarnings, warningErr = sequence.CommittedSpacingWarnings(committed)
	}
	repairWarnings := result.Warnings
	if err != nil {
		repairWarnings = committedWarnings
	}
	if scope == nil && (err != nil || result.HasConflicts()) && len(repairWarnings) > 0 {
		automatic := make(map[aman.Callsign]bool, len(state.Flights))
		for _, flight := range state.Flights {
			release := flight.ApproachRelease
			automatic[flight.Callsign] = !retainedTimingUnavailable(flight) && flight.ManualOrder == nil &&
				(release == nil || release.ReleasedAt == nil && release.ReleaseAt.After(now))
		}
		trial, captures := sequence.RepairProtectedSpacing(input, repairWarnings, now, automatic)
		if len(captures) != 0 {
			// Keep the baseline until the recapture passes allocation and
			// holding-order checks. An infeasible trial must not stall others.
			trialRepaired := maps.Clone(repaired)
			trialResult, trialPromotions, trialErr := allocate(&trial, trialRepaired)
			if trialErr == nil && trialResult.CanCommit() {
				input, result, promotions, err = trial, trialResult, trialPromotions, nil
				repaired, spacingRepairs = trialRepaired, captures
			}
		}
	}
	if err != nil || !canCommit(result) {
		var exposed []sequence.Warning
		if warningErr == nil {
			exposed = recordSpacingWarnings(state, committedWarnings, runways)
		}
		slog.Debug("AMAN resequence rejected", "airport", state.Airport, "revision", input.Revision,
			"at", now, "warnings", result.Warnings, "error", err, "committed_spacing_error", warningErr, "input", input, "offers", offers)
		return sequenceChanges{ExposedTMASpacing: exposed}, false
	}
	if balanceHolds && scope == nil && runwayGroup == "" && !result.HasConflicts() && len(spacingRepairs) == 0 {
		reviewLateSlots(state, input, &result, promotions, now)
	}
	exposed := setProtectedSpacingWarnings(state.RunwayGroups, result.Warnings, runways)
	entries := make(map[aman.Callsign]sequence.CandidateEntry, len(result.Entries))
	for _, entry := range result.Entries {
		entries[entry.Callsign] = entry
	}
	promoted := make(map[aman.Callsign]struct{}, len(promotions))
	for _, promotion := range promotions {
		promoted[promotion.Callsign] = struct{}{}
	}
	changes := sequenceChanges{Promotions: promotions, Operations: result.Operations, ExposedTMASpacing: exposed}
	for i := range state.Flights {
		entry, ok := entries[state.Flights[i].Callsign]
		if !ok {
			continue
		}
		current := state.Flights[i].Slot
		if current == nil || !current.Time.Equal(entry.Time) || current.RunwayGroupID != entry.RunwayGroupID || current.Sequence != entry.Sequence {
			state.Flights[i].Slot = &aman.Slot{Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence, Revision: state.Revision, Reason: string(entry.Reason)}
		}
		if capture := spacingRepairs[entry.Callsign]; capture != nil {
			flight := &state.Flights[i]
			if flight.FreezeReason != aman.FreezeNone {
				accepted := *flight.Slot
				accepted.Reason = capture.Reason
				flight.FrozenSlot = &accepted
			}
			operation := "protected_slot_respace"
			if tma := flight.TMAEntry; tma != nil && (tma.HasBeenInside || tma.FreezeTriggered || flight.FreezeReason == aman.FreezeTMA) {
				operation = "tma_exit_respace"
			}
			changes.Operations = append(changes.Operations, sequence.Operation{Callsign: entry.Callsign, Kind: operation})
		}
		if manualETASlotPending(state.Flights[i]) {
			captured := *state.Flights[i].Slot
			state.Flights[i].FrozenSlot = &captured
		}
		if _, wasPromoted := promoted[state.Flights[i].Callsign]; wasPromoted && state.Flights[i].FreezeReason == aman.FreezeSuperstable {
			captured := *state.Flights[i].Slot
			state.Flights[i].FrozenSlot = &captured
		}
		if repaired[state.Flights[i].Callsign] {
			flight := &state.Flights[i]
			if flight.FreezeReason == aman.FreezeSuperstable || flight.FreezeReason == aman.FreezeTMA {
				captured, target, at := *flight.Slot, flight.Slot.Time, now
				flight.FrozenSlot, flight.FrozenOperationalTETA, flight.FrozenAt = &captured, &target, &at
				prediction := *flight.Prediction
				prediction.OperationalTETA = target
				flight.Prediction = &prediction
			}
			if prior := flight.ApproachRelease; prior != nil && prior.ReleasedAt == nil && prior.ReleaseAt.After(now) {
				reservation := *prior
				reservation.ReleaseAt = maxTime(prior.ReleaseAt, flight.Slot.Time.Add(-holdingTransit(*flight)))
				flight.ApproachRelease = &reservation
			}
		}
		order := entry.Sequence
		state.Flights[i].Order = &order
		state.Flights[i].UpdatedAt = now
	}
	if len(result.Movements) > 0 {
		changes.Spacing = sequence.SpacingDiagnostics(input)
		changes.STAROrder = sequence.STAROrderDiagnostics(input, result)
	}
	return changes, true
}

// Re-run allocation with a release-derived lower bound when an automatic
// holding target conflicts with its queue. Stable and automatic captures may
// need delaying too; keeping them fixed used to leave persistent EAT conflicts.
// Manual targets, unavailable timing and due admissions remain commitments.
func enforceHoldingOrder(input *sequence.Input, conflicts []holdingOrderConflict, repaired map[aman.Callsign]bool) bool {
	changed := false
	for _, conflict := range conflicts {
		later := &input.Flights[conflict.follower]
		later.ProtectCurrentSlot = false
		if later.SlotNotBefore == nil || conflict.minimum.After(*later.SlotNotBefore) {
			later.FreezeReason, later.FrozenAt, later.FrozenOperationalTETA, later.CapturedSlot = aman.FreezeNone, nil, nil, nil
			later.SlotNotBefore = &conflict.minimum
			later.RepairHoldingOrder = true
			repaired[later.Callsign] = true
			changed = true
		}
	}
	return changed
}

type holdingOrderConflict struct {
	leader, follower       int
	minimum, releaseMinute time.Time
}

func holdingOrderConflicts(input sequence.Input, result sequence.Result, state aman.AirportState, now time.Time, scope *holdingStackScope, deferred map[aman.Callsign]bool) []holdingOrderConflict {
	precedence, err := sequence.ManualPositionPrecedence(input)
	if err != nil {
		return nil
	}
	entries := make(map[aman.Callsign]sequence.CandidateEntry, len(result.Entries))
	for _, entry := range result.Entries {
		entries[entry.Callsign] = entry
	}
	allowCrossFeederOvertake := make(map[aman.RunwayGroupID]bool, len(input.Policies))
	for _, policy := range input.Policies {
		allowCrossFeederOvertake[policy.RunwayGroupID] = policy.AllowCrossFeederOvertake
	}
	var conflicts []holdingOrderConflict
	sources := make(map[aman.Callsign]aman.AMANFlight, len(state.Flights))
	for _, flight := range state.Flights {
		sources[flight.Callsign] = flight
	}
	for i := range input.Flights {
		later := &input.Flights[i]
		if deferred[later.Callsign] || scope != nil && !scope.movable[later.Callsign] {
			continue
		}
		source := sources[later.Callsign]
		laterSlot, ok := entries[later.Callsign]
		rebuiltTMA := !later.ExitedTMA && later.FreezeReason == aman.FreezeTMA && later.CapturedSlot != nil &&
			later.CapturedSlot.Reason == string(sequence.ReasonRebuildTMA)
		if !ok || later.PreserveTMASlot || rebuiltTMA || later.HoldingQueueTime == nil || later.HoldingTransit <= 0 ||
			source.FreezeReason == aman.FreezeManual || later.ManualOrder != nil || retainedTimingUnavailable(source) ||
			source.ApproachRelease != nil && (source.ApproachRelease.ReleasedAt != nil || !source.ApproachRelease.ReleaseAt.After(now)) {
			continue
		}
		for j, older := range input.Flights {
			olderSlot, ok := entries[older.Callsign]
			if !ok || older.HoldingQueueTime == nil || older.HoldingTransit <= 0 ||
				(!sequence.HoldingPrecedes(older, *later)) {
				continue
			}
			if precedence[older.Callsign][later.Callsign] {
				continue
			}
			// A live queue also contains inbound forecasts. A change in the
			// predicted order at the fix is advisory until there is evidence
			// of entry or a release commitment. Keep the published slot and
			// let checkHoldingPlanOrder report the conflicting EATs.
			if later.CurrentSlot != nil && older.HoldingQueueID == later.HoldingQueueID &&
				older.ActiveHoldingSince == nil && older.HoldingStackRank == nil && older.ReleaseRank == nil &&
				sources[older.Callsign].ApproachRelease == nil {
				continue
			}
			// Match the sequence engine's overtake policy: independent holds
			// may fill runway gaps even when their transit requires an earlier EAT.
			if older.RunwayGroupID == later.RunwayGroupID && older.HoldingQueueID != later.HoldingQueueID &&
				allowCrossFeederOvertake[later.RunwayGroupID] {
				continue
			}
			olderReleaseAt := candidateHoldingRelease(older, olderSlot, sources[older.Callsign])
			laterReleaseAt := candidateHoldingRelease(*later, laterSlot, source)
			olderRelease := olderReleaseAt.UTC().Truncate(time.Minute)
			laterRelease := laterReleaseAt.UTC().Truncate(time.Minute)
			if laterRelease.After(olderRelease) || older.HoldingQueueID != later.HoldingQueueID && !laterRelease.Before(olderRelease) {
				continue
			}
			minimum := olderRelease.Add(time.Minute + later.HoldingTransit)
			if older.HoldingQueueID != later.HoldingQueueID {
				minimum = olderReleaseAt.Add(later.HoldingTransit)
			}
			if scope == nil && laterRelease.Before(olderRelease) && pendingLowerHoldingLevel(input, older, *later, sources[older.Callsign], source, now) {
				continue
			}
			conflicts = append(conflicts, holdingOrderConflict{j, i, minimum, laterRelease})
		}
	}
	return conflicts
}

func candidateHoldingRelease(flight sequence.Flight, slot sequence.CandidateEntry, source aman.AMANFlight) time.Time {
	// The approach buffer may already have accepted a release independently of
	// the landing slot. Order checks must use that EAT while the slot is fixed.
	if source.ApproachRelease != nil && source.Slot != nil && source.Slot.RunwayGroupID == slot.RunwayGroupID && source.Slot.Time.Equal(slot.Time) {
		return source.ApproachRelease.ReleaseAt
	}
	return slot.Time.Add(-flight.HoldingTransit)
}

func setProtectedSpacingWarnings(groups []aman.RunwayGroupPolicy, warnings []sequence.Warning, runways map[aman.RunwayGroupID]bool) []sequence.Warning {
	byGroup := make(map[aman.RunwayGroupID][]aman.RunwayGroupSequenceWarning)
	var exposed []sequence.Warning
	for _, warning := range warnings {
		if warning.RelatedCallsign == nil || warning.Spacing == nil ||
			(warning.Code != sequence.WarningProtectedSameSTAR && warning.Code != sequence.WarningProtectedSpacing && warning.Code != sequence.WarningExposedTMASpacing) {
			continue
		}
		byGroup[warning.RunwayGroupID] = append(byGroup[warning.RunwayGroupID], aman.RunwayGroupSequenceWarning{
			Code: string(warning.Code), Callsign: warning.Callsign,
			RelatedCallsign: *warning.RelatedCallsign, STARFamily: warning.STARFamily,
			ActualSpacing: warning.Spacing.Actual, RequiredSpacing: max(warning.Spacing.Rate, warning.Spacing.Wake, warning.Spacing.SameSTAR),
		})
		if warning.Code == sequence.WarningExposedTMASpacing && (runways == nil || runways[warning.RunwayGroupID]) {
			index := runwayGroupIndex(groups, warning.RunwayGroupID)
			if index >= 0 && !slices.ContainsFunc(groups[index].SequenceWarnings, func(previous aman.RunwayGroupSequenceWarning) bool {
				return previous.Code == aman.ExposedTMASpacingWarningCode && previous.Callsign == warning.Callsign && previous.RelatedCallsign == *warning.RelatedCallsign
			}) {
				exposed = append(exposed, warning)
			}
		}
	}
	for index := range groups {
		if runways == nil || runways[groups[index].ID] {
			groups[index].SequenceWarnings = byGroup[groups[index].ID]
		}
	}
	return exposed
}

func vacancyPromotionAuditRecords(state aman.AirportState, promotions sequenceChanges, recordedAt time.Time) []aman.AuditRecord {
	records := make([]aman.AuditRecord, 0, len(promotions.Promotions))
	for _, entry := range vacancyPromotionAuditEntries(promotions) {
		records = append(records, aman.AuditRecord{
			Airport: state.Airport, Revision: state.Revision, Category: entry.Category,
			Payload: entry.Payload, RecordedAt: recordedAt,
		})
	}
	return records
}

func vacancyPromotionAuditEntries(promotions sequenceChanges) []sequence.AuditEntry {
	entries := make([]sequence.AuditEntry, 0, len(promotions.Promotions))
	for _, promotion := range promotions.Promotions {
		payload, err := json.Marshal(map[string]any{
			"action": "queue_promotion", "callsign": promotion.Callsign,
			"from_sequence": promotion.From.Sequence, "from_time": promotion.From.Time,
			"to_sequence": promotion.To.Sequence, "to_time": promotion.To.Time,
			"runway_group_id": promotion.To.RunwayGroupID,
		})
		if err == nil {
			entries = append(entries, sequence.AuditEntry{Category: "aman.queue_promotion", Payload: payload})
		}
	}
	for _, operation := range promotions.Operations {
		payload, _ := json.Marshal(map[string]any{"callsign": operation.Callsign, "operation": operation.Kind})
		entries = append(entries, sequence.AuditEntry{Category: "aman.sequence_operation", Payload: payload})
	}
	for _, conflict := range promotions.ExposedTMASpacing {
		payload, _ := json.Marshal(map[string]any{
			"callsign": conflict.Callsign, "leading_callsign": conflict.RelatedCallsign,
			"runway_group_id": conflict.RunwayGroupID, "spacing": conflict.Spacing,
		})
		entries = append(entries, sequence.AuditEntry{Category: "aman.tma_spacing_exposed", Payload: payload})
	}
	if len(promotions.STAROrder) > 0 {
		if payload, err := json.Marshal(map[string]any{"pairs": promotions.STAROrder}); err == nil {
			entries = append(entries, sequence.AuditEntry{Category: "aman.star_order_evaluated", Payload: payload})
		}
	}
	if len(promotions.Spacing) > 0 {
		payload, _ := json.Marshal(map[string]any{"previous": promotions.PreviousSpacing, "current": promotions.Spacing})
		entries = append(entries, sequence.AuditEntry{Category: "aman.spacing_evaluated", Payload: payload})
	}
	return entries
}

func (s *Service) refreshHoldingPlans(state *aman.AirportState) {
	at := s.holdingPlanTime(*state)
	s.prepareApproachCommitments(state, at)
	s.refreshHoldingPlanTimings(state)
	s.refreshHoldingAdmissions(state, at)
}

func (s *Service) holdingPlanTime(state aman.AirportState) time.Time {
	if s.deps.Now != nil {
		return s.deps.Now().UTC()
	}
	return state.GeneratedAt
}

// Recalculate slot-derived holding timings without reserving approach capacity.
func (s *Service) refreshHoldingPlanTimings(state *aman.AirportState) {
	for index := range state.Flights {
		flight := &state.Flights[index]
		if activeHoldingReleaseBasis(*flight) == nil {
			flight.HoldingReleaseBasis = nil
		}
		if flight.Prediction == nil {
			clearInactiveHoldingFeederETA(flight)
			continue
		}
		prediction := *flight.Prediction
		if flight.Expedited {
			prediction.HoldingPlan, prediction.HoldingPlanBlockedBy = nil, nil
			updateHoldingFeederTiming(state.Authoritative, flight, prediction, s.deps.Terminal)
			flight.Prediction = &prediction
			continue
		}
		if flight.Slot != nil && retainedTimingUnavailable(*flight) {
			// Keep the last accepted EAT/feeder clock during a data outage.
			// A clearance withdrawal still ends the old ordering conflict.
			if blocker := prediction.HoldingPlanBlockedBy; blocker != nil {
				i := flightIndex(state.Flights, *blocker)
				if !flight.OnHoldingList(state.Airport) || i < 0 || !state.Flights[i].OnHoldingList(state.Airport) {
					prediction.HoldingPlanBlockedBy = nil
					flight.Prediction = &prediction
				}
			}
			continue
		}
		prediction.HoldingPlanBlockedBy = nil
		prediction.HoldingPlan = holdingPlanForFlight(*flight, prediction)
		updateHoldingFeederTiming(state.Authoritative, flight, prediction, s.deps.Terminal)
		flight.Prediction = &prediction
	}
	s.checkHoldingPlanOrder(state, false)
}

func (s *Service) refreshHoldingAdmissions(state *aman.AirportState, at time.Time) []release.WakeConflict {
	if !at.IsZero() {
		conflicts := s.refreshApproachReleases(state, at)
		// Report conflicts against the accepted release times too. Release
		// order is advisory for publication: it must never erase an EAT.
		s.checkHoldingPlanOrder(state, true)
		return conflicts
	}
	return nil
}

func (s *Service) checkHoldingPlanOrder(state *aman.AirportState, rebuiltOnly bool) {
	manualGroups := manualHoldingGroups(*state)
	indices := make([]int, 0, len(state.Flights))
	for i := range state.Flights {
		flight := state.Flights[i]
		if holdingQueueTime(flight, state.Airport) != nil {
			indices = append(indices, i)
		}
	}
	sort.Slice(indices, func(a, b int) bool {
		left, right := holdingQueueTime(state.Flights[indices[a]], state.Airport), holdingQueueTime(state.Flights[indices[b]], state.Airport)
		if !left.Equal(*right) {
			return left.Before(*right)
		}
		return state.Flights[indices[a]].Callsign < state.Flights[indices[b]].Callsign
	})
	for _, i := range indices {
		later := &state.Flights[i]
		laterEntry := holdingQueueTime(*later, state.Airport)
		if later.Prediction == nil || later.Prediction.HoldingPlan == nil || retainedTimingUnavailable(*later) {
			continue
		}
		release := holdingPlanOrderTime(*later)
		for _, j := range indices {
			if i == j {
				continue
			}
			older := &state.Flights[j]
			olderEntry := holdingQueueTime(*older, state.Airport)
			precedes, rebuilt := aman.RebuiltHoldingPrecedes(*older, *later)
			if group := manualGroups[older.Callsign]; !rebuilt && group != "" && group == manualGroups[later.Callsign] {
				precedes, rebuilt = older.Slot.Sequence < later.Slot.Sequence, true
			}
			if rebuiltOnly && !rebuilt {
				continue
			}
			if rebuilt && !precedes || !rebuilt && (olderEntry == nil || holdingQueueID(*older) != holdingQueueID(*later) || !olderEntry.Before(*laterEntry)) {
				continue
			}
			if older.Prediction != nil && older.Prediction.HoldingPlan != nil {
				olderRelease := holdingPlanOrderTime(*older)
				if olderRelease.Truncate(time.Minute).Before(release.Truncate(time.Minute)) ||
					rebuilt && holdingQueueID(*older) != holdingQueueID(*later) && !olderRelease.After(release) {
					continue
				}
			}
			// Keep the calculated release visible even when committed slots
			// conflict with the preferred holding order. Report the conflict
			// separately; one aircraft must not erase the queue's EATs.
			prediction := *later.Prediction
			blocker := older.Callsign
			prediction.HoldingPlanBlockedBy = &blocker
			later.Prediction = &prediction
			break
		}
	}
}

func holdingPlanOrderTime(flight aman.AMANFlight) time.Time {
	if r := flight.ApproachRelease; r != nil && r.HoldingID == stringValue(flight.SelectedHolding) {
		return r.ReleaseAt
	}
	return flight.Prediction.HoldingPlan.ApproachReleaseTime
}

func holdingToFeederTransit(flight aman.AMANFlight, prediction aman.Prediction, config terminal.Configuration) *time.Duration {
	if prediction.ConfigVersion != config.ConfigVersion {
		return nil
	}
	if transit := configuredHoldingToFeederTransit(flight, prediction.ConfigVersion, config); transit != nil {
		return transit
	}
	if basis := activeHoldingReleaseBasis(flight); basis != nil && basis.FeederTransit != nil && basis.FeederFix == stringValue(flight.SelectedFeederFix) {
		return basis.FeederTransit
	}
	return prediction.HoldingToFeederTransit
}

func updateHoldingFeederTiming(authoritative bool, flight *aman.AMANFlight, prediction aman.Prediction, config terminal.Configuration) {
	var transit *time.Duration
	if prediction.HoldingPlan != nil {
		transit = holdingToFeederTransit(*flight, prediction, config)
	}
	applyHoldingFeederTiming(authoritative, flight, prediction.HoldingPlan, transit)
}

// Populate the newly built holding plan in all modes. Only an authoritative
// plan can replace the route estimate used by the flight lifecycle.
func applyHoldingFeederTiming(authoritative bool, flight *aman.AMANFlight, plan *aman.HoldingPlan, transit *time.Duration) {
	derived := flight.DerivedFeederETA
	if derived == nil && (flight.FeederETA == nil || flight.FeederETA.Source != aman.FeederETASourceManual) {
		derived = flight.FeederETA
	}
	if derived != nil && derived.Passed {
		applyDerivedFeederETA(flight, derived)
		return
	}
	if plan != nil && transit != nil {
		eta := plan.ApproachReleaseTime.Add(*transit)
		plan.FeederEAT = &eta
	}
	if authoritative && plan != nil {
		derived = nil
		if plan.FeederEAT != nil {
			derived = &aman.FeederETAState{ETA: plan.FeederEAT, Source: aman.FeederETASourceHolding}
		}
	} else if derived != nil && derived.Source == aman.FeederETASourceHolding {
		derived = nil
	}
	applyDerivedFeederETA(flight, derived)
}

func clearInactiveHoldingFeederETA(flight *aman.AMANFlight) {
	if flight.DerivedFeederETA != nil && flight.DerivedFeederETA.Source == aman.FeederETASourceHolding {
		applyDerivedFeederETA(flight, nil)
	} else if flight.DerivedFeederETA == nil && flight.FeederETA != nil && flight.FeederETA.Source == aman.FeederETASourceHolding {
		applyDerivedFeederETA(flight, nil)
	}
}

func applyDerivedFeederETA(flight *aman.AMANFlight, derived *aman.FeederETAState) {
	flight.DerivedFeederETA = cloneFeederETA(derived)
	if flight.FeederETA == nil || flight.FeederETA.Source != aman.FeederETASourceManual {
		flight.FeederETA = cloneFeederETA(derived)
	}
}

func cloneFeederETA(value *aman.FeederETAState) *aman.FeederETAState {
	if value == nil {
		return nil
	}
	copy := *value
	if value.ETA != nil {
		eta := *value.ETA
		copy.ETA = &eta
	}
	return &copy
}

func configuredHoldingToFeederTransit(flight aman.AMANFlight, predictionConfigVersion string, config terminal.Configuration) *time.Duration {
	if predictionConfigVersion == "" || predictionConfigVersion != config.ConfigVersion || flight.SelectedRunwayGroup == nil {
		return nil
	}
	family := flight.STARFamilyIdentity()
	if family == "" || flight.SelectedFeederFix == nil || flight.SelectedHolding == nil {
		return nil
	}
	for _, path := range config.Paths {
		pathFamily := string(path.STARFamily)
		if pathFamily == "" {
			pathFamily = string(path.Feeder)
		}
		configuredFeederFix := path.FeederFix
		for _, alias := range config.FixAliases {
			if configuredFeederFix == alias.Alias {
				configuredFeederFix = alias.Canonical
				break
			}
		}
		if pathFamily != family || path.RunwayGroup != *flight.SelectedRunwayGroup ||
			string(configuredFeederFix) != *flight.SelectedFeederFix || string(path.SelectedHolding) != *flight.SelectedHolding {
			continue
		}
		if path.HoldingToFeederSeconds == nil {
			return nil
		}
		duration := time.Duration(*path.HoldingToFeederSeconds) * time.Second
		return &duration
	}
	return nil
}

func holdingPlan(prediction aman.Prediction, slot *aman.Slot) *aman.HoldingPlan {
	if !prediction.Publishable || slot == nil || prediction.HoldingFixETA == nil || !slot.Time.After(prediction.RawTETA) {
		return nil
	}
	postHoldingTransit := prediction.RawTETA.Sub(*prediction.HoldingFixETA)
	if postHoldingTransit <= 0 {
		return nil
	}
	release := slot.Time.Add(-postHoldingTransit)
	if !release.After(*prediction.HoldingFixETA) {
		return nil
	}
	return &aman.HoldingPlan{
		HoldingEntryTime:        *prediction.HoldingFixETA,
		ApproachReleaseTime:     release,
		ExpectedHoldingDuration: release.Sub(*prediction.HoldingFixETA),
		PostHoldingTransit:      postHoldingTransit,
	}
}

func (s *Service) sequenceInput(state aman.AirportState) sequence.Input {
	return sequenceInputWithAircraft(state, s.deps.Terminal, s.deps.AircraftEngines)
}

// sequenceInput is retained for package tests that do not need the optional
// TopSky aircraft classification source.
func sequenceInput(state aman.AirportState, config terminal.Configuration) sequence.Input {
	return sequenceInputWithAircraft(state, config, nil)
}

func sequenceInputWithAircraft(state aman.AirportState, config terminal.Configuration, _ AircraftEngineReference) sequence.Input {
	input := sequence.Input{Revision: state.Revision, STARFamilyPolicies: sequenceSTARFamilyPolicies(config.STARFamilyPolicies)}
	configured := map[aman.RunwayGroupID]terminal.RunwayGroup{}
	for _, group := range config.RunwayGroups {
		configured[group.ID] = group
	}
	reportedTMA := make(map[aman.RunwayGroupID]map[aman.Callsign]aman.Callsign)
	for _, group := range state.RunwayGroups {
		rates := sequenceRates(group)
		if len(rates) == 0 {
			continue
		}
		policy := sequence.Policy{
			ContinuousSpacing:        true,
			AllowCrossFeederOvertake: config.ApproachRelease != nil && config.ApproachRelease.Enabled,
			RunwayGroupID:            group.ID, Rates: rates, Gaps: sequenceGaps(group.Gaps, group.CapacityReservations), Closures: append([]aman.RunwayClosure(nil), group.Closures...),
			EarlyTolerance: 30 * time.Second, SeparationRules: sequence.SeparationRules(state.WakeSpacing()), UnknownSeparation: 3 * time.Minute,
		}
		if spacing := group.SameSTARSpacing; spacing != nil {
			policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: spacing.Enabled, ActivationRatePerHour: spacing.ActivationRatePerHour, MinimumEmptySlots: spacing.MinimumEmptySlots}
		} else if spacing := configured[group.ID].SameSTARSpacing; spacing != nil {
			policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: spacing.Enabled, ActivationRatePerHour: spacing.ActivationRatePerHour, MinimumEmptySlots: spacing.MinimumEmptySlots}
		}
		input.Policies = append(input.Policies, policy)
		for _, warning := range group.SequenceWarnings {
			if warning.Code == aman.ExposedTMASpacingWarningCode {
				if reportedTMA[group.ID] == nil {
					reportedTMA[group.ID] = make(map[aman.Callsign]aman.Callsign)
				}
				reportedTMA[group.ID][warning.Callsign] = warning.RelatedCallsign
			}
		}
	}
	for _, flight := range state.Flights {
		if !sequenceEligible(flight) {
			continue
		}
		wakeCategory := ""
		if flight.LatestObservation != nil {
			wakeCategory = strings.ToUpper(stringValue(flight.LatestObservation.WakeCategory))
		}
		operational := flight.Slot
		var teta time.Time
		if operational != nil {
			teta = operational.Time
		}
		if flight.Prediction != nil && !flight.Prediction.OperationalTETA.IsZero() {
			teta = flight.Prediction.OperationalTETA
		}
		var containment aman.TMAContainment
		exitedTMA := false
		if flight.TMAEntry != nil {
			containment = flight.TMAEntry.LastContainment
			exitedTMA = containment == aman.TMAOutside && (flight.TMAEntry.HasBeenInside || flight.TMAEntry.FreezeTriggered || flight.FreezeReason == aman.FreezeTMA)
		}
		listed := flight.OnHoldingList(state.Airport)
		protectedHold := flight.HoldingListSlotProtected(state.Airport)
		input.Flights = append(input.Flights, sequence.Flight{
			Callsign: flight.Callsign, RunwayGroupID: *flight.SelectedRunwayGroup, State: flight.State, OperationalTETA: teta,
			DemandArrivalAt:    aman.SequenceDemandArrivalAt(flight),
			PromotionNotBefore: promotionNotBefore(flight),
			UsePhysicalTimeForGaps: flight.DataStatus == aman.DataFresh && !retainedTimingUnavailable(flight) &&
				!groundplanning.IsGround(flight) && (containment != aman.TMAInside || activeHoldingSince(flight) != nil) && flight.ApproachRelease == nil &&
				flight.Prediction.OperationalReason != aman.OperationalReasonManualOverride &&
				(flight.PredictionFilter == nil || !flight.PredictionFilter.Unreliable),
			WakeCategory: sequence.WakeCategory(wakeCategory), STARFamily: flight.STARFamilyIdentity(),
			SelectedSTARFamily: explicitSTARFamily(flight.SelectedSTARFamily),
			STARProgress:       sequenceSTARProgress(flight),
			ManualOrder:        flight.ManualOrder,
			ManualPosition:     flight.ManualPosition,
			FreezeReason:       flight.FreezeReason, FrozenAt: flight.FrozenAt, FrozenOperationalTETA: flight.FrozenOperationalTETA,
			CapturedSlot: flight.FrozenSlot, CurrentSlot: flight.Slot,
			TMAContainment: containment, ExitedTMA: exitedTMA,
			ReportedTMASpacingLeader: reportedTMA[*flight.SelectedRunwayGroup][flight.Callsign],
			ProtectCurrentSlot: flight.Slot != nil && flight.FreezeReason == aman.FreezeNone &&
				(flight.State == aman.StateStable || protectedHold || retainedTimingUnavailable(flight)),
			HoldingSlotProtected: protectedHold,
		})
		pending := &input.Flights[len(input.Flights)-1]
		if manualETASlotPending(flight) {
			// A manual ETA freezes an operational prediction first. Allocate
			// its legal grid slot once, then capture that slot for the freeze.
			pending.FreezeReason, pending.FrozenAt, pending.FrozenOperationalTETA = aman.FreezeNone, nil, nil
			pending.ProtectCurrentSlot = false
		}
		// Ordinary arrivals may yield an automatic slot without joining a
		// holding queue. A new position after cancellation is not a new clearance.
		if listed {
			pending.HoldingPriorityExchange = holdingPriorityExchangeEligible(flight)
			pending.HoldingStackID, pending.HoldingAltitudeFeet = holdingStackID(flight), holdingStackAltitude(flight)
			pending.HoldingQueueID, pending.HoldingQueueTime = holdingQueueID(flight), holdingQueueTime(flight, state.Airport)
			pending.HoldingTransit = holdingTransit(flight)
			pending.ActiveHoldingSince, pending.ArrivalQueueTime = activeHoldingSince(flight), arrivalQueueTime(flight)
			pending.ReleaseRank = holdingReleaseRank(flight)
			if order := aman.ActiveHoldingStackReleaseOrder(flight); order != nil {
				pending.HoldingStackID = aman.ActiveHoldingEpisode(flight).HoldingID
				pending.HoldingStackRank = &order.Rank
				if release := flight.ApproachRelease; release != nil {
					pending.HoldingReleaseAt = &release.ReleaseAt
				}
			}
		} else {
			pending.HoldingPriorityExchange = pending.UsePhysicalTimeForGaps && !exitedTMA &&
				flight.HoldingClearanceCanceledAt == nil && activeHoldingSince(flight) == nil &&
				(flight.SelectedHolding == nil || flight.Prediction.HoldingFixETA != nil)
		}
		if !retainedTimingUnavailable(flight) && !protectedHold && flight.Prediction.OperationalReason != aman.OperationalReasonManualOverride {
			if earliest := promotionNotBefore(flight); earliest != nil {
				lower := earliest.Add(-aman.MaxScheduledGain)
				// Insert behind uses physical readiness. With a basic estimate,
				// applying the automatic gain allowance on refresh can take the
				// slot back before that bound and erase the new release plan.
				if pos := flight.ManualPosition; flight.Prediction.Basis == aman.PredictionBasisFallback && pos != nil && pos.Inserted && pos.AfterCallsign != "" {
					if i := flightIndex(state.Flights, pos.AfterCallsign); i >= 0 {
						anchor := state.Flights[i]
						if sequenceEligible(anchor) && anchor.Slot != nil && anchor.Slot.RunwayGroupID == pending.RunwayGroupID {
							lower = *earliest
						}
					}
				}
				pending.SlotNotBefore = &lower
			}
		}
	}
	return input
}

func promotionNotBefore(flight aman.AMANFlight) *time.Time {
	if flight.Prediction == nil || flight.Prediction.RawTETA.IsZero() {
		return nil
	}
	earliest := flight.Prediction.RawTETA
	if basis := activeHoldingReleaseBasis(flight); basis != nil {
		// A held aircraft can be released from the fix now. Its next lap's
		// predicted return to the fix must not prevent a real vacancy promotion.
		earliest = flight.Prediction.GeneratedAt
		if basis.HoldingEntryTime.After(earliest) {
			earliest = basis.HoldingEntryTime
		}
		earliest = earliest.Add(basis.PostHoldingTransit)
	}
	if flight.HoldingClearance != nil && flight.HoldingClearance.HoldType == aman.HoldingClearanceEnroute &&
		flight.HoldingStack != nil && flight.HoldingStack.Confirmed {
		// The release/EAT plan needs positive holding time. A slot exactly at the
		// free-flight ETA would remove the plan without replacing the old EAT.
		earliest = earliest.Add(time.Nanosecond)
	}
	return &earliest
}

func sequenceEligible(flight aman.AMANFlight) bool {
	return flight.SequenceDisposition.Participates() &&
		(!isPreliminaryPrediction(flight.Prediction) || flight.FreezeReason == aman.FreezeManual) &&
		flight.SelectedRunwayGroup != nil &&
		flight.State != aman.StatePlanned &&
		flight.State != aman.StateLanded &&
		flight.State != aman.StateRemoved &&
		(flight.Slot != nil || flight.Prediction != nil && (flight.Prediction.Publishable || flight.FreezeReason != aman.FreezeNone)) &&
		(flight.FreezeReason != aman.FreezeTMA || flight.Slot != nil)
}

func retainedTimingUnavailable(flight aman.AMANFlight) bool {
	return flight.RetainedTimingUnavailable()
}

func holdingSlotProtected(flight aman.AMANFlight) bool {
	return !isPreliminaryPrediction(flight.Prediction) && flight.Slot != nil && (holdingStackID(flight) != "" || aman.ActiveHoldingEpisode(flight) != nil ||
		flight.HoldingClearance != nil && flight.HoldingClearance.HoldType == aman.HoldingClearanceEnroute && strings.TrimSpace(flight.HoldingClearance.Hold) != "")
}

func holdingPriorityExchangeEligible(flight aman.AMANFlight) bool {
	return flight.DataStatus == aman.DataFresh && !retainedTimingUnavailable(flight) && !isPreliminaryPrediction(flight.Prediction) &&
		flight.Prediction.HoldingFixETA != nil && flight.Prediction.OperationalReason != aman.OperationalReasonManualOverride &&
		flight.FreezeReason == aman.FreezeNone && flight.ManualOrder == nil && flight.ApproachRelease == nil &&
		(flight.TMAEntry == nil || flight.TMAEntry.LastContainment != aman.TMAInside || activeHoldingSince(flight) != nil)
}

func manualETASlotPending(flight aman.AMANFlight) bool {
	return flight.FreezeReason == aman.FreezeManual && flight.FrozenSlot == nil && flight.Prediction != nil &&
		flight.Prediction.OperationalReason == aman.OperationalReasonManualOverride
}

func runwayAssignmentProtected(flight aman.AMANFlight) bool {
	return flight.State == aman.StateStable || flight.FreezeReason != aman.FreezeNone || flight.ManualOrder != nil || flight.ManualPosition != nil ||
		holdingSlotProtected(flight) || flight.Slot != nil && retainedTimingUnavailable(flight)
}

func repairIneligibleSequencingState(state *aman.AirportState) {
	for index := range state.Flights {
		flight := &state.Flights[index]
		if !flight.SequenceDisposition.Participates() || flight.Slot == nil || sequenceEligible(*flight) {
			continue
		}
		// A temporarily ineligible active aircraft still owns its committed
		// reservation. Only a terminal lifecycle transition retires it.
		if flight.State == aman.StateLanded || flight.State == aman.StateRemoved {
			clearSequencingState(flight)
		}
	}
}

func sequenceGaps(persisted []aman.RunwayGap, reservations []aman.RunwayCapacityReservation) []sequence.Gap {
	gaps := make([]sequence.Gap, 0, len(persisted)+len(reservations))
	for _, gap := range persisted {
		gaps = append(gaps, sequence.Gap{Start: gap.Start, End: gap.End})
	}
	for _, reservation := range reservations {
		gaps = append(gaps, sequence.Gap{Start: reservation.Start, End: reservation.End})
	}
	sort.Slice(gaps, func(i, j int) bool { return gaps[i].Start.Before(gaps[j].Start) })
	merged := make([]sequence.Gap, 0, len(gaps))
	for _, gap := range gaps {
		if len(merged) == 0 || merged[len(merged)-1].End.Before(gap.Start) {
			merged = append(merged, gap)
		} else if gap.End.After(merged[len(merged)-1].End) {
			merged[len(merged)-1].End = gap.End
		}
	}
	return merged
}

func sequenceSTARFamilyPolicies(configured []terminal.STARFamilyPolicy) []sequence.STARFamilyPolicy {
	policies := make([]sequence.STARFamilyPolicy, len(configured))
	for index, policy := range configured {
		spacing := policy.SameSTARSpacing
		policies[index] = sequence.STARFamilyPolicy{
			STARFamily:            string(policy.STARFamily),
			HoldingSequencePolicy: policy.EffectiveHoldingSequencePolicy(),
			SameSTARSpacing: sequence.SameSTARSpacing{
				Enabled: spacing.Enabled, ActivationRatePerHour: spacing.ActivationRatePerHour,
				MinimumEmptySlots: spacing.MinimumEmptySlots,
			},
		}
	}
	sort.Slice(policies, func(i, j int) bool { return policies[i].STARFamily < policies[j].STARFamily })
	return policies
}

func explicitSTARFamily(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

const holdingConfirmationObservations = uint32(2)

func updateFlightHoldingStack(flight aman.AMANFlight, projection trajectory.Result, at time.Time) *aman.HoldingStackState {
	previous := flight.HoldingStack
	if previous != nil && flight.HoldingClearanceCanceledAt != nil &&
		!previous.CandidateObservedAt.After(*flight.HoldingClearanceCanceledAt) {
		previous = nil
	}
	next := updateHoldingStack(previous, projection.HoldingCandidate, at)
	if previous == nil || projection.SelectedHolding == nil ||
		previous.HoldingID != string(projection.SelectedHolding.ID) ||
		operationalHoldingClearanceFix(flight) != projection.SelectedHolding.Fix {
		return next
	}
	// A cleared racetrack can leave the proximity envelope on its outbound leg.
	// Keep the first observed queue admission until the clearance is canceled;
	// briefly leaving that envelope must not turn an older held flight into a
	// new arrival or erase the release plans of the aircraft behind it.
	if next == nil {
		copy := *previous
		if !copy.Confirmed {
			copy.ConsecutiveObservations = 0
		}
		return &copy
	}
	next.FirstObservedAt = previous.FirstObservedAt
	next.Confirmed = next.Confirmed || previous.Confirmed
	return next
}

func updateHoldingStack(previous *aman.HoldingStackState, candidate *trajectory.HoldingCandidate, at time.Time) *aman.HoldingStackState {
	if candidate == nil {
		return nil
	}
	id := string(candidate.HoldingID)
	if previous != nil && previous.HoldingID == id && !at.After(previous.CandidateObservedAt) {
		copy := *previous
		return &copy
	}
	next := aman.HoldingStackState{HoldingID: id, CandidateObservedAt: at, ConsecutiveObservations: 1}
	if previous != nil && previous.HoldingID == id && at.Sub(previous.CandidateObservedAt) <= 3*time.Minute {
		next.ConsecutiveObservations = previous.ConsecutiveObservations + 1
		next.FirstObservedAt = previous.FirstObservedAt
		if next.FirstObservedAt.IsZero() {
			// Older persisted observations did not retain the first detection.
			next.FirstObservedAt = previous.CandidateObservedAt
		}
	} else {
		next.FirstObservedAt = at
	}
	next.Confirmed = next.ConsecutiveObservations >= holdingConfirmationObservations
	return &next
}

func holdingStackID(flight aman.AMANFlight) string {
	if flight.HoldingStack == nil || !flight.HoldingStack.Confirmed || supersededHoldingEvidence(flight) {
		return ""
	}
	return flight.HoldingStack.HoldingID
}

func holdingQueueTime(flight aman.AMANFlight, airport string) *time.Time {
	if !flight.OnHoldingList(airport) || holdingQueueID(flight) == "" || supersededHoldingEvidence(flight) {
		return nil
	}
	if flight.HoldingStack != nil && flight.HoldingStack.HoldingID == *flight.SelectedHolding &&
		!flight.HoldingStack.FirstObservedAt.IsZero() {
		entered := flight.HoldingStack.FirstObservedAt
		return &entered
	}
	if flight.Prediction == nil || flight.Prediction.HoldingFixETA == nil {
		return nil
	}
	estimated := *flight.Prediction.HoldingFixETA
	if flight.Prediction.GeneratedAt.After(estimated) {
		estimated = flight.Prediction.GeneratedAt
	}
	return &estimated
}

// An explicit cancellation supersedes the old surveillance/trajectory evidence
// immediately, even when position updates stop. A later position can establish
// new physical holding evidence; a retained pre-cancellation forecast cannot.
func supersededHoldingEvidence(flight aman.AMANFlight) bool {
	canceledAt := flight.HoldingClearanceCanceledAt
	if canceledAt == nil {
		return false
	}
	if flight.Prediction == nil {
		return true
	}
	observed := flight.Prediction.InputObservedAt
	if observed.IsZero() {
		observed = flight.Prediction.GeneratedAt
	}
	return !observed.After(*canceledAt)
}

func holdingQueueID(flight aman.AMANFlight) string {
	if flight.SelectedHolding == nil {
		return ""
	}
	return *flight.SelectedHolding
}

func activeHoldingSince(flight aman.AMANFlight) *time.Time {
	return aman.ConfirmedActiveHoldingSince(flight)
}

func arrivalQueueTime(flight aman.AMANFlight) *time.Time {
	if entered := activeHoldingSince(flight); entered != nil {
		return entered
	}
	if flight.Prediction == nil || flight.Prediction.RawTETA.IsZero() {
		return nil
	}
	if flight.Prediction.HoldingFixETA != nil {
		return flight.Prediction.HoldingFixETA
	}
	return &flight.Prediction.RawTETA
}

func holdingTransit(flight aman.AMANFlight) time.Duration {
	if basis := activeHoldingReleaseBasis(flight); basis != nil {
		return basis.PostHoldingTransit
	}
	if flight.Prediction == nil || flight.Prediction.HoldingFixETA == nil {
		return 0
	}
	return max(0, flight.Prediction.RawTETA.Sub(*flight.Prediction.HoldingFixETA))
}

func holdingStackAltitude(flight aman.AMANFlight) *int {
	// Holding order uses the controller-confirmed CFL, not a possibly transient
	// surveillance level. DataStatus is the existing freshness authority shared
	// by the holding-clearance read model; stale/disconnected facts must not
	// influence sequencing.
	if holdingStackID(flight) == "" || flight.DataStatus != aman.DataFresh ||
		flight.HoldingClearance == nil || flight.HoldingClearance.ClearedAltitude == nil {
		return nil
	}
	altitude := int(*flight.HoldingClearance.ClearedAltitude)
	return &altitude
}

func sequenceRates(group aman.RunwayGroupPolicy) []sequence.RatePoint {
	if len(group.RateSchedule) > 0 {
		return slices.Clone(group.RateSchedule)
	}
	if group.ActiveRatePerHour == 0 || group.RateEffectiveAt == nil {
		return nil
	}
	return []sequence.RatePoint{{EffectiveAt: *group.RateEffectiveAt, ArrivalsPerHour: group.ActiveRatePerHour}}
}

func updateActiveRates(groups []aman.RunwayGroupPolicy, now time.Time) {
	for i := range groups {
		for _, rate := range groups[i].RateSchedule {
			if rate.EffectiveAt.After(now) {
				break
			}
			effective := rate.EffectiveAt
			groups[i].ActiveRatePerHour = rate.ArrivalsPerHour
			groups[i].RateEffectiveAt = &effective
		}
	}
}

func updateSelectedRunwayGroup(groups []aman.RunwayGroupPolicy, now time.Time) (aman.RunwayGroupID, bool) {
	if len(groups) == 0 {
		return "", false
	}
	selectedIndex := -1
	for index := range groups {
		if groups[index].Selected {
			selectedIndex = index
			break
		}
	}
	candidateIndex, candidatePoint := -1, aman.RunwayGroupSelectionPoint{}
	for index := range groups {
		for _, point := range groups[index].SelectionSchedule {
			if point.Source != aman.RunwayGroupSelectionSourceFMPCommand {
				continue
			}
			if point.EffectiveAt.After(now) {
				break
			}
			if candidateIndex < 0 || point.EffectiveAt.After(candidatePoint.EffectiveAt) ||
				(point.EffectiveAt.Equal(candidatePoint.EffectiveAt) && point.CommandRevision > candidatePoint.CommandRevision) {
				candidateIndex, candidatePoint = index, point
			}
		}
	}
	if candidateIndex < 0 {
		if selectedIndex >= 0 {
			return groups[selectedIndex].ID, false
		}
		candidateIndex = 0
	}
	changed := selectedIndex != candidateIndex
	for index := range groups {
		groups[index].Selected = index == candidateIndex
	}
	return groups[candidateIndex].ID, changed
}

// selectSessionRunwayGroup makes the airport session's selected arrival
// runway authoritative for AMAN. It deliberately does not infer a runway from
// surveillance or a STAR: the terminal configuration maps the session runway
// to its exact, one-runway AMAN group.
func (s *Service) selectSessionRunwayGroup(ctx context.Context, airport string, groups []aman.RunwayGroupPolicy) (aman.RunwayGroupID, bool, error) {
	runway, err := s.deps.Runways.ActiveArrivalRunway(ctx, airport)
	if err != nil {
		return "", false, fmt.Errorf("read active arrival runway: %w", err)
	}
	runway = strings.ToUpper(strings.TrimSpace(runway))
	if runway == "" {
		return "", false, fmt.Errorf("active session has no selected arrival runway")
	}
	requested := aman.RunwayGroupID(runway)
	selection := s.deps.Terminal.ResolveRunwayGroup(terminal.SelectionInput{SessionRunwayGroup: &requested})
	if selection.RunwayGroup == nil {
		return "", false, fmt.Errorf("active arrival runway %q is not enabled for AMAN", runway)
	}
	for index := range groups {
		if groups[index].ID != *selection.RunwayGroup {
			continue
		}
		changed := !groups[index].Selected
		for groupIndex := range groups {
			groups[groupIndex].Selected = groupIndex == index
		}
		return groups[index].ID, changed, nil
	}
	return "", false, fmt.Errorf("active arrival runway %q maps to unavailable AMAN group %q", runway, *selection.RunwayGroup)
}

func (s *Service) refreshGroundArrivalPlans(state *aman.AirportState, now time.Time) {
	releaseGroundReservationsAheadOfHolding(state)
	for index := range state.Flights {
		flight := &state.Flights[index]
		if !groundplanning.IsGround(*flight) || flight.Prediction == nil {
			continue
		}
		if flight.Prediction.DegradationReason != nil && *flight.Prediction.DegradationReason == groundplanning.CapacityUnavailableReason {
			prediction := *flight.Prediction
			prediction.Publishable, prediction.DegradationReason = true, nil
			flight.Prediction = &prediction
		}
		if flight.Prediction.OperationalReason == aman.OperationalReasonHoldingPriority {
			prediction := *flight.Prediction
			prediction.OperationalTETA, prediction.OperationalReason = prediction.RawTETA, aman.OperationalReasonPredicted
			flight.Prediction = &prediction
		}
	}
	plans := groundplanning.Plan(*state, s.sequenceInput(*state), now)
	for index := range state.Flights {
		flight := &state.Flights[index]
		if at, ok := plans[flight.Callsign]; ok && flight.Prediction != nil && flight.Prediction.Publishable {
			prediction := *flight.Prediction
			prediction.OperationalTETA, prediction.OperationalReason = at, aman.OperationalReasonHoldingPriority
			flight.Prediction = &prediction
		} else if floor := groundplanning.Floor(*state, *flight); !floor.IsZero() {
			if at, ok := groundplanning.ExpectedAt(*flight); ok && !at.After(floor) {
				markPredictionNonPublishable(flight, groundplanning.CapacityUnavailableReason)
			}
		}
	}
}

func releaseGroundReservationsAheadOfHolding(state *aman.AirportState) {
	// Ground reservations cannot keep earlier slots or pending manual ETAs
	// ahead of occupied holds. Airborne controller protections still apply.
	for index := range state.Flights {
		flight := &state.Flights[index]
		floor := groundplanning.Floor(*state, *flight)
		if floor.IsZero() {
			continue
		}
		at, timed := groundplanning.ExpectedAt(*flight)
		if flight.Slot != nil && !flight.Slot.Time.After(floor) ||
			flight.FreezeReason != aman.FreezeNone && timed && !at.After(floor) {
			clearSequencingState(flight)
			if flight.Prediction != nil && flight.Prediction.OperationalReason == aman.OperationalReasonManualOverride {
				prediction := *flight.Prediction
				prediction.OperationalTETA, prediction.OperationalReason = prediction.RawTETA, aman.OperationalReasonPredicted
				flight.Prediction = &prediction
			}
		}
	}
}

func offRouteFallbackReason(reasons []string) string {
	for _, reason := range reasons {
		if strings.HasPrefix(reason, "OFF_ROUTE_NEXT_WAYPOINT:") ||
			strings.HasPrefix(reason, "VECTORED_TO_LAST_DIRECT:") ||
			strings.HasPrefix(reason, "VECTORED_TO_NEXT_WAYPOINT:") {
			return strings.ToLower(reason)
		}
	}
	return ""
}

func operationalHoldingClearanceFix(flight aman.AMANFlight) navdata.FixID {
	if flight.HoldingClearance == nil || flight.HoldingClearance.HoldType != aman.HoldingClearanceEnroute {
		return ""
	}
	return navdata.FixID(flight.HoldingClearance.Hold)
}

func (s *Service) selectedGroup(flight aman.AMANFlight, groups []aman.RunwayGroupPolicy) (aman.RunwayGroupID, bool) {
	if flight.SelectedRunwayGroup != nil && runwayAssignmentProtected(flight) && containsRunwayGroup(groups, *flight.SelectedRunwayGroup) {
		return *flight.SelectedRunwayGroup, true
	}
	for _, group := range groups {
		if group.Selected {
			return group.ID, true
		}
	}
	if flight.SelectedRunwayGroup != nil {
		return *flight.SelectedRunwayGroup, true
	}
	if len(groups) > 0 {
		return groups[0].ID, true
	}
	if len(s.deps.Terminal.RunwayGroups) > 0 {
		return s.deps.Terminal.RunwayGroups[0].ID, true
	}
	return "", false
}

func runwayGroupsMatchTerminal(current []aman.RunwayGroupPolicy, configured []terminal.RunwayGroup) bool {
	if len(current) != len(configured) {
		return false
	}
	for index := range current {
		if current[index].ID != configured[index].ID {
			return false
		}
	}
	return true
}

func resetFlightsForRunwayConfiguration(state *aman.AirportState) {
	for index := range state.Flights {
		flight := &state.Flights[index]
		flight.SelectedRunwayGroup = nil
		flight.SelectedFeeder = nil
		flight.SelectedSTARFamily = nil
		flight.SelectedFeederFix = nil
		flight.FeederETA = nil
		flight.DerivedFeederETA = nil
		flight.SelectedHolding = nil
		flight.HoldingStack = nil
		flight.HoldingReleaseBasis = nil
		flight.ActiveRouteKey = nil
		flight.ActiveRouteDatasetID = nil
		flight.RouteProgress = nil
		clearFallbackPredictionProgress(flight)
		flight.RouteRecovery, flight.RouteRefreshAfter, flight.ActiveRouteQueryKey, flight.RouteRefreshQueryKey = nil, nil, "", ""
		clearSequencingState(flight)
	}
}

func containsRunwayGroup(groups []aman.RunwayGroupPolicy, want aman.RunwayGroupID) bool {
	return slices.ContainsFunc(groups, func(group aman.RunwayGroupPolicy) bool { return group.ID == want })
}

func applyBaseline(flight *aman.AMANFlight, observation aman.FlightObservation, now time.Time) {
	if observation.TakeoffDetected == nil || observation.PlannedTiming == nil || observation.PlannedTiming.EstimatedEnrouteTime == nil || flight.ArrivalBaseline != nil {
		return
	}
	if *observation.PlannedTiming.EstimatedEnrouteTime <= 0 {
		return
	}
	arrival := observation.TakeoffDetected.Add(*observation.PlannedTiming.EstimatedEnrouteTime)
	observed := now
	if observation.FlightPlan.ObservedAt != nil {
		observed = *observation.FlightPlan.ObservedAt
	}
	flight.ArrivalBaseline = &aman.BaselineState{
		ArrivalAt: arrival, AirborneSensedAt: *observation.TakeoffDetected, Source: aman.BaselineSourceAirborneFiledEET,
		Confidence: aman.ConfidenceMedium, FlightPlanRevision: observation.FlightPlan.Revision, FlightPlanObservedAt: observed,
		ModelVersion: "aman-baseline-v1", ConfigVersion: "aman-baseline-defaults-v1",
	}
}

func applyPreliminaryPrediction(flight *aman.AMANFlight, observation aman.FlightObservation, now time.Time) {
	if observation.PlannedTiming == nil || observation.PlannedTiming.EstimatedEnrouteTime == nil {
		return
	}
	if flight.Prediction != nil && (flight.Slot != nil || flight.Prediction.ModelVersion == modelVersion) {
		return
	}
	var arrival time.Time
	model := "aman-planned-eobt-exot-eet-v1"
	if observation.TakeoffDetected != nil {
		takeoff := *observation.TakeoffDetected
		if flight.ArrivalBaseline != nil {
			takeoff = flight.ArrivalBaseline.AirborneSensedAt
		}
		arrival = takeoff.Add(*observation.PlannedTiming.EstimatedEnrouteTime)
		model = "aman-airborne-takeoff-eet-v1"
	} else if observation.PlannedTiming.EstimatedOffBlockTime != nil {
		arrival = observation.PlannedTiming.EstimatedOffBlockTime.Add(predictor.DefaultEXOT).Add(*observation.PlannedTiming.EstimatedEnrouteTime)
	}
	if arrival.IsZero() || !arrival.After(now) {
		return
	}
	flight.Prediction = &aman.Prediction{
		RawTETA: arrival, OperationalTETA: arrival, OperationalReason: aman.OperationalReasonPredicted,
		GeneratedAt: now, InputObservedAt: now, Confidence: aman.ConfidenceMedium, Publishable: true,
		DatasetVersion: "flight-plan", GeometryDigest: "flight-plan", ModelVersion: model,
		ConfigVersion: policyVersion, Sources: []string{"vatsim"},
	}
}

func isPreliminaryPrediction(value *aman.Prediction) bool {
	return value.IsPreliminary()
}

func lifecycleState(config lifecycle.Config, flight aman.AMANFlight, teta, now time.Time) aman.FlightState {
	until := teta.Sub(now)
	switch flight.State {
	case aman.StateAirborne, aman.StateGoAround:
		if until <= config.UnstableHorizon {
			return aman.StateUnstable
		}
	case aman.StateUnstable:
		entered := flight.UpdatedAt
		if flight.Lifecycle != nil {
			entered = flight.Lifecycle.EnteredAt
		}
		if lifecycle.StableFeederEligible(flight.FeederETA, now, config.StableHorizon) && now.Sub(entered) >= config.MinimumUnstableDwell {
			return aman.StateStable
		}
	}
	return flight.State
}

func updateLifecycle(flight *aman.AMANFlight, previousState, state aman.FlightState, now time.Time) {
	reason := aman.LifecycleReasonInitial
	entered := now
	if flight.Lifecycle != nil {
		reason, entered = flight.Lifecycle.Reason, flight.Lifecycle.EnteredAt
	}
	if previousState != state {
		entered = now
	}
	switch state {
	case aman.StateAirborne:
		reason = aman.LifecycleReasonAirborneDetected
	case aman.StateUnstable:
		reason = aman.LifecycleReasonUnstableHorizon
	case aman.StateStable:
		reason = aman.LifecycleReasonStableHorizon
	}
	flight.State = state
	flight.Lifecycle = &aman.LifecycleState{EnteredAt: entered, Reason: reason, LastEventID: fmt.Sprintf("tick-%d", now.UnixNano()), LastEventFingerprint: modelVersion, LastEventAt: now}
}

func markMissing(flight *aman.AMANFlight, now time.Time) {
	flight.DataStatus = aman.DataDisconnected
	flight.QueueOffers = nil
	if flight.Lifecycle == nil {
		flight.Lifecycle = &aman.LifecycleState{EnteredAt: flight.UpdatedAt, Reason: aman.LifecycleReasonInitial, LastEventID: "missing", LastEventFingerprint: modelVersion, LastEventAt: now}
	}
	if flight.Lifecycle.Absence == nil {
		flight.Lifecycle.Absence = &aman.AbsenceState{MissingSince: now}
	}
	// Use the original disappearance instant, including for persisted timers
	// that previously paused indefinitely for protected slots. Repeated ticks
	// and process restarts cannot extend the five-minute grace period.
	due := flight.Lifecycle.Absence.MissingSince.Add(lifecycle.DefaultConfig().RemovalTimeout)
	flight.Lifecycle.Absence.RemovalDueAt = &due
	flight.Lifecycle.Absence.Remaining = 0
	flight.Lifecycle.ReconciliationPending = false
	if !now.Before(due) {
		flight.State = aman.StateRemoved
		clearSequencingState(flight)
		invalidateLiveGoAroundEpisode(flight)
		expireActiveRouteFact(flight)
		flight.Lifecycle.Reason = aman.LifecycleReasonSourceDisappearance
		flight.Lifecycle.EnteredAt = now
	}
	flight.Lifecycle.LastEventAt = now
	flight.UpdatedAt = now
}

func clearAbsence(value *aman.LifecycleState) *aman.LifecycleState {
	if value == nil {
		return nil
	}
	copy := *value
	copy.Absence = nil
	copy.ReconciliationPending = false
	return &copy
}

func applyUnavailablePrediction(flight aman.AMANFlight, observation aman.FlightObservation, now time.Time, cause error) aman.AMANFlight {
	copy := observation
	flight.LatestObservation, flight.DataStatus, flight.UpdatedAt = &copy, observation.SourceStatus, now
	markPredictionNonPublishable(&flight, cause.Error())
	return flight
}

func missingEssentialReason(observation aman.FlightObservation) string {
	missing := make([]string, 0, 3)
	if observation.Surveillance == nil {
		missing = append(missing, "surveillance")
	} else {
		if observation.Surveillance.GroundspeedKnots == nil {
			missing = append(missing, "groundspeed")
		}
		if observation.Surveillance.AltitudeFeet == nil {
			missing = append(missing, "altitude")
		}
	}
	if observation.FiledRoute == nil {
		missing = append(missing, "filed_route")
	}
	return "missing_essential_data:" + strings.Join(missing, ",")
}

func unavailablePredictionReason(observation aman.FlightObservation, detail string) string {
	if category(observation.WakeCategory) == predictor.CategoryLight {
		return wtcLightRETAMissingReason + ":" + detail
	}
	return detail
}

func surveillanceRETASource(observation aman.FlightObservation) string {
	if observation.UsesEuroScopeSurveillance() {
		return "euroscope:surveillance-groundspeed"
	}
	return "vatsim:surveillance-groundspeed"
}

const (
	groundedMaximumAltitudeFeet     = 1000
	groundedMaximumGroundspeedKnots = 50.0
)

func groundedSurveillance(surveillance *aman.SurveillanceFact) bool {
	return surveillance != nil && surveillance.AltitudeFeet != nil && surveillance.GroundspeedKnots != nil &&
		*surveillance.AltitudeFeet < groundedMaximumAltitudeFeet && *surveillance.GroundspeedKnots <= groundedMaximumGroundspeedKnots
}

func takeoffAfterGroundReport(takeoff *time.Time, observation aman.FlightObservation) *time.Time {
	// Reset provider history as well as the flight aggregate. Otherwise a
	// later strip/position merge can reinstall a previous flight's takeoff.
	if takeoff != nil && groundedSurveillance(observation.Surveillance) && hasFreshLandedRadar(observation, observation.ReconciledAt) &&
		!takeoff.After(*observation.Surveillance.ObservedAt) {
		return nil
	}
	return takeoff
}

func canRecoverLandedFlight(flight aman.AMANFlight, observation aman.FlightObservation, now time.Time) bool {
	if flight.State != aman.StateLanded || !aman.HasFreshArrivalSurveillance(&observation, now) {
		return false
	}
	surveillance := observation.Surveillance
	if *surveillance.AltitudeFeet < groundedMaximumAltitudeFeet || *surveillance.GroundspeedKnots <= groundedMaximumGroundspeedKnots {
		return false
	}
	return surveillance.ObservedAt.After(landedRecoveryWatermark(flight))
}

// Ground reports can advance the watermark too, including zero groundspeed.
func hasFreshLandedRadar(observation aman.FlightObservation, now time.Time) bool {
	position := observation.Surveillance
	if observation.Missing || observation.SourceStatus != aman.DataFresh || position == nil || position.ObservedAt == nil ||
		position.ObservedAt.After(now) || now.Sub(*position.ObservedAt) > aman.ArrivalSurveillanceFreshness ||
		position.AltitudeFeet == nil || position.GroundspeedKnots == nil {
		return false
	}
	speed := *position.GroundspeedKnots
	return *position.AltitudeFeet >= 0 && speed >= 0 && !math.IsNaN(speed) && !math.IsInf(speed, 0) &&
		!math.IsNaN(position.LatitudeDegrees) && !math.IsInf(position.LatitudeDegrees, 0) && position.LatitudeDegrees >= -90 && position.LatitudeDegrees <= 90 &&
		!math.IsNaN(position.LongitudeDegrees) && !math.IsInf(position.LongitudeDegrees, 0) && position.LongitudeDegrees >= -180 && position.LongitudeDegrees <= 180
}

func landedRecoveryWatermark(flight aman.AMANFlight) time.Time {
	landedAt := flight.UpdatedAt
	if flight.Lifecycle != nil {
		landedAt = flight.Lifecycle.EnteredAt
	}
	if flight.LastGroundedAt != nil && flight.LastGroundedAt.After(landedAt) {
		landedAt = *flight.LastGroundedAt
	}
	if previous := flight.LatestObservation; previous != nil && hasFreshLandedRadar(*previous, previous.ReconciledAt) &&
		previous.Surveillance.ObservedAt.After(landedAt) {
		landedAt = *previous.Surveillance.ObservedAt
	}
	return landedAt
}

// applyGroundedObservation treats low-and-slow surveillance as a lifecycle
// fact. A planned flight remains planned despite retained takeoff metadata;
// a previously airborne flight has completed its AMAN arrival and must no
// longer participate in route prediction or sequencing.
func applyGroundedObservation(flight aman.AMANFlight, observation aman.FlightObservation, now time.Time) aman.AMANFlight {
	recordGroundReport(&flight, observation, now)
	if flight.State == aman.StatePlanned {
		// A current ground report overrides any retained takeoff marker from
		// before reconnecting. It is not evidence of a completed arrival.
		observation.TakeoffDetected = nil
		flight.LatestObservation = &observation
		return applyPredepartureObservation(flight, observation, now)
	}
	clearGroundedOperationalState(&flight)
	flight.State = aman.StateLanded
	expireActiveRouteFact(&flight)
	if flight.Prediction != nil {
		prediction := *flight.Prediction
		prediction.Publishable = false
		reason := "landed"
		prediction.DegradationReason = &reason
		flight.Prediction = &prediction
	}
	setGroundedLifecycle(&flight, aman.LifecycleReasonLandingConfirmed, now)
	return flight
}

func clearGroundedOperationalState(flight *aman.AMANFlight) {
	flight.ControllerSTARFamily = nil
	flight.ManualPosition = nil
	flight.SelectedFeeder, flight.SelectedSTARFamily, flight.SelectedFeederFix = nil, nil, nil
	flight.FeederETA, flight.DerivedFeederETA = nil, nil
	flight.SelectedHolding, flight.HoldingStack = nil, nil
	flight.HoldingReleaseBasis = nil
	flight.ActiveRouteKey, flight.ActiveRouteDatasetID, flight.RouteProgress = nil, nil, nil
	clearFallbackPredictionProgress(flight)
	flight.RouteRecovery, flight.RouteRefreshAfter, flight.ActiveRouteQueryKey, flight.RouteRefreshQueryKey = nil, nil, "", ""
	flight.Slot, flight.Order, flight.ManualOrder, flight.QueueOffers = nil, nil, nil, nil
	flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA, flight.FrozenSlot = aman.FreezeNone, nil, nil, nil
	flight.TMAEntry = nil
}

func expireActiveRouteFact(flight *aman.AMANFlight) {
	if flight.ActiveRouteFact == nil ||
		(flight.ActiveRouteFact.State != "" && flight.ActiveRouteFact.State != aman.RouteFactActive) {
		return
	}
	fact := *flight.ActiveRouteFact
	fact.State = aman.RouteFactExpired
	flight.ActiveRouteFact = &fact
}

// repairSuperstableFreeze recovers aggregates written before a captured slot
// was persisted atomically with a superstable freeze. A current slot is the
// only safe captured-slot value; without one, release the impossible freeze
// and let normal sequencing allocate a new slot.
func repairSuperstableFreeze(flight *aman.AMANFlight) {
	if flight.FreezeReason != aman.FreezeSuperstable {
		return
	}
	if flight.State == aman.StatePlanned || flight.State == aman.StateLanded || flight.State == aman.StateRemoved || flight.Slot == nil {
		flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA, flight.FrozenSlot = aman.FreezeNone, nil, nil, nil
		flight.QueueOffers = nil
		return
	}
	if flight.FrozenSlot == nil {
		captured := *flight.Slot
		flight.FrozenSlot = &captured
	}
}

func setGroundedLifecycle(flight *aman.AMANFlight, reason aman.LifecycleReason, now time.Time) {
	aman.EndHoldingEpisode(flight, now)
	enteredAt := now
	if flight.Lifecycle != nil && flight.Lifecycle.Reason == reason {
		enteredAt = flight.Lifecycle.EnteredAt
	}
	flight.Lifecycle = &aman.LifecycleState{
		EnteredAt: enteredAt, Reason: reason, LastEventID: fmt.Sprintf("grounded-%d", now.UnixNano()),
		LastEventFingerprint: "grounded-surveillance", LastEventAt: now,
	}
}

func invalidEssentialReason(surveillance aman.SurveillanceFact) string {
	if surveillance.GroundspeedKnots != nil && *surveillance.GroundspeedKnots <= 0 {
		return "invalid_essential_data:groundspeed"
	}
	if surveillance.AltitudeFeet != nil && *surveillance.AltitudeFeet < 0 {
		return "invalid_essential_data:altitude"
	}
	return ""
}

func markPredictionNonPublishable(flight *aman.AMANFlight, reason string) {
	flight.ApproachEntry = nil
	flight.PredictionFailureReason = &reason
	pendingPathChange := flight.ArrivalPathChanged || flight.RunwayChangePending ||
		flight.Prediction != nil && flight.Prediction.RouteProjectionPending
	retained := flight.Slot != nil || flight.FreezeReason != aman.FreezeNone && flight.FreezeReason != "" ||
		pendingPathChange && flight.Prediction != nil && !isPreliminaryPrediction(flight.Prediction) && !flight.Prediction.OperationalTETA.IsZero()
	if retained {
		flight.DataStatus = aman.DataStale
	}
	flight.QueueOffers = nil
	if flight.Prediction == nil {
		return
	}
	prediction := *flight.Prediction
	if !retained || prediction.OperationalTETA.IsZero() {
		prediction.Publishable = false
	}
	prediction.DegradationReason = &reason
	flight.Prediction = &prediction
}

func clearSequencingState(flight *aman.AMANFlight) {
	flight.LastSlotReviewAt = nil
	flight.ManualPosition = nil
	flight.Slot, flight.Order, flight.ManualOrder, flight.QueueOffers = nil, nil, nil, nil
	flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA, flight.FrozenSlot = aman.FreezeNone, nil, nil, nil
	flight.HoldingStack = nil
	flight.HoldingReleaseBasis = nil
	flight.RunwayGapException = nil
}

func predictionCruiseAltitude(observation aman.FlightObservation) float64 {
	altitude := float64(*observation.Surveillance.AltitudeFeet)
	if observation.RequestedLevel == nil || *observation.RequestedLevel < *observation.Surveillance.AltitudeFeet+3_000 {
		return altitude
	}
	return float64(*observation.RequestedLevel)
}

func predictionCruiseAltitudeForRoute(observation aman.FlightObservation, inTMA, descentConfirmed bool) float64 {
	if inTMA || descentConfirmed {
		return float64(*observation.Surveillance.AltitudeFeet)
	}
	return predictionCruiseAltitude(observation)
}

const (
	descentEvidenceMinimumFeet = 100
	descentEvidenceRequired    = 2
	descentEvidenceMaximumAge  = 2 * time.Minute
)

// descentStateForRoute distinguishes an aircraft climbing toward filed cruise
// from one already descending toward the terminal. Once confirmed, descent is
// deliberately latched for the route so level-offs and speed-control climbs do
// not make the performance model climb back to the filed level.
func descentStateForRoute(progress *aman.RouteProgress, previous *aman.FlightObservation, current aman.FlightObservation, inTMA bool) (bool, uint8) {
	if inTMA {
		return true, descentEvidenceRequired
	}
	if progress != nil && progress.DescentConfirmed {
		return true, max(progress.DescentEvidenceSamples, uint8(descentEvidenceRequired))
	}
	samples := uint8(0)
	if progress != nil {
		samples = progress.DescentEvidenceSamples
	}
	// Reconciliation may process the same source report several times. It
	// supplies no new descent sample and must not erase accumulated evidence.
	if current.Surveillance != nil && current.Surveillance.ObservedAt != nil {
		at := *current.Surveillance.ObservedAt
		if progress != nil && progress.ObservedAt != nil && progress.ObservedAt.Equal(at) ||
			previous != nil && previous.Surveillance != nil && previous.Surveillance.ObservedAt != nil && previous.Surveillance.ObservedAt.Equal(at) {
			return samples >= descentEvidenceRequired, samples
		}
	}
	if consecutiveDescentObservation(previous, current) {
		if samples < descentEvidenceRequired {
			samples++
		}
	} else {
		samples = 0
	}
	return samples >= descentEvidenceRequired, samples
}

func consecutiveDescentObservation(previous *aman.FlightObservation, current aman.FlightObservation) bool {
	if previous == nil || previous.Surveillance == nil || current.Surveillance == nil ||
		previous.Surveillance.AltitudeFeet == nil || current.Surveillance.AltitudeFeet == nil ||
		previous.Surveillance.ObservedAt == nil || current.Surveillance.ObservedAt == nil {
		return false
	}
	interval := current.Surveillance.ObservedAt.Sub(*previous.Surveillance.ObservedAt)
	if interval <= 0 || interval > descentEvidenceMaximumAge {
		return false
	}
	return *previous.Surveillance.AltitudeFeet-*current.Surveillance.AltitudeFeet >= descentEvidenceMinimumFeet
}

func useObservedGroundspeedBeforeTOD(observation aman.FlightObservation) bool {
	if observation.RequestedLevel == nil {
		return true
	}
	return *observation.Surveillance.AltitudeFeet >= *observation.RequestedLevel-3_000
}

func observedClimb(previous *aman.FlightObservation, current aman.FlightObservation, climbing bool) bool {
	const (
		maximumSampleInterval     = 2 * time.Minute
		minimumClimbFeetPerMinute = 300
	)
	if previous == nil || previous.SurveillanceSource != current.SurveillanceSource ||
		previous.Surveillance == nil || current.Surveillance == nil {
		return false
	}
	before, after := previous.Surveillance, current.Surveillance
	if before.ObservedAt == nil || after.ObservedAt == nil || before.AltitudeFeet == nil || after.AltitudeFeet == nil {
		return false
	}
	interval := after.ObservedAt.Sub(*before.ObservedAt)
	if interval == 0 {
		// Metadata and route refreshes can reuse the same radar report.
		return climbing
	}
	return interval > 0 && interval <= maximumSampleInterval &&
		float64(*after.AltitudeFeet-*before.AltitudeFeet) >= minimumClimbFeetPerMinute*interval.Minutes()
}

func useObservedGroundspeedForRoute(observation aman.FlightObservation, inTMA, climbing bool) bool {
	// The observed climb speed applies to the present position. Using it up
	// to TOD can make the ETA jump as the aircraft approaches its filed level.
	return inTMA || !climbing && useObservedGroundspeedBeforeTOD(observation)
}

func markUnknownSTARFamily(flight *aman.AMANFlight, now time.Time) {
	markUnresolvedSTARFamily(flight, string(sequence.WarningUnknownSTARFamily), now)
}

func markUnresolvedSTARFamily(flight *aman.AMANFlight, reason string, now time.Time) {
	flight.STARSelectionRequired = true
	flight.PredictionFailureReason = &reason
	if flight.Slot != nil {
		markPredictionNonPublishable(flight, reason)
		return
	}
	flight.SelectedFeeder = nil
	flight.SelectedSTARFamily = nil
	flight.SelectedFeederFix = nil
	flight.SelectedHolding = nil
	flight.HoldingStack = nil
	flight.HoldingReleaseBasis = nil
	flight.ActiveRouteKey = nil
	flight.ActiveRouteDatasetID = nil
	flight.RouteProgress = nil
	clearFallbackPredictionProgress(flight)
	flight.RouteRecovery, flight.RouteRefreshAfter, flight.ActiveRouteQueryKey, flight.RouteRefreshQueryKey = nil, nil, "", ""
	flight.FeederETA = nil
	flight.DerivedFeederETA = nil
	if flight.Prediction == nil {
		return
	}
	prediction := *flight.Prediction
	prediction.DegradationReason = &reason
	if !isPreliminaryPrediction(&prediction) {
		flight.DataStatus = aman.DataStale
	}
	if strings.HasPrefix(prediction.ModelVersion, "aman-planned-") || strings.HasPrefix(prediction.ModelVersion, "aman-airborne-") {
		prediction.Publishable = true
	}
	if prediction.Confidence == aman.ConfidenceHigh {
		prediction.Confidence = aman.ConfidenceMedium
	}
	flight.Prediction = &prediction
	previousState := flight.State
	nextState := lifecycleState(lifecycle.DefaultConfig(), *flight, prediction.OperationalTETA, now)
	updateLifecycle(flight, previousState, nextState, now)
}

func predictorLegs(legs []trajectory.RemainingLeg) []predictor.RouteLeg {
	result := make([]predictor.RouteLeg, len(legs))
	for i, leg := range legs {
		result[i] = predictor.RouteLeg{ID: leg.ID, DistanceNM: leg.DistanceNM, CourseTrueDegrees: leg.CourseTrueDegrees, Start: predictor.WindCoordinate{LatitudeDegrees: leg.Start.LatitudeDeg, LongitudeDegrees: leg.Start.LongitudeDeg}, End: predictor.WindCoordinate{LatitudeDegrees: leg.End.LatitudeDeg, LongitudeDegrees: leg.End.LongitudeDeg}}
	}
	return result
}

func calculationLegs(legs []trajectory.RemainingLeg, noWindDurations, durations []time.Duration) []aman.PredictionLeg {
	if len(legs) != len(durations) || (noWindDurations != nil && len(legs) != len(noWindDurations)) {
		return nil
	}
	result := make([]aman.PredictionLeg, len(legs))
	for i, leg := range legs {
		from := string(leg.From)
		if from == "" {
			from = "CURRENT_POSITION"
		}
		result[i] = aman.PredictionLeg{
			ID: leg.ID, From: from, To: string(leg.To),
			StartLatitude: leg.Start.LatitudeDeg, StartLongitude: leg.Start.LongitudeDeg,
			EndLatitude: leg.End.LatitudeDeg, EndLongitude: leg.End.LongitudeDeg,
			DistanceNM: leg.DistanceNM, CourseTrueDegrees: leg.CourseTrueDegrees,
			Duration: durations[i],
		}
		if noWindDurations != nil {
			result[i].NoWindDuration = noWindDurations[i]
		}
	}
	return result
}

func calculationSegments(segments []predictor.DescentSegmentCalculation) []aman.PredictionSegment {
	result := make([]aman.PredictionSegment, len(segments))
	for i, segment := range segments {
		result[i] = aman.PredictionSegment{
			RouteLegIndex: segment.RouteLegIndex, PreTOD: segment.PreTOD,
			PhaseID: segment.PhaseID, PhaseName: segment.PhaseName, PhaseFormula: segment.PhaseFormula,
			DistanceNM: segment.DistanceNM, CourseTrueDegrees: segment.CourseTrueDegrees,
			StartAltitudeFeet: segment.StartAltitudeFeet, EndAltitudeFeet: segment.EndAltitudeFeet, AltitudeFeet: segment.AltitudeFeet,
			IndicatedAirspeedKnots: cloneFloat(segment.IndicatedAirspeedKnots),
			NoWindGroundspeedKnots: segment.NoWindGroundspeedKnots, GroundspeedKnots: segment.GroundspeedKnots,
			TailwindKnots: cloneFloat(segment.TailwindKnots), NoWindDuration: segment.NoWindDuration, Duration: segment.Duration,
		}
	}
	return result
}

func holdingETA(now time.Time, durations []time.Duration, legs []trajectory.RemainingLeg, fix navdata.FixID) *time.Time {
	return waypointETA(now, durations, legs, fix)
}

// routeFeederETA reuses the predictor's accepted per-leg duration vector. The
// trajectory relation is authoritative for passage; absent geometry is not.
func routeFeederETA(now time.Time, durations []time.Duration, legs []trajectory.RemainingLeg, fix navdata.FixID, progress trajectory.FeederProgress) *aman.FeederETAState {
	if progress == trajectory.FeederProgressPassed {
		return &aman.FeederETAState{Source: aman.FeederETASourcePassed, Passed: true}
	}
	if progress != trajectory.FeederProgressAhead {
		return nil
	}
	eta := waypointETA(now, durations, legs, fix)
	if eta == nil {
		return nil
	}
	return &aman.FeederETAState{ETA: eta, Source: aman.FeederETASourceRoute}
}

func waypointETA(now time.Time, durations []time.Duration, legs []trajectory.RemainingLeg, fix navdata.FixID) *time.Time {
	if len(durations) != len(legs) {
		return nil
	}
	elapsed := time.Duration(0)
	for index, leg := range legs {
		elapsed += durations[index]
		if leg.To == fix {
			at := now.Add(elapsed)
			return &at
		}
	}
	return nil
}

func category(value *string) predictor.AircraftCategory {
	switch strings.ToUpper(stringValue(value)) {
	case "L":
		return predictor.CategoryLight
	case "H":
		return predictor.CategoryHeavy
	case "J":
		return predictor.CategorySuper
	default:
		return predictor.CategoryMedium
	}
}

func observedAt(fact *aman.SurveillanceFact, fallback time.Time) time.Time {
	if fact != nil && fact.ObservedAt != nil {
		return fact.ObservedAt.UTC().Truncate(time.Second)
	}
	return fallback.UTC().Truncate(time.Second)
}
func revisionValue(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func stringPointer(value string) *string { return &value }

func cloneFloat(value *float64) *float64 {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

func navigationDatasetID(version navdata.DatasetVersion) string {
	return strings.Join([]string{
		version.Cycle,
		version.SourceRevision,
		version.EffectiveFrom.UTC().Format(time.RFC3339Nano),
		version.EffectiveUntil.UTC().Format(time.RFC3339Nano),
	}, "|")
}

func canReuseActiveRoute(flight aman.AMANFlight, revision uint64, group aman.RunwayGroupID, datasetID string) bool {
	return flight.ActiveRouteKey != nil &&
		flight.ActiveRouteDatasetID != nil &&
		*flight.ActiveRouteDatasetID == datasetID &&
		flight.RouteProgress != nil &&
		flight.RouteProgress.FlightPlanRevision == revision &&
		flight.RouteProgress.RunwayGroupID == group
}

// routeProjectionRevision protects terminal route progress from administrative
// flight-plan revisions. Once APP/TMA has frozen the arrival, only a confirmed
// go-around may release that state; a late VATSIM FPL update must not send the
// aircraft back to an earlier STAR leg.
func routeProjectionRevision(flight aman.AMANFlight, observed uint64) uint64 {
	if flight.FreezeReason == aman.FreezeTMA {
		if flight.RouteProgress != nil {
			return flight.RouteProgress.FlightPlanRevision
		}
		if prior := flight.FallbackRouteProgress; prior != nil && flight.SelectedRunwayGroup != nil && prior.RunwayGroupID == *flight.SelectedRunwayGroup {
			return prior.FlightPlanRevision
		}
	}
	return observed
}

func hasResolvedRouteFixes(ctx context.Context, geometry GeometryCache, airport navdata.AirportID, key navdata.RouteKey) bool {
	route, err := geometry.Route(ctx, key)
	if err != nil || len(route.Legs) == 0 {
		return false
	}
	if hasSyntheticDestinationClosingLeg(route, airport) || len(navdata.SuspectRouteDetours(route.Legs)) > 0 {
		return false
	}
	snapshot, err := geometry.ActiveGeometrySnapshot(ctx, airport)
	if err != nil || !route.Version.Equal(snapshot.Manifest.Version) {
		return false
	}
	fixes := make(map[navdata.FixID]struct{}, len(snapshot.Fixes))
	for _, fix := range snapshot.Fixes {
		fixes[fix.ID] = struct{}{}
	}
	for _, leg := range route.Legs {
		if navdata.IsRouteGap(leg) {
			continue
		}
		if leg.FromFix != nil && leg.FromPosition == nil {
			if _, ok := fixes[*leg.FromFix]; !ok {
				return false
			}
		}
		if leg.ToFix != nil && leg.ToPosition == nil {
			if _, ok := fixes[*leg.ToFix]; !ok {
				return false
			}
		}
	}
	return true
}

// AIRAC.NET route parsing closes its output with a direct leg to the airport.
// AMAN replaces that leg with a configured feeder-to-runway terminal path, so
// a cached route ending at the destination predates that normalization and
// must be materialized again.
func hasSyntheticDestinationClosingLeg(route navdata.RouteGeometry, airport navdata.AirportID) bool {
	if len(route.Legs) == 0 {
		return false
	}
	last := route.Legs[len(route.Legs)-1]
	return last.ToFix != nil && *last.ToFix == navdata.FixID(airport) && (last.FromFix == nil || *last.FromFix != *last.ToFix)
}

func componentHealth(status aman.HealthStatus, reason string, at time.Time) aman.ComponentHealth {
	at = at.UTC()
	return aman.ComponentHealth{Status: status, Reason: reason, UpdatedAt: &at}
}

func sourceComponentHealth(status aman.DataStatus, at time.Time) aman.ComponentHealth {
	switch status {
	case aman.DataFresh:
		return componentHealth(aman.HealthReady, "", at)
	case aman.DataStale:
		return componentHealth(aman.HealthDegraded, "source_stale", at)
	default:
		return componentHealth(aman.HealthUnavailable, "source_disconnected", at)
	}
}

func (s *Service) setHealthComponent(name string, status aman.HealthStatus, reason string, at time.Time) {
	value := componentHealth(status, reason, at)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch name {
	case "navigation":
		s.health.navigation = value
	case "weather":
		s.health.weather = value
	case "repository":
		s.health.repository = value
	case "predictor":
		s.health.predictor = value
	}
}

func statesEqual(left, right aman.AirportState) bool {
	left.Revision, right.Revision = 0, 0
	left.GeneratedAt, right.GeneratedAt = time.Time{}, time.Time{}
	return reflect.DeepEqual(left, right)
}

var _ aman.ObservationSink = (*Service)(nil)
var _ aman.ObservationSourceHealthSink = (*Service)(nil)
var _ aman.Worker = (*Service)(nil)
var _ aman.Component = (*Service)(nil)
var _ aman.TechnicalHealthReporter = (*Service)(nil)
