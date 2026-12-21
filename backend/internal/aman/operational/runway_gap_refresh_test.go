package operational

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"github.com/stretchr/testify/require"
)

func TestRunwayGapRefreshAllowsPhysicalVacancyBeforeGap(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	state := runwayGapDisplacementState(now)
	group := &state.RunwayGroups[0]
	group.ActiveRatePerHour = 30
	group.Gaps = []aman.RunwayGap{{ID: "gap", Start: now.Add(8 * time.Minute), End: now.Add(10 * time.Minute), Label: "stop", CreatedAt: now, CreatedBy: "FMP"}}
	lead := gapCommandFlight("LEAD", group.ID, now.Add(4*time.Minute), 1, aman.StateStable, aman.FreezeManual)
	next := gapCommandFlight("NEXT", group.ID, now.Add(12*time.Minute), 2, aman.StateStable, aman.FreezeNone)
	lead.LatestObservation = groundPriorityObservation(lead.Callsign, now)
	next.LatestObservation = groundPriorityObservation(next.Callsign, now)
	next.Prediction.OperationalTETA = now.Add(9 * time.Minute)
	next.Prediction.RawTETA = now.Add(6 * time.Minute)
	state.Flights = []aman.AMANFlight{lead, next}
	(&Service{}).resequence(&state, now)
	require.Equal(t, now.Add(4*time.Minute), state.Flights[0].Slot.Time)
	require.Equal(t, now.Add(6*time.Minute), state.Flights[1].Slot.Time)
}

func TestRunwayGapRefreshKeepsDisplacedArrivalBehindGap(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	start := now.Add(30*time.Minute + 8*time.Second)
	end := start.Add(90 * time.Second)
	state := runwayGapDisplacementState(now)
	state.RunwayGroups[0].ActiveRatePerHour = 40
	flight := gapCommandFlight("SAS101", "north", start, 1, aman.StateUnstable, aman.FreezeNone)
	flight.LatestObservation = groundPriorityObservation(flight.Callsign, now)
	flight.Prediction.OperationalTETA = start.Add(576 * time.Millisecond)
	flight.Prediction.RawTETA = flight.Prediction.OperationalTETA
	state.Flights = []aman.AMANFlight{flight}
	repo := &memoryRepository{has: true, state: state}
	actions := runwayGapActions(t, repo, &recordingPublisher{}, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err := actions.CreateRunwayGap(context.Background(), auth, aman.CreateRunwayGapCommand{
		Metadata: aman.CommandMetadata{CommandID: "gap", ExpectedRevision: state.Revision}, RunwayGroupID: "north",
		Interval: aman.RunwayGapIntervalInput{Start: start, End: &end}, Label: "approach stop",
	})
	require.NoError(t, err)
	require.Equal(t, end, repo.state.Flights[0].Slot.Time)

	service := &Service{}
	reloaded := cloneGapState(t, repo.state)
	service.resequence(&reloaded, now.Add(time.Second))
	require.Equal(t, end, reloaded.Flights[0].Slot.Time)

	// Physical readiness just before the gap is too late for the last
	// whole-second landing opportunity before it.
	reloaded.Flights[0].Prediction.RawTETA = start.Add(-200 * time.Millisecond)
	service.resequence(&reloaded, now.Add(2*time.Second))
	require.Equal(t, end, reloaded.Flights[0].Slot.Time)

	// A genuinely earlier estimate can still use capacity before the gap.
	earlier := start.Add(-2 * time.Minute)
	reloaded.Flights[0].Prediction.RawTETA = earlier
	reloaded.Flights[0].Prediction.OperationalTETA = earlier
	service.resequence(&reloaded, now.Add(3*time.Second))
	require.Equal(t, earlier, reloaded.Flights[0].Slot.Time)

	_, err = actions.RemoveRunwayGap(context.Background(), auth, aman.RemoveRunwayGapCommand{
		Metadata: aman.CommandMetadata{CommandID: "remove", ExpectedRevision: repo.state.Revision}, RunwayGroupID: "north", GapID: "gap",
	})
	require.NoError(t, err)
	require.Equal(t, start, repo.state.Flights[0].Slot.Time)
}
