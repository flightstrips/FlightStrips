package sequence_test

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func reorderedHeavyPair(t *testing.T, families ...string) (sequence.Decision, time.Time) {
	t.Helper()
	at := testTime()
	policy := continuousCPHPolicy(at)
	policy.Rates[0].ArrivalsPerHour = 40
	policy.AllowCrossFeederOvertake = true
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 4, MinimumEmptySlots: 1}
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}}
	start := at.Add(10 * time.Minute)
	for i, family := range append([]string{"MONAK", "MONAK"}, families...) {
		f := queueFlight([]string{"LEAD", "TAIL", "FILL", "NEXT", "LAST"}[i], "A", start, "M", i+1, start.Add(time.Duration(i)*180*time.Second))
		f.STARFamily, f.SelectedSTARFamily = family, family
		f.UsePhysicalTimeForGaps, f.ProtectCurrentSlot = true, true
		f.PromotionNotBefore, f.DemandArrivalAt = &start, &start
		input.Flights = append(input.Flights, f)
	}
	input.Flights[0].WakeCategory = "H"
	input.Flights[1].ManualPosition = &aman.ManualSequencePosition{AfterCallsign: "LEAD", Inserted: true}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	return sequence.Decision{Input: input, Candidate: result, Changed: true}, at
}

func TestReorderInterleaveConstraints(t *testing.T) {
	for _, name := range []string{"31 seconds", "wake", "closure", "reserved gap", "manual lock", "TMA", "accepted release", "rebuild", "same STAR", "manual order", "disabled", "holder in transit", "tail in transit", "tail not ready"} {
		t.Run(name, func(t *testing.T) {
			d, at := reorderedHeavyPair(t, "TESPI")
			p := &d.Input.Policies[0]
			tail, filler := &d.Input.Flights[1], &d.Input.Flights[2]
			start := d.Input.Flights[0].CurrentSlot.Time
			switch name {
			case "31 seconds":
				earliest := start.Add(121 * time.Second)
				filler.PromotionNotBefore = &earliest
			case "wake":
				filler.WakeCategory = "H"
			case "closure":
				end := start.Add(240 * time.Second)
				p.Closures = []aman.RunwayClosure{{ID: "stop", Start: start.Add(200 * time.Second), End: &end}}
			case "reserved gap":
				p.Gaps = []sequence.Gap{{Start: start.Add(120 * time.Second), End: start.Add(160 * time.Second)}}
			case "manual lock":
				tail.FreezeReason = aman.FreezeManual
				tail.CapturedSlot = tail.CurrentSlot
			case "TMA":
				filler.FreezeReason = aman.FreezeTMA
				filler.CapturedSlot = filler.CurrentSlot
			case "accepted release":
				tail.UsePhysicalTimeForGaps = false
			case "rebuild":
				rank := 1
				tail.ReleaseRank = &rank
			case "same STAR":
				filler.STARFamily = tail.STARFamily
			case "manual order":
				filler.ManualPosition = &aman.ManualSequencePosition{AfterCallsign: "TAIL", Inserted: true}
			case "disabled":
				p.AllowCrossFeederOvertake = false
			case "holder in transit":
				filler.ActiveHoldingSince = &at
				filler.HoldingTransit = 12 * time.Minute
			case "tail in transit":
				tail.ActiveHoldingSince = &at
				tail.HoldingTransit = 13*time.Minute + 30*time.Second
			case "tail not ready":
				earliest := start.Add(211 * time.Second)
				tail.PromotionNotBefore = &earliest
			}
			before := entryTimes(d.Candidate)
			d.InterleaveAfterReorder("TAIL", at)
			require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL"}, entryIDs(d.Candidate))
			require.Equal(t, before, entryTimes(d.Candidate))
			require.Empty(t, d.Candidate.Operations)
		})
	}
}

func TestReorderInterleaveKeepsBothStreamsAndDownstreamSlots(t *testing.T) {
	d, at := reorderedHeavyPair(t, "TESPI", "TESPI", "MONAK")
	before := entryTimes(d.Candidate)
	d.Input.Flights[3].ManualPosition = &aman.ManualSequencePosition{AfterCallsign: "FILL"}
	d.InterleaveAfterReorder("TAIL", at)
	require.Equal(t, []aman.Callsign{"LEAD", "FILL", "TAIL", "NEXT", "LAST"}, entryIDs(d.Candidate))
	require.Equal(t, []time.Time{before[0], before[0].Add(120 * time.Second), before[1].Add(30 * time.Second), before[3], before[4]}, entryTimes(d.Candidate))
	require.Len(t, d.Candidate.Movements, 2)
	committed := commitManualCandidate(d.Input, d.Candidate)
	replay, _, err := sequence.GenerateWithVacancyPromotions(committed, nil, at)
	require.NoError(t, err)
	require.Equal(t, entryIDs(d.Candidate), entryIDs(replay))
	require.False(t, replay.HasConflicts())
}

func TestReorderInterleaveRechecksSpacingAcrossRateChanges(t *testing.T) {
	for _, seconds := range []int{60, 205} {
		d, at := reorderedHeavyPair(t, "TESPI")
		start := d.Candidate.Entries[0].Time
		p := &d.Input.Policies[0]
		p.Rates[0].ArrivalsPerHour = 36
		p.Rates = append(p.Rates, sequence.RatePoint{EffectiveAt: start.Add(time.Duration(seconds) * time.Second), ArrivalsPerHour: 40})
		if seconds > 180 {
			// At 36/h the initial same-STAR interval is 200 seconds.
			d.Candidate.Entries[1].Time = start.Add(200 * time.Second)
		}
		d.InterleaveAfterReorder("TAIL", at)
		require.Equal(t, []aman.Callsign{"LEAD", "FILL", "TAIL"}, entryIDs(d.Candidate))
		require.Equal(t, []time.Time{start, start.Add(120 * time.Second), start.Add(210 * time.Second)}, entryTimes(d.Candidate))
	}
}

func TestReorderInterleaveDoesNotSplitCrossSTARInsertion(t *testing.T) {
	d, at := reorderedHeavyPair(t, "TESPI", "ERNOV")
	d.Input.Flights[3].ManualPosition = &aman.ManualSequencePosition{AfterCallsign: "FILL", Inserted: true}
	d.InterleaveAfterReorder("TAIL", at)
	require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL", "NEXT"}, entryIDs(d.Candidate))
}

func TestReorderInterleaveAcrossOrderedHolders(t *testing.T) {
	for _, name := range []string{"ranked", "linked", "ranked tail", "explicit predecessor", "same queue", "protected", "release order", "late", "delay required", "inbound", "available older holder"} {
		t.Run(name, func(t *testing.T) {
			d, at := reorderedHeavyPair(t, "TIDVU", "ERNOV", "TESPI")
			before := entryTimes(d.Candidate)
			before[1] = before[0].Add(284 * time.Second)
			for i := 2; i < len(before); i++ {
				before[i] = before[i-1].Add(180 * time.Second)
			}
			tail, first, second, filler := &d.Input.Flights[1], &d.Input.Flights[2], &d.Input.Flights[3], &d.Input.Flights[4]
			rank := 3
			first.ManualOrder = &rank
			for i, f := range []*sequence.Flight{first, second, filler} {
				since := at.Add(time.Duration(i-5) * time.Minute)
				f.ActiveHoldingSince, f.ArrivalQueueTime, f.HoldingQueueTime = &since, &since, &since
				f.HoldingQueueID, f.HoldingTransit = f.STARFamily, 8*time.Minute
			}
			second.HoldingQueueID = first.HoldingQueueID
			switch name {
			case "ranked":
				// The controller already placed the tail ahead of older
				// holders. Filling the gap must not worsen its release bound.
				since := at.Add(-time.Minute)
				tail.ActiveHoldingSince, tail.ArrivalQueueTime, tail.HoldingQueueTime = &since, &since, &since
				tail.HoldingQueueID, tail.HoldingTransit = tail.STARFamily, 8*time.Minute
			case "linked":
				first.ManualOrder = nil
				first.ManualPosition = &aman.ManualSequencePosition{AfterCallsign: tail.Callsign, Inserted: true}
			case "ranked tail":
				tailRank := 2
				tail.ManualOrder = &tailRank
			case "explicit predecessor":
				first.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: filler.Callsign}
			case "same queue":
				filler.HoldingQueueID = first.HoldingQueueID
			case "protected":
				first.FreezeReason, first.CapturedSlot = aman.FreezeManual, first.CurrentSlot
			case "release order":
				first.ReleaseRank = &rank
			case "late":
				filler.HoldingTransit = 15 * time.Minute
			case "delay required":
				before[1] = before[0].Add(180 * time.Second)
			case "inbound":
				filler.ActiveHoldingSince = nil
			case "available older holder":
				first.ManualOrder = nil
			}
			for i, when := range before {
				d.Input.Flights[i].CurrentSlot.Time = when
				d.Candidate.Entries[i].Time = when
			}
			order, position := first.ManualOrder, first.ManualPosition
			d.InterleaveAfterReorder("TAIL", at)
			switch name {
			case "ranked", "linked", "ranked tail":
				require.Equal(t, []aman.Callsign{"LEAD", "LAST", "TAIL", "FILL", "NEXT"}, entryIDs(d.Candidate))
				require.Equal(t, []time.Time{before[0], before[0].Add(120 * time.Second), before[1], before[2], before[3]}, entryTimes(d.Candidate))
				require.Equal(t, []sequence.Operation{{Callsign: "LAST", Kind: "gap_fill"}}, d.Candidate.Operations)
				require.Equal(t, order, d.Input.Flights[2].ManualOrder)
				require.Equal(t, position, d.Input.Flights[2].ManualPosition)
				committed := commitManualCandidate(d.Input, d.Candidate)
				replay, _, err := sequence.GenerateWithVacancyPromotions(committed, nil, at)
				require.NoError(t, err)
				require.False(t, replay.HasConflicts())
				require.Equal(t, entryIDs(d.Candidate), entryIDs(replay))
				// Routine vacancy promotions may compact other slots.
				for i, entry := range replay.Entries {
					require.False(t, entry.Time.After(d.Candidate.Entries[i].Time))
				}
				require.Equal(t, d.Candidate.Entries[1].Time, replay.Entries[1].Time)
				again, _, err := sequence.GenerateWithVacancyPromotions(commitManualCandidate(committed, replay), nil, at)
				require.NoError(t, err)
				require.False(t, again.HasConflicts())
				require.Equal(t, entryIDs(replay), entryIDs(again))
				require.Equal(t, entryTimes(replay), entryTimes(again))
			case "available older holder":
				require.Equal(t, first.Callsign, d.Candidate.Entries[1].Callsign)
			default:
				require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL", "NEXT", "LAST"}, entryIDs(d.Candidate))
				require.Equal(t, before, entryTimes(d.Candidate))
			}
		})
	}
}

func TestReorderInterleaveKeepsEarlierFillAndItsSpacing(t *testing.T) {
	d, at := reorderedHeavyPair(t, "TIDVU", "TIDVU", "TESPI")
	start := d.Candidate.Entries[0].Time
	for i, seconds := range []int{0, 284, 464, 644, 824} {
		when := start.Add(time.Duration(seconds) * time.Second)
		d.Input.Flights[i].CurrentSlot.Time = when
		d.Candidate.Entries[i].Time = when
	}
	rank := 2
	d.Input.Flights[1].ManualOrder = &rank
	d.Input.Flights[2].WakeCategory = "H"
	d.Input.Flights[4].ActiveHoldingSince = &at
	d.InterleaveAfterReorder("TAIL", at)
	require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL", "LAST", "NEXT"}, entryIDs(d.Candidate))
	require.Equal(t, start.Add(584*time.Second), d.Candidate.Entries[3].Time)
	require.Equal(t, start.Add(674*time.Second), d.Candidate.Entries[4].Time)
	require.Equal(t, []sequence.Operation{
		{Callsign: "LAST", Kind: "gap_fill"},
		{Callsign: "NEXT", Kind: "protected_slot_respace"},
	}, d.Candidate.Operations)
}

func TestReorderInterleaveIgnoresRetainedConflictOnOtherRunway(t *testing.T) {
	d, at := reorderedHeavyPair(t, "TESPI")
	d.Input.Policies = append(d.Input.Policies, simplePolicy("B", at, 40))
	for i, id := range []string{"FIXED1", "FIXED2"} {
		when := at.Add(15*time.Minute + time.Duration(i)*time.Minute)
		f := queueFlight(id, "B", when, "M", i+1, when)
		f.ProtectCurrentSlot = true
		d.Input.Flights = append(d.Input.Flights, f)
	}
	result, err := sequence.Generate(d.Input)
	require.NoError(t, err)
	require.True(t, result.HasConflicts())
	require.Equal(t, "B", string(result.Warnings[0].RunwayGroupID))
	d.Candidate = result
	before := entryTimes(result)
	d.InterleaveAfterReorder("TAIL", at)
	require.Equal(t, []aman.Callsign{"LEAD", "FILL", "TAIL", "FIXED1", "FIXED2"}, entryIDs(d.Candidate))
	require.Equal(t, before[3:], entryTimes(d.Candidate)[3:])
	require.Equal(t, result.Warnings, d.Candidate.Warnings)
}
