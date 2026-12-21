package sequence_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestRateGridAndEarlyToleranceBoundaries(t *testing.T) {
	start := testTime()
	tests := []struct {
		name      string
		teta      time.Time
		tolerance time.Duration
		want      time.Time
	}{
		{name: "exact grid slot", teta: start.Add(2 * time.Minute), tolerance: 30 * time.Second, want: start.Add(2 * time.Minute)},
		{name: "exact early tolerance", teta: start.Add(2*time.Minute + 30*time.Second), tolerance: 30 * time.Second, want: start.Add(2 * time.Minute)},
		{name: "one nanosecond outside tolerance", teta: start.Add(2*time.Minute + 30*time.Second + time.Nanosecond), tolerance: 30 * time.Second, want: start.Add(4 * time.Minute)},
		{name: "zero tolerance", teta: start.Add(2*time.Minute + time.Nanosecond), tolerance: 0, want: start.Add(4 * time.Minute)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policy := simplePolicy("A", start, 30)
			policy.EarlyTolerance = test.tolerance
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{flight("F", "A", test.teta, "M")}})
			require.NoError(t, err)
			require.Len(t, result.Entries, 1)
			require.Equal(t, test.want, result.Entries[0].Time)
		})
	}
}

func TestFutureRateTransitionStartsAtExactInstant(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 30)
	policy.Rates = append(policy.Rates, sequence.RatePoint{EffectiveAt: start.Add(5 * time.Minute), ArrivalsPerHour: 60})

	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		flight("BEFORE", "A", start.Add(4*time.Minute), "M"),
		flight("AT_CHANGE", "A", start.Add(4*time.Minute+time.Nanosecond), "M"),
		flight("AFTER_CHANGE", "A", start.Add(5*time.Minute+time.Nanosecond), "M"),
	}})
	require.NoError(t, err)
	require.Equal(t, []time.Time{start.Add(4 * time.Minute), start.Add(5 * time.Minute), start.Add(6 * time.Minute)}, entryTimes(result))
}

func TestDirectionalWTCSpacingChecksBothAdjacentBoundaries(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 3600)
	tests := []struct {
		name     string
		category sequence.WakeCategory
		teta     time.Time
		want     time.Time
	}{
		{name: "leading boundary exact", category: "M", teta: start.Add(3 * time.Minute), want: start.Add(3 * time.Minute)},
		{name: "leading boundary too short", category: "M", teta: start.Add(2 * time.Minute), want: start.Add(3 * time.Minute)},
		{name: "trailing boundary exact", category: "H", teta: start.Add(3 * time.Minute), want: start.Add(3 * time.Minute)},
		{name: "trailing boundary one nanosecond short", category: "H", teta: start.Add(3*time.Minute + time.Nanosecond), want: start.Add(8 * time.Minute)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			leading := protectedFlight("LEAD", "A", start, "H", start, aman.FreezeManual)
			trailing := protectedFlight("TRAIL", "A", start.Add(6*time.Minute), "M", start.Add(6*time.Minute), aman.FreezeManual)
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
				leading, trailing, flight("CANDIDATE", "A", test.teta, test.category),
			}})
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Equal(t, test.want, entryFor(t, result, "CANDIDATE").Time)
		})
	}
}

func TestManualRanksAllowSpacingThroughAnInterleaver(t *testing.T) {
	start := testTime()
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	policy := simplePolicy("A", start, 60)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 4, MinimumEmptySlots: 2}
	b := withOrder(flight("B", "A", at(6), "M"), intPointer(2))
	x := withOrder(flight("X", "A", at(7), "M"), intPointer(3))
	d := withOrder(flight("D", "A", at(4), "M"), intPointer(4))
	b.STARFamily, x.STARFamily, d.STARFamily = "MONAK", "TUDLO", "MONAK"
	d.DemandArrivalAt = &d.OperationalTETA
	c := protectedFlight("C", "A", at(5), "M", at(5), aman.FreezeManual)
	e := withOrder(protectedFlight("E", "A", at(9), "M", at(9), aman.FreezeManual), intPointer(6))

	// B and D need three minutes if adjacent. X separates them, so D
	// can use the only opportunity after X and before E.
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{b, x, d, c, e}})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"C", "B", "X", "D", "E"}, entryIDs(result))
	require.Equal(t, at(8), entryFor(t, result, "D").Time)
}

func TestUnknownCategoryUsesConservativeSpacingAndWarns(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 60)
	// Even a too-small configured unknown fallback is raised to the largest
	// configured known-category rule, never treated as zero spacing.
	policy.UnknownSeparation = time.Minute
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
		protectedFlight("LEAD", "A", start, "H", start, aman.FreezeManual),
		flight("UNKNOWN", "A", start.Add(time.Minute), "not-configured"),
	}})
	require.NoError(t, err)
	require.Equal(t, start.Add(3*time.Minute), entryFor(t, result, "UNKNOWN").Time)
	require.Equal(t, sequence.WakeUnknown, entryFor(t, result, "UNKNOWN").WakeCategory)
	require.Equal(t, []sequence.Warning{{Severity: sequence.SeverityDegraded, Code: sequence.WarningUnknownWakeCategory, RunwayGroupID: "A", Callsign: "UNKNOWN"}}, result.Warnings)
	require.False(t, result.HasConflicts())
}

func TestSameSTARSpacingDoesNotActivateFromSelectedRate(t *testing.T) {
	start := testTime()
	for _, test := range []struct {
		name string
		rate uint32
		want time.Duration
	}{
		{name: "below threshold", rate: 19, want: rateIntervalForTest(19)},
		{name: "at threshold", rate: 20, want: 3 * time.Minute},
		{name: "above threshold", rate: 30, want: 2 * time.Minute},
	} {
		t.Run(test.name, func(t *testing.T) {
			policy := simplePolicy("A", start, test.rate)
			policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
			first := flight("MONAK-1", "A", start, "M")
			first.STARFamily = "monak"
			second := flight("MONAK-2", "A", start, "M")
			second.STARFamily = " MONAK "
			result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{first, second}})
			require.NoError(t, err)
			require.Equal(t, start.Add(test.want), entryFor(t, result, "MONAK-2").Time)
		})
	}
}

func TestSameSTARSpacingAllowsDifferentFamiliesAndCountsWTCGap(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 20)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	monak := flight("MONAK", "A", start, "H")
	monak.STARFamily = "MONAK"
	monak.ActiveHoldingSince = &start
	tudlo := flight("TUDLO", "A", start, "M")
	tudlo.STARFamily = "TUDLO"
	secondMonak := flight("MONAK-2", "A", start, "M")
	secondMonak.STARFamily = "MONAK"

	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{monak, tudlo, secondMonak}})
	require.NoError(t, err)
	require.Equal(t, []time.Time{start, start.Add(3 * time.Minute), start.Add(6 * time.Minute)}, entryTimes(result))

	// WTC spacing longer than the same-STAR requirement is not extended again.
	policy = wtcPolicy("A", start, 60)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	lead := protectedFlight("LEAD", "A", start, "J", start, aman.FreezeManual)
	lead.STARFamily = "MONAK"
	lead.ActiveHoldingSince = &start
	trail := flight("TRAIL", "A", start, "M")
	trail.STARFamily = "MONAK"
	result, err = sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, trail}})
	require.NoError(t, err)
	require.Equal(t, start.Add(3*time.Minute), entryFor(t, result, "TRAIL").Time)
}

func TestSameSTARSpacingWarningsAreDeterministic(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 20)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	lead := protectedFlight("LEAD", "A", start, "M", start, aman.FreezeManual)
	lead.STARFamily = "MONAK"
	lead.ActiveHoldingSince = &start
	trail := protectedFlight("TRAIL", "A", start.Add(3*time.Minute), "M", start.Add(3*time.Minute), aman.FreezeSuperstable)
	trail.STARFamily = "MONAK"
	unknown := flight("UNKNOWN", "A", start.Add(9*time.Minute), "M")

	input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{trail, unknown, lead}}
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.True(t, result.HasConflicts())
	require.Contains(t, result.Warnings, sequence.Warning{Severity: sequence.SeverityConflict, Code: sequence.WarningProtectedSameSTAR, RunwayGroupID: "A", Callsign: "TRAIL", RelatedCallsign: flightIDPointer("LEAD"), STARFamily: "MONAK",
		Spacing: &sequence.SpacingConflictDetails{LeadingAt: start, TrailingAt: start.Add(3 * time.Minute), Actual: 3 * time.Minute, Rate: 3 * time.Minute, SameSTAR: 6 * time.Minute}})
	require.Contains(t, result.Warnings, sequence.Warning{Severity: sequence.SeverityDegraded, Code: sequence.WarningUnknownSTARFamily, RunwayGroupID: "A", Callsign: "UNKNOWN"})

	encoded, err := json.Marshal(input)
	require.NoError(t, err)
	var restored sequence.Input
	require.NoError(t, json.Unmarshal(encoded, &restored))
	replayed, err := sequence.Generate(restored)
	require.NoError(t, err)
	require.Equal(t, result, replayed, "restored sequence input must reproduce warning identity and ordering")
}

func TestStableFlightsRetainCommittedRelativeOrder(t *testing.T) {
	start := testTime()
	policy := simplePolicy("A", start, 60)
	first := withState(flight("FIRST", "A", start.Add(10*time.Minute), "M"), aman.StateStable)
	first.CurrentSlot = &aman.Slot{Time: start, RunwayGroupID: "A", Sequence: 1, Revision: 1, Reason: "rate_wtc"}
	second := withState(flight("SECOND", "A", start, "M"), aman.StateStable)
	second.CurrentSlot = &aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: 1, Reason: "rate_wtc"}

	result, err := sequence.Generate(sequence.Input{Revision: 1, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{second, first}})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"FIRST", "SECOND"}, entryIDs(result))
}

func TestStableSlotProtectionKeepsCommittedTime(t *testing.T) {
	start := testTime()
	stable := withState(flight("STABLE", "A", start.Add(10*time.Minute), "M"), aman.StateStable)
	stable.CurrentSlot = &aman.Slot{Time: start, RunwayGroupID: "A", Sequence: 1, Revision: 1, Reason: "rate_wtc"}
	stable.ProtectCurrentSlot = true
	result, err := sequence.Generate(sequence.Input{Revision: 1, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{stable}})
	require.NoError(t, err)
	require.Equal(t, start, result.Entries[0].Time)
	require.True(t, result.Entries[0].Protected)
	require.Equal(t, sequence.ReasonStable, result.Entries[0].Reason)
}

func TestHoldingStackOrderingRequiresEnabledMatchingEvidence(t *testing.T) {
	start := testTime()
	enabled := sequence.STARFamilyPolicy{STARFamily: "MONAK", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst}
	disabled := sequence.STARFamilyPolicy{STARFamily: "MONAK", HoldingSequencePolicy: navdata.HoldingSequenceDisabled}
	secondEnabled := sequence.STARFamilyPolicy{STARFamily: "TESPI", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst}

	tests := []struct {
		name           string
		familyPolicies []sequence.STARFamilyPolicy
		highFamily     string
		lowFamily      string
		highStack      string
		lowStack       string
		highAltitude   *int
		lowAltitude    *int
		want           []aman.Callsign
	}{
		{
			name: "enabled same family and stack", familyPolicies: []sequence.STARFamilyPolicy{enabled},
			highFamily: "MONAK", lowFamily: "MONAK", highStack: "MONAK-HOLD", lowStack: "MONAK-HOLD",
			highAltitude: intPointer(7000), lowAltitude: intPointer(5000), want: []aman.Callsign{"LOW", "HIGH"},
		},
		{
			name: "disabled policy", familyPolicies: []sequence.STARFamilyPolicy{disabled},
			highFamily: "MONAK", lowFamily: "MONAK", highStack: "MONAK-HOLD", lowStack: "MONAK-HOLD",
			highAltitude: intPointer(7000), lowAltitude: intPointer(5000), want: []aman.Callsign{"HIGH", "LOW"},
		},
		{
			name: "mixed family policies", familyPolicies: []sequence.STARFamilyPolicy{disabled, secondEnabled},
			highFamily: "MONAK", lowFamily: "TESPI", highStack: "SHARED", lowStack: "SHARED",
			highAltitude: intPointer(7000), lowAltitude: intPointer(5000), want: []aman.Callsign{"HIGH", "LOW"},
		},
		{
			name: "different enabled families", familyPolicies: []sequence.STARFamilyPolicy{enabled, secondEnabled},
			highFamily: "MONAK", lowFamily: "TESPI", highStack: "SHARED", lowStack: "SHARED",
			highAltitude: intPointer(7000), lowAltitude: intPointer(5000), want: []aman.Callsign{"HIGH", "LOW"},
		},
		{
			name: "different stacks", familyPolicies: []sequence.STARFamilyPolicy{enabled},
			highFamily: "MONAK", lowFamily: "MONAK", highStack: "STACK-A", lowStack: "STACK-B",
			highAltitude: intPointer(7000), lowAltitude: intPointer(5000), want: []aman.Callsign{"HIGH", "LOW"},
		},
		{
			name: "unconfirmed empty stack", familyPolicies: []sequence.STARFamilyPolicy{enabled},
			highFamily: "MONAK", lowFamily: "MONAK",
			highAltitude: intPointer(7000), lowAltitude: intPointer(5000), want: []aman.Callsign{"HIGH", "LOW"},
		},
		{
			name: "equal altitude", familyPolicies: []sequence.STARFamilyPolicy{enabled},
			highFamily: "MONAK", lowFamily: "MONAK", highStack: "MONAK-HOLD", lowStack: "MONAK-HOLD",
			highAltitude: intPointer(5000), lowAltitude: intPointer(5000), want: []aman.Callsign{"HIGH", "LOW"},
		},
		{
			name: "missing altitude", familyPolicies: []sequence.STARFamilyPolicy{enabled},
			highFamily: "MONAK", lowFamily: "MONAK", highStack: "MONAK-HOLD", lowStack: "MONAK-HOLD",
			highAltitude: intPointer(7000), want: []aman.Callsign{"HIGH", "LOW"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			high := holdingFlight("HIGH", start, test.highFamily, test.highStack, test.highAltitude)
			low := holdingFlight("LOW", start, test.lowFamily, test.lowStack, test.lowAltitude)
			result, err := sequence.Generate(sequence.Input{
				Policies: []sequence.Policy{simplePolicy("A", start, 60)}, STARFamilyPolicies: test.familyPolicies,
				Flights: []sequence.Flight{low, high},
			})
			require.NoError(t, err)
			require.Equal(t, test.want, entryIDs(result))
		})
	}
}

func TestHoldingStackOrderingRespectsManualStableAndFreezePrecedence(t *testing.T) {
	start := testTime()
	policy := []sequence.STARFamilyPolicy{{STARFamily: "MONAK", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst}}
	generate := func(t *testing.T, flights ...sequence.Flight) sequence.Result {
		t.Helper()
		result, err := sequence.Generate(sequence.Input{
			Revision: 1, Policies: []sequence.Policy{simplePolicy("A", start, 60)},
			STARFamilyPolicies: policy, Flights: flights,
		})
		require.NoError(t, err)
		return result
	}

	t.Run("manual order", func(t *testing.T) {
		high := holdingFlight("HIGH", start, "MONAK", "MONAK-HOLD", intPointer(7000))
		low := holdingFlight("LOW", start, "MONAK", "MONAK-HOLD", intPointer(5000))
		high.ManualOrder, low.ManualOrder = intPointer(1), intPointer(2)
		require.Equal(t, []aman.Callsign{"HIGH", "LOW"}, entryIDs(generate(t, low, high)))
	})

	t.Run("stable relative order", func(t *testing.T) {
		high := holdingFlight("HIGH", start, "MONAK", "MONAK-HOLD", intPointer(7000))
		low := holdingFlight("LOW", start, "MONAK", "MONAK-HOLD", intPointer(5000))
		high.State, low.State = aman.StateStable, aman.StateStable
		high.CurrentSlot = &aman.Slot{Time: start, RunwayGroupID: "A", Sequence: 1, Revision: 1, Reason: "rate_wtc"}
		low.CurrentSlot = &aman.Slot{Time: start.Add(time.Minute), RunwayGroupID: "A", Sequence: 2, Revision: 1, Reason: "rate_wtc"}
		require.Equal(t, []aman.Callsign{"HIGH", "LOW"}, entryIDs(generate(t, low, high)))
	})

	t.Run("stable slot protection", func(t *testing.T) {
		high := holdingFlight("HIGH", start, "MONAK", "MONAK-HOLD", intPointer(7000))
		high.State, high.ProtectCurrentSlot = aman.StateStable, true
		high.CurrentSlot = &aman.Slot{Time: start, RunwayGroupID: "A", Sequence: 1, Revision: 1, Reason: "rate_wtc"}
		low := holdingFlight("LOW", start, "MONAK", "MONAK-HOLD", intPointer(5000))
		require.Equal(t, []aman.Callsign{"HIGH", "LOW"}, entryIDs(generate(t, low, high)))
	})

	for _, freeze := range []aman.FreezeReason{aman.FreezeSuperstable, aman.FreezeManual, aman.FreezeTMA} {
		t.Run(string(freeze)+" freeze", func(t *testing.T) {
			high := holdingFlight("HIGH", start, "MONAK", "MONAK-HOLD", intPointer(7000))
			high.FreezeReason = freeze
			high.CapturedSlot = &aman.Slot{Time: start, RunwayGroupID: "A", Sequence: 1, Revision: 1, Reason: "captured"}
			low := holdingFlight("LOW", start, "MONAK", "MONAK-HOLD", intPointer(5000))
			require.Equal(t, []aman.Callsign{"HIGH", "LOW"}, entryIDs(generate(t, low, high)))
		})
	}

	t.Run("protected conflict remains visible", func(t *testing.T) {
		high := holdingFlight("HIGH", start, "MONAK", "MONAK-HOLD", intPointer(7000))
		low := holdingFlight("LOW", start, "MONAK", "MONAK-HOLD", intPointer(5000))
		high.FreezeReason, low.FreezeReason = aman.FreezeManual, aman.FreezeSuperstable
		high.CapturedSlot = &aman.Slot{Time: start, RunwayGroupID: "A", Sequence: 1, Revision: 1, Reason: "captured"}
		low.CapturedSlot = &aman.Slot{Time: start.Add(30 * time.Second), RunwayGroupID: "A", Sequence: 2, Revision: 1, Reason: "captured"}
		result := generate(t, low, high)
		require.Equal(t, []aman.Callsign{"HIGH", "LOW"}, entryIDs(result))
		require.Equal(t, []time.Time{start, start.Add(30 * time.Second)}, entryTimes(result))
		require.True(t, result.HasConflicts())
		require.Equal(t, sequence.WarningProtectedSpacing, result.Warnings[0].Code)
	})
}

func TestNewHoldEntrantCannotReceiveEarlierReleaseThanOlderTraffic(t *testing.T) {
	start := testTime()
	olderEntry, newerEntry := start.Add(-10*time.Minute), start.Add(-5*time.Minute)
	older := holdingFlight("OLDER", start, "MONAK", "MONAK-HOLD", nil)
	older.HoldingQueueID = "MONAK-HOLD"
	older.HoldingQueueTime, older.HoldingTransit = &olderEntry, 10*time.Minute
	older.FreezeReason = aman.FreezeManual
	older.CapturedSlot = &aman.Slot{Time: start.Add(20 * time.Minute), RunwayGroupID: "A", Sequence: 1, Reason: "captured"}
	newer := holdingFlight("NEWER", start.Add(12*time.Minute), "MONAK", "MONAK-HOLD", nil)
	newer.HoldingQueueID = "MONAK-HOLD"
	newer.HoldingStackID = "" // still approaching the hold
	newer.HoldingQueueTime, newer.HoldingTransit = &newerEntry, 17*time.Minute
	input := sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20)}, Flights: []sequence.Flight{newer, older}}

	result, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, start.Add(30*time.Minute), entryFor(t, result, "NEWER").Time)
	require.GreaterOrEqual(t,
		entryFor(t, result, "NEWER").Time.Add(-newer.HoldingTransit).Sub(older.CapturedSlot.Time.Add(-older.HoldingTransit)),
		time.Minute,
	)
	input.Flights = []sequence.Flight{older, newer}
	repeated, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, result, repeated)
}

func TestHoldingQueueDoesNotReorderUnrelatedHolds(t *testing.T) {
	start := testTime()
	earlierHoldEntry, laterHoldEntry := start.Add(5*time.Minute), start.Add(10*time.Minute)
	a := holdingFlight("A", start.Add(21*time.Minute), "MONAK", "HOLD-A", nil)
	a.HoldingQueueID, a.HoldingQueueTime = "HOLD-A", &earlierHoldEntry
	a.HoldingTransit = 16 * time.Minute
	b := holdingFlight("B", start.Add(20*time.Minute), "MONAK", "HOLD-B", nil)
	b.HoldingQueueID, b.HoldingQueueTime = "HOLD-B", &laterHoldEntry
	b.HoldingTransit = 10 * time.Minute

	result, err := sequence.Generate(sequence.Input{
		Policies: []sequence.Policy{simplePolicy("A", start, 20)},
		Flights:  []sequence.Flight{a, b},
	})
	require.NoError(t, err)
	require.Equal(t, start.Add(21*time.Minute), entryFor(t, result, "B").Time)
	require.Equal(t, start.Add(24*time.Minute), entryFor(t, result, "A").Time)
}

func TestOccupiedHoldReservesPriorityAcrossSTARsOnlyOnItsRunway(t *testing.T) {
	start := testTime()
	entered, incomingEntry := start.Add(-time.Minute), start.Add(5*time.Minute)
	older := holdingFlight("HOLDING", start.Add(21*time.Minute), "MONAK", "HOLD-A", nil)
	older.HoldingQueueID, older.ActiveHoldingSince, older.ArrivalQueueTime = "HOLD-A", &entered, &entered
	incoming := holdingFlight("INCOMING", start.Add(20*time.Minute), "TESPI", "HOLD-B", nil)
	incoming.HoldingQueueID, incoming.ArrivalQueueTime = "HOLD-B", &incomingEntry
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20)}, Flights: []sequence.Flight{incoming, older}})
	require.NoError(t, err)
	require.Equal(t, start.Add(21*time.Minute), entryFor(t, result, "HOLDING").Time)
	require.Equal(t, start.Add(24*time.Minute), entryFor(t, result, "INCOMING").Time)
	incoming.RunwayGroupID = "B"
	result, err = sequence.Generate(sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20), simplePolicy("B", start, 20)}, Flights: []sequence.Flight{incoming, older}})
	require.NoError(t, err)
	require.Equal(t, start.Add(21*time.Minute), entryFor(t, result, "INCOMING").Time, "another runway does not inherit the holding reservation")
}

func rateIntervalForTest(rate uint32) time.Duration {
	return time.Duration((uint64(time.Hour) + uint64(rate) - 1) / uint64(rate))
}

func flightIDPointer(value aman.Callsign) *aman.Callsign { return &value }

func TestProtectedConstraintsArePreservedOrReportedAsConflicts(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 30)

	t.Run("off-grid captured slot is preserved", func(t *testing.T) {
		captured := start.Add(90 * time.Second)
		result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
			protectedFlight("FROZEN", "A", start.Add(time.Minute), "M", captured, aman.FreezeSuperstable),
		}})
		require.NoError(t, err)
		require.False(t, result.HasConflicts())
		require.Equal(t, captured, result.Entries[0].Time)
		require.Equal(t, sequence.ReasonFreezeSuperstable, result.Entries[0].Reason)
	})

	t.Run("missing captured slot is an explicit conflict", func(t *testing.T) {
		missing := flight("MISSING", "A", start.Add(time.Minute), "M")
		missing.FreezeReason = aman.FreezeManual
		result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{missing}})
		require.NoError(t, err)
		require.Empty(t, result.Entries)
		require.True(t, result.HasConflicts())
		require.Equal(t, sequence.WarningProtectedSlotMissing, result.Warnings[0].Code)
	})

	t.Run("conflicting captured slots remain unchanged", func(t *testing.T) {
		result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
			protectedFlight("LEAD", "A", start, "H", start, aman.FreezeManual),
			protectedFlight("TRAIL", "A", start.Add(2*time.Minute), "M", start.Add(2*time.Minute), aman.FreezeSuperstable),
		}})
		require.NoError(t, err)
		require.Equal(t, []time.Time{start, start.Add(2 * time.Minute)}, entryTimes(result))
		require.True(t, result.HasConflicts())
		require.Equal(t, sequence.WarningProtectedSpacing, result.Warnings[0].Code)
		require.Equal(t, aman.Callsign("LEAD"), *result.Warnings[0].RelatedCallsign)
	})
}

func TestRunwayGroupsRemainIsolated(t *testing.T) {
	start := testTime()
	policyA := simplePolicy("A", start, 60)
	policyB := simplePolicy("B", start, 30)
	policyA.EarlyTolerance = 30 * time.Second
	policyB.EarlyTolerance = 30 * time.Second
	first := 1
	result, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policyB, policyA}, Flights: []sequence.Flight{
		withOrder(flight("A2", "A", start.Add(30*time.Second), "M"), &first),
		flight("B1", "B", start.Add(30*time.Second), "M"),
		flight("A1", "A", start.Add(30*time.Second), "M"),
	}})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"A2", "A1", "B1"}, entryIDs(result))
	require.Equal(t, []time.Time{start, start.Add(time.Minute), start}, entryTimes(result))
	require.Equal(t, []aman.RunwayGroupID{"A", "A", "B"}, entryGroups(result))
}

func TestTieBreakersAndReplayAreDeterministic(t *testing.T) {
	start := testTime()
	baselineEarly, baselineLate := start.Add(-2*time.Hour), start.Add(-time.Hour)
	manualOrder := 1
	flights := []sequence.Flight{
		withBaseline(flight("ID-Z", "A", start, "M"), &baselineLate),
		withBaseline(flight("ID-A", "A", start, "M"), &baselineLate),
		withBaseline(flight("BASELINE", "A", start, "M"), &baselineEarly),
		withState(flight("STABLE", "A", start, "M"), aman.StateStable),
		withOrder(flight("MANUAL", "A", start, "M"), &manualOrder),
	}
	policy := simplePolicy("A", start, 60)

	first, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}, Flights: flights})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"MANUAL", "STABLE", "BASELINE", "ID-A", "ID-Z"}, entryIDs(first))

	reversedFlights := slices.Clone(flights)
	slices.Reverse(reversedFlights)
	reversedPolicy := policy
	reversedPolicy.SeparationRules = slices.Clone(policy.SeparationRules)
	slices.Reverse(reversedPolicy.SeparationRules)
	second, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{reversedPolicy}, Flights: reversedFlights})
	require.NoError(t, err)
	firstJSON, err := json.Marshal(first)
	require.NoError(t, err)
	secondJSON, err := json.Marshal(second)
	require.NoError(t, err)
	require.Equal(t, firstJSON, secondJSON)
}

func TestNoOpRecomputationProducesNoMovements(t *testing.T) {
	start := testTime()
	input := sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("A", "A", start, "M"),
		flight("B", "A", start, "M"),
	}}
	initial, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Len(t, initial.Movements, 2)
	for index := range input.Flights {
		entry := entryFor(t, initial, input.Flights[index].Callsign)
		input.Flights[index].CurrentSlot = &aman.Slot{Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence, Reason: string(entry.Reason)}
	}
	recomputed, err := sequence.Generate(input)
	require.NoError(t, err)
	require.Equal(t, initial.Entries, recomputed.Entries)
	require.Empty(t, recomputed.Movements)
}

func TestPolicyValidationRejectsIncompleteWTCMatrixAndDuplicateRateBoundary(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 30)
	policy.SeparationRules = policy.SeparationRules[:3]
	_, err := sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}})
	require.ErrorContains(t, err, "incomplete WTC separation matrix")

	policy = simplePolicy("A", start, 30)
	policy.Rates = append(policy.Rates, sequence.RatePoint{EffectiveAt: start, ArrivalsPerHour: 60})
	_, err = sequence.Generate(sequence.Input{Policies: []sequence.Policy{policy}})
	require.ErrorContains(t, err, "duplicate rate effective time")
}

func TestSTARFamilyPolicyValidation(t *testing.T) {
	start := testTime()
	base := sequence.Input{Policies: []sequence.Policy{simplePolicy("A", start, 20)}}

	for _, test := range []struct {
		name     string
		policies []sequence.STARFamilyPolicy
		want     string
	}{
		{
			name: "missing identity",
			policies: []sequence.STARFamilyPolicy{{
				SameSTARSpacing: sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1},
			}},
			want: "identity is required",
		},
		{
			name: "non-canonical identity",
			policies: []sequence.STARFamilyPolicy{{
				STARFamily: " TESPI ", SameSTARSpacing: sequence.SameSTARSpacing{},
			}},
			want: "is not canonical",
		},
		{
			name: "duplicate identity",
			policies: []sequence.STARFamilyPolicy{
				{STARFamily: "TESPI", SameSTARSpacing: sequence.SameSTARSpacing{}},
				{STARFamily: "TESPI", SameSTARSpacing: sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}},
			},
			want: "duplicate STAR-family policy",
		},
		{
			name: "non-canonical order",
			policies: []sequence.STARFamilyPolicy{
				{STARFamily: "TESPI", SameSTARSpacing: sequence.SameSTARSpacing{}},
				{STARFamily: "MONAK", SameSTARSpacing: sequence.SameSTARSpacing{}},
			},
			want: "must be ordered canonically",
		},
		{
			name: "enabled incomplete spacing",
			policies: []sequence.STARFamilyPolicy{{
				STARFamily: "TESPI", SameSTARSpacing: sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20},
			}},
			want: "invalid same-STAR spacing",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := base
			input.STARFamilyPolicies = test.policies
			_, err := sequence.Generate(input)
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestSTARFamilyPoliciesAllocateDeterministicSpacing(t *testing.T) {
	start := testTime()
	enabled := sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	disabled := sequence.SameSTARSpacing{ActivationRatePerHour: 20, MinimumEmptySlots: 1}

	tests := []struct {
		name         string
		rate         uint32
		firstFamily  string
		secondFamily string
		secondTETA   time.Duration
		wake         time.Duration
		legacy       sequence.SameSTARSpacing
		families     []sequence.STARFamilyPolicy
		want         time.Duration
	}{
		{
			name: "same family leaves one opportunity", rate: 20,
			firstFamily: "TESPI", secondFamily: "TESPI",
			families: []sequence.STARFamilyPolicy{{STARFamily: "TESPI", SameSTARSpacing: enabled}},
			want:     6 * time.Minute,
		},
		{
			name: "different families use consecutive opportunities", rate: 20,
			firstFamily: "TESPI", secondFamily: "TUDLO",
			families: []sequence.STARFamilyPolicy{
				{STARFamily: "TESPI", SameSTARSpacing: enabled},
				{STARFamily: "TUDLO", SameSTARSpacing: enabled},
			},
			want: 3 * time.Minute,
		},
		{
			name: "light demand uses base interval", rate: 19,
			firstFamily: "TESPI", secondFamily: "TESPI",
			families: []sequence.STARFamilyPolicy{{STARFamily: "TESPI", SameSTARSpacing: enabled}},
			want:     rateIntervalForTest(19),
		},
		{
			name: "exact spacing equality is accepted", rate: 20,
			firstFamily: "TESPI", secondFamily: "TESPI", secondTETA: 6 * time.Minute,
			families: []sequence.STARFamilyPolicy{{STARFamily: "TESPI", SameSTARSpacing: enabled}},
			want:     6 * time.Minute,
		},
		{
			name: "stricter wake separation wins", rate: 60,
			firstFamily: "TESPI", secondFamily: "TESPI", wake: 3 * time.Minute,
			families: []sequence.STARFamilyPolicy{{STARFamily: "TESPI", SameSTARSpacing: enabled}},
			want:     3 * time.Minute,
		},
		{
			name: "disabled family overrides runway compatibility policy", rate: 20,
			firstFamily: "TESPI", secondFamily: "TESPI", legacy: enabled,
			families: []sequence.STARFamilyPolicy{{STARFamily: "TESPI", SameSTARSpacing: disabled}},
			want:     3 * time.Minute,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			policy := simplePolicy("A", start, test.rate)
			policy.SameSTARSpacing = test.legacy
			if test.wake > 0 {
				policy.SeparationRules[0].Minimum = test.wake
				policy.UnknownSeparation = test.wake
			}
			first := flight("ONE", "A", start, "M")
			first.STARFamily = test.firstFamily
			if test.name != "light demand uses base interval" {
				first.ActiveHoldingSince = &start
			}
			second := flight("TWO", "A", start.Add(test.secondTETA), "M")
			second.STARFamily = test.secondFamily
			input := sequence.Input{Policies: []sequence.Policy{policy}, STARFamilyPolicies: test.families, Flights: []sequence.Flight{second, first}}

			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.Equal(t, test.want, entryFor(t, result, "TWO").Time.Sub(entryFor(t, result, "ONE").Time))

			input.Flights = []sequence.Flight{first, second}
			repeated, err := sequence.Generate(input)
			require.NoError(t, err)
			require.Equal(t, result, repeated, "allocation must not depend on input order")
		})
	}
}

func simplePolicy(group aman.RunwayGroupID, start time.Time, rate uint32) sequence.Policy {
	return sequence.Policy{
		RunwayGroupID:     group,
		Rates:             []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: rate}},
		SeparationRules:   []sequence.SeparationRule{{Leading: "M", Trailing: "M", Minimum: 0}},
		UnknownSeparation: time.Minute,
	}
}

func wtcPolicy(group aman.RunwayGroupID, start time.Time, rate uint32) sequence.Policy {
	return sequence.Policy{
		RunwayGroupID: group,
		Rates:         []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: rate}},
		SeparationRules: []sequence.SeparationRule{
			{Leading: "H", Trailing: "H", Minimum: 2 * time.Minute},
			{Leading: "H", Trailing: "M", Minimum: 3 * time.Minute},
			{Leading: "M", Trailing: "H", Minimum: 2 * time.Minute},
			{Leading: "M", Trailing: "M", Minimum: 2 * time.Minute},
		},
		UnknownSeparation: 3 * time.Minute,
	}
}

func flight(id aman.Callsign, group aman.RunwayGroupID, teta time.Time, category sequence.WakeCategory) sequence.Flight {
	return sequence.Flight{Callsign: id, RunwayGroupID: group, State: aman.StateAirborne, OperationalTETA: teta, WakeCategory: category, FreezeReason: aman.FreezeNone}
}

func holdingFlight(id aman.Callsign, teta time.Time, family, stack string, altitude *int) sequence.Flight {
	value := flight(id, "A", teta, "M")
	value.STARFamily, value.SelectedSTARFamily = family, family
	value.HoldingStackID, value.HoldingAltitudeFeet = stack, altitude
	return value
}

func protectedFlight(id aman.Callsign, group aman.RunwayGroupID, teta time.Time, category sequence.WakeCategory, slotTime time.Time, reason aman.FreezeReason) sequence.Flight {
	value := flight(id, group, teta, category)
	value.FreezeReason = reason
	value.CapturedSlot = &aman.Slot{Time: slotTime, RunwayGroupID: group, Sequence: 1, Reason: "captured"}
	return value
}

func withOrder(value sequence.Flight, order *int) sequence.Flight {
	value.ManualOrder = order
	return value
}

func withState(value sequence.Flight, state aman.FlightState) sequence.Flight {
	value.State = state
	return value
}

func withBaseline(value sequence.Flight, baseline *time.Time) sequence.Flight {
	value.InitialBaselineTETA = baseline
	return value
}

func entryFor(t *testing.T, result sequence.Result, id aman.Callsign) sequence.CandidateEntry {
	t.Helper()
	for _, entry := range result.Entries {
		if entry.Callsign == id {
			return entry
		}
	}
	t.Fatalf("entry %q not found", id)
	return sequence.CandidateEntry{}
}

func entryTimes(result sequence.Result) []time.Time {
	values := make([]time.Time, len(result.Entries))
	for index, entry := range result.Entries {
		values[index] = entry.Time
	}
	return values
}

func entryIDs(result sequence.Result) []aman.Callsign {
	values := make([]aman.Callsign, len(result.Entries))
	for index, entry := range result.Entries {
		values[index] = entry.Callsign
	}
	return values
}

func entryGroups(result sequence.Result) []aman.RunwayGroupID {
	values := make([]aman.RunwayGroupID, len(result.Entries))
	for index, entry := range result.Entries {
		values[index] = entry.RunwayGroupID
	}
	return values
}

func testTime() time.Time {
	return time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC)
}
