package sequence_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestManualFreezeApplyReleaseAndRoutineRecompute(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("A", "A", start, "M"),
		flight("B", "A", start.Add(time.Minute), "M"),
	}})
	metadata := aman.CommandMetadata{CommandID: "freeze-b", ExpectedRevision: 7}
	frozen, err := sequence.ApplyManualFreeze(input, sequence.ApplyManualFreezeCommand{Metadata: metadata, Callsign: "B", At: start.Add(30 * time.Second)})
	require.NoError(t, err)
	value := policyFlight(t, frozen.Input, "B")
	require.Equal(t, aman.FreezeManual, value.FreezeReason)
	require.Equal(t, value.CurrentSlot, value.CapturedSlot)
	require.Equal(t, value.OperationalTETA, *value.FrozenOperationalTETA)
	require.False(t, frozen.Candidate.HasConflicts())

	rate, err := sequence.ApplyRate(frozen.Input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "rate", ExpectedRevision: 7}, RunwayGroupID: "A", ArrivalsPerHour: 30, EffectiveAt: start,
	})
	require.NoError(t, err)
	require.Equal(t, value.CapturedSlot.Time, entryFor(t, rate.Candidate, "B").Time)

	released, err := sequence.ReleaseManualFreeze(frozen.Input, sequence.ReleaseManualFreezeCommand{
		Metadata: aman.CommandMetadata{CommandID: "release-b", ExpectedRevision: 7}, Callsign: "B", At: start.Add(time.Minute),
	})
	require.NoError(t, err)
	value = policyFlight(t, released.Input, "B")
	require.Equal(t, aman.FreezeNone, value.FreezeReason)
	require.Nil(t, value.FrozenAt)
	require.Nil(t, value.FrozenOperationalTETA)
	require.Nil(t, value.CapturedSlot)
}

func TestRateChangeRespacesOutsideTMAAndRecapturesFrozenSlot(t *testing.T) {
	start := testTime()
	superstable := protectedFlight("SUPER", "A", start, "M", start, aman.FreezeSuperstable)
	manual := protectedFlight("MANUAL", "A", start.Add(2*time.Minute), "M", start.Add(2*time.Minute), aman.FreezeManual)
	input := sequence.Input{Revision: 3, Policies: []sequence.Policy{simplePolicy("A", start, 30)}, Flights: []sequence.Flight{superstable, manual}}
	decision, err := sequence.ApplyRate(input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "reduce-rate", ExpectedRevision: 3}, RunwayGroupID: "A", ArrivalsPerHour: 20, EffectiveAt: start,
	})
	require.NoError(t, err)
	require.Equal(t, []time.Time{start, start.Add(3 * time.Minute)}, entryTimes(decision.Candidate))
	require.False(t, decision.Candidate.HasConflicts())
	protected := policyFlight(t, decision.Input, "MANUAL")
	require.Equal(t, aman.FreezeManual, protected.FreezeReason)
	require.Equal(t, start.Add(3*time.Minute), protected.CapturedSlot.Time)
	require.Equal(t, manual.FrozenOperationalTETA, protected.FrozenOperationalTETA)
	require.Equal(t, start.Add(2*time.Minute), manual.CapturedSlot.Time)
}

func TestRateChangeAcceptsRetainedTMASpacingAndSeparatesNewPlacements(t *testing.T) {
	start := testTime()
	trailingAt := start.Add(82 * time.Second)
	lead := protectedFlight("LEAD", "A", start, "M", start, aman.FreezeTMA)
	lead.CurrentSlot = slot(start, "A", 1)
	trail := flight("TRAIL", "A", trailingAt, "M")
	trail.TMAContainment, trail.CurrentSlot = aman.TMAInside, slot(trailingAt, "A", 2)
	policy := simplePolicy("A", start, 44)
	input := sequence.Input{Revision: 3, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, trail}}
	command := sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "reduce-rate", ExpectedRevision: 3}, RunwayGroupID: "A", ArrivalsPerHour: 40, EffectiveAt: start,
	}

	decision, err := sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, []time.Time{start, trailingAt}, entryTimes(decision.Candidate))
	require.Empty(t, decision.Candidate.Warnings)

	input.Policies[0] = wtcPolicy("A", start, 44)
	input.Flights[0].WakeCategory = "H"
	input.Flights = append(input.Flights, flight("NEW", "A", start.Add(time.Minute), "M"))
	decision, err = sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Empty(t, decision.Candidate.Warnings)
	require.Equal(t, []time.Time{start, trailingAt, start.Add(4*time.Minute + 30*time.Second)}, entryTimes(decision.Candidate))
}

func TestTMAWakeChangeRecordsNewConflictWithoutRejectingRetainedTargets(t *testing.T) {
	start := testTime()
	trailAt := start.Add(90 * time.Second)
	lead := protectedFlight("LEAD", "A", start, "M", start, aman.FreezeTMA)
	trail := protectedFlight("TRAIL", "A", trailAt, "M", trailAt, aman.FreezeTMA)
	lead.CurrentSlot, trail.CurrentSlot = slot(start, "A", 1), slot(trailAt, "A", 2)
	before := sequence.Input{Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{lead, trail}}
	for _, scenario := range []struct {
		name     string
		category sequence.WakeCategory
		seconds  float64
	}{
		{name: "heavy", category: "H", seconds: 120},
		{name: "unknown uses fallback", category: "", seconds: 180},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			lead := lead
			lead.WakeCategory = scenario.category
			after := sequence.Input{Policies: before.Policies, Flights: []sequence.Flight{lead, trail}}
			require.Equal(t, []sequence.TMAWakeSpacingChange{{
				RunwayGroup: "A", LeadingCallsign: lead.Callsign, Callsign: trail.Callsign, SlotGapSeconds: 90, RequiredWakeSeconds: scenario.seconds,
			}}, sequence.NewTMAWakeSpacingConflicts(before, after))
			require.Empty(t, sequence.NewTMAWakeSpacingConflicts(after, after), "an unchanged conflict does not produce a new event")
			candidate, err := sequence.Generate(after)
			require.NoError(t, err)
			require.False(t, candidate.HasConflicts())
			require.Equal(t, []time.Time{start, trailAt}, entryTimes(candidate))
		})
	}
}

func TestRateChangeRespacesFrozenFlightAfterObservedTMAExit(t *testing.T) {
	start := testTime()
	trailAt := start.Add(82 * time.Second)
	lead := protectedFlight("LEAD", "A", start, "M", start, aman.FreezeTMA)
	trail := protectedFlight("TRAIL", "A", trailAt, "M", trailAt, aman.FreezeTMA)
	lead.TMAContainment, trail.TMAContainment = aman.TMAInside, aman.TMAOutside
	lead.CurrentSlot, trail.CurrentSlot = slot(start, "A", 1), slot(trailAt, "A", 2)
	policy := simplePolicy("A", start, 44)
	policy.ContinuousSpacing = true
	input := sequence.Input{Revision: 3, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, trail}}
	decision, err := sequence.ApplyRate(input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "reduce-rate", ExpectedRevision: 3}, RunwayGroupID: "A", ArrivalsPerHour: 40, EffectiveAt: start,
	})
	require.NoError(t, err)
	require.Empty(t, decision.Candidate.Warnings)
	require.Equal(t, []time.Time{start, start.Add(90 * time.Second)}, entryTimes(decision.Candidate))
	require.Equal(t, start.Add(90*time.Second), policyFlight(t, decision.Input, trail.Callsign).CapturedSlot.Time)
}

func TestRateIncreaseDefersOnlyAnExistingAllocationFailure(t *testing.T) {
	start := testTime()
	firstAt, fixedAt := start.Add(3*time.Minute), start.Add(6*time.Minute)
	first := flight("FIRST", "A", firstAt, "M")
	first.CurrentSlot = slot(firstAt, "A", 1)
	first.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "FIXED"}
	fixed := protectedFlight("FIXED", "A", fixedAt, "M", fixedAt, aman.FreezeTMA)
	fixed.CurrentSlot = slot(fixedAt, "A", 2)
	input := sequence.Input{Revision: 3, Policies: []sequence.Policy{simplePolicy("A", start, 20), simplePolicy("B", start, 40)}, Flights: []sequence.Flight{first, fixed}}
	command := sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "raise", ExpectedRevision: 3}, RunwayGroupID: "A", ArrivalsPerHour: 24, EffectiveAt: start,
	}
	// The old three-minute grid fits. The new grid's first reachable
	// position is minute five, too close to the fixed approach at six.
	_, err := sequence.Generate(input)
	require.NoError(t, err)
	decision, err := sequence.ApplyRate(input, command)
	require.ErrorContains(t, err, "could not allocate flight")
	require.False(t, decision.Changed)

	// A blocked runway sorted before A must not hide this new failure,
	// or prevent a feasible change on A from taking effect.
	t.Run("another runway blocked", func(t *testing.T) {
		other := flight("DELAYED", "0", fixedAt.Add(time.Minute), "M")
		other.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "APPROACH"}
		approach := protectedFlight("APPROACH", "0", fixedAt, "M", fixedAt, aman.FreezeTMA)
		multi := input
		multi.Policies = append(multi.Policies, simplePolicy("0", start, 20))
		multi.Flights = append(multi.Flights, other, approach)
		_, err := sequence.Generate(multi)
		require.ErrorContains(t, err, "DELAYED")
		_, err = sequence.ApplyRate(multi, command)
		require.ErrorContains(t, err, "FIRST")
		feasible := command
		feasible.ArrivalsPerHour = 30
		changed, err := sequence.ApplyRate(multi, feasible)
		require.NoError(t, err)
		require.True(t, changed.Changed)
		require.Empty(t, changed.RateReplanDeferred)
		require.Equal(t, fixedAt, entryFor(t, changed.Candidate, "FIXED").Time)
	})

	input.Flights[0].OperationalTETA = fixedAt.Add(time.Minute)
	command.EffectiveAt = start.Add(time.Minute)
	decision, err = sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.Contains(t, decision.RateReplanDeferred, "FIRST")
	require.Empty(t, decision.Candidate.Entries)
	require.Equal(t, input.Flights, decision.Input.Flights)
	require.Equal(t, input.Policies[1], decision.Input.Policies[1])
	require.Equal(t, []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: 20},
		{EffectiveAt: command.EffectiveAt, ArrivalsPerHour: 24, ReplanFromRate: 20}}, decision.Input.Policies[0].Rates)

	// With FIRST unslotted, a replacement cut cannot replan the order
	// either. Undoing that cut is still an increase from the published rate.
	decision.Input.Flights[0].CurrentSlot = nil
	command.ArrivalsPerHour = 22
	cut, err := sequence.ApplyRate(decision.Input, command)
	require.NoError(t, err)
	require.EqualValues(t, 24, cut.Input.Policies[0].Rates[1].ReplanFromRate)
	command.ArrivalsPerHour = 24
	restored, err := sequence.ApplyRate(cut.Input, command)
	require.NoError(t, err)
	require.True(t, restored.Changed)
	require.Contains(t, restored.RateReplanDeferred, "FIRST")
	point := restored.Input.Policies[0].Rates[1]
	require.EqualValues(t, 24, point.ArrivalsPerHour)
	restored.Input.Flights[0].OperationalTETA = start.Add(time.Minute)
	replanned, err := sequence.RetryDeferredRate(restored.Input, "A", point, nil)
	require.NoError(t, err)
	require.True(t, replanned.Changed)
	require.Zero(t, replanned.Input.Policies[0].Rates[1].ReplanFromRate)
	require.Equal(t, fixedAt, entryFor(t, replanned.Candidate, "FIXED").Time)

	command.ArrivalsPerHour = 0
	_, err = sequence.ApplyRate(input, command)
	require.Error(t, err)
	command.ArrivalsPerHour = 24
	input.Policies[0].SeparationRules = nil
	_, err = sequence.ApplyRate(input, command)
	require.ErrorContains(t, err, "requires WTC separation rules")
}

func TestFutureRateChangeAcceptsExistingProtectedSpacingConflict(t *testing.T) {
	start := testTime()
	trailAt := start.Add(2 * time.Minute)
	lead := protectedFlight("LEAD", "A", start, "M", start, aman.FreezeManual)
	trail := protectedFlight("TRAIL", "A", trailAt, "M", trailAt, aman.FreezeTMA)
	trail.CurrentSlot = slot(trailAt, "A", 2)
	input := sequence.Input{Revision: 3, Policies: []sequence.Policy{simplePolicy("A", start, 20)}, Flights: []sequence.Flight{lead, trail}}
	future := start.Add(30 * time.Minute)
	command := sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "future-rate", ExpectedRevision: 3}, RunwayGroupID: "A", ArrivalsPerHour: 15, EffectiveAt: future,
	}
	decision, err := sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.True(t, decision.Changed)
	require.True(t, decision.Candidate.HasConflicts(), "the previous spacing conflict still exists")
	require.Equal(t, []time.Time{start, trailAt}, entryTimes(decision.Candidate))
	require.Equal(t, []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: 20}, {EffectiveAt: future, ArrivalsPerHour: 15}}, decision.Input.Policies[0].Rates)

	command.EffectiveAt = start.Add(time.Minute)
	decision, err = sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.Empty(t, decision.RateReplanDeferred)
	require.Equal(t, []time.Time{start, trailAt}, entryTimes(decision.Candidate))
	require.True(t, decision.Candidate.HasConflicts(), "preserve the retained pair's spacing diagnostic")

	input.Flights[1].CurrentSlot.Sequence = 3
	decision, err = sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.Contains(t, decision.RateReplanDeferred, "LEAD and TRAIL")
	require.Empty(t, decision.Candidate.Entries, "a newly exposed pair must not publish a partial replan")
	require.Equal(t, input.Flights, decision.Input.Flights)
	require.EqualValues(t, 15, decision.Input.Policies[0].Rates[1].ArrivalsPerHour)
}

func TestRateReductionStartsBeforeActiveHoldersInsideTMA(t *testing.T) {
	start := testTime()
	leadAt, firstAt, secondAt := start.Add(10*time.Minute), start.Add(11*time.Minute+30*time.Second), start.Add(13*time.Minute)
	lead := protectedFlight("LOCKED", "A", leadAt, "M", leadAt, aman.FreezeManual)
	lead.TMAContainment, lead.CurrentSlot = aman.TMAInside, slot(leadAt, "A", 1)
	first := protectedFlight("HELD-1", "A", firstAt, "M", firstAt, aman.FreezeTMA)
	first.TMAContainment, first.CurrentSlot = aman.TMAInside, slot(firstAt, "A", 2)
	second := withState(flight("HELD-2", "A", secondAt, "M"), aman.StateStable)
	second.TMAContainment, second.CurrentSlot = aman.TMAInside, slot(secondAt, "A", 3)
	early, late := start.Add(-2*time.Minute), start.Add(-time.Minute)
	first.HoldingQueueID, first.ActiveHoldingSince, first.HoldingQueueTime, first.HoldingTransit = "STACK", &early, &early, 5*time.Minute
	second.HoldingQueueID, second.ActiveHoldingSince, second.HoldingQueueTime, second.HoldingTransit = "STACK", &late, &late, 5*time.Minute
	outside := queueFlight("OUTSIDE", "A", secondAt.Add(90*time.Second), "M", 4, secondAt.Add(90*time.Second))
	outside.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{lead, first, second, outside}}

	decision, err := sequence.ApplyRate(input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "reduce-in-hold", ExpectedRevision: 7}, RunwayGroupID: "A", ArrivalsPerHour: 30,
		EffectiveAt: start, HoldingSlotNotBefore: map[aman.Callsign]time.Time{first.Callsign: start, second.Callsign: start},
	})
	require.NoError(t, err)
	require.Empty(t, decision.RateReplanDeferred)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, []time.Time{leadAt, leadAt.Add(2 * time.Minute), leadAt.Add(4 * time.Minute), leadAt.Add(6 * time.Minute)}, entryTimes(decision.Candidate))
	require.Nil(t, policyFlight(t, decision.Input, first.Callsign).CapturedSlot)
	require.Equal(t, aman.FreezeNone, policyFlight(t, decision.Input, first.Callsign).FreezeReason)
}

func TestRetainedRateSpacingOnlyAppliesToUnchangedPairs(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	lead := queueFlight("INSIDE", "A", start, "M", 1, start)
	lead.ProtectCurrentSlot, lead.TMAContainment = true, aman.TMAInside
	at := start.Add(82 * time.Second)
	trail := queueFlight("BETWEEN", "A", at, "M", 2, at)
	trail.ProtectCurrentSlot = true
	policy.Rates[0].RetainedSpacing = []aman.RetainedRateSpacing{{
		Leader: lead.Callsign, Follower: trail.Callsign, LeadingAt: start, TrailingAt: at, ArrivalsPerHour: 44,
	}}
	input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, trail}}
	got, err := sequence.Generate(input)
	require.NoError(t, err)
	require.False(t, got.HasConflicts())

	for _, scenario := range []string{"new adjacency", "replacement", "wake", "TMA exit", "moved target", "past boundary"} {
		t.Run(scenario, func(t *testing.T) {
			changed := sequence.Input{Policies: input.Policies, Flights: []sequence.Flight{lead, trail}}
			switch scenario {
			case "new adjacency":
				changed.Flights[1].CurrentSlot = slot(at, "A", 3)
			case "replacement":
				changed.Flights[1].Callsign = "NEW"
			case "wake":
				changed.Flights[0].WakeCategory = "H"
			case "TMA exit":
				changed.Flights[1].ExitedTMA = true
			case "moved target":
				changed.Flights[1].FreezeReason = aman.FreezeSuperstable
				changed.Flights[1].CapturedSlot = slot(at.Add(time.Second), "A", 2)
			case "past boundary":
				changed.Flights[0].CurrentSlot = slot(start.Add(2*time.Minute), "A", 1)
				changed.Flights[1].CurrentSlot = slot(at.Add(2*time.Minute), "A", 2)
			}
			result, err := sequence.Generate(changed)
			require.NoError(t, err)
			require.True(t, result.HasConflicts())
		})
	}
}

func TestRateReductionReplansAConfirmedHolderAfterItsOldEAT(t *testing.T) {
	start := testTime()
	now := start.Add(10 * time.Minute)
	at := now.Add(-time.Minute)
	holder := protectedFlight("HELD", "A", at, "M", at, aman.FreezeTMA)
	holder.TMAContainment, holder.CurrentSlot = aman.TMAInside, slot(at, "A", 1)
	holder.HoldingQueueID, holder.ActiveHoldingSince, holder.HoldingTransit = "STACK", &start, 5*time.Minute
	reachable := now.Add(holder.HoldingTransit + time.Second)
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{continuousCPHPolicy(start)}, Flights: []sequence.Flight{holder}}

	decision, err := sequence.ApplyRate(input, sequence.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "recover-expired-holding-target", ExpectedRevision: 7},
		RunwayGroupID: "A", ArrivalsPerHour: 30, EffectiveAt: now,
		HoldingSlotNotBefore: map[aman.Callsign]time.Time{holder.Callsign: reachable},
	})
	require.NoError(t, err)
	require.Empty(t, decision.RateReplanDeferred)
	require.Equal(t, reachable, entryFor(t, decision.Candidate, holder.Callsign).Time)
}

func TestRateTimelineImmediateFutureSameInstantAndRunwayIsolation(t *testing.T) {
	start := testTime()
	input := sequence.Input{
		Revision: 4, Policies: []sequence.Policy{simplePolicy("B", start, 30), simplePolicy("A", start, 60)},
		STARFamilyPolicies: []sequence.STARFamilyPolicy{{
			STARFamily: "TESPI", SameSTARSpacing: sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1},
		}},
		Flights: []sequence.Flight{flight("A", "A", start, "M"), flight("B", "B", start, "M")},
	}
	first, err := sequence.ApplyRate(input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "future", ExpectedRevision: 4}, RunwayGroupID: "A", ArrivalsPerHour: 40, EffectiveAt: start.Add(10 * time.Minute),
	})
	require.NoError(t, err)
	second, err := sequence.ApplyRate(first.Input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "same-instant", ExpectedRevision: 4}, RunwayGroupID: "A", ArrivalsPerHour: 20, EffectiveAt: start.Add(10 * time.Minute),
	})
	require.NoError(t, err)
	immediate := sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "immediate", ExpectedRevision: 4}, RunwayGroupID: "A", ArrivalsPerHour: 45, EffectiveAt: start,
	}
	third, err := sequence.ApplyRate(second.Input, immediate)
	require.NoError(t, err)

	policyA := policyFor(t, third.Input, "A")
	require.Equal(t, []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: 45}, {EffectiveAt: start.Add(10 * time.Minute), ArrivalsPerHour: 20}}, policyA.Rates)
	require.Equal(t, []sequence.RatePoint{{EffectiveAt: start, ArrivalsPerHour: 30}}, policyFor(t, third.Input, "B").Rates)
	require.Equal(t, input.STARFamilyPolicies, third.Input.STARFamilyPolicies)

	snapshot, err := json.Marshal(second.Input)
	require.NoError(t, err)
	var restored sequence.Input
	require.NoError(t, json.Unmarshal(snapshot, &restored))
	replayed, err := sequence.ApplyRate(restored, immediate)
	require.NoError(t, err)
	wantJSON, err := json.Marshal(third)
	require.NoError(t, err)
	replayedJSON, err := json.Marshal(replayed)
	require.NoError(t, err)
	require.Equal(t, wantJSON, replayedJSON)
}

func TestManualMoveAnchorsAndCommandValidation(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("A", "A", start, "M"), flight("B", "A", start.Add(time.Minute), "M"), flight("C", "A", start.Add(2*time.Minute), "M"),
	}})
	before := aman.Callsign("A")
	decision, err := sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "move-c", ExpectedRevision: 11}, Callsign: "C", RunwayGroupID: "A", BeforeCallsign: &before,
	})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"C", "A", "B"}, entryIDs(decision.Candidate))
	require.Nil(t, policyFlight(t, decision.Input, "C").ManualOrder)
	require.Equal(t, &aman.ManualSequencePosition{BeforeCallsign: "A"}, policyFlight(t, decision.Input, "C").ManualPosition)

	_, err = sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "stale", ExpectedRevision: 10}, Callsign: "C", RunwayGroupID: "A", BeforeCallsign: &before,
	})
	requireDomainClass(t, err, aman.ErrorRevisionConflict)

	_, err = sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "missing", ExpectedRevision: 11}, Callsign: "UNKNOWN", RunwayGroupID: "A", BeforeCallsign: &before,
	})
	requireDomainClass(t, err, aman.ErrorNotFound)

	_, err = sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "wrong-group", ExpectedRevision: 11}, Callsign: "C", RunwayGroupID: "B", BeforeCallsign: &before,
	})
	requireDomainClass(t, err, aman.ErrorInvalidArgument)

	after := aman.Callsign("B")
	_, err = sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "two-anchors", ExpectedRevision: 11}, Callsign: "C", RunwayGroupID: "A", BeforeCallsign: &before, AfterCallsign: &after,
	})
	requireDomainClass(t, err, aman.ErrorInvalidArgument)
}

func TestMoveDraftUsesEarlierEditsAndValidatesEveryTarget(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("A", "A", start, "M"), flight("B", "A", start.Add(time.Minute), "M"), flight("C", "A", start.Add(2*time.Minute), "M"),
	}})
	a, b := aman.Callsign("A"), aman.Callsign("B")
	command := sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "draft", ExpectedRevision: 11}, Callsign: "C", RunwayGroupID: "A", BeforeCallsign: &a,
		AdditionalMoves: []aman.FlightMove{{Callsign: "B", BeforeCallsign: &a}},
	}
	decision, err := sequence.ApplyMove(input, command)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"C", "B", "A"}, entryIDs(decision.Candidate))
	require.Equal(t, b, policyFlight(t, decision.Input, "C").ManualPosition.BeforeCallsign)
	require.Equal(t, a, policyFlight(t, decision.Input, "B").ManualPosition.BeforeCallsign)
	command.AdditionalMoves[0].AfterCallsign = &a
	_, err = sequence.ApplyMove(input, command)
	requireDomainClass(t, err, aman.ErrorInvalidArgument)
	command.AdditionalMoves[0].AfterCallsign = nil
	input.Flights[1].FreezeReason = aman.FreezeManual
	input.Flights[1].CapturedSlot = input.Flights[1].CurrentSlot
	_, err = sequence.ApplyMove(input, command)
	requireDomainClass(t, err, aman.ErrorInvalidTransition)
	require.Nil(t, input.Flights[2].ManualPosition)
}

func TestMoveDraftRetainsOnlyEffectiveTargets(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("A", "A", start, "M"), flight("B", "A", start.Add(time.Minute), "M"),
		flight("C", "A", start.Add(2*time.Minute), "M"), flight("D", "A", start.Add(3*time.Minute), "M"),
	}})
	b, c := aman.Callsign("B"), aman.Callsign("C")
	plan, err := sequence.PlanMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "draft", ExpectedRevision: 11}, Callsign: "A", RunwayGroupID: "A", AfterCallsign: &b,
		AdditionalMoves: []aman.FlightMove{{Callsign: "A", BeforeCallsign: &b}, {Callsign: "B", BeforeCallsign: &c}, {Callsign: "D", BeforeCallsign: &c}},
	})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"D"}, plan.Targets, "only D may invalidate a holding rebuild")
	decision, err := plan.Apply(input)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"A", "B", "D", "C"}, entryIDs(decision.Candidate))
	require.Nil(t, policyFlight(t, decision.Input, "A").ManualPosition)
	require.Nil(t, policyFlight(t, decision.Input, "B").ManualPosition)
}

func TestManualMoveRejectsImpossibleWTCAndFrozenTarget(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 60)
	lead := protectedFlight("LEAD", "A", start, "H", start, aman.FreezeManual)
	trail := protectedFlight("TRAIL", "A", start.Add(4*time.Minute), "H", start.Add(4*time.Minute), aman.FreezeManual)
	target := flight("TARGET", "A", start.Add(6*time.Minute), "M")
	input := withCommittedSlots(t, sequence.Input{Revision: 2, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, trail, target}})
	before := aman.Callsign("TRAIL")
	_, err := sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "bad-spacing", ExpectedRevision: 2}, Callsign: "TARGET", RunwayGroupID: "A", BeforeCallsign: &before,
	})
	requireDomainClass(t, err, aman.ErrorInvalidTransition)

	targetIndex := policyFlightIndex(input, "TARGET")
	input.Flights[targetIndex].FreezeReason = aman.FreezeManual
	input.Flights[targetIndex].CapturedSlot = input.Flights[targetIndex].CurrentSlot
	_, err = sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "frozen", ExpectedRevision: 2}, Callsign: "TARGET", RunwayGroupID: "A", BeforeCallsign: &before,
	})
	requireDomainClass(t, err, aman.ErrorInvalidTransition)
}

func TestManualMoveCanDisplaceStableAndHoldingNeighbours(t *testing.T) {
	start := testTime()
	input := withCommittedSlots(t, sequence.Input{Revision: 11, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{
		flight("STABLE", "A", start, "M"), flight("HOLDING", "A", start.Add(time.Minute), "M"), flight("TARGET", "A", start.Add(2*time.Minute), "M"),
	}})
	for index := range input.Flights {
		input.Flights[index].State = aman.StateStable
		input.Flights[index].ProtectCurrentSlot = true
	}
	input.Flights[1].State, input.Flights[1].HoldingSlotProtected = aman.StateUnstable, true
	before := aman.Callsign("STABLE")
	decision, err := sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "move-protected", ExpectedRevision: 11}, Callsign: "TARGET", RunwayGroupID: "A", BeforeCallsign: &before,
	})
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, []aman.Callsign{"TARGET", "STABLE", "HOLDING"}, entryIDs(decision.Candidate))
	require.True(t, entryFor(t, decision.Candidate, "STABLE").Time.After(input.Flights[0].CurrentSlot.Time))
	require.True(t, entryFor(t, decision.Candidate, "HOLDING").Time.After(input.Flights[1].CurrentSlot.Time))
}

func TestManualMoveCanOverrideAutomaticHoldingPriorityWithoutMovingFrozenAnchor(t *testing.T) {
	start := testTime()
	held := protectedFlight("HOLDING", "A", start.Add(10*time.Minute), "M", start.Add(10*time.Minute), aman.FreezeManual)
	held.CurrentSlot = slot(start.Add(10*time.Minute), "A", 1)
	entered := start.Add(-time.Minute)
	held.HoldingQueueID, held.ActiveHoldingSince = "HOLD", &entered
	target := flight("TARGET", "A", start.Add(5*time.Minute), "M")
	target.State, target.ProtectCurrentSlot = aman.StateStable, true
	target.CurrentSlot = slot(start.Add(11*time.Minute), "A", 2)
	target.ArrivalQueueTime = &start
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{held, target}}
	before := held.Callsign
	decision, err := sequence.ApplyMove(input, sequence.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "override-hold-order", ExpectedRevision: 7}, Callsign: target.Callsign, RunwayGroupID: "A", BeforeCallsign: &before,
	})
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"TARGET", "HOLDING"}, entryIDs(decision.Candidate))
	require.Equal(t, held.CapturedSlot.Time, entryFor(t, decision.Candidate, held.Callsign).Time)
}

func TestRateChangeMovesStableAndHoldingTargetsAndPreservesCommittedOrder(t *testing.T) {
	start := testTime()
	stable := flight("STABLE", "A", start.Add(time.Minute), "M")
	stable.State, stable.ProtectCurrentSlot = aman.StateStable, true
	stable.CurrentSlot = slot(start.Add(time.Minute), "A", 1)
	holding := flight("HOLDING", "A", start, "M")
	holding.HoldingSlotProtected, holding.ProtectCurrentSlot = true, true
	holding.CurrentSlot = slot(start.Add(2*time.Minute), "A", 2)
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{holding, stable}}
	command := sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "rate-protected", ExpectedRevision: 7}, RunwayGroupID: "A", ArrivalsPerHour: 30, EffectiveAt: start,
	}
	decision, err := sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, []aman.Callsign{"STABLE", "HOLDING"}, entryIDs(decision.Candidate))
	require.Equal(t, start.Add(2*time.Minute), entryFor(t, decision.Candidate, "STABLE").Time)
	require.Equal(t, start.Add(4*time.Minute), entryFor(t, decision.Candidate, "HOLDING").Time)
	for _, flight := range decision.Input.Flights {
		require.True(t, flight.ProtectCurrentSlot, "slot protection must survive the explicit rate override")
	}
	input.Flights = []sequence.Flight{stable, holding}
	reordered, err := sequence.ApplyRate(input, command)
	require.NoError(t, err)
	require.Equal(t, decision.Candidate, reordered.Candidate, "input order must not reorder committed reservations")
}

func TestRateReductionResolvesCrossHoldCycleUsingCommittedReleaseOrder(t *testing.T) {
	start := testTime()
	policy := continuousCPHPolicy(start)
	policy.AllowCrossFeederOvertake = true
	first := flight("RANK1", "A", start.Add(40*time.Minute), "M")
	second := flight("RANK2", "A", start.Add(43*time.Minute), "M")
	unranked := flight("UNRANKED", "A", start.Add(30*time.Minute), "M")
	flights := []sequence.Flight{first, second, unranked}
	for index, age := range []time.Duration{10 * time.Minute, 20 * time.Minute, 15 * time.Minute} {
		entered := start.Add(-age)
		value := &flights[index]
		value.State = aman.StateStable
		value.HoldingQueueID, value.STARFamily = "HOLD-A", "MONAK"
		value.HoldingQueueTime, value.ActiveHoldingSince, value.ArrivalQueueTime = &entered, &entered, &entered
		if index < 2 {
			rank := index + 1
			value.ReleaseRank = &rank
			value.ProtectCurrentSlot = true
			value.CurrentSlot = slot(value.OperationalTETA, "A", rank)
		} else {
			value.HoldingQueueID, value.STARFamily = "HOLD-B", "TESPI"
		}
	}
	// RANK1 -> RANK2 by release rank; RANK2 -> UNRANKED -> RANK1
	// by holding age. The new hold has no committed slot to break that cycle.
	command := sequence.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "cyclic-holding-rate", ExpectedRevision: 7},
		RunwayGroupID: "A", ArrivalsPerHour: 30, EffectiveAt: start,
	}
	var sequenceJSON []byte
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		t.Run(fmt.Sprint(order), func(t *testing.T) {
			input := sequence.Input{Revision: 7, Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{
				flights[order[0]], flights[order[1]], flights[order[2]],
				flight("UNRELATED", "A", start, "M"),
			}}
			baseline, err := sequence.Generate(input)
			require.NoError(t, err, "protected holds can still be sequenced before the rate override")
			require.False(t, baseline.HasConflicts())
			before, err := json.Marshal(input)
			require.NoError(t, err)
			decision, err := sequence.ApplyRate(input, command)
			require.NoError(t, err)
			require.Empty(t, decision.RateReplanDeferred)
			require.False(t, decision.Candidate.HasConflicts())
			require.Len(t, decision.Candidate.Entries, 4)
			require.True(t, entryFor(t, decision.Candidate, "RANK1").Time.Before(entryFor(t, decision.Candidate, "RANK2").Time))
			require.True(t, entryFor(t, decision.Candidate, "RANK2").Time.Before(entryFor(t, decision.Candidate, "UNRANKED").Time))
			output, err := json.Marshal(decision.Candidate)
			require.NoError(t, err)
			if sequenceJSON == nil {
				sequenceJSON = output
			}
			require.JSONEq(t, string(sequenceJSON), string(output), "replanning must not depend on input order")
			after, err := json.Marshal(input)
			require.NoError(t, err)
			require.JSONEq(t, string(before), string(after), "a rate proposal must not modify the input")
		})
	}
}

func TestFutureRateChangeRetainsEarlierTargetsFrozenTimesAndOtherRunway(t *testing.T) {
	start := testTime()
	before := flight("BEFORE", "A", start.Add(20*time.Minute), "M")
	before.State, before.ProtectCurrentSlot = aman.StateStable, true
	before.CurrentSlot = slot(start.Add(time.Minute), "A", 1)
	after := flight("AFTER", "A", start.Add(4*time.Minute), "M")
	after.HoldingSlotProtected, after.ProtectCurrentSlot = true, true
	after.CurrentSlot = slot(start.Add(4*time.Minute), "A", 2)
	locked := protectedFlight("LOCKED", "A", start.Add(8*time.Minute), "M", start.Add(8*time.Minute), aman.FreezeManual)
	other := flight("OTHER", "B", start.Add(20*time.Minute), "M")
	other.State, other.ProtectCurrentSlot = aman.StateStable, true
	other.CurrentSlot = slot(start.Add(time.Minute), "B", 1)
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60), simplePolicy("B", start, 60)}, Flights: []sequence.Flight{before, after, locked, other}}
	decision, err := sequence.ApplyRate(input, sequence.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "future-protected", ExpectedRevision: 7}, RunwayGroupID: "A", ArrivalsPerHour: 30, EffectiveAt: start.Add(3 * time.Minute),
	})
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, before.CurrentSlot.Time, entryFor(t, decision.Candidate, before.Callsign).Time)
	require.Equal(t, start.Add(5*time.Minute), entryFor(t, decision.Candidate, after.Callsign).Time)
	require.Equal(t, locked.CapturedSlot.Time, entryFor(t, decision.Candidate, locked.Callsign).Time)
	require.Equal(t, other.CurrentSlot.Time, entryFor(t, decision.Candidate, other.Callsign).Time)
}

func TestGoAroundCascadeMovesStableAndSuperstableWithinBound(t *testing.T) {
	start := testTime()
	target := withState(flight("GO", "A", start, "M"), aman.StateGoAround)
	target.FreezeReason = aman.FreezeSuperstable
	target.CapturedSlot = slot(start, "A", 1)
	target.CurrentSlot = slot(start, "A", 1)
	stable := withState(flight("STABLE", "A", start.Add(time.Minute), "M"), aman.StateStable)
	stable.CurrentSlot = slot(start.Add(time.Minute), "A", 2)
	stable.ProtectCurrentSlot = true
	superstable := protectedFlight("SUPER", "A", start.Add(2*time.Minute), "M", start.Add(2*time.Minute), aman.FreezeSuperstable)
	superstable.CurrentSlot = slot(start.Add(2*time.Minute), "A", 3)
	input := sequence.Input{Revision: 9, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{target, stable, superstable}}
	command := sequence.ApplyGoAroundCommand{Metadata: aman.CommandMetadata{CommandID: "go-around", ExpectedRevision: 9}, Callsign: "GO", DetectedAt: start}
	decision, err := sequence.ApplyGoAround(input, sequence.GoAroundPolicy{Delay: time.Minute, MaxCascade: 2}, command)
	require.NoError(t, err)
	require.Equal(t, start.Add(time.Minute), entryFor(t, decision.Candidate, "GO").Time)
	require.Equal(t, start.Add(2*time.Minute), entryFor(t, decision.Candidate, "STABLE").Time)
	require.Equal(t, start.Add(3*time.Minute), entryFor(t, decision.Candidate, "SUPER").Time)
	require.Equal(t, aman.FreezeNone, policyFlight(t, decision.Input, "GO").FreezeReason)
	require.Equal(t, aman.FreezeSuperstable, policyFlight(t, decision.Input, "SUPER").FreezeReason)
	require.Equal(t, start.Add(3*time.Minute), policyFlight(t, decision.Input, "SUPER").CapturedSlot.Time)

	_, err = sequence.ApplyGoAround(input, sequence.GoAroundPolicy{Delay: time.Minute, MaxCascade: 1}, command)
	requireDomainClass(t, err, aman.ErrorInvalidTransition)
}

func TestGoAroundCascadeCanDisplaceProtectedUnstableHoldingSlot(t *testing.T) {
	start := testTime()
	target := withState(flight("GO", "A", start, "M"), aman.StateGoAround)
	target.CurrentSlot = slot(start, "A", 1)
	held := flight("HOLDING", "A", start.Add(time.Minute), "M")
	held.CurrentSlot = slot(start.Add(time.Minute), "A", 2)
	held.ProtectCurrentSlot, held.HoldingSlotProtected = true, true
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{target, held}}
	decision, err := sequence.ApplyGoAround(input, sequence.GoAroundPolicy{Delay: time.Minute, MaxCascade: 1}, sequence.ApplyGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "go-around-hold", ExpectedRevision: 7}, Callsign: "GO", DetectedAt: start,
	})
	require.NoError(t, err)
	require.False(t, decision.Candidate.HasConflicts())
	require.Equal(t, start.Add(2*time.Minute), entryFor(t, decision.Candidate, held.Callsign).Time)
}

func TestGoAroundReranksOnlyReentryAndExistingManualOrders(t *testing.T) {
	start := testTime()
	goAround := withState(queueFlight("GO", "A", start, "M", 1, start), aman.StateGoAround)
	ordered := queueFlight("ORDERED", "A", start.Add(time.Minute), "M", 2, start.Add(time.Minute))
	ordered.ManualOrder = intPointer(2)
	at := start.Add(2 * time.Minute)
	inbound := withState(queueFlight("INBOUND", "A", at, "M", 3, at), aman.StateUnstable)
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{goAround, ordered, inbound}}
	decision, err := sequence.ApplyGoAround(input, sequence.GoAroundPolicy{Delay: 2 * time.Minute, MaxCascade: 1}, sequence.ApplyGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "go-around-order", ExpectedRevision: 7}, Callsign: "GO", DetectedAt: start,
	})
	require.NoError(t, err)
	require.Equal(t, intPointer(1), policyFlight(t, decision.Input, "ORDERED").ManualOrder)
	require.Equal(t, intPointer(2), policyFlight(t, decision.Input, "GO").ManualOrder)
	require.Equal(t, at.Add(time.Minute), entryFor(t, decision.Candidate, "INBOUND").Time)
	require.Nil(t, policyFlight(t, decision.Input, "INBOUND").ManualOrder)
}

func TestGoAroundKeepsManualOrderAcrossUnrankedReservation(t *testing.T) {
	start := testTime()
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	goAround := withState(queueFlight("GO", "A", at(1), "M", 1, start), aman.StateGoAround)
	b := withState(queueFlight("B", "A", at(2), "M", 2, at(2)), aman.StateUnstable)
	d := withState(queueFlight("D", "A", at(3), "M", 3, at(3)), aman.StateUnstable)
	b.ManualOrder, d.ManualOrder = intPointer(2), intPointer(3)
	c := queueFlight("C", "A", at(4), "M", 4, at(4))
	c.ProtectCurrentSlot = true
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{goAround, b, d, c}}
	decision, err := sequence.ApplyGoAround(input, sequence.GoAroundPolicy{Delay: time.Minute, MaxCascade: 1}, sequence.ApplyGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "go-around-ranks", ExpectedRevision: 7}, Callsign: "GO", DetectedAt: start,
	})
	require.NoError(t, err)
	committed := decision.Input
	for i := range committed.Flights {
		f := &committed.Flights[i]
		entry := entryFor(t, decision.Candidate, f.Callsign)
		f.CurrentSlot = slot(entry.Time, "A", entry.Sequence)
	}
	require.Nil(t, policyFlight(t, committed, "C").ManualOrder)
	// B slips behind C. D must still follow B even though its old slot
	// before C is free and neither of its immediate neighbours blocks it.
	committed.Flights[1].OperationalTETA = at(6)
	result, err := sequence.Generate(committed)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"GO", "C", "B", "D"}, entryIDs(result))
	require.Equal(t, at(4), entryFor(t, result, "C").Time)
	require.Equal(t, at(7), entryFor(t, result, "D").Time)

	// With D protected instead, the backwards search must put B before
	// D, even though C hides D from the initial placement at +6.
	committed.Flights[2].ProtectCurrentSlot = true
	committed.Flights[1].OperationalTETA = at(6).Add(30 * time.Second)
	committed.Policies[0].EarlyTolerance = 5 * time.Minute
	result, err = sequence.Generate(committed)
	require.NoError(t, err)
	require.Equal(t, []aman.Callsign{"GO", "B", "D", "C"}, entryIDs(result))
	require.Equal(t, at(2), entryFor(t, result, "B").Time)
}

func TestGoAroundDoesNotDisableLaterStableAndHoldingVacancyPromotions(t *testing.T) {
	start := testTime()
	goAround := withState(flight("GO", "A", start, "M"), aman.StateGoAround)
	goAround.CurrentSlot = slot(start, "A", 1)
	stable := withState(flight("STABLE", "A", start.Add(time.Minute), "M"), aman.StateStable)
	stable.CurrentSlot, stable.ProtectCurrentSlot = slot(start.Add(time.Minute), "A", 2), true
	held := flight("HOLDING", "A", start.Add(2*time.Minute), "M")
	held.CurrentSlot = slot(start.Add(2*time.Minute), "A", 3)
	held.ProtectCurrentSlot, held.HoldingSlotProtected = true, true
	input := sequence.Input{Revision: 7, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{goAround, stable, held}}
	decision, err := sequence.ApplyGoAround(input, sequence.GoAroundPolicy{Delay: time.Minute, MaxCascade: 2}, sequence.ApplyGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "go-around-vacancy", ExpectedRevision: 7}, Callsign: "GO", DetectedAt: start,
	})
	require.NoError(t, err)
	committed := decision.Input
	for index := range committed.Flights {
		entry := entryFor(t, decision.Candidate, committed.Flights[index].Callsign)
		committed.Flights[index].CurrentSlot = slot(entry.Time, "A", entry.Sequence)
	}
	committed.Flights[0].State = aman.StateRemoved
	result, promotions, err := sequence.GenerateWithVacancyPromotions(committed, nil, start)
	require.NoError(t, err)
	require.Len(t, promotions, 2)
	require.Equal(t, start.Add(time.Minute), entryFor(t, result, "STABLE").Time)
	require.Equal(t, start.Add(2*time.Minute), entryFor(t, result, "HOLDING").Time)
}

func TestGoAroundPreservesManualFreezeAndRestartsDeterministically(t *testing.T) {
	start := testTime()
	target := withState(flight("GO", "A", start, "M"), aman.StateGoAround)
	target.CurrentSlot = slot(start, "A", 1)
	manual := protectedFlight("MANUAL", "A", start.Add(time.Minute), "M", start.Add(time.Minute), aman.FreezeManual)
	manual.CurrentSlot = slot(start.Add(time.Minute), "A", 2)
	input := sequence.Input{Revision: 5, Policies: []sequence.Policy{simplePolicy("A", start, 60)}, Flights: []sequence.Flight{target, manual}}
	command := sequence.ApplyGoAroundCommand{Metadata: aman.CommandMetadata{CommandID: "replay-go-around", ExpectedRevision: 5}, Callsign: "GO", DetectedAt: start}
	policy := sequence.GoAroundPolicy{Delay: time.Minute, MaxCascade: 4}

	want, err := sequence.ApplyGoAround(input, policy, command)
	require.NoError(t, err)
	require.Equal(t, start.Add(time.Minute), entryFor(t, want.Candidate, "MANUAL").Time)
	require.Equal(t, start.Add(2*time.Minute), entryFor(t, want.Candidate, "GO").Time)

	inputJSON, err := json.Marshal(input)
	require.NoError(t, err)
	commandJSON, err := json.Marshal(command)
	require.NoError(t, err)
	var restoredInput sequence.Input
	var restoredCommand sequence.ApplyGoAroundCommand
	require.NoError(t, json.Unmarshal(inputJSON, &restoredInput))
	require.NoError(t, json.Unmarshal(commandJSON, &restoredCommand))
	replayed, err := sequence.ApplyGoAround(restoredInput, policy, restoredCommand)
	require.NoError(t, err)
	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	replayedJSON, err := json.Marshal(replayed)
	require.NoError(t, err)
	require.Equal(t, wantJSON, replayedJSON)
}

func withCommittedSlots(t *testing.T, input sequence.Input) sequence.Input {
	t.Helper()
	result, err := sequence.Generate(input)
	require.NoError(t, err)
	for index := range input.Flights {
		if input.Flights[index].State == aman.StateLanded || input.Flights[index].State == aman.StateRemoved {
			continue
		}
		entry := entryFor(t, result, input.Flights[index].Callsign)
		input.Flights[index].CurrentSlot = &aman.Slot{Time: entry.Time, RunwayGroupID: entry.RunwayGroupID, Sequence: entry.Sequence, Revision: input.Revision, Reason: string(entry.Reason)}
		if input.Flights[index].FreezeReason != aman.FreezeNone {
			input.Flights[index].CapturedSlot = input.Flights[index].CurrentSlot
		}
	}
	return input
}

func policyFlight(t *testing.T, input sequence.Input, id aman.Callsign) sequence.Flight {
	t.Helper()
	index := policyFlightIndex(input, id)
	require.NotEqual(t, -1, index)
	return input.Flights[index]
}

func policyFlightIndex(input sequence.Input, id aman.Callsign) int {
	for index := range input.Flights {
		if input.Flights[index].Callsign == id {
			return index
		}
	}
	return -1
}

func policyFor(t *testing.T, input sequence.Input, group aman.RunwayGroupID) sequence.Policy {
	t.Helper()
	for _, policy := range input.Policies {
		if policy.RunwayGroupID == group {
			return policy
		}
	}
	t.Fatalf("policy %q not found", group)
	return sequence.Policy{}
}

func slot(at time.Time, group aman.RunwayGroupID, order int) *aman.Slot {
	return &aman.Slot{Time: at, RunwayGroupID: group, Sequence: order, Reason: "committed"}
}

func requireDomainClass(t *testing.T, err error, class aman.ErrorClass) {
	t.Helper()
	require.Error(t, err)
	var domain *aman.DomainError
	require.True(t, errors.As(err, &domain))
	require.Equal(t, class, domain.Class)
}
