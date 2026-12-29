package sequence_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestLocalReorderKeepsReachablePromotedFollowers(t *testing.T) {
	at := testTime()
	policy := continuousCPHPolicy(at)
	policy.EarlyTolerance = 30 * time.Second
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}}
	for i, id := range []string{"LEAD", "A", "B", "HELD", "TAIL"} {
		slot := at.Add(15*time.Minute + time.Duration(i)*90*time.Second)
		f := queueFlight(id, "A", slot, "M", i+1, slot)
		f.SelectedSTARFamily, f.STARFamily = "TUDLO", "TUDLO"
		f.ProtectCurrentSlot, f.UsePhysicalTimeForGaps = true, true
		ready := at.Add(15 * time.Minute)
		f.PromotionNotBefore = &ready
		if id == "HELD" {
			// A vacancy brought this flight forward. Its frozen operational
			// estimate still contains the delay from the previous sequence.
			f.OperationalTETA = slot.Add(9 * time.Minute)
			f.HoldingSlotProtected, f.ActiveHoldingSince = true, &at
			f.STARFamily, f.SelectedSTARFamily = "ERNOV", "ERNOV"
		}
		input.Flights = append(input.Flights, f)
	}
	meta := aman.CommandMetadata{CommandID: "reorder", ExpectedRevision: 7}
	for _, action := range []string{"swap", "move", "insert"} {
		t.Run(action, func(t *testing.T) {
			var decision sequence.Decision
			var err error
			switch action {
			case "swap":
				decision, err = sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: meta, Callsign: "A", OtherCallsign: "B"})
			case "move":
				decision, err = sequence.ApplyMove(input, sequence.MoveFlightCommand{Metadata: meta, Callsign: "B", BeforeCallsign: &input.Flights[1].Callsign, RunwayGroupID: "A"})
			case "insert":
				decision, err = sequence.InsertAfter(input, "B", "LEAD", at)
			}
			require.NoError(t, err)
			require.True(t, decision.Candidate.CanCommit())
			require.Equal(t, []aman.Callsign{"LEAD", "B", "A", "HELD", "TAIL"}, entryIDs(decision.Candidate))
			for i, entry := range decision.Candidate.Entries {
				require.Equal(t, input.Flights[i].CurrentSlot.Time, entry.Time, entry.Callsign)
				require.Equal(t, policyFlight(t, input, entry.Callsign).OperationalTETA, entry.OperationalTETA)
			}
		})
	}
}

func TestHoldingSwapRequiresTimeForTheSTARButNotAnotherLap(t *testing.T) {
	now := testTime()
	entered := now.Add(-time.Minute)
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(now)}}
	for i, id := range []aman.Callsign{"FIRST", "SECOND"} {
		slot := now.Add(time.Duration(7+10*i) * time.Minute)
		f := queueFlight(id, "A", now.Add(25*time.Minute), "M", i+1, slot)
		f.SelectedSTARFamily, f.STARFamily = "TUDLO", "TUDLO"
		f.HoldingQueueID, f.ActiveHoldingSince, f.HoldingQueueTime = "HOLD", &entered, &entered
		f.HoldingTransit, f.HoldingSlotProtected = 13*time.Minute, true
		f.PromotionNotBefore = &f.OperationalTETA
		input.Flights = append(input.Flights, f)
	}
	cmd := aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 7}, Callsign: "FIRST", OtherCallsign: "SECOND"}
	decision, err := sequence.ApplyHoldingSwap(input, cmd, now)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"SECOND", "FIRST"}, entryIDs(decision.Candidate))
	require.Equal(t, now.Add(13*time.Minute+time.Second), decision.Candidate.Entries[0].Time)
	require.Equal(t, now.Add(17*time.Minute), decision.Candidate.Entries[1].Time)
}

func TestHoldingSwapFitsWakeSpacingAheadOfFixedArrival(t *testing.T) {
	now := testTime()
	start := now.Add(20 * time.Minute)
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(now)}}
	for i, id := range []aman.Callsign{"HEAVY", "OTHER", "LIGHTER", "FIXED"} {
		slot := start.Add([]time.Duration{0, 120 * time.Second, 210 * time.Second, 300 * time.Second}[i])
		f := queueFlight(id, "A", slot, "M", i+1, slot)
		f.SelectedSTARFamily, f.STARFamily = "ERNOV", "ERNOV"
		f.ProtectCurrentSlot, f.UsePhysicalTimeForGaps, f.PromotionNotBefore = true, true, &start
		if i == 0 || i == 2 {
			f.SelectedSTARFamily, f.STARFamily = "TUDLO", "TUDLO"
			f.HoldingQueueID, f.ActiveHoldingSince, f.HoldingQueueTime = "HOLD", &now, &now
			f.HoldingTransit = 15 * time.Minute
			f.OperationalTETA = start.Add(9 * time.Minute)
			f.PromotionNotBefore = &f.OperationalTETA
			f.FreezeReason, f.CapturedSlot = aman.FreezeSuperstable, f.CurrentSlot
		}
		input.Flights = append(input.Flights, f)
	}
	input.Flights[0].WakeCategory = "H"
	input.Flights[3].FreezeReason, input.Flights[3].CapturedSlot = aman.FreezeManual, input.Flights[3].CurrentSlot
	cmd := aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 7}, Callsign: "LIGHTER", OtherCallsign: "HEAVY"}
	decision, err := sequence.ApplyHoldingSwap(input, cmd, now)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"LIGHTER", "OTHER", "HEAVY", "FIXED"}, entryIDs(decision.Candidate))
	for i, entry := range decision.Candidate.Entries {
		require.Equal(t, start.Add([]time.Duration{0, 90 * time.Second, 180 * time.Second, 300 * time.Second}[i]), entry.Time)
		require.Nil(t, policyFlight(t, decision.Input, entry.Callsign).ManualOrder)
	}
	require.Equal(t, start.Add(180*time.Second), decision.Input.Flights[0].CapturedSlot.Time)
	require.Equal(t, start, input.Flights[0].CapturedSlot.Time)
	require.Equal(t, start.Add(120*time.Second), input.Flights[1].CurrentSlot.Time)
	// No room remains when the arrival between the holders cannot advance.
	late := start.Add(120 * time.Second)
	input.Flights[1].PromotionNotBefore = &late
	_, err = sequence.ApplyHoldingSwap(input, cmd, now)
	require.Error(t, err)
}

func TestSwapExchangesNonAdjacentPositionsAndRetainsOtherOrder(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{wtcPolicy("A", start, 60), simplePolicy("B", start, 60)}, Flights: []sequence.Flight{
		flight("FIRST", "A", start, "M"), flight("MIDDLE", "A", start, "M"), flight("LAST", "A", start, "H"), flight("OTHER-RUNWAY", "B", start, "M"),
	}})
	for i := range input.Flights {
		input.Flights[i].State = aman.StateStable
		input.Flights[i].ProtectCurrentSlot = true
		input.Flights[i].SelectedSTARFamily = "TESPI"
	}
	input.Flights[1].SelectedSTARFamily = "TIDVU"
	before, err := json.Marshal(input)
	require.NoError(t, err)
	decision, err := sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "LAST"})
	require.NoError(t, err)
	require.True(t, decision.Changed)
	require.Equal(t, []aman.Callsign{"LAST", "MIDDLE", "FIRST", "OTHER-RUNWAY"}, entryIDs(decision.Candidate))
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, entryFor(t, decision.Candidate, "OTHER-RUNWAY").Time, input.Flights[3].CurrentSlot.Time)
	require.Nil(t, policyFlight(t, decision.Input, "OTHER-RUNWAY").ManualOrder)
	require.GreaterOrEqual(t, entryFor(t, decision.Candidate, "MIDDLE").Time.Sub(entryFor(t, decision.Candidate, "LAST").Time), 2*time.Minute)
	after, err := json.Marshal(input)
	require.NoError(t, err)
	require.Equal(t, before, after, "pure policy must not mutate its input")

	// Commit the candidate slots and change physical predictions. The manual
	// sequence must remain effective during subsequent routine calculations.
	for i := range decision.Input.Flights {
		f := &decision.Input.Flights[i]
		entry := entryFor(t, decision.Candidate, f.Callsign)
		f.CurrentSlot = &aman.Slot{Time: entry.Time, Sequence: entry.Sequence, RunwayGroupID: entry.RunwayGroupID, Revision: 12}
		f.OperationalTETA = start.Add(30 * time.Minute)
	}
	regenerated, err := sequence.Generate(decision.Input)
	require.NoError(t, err)
	require.Equal(t, entryIDs(decision.Candidate), entryIDs(regenerated))
}

func TestSwapRejectsInvalidPairsAndProtectedConflicts(t *testing.T) {
	for _, name := range []string{"same flight", "missing flight", "missing STAR", "different STAR", "different runway", "frozen first", "frozen second", "landed", "no committed slot", "stale revision", "protected barrier"} {
		t.Run(name, func(t *testing.T) {
			start := testTime()
			input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{simplePolicy("A", start, 60), simplePolicy("B", start, 60)}, Flights: []sequence.Flight{
				flight("FIRST", "A", start, "M"), flight("MIDDLE", "A", start.Add(time.Minute), "M"), flight("LAST", "A", start.Add(2*time.Minute), "M"),
			}})
			for i := range input.Flights {
				input.Flights[i].SelectedSTARFamily = "TESPI"
			}
			command := aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "LAST"}
			switch name {
			case "same flight":
				command.OtherCallsign = command.Callsign
			case "missing flight":
				command.OtherCallsign = "MISSING"
			case "missing STAR":
				input.Flights[0].SelectedSTARFamily = ""
			case "different STAR":
				input.Flights[2].SelectedSTARFamily = "TIDVU"
			case "different runway":
				input.Flights[2].RunwayGroupID = "B"
			case "frozen first":
				input.Flights[0] = protectedFlight("FIRST", "A", start, "M", start, aman.FreezeManual)
				input.Flights[0].SelectedSTARFamily = "TESPI"
			case "frozen second":
				input.Flights[2] = protectedFlight("LAST", "A", start, "M", start.Add(2*time.Minute), aman.FreezeTMA)
				input.Flights[2].SelectedSTARFamily = "TESPI"
			case "landed":
				input.Flights[2].State = aman.StateLanded
			case "no committed slot":
				input.Flights[2].CurrentSlot = nil
			case "stale revision":
				command.Metadata.ExpectedRevision--
			case "protected barrier":
				input.Flights[1] = protectedFlight("MIDDLE", "A", start, "M", start.Add(time.Minute), aman.FreezeManual)
			}
			before, err := json.Marshal(input)
			require.NoError(t, err)
			_, err = sequence.ApplySwap(input, command)
			require.Error(t, err)
			after, err := json.Marshal(input)
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}
}

func TestSwapUsesCommittedPositionsWhenAutomaticOrderHasChanged(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("FIRST", "A", start, "M"), flight("MIDDLE", "A", start.Add(time.Minute), "M"), flight("LAST", "A", start.Add(2*time.Minute), "M"),
	}})
	for i := range input.Flights {
		input.Flights[i].SelectedSTARFamily = "TESPI"
	}
	input.Flights[0].OperationalTETA = start.Add(10 * time.Minute)
	input.Flights[2].OperationalTETA = start
	decision, err := sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "LAST"})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"LAST", "MIDDLE", "FIRST"}, entryIDs(decision.Candidate))
}

func TestSwapKeepsOptimizedOrderOfPendingArrivals(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{wtcPolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("FIRST", "A", start, "M"), flight("SECOND", "A", start, "M"),
	}})
	for i := range input.Flights {
		input.Flights[i].SelectedSTARFamily = "TESPI"
	}
	// Putting the medium ahead of the heavy saves a minute of wake spacing.
	at := start.Add(20 * time.Minute)
	input.Flights = append(input.Flights, flight("HEAVY", "A", at, "H"), flight("MEDIUM", "A", at, "M"))
	current, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"FIRST", "SECOND", "MEDIUM", "HEAVY"}, entryIDs(current))
	command := aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "SECOND",
	}
	decision, err := sequence.ApplySwap(input, command)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"SECOND", "FIRST", "MEDIUM", "HEAVY"}, entryIDs(decision.Candidate))

	input.Flights[0].ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "SECOND"}
	input.Flights[0].OperationalTETA = start.Add(12 * time.Minute)
	input.Flights[1].State, input.Flights[1].ProtectCurrentSlot = aman.StateStable, true
	_, err = sequence.Generate(input)
	require.ErrorContains(t, err, "could not allocate flight")
	decision, err = sequence.ApplySwap(input, command)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"SECOND", "FIRST", "MEDIUM", "HEAVY"}, entryIDs(decision.Candidate))
}

func TestSwapRecapturesOnlySelectedSuperstableSlots(t *testing.T) {
	for _, frozenIDs := range [][]aman.Callsign{{"FIRST"}, {"LAST"}, {"FIRST", "LAST"}} {
		t.Run(fmt.Sprint(frozenIDs), func(t *testing.T) {
			start := testTime()
			input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{wtcPolicy("A", start, 60)}, Flights: []sequence.Flight{
				flight("LEAD", "A", start, "M"), flight("FIRST", "A", start.Add(2*time.Minute), "M"),
				flight("MIDDLE", "A", start.Add(4*time.Minute), "M"), flight("LAST", "A", start.Add(6*time.Minute), "H"),
				flight("ANCHOR", "A", start.Add(30*time.Minute), "M"),
			}})
			for i := range input.Flights {
				f := &input.Flights[i]
				f.State, f.ProtectCurrentSlot, f.SelectedSTARFamily = aman.StateStable, true, "TESPI"
				if slices.Contains(frozenIDs, f.Callsign) || f.Callsign == "LEAD" || f.Callsign == "ANCHOR" {
					f.FreezeReason = aman.FreezeSuperstable
					f.FrozenAt, f.FrozenOperationalTETA = &start, &f.OperationalTETA
					captured := *f.CurrentSlot
					f.CapturedSlot = &captured
				}
			}
			before, err := json.Marshal(input)
			require.NoError(t, err)
			decision, err := sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "LAST"})
			require.NoError(t, err)
			require.Equal(t, []aman.Callsign{"LEAD", "LAST", "MIDDLE", "FIRST", "ANCHOR"}, entryIDs(decision.Candidate))
			require.False(t, decision.Candidate.HasConflicts())
			require.GreaterOrEqual(t, entryFor(t, decision.Candidate, "MIDDLE").Time.Sub(entryFor(t, decision.Candidate, "LAST").Time), 3*time.Minute)
			for _, id := range frozenIDs {
				original, updated := policyFlight(t, input, id), policyFlight(t, decision.Input, id)
				entry := entryFor(t, decision.Candidate, id)
				require.Equal(t, aman.FreezeSuperstable, updated.FreezeReason)
				require.Equal(t, original.FrozenAt, updated.FrozenAt)
				require.Equal(t, original.FrozenOperationalTETA, updated.FrozenOperationalTETA)
				require.Equal(t, entry.Time, updated.CapturedSlot.Time)
				require.Equal(t, entry.Sequence, updated.CapturedSlot.Sequence)
				require.Equal(t, sequence.ReasonFreezeSuperstable, entry.Reason)
				require.True(t, entry.Protected)
			}
			for _, id := range []aman.Callsign{"LEAD", "ANCHOR"} {
				require.Equal(t, policyFlight(t, input, id), policyFlight(t, decision.Input, id), "unselected automatic freezes stay intact")
			}
			after, err := json.Marshal(input)
			require.NoError(t, err)
			require.Equal(t, before, after)
			for i := range decision.Input.Flights {
				f := &decision.Input.Flights[i]
				entry := entryFor(t, decision.Candidate, f.Callsign)
				f.CurrentSlot = &aman.Slot{Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence, Revision: 12}
			}
			regenerated, err := sequence.Generate(decision.Input)
			require.NoError(t, err)
			require.False(t, regenerated.HasConflicts())
			require.Equal(t, entryIDs(decision.Candidate), entryIDs(regenerated))
			for _, id := range frozenIDs {
				require.Equal(t, entryFor(t, decision.Candidate, id).Time, entryFor(t, regenerated, id).Time)
			}
		})
	}
}

func TestSuperstableSwapRetainsProtectedBarriersAndCapacityConstraints(t *testing.T) {
	for _, freeze := range []aman.FreezeReason{aman.FreezeSuperstable, aman.FreezeManual, aman.FreezeTMA} {
		t.Run(string(freeze), func(t *testing.T) {
			start := testTime()
			input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{wtcPolicy("A", start, 60)}, Flights: []sequence.Flight{
				flight("FIRST", "A", start, "M"), flight("BARRIER", "A", start.Add(2*time.Minute), "M"), flight("LAST", "A", start.Add(4*time.Minute), "H"),
			}})
			for i := range input.Flights {
				f := &input.Flights[i]
				f.SelectedSTARFamily, f.FreezeReason = "TESPI", aman.FreezeSuperstable
				f.CapturedSlot = f.CurrentSlot
			}
			input.Flights[1].FreezeReason = freeze
			before, err := json.Marshal(input)
			require.NoError(t, err)
			_, err = sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "LAST"})
			require.Error(t, err, "heavy LAST cannot precede the fixed barrier with legal wake spacing")
			after, err := json.Marshal(input)
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}
}

func TestSuperstableSwapRespectsPhysicalLowerBoundRateGapsClosuresAndSTARSpacing(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 60)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	end := start.Add(17 * time.Minute)
	policy.Gaps = []sequence.Gap{{Start: start.Add(12 * time.Minute), End: start.Add(15 * time.Minute)}}
	policy.Closures = []aman.RunwayClosure{{Start: start.Add(15 * time.Minute), End: &end}}
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		flight("FIRST", "A", start, "M"), flight("LAST", "A", start.Add(2*time.Minute), "M"),
	}})
	for i := range input.Flights {
		f := &input.Flights[i]
		f.State, f.STARFamily, f.SelectedSTARFamily = aman.StateStable, "TESPI", "TESPI"
		f.FreezeReason, f.CapturedSlot = aman.FreezeSuperstable, f.CurrentSlot
		// Confirmed holding activates the same-STAR gap independently of demand.
		f.ActiveHoldingSince = &start
	}
	lower := start.Add(11 * time.Minute)
	input.Flights[1].SlotNotBefore = &lower
	decision, err := sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: 11}, Callsign: "FIRST", OtherCallsign: "LAST"})
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, []aman.Callsign{"LAST", "FIRST"}, entryIDs(decision.Candidate))
	require.Equal(t, lower, entryFor(t, decision.Candidate, "LAST").Time)
	require.Equal(t, end, entryFor(t, decision.Candidate, "FIRST").Time)
	for _, entry := range decision.Candidate.Entries {
		require.Equal(t, entry.Time, policyFlight(t, decision.Input, entry.Callsign).CapturedSlot.Time)
	}
}
