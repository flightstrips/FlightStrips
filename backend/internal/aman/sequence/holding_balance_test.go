package sequence_test

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func occupiedHolds(t *testing.T) (sequence.Input, time.Time) {
	d, at := reorderedHeavyPair(t, "TIDVU", "TESPI")
	in := d.Input
	in.Policies[0].BalanceHoldsAt = at
	start := in.Flights[0].CurrentSlot.Time
	for i := range in.Flights {
		f := &in.Flights[i]
		if i > 0 {
			f.CurrentSlot.Time = start.Add(time.Duration(284+(i-1)*90) * time.Second)
		}
		since := at.Add(time.Duration([]int{-30, -10, -6, -20}[i]) * time.Minute)
		f.ActiveHoldingSince, f.ArrivalQueueTime, f.HoldingQueueTime = &since, &since, &since
		f.HoldingQueueID, f.HoldingTransit = f.STARFamily, 8*time.Minute
		f.HoldingPriorityExchange, f.HoldingSlotProtected = true, true
	}
	rank := 2
	in.Flights[1].ManualPosition = nil
	in.Flights[1].ManualOrder = &rank
	return in, at
}

func automaticHolds(t *testing.T, input sequence.Input, at time.Time) sequence.Result {
	t.Helper()
	result, _, err := sequence.GenerateWithVacancyPromotions(input, nil, at)
	require.NoError(t, err)
	require.True(t, result.CanCommit(), result.Warnings)
	return result
}

func TestOccupiedHoldAdvancesAcrossSTARsWithoutDisplacingOtherHolders(t *testing.T) {
	input, at := occupiedHolds(t)
	baseline, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL", "NEXT"}, entryIDs(baseline))
	result := automaticHolds(t, input, at)
	require.Equal(t, []aman.Callsign{"LEAD", "NEXT", "TAIL", "FILL"}, entryIDs(result))
	before := entryTimes(baseline)
	require.Equal(t, []time.Time{before[0], before[0].Add(120 * time.Second), before[1], before[2]}, entryTimes(result))
	require.Contains(t, result.Operations, sequence.Operation{Callsign: "NEXT", Kind: "gap_fill"})
	again := automaticHolds(t, commitManualCandidate(input, result), at)
	require.Equal(t, entryIDs(result), entryIDs(again))
	require.Equal(t, entryTimes(result), entryTimes(again))
	require.Empty(t, again.Movements)
}

func TestOccupiedHoldGapBoundaries(t *testing.T) {
	for _, name := range []string{"command", "disabled", "inbound", "another lead", "manual link", "accepted release", "release rank", "unready", "unknown transit", "no room", "reserved gap", "closure"} {
		t.Run(name, func(t *testing.T) {
			input, at := occupiedHolds(t)
			p := &input.Policies[0]
			tail, other, holder := &input.Flights[1], &input.Flights[2], &input.Flights[3]
			// Exclude the other stream as a fallback to isolate the lead under test.
			other.HoldingPriorityExchange = false
			when := input.Flights[0].CurrentSlot.Time.Add(120 * time.Second)
			switch name {
			case "command":
				p.BalanceHoldsAt = time.Time{}
			case "disabled":
				p.AllowCrossFeederOvertake = false
			case "inbound":
				holder.ActiveHoldingSince = nil
			case "another lead":
				input.Flights[0].HoldingQueueID = holder.HoldingQueueID
			case "manual link":
				tail.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: holder.Callsign}
			case "accepted release":
				holder.HoldingPriorityExchange, holder.UsePhysicalTimeForGaps = false, false
			case "release rank":
				rank := 1
				holder.ReleaseRank = &rank
			case "unready":
				holder.HoldingTransit = 14 * time.Minute
			case "unknown transit":
				holder.HoldingTransit = 0
			case "no room":
				for i := 1; i < len(input.Flights); i++ {
					input.Flights[i].CurrentSlot.Time = input.Flights[i].CurrentSlot.Time.Add(-104 * time.Second)
				}
			case "reserved gap":
				p.Gaps = []sequence.Gap{{Start: when, End: tail.CurrentSlot.Time}}
			case "closure":
				end := tail.CurrentSlot.Time
				p.Closures = []aman.RunwayClosure{{ID: "stop", Start: when, End: &end}}
			}
			baseline, err := sequence.Generate(input)
			require.NoError(t, err)
			result := automaticHolds(t, input, at)
			require.Equal(t, entryIDs(baseline), entryIDs(result))
			require.Equal(t, entryTimes(baseline), entryTimes(result))
		})
	}
}
