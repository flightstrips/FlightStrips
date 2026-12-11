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
	// An unrelated strip edit advances the row version. The next radar
	// position confirms the level but does not include the holding clearance.
	position := *state.Flights[0].LatestObservation
	position.ClearedAltitude = repairPointer(9000)
	position.ClearedAltitudeStripRevision = stored.fact.StripRevision
	position.ClearedAltitudeStripRevision.Version++
	position.HoldingClearance = nil
	require.NoError(t, service.Observe(ctx, position))
	require.NoError(t, service.reconcileAirport(ctx, state.Airport))
	require.Len(t, pub.states, 1)
	flight := stateFlight(t, repo.state, stored.fact.Callsign)
	require.EqualValues(t, 9000, *flight.HoldingClearance.ClearedAltitude)
	require.Equal(t, stored.fact.StripRevision, flight.HoldingClearance.StripRevision)
	require.Equal(t, position.ClearedAltitudeStripRevision, flight.LatestObservation.ClearedAltitudeStripRevision)

	// A newer report with a different level must still prevent a stale hold
	// clearance from being applied.
	t.Run("different level", func(t *testing.T) {
		flight := state.Flights[0]
		newer := position
		newer.ClearedAltitude = repairPointer(13000)
		applySavedClearedAltitude(&flight, stored.fact, newer, now)
		require.Equal(t, state.Flights[0].HoldingClearance, flight.HoldingClearance)
	})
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
