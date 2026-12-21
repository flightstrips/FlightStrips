package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/groundplanning"
	"github.com/stretchr/testify/require"
)

func TestWakeSpacingCommand(t *testing.T) {
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)
	at := now.Add(10 * time.Minute)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	seconds := 155
	change := aman.WakeSpacingChange{Leader: "H", Follower: "M", Seconds: &seconds}
	command := aman.SetWakeSpacingCommand{Metadata: aman.CommandMetadata{CommandID: "spacing", ExpectedRevision: 5}, Changes: []aman.WakeSpacingChange{change}}
	setup := func(freeze aman.FreezeReason) *memoryRepository {
		lead := dispositionTMAFlight("LEAD", "north", at, at, 1, "H", aman.FreezeManual, now)
		follower := dispositionTMAFlight("TRAIL", "north", at.Add(time.Minute), at.Add(2*time.Minute), 2, "M", freeze, now)
		if freeze == aman.FreezeNone {
			follower.TMAEntry = nil
			follower.State = aman.StateUnstable
		}
		repo := dispositionRepository(now, "north", lead, follower)
		policy := &repo.state.RunwayGroups[0]
		policy.Gaps, policy.SameSTARSpacing = nil, nil
		policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 40, 40
		return repo
	}
	t.Run("replans follower and keeps other minima", func(t *testing.T) {
		repo := setup(aman.FreezeNone)
		actions := dispositionActions(t, repo, now)
		result, err := actions.SetWakeSpacing(t.Context(), auth, command)
		require.NoError(t, err)
		require.True(t, result.Changed)
		state := cloneGapState(t, repo.state)
		require.Equal(t, at, state.Flights[0].Slot.Time)
		require.Equal(t, at.Add(155*time.Second), state.Flights[1].Slot.Time)
		spacing := state.WakeSpacing()
		require.Equal(t, 155*time.Second, spacing.Minimum("H", "M"))
		require.Zero(t, spacing.Minimum("M", "H"))
		require.Equal(t, 180*time.Second, spacing.Minimum("?", "M"))
		require.Equal(t, (&Service{}).sequenceInput(state).Policies[0].SeparationRules, groundplanning.ProjectionInput(state).Policies[0].SeparationRules)
		stale := command
		stale.Metadata.CommandID = "stale"
		_, err = actions.SetWakeSpacing(t.Context(), auth, stale)
		require.Error(t, err)
		require.Equal(t, spacing, repo.state.WakeSpacing())
	})
	t.Run("rejects newly conflicting manual slots", func(t *testing.T) {
		repo := setup(aman.FreezeManual)
		_, err := dispositionActions(t, repo, now).SetWakeSpacing(t.Context(), auth, command)
		require.ErrorContains(t, err, "committed arrival slots")
		require.Equal(t, aman.DefaultWakeSpacing(), repo.state.WakeSpacing())
		require.Equal(t, at.Add(2*time.Minute), repo.state.Flights[1].Slot.Time)
	})
	t.Run("rejects invalid batches and non-FMP", func(t *testing.T) {
		repo := setup(aman.FreezeNone)
		actions := dispositionActions(t, repo, now)
		low, high := -1, aman.MaxWakeSeconds+1
		for _, changes := range [][]aman.WakeSpacingChange{
			nil, {change, change},
			{change, {Leader: "X", Follower: "M", Seconds: &seconds}},
			{{Leader: "L", Follower: "M"}},
			{{Leader: "L", Follower: "J", Seconds: &low}},
			{{Leader: "H", Follower: "M", Seconds: &high}},
		} {
			invalid := command
			invalid.Changes = changes
			_, err := actions.SetWakeSpacing(t.Context(), auth, invalid)
			require.Error(t, err)
		}
		observer := auth
		observer.Role = "EKCH_APP"
		_, err := actions.SetWakeSpacing(t.Context(), observer, command)
		require.Error(t, err)
		require.EqualValues(t, 5, repo.state.Revision)
	})
}
