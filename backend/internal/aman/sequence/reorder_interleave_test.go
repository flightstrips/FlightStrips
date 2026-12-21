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

func TestRecoverReorderDelaysRespectsReleaseAndSlotBounds(t *testing.T) {
	for _, tc := range []struct {
		name string
		want time.Duration
	}{
		{"same STAR", 180}, {"wake", 120}, {"prior slot", 220}, {"readiness", 230}, {"hold transit", 241},
		{"closure", 250}, {"gap", 260}, {"accepted", 300}, {"rebuild", 300}, {"unavailable", 300},
		{"fixed earlier release", 240}, {"later landing releases first", 240},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, at := reorderedHeavyPair(t, "MONAK")
			start := d.Input.Flights[0].CurrentSlot.Time
			p := &d.Input.Policies[0]
			f := &d.Input.Flights[1]
			f.ActiveHoldingSince, f.HoldingTransit = &at, 5*time.Minute
			f.HoldingQueueID, f.HoldingQueueTime = "STACK", &at
			f.CurrentSlot.Time = start.Add(90 * time.Second)
			d.Candidate.Entries[1].Time = start.Add(300 * time.Second)
			switch tc.name {
			case "wake":
				f.STARFamily, f.SelectedSTARFamily = "TESPI", "TESPI"
			case "prior slot":
				f.CurrentSlot.Time = start.Add(220 * time.Second)
			case "readiness":
				bound := start.Add(230 * time.Second)
				f.PromotionNotBefore = &bound
			case "hold transit":
				f.HoldingTransit = 14 * time.Minute
			case "closure":
				end := start.Add(250 * time.Second)
				p.Closures = []aman.RunwayClosure{{ID: "closed", Start: start.Add(179 * time.Second), End: &end}}
			case "gap":
				p.Gaps = []sequence.Gap{{Start: start.Add(160 * time.Second), End: start.Add(260 * time.Second)}}
			case "accepted":
				f.HoldingReleaseAt = &at
			case "rebuild":
				rank := 1
				f.ReleaseRank = &rank
			case "unavailable":
				f.UsePhysicalTimeForGaps = false
			case "fixed earlier release", "later landing releases first":
				peer := &d.Input.Flights[2]
				peer.HoldingQueueID, peer.HoldingQueueTime = "STACK", &at
				peer.HoldingTransit = 10 * time.Minute
				if tc.name == "fixed earlier release" {
					peer.HoldingTransit = 11 * time.Minute
					fixed := start.Add(-90 * time.Second)
					peer.HoldingReleaseAt = &fixed
				}
			}
			d.Candidate.Entries[2].Time = start.Add(510 * time.Second)
			d.RecoverReorderDelays("LEAD", at)
			require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL"}, entryIDs(d.Candidate))
			require.Equal(t, []time.Time{start, start.Add(tc.want * time.Second), start.Add(510 * time.Second)}, entryTimes(d.Candidate))
		})
	}
}

func TestRecoverReorderDelaysKeepsThePredecessorAcrossRateChanges(t *testing.T) {
	d, at := reorderedHeavyPair(t, "TESPI")
	start := d.Input.Flights[0].CurrentSlot.Time
	p := &d.Input.Policies[0]
	p.Rates = append(p.Rates, sequence.RatePoint{EffectiveAt: start.Add(150 * time.Second), ArrivalsPerHour: 36})
	holder := &d.Input.Flights[2]
	holder.ActiveHoldingSince, holder.HoldingTransit = &at, 5*time.Minute
	holder.CurrentSlot.Time = start.Add(90 * time.Second)
	d.Candidate.Entries[1].Time = start.Add(300 * time.Second)
	d.Candidate.Entries[2].Time = start.Add(500 * time.Second)

	d.RecoverReorderDelays("TAIL", at)
	require.Equal(t, []aman.Callsign{"LEAD", "TAIL", "FILL"}, entryIDs(d.Candidate))
	require.Equal(t, []time.Time{start, start.Add(300 * time.Second), start.Add(400 * time.Second)}, entryTimes(d.Candidate))
}

func TestRecoverReorderDelaysPreservesHoldingGapExceptions(t *testing.T) {
	d, at := reorderedHeavyPair(t, "TESPI", "MONAK")
	start := d.Input.Flights[0].CurrentSlot.Time
	for i, offset := range []time.Duration{0, 300, 390, 510} {
		d.Candidate.Entries[i].Time = start.Add(offset * time.Second)
		if i == 0 {
			continue
		}
		f := &d.Input.Flights[i]
		entered := at.Add(-[]time.Duration{0, 3, 1, 2}[i] * time.Minute)
		f.HoldingQueueID, f.HoldingQueueTime = f.Callsign, &entered
		f.ActiveHoldingSince, f.ArrivalQueueTime, f.HoldingTransit = &entered, &entered, 5*time.Minute
	}
	// FILL may precede the older NEXT because NEXT needs 180 seconds
	// behind TAIL. Moving TAIL up alone would invalidate that exception.
	before := entryTimes(d.Candidate)
	d.RecoverReorderDelays("LEAD", at)
	require.Equal(t, before, entryTimes(d.Candidate))
}
