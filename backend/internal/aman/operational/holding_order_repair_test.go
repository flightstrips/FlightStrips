package operational

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/holdingclearance"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/terminal"
	"github.com/stretchr/testify/require"
)

func TestClearedSTARArrivalsDoNotJumpRunwayHoldsWithApproachReleaseEnabled(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("ARRIVAL-22")
	service := &Service{deps: Dependencies{Terminal: terminal.Configuration{
		RunwayGroups:    []terminal.RunwayGroup{{ID: group}},
		ApproachRelease: &aman.ApproachReleasePolicy{Enabled: true, TargetBuffer: 10, TaperStart: 6, MaxAdvanceSeconds: 600, LookaheadSeconds: 120},
	}}}
	a := groundPriorityHold("HELD-A", "MONAK", group, now, now.Add(40*time.Minute), 1)
	b := groundPriorityHold("HELD-B", "TESPI", group, now, now.Add(43*time.Minute), 2)
	state := aman.AirportState{Airport: "EKCH", Revision: 7, GeneratedAt: now,
		Flights:      []aman.AMANFlight{a, b},
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 20, RateEffectiveAt: &now}},
	}
	for pass := 0; pass < 3; pass++ {
		incoming := operationalFlight(fmt.Sprintf("NEW%d", pass), group, "ERNOV", "M", now.Add(15*time.Minute))
		clearForTestHold(&incoming, state.Airport, "ERNOV")
		incoming.Prediction.RawTETA, incoming.Prediction.GeneratedAt = now.Add(15*time.Minute), now
		state.Flights = append(state.Flights, incoming)
		service.resequence(&state, now)
		require.Equal(t, a.Slot.Time, stateFlight(t, state, a.Callsign).Slot.Time)
		require.Equal(t, b.Slot.Time, stateFlight(t, state, b.Callsign).Slot.Time)
		for index := 0; index <= pass; index++ {
			got := stateFlight(t, state, aman.Callsign(fmt.Sprintf("NEW%d", index)))
			require.Equal(t, now.Add(time.Duration(46+index*3)*time.Minute), got.Slot.Time)
		}
		state = cloneGapState(t, state)
	}
}

func TestIndependentHoldingFillsSTARSpacingGapWithoutMissingEATs(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		for _, reversed := range []bool{false, true} {
			t.Run(fmt.Sprintf("overtake=%t/reversed=%t", enabled, reversed), func(t *testing.T) {
				now := time.Date(2026, 10, 19, 18, 0, 0, 0, time.UTC)
				group := aman.RunwayGroupID("ARRIVAL-04L")
				makeFlight := func(callsign, family, hold string, age int, raw, entry, target time.Duration, order int) aman.AMANFlight {
					flight := operationalFlight(callsign, group, family, "M", now.Add(target))
					flight.State, flight.DataStatus = aman.StateStable, aman.DataFresh
					flight.SelectedSTARFamily, flight.SelectedHolding = &family, &hold
					flight.SelectedFeederFix = stringPointer("FIX-" + family)
					transit := 3 * time.Minute
					flight.Prediction.HoldingToFeederTransit = &transit
					flight.LatestObservation.Destination = "EKCH"
					flight.HoldingClearance = &aman.HoldingClearance{Hold: hold, HoldType: aman.HoldingClearanceEnroute, ObservedAt: now}
					flight.HoldingStack = &aman.HoldingStackState{HoldingID: hold, FirstObservedAt: now.Add(-time.Duration(age) * time.Minute), CandidateObservedAt: now, Confirmed: true}
					fixETA := now.Add(entry)
					flight.Prediction.RawTETA, flight.Prediction.HoldingFixETA, flight.Prediction.GeneratedAt = now.Add(raw), &fixETA, now
					flight.Slot = &aman.Slot{Time: now.Add(target), RunwayGroupID: group, Sequence: order, Revision: 7, Reason: "rate_wtc"}
					return flight
				}
				lead := makeFlight("LEAD", "MONAK", "HOLD-A", 20, 10*time.Minute, 0, 20*time.Minute, 1)
				lead.FreezeReason, lead.FrozenSlot = aman.FreezeManual, lead.Slot
				tail := makeFlight("TAIL", "MONAK", "HOLD-A", 10, 10*time.Minute, 0, 26*time.Minute, 2)
				filler := makeFlight("FILLER", "TESPI", "HOLD-B", 5, 23*time.Minute-time.Second, 6*time.Minute-time.Second, 33*time.Minute, 3)
				filler.Prediction.OperationalTETA = now.Add(23 * time.Minute)
				service := &Service{deps: Dependencies{Terminal: terminal.Configuration{
					RunwayGroups:    []terminal.RunwayGroup{{ID: group}},
					ApproachRelease: &aman.ApproachReleasePolicy{Enabled: enabled, TargetBuffer: 10, TaperStart: 6, MaxAdvanceSeconds: 600, LookaheadSeconds: 120},
				}}}
				state := aman.AirportState{Airport: "EKCH", Revision: 7, GeneratedAt: now, Flights: []aman.AMANFlight{lead, tail, filler},
					RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 20, RateEffectiveAt: &now,
						SameSTARSpacing: &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}}}}
				if reversed {
					slices.Reverse(state.Flights)
				}

				service.resequence(&state, now)

				byID := make(map[aman.Callsign]aman.AMANFlight)
				for _, flight := range state.Flights {
					byID[flight.Callsign] = flight
					require.NotNil(t, flight.Prediction.HoldingPlan)
					require.Nil(t, flight.Prediction.HoldingPlanBlockedBy)
				}
				require.Equal(t, lead.Slot.Time, byID["LEAD"].Slot.Time)
				require.Equal(t, tail.Slot.Time, byID["TAIL"].Slot.Time)
				if enabled {
					require.Equal(t, now.Add(23*time.Minute), byID["FILLER"].Slot.Time, "the independent hold must retain the legal gap between same-STAR arrivals")
					require.Equal(t, now.Add(6*time.Minute), byID["FILLER"].Prediction.HoldingPlan.ApproachReleaseTime, "a longer transit may require an earlier EAT from an independent hold")
				} else {
					require.True(t, byID["FILLER"].Slot.Time.After(tail.Slot.Time), "disabled overtaking must retain cross-hold precedence")
				}
				model := holdingclearance.BuildReadModel(state)
				require.Len(t, model.Entries, 3)
				require.Empty(t, model.Warnings)
				for _, entry := range model.Entries {
					require.NotNil(t, entry.EAT, "gap filling must keep every holding EAT visible")
				}
				candidate, err := sequence.Generate(service.sequenceInput(state))
				require.NoError(t, err)
				require.False(t, candidate.HasConflicts(), "gap filling must still satisfy rate, wake and same-STAR spacing")
			})
		}
	}
}

func TestForecastOrderChangeKeepsCommittedHoldingReleases(t *testing.T) {
	service, state, now := holdingOrderRepairFixture(aman.FreezeSuperstable)
	// Both inbound flights are cleared to hold but neither has reached the fix.
	first := &state.Flights[1]
	first.HoldingStack = nil
	first.Slot.Time, first.FrozenSlot.Time = now.Add(23*time.Minute), now.Add(23*time.Minute)
	first.Prediction.HoldingFixETA = timePointer(now.Add(2 * time.Minute))
	first.Prediction.RawTETA = now.Add(12 * time.Minute)
	later := gapCommandFlight("LATER", first.Slot.RunwayGroupID, now.Add(45*time.Minute), 3, aman.StateStable, aman.FreezeManual)
	later.LatestObservation = groundPriorityObservation(later.Callsign, now)
	clearForTestHold(&later, state.Airport, first.HoldingClearance.Hold)
	later.SelectedHolding, later.SelectedFeeder = first.SelectedHolding, first.SelectedFeeder
	later.Prediction.GeneratedAt = now
	later.Prediction.HoldingFixETA = timePointer(now.Add(2*time.Minute + time.Second))
	later.Prediction.RawTETA = now.Add(12*time.Minute + time.Second)
	state.Flights = append(state.Flights, later)
	service.resequence(&state, now)
	want := state.Flights[1]
	require.Equal(t, now.Add(23*time.Minute), want.Slot.Time)
	require.Equal(t, now.Add(13*time.Minute), want.Prediction.HoldingPlan.ApproachReleaseTime)

	for _, drift := range []time.Duration{-time.Second, time.Second, -time.Second} {
		state = cloneGapState(t, state)
		p := state.Flights[2].Prediction
		p.HoldingFixETA = timePointer(now.Add(2*time.Minute + drift))
		p.RawTETA = now.Add(12*time.Minute + drift)
		service.resequence(&state, now.Add(time.Second))
		got := state.Flights[1]
		require.Equal(t, want.Slot, got.Slot)
		require.Equal(t, want.FrozenOperationalTETA, got.FrozenOperationalTETA)
		require.Equal(t, want.Prediction.HoldingPlan, got.Prediction.HoldingPlan)
		if drift < 0 {
			require.Equal(t, &later.Callsign, got.Prediction.HoldingPlanBlockedBy)
		} else {
			require.Nil(t, got.Prediction.HoldingPlanBlockedBy)
		}
	}
}

func TestHoldingRepairAllowsMandatoryWakeSpacing(t *testing.T) {
	service, state, now := holdingOrderRepairFixture(aman.FreezeSuperstable)
	state.RunwayGroups[0].ActiveRatePerHour = 40
	state.RunwayGroups[0].RateEffectiveAt = timePointer(now.Add(18 * time.Minute))
	leader, follower := &state.Flights[0], &state.Flights[1]
	leader.LatestObservation.WakeCategory = stringPointer("J")
	follower.Prediction.RawTETA = follower.Prediction.HoldingFixETA.Add(10 * time.Minute)
	follower.Slot.Time, follower.FrozenSlot.Time = now.Add(18*time.Minute), now.Add(18*time.Minute)
	leader.Slot.Sequence, leader.FrozenSlot.Sequence = 2, 2
	follower.Slot.Sequence, follower.FrozenSlot.Sequence = 1, 1
	// +21 satisfies release order but J to M requires +23 even on an empty runway.
	for _, wait := range []time.Duration{0, 90 * time.Second, 91 * time.Second} {
		t.Run(wait.String(), func(t *testing.T) {
			trial := cloneGapState(t, state)
			earliest := now.Add(23 * time.Minute)
			if wait > 0 {
				trial.RunwayGroups[0].Gaps = []aman.RunwayGap{{ID: "busy", Start: earliest, End: earliest.Add(wait)}}
			}
			service.resequence(&trial, now)
			got := trial.Flights[1]
			if wait > 90*time.Second {
				require.Equal(t, follower.Slot.Time, got.Slot.Time)
				require.Equal(t, &leader.Callsign, got.Prediction.HoldingPlanBlockedBy)
				return
			}
			require.Equal(t, earliest.Add(wait), got.Slot.Time)
			require.Equal(t, now.Add(13*time.Minute+wait), got.Prediction.HoldingPlan.ApproachReleaseTime)
			require.Nil(t, got.Prediction.HoldingPlanBlockedBy)
		})
	}
}

func TestHoldingRepairDoesNotSendAReleaseToTheBackOfABusyRunway(t *testing.T) {
	service, state, now := holdingOrderRepairFixture(aman.FreezeSuperstable)
	// The leader releases at +10. The next EAT needs to move from +7 to
	// +11, but the next available landing would push it out to +31.
	group := state.RunwayGroups[0].ID
	for i := 0; i < 7; i++ {
		f := gapCommandFlight(fmt.Sprintf("FIXED%d", i), group, now.Add(time.Duration(27+3*i)*time.Minute), i+3, aman.StateStable, aman.FreezeManual)
		state.Flights = append(state.Flights, f)
	}
	// A second queue can still resolve its own conflict using available capacity.
	_, other, _ := holdingOrderRepairFixture(aman.FreezeSuperstable)
	otherGroup := aman.RunwayGroupID("ARRIVAL-04R")
	other.RunwayGroups[0].ID = otherGroup
	state.RunwayGroups = append(state.RunwayGroups, other.RunwayGroups[0])
	for _, f := range other.Flights {
		f.Callsign = "OTHER" + f.Callsign
		f.SelectedRunwayGroup, f.Slot.RunwayGroupID, f.FrozenSlot.RunwayGroupID = &otherGroup, otherGroup, otherGroup
		f.SelectedHolding, f.HoldingStack.HoldingID, f.HoldingClearance.Hold = stringPointer("LUGAS-HOLD"), "LUGAS-HOLD", "LUGAS"
		state.Flights = append(state.Flights, f)
	}
	service.refreshHoldingPlans(&state)
	want := state.Flights[1]
	require.Equal(t, now.Add(7*time.Minute), want.Prediction.HoldingPlan.ApproachReleaseTime)
	for range 2 {
		state = cloneGapState(t, state)
		service.resequence(&state, now)
		got := state.Flights[1]
		require.Equal(t, want.Slot, got.Slot)
		require.Equal(t, want.Prediction.HoldingPlan, got.Prediction.HoldingPlan)
		require.Equal(t, &state.Flights[0].Callsign, got.Prediction.HoldingPlanBlockedBy)
		require.Len(t, holdingclearance.BuildReadModel(state).Warnings, 1)
		otherFollower := state.Flights[len(state.Flights)-1]
		require.Equal(t, now.Add(11*time.Minute), otherFollower.Prediction.HoldingPlan.ApproachReleaseTime)
		require.Nil(t, otherFollower.Prediction.HoldingPlanBlockedBy)
	}
	// Clearing the obstruction lets the normal repair resolve the warning.
	state.Flights = state.Flights[:2]
	service.resequence(&state, now)
	require.Equal(t, now.Add(11*time.Minute), state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime)
	require.Nil(t, state.Flights[1].Prediction.HoldingPlanBlockedBy)
}

func TestAutomaticHoldingOrderRepairSurvivesCaptureAndRestart(t *testing.T) {
	for _, freeze := range []aman.FreezeReason{aman.FreezeNone, aman.FreezeSuperstable, aman.FreezeTMA} {
		t.Run(string(freeze), func(t *testing.T) {
			service, state, now := holdingOrderRepairFixture(freeze)
			service.resequence(&state, now)
			leader, follower := state.Flights[0], state.Flights[1]
			require.Equal(t, now.Add(20*time.Minute), leader.Slot.Time)
			require.Equal(t, now.Add(28*time.Minute), follower.Slot.Time)
			require.Equal(t, now.Add(11*time.Minute), follower.Prediction.HoldingPlan.ApproachReleaseTime)
			require.Nil(t, follower.Prediction.HoldingPlanBlockedBy)
			candidate, err := sequence.Generate(service.sequenceInput(state))
			require.NoError(t, err)
			require.False(t, candidate.HasConflicts(), "repair must still satisfy runway rate and wake spacing")
			if freeze == aman.FreezeSuperstable {
				require.Equal(t, freeze, follower.FreezeReason)
				require.Equal(t, follower.Slot.Time, follower.FrozenSlot.Time)
				require.Equal(t, follower.Slot.Time, *follower.FrozenOperationalTETA)
			} else {
				require.Equal(t, aman.FreezeNone, follower.FreezeReason)
				require.Nil(t, follower.FrozenSlot)
				require.Nil(t, follower.FrozenOperationalTETA)
				require.Nil(t, follower.FrozenAt)
			}
			model := holdingclearance.BuildReadModel(state)
			require.Len(t, model.Entries, 2)
			require.Empty(t, model.Warnings)
			for _, entry := range model.Entries {
				require.NotNil(t, entry.EAT)
			}
			encoded, err := json.Marshal(state)
			require.NoError(t, err)
			var restored aman.AirportState
			require.NoError(t, json.Unmarshal(encoded, &restored))
			service.resequence(&restored, now.Add(time.Minute))
			require.Equal(t, follower.Slot.Time, restored.Flights[1].Slot.Time)
			require.Equal(t, follower.FreezeReason, restored.Flights[1].FreezeReason)
			require.Equal(t, follower.Prediction.HoldingPlan, restored.Flights[1].Prediction.HoldingPlan)
			require.Nil(t, restored.Flights[1].Prediction.HoldingPlanBlockedBy)
		})
	}
}

func TestAutomaticRepairKeepsImminentReleaseAfterChangingInsertAnchor(t *testing.T) {
	service, state, now := approachFixture(t)
	// The first two reservations fill the buffer, so admission has no
	// spare capacity to advance the release during this update.
	policy := service.deps.Terminal.ApproachRelease
	policy.TargetBuffer, policy.TaperStart = 2, 1
	require.NoError(t, policy.Validate())
	start := now.Add(25 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &start
	state.RunwayGroups[0].SameSTARSpacing = &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 40, MinimumEmptySlots: 1}
	for i := range state.Flights {
		f := &state.Flights[i]
		f.Slot.Time = start.Add(time.Duration(i) * 3 * time.Minute)
	}
	older, later := &state.Flights[2], &state.Flights[3]
	later.SelectedSTARFamily, later.SelectedHolding, later.SelectedFeederFix = older.SelectedSTARFamily, older.SelectedHolding, older.SelectedFeederFix
	later.HoldingClearance.Hold, later.HoldingStack.HoldingID = older.HoldingClearance.Hold, older.HoldingStack.HoldingID
	later.HoldingReleaseBasis.HoldingID, later.HoldingReleaseBasis.Fix = older.HoldingReleaseBasis.HoldingID, older.HoldingReleaseBasis.Fix
	later.HoldingStack.FirstObservedAt = older.HoldingStack.FirstObservedAt.Add(time.Minute)
	later.HoldingReleaseBasis.HoldingEntryTime = later.HoldingStack.FirstObservedAt

	// Insert both holders after the same anchor, crossing the older one.
	// A subsequent insertion changes the anchor but keeps the crossing.
	insert := func(id aman.Callsign, anchor int) {
		t.Helper()
		decision, err := sequence.InsertAfter(service.sequenceInput(state), id, state.Flights[anchor].Callsign, now)
		require.NoError(t, err)
		state = service.applyDecision(state, decision)
	}
	insert(older.Callsign, 1)
	insert(later.Callsign, 1)
	insert(later.Callsign, 0)
	later = &state.Flights[3]
	require.NotNil(t, later.ManualPosition)
	require.Contains(t, later.ManualPosition.HoldingPeers, older.Callsign)
	require.Equal(t, state.Flights[0].Callsign, later.ManualPosition.AfterCallsign)
	require.Equal(t, older.Callsign, later.ManualPosition.BeforeCallsign)
	require.Less(t, later.Slot.Sequence, state.Flights[2].Slot.Sequence)
	require.Nil(t, later.ManualOrder)
	later.FreezeReason, later.FrozenSlot = aman.FreezeSuperstable, later.Slot
	later.FrozenAt, later.FrozenOperationalTETA = &now, &later.Prediction.OperationalTETA
	require.NotNil(t, later.Prediction.HoldingPlan)
	release := later.Prediction.HoldingPlan.ApproachReleaseTime
	at := release.Add(-1760 * time.Millisecond)
	service.prepareApproachCommitments(&state, at)
	require.NotNil(t, later.ApproachRelease)
	require.Equal(t, release, later.ApproachRelease.ReleaseAt)

	for _, mode := range []string{"unrelated insert", "unrelated ranks", "automatic", "holding peer only", "missing crossing"} {
		t.Run(mode, func(t *testing.T) {
			trial := cloneGapState(t, state)
			first, second := &trial.Flights[4], &trial.Flights[5]
			switch mode {
			case "unrelated insert":
				second.ManualPosition = &aman.ManualSequencePosition{AfterCallsign: first.Callsign, Inserted: true}
			case "unrelated ranks", "holding peer only", "missing crossing":
				first.ManualOrder, second.ManualOrder = &first.Slot.Sequence, &second.Slot.Sequence
			}
			switch mode {
			case "holding peer only":
				trial.Flights[3].ManualPosition.BeforeCallsign = ""
			case "missing crossing":
				trial.Flights[3].ManualPosition = nil
			}
			for i := range trial.Flights {
				trial.Flights[i].LatestObservation.Surveillance.ObservedAt = &at
			}
			_, allocated := service.resequenceCurrent(&trial, at, nil, "")
			require.True(t, allocated)
			service.refreshHoldingAdmissions(&trial, at)
			got := trial.Flights[3]
			require.NotNil(t, got.ApproachRelease)
			require.NotNil(t, got.Prediction.HoldingPlan)
			olderRelease := heldStackReleaseAt(trial.Flights[2])
			require.False(t, olderRelease.IsZero())
			require.Less(t, first.Slot.Sequence, second.Slot.Sequence)
			warnings, err := sequence.CommittedSpacingWarnings(service.sequenceInput(trial))
			require.NoError(t, err)
			require.Empty(t, warnings)
			if mode == "missing crossing" {
				require.True(t, got.ApproachRelease.ReleaseAt.After(olderRelease))
				return
			}
			require.Equal(t, later.Slot.Time, got.Slot.Time)
			require.Equal(t, release, got.ApproachRelease.ReleaseAt)
			require.True(t, release.Before(olderRelease))
			require.Equal(t, release, got.Prediction.HoldingPlan.ApproachReleaseTime)
			require.Nil(t, got.Prediction.HoldingPlanBlockedBy)
		})
	}
}

func TestHoldingOrderConflictKeepsManualEAT(t *testing.T) {
	service, state, now := holdingOrderRepairFixture(aman.FreezeManual)
	service.resequence(&state, now)
	follower := state.Flights[1]
	require.Equal(t, now.Add(24*time.Minute), follower.Slot.Time)
	require.Equal(t, now.Add(7*time.Minute), follower.Prediction.HoldingPlan.ApproachReleaseTime)
	require.Equal(t, state.Flights[0].Callsign, *follower.Prediction.HoldingPlanBlockedBy)
	model := holdingclearance.BuildReadModel(state)
	require.Len(t, model.Warnings, 1)
	for _, entry := range model.Entries {
		require.NotNil(t, entry.EAT, "manual constraints must never erase the calculated EAT")
	}
}

func TestHoldingOrderRepairCanReverseOldLandingOrder(t *testing.T) {
	service, state, now := holdingOrderRepairFixture(aman.FreezeSuperstable)
	leader, follower := &state.Flights[0], &state.Flights[1]
	leader.Slot.Time, leader.Slot.Sequence = now.Add(28*time.Minute), 2
	leader.FrozenSlot = retargetSlot(leader.Slot, leader.Slot.RunwayGroupID)
	follower.Slot.Sequence, follower.FrozenSlot.Sequence = 1, 1
	leaderAt := leader.Slot.Time

	service.resequence(&state, now)

	require.Equal(t, leaderAt, leader.Slot.Time, "the older holder keeps its committed slot")
	require.Equal(t, now.Add(36*time.Minute), follower.Slot.Time)
	require.Equal(t, follower.Slot.Time, follower.FrozenSlot.Time)
	require.True(t, follower.Prediction.HoldingPlan.ApproachReleaseTime.After(leader.Prediction.HoldingPlan.ApproachReleaseTime))
	require.Nil(t, follower.Prediction.HoldingPlanBlockedBy)
}

func holdingOrderRepairFixture(freeze aman.FreezeReason) (*Service, aman.AirportState, time.Time) {
	now := time.Date(2026, 10, 19, 18, 43, 0, 0, time.UTC)
	group, hold := aman.RunwayGroupID("ARRIVAL-04L"), "ROSBI-HOLD"
	flights := make([]aman.AMANFlight, 2)
	for i, callsign := range []aman.Callsign{"SAS1877", "BAW52Y"} {
		entry := now.Add(time.Duration(-10+i*5) * time.Minute)
		flight := operationalFlight(callsign, group, "TESPI", "M", now.Add(time.Duration(i*12)*time.Minute))
		flight.State, flight.SelectedHolding = aman.StateStable, &hold
		flight.SelectedSTARFamily = flight.SelectedFeeder
		flight.SelectedFeederFix = stringPointer("TNO")
		transit := 195 * time.Second
		flight.Prediction.HoldingToFeederTransit = &transit
		flight.LatestObservation.Destination = "EKCH"
		flight.HoldingClearance = &aman.HoldingClearance{Hold: "ROSBI", HoldType: aman.HoldingClearanceEnroute, ObservedAt: entry}
		flight.HoldingStack = &aman.HoldingStackState{HoldingID: hold, FirstObservedAt: entry, CandidateObservedAt: now, Confirmed: true}
		flight.Prediction.RawTETA, flight.Prediction.HoldingFixETA = now.Add(time.Duration(i*12)*time.Minute), &entry
		flight.Slot = &aman.Slot{Time: now.Add(time.Duration(20+i*4) * time.Minute), RunwayGroupID: group, Sequence: i + 1, Revision: 7, Reason: "rate_wtc"}
		if i == 0 {
			flight.FreezeReason = aman.FreezeManual
			captured := *flight.Slot
			flight.FrozenSlot = &captured
		} else {
			flight.FreezeReason = freeze
			if freeze != aman.FreezeNone {
				captured, target, at := *flight.Slot, flight.Prediction.OperationalTETA, now.Add(-time.Minute)
				flight.FrozenSlot, flight.FrozenOperationalTETA, flight.FrozenAt = &captured, &target, &at
			}
		}
		flights[i] = flight
	}
	service := &Service{deps: Dependencies{Terminal: terminal.Configuration{RunwayGroups: []terminal.RunwayGroup{{ID: group}}}}}
	state := aman.AirportState{Airport: "EKCH", Revision: 7, GeneratedAt: now, Flights: flights,
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 20, RateEffectiveAt: &now}}}
	return service, state, now
}

func TestHoldingRepairAdvancesLeaderBeforeDelayingInbounds(t *testing.T) {
	for _, reversed := range []bool{false, true} {
		service, state, now := holdingPriorityExchangeFixture()
		first, leader := &state.Flights[0], &state.Flights[1]
		first.SelectedHolding, first.SelectedFeeder = leader.SelectedHolding, leader.SelectedFeeder
		first.HoldingClearance.Hold = "ROSBI"
		first.Slot.Time = now.Add(26 * time.Minute)
		leader.Slot.Sequence = 4
		second := cloneGapState(t, state).Flights[0]
		second.Callsign = "SECOND"
		second.Slot.Time, second.Slot.Sequence = now.Add(32*time.Minute), 2
		second.Prediction.HoldingFixETA = timePointer(now.Add(12 * time.Minute))
		second.Prediction.RawTETA = now.Add(22 * time.Minute)
		fixed := gapCommandFlight("FIXED", leader.Slot.RunwayGroupID, now.Add(38*time.Minute), 3, aman.StateStable, aman.FreezeManual)
		// The earlier vacancy must fit both the opening time and same-STAR spacing.
		state.RunwayGroups[0].RateEffectiveAt = timePointer(now.Add(20 * time.Minute))
		state.RunwayGroups[0].SameSTARSpacing = &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
		state.Flights = append(state.Flights, second, fixed)
		// An independent hold has no opening before its first inbound.
		// Its failed trial must not invalidate the other runway's repair.
		blocked := cloneGapState(t, state)
		group := aman.RunwayGroupID("ARRIVAL-04R")
		blocked.RunwayGroups[0].ID = group
		blocked.RunwayGroups[0].RateEffectiveAt = timePointer(now.Add(26 * time.Minute))
		state.RunwayGroups = append(state.RunwayGroups, blocked.RunwayGroups[0])
		for _, f := range blocked.Flights {
			f.Callsign = "B" + f.Callsign
			f.SelectedRunwayGroup, f.Slot.RunwayGroupID = &group, group
			if f.FrozenSlot != nil {
				f.FrozenSlot.RunwayGroupID = group
			}
			if f.HoldingClearance != nil {
				f.HoldingClearance.Hold, f.SelectedHolding = "BLOCK", stringPointer("BLOCK-HOLD")
			}
			if f.HoldingStack != nil {
				f.HoldingStack.HoldingID = "BLOCK-HOLD"
			}
			state.Flights = append(state.Flights, f)
		}
		if reversed {
			slices.Reverse(state.Flights)
		}
		for range 2 {
			service.resequence(&state, now)
			for id, minute := range map[aman.Callsign]int{"SAS891": 20, "AUA460": 26, "SECOND": 32, "FIXED": 38} {
				f := stateFlight(t, state, id)
				require.Equal(t, now.Add(time.Duration(minute)*time.Minute), f.Slot.Time, id)
				require.Nil(t, f.Prediction.HoldingPlanBlockedBy)
			}
			require.Equal(t, now.Add(41*time.Minute), stateFlight(t, state, "BSAS891").Slot.Time)
			warnings, err := sequence.CommittedSpacingWarnings(service.sequenceInput(state))
			require.NoError(t, err)
			require.Empty(t, warnings)
			state = cloneGapState(t, state)
		}
	}
}

func TestHoldingRepairPreservesLowerReleaseDuringLevelSettlement(t *testing.T) {
	service, state, now := rebuildApproachStackFixture(t)
	service.deps.Terminal.ApproachRelease = nil
	enableHoldingStackSequence(service)
	upper, lower := &state.Flights[0], &state.Flights[1]
	upper.Slot, lower.Slot = lower.Slot, upper.Slot
	for i := range state.Flights {
		f := &state.Flights[i]
		f.ApproachRelease = nil
		f.HoldingStack.FirstObservedAt = *f.HoldingEpisode.StartedAt
		f.HoldingReleaseBasis.HoldingEntryTime = f.HoldingStack.FirstObservedAt
	}
	clearance := *lower.HoldingClearance
	level := int32(8000)
	clearance.ClearedAltitude = &level
	lower.ReplaceHoldingClearanceAt(&clearance, now)
	require.NotNil(t, lower.PendingHoldingLevel)
	upper.Slot.Sequence, upper.Slot.Time = 4, now.Add(29*time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = timePointer(now.Add(20 * time.Minute))
	state.Flights = append(state.Flights,
		gapCommandFlight("FIXED1", upper.Slot.RunwayGroupID, now.Add(23*time.Minute), 2, aman.StateStable, aman.FreezeManual),
		gapCommandFlight("FIXED2", upper.Slot.RunwayGroupID, now.Add(26*time.Minute), 3, aman.StateStable, aman.FreezeManual),
	)
	t.Run("incomplete stack after settlement", func(t *testing.T) {
		trial := cloneGapState(t, state)
		third := cloneGapState(t, state).Flights[0]
		third.Callsign, third.HoldingEpisode.ID = "THIRD", "THIRD"
		third.HoldingStack.FirstObservedAt = now.Add(-time.Minute)
		third.HoldingEpisode.StartedAt = &third.HoldingStack.FirstObservedAt
		third.HoldingReleaseBasis.HoldingEntryTime = third.HoldingStack.FirstObservedAt
		third.HoldingClearance.ClearedAltitude = nil
		third.Slot.Time, third.Slot.Sequence = now.Add(38*time.Minute), 5
		trial.Flights = append(trial.Flights, third)
		service.resequence(&trial, now.Add(61*time.Second))
		require.True(t, trial.Flights[1].Slot.Time.After(trial.Flights[0].Slot.Time))
		require.Nil(t, trial.Flights[1].Prediction.HoldingPlanBlockedBy)
	})
	t.Run("manual leader with different transit", func(t *testing.T) {
		trial := cloneGapState(t, state)
		a, b := &trial.Flights[0], &trial.Flights[1]
		a.Slot, b.Slot = b.Slot, a.Slot
		a.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: b.Callsign}
		b.HoldingReleaseBasis.PostHoldingTransit = 15 * time.Minute
		service.resequence(&trial, now.Add(time.Second))
		require.True(t, heldStackReleaseAt(*b).After(heldStackReleaseAt(*a)))
	})
	t.Run("pending member already ranked", func(t *testing.T) {
		trial := cloneGapState(t, state)
		trial.Flights[1].HoldingStackReleaseOrder = &aman.HoldingStackReleaseOrder{EpisodeID: lower.HoldingEpisode.ID, Rank: 1}
		service.resequence(&trial, now.Add(61*time.Second))
		require.Equal(t, lower.Slot.Time, trial.Flights[1].Slot.Time)
		require.Equal(t, upper.Slot.Time, trial.Flights[0].Slot.Time)
		require.Nil(t, trial.Flights[1].PendingHoldingLevel)
		require.Equal(t, 2, trial.Flights[0].HoldingStackReleaseOrder.Rank)
	})
	t.Run("entry order without altitude policy", func(t *testing.T) {
		other := &Service{deps: service.deps}
		other.deps.Terminal.STARFamilyPolicies = nil
		trial := cloneGapState(t, state)
		other.resequence(&trial, now.Add(time.Second))
		require.True(t, trial.Flights[1].Slot.Time.After(trial.Flights[0].Slot.Time))
	})
	t.Run("confirmed ranks still apply", func(t *testing.T) {
		trial := cloneGapState(t, state)
		for i := range trial.Flights[:2] {
			f := &trial.Flights[i]
			f.HoldingStackReleaseOrder = &aman.HoldingStackReleaseOrder{EpisodeID: f.HoldingEpisode.ID, Rank: i + 1}
		}
		service.resequence(&trial, now.Add(time.Second))
		require.True(t, trial.Flights[1].Slot.Time.After(trial.Flights[0].Slot.Time))
	})
	for _, offset := range []time.Duration{time.Second, 59 * time.Second, time.Minute, 2 * time.Minute} {
		state = cloneGapState(t, state)
		service.resequence(&state, now.Add(offset))
		upper, lower = &state.Flights[0], &state.Flights[1]
		require.Equal(t, now.Add(20*time.Minute), lower.Slot.Time)
		require.Equal(t, now.Add(29*time.Minute), upper.Slot.Time)
		if offset < time.Minute {
			require.NotNil(t, lower.PendingHoldingLevel)
			require.Nil(t, lower.HoldingStackReleaseOrder)
			require.Equal(t, &upper.Callsign, lower.Prediction.HoldingPlanBlockedBy)
		} else {
			require.Nil(t, lower.PendingHoldingLevel)
			require.Nil(t, lower.Prediction.HoldingPlanBlockedBy)
			require.Equal(t, 1, lower.HoldingStackReleaseOrder.Rank)
			require.Equal(t, 2, upper.HoldingStackReleaseOrder.Rank)
		}
	}
}
