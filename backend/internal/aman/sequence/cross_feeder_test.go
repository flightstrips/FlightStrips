package sequence_test

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestNewArrivalsFollowOccupiedHolds(t *testing.T) {
	for _, protected := range []bool{false, true} {
		for _, incomingHold := range []string{"HOLD-A", "HOLD-B", ""} {
			start := testTime()
			policy := continuousCPHPolicy(start)
			policy.AllowCrossFeederOvertake = true
			entered, arrives := start.Add(-20*time.Minute), start.Add(-21*time.Minute)
			first := flight("HELD1", "A", start.Add(40*time.Minute), "M")
			first.STARFamily, first.HoldingQueueID = "MONAK", "HOLD-A"
			first.HoldingQueueTime, first.ActiveHoldingSince, first.ArrivalQueueTime = &entered, &entered, &entered
			physical := start.Add(10 * time.Minute)
			first.PromotionNotBefore = &physical
			if protected {
				first.ProtectCurrentSlot = true
				first.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Time: first.OperationalTETA, Sequence: 1}
			}
			second := first
			second.Callsign = "HELD2"
			second.OperationalTETA = start.Add(41*time.Minute + 30*time.Second)
			if protected {
				second.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Time: second.OperationalTETA, Sequence: 2}
			}
			incoming := flight("NEW", "A", start.Add(15*time.Minute), "M")
			incoming.STARFamily, incoming.HoldingQueueID = "TIDVU", incomingHold
			incoming.ArrivalQueueTime = &arrives
			if incomingHold != "" {
				incoming.HoldingQueueTime = &arrives
			}
			input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{incoming, second, first}}
			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, []aman.Callsign{"HELD1", "HELD2", "NEW"}, entryIDs(result))
			require.Equal(t, start.Add(43*time.Minute), entryFor(t, result, "NEW").Time)
		}
	}
}

func TestRateReductionPreservesOnlyFeasibleIndependentPositions(t *testing.T) {
	for _, scenario := range []string{"independent", "same STAR", "same hold", "release order", "manual position", "wake", "policy disabled"} {
		t.Run(scenario, func(t *testing.T) {
			start := testTime()
			policy := continuousCPHPolicy(start)
			policy.Rates[0].ArrivalsPerHour = 44
			policy.AllowCrossFeederOvertake = scenario != "policy disabled"
			lead := queueFlight("LEAD", "A", start, "M", 1, start)
			lead.TMAContainment = aman.TMAInside
			target := start.Add(82 * time.Second)
			inbound := queueFlight("INBOUND", "A", target, "M", 2, target)
			inbound.STARFamily, inbound.HoldingQueueID = "TESPI", "HOLD-A"
			inbound.ProtectCurrentSlot, inbound.ArrivalQueueTime = true, &start
			heldAt := target.Add(2 * time.Minute)
			held := flight("HELD", "A", heldAt, "M")
			held.CurrentSlot, held.TMAContainment = slot(heldAt, "A", 3), aman.TMAOutside
			held.STARFamily, held.HoldingQueueID = "MONAK", "HOLD-B"
			entered := start.Add(-time.Minute)
			held.ActiveHoldingSince, held.HoldingQueueTime = &entered, &entered
			want := heldAt.Add(86 * time.Second)
			switch scenario {
			case "independent":
				want = start.Add(86 * time.Second)
			case "same STAR":
				inbound.STARFamily = held.STARFamily
			case "same hold":
				inbound.HoldingQueueID = held.HoldingQueueID
			case "release order":
				first, second := 1, 2
				held.ReleaseRank, inbound.ReleaseRank = &first, &second
			case "manual position":
				inbound.ManualPosition = &aman.ManualSequencePosition{AfterCallsign: held.Callsign}
			case "wake":
				// H to M requires 120s. The old position fits exactly, the
				// shifted position would leave only 116s before the hold.
				inbound.WakeCategory = "H"
			}
			input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{held, inbound, lead}}
			decision, err := sequence.ApplyRate(input, sequence.SetRateCommand{
				Metadata:      aman.CommandMetadata{CommandID: "reduce", ExpectedRevision: 7},
				RunwayGroupID: "A", ArrivalsPerHour: 42, EffectiveAt: start,
				HoldingSlotNotBefore: map[aman.Callsign]time.Time{},
			})
			require.NoError(t, err)
			require.Empty(t, decision.RateReplanDeferred)
			require.False(t, decision.Candidate.HasConflicts())
			require.Equal(t, start, entryFor(t, decision.Candidate, lead.Callsign).Time)
			require.Equal(t, want, entryFor(t, decision.Candidate, inbound.Callsign).Time)
			require.Equal(t, heldAt, entryFor(t, decision.Candidate, held.Callsign).Time)
		})
	}
}

func TestCrossFeederOvertakeRequiresEvidenceOfUnusedCapacity(t *testing.T) {
	for _, test := range []struct {
		name     string
		physical time.Duration
		wantPass bool
		holding  bool
	}{
		{"held aircraft can reach the slot", 10 * time.Minute, false, false},
		{"unheld arrival waits even when the held aircraft cannot reach the slot", 20 * time.Minute, false, false},
		{"assigned delay is not physical evidence", 0, false, false},
		{"later holding aircraft respects earlier admission priority", 10 * time.Minute, false, true},
		{"later holding aircraft may use unreachable capacity", 20 * time.Minute, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			start := testTime()
			policy := continuousCPHPolicy(start)
			policy.AllowCrossFeederOvertake = true
			entered, arrives := start.Add(-time.Minute), start.Add(5*time.Minute)
			held := flight("HELD", "A", start.Add(40*time.Minute), "M")
			held.STARFamily, held.HoldingQueueID = "MONAK", "HOLD-A"
			held.ActiveHoldingSince = &entered
			held.ProtectCurrentSlot = true
			held.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Time: held.OperationalTETA, Sequence: 1}
			if test.physical > 0 {
				physical := start.Add(test.physical)
				held.PromotionNotBefore = &physical
			}
			incoming := flight("NEW", "A", start.Add(15*time.Minute), "M")
			incoming.STARFamily, incoming.HoldingQueueID = "TESPI", "HOLD-B"
			incoming.ArrivalQueueTime = &arrives
			if test.holding {
				since := start.Add(-30 * time.Second)
				incoming.ActiveHoldingSince, incoming.HoldingQueueTime, incoming.ArrivalQueueTime = &since, &since, &since
			}
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{incoming, held}})
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, held.CurrentSlot.Time, entryFor(t, result, "HELD").Time)
			require.Equal(t, test.wantPass, entryFor(t, result, "NEW").Time.Before(held.CurrentSlot.Time))
		})
	}
}

func TestCrossFeederOvertakeUsesSameSTARGapWithoutMovingProtectedSlots(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	policy.AllowCrossFeederOvertake = true
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	entered, later := start.Add(-time.Minute), start
	first := flight("HELD1", "A", start.Add(12*time.Minute), "M")
	first.STARFamily = "MONAK"
	first.HoldingQueueID = "HOLD-A"
	first.HoldingQueueTime = &entered
	first.ActiveHoldingSince = &entered
	first.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Time: start.Add(12 * time.Minute), Sequence: 1}
	first.ProtectCurrentSlot = true
	second := first
	second.Callsign = "HELD2"
	second.OperationalTETA = start.Add(15 * time.Minute)
	second.CurrentSlot = &aman.Slot{RunwayGroupID: "A", Time: start.Add(15 * time.Minute), Sequence: 2}
	incoming := flight("OTHER", "A", start.Add(12*time.Minute), "M")
	incoming.STARFamily = "TESPI"
	incoming.HoldingQueueID = "HOLD-B"
	incoming.ArrivalQueueTime = &later
	incoming.ActiveHoldingSince = &later
	input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{first, second, incoming}}
	out, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, out.HasConflicts())
	require.Equal(t, start.Add(90*time.Second+12*time.Minute), entryFor(t, out, "OTHER").Time)
	require.Equal(t, first.CurrentSlot.Time, entryFor(t, out, "HELD1").Time)
	require.Equal(t, second.CurrentSlot.Time, entryFor(t, out, "HELD2").Time)
	input.Policies[0].AllowCrossFeederOvertake = false
	old, err := sequence.Generate(input)
	require.NoError(t, err)
	require.True(t, entryFor(t, old, "OTHER").Time.After(second.CurrentSlot.Time), "disabled policy retains legacy cross-hold priority")
}
