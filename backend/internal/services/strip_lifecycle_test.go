package services

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"FlightStrips/pkg/events/euroscope"
	"FlightStrips/pkg/events/frontend"
	pkgModels "FlightStrips/pkg/models"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- MoveStripBetween ----

func TestMoveStripBetween_AppendAtEnd(t *testing.T) {
	// insertAfter=nil and no strip comes after → append to end of bay
	ctx := context.Background()
	const session = int32(1)
	const callsign = "EZY001"
	const bay = shared.BAY_NOT_CLEARED

	var savedSeq int32
	stripRepo := &testutil.MockStripRepository{
		GetNextSequenceFn: func(_ context.Context, _ int32, _ string, prev int32) (int32, error) {
			assert.Equal(t, int32(0), prev) // no insertAfter → prev=0
			return 0, pgx.ErrNoRows         // nothing after
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, seq int32) (int64, error) {
			savedSeq = seq
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.MoveStripBetween(ctx, session, callsign, nil, bay)
	require.NoError(t, err)
	// calculateOrderBetween(0, nil) = 0+InitialOrderSpacing
	assert.Equal(t, int32(InitialOrderSpacing), savedSeq)
	require.Len(t, hub.BayEvents, 1)
}

func TestMoveStripBetween_MidpointInsertion(t *testing.T) {
	// insertAfter=AAA001 (seq=1000), next=2000 → midpoint=1500
	ctx := context.Background()
	const session = int32(1)
	const callsign = "NEW001"
	const bay = shared.BAY_NOT_CLEARED
	const predecessor = "AAA001"

	var savedSeq int32
	stripRepo := &testutil.MockStripRepository{
		GetSequenceFn: func(_ context.Context, _ int32, cs string, _ string) (int32, error) {
			assert.Equal(t, predecessor, cs)
			return int32(1000), nil
		},
		GetNextSequenceFn: func(_ context.Context, _ int32, _ string, prev int32) (int32, error) {
			assert.Equal(t, int32(1000), prev)
			return int32(2000), nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, cs string, _ string, seq int32) (int64, error) {
			assert.Equal(t, callsign, cs)
			savedSeq = seq
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	predecessorCopy := predecessor
	ref := &frontend.StripRef{Kind: "flight", Callsign: &predecessorCopy}
	err := svc.MoveStripBetween(ctx, session, callsign, ref, bay)
	require.NoError(t, err)
	assert.Equal(t, int32(1500), savedSeq, "midpoint of 1000..2000 should be 1500")
	require.Len(t, hub.BayEvents, 1)
}

func TestMoveStripBetween_GapExhaustion_TriggersRecalculation(t *testing.T) {
	// predecessor=1000, next=1001 → gap=1 ≤ MinOrderGap → recalculate
	ctx := context.Background()
	const session = int32(1)
	const callsign = "NEW002"
	const bay = shared.BAY_NOT_CLEARED
	const predecessor = "AAA001"

	seq1 := int32(1000)
	seq2 := int32(1001)

	var recalcCalled bool
	stripRepo := &testutil.MockStripRepository{
		GetSequenceFn: func(_ context.Context, _ int32, _ string, _ string) (int32, error) {
			return int32(1000), nil
		},
		GetNextSequenceFn: func(_ context.Context, _ int32, _ string, _ int32) (int32, error) {
			return int32(1001), nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			return 1, nil
		},
		RecalculateSequencesFn: func(_ context.Context, _ int32, _ string, spacing int32) error {
			recalcCalled = true
			assert.Equal(t, int32(InitialOrderSpacing), spacing)
			return nil
		},
		ListSequencesFn: func(_ context.Context, _ int32, _ string) ([]*models.StripSequence, error) {
			return []*models.StripSequence{
				{Callsign: "AAA001", Sequence: &seq1},
				{Callsign: "AAA002", Sequence: &seq2},
			}, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	predecessorCopy := predecessor
	ref := &frontend.StripRef{Kind: "flight", Callsign: &predecessorCopy}
	err := svc.MoveStripBetween(ctx, session, callsign, ref, bay)
	require.NoError(t, err)
	assert.True(t, recalcCalled, "recalculation should have been triggered")
}

// ---- ClearStrip / UnclearStrip ----

func TestClearStrip_MovesToClearedBay(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS999"
	const cid = "1234567"

	var movedToBay string
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			return &models.Strip{Session: session, Callsign: callsign, Bay: shared.BAY_NOT_CLEARED}, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, b string) (int32, error) {
			return int32(0), nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, b string, _ int32) (int64, error) {
			movedToBay = b
			return 1, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, _ bool, _ string, _ *int32) (int64, error) {
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)

	err := svc.ClearStrip(ctx, session, callsign, cid)
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_CLEARED, movedToBay)
	require.Len(t, esHub.ClearedFlags, 1)
	assert.Equal(t, true, esHub.ClearedFlags[0].Flag)
	assert.Equal(t, cid, esHub.ClearedFlags[0].Cid)
	assert.Equal(t, callsign, esHub.ClearedFlags[0].Callsign)
}

func TestUnclearStrip_MovesToNotClearedBay(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "DLH777"
	const cid = "9876543"
	owner := "EKCH_GND"
	getByCallsignCalls := 0
	var routeUpdateCallsign string
	var routeUpdateSession int32
	var routeUpdateSendUpdate bool

	var movedToBay string
	stripRepo := &testutil.MockStripRepository{
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			return int32(0), nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, b string, _ int32) (int64, error) {
			movedToBay = b
			return 1, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, _ bool, _ string, _ *int32) (int64, error) {
			return 1, nil
		},
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			getByCallsignCalls++
			if getByCallsignCalls == 1 {
				return &models.Strip{
					Callsign:       callsign,
					Version:        int32(2),
					Owner:          &owner,
					NextOwners:     []string{"EKCH_TWR"},
					PreviousOwners: []string{"EKCH_CL_DEL"},
				}, nil
			}
			return &models.Strip{
				Callsign:       callsign,
				Version:        int32(3),
				NextOwners:     []string{"EKCH_TWR"},
				PreviousOwners: []string{},
			}, nil
		},
		SetPreviousOwnersFn: func(_ context.Context, _ int32, _ string, previousOwners []string) error {
			assert.Empty(t, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, newOwner *string, version int32) (int64, error) {
			assert.Nil(t, newOwner)
			assert.Equal(t, int32(2), version)
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	routeRecalculator := &testutil.MockServer{
		UpdateRouteForStripFn: func(cs string, sess int32, sendUpdate bool) error {
			routeUpdateCallsign = cs
			routeUpdateSession = sess
			routeUpdateSendUpdate = sendUpdate
			return nil
		},
	}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)
	svc.SetRouteRecalculator(routeRecalculator)

	err := svc.UnclearStrip(ctx, session, callsign, cid)
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_NOT_CLEARED, movedToBay)
	require.Len(t, esHub.ClearedFlags, 1)
	assert.Equal(t, false, esHub.ClearedFlags[0].Flag)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, "", hub.OwnersUpdates[0].Owner)
	assert.Empty(t, hub.OwnersUpdates[0].PreviousOwners)
	assert.Equal(t, []string{"EKCH_TWR"}, hub.OwnersUpdates[0].NextOwners)
	assert.Equal(t, callsign, routeUpdateCallsign)
	assert.Equal(t, session, routeUpdateSession)
	assert.False(t, routeUpdateSendUpdate)
}

func TestClearStrip_NoEuroscopeHub(t *testing.T) {
	// Without an EuroScope hub attached, ClearStrip should still succeed
	ctx := context.Background()

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, session int32, callsign string) (*models.Strip, error) {
			return &models.Strip{Session: session, Callsign: callsign, Bay: shared.BAY_NOT_CLEARED}, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			return int32(0), nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			return 1, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, _ bool, _ string, _ *int32) (int64, error) {
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	// no SetEuroscopeHub

	err := svc.ClearStrip(ctx, 1, "EZY100", "CID123")
	require.NoError(t, err)
}

// ---- DeleteStrip ----

func TestDeleteStrip_CallsDeleteAndDisconnect(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "KLM500"

	var deleteCalled bool
	stripRepo := &testutil.MockStripRepository{
		DeleteFn: func(_ context.Context, s int32, cs string) error {
			assert.Equal(t, session, s)
			assert.Equal(t, callsign, cs)
			deleteCalled = true
			return nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	observer := &amanRemovalObserverSpy{}
	svc.SetEuroScopeAMANStripObserver(observer)

	err := svc.DeleteStrip(ctx, session, callsign)
	require.NoError(t, err)
	assert.True(t, deleteCalled)
	require.Len(t, hub.AircraftDisconnects, 1)
	assert.Equal(t, callsign, hub.AircraftDisconnects[0].Callsign)
	require.Equal(t, []string{"1:KLM500"}, observer.removed)
}

type amanRemovalObserverSpy struct {
	removed []string
}

func (*amanRemovalObserverSpy) ObserveEuroScopeStrip(context.Context, *models.Strip) error {
	return nil
}

func (s *amanRemovalObserverSpy) RemoveEuroScopeStrip(_ context.Context, session int32, callsign string) error {
	s.removed = append(s.removed, fmt.Sprintf("%d:%s", session, callsign))
	return nil
}

func TestDeleteStrip_PropagatesRepositoryError(t *testing.T) {
	ctx := context.Background()
	dbErr := errors.New("connection reset")

	stripRepo := &testutil.MockStripRepository{
		DeleteFn: func(_ context.Context, _ int32, _ string) error {
			return dbErr
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.DeleteStrip(ctx, 1, "ANY")
	require.ErrorIs(t, err, dbErr)
	// Disconnect is still sent even when Delete fails (code sends it unconditionally)
	require.Len(t, hub.AircraftDisconnects, 1)
}

// ---- FreeStrip ----

func TestFreeStrip_Success(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "TAP400"
	const ownerPos = "GND_N"

	owner := ownerPos
	strip := &models.Strip{
		ID:             30,
		Callsign:       callsign,
		Version:        int32(4),
		Owner:          &owner,
		NextOwners:     []string{"APP"},
		PreviousOwners: []string{"DEL_N"},
	}

	var capturedPreviousOwners []string
	var setOwnerNil bool
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		SetPreviousOwnersFn: func(_ context.Context, _ int32, _ string, prev []string) error {
			capturedPreviousOwners = prev
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, o *string, _ int32) (int64, error) {
			setOwnerNil = o == nil
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.FreeStrip(ctx, session, callsign, ownerPos)
	require.NoError(t, err)
	assert.True(t, setOwnerNil, "owner should be set to nil on free")
	assert.Contains(t, capturedPreviousOwners, ownerPos, "current owner should be added to previous owners")
	require.Len(t, hub.CoordinationFrees, 1)
	assert.Equal(t, callsign, hub.CoordinationFrees[0].Callsign)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, "", hub.OwnersUpdates[0].Owner, "owner should be cleared in the update")
}

func TestFreeStrip_NotOwner_ReturnsError(t *testing.T) {
	ctx := context.Background()
	const callsign = "BAW100"
	const actualOwner = "GND_N"

	owner := actualOwner
	strip := &models.Strip{Callsign: callsign, Owner: &owner}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.FreeStrip(ctx, 1, callsign, "DEL_N") // wrong position
	require.Error(t, err)
	assert.Empty(t, hub.CoordinationFrees)
}

func TestFreeStrip_NilOwner_ReturnsError(t *testing.T) {
	ctx := context.Background()
	strip := &models.Strip{Callsign: "EZY200", Owner: nil}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.FreeStrip(ctx, 1, "EZY200", "GND_N")
	require.Error(t, err)
}

// ---- CancelCoordinationTransfer ----

func TestCancelCoordinationTransfer_Success(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS001"
	const fromPos = "DEL_N"

	coord := &models.Coordination{
		ID:           77,
		FromPosition: fromPos,
		ToPosition:   "GND_N",
	}

	var deleted bool
	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Coordination, error) {
			return coord, nil
		},
		DeleteFn: func(_ context.Context, id int32) error {
			assert.Equal(t, coord.ID, id)
			deleted = true
			return nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(&testutil.MockStripRepository{})
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)

	err := svc.CancelCoordinationTransfer(ctx, session, callsign, fromPos)
	require.NoError(t, err)
	assert.True(t, deleted)
	require.Len(t, hub.CoordinationRejects, 1, "cancel notifies via SendCoordinationReject")
}

func TestCancelCoordinationTransfer_WrongInitiator_ReturnsError(t *testing.T) {
	ctx := context.Background()

	coord := &models.Coordination{
		ID:           78,
		FromPosition: "DEL_N",
		ToPosition:   "GND_N",
	}

	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Coordination, error) {
			return coord, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(&testutil.MockStripRepository{})
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)

	// GND_N did not initiate the transfer, only DEL_N can cancel
	err := svc.CancelCoordinationTransfer(ctx, 1, "SAS001", "GND_N")
	require.Error(t, err)
	assert.Empty(t, hub.CoordinationRejects)
}

// ---- AssumeStripCoordination ----

func TestAssumeStripCoordination_DirectAssume_UnownedStrip(t *testing.T) {
	// No pending coordination, strip is unowned → direct assume
	ctx := context.Background()
	const session = int32(1)
	const callsign = "IBE500"
	const position = "GND_N"

	strip := &models.Strip{
		ID:         50,
		Callsign:   callsign,
		Owner:      nil,
		NextOwners: []string{position},
		Version:    int32(2),
	}
	var getByCallsignCalls int

	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripIDFn: func(_ context.Context, _ int32, _ int32) (*models.Coordination, error) {
			return nil, pgx.ErrNoRows
		},
	}

	var ownerSet string
	var nextOwnersSet []string
	routeRecalculated := false
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			getByCallsignCalls++
			if getByCallsignCalls == 1 {
				return strip, nil
			}
			return &models.Strip{Callsign: callsign, NextOwners: []string{"APP_N"}}, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, next []string, _ []string) error {
			nextOwnersSet = next
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, o *string, v int32) (int64, error) {
			assert.NotNil(t, o)
			ownerSet = *o
			assert.Equal(t, strip.Version, v)
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	routeRecalculator := &testutil.MockServer{
		UpdateRouteForStripFn: func(cs string, sess int32, sendUpdate bool) error {
			assert.Equal(t, callsign, cs)
			assert.Equal(t, session, sess)
			assert.False(t, sendUpdate)
			routeRecalculated = true
			return nil
		},
	}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)
	svc.SetRouteRecalculator(routeRecalculator)

	err := svc.AssumeStripCoordination(ctx, session, callsign, position)
	require.NoError(t, err)
	assert.Equal(t, position, ownerSet)
	assert.Empty(t, nextOwnersSet)
	require.Len(t, hub.CoordinationAssumes, 1)
	assert.Equal(t, position, hub.CoordinationAssumes[0].Position)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, []string{"APP_N"}, hub.OwnersUpdates[0].NextOwners)
	assert.True(t, routeRecalculated, "route must be recalculated after directly assuming an unowned strip")
}

func TestAssumeStripCoordination_WithCoordination_AcceptsIt(t *testing.T) {
	// Pending coordination targeting this position → AcceptCoordination
	ctx := context.Background()
	const session = int32(1)
	const callsign = "AFR600"
	const position = "GND_N"
	const fromPos = "DEL_N"

	strip := &models.Strip{
		ID:             60,
		Callsign:       callsign,
		Version:        int32(3),
		NextOwners:     []string{position},
		PreviousOwners: []string{},
	}

	coord := &models.Coordination{
		ID:           88,
		Session:      session,
		StripID:      strip.ID,
		FromPosition: fromPos,
		ToPosition:   position,
	}

	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripIDFn: func(_ context.Context, _ int32, _ int32) (*models.Coordination, error) {
			return coord, nil
		},
		DeleteFn: func(_ context.Context, _ int32) error { return nil },
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, _ []string, _ []string) error {
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, _ *string, _ int32) (int64, error) {
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)

	err := svc.AssumeStripCoordination(ctx, session, callsign, position)
	require.NoError(t, err)
	require.Len(t, hub.CoordinationAssumes, 1)
	assert.Equal(t, position, hub.CoordinationAssumes[0].Position)
}

func TestAssumeStripCoordination_WithTowerCoordination_DoesNotMoveToLowerTaxiBay(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS654"
	const position = "118.105"
	const fromPos = "121.630"

	strip := &models.Strip{
		ID:             61,
		Callsign:       callsign,
		Bay:            shared.BAY_TAXI,
		Version:        int32(4),
		NextOwners:     []string{position},
		PreviousOwners: []string{},
	}

	coord := &models.Coordination{
		ID:           89,
		Session:      session,
		StripID:      strip.ID,
		FromPosition: fromPos,
		ToPosition:   position,
	}

	moved := false
	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripIDFn: func(_ context.Context, _ int32, _ int32) (*models.Coordination, error) {
			return coord, nil
		},
		DeleteFn: func(_ context.Context, _ int32) error { return nil },
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, _ []string, _ []string) error {
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, _ *string, _ int32) (int64, error) {
			return 1, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			moved = true
			return 0, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			moved = true
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)

	err := svc.AssumeStripCoordination(ctx, session, callsign, position)
	require.NoError(t, err)
	assert.False(t, moved)
	require.Len(t, hub.CoordinationAssumes, 1)
	assert.Equal(t, position, hub.CoordinationAssumes[0].Position)
}

func TestAssumeStripCoordination_AlreadyOwned_ReturnsError(t *testing.T) {
	ctx := context.Background()
	other := "TWR_N"
	strip := &models.Strip{
		ID:       70,
		Callsign: "EZY700",
		Owner:    &other,
		Version:  1,
	}

	coordRepo := &testutil.MockCoordinationRepository{
		GetByStripIDFn: func(_ context.Context, _ int32, _ int32) (*models.Coordination, error) {
			return nil, pgx.ErrNoRows
		},
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetCoordinationRepo(coordRepo)

	err := svc.AssumeStripCoordination(ctx, 1, "EZY700", "GND_N")
	require.Error(t, err)
	assert.Empty(t, hub.CoordinationAssumes)
}

// ---- UpdateGroundState ----

func TestUpdateGroundState_StripNotFound_ReturnsNil(t *testing.T) {
	ctx := context.Background()

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return nil, pgx.ErrNoRows
		},
	}

	svc := newWorkflowTestService(stripRepo)
	err := svc.UpdateGroundState(ctx, 1, "GHOST", "PUSH", "EKCH")
	require.NoError(t, err)
}

func TestUpdateGroundState_SameState_IsNoop(t *testing.T) {
	ctx := context.Background()
	state := "PUSH"
	strip := &models.Strip{Callsign: "SAS100", State: &state, Bay: shared.BAY_PUSH}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	// Same ground state — should return immediately without calling UpdateGroundState
	err := svc.UpdateGroundState(ctx, 1, "SAS100", "PUSH", "EKCH")
	require.NoError(t, err)
}

func TestUpdateGroundState_DepartIgnoresStaleTaxiState(t *testing.T) {
	ctx := context.Background()
	state := euroscope.GroundStateDepart
	strip := &models.Strip{
		Callsign: "SAS101",
		State:    &state,
		Bay:      shared.BAY_DEPART,
		Origin:   "EKCH",
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	err := svc.UpdateGroundState(ctx, 1, "SAS101", euroscope.GroundStateTaxi, "EKCH")
	require.NoError(t, err)
}

func TestUpdateGroundState_AirborneIgnoresStaleTaxiState(t *testing.T) {
	ctx := context.Background()
	strip := &models.Strip{
		Callsign: "SAS102",
		Bay:      shared.BAY_AIRBORNE,
		Origin:   "EKCH",
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	err := svc.UpdateGroundState(ctx, 1, "SAS102", euroscope.GroundStateTaxi, "EKCH")
	require.NoError(t, err)
}

func TestUpdateGroundState_NewState_UpdatesAndMovesBay(t *testing.T) {
	ctx := context.Background()
	oldState := ""
	strip := &models.Strip{
		Callsign: "DLH200",
		State:    &oldState,
		Bay:      shared.BAY_CLEARED,
		Origin:   "EKCH",
	}

	var updatedState string
	var updatedBay string
	var movedToBay string

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateGroundStateFn: func(_ context.Context, _ int32, _ string, state *string, bay string, _ *int32) (int64, error) {
			if state != nil {
				updatedState = *state
			}
			updatedBay = bay
			return 1, nil
		},
		// MoveToBay calls GetMaxSequenceInBay + UpdateBayAndSequence
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			return int32(0), nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, b string, _ int32) (int64, error) {
			movedToBay = b
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.UpdateGroundState(ctx, 1, "DLH200", "PUSH", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, "PUSH", updatedState)
	assert.Equal(t, shared.BAY_PUSH, updatedBay)
	assert.Equal(t, shared.BAY_PUSH, movedToBay, "strip should be moved to PUSH bay")
}

func TestUpdateGroundState_ArrivalPreservesArrivalBay(t *testing.T) {
	ctx := context.Background()
	oldState := ""
	strip := &models.Strip{
		Callsign:    "SAS321",
		State:       &oldState,
		Bay:         shared.BAY_FINAL,
		Destination: "EKCH",
	}

	var updatedState string
	var updatedBay string
	moved := false

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateGroundStateFn: func(_ context.Context, _ int32, _ string, state *string, bay string, _ *int32) (int64, error) {
			if state != nil {
				updatedState = *state
			}
			updatedBay = bay
			return 1, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			moved = true
			return 0, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(&testutil.MockFrontendHub{})

	err := svc.UpdateGroundState(ctx, 1, "SAS321", "DEPA", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, "DEPA", updatedState)
	assert.Equal(t, shared.BAY_FINAL, updatedBay)
	assert.False(t, moved, "arrival strips should not be re-sequenced into a departure bay on ground-state updates")
}

func TestUpdateGroundState_TaxiNoGndOnline_MovesToTaxiLwr(t *testing.T) {
	ctx := context.Background()
	oldState := ""
	strip := &models.Strip{
		Callsign: "SAS400",
		State:    &oldState,
		Bay:      shared.BAY_PUSH,
		Origin:   "EKCH",
	}

	var updatedBay string
	var movedToBay string

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateGroundStateFn: func(_ context.Context, _ int32, _ string, _ *string, bay string, _ *int32) (int64, error) {
			updatedBay = bay
			return 1, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			return 0, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, b string, _ int32) (int64, error) {
			movedToBay = b
			return 1, nil
		},
	}

	// No GND controllers online — only TWR
	controllerRepo := &testutil.MockControllerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Position: "118.105"}, // EKCH_M_TWR (TWR section)
			}, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(&testutil.MockFrontendHub{})
	svc.SetControllerRepo(controllerRepo)

	err := svc.UpdateGroundState(ctx, 1, "SAS400", "TAXI", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_TAXI_LWR, updatedBay, "no GND online → should assign TAXI_LWR")
	assert.Equal(t, shared.BAY_TAXI_LWR, movedToBay, "strip should move to TAXI_LWR")
}

func TestUpdateGroundState_TaxiGndOnline_MovesToTaxi(t *testing.T) {
	ctx := context.Background()
	oldState := ""
	strip := &models.Strip{
		Callsign: "SAS401",
		State:    &oldState,
		Bay:      shared.BAY_PUSH,
		Origin:   "EKCH",
	}

	var updatedBay string

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateGroundStateFn: func(_ context.Context, _ int32, _ string, _ *string, bay string, _ *int32) (int64, error) {
			updatedBay = bay
			return 1, nil
		},
		GetMaxSequenceInBayFn: func(_ context.Context, _ int32, _ string) (int32, error) {
			return 0, nil
		},
		UpdateBayAndSequenceFn: func(_ context.Context, _ int32, _ string, _ string, _ int32) (int64, error) {
			return 1, nil
		},
	}

	// GND is online — split ops
	controllerRepo := &testutil.MockControllerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.Controller, error) {
			return []*models.Controller{
				{Position: "121.630"}, // EKCH_AA_GND (GND section)
			}, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(&testutil.MockFrontendHub{})
	svc.SetControllerRepo(controllerRepo)

	err := svc.UpdateGroundState(ctx, 1, "SAS401", "TAXI", "EKCH")
	require.NoError(t, err)
	assert.Equal(t, shared.BAY_TAXI, updatedBay, "GND online → should assign upper TAXI bay")
}

// ---- AutoAssumeForClearedStrip edge cases ----

func TestAutoAssumeForClearedStrip_NilSectorOwnerRepo_ReturnsNil(t *testing.T) {
	ctx := context.Background()
	svc := newWorkflowTestService(&testutil.MockStripRepository{})
	// sectorOwnerRepo is not set — should be a no-op
	err := svc.AutoAssumeForClearedStrip(ctx, 1, "ANY")
	require.NoError(t, err)
}

func TestAutoAssumeForClearedStrip_SetOwnerVersionConflict_NoUpdate(t *testing.T) {
	// SetOwner returns 0 (version mismatch) → no OwnersUpdate sent
	ctx := context.Background()
	const session = int32(1)
	const callsign = "EZY555"
	const sqPosition = "GND_N"

	strip := &models.Strip{Callsign: callsign, Version: 5, NextOwners: []string{}, PreviousOwners: []string{}}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, nextOwners []string, previousOwners []string) error {
			assert.Empty(t, nextOwners)
			assert.Empty(t, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, _ *string, _ int32) (int64, error) {
			return 0, nil // version conflict — no rows updated
		},
	}

	sectorRepo := &testutil.MockSectorOwnerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.SectorOwner, error) {
			return []*models.SectorOwner{
				{Position: sqPosition, Sector: []string{"SQ"}},
			}, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetSectorOwnerRepo(sectorRepo)

	err := svc.AutoAssumeForClearedStrip(ctx, session, callsign)
	require.NoError(t, err)
	assert.Empty(t, hub.OwnersUpdates, "no update should be sent when SetOwner returns 0 rows")
}

// ---- AutoAssumeForControllerOnline edge cases ----

func TestAutoAssumeForControllerOnline_MultipleMatchingStrips(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const position = "DEL_N"

	strips := []*models.Strip{
		{Callsign: "A001", Cleared: true, Owner: nil, NextOwners: []string{position}, Version: 1},
		{Callsign: "A002", Cleared: true, Owner: nil, NextOwners: []string{position}, Version: 2},
		{Callsign: "A003", Cleared: true, Owner: nil, NextOwners: []string{"GND_N"}, Version: 3}, // different next owner
	}

	assumedCallsigns := map[string]bool{}
	stripRepo := &testutil.MockStripRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Strip, error) {
			return strips, nil
		},
		GetByCallsignFn: func(_ context.Context, _ int32, cs string) (*models.Strip, error) {
			return &models.Strip{Callsign: cs, NextOwners: []string{"APP_N"}}, nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, cs string, _ *string, _ int32) (int64, error) {
			assumedCallsigns[cs] = true
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.AutoAssumeForControllerOnline(ctx, session, position)
	require.NoError(t, err)
	assert.True(t, assumedCallsigns["A001"])
	assert.True(t, assumedCallsigns["A002"])
	assert.False(t, assumedCallsigns["A003"], "A003 has a different next owner and should not be assumed")
	assert.Len(t, hub.OwnersUpdates, 2)
}

func TestAutoAssumeForControllerOnline_SetOwnerConflict_SkipsUpdate(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const position = "GND_N"

	strips := []*models.Strip{
		{Callsign: "B001", Cleared: true, Owner: nil, NextOwners: []string{position}, Version: 1},
	}

	stripRepo := &testutil.MockStripRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Strip, error) {
			return strips, nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, _ *string, _ int32) (int64, error) {
			return 0, nil // another goroutine claimed it first
		},
	}

	hub := &testutil.MockFrontendHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)

	err := svc.AutoAssumeForControllerOnline(ctx, session, position)
	require.NoError(t, err)
	assert.Empty(t, hub.OwnersUpdates, "no update when SetOwner returns 0 rows")
}

// ---- PropagateRunwayChange ----

func TestPropagateRunwayChange_UpdatesMatchingDepartureStrips(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const airport = "EKCH"
	oldRunway := "22L"
	newRunway := "04R"

	strips := []*models.Strip{
		{Callsign: "SAS1", Origin: airport, Destination: "EGLL", Runway: &oldRunway}, // departure, matches old runway
		{Callsign: "SAS2", Origin: airport, Destination: "EGLL", Runway: &newRunway}, // departure, already on new runway
		{Callsign: "SAS3", Origin: "EGLL", Destination: airport, Runway: &oldRunway}, // arrival — old runway list doesn't cover this
	}

	updatedCallsigns := map[string]string{}
	stripRepo := &testutil.MockStripRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Strip, error) {
			return strips, nil
		},
		UpdateRunwayFn: func(_ context.Context, _ int32, cs string, rwy *string, _ *int32) (int64, error) {
			updatedCallsigns[cs] = *rwy
			return 1, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)

	oldRunways := pkgModels.ActiveRunways{DepartureRunways: []string{oldRunway}, ArrivalRunways: []string{}}
	newRunways := pkgModels.ActiveRunways{DepartureRunways: []string{newRunway}, ArrivalRunways: []string{}}

	err := svc.PropagateRunwayChange(ctx, session, airport, oldRunways, newRunways)
	require.NoError(t, err)
	assert.Equal(t, newRunway, updatedCallsigns["SAS1"], "SAS1 should get updated to new departure runway")
	assert.NotContains(t, updatedCallsigns, "SAS2", "SAS2 is already on the new runway")
	assert.NotContains(t, updatedCallsigns, "SAS3", "SAS3 is an arrival, departure runway list doesn't apply")
}

func TestPropagateRunwayChange_KeepsArrivalsOnRunwaysStillActive(t *testing.T) {
	const airport = "EKCH"
	for _, test := range []struct {
		name     string
		old, new []string
		want     map[string]string
	}{
		{"arrival runways unchanged", []string{"22L", "22R"}, []string{"22L", "22R"}, map[string]string{}},
		{"runway added first", []string{"22L"}, []string{"22R", "22L"}, map[string]string{}},
		{"runway removed", []string{"22L", "22R"}, []string{"22L"}, map[string]string{"RIGHT": "22L"}},
		{"direction changed", []string{"22L", "22R"}, []string{"04L"}, map[string]string{"LEFT": "04L", "RIGHT": "04L"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			left, right := "22L", "22R"
			updated := map[string]string{}
			svc := newWorkflowTestService(&testutil.MockStripRepository{
				ListFn: func(context.Context, int32) ([]*models.Strip, error) {
					return []*models.Strip{
						{Callsign: "LEFT", Origin: "EGLL", Destination: airport, Runway: &left},
						{Callsign: "RIGHT", Origin: "EGLL", Destination: airport, Runway: &right},
					}, nil
				},
				UpdateRunwayFn: func(_ context.Context, _ int32, callsign string, runway *string, _ *int32) (int64, error) {
					updated[callsign] = *runway
					return 1, nil
				},
			})
			require.NoError(t, svc.PropagateRunwayChange(context.Background(), 1, airport,
				pkgModels.ActiveRunways{ArrivalRunways: test.old}, pkgModels.ActiveRunways{ArrivalRunways: test.new}))
			assert.Equal(t, test.want, updated)
		})
	}
}

func TestPropagateRunwayChange_NoNewRunways_SkipsUpdate(t *testing.T) {
	ctx := context.Background()
	oldRunway := "22L"

	strips := []*models.Strip{
		{Callsign: "EZY1", Origin: "EKCH", Destination: "EGLL", Runway: &oldRunway},
	}

	stripRepo := &testutil.MockStripRepository{
		ListFn: func(_ context.Context, _ int32) ([]*models.Strip, error) {
			return strips, nil
		},
	}

	svc := newWorkflowTestService(stripRepo)

	oldRunways := pkgModels.ActiveRunways{DepartureRunways: []string{oldRunway}}
	newRunways := pkgModels.ActiveRunways{DepartureRunways: []string{}} // empty new list

	err := svc.PropagateRunwayChange(ctx, 1, "EKCH", oldRunways, newRunways)
	require.NoError(t, err)
	// UpdateRunway should NOT have been called (no new runway to assign)
}

// ---- UpdateClearedFlagForMove ----

func TestUpdateClearedFlagForMove_FlagChangesToCleared_TriggersAutoAssume(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS010"
	const cid = "111222"
	const sqPosition = "GND_N"

	strip := &models.Strip{
		Callsign:       callsign,
		Cleared:        false, // currently NOT cleared
		Version:        int32(7),
		NextOwners:     []string{},
		PreviousOwners: []string{},
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, cleared bool, _ string, _ *int32) (int64, error) {
			assert.True(t, cleared)
			return 1, nil
		},
		// AutoAssumeForClearedStrip updates owners before setting the owner.
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, nextOwners []string, previousOwners []string) error {
			assert.Empty(t, nextOwners)
			assert.Empty(t, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, _ int32) (int64, error) {
			assert.Equal(t, sqPosition, *owner)
			return 1, nil
		},
	}

	sectorRepo := &testutil.MockSectorOwnerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.SectorOwner, error) {
			return []*models.SectorOwner{
				{Position: sqPosition, Sector: []string{"SQ"}},
			}, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)
	svc.SetSectorOwnerRepo(sectorRepo)

	err := svc.UpdateClearedFlagForMove(ctx, session, callsign, true, shared.BAY_CLEARED, cid)
	require.NoError(t, err)
	// AutoAssume should have been triggered → owner update sent
	require.Len(t, hub.OwnersUpdates, 1)
	// EuroScope should be notified
	require.Len(t, esHub.ClearedFlags, 1)
	assert.True(t, esHub.ClearedFlags[0].Flag)
}

func TestUpdateClearedFlagForMove_UnownedStripTracksClearingPositionInPreviousOwners(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "SAS011"
	const cid = "111222"
	const deliveryPosition = "EKCH_CL_DEL"
	const sqPosition = "GND_N"

	strip := &models.Strip{
		Callsign:       callsign,
		Cleared:        false,
		Version:        int32(8),
		NextOwners:     []string{sqPosition, "EKCH_TWR"},
		PreviousOwners: []string{},
	}
	getByCallsignCalls := 0

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			getByCallsignCalls++
			if getByCallsignCalls == 1 {
				return strip, nil
			}
			return &models.Strip{
				Callsign:       callsign,
				NextOwners:     []string{"EKCH_TWR"},
				PreviousOwners: []string{deliveryPosition},
			}, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, cleared bool, bay string, _ *int32) (int64, error) {
			assert.True(t, cleared)
			assert.Equal(t, shared.BAY_CLEARED, bay)
			return 1, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, nextOwners []string, previousOwners []string) error {
			assert.Equal(t, []string{"EKCH_TWR"}, nextOwners)
			assert.Equal(t, []string{deliveryPosition}, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, _ int32) (int64, error) {
			require.NotNil(t, owner)
			assert.Equal(t, sqPosition, *owner)
			return 1, nil
		},
	}

	controllerRepo := &testutil.MockControllerRepository{
		GetByCidFn: func(_ context.Context, gotCid string) (*models.Controller, error) {
			assert.Equal(t, cid, gotCid)
			return &models.Controller{Position: deliveryPosition}, nil
		},
	}

	sectorRepo := &testutil.MockSectorOwnerRepository{
		ListBySessionFn: func(_ context.Context, _ int32) ([]*models.SectorOwner, error) {
			return []*models.SectorOwner{
				{Position: sqPosition, Sector: []string{"SQ"}},
			}, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)
	svc.SetSectorOwnerRepo(sectorRepo)
	svc.SetControllerRepo(controllerRepo)

	err := svc.UpdateClearedFlagForMove(ctx, session, callsign, true, shared.BAY_CLEARED, cid)
	require.NoError(t, err)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, sqPosition, hub.OwnersUpdates[0].Owner)
	assert.Equal(t, []string{"EKCH_TWR"}, hub.OwnersUpdates[0].NextOwners)
	assert.Equal(t, []string{deliveryPosition}, hub.OwnersUpdates[0].PreviousOwners)
	require.Len(t, esHub.ClearedFlags, 1)
	assert.True(t, esHub.ClearedFlags[0].Flag)
}

func TestUpdateClearedFlagForMove_FlagUnchanged_NoSideEffects(t *testing.T) {
	ctx := context.Background()

	strip := &models.Strip{
		Callsign: "EZY020",
		Cleared:  true, // already cleared
		Version:  int32(2),
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, _ bool, _ string, _ *int32) (int64, error) {
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)

	// Passing cleared=true when strip is already cleared → no side-effects
	err := svc.UpdateClearedFlagForMove(ctx, 1, "EZY020", true, shared.BAY_CLEARED, "CID")
	require.NoError(t, err)
	assert.Empty(t, hub.OwnersUpdates, "no auto-assume when flag didn't change")
	assert.Empty(t, esHub.ClearedFlags, "no EuroScope notification when flag didn't change")
}

func TestConfirmPdcClearance_FlagUnchanged_DoesNotNotifyEuroscope(t *testing.T) {
	ctx := context.Background()

	strip := &models.Strip{
		Callsign: "EZY022",
		Cleared:  true,
		Version:  int32(3),
	}

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			return strip, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, cleared bool, bay string, _ *int32) (int64, error) {
			assert.True(t, cleared)
			assert.Equal(t, shared.BAY_CLEARED, bay)
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)

	err := svc.ConfirmPdcClearance(ctx, 1, "EZY022", shared.BAY_CLEARED, "CID")
	require.NoError(t, err)
	assert.Empty(t, hub.OwnersUpdates, "no auto-assume when strip was already cleared")
	assert.Empty(t, esHub.ClearedFlags, "PDC confirmation no longer notifies EuroScope directly")
}

func TestUpdateClearedFlagForMove_ToNotCleared_ClearsOwner(t *testing.T) {
	ctx := context.Background()
	const session = int32(1)
	const callsign = "EZY021"
	owner := "EKCH_GND"
	getByCallsignCalls := 0
	var routeUpdateCallsign string
	var routeUpdateSession int32
	var routeUpdateSendUpdate bool

	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(_ context.Context, _ int32, _ string) (*models.Strip, error) {
			getByCallsignCalls++
			if getByCallsignCalls == 1 {
				return &models.Strip{
					Callsign:       callsign,
					Cleared:        true,
					Version:        int32(4),
					Owner:          &owner,
					NextOwners:     []string{"EKCH_TWR"},
					PreviousOwners: []string{"EKCH_CL_DEL"},
				}, nil
			}
			if getByCallsignCalls == 2 {
				return &models.Strip{
					Callsign:       callsign,
					Version:        int32(5),
					Owner:          &owner,
					NextOwners:     []string{"EKCH_TWR"},
					PreviousOwners: []string{},
				}, nil
			}

			return &models.Strip{
				Callsign:       callsign,
				Version:        int32(6),
				Owner:          nil,
				NextOwners:     []string{"EKCH_TWR"},
				PreviousOwners: []string{},
			}, nil
		},
		UpdateClearedFlagFn: func(_ context.Context, _ int32, _ string, cleared bool, bay string, _ *int32) (int64, error) {
			assert.False(t, cleared)
			assert.Equal(t, shared.BAY_NOT_CLEARED, bay)
			return 1, nil
		},
		SetPreviousOwnersFn: func(_ context.Context, _ int32, _ string, previousOwners []string) error {
			assert.Empty(t, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, newOwner *string, version int32) (int64, error) {
			assert.Nil(t, newOwner)
			assert.Equal(t, int32(5), version)
			return 1, nil
		},
	}

	hub := &testutil.MockFrontendHub{}
	routeRecalculator := &testutil.MockServer{
		UpdateRouteForStripFn: func(cs string, sess int32, sendUpdate bool) error {
			routeUpdateCallsign = cs
			routeUpdateSession = sess
			routeUpdateSendUpdate = sendUpdate
			return nil
		},
	}
	esHub := &testutil.MockEuroscopeHub{}
	svc := newWorkflowTestService(stripRepo)
	svc.SetFrontendHub(hub)
	svc.SetEuroscopeHub(esHub)
	svc.SetRouteRecalculator(routeRecalculator)

	err := svc.UpdateClearedFlagForMove(ctx, session, callsign, false, shared.BAY_NOT_CLEARED, "CID")
	require.NoError(t, err)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, "", hub.OwnersUpdates[0].Owner)
	assert.Empty(t, hub.OwnersUpdates[0].PreviousOwners)
	assert.Equal(t, []string{"EKCH_TWR"}, hub.OwnersUpdates[0].NextOwners)
	require.Len(t, esHub.ClearedFlags, 1)
	assert.False(t, esHub.ClearedFlags[0].Flag)
	assert.Equal(t, callsign, routeUpdateCallsign)
	assert.Equal(t, session, routeUpdateSession)
	assert.False(t, routeUpdateSendUpdate)
}

func TestEndCoordinationWithoutAcceptance_RouteFailureStillEndsTransfer(t *testing.T) {
	for name, end := range map[string]func(*StripService) error{
		"reject": func(svc *StripService) error {
			return svc.RejectCoordination(context.Background(), 1, "SAS001", "GND_N")
		},
		"cancel": func(svc *StripService) error {
			return svc.CancelCoordinationTransfer(context.Background(), 1, "SAS001", "DEL_N")
		},
	} {
		t.Run(name, func(t *testing.T) {
			var deleted bool
			recalculations := 0
			hub := &testutil.MockFrontendHub{}
			svc := newWorkflowTestService(&testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
					return &models.Strip{Callsign: "SAS001"}, nil
				},
			})
			svc.SetFrontendHub(hub)
			svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
				GetByStripCallsignFn: func(context.Context, int32, string) (*models.Coordination, error) {
					return &models.Coordination{ID: 79, FromPosition: "DEL_N", ToPosition: "GND_N"}, nil
				},
				DeleteFn: func(context.Context, int32) error {
					deleted = true
					return nil
				},
			})
			svc.SetRouteRecalculator(&testutil.MockServer{
				UpdateRouteForStripFn: func(string, int32, bool) error {
					assert.True(t, deleted, "the route stays protected until the coordination is gone")
					recalculations++
					return errors.New("route unavailable")
				},
			})

			require.NoError(t, end(svc))
			assert.Equal(t, 1, recalculations)
			require.Len(t, hub.CoordinationRejects, 1)
		})
	}
}

func TestCancelCoordinationTransfer_AirborneRouteRefresh(t *testing.T) {
	for _, test := range []struct {
		name        string
		origin      string
		destination string
		want        int
	}{
		{"departure keeps its next owners", "EKCH", "ENGM", 0},
		{"missed approach is refreshed", "ENGM", "EKCH", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			recalculations := 0
			hub := &testutil.MockFrontendHub{}
			svc := newWorkflowTestService(&testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
					return &models.Strip{Callsign: "SAS001", Bay: shared.BAY_AIRBORNE, Origin: test.origin, Destination: test.destination}, nil
				},
			})
			svc.SetSessionRepo(&testutil.MockSessionRepository{GetByIDFn: func(_ context.Context, id int32) (*models.Session, error) {
				return &models.Session{ID: id, Airport: "EKCH"}, nil
			}})
			svc.SetFrontendHub(hub)
			svc.SetCoordinationRepo(&testutil.MockCoordinationRepository{
				GetByStripCallsignFn: func(context.Context, int32, string) (*models.Coordination, error) {
					return &models.Coordination{ID: 80, FromPosition: "APP", ToPosition: "CTR"}, nil
				},
				DeleteFn: func(context.Context, int32) error { return nil },
			})
			svc.SetRouteRecalculator(&testutil.MockServer{
				UpdateRouteForStripFn: func(string, int32, bool) error {
					recalculations++
					return nil
				},
			})

			require.NoError(t, svc.CancelCoordinationTransfer(context.Background(), 1, "SAS001", "APP"))
			assert.Equal(t, test.want, recalculations)
			require.Len(t, hub.CoordinationRejects, 1)
		})
	}
}
