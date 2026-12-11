package operational

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/holdingclearance"
	"FlightStrips/internal/aman/navdata"
	"github.com/stretchr/testify/require"
)

type savedClearedAltitude struct{ fact aman.HoldingClearanceFact }

func (s *savedClearedAltitude) LoadDedicatedClearedAltitudes(context.Context, string) ([]aman.HoldingClearanceFact, error) {
	return []aman.HoldingClearanceFact{s.fact}, nil
}

func TestReconciliationRecoversLatestSavedClearedAltitudeAfterConflict(t *testing.T) {
	service, state, now := recomputeFlightFixture(t)
	ctx := aman.WithSession(t.Context(), 42)
	state.SessionID = 42
	stored := &savedClearedAltitude{fact: aman.HoldingClearanceFact{
		Callsign: state.Flights[0].Callsign, Destination: state.Airport, Hold: "TESPI",
		HoldType: aman.HoldingClearanceEnroute, ClearedAltitude: repairPointer(int32(12000)), ObservedAt: now,
		StripRevision: aman.StripRevision{ID: 1, Version: 2}, DedicatedClearedAltitude: true,
	}}
	repo := &reconciliationConflictRepository{memoryRepository: memoryRepository{state: state, has: true}, remaining: 1}
	service.deps.Repository, service.deps.ClearedAltitudes = repo, stored
	pub := &recordingPublisher{}
	service.deps.Publisher = pub
	service = reconciliationTestService(t, service.deps, state, now)
	clearances, err := holdingclearance.New(holdingclearance.Dependencies{
		Repository: repo, Publisher: pub, ReconcileSavedCFL: service.RequestSessionReconciliation,
	})
	require.NoError(t, err)

	require.NoError(t, clearances.ObserveHoldingClearance(ctx, stored.fact))
	require.Equal(t, 1, repo.attempts)
	require.Empty(t, pub.states)
	require.Len(t, service.pendingReconciles, 1)
	require.Contains(t, service.pendingReconciles, reconciliationTarget{session: 42, airport: state.Airport})

	// A replacement level made it to the strip before the worker ran.
	stored.fact.ClearedAltitude = repairPointer(int32(9000))
	stored.fact.StripRevision.Version++
	require.NoError(t, service.reconcileAirport(ctx, state.Airport))
	require.Len(t, pub.states, 1)
	flight := stateFlight(t, repo.state, stored.fact.Callsign)
	require.EqualValues(t, 9000, *flight.HoldingClearance.ClearedAltitude)
	require.Equal(t, stored.fact.StripRevision, flight.HoldingClearance.StripRevision)
}

func reconciliationTestService(t *testing.T, deps Dependencies, state aman.AirportState, now time.Time) *Service {
	t.Helper()
	deps.Terminal.Airport = navdata.AirportID(state.Airport)
	deps.Airports = []string{state.Airport}
	deps.Mode = state.Mode
	deps.Wind = unavailableWind{}
	deps.Now = func() time.Time { return now }
	service, err := New(deps)
	require.NoError(t, err)
	return service
}
