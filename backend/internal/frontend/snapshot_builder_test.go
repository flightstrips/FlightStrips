package frontend

import (
	"FlightStrips/internal/config"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/sat"
	"FlightStrips/internal/testutil"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSnapshotBuilder_BuildFrequencyLayout_UsesSelectedFrequency(t *testing.T) {
	t.Cleanup(config.SetPositionsForTest([]config.Position{
		{Name: "EKCH_A_TWR", Frequency: "118.105", Section: "TWR"},
		{Name: "EKCH_SP_GND", Frequency: "121.905", Section: "GND"},
	}))
	t.Cleanup(config.SetLayoutsForTest(map[string][]config.LayoutVariant{
		"EKCH_A_TWR": {{Layout: "TWTE"}},
		"EKCH_SP_GND": {{Layout: "SEQPLN"}},
	}))

	builder := NewSnapshotBuilder(SnapshotBuilderDependencies{})
	layout := builder.buildFrequencyLayout("121.905", []*internalModels.Controller{
		{Callsign: "EKCH_A_TWR", Position: "121.905"},
	}, []string{"22R"})

	assert.Equal(t, "SEQPLN", layout)
}

type snapshotPendingDisconnectHub struct {
	*testutil.MockEuroscopeHub
	pending map[string]bool
}

func (h *snapshotPendingDisconnectHub) IsAircraftDisconnectPending(_ int32, callsign string) bool {
	return h.pending[callsign]
}

func TestStandBlockNeighborsAreBidirectional(t *testing.T) {
	registry, err := sat.LoadStandCapabilities(strings.NewReader(`
STAND:EKCH:A1:N055.37.42.710:E012.38.33.450:30
BLOCKS:A2
STAND:EKCH:A2:N055.37.42.710:E012.38.33.451:30
STAND:EKCH:A3:N055.37.42.710:E012.38.33.452:30
BLOCKS:A1
`))
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"A2", "A3"}, standBlockNeighborsFromRegistry(registry, "EKCH", "A1"))
	assert.Equal(t, []string{"A1"}, standBlockNeighborsFromRegistry(registry, "EKCH", "A2"))
}

func TestSnapshotBuilder_Build_IncludesAssociatedLocalIP(t *testing.T) {
	ctx := context.WithValue(context.Background(), "request-id", "snapshot-test")
	standCapabilities, err := sat.LoadStandCapabilities(strings.NewReader(`
STAND:EKCH:C10:N055.37.39.290:E012.38.58.230:35
ARRIVAL_CLOSED:Not available for arrival stand assignment
`))
	require.NoError(t, err)

	builder := NewSnapshotBuilder(SnapshotBuilderDependencies{
		StandCapabilities: standCapabilities,
		ControllerRepo: &testutil.MockControllerRepository{
			ListBySessionFn: func(callCtx context.Context, session int32) ([]*internalModels.Controller, error) {
				assert.Same(t, ctx, callCtx)
				assert.Equal(t, int32(42), session)
				return []*internalModels.Controller{}, nil
			},
		},
		StripRepo: &testutil.MockStripRepository{
			ListFn: func(callCtx context.Context, session int32) ([]*internalModels.Strip, error) {
				assert.Same(t, ctx, callCtx)
				assert.Equal(t, int32(42), session)
				return []*internalModels.Strip{}, nil
			},
		},
		SectorRepo: &testutil.MockSectorOwnerRepository{
			ListBySessionFn: func(callCtx context.Context, session int32) ([]*internalModels.SectorOwner, error) {
				assert.Same(t, ctx, callCtx)
				assert.Equal(t, int32(42), session)
				return []*internalModels.SectorOwner{}, nil
			},
		},
		SessionRepo: &testutil.MockSessionRepository{
			GetByIDFn: func(callCtx context.Context, id int32) (*internalModels.Session, error) {
				assert.Same(t, ctx, callCtx)
				assert.Equal(t, int32(42), id)
				return &internalModels.Session{
					ID:      42,
					Name:    "LIVE",
					Airport: "EKCH",
				}, nil
			},
		},
		CoordinationRepo: &testutil.MockCoordinationRepository{
			ListBySessionFn: func(callCtx context.Context, session int32) ([]*internalModels.Coordination, error) {
				assert.Same(t, ctx, callCtx)
				assert.Equal(t, int32(42), session)
				return []*internalModels.Coordination{}, nil
			},
		},
		EuroscopeHub: &testutil.MockEuroscopeHub{
			GetMasterCallsignFn: func(session int32) string {
				assert.Equal(t, int32(42), session)
				return "EKDK_FMP"
			},
			GetClientLocalIPFn: func(session int32, cid string) string {
				assert.Equal(t, int32(42), session)
				assert.Equal(t, "1234567", cid)
				return "192.168.1.25"
			},
		},
	})

	event, cachedAtis, err := builder.Build(ctx, InitialSnapshotRequest{
		SessionID: 42,
		Position:  "118.105",
		Airport:   "EKCH",
		Callsign:  "EKCH_A_TWR",
		UserCID:   "1234567",
		ReadOnly:  true,
	})

	require.NoError(t, err)
	assert.Nil(t, cachedAtis)
	assert.Equal(t, "192.168.1.25", event.LocalIP)
	assert.Equal(t, "EKDK_FMP", event.MasterCallsign)
	require.Len(t, event.StandArrivalRestrictions, 1)
	assert.Equal(t, "C10", event.StandArrivalRestrictions[0].Stand)
	assert.Equal(t, "Not available for arrival stand assignment", event.StandArrivalRestrictions[0].Reason)
}

func TestSnapshotBuilder_Build_ExcludesStripsOmittedByLatestEuroscopeSync(t *testing.T) {
	seenAt := time.Now().UTC()
	builder := NewSnapshotBuilder(SnapshotBuilderDependencies{
		ControllerRepo: &testutil.MockControllerRepository{
			ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) { return nil, nil },
		},
		StripRepo: &testutil.MockStripRepository{
			ListFn: func(context.Context, int32) ([]*internalModels.Strip, error) {
				return []*internalModels.Strip{
					{Callsign: "UNSYNCED1", Bay: "DEP_HIDDEN"},
					{Callsign: "STALE1", Bay: "NOT_CLEARED", EuroscopeSeenAt: &seenAt},
					{Callsign: "LIVE1", Bay: "NOT_CLEARED", EuroscopeSeenAt: &seenAt},
				}, nil
			},
		},
		SectorRepo: &testutil.MockSectorOwnerRepository{
			ListBySessionFn: func(context.Context, int32) ([]*internalModels.SectorOwner, error) { return nil, nil },
		},
		SessionRepo: &testutil.MockSessionRepository{
			GetByIDFn: func(context.Context, int32) (*internalModels.Session, error) {
				return &internalModels.Session{ID: 42, Name: "LIVE", Airport: "EKCH"}, nil
			},
		},
		CoordinationRepo: &testutil.MockCoordinationRepository{
			ListBySessionFn: func(context.Context, int32) ([]*internalModels.Coordination, error) { return nil, nil },
		},
		EuroscopeHub: &snapshotPendingDisconnectHub{
			MockEuroscopeHub: &testutil.MockEuroscopeHub{},
			pending:          map[string]bool{"STALE1": true},
		},
	})

	event, _, err := builder.Build(context.Background(), InitialSnapshotRequest{SessionID: 42, Airport: "EKCH"})

	require.NoError(t, err)
	require.Len(t, event.Strips, 1)
	assert.Equal(t, "LIVE1", event.Strips[0].Callsign)
}
