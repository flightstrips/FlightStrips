package sequence_test

import (
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestHoldingPriorityExchangesConsecutiveInboundSlotsDeterministically(t *testing.T) {
	start := testTime()
	entered, arriving := start.Add(-time.Minute), start.Add(5*time.Minute)
	input := sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20)}}
	for i, id := range []aman.Callsign{"INBOUND1", "INBOUND2", "SAS891"} {
		slot := start.Add(time.Duration(20+i*3) * time.Minute)
		f := queueFlight(string(id), "A", start.Add(10*time.Minute), "M", i+1, slot)
		f.ProtectCurrentSlot, f.HoldingPriorityExchange = true, true
		physical := start.Add(10 * time.Minute)
		f.PromotionNotBefore, f.ArrivalQueueTime = &physical, &arriving
		if id == "SAS891" {
			f.HoldingSlotProtected, f.HoldingQueueID, f.HoldingStackID = true, "HOLD-A", "HOLD-A"
			f.ActiveHoldingSince, f.HoldingQueueTime, f.ArrivalQueueTime = &entered, &entered, &entered
			f.HoldingTransit = 10 * time.Minute
		}
		input.Flights = append(input.Flights, f)
	}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"SAS891", "INBOUND1", "INBOUND2"}, entryIDs(result))
	require.Equal(t, []time.Time{start.Add(20 * time.Minute), start.Add(23 * time.Minute), start.Add(26 * time.Minute)}, entryTimes(result))
	require.Contains(t, result.Operations, sequence.Operation{Callsign: "SAS891", Kind: "holding_priority_exchange"})
	slices.Reverse(input.Flights)
	replayed, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, result, replayed)
	require.Equal(t, start.Add(26*time.Minute), input.Flights[0].CurrentSlot.Time, "generation must not mutate committed slots")
}

func TestHoldingPriorityAcrossMixedSTARs(t *testing.T) {
	start := testTime()
	input := sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20)}}
	for i, id := range []aman.Callsign{"ORDINARY1", "CLEARED", "ORDINARY2", "HELD1", "HELD2"} {
		slot := start.Add(time.Duration(20+i*3) * time.Minute)
		f := queueFlight(id, "A", start.Add(10*time.Minute), "M", i+1, slot)
		f.ProtectCurrentSlot, f.HoldingPriorityExchange = true, true
		f.PromotionNotBefore = &f.OperationalTETA
		f.STARFamily = "MONAK"
		switch id {
		case "CLEARED":
			entry := start.Add(4 * time.Minute)
			f.HoldingSlotProtected, f.ArrivalQueueTime = true, &entry
			f.HoldingQueueID, f.HoldingQueueTime, f.HoldingTransit = "MONAK", &entry, 6*time.Minute
		case "HELD1", "HELD2":
			entry := start.Add(time.Duration(i-10) * time.Minute)
			f.STARFamily, f.HoldingSlotProtected, f.ArrivalQueueTime = "TESPI", true, &entry
			f.HoldingQueueID, f.HoldingQueueTime, f.HoldingTransit = "ROSBI", &entry, 10*time.Minute
			f.ActiveHoldingSince = &entry
		}
		f.SelectedSTARFamily = f.STARFamily
		input.Flights = append(input.Flights, f)
	}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"HELD1", "HELD2", "CLEARED", "ORDINARY1", "ORDINARY2"}, entryIDs(result))
	slices.Reverse(input.Flights)
	replayed, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, result, replayed)
}

func TestHoldingExchangeWithInterleavedSTARSpacing(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 20)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	input := sequence.Input{Policies: []sequence.Policy{policy}}
	for i, id := range []aman.Callsign{"ORDINARY", "OTHER", "HELD"} {
		f := queueFlight(id, "A", start.Add(10*time.Minute), "M", i+1, start.Add(time.Duration(20+i*3)*time.Minute))
		f.ProtectCurrentSlot, f.HoldingPriorityExchange, f.PromotionNotBefore = true, true, &f.OperationalTETA
		f.STARFamily = "MONAK"
		if id == "OTHER" {
			f.STARFamily = "TESPI"
		}
		if id == "HELD" {
			entered := start.Add(-time.Minute)
			f.ActiveHoldingSince, f.ArrivalQueueTime, f.HoldingQueueID = &entered, &entered, "MONAK"
		}
		f.SelectedSTARFamily = f.STARFamily
		input.Flights = append(input.Flights, f)
	}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"HELD", "OTHER", "ORDINARY"}, entryIDs(result))
	require.Equal(t, input.Flights[1].CurrentSlot.Time, entryFor(t, result, "OTHER").Time)

	for _, index := range []int{0, 1} {
		t.Run("cleared "+string(input.Flights[index].Callsign), func(t *testing.T) {
			mixed := input
			mixed.Flights = slices.Clone(input.Flights)
			cleared := &mixed.Flights[index]
			entry := start.Add(4 * time.Minute)
			cleared.HoldingSlotProtected, cleared.ArrivalQueueTime = true, &entry
			cleared.HoldingQueueID, cleared.HoldingQueueTime = cleared.STARFamily, &entry
			result, err := sequence.Generate(mixed)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, []aman.Callsign{"HELD", "OTHER", "ORDINARY"}, entryIDs(result))
		})
	}

	t.Run("two approaching clearances", func(t *testing.T) {
		mixed := input
		mixed.Flights = slices.Clone(input.Flights)
		for i := 1; i < len(mixed.Flights); i++ {
			f := &mixed.Flights[i]
			entry := start.Add(time.Duration(i) * time.Minute)
			f.ActiveHoldingSince, f.HoldingSlotProtected, f.ArrivalQueueTime = nil, true, &entry
			f.HoldingQueueID, f.HoldingQueueTime = f.STARFamily, &entry
		}
		mixed.Flights[1].PromotionNotBefore = &mixed.Flights[1].CurrentSlot.Time
		result, err := sequence.Generate(mixed)
		require.NoError(t, err)
		require.False(t, result.HasConflicts())
		require.Equal(t, []aman.Callsign{"HELD", "OTHER", "ORDINARY"}, entryIDs(result))

		mixed.Flights[2].HoldingQueueID = mixed.Flights[1].HoldingQueueID
		result, err = sequence.Generate(mixed)
		require.NoError(t, err)
		require.False(t, result.HasConflicts())
		require.Equal(t, []aman.Callsign{"ORDINARY", "OTHER", "HELD"}, entryIDs(result))
	})

	t.Run("change STAR mix", func(t *testing.T) {
		policy.SameSTARSpacing.ActivationRatePerHour = 12
		mixed := sequence.Input{Policies: []sequence.Policy{policy}, Flights: slices.Clone(input.Flights)}
		mixed.Flights[2].STARFamily, mixed.Flights[2].SelectedSTARFamily = "ERNOV", "ERNOV"
		mixed.Flights[2].HoldingQueueID = "ERNOV"
		tail := queueFlight("TAIL", "A", start.Add(10*time.Minute), "M", 4, start.Add(29*time.Minute))
		tail.STARFamily, tail.SelectedSTARFamily, tail.ProtectCurrentSlot = "TESPI", "TESPI", true
		mixed.Flights = append(mixed.Flights, tail)
		for i := range mixed.Flights {
			mixed.Flights[i].DemandArrivalAt = &start
		}
		result, err := sequence.Generate(mixed)
		require.NoError(t, err)
		require.False(t, result.HasConflicts())
		require.Equal(t, []aman.Callsign{"HELD", "OTHER", "ORDINARY", "TAIL"}, entryIDs(result))
	})

	input.Flights[0].ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "OTHER"}
	result, err = sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"ORDINARY", "OTHER", "HELD"}, entryIDs(result))
}

func TestHoldingExchangeChecksProtectedWakeAcrossMovableArrival(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 40)
	policy.SeparationRules = nil
	for _, lead := range []sequence.WakeCategory{"H", "M", "L"} {
		for _, trail := range []sequence.WakeCategory{"H", "M", "L"} {
			minimum := 90 * time.Second
			if lead == "H" && trail == "L" {
				minimum = 4 * time.Minute
			}
			policy.SeparationRules = append(policy.SeparationRules, sequence.SeparationRule{Leading: lead, Trailing: trail, Minimum: minimum})
		}
	}
	input := sequence.Input{Policies: []sequence.Policy{policy}}
	for i, id := range []aman.Callsign{"LEAD", "MOVABLE", "ORDINARY", "HELD"} {
		at := start.Add(21*time.Minute + time.Duration(i)*90*time.Second)
		f := queueFlight(id, "A", at, "M", i+1, at)
		f.ProtectCurrentSlot = true
		switch id {
		case "LEAD":
			f.WakeCategory = "H"
		case "MOVABLE":
			f.State, f.ProtectCurrentSlot, f.CurrentSlot = aman.StateUnstable, false, nil
		case "ORDINARY":
			f.HoldingPriorityExchange, f.PromotionNotBefore = true, &f.OperationalTETA
		case "HELD":
			entered, physical := start.Add(-time.Minute), start.Add(10*time.Minute)
			f.WakeCategory, f.HoldingPriorityExchange, f.PromotionNotBefore, f.ActiveHoldingSince = "L", true, &physical, &entered
		}
		input.Flights = append(input.Flights, f)
	}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"LEAD", "MOVABLE", "ORDINARY", "HELD"}, entryIDs(result))

	// Replacing a protected slot with a movable holder must not expose
	// a new protected H -> L pair across that slot.
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 12, MinimumEmptySlots: 1}
	input = sequence.Input{Policies: []sequence.Policy{policy}}
	for i, id := range []aman.Callsign{"LEAD", "ORDINARY", "OTHER", "HELD"} {
		at := start.Add(21*time.Minute + time.Duration(i)*90*time.Second)
		f := queueFlight(id, "A", at, "M", i+1, at)
		f.ProtectCurrentSlot, f.HoldingPriorityExchange, f.PromotionNotBefore = true, true, &f.OperationalTETA
		f.STARFamily, f.DemandArrivalAt = "MONAK", &start
		switch id {
		case "LEAD":
			f.WakeCategory, f.STARFamily, f.HoldingPriorityExchange = "H", "ERNOV", false
		case "OTHER":
			f.WakeCategory, f.STARFamily = "L", "TESPI"
		case "HELD":
			entered, physical := start.Add(-time.Minute), start.Add(10*time.Minute)
			f.State, f.ProtectCurrentSlot, f.CurrentSlot = aman.StateUnstable, false, nil
			f.PromotionNotBefore, f.ActiveHoldingSince = &physical, &entered
		}
		input.Flights = append(input.Flights, f)
	}
	result, err = sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts(), "%+v", result.Warnings)
	require.Equal(t, []aman.Callsign{"LEAD", "ORDINARY", "OTHER", "HELD"}, entryIDs(result))
}

func TestHoldingRotationPreservesEarlierCrossSTARException(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 20)
	policy.AllowCrossFeederOvertake = true
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	input := sequence.Input{Policies: []sequence.Policy{policy}}
	for i, row := range []struct {
		id, family  string
		slot, entry time.Duration
	}{
		{"YOUNGER", "A", 20, -5},
		{"CLEARED", "B", 23, 5},
		{"OLDER", "B", 29, -10},
		{"LAST", "C", 32, -1},
	} {
		f := queueFlight(row.id, "A", start.Add(10*time.Minute), "M", i+1, start.Add(row.slot*time.Minute))
		f.ProtectCurrentSlot, f.HoldingPriorityExchange, f.PromotionNotBefore = true, true, &f.OperationalTETA
		entry := start.Add(row.entry * time.Minute)
		f.STARFamily, f.HoldingQueueID, f.ArrivalQueueTime, f.HoldingQueueTime = row.family, row.family, &entry, &entry
		if row.entry < 0 {
			f.ActiveHoldingSince = &entry
		}
		input.Flights = append(input.Flights, f)
	}
	// YOUNGER can use the first slot only because OLDER cannot fit before
	// CLEARED on STAR B. Moving both holders would remove that exception.
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"YOUNGER", "CLEARED", "OLDER", "LAST"}, entryIDs(result))
}

func TestMoveDoesNotExchangeOrdinarySlotsBeforeResolvingAnchor(t *testing.T) {
	start := testTime()
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 20)}}
	for i, id := range []aman.Callsign{"ORDINARY", "HELD", "TARGET"} {
		f := queueFlight(id, "A", start.Add(10*time.Minute), "M", i+1, start.Add(time.Duration(20+i*3)*time.Minute))
		f.ProtectCurrentSlot, f.HoldingPriorityExchange, f.PromotionNotBefore = true, true, &f.OperationalTETA
		if id == "HELD" {
			entered := start.Add(-time.Minute)
			f.ActiveHoldingSince, f.ArrivalQueueTime = &entered, &entered
		}
		input.Flights = append(input.Flights, f)
	}
	automatic, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"HELD", "ORDINARY", "TARGET"}, entryIDs(automatic))
	anchor := aman.Callsign("ORDINARY")
	decision, err := sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "move", ExpectedRevision: 7}, Callsign: "TARGET", RunwayGroupID: "A", BeforeCallsign: &anchor,
	})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"TARGET", "ORDINARY", "HELD"}, entryIDs(decision.Candidate))
	require.True(t, policyFlight(t, decision.Input, "ORDINARY").HoldingPriorityExchange)
}

func TestHoldingExchangeUsesCurrentTransitBeforeFirstAllocation(t *testing.T) {
	start := testTime()
	entered, arriving := start.Add(-time.Minute), start.Add(5*time.Minute)
	physical := start.Add(10 * time.Minute)
	inbound := queueFlight("INBOUND", "A", physical, "M", 1, start.Add(20*time.Minute))
	held := queueFlight("HELD", "A", physical, "M", 2, start.Add(23*time.Minute))
	for _, f := range []*sequence.Flight{&inbound, &held} {
		f.ProtectCurrentSlot, f.HoldingPriorityExchange = true, true
		f.PromotionNotBefore, f.ArrivalQueueTime = &physical, &arriving
	}
	held.ActiveHoldingSince, held.HoldingQueueTime, held.HoldingQueueID, held.HoldingTransit = &entered, &entered, "ERNOV", 10*time.Minute
	input := sequence.Input{Revision: 1, Policies: []sequence.Policy{simplePolicy("A", start, 20)}, Flights: []sequence.Flight{inbound, held}}
	for _, elapsed := range []time.Duration{11 * time.Minute, 9 * time.Minute} {
		now := start.Add(elapsed)
		result, _, err := sequence.GenerateWithVacancyPromotions(input, nil, now)
		require.NoError(t, err)
		require.True(t, entryFor(t, result, held.Callsign).Time.After(now.Add(held.HoldingTransit)))
		if elapsed == 11*time.Minute {
			require.Equal(t, []aman.Callsign{"INBOUND", "HELD"}, entryIDs(result))
		} else {
			require.Equal(t, []aman.Callsign{"HELD", "INBOUND"}, entryIDs(result))
		}
		require.Equal(t, start.Add(10*time.Minute), *input.Flights[1].PromotionNotBefore)
	}
}

func TestHoldingPriorityExchangeChecksWakeAndOtherHoldingReleases(t *testing.T) {
	for _, scenario := range []string{"wake", "older release", "release reservation", "inbound cannot reach later slot", "local controller order"} {
		t.Run(scenario, func(t *testing.T) {
			start := testTime()
			entered, arriving := start.Add(-time.Minute), start.Add(5*time.Minute)
			incoming := queueFlight("INBOUND", "A", start.Add(10*time.Minute), "M", 1, start.Add(20*time.Minute))
			held := queueFlight("HELD", "A", start.Add(10*time.Minute), "M", 2, start.Add(23*time.Minute))
			for _, f := range []*sequence.Flight{&incoming, &held} {
				f.ProtectCurrentSlot, f.HoldingPriorityExchange = true, true
				physical := start.Add(10 * time.Minute)
				f.PromotionNotBefore, f.ArrivalQueueTime = &physical, &arriving
			}
			held.ActiveHoldingSince, held.HoldingQueueTime, held.HoldingQueueID, held.HoldingTransit = &entered, &entered, "HOLD-A", 10*time.Minute
			policy := simplePolicy("A", start, 20)
			input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{incoming, held}}
			switch scenario {
			case "local controller order":
				input.Flights[0].ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "HELD"}
			case "wake":
				// The existing M->H order fits; H->M would need four minutes.
				input.Policies[0].SeparationRules = []sequence.SeparationRule{
					{Leading: "M", Trailing: "M", Minimum: time.Minute},
					{Leading: "M", Trailing: "H", Minimum: time.Minute},
					{Leading: "H", Trailing: "M", Minimum: 4 * time.Minute},
					{Leading: "H", Trailing: "H", Minimum: time.Minute},
				}
				input.Flights[1].WakeCategory = "H"
			case "older release":
				older := queueFlight("OLDER", "A", start.Add(10*time.Minute), "M", 1, start.Add(17*time.Minute))
				older.ProtectCurrentSlot = true
				entry := entered.Add(-time.Minute)
				older.HoldingQueueID, older.HoldingQueueTime, older.HoldingTransit = "HOLD-A", &entry, 5*time.Minute
				input.Flights = append(input.Flights, older)
			case "release reservation":
				rank := 1
				input.Flights[1].ReleaseRank = &rank
			case "inbound cannot reach later slot":
				bound := start.Add(24 * time.Minute)
				input.Flights[0].PromotionNotBefore = &bound
			}
			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, incoming.CurrentSlot.Time, entryFor(t, result, incoming.Callsign).Time)
			require.Equal(t, held.CurrentSlot.Time, entryFor(t, result, held.Callsign).Time)
		})
	}
}

func TestHoldingPriorityExchangePreservesFollowerReleaseOrder(t *testing.T) {
	for _, freeze := range []aman.FreezeReason{aman.FreezeNone, aman.FreezeManual} {
		for _, test := range []struct {
			name        string
			transit     time.Duration
			swap        bool
			nonadjacent bool
		}{
			{"release reversal", 10 * time.Minute, false, false},
			{"one minute release separation", 7 * time.Minute, true, false},
			{"below one minute release separation", 7*time.Minute + time.Nanosecond, false, false},
			{"nonadjacent release reversal", 13 * time.Minute, false, true},
			{"nonadjacent one minute release separation", 10 * time.Minute, true, true},
		} {
			t.Run(string(freeze)+"/"+test.name, func(t *testing.T) {
				start := testTime()
				entered, arriving, following := start.Add(-time.Minute), start.Add(5*time.Minute), start.Add(6*time.Minute)
				incoming := queueFlight("INBOUND", "A", start.Add(10*time.Minute), "M", 1, start.Add(20*time.Minute))
				held := queueFlight("HELD", "A", start.Add(10*time.Minute), "M", 2, start.Add(23*time.Minute))
				follower := queueFlight("FOLLOWER", "A", start.Add(10*time.Minute), "M", 3, start.Add(26*time.Minute))
				for _, f := range []*sequence.Flight{&incoming, &held} {
					f.ProtectCurrentSlot, f.HoldingPriorityExchange = true, true
					f.PromotionNotBefore = &f.OperationalTETA
				}
				incoming.HoldingQueueID, incoming.HoldingQueueTime, incoming.ArrivalQueueTime, incoming.HoldingTransit = "HOLD-B", &arriving, &arriving, 5*time.Minute
				held.HoldingQueueID, held.HoldingQueueTime, held.ActiveHoldingSince, held.HoldingTransit = "HOLD-A", &entered, &entered, 10*time.Minute
				follower.ProtectCurrentSlot, follower.FreezeReason = true, freeze
				follower.HoldingQueueID, follower.HoldingQueueTime, follower.ArrivalQueueTime, follower.HoldingTransit = "HOLD-B", &following, &following, test.transit
				if test.nonadjacent {
					follower.CurrentSlot.Time = start.Add(29 * time.Minute)
					follower.CurrentSlot.Sequence = 4
				}
				if freeze == aman.FreezeManual {
					follower.CapturedSlot = follower.CurrentSlot
				}
				input := sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20)}, Flights: []sequence.Flight{incoming, held, follower}}
				if test.nonadjacent {
					unrelated := queueFlight("UNRELATED", "A", start.Add(10*time.Minute), "M", 3, start.Add(26*time.Minute))
					unrelated.ProtectCurrentSlot = true
					input.Flights = append(input.Flights, unrelated)
				}
				result, err := sequence.Generate(input)
				require.NoError(t, err)
				require.False(t, result.HasConflicts())
				wantOrder := []aman.Callsign{"INBOUND", "HELD"}
				if test.swap {
					wantOrder = []aman.Callsign{"HELD", "INBOUND"}
				} else {
					require.Empty(t, result.Movements)
				}
				if test.nonadjacent {
					wantOrder = append(wantOrder, "UNRELATED")
				}
				require.Equal(t, append(wantOrder, "FOLLOWER"), entryIDs(result))
				require.Equal(t, follower.CurrentSlot.Time, entryFor(t, result, follower.Callsign).Time)
				incomingRelease := entryFor(t, result, incoming.Callsign).Time.Add(-incoming.HoldingTransit)
				followerRelease := entryFor(t, result, follower.Callsign).Time.Add(-follower.HoldingTransit)
				require.GreaterOrEqual(t, followerRelease.Sub(incomingRelease), time.Minute)
				slices.Reverse(input.Flights)
				replayed, err := sequence.Generate(input)
				require.NoError(t, err)
				require.Equal(t, result, replayed)
			})
		}
	}
}

func TestOrdinaryAllocationDoesNotFillHoldingGapWithInboundTraffic(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	policy.AllowCrossFeederOvertake = true
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	entered, arriving := start.Add(-time.Minute), start.Add(5*time.Minute)
	lead := queueFlight("LEAD", "A", start.Add(12*time.Minute), "M", 1, start.Add(12*time.Minute))
	held := queueFlight("HELD", "A", start.Add(60*time.Minute), "M", 2, start.Add(60*time.Minute))
	for _, f := range []*sequence.Flight{&lead, &held} {
		f.ProtectCurrentSlot, f.STARFamily, f.HoldingQueueID = true, "MONAK", "HOLD-A"
		f.HoldingQueueTime, f.ActiveHoldingSince = &entered, &entered
	}
	incoming := flight("AUA460", "A", start.Add(20*time.Minute), "M")
	incoming.STARFamily, incoming.HoldingQueueID, incoming.ArrivalQueueTime = "TESPI", "HOLD-B", &arriving
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, held, incoming}})
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, start.Add(60*time.Minute+90*time.Second), entryFor(t, result, incoming.Callsign).Time)
}

func TestInboundCannotUseGapToBypassRebuiltHoldingReservations(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	policy.AllowCrossFeederOvertake = true
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	entered, arriving := start.Add(-time.Minute), start.Add(5*time.Minute)
	lead := queueFlight("LEAD", "A", start.Add(12*time.Minute), "M", 1, start.Add(12*time.Minute))
	held := queueFlight("HELD", "A", start.Add(60*time.Minute), "M", 2, start.Add(60*time.Minute))
	for rank, f := range []*sequence.Flight{&lead, &held} {
		f.ProtectCurrentSlot, f.STARFamily, f.HoldingQueueID = true, "MONAK", "HOLD-A"
		f.HoldingQueueTime, f.ActiveHoldingSince = &entered, &entered
		value := rank + 1
		f.ReleaseRank = &value
	}
	incoming := queueFlight("AUA460", "A", start.Add(20*time.Minute), "M", 3, start.Add(60*time.Minute+90*time.Second))
	incoming.ProtectCurrentSlot, incoming.HoldingPriorityExchange = true, true
	incoming.STARFamily, incoming.HoldingQueueID, incoming.ArrivalQueueTime = "TESPI", "HOLD-B", &arriving
	incoming.PromotionNotBefore = &incoming.OperationalTETA
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, incoming, held}}
	bindQueueRevision(&input)
	result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Empty(t, promotions)
	require.Equal(t, incoming.CurrentSlot.Time, entryFor(t, result, incoming.Callsign).Time)
	require.Equal(t, held.CurrentSlot.Time, entryFor(t, result, held.Callsign).Time)
	require.Equal(t, lead.CurrentSlot.Time, entryFor(t, result, lead.Callsign).Time)
}
