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

type arrivalETAStripStore interface {
	List(ctx context.Context, session int32) ([]*models.Strip, error)
	UpdateArrivalETA(ctx context.Context, session int32, callsign string, eta models.ArrivalETA) (int64, error)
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
	version     arrivalETAVersion
	predictions []arrivalETAPrediction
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

	mu            sync.Mutex
	latest        map[int32]arrivalETAVersion
	pending       map[int32]arrivalETAJob
	order         []int32
	wake          chan struct{}
	activeSession int32
	cancelActive  context.CancelFunc
	cancelWorker  context.CancelFunc
	done          chan struct{}
	closed        bool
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
		if p.projectNext(ctx) {
			continue
		}
		select {
		case <-ctx.Done():
		case <-p.wake:
		}
	}
}

func (p *amanArrivalETAProjection) projectNext(parent context.Context) bool {
	p.mu.Lock()
	if p.closed || parent.Err() != nil || len(p.order) == 0 {
		p.mu.Unlock()
		return false
	}
	session := p.order[0]
	p.order = p.order[1:]
	job := p.pending[session]
	delete(p.pending, session)
	ctx, cancel := context.WithCancel(parent)
	p.activeSession, p.cancelActive = session, cancel
	p.mu.Unlock()

	p.project(ctx, job)
	cancel()

	p.mu.Lock()
	p.activeSession, p.cancelActive = 0, nil
	p.mu.Unlock()
	return true
}

func (p *amanArrivalETAProjection) project(ctx context.Context, job arrivalETAJob) {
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
	// A publisher can be delayed after sampling health, and a queued job
	// may outlive that sample. Recheck authority before starting writes.
	if p.authorityAllowed != nil && !p.authorityAllowed(aman.WithSession(ctx, job.session)) {
		return
	}
	for _, prediction := range job.predictions {
		// A newer eligible publication replaces pending work. Let this pass
		// finish so sustained publications cannot starve the projection.
		if ctx.Err() != nil {
			return
		}
		strip := current[prediction.callsign]
		now := p.now().UTC()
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
		if sameArrivalETA(stored, &prediction.eta) && !stored.CalculatedAt.Before(now.Add(-amanArrivalETARefreshAfter)) {
			continue
		}
		updated, err := p.store.UpdateArrivalETA(ctx, job.session, strip.Callsign, prediction.eta)
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "AMAN arrival ETA projection failed", "session", job.session, "callsign", strip.Callsign, "error", err)
			}
			continue
		}
		if updated != 0 && p.notify != nil && strip.EuroscopeSeenAt != nil && ctx.Err() == nil {
			p.notify(ctx, job.session, strip.Callsign)
		}
	}
}

func (p *amanArrivalETAProjection) forgetSession(session int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Session IDs are never reused. Reject any in-flight publisher that still
	// holds a session snapshot from before deletion.
	p.latest[session] = arrivalETAVersion{removed: true}
	p.discardWork(session)
}

func (p *amanArrivalETAProjection) discardWork(session int32) {
	if _, pending := p.pending[session]; pending {
		delete(p.pending, session)
		p.order = slices.DeleteFunc(p.order, func(queued int32) bool { return queued == session })
	}
	if p.activeSession == session {
		p.cancelActive()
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
