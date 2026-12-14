package operational

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/terminal"
	"github.com/stretchr/testify/require"
)

func TestDesequenceAndResumeAreAuditedDurableAndEarliestLegal(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	target := dispositionFlight("DSEQ", group, now, now.Add(-3*time.Minute), 1)
	target.Lifecycle = &aman.LifecycleState{EnteredAt: now.Add(-time.Hour), Reason: aman.LifecycleReasonStableHorizon, LastEventID: "stable", LastEventFingerprint: "test", LastEventAt: now.Add(-time.Minute)}
	leader := dispositionFlight("LEAD", group, now.Add(6*time.Minute), now.Add(6*time.Minute), 2)
	leader.FreezeReason = aman.FreezeManual
	leader.FrozenAt, leader.FrozenOperationalTETA = timePointer(now), timePointer(now.Add(6*time.Minute))
	leader.FrozenSlot = retargetSlot(leader.Slot, group)
	repository := dispositionRepository(now, group, target, leader)
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	desequence := aman.DesequenceFlightCommand{Metadata: aman.CommandMetadata{CommandID: "dseq-1", ExpectedRevision: 5}, Callsign: target.Callsign}

	accepted, err := actions.DesequenceFlight(context.Background(), auth, desequence)
	require.NoError(t, err)
	require.True(t, accepted.Changed)
	require.Equal(t, aman.SequenceDispositionDesequenced, repository.state.Flights[0].SequenceDisposition)
	require.Equal(t, target.Slot.Time, repository.state.Flights[0].Slot.Time, "DSEQ must retain its former slot as non-capacity history")
	require.Equal(t, target.Slot.Sequence, repository.state.Flights[0].Slot.Sequence)
	require.Equal(t, target.Lifecycle, repository.state.Flights[0].Lifecycle)
	require.Len(t, repository.state.Flights, 2)

	restarted := dispositionActions(t, repository, now.Add(time.Second))
	retry, err := restarted.DesequenceFlight(context.Background(), auth, desequence)
	require.NoError(t, err)
	require.True(t, retry.Duplicate)
	require.Equal(t, accepted.Outcome, retry.Outcome)
	require.Len(t, repository.commits, 1)

	_, err = restarted.ResumeFlight(context.Background(), auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "stale-resume", ExpectedRevision: 5}, Callsign: target.Callsign,
	})
	requireDomainErrorClass(t, err, aman.ErrorRevisionConflict)

	auth.ReceivedAt = now.Add(2 * time.Second)
	resumed, err := restarted.ResumeFlight(context.Background(), auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "resume-1", ExpectedRevision: 6}, Callsign: target.Callsign,
	})
	require.NoError(t, err)
	require.True(t, resumed.Changed)
	require.Equal(t, aman.SequenceDispositionActive, repository.state.Flights[0].SequenceDisposition)
	require.Equal(t, now.Add(9*time.Minute), repository.state.Flights[0].Slot.Time, "resume must skip the GAP and satisfy wake spacing without extra STAR spacing in light traffic")
	require.NotEqual(t, target.Slot.Time, repository.state.Flights[0].Slot.Time, "former slot must not be reserved")
	require.Len(t, repository.state.Flights, 2)

	var audit map[string]any
	require.NoError(t, json.Unmarshal(repository.commits[1].AuditRecords[0].Payload, &audit))
	require.Equal(t, "desequenced", audit["before_disposition"])
	require.Equal(t, "active", audit["after_disposition"])
	require.NotNil(t, audit["before_slot"])
	require.NotNil(t, audit["after_slot"])
	require.Equal(t, auth.Actor, audit["actor"])
}

func TestDesequenceAuditsAutomaticSuperstablePromotion(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	source := dispositionFlight("SOURCE", group, now.Add(3*time.Minute), now.Add(3*time.Minute), 1)
	target := dispositionFlight("TARGET", group, now.Add(3*time.Minute), now.Add(9*time.Minute), 2)
	target.FreezeReason = aman.FreezeSuperstable
	target.FrozenAt, target.FrozenOperationalTETA = timePointer(now), timePointer(now.Add(3*time.Minute))
	target.FrozenSlot = retargetSlot(target.Slot, group)
	state := aman.AirportState{
		Airport: "EKCH", Revision: 5,
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 20, RateEffectiveAt: &now}},
		Flights:      []aman.AMANFlight{source, target},
	}
	service := &Service{deps: Dependencies{Terminal: terminal.Configuration{RunwayGroups: []terminal.RunwayGroup{{ID: group}}}}}
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	mutation, err := service.DesequenceFlight(auth, aman.DesequenceFlightCommand{Callsign: source.Callsign})
	require.NoError(t, err)
	change, err := mutation(state)
	require.NoError(t, err)
	require.Equal(t, now.Add(3*time.Minute), change.State.Flights[1].Slot.Time)
	require.Equal(t, []string{"aman.desequence_flight", "aman.queue_promotion"}, []string{change.Audit[0].Category, change.Audit[1].Category})

	source.Lifecycle = &aman.LifecycleState{EnteredAt: now.Add(-time.Hour), Reason: aman.LifecycleReasonStableHorizon,
		LastEventID: "stable", LastEventFingerprint: "test", LastEventAt: now.Add(-time.Minute)}
	state.Flights[0] = source
	remove, err := service.RemoveFlight(auth, aman.RemoveFlightCommand{Metadata: aman.CommandMetadata{CommandID: "remove-source"}, Callsign: source.Callsign})
	require.NoError(t, err)
	change, err = remove(state)
	require.NoError(t, err)
	require.Equal(t, now.Add(3*time.Minute), change.State.Flights[1].Slot.Time)
	require.Equal(t, []string{"aman.remove_flight", "aman.queue_promotion"}, []string{change.Audit[0].Category, change.Audit[1].Category})
}

func TestResumeNoCapacityRollsBackAtomically(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	flight := dispositionFlight("DSEQ", group, now, now.Add(-3*time.Minute), 1)
	flight.SequenceDisposition = aman.SequenceDispositionDesequenced
	repository := dispositionRepository(now, group, flight)
	repository.state.RunwayGroups[0].RateSchedule = nil
	repository.state.RunwayGroups[0].ActiveRatePerHour = 0
	before := repository.state
	actions := dispositionActions(t, repository, now)

	_, err := actions.ResumeFlight(context.Background(), aman.CommandContext{
		Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now,
	}, aman.ResumeFlightCommand{Metadata: aman.CommandMetadata{CommandID: "no-capacity", ExpectedRevision: 5}, Callsign: flight.Callsign})
	requireDomainErrorClass(t, err, aman.ErrorInvalidTransition)
	require.Equal(t, before, repository.state)
	require.Empty(t, repository.commits)
}

func TestRateReductionReschedulesFrozenOutsideTMAAndAllowsResume(t *testing.T) {
	now := time.Date(2026, time.November, 30, 20, 52, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	leadAt := now.Add(time.Minute)
	trailAt := leadAt.Add(82 * time.Second)
	lead := dispositionFlight("LEAD", group, leadAt, leadAt, 1)
	trail := dispositionFlight("TRAIL", group, trailAt, trailAt, 2)
	outsideAt := trailAt.Add(82 * time.Second)
	outside := dispositionFlight("OUTSIDE", group, outsideAt, outsideAt, 3)
	nextAt := outsideAt.Add(82 * time.Second)
	next := dispositionFlight("NEXT", group, nextAt, nextAt, 4)
	lead.FreezeReason, trail.FreezeReason = aman.FreezeSuperstable, aman.FreezeTMA
	lead.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
	outside.FreezeReason, next.FreezeReason = aman.FreezeManual, aman.FreezeSuperstable
	wake := "M"
	for _, flight := range []*aman.AMANFlight{&lead, &trail, &outside, &next} {
		flight.UpdatedAt = now
		flight.FrozenAt, flight.FrozenOperationalTETA = &now, &flight.Prediction.OperationalTETA
		flight.FrozenSlot = retargetSlot(flight.Slot, group)
		flight.LatestObservation = &aman.FlightObservation{
			Callsign: flight.Callsign, Origin: "ENGM", Destination: "EKCH",
			WakeCategory: &wake, SourceStatus: aman.DataFresh, ReconciledAt: now,
		}
	}
	heavy := "H"
	lead.LatestObservation.WakeCategory = &heavy
	targetAt := now.Add(8 * time.Minute)
	target := dispositionFlight("DSEQ", group, leadAt.Add(30*time.Second), targetAt, 5)
	target.UpdatedAt = now
	target.SequenceDisposition = aman.SequenceDispositionDesequenced
	target.LatestObservation = &aman.FlightObservation{
		Callsign: target.Callsign, Origin: "ENGM", Destination: "EKCH",
		WakeCategory: &wake, SourceStatus: aman.DataFresh, ReconciledAt: now,
	}
	repository := dispositionRepository(now, group, lead, trail, outside, next, target)
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps = nil
	policy.SameSTARSpacing = nil
	policy.ActiveRatePerHour = 44
	policy.RateSchedule[0].ArrivalsPerHour = 44
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	ctx := context.Background()

	rate := aman.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "reduce-rate", ExpectedRevision: 5},
		RunwayGroupID: group, ArrivalsPerHour: 40, EffectiveAt: now,
	}
	updated, err := actions.SetRate(ctx, auth, rate)
	require.NoError(t, err)
	require.True(t, updated.Changed)
	require.Equal(t, uint32(40), repository.state.RunwayGroups[0].ActiveRatePerHour)
	assertTargets := func(state aman.AirportState) {
		t.Helper()
		for i, want := range []time.Time{leadAt, trailAt, trailAt.Add(90 * time.Second), trailAt.Add(180 * time.Second)} {
			flight := state.Flights[i]
			require.Equal(t, want, flight.Slot.Time, flight.Callsign)
			require.Equal(t, want, flight.FrozenSlot.Time, flight.Callsign)
			require.Equal(t, i+1, flight.Slot.Sequence, flight.Callsign)
		}
		require.Equal(t, aman.FreezeManual, state.Flights[2].FreezeReason)
		require.Equal(t, aman.FreezeSuperstable, state.Flights[3].FreezeReason)
		require.Equal(t, outsideAt, *state.Flights[2].FrozenOperationalTETA)
	}
	assertTargets(repository.state)

	saved, err := json.Marshal(repository.state)
	require.NoError(t, err)
	var restarted aman.AirportState
	require.NoError(t, json.Unmarshal(saved, &restarted))
	service := &Service{deps: Dependencies{Terminal: terminal.Configuration{RunwayGroups: []terminal.RunwayGroup{{ID: group}}}}}
	service.resequence(&restarted, now.Add(time.Second))
	assertTargets(restarted)
	repository.state = restarted

	resumed, err := actions.ResumeFlight(ctx, auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "resume", ExpectedRevision: 6}, Callsign: target.Callsign,
	})
	require.NoError(t, err)
	require.True(t, resumed.Changed)
	require.Equal(t, aman.SequenceDispositionActive, repository.state.Flights[4].SequenceDisposition)
	require.Equal(t, trailAt.Add(270*time.Second), repository.state.Flights[4].Slot.Time)
	assertTargets(repository.state)
	require.Empty(t, repository.state.RunwayGroups[0].SequenceWarnings)
}

func TestReapplyingStoredRateKeepsTMASlotMetadata(t *testing.T) {
	now := time.Date(2026, time.November, 30, 20, 52, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	at := now.Add(6 * time.Minute)
	flight := dispositionFlight("TMA", group, at, at, 1)
	flight.State, flight.UpdatedAt = aman.StateAirborne, now
	flight.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
	flight.Slot.Reason = string(sequence.ReasonRateWTC)
	repository := dispositionRepository(now, group, flight)
	before := repository.state
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	result, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "same-rate", ExpectedRevision: 5}, RunwayGroupID: group, ArrivalsPerHour: 20, EffectiveAt: now,
	})
	require.NoError(t, err)
	require.False(t, result.Changed)
	require.Equal(t, before, repository.state)
	require.Len(t, repository.commits, 1)
}

func TestRateChangeRetainsUnfrozenTMATargetOnNextResequence(t *testing.T) {
	now := time.Date(2026, time.November, 30, 20, 52, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	leadAt := now.Add(time.Minute)
	trailAt := leadAt.Add(82 * time.Second)
	lead := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "M", aman.FreezeTMA, now)
	trail := dispositionTMAFlight("TRAIL", group, leadAt.Add(70*time.Second), trailAt, 2, "M", aman.FreezeNone, now)
	repository := dispositionRepository(now, group, lead, trail)
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps, policy.SameSTARSpacing = nil, nil
	policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 44, 44
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "reduce-rate", ExpectedRevision: 5}, RunwayGroupID: group, ArrivalsPerHour: 40, EffectiveAt: now,
	})
	require.NoError(t, err)
	state := repository.state
	require.Equal(t, trailAt, state.Flights[1].Slot.Time)
	service := &Service{}
	service.resequence(&state, now.Add(time.Second))
	require.Equal(t, trailAt, state.Flights[1].Slot.Time)
	require.Equal(t, aman.FreezeNone, state.Flights[1].FreezeReason)
}

func TestRateReductionReplansHoldingTargetsAndEATsInsideTMA(t *testing.T) {
	now := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	leadAt, firstAt, secondAt := now.Add(10*time.Minute), now.Add(11*time.Minute+30*time.Second), now.Add(13*time.Minute)
	leader := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "M", aman.FreezeTMA, now)
	first := dispositionHeldTMAFlight("HELD-1", group, firstAt, now.Add(-2*time.Minute), now, 2, aman.FreezeTMA)
	second := dispositionHeldTMAFlight("HELD-2", group, secondAt, now.Add(-time.Minute), now, 3, aman.FreezeNone)
	repository := dispositionRepository(now, group, leader, first, second)
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps, policy.SameSTARSpacing = nil, nil
	policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 40, 40
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	result, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "slow-held-arrivals", ExpectedRevision: 5}, RunwayGroupID: group,
		ArrivalsPerHour: 30, EffectiveAt: now,
	})
	require.NoError(t, err)
	require.True(t, result.Changed)
	require.EqualValues(t, 30, repository.state.RunwayGroups[0].ActiveRatePerHour)
	require.Equal(t, leadAt, stateFlight(t, repository.state, leader.Callsign).Slot.Time)
	for index, original := range []aman.AMANFlight{first, second} {
		got := stateFlight(t, repository.state, original.Callsign)
		require.Equal(t, aman.TMAInside, got.TMAEntry.LastContainment)
		require.Equal(t, aman.FreezeNone, got.FreezeReason)
		require.Nil(t, got.FrozenSlot)
		require.Nil(t, got.FrozenAt)
		require.Nil(t, got.FrozenOperationalTETA)
		target := leadAt.Add(time.Duration(index+1) * 2 * time.Minute)
		require.Equal(t, target, got.Slot.Time)
		require.Equal(t, target.Add(-5*time.Minute), got.Prediction.HoldingPlan.ApproachReleaseTime)
	}
	require.NotContains(t, string(repository.commits[0].CommandOutcome.Payload), "replan_deferred")
	reloaded := cloneGapState(t, repository.state)
	(&Service{}).resequence(&reloaded, now.Add(time.Second))
	for _, original := range repository.state.Flights {
		got := stateFlight(t, reloaded, original.Callsign)
		require.Equal(t, original.Slot.Time, got.Slot.Time)
		require.Equal(t, original.Prediction.HoldingPlan, got.Prediction.HoldingPlan)
	}
}

func TestDeferredRateReductionReplansHoldingTargetsAfterBlockerClears(t *testing.T) {
	now := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	const group aman.RunwayGroupID = "north"
	leadAt, trailAt := now.Add(3*time.Minute), now.Add(4*time.Minute+30*time.Second)
	lead := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "M", aman.FreezeManual, now)
	lead.TMAEntry.LastContainment = aman.TMAOutside
	// A vacancy from a desequenced flight leaves a sparse order.
	trail := dispositionTMAFlight("TRAIL", group, trailAt, trailAt, 3, "M", aman.FreezeTMA, now)
	firstAt, secondAt := now.Add(10*time.Minute), now.Add(11*time.Minute+30*time.Second)
	first := dispositionHeldTMAFlight("HELD-1", group, firstAt, now.Add(-2*time.Minute), now, 4, aman.FreezeTMA)
	second := dispositionHeldTMAFlight("HELD-2", group, secondAt, now.Add(-time.Minute), now, 5, aman.FreezeTMA)
	repository := dispositionRepository(now, group, lead, trail, first, second)
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps, policy.SameSTARSpacing = nil, nil
	policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 40, 40

	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	actions := dispositionActions(t, repository, now)
	effectiveAt := now.Add(4 * time.Minute)
	result, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "defer-rate", ExpectedRevision: 5}, RunwayGroupID: group,
		ArrivalsPerHour: 30, EffectiveAt: effectiveAt,
	})
	require.NoError(t, err)
	require.True(t, result.Changed)
	require.Equal(t, aman.RunwayGroupRatePoint{EffectiveAt: effectiveAt, ArrivalsPerHour: 30, ReplanFromRate: 40},
		repository.state.RunwayGroups[0].RateSchedule[1])
	require.Equal(t, secondAt, stateFlight(t, repository.state, second.Callsign).Slot.Time)

	// A worker created after the command reloads the deferred replan from
	// persisted state. A blocked retry cannot clear it or move any slots.
	reloaded := cloneGapState(t, repository.state)
	service := &Service{}
	require.Empty(t, service.retryDeferredRateReplans(&reloaded, now))
	require.Equal(t, repository.state.RunwayGroups[0].RateSchedule, reloaded.RunwayGroups[0].RateSchedule)
	require.Equal(t, secondAt, stateFlight(t, reloaded, second.Callsign).Slot.Time)

	retryAt := effectiveAt.Add(time.Second)
	reloaded.Flights = reloaded.Flights[1:]
	audits := service.retryDeferredRateReplans(&reloaded, retryAt)
	require.Equal(t, firstAt, stateFlight(t, reloaded, first.Callsign).Slot.Time)
	require.Equal(t, firstAt.Add(2*time.Minute), stateFlight(t, reloaded, second.Callsign).Slot.Time)
	service.resequence(&reloaded, retryAt)
	require.Len(t, audits, 1)
	require.Equal(t, "aman.rate_replanned", audits[0].Category)
	require.Zero(t, reloaded.RunwayGroups[0].RateSchedule[1].ReplanFromRate)
	require.EqualValues(t, 30, reloaded.RunwayGroups[0].ActiveRatePerHour)
	require.Equal(t, trailAt, stateFlight(t, reloaded, trail.Callsign).Slot.Time)
	// Routine compaction can now use the vacancy, but only after the
	// five-minute transit from the hold and a future release.
	earliest := retryAt.Add(5*time.Minute + time.Second)
	require.Equal(t, earliest, stateFlight(t, reloaded, first.Callsign).Slot.Time)
	got := stateFlight(t, reloaded, second.Callsign)
	require.Equal(t, earliest.Add(2*time.Minute), got.Slot.Time)
	require.Equal(t, got.Slot.Time.Add(-5*time.Minute), got.Prediction.HoldingPlan.ApproachReleaseTime)
	require.Empty(t, service.retryDeferredRateReplans(&reloaded, retryAt))
}

func dispositionHeldTMAFlight(callsign aman.Callsign, group aman.RunwayGroupID, at, entered, now time.Time, order int, freeze aman.FreezeReason) aman.AMANFlight {
	f := dispositionTMAFlight(callsign, group, at, at, order, "M", freeze, now)
	const transit = 5 * time.Minute
	fix := "OLPIB"
	f.SelectedHolding = &fix
	f.HoldingClearance = &aman.HoldingClearance{Hold: fix, HoldType: aman.HoldingClearanceEnroute, ObservedAt: entered}
	f.HoldingStack = &aman.HoldingStackState{
		HoldingID: fix, Confirmed: true, FirstObservedAt: entered, CandidateObservedAt: now, ConsecutiveObservations: 2,
	}
	f.Prediction.HoldingFixETA = &entered
	f.Prediction.RawTETA = entered.Add(transit)
	f.Prediction.HoldingPlan = &aman.HoldingPlan{
		HoldingEntryTime: entered, ApproachReleaseTime: at.Add(-transit), PostHoldingTransit: transit,
		ExpectedHoldingDuration: at.Add(-transit).Sub(entered),
	}
	return f
}

func TestRateChangePreservesCommittedTMATargetOnAnotherRunway(t *testing.T) {
	now := time.Date(2026, 11, 30, 20, 52, 0, 0, time.UTC)
	north, south := aman.RunwayGroupID("north"), aman.RunwayGroupID("south")
	slotAt := now.Add(6 * time.Minute)
	arrival := dispositionTMAFlight("SOUTH", south, now.Add(8*time.Minute), slotAt, 1, "M", aman.FreezeNone, now)
	repository := dispositionRepository(now, north, arrival)
	repository.state.ActiveRunwayGroups = append(repository.state.ActiveRunwayGroups, south)
	repository.state.RunwayGroups = append(repository.state.RunwayGroups, aman.RunwayGroupPolicy{
		ID: south, ActiveRatePerHour: 40, RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 40}},
	})
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	result, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata: aman.CommandMetadata{CommandID: "north-rate", ExpectedRevision: 5}, RunwayGroupID: north, ArrivalsPerHour: 25, EffectiveAt: now,
	})
	require.NoError(t, err)
	require.True(t, result.Changed)
	require.Equal(t, slotAt, repository.state.Flights[0].Slot.Time)
	require.Equal(t, arrival.Slot.Reason, repository.state.Flights[0].Slot.Reason)
	require.Equal(t, uint32(40), repository.state.RunwayGroups[1].ActiveRatePerHour)
}

func TestResequenceRepairsFrozenSpacingAfterTMAExit(t *testing.T) {
	for _, scenario := range []struct {
		name                string
		index               int
		shift               time.Duration
		otherRunwayConflict bool
	}{
		{"trailing flight exits", 1, 8 * time.Second, false},
		{"leading flight exits", 0, 172 * time.Second, false},
		{"trailing flight exits with an unrelated conflict", 1, 8 * time.Second, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			now := time.Date(2026, 11, 30, 20, 52, 0, 0, time.UTC)
			group := aman.RunwayGroupID("north")
			leadAt := now.Add(time.Minute)
			trailAt := leadAt.Add(82 * time.Second)
			lead := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "M", aman.FreezeTMA, now)
			trail := dispositionTMAFlight("TRAIL", group, trailAt, trailAt, 2, "M", aman.FreezeManual, now)
			lead.State, trail.State = aman.StateStable, aman.StateStable
			repository := dispositionRepository(now, group, lead, trail)
			policy := &repository.state.RunwayGroups[0]
			policy.Gaps, policy.SameSTARSpacing = nil, nil
			policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 44, 44
			actions := dispositionActions(t, repository, now)
			auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
			_, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
				Metadata: aman.CommandMetadata{CommandID: "reduce-rate", ExpectedRevision: 5}, RunwayGroupID: group, ArrivalsPerHour: 40, EffectiveAt: now,
			})
			require.NoError(t, err)
			state := repository.state
			require.Equal(t, 82*time.Second, state.Flights[1].Slot.Time.Sub(state.Flights[0].Slot.Time))
			pendingAt := now.Add(10 * time.Minute)
			pending := dispositionFlight("PENDING", group, pendingAt, pendingAt, 3)
			pending.Slot, pending.Order = nil, nil
			state.Flights = append(slices.Clone(state.Flights), pending)
			const otherGroup aman.RunwayGroupID = "south"
			if scenario.otherRunwayConflict {
				state.RunwayGroups = append(slices.Clone(state.RunwayGroups), aman.RunwayGroupPolicy{
					ID: otherGroup, ActiveRatePerHour: 40,
					RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 40}},
				})
				for i, callsign := range []aman.Callsign{"OTHER-LEAD", "OTHER-TRAIL"} {
					at := []time.Time{leadAt, trailAt}[i]
					other := dispositionTMAFlight(callsign, otherGroup, at, at, i+1, "M", aman.FreezeManual, now)
					other.TMAEntry = nil // Existing spacing conflict outside the TMA.
					state.Flights = append(state.Flights, other)
				}
			}
			exited, stayed := &state.Flights[scenario.index], &state.Flights[1-scenario.index]
			exitedAt, stayedAt := exited.Slot.Time, stayed.Slot.Time
			observedAt := now.Add(time.Second)
			containment, _, err := aman.ObserveTMAContainment(exited.TMAEntry, false, observedAt)
			require.NoError(t, err)
			exited.TMAEntry = &containment
			service := &Service{}
			changed := service.resequence(&state, observedAt)
			require.Equal(t, exitedAt.Add(scenario.shift), exited.Slot.Time)
			require.Equal(t, exited.Slot.Time, exited.FrozenSlot.Time)
			require.Equal(t, stayedAt, stayed.Slot.Time)
			require.NotNil(t, state.Flights[2].Slot, "the exit must not stall allocation for other arrivals")
			require.Contains(t, changed.Operations, sequence.Operation{Callsign: exited.Callsign, Kind: "tma_exit_respace"})
			require.Empty(t, changed.Promotions)
			result, err := sequence.Generate(service.sequenceInput(state))
			require.NoError(t, err)
			require.Equal(t, scenario.otherRunwayConflict, result.HasConflicts())
			if scenario.otherRunwayConflict {
				require.Equal(t, leadAt, state.Flights[3].Slot.Time)
				require.Equal(t, trailAt, state.Flights[4].Slot.Time)
				conflicts := slices.DeleteFunc(result.Warnings, func(w sequence.Warning) bool {
					return w.Severity != sequence.SeverityConflict
				})
				require.Len(t, conflicts, 1)
				require.Equal(t, otherGroup, conflicts[0].RunwayGroupID)
			}
		})
	}
}

func TestResequenceRepairsSuperstableSpacingOutsideTMA(t *testing.T) {
	for _, inside := range []bool{false, true} {
		name := "outside"
		if inside {
			name = "inside"
		}
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 7, 21, 21, 30, 0, time.UTC)
			group := aman.RunwayGroupID("ARRIVAL-22L")
			leadAt, trailAt := now.Add(20*time.Minute), now.Add(20*time.Minute+93*time.Second)
			lead := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "", aman.FreezeSuperstable, now)
			trail := dispositionTMAFlight("TRAIL", group, trailAt, trailAt, 2, "", aman.FreezeSuperstable, now)
			if !inside {
				lead.TMAEntry, trail.TMAEntry = nil, nil
			}
			state := dispositionRepository(now, group, lead, trail).state
			state.RunwayGroups = []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 39, RateEffectiveAt: &now}}
			service := &Service{}
			changes := service.resequence(&state, now)

			require.Equal(t, leadAt, state.Flights[0].Slot.Time)
			expected := leadAt.Add(3 * time.Minute)
			if inside {
				expected = trailAt
			} else {
				require.Contains(t, changes.Operations, sequence.Operation{Callsign: trail.Callsign, Kind: "protected_slot_respace"})
			}
			require.Equal(t, expected, state.Flights[1].Slot.Time)
			require.Equal(t, expected, state.Flights[1].FrozenSlot.Time)
			require.Equal(t, aman.FreezeSuperstable, state.Flights[1].FreezeReason)
			result, err := sequence.Generate(service.sequenceInput(state))
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
		})
	}
}

func TestResequenceKeepsAllocationsWhenTMAExitRepairCannotFit(t *testing.T) {
	now := time.Date(2026, 11, 30, 20, 52, 0, 0, time.UTC)
	const north, south aman.RunwayGroupID = "north", "south"
	leadAt := now.Add(time.Minute)
	trailAt := leadAt.Add(82 * time.Second)
	pendingAt := trailAt.Add(90 * time.Second)
	lead := dispositionTMAFlight("LEAD", north, leadAt, leadAt, 1, "M", aman.FreezeTMA, now)
	trail := dispositionTMAFlight("EXITED", north, trailAt, trailAt, 2, "M", aman.FreezeTMA, now)
	observedAt := now.Add(time.Second)
	containment, _, err := aman.ObserveTMAContainment(trail.TMAEntry, false, observedAt)
	require.NoError(t, err)
	trail.TMAEntry = &containment

	northPending := dispositionTMAFlight("NORTH-PENDING", north, pendingAt, pendingAt, 3, "M", aman.FreezeNone, now)
	southPending := dispositionTMAFlight("SOUTH-PENDING", south, pendingAt, pendingAt, 1, "M", aman.FreezeNone, now)
	for _, pending := range []*aman.AMANFlight{&northPending, &southPending} {
		pending.Slot, pending.Order, pending.TMAEntry = nil, nil, nil
	}
	state := dispositionRepository(now, north, lead, trail, northPending, southPending).state
	state.RunwayGroups = []aman.RunwayGroupPolicy{
		{ID: north, RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 40}},
			Closures: []aman.RunwayClosure{{Start: pendingAt.Add(4 * time.Second)}}},
		{ID: south, RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 40}}},
	}
	service := &Service{}
	input := service.sequenceInput(state)
	baseline, promotions, err := sequence.GenerateWithVacancyPromotions(input, nil, observedAt)
	require.NoError(t, err)
	require.True(t, baseline.CanCommit())
	require.True(t, baseline.HasConflicts())
	require.Empty(t, promotions)
	require.Len(t, baseline.Entries, 4)
	trial, repairs := sequence.RepairProtectedSpacing(input, baseline.Warnings, observedAt, nil)
	require.Equal(t, trailAt.Add(8*time.Second), repairs[trail.Callsign].Time)
	_, _, err = sequence.GenerateWithVacancyPromotions(trial, nil, observedAt)
	require.Error(t, err, "recapturing EXITED leaves no slot for NORTH-PENDING before the closure")

	changes := service.resequence(&state, observedAt)

	require.Equal(t, trailAt, state.Flights[1].FrozenSlot.Time)
	require.NotContains(t, changes.Operations, sequence.Operation{Callsign: trail.Callsign, Kind: "tma_exit_respace"})
	for _, flight := range state.Flights {
		require.NotNil(t, flight.Slot, flight.Callsign)
	}
	require.Equal(t, pendingAt, state.Flights[2].Slot.Time)
}

func TestDesequenceAuditsNewTMAAdjacencyAndCommitsRemainingOrder(t *testing.T) {
	now := time.Date(2026, time.November, 30, 20, 52, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	leadAt := now.Add(time.Minute)
	middleAt, trailAt := leadAt.Add(82*time.Second), leadAt.Add(164*time.Second)
	lead := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "J", aman.FreezeTMA, now)
	middle := dispositionTMAFlight("MIDDLE", group, middleAt, middleAt, 2, "M", aman.FreezeTMA, now)
	trail := dispositionTMAFlight("TRAIL", group, trailAt, trailAt, 3, "M", aman.FreezeTMA, now)
	repository := dispositionRepository(now, group, lead, middle, trail)
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps, policy.SameSTARSpacing = nil, nil
	policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 40, 40
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err := actions.DesequenceFlight(t.Context(), auth, aman.DesequenceFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "dseq", ExpectedRevision: 5}, Callsign: middle.Callsign,
	})
	require.NoError(t, err)
	require.Equal(t, leadAt, repository.state.Flights[0].Slot.Time)
	require.Equal(t, trailAt, repository.state.Flights[2].Slot.Time)
	require.Equal(t, 2, repository.state.Flights[2].Slot.Sequence)
	require.Equal(t, []aman.RunwayGroupSequenceWarning{{
		Code: aman.ExposedTMASpacingWarningCode, Callsign: trail.Callsign, RelatedCallsign: lead.Callsign,
		ActualSpacing: 164 * time.Second, RequiredSpacing: 3 * time.Minute,
	}}, repository.state.RunwayGroups[0].SequenceWarnings)
	foundAudit := false
	for _, record := range repository.commits[0].AuditRecords {
		if record.Category == "aman.tma_spacing_exposed" {
			foundAudit = true
			require.JSONEq(t, `{
				"callsign": "TRAIL", "leading_callsign": "LEAD", "runway_group_id": "north",
				"spacing": {
					"LeadingAt": "2026-11-30T20:53:00Z", "TrailingAt": "2026-11-30T20:55:44Z",
					"Actual": 164000000000, "Rate": 90000000000, "Wake": 180000000000, "SameSTAR": 0
				}
			}`, string(record.Payload))
		}
	}
	require.True(t, foundAudit)
	_, err = actions.ResumeFlight(t.Context(), auth, aman.ResumeFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "resume", ExpectedRevision: 6}, Callsign: middle.Callsign,
	})
	require.NoError(t, err)
	require.Equal(t, trailAt.Add(90*time.Second), repository.state.Flights[1].Slot.Time)
}

func TestMovePublishesExposedTMAWarningUntilSpacingClears(t *testing.T) {
	for _, action := range []string{"move", "manual ETA", "grid placement", "runway closure", "active runway change", "runway selection", "resume"} {
		t.Run(action, func(t *testing.T) {
			now := time.Date(2026, 11, 30, 20, 52, 0, 0, time.UTC)
			group := aman.RunwayGroupID("north")
			alternate := aman.RunwayGroupID("south")
			leadAt := now.Add(time.Minute)
			middleAt, trailAt := leadAt.Add(82*time.Second), leadAt.Add(164*time.Second)
			lead := dispositionTMAFlight("LEAD", group, leadAt, leadAt, 1, "J", aman.FreezeTMA, now)
			middle := dispositionTMAFlight("MIDDLE", group, middleAt, middleAt, 2, "M", aman.FreezeNone, now)
			middle.State = aman.StateStable
			switchRunway := action == "active runway change" || action == "runway selection"
			if switchRunway || action == "resume" {
				middle.State, middle.TMAEntry = aman.StateUnstable, nil
			}
			trail := dispositionTMAFlight("TRAIL", group, trailAt, trailAt, 3, "M", aman.FreezeTMA, now)
			repository := dispositionRepository(now, group, lead, middle, trail)
			resumeAt := trailAt.Add(3 * time.Minute)
			if action == "resume" {
				middle = dispositionTMAFlight("MIDDLE", group, trailAt.Add(4*time.Minute), middleAt, 2, "M", aman.FreezeNone, now)
				middle.State, middle.TMAEntry = aman.StateUnstable, nil
				resumed := dispositionTMAFlight("RESUME", group, resumeAt, resumeAt, 4, "M", aman.FreezeNone, now)
				resumed.TMAEntry, resumed.Slot, resumed.Order = nil, nil, nil
				resumed.SequenceDisposition = aman.SequenceDispositionDesequenced
				repository = dispositionRepository(now, group, lead, middle, trail, resumed)
			}
			policy := &repository.state.RunwayGroups[0]
			policy.Gaps, policy.SameSTARSpacing = nil, nil
			policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 40, 40
			placementAt := trailAt.Add(90 * time.Second)
			if action == "grid placement" {
				policy.RateSchedule[0].EffectiveAt = placementAt.Add(-6 * time.Minute)
			}
			publisher := &recordingPublisher{}
			coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
				States: repository, Outcomes: repository, Committer: repository, Publisher: publisher, Now: func() time.Time { return now },
			})
			require.NoError(t, err)
			service := &Service{deps: Dependencies{Terminal: terminal.Configuration{
				Paths: []terminal.Path{{Feeder: "MONAK", RunwayGroup: group}},
			}}}
			if switchRunway {
				repository.state.RunwayGroups = append(repository.state.RunwayGroups, aman.RunwayGroupPolicy{
					ID: alternate, ActiveRatePerHour: 40, RateEffectiveAt: &now,
				})
				service.deps.Terminal.RunwayGroups = []terminal.RunwayGroup{{ID: group}, {ID: alternate}}
				service.deps.Terminal.Paths = append(service.deps.Terminal.Paths, terminal.Path{Feeder: "MONAK", RunwayGroup: alternate})
				service.deps.Terminal.ActiveRunwayGroupSets = [][]aman.RunwayGroupID{{alternate}}
			}
			actions, err := sequence.NewActionService(coordinator, service)
			require.NoError(t, err)
			auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
			metadata := aman.CommandMetadata{CommandID: "move-interleaver", ExpectedRevision: 5}
			var moved aman.CommandExecution
			switch action {
			case "move":
				moved, err = actions.MoveFlight(t.Context(), auth, aman.MoveFlightCommand{
					Metadata: metadata, Callsign: middle.Callsign, RunwayGroupID: group, AfterCallsign: &trail.Callsign,
				})
			case "manual ETA":
				moved, err = actions.SetManualETA(t.Context(), auth, aman.SetManualETACommand{
					Metadata: metadata, Callsign: middle.Callsign, ManualETA: placementAt,
				})
			case "grid placement":
				moved, err = actions.PlaceFlightAtTime(t.Context(), auth, aman.PlaceFlightAtTimeCommand{
					Metadata: metadata, Callsign: middle.Callsign, RunwayGroupID: group, SlotTime: placementAt,
				})
			case "runway closure":
				end := middleAt.Add(time.Second)
				moved, err = actions.CreateRunwayClosure(t.Context(), auth, aman.CreateRunwayClosureCommand{
					Metadata: metadata, Reason: "inspection",
					Interval: aman.RunwayClosureIntervalInput{RunwayGroupID: group, Start: &middleAt, End: &end},
				})
			case "active runway change":
				moved, err = actions.SetActiveRunwayGroups(t.Context(), auth, aman.SetActiveRunwayGroupsCommand{
					Metadata: metadata, RunwayGroupIDs: []aman.RunwayGroupID{alternate},
				})
			case "runway selection":
				moved, err = actions.SelectRunwayGroup(t.Context(), auth, aman.SelectRunwayGroupCommand{
					Metadata: metadata, RunwayGroupID: alternate, EffectiveAt: now,
				})
			case "resume":
				moved, err = actions.ResumeFlight(t.Context(), auth, aman.ResumeFlightCommand{
					Metadata: metadata, Callsign: "RESUME",
				})
			}
			require.NoError(t, err)
			require.True(t, moved.Changed)
			require.Len(t, publisher.states, 1)
			published := publisher.states[0]
			require.Equal(t, leadAt, published.Flights[0].Slot.Time)
			require.Equal(t, trailAt, published.Flights[2].Slot.Time)
			if switchRunway {
				require.Equal(t, alternate, published.Flights[1].Slot.RunwayGroupID)
			} else if action == "resume" {
				require.True(t, published.Flights[1].Slot.Time.After(trailAt))
			} else {
				require.Equal(t, placementAt, published.Flights[1].Slot.Time)
			}
			exposureAudits := slices.DeleteFunc(slices.Clone(repository.commits[0].AuditRecords), func(record aman.AuditRecord) bool {
				return record.Category != "aman.tma_spacing_exposed"
			})
			require.Len(t, exposureAudits, 1)
			warnings := aman.CurrentWarningSnapshot(aman.TechnicalHealth{}, published).Warnings
			index := slices.IndexFunc(warnings, func(w aman.Warning) bool { return w.Code == aman.ExposedTMASpacingWarningCode })
			require.GreaterOrEqual(t, index, 0)
			require.Equal(t, aman.WarningSeverityWarning, warnings[index].Severity)
			require.Equal(t, trail.Callsign, *warnings[index].Callsign)
			require.Equal(t, lead.Callsign, *warnings[index].RelatedCallsign)

			restarted := cloneGapState(t, published)
			changes := service.resequence(&restarted, now.Add(time.Second))
			require.Empty(t, changes.ExposedTMASpacing, "a persistent warning is not a new exposure")
			require.Equal(t, published.RunwayGroups[0].SequenceWarnings, restarted.RunwayGroups[0].SequenceWarnings)
			restarted.Flights[0].LatestObservation.WakeCategory = stringPointer("H")
			service.resequence(&restarted, now.Add(2*time.Second))
			require.Empty(t, restarted.RunwayGroups[0].SequenceWarnings)
			require.Equal(t, leadAt, restarted.Flights[0].Slot.Time)
			require.Equal(t, trailAt, restarted.Flights[2].Slot.Time)
		})
	}
}

func TestMoveOnAnotherRunwayRetainsTiedSlotsInCommittedOrder(t *testing.T) {
	for _, sparse := range []bool{false, true} {
		name := "consecutive"
		if sparse {
			name = "after desequencing the middle flight"
		}
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 11, 30, 20, 52, 0, 0, time.UTC)
			const group, other aman.RunwayGroupID = "north", "south"
			anchorAt := now.Add(5 * time.Minute)
			target := dispositionFlight("TARGET", group, anchorAt.Add(-3*time.Minute), anchorAt.Add(-3*time.Minute), 1)
			target.UpdatedAt = now
			anchor := dispositionTMAFlight("ANCHOR", group, anchorAt, anchorAt, 2, "M", aman.FreezeTMA, now)
			zulu := dispositionTMAFlight("ZULU", other, anchorAt, anchorAt, 1, "M", aman.FreezeManual, now)
			alfa := dispositionTMAFlight("ALFA", other, anchorAt, anchorAt, 2, "M", aman.FreezeManual, now)
			zulu.TMAEntry, alfa.TMAEntry = nil, nil
			repository := dispositionRepository(now, group, target, anchor, zulu, alfa)
			north := &repository.state.RunwayGroups[0]
			north.Gaps, north.SameSTARSpacing = nil, nil
			repository.state.ActiveRunwayGroups = append(repository.state.ActiveRunwayGroups, other)
			repository.state.RunwayGroups = append(repository.state.RunwayGroups, aman.RunwayGroupPolicy{
				ID: other, ActiveRatePerHour: 20, RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 20}},
			})
			publisher := &recordingPublisher{}
			actions := recomputeActions(t, &Service{}, repository, publisher, now)
			auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
			if sparse {
				middle := dispositionTMAFlight("MIDDLE", other, anchorAt, anchorAt, 2, "M", aman.FreezeManual, now)
				middle.TMAEntry = nil
				alfa.Slot.Sequence, alfa.FrozenSlot.Sequence, *alfa.Order = 3, 3, 3
				repository.state.Flights = append(repository.state.Flights, middle)
				_, err := actions.DesequenceFlight(t.Context(), auth, aman.DesequenceFlightCommand{
					Metadata: aman.CommandMetadata{CommandID: "desequence-middle", ExpectedRevision: repository.state.Revision},
					Callsign: middle.Callsign,
				})
				require.NoError(t, err)
				require.Equal(t, 3, stateFlight(t, repository.state, alfa.Callsign).Slot.Sequence)
				publisher.states = nil
			}
			moved, err := actions.MoveFlight(t.Context(), auth, aman.MoveFlightCommand{
				Metadata: aman.CommandMetadata{CommandID: "move-with-tied-slots", ExpectedRevision: repository.state.Revision},
				Callsign: target.Callsign, RunwayGroupID: group, AfterCallsign: &anchor.Callsign,
			})
			require.NoError(t, err)
			require.True(t, moved.Changed)
			require.Len(t, publisher.states, 1)
			published := publisher.states[0]
			require.True(t, stateFlight(t, published, target.Callsign).Slot.Time.After(anchorAt))
			for i, flight := range []aman.AMANFlight{zulu, alfa} {
				after := stateFlight(t, published, flight.Callsign)
				require.Equal(t, i+1, after.Slot.Sequence)
				require.Equal(t, flight.Slot.Time, after.Slot.Time)
				require.Empty(t, after.QueueOffers)
			}
		})
	}
}

func TestRejectedResequencePublishesOnlyCommittedSpacingWarnings(t *testing.T) {
	now := time.Date(2026, 11, 30, 20, 52, 0, 0, time.UTC)
	const north, south aman.RunwayGroupID = "north", "south"
	leadAt := now.Add(time.Minute)
	middleAt, trailAt := leadAt.Add(82*time.Second), leadAt.Add(164*time.Second)
	laterETA := trailAt.Add(4 * time.Minute)
	northLead := dispositionTMAFlight("NORTH-LEAD", north, leadAt, leadAt, 1, "J", aman.FreezeTMA, now)
	northMiddle := dispositionTMAFlight("NORTH-MIDDLE", north, laterETA, middleAt, 2, "M", aman.FreezeNone, now)
	northTrail := dispositionTMAFlight("NORTH-TRAIL", north, trailAt, trailAt, 3, "M", aman.FreezeTMA, now)
	southLead := dispositionTMAFlight("SOUTH-LEAD", south, leadAt, leadAt, 1, "J", aman.FreezeManual, now)
	southMiddle := dispositionTMAFlight("SOUTH-MIDDLE", south, laterETA, middleAt, 2, "M", aman.FreezeNone, now)
	southTrail := dispositionTMAFlight("SOUTH-TRAIL", south, trailAt, trailAt, 3, "M", aman.FreezeManual, now)
	northMiddle.TMAEntry, southLead.TMAEntry, southMiddle.TMAEntry, southTrail.TMAEntry = nil, nil, nil, nil
	state := dispositionRepository(now, north, northLead, northMiddle, northTrail, southLead, southMiddle, southTrail).state
	state.RunwayGroups = []aman.RunwayGroupPolicy{
		{ID: north, ActiveRatePerHour: 40, RateEffectiveAt: &now},
		{ID: south, ActiveRatePerHour: 40, RateEffectiveAt: &now},
	}
	service := &Service{}
	input := service.sequenceInput(state)
	candidate, _, err := sequence.GenerateWithVacancyPromotions(input, nil, now)
	require.NoError(t, err)
	require.False(t, candidate.CanCommit())
	require.True(t, slices.ContainsFunc(candidate.Warnings, func(w sequence.Warning) bool {
		return w.RunwayGroupID == north && w.Code == sequence.WarningExposedTMASpacing
	}))

	changes, allocated := service.resequenceCurrent(&state, now, nil, "")
	require.False(t, allocated)
	require.Empty(t, changes.ExposedTMASpacing)
	require.Equal(t, middleAt, stateFlight(t, state, northMiddle.Callsign).Slot.Time)
	require.Equal(t, middleAt, stateFlight(t, state, southMiddle.Callsign).Slot.Time)
	for i, flights := range [][3]aman.Callsign{
		{northLead.Callsign, northMiddle.Callsign, northTrail.Callsign},
		{southLead.Callsign, southMiddle.Callsign, southTrail.Callsign},
	} {
		require.Equal(t, []aman.RunwayGroupSequenceWarning{{
			Code: string(sequence.WarningProtectedSpacing), Callsign: flights[1], RelatedCallsign: flights[0],
			ActualSpacing: 82 * time.Second, RequiredSpacing: 3 * time.Minute,
		}, {
			Code: string(sequence.WarningProtectedSpacing), Callsign: flights[2], RelatedCallsign: flights[1],
			ActualSpacing: 82 * time.Second, RequiredSpacing: 90 * time.Second,
		}}, state.RunwayGroups[i].SequenceWarnings)
	}
}

func TestRemoveFlightUsesLifecycleAndPersistsIdempotentAudit(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	flight := dispositionFlight("REMOVE", group, now.Add(time.Minute), now.Add(3*time.Minute), 1)
	flight.SequenceDisposition = aman.SequenceDispositionDesequenced
	flight.Lifecycle = &aman.LifecycleState{EnteredAt: now.Add(-time.Hour), Reason: aman.LifecycleReasonStableHorizon, LastEventID: "stable", LastEventFingerprint: "test", LastEventAt: now.Add(-time.Minute)}
	repository := dispositionRepository(now, group, flight)
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	command := aman.RemoveFlightCommand{Metadata: aman.CommandMetadata{CommandID: "remove-1", ExpectedRevision: 5}, Callsign: flight.Callsign}

	removed, err := actions.RemoveFlight(context.Background(), auth, command)
	require.NoError(t, err)
	require.True(t, removed.Changed)
	require.Equal(t, aman.StateRemoved, repository.state.Flights[0].State)
	require.Equal(t, aman.LifecycleReasonManualRemoval, repository.state.Flights[0].Lifecycle.Reason)
	require.Nil(t, repository.state.Flights[0].Slot)
	require.Equal(t, aman.SequenceDispositionDesequenced, repository.state.Flights[0].SequenceDisposition, "removal must remain orthogonal to disposition")

	var audit map[string]any
	require.NoError(t, json.Unmarshal(repository.commits[0].AuditRecords[0].Payload, &audit))
	require.Equal(t, "remove_flight", audit["action"])
	require.Equal(t, "1234567", audit["actor"])
	require.Equal(t, "EKDK_FMP", audit["role"])
	require.Equal(t, "stable_horizon", audit["before_removal_reason"])
	require.Equal(t, "manual_removal", audit["after_removal_reason"])
	require.Equal(t, "stable", audit["before_state"])
	require.Equal(t, "removed", audit["after_state"])
	require.NotNil(t, audit["before_slot"])
	require.Nil(t, audit["after_slot"])

	retry, err := dispositionActions(t, repository, now.Add(time.Second)).RemoveFlight(context.Background(), auth, command)
	require.NoError(t, err)
	require.True(t, retry.Duplicate)
	require.Len(t, repository.commits, 1)
}

func TestFlightDispositionCommandsRejectSpoofablePayloadsAndNonFMP(t *testing.T) {
	for _, command := range []reflect.Type{
		reflect.TypeFor[aman.ExpediteFlightCommand](), reflect.TypeFor[aman.DesequenceFlightCommand](), reflect.TypeFor[aman.ResumeFlightCommand](), reflect.TypeFor[aman.RemoveFlightCommand](),
	} {
		for _, forbidden := range []string{"Airport", "Actor", "Role", "ReceivedAt", "AuditIdentity"} {
			_, present := command.FieldByName(forbidden)
			require.Falsef(t, present, "%s must not accept server-owned %s", command.Name(), forbidden)
		}
	}
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("north")
	unauthorized := aman.CommandContext{Airport: "EKCH", Actor: "7654321", Role: "EKCH_TWR", ReceivedAt: now}
	for name, invoke := range map[string]func(*sequence.ActionService) error{
		"expedite": func(actions *sequence.ActionService) error {
			_, err := actions.ExpediteFlight(context.Background(), unauthorized, aman.ExpediteFlightCommand{Metadata: aman.CommandMetadata{CommandID: "unauthorized-expedite", ExpectedRevision: 5}, Callsign: "DSEQ"})
			return err
		},
		"desequence": func(actions *sequence.ActionService) error {
			_, err := actions.DesequenceFlight(context.Background(), unauthorized, aman.DesequenceFlightCommand{Metadata: aman.CommandMetadata{CommandID: "unauthorized-dseq", ExpectedRevision: 5}, Callsign: "DSEQ"})
			return err
		},
		"resume": func(actions *sequence.ActionService) error {
			_, err := actions.ResumeFlight(context.Background(), unauthorized, aman.ResumeFlightCommand{Metadata: aman.CommandMetadata{CommandID: "unauthorized-resume", ExpectedRevision: 5}, Callsign: "DSEQ"})
			return err
		},
		"remove": func(actions *sequence.ActionService) error {
			_, err := actions.RemoveFlight(context.Background(), unauthorized, aman.RemoveFlightCommand{Metadata: aman.CommandMetadata{CommandID: "unauthorized-remove", ExpectedRevision: 5}, Callsign: "DSEQ"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			repository := dispositionRepository(now, group, dispositionFlight("DSEQ", group, now, now, 1))
			requireDomainErrorClass(t, invoke(dispositionActions(t, repository, now)), aman.ErrorUnauthorized)
			require.Empty(t, repository.commits)
		})
	}
}

func dispositionTMAFlight(id string, group aman.RunwayGroupID, teta, slotAt time.Time, order int, wake string, freeze aman.FreezeReason, now time.Time) aman.AMANFlight {
	flight := dispositionFlight(id, group, teta, slotAt, order)
	flight.State, flight.UpdatedAt = aman.StateAirborne, now
	flight.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
	flight.LatestObservation = &aman.FlightObservation{
		Callsign: id, Origin: "ENGM", Destination: "EKCH", WakeCategory: &wake, SourceStatus: aman.DataFresh, ReconciledAt: now,
	}
	if freeze != aman.FreezeNone {
		flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA = freeze, &now, &teta
		flight.FrozenSlot = retargetSlot(flight.Slot, group)
	}
	return flight
}

func dispositionFlight(id string, group aman.RunwayGroupID, teta, slotAt time.Time, order int) aman.AMANFlight {
	star := "MONAK"
	return aman.AMANFlight{
		Callsign: id,
		State:    aman.StateStable, DataStatus: aman.DataFresh, FreezeReason: aman.FreezeNone,
		Prediction: &aman.Prediction{
			RawTETA: teta, OperationalTETA: teta, OperationalReason: aman.OperationalReasonPredicted,
			GeneratedAt: teta.Add(-time.Minute), InputObservedAt: teta.Add(-time.Minute), Confidence: aman.ConfidenceHigh, Publishable: true,
			DatasetVersion: "test", GeometryDigest: "test", ModelVersion: "test", ConfigVersion: "test", Sources: []string{},
		},
		SelectedRunwayGroup: &group, SelectedFeeder: &star,
		Slot: &aman.Slot{Time: slotAt, RunwayGroupID: group, Sequence: order, Revision: 5, Reason: "prior"}, Order: &order,
	}
}

func dispositionRepository(now time.Time, group aman.RunwayGroupID, flights ...aman.AMANFlight) *memoryRepository {
	spacing := &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	return &memoryRepository{has: true, state: aman.AirportState{
		Airport: "EKCH", Revision: 5, GeneratedAt: now.Add(-time.Minute), PolicyVersion: "dseq-v1", Mode: aman.ModeAuthoritative,
		ActiveRunwayGroups: []aman.RunwayGroupID{group}, Flights: flights,
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, Selected: true, ActiveRatePerHour: 20, SameSTARSpacing: spacing,
			RateSchedule: []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 20}},
			Gaps:         []aman.RunwayGap{{ID: "gap", Start: now, End: now.Add(6 * time.Minute), Label: "stop", CreatedAt: now.Add(-time.Hour), CreatedBy: "fmp"}},
		}},
	}}
}

func dispositionActions(t *testing.T, repository *memoryRepository, recordedAt time.Time) *sequence.ActionService {
	t.Helper()
	coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
		States: repository, Outcomes: repository, Committer: repository, Publisher: &recordingPublisher{}, Now: func() time.Time { return recordedAt },
	})
	require.NoError(t, err)
	service := &Service{deps: Dependencies{
		Terminal: terminal.Configuration{Airport: "EKCH", ConfigVersion: "test", RunwayGroups: []terminal.RunwayGroup{{ID: "north"}}},
	}}
	actions, err := sequence.NewActionService(coordinator, service)
	require.NoError(t, err)
	return actions
}
