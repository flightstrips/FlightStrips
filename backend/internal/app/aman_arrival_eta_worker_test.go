package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/holdingclearance"
	"FlightStrips/internal/aman/operational"
	"FlightStrips/internal/frontend"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/services"
	"FlightStrips/internal/testutil"

	"github.com/stretchr/testify/require"
)

type stalledArrivalETAStore struct {
	arrivalETAStripStore
	started  chan struct{}
	release  chan struct{}
	canceled chan struct{}
	retrying chan struct{}
	scans    atomic.Int32
}

func (s *stalledArrivalETAStore) List(ctx context.Context, session int32) ([]*models.Strip, error) {
	scan := s.scans.Add(1)
	strips, err := s.arrivalETAStripStore.List(ctx, session)
	if scan == 1 && err == nil {
		close(s.started)
		select {
		case <-s.release:
		case <-ctx.Done():
			if s.canceled != nil {
				close(s.canceled)
			}
			return nil, ctx.Err()
		}
	}
	return strips, err
}

func (s *stalledArrivalETAStore) ProjectAMANArrivalETAs(writeCtx, commitCtx context.Context, session int32, airport string, revision aman.SequenceRevision, updates map[int32]models.ArrivalETA, now func() time.Time) ([]string, bool, error) {
	changed, retry, err := s.arrivalETAStripStore.ProjectAMANArrivalETAs(writeCtx, commitCtx, session, airport, revision, updates, now)
	if retry && s.retrying != nil {
		select {
		case s.retrying <- struct{}{}:
		default:
		}
	}
	return changed, retry, err
}

type testClearanceETAPlanner struct{ now time.Time }

func (p testClearanceETAPlanner) RefreshHoldingClearances(_ context.Context, state *aman.AirportState, _ []aman.Callsign) {
	flight := &state.Flights[0]
	prediction := *flight.Prediction
	level := *flight.HoldingClearance.ArrivalClearedAltitude
	prediction.OperationalTETA = p.now.Add(time.Duration(level/1000) * time.Minute)
	flight.Prediction = &prediction
}

func TestAMANArrivalETAWorkerDoesNotBlockClearanceOrOtherCommands(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	ctx := aman.WithSession(t.Context(), session)
	now := time.Now().UTC().Truncate(time.Second)
	clock := func() time.Time { return now }
	amanRepo := postgres.NewAMANRepository(pool)
	strips := postgres.NewStripRepository(pool)
	require.NoError(t, strips.Create(ctx, &models.Strip{
		Session: session, Callsign: "SAS123", Destination: "EKCH",
		Hold: "OLPIB", HoldType: "enroute", EuroscopeSeenAt: &now,
	}))
	require.NoError(t, strips.Create(ctx, &models.Strip{Session: session, Callsign: "SAS456", Destination: "EKCH"}))

	initial := aman.AirportState{
		SessionID: session, Airport: "EKCH", Revision: 1, GeneratedAt: now, PolicyVersion: "policy-v1",
		Mode: aman.ModeAuthoritative, Authoritative: true, RunwayGroups: []aman.RunwayGroupPolicy{},
		Flights: []aman.AMANFlight{{
			Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataFresh,
			FreezeReason: aman.FreezeNone, UpdatedAt: now,
			Prediction: &aman.Prediction{
				RawTETA: now.Add(20 * time.Minute), OperationalTETA: now.Add(20 * time.Minute),
				OperationalReason: aman.OperationalReasonSmoothed,
				GeneratedAt:       now, InputObservedAt: now, Confidence: aman.ConfidenceHigh,
				Publishable: true, DatasetVersion: "test", GeometryDigest: "test",
				ModelVersion: "test", ConfigVersion: "test", Sources: []string{},
			},
		}},
	}
	lateFlight := initial.Flights[0]
	lateFlight.Callsign = "SAS789"
	initial.Flights = append(initial.Flights, lateFlight)
	_, err := amanRepo.Commit(ctx, aman.StateCommit{State: initial})
	require.NoError(t, err)

	store := &stalledArrivalETAStore{
		arrivalETAStripStore: strips, started: make(chan struct{}), release: make(chan struct{}), retrying: make(chan struct{}, 1),
	}
	type notification struct {
		strip *models.Strip
		err   error
	}
	notified := make(chan notification, 3)
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, clock, func(ctx context.Context, session int32, callsign string) {
		strip, err := strips.GetByCallsign(ctx, session, callsign)
		select {
		case notified <- notification{strip, err}:
		case <-ctx.Done():
		}
	})
	ready := aman.ComponentHealth{Status: aman.HealthReady}
	health := aman.EvaluateTechnicalHealth(aman.ModeAuthoritative, ready, ready, ready, ready, ready, ready)
	transport := &amanTransport{arrivalETA: projection, health: testAMANHealthReporter{report: &health}, now: clock}
	stripService := services.NewStripService(strips)
	stripService.SetFrontendHub(&testutil.MockFrontendHub{})
	frontendHub, err := frontend.NewHub(frontend.HubDependencies{
		Strips: stripService, Authentication: services.NewTestAuthenticationService(), AMANState: transport,
	})
	require.NoError(t, err)
	transport.setHubs(frontendHub, nil)
	clearances, err := holdingclearance.New(holdingclearance.Dependencies{
		Repository: amanRepo, Publisher: transport, Planner: testClearanceETAPlanner{now}, Now: clock,
	})
	require.NoError(t, err)
	observer, err := operational.NewEuroScopeHoldingClearanceObserver(operational.EuroScopeHoldingClearanceObserverDependencies{
		Sink: clearances, Now: clock,
	})
	require.NoError(t, err)
	stripService.SetHoldingClearanceObserver(observer)

	application := &App{amanArrivalETA: projection}
	application.StartWorkers(ctx)
	t.Cleanup(func() { require.NoError(t, application.Close(context.Background())) })
	startCommand := func(command func() error) <-chan error {
		completed := make(chan error, 1)
		go func() { completed <- command() }()
		return completed
	}

	periodic := startCommand(func() error { return transport.PublishAMANAuthority(ctx, initial) })
	awaitETAWorker(t, store.started)
	require.NoError(t, strips.Create(ctx, &models.Strip{Session: session, Callsign: "SAS789", Destination: "EKCH", EuroscopeSeenAt: &now}))
	clearance := startCommand(func() error { return stripService.UpdateClearedAltitude(ctx, session, "SAS123", 7000) })
	unrelated := startCommand(func() error { return stripService.UpdateRequestedAltitude(ctx, session, "SAS456", 26000) })
	require.NoError(t, awaitETAWorker(t, clearance), "the clearance and its AMAN publication must finish while ETA I/O is stalled")
	require.NoError(t, awaitETAWorker(t, unrelated))
	require.NoError(t, awaitETAWorker(t, periodic), "periodic AMAN publication must also finish")
	require.NoError(t, awaitETAWorker(t, startCommand(func() error {
		return stripService.UpdateClearedAltitude(ctx, session, "SAS123", 8000)
	})))
	require.NoError(t, awaitETAWorker(t, startCommand(func() error {
		return transport.PublishAMANAuthority(ctx, initial)
	})), "a delayed publication of the initial revision must not displace the latest")

	committed, err := amanRepo.LoadAirportState(ctx, "EKCH")
	require.NoError(t, err)
	require.EqualValues(t, 3, committed.Revision)
	require.EqualValues(t, 8000, *committed.Flights[0].HoldingClearance.ArrivalClearedAltitude)
	strip, err := strips.GetByCallsign(ctx, session, "SAS456")
	require.NoError(t, err)
	require.EqualValues(t, 26000, *strip.RequestedAltitude)
	strip, err = strips.GetByCallsign(ctx, session, "SAS123")
	require.NoError(t, err)
	require.Nil(t, strip.ArrivalETA)
	require.Empty(t, notified)
	require.EqualValues(t, 1, store.scans.Load())

	close(store.release)
	update := awaitETAWorker(t, notified)
	require.NoError(t, update.err)
	require.Equal(t, "SAS123", update.strip.Callsign)
	require.NotNil(t, update.strip.ArrivalETA)
	require.Equal(t, now.Add(8*time.Minute), update.strip.ArrivalETA.Time)
	backfill := awaitETAWorker(t, notified)
	require.NoError(t, backfill.err)
	require.Equal(t, "SAS789", backfill.strip.Callsign, "the newer publication still needs a fresh scan for a strip created during the first pass")
	require.NotNil(t, backfill.strip.ArrivalETA)
	require.Equal(t, lateFlight.Prediction.OperationalTETA, backfill.strip.ArrivalETA.Time)
	strip, err = strips.GetByCallsign(ctx, session, "SAS123")
	require.NoError(t, err)
	require.NotNil(t, strip.ArrivalETA)
	require.Equal(t, now.Add(8*time.Minute), strip.ArrivalETA.Time)
	require.Equal(t, now, strip.ArrivalETA.CalculatedAt)
	require.EqualValues(t, 2, store.scans.Load(), "the latest pending revision gets its own backfill pass")
	require.Empty(t, notified)

	// A stand transaction can own the timing revision while the next ETA
	// batch arrives. The worker must retry once it is released, even when
	// the command was the last publisher.
	standTx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer standTx.Rollback(context.Background())
	_, err = standTx.Exec(ctx, "SELECT revision FROM arrival_eta_revisions WHERE session_id=$1 FOR SHARE", session)
	require.NoError(t, err)
	require.NoError(t, awaitETAWorker(t, startCommand(func() error {
		return stripService.UpdateClearedAltitude(ctx, session, "SAS123", 9000)
	})))
	awaitETAWorker(t, store.retrying)
	require.Empty(t, notified)
	require.NoError(t, standTx.Commit(ctx))
	retried := awaitETAWorker(t, notified)
	require.NoError(t, retried.err)
	require.Equal(t, "SAS123", retried.strip.Callsign)
	require.Equal(t, now.Add(9*time.Minute), retried.strip.ArrivalETA.Time)
}

func awaitETAWorker[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for ETA worker test")
		var zero T
		return zero
	}
}

func TestAMANArrivalETAWorkerDropsRemovedSessionAndStops(t *testing.T) {
	now := time.Now().UTC()
	store := &stalledArrivalETAStore{
		arrivalETAStripStore: &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1"}}},
		started:              make(chan struct{}),
		release:              make(chan struct{}),
		canceled:             make(chan struct{}),
	}
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now }, nil)
	health := aman.TechnicalHealth{AuthorityAllowed: true}
	state := aman.AirportState{
		SessionID: 7, Revision: 1,
		Flights: []aman.AMANFlight{{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)}},
	}
	app := &App{amanArrivalETA: projection}
	app.StartWorkers(t.Context())
	t.Cleanup(func() { require.NoError(t, app.Close(context.Background())) })
	projection.enqueue(state, health)
	awaitETAWorker(t, store.started)
	state.Revision++
	projection.enqueue(state, health)
	(&amanTransport{arrivalETA: projection}).RemoveSession(state.SessionID)
	awaitETAWorker(t, store.canceled)
	state.Revision++
	projection.enqueue(state, health)
	projection.mu.Lock()
	queued := len(projection.pending)
	projection.mu.Unlock()
	require.Zero(t, queued, "publications from a retired session must be rejected")

	shutdown := make(chan error, 1)
	go func() { shutdown <- app.Close(context.Background()) }()
	require.NoError(t, awaitETAWorker(t, shutdown))
	require.EqualValues(t, 1, store.scans.Load(), "removed session work must never restart")
	require.Empty(t, store.arrivalETAStripStore.(*fakeArrivalETAStore).updates)
}

func TestAMANArrivalETAWorkerRevokesWorkWhenAuthorityCloses(t *testing.T) {
	now := time.Now().UTC()
	store := &stalledArrivalETAStore{
		arrivalETAStripStore: &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1", EuroscopeSeenAt: &now}}},
		started:              make(chan struct{}),
		release:              make(chan struct{}),
		canceled:             make(chan struct{}),
	}
	notified := make(chan string, 2)
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now },
		func(_ context.Context, _ int32, callsign string) { notified <- callsign })
	healthy := aman.TechnicalHealth{AuthorityAllowed: true}
	state := aman.AirportState{
		SessionID: 7, Revision: 1,
		Flights: []aman.AMANFlight{{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)}},
	}
	projection.start(t.Context())
	t.Cleanup(projection.stop)
	projection.enqueue(state, healthy)
	awaitETAWorker(t, store.started)
	state.Revision++
	projection.enqueue(state, healthy)
	blockedTick := state
	blockedTick.Revision--
	projection.enqueue(blockedTick, aman.TechnicalHealth{AuthorityAllowed: false})
	awaitETAWorker(t, store.canceled)
	require.Empty(t, notified)

	// A tick can recover authority without changing the state revision.
	projection.enqueue(state, healthy)
	require.Equal(t, "SAS1", awaitETAWorker(t, notified))
	require.EqualValues(t, 2, store.scans.Load())
}

func TestAMANArrivalETAWorkerCloseCancelsAndJoinsNotification(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeArrivalETAStore{strips: []*models.Strip{{Callsign: "SAS1", EuroscopeSeenAt: &now}}}
	notifying, canceled := make(chan struct{}), make(chan struct{})
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now },
		func(ctx context.Context, _ int32, _ string) {
			close(notifying)
			<-ctx.Done()
			close(canceled)
		})
	app := &App{amanArrivalETA: projection}
	app.StartWorkers(t.Context())
	t.Cleanup(func() { require.NoError(t, app.Close(context.Background())) })
	projection.enqueue(aman.AirportState{
		SessionID: 7, Revision: 1,
		Flights: []aman.AMANFlight{{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)}},
	}, aman.TechnicalHealth{AuthorityAllowed: true})
	awaitETAWorker(t, notifying)

	shutdown := make(chan error, 1)
	go func() { shutdown <- app.Close(context.Background()) }()
	require.NoError(t, awaitETAWorker(t, shutdown))
	require.True(t, projection.closed)
	select {
	case <-canceled:
	default:
		t.Fatal("notification still running after application close")
	}
}

func TestAMANArrivalETAWorkerNotifiesCommittedBatchAfterAuthorityCloses(t *testing.T) {
	now := time.Now().UTC()
	store := &fakeArrivalETAStore{strips: []*models.Strip{
		{Callsign: "SAS1", EuroscopeSeenAt: &now}, {Callsign: "SAS2", EuroscopeSeenAt: &now},
	}}
	notifying, release := make(chan struct{}), make(chan struct{})
	notified := make(chan string, 2)
	projection := newAMANArrivalETAProjection(aman.ModeAuthoritative, store, func() time.Time { return now },
		func(ctx context.Context, _ int32, callsign string) {
			if callsign == "SAS1" {
				close(notifying)
				select {
				case <-release:
				case <-ctx.Done():
					return
				}
			}
			notified <- callsign
		})
	state := aman.AirportState{
		SessionID: 7, Revision: 1,
		Flights: []aman.AMANFlight{
			{Callsign: "SAS1", Prediction: amanETAPrediction(now.Add(time.Hour), now)},
			{Callsign: "SAS2", Prediction: amanETAPrediction(now.Add(time.Hour), now)},
		},
	}
	projection.start(t.Context())
	t.Cleanup(projection.stop)
	projection.enqueue(state, aman.TechnicalHealth{AuthorityAllowed: true})
	awaitETAWorker(t, notifying)
	projection.enqueue(state, aman.TechnicalHealth{AuthorityAllowed: false})
	close(release)
	require.Equal(t, "SAS1", awaitETAWorker(t, notified))
	require.Equal(t, "SAS2", awaitETAWorker(t, notified))
}
