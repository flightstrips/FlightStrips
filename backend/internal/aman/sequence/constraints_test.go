package sequence_test

import (
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestExistingSpacingConflictsCheckCommittedPairAndEachShortfall(t *testing.T) {
	start := testTime()
	lead := queueFlight("LEAD", "A", start, "H", 1, start)
	trail := queueFlight("TRAIL", "A", start.Add(90*time.Second), "M", 2, start.Add(90*time.Second))
	lead.ProtectCurrentSlot, trail.ProtectCurrentSlot = true, true
	input := sequence.Input{Policies: []sequence.Policy{wtcPolicy("A", start, 60)}, Flights: []sequence.Flight{lead, trail}}
	baseline, err := sequence.Generate(input)
	require.NoError(t, err)
	require.True(t, baseline.HasConflicts())
	require.Len(t, baseline.Warnings, 1)
	require.Equal(t, &sequence.SpacingConflictDetails{
		LeadingAt: start, TrailingAt: start.Add(90 * time.Second), Actual: 90 * time.Second,
		Rate: time.Minute, Wake: 3 * time.Minute,
	}, baseline.Warnings[0].Spacing)
	allowance := sequence.ExistingSpacingConflicts(input, baseline)
	require.True(t, allowance.Allows(baseline))

	for _, tt := range []struct {
		name   string
		change func(*sequence.Warning)
	}{
		{name: "new rate shortfall under a larger wake shortfall", change: func(w *sequence.Warning) { w.Spacing.Rate = 2 * time.Minute }},
		{name: "larger wake shortfall", change: func(w *sequence.Warning) { w.Spacing.Wake += time.Second }},
		{name: "same gap at different targets", change: func(w *sequence.Warning) {
			w.Spacing.LeadingAt = w.Spacing.LeadingAt.Add(time.Minute)
			w.Spacing.TrailingAt = w.Spacing.TrailingAt.Add(time.Minute)
		}},
		{name: "different runway", change: func(w *sequence.Warning) { w.RunwayGroupID = "B" }},
		{name: "missing reservation", change: func(w *sequence.Warning) {
			w.Code, w.Spacing = sequence.WarningProtectedSlotMissing, nil
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			candidate := baseline
			candidate.Warnings = slices.Clone(baseline.Warnings)
			details := *candidate.Warnings[0].Spacing
			candidate.Warnings[0].Spacing = &details
			tt.change(&candidate.Warnings[0])
			require.False(t, allowance.Allows(candidate))
		})
	}

	// A gap in committed positions means this pair only became adjacent after
	// an intervening aircraft vacated. Retaining those times is a new conflict.
	trail.CurrentSlot = cloneQueueSlot(trail.CurrentSlot)
	trail.CurrentSlot.Sequence++
	input.Flights[1] = trail
	require.False(t, sequence.ExistingSpacingConflicts(input, baseline).Allows(baseline))
}

func TestProtectedSpacingReportsTheWakeFallbackUsedForAllocation(t *testing.T) {
	start := testTime()
	lead := protectedFlight("LEAD", "A", start, "unidentified", start, aman.FreezeManual)
	trailingAt := start.Add(2 * time.Minute)
	trail := protectedFlight("TRAIL", "A", trailingAt, "M", trailingAt, aman.FreezeManual)
	policy := wtcPolicy("A", start, 60)
	policy.UnknownSeparation = 7 * time.Minute
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, trail}})
	require.NoError(t, err)
	require.True(t, result.HasConflicts())
	for _, warning := range result.Warnings {
		if warning.Code == sequence.WarningProtectedSpacing {
			require.Equal(t, 7*time.Minute, warning.Spacing.Wake)
			require.Equal(t, 2*time.Minute, warning.Spacing.Actual)
			return
		}
	}
	t.Fatal("no protected spacing warning for unknown wake category")
}
