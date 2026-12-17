package operational

import (
	"encoding/json"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/holdingclearance"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/terminal"

	"github.com/stretchr/testify/require"
)

func enableHoldingStackSequence(service *Service) {
	service.deps.Terminal.STARFamilyPolicies = []terminal.STARFamilyPolicy{{
		STARFamily: "STAR", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst,
	}}
}

func denseHoldingStackFixture(t *testing.T, group aman.RunwayGroupID, hold, prefix string) (*Service, aman.AirportState, time.Time) {
	t.Helper()
	service, state, now := rebuildApproachStackFixture(t)
	enableHoldingStackSequence(service)
	service.deps.Terminal.ApproachRelease = nil
	open, closed := now.Add(21*time.Minute), now.Add(33*time.Minute)
	state.RunwayGroups = []aman.RunwayGroupPolicy{{
		ID: group, ActiveRatePerHour: 20, RateEffectiveAt: &open, Closures: []aman.RunwayClosure{{Start: closed}},
	}}
	for i := range state.Flights {
		flight := &state.Flights[i]
		flight.Callsign = prefix + flight.Callsign
		flight.SelectedRunwayGroup, flight.SelectedHolding = &group, &hold
		flight.HoldingStack.HoldingID, flight.HoldingEpisode.HoldingID = hold, hold
		flight.HoldingEpisode.ID = flight.Callsign
		flight.HoldingReleaseBasis.HoldingID, flight.HoldingReleaseBasis.RunwayGroupID = hold, group
		flight.ApproachRelease = nil
		flight.Slot.RunwayGroupID, flight.Slot.Time, flight.Slot.Sequence = group, open.Add(time.Duration(i)*6*time.Minute), 1+i*2
		atFix := now.Add(5 * time.Minute)
		flight.Prediction.HoldingFixETA = &atFix
	}
	for i, name := range []string{"X", "Y"} {
		flight := operationalFlight(prefix+name, group, "OTHER", "M", open.Add(time.Duration(1+i*2)*3*time.Minute))
		flight.State = aman.StateStable
		flight.Slot = &aman.Slot{Time: flight.Prediction.OperationalTETA, RunwayGroupID: group, Sequence: 2 + i*2, Revision: state.Revision}
		state.Flights = append(state.Flights, flight)
	}
	flight := &state.Flights[1]
	clearance := *flight.HoldingClearance
	newLevel := int32(8000)
	clearance.ClearedAltitude = &newLevel
	flight.ReplaceHoldingClearanceAt(&clearance, now)
	return service, state, now
}

func TestHoldingStackReorderExchangesSlotsOnFullRunway(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	upperSlot, lowerSlot := state.Flights[0].Slot.Time, state.Flights[1].Slot.Time
	xSlot, ySlot := state.Flights[2].Slot.Time, state.Flights[3].Slot.Time

	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	require.Nil(t, state.Flights[1].PendingHoldingLevel)
	require.Equal(t, upperSlot, state.Flights[1].Slot.Time)
	require.Equal(t, lowerSlot, state.Flights[0].Slot.Time)
	require.Equal(t, xSlot, state.Flights[2].Slot.Time)
	require.Equal(t, ySlot, state.Flights[3].Slot.Time)
	require.True(t, state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime.Before(state.Flights[0].Prediction.HoldingPlan.ApproachReleaseTime))
}

func TestTIDVUResequencesExistingStackLowestFirst(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "EKCH-TIDVU-PRIMARY-LOW", "")
	config, err := terminal.LoadFile("../../../config/aman/ekch-terminal-2612.json")
	require.NoError(t, err)
	service.deps.Terminal.STARFamilyPolicies = config.STARFamilyPolicies
	service.deps.Terminal.ApproachRelease = config.ApproachRelease
	service.deps.Now = nil
	service.deps.Terminal.ConfigVersion = state.Flights[0].Prediction.ConfigVersion
	for i, callsign := range []aman.Callsign{"FIN4KF", "PVG12F"} {
		flight := &state.Flights[i]
		flight.Callsign = callsign
		flight.SelectedSTARFamily = stringPointer("TIDVU")
		flight.SelectedFeederFix = stringPointer("ESJAH")
		transit := 140 * time.Second
		flight.Prediction.HoldingToFeederTransit = &transit
		flight.LatestObservation.Destination = "EKCH"
		flight.HoldingClearance.Hold, flight.HoldingEpisode.Fix, flight.HoldingReleaseBasis.Fix = "TIDVU", "TIDVU", "TIDVU"
		flight.HoldingStack.FirstObservedAt = *flight.HoldingEpisode.StartedAt
		flight.HoldingReleaseBasis.HoldingEntryTime = flight.HoldingStack.FirstObservedAt
		flight.PendingHoldingLevel = nil
	}
	upperSlot, lowerSlot := state.Flights[0].Slot.Time, state.Flights[1].Slot.Time

	for _, at := range []time.Time{now.Add(7 * time.Minute), now.Add(13 * time.Minute)} {
		state.GeneratedAt = at
		for i := range state.Flights[:2] {
			state.Flights[i].LatestObservation.Surveillance = &aman.SurveillanceFact{ObservedAt: &at}
		}
		service.resequence(&state, at)
		upper, lower := state.Flights[0], state.Flights[1]
		require.Equal(t, upperSlot, lower.Slot.Time)
		require.Equal(t, lowerSlot, upper.Slot.Time)
		require.NotNil(t, lower.HoldingStackReleaseOrder)
		require.Equal(t, 1, lower.HoldingStackReleaseOrder.Rank)
		require.NotNil(t, lower.ApproachRelease)
		if at.Equal(now.Add(13 * time.Minute)) {
			require.NotNil(t, upper.ApproachRelease)
		}
		require.True(t, heldStackReleaseAt(lower).Before(heldStackReleaseAt(upper)))
		require.Empty(t, holdingclearance.BuildReadModel(state).Warnings)
	}
}

func TestCommandOnUnlistedAircraftPreservesListedStackOrder(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	before := cloneGapState(t, state)
	// A new radar-only episode at the same fix must not link this arrival
	// to the listed pair when an FMP changes its runway position.
	other := &state.Flights[2]
	other.SelectedHolding = state.Flights[0].SelectedHolding
	other.HoldingEpisode = &aman.HoldingEpisode{ID: "radar", HoldingID: *other.SelectedHolding, StartedAt: &now}
	require.NotNil(t, aman.ActiveHoldingEpisode(*other))
	require.False(t, other.OnHoldingList(state.Airport))
	invalidateHoldingRebuild(&state, other.Callsign)
	for i := range state.Flights[:2] {
		require.NotNil(t, before.Flights[i].HoldingStackReleaseOrder)
		require.Equal(t, before.Flights[i].HoldingStackReleaseOrder, state.Flights[i].HoldingStackReleaseOrder)
	}
	invalidateHoldingRebuild(&state, state.Flights[0].Callsign)
	require.Nil(t, state.Flights[0].HoldingStackReleaseOrder)
	require.Nil(t, state.Flights[1].HoldingStackReleaseOrder)
}

func TestHoldingStackRecognizesExistingLowestFirstEATs(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	upper, lower := &state.Flights[0], &state.Flights[1]
	lower.PendingHoldingLevel = nil
	lower.HoldingReleaseBasis.PostHoldingTransit = 12 * time.Minute
	for _, flight := range []*aman.AMANFlight{upper, lower} {
		flight.HoldingStack.FirstObservedAt = *flight.HoldingEpisode.StartedAt
		flight.HoldingReleaseBasis.HoldingEntryTime = flight.HoldingStack.FirstObservedAt
		flight.Prediction.HoldingPlan = holdingPlanForFlight(*flight, *flight.Prediction)
	}
	service.checkHoldingPlanOrder(&state, false)
	require.NotNil(t, lower.Prediction.HoldingPlanBlockedBy)
	require.Equal(t, upper.Callsign, *lower.Prediction.HoldingPlanBlockedBy)
	before := cloneGapState(t, state)

	service.resequence(&state, now.Add(18*time.Minute))

	for i, flight := range state.Flights[:2] {
		require.Equal(t, before.Flights[i].Slot, flight.Slot)
		require.Equal(t, heldStackReleaseAt(before.Flights[i]), heldStackReleaseAt(flight))
		require.NotNil(t, flight.HoldingStackReleaseOrder)
		require.Equal(t, 2-i, flight.HoldingStackReleaseOrder.Rank)
		require.Nil(t, flight.Prediction.HoldingPlanBlockedBy)
	}
}

func TestHoldingStackReorderRequiresEnabledSTARFamily(t *testing.T) {
	for _, tt := range []struct {
		name        string
		policies    []terminal.STARFamilyPolicy
		otherFamily *string
	}{
		{name: "disabled", policies: []terminal.STARFamilyPolicy{{STARFamily: "STAR", HoldingSequencePolicy: navdata.HoldingSequenceDisabled}}, otherFamily: stringPointer("STAR")},
		{name: "omitted", policies: []terminal.STARFamilyPolicy{{STARFamily: "STAR"}}, otherFamily: stringPointer("STAR")},
		{name: "unconfigured family", otherFamily: stringPointer("STAR")},
		{name: "missing family", policies: []terminal.STARFamilyPolicy{{STARFamily: "STAR", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst}}},
		{name: "different enabled family", policies: []terminal.STARFamilyPolicy{
			{STARFamily: "STAR", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst},
			{STARFamily: "OTHER", HoldingSequencePolicy: navdata.HoldingSequenceLowestAltitudeFirst},
		}, otherFamily: stringPointer("OTHER")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
			service.deps.Terminal.STARFamilyPolicies = tt.policies
			state.Flights[0].SelectedSTARFamily = tt.otherFamily
			upperSlot, lowerSlot := state.Flights[0].Slot.Time, state.Flights[1].Slot.Time

			changes := service.resequence(&state, now.Add(holdingLevelSettleDelay))

			require.Equal(t, upperSlot, state.Flights[0].Slot.Time)
			require.Equal(t, lowerSlot, state.Flights[1].Slot.Time)
			require.Nil(t, state.Flights[1].HoldingStackReleaseOrder)
			require.NotContains(t, changes.Operations, sequence.Operation{Callsign: "LOW", Kind: "holding_stack_resequence"})
		})
	}
}

func TestHoldingStackReorderUsesEarlierVacancyWhenSlotsCannotBeExchanged(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	state.Flights = state.Flights[:2]
	upper, lower := &state.Flights[0], &state.Flights[1]
	upper.Slot.Time, lower.Slot.Time = now.Add(20*time.Minute), now.Add(30*time.Minute)
	lower.Slot.Sequence = 2
	lower.HoldingReleaseBasis.PostHoldingTransit = 8 * time.Minute
	open, closed := upper.Slot.Time, lower.Slot.Time.Add(time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &open
	reopen := lower.Slot.Time
	state.RunwayGroups[0].Closures = []aman.RunwayClosure{
		{Start: now.Add(24 * time.Minute), End: &reopen},
		{Start: closed},
	}
	// Legacy captures must be removed before the holding-stack calculation.
	for _, flight := range []*aman.AMANFlight{upper, lower} {
		captured, target := *flight.Slot, flight.Slot.Time
		flight.FreezeReason, flight.FrozenAt = aman.FreezeTMA, &now
		flight.FrozenSlot, flight.FrozenOperationalTETA = &captured, &target
	}

	service.resequence(&state, now.Add(12*time.Minute+30*time.Second))

	upper, lower = &state.Flights[0], &state.Flights[1]
	require.Nil(t, lower.PendingHoldingLevel)
	require.Equal(t, open, upper.Slot.Time)
	require.Equal(t, now.Add(23*time.Minute), lower.Slot.Time)
	require.Equal(t, aman.FreezeNone, lower.FreezeReason)
	require.Nil(t, lower.FrozenSlot)
	require.Equal(t, now.Add(15*time.Minute), heldStackReleaseAt(*lower))
	require.Equal(t, now.Add(16*time.Minute), heldStackReleaseAt(*upper))
}

func earlierHoldingStackVacanciesFixture(t *testing.T) (*Service, aman.AirportState, time.Time) {
	t.Helper()
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	_, extra, _ := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "MIDDLE-")
	middle := extra.Flights[0]
	level := int32(10000)
	middle.HoldingClearance.ClearedAltitude = &level
	started := now.Add(-10 * time.Minute)
	middle.HoldingEpisode.StartedAt = &started
	state.Flights = []aman.AMANFlight{state.Flights[0], middle, state.Flights[1]}

	open := now.Add(20 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &open
	reopenMiddle, reopenLower := now.Add(33*time.Minute), now.Add(39*time.Minute)
	state.RunwayGroups[0].Closures = []aman.RunwayClosure{
		{Start: now.Add(29 * time.Minute), End: &reopenMiddle},
		{Start: now.Add(34 * time.Minute), End: &reopenLower},
		{Start: now.Add(40 * time.Minute)},
	}
	for i, at := range []time.Time{open, reopenMiddle, reopenLower} {
		flight := &state.Flights[i]
		flight.HoldingReleaseBasis.PostHoldingTransit = []time.Duration{4 * time.Minute, 13 * time.Minute, 15 * time.Minute}[i]
		flight.Slot.Time, flight.Slot.Sequence = at, i+1
		// Keep the previous release order until the pending level change
		// settles. A TMA freeze cannot reserve these holding slots.
		level := flight.HoldingClearance.ClearedAltitude
		if flight.PendingHoldingLevel != nil {
			level = flight.PendingHoldingLevel.Previous
		}
		flight.HoldingReleaseReservation = &aman.HoldingReleaseReservation{
			CommandID: "previous", EpisodeID: flight.HoldingEpisode.ID, HoldingID: *flight.SelectedHolding, Level: int(*level), Rank: i + 1,
		}
	}

	return service, state, now
}

func TestHoldingStackReorderAllocatesEarlierVacanciesInReleaseOrder(t *testing.T) {
	service, state, now := earlierHoldingStackVacanciesFixture(t)
	service.resequence(&state, now.Add(10*time.Minute))
	require.Nil(t, state.Flights[2].PendingHoldingLevel)
	require.Equal(t, now.Add(20*time.Minute), state.Flights[0].Slot.Time)
	require.Equal(t, now.Add(28*time.Minute+time.Second), state.Flights[1].Slot.Time)
	require.Equal(t, now.Add(25*time.Minute+time.Second), state.Flights[2].Slot.Time)
	require.Equal(t, now.Add(15*time.Minute+time.Second), heldStackReleaseAt(state.Flights[1]))
	require.Equal(t, now.Add(10*time.Minute+time.Second), heldStackReleaseAt(state.Flights[2]))
}

func TestHoldingStackAllocatorRetainsUnrelatedSameRunwayConflict(t *testing.T) {
	service, state, now := earlierHoldingStackVacanciesFixture(t)
	policy := &state.RunwayGroups[0]
	firstAt, secondAt := now.Add(45*time.Minute), now.Add(46*time.Minute)
	policy.Closures[len(policy.Closures)-1].End = &firstAt
	policy.Closures = append(policy.Closures, aman.RunwayClosure{Start: now.Add(47 * time.Minute)})
	first := protectedOperationalFlight("FIXED-LEAD", policy.ID, "OTHER", "M", firstAt, 4, aman.FreezeManual)
	second := protectedOperationalFlight("FIXED-TRAIL", policy.ID, "OTHER", "M", secondAt, 5, aman.FreezeManual)
	firstSlot, secondSlot := *first.FrozenSlot, *second.FrozenSlot
	first.Slot, second.Slot = &firstSlot, &secondSlot
	state.Flights = append(state.Flights, first, second)
	at := now.Add(10 * time.Minute)
	baseline, _, err := sequence.GenerateWithVacancyPromotions(service.sequenceInput(state), nil, at)
	require.NoError(t, err)
	require.True(t, baseline.HasConflicts())
	require.True(t, baseline.CanCommit())

	changes := service.resequence(&state, at)

	require.Nil(t, state.Flights[2].PendingHoldingLevel)
	require.Equal(t, now.Add(20*time.Minute), state.Flights[0].Slot.Time)
	require.Equal(t, now.Add(28*time.Minute+time.Second), state.Flights[1].Slot.Time)
	require.Equal(t, now.Add(25*time.Minute+time.Second), state.Flights[2].Slot.Time)
	require.Equal(t, firstAt, state.Flights[3].Slot.Time)
	require.Equal(t, secondAt, state.Flights[4].Slot.Time)
	require.Contains(t, changes.Operations, sequence.Operation{Callsign: state.Flights[2].Callsign, Kind: "holding_stack_resequence"})
}

func TestHoldingStackReorderPreservesOnlyCommittedVacancyPromotions(t *testing.T) {
	for _, tt := range []struct {
		name string
		keep bool
	}{
		{name: "promoted slot retained", keep: true},
		{name: "promoted slot replaced"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
			if tt.keep {
				level := int32(6000)
				state.Flights[0].HoldingClearance.ClearedAltitude = &level
			}
			service.refreshHoldingPlans(&state)
			destination := *state.Flights[1].Slot
			source := destination
			source.Time = source.Time.Add(3 * time.Minute)
			promotion := sequence.VacancyPromotion{Callsign: state.Flights[1].Callsign, From: source, To: destination}
			gapFill := sequence.Operation{Callsign: promotion.Callsign, Kind: "gap_fill"}
			changes := sequenceChanges{Promotions: []sequence.VacancyPromotion{promotion}, Operations: []sequence.Operation{gapFill}}

			service.applySettledHoldingStackOrders(&state, now.Add(holdingLevelSettleDelay), "", &changes)

			require.Nil(t, state.Flights[1].PendingHoldingLevel)
			if tt.keep {
				require.Equal(t, []sequence.VacancyPromotion{promotion}, changes.Promotions)
				require.Equal(t, "aman.queue_promotion", vacancyPromotionAuditEntries(changes)[0].Category)
				require.Contains(t, changes.Operations, gapFill)
			} else {
				require.Empty(t, changes.Promotions)
				require.NotContains(t, changes.Operations, gapFill)
			}
		})
	}
}

func TestHoldingStackReorderAuditsOnlyPromotionsThatKeepTheirDestination(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	// X has vacated the slot before LOW. Ordinary resequencing advances LOW
	// and Y into successive vacancies before the settled order swaps LOW.
	state.Flights = append(state.Flights[:2], state.Flights[3])
	at := now.Add(holdingLevelSettleDelay)
	lower, independent := state.Flights[1].Callsign, state.Flights[2].Callsign
	baseline := cloneGapState(t, state)
	ordinary, allocated := service.resequenceCurrent(&baseline, at, nil, "")
	require.True(t, allocated)
	require.Len(t, ordinary.Promotions, 2)
	require.Equal(t, lower, ordinary.Promotions[0].Callsign)
	require.Equal(t, now.Add(24*time.Minute), ordinary.Promotions[0].To.Time)
	require.Equal(t, independent, ordinary.Promotions[1].Callsign)

	changes := service.resequence(&state, at)

	require.Nil(t, state.Flights[1].PendingHoldingLevel)
	require.Equal(t, now.Add(21*time.Minute), state.Flights[1].Slot.Time)
	require.Equal(t, ordinary.Promotions[1].To.Time, state.Flights[2].Slot.Time)
	require.Equal(t, []sequence.VacancyPromotion{ordinary.Promotions[1]}, changes.Promotions)

	var promoted []aman.Callsign
	var operations []sequence.Operation
	for _, audit := range vacancyPromotionAuditEntries(changes) {
		var details struct {
			Callsign  aman.Callsign `json:"callsign"`
			Operation string        `json:"operation"`
		}
		switch audit.Category {
		case "aman.queue_promotion":
			require.NoError(t, json.Unmarshal(audit.Payload, &details))
			promoted = append(promoted, details.Callsign)
		case "aman.sequence_operation":
			require.NoError(t, json.Unmarshal(audit.Payload, &details))
			operations = append(operations, sequence.Operation{Callsign: details.Callsign, Kind: details.Operation})
		}
	}
	require.Equal(t, []aman.Callsign{independent}, promoted)
	require.NotContains(t, operations, sequence.Operation{Callsign: lower, Kind: "vacancy_promotion"})
	require.Contains(t, operations, sequence.Operation{Callsign: lower, Kind: "holding_stack_resequence"})
	require.Contains(t, operations, sequence.Operation{Callsign: independent, Kind: "vacancy_promotion"})
	require.Equal(t, "holding_stack_resequence", state.Flights[1].Slot.Reason)
	require.Equal(t, string(sequence.ReasonQueuePromotion), state.Flights[2].Slot.Reason)
}

func TestHoldingStackReorderUsesCurrentReleaseReadiness(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	upperSlot, lowerSlot := state.Flights[0].Slot.Time, state.Flights[1].Slot.Time
	nextLap := now.Add(20 * time.Minute)
	state.Flights[1].Prediction.HoldingFixETA = &nextLap

	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	require.Nil(t, state.Flights[1].PendingHoldingLevel)
	require.Equal(t, upperSlot, state.Flights[1].Slot.Time)
	require.Equal(t, lowerSlot, state.Flights[0].Slot.Time)
	wantRelease := upperSlot.Add(-4 * time.Minute)
	require.True(t, wantRelease.Before(nextLap))
	require.Equal(t, wantRelease, state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime)
}

func TestHoldingStackReordersDespiteInfeasibleIndependentStack(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "GOOD-HOLD", "GOOD-")
	_, blocked, _ := denseHoldingStackFixture(t, "ARRIVAL-04R", "BAD-HOLD", "BAD-")
	// The earlier holder's longer transit makes both EATs equal after a
	// slot exchange. With no other runway opportunities, this order is invalid.
	blocked.Flights[0].HoldingReleaseBasis.PostHoldingTransit = 10 * time.Minute
	state.Flights = append(state.Flights, blocked.Flights...)
	state.RunwayGroups = append(state.RunwayGroups, blocked.RunwayGroups...)
	beforeBlocked := blocked.Flights[0].Slot.Time

	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	require.Nil(t, state.Flights[1].PendingHoldingLevel)
	require.True(t, state.Flights[1].Slot.Time.Before(state.Flights[0].Slot.Time))
	require.NotNil(t, state.Flights[5].PendingHoldingLevel)
	require.Nil(t, state.Flights[5].HoldingStackReleaseOrder)
	require.Equal(t, beforeBlocked, state.Flights[4].Slot.Time)
	require.True(t, state.Flights[4].Slot.Time.Before(state.Flights[5].Slot.Time))
}

func TestHoldingStackReordersDespiteConflictOnAnotherRunway(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "GOOD-HOLD", "GOOD-")
	_, conflict, _ := denseHoldingStackFixture(t, "ARRIVAL-04R", "BAD-HOLD", "BAD-")
	x, y := conflict.Flights[2], conflict.Flights[3]
	y.Slot.Time = x.Slot.Time
	for _, flight := range []*aman.AMANFlight{&x, &y} {
		flight.FreezeReason, flight.FrozenAt = aman.FreezeManual, &now
		flight.FrozenOperationalTETA = &flight.Prediction.OperationalTETA
		flight.FrozenSlot = retargetSlot(flight.Slot, flight.Slot.RunwayGroupID)
	}
	state.Flights = append(state.Flights, x, y)
	state.RunwayGroups = append(state.RunwayGroups, conflict.RunwayGroups...)

	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	require.Nil(t, state.Flights[1].PendingHoldingLevel)
	require.True(t, state.Flights[1].Slot.Time.Before(state.Flights[0].Slot.Time))
	require.Equal(t, x.Slot.Time, state.Flights[4].Slot.Time)
	require.Equal(t, y.Slot.Time, state.Flights[5].Slot.Time)
}

func addAcceptedHoldingStackAnchor(t *testing.T, state *aman.AirportState, now time.Time, level int32) {
	t.Helper()
	_, anchorState, _ := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "ANCHOR-")
	anchor := anchorState.Flights[0]
	anchor.HoldingClearance.ClearedAltitude = &level
	open := now.Add(18 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &open
	anchor.Slot.Time = open
	for i := range state.Flights {
		state.Flights[i].Slot.Sequence++
	}
	anchor.Prediction.HoldingPlan = holdingPlanForFlight(anchor, *anchor.Prediction)
	releaseAt := anchor.Prediction.HoldingPlan.ApproachReleaseTime
	anchor.ApproachRelease = &aman.ApproachReleaseReservation{
		HoldingID: *anchor.SelectedHolding, ReleaseAt: releaseAt, Transit: 4 * time.Minute,
	}
	state.Flights = append(state.Flights, anchor)
}

func TestHoldingStackReordersPeersBehindAcceptedRelease(t *testing.T) {
	for _, test := range []struct {
		name       string
		level      int32
		releaseDue bool
	}{
		{name: "lowest cleared level", level: 6000},
		{name: "highest cleared level", level: 13000},
		{name: "accepted release already due", level: 6000, releaseDue: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
			addAcceptedHoldingStackAnchor(t, &state, now, test.level)
			anchor := &state.Flights[4]
			slotAt, releaseAt := anchor.Slot.Time, anchor.ApproachRelease.ReleaseAt
			at := now.Add(holdingLevelSettleDelay)
			if test.releaseDue {
				at = releaseAt
				anchor.Prediction.GeneratedAt = at
				require.True(t, promotionNotBefore(*anchor).After(slotAt))
			}

			service.resequence(&state, at)
			require.Nil(t, state.Flights[1].PendingHoldingLevel)
			require.True(t, state.Flights[1].Slot.Time.Before(state.Flights[0].Slot.Time))
			require.Equal(t, slotAt, state.Flights[4].Slot.Time)
			require.Equal(t, releaseAt, state.Flights[4].ApproachRelease.ReleaseAt)
			require.True(t, releaseAt.Before(state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime))
			require.Equal(t, 1, state.Flights[4].HoldingStackReleaseOrder.Rank)
		})
	}
}

func TestHoldingStackFeederETAEditsPreservePeersPendingLevel(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	pending := state.Flights[1].PendingHoldingLevel
	for i := range state.Flights[:2] {
		flight := &state.Flights[i]
		flight.HoldingStackReleaseOrder = &aman.HoldingStackReleaseOrder{EpisodeID: flight.HoldingEpisode.ID, Rank: i + 1}
	}
	auth := aman.CommandContext{ReceivedAt: now.Add(20 * time.Second)}
	set, err := service.SetManualFeederETA(auth, aman.SetManualFeederETACommand{
		Metadata: aman.CommandMetadata{CommandID: "set-feeder"}, Callsign: "UPPER", FeederETA: now.Add(15 * time.Minute),
	})
	require.NoError(t, err)
	change, err := set(state)
	require.NoError(t, err)
	require.Equal(t, pending, change.State.Flights[1].PendingHoldingLevel)
	require.NotNil(t, change.State.Flights[1].HoldingStackReleaseOrder)

	auth.ReceivedAt = now.Add(40 * time.Second)
	reset, err := service.ResetManualFeederETA(auth, aman.ResetManualFeederETACommand{
		Metadata: aman.CommandMetadata{CommandID: "reset-feeder"}, Callsign: "UPPER",
	})
	require.NoError(t, err)
	change, err = reset(change.State)
	require.NoError(t, err)
	require.Equal(t, pending, change.State.Flights[1].PendingHoldingLevel)
	service.resequence(&change.State, now.Add(holdingLevelSettleDelay))
	require.Nil(t, change.State.Flights[1].PendingHoldingLevel)
	require.True(t, change.State.Flights[1].Slot.Time.Before(change.State.Flights[0].Slot.Time))
}

func TestHoldingStackMatchesFullRunwaySlotsByReleaseTime(t *testing.T) {
	service, state, now := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "")
	_, extra, _ := denseHoldingStackFixture(t, "ARRIVAL-22L", "LUGAS-HOLD", "THIRD-")
	third := extra.Flights[0]
	level := int32(14000)
	third.HoldingClearance.ClearedAltitude = &level
	state.Flights = append(state.Flights[:2], third)
	closed := now.Add(30 * time.Minute)
	state.RunwayGroups[0].Closures[0].Start = closed
	for i, transit := range []time.Duration{11 * time.Minute, 7 * time.Minute, 5 * time.Minute} {
		flight := &state.Flights[i]
		flight.Slot.Time, flight.Slot.Sequence = now.Add(time.Duration(21+3*i)*time.Minute), i+1
		flight.HoldingReleaseBasis.PostHoldingTransit = transit
	}

	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	require.Nil(t, state.Flights[1].PendingHoldingLevel)
	for i, minutes := range []time.Duration{27, 21, 24} {
		require.Equal(t, now.Add(minutes*time.Minute), state.Flights[i].Slot.Time)
	}
	for i, minutes := range []time.Duration{16, 14, 19} {
		require.Equal(t, now.Add(minutes*time.Minute), state.Flights[i].Prediction.HoldingPlan.ApproachReleaseTime)
	}
}

func TestPendingHoldingLevelKeepsRebuiltApproachEligible(t *testing.T) {
	service, state, now := rebuildApproachStackFixture(t)
	upper, lower := &state.Flights[0], &state.Flights[1]
	upperLevel := int32(8000)
	upper.HoldingClearance.ClearedAltitude = &upperLevel
	for i := range state.Flights {
		flight := &state.Flights[i]
		flight.HoldingReleaseReservation = &aman.HoldingReleaseReservation{
			CommandID: "rebuild", EpisodeID: flight.HoldingEpisode.ID, HoldingID: *flight.SelectedHolding,
			Level: int(*flight.HoldingClearance.ClearedAltitude), Rank: i + 1,
		}
	}
	original := *upper.HoldingClearance
	wrong := original
	wrongLevel := int32(13000)
	wrong.ClearedAltitude = &wrongLevel
	upper.ReplaceHoldingClearanceAt(&wrong, now)
	require.NotNil(t, upper.PendingHoldingLevel)
	service.checkHoldingPlanOrder(&state, true)
	require.Nil(t, upper.Prediction.HoldingPlanBlockedBy)
	require.Nil(t, lower.Prediction.HoldingPlanBlockedBy)

	upper.ReplaceHoldingClearanceAt(&original, now.Add(30*time.Second))
	require.Nil(t, upper.PendingHoldingLevel)
	service.checkHoldingPlanOrder(&state, true)
	require.Nil(t, upper.Prediction.HoldingPlanBlockedBy)
	require.Nil(t, lower.Prediction.HoldingPlanBlockedBy)
}

func TestHoldingStackResequencesAfterClearedLevelSettles(t *testing.T) {
	service, state, now := rebuildApproachStackFixture(t)
	enableHoldingStackSequence(service)
	for i := range state.Flights {
		state.Flights[i].ApproachRelease = nil
	}
	open := now.Add(10 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &open
	unrelated := state.Flights[0]
	unrelated.Callsign = "OUTSIDE"
	unrelated.SelectedHolding, unrelated.HoldingClearance, unrelated.HoldingStack, unrelated.HoldingEpisode, unrelated.HoldingReleaseBasis = nil, nil, nil, nil, nil
	prediction := *unrelated.Prediction
	prediction.HoldingFixETA, prediction.HoldingPlan = nil, nil
	unrelated.Prediction = &prediction
	slot := *unrelated.Slot
	slot.Time, slot.Sequence = now.Add(40*time.Minute), 3
	unrelated.Slot, unrelated.ManualOrder = &slot, &slot.Sequence
	state.Flights = append(state.Flights, unrelated)
	setHoldingLevel := func(flight *aman.AMANFlight, level int32, at time.Time) {
		clearance := *flight.HoldingClearance
		clearance.ClearedAltitude, clearance.ObservedAt = &level, at.Add(-2*time.Minute)
		flight.ReplaceHoldingClearanceAt(&clearance, at)
	}
	setHoldingLevel(&state.Flights[1], 9000, now)
	service.resequence(&state, now.Add(30*time.Second))
	require.True(t, state.Flights[0].Slot.Time.Before(state.Flights[1].Slot.Time))
	require.NotNil(t, state.Flights[1].PendingHoldingLevel)

	setHoldingLevel(&state.Flights[1], 8000, now.Add(40*time.Second))
	service.resequence(&state, now.Add(time.Minute))
	require.True(t, state.Flights[0].Slot.Time.Before(state.Flights[1].Slot.Time))
	require.NotNil(t, state.Flights[1].PendingHoldingLevel)

	setHoldingLevel(&state.Flights[1], 8000, now.Add(70*time.Second))
	service.resequence(&state, now.Add(100*time.Second))
	upper, lower := state.Flights[0], state.Flights[1]
	require.Nil(t, lower.PendingHoldingLevel)
	require.NotNil(t, lower.HoldingStackReleaseOrder)
	require.Equal(t, 1, lower.HoldingStackReleaseOrder.Rank)
	require.True(t, lower.Prediction.HoldingPlan.ApproachReleaseTime.Before(upper.Prediction.HoldingPlan.ApproachReleaseTime))
	require.True(t, lower.Slot.Time.Before(upper.Slot.Time))
	require.Equal(t, slot.Time, state.Flights[2].Slot.Time)
	require.Nil(t, state.Flights[2].HoldingStackReleaseOrder)

	service.resequence(&state, now.Add(101*time.Second))
	require.True(t, state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime.Before(state.Flights[0].Prediction.HoldingPlan.ApproachReleaseTime))
}

func TestSettledHoldingOrderPrecedesNewApproachReservation(t *testing.T) {
	for _, command := range []string{"reconcile", "lock", "unlock", "rate"} {
		t.Run(command, func(t *testing.T) {
			for _, committed := range []bool{false, true} {
				name := "new release"
				if committed {
					name = "committed release"
				}
				t.Run(name, func(t *testing.T) {
					testSettledHoldingOrderPrecedesNewApproachReservation(t, command, committed, false)
				})
			}
		})
	}
	t.Run("rate with active holds inside TMA", func(t *testing.T) {
		testSettledHoldingOrderPrecedesNewApproachReservation(t, "rate", false, true)
	})
}

func testSettledHoldingOrderPrecedesNewApproachReservation(t *testing.T, command string, committed, insideTMA bool) {
	t.Helper()
	service, state, now := rebuildApproachStackFixture(t)
	enableHoldingStackSequence(service)
	reservation := *state.Flights[0].ApproachRelease
	at := now.Add(holdingLevelSettleDelay)
	observed := at.Add(-time.Second)
	clock := observed
	service.deps.Now = func() time.Time { return clock }
	open := at.Add(16 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &open
	for i := range state.Flights {
		flight := &state.Flights[i]
		flight.ApproachRelease = nil
		flight.LatestObservation.Surveillance = &aman.SurveillanceFact{ObservedAt: &observed}
		if !insideTMA {
			flight.TMAEntry.LastContainment = aman.TMAOutside
		}
		flight.HoldingStack.FirstObservedAt = *flight.HoldingEpisode.StartedAt
		flight.HoldingReleaseBasis.HoldingEntryTime = flight.HoldingStack.FirstObservedAt
		flight.Prediction.HoldingFixETA = &now
		flight.Slot.Time = open.Add(time.Duration(i) * 3 * time.Minute)
		flight.Prediction.HoldingPlan = holdingPlanForFlight(*flight, *flight.Prediction)
	}
	lower := &state.Flights[1]
	clearance := *lower.HoldingClearance
	level := int32(8000)
	clearance.ClearedAltitude = &level
	lower.ReplaceHoldingClearanceAt(&clearance, now)
	service.resequence(&state, clock)
	require.NotNil(t, state.Flights[1].PendingHoldingLevel)
	require.Nil(t, state.Flights[0].ApproachRelease)
	require.Nil(t, state.Flights[1].ApproachRelease)

	if committed {
		upper := &state.Flights[0]
		reservation.ReleaseAt, reservation.AdditionalApproachTime = at.Add(2*time.Minute), 10*time.Minute
		upper.ApproachRelease = &reservation
		plan := upper.Prediction.HoldingPlan
		plan.ApproachReleaseTime, plan.AdditionalApproachTime = reservation.ReleaseAt, reservation.AdditionalApproachTime
		plan.ExpectedHoldingDuration = plan.ApproachReleaseTime.Sub(plan.HoldingEntryTime)
	}
	clock = at
	auth := aman.CommandContext{ReceivedAt: at}
	metadata := aman.CommandMetadata{CommandID: command, ExpectedRevision: state.Revision}
	group := state.RunwayGroups[0].ID
	var mutation sequence.CommandMutation
	var err error
	switch command {
	case "reconcile":
		service.resequence(&state, at)
	case "lock", "unlock":
		targetAt := open.Add(18 * time.Minute)
		target := operationalFlight("UNRELATED", group, "OTHER", "M", targetAt)
		target.State = aman.StateStable
		target.Slot = &aman.Slot{RunwayGroupID: group, Time: targetAt, Sequence: 3, Revision: state.Revision}
		if command == "lock" {
			mutation, err = service.LockFlight(auth, aman.LockFlightCommand{Metadata: metadata, Callsign: target.Callsign})
		} else {
			target.FreezeReason, target.FrozenAt, target.FrozenSlot, target.FrozenOperationalTETA = aman.FreezeManual, &now, target.Slot, &targetAt
			mutation, err = service.UnlockFlight(auth, aman.UnlockFlightCommand{Metadata: metadata, Callsign: target.Callsign})
		}
		state.Flights = append(state.Flights, target)
	case "rate":
		mutation, err = service.SetRate(auth, aman.SetRateCommand{Metadata: metadata, RunwayGroupID: group, ArrivalsPerHour: 30, EffectiveAt: open.Add(20 * time.Minute)})
	}
	require.NoError(t, err)
	if mutation != nil {
		change, err := mutation(state)
		require.NoError(t, err)
		require.True(t, change.Changed)
		state = change.State
	}

	upper, lower := &state.Flights[0], &state.Flights[1]
	if committed {
		require.NotNil(t, upper.ApproachRelease)
		require.Equal(t, at.Add(2*time.Minute), upper.ApproachRelease.ReleaseAt)
		require.Nil(t, lower.ApproachRelease)
		require.Equal(t, open, upper.Slot.Time)
		require.Equal(t, open.Add(3*time.Minute), lower.Slot.Time)
		return
	}
	require.Nil(t, upper.ApproachRelease)
	require.NotNil(t, lower.ApproachRelease)
	require.Equal(t, at.Add(2*time.Minute), lower.ApproachRelease.ReleaseAt)
	require.Nil(t, lower.PendingHoldingLevel)
	require.True(t, lower.Slot.Time.Before(upper.Slot.Time))
}

func TestHoldingStackReorderWaitsForAcceptedApproachRelease(t *testing.T) {
	service, state, now := rebuildApproachStackFixture(t)
	enableHoldingStackSequence(service)
	accepted := state.Flights[0].ApproachRelease.ReleaseAt
	flight := &state.Flights[1]
	clearance := *flight.HoldingClearance
	level := int32(8000)
	clearance.ClearedAltitude, clearance.ObservedAt = &level, now
	flight.ReplaceHoldingClearance(&clearance)
	service.resequence(&state, now.Add(holdingLevelSettleDelay))
	require.NotNil(t, state.Flights[1].PendingHoldingLevel)
	require.Nil(t, state.Flights[1].HoldingStackReleaseOrder)
	require.Equal(t, accepted, state.Flights[0].ApproachRelease.ReleaseAt)
	require.True(t, state.Flights[0].Prediction.HoldingPlan.ApproachReleaseTime.Before(state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime))
}

func TestHoldingStackLevelCorrectionCancelsPendingReorder(t *testing.T) {
	service, state, now := rebuildApproachStackFixture(t)
	flight := &state.Flights[1]
	original := *flight.HoldingClearance
	wrong := original
	level := int32(8000)
	wrong.ClearedAltitude, wrong.ObservedAt = &level, now
	flight.ReplaceHoldingClearance(&wrong)
	require.NotNil(t, flight.PendingHoldingLevel)

	original.ObservedAt = now.Add(30 * time.Second)
	flight.ReplaceHoldingClearance(&original)
	require.Nil(t, flight.PendingHoldingLevel)
	service.resequence(&state, now.Add(2*time.Minute))
	require.True(t, state.Flights[0].Slot.Time.Before(state.Flights[1].Slot.Time))
	require.Nil(t, state.Flights[1].HoldingStackReleaseOrder)
}
