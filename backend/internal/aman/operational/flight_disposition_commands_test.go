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
	trial, repairs := sequence.RepairExitedTMASlots(input, baseline.Warnings, observedAt)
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
	require.Empty(t, repository.state.RunwayGroups[0].SequenceWarnings)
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
