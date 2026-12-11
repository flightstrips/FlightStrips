package sequence_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestAutomaticOrderReducesSameSTARDelay(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 30)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	flights := []sequence.Flight{
		flight("KLM25J", "A", start, "M"),
		flight("AFR89SR", "A", start.Add(time.Minute), "M"),
		flight("SAS367", "A", start.Add(2*time.Minute), "M"),
	}
	flights[0].STARFamily, flights[1].STARFamily, flights[2].STARFamily = "MONAK", "MONAK", "TUDLO"
	// Ordinary STAR predictions identify a holding fix without joining a hold.
	for i := range flights {
		flights[i].HoldingQueueID = flights[i].STARFamily
		flights[i].ArrivalQueueTime = &flights[i].OperationalTETA
	}
	// Three delayed arrivals contribute to the same predicted bank without
	// joining the local ordering comparison.
	for i := range flights {
		flights[i].DemandArrivalAt = &start
	}
	for _, id := range []aman.Callsign{"LATE1", "LATE2", "LATE3"} {
		f := flight(string(id), "A", start.Add(time.Hour), "M")
		f.DemandArrivalAt = &start
		flights = append(flights, f)
	}
	input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: flights}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"KLM25J", "SAS367", "AFR89SR"}, entryIDs(result)[:3])
	require.Equal(t, []time.Time{start, start.Add(2 * time.Minute), start.Add(4 * time.Minute)}, entryTimes(result)[:3])
	// The original order landed at 0, 4 and 6 minutes (seven minutes of delay).
	require.Equal(t, 3*time.Minute, totalDelay(sequence.Result{Entries: result.Entries[:3]}))
	slices.Reverse(input.Flights)
	replayed, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, result, replayed)
}

func TestAutomaticOrderInterleavesAcrossTwoMovableArrivals(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	policy.AllowCrossFeederOvertake = true
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 1, MinimumEmptySlots: 1}
	ready := start.Add(100 * time.Second)
	flights := []sequence.Flight{
		flight("FIRST", "A", start, "M"),
		flight("SECOND", "A", start, "M"),
		flight("THIRD", "A", start, "M"),
		flight("OTHER", "A", ready, "M"),
	}
	for i, family := range []string{"MONAK", "MONAK", "MONAK", "TIDVU"} {
		flights[i].STARFamily, flights[i].SelectedSTARFamily = family, family
		flights[i].DemandArrivalAt = &start
	}
	flights[3].SlotNotBefore, flights[3].PromotionNotBefore = &ready, &ready
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: flights}
	result, _, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.True(t, result.CanCommit())
	require.Equal(t, []aman.Callsign{"FIRST", "OTHER", "SECOND", "THIRD"}, entryIDs(result))
	require.Equal(t, []time.Time{start, ready, ready.Add(90 * time.Second), ready.Add(270 * time.Second)}, entryTimes(result))
	slices.Reverse(input.Flights)
	replayed, _, err := sequence.GenerateWithVacancyPromotions(input, nil, start)
	require.NoError(t, err)
	require.Equal(t, result, replayed)
}

func TestAutomaticOrderKeepsEqualCostAndManualOrders(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 30)
	flights := []sequence.Flight{flight("FIRST", "A", start, "M"), flight("SECOND", "A", start, "M")}
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: flights})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"FIRST", "SECOND"}, entryIDs(result))

	policy = continuousCPHPolicy(start)
	flights[0].WakeCategory = "H"
	for i := range flights {
		order := i + 1
		flights[i].ManualOrder = &order
	}
	result, err = sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: flights})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"FIRST", "SECOND"}, entryIDs(result))
	require.Equal(t, start.Add(2*time.Minute), result.Entries[1].Time)
}

func TestStableSameSTARSlotExchange(t *testing.T) {
	start := testTime()
	for _, test := range []string{"same STAR", "missing progress", "different STAR", "unknown STAR", "manual", "holding", "frozen", "physical bound", "wake boundary"} {
		t.Run(test, func(t *testing.T) {
			policy := continuousCPHPolicy(start)
			first := queueFlight("FIRST", "A", start.Add(90*time.Second), "M", 1, start)
			second := queueFlight("SECOND", "A", start, "M", 2, start.Add(90*time.Second))
			first.ProtectCurrentSlot, second.ProtectCurrentSlot = true, true
			first.SelectedSTARFamily, second.SelectedSTARFamily = "MONAK", "MONAK"
			firstETA := start.Add(time.Minute)
			first.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &firstETA, TerminalDigest: "terminal"}
			second.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &start, TerminalDigest: "terminal"}
			switch test {
			case "missing progress":
				second.STARProgress = nil
			case "different STAR":
				second.SelectedSTARFamily = "TUDLO"
			case "unknown STAR":
				second.SelectedSTARFamily = ""
			case "manual":
				order := 1
				first.ManualOrder = &order
			case "holding":
				first.HoldingSlotProtected = true
			case "frozen":
				first.FreezeReason = aman.FreezeTMA
				first.CapturedSlot = cloneQueueSlot(first.CurrentSlot)
			case "physical bound":
				bound := start.Add(time.Minute)
				second.PromotionNotBefore = &bound
			case "wake boundary":
				second.WakeCategory = "H"
			}
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{first, second}})
			require.NoError(t, err)
			if test == "same STAR" {
				require.Contains(t, result.Operations, sequence.Operation{Callsign: "SECOND", Kind: "star_exchange"})
				require.Contains(t, result.Operations, sequence.Operation{Callsign: "FIRST", Kind: "star_exchange"})
				require.Equal(t, []aman.Callsign{"SECOND", "FIRST"}, entryIDs(result))
				require.Zero(t, totalDelay(result))
				require.Len(t, result.Movements, 2)
				// Committing the exchanged slots must produce the same order on
				// the next calculation, without another exchange or movement.
				first.CurrentSlot.Time, first.CurrentSlot.Sequence = result.Entries[1].Time, 2
				second.CurrentSlot.Time, second.CurrentSlot.Sequence = result.Entries[0].Time, 1
				repeated, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{first, second}})
				require.NoError(t, err)
				require.Equal(t, result.Entries, repeated.Entries)
				require.Empty(t, repeated.Movements)
			} else {
				require.Equal(t, []aman.Callsign{"FIRST", "SECOND"}, entryIDs(result))
			}
			require.Equal(t, []time.Time{start, start.Add(90 * time.Second)}, entryTimes(result))
		})
	}
}

func TestStableSTARSlotExchangeAcrossInterveningTraffic(t *testing.T) {
	start := testTime()
	for _, scenario := range []string{
		"other STARs", "movable other STAR", "frozen other STAR", "proven same-STAR crossing",
		"unknown same-STAR order", "controller order", "holding priority",
		"wake after earlier slot", "wake before later slot", "protected spacing across movable traffic",
	} {
		t.Run(scenario, func(t *testing.T) {
			times := []time.Time{start, start.Add(90 * time.Second), start.Add(3 * time.Minute), start.Add(270 * time.Second)}
			input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{
				queueFlight("BACK", "A", times[3], "M", 1, times[0]),
				queueFlight("MIDDLE", "A", times[1], "M", 2, times[1]),
				queueFlight("OTHER", "A", times[2], "M", 3, times[2]),
				queueFlight("FRONT", "A", times[0], "M", 4, times[3]),
			}}
			back, middle, other, front := &input.Flights[0], &input.Flights[1], &input.Flights[2], &input.Flights[3]
			for i := range input.Flights {
				input.Flights[i].ProtectCurrentSlot = true
			}
			back.SelectedSTARFamily, middle.SelectedSTARFamily, other.SelectedSTARFamily, front.SelectedSTARFamily = "MONAK", "TUDLO", "ERNOV", "MONAK"
			back.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &times[3], TerminalDigest: "terminal"}
			front.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &times[0], TerminalDigest: "terminal"}
			switch scenario {
			case "movable other STAR":
				middle.State, middle.ProtectCurrentSlot = aman.StateUnstable, false
			case "frozen other STAR", "proven same-STAR crossing":
				middle.FreezeReason = aman.FreezeTMA
				middle.CapturedSlot = cloneQueueSlot(middle.CurrentSlot)
				if scenario == "proven same-STAR crossing" {
					middle.SelectedSTARFamily = "MONAK"
					middle.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &times[1], TerminalDigest: "terminal"}
				}
			case "unknown same-STAR order":
				middle.SelectedSTARFamily = "MONAK"
			case "controller order":
				middle.ManualPosition = &aman.ManualSequencePosition{AfterCallsign: back.Callsign}
			case "holding priority":
				middle.HoldingQueueID, middle.ActiveHoldingSince = "TUDLO", &start
				front.HoldingQueueID, front.ArrivalQueueTime = "MONAK", &times[1]
			case "wake after earlier slot":
				front.WakeCategory = "H"
			case "wake before later slot":
				back.WakeCategory = "L"
			case "protected spacing across movable traffic":
				middle.State, middle.ProtectCurrentSlot = aman.StateUnstable, false
				other.State, other.ProtectCurrentSlot = aman.StateUnstable, false
				back.WakeCategory, front.WakeCategory = "L", "H"
				for i := range input.Policies[0].SeparationRules {
					rule := &input.Policies[0].SeparationRules[i]
					switch {
					case rule.Leading == "H" && rule.Trailing == "L":
						rule.Minimum = 5 * time.Minute
					case rule.Leading == "H" && rule.Trailing == "M", rule.Leading == "M" && rule.Trailing == "L":
						rule.Minimum = 90 * time.Second
					}
				}
			}
			result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, times[3])
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Empty(t, promotions)
			require.Equal(t, times, entryTimes(result))
			switch scenario {
			case "other STARs", "movable other STAR", "frozen other STAR", "proven same-STAR crossing":
				require.Equal(t, []aman.Callsign{"FRONT", "MIDDLE", "OTHER", "BACK"}, entryIDs(result))
				require.ElementsMatch(t, []sequence.Operation{{Callsign: "FRONT", Kind: "star_exchange"}, {Callsign: "BACK", Kind: "star_exchange"}}, result.Operations)
				require.Len(t, result.Movements, 2)
				repeated, err := sequence.Generate(commitManualCandidate(input, result))
				require.NoError(t, err)
				require.Equal(t, result.Entries, repeated.Entries)
				require.Empty(t, repeated.Movements)
			default:
				require.Equal(t, []aman.Callsign{"BACK", "MIDDLE", "OTHER", "FRONT"}, entryIDs(result))
				require.Empty(t, result.Movements)
			}
		})
	}
}

func TestStableSTARExchangeAdvancesAcrossMultipleSlots(t *testing.T) {
	start := testTime()
	want := []aman.Callsign{"A", "B", "C", "D", "E", "F"}
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(start)}}
	var times []time.Time
	for i, id := range []aman.Callsign{"B", "C", "D", "E", "F", "A"} {
		slot := start.Add(time.Duration(i) * 90 * time.Second)
		times = append(times, slot)
		flight := queueFlight(id, "A", start, "M", i+1, slot)
		flight.SelectedSTARFamily, flight.ProtectCurrentSlot = "MONAK", true
		feederETA := start.Add(time.Duration(slices.Index(want, id)) * time.Minute)
		flight.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &feederETA, TerminalDigest: "terminal"}
		input.Flights = append(input.Flights, flight)
	}

	assertOrder := func(t *testing.T, result sequence.Result, err error) {
		t.Helper()
		require.NoError(t, err)
		require.False(t, result.HasConflicts())
		require.Equal(t, want, entryIDs(result))
		require.Equal(t, times, entryTimes(result))
		require.Len(t, result.Movements, 6)

		committed := input
		committed.Flights = slices.Clone(input.Flights)
		repeated, err := sequence.Generate(commitManualCandidate(committed, result))
		require.NoError(t, err)
		require.Equal(t, result.Entries, repeated.Entries)
		require.Empty(t, repeated.Movements)
	}
	t.Run("sequence generation", func(t *testing.T) {
		result, err := sequence.Generate(input)
		assertOrder(t, result, err)
	})
	t.Run("vacancy promotion", func(t *testing.T) {
		result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, times[len(times)-1])
		assertOrder(t, result, err)
		require.Empty(t, promotions)
	})
}

func TestStableSTARExchangeChecksSeparationFromEarlierHold(t *testing.T) {
	start := testTime()
	for _, gap := range []time.Duration{3 * time.Minute, 4 * time.Minute} {
		t.Run(gap.String(), func(t *testing.T) {
			policy := continuousCPHPolicy(start)
			for i := range policy.SeparationRules {
				rule := &policy.SeparationRules[i]
				rule.Minimum = 90 * time.Second
				if rule.Leading == "H" && rule.Trailing == "L" {
					rule.Minimum = gap
				}
			}
			input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
				queueFlight("HELD", "A", start, "H", 1, start),
				queueFlight("BEFORE", "A", start, "M", 2, start.Add(90*time.Second)),
				queueFlight("BACK", "A", start, "M", 3, start.Add(180*time.Second)),
				queueFlight("BETWEEN", "A", start, "M", 4, start.Add(270*time.Second)),
				queueFlight("FRONT", "A", start, "L", 5, start.Add(360*time.Second)),
			}}
			for i := range input.Flights {
				input.Flights[i].ProtectCurrentSlot = true
			}
			held, back, front := &input.Flights[0], &input.Flights[2], &input.Flights[4]
			held.HoldingQueueID, held.ActiveHoldingSince = "ERNOV", &start
			back.SelectedSTARFamily, front.SelectedSTARFamily = "MONAK", "MONAK"
			later := start.Add(time.Minute)
			front.HoldingQueueID, front.ArrivalQueueTime = "MONAK", &later
			back.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &later, TerminalDigest: "terminal"}
			front.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &start, TerminalDigest: "terminal"}

			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			if gap == 3*time.Minute {
				require.Equal(t, []aman.Callsign{"HELD", "BEFORE", "FRONT", "BETWEEN", "BACK"}, entryIDs(result))
			} else {
				require.Equal(t, []aman.Callsign{"HELD", "BEFORE", "BACK", "BETWEEN", "FRONT"}, entryIDs(result))
				require.Empty(t, result.Movements)
			}
		})
	}
}

func TestStableSTARExchangePreservesIndependentHoldingGap(t *testing.T) {
	start := testTime()
	for _, scenario := range []struct {
		name          string
		heavyToLight  time.Duration
		mediumToLight time.Duration
		wantSwap      bool
	}{
		{"exception lost", 180 * time.Second, 90 * time.Second, false},
		{"exception retained", 180 * time.Second, 120 * time.Second, true},
		{"hold could already use the gap", 90 * time.Second, 90 * time.Second, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			policy := continuousCPHPolicy(start)
			policy.AllowCrossFeederOvertake = true
			for i := range policy.SeparationRules {
				rule := &policy.SeparationRules[i]
				rule.Minimum = 90 * time.Second
				if rule.Trailing == "L" {
					switch rule.Leading {
					case "H":
						rule.Minimum = scenario.heavyToLight
					case "M":
						rule.Minimum = scenario.mediumToLight
					}
				}
			}
			input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
				queueFlight("BACK", "A", start, "H", 1, start),
				queueFlight("OTHER-HOLD", "A", start, "M", 2, start.Add(90*time.Second)),
				queueFlight("BETWEEN", "A", start, "M", 3, start.Add(180*time.Second)),
				queueFlight("FRONT", "A", start, "M", 4, start.Add(270*time.Second)),
				queueFlight("HELD", "A", start, "L", 5, start.Add(450*time.Second)),
			}}
			for i := range input.Flights {
				input.Flights[i].ProtectCurrentSlot = true
			}
			back, otherHold, front, held := &input.Flights[0], &input.Flights[1], &input.Flights[3], &input.Flights[4]
			later := start.Add(time.Minute)
			back.SelectedSTARFamily, front.SelectedSTARFamily = "MONAK", "MONAK"
			back.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &later, TerminalDigest: "terminal"}
			front.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &start, TerminalDigest: "terminal"}
			held.STARFamily, held.HoldingQueueID, held.ActiveHoldingSince = "ERNOV", "ERNOV", &start
			otherHold.STARFamily, otherHold.HoldingQueueID = "TUDLO", "TUDLO"
			otherHold.ActiveHoldingSince, otherHold.ArrivalQueueTime = &later, &later

			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			want := []aman.Callsign{"BACK", "OTHER-HOLD", "BETWEEN", "FRONT", "HELD"}
			if scenario.wantSwap {
				want[0], want[3] = want[3], want[0]
				require.Len(t, result.Movements, 2)
			} else {
				require.Empty(t, result.Movements)
			}
			require.Equal(t, want, entryIDs(result))
		})
	}
}

func TestStableSTARExchangeRechecksAfterNeighborChanges(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	for i := range policy.SeparationRules {
		rule := &policy.SeparationRules[i]
		rule.Minimum = 90 * time.Second
		switch {
		case rule.Leading == "H" && rule.Trailing == "L":
			rule.Minimum = 180 * time.Second
		case rule.Leading == "H" && rule.Trailing == "M":
			rule.Minimum = 120 * time.Second
		}
	}
	input := sequence.Input{Policies: []sequence.Policy{policy}}
	want := []aman.Callsign{"A", "B", "C", "D", "E"}
	for i, elapsed := range []time.Duration{0, 90, 210, 390, 570} {
		rank := len(want) - 1 - i
		wake := []sequence.WakeCategory{"M", "L", "H", "L", "M"}
		flight := queueFlight(want[rank], "A", start, wake[rank], i+1, start.Add(elapsed*time.Second))
		flight.SelectedSTARFamily, flight.ProtectCurrentSlot = "MONAK", true
		feederETA := start.Add(time.Duration(rank) * time.Minute)
		flight.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &feederETA, TerminalDigest: "terminal"}
		input.Flights = append(input.Flights, flight)
	}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, want, entryIDs(result))
}

func TestStableSTARExchangeReservesTrialsForLaterAdjacentPair(t *testing.T) {
	start := testTime()
	input := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}}
	appendFlight := func(id aman.Callsign, family string, feederETA time.Time) {
		index := len(input.Flights)
		flight := queueFlight(id, "A", start, "M", index+1, start.Add(time.Duration(index)*90*time.Second))
		flight.SelectedSTARFamily, flight.ProtectCurrentSlot = family, true
		flight.STARProgress = &sequence.STARProgress{Fix: family, ETA: &feederETA, TerminalDigest: "terminal"}
		input.Flights = append(input.Flights, flight)
	}
	const reversed = 17 // 136 inversions requiring interleaved exchanges.
	for i := range reversed {
		appendFlight(aman.Callsign(fmt.Sprintf("MONAK%02d", i)), "MONAK", start.Add(time.Duration(reversed-i)*time.Minute))
		appendFlight(aman.Callsign(fmt.Sprintf("TUDLO%02d", i)), "TUDLO", start.Add(time.Duration(i)*time.Minute))
	}
	appendFlight("BACK", "MONAK", start.Add(20*time.Minute))
	appendFlight("FRONT", "MONAK", start.Add(19*time.Minute))

	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"FRONT", "BACK"}, entryIDs(result)[2*reversed:])
}

func TestBlockedStableSTARExchangesDoNotStarveIndependentCorrections(t *testing.T) {
	start := testTime()
	for _, scenario := range []string{"unreachable wider exchanges", "holding blocks wider exchanges"} {
		t.Run(scenario, func(t *testing.T) {
			input := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}}
			appendFlight := func(id aman.Callsign, family string) *sequence.Flight {
				slot := start.Add(time.Duration(len(input.Flights)) * 90 * time.Second)
				flight := queueFlight(id, "A", slot, "M", len(input.Flights)+1, slot)
				flight.SelectedSTARFamily, flight.ProtectCurrentSlot = family, true
				input.Flights = append(input.Flights, flight)
				return &input.Flights[len(input.Flights)-1]
			}
			const blocked = 17 // More than 128 possible exchanges.
			for i := range blocked {
				flight := appendFlight(aman.Callsign(fmt.Sprintf("BLOCKED%02d", i)), "MONAK")
				feederETA := start.Add(time.Duration(blocked-i) * time.Minute)
				flight.OperationalTETA = start
				flight.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &feederETA, TerminalDigest: "terminal"}
				if scenario == "unreachable wider exchanges" {
					flight.PromotionNotBefore = &flight.CurrentSlot.Time
				} else {
					queueTime := start.Add(time.Minute)
					flight.HoldingQueueID, flight.ArrivalQueueTime = "MONAK", &queueTime
					held := appendFlight(aman.Callsign(fmt.Sprintf("HELD%02d", i)), "ERNOV")
					held.HoldingQueueID, held.ActiveHoldingSince = "ERNOV", &start
				}
			}
			back := appendFlight("BACK", "TUDLO")
			backETA := back.CurrentSlot.Time.Add(time.Minute)
			back.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &backETA, TerminalDigest: "terminal"}
			frontETA := back.CurrentSlot.Time
			appendFlight("BETWEEN", "ERNOV")
			front := appendFlight("FRONT", "TUDLO")
			front.OperationalTETA = frontETA
			front.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &frontETA, TerminalDigest: "terminal"}

			want := make([]aman.Callsign, len(input.Flights))
			for i, flight := range input.Flights {
				want[i] = flight.Callsign
			}
			first := slices.Index(want, aman.Callsign("BACK"))
			want[first], want[len(want)-1] = want[len(want)-1], want[first]
			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, want, entryIDs(result))
			require.Len(t, result.Movements, 2)
		})
	}
}

func TestStableSlotExchangeReportsFinalSpacingConflicts(t *testing.T) {
	start := testTime()
	for _, frozen := range []bool{false, true} {
		t.Run(map[bool]string{false: "exchange resolves conflict", true: "frozen conflict remains"}[frozen], func(t *testing.T) {
			first := queueFlight("FIRST", "A", start.Add(90*time.Second), "M", 1, start)
			second := queueFlight("SECOND", "A", start, "L", 2, start.Add(90*time.Second))
			first.ProtectCurrentSlot, second.ProtectCurrentSlot = true, true
			first.SelectedSTARFamily, second.SelectedSTARFamily = "MONAK", "MONAK"
			firstETA := start.Add(time.Minute)
			first.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &firstETA, TerminalDigest: "terminal"}
			second.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &start, TerminalDigest: "terminal"}
			if frozen {
				first.FreezeReason = aman.FreezeTMA
				first.CapturedSlot = cloneQueueSlot(first.CurrentSlot)
			}
			unknown := flight("UNKNOWN", "A", start.Add(20*time.Minute), "unconfigured")
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{first, second, unknown}})
			require.NoError(t, err)
			require.Equal(t, frozen, result.HasConflicts())
			require.Contains(t, result.Warnings, sequence.Warning{Severity: sequence.SeverityDegraded, Code: sequence.WarningUnknownWakeCategory, RunwayGroupID: "A", Callsign: "UNKNOWN"})
			if frozen {
				require.Equal(t, []aman.Callsign{"FIRST", "SECOND", "UNKNOWN"}, entryIDs(result))
				warning := result.Warnings[0]
				require.Equal(t, sequence.WarningProtectedSpacing, warning.Code)
				require.Equal(t, aman.Callsign("SECOND"), warning.Callsign)
				require.Equal(t, flightIDPointer("FIRST"), warning.RelatedCallsign)
				require.Equal(t, 90*time.Second, warning.Spacing.Actual)
				require.Greater(t, warning.Spacing.Wake, warning.Spacing.Actual)
			} else {
				require.Equal(t, []aman.Callsign{"SECOND", "FIRST", "UNKNOWN"}, entryIDs(result))
				require.Len(t, result.Warnings, 1)
			}
		})
	}
}

func TestStableSTAROrderBreaksEqualDelayTies(t *testing.T) {
	start := testTime()
	flights := []sequence.Flight{
		queueFlight("BACK", "A", start.Add(2*time.Minute), "M", 1, start.Add(10*time.Minute)),
		queueFlight("MIDDLE", "A", start.Add(time.Minute), "M", 2, start.Add(12*time.Minute)),
		queueFlight("FRONT", "A", start, "M", 3, start.Add(14*time.Minute)),
	}
	for i := range flights {
		f := &flights[i]
		f.ProtectCurrentSlot = true
		f.SelectedSTARFamily = "MONAK"
		entry := f.OperationalTETA.Add(-time.Minute)
		f.STARProgress = &sequence.STARProgress{Fix: "MONAK-FEEDER", ETA: &entry, TerminalDigest: "terminal"}
	}
	input := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: flights}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, result.HasConflicts())
	require.Equal(t, []aman.Callsign{"FRONT", "MIDDLE", "BACK"}, entryIDs(result))
	require.Equal(t, 33*time.Minute, totalDelay(result), "restore order without increasing total delay")
	for i, entry := range result.Entries {
		require.Equal(t, time.Duration(10+i)*time.Minute, entry.Time.Sub(entry.OperationalTETA))
	}
}

func TestStablePassedSTAROrderUsesMatchingRouteProgress(t *testing.T) {
	start := testTime()
	for _, scenario := range []string{"matching route", "different route", "different terminal", "close progress", "passed versus approaching"} {
		t.Run(scenario, func(t *testing.T) {
			back := queueFlight("BACK", "A", start, "M", 1, start.Add(10*time.Minute))
			front := queueFlight("FRONT", "A", start, "M", 2, start.Add(12*time.Minute))
			for _, f := range []*sequence.Flight{&back, &front} {
				f.ProtectCurrentSlot = true
				f.SelectedSTARFamily = "MONAK"
			}
			back.STARProgress = &sequence.STARProgress{Fix: "FEEDER", Passed: true, DistanceToGoNM: 30, RemainingFixes: []string{"A", "B", "RWY"}, TerminalDigest: "terminal"}
			front.STARProgress = &sequence.STARProgress{Fix: "FEEDER", Passed: true, DistanceToGoNM: 20, RemainingFixes: []string{"B", "RWY"}, TerminalDigest: "terminal"}
			wantSwap := scenario == "matching route" || scenario == "passed versus approaching"
			switch scenario {
			case "different route":
				front.STARProgress.RemainingFixes = []string{"OTHER", "RWY"}
			case "different terminal":
				front.STARProgress.TerminalDigest = "other"
			case "close progress":
				front.STARProgress.DistanceToGoNM = 29.8
			case "passed versus approaching":
				back.STARProgress.Passed = false
				eta := start.Add(5 * time.Minute)
				back.STARProgress.ETA = &eta
			}
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{back, front}})
			require.NoError(t, err)
			if wantSwap {
				require.Equal(t, []aman.Callsign{"FRONT", "BACK"}, entryIDs(result))
			} else {
				require.Equal(t, []aman.Callsign{"BACK", "FRONT"}, entryIDs(result))
			}
		})
	}
}

func TestFlexibleSTAROrderUsesPhysicalEvidence(t *testing.T) {
	start := testTime()
	for _, scenario := range []string{"equal delay", "wake saving would reverse physical order"} {
		t.Run(scenario, func(t *testing.T) {
			first := flight("FIRST", "A", start, "M")
			second := flight("SECOND", "A", start, "M")
			first.SelectedSTARFamily, second.SelectedSTARFamily = "MONAK", "MONAK"
			later := start.Add(time.Minute)
			first.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &later, TerminalDigest: "terminal"}
			second.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &start, TerminalDigest: "terminal"}
			if scenario != "equal delay" {
				first.STARProgress.ETA, second.STARProgress.ETA = &start, &later
				second.WakeCategory = "L"
			}
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{first, second}})
			require.NoError(t, err)
			if scenario == "equal delay" {
				require.Equal(t, []aman.Callsign{"SECOND", "FIRST"}, entryIDs(result))
				require.Equal(t, 90*time.Second, totalDelay(result))
			} else {
				require.Equal(t, []aman.Callsign{"FIRST", "SECOND"}, entryIDs(result))
				require.Equal(t, 3*time.Minute, totalDelay(result))
			}
		})
	}
}

func TestVacancyPromotionsRetainExchangedSTAROrder(t *testing.T) {
	start := testTime()
	for _, scenario := range []string{"both compact", "one compacts", "neither compacts"} {
		t.Run(scenario, func(t *testing.T) {
			back := queueFlight("BACK", "A", start.Add(2*time.Minute), "M", 1, start.Add(10*time.Minute))
			front := queueFlight("FRONT", "A", start, "M", 2, start.Add(12*time.Minute))
			for _, f := range []*sequence.Flight{&back, &front} {
				f.ProtectCurrentSlot = true
				f.SelectedSTARFamily = "MONAK"
				eta := f.OperationalTETA.Add(-time.Minute)
				f.STARProgress = &sequence.STARProgress{Fix: "FEEDER", ETA: &eta, TerminalDigest: "terminal"}
			}
			at := start.Add(-time.Minute)
			wantTimes := []time.Time{start, start.Add(2 * time.Minute)}
			wantPromotions := 2
			if scenario == "one compacts" {
				at = start.Add(10 * time.Minute)
				wantTimes = []time.Time{start.Add(10 * time.Minute), start.Add(690 * time.Second)}
				wantPromotions = 1
			} else if scenario == "neither compacts" {
				at = start.Add(12 * time.Minute)
				wantTimes = []time.Time{start.Add(10 * time.Minute), start.Add(12 * time.Minute)}
				wantPromotions = 0
			}
			input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{back, front}}
			result, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, at)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, []aman.Callsign{"FRONT", "BACK"}, entryIDs(result))
			require.Equal(t, wantTimes, entryTimes(result))
			require.Len(t, promotions, wantPromotions)
			require.Len(t, result.Movements, 2)
			for _, movement := range result.Movements {
				original := back.CurrentSlot
				if movement.Callsign == front.Callsign {
					original = front.CurrentSlot
				}
				require.Equal(t, original.Time, *movement.FromTime)
				require.Equal(t, original.Sequence, *movement.FromSequence)
			}
			for _, promotion := range promotions {
				original := back.CurrentSlot
				if promotion.Callsign == front.Callsign {
					original = front.CurrentSlot
				}
				require.Equal(t, *original, promotion.From)
			}
			require.Equal(t, start.Add(10*time.Minute), back.CurrentSlot.Time, "input reservations must remain unchanged")
			require.Equal(t, start.Add(12*time.Minute), front.CurrentSlot.Time)
		})
	}
}

func totalDelay(result sequence.Result) time.Duration {
	var delay time.Duration
	for _, entry := range result.Entries {
		delay += max(time.Duration(0), entry.Time.Sub(entry.OperationalTETA))
	}
	return delay
}

func TestAutomaticSameSTARReorderNeedsComparablePhysicalEvidence(t *testing.T) {
	start := testTime()
	for _, evidence := range []string{"missing", "one missing", "different fix", "different terminal", "near equal", "ahead", "behind"} {
		t.Run(evidence, func(t *testing.T) {
			first := flight("SAS1778", "A", start, "M")
			second := flight("SAS46R", "A", start.Add(time.Second), "L")
			first.SelectedSTARFamily, second.SelectedSTARFamily = "TESPI", "TESPI"
			later := start.Add(time.Minute)
			first.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &later, TerminalDigest: "terminal"}
			second.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &start, TerminalDigest: "terminal"}
			switch evidence {
			case "missing":
				first.STARProgress = nil
				second.STARProgress = nil
			case "one missing":
				first.STARProgress = nil
			case "different fix":
				second.STARProgress.Fix = "OTHER"
			case "different terminal":
				second.STARProgress.TerminalDigest = "other"
			case "near equal":
				second.STARProgress.ETA = &later
			case "behind":
				first.STARProgress.ETA, second.STARProgress.ETA = &start, &later
			}
			input := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{first, second}}
			got, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, got.HasConflicts())
			want := []aman.Callsign{"SAS1778", "SAS46R"}
			if evidence == "ahead" {
				want = []aman.Callsign{"SAS46R", "SAS1778"}
				require.NotEmpty(t, got.Operations, "proven correction still saves wake delay")
			} else {
				require.Empty(t, got.Operations)
			}
			require.Equal(t, want, entryIDs(got))
			slices.Reverse(input.Flights)
			replayed, err := sequence.Generate(input)
			require.NoError(t, err)
			require.Equal(t, got, replayed)
		})
	}
}

func TestInitialInsertionCannotPassEarlierSameSTARReservationWithoutEvidence(t *testing.T) {
	start := testTime()
	for _, evidence := range []string{"missing", "behind", "ahead", "different STAR", "manual order"} {
		t.Run(evidence, func(t *testing.T) {
			first := queueFlight("SAS1778", "A", start.Add(17*time.Minute), "M", 1, start.Add(23*time.Minute))
			first.ProtectCurrentSlot = true
			second := flight("SAS46R", "A", start.Add(19*time.Minute), "M")
			first.SelectedSTARFamily, second.SelectedSTARFamily = "TESPI", "TESPI"
			switch evidence {
			case "behind", "ahead":
				firstETA, secondETA := start.Add(10*time.Minute), start.Add(12*time.Minute)
				if evidence == "ahead" {
					firstETA, secondETA = secondETA, firstETA
				}
				first.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &firstETA, TerminalDigest: "terminal"}
				second.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &secondETA, TerminalDigest: "terminal"}
			case "different STAR":
				second.SelectedSTARFamily = "MONAK"
			case "manual order":
				firstOrder, secondOrder := 2, 1
				first.ManualOrder, second.ManualOrder = &firstOrder, &secondOrder
			}
			input := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{first, second}}
			got, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, got.HasConflicts())
			if evidence == "missing" || evidence == "behind" {
				require.Equal(t, []aman.Callsign{"SAS1778", "SAS46R"}, entryIDs(got))
			} else {
				require.Equal(t, []aman.Callsign{"SAS46R", "SAS1778"}, entryIDs(got))
			}
			require.Equal(t, first.CurrentSlot.Time, candidateEntry(got, first.Callsign).Time)
			require.Nil(t, second.CurrentSlot)
			slices.Reverse(input.Flights)
			replayed, err := sequence.Generate(input)
			require.NoError(t, err)
			require.Equal(t, got, replayed)
		})
	}
}

func TestUncomparableSameSTARReservationsRetainOrderWhenEstimatesChange(t *testing.T) {
	start := testTime()
	first := queueFlight("FIRST", "A", start.Add(2*time.Minute), "M", 1, start.Add(10*time.Minute))
	second := queueFlight("SECOND", "A", start, "M", 2, start.Add(12*time.Minute))
	for _, f := range []*sequence.Flight{&first, &second} {
		f.State = aman.StateUnstable
		f.SelectedSTARFamily = "TESPI"
	}
	got, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{second, first}})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"FIRST", "SECOND"}, entryIDs(got))
	require.False(t, got.HasConflicts())
}

func TestMixedSTARProgressCannotCycleCommittedMovableOrder(t *testing.T) {
	for _, complete := range []bool{false, true} {
		name := "missing middle progress"
		if complete {
			name = "comparable full crossing"
		}
		t.Run(name, func(t *testing.T) {
			start := testTime()
			flights := []sequence.Flight{
				queueFlight("A", "RWY-A", start, "M", 1, start.Add(10*time.Minute)),
				queueFlight("B", "RWY-A", start, "M", 2, start.Add(12*time.Minute)),
				queueFlight("C", "RWY-A", start, "M", 3, start.Add(14*time.Minute)),
				flight("OTHER-RUNWAY", "RWY-B", start, "M"),
			}
			for i := range flights[:3] {
				f := &flights[i]
				f.State, f.ProtectCurrentSlot, f.SelectedSTARFamily = aman.StateUnstable, false, "TESPI"
				if i != 1 || complete {
					eta := start.Add(time.Duration(3-i) * time.Minute)
					f.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &eta, TerminalDigest: "terminal"}
				}
			}
			want := []aman.Callsign{"A", "B", "C", "OTHER-RUNWAY"}
			if complete {
				want = []aman.Callsign{"C", "B", "A", "OTHER-RUNWAY"}
			}
			var expected sequence.Result
			// Every input permutation must allocate both runways and preserve
			// the unknown middle aircraft's relationships unless all crossings
			// can be justified by comparable physical progress.
			for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
				input := sequence.Input{Policies: []sequence.Policy{simplePolicy("RWY-A", start, 60), simplePolicy("RWY-B", start, 60)},
					Flights: []sequence.Flight{flights[order[0]], flights[3], flights[order[1]], flights[order[2]]}}
				result, err := sequence.Generate(input)
				require.NoError(t, err)
				require.False(t, result.HasConflicts())
				require.Equal(t, want, entryIDs(result))
				require.Equal(t, start, entryFor(t, result, "OTHER-RUNWAY").Time)
				if expected.Entries == nil {
					expected = result
				}
				require.Equal(t, expected, result)
			}
		})
	}
}

func TestSTAROrderDiagnosticsCaptureEvidenceAndOmitUnchangedPairs(t *testing.T) {
	start := testTime()
	back := queueFlight("BACK", "A", start, "M", 1, start.Add(10*time.Minute))
	front := queueFlight("FRONT", "A", start, "M", 2, start.Add(12*time.Minute))
	for _, f := range []*sequence.Flight{&back, &front} {
		f.ProtectCurrentSlot = true
		f.SelectedSTARFamily = "TESPI"
	}
	later := start.Add(time.Minute)
	back.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &later, TerminalDigest: "terminal"}
	front.STARProgress = &sequence.STARProgress{Fix: "ROSBI", ETA: &start, TerminalDigest: "terminal"}
	input := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{front, back}}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	evidence := sequence.STAROrderDiagnostics(input, result)
	require.Len(t, evidence, 1)
	require.True(t, *evidence[0].PreviousOrder)
	require.False(t, evidence[0].CurrentOrder)
	require.True(t, evidence[0].Comparable)
	require.False(t, evidence[0].FirstPrecedes)
	require.Equal(t, back.CurrentSlot, evidence[0].First.CurrentSlot)
	require.NotSame(t, back.CurrentSlot, evidence[0].First.CurrentSlot)
	require.Equal(t, back.STARProgress, evidence[0].First.Progress)
	require.NotSame(t, back.STARProgress.ETA, evidence[0].First.Progress.ETA)
	slices.Reverse(input.Flights)
	require.Equal(t, evidence, sequence.STAROrderDiagnostics(input, result))
	back.CurrentSlot.Time, back.CurrentSlot.Sequence = result.Entries[1].Time, 2
	front.CurrentSlot.Time, front.CurrentSlot.Sequence = result.Entries[0].Time, 1
	require.Empty(t, sequence.STAROrderDiagnostics(input, result))
}
