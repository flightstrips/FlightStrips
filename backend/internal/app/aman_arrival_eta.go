package app

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/compatibility"
	"FlightStrips/internal/models"
)

// Refresh unchanged AMAN ETAs well before the stored prediction expires.
const amanArrivalETARefreshAfter = compatibility.FreshFor / 2
const amanArrivalETAMaxRetries = 10

type arrivalETAStripStore interface {
	List(ctx context.Context, session int32) ([]*models.Strip, error)
	ProjectAMANArrivalETAs(writeCtx, commitCtx context.Context, session int32, airport string, revision aman.SequenceRevision, updates map[int32]models.ArrivalETA, now func() time.Time) (changed []string, retry bool, err error)
}

type arrivalETAPrediction struct {
	callsign string
	eta      models.ArrivalETA
}

type arrivalETAVersion struct {
	revision    aman.SequenceRevision
	generatedAt time.Time
	removed     bool
}

func (v arrivalETAVersion) olderThan(other arrivalETAVersion) bool {
	return v.revision < other.revision || v.revision == other.revision && v.generatedAt.Before(other.generatedAt)
}

type arrivalETAJob struct {
	session     int32
	airport     string
	version     arrivalETAVersion
	predictions []arrivalETAPrediction
	retries     int
	readyAt     time.Time
}

// amanArrivalETAProjection projects operational TETAs for stand planning.
// One application worker owns all I/O. Publishers only replace pending work
// for their session, preserving its queue position so busy sessions yield.
type amanArrivalETAProjection struct {
	mode             aman.RolloutMode
	store            arrivalETAStripStore
	now              func() time.Time
	notify           func(context.Context, int32, string)
	authorityAllowed func(context.Context) bool

	mu                  sync.Mutex
	latest              map[int32]arrivalETAVersion
	pending             map[int32]arrivalETAJob
	order               []int32
	wake                chan struct{}
	activeSession       int32
	cancelActiveWrite   context.CancelFunc
	cancelActiveSession context.CancelFunc
	cancelWorker        context.CancelFunc
	done                chan struct{}
	closed              bool
}

func newAMANArrivalETAProjection(mode aman.RolloutMode, store arrivalETAStripStore, now func() time.Time, notify func(context.Context, int32, string)) *amanArrivalETAProjection {
	return &amanArrivalETAProjection{
		mode: mode, store: store, now: now, notify: notify,
		latest:  make(map[int32]arrivalETAVersion),
		pending: make(map[int32]arrivalETAJob),
		wake:    make(chan struct{}, 1),
	}
}

func (p *amanArrivalETAProjection) enqueue(state aman.AirportState, health aman.TechnicalHealth) {
	if state.SessionID <= 0 {
		return
	}
	job := arrivalETAJob{
		session: state.SessionID,
		airport: state.Airport,
		version: arrivalETAVersion{revision: state.Revision, generatedAt: state.GeneratedAt},
	}
	// Capture only the immutable values the worker needs. It checks freshness
	// at write time, since a prediction can expire while it waits in the queue.
	if health.AuthorityAllowed {
		for _, flight := range state.Flights {
			eta := compatibility.ProjectArrivalETA(p.mode, flight.Prediction, time.Time{}, 0)
			if eta != nil {
				job.predictions = append(job.predictions, arrivalETAPrediction{normalizeAMANCallsign(flight.Callsign), *eta})
			}
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	previous := p.latest[job.session]
	if p.closed || previous.removed {
		return
	}
	if !health.AuthorityAllowed {
		// Health was observed at publication time. It can revoke work even
		// when the publishing tick loaded an older revision.
		if !job.version.olderThan(previous) {
			p.latest[job.session] = job.version
		}
		p.discardWork(job.session)
		return
	}
	if job.version.olderThan(previous) {
		return
	}
	p.latest[job.session] = job.version
	if len(job.predictions) == 0 {
		// A state without predictions leaves existing ETAs to expire.
		p.discardWork(job.session)
		return
	}
	if _, pending := p.pending[job.session]; !pending {
		p.order = append(p.order, job.session)
	}
	p.pending[job.session] = job
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *amanArrivalETAProjection) start(parent context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.done != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	p.cancelWorker = cancel
	p.done = make(chan struct{})
	go p.run(ctx)
}

func (p *amanArrivalETAProjection) stop() {
	p.mu.Lock()
	p.closed = true
	clear(p.pending)
	p.order = nil
	if p.cancelWorker != nil {
		p.cancelWorker()
	}
	done := p.done
	p.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (p *amanArrivalETAProjection) run(ctx context.Context) {
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.closed = true
		p.cancelWorker()
		clear(p.pending)
		p.order = nil
		close(p.done)
	}()
	for ctx.Err() == nil {
		worked, nextRetry := p.projectNext(ctx)
		if worked {
			continue
		}
		var timer *time.Timer
		var retry <-chan time.Time
		if !nextRetry.IsZero() {
			timer = time.NewTimer(time.Until(nextRetry))
			retry = timer.C
		}
		select {
		case <-ctx.Done():
		case <-p.wake:
		case <-retry:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (p *amanArrivalETAProjection) projectNext(parent context.Context) (bool, time.Time) {
	p.mu.Lock()
	if p.closed || parent.Err() != nil {
		p.mu.Unlock()
		return false, time.Time{}
	}
	now := time.Now()
	var nextRetry time.Time
	for index, session := range p.order {
		job := p.pending[session]
		if job.readyAt.After(now) {
			if nextRetry.IsZero() || job.readyAt.Before(nextRetry) {
				nextRetry = job.readyAt
			}
			continue
		}
		p.order = slices.Delete(p.order, index, index+1)
		delete(p.pending, session)

		// Revoking authority cancels writes. After a successful commit its
		// notifications belong to the session until it is removed or stopped.
		notifyCtx, cancelSession := context.WithCancel(parent)
		writeCtx, cancelWrite := context.WithCancel(notifyCtx)
		p.activeSession, p.cancelActiveWrite, p.cancelActiveSession = session, cancelWrite, cancelSession
		p.mu.Unlock()

		p.project(writeCtx, notifyCtx, job)
		cancelSession()

		p.mu.Lock()
		p.activeSession, p.cancelActiveWrite, p.cancelActiveSession = 0, nil, nil
		p.mu.Unlock()
		return true, time.Time{}
	}
	p.mu.Unlock()
	return false, nextRetry
}

func (p *amanArrivalETAProjection) project(ctx, notifyCtx context.Context, job arrivalETAJob) {
	if ctx.Err() != nil {
		return
	}
	strips, err := p.store.List(ctx, job.session)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "AMAN arrival ETA projection failed to list strips", "session", job.session, "error", err)
		}
		return
	}
	current := make(map[string]*models.Strip, len(strips))
	for _, strip := range strips {
		if strip != nil {
			current[normalizeAMANCallsign(strip.Callsign)] = strip
		}
	}
	// Use a newer revision that arrived during the scan. The database checks
	// the revision again for the batch, so a busy session can use this scan
	// without repeatedly attempting writes for publications it has outgrown.
	// Keep the newer job queued for a fresh scan to cover strips created or
	// replaced after this read, and recovery after canceling the active job.
	p.mu.Lock()
	if pending, ok := p.pending[job.session]; ctx.Err() == nil && ok && job.version.olderThan(pending.version) {
		job = pending
	}
	p.mu.Unlock()
	if ctx.Err() != nil {
		return
	}

	now := p.now().UTC()
	updates := make(map[int32]models.ArrivalETA)
	for _, prediction := range job.predictions {
		strip := current[prediction.callsign]
		if strip == nil || !compatibility.IsFresh(&prediction.eta, now) {
			continue
		}
		// Updates without a usable AMAN prediction are left to VATSIM fallback.
		// Within one revision, never replace a newer prediction with an older one.
		stored := strip.ArrivalETA
		if stored != nil && stored.Source == compatibility.ArrivalETASource &&
			stored.CalculatedAt.After(prediction.eta.CalculatedAt) {
			continue
		}
		if sameArrivalETA(stored, &prediction.eta) && (stored.CalculatedAt.Equal(prediction.eta.CalculatedAt) ||
			!stored.CalculatedAt.Before(now.Add(-amanArrivalETARefreshAfter))) {
			continue
		}
		if pending, exists := updates[strip.ID]; !exists || !pending.CalculatedAt.After(prediction.eta.CalculatedAt) {
			updates[strip.ID] = prediction.eta
		}
	}
	if len(updates) == 0 || ctx.Err() != nil {
		return
	}
	// A publisher can be delayed after sampling health, and a queued job
	// may outlive that sample. Recheck authority before starting writes.
	if p.authorityAllowed != nil && !p.authorityAllowed(aman.WithSession(ctx, job.session)) {
		return
	}
	changed, retry, err := p.store.ProjectAMANArrivalETAs(ctx, notifyCtx, job.session, job.airport, job.version.revision, updates, p.now)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "AMAN arrival ETA projection failed", "session", job.session, "error", err)
		}
		return
	}
	if retry {
		p.retry(ctx, job)
	}
	for _, callsign := range changed {
		if p.notify == nil || notifyCtx.Err() != nil {
			return
		}
		p.notify(notifyCtx, job.session, callsign)
	}
}

func (p *amanArrivalETAProjection) retry(ctx context.Context, job arrivalETAJob) {
	if job.retries >= amanArrivalETAMaxRetries {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	latest := p.latest[job.session]
	if p.closed || ctx.Err() != nil || latest.removed || job.version.olderThan(latest) {
		return
	}
	if _, pending := p.pending[job.session]; pending {
		return
	}
	job.readyAt = time.Now().Add(min(100*time.Millisecond<<job.retries, 2*time.Second))
	job.retries++
	p.pending[job.session] = job
	p.order = append(p.order, job.session)
}

func (p *amanArrivalETAProjection) forgetSession(session int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Session IDs are never reused. Reject any in-flight publisher that still
	// holds a session snapshot from before deletion.
	p.latest[session] = arrivalETAVersion{removed: true}
	p.discardWork(session)
	if p.activeSession == session {
		p.cancelActiveSession()
	}
}

func (p *amanArrivalETAProjection) discardWork(session int32) {
	if _, pending := p.pending[session]; pending {
		delete(p.pending, session)
		p.order = slices.DeleteFunc(p.order, func(queued int32) bool { return queued == session })
	}
	if p.activeSession == session {
		p.cancelActiveWrite()
	}
}

func sameArrivalETA(existing, projected *models.ArrivalETA) bool {
	return existing != nil && !existing.Time.IsZero() &&
		existing.Time.Equal(projected.Time) && existing.Source == projected.Source
}

func normalizeAMANCallsign(callsign string) string {
	return strings.ToUpper(strings.TrimSpace(callsign))
}

func (p *amanTransport) enqueueArrivalETAs(state aman.AirportState, health aman.TechnicalHealth) {
	if p.arrivalETA != nil {
		p.arrivalETA.enqueue(state, health)
	}
}
