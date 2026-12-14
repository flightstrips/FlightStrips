package services

import (
	"context"
	"testing"

	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"FlightStrips/pkg/events/euroscope"
	pkgModels "FlightStrips/pkg/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunwayChangeRechecksConfirmedArrivals(t *testing.T) {
	ctx := t.Context()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	repo := postgres.NewStripRepository(pool)
	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(repo, WithSessionReader(postgres.NewSessionRepository(pool)),
		WithControllerReader(postgres.NewControllerRepository(pool)), WithStripEventPublisher(hub))
	for callsign, runway := range map[string]string{"AEC1KL": "22L", "SAS1429": "22R"} {
		require.NoError(t, repo.Create(ctx, &models.Strip{
			Session: session, Callsign: callsign, Origin: "ESSA", Destination: "EKCH",
			Bay: shared.BAY_RWY_ARR, Runway: &runway, HasFP: true,
		}))
		n, err := repo.UpdateArrivalRunwayConfirmation(ctx, session, callsign)
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
	}

	before, err := repo.GetByCallsign(ctx, session, "SAS1429")
	require.NoError(t, err)
	require.NoError(t, svc.PropagateRunwayChange(ctx, session, "EKCH",
		pkgModels.ActiveRunways{ArrivalRunways: []string{"22L", "22R"}},
		pkgModels.ActiveRunways{ArrivalRunways: []string{"22L"}}))
	require.Len(t, hub.StripUpdates, 1)
	require.Equal(t, "SAS1429", hub.StripUpdates[0].Callsign)
	assertOccupancy := func(runway string) {
		t.Helper()
		original, err := repo.GetByCallsign(ctx, session, "AEC1KL")
		require.NoError(t, err)
		require.True(t, original.RunwayConfirmed)
		changed, err := repo.GetByCallsign(ctx, session, "SAS1429")
		require.NoError(t, err)
		require.Equal(t, &runway, changed.Runway)
		require.True(t, changed.RunwayCleared)
		require.False(t, changed.RunwayConfirmed)
	}
	assertOccupancy("22L")

	// A batch prepared before propagation must not restore the old confirmation.
	batch := &shared.SyncState{ExistingStrips: map[string]*models.Strip{"SAS1429": before}}
	batchCtx := shared.WithSyncState(ctx, batch)
	event := euroscope.Strip{
		Callsign: "SAS1429", Origin: "ESSA", Destination: "EKCH", HasFp: true,
		Runway: "22R", Remarks: "updated", Position: &euroscope.Position{Lat: 55.65, Lon: 12.7, Altitude: 1000},
	}
	require.NoError(t, svc.SyncStrip(batchCtx, session, "MASTER", event, "EKCH"))
	assertOccupancy("22L")
	require.False(t, batch.ExistingStrips["SAS1429"].RunwayConfirmed)
}

func TestRunwayClearance_RejectsActiveValidation(t *testing.T) {
	t.Parallel()

	active := true
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			assert.Equal(t, int32(1), session)
			assert.Equal(t, "SAS123", callsign)
			return &models.Strip{
				Callsign: "SAS123",
				ValidationStatus: &models.ValidationStatus{
					IssueType:      wrongSquawkValidationIssueType,
					Active:         active,
					OwningPosition: "121.630",
				},
			}, nil
		},
	}

	svc := newWorkflowTestService(repo)
	err := svc.RunwayClearance(context.Background(), 1, "SAS123", "1001", "EKCH")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "locked by an active validation")
}

func TestRunwayClearanceRecordsAtotForDepartureOnly(t *testing.T) {
	for _, tc := range []struct {
		name, origin, bay string
		wantCalls         int
	}{
		{"departure", "EKCH", shared.BAY_DEPART, 1},
		{"arrival", "ESSA", shared.BAY_RWY_ARR, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			strip := &models.Strip{Callsign: "SAS779", Origin: tc.origin, Bay: tc.bay}
			repo := &testutil.MockStripRepository{
				GetByCallsignFn:         func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
				UpdateRunwayClearanceFn: func(context.Context, int32, string) (int64, error) { return 1, nil },
				UpdateGroundStateFn:     func(context.Context, int32, string, *string, string, *int32) (int64, error) { return 1, nil },
			}
			cdm := &takeoffAtotCdmStub{spyStripCdmService: &spyStripCdmService{}}
			svc := newWorkflowTestService(repo)
			svc.SetCdmService(cdm)
			svc.SetFrontendHub(&testutil.MockFrontendHub{})
			require.NoError(t, svc.RunwayClearance(context.Background(), 779, "SAS779", "1234567", "EKCH"))
			assert.Equal(t, tc.wantCalls, cdm.calls)
		})
	}
}

func TestRunwayClearance_AllowsLandingClearanceValidation(t *testing.T) {
	t.Parallel()

	const session = int32(1)
	const callsign = "SAS123"

	var updatedBay string
	var updatedSequence int32

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign: callsign,
				Bay:      shared.BAY_FINAL,
				Origin:   "ESSA",
				ValidationStatus: &models.ValidationStatus{
					IssueType:      landingClearanceValidationIssueType,
					Active:         true,
					OwningPosition: "118.105",
				},
			}, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, gotSession int32, bay string) (int32, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, shared.BAY_RWY_ARR, bay)
			return 600, nil
		},
		UpdateRunwayClearanceFn: func(_ context.Context, gotSession int32, gotCallsign string) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, gotSession int32, gotCallsign string, bay string, sequence int32) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			updatedBay = bay
			updatedSequence = sequence
			return 1, nil
		},
		SetRwyArrRunwayStatusOnEntryFn: func(_ context.Context, gotSession int32, gotCallsign string) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return 1, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(&testutil.MockFrontendHub{})

	err := svc.RunwayClearance(context.Background(), session, callsign, "CID123", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_RWY_ARR, updatedBay)
	assert.Equal(t, int32(600+InitialOrderSpacing), updatedSequence)
}

func TestRunwayConfirmation_RejectsActiveValidation(t *testing.T) {
	t.Parallel()

	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			assert.Equal(t, int32(1), session)
			assert.Equal(t, "SAS123", callsign)
			return &models.Strip{
				Callsign: "SAS123",
				ValidationStatus: &models.ValidationStatus{
					IssueType:      wrongSquawkValidationIssueType,
					Active:         true,
					OwningPosition: "121.630",
				},
			}, nil
		},
	}

	svc := newWorkflowTestService(repo)
	err := svc.RunwayConfirmation(context.Background(), 1, "SAS123", "121.630")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "locked by an active validation")
}

func TestRunwayConfirmation_PublishesUnchangedStripOnConflict(t *testing.T) {
	const session = int32(1)
	const callsign = "SAS123"
	for _, bay := range []string{shared.BAY_RWY_ARR, shared.BAY_DEPART} {
		t.Run(bay, func(t *testing.T) {
			repo := &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
					owner := "TWR"
					return &models.Strip{Callsign: callsign, Bay: bay, Owner: &owner}, nil
				},
				ArrivalRunwayConfirmationFn: func(context.Context, int32, string) (int64, error) { return 0, nil },
				UpdateRunwayConfirmationFn:  func(context.Context, int32, string) (int64, error) { return 0, nil },
			}
			hub := &testutil.MockFrontendHub{}
			svc := newWorkflowTestService(repo, WithStripEventPublisher(hub))
			require.NoError(t, svc.RunwayConfirmation(t.Context(), session, callsign, "TWR"))
			require.Len(t, hub.StripUpdates, 1)
			assert.Equal(t, callsign, hub.StripUpdates[0].Callsign)
		})
	}
}

func TestRWYARRRunwayActionsRequireOwnership(t *testing.T) {
	const session = int32(1)
	const callsign = "SAS123"
	owner := "TWR"
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			return &models.Strip{Callsign: callsign, Bay: shared.BAY_RWY_ARR, Owner: &owner}, nil
		},
	}
	svc := newWorkflowTestService(repo)

	err := svc.RunwayConfirmation(context.Background(), session, callsign, "APN")
	require.ErrorContains(t, err, "requires strip ownership")
	err = svc.ResetRunwayClearance(context.Background(), session, callsign, "APN")
	require.ErrorContains(t, err, "requires strip ownership")
}

func TestRunwayClearanceResetClearsRwyArrColor(t *testing.T) {
	const session = int32(1)
	const callsign = "SAS123"
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			owner := "TWR"
			return &models.Strip{Callsign: callsign, Bay: shared.BAY_RWY_ARR, RunwayCleared: true, RunwayConfirmed: true, Owner: &owner}, nil
		},
		ResetRunwayClearanceFn: func(_ context.Context, gotSession int32, gotCallsign string) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return 1, nil
		},
	}
	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(repo)
	svc.SetFrontendHub(hub)

	require.NoError(t, svc.ResetRunwayClearance(context.Background(), session, callsign, "TWR"))
	require.Len(t, hub.StripUpdates, 1)
	assert.Equal(t, callsign, hub.StripUpdates[0].Callsign)
}

func TestRunwayClearance_TaxiLwrAssignsEndSequenceInDepartBay(t *testing.T) {
	t.Parallel()

	const session = int32(1)
	const callsign = "SAS123"

	var updatedBay string
	var updatedSequence int32

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign: callsign,
				Bay:      shared.BAY_TAXI_LWR,
				Origin:   "EKCH",
			}, nil
		},
		UpdateRunwayClearanceFn: func(_ context.Context, gotSession int32, gotCallsign string) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, gotSession int32, gotCallsign string, bay string, sequence int32) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			updatedBay = bay
			updatedSequence = sequence
			return 1, nil
		},
		UpdateGroundStateFn: func(_ context.Context, _ int32, _ string, state *string, bay string, _ *int32) (int64, error) {
			require.NotNil(t, state)
			assert.Equal(t, shared.BAY_DEPART, bay)
			return 1, nil
		},
	}

	tacticalRepo := &testutil.MockTacticalStripRepository{
		GetMaxSequenceInBayFn: func(_ context.Context, gotSession int32, bay string) (int32, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, shared.BAY_DEPART, bay)
			return 2400, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	svc.SetTacticalStripRepo(tacticalRepo)
	svc.SetFrontendHub(&testutil.MockFrontendHub{})

	err := svc.RunwayClearance(context.Background(), session, callsign, "CID123", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_DEPART, updatedBay)
	assert.Equal(t, int32(2400+InitialOrderSpacing), updatedSequence)
}

func TestRunwayClearance_FinalAssignsEndSequenceInRwyArrBay(t *testing.T) {
	t.Parallel()

	const session = int32(1)
	const callsign = "SAS789"

	var updatedBay string
	var updatedSequence int32

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, gotSession int32, gotCallsign string) (*models.Strip, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return &models.Strip{
				Callsign: callsign,
				Bay:      shared.BAY_FINAL,
				Origin:   "ESSA",
			}, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, gotSession int32, bay string) (int32, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, shared.BAY_RWY_ARR, bay)
			return 600, nil
		},
		UpdateRunwayClearanceFn: func(_ context.Context, gotSession int32, gotCallsign string) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, gotSession int32, gotCallsign string, bay string, sequence int32) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			updatedBay = bay
			updatedSequence = sequence
			return 1, nil
		},
		SetRwyArrRunwayStatusOnEntryFn: func(_ context.Context, gotSession int32, gotCallsign string) (int64, error) {
			assert.Equal(t, session, gotSession)
			assert.Equal(t, callsign, gotCallsign)
			return 1, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(&testutil.MockFrontendHub{})

	err := svc.RunwayClearance(context.Background(), session, callsign, "CID123", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_RWY_ARR, updatedBay)
	assert.Equal(t, int32(600+InitialOrderSpacing), updatedSequence)
}
