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
