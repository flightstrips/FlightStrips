package services

import (
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	euroscope "FlightStrips/pkg/events/euroscope"
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type frontendMovePdcSpy struct {
	confirmCalls []struct {
		callsign string
		session  int32
	}
	err error
}

func (s *frontendMovePdcSpy) IssueClearance(_ context.Context, _ string, _ string, _ string, _ int32) error {
	return nil
}

func (s *frontendMovePdcSpy) ManualStateChange(_ context.Context, _ string, _ int32, _ string) error {
	return nil
}

func (s *frontendMovePdcSpy) ConfirmVoiceClearance(_ context.Context, callsign string, session int32) error {
	s.confirmCalls = append(s.confirmCalls, struct {
		callsign string
		session  int32
	}{callsign: callsign, session: session})
	return s.err
}

func (s *frontendMovePdcSpy) RevertToVoice(_ context.Context, _ string, _ int32, _ string) error {
	return nil
}

type frontendMoveFixture struct {
	svc                  *StripService
	repo                 *testutil.MockStripRepository
	hub                  *testutil.MockFrontendHub
	esHub                *testutil.MockEuroscopeHub
	strip                *internalModels.Strip
	ctx                  context.Context
	updateClearedBays    []string
	updateClearedFlags   []bool
	updateGroundBays     []string
	updateGroundStates   []string
	updateBayTargets     []string
	setPreviousOwners    int
	setOwnerClearedCount int
	startReqUpdates      []bool
	routeUpdates         int
	pdcSpy               *frontendMovePdcSpy
}

func cloneStrip(strip *internalModels.Strip) *internalModels.Strip {
	if strip == nil {
		return nil
	}
	clone := *strip
	if strip.Sequence != nil {
		sequence := *strip.Sequence
		clone.Sequence = &sequence
	}
	if strip.State != nil {
		state := *strip.State
		clone.State = &state
	}
	if strip.Owner != nil {
		owner := *strip.Owner
		clone.Owner = &owner
	}
	if strip.ValidationStatus != nil {
		status := *strip.ValidationStatus
		clone.ValidationStatus = &status
	}
	clone.NextOwners = append([]string(nil), strip.NextOwners...)
	clone.PreviousOwners = append([]string(nil), strip.PreviousOwners...)
	return &clone
}

func newFrontendMoveFixture(strip *internalModels.Strip) *frontendMoveFixture {
	fixture := &frontendMoveFixture{
		strip:  strip,
		hub:    &testutil.MockFrontendHub{},
		esHub:  &testutil.MockEuroscopeHub{},
		pdcSpy: &frontendMovePdcSpy{},
	}

	fixture.repo = &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*internalModels.Strip, error) {
			return cloneStrip(fixture.strip), nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, cleared bool, bay string, _ *int32) (int64, error) {
			fixture.updateClearedFlags = append(fixture.updateClearedFlags, cleared)
			fixture.updateClearedBays = append(fixture.updateClearedBays, bay)
			fixture.strip.Cleared = cleared
			return 1, nil
		},
		UpdateGroundStateFn: func(_ context.Context, _ int32, _ string, state *string, bay string, _ *int32) (int64, error) {
			fixture.updateGroundBays = append(fixture.updateGroundBays, bay)
			if state == nil {
				fixture.updateGroundStates = append(fixture.updateGroundStates, "")
				fixture.strip.State = nil
			} else {
				fixture.updateGroundStates = append(fixture.updateGroundStates, *state)
				value := *state
				fixture.strip.State = &value
			}
			return 1, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, bay string, sequence int32) (int64, error) {
			fixture.updateBayTargets = append(fixture.updateBayTargets, bay)
			fixture.strip.Bay = bay
			fixture.strip.Sequence = &sequence
			return 1, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			return 0, nil
		},
		SetPreviousOwnersFn: func(_ context.Context, _ int32, _ string, previousOwners []string) error {
			fixture.setPreviousOwners++
			fixture.strip.PreviousOwners = previousOwners
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, _ int32) (int64, error) {
			if owner == nil {
				fixture.setOwnerClearedCount++
			}
			fixture.strip.Owner = owner
			fixture.strip.Version++
			return 1, nil
		},
		UpdateStartReqFn: func(_ context.Context, _ int32, _ string, startReq bool, _ *int32) (int64, error) {
			fixture.startReqUpdates = append(fixture.startReqUpdates, startReq)
			fixture.strip.StartReq = startReq
			return 1, nil
		},
	}

	routeRecalculator := &testutil.MockServer{
		UpdateRouteForStripCtxFn: func(_ context.Context, _ string, _ int32, _ bool) error {
			fixture.routeUpdates++
			return nil
		},
	}

	fixture.svc = newWorkflowTestService(fixture.repo)
	fixture.svc.SetFrontendHub(fixture.hub)
	fixture.svc.SetEuroscopeHub(fixture.esHub)
	fixture.svc.SetPdcService(fixture.pdcSpy)
	fixture.svc.SetRouteRecalculator(routeRecalculator)
	fixture.ctx = shared.WithSyncState(context.Background(), &shared.SyncState{
		ExistingStrips: map[string]*internalModels.Strip{
			strip.Callsign: strip,
		},
	})

	return fixture
}

func TestMoveFrontendStrip_FinalToRwyArrInitializesRunwayStatus(t *testing.T) {
	owner := "TWR"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS901", Origin: "ESSA", Destination: "EKCH", Bay: shared.BAY_FINAL, Owner: &owner,
	})
	fixture.repo.UpdateGroundStateFn = func(_ context.Context, _ int32, _ string, state *string, bay string, _ *int32) (int64, error) {
		fixture.strip.Bay = bay
		if state != nil {
			value := *state
			fixture.strip.State = &value
		}
		return 1, nil
	}
	statusInitializations := 0
	fixture.repo.SetRwyArrRunwayStatusOnEntryFn = func(_ context.Context, _ int32, callsign string) (int64, error) {
		statusInitializations++
		assert.Equal(t, "SAS901", callsign)
		fixture.strip.RunwayCleared = true
		fixture.strip.RunwayConfirmed = false
		return 1, nil
	}

	require.NoError(t, fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS901", shared.BAY_RWY_ARR, "1234567", "EKCH", "TWR", false, false))
	assert.Equal(t, shared.BAY_RWY_ARR, fixture.strip.Bay)
	assert.True(t, fixture.strip.RunwayCleared)
	assert.False(t, fixture.strip.RunwayConfirmed)
	assert.Equal(t, 1, statusInitializations)
}

func TestMoveFrontendStrip_RunwayStatusInitializationWaitsForBayWrite(t *testing.T) {
	owner := "TWR"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS901", Origin: "ESSA", Destination: "EKCH", Bay: shared.BAY_FINAL, Owner: &owner,
	})
	statusCalls := 0
	fixture.repo.SetRwyArrRunwayStatusOnEntryFn = func(context.Context, int32, string) (int64, error) {
		statusCalls++
		// Match the real query: it only updates a strip already persisted in RWY ARR.
		if fixture.strip.Bay != shared.BAY_RWY_ARR {
			return 0, nil
		}
		fixture.strip.RunwayCleared = true
		fixture.strip.RunwayConfirmed = true
		return 1, nil
	}

	require.NoError(t, fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS901", shared.BAY_RWY_ARR, "1234567", "EKCH", owner, false, false))
	assert.Equal(t, []string{shared.BAY_FINAL}, fixture.updateGroundBays, "ground-state preparation must preserve the source bay")
	assert.Equal(t, []string{shared.BAY_RWY_ARR}, fixture.updateBayTargets)
	assert.Equal(t, shared.BAY_RWY_ARR, fixture.strip.Bay)
	assert.True(t, fixture.strip.RunwayCleared)
	assert.True(t, fixture.strip.RunwayConfirmed, "the first arrival should have its green runway state initialized")
	assert.Equal(t, 1, statusCalls, "initialize runway status once, after saving the bay")
	require.Len(t, fixture.hub.StripUpdates, 1)
	assert.Equal(t, "SAS901", fixture.hub.StripUpdates[0].Callsign)
}

func TestMoveFrontendStrip_FailedBayWriteDoesNotInitializeRunwayStatus(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS901", Origin: "ESSA", Destination: "EKCH", Bay: shared.BAY_FINAL,
	})
	wanted := errors.New("bay write failed")
	fixture.repo.UpdateBayAndSequenceFn = func(context.Context, int32, string, string, int32) (int64, error) {
		return 0, wanted
	}
	statusCalls := 0
	fixture.repo.SetRwyArrRunwayStatusOnEntryFn = func(context.Context, int32, string) (int64, error) {
		statusCalls++
		return 1, nil
	}

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS901", shared.BAY_RWY_ARR, "1234567", "EKCH", "TWR", false, false)
	require.ErrorIs(t, err, wanted)
	assert.Equal(t, shared.BAY_FINAL, fixture.strip.Bay)
	assert.Zero(t, statusCalls)
	assert.Empty(t, fixture.hub.StripUpdates)
}

func TestMoveFrontendStrip_ToClearedBayUsesSingleBayWrite(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS123",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS123", shared.BAY_CLEARED, "1234567", "EKCH", "EKCH_CL_DEL", true, false)
	require.NoError(t, err)

	assert.Equal(t, []string{shared.BAY_NOT_CLEARED}, fixture.updateClearedBays)
	assert.Equal(t, []bool{true}, fixture.updateClearedFlags)
	assert.Equal(t, []string{shared.BAY_CLEARED}, fixture.updateBayTargets)
	assert.True(t, fixture.strip.Cleared)
	assert.Equal(t, shared.BAY_CLEARED, fixture.strip.Bay)
	require.Len(t, fixture.esHub.ClearedFlags, 1)
	assert.True(t, fixture.esHub.ClearedFlags[0].Flag)
}

func TestMoveFrontendStrip_RunwayStatusFailureDoesNotRejectMove(t *testing.T) {
	for _, statusErr := range []error{nil, errors.New("runway status unavailable")} {
		name := "no rows updated"
		if statusErr != nil {
			name = "database error"
		}
		t.Run(name, func(t *testing.T) {
			owner := "TWR"
			fixture := newFrontendMoveFixture(&internalModels.Strip{
				Callsign: "SAS901", Origin: "ESSA", Destination: "EKCH", Bay: shared.BAY_FINAL, Owner: &owner,
			})
			statusCalls := 0
			fixture.repo.SetRwyArrRunwayStatusOnEntryFn = func(context.Context, int32, string) (int64, error) {
				statusCalls++
				return 0, statusErr
			}

			require.NoError(t, fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS901", shared.BAY_RWY_ARR, "1234567", "EKCH", owner, false, false))
			assert.Equal(t, shared.BAY_RWY_ARR, fixture.strip.Bay)
			assert.Equal(t, []string{shared.BAY_RWY_ARR}, fixture.updateBayTargets)
			assert.Equal(t, 1, statusCalls, "the frontend move must handle the runway transition only once")
		})
	}
}

func TestMoveFrontendStrip_GenericMoveCannotLeaveNotClearedBay(t *testing.T) {
	for _, targetBay := range []string{shared.BAY_CLEARED, shared.BAY_PUSH, shared.BAY_CONTROLZONE} {
		t.Run(targetBay, func(t *testing.T) {
			fixture := newFrontendMoveFixture(&internalModels.Strip{
				Callsign:    "SAS134",
				Bay:         shared.BAY_NOT_CLEARED,
				Origin:      "EKCH",
				Destination: "ESSA",
			})

			err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS134", targetBay, "1234567", "EKCH", "EKCH_CL_DEL", false, false)
			require.ErrorContains(t, err, "non-cleared strips cannot be moved out")
			assert.Empty(t, fixture.updateBayTargets)
		})
	}
}

func TestMoveFrontendStrip_NonClearedStripCanBeArchived(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS136",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS136", shared.BAY_HIDDEN, "1234567", "EKCH", "EKCH_CL_DEL", false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_HIDDEN}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ConfirmedEstRemovalCanArchiveAnotherControllersLockedStrip(t *testing.T) {
	owner := "EKCH_CL_DEL"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS137",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
		Owner:       &owner,
		ValidationStatus: &internalModels.ValidationStatus{
			IssueType: pdcInvalidValidationIssueType,
			Active:    true,
		},
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS137", shared.BAY_HIDDEN, "1234567", "EKCH", "EKCH_AA_GND", false, true)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_HIDDEN}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_OrdinaryHiddenMoveCannotArchiveLockedStrip(t *testing.T) {
	owner := "EKCH_CL_DEL"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS138",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
		Owner:       &owner,
		ValidationStatus: &internalModels.ValidationStatus{
			IssueType: pdcInvalidValidationIssueType,
			Active:    true,
		},
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS138", shared.BAY_HIDDEN, "1234567", "EKCH", "EKCH_AA_GND", false, false)
	require.ErrorContains(t, err, "locked by an active validation")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_OrdinaryHiddenMoveCannotArchiveAnotherControllersStrip(t *testing.T) {
	owner := "EKCH_CL_DEL"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS138A",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
		Owner:       &owner,
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS138A", shared.BAY_HIDDEN, "1234567", "EKCH", "EKCH_AA_GND", false, false)
	require.ErrorContains(t, err, "not authorized")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ConfirmedRemovalRejectsOtherTargets(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS139",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS139", shared.BAY_PUSH, "1234567", "EKCH", "EKCH_CL_DEL", false, true)
	require.ErrorContains(t, err, "confirmed removal must target the hidden bay")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ClearanceMoveMustTargetClearedBay(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS135",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS135", shared.BAY_PUSH, "1234567", "EKCH", "EKCH_CL_DEL", true, false)
	require.ErrorContains(t, err, "clearance moves must target the cleared bay")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ControlzoneMovesAreBidirectional(t *testing.T) {
	tests := []struct {
		name      string
		sourceBay string
		targetBay string
	}{
		{name: "into controlzone", sourceBay: shared.BAY_TAXI, targetBay: shared.BAY_CONTROLZONE},
		{name: "out of controlzone", sourceBay: shared.BAY_CONTROLZONE, targetBay: shared.BAY_TAXI},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFrontendMoveFixture(&internalModels.Strip{
				Callsign:    "OYABC",
				Bay:         test.sourceBay,
				Origin:      "EKCH",
				Destination: "EKCH",
			})

			err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "OYABC", test.targetBay, "1234567", "EKCH", "EKCH_TWR", false, false)
			require.NoError(t, err)
			assert.Equal(t, []string{test.targetBay}, fixture.updateBayTargets)
		})
	}
}

func TestMoveFrontendStrip_ToNotClearedBayClearsOwnerStateWithoutExtraBayWrite(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:       "SAS124",
		Bay:            shared.BAY_CLEARED,
		Origin:         "EKCH",
		Destination:    "ESSA",
		Cleared:        true,
		PreviousOwners: []string{"EKCH_CL_DEL"},
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS124", shared.BAY_NOT_CLEARED, "1234567", "EKCH", "EKCH_CL_DEL", false, false)
	require.NoError(t, err)

	assert.Equal(t, []string{shared.BAY_CLEARED}, fixture.updateClearedBays)
	assert.Equal(t, []bool{false}, fixture.updateClearedFlags)
	assert.Equal(t, 1, fixture.setPreviousOwners)
	assert.Equal(t, []string{shared.BAY_NOT_CLEARED}, fixture.updateBayTargets)
	assert.False(t, fixture.strip.Cleared)
	assert.Equal(t, shared.BAY_NOT_CLEARED, fixture.strip.Bay)
	assert.Equal(t, 1, fixture.routeUpdates)
}

func TestMoveFrontendStrip_ToGeneralBayUsesSingleBayWrite(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS125",
		Bay:         shared.BAY_STAND,
		Origin:      "EKCH",
		Destination: "ESSA",
		StartReq:    true,
	})
	cdmService := &spyStripCdmService{}
	fixture.svc.SetCdmService(cdmService)

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS125", shared.BAY_PUSH, "1234567", "EKCH", "EKCH_CL_DEL", false, false)
	require.NoError(t, err)

	assert.Equal(t, []string{shared.BAY_STAND}, fixture.updateGroundBays)
	assert.Equal(t, []string{euroscope.GroundStatePush}, fixture.updateGroundStates)
	assert.Equal(t, []bool{false}, fixture.startReqUpdates)
	assert.Equal(t, []string{shared.BAY_PUSH}, fixture.updateBayTargets)
	assert.Equal(t, shared.BAY_PUSH, fixture.strip.Bay)
	require.Len(t, fixture.esHub.GroundStates, 1)
	assert.Equal(t, euroscope.GroundStatePush, fixture.esHub.GroundStates[0].GroundState)
	assert.True(t, cdmService.called)
	assert.Equal(t, "SAS125", cdmService.callsign)
	assert.Equal(t, euroscope.GroundStatePush, cdmService.groundState)
}

func TestMoveFrontendStrip_AsatSyncFailureDoesNotRejectCompletedMove(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS132",
		Bay:         shared.BAY_STAND,
		Origin:      "EKCH",
		Destination: "ESSA",
	})
	bayWhenAsatSynced := ""
	cdmService := &spyStripCdmService{
		syncAsatErr: assert.AnError,
		syncAsatFn: func() {
			bayWhenAsatSynced = fixture.strip.Bay
		},
	}
	fixture.svc.SetCdmService(cdmService)

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS132", shared.BAY_PUSH, "1234567", "EKCH", "EKCH_CL_DEL", false, false)
	require.NoError(t, err)

	assert.Equal(t, shared.BAY_PUSH, fixture.strip.Bay)
	assert.Equal(t, []string{shared.BAY_PUSH}, fixture.updateBayTargets)
	require.Len(t, fixture.esHub.GroundStates, 1)
	assert.Equal(t, euroscope.GroundStatePush, fixture.esHub.GroundStates[0].GroundState)
	assert.True(t, cdmService.called)
	assert.Equal(t, shared.BAY_PUSH, bayWhenAsatSynced)
}

func TestMoveFrontendStrip_DepartureCanMoveToArrivalBay(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS126",
		Bay:         shared.BAY_DEPART,
		Origin:      "EKCH",
		Destination: "ESSA",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS126", shared.BAY_FINAL, "1234567", "EKCH", "EKCH_TWR", false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_FINAL}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_OwnedDepartureCannotBypassAuthorizationViaArrivalBay(t *testing.T) {
	owner := "EKCH_GND"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS126A",
		Bay:         shared.BAY_DEPART,
		Origin:      "EKCH",
		Destination: "ESSA",
		Owner:       &owner,
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS126A", shared.BAY_FINAL, "1234567", "EKCH", "EKCH_TWR", false, false)
	require.ErrorContains(t, err, "not authorized")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_OwnedArrivalRetainsArrivalBayAuthorizationException(t *testing.T) {
	owner := "EKCH_APP"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS126B",
		Bay:         shared.BAY_TWY_ARR,
		Origin:      "ESSA",
		Destination: "EKCH",
		Owner:       &owner,
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS126B", shared.BAY_FINAL, "1234567", "EKCH", "EKCH_TWR", false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_FINAL}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_VacatingByHandRefreshesTheRoute(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS128", Bay: shared.BAY_RWY_ARR, Origin: "ESSA", Destination: "EKCH",
	})

	require.NoError(t, fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS128", shared.BAY_TWY_ARR, "1234567", "EKCH", "EKCH_TWR", false, false))

	assert.Equal(t, []string{shared.BAY_TWY_ARR}, fixture.updateBayTargets)
	assert.Equal(t, 1, fixture.routeUpdates)
}

func TestMoveFrontendStrip_ArrivalCanMoveToDepartureBay(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS127",
		Bay:         shared.BAY_TWY_ARR,
		Origin:      "ESSA",
		Destination: "EKCH",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS127", shared.BAY_TAXI_LWR, "1234567", "EKCH", "EKCH_TWR", false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_TAXI_LWR}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_LowerTaxiStaysLowerForNonManualMove(t *testing.T) {
	taxiState := "TAXI"
	sequence := int32(42)
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS127D", Origin: "EKCH", Destination: "EGLL", Bay: shared.BAY_TAXI_LWR, State: &taxiState, Sequence: &sequence,
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS127D", shared.BAY_TAXI, "1234567", "EKCH", "EKCH_AA_GND", false, false)
	require.NoError(t, err)
	assert.Empty(t, fixture.updateBayTargets)
	assert.Equal(t, shared.BAY_TAXI_LWR, fixture.strip.Bay)
	assert.Equal(t, sequence, *fixture.strip.Sequence)
	require.Len(t, fixture.hub.StripUpdates, 1, "publish authoritative state to correct the browser's optimistic bay and sequence")
	assert.Equal(t, "SAS127D", fixture.hub.StripUpdates[0].Callsign)
}

func TestMoveFrontendStrip_ManualPlacementCanMoveLowerTaxiToUpper(t *testing.T) {
	taxiState := "TAXI"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS127E", Origin: "EKCH", Destination: "EGLL", Bay: shared.BAY_TAXI_LWR, State: &taxiState,
	})
	ctx := WithManualStripPlacement(fixture.ctx, true)

	err := fixture.svc.MoveFrontendStrip(ctx, 1, "SAS127E", shared.BAY_TAXI, "1234567", "EKCH", "EKCH_AA_GND", false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_TAXI}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ArrivalToNotClearedBayRejected(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS128A",
		Bay:         shared.BAY_TWY_ARR,
		Origin:      "ESSA",
		Destination: "EKCH",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS128A", shared.BAY_NOT_CLEARED, "1234567", "EKCH", "EKCH_TWR", false, false)
	require.ErrorContains(t, err, "arrival strips cannot be moved to the not-cleared bay")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ValidationLockRejected(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS128",
		Bay:      shared.BAY_TAXI,
		ValidationStatus: &internalModels.ValidationStatus{
			Active: true,
		},
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS128", shared.BAY_PUSH, "1234567", "EKCH", "EKCH_GND", false, false)
	require.ErrorContains(t, err, "strip is locked by an active validation")
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_CoordinationTransferExceptionAllowsMove(t *testing.T) {
	owner := "EKCH_D_GND"
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS129",
		Bay:      shared.BAY_TAXI,
		Owner:    &owner,
	})
	fixture.svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
		GetByStripCallsignFn: func(_ context.Context, _ int32, _ string) (*internalModels.Coordination, error) {
			return &internalModels.Coordination{ToPosition: "EKCH_AA_GND"}, nil
		},
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS129", shared.BAY_TAXI_TWR, "1234567", "EKCH", "EKCH_AA_GND", false, false)
	require.NoError(t, err)
	assert.Equal(t, []string{shared.BAY_TAXI_TWR}, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_OwnershipRejectionDoesNotHideRepositoryFailure(t *testing.T) {
	dbErr := errors.New("database unavailable")
	for _, tc := range []struct {
		name              string
		err               error
		expectedRejection bool
	}{
		{"no transfer", pgx.ErrNoRows, true},
		{"no coordination", nil, true},
		{"repository failure", dbErr, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := "EKCH_D_GND"
			fixture := newFrontendMoveFixture(&internalModels.Strip{Callsign: "SAS129", Origin: "EKCH", Bay: shared.BAY_TAXI, Owner: &owner})
			fixture.svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
				GetByStripCallsignFn: func(context.Context, int32, string) (*internalModels.Coordination, error) { return nil, tc.err },
			})
			err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS129", shared.BAY_TAXI_TWR, "1234567", "EKCH", "EKCH_AA_GND", false, false)
			require.Error(t, err)
			var rejection *shared.ActionRejection
			assert.Equal(t, tc.expectedRejection, errors.As(err, &rejection))
			if tc.expectedRejection {
				assert.EqualError(t, err, "not authorized: strip is owned by another controller")
			} else {
				assert.ErrorIs(t, err, dbErr)
			}
			assert.Empty(t, fixture.updateBayTargets)
		})
	}
}

func TestMoveFrontendStrip_ToDeiceAcknowledgesPlatform(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS129D",
		Bay:      shared.BAY_TAXI,
	})
	cdmService := &spyStripCdmService{}
	fixture.svc.SetCdmService(cdmService)

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS129D", shared.BAY_TAXI_TWR, "1234567", "EKCH", "EKCH_AA_GND", false, false)

	require.NoError(t, err)
	assert.True(t, cdmService.deiceAcknowledged)
	assert.Equal(t, "SAS129D", cdmService.deiceAckCallsign)
}

func TestMoveFrontendStrip_AlreadyInDeiceAcknowledgesPlatform(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign: "SAS129E",
		Bay:      shared.BAY_TAXI_TWR,
	})
	cdmService := &spyStripCdmService{}
	fixture.svc.SetCdmService(cdmService)

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS129E", shared.BAY_TAXI_TWR, "1234567", "EKCH", "EKCH_AA_GND", false, false)

	require.NoError(t, err)
	assert.True(t, cdmService.deiceAcknowledged)
	assert.Equal(t, "SAS129E", cdmService.deiceAckCallsign)
	assert.Empty(t, fixture.updateBayTargets)
}

func TestMoveFrontendStrip_ToClearedWithActivePdcConfirmsVoiceClearance(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS130",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
		PdcState:    "REQUESTED",
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS130", shared.BAY_CLEARED, "1234567", "EKCH", "EKCH_CL_DEL", true, false)
	require.NoError(t, err)
	require.Len(t, fixture.pdcSpy.confirmCalls, 1)
	assert.Equal(t, "SAS130", fixture.pdcSpy.confirmCalls[0].callsign)
	assert.Equal(t, int32(1), fixture.pdcSpy.confirmCalls[0].session)
}

func TestMoveFrontendStrip_StandValidationDoesNotBlockVoiceClearance(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS133",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
		PdcState:    "REQUESTED",
		ValidationStatus: &internalModels.ValidationStatus{
			IssueType: internalModels.ValidationIssueTypeStandAssignment,
			Active:    true,
		},
	})

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS133", shared.BAY_CLEARED, "1234567", "EKCH", "EKCH_CL_DEL", true, false)
	require.NoError(t, err)
	require.Len(t, fixture.pdcSpy.confirmCalls, 1)
	assert.Equal(t, "SAS133", fixture.pdcSpy.confirmCalls[0].callsign)
	assert.Equal(t, int32(1), fixture.pdcSpy.confirmCalls[0].session)
	assert.True(t, fixture.strip.Cleared)
	assert.Equal(t, shared.BAY_CLEARED, fixture.strip.Bay)
}

func TestMoveFrontendStrip_RevertsClearedMoveWhenVoiceConfirmationFails(t *testing.T) {
	fixture := newFrontendMoveFixture(&internalModels.Strip{
		Callsign:    "SAS131",
		Bay:         shared.BAY_NOT_CLEARED,
		Origin:      "EKCH",
		Destination: "ESSA",
		PdcState:    "REQUESTED",
	})
	fixture.pdcSpy.err = assert.AnError

	err := fixture.svc.MoveFrontendStrip(fixture.ctx, 1, "SAS131", shared.BAY_CLEARED, "1234567", "EKCH", "EKCH_CL_DEL", true, false)
	require.ErrorIs(t, err, assert.AnError)
	assert.Equal(t, []bool{true, false}, fixture.updateClearedFlags)
	assert.Equal(t, []string{shared.BAY_NOT_CLEARED, shared.BAY_NOT_CLEARED}, fixture.updateClearedBays)
	assert.Equal(t, []string{shared.BAY_CLEARED, shared.BAY_NOT_CLEARED}, fixture.updateBayTargets)
	assert.False(t, fixture.strip.Cleared)
	assert.Equal(t, shared.BAY_NOT_CLEARED, fixture.strip.Bay)
}
