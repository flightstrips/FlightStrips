package services

import (
	"context"
	"errors"
	"testing"

	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestAssumeStripCoordination_LatestEsArrivalReplacesEarlierTowerTargets(t *testing.T) {
	ctx := t.Context()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "ARRIVAL", nil)
	const callsign, final, tower = "SAS407", "120.205", "118.105"
	testdata.SeedTestStrip(t, queries, session, callsign)
	_, err := pool.Exec(ctx, `UPDATE strips SET origin='ESSA', destination='EKCH', bay=$1, owner=$2
		WHERE session=$3 AND callsign=$4`, shared.BAY_FINAL, final, session, callsign)
	require.NoError(t, err)

	strips := postgres.NewStripRepository(pool)
	coords := postgres.NewCoordinationRepository(pool)
	es := &testutil.MockEuroscopeHub{}
	svc := NewStripService(strips, WithCoordinationStore(coords),
		WithStripEventPublisher(&testutil.MockFrontendHub{}), WithEuroscopeCommander(es))
	for _, target := range []string{"118.580", "119.355", "118.580"} {
		require.NoError(t, svc.CreateEsArrivalCoordination(ctx, session, callsign, "126.655", target, strPtr("old")))
	}
	require.NoError(t, svc.CreateEsArrivalCoordination(ctx, session, callsign, final, tower, strPtr("A_TWR")))

	require.ErrorContains(t, svc.AssumeStripCoordination(ctx, session, callsign, "118.580"), "not transferred to you")
	require.NoError(t, svc.AssumeStripCoordination(ctx, session, callsign, tower))
	strip, err := strips.GetByCallsign(ctx, session, callsign)
	require.NoError(t, err)
	require.Equal(t, tower, *strip.Owner)
	require.Equal(t, []string{final}, strip.PreviousOwners)
	require.Equal(t, []testutil.AssumeOnlyCall{{Session: session, Cid: "A_TWR", Callsign: callsign}}, es.AssumeOnlys)
	pending, err := coords.ListBySession(ctx, session)
	require.NoError(t, err)
	require.Empty(t, pending, "acceptance must not expose an older handoff")
}

func TestAutomaticAcceptancePreservesReplacedEsHandoff(t *testing.T) {
	for _, trigger := range []string{"touchdown", "tracking change"} {
		t.Run(trigger, func(t *testing.T) {
			ctx := t.Context()
			pool, queries := testdata.SetupTestDB(t)
			session := testdata.SeedTestSessionNamedWithSectors(t, queries, "ARRIVAL", nil)
			const callsign, final, towerA, towerB = "SAS407", "120.205", "118.105", "119.355"
			testdata.SeedTestStrip(t, queries, session, callsign)
			_, err := pool.Exec(ctx, `UPDATE strips SET origin='ESSA', destination='EKCH', bay=$1, owner=$2 WHERE session=$3 AND callsign=$4`,
				shared.BAY_RWY_ARR, final, session, callsign)
			require.NoError(t, err)
			strips := postgres.NewStripRepository(pool)
			strip, err := strips.GetByCallsign(ctx, session, callsign)
			require.NoError(t, err)
			coords := postgres.NewCoordinationRepository(pool)
			handoff := models.Coordination{Session: session, StripID: strip.ID, FromEs: true,
				FromPosition: final, ToPosition: towerA, EsHandoverCid: strPtr("old")}
			require.NoError(t, coords.Create(ctx, &handoff))

			// Replace A's handoff after the initial read, before acceptance commits.
			store := &testutil.MockCoordinationRepository{
				GetByStripIDFn: func(ctx context.Context, session, id int32) (*models.Coordination, error) {
					observed, err := coords.GetByStripID(ctx, session, id)
					require.NoError(t, err)
					if observed.ToPosition == towerA {
						handoff.ToPosition, handoff.EsHandoverCid = towerB, strPtr("new")
						require.NoError(t, coords.Create(ctx, &handoff))
					}
					return observed, nil
				},
			}
			controllers := &testutil.MockControllerRepository{
				GetByCallsignFn: func(_ context.Context, _ int32, callsign string) (*models.Controller, error) {
					if callsign == "EKCH_D_TWR" {
						return &models.Controller{Position: towerB}, nil
					}
					return &models.Controller{Position: towerA}, nil
				},
			}
			hub, es := &testutil.MockFrontendHub{}, &testutil.MockEuroscopeHub{}
			svc := NewStripService(strips, WithCoordinationStore(store), WithControllerReader(controllers),
				WithStripEventPublisher(hub), WithEuroscopeCommander(es))
			if trigger == "touchdown" {
				svc.autoAcceptPendingCoordination(ctx, session, strip)
			} else {
				require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKCH_A_TWR"))
				// A repeated report from A now sees B's handoff on its first read.
				require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKCH_A_TWR"))
			}
			current, err := strips.GetByCallsign(ctx, session, callsign)
			require.NoError(t, err)
			require.Equal(t, final, *current.Owner)
			pending, err := coords.GetByStripID(ctx, session, strip.ID)
			require.NoError(t, err)
			require.Equal(t, towerB, pending.ToPosition)
			require.Empty(t, hub.CoordinationAssumes)
			require.Empty(t, hub.OwnersUpdates)
			require.Empty(t, es.AssumeOnlys)

			require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKCH_D_TWR"))
			current, err = strips.GetByCallsign(ctx, session, callsign)
			require.NoError(t, err)
			require.Equal(t, towerB, *current.Owner)
			_, err = coords.GetByStripID(ctx, session, strip.ID)
			require.ErrorIs(t, err, pgx.ErrNoRows)
		})
	}
}

func TestTrackingAirborneAfterFrontendAssume(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.105", Section: "TWR"},
		{Name: "EKCH_W_APP", Frequency: "119.805", Section: "APP"},
		{Name: "EKCH_K_DEP", Frequency: "124.980", Section: "DEP"},
		{Name: "EKDK_B_CTR", Frequency: "121.380", Section: "CTR"},
	}))
	for _, tc := range []struct {
		name        string
		target      string
		tracker     string
		arrival     bool
		replacement bool
		retracked   bool
		wantBay     string
	}{
		{name: "accepted by tracker", target: "121.380", tracker: "EKDK_B_CTR", wantBay: shared.BAY_HIDDEN_DEP},
		{name: "accepted by approach", target: "119.805", tracker: "EKCH_W_APP", wantBay: shared.BAY_HIDDEN_DEP},
		{name: "transferred again", target: "119.805", tracker: "EKCH_W_APP", replacement: true, wantBay: shared.BAY_AIRBORNE},
		{name: "tracker changed", target: "119.805", tracker: "EKCH_W_APP", retracked: true, wantBay: shared.BAY_AIRBORNE},
		{name: "missed approach DEP fallback", target: "124.980", tracker: "EKCH_K_DEP", arrival: true, wantBay: shared.BAY_ARR_HIDDEN},
		{name: "missed approach CTR fallback", target: "121.380", tracker: "EKDK_B_CTR", arrival: true, wantBay: shared.BAY_ARR_HIDDEN},
		{name: "missed approach transferred again", target: "124.980", tracker: "EKCH_K_DEP", arrival: true, replacement: true, wantBay: shared.BAY_AIRBORNE},
		{name: "missed approach accepted by APP", target: "119.805", tracker: "EKCH_W_APP", arrival: true, wantBay: shared.BAY_FINAL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			pool, queries := testdata.SetupTestDB(t)
			session := testdata.SeedTestSessionNamedWithSectors(t, queries, "AIRBORNE", nil)
			const callsign, tower = "SAS123", "118.105"
			testdata.SeedTestStrip(t, queries, session, callsign)
			origin, destination := "EKCH", "ESSA"
			if tc.arrival {
				origin, destination = destination, origin
			}
			_, err := pool.Exec(ctx, `UPDATE strips SET bay=$1, owner=$2, origin=$3, destination=$4 WHERE session=$5 AND callsign=$6`,
				shared.BAY_AIRBORNE, tower, origin, destination, session, callsign)
			require.NoError(t, err)
			strips := postgres.NewStripRepository(pool)
			coords := postgres.NewCoordinationRepository(pool)
			hub := &testutil.MockFrontendHub{}
			sessions := postgres.NewSessionRepository(pool)
			frontend := NewStripService(strips, WithCoordinationStore(coords), WithSessionReader(sessions), WithStripEventPublisher(hub))
			require.NoError(t, frontend.CreateCoordinationTransfer(ctx, session, callsign, tower, tc.target))

			// Let the frontend win after tracking reads the handoff but before it commits.
			store := &testutil.MockCoordinationRepository{
				GetByStripIDFn: func(ctx context.Context, session, id int32) (*models.Coordination, error) {
					observed, err := coords.GetByStripID(ctx, session, id)
					if err == nil && observed.ToPosition == tc.target {
						require.NoError(t, frontend.AssumeStripCoordination(ctx, session, callsign, tc.target))
						if tc.replacement {
							require.NoError(t, frontend.CreateCoordinationTransfer(ctx, session, callsign, tc.target, "121.380"))
						}
						if tc.retracked {
							_, err := strips.UpdateTrackingController(ctx, session, callsign, "EKDK_B_CTR")
							require.NoError(t, err)
						}
					}
					return observed, err
				},
			}
			controllers := &testutil.MockControllerRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Controller, error) {
					return &models.Controller{Position: tc.target}, nil
				},
			}
			tracking := NewStripService(strips, WithCoordinationStore(store), WithControllerReader(controllers),
				WithSessionReader(sessions), WithStripEventPublisher(hub))
			require.NoError(t, tracking.HandleTrackingControllerChanged(ctx, session, callsign, tc.tracker))
			current, err := strips.GetByCallsign(ctx, session, callsign)
			require.NoError(t, err)
			require.Equal(t, tc.wantBay, current.Bay)
			require.Equal(t, tc.target, *current.Owner)
			if tc.wantBay == shared.BAY_FINAL {
				require.NotContains(t, current.PreviousOwners, tower)
			} else {
				require.Equal(t, []string{tower}, current.PreviousOwners)
			}
			require.Len(t, hub.CoordinationAssumes, 1)
			pending, err := coords.GetByStripID(ctx, session, current.ID)
			if tc.replacement {
				require.NoError(t, err)
				require.Equal(t, "121.380", pending.ToPosition)
			} else {
				require.ErrorIs(t, err, pgx.ErrNoRows)
			}
			if tc.wantBay != shared.BAY_AIRBORNE {
				require.Len(t, hub.BayEvents, 1)
				require.Equal(t, tc.wantBay, hub.BayEvents[0].Bay)
				require.Equal(t, *current.Sequence, hub.BayEvents[0].Sequence)
			} else {
				require.Empty(t, hub.BayEvents)
			}
		})
	}
}

func TestAssumeStripCoordination_CompletedAssumptionDoesNotTouchNewCoordination(t *testing.T) {
	for _, pending := range []string{"none", "outgoing", "tag request"} {
		t.Run(pending, func(t *testing.T) {
			position := "118.580"
			strip := &models.Strip{ID: 70, Callsign: "DLH9TK", Owner: &position, Version: 2}
			// Any mutation of coordination or ownership would panic.
			repo := &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
			}
			hub := &testutil.MockFrontendHub{}
			svc := newWorkflowTestService(repo)
			svc.SetFrontendHub(hub)
			svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
				GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) {
					if pending == "none" {
						return nil, pgx.ErrNoRows
					}
					return &models.Coordination{ID: 1, StripID: strip.ID, FromPosition: position, ToPosition: "121.730", IsTagRequest: pending == "tag request"}, nil
				},
			})
			for range 8 {
				require.NoError(t, svc.AssumeStripCoordination(context.Background(), 1, "DLH9TK", position))
			}
			require.Empty(t, hub.CoordinationAssumes, "do not publish an assume that could clear a newer transfer")
			require.Equal(t, int32(2), strip.Version)
		})
	}
}

func TestAssumeStripCoordination_PublishesCommitWhenValidationReevaluationFails(t *testing.T) {
	const position = "118.580"
	strip := &models.Strip{ID: 70, Callsign: "DLH9TK", Version: 2, NextOwners: []string{position, "121.730"}}
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
		CommitStripAssumptionFn: func(_ context.Context, _ int32, _ *models.Strip, _ *models.Coordination, owner string, nextOwners, _ []string) (bool, error) {
			require.Equal(t, position, owner)
			require.Equal(t, []string{"121.730"}, nextOwners)
			return true, nil
		},
	}
	hub := &testutil.MockFrontendHub{}
	service := newWorkflowTestService(repo)
	service.SetFrontendHub(hub)
	service.SetCoordinationRepo(&testutil.MockCoordinationRepository{
		GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) { return nil, pgx.ErrNoRows },
	})
	reevaluationFailed := false
	service.SetSessionRepo(&testutil.MockSessionRepository{
		GetByIDFn: func(context.Context, int32) (*models.Session, error) {
			reevaluationFailed = true
			return nil, errors.New("session read failed")
		},
	})

	require.NoError(t, service.AssumeStripCoordination(t.Context(), 1, strip.Callsign, position))
	require.True(t, reevaluationFailed)
	require.Equal(t, []testutil.CoordinationAssumeCall{{Session: 1, Callsign: strip.Callsign, Position: position}}, hub.CoordinationAssumes)
	require.Len(t, hub.OwnersUpdates, 1)
	require.Equal(t, position, hub.OwnersUpdates[0].Owner)
	require.Equal(t, []string{"121.730"}, hub.OwnersUpdates[0].NextOwners)
}

func TestAssumeStripCoordination_CurrentOwnerAcceptsIncomingEsCoordination(t *testing.T) {
	position := "118.580"
	strip := &models.Strip{ID: 70, Callsign: "DLH9TK", Owner: &position, Version: 2}
	var pending *models.Coordination
	deleted := false
	coordRepo := &testutil.MockCoordinationRepository{
		CreateFn: func(_ context.Context, coordination *models.Coordination) error {
			pending = coordination
			pending.ID = 7
			return nil
		},
		GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) {
			if pending == nil {
				return nil, pgx.ErrNoRows
			}
			return pending, nil
		},
		DeleteFn: func(_ context.Context, id int32) error {
			require.Equal(t, int32(7), id)
			pending = nil
			deleted = true
			return nil
		},
	}
	repo := &testutil.MockStripRepository{
		GetByCallsignFn:            func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
		SetNextAndPreviousOwnersFn: func(context.Context, int32, string, []string, []string) error { return nil },
		SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, _ int32) (int64, error) {
			require.Equal(t, position, *owner)
			return 1, nil
		},
	}
	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(repo)
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)
	// With no ES commander, owned arrival coordination uses this backend fallback.
	require.NoError(t, svc.CreateEsArrivalCoordination(t.Context(), 1, strip.Callsign, "119.805", position, nil))
	require.NoError(t, svc.AssumeStripCoordination(t.Context(), 1, strip.Callsign, position))
	require.True(t, deleted)
	require.Nil(t, pending)
	require.Len(t, hub.CoordinationAssumes, 1)
	require.NoError(t, svc.AssumeStripCoordination(t.Context(), 1, strip.Callsign, position))
	require.Len(t, hub.CoordinationAssumes, 1, "a subsequent duplicate remains a no-op")
}

func TestAssumeStripCoordination_AcceptsValidatedIncomingInsteadOfNewOutgoing(t *testing.T) {
	position := "118.580"
	strip := &models.Strip{ID: 70, Callsign: "DLH9TK", Owner: &position, Version: 2}
	incoming := &models.Coordination{ID: 7, Session: 1, StripID: strip.ID, FromPosition: "119.805", ToPosition: position}
	outgoing := &models.Coordination{ID: 8, Session: 1, StripID: strip.ID, FromPosition: position, ToPosition: "121.730"}
	pending := map[int32]*models.Coordination{incoming.ID: incoming}
	stripReads, coordinationReads := 0, 0
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			stripReads++
			if stripReads == 2 {
				// A new transfer is inserted after the assume guard selected the
				// incoming coordination, but before acceptance refreshes the strip.
				pending[outgoing.ID] = outgoing
			}
			return strip, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, _ []string, previous []string) error {
			require.Equal(t, []string{incoming.FromPosition}, previous)
			return nil
		},
		SetOwnerFn: func(context.Context, int32, string, *string, int32) (int64, error) { return 1, nil },
	}
	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) {
			coordinationReads++
			if coordinationReads == 1 {
				return incoming, nil
			}
			// Without an ORDER BY, a second lookup may return the new row.
			return outgoing, nil
		},
		DeleteFn: func(_ context.Context, id int32) error {
			require.Equal(t, incoming.ID, id, "acceptance must delete only the validated coordination")
			delete(pending, id)
			return nil
		},
	}
	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(repo)
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)
	require.NoError(t, svc.AssumeStripCoordination(t.Context(), 1, strip.Callsign, position))
	require.Equal(t, 1, coordinationReads)
	require.Equal(t, map[int32]*models.Coordination{outgoing.ID: outgoing}, pending)
	require.Len(t, hub.CoordinationAssumes, 1)
}

func TestAssumeStripCoordination_DoesNotReuseConsumedOrCancelledIncoming(t *testing.T) {
	for _, transition := range []string{"consumed", "cancelled", "consumed and transferred again"} {
		t.Run(transition, func(t *testing.T) {
			position := "118.580"
			strip := &models.Strip{ID: 70, Callsign: "DLH9TK", Version: 2}
			incoming := &models.Coordination{ID: 7, Session: 1, StripID: strip.ID, FromPosition: "119.805", ToPosition: position}
			reads := 0
			repo := &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
					reads++
					if reads == 2 && transition != "cancelled" {
						owner := position
						if transition == "consumed and transferred again" {
							owner = "121.730"
						}
						strip.Owner = &owner
						strip.Version++
					}
					return strip, nil
				},
			}
			coord := &testutil.MockCoordinationRepository{
				GetByStripIDFn: func(context.Context, int32, int32) (*models.Coordination, error) { return incoming, nil },
				// The selected row was consumed/cancelled after validation. No
				// owner/history write is allowed even with a fresh strip version.
				DeleteFn: func(context.Context, int32) error { return pgx.ErrNoRows },
			}
			hub := &testutil.MockFrontendHub{}
			svc := newWorkflowTestService(repo)
			svc.SetFrontendHub(hub)
			svc.SetCoordinationRepo(coord)
			require.ErrorContains(t, svc.AssumeStripCoordination(t.Context(), 1, strip.Callsign, position), "changed before acceptance")
			require.Empty(t, hub.CoordinationAssumes)
			require.Empty(t, hub.OwnersUpdates)
		})
	}
}
