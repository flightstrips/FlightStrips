package services

import (
	"FlightStrips/internal/models"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type clearedHandoverRouteStub struct {
	target             string
	resolveCalls       int
	resolvedStrip      *models.Strip
	ownerAtRouteUpdate string
}

func (s *clearedHandoverRouteStub) ResolveClearedStripOwnerContext(_ context.Context, strip *models.Strip, _ int32) (string, bool, error) {
	s.resolveCalls++
	s.resolvedStrip = strip
	return s.target, true, nil
}

func TestRepeatedClearanceDoesNotReclaimTransferredDeparture(t *testing.T) {
	for _, source := range []string{"frontend", "euroscope", "pdc confirmation"} {
		t.Run(source, func(t *testing.T) {
			owner := "121.730"
			strip := &models.Strip{Callsign: "SAS123", Origin: "EKCH", Destination: "ENGM", Bay: shared.BAY_CLEARED, Cleared: true, Owner: &owner, PdcState: "CONFIRMED"}
			repo := &testutil.MockStripRepository{
				GetByCallsignFn:     func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
				UpdateClearedFlagFn: func(context.Context, int32, string, bool, string, *int32) (int64, error) { return 1, nil },
			}
			route := &clearedHandoverRouteStub{target: "121.905"}
			hub := &testutil.MockFrontendHub{}
			service := newWorkflowTestService(repo, WithRouteRecalculator(route), WithStripEventPublisher(hub))
			var err error
			switch source {
			case "frontend":
				err = service.UpdateClearedFlagForMove(context.Background(), 42, strip.Callsign, true, shared.BAY_CLEARED, "CID")
			case "euroscope":
				err = service.UpdateClearedFlag(context.Background(), 42, strip.Callsign, true)
			case "pdc confirmation":
				err = service.ConfirmPdcClearance(context.Background(), 42, strip.Callsign, shared.BAY_CLEARED, "CID")
			}
			require.NoError(t, err)
			assert.Zero(t, route.resolveCalls)
			assert.Equal(t, "121.730", *strip.Owner)
			assert.Empty(t, hub.OwnersUpdates)
		})
	}
}

func (s *clearedHandoverRouteStub) UpdateRouteForStrip(string, int32, bool) error {
	return nil
}

func (s *clearedHandoverRouteStub) UpdateRouteForStripContext(context.Context, string, int32, bool) error {
	if s.resolvedStrip != nil && s.resolvedStrip.Owner != nil {
		s.ownerAtRouteUpdate = *s.resolvedStrip.Owner
	}
	return nil
}

func (s *clearedHandoverRouteStub) ComputeNextDisplayForStripContext(context.Context, *models.Strip, int32) (*models.NextDisplay, error) {
	return &models.NextDisplay{Label: "AD", Frequency: "121.905"}, nil
}

func TestWithRouteRecalculatorWiresHandoverAndDisplayCapabilities(t *testing.T) {
	route := &clearedHandoverRouteStub{}

	service := newWorkflowTestService(&testutil.MockStripRepository{}, WithRouteRecalculator(route))

	assert.Same(t, route, service.routeRecalculator)
	assert.Same(t, route, service.routeDisplayComputer)
	assert.Same(t, route, service.clearedOwnerResolver)
}

func TestAutoAssumeForClearedStrip_UsesRadioHandoverResolverWithoutCoordination(t *testing.T) {
	const (
		session  = int32(42)
		callsign = "SAS380"
		target   = "121.905"
	)
	ownerSet := false
	stripRepo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) {
			if !ownerSet {
				return &models.Strip{
					Callsign:    callsign,
					Origin:      "EKCH",
					Destination: "EKBI",
					Bay:         "CLEARED",
					Version:     7,
					NextOwners:  []string{target},
				}, nil
			}

			owner := target
			return &models.Strip{
				Callsign:   callsign,
				Owner:      &owner,
				NextOwners: []string{"121.730"},
			}, nil
		},
		SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, nextOwners, previousOwners []string) error {
			assert.Empty(t, nextOwners)
			assert.Empty(t, previousOwners)
			return nil
		},
		SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, version int32) (int64, error) {
			require.NotNil(t, owner)
			assert.Equal(t, target, *owner)
			assert.Equal(t, int32(7), version)
			ownerSet = true
			return 1, nil
		},
	}
	hub := &testutil.MockFrontendHub{}
	service := newWorkflowTestService(stripRepo)
	service.SetFrontendHub(hub)
	route := &clearedHandoverRouteStub{target: target}
	service.SetRouteRecalculator(route)

	err := service.AutoAssumeForClearedStrip(context.Background(), session, callsign)

	require.NoError(t, err)
	assert.Equal(t, target, route.ownerAtRouteUpdate)
	require.Len(t, hub.OwnersUpdates, 1)
	assert.Equal(t, target, hub.OwnersUpdates[0].Owner)
	assert.Equal(t, []string{"121.730"}, hub.OwnersUpdates[0].NextOwners)
	require.NotNil(t, hub.OwnersUpdates[0].NextDisplay)
	assert.Equal(t, "AD", hub.OwnersUpdates[0].NextDisplay.Label)
	assert.Equal(t, "121.905", hub.OwnersUpdates[0].NextDisplay.Frequency)
}

func TestAutoAssumeUnownedClearedStrip_RechecksOwnership(t *testing.T) {
	owner := "121.730"
	strip := &models.Strip{Callsign: "SAS123", Origin: "EKCH", Bay: shared.BAY_CLEARED, Owner: &owner}
	repo := &testutil.MockStripRepository{
		GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
	}
	route := &clearedHandoverRouteStub{target: "121.905"}
	hub := &testutil.MockFrontendHub{}
	service := newWorkflowTestService(repo, WithRouteRecalculator(route), WithStripEventPublisher(hub))

	require.NoError(t, service.AutoAssumeUnownedClearedStripByCid(context.Background(), 42, strip.Callsign, ""))
	assert.Zero(t, route.resolveCalls)
	assert.Equal(t, "121.730", *strip.Owner)
	assert.Empty(t, hub.OwnersUpdates)
}

func TestAutoAssumeUnownedClearedStrip_UsesResolvedPlannerOrApron(t *testing.T) {
	for _, target := range []string{"121.905", "121.730"} {
		t.Run(target, func(t *testing.T) {
			strip := &models.Strip{Callsign: "SAS123", Origin: "EKCH", Bay: shared.BAY_CLEARED, Version: 7}
			repo := &testutil.MockStripRepository{
				GetByCallsignFn:            func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
				SetNextAndPreviousOwnersFn: func(context.Context, int32, string, []string, []string) error { return nil },
				SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, version int32) (int64, error) {
					require.Equal(t, target, *owner)
					require.EqualValues(t, 7, version)
					return 1, nil
				},
			}

			route := &clearedHandoverRouteStub{target: target}
			hub := &testutil.MockFrontendHub{}
			service := newWorkflowTestService(repo, WithRouteRecalculator(route), WithStripEventPublisher(hub))
			require.NoError(t, service.AutoAssumeUnownedClearedStripByCid(context.Background(), 42, strip.Callsign, ""))
			require.Equal(t, 1, route.resolveCalls)
			require.Len(t, hub.OwnersUpdates, 1)
			require.Equal(t, target, hub.OwnersUpdates[0].Owner)
		})
	}
}

func TestAutoAssumeUnownedClearedStrip_ReportsVersionConflict(t *testing.T) {
	strip := &models.Strip{Callsign: "SAS123", Origin: "EKCH", Bay: shared.BAY_CLEARED, Version: 7}
	repo := &testutil.MockStripRepository{
		GetByCallsignFn:            func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
		SetNextAndPreviousOwnersFn: func(context.Context, int32, string, []string, []string) error { return nil },
		SetOwnerFn:                 func(context.Context, int32, string, *string, int32) (int64, error) { return 0, nil },
	}
	route := &clearedHandoverRouteStub{target: "121.905"}
	hub := &testutil.MockFrontendHub{}
	service := newWorkflowTestService(repo, WithRouteRecalculator(route), WithStripEventPublisher(hub))

	err := service.AutoAssumeUnownedClearedStripByCid(context.Background(), 42, strip.Callsign, "")
	require.ErrorContains(t, err, "strip changed")
	assert.Empty(t, hub.OwnersUpdates)
}

func TestAutoAssumeForClearedStripByCid_AssumeOnClearKeepsClearingPosition(t *testing.T) {
	for name, tc := range map[string]struct {
		assume   bool
		expected string
	}{
		"planned departure cleared from a scope": {assume: true, expected: "121.630"},
		"ordinary clearance":                     {assume: false, expected: "121.905"},
	} {
		t.Run(name, func(t *testing.T) {
			strip := &models.Strip{Callsign: "SAS123", Origin: "EKCH", Destination: "ENGM", Bay: shared.BAY_CLEARED, Version: 7, NextOwners: []string{"121.905", "121.630"}}
			var nextOwners, previousOwners []string
			repo := &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*models.Strip, error) { return strip, nil },
				SetNextAndPreviousOwnersFn: func(_ context.Context, _ int32, _ string, next, previous []string) error {
					nextOwners, previousOwners = next, previous
					return nil
				},
				SetOwnerFn: func(_ context.Context, _ int32, _ string, owner *string, _ int32) (int64, error) {
					require.Equal(t, tc.expected, *owner)
					return 1, nil
				},
			}
			controllers := &testutil.MockControllerRepository{GetByCidFn: func(context.Context, string) (*models.Controller, error) {
				return &models.Controller{Position: "121.630"}, nil
			}}
			route := &clearedHandoverRouteStub{target: "121.905"}
			hub := &testutil.MockFrontendHub{}
			service := newWorkflowTestService(repo, WithRouteRecalculator(route), WithStripEventPublisher(hub), WithControllerReader(controllers))

			ctx := shared.WithAssumeOnClear(context.Background(), tc.assume)
			require.NoError(t, service.AutoAssumeForClearedStripByCid(ctx, 42, strip.Callsign, "CID"))
			require.Len(t, hub.OwnersUpdates, 1)
			assert.Equal(t, tc.expected, hub.OwnersUpdates[0].Owner)
			if tc.assume {
				assert.Zero(t, route.resolveCalls, "the clearance handover target is not consulted")
				assert.Empty(t, nextOwners, "the route ahead of the clearing position is dropped")
				assert.Empty(t, previousOwners)
			}
		})
	}
}
