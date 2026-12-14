package services

import (
	"context"
	"testing"

	"FlightStrips/internal/config"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	pkgModels "FlightStrips/pkg/models"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestTrackingAssumptionRetriesOnlyUnchangedHandoff(t *testing.T) {
	for _, tc := range []struct {
		change   string
		attempts int
		accepted bool
	}{
		{"altitude", 2, true},
		{"route", 2, true},
		{"repeated conflict", 2, false},
		{"replacement", 1, false},
		{"tracker", 1, false},
		{"tracker during retry", 2, false},
		{"owner", 1, false},
		{"bay", 1, false},
	} {
		t.Run(tc.change, func(t *testing.T) {
			ctx := t.Context()
			pool, queries := testdata.SetupTestDB(t)
			session := testdata.SeedTestSessionNamedWithSectors(t, queries, "TRACKING", nil)
			const callsign, tower, target = "SAS123", "118.105", "121.380"
			testdata.SeedTestStrip(t, queries, session, callsign)
			_, err := pool.Exec(ctx, `UPDATE strips SET bay=$1, owner=$2 WHERE session=$3 AND callsign=$4`,
				shared.BAY_AIRBORNE, tower, session, callsign)
			require.NoError(t, err)
			strips := postgres.NewStripRepository(pool)
			coords := postgres.NewCoordinationRepository(pool)
			hub := &testutil.MockFrontendHub{}
			controllers := &testutil.MockControllerRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Controller, error) {
					return &models.Controller{Position: target}, nil
				},
			}
			svc := NewStripService(strips, WithSessionReader(postgres.NewSessionRepository(pool)),
				WithControllerReader(controllers), WithCoordinationStore(coords), WithStripEventPublisher(hub))
			require.NoError(t, svc.CreateCoordinationTransfer(ctx, session, callsign, tower, target))

			// Inject the write after the service's read, just before the transaction locks the strip.
			attempts := 0
			svc.ownerStore = &testutil.MockStripRepository{
				CommitStripAssumptionFn: func(ctx context.Context, session int32, strip *models.Strip, coord *models.Coordination, owner string, next, prev []string) (bool, error) {
					attempts++
					require.LessOrEqual(t, attempts, 2)
					if attempts == 2 && tc.change == "tracker during retry" {
						_, err := strips.UpdateTrackingController(ctx, session, callsign, "EKDK_I_CTR")
						require.NoError(t, err)
					} else if attempts == 1 || tc.change == "repeated conflict" {
						var err error
						switch tc.change {
						case "route":
							err = strips.SetNextAndPreviousOwners(ctx, session, callsign, []string{target, "125.000"}, nil)
						case "replacement":
							require.NoError(t, coords.Delete(ctx, coord.ID))
							err = coords.Create(ctx, coord)
						case "tracker":
							_, err = strips.UpdateTrackingController(ctx, session, callsign, "EKDK_I_CTR")
						case "owner":
							_, err = strips.SetOwner(ctx, session, callsign, strPtr("125.000"), strip.Version)
						case "bay":
							_, err = strips.UpdateBay(ctx, session, callsign, shared.BAY_DEPART, nil)
						case "altitude", "repeated conflict", "tracker during retry":
							altitude := int32(5000)
							_, err = strips.UpdateClearedAltitude(ctx, session, callsign, &altitude, nil)
						}
						require.NoError(t, err)
					}
					return strips.CommitTrackedStripAssumption(ctx, session, strip, coord, owner, next, prev)
				},
			}
			require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKDK_B_CTR"))
			require.Equal(t, tc.attempts, attempts)
			current, err := strips.GetByCallsign(ctx, session, callsign)
			require.NoError(t, err)
			pending, err := coords.GetByStripID(ctx, session, current.ID)
			if !tc.accepted {
				require.NoError(t, err)
				require.Equal(t, target, pending.ToPosition)
				require.NotEqual(t, target, *current.Owner)
				require.Empty(t, hub.CoordinationAssumes)
				require.Empty(t, hub.BayEvents)
				return
			}
			require.ErrorIs(t, err, pgx.ErrNoRows)
			require.Equal(t, target, *current.Owner)
			require.Equal(t, shared.BAY_HIDDEN_DEP, current.Bay)
			require.Equal(t, []string{tower}, current.PreviousOwners)
			require.Len(t, hub.CoordinationAssumes, 1)
			require.Len(t, hub.BayEvents, 1)
			if tc.change == "route" {
				require.Equal(t, []string{"125.000"}, current.NextOwners)
			} else {
				require.EqualValues(t, 5000, *current.ClearedAltitude)
			}
		})
	}
}

func TestMissedApproachTrackedByLateFallback(t *testing.T) {
	const callsign, tower, primary, fallback = "SAS407", "118.105", "118.455", "119.805"
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: tower, Section: "TWR"},
		{Name: "EKCH_O_APP", Frequency: primary, Section: "APP"},
		{Name: "EKCH_W_APP", Frequency: fallback, Section: "APP"},
		{Name: "EKCH_P_APP", Frequency: "120.205", Section: "APP"},
	}))
	t.Cleanup(config.SetMissedApproachHandoverForTest(map[string]string{"22L": "EKCH_O_APP"}))
	t.Cleanup(config.SetMissedApproachFallbackForTest(map[string][]string{"EKCH_O_APP": {"EKCH_W_APP"}}))
	ctx := t.Context()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "MISSED", nil)
	sessions := postgres.NewSessionRepository(pool)
	require.NoError(t, sessions.UpdateActiveRunways(ctx, session, pkgModels.ActiveRunways{ArrivalRunways: []string{"22L"}}))
	testdata.SeedTestStrip(t, queries, session, callsign)
	_, err := pool.Exec(ctx, `UPDATE strips SET origin='ESSA', destination='EKCH', bay=$1, owner=$2 WHERE session=$3 AND callsign=$4`,
		shared.BAY_FINAL, tower, session, callsign)
	require.NoError(t, err)
	strips := postgres.NewStripRepository(pool)
	coords := postgres.NewCoordinationRepository(pool)
	hub := &testutil.MockFrontendHub{}
	var online []*models.Controller
	controllers := &testutil.MockControllerRepository{
		ListBySessionFn: func(context.Context, int32) ([]*models.Controller, error) { return online, nil },
		GetByCallsignFn: func(_ context.Context, _ int32, callsign string) (*models.Controller, error) {
			pos, err := config.GetPositionByName(callsign)
			require.NoError(t, err)
			return &models.Controller{Callsign: callsign, Position: pos.Frequency}, nil
		},
	}
	svc := NewStripService(strips, WithSessionReader(sessions), WithCoordinationStore(coords),
		WithControllerReader(controllers), WithStripEventPublisher(hub))
	require.NoError(t, svc.MissedApproach(ctx, session, callsign, tower))
	original, err := coords.GetByStripCallsign(ctx, session, callsign)
	require.NoError(t, err)
	require.Equal(t, primary, original.ToPosition)

	// Only a configured tracker may complete this handoff. Frontend clicks stay target-specific.
	require.ErrorContains(t, svc.AssumeStripCoordination(ctx, session, callsign, fallback), "not transferred to you")
	require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKCH_P_APP"))
	online = []*models.Controller{{Callsign: "EKCH_W_APP", Position: fallback}, {Callsign: "EKCH_O_APP", Position: primary}}
	require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKCH_W_APP"))
	pending, err := coords.GetByStripCallsign(ctx, session, callsign)
	require.NoError(t, err)
	require.Equal(t, original.ID, pending.ID)
	require.Empty(t, hub.CoordinationAssumes)

	require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, ""))
	online = online[:1]
	require.NoError(t, svc.HandleTrackingControllerChanged(ctx, session, callsign, "EKCH_W_APP"))
	current, err := strips.GetByCallsign(ctx, session, callsign)
	require.NoError(t, err)
	require.Equal(t, fallback, *current.Owner)
	require.Equal(t, shared.BAY_FINAL, current.Bay)
	require.NotContains(t, current.PreviousOwners, tower)
	require.Len(t, hub.CoordinationAssumes, 1)
	_, err = coords.GetByStripID(ctx, session, current.ID)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}
