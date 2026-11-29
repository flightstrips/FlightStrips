package vatsim

import (
	"FlightStrips/internal/aman/compatibility"
	"FlightStrips/internal/dependencies"
	"FlightStrips/internal/metrics"
	"FlightStrips/internal/models"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const reconciliationSequenceSpacing int32 = 1000

// Arrival reconciliation is deliberately capped independently of traffic
// volume. Five passes allow several dependent lifecycle updates and a final
// stability check without turning a large arrival set into an unbounded number
// of database round trips.
const maxArrivalReconciliationPasses = 5

const (
	hiddenDepartureBay          = "DEP_HIDDEN"
	hiddenCompletedDepartureBay = "HIDDEN_DEP"
	hiddenArrivalBay            = "ARR_HIDDEN"
)

type reconciliationSessionStore interface {
	List(context.Context) ([]*models.Session, error)
}

type reconciliationStripStore interface {
	List(context.Context, int32) ([]*models.Strip, error)
	ArrivalETARevision(context.Context, int32) (int64, error)
	Create(context.Context, *models.Strip) error
	UpdateVatsimSource(context.Context, int32, string, models.VatsimStripSource) (int64, error)
	UpdateArrivalETA(context.Context, int32, string, models.ArrivalETA) (int64, error)
	UpdateFallbackArrivalETA(context.Context, int32, string, *models.ArrivalETA, time.Time) (*models.ArrivalETA, bool, error)
	UpdateBayAndSequence(context.Context, int32, string, string, int32) (int64, error)
	Delete(context.Context, int32, string) error
}

type reconciliationAssignmentStore interface {
	GetAssignment(context.Context, int32, string) (*models.StandAssignment, error)
}

type reconciliationAssignmentLister interface {
	ListAssignments(context.Context, int32) ([]*models.StandAssignment, error)
}

// DepartureFlightInfo is the minimal VATSIM view the departure lifecycle needs
// to reserve, renew, or block a departure stand. It is deliberately decoupled
// from the full Flight record so the lifecycle service can stay testable.
type DepartureFlightInfo struct {
	Callsign     string
	CID          string
	Online       bool
	Revision     int64
	Origin       string
	Destination  string
	AircraftType string
	Latitude     float64
	Longitude    float64
	// SeenAt is when the feed last saw an online pilot: its last_updated, or
	// the snapshot time when that is missing. It is zero for offline prefiles,
	// whose presence in the feed is no evidence of an aircraft at the gate.
	SeenAt time.Time
}

// ArrivalFlightInfo is the minimal VATSIM view the arrival lifecycle needs to
// estimate, assign, or confirm an arrival stand. It is deliberately decoupled
// from the full Flight record so the lifecycle service can stay testable.
type ArrivalFlightInfo struct {
	Callsign     string
	CID          string
	Online       bool
	Revision     int64
	Origin       string
	Destination  string
	AircraftType string
}

// DepartureLifecycle drives stand reservation and departure-block transitions
// for a departure the reconciler has just applied. The reconciler owns feed
// timing; the lifecycle owns allocation timing and persistence.
type DepartureLifecycle interface {
	ProcessDeparture(ctx context.Context, session int32, strip *models.Strip, flight DepartureFlightInfo) error
	CancelDeparture(ctx context.Context, session int32, callsign string) error
}

type departureStandReleaser interface {
	ReleaseDepartureStand(ctx context.Context, session int32, callsign string) error
}

type pilotDepartureLifecycle interface {
	ReconcilePilotDeparture(context.Context, int32, *models.Strip, DepartureFlightInfo) (bool, error)
	CancelPilotDeparture(context.Context, int32, string) error
}

// ArrivalLifecycle drives the ESTIMATED → ASSIGNED → CONFIRMED transitions
// for an arrival the reconciler has just applied. The reconciler owns feed
// timing; the lifecycle owns allocation timing and persistence.
type ArrivalLifecycle interface {
	ProcessArrival(ctx context.Context, session int32, strip *models.Strip, flight ArrivalFlightInfo) error
	CancelArrival(ctx context.Context, session int32, callsign string) error
}

// ArrivalLifecycleOrderer lets a lifecycle expose the target-stage priority it
// will apply to a feed record. Higher-stage arrivals must establish their hard
// occupancy before lower-stage reservations are validated or selected.
type ArrivalLifecycleOrderer interface {
	ArrivalProcessingPriority(strip *models.Strip, flight ArrivalFlightInfo, assignment *models.StandAssignment) int
}

type reconciliationNotifier interface {
	SendStripUpdate(session int32, callsign string)
}

// Reconciler materializes relevant VATSIM records into each FlightStrips
// session. It deliberately owns only feed fields; operational state remains
// controller/EuroScope owned.
type Reconciler struct {
	cache                  SnapshotSource
	sessions               reconciliationSessionStore
	strips                 reconciliationStripStore
	assignments            reconciliationAssignmentStore
	lifecycle              DepartureLifecycle
	arrivalLifecycle       ArrivalLifecycle
	notifier               reconciliationNotifier
	interval               time.Duration
	airportCoordinates     AirportCoordinates
	coordinatesForAirport  func(string) AirportCoordinates
	legacyArrivalETAWriter bool
	legacyETAForAirport    func(string) bool
	now                    func() time.Time
}

type ReconcilerDependencies struct {
	Cache              SnapshotSource
	Sessions           reconciliationSessionStore
	Strips             reconciliationStripStore
	Assignments        reconciliationAssignmentStore
	DepartureLifecycle DepartureLifecycle
	ArrivalLifecycle   ArrivalLifecycle
	Notifier           reconciliationNotifier
}

func NewReconciler(deps ReconcilerDependencies, interval time.Duration, options ...ArrivalETAOption) (*Reconciler, error) {
	required := []struct {
		name  string
		value any
	}{
		{"VATSIM cache", deps.Cache},
		{"session store", deps.Sessions},
		{"strip store", deps.Strips},
		{"stand assignment store", deps.Assignments},
		{"departure lifecycle", deps.DepartureLifecycle},
		{"arrival lifecycle", deps.ArrivalLifecycle},
		{"strip notifier", deps.Notifier},
	}
	for _, dependency := range required {
		if dependencies.IsNil(dependency.value) {
			return nil, fmt.Errorf("VATSIM reconciler requires %s", dependency.name)
		}
	}

	return newReconciler(
		deps.Cache,
		deps.Sessions,
		deps.Strips,
		deps.Assignments,
		deps.DepartureLifecycle,
		deps.ArrivalLifecycle,
		deps.Notifier,
		interval,
		options...,
	), nil
}

func newReconciler(cache SnapshotSource, sessions reconciliationSessionStore, strips reconciliationStripStore, assignments reconciliationAssignmentStore, departureLifecycle DepartureLifecycle, arrivalLifecycle ArrivalLifecycle, notifier reconciliationNotifier, interval time.Duration, options ...ArrivalETAOption) *Reconciler {
	if interval <= 0 {
		interval = defaultRefreshInterval
	}
	reconciler := &Reconciler{
		cache: cache, sessions: sessions, strips: strips, assignments: assignments,
		lifecycle: departureLifecycle, arrivalLifecycle: arrivalLifecycle,
		notifier: notifier, interval: interval, now: time.Now,
		legacyArrivalETAWriter: true,
	}
	for _, option := range options {
		option(reconciler)
	}
	return reconciler
}

func (r *Reconciler) Start(ctx context.Context) {
	if err := r.Reconcile(ctx); err != nil {
		slog.ErrorContext(ctx, "SAT VATSIM reconciliation failed", slog.Any("error", err))
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := r.Reconcile(ctx); err != nil {
				slog.ErrorContext(ctx, "SAT VATSIM reconciliation failed", slog.Any("error", err))
			}
		}
	}
}

// Reconcile performs one source snapshot reconciliation. Sessions are listed
// directly instead of deriving them from EuroScope clients, so it also works
// before a tower or EuroScope master connects.
func (r *Reconciler) Reconcile(ctx context.Context) (resultErr error) {
	startedAt := time.Now()
	defer func() {
		outcome := "success"
		if resultErr != nil {
			outcome = "failure"
		}
		metrics.RecordSATReconciliation(ctx, time.Since(startedAt), outcome)
	}()
	snapshot := r.cache.Snapshot()
	if snapshot.Timestamp.IsZero() {
		return nil
	}
	sessions, err := r.sessions.List(ctx)
	if err != nil {
		return err
	}
	var sessionErrors []error
	for _, session := range sessions {
		if !isLiveSession(session) || strings.TrimSpace(session.Airport) == "" {
			continue
		}
		if err := r.reconcileSession(ctx, snapshot, session); err != nil {
			sessionErrors = append(sessionErrors, fmt.Errorf("reconcile session %d (%s): %w", session.ID, session.Name, err))
			continue
		}
	}
	return errors.Join(sessionErrors...)
}

// ReconcileSession applies the current source snapshot to one explicitly
// selected session. Test tools use this to avoid leaking synthetic flights
// into other sessions that happen to serve the same airport.
func (r *Reconciler) ReconcileSession(ctx context.Context, sessionID int32) error {
	snapshot := r.cache.Snapshot()
	if snapshot.Timestamp.IsZero() {
		return nil
	}
	sessions, err := r.sessions.List(ctx)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session != nil && session.ID == sessionID {
			if strings.TrimSpace(session.Airport) == "" {
				return fmt.Errorf("session %d has no airport", sessionID)
			}
			return r.reconcileSession(ctx, snapshot, session)
		}
	}
	return fmt.Errorf("session %d not found", sessionID)
}

func isLiveSession(session *models.Session) bool {
	return session != nil && strings.EqualFold(strings.TrimSpace(session.Name), "LIVE")
}

func (r *Reconciler) reconcileSession(ctx context.Context, snapshot Snapshot, session *models.Session) error {
	strips, err := r.strips.List(ctx, session.ID)
	if err != nil {
		return err
	}
	existing := make(map[string]*models.Strip, len(strips))
	for _, strip := range strips {
		if strip != nil {
			existing[normalizeCallsign(strip.Callsign)] = strip
		}
	}

	relevant := make(map[string]Flight)
	relevantFlights := make([]Flight, 0)
	airport := strings.ToUpper(strings.TrimSpace(session.Airport))
	pilots, prefiles, changedCount := 0, 0, 0
	for _, flight := range snapshot.Flights() {
		if flight.Callsign == "" || (strings.ToUpper(strings.TrimSpace(flight.FlightPlan.Origin)) != airport && strings.ToUpper(strings.TrimSpace(flight.FlightPlan.Destination)) != airport) {
			continue
		}
		relevant[flight.Callsign] = flight
		relevantFlights = append(relevantFlights, flight)
		if flight.Prefile() {
			prefiles++
		} else {
			pilots++
		}
		strip := existing[flight.Callsign]
		created := false
		if strip == nil {
			strip = r.newStrip(session, flight, snapshot.Timestamp, nextSequence(strips, flight, airport))
			if err := r.strips.Create(ctx, strip); err != nil {
				return err
			}
			existing[flight.Callsign] = strip
			strips = append(strips, strip)
			created = true
		}
		changed := created
		if !created && r.applyFlight(strip, flight, snapshot.Timestamp) {
			if _, err := r.strips.UpdateVatsimSource(ctx, session.ID, strip.Callsign, vatsimSource(flight, snapshot.Timestamp)); err != nil {
				return err
			}
			changed = true
		}
		if !created {
			bay := apiDepartureBay(strip, flight, airport)
			if bay != "" && bay != strip.Bay {
				sequence := nextSequenceForBay(strips, bay)
				var rows int64
				var err error
				if guarded, ok := r.strips.(interface {
					UpdatePlanningBayAndSequence(context.Context, int32, string, string, int32) (int64, error)
				}); ok {
					rows, err = guarded.UpdatePlanningBayAndSequence(ctx, session.ID, strip.Callsign, bay, sequence)
				} else {
					rows, err = r.strips.UpdateBayAndSequence(ctx, session.ID, strip.Callsign, bay, sequence)
				}
				if err != nil {
					return err
				}
				if rows == 0 {
					continue
				} // ES or explicit board admission overtook the source snapshot.
				strip.Bay = bay
				strip.Sequence = &sequence
				changed = true
			}
		}
		if strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Destination), airport) {
			writeLegacyETA := r.legacyArrivalETAWriter
			if r.legacyETAForAirport != nil {
				writeLegacyETA = r.legacyETAForAirport(session.Airport)
			}
			etaChanged, err := r.updateArrivalETA(ctx, session.ID, strip, flight, writeLegacyETA)
			if errors.Is(err, pgx.ErrNoRows) {
				// The strip disappeared during the ETA update. Skip it for this snapshot.
				delete(existing, flight.Callsign)
				continue
			}
			if err != nil {
				return err
			}
			changed = etaChanged || changed
		}
		if changed {
			changedCount++
			r.notify(session.ID, strip)
		}
	}

	// Release lifecycle state for flights absent from this generation before
	// selecting stands for flights that are still present. Deferring cancellation
	// until the end makes newly freed capacity visible only on the next identical
	// poll, which can create a one-cycle stage-promotion move.
	for callsign, strip := range existing {
		if relevant[callsign].Callsign != "" {
			continue
		}
		if r.lifecycle != nil && strip.EuroscopeSeenAt == nil && strings.EqualFold(strings.TrimSpace(strip.Origin), airport) {
			if err := r.lifecycle.CancelDeparture(ctx, session.ID, callsign); err != nil {
				return err
			}
		}
		if pilot, ok := r.lifecycle.(pilotDepartureLifecycle); ok && strip.EuroscopeSeenAt != nil && strings.EqualFold(strings.TrimSpace(strip.Origin), airport) {
			if err := pilot.CancelPilotDeparture(ctx, session.ID, callsign); err != nil {
				return err
			}
		}
		if r.arrivalLifecycle != nil && strings.EqualFold(strings.TrimSpace(strip.Destination), airport) {
			if err := r.arrivalLifecycle.CancelArrival(ctx, session.ID, callsign); err != nil {
				return err
			}
		}
	}

	// Apply every feed update before lifecycle processing, then establish
	// departure occupancy before selecting arrival stands. Otherwise a later
	// callsign's physical departure block is only visible to an earlier arrival
	// on the next pass over the identical snapshot, causing one-cycle churn.
	var retainedLookupErr error
	arrivalFlights := make([]Flight, 0, len(relevantFlights))
	for _, flight := range relevantFlights {
		strip := existing[flight.Callsign]
		if strip == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Destination), airport) {
			arrivalFlights = append(arrivalFlights, flight)
		}
		if r.lifecycle != nil && strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Origin), airport) {
			if pilotLifecycle, ok := r.lifecycle.(pilotDepartureLifecycle); ok {
				managed, err := pilotLifecycle.ReconcilePilotDeparture(ctx, session.ID, strip, departureFlightInfo(flight, snapshot.Timestamp))
				if err != nil {
					return err
				}
				if managed {
					continue
				}
			}
			// Prefiles may reserve a stand before EuroScope sees the flight, but
			// an online VATSIM record alone must not create a departure block.
			// An existing block must still consume fresh positions after a retained
			// disconnect clears EuroScope presence, so movement can free its stand.
			prefileBeforeEuroscope := !flight.Online() && strip.EuroscopeSeenAt == nil
			onlineAfterEuroscope := flight.Online() && strip.EuroscopeSeenAt != nil
			if flight.Online() && strip.EuroscopeSeenAt == nil {
				assignment, err := r.assignments.GetAssignment(ctx, session.ID, strip.Callsign)
				if err != nil && !errors.Is(err, pgx.ErrNoRows) {
					if retainedLookupErr == nil {
						retainedLookupErr = fmt.Errorf("load retained departure assignment for %s: %w", strip.Callsign, err)
					}
					continue
				}
				onlineAfterEuroscope = assignment != nil && assignment.Direction == "DEPARTURE" && assignment.Stage == "DEPARTURE_BLOCK"
			}
			if prefileBeforeEuroscope || onlineAfterEuroscope {
				if err := r.lifecycle.ProcessDeparture(ctx, session.ID, strip, departureFlightInfo(flight, snapshot.Timestamp)); err != nil {
					return err
				}
				if departurePushActive(strip) {
					if releaser, ok := r.lifecycle.(departureStandReleaser); ok {
						if err := releaser.ReleaseDepartureStand(ctx, session.ID, strip.Callsign); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	if retainedLookupErr != nil {
		return retainedLookupErr
	}
	if err := r.processArrivalFlights(ctx, session.ID, existing, arrivalFlights); err != nil {
		return err
	}
	metrics.RecordSATRelevantFlights(ctx, session.Name, airport, pilots, prefiles)
	snapshotAge := time.Since(snapshot.Timestamp)
	if snapshotAge < 0 {
		snapshotAge = 0
	}
	slog.InfoContext(ctx, "SAT VATSIM reconciliation completed", slog.Int("session", int(session.ID)), slog.String("airport", airport), slog.Duration("snapshot_age", snapshotAge), slog.Int("pilots", pilots), slog.Int("prefiles", prefiles), slog.Int("changed", changedCount))

	for callsign, strip := range existing {
		if strip.BoardState != nil || strip.VatsimCID == nil || relevant[callsign].Callsign != "" || strip.EuroscopeSeenAt != nil || r.isAssigned(ctx, session.ID, strip.Callsign) {
			continue
		}
		if err := r.strips.Delete(ctx, session.ID, strip.Callsign); err != nil {
			return err
		}
	}
	return nil
}

func departurePushActive(strip *models.Strip) bool {
	if strip == nil {
		return false
	}
	state := ""
	if strip.State != nil {
		state = strings.TrimSpace(*strip.State)
	}
	return strings.EqualFold(strings.TrimSpace(strip.Bay), "PUSH") || strings.EqualFold(state, "PUSH")
}

type arrivalAssignmentState struct {
	exists                         bool
	stand, stage, source, ruleID   string
	matchedVariant, eta, expiresAt string
	conflictReason, observedStand  string
	tier, version                  int32
	id                             int64
	hasTier, manual, acknowledged  bool
}

func (r *Reconciler) processArrivalFlights(ctx context.Context, sessionID int32, strips map[string]*models.Strip, flights []Flight) error {
	if len(flights) == 0 {
		return nil
	}
	orderer, converge := r.arrivalLifecycle.(ArrivalLifecycleOrderer)
	if !converge {
		revision, err := r.reloadArrivalStrips(ctx, sessionID, strips, flights)
		if err != nil {
			return err
		}
		return r.processArrivalPass(withArrivalETASnapshot(ctx, sessionID, strips, flights, revision), sessionID, strips, flights)
	}

	assignments, err := r.loadArrivalAssignments(ctx, sessionID, flights)
	if err != nil {
		return err
	}
	// Read committed strip timing after assignments, immediately before
	// ordering. The write also checks this timing under the strip lock.
	revision, err := r.reloadArrivalStrips(ctx, sessionID, strips, flights)
	if err != nil {
		return err
	}
	for pass := 1; pass <= maxArrivalReconciliationPasses; pass++ {
		previousAssignments := snapshotArrivalAssignments(assignments, flights)
		previousStrips := snapshotArrivalStrips(strips, flights)
		passCtx := withArrivalETASnapshot(ctx, sessionID, strips, flights, revision)
		orderArrivalFlights(orderer, strips, assignments, flights)
		passErr := r.processArrivalPass(passCtx, sessionID, strips, flights)
		if passErr != nil && !errors.Is(passErr, ErrArrivalETAChanged) {
			return passErr
		}
		assignments, err = r.loadArrivalAssignments(ctx, sessionID, flights)
		if err != nil {
			return err
		}
		revision, err = r.reloadArrivalStrips(ctx, sessionID, strips, flights)
		if err != nil {
			return err
		}
		if passErr == nil && maps.Equal(previousAssignments, snapshotArrivalAssignments(assignments, flights)) &&
			maps.Equal(previousStrips, snapshotArrivalStrips(strips, flights)) {
			metrics.RecordSATReconciliationPasses(ctx, pass, false)
			if pass > 1 {
				slog.DebugContext(ctx, "SAT arrival reconciliation converged",
					slog.Int("session", int(sessionID)), slog.Int("passes", pass), slog.Int("arrivals", len(flights)))
			}
			return nil
		}
	}
	metrics.RecordSATReconciliationPasses(ctx, maxArrivalReconciliationPasses, true)
	return fmt.Errorf("SAT arrival reconciliation reached the fixed cap of %d passes", maxArrivalReconciliationPasses)
}

func orderArrivalFlights(orderer ArrivalLifecycleOrderer, strips map[string]*models.Strip, assignments map[string]*models.StandAssignment, flights []Flight) {
	priorities := make(map[string]int, len(flights))
	for _, flight := range flights {
		if strip := strips[flight.Callsign]; strip != nil {
			priorities[flight.Callsign] = orderer.ArrivalProcessingPriority(strip, arrivalFlightInfo(flight), assignments[flight.Callsign])
		}
	}
	sort.SliceStable(flights, func(i, j int) bool {
		left, right := flights[i].Callsign, flights[j].Callsign
		if priorities[left] != priorities[right] {
			return priorities[left] > priorities[right]
		}
		// Refresh existing commitments before selecting new ones at the same
		// priority because the changed timing can affect adjacent capacity.
		leftAssignment, rightAssignment := assignments[left], assignments[right]
		leftAssigned := leftAssignment != nil && strings.TrimSpace(leftAssignment.Stand) != ""
		rightAssigned := rightAssignment != nil && strings.TrimSpace(rightAssignment.Stand) != ""
		return leftAssigned && !rightAssigned
	})
}

type arrivalStripState struct {
	stand string
	eta   arrivalETATiming
}

func snapshotArrivalStrips(strips map[string]*models.Strip, flights []Flight) map[string]arrivalStripState {
	states := make(map[string]arrivalStripState, len(flights))
	for _, flight := range flights {
		strip := strips[flight.Callsign]
		if strip != nil {
			states[flight.Callsign] = arrivalStripState{
				stand: strings.TrimSpace(valueOrEmpty(strip.Stand)), eta: arrivalTiming(strip.ArrivalETA),
			}
		}
	}
	return states
}

func (r *Reconciler) reloadArrivalStrips(ctx context.Context, sessionID int32, strips map[string]*models.Strip, flights []Flight) (int64, error) {
	for attempt := 0; attempt < maxArrivalReconciliationPasses; attempt++ {
		before, err := r.strips.ArrivalETARevision(ctx, sessionID)
		if err != nil {
			return 0, err
		}
		if err := r.reloadArrivalStripValues(ctx, sessionID, strips, flights); err != nil {
			return 0, err
		}
		after, err := r.strips.ArrivalETARevision(ctx, sessionID)
		if err != nil {
			return 0, err
		}
		if before == after {
			return after, nil
		}
	}
	return 0, ErrArrivalETAChanged
}

func (r *Reconciler) reloadArrivalStripValues(ctx context.Context, sessionID int32, strips map[string]*models.Strip, flights []Flight) error {
	committed, err := r.strips.List(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("reload committed arrival strips: %w", err)
	}
	clear(strips)
	for _, strip := range committed {
		if strip != nil {
			strips[normalizeCallsign(strip.Callsign)] = strip
		}
	}
	// An AMAN projection can expire between the feed update and this reload.
	// Run the guarded VATSIM fallback against the committed AMAN value: it
	// writes a filed or live estimate, or clears the expired projection when
	// none exists, and keeps a projection AMAN refreshed meanwhile.
	now := r.now()
	for _, flight := range flights {
		strip := strips[flight.Callsign]
		if strip == nil || strip.ArrivalETA == nil || strip.ArrivalETA.Source != compatibility.ArrivalETASource ||
			compatibility.IsFresh(strip.ArrivalETA, now) {
			continue
		}
		changed, err := r.updateArrivalETAAt(ctx, sessionID, strip, flight, false, now)
		if err != nil {
			return fmt.Errorf("select fallback arrival ETA for %s: %w", flight.Callsign, err)
		}
		if changed {
			r.notify(sessionID, strip)
		}
	}
	// Apply freshness to the view used by this pass, including projections
	// published after the fallback pass.
	for key, strip := range strips {
		if eta := effectiveArrivalETA(strip.ArrivalETA, now); eta != strip.ArrivalETA {
			snapshot := *strip
			snapshot.ArrivalETA = eta
			strips[key] = &snapshot
		}
	}
	return nil
}

func (r *Reconciler) processArrivalPass(ctx context.Context, sessionID int32, strips map[string]*models.Strip, flights []Flight) error {
	for _, flight := range flights {
		strip := strips[flight.Callsign]
		if strip == nil {
			continue
		}
		if err := r.arrivalLifecycle.ProcessArrival(ctx, sessionID, strip, arrivalFlightInfo(flight)); err != nil {
			return err
		}
	}
	return nil
}

func snapshotArrivalAssignments(assignments map[string]*models.StandAssignment, flights []Flight) map[string]arrivalAssignmentState {
	states := make(map[string]arrivalAssignmentState, len(flights))
	for _, flight := range flights {
		states[flight.Callsign] = snapshotArrivalAssignment(assignments[flight.Callsign])
	}
	return states
}

func (r *Reconciler) loadArrivalAssignments(ctx context.Context, sessionID int32, flights []Flight) (map[string]*models.StandAssignment, error) {
	result := make(map[string]*models.StandAssignment, len(flights))
	if lister, ok := r.assignments.(reconciliationAssignmentLister); ok {
		assignments, err := lister.ListAssignments(ctx, sessionID)
		if err != nil {
			return nil, fmt.Errorf("list arrival assignments: %w", err)
		}
		for _, assignment := range assignments {
			if assignment != nil {
				result[normalizeCallsign(assignment.Callsign)] = assignment
			}
		}
		return result, nil
	}
	for _, flight := range flights {
		assignment, err := r.assignments.GetAssignment(ctx, sessionID, flight.Callsign)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("load arrival assignment state for %s: %w", flight.Callsign, err)
		}
		if assignment != nil {
			result[normalizeCallsign(flight.Callsign)] = assignment
		}
	}
	return result, nil
}

func snapshotArrivalAssignment(assignment *models.StandAssignment) arrivalAssignmentState {
	if assignment == nil {
		return arrivalAssignmentState{}
	}
	state := arrivalAssignmentState{
		exists: assignment.ID != 0 || assignment.Stand != "" || assignment.Stage != "",
		id:     assignment.ID,
		stand:  assignment.Stand, stage: assignment.Stage, source: assignment.Source,
		ruleID: valueOrEmpty(assignment.RuleID), matchedVariant: valueOrEmpty(assignment.MatchedVariant),
		eta: timeOrEmpty(assignment.ETA), expiresAt: timeOrEmpty(assignment.ExpiresAt),
		conflictReason: valueOrEmpty(assignment.ConflictReason), observedStand: valueOrEmpty(assignment.ObservedStand),
		manual: assignment.Manual, acknowledged: assignment.Acknowledged, version: assignment.Version,
	}
	if assignment.Tier != nil {
		state.tier, state.hasTier = *assignment.Tier, true
	}
	return state
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func timeOrEmpty(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func (r *Reconciler) updateArrivalETA(ctx context.Context, session int32, strip *models.Strip, flight Flight, writeLegacyETA bool) (bool, error) {
	return r.updateArrivalETAAt(ctx, session, strip, flight, writeLegacyETA, r.now())
}

func (r *Reconciler) updateArrivalETAAt(ctx context.Context, session int32, strip *models.Strip, flight Flight, writeLegacyETA bool, now time.Time) (bool, error) {
	freshAMAN := compatibility.IsFresh(strip.ArrivalETA, now)
	if !writeLegacyETA && freshAMAN {
		return false, nil
	}
	previous := strip.ArrivalETA
	expiredAMAN := previous != nil && previous.Source == compatibility.ArrivalETASource && !freshAMAN
	coordinates := r.airportCoordinates
	if r.coordinatesForAirport != nil {
		coordinates = r.coordinatesForAirport(flight.FlightPlan.Destination)
	}
	candidate, ok := calculateArrivalETA(now, flight, coordinates)
	if !ok {
		// VATSIM estimates survive missing feed fields. An expired AMAN
		// projection must be cleared before the stand lifecycle uses it.
		if expiredAMAN {
			return r.updateFallbackArrivalETA(ctx, session, strip, nil, now)
		}
		return false, nil
	}
	if expiredAMAN {
		// Hysteresis must not carry an expired AMAN timestamp into the fallback.
		previous = nil
	}
	accepted, changed := acceptedArrivalETA(previous, candidate)
	if !changed {
		return false, nil
	}
	if !writeLegacyETA {
		return r.updateFallbackArrivalETA(ctx, session, strip, &accepted, now)
	}
	if _, err := r.strips.UpdateArrivalETA(ctx, session, strip.Callsign, accepted); err != nil {
		return false, err
	}
	strip.ArrivalETA = &accepted
	return true, nil
}

func (r *Reconciler) updateFallbackArrivalETA(ctx context.Context, session int32, strip *models.Strip, fallback *models.ArrivalETA, now time.Time) (bool, error) {
	eta, changed, err := r.strips.UpdateFallbackArrivalETA(ctx, session, strip.Callsign, fallback, now)
	if err != nil {
		return false, err
	}
	strip.ArrivalETA = eta
	return changed, nil
}

func vatsimSource(flight Flight, snapshotTime time.Time) models.VatsimStripSource {
	seenAt := flight.LastUpdated
	if seenAt.IsZero() {
		seenAt = snapshotTime
	}
	return models.VatsimStripSource{
		FlightRules: flight.FlightPlan.FlightRules, FlightPlanEET: flight.FlightPlan.EnrouteDuration,
		CID: flight.CID, Revision: flight.FlightPlan.Revision, SeenAt: seenAt.UTC(),
		Origin: flight.FlightPlan.Origin, Destination: flight.FlightPlan.Destination,
		Alternate: flight.FlightPlan.Alternate, Route: flight.FlightPlan.Route,
		Remarks: flight.FlightPlan.Remarks, AssignedSquawk: flight.FlightPlan.AssignedSquawk,
		AircraftType: flight.FlightPlan.AircraftShort, Online: flight.Online(),
		Latitude: flight.Latitude, Longitude: flight.Longitude, Altitude: int32(flight.Altitude),
	}
}

func (r *Reconciler) newStrip(session *models.Session, flight Flight, seenAt time.Time, sequence int32) *models.Strip {
	bay := hiddenArrivalBay
	if strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Origin), strings.TrimSpace(session.Airport)) {
		bay = hiddenDepartureBay
	}
	strip := &models.Strip{Callsign: flight.Callsign, Session: session.ID, Bay: bay, Sequence: &sequence, HasFP: true}
	r.applyFlight(strip, flight, seenAt)
	return strip
}

func (r *Reconciler) applyFlight(strip *models.Strip, flight Flight, snapshotTime time.Time) bool {
	seenAt := flight.LastUpdated
	if seenAt.IsZero() {
		seenAt = snapshotTime
	}
	seenAt = seenAt.UTC()
	changed := false
	if strip.VatsimCID == nil || *strip.VatsimCID != flight.CID {
		strip.VatsimCID = ptr(flight.CID)
		changed = true
	}
	if strip.VatsimRevision == nil || *strip.VatsimRevision != flight.FlightPlan.Revision {
		strip.VatsimRevision = int64ptr(flight.FlightPlan.Revision)
		changed = true
	}
	if strip.VatsimSeenAt == nil || strip.VatsimSeenAt.Before(seenAt) {
		strip.VatsimSeenAt = timeptr(seenAt)
		changed = true
	}
	// Older plugins never supply flight rules, even in a newer observation.
	if flight.FlightPlan.FlightRules != "" && (strip.FlightRules == "" || strip.EuroscopeSeenAt == nil || !strip.EuroscopeSeenAt.After(seenAt)) {
		changed = setSourceString(strip, "flight_rules", &strip.FlightRules, flight.FlightPlan.FlightRules) || changed
	}
	if strip.EuroscopeSeenAt != nil && strip.EuroscopeSeenAt.After(seenAt) {
		return changed
	}

	if flight.FlightPlan.EnrouteDuration != "" {
		changed = setSourceString(strip, "flight_plan_eet", &strip.FlightPlanEET, flight.FlightPlan.EnrouteDuration) || changed
	}
	changed = setSourceString(strip, "origin", &strip.Origin, flight.FlightPlan.Origin) || changed
	changed = setSourceString(strip, "destination", &strip.Destination, flight.FlightPlan.Destination) || changed
	changed = setSourcePointer(strip, "alternative", &strip.Alternative, flight.FlightPlan.Alternate) || changed
	changed = setSourcePointer(strip, "route", &strip.Route, flight.FlightPlan.Route) || changed
	changed = setSourcePointer(strip, "remarks", &strip.Remarks, flight.FlightPlan.Remarks) || changed
	changed = setSourcePointer(strip, "assigned_squawk", &strip.AssignedSquawk, flight.FlightPlan.AssignedSquawk) || changed
	changed = setSourcePointer(strip, "aircraft_type", &strip.AircraftType, flight.FlightPlan.AircraftShort) || changed
	if flight.Online() {
		changed = setSourceFloat(strip, "position_latitude", &strip.PositionLatitude, flight.Latitude) || changed
		changed = setSourceFloat(strip, "position_longitude", &strip.PositionLongitude, flight.Longitude) || changed
		changed = setSourceInt(strip, "position_altitude", &strip.PositionAltitude, int32(flight.Altitude)) || changed
	}
	return changed
}

// RetainsStrip reports whether VATSIM or SAT is still responsible for keeping
// a strip alive after EuroScope disconnects it.
func (r *Reconciler) RetainsStrip(ctx context.Context, session int32, callsign string) bool {
	if r.isLiveSession(ctx, session) {
		_, ok := r.cache.Snapshot().FlightByCallsign(callsign)
		if ok {
			return true
		}
	}
	return r.isAssigned(ctx, session, callsign)
}

func (r *Reconciler) isLiveSession(ctx context.Context, sessionID int32) bool {
	sessions, err := r.sessions.List(ctx)
	if err != nil {
		return false
	}
	for _, session := range sessions {
		if session != nil && session.ID == sessionID {
			return isLiveSession(session)
		}
	}
	return false
}

func (r *Reconciler) isAssigned(ctx context.Context, session int32, callsign string) bool {
	assignment, err := r.assignments.GetAssignment(ctx, session, callsign)
	if err != nil || assignment == nil {
		return false
	}
	// The arrival lifecycle owns disconnect expiry. Retain the strip while the
	// assignment exists so CancelArrival can observe the persisted last-seen
	// position on every reconciliation until its grace period elapses.
	if assignment.ExpiresAt == nil {
		return true
	}
	now := r.now()
	return assignment.ExpiresAt.After(now)
}

func departureFlightInfo(flight Flight, snapshotTime time.Time) DepartureFlightInfo {
	var seenAt time.Time
	if flight.Online() {
		seenAt = flight.LastUpdated
		if seenAt.IsZero() {
			seenAt = snapshotTime
		}
		seenAt = seenAt.UTC()
	}
	return DepartureFlightInfo{
		SeenAt:       seenAt,
		Callsign:     flight.Callsign,
		CID:          flight.CID,
		Online:       flight.Online(),
		Revision:     flight.FlightPlan.Revision,
		Origin:       flight.FlightPlan.Origin,
		Destination:  flight.FlightPlan.Destination,
		AircraftType: flight.FlightPlan.AircraftShort,
		Latitude:     flight.Latitude,
		Longitude:    flight.Longitude,
	}
}

func arrivalFlightInfo(flight Flight) ArrivalFlightInfo {
	return ArrivalFlightInfo{
		Callsign:     flight.Callsign,
		CID:          flight.CID,
		Online:       flight.Online(),
		Revision:     flight.FlightPlan.Revision,
		Origin:       flight.FlightPlan.Origin,
		Destination:  flight.FlightPlan.Destination,
		AircraftType: flight.FlightPlan.AircraftShort,
	}
}

func (r *Reconciler) notify(session int32, strip *models.Strip) {
	if strip == nil || strip.EuroscopeSeenAt == nil {
		return
	}
	r.notifier.SendStripUpdate(session, strip.Callsign)
}

func nextSequence(strips []*models.Strip, flight Flight, airport string) int32 {
	bay := hiddenArrivalBay
	if strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Origin), airport) {
		bay = hiddenDepartureBay
	}
	return nextSequenceForBay(strips, bay)
}

// apiDepartureBay keeps departures known only through the VATSIM API out of all
// operational bays. Once EuroScope has supplied the strip, its operational bay
// wins and the reconciler no longer changes it.
func apiDepartureBay(strip *models.Strip, flight Flight, airport string) string {
	if strip == nil || strip.EuroscopeSeenAt != nil || strip.BoardState != nil {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Destination), airport) {
		if strip.Bay == hiddenCompletedDepartureBay {
			return hiddenArrivalBay
		}
		return ""
	}
	if !strings.EqualFold(strings.TrimSpace(flight.FlightPlan.Origin), airport) {
		return ""
	}
	// Completed departures can outlive their EuroScope presence while VATSIM
	// still reports them online. Never recycle their terminal bay into the
	// pre-operational DEP_HIDDEN lifecycle.
	if strip.Bay == hiddenCompletedDepartureBay {
		return ""
	}
	if strip.Bay != hiddenDepartureBay {
		return hiddenDepartureBay
	}
	return ""
}

func nextSequenceForBay(strips []*models.Strip, bay string) int32 {
	max := int32(0)
	for _, strip := range strips {
		if strip != nil && strip.Bay == bay && strip.Sequence != nil && *strip.Sequence > max {
			max = *strip.Sequence
		}
	}
	return max + reconciliationSequenceSpacing
}

func controllerModified(strip *models.Strip, field string) bool {
	for _, modified := range strip.ControllerModifiedFields {
		if strings.EqualFold(strings.TrimSpace(modified), field) {
			return true
		}
	}
	return false
}

func setSourceString(strip *models.Strip, field string, destination *string, value string) bool {
	if controllerModified(strip, field) || *destination == value {
		return false
	}
	*destination = value
	return true
}

func setSourcePointer(strip *models.Strip, field string, destination **string, value string) bool {
	if controllerModified(strip, field) || (*destination != nil && **destination == value) {
		return false
	}
	*destination = ptr(value)
	return true
}

func setSourceFloat(strip *models.Strip, field string, destination **float64, value float64) bool {
	if controllerModified(strip, field) || (*destination != nil && **destination == value) {
		return false
	}
	*destination = &value
	return true
}

func setSourceInt(strip *models.Strip, field string, destination **int32, value int32) bool {
	if controllerModified(strip, field) || (*destination != nil && **destination == value) {
		return false
	}
	*destination = &value
	return true
}

func ptr(value string) *string           { return &value }
func int64ptr(value int64) *int64        { return &value }
func timeptr(value time.Time) *time.Time { return &value }
