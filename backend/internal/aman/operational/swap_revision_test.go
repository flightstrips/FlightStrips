package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestSwapAcrossRevisions(t *testing.T) {
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	auth := closureAuth(now)
	auth.SessionID = 53
	displayed := runwayGapDisplacementState(now)
	displayed.SessionID = auth.SessionID
	displayed.Flights = nil
	for i, id := range []string{"FIRST", "MIDDLE", "LAST", "OTHER"} {
		f := gapCommandFlight(id, "north", now.Add(time.Duration(i)*3*time.Minute), i+1, aman.StateStable, aman.FreezeNone)
		f.SelectedSTARFamily = f.SelectedFeeder
		displayed.Flights = append(displayed.Flights, f)
	}
	cmd := aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: displayed.Revision}, Callsign: "LAST", OtherCallsign: "FIRST"}
	setup := func(t *testing.T) (*sequence.ActionService, *sequence.Coordinator, *reconciliationConflictRepository, *recordingPublisher) {
		t.Helper()
		history := &sequence.SwapHistory{}
		history.Remember(displayed)
		current := cloneGapState(t, displayed)
		current.Revision += 2
		for i := range current.Flights {
			current.Flights[i].Slot.Revision = current.Revision
		}
		current.Flights[3].SelectedSTARFamily = stringPointer("TESPI")
		current.Flights[3].SelectedFeeder = current.Flights[3].SelectedSTARFamily
		repo := &reconciliationConflictRepository{memoryRepository: memoryRepository{state: current, has: true}}
		published := &recordingPublisher{}
		coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
			States: repo, Outcomes: repo, Committer: repo, Publisher: published, SwapHistory: history, Now: func() time.Time { return now.Add(time.Second) },
		})
		require.NoError(t, err)
		actions, err := sequence.NewActionService(coordinator, &Service{})
		require.NoError(t, err)
		return actions, coordinator, repo, published
	}
	t.Run("unrelated traffic", func(t *testing.T) {
		actions, coordinator, repo, published := setup(t)
		revision := repo.state.Revision
		result, err := actions.SwapFlights(t.Context(), auth, cmd)
		require.NoError(t, err)
		require.Equal(t, revision+1, result.CurrentRevision)
		require.Len(t, repo.commits, 1)
		require.Equal(t, revision, repo.commits[0].ExpectedRevision)
		require.Len(t, published.states, 1)
		reconnected, err := coordinator.CurrentState(aman.WithSession(t.Context(), auth.SessionID), auth.Airport)
		require.NoError(t, err)
		require.Equal(t, published.states[0], reconnected)
		for i, id := range []string{"LAST", "MIDDLE", "FIRST", "OTHER"} {
			require.Equal(t, i+1, stateFlight(t, reconnected, id).Slot.Sequence)
		}
		require.Equal(t, "TESPI", *stateFlight(t, reconnected, "OTHER").SelectedSTARFamily)
		retry, err := actions.SwapFlights(t.Context(), auth, cmd)
		require.NoError(t, err)
		require.True(t, retry.Duplicate)
		require.Equal(t, result.Outcome, retry.Outcome)
		competing := cmd
		competing.Metadata.CommandID = "different"
		_, err = actions.SwapFlights(t.Context(), auth, competing)
		requireDomainErrorClass(t, err, aman.ErrorRevisionConflict)
		require.Len(t, published.states, 1)
		require.Len(t, repo.commits, 1)
	})
	for name, change := range map[string]func(*aman.AirportState, *aman.SwapFlightsCommand){
		"future":              func(s *aman.AirportState, c *aman.SwapFlightsCommand) { c.Metadata.ExpectedRevision = s.Revision + 1 },
		"unknown":             func(s *aman.AirportState, c *aman.SwapFlightsCommand) { c.Metadata.ExpectedRevision = s.Revision - 1 },
		"other session":       func(s *aman.AirportState, _ *aman.SwapFlightsCommand) { s.SessionID++ },
		"intervening arrival": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) { s.Flights[1].Callsign = "REPLACEMENT" },
		"lost slot":           func(s *aman.AirportState, _ *aman.SwapFlightsCommand) { s.Flights[0].Slot = nil },
		"changed chronological order": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) {
			s.Flights[0].Slot.Time = s.Flights[3].Slot.Time
		},
		"same order insert": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) {
			s.Flights[2].ManualPosition = &aman.ManualSequencePosition{AfterCallsign: "MIDDLE", Inserted: true}
		},
		"manual order": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) {
			s.Flights[0].ManualOrder = new(1)
		},
		"holding rebuild": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) {
			s.Flights[2].HoldingReleaseReservation = &aman.HoldingReleaseReservation{CommandID: "rebuild", Rank: 1}
		},
		"both change family": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) {
			s.Flights[0].SelectedSTARFamily = stringPointer("TESPI")
			s.Flights[2].SelectedSTARFamily = stringPointer("TESPI")
		},
		"runway change": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) {
			for i := range s.Flights {
				*s.Flights[i].SelectedRunwayGroup = "south"
				s.Flights[i].Slot.RunwayGroupID = "south"
			}
		},
		"lock": func(s *aman.AirportState, _ *aman.SwapFlightsCommand) { s.Flights[0].FreezeReason = aman.FreezeManual },
		"TMA":  func(s *aman.AirportState, _ *aman.SwapFlightsCommand) { s.Flights[2].FreezeReason = aman.FreezeTMA },
	} {
		t.Run(name, func(t *testing.T) {
			actions, _, repo, published := setup(t)
			swap := cmd
			change(&repo.state, &swap)
			result, err := actions.SwapFlights(t.Context(), auth, swap)
			requireDomainErrorClass(t, err, aman.ErrorRevisionConflict)
			require.Equal(t, repo.state.Revision, result.CurrentRevision)
			require.Zero(t, repo.attempts)
			require.Empty(t, published.states)
		})
	}
	t.Run("other action remains strict", func(t *testing.T) {
		actions, _, repo, _ := setup(t)
		_, err := actions.LockFlight(t.Context(), auth, aman.LockFlightCommand{Metadata: cmd.Metadata, Callsign: cmd.Callsign})
		requireDomainErrorClass(t, err, aman.ErrorRevisionConflict)
		require.Zero(t, repo.attempts)
	})
	t.Run("concurrent writer wins", func(t *testing.T) {
		actions, _, repo, published := setup(t)
		repo.remaining = 1
		_, err := actions.SwapFlights(t.Context(), auth, cmd)
		requireDomainErrorClass(t, err, aman.ErrorRevisionConflict)
		require.Equal(t, 1, repo.attempts)
		require.Empty(t, repo.commits)
		require.Empty(t, published.states)
	})
}

func TestStaleSwapRechecksCommittedRelease(t *testing.T) {
	service, state, now := swapReleaseFixture(t)
	history := &sequence.SwapHistory{}
	history.Remember(state)
	cmd := aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "stale", ExpectedRevision: state.Revision},
		Callsign: state.Flights[0].Callsign, OtherCallsign: state.Flights[1].Callsign,
	}
	state.Revision++
	for i := range state.Flights {
		state.Flights[i].Slot.Revision = state.Revision
	}
	repo := &memoryRepository{state: state, has: true}
	published := &recordingPublisher{}
	coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
		States: repo, Outcomes: repo, Committer: repo, Publisher: published, SwapHistory: history, Now: func() time.Time { return now },
	})
	require.NoError(t, err)
	actions, err := sequence.NewActionService(coordinator, service)
	require.NoError(t, err)
	_, err = actions.SwapFlights(t.Context(), closureAuth(now), cmd)
	requireDomainErrorClass(t, err, aman.ErrorInvalidTransition)
	require.ErrorContains(t, err, "committed holding release")
	require.Empty(t, repo.commits)
	require.Empty(t, published.states)
}
