package operational

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/prediction"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestFMPOverrideWidensSpacingAndKeepsReleaseOrderAfterRestart(t *testing.T) {
	for _, action := range []string{"move", "swap"} {
		t.Run(action, func(t *testing.T) {
			service, state, now := approachFixture(t)
			state.Flights = state.Flights[:3]
			group := state.RunwayGroups[0].ID
			// Earlier runway capacity is already occupied.
			state.RunwayGroups[0].RateEffectiveAt = timePointer(now.Add(25 * time.Minute))
			for i := range state.Flights {
				f := &state.Flights[i]
				f.Slot.Time = now.Add(25*time.Minute + time.Duration(i)*90*time.Second)
				f.FreezeReason, f.FrozenAt, f.FrozenOperationalTETA = aman.FreezeSuperstable, &now, &f.Prediction.OperationalTETA
				capture := *f.Slot
				f.FrozenSlot = &capture
				f.HoldingStack.FirstObservedAt = now.Add(time.Duration(i-5) * time.Minute)
				f.HoldingReleaseBasis.HoldingEntryTime = f.HoldingStack.FirstObservedAt
			}
			first, second := &state.Flights[0], &state.Flights[1]
			second.SelectedSTARFamily, second.SelectedHolding, second.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
			second.HoldingStack.HoldingID, second.HoldingClearance.Hold = *first.SelectedHolding, *first.SelectedHolding
			second.HoldingReleaseBasis.HoldingID, second.HoldingReleaseBasis.Fix = *first.SelectedHolding, *first.SelectedHolding
			second.HoldingReleaseBasis.PostHoldingTransit = 10 * time.Minute
			second.LatestObservation.WakeCategory = stringPointer("H")
			meta := aman.CommandMetadata{CommandID: action, ExpectedRevision: state.Revision}
			run := func(auth aman.CommandContext) (aman.AirportState, error) {
				if action == "move" {
					mutation, err := service.MoveFlight(auth, aman.MoveFlightCommand{Metadata: meta, Callsign: second.Callsign, RunwayGroupID: group, BeforeCallsign: &first.Callsign})
					require.NoError(t, err)
					change, err := mutation(state)
					return change.State, err
				}
				mutation, err := service.SwapFlights(auth, aman.SwapFlightsCommand{Metadata: meta, Callsign: second.Callsign, OtherCallsign: first.Callsign})
				require.NoError(t, err)
				change, err := mutation(state)
				return change.State, err
			}
			_, err := run(aman.CommandContext{ReceivedAt: now})
			require.Error(t, err, "ordinary commands cannot displace an automatic freeze on another flight")
			updated, err := run(aman.CommandContext{Role: "EKDK_FMP", ReceivedAt: now})
			require.NoError(t, err)
			for pass := range 2 {
				if pass > 0 {
					updated = cloneGapState(t, updated)
					service.resequence(&updated, now.Add(time.Second))
				}
				// The longer transit of the new follower needs three minutes
				// between landings to give the releases separate minutes.
				require.Equal(t, now.Add(25*time.Minute), updated.Flights[1].Slot.Time)
				require.Equal(t, now.Add(28*time.Minute), updated.Flights[0].Slot.Time)
				require.Equal(t, now.Add(29*time.Minute+30*time.Second), updated.Flights[2].Slot.Time)
				require.Equal(t, now.Add(15*time.Minute), updated.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime)
				require.Equal(t, now.Add(16*time.Minute), updated.Flights[0].Prediction.HoldingPlan.ApproachReleaseTime)
				for _, f := range updated.Flights {
					require.Nil(t, f.Prediction.HoldingPlanBlockedBy)
					require.Equal(t, aman.FreezeSuperstable, f.FreezeReason)
					require.Equal(t, f.Slot.Time, f.FrozenSlot.Time)
				}
			}
			// When approach can take the new leader, the former leader
			// must not reclaim the first release on holding age alone.
			at := now.Add(5 * time.Minute)
			for i := range updated.Flights {
				updated.Flights[i].LatestObservation.Surveillance.ObservedAt = &at
			}
			service.refreshApproachReleases(&updated, at)
			require.NotNil(t, updated.Flights[1].ApproachRelease)
			require.Equal(t, at, updated.Flights[1].ApproachRelease.ReleaseAt)
			require.True(t, heldStackReleaseAt(updated.Flights[0]).After(at))
		})
	}
}

func TestFMPMoveAcrossFeedersRetainsOnlyCrossedHoldingOrder(t *testing.T) {
	for _, action := range []string{"move", "insert"} {
		t.Run(action, func(t *testing.T) { checkHoldingOrderAcrossFeeders(t, action) })
	}
}

func checkHoldingOrderAcrossFeeders(t *testing.T, action string) {
	service, state, now := approachFixture(t)
	state.Flights = state.Flights[:4]
	first := &state.Flights[0]
	peer := &state.Flights[2]
	// Moving the longer transit behind its peer also needs more runway spacing.
	first.HoldingReleaseBasis.PostHoldingTransit = 16 * time.Minute
	peer.SelectedSTARFamily, peer.SelectedHolding, peer.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
	peer.HoldingStack.HoldingID, peer.HoldingClearance.Hold = *first.SelectedHolding, *first.SelectedHolding
	peer.HoldingReleaseBasis.HoldingID, peer.HoldingReleaseBasis.Fix = *first.SelectedHolding, *first.SelectedHolding
	start := now.Add(25 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &start
	for i := range state.Flights {
		f := &state.Flights[i]
		f.HoldingStack.FirstObservedAt = now.Add(time.Duration(i-6) * time.Minute)
		f.HoldingReleaseBasis.HoldingEntryTime = f.HoldingStack.FirstObservedAt
		f.Slot.Time = start.Add(time.Duration(i) * 90 * time.Second)
	}
	var updated aman.AirportState
	if action == "insert" {
		updated = state
		for range 2 {
			decision, err := sequence.InsertAfter(service.sequenceInput(updated), first.Callsign, state.Flights[3].Callsign, now)
			require.NoError(t, err)
			updated = cloneGapState(t, service.applyDecision(updated, decision))
		}
	} else {
		mutation, err := service.MoveFlight(aman.CommandContext{FMPAuthority: true, ReceivedAt: now}, aman.MoveFlightCommand{
			Metadata: aman.CommandMetadata{CommandID: "across-feeders", ExpectedRevision: state.Revision},
			Callsign: first.Callsign, AfterCallsign: &state.Flights[3].Callsign, RunwayGroupID: first.Slot.RunwayGroupID,
		})
		require.NoError(t, err)
		change, err := mutation(state)
		require.NoError(t, err)
		updated = cloneGapState(t, change.State)
	}
	for range 2 {
		require.Nil(t, updated.Flights[2].Prediction.HoldingPlanBlockedBy)
		require.Equal(t, 2, updated.Flights[2].Slot.Sequence)
		require.Equal(t, 4, updated.Flights[0].Slot.Sequence)
		require.True(t, heldStackReleaseAt(updated.Flights[2]).Before(heldStackReleaseAt(updated.Flights[0])))
		service.resequence(&updated, now.Add(time.Second))
	}
	at := now.Add(7 * time.Minute)
	for i := range updated.Flights {
		updated.Flights[i].LatestObservation.Surveillance.ObservedAt = &at
	}
	service.refreshApproachReleases(&updated, at)
	require.NotNil(t, updated.Flights[2].ApproachRelease)
	require.True(t, heldStackReleaseAt(updated.Flights[2]).Before(heldStackReleaseAt(updated.Flights[0])))
}

func TestManualHoldingOrderLeavesUnrelatedFIFOConflictVisible(t *testing.T) {
	service, state, now := approachFixture(t)
	state.Flights = state.Flights[:4]
	first := &state.Flights[0]
	for i := range state.Flights {
		f := &state.Flights[i]
		f.SelectedSTARFamily, f.SelectedHolding, f.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
		f.HoldingStack.HoldingID, f.HoldingClearance.Hold = *first.SelectedHolding, *first.SelectedHolding
		f.HoldingReleaseBasis.HoldingID, f.HoldingReleaseBasis.Fix = *first.SelectedHolding, *first.SelectedHolding
		f.HoldingStack.FirstObservedAt = now.Add(time.Duration((i^1)-6) * time.Minute)
		f.HoldingReleaseBasis.HoldingEntryTime = f.HoldingStack.FirstObservedAt
		f.Slot.Time = now.Add(30*time.Minute + time.Duration(i)*90*time.Second)
	}
	// Both pairs are in reverse FIFO order. Only the first pair was moved.
	first.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: state.Flights[1].Callsign}
	service.refreshHoldingPlans(&state)
	require.Nil(t, state.Flights[0].Prediction.HoldingPlanBlockedBy)
	require.Equal(t, &state.Flights[3].Callsign, state.Flights[2].Prediction.HoldingPlanBlockedBy)

	// A second independent instruction must not override FIFO between pairs.
	state.Flights[2].ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: state.Flights[3].Callsign}
	for i, entered := range []int{-6, -4, -5, -3} {
		f := &state.Flights[i]
		f.HoldingStack.FirstObservedAt = now.Add(time.Duration(entered) * time.Minute)
		f.HoldingReleaseBasis.HoldingEntryTime = f.HoldingStack.FirstObservedAt
	}
	service.refreshHoldingPlans(&state)
	require.Equal(t, &state.Flights[2].Callsign, state.Flights[1].Prediction.HoldingPlanBlockedBy)
}

func TestFMPMoveFromThirdToFirstOrdersTheWholeHold(t *testing.T) {
	service, state, now := approachFixture(t)
	state.Flights = state.Flights[:3]
	first := &state.Flights[0]
	for i := range state.Flights {
		f := &state.Flights[i]
		f.SelectedSTARFamily, f.SelectedHolding, f.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
		f.HoldingStack.HoldingID, f.HoldingClearance.Hold = *first.SelectedHolding, *first.SelectedHolding
		f.HoldingReleaseBasis.HoldingID, f.HoldingReleaseBasis.Fix = *first.SelectedHolding, *first.SelectedHolding
		f.HoldingStack.FirstObservedAt = now.Add(time.Duration(i-5) * time.Minute)
		f.HoldingReleaseBasis.HoldingEntryTime = f.HoldingStack.FirstObservedAt
		f.Slot.Time = now.Add(30*time.Minute + time.Duration(i)*90*time.Second)
	}
	mutation, err := service.MoveFlight(aman.CommandContext{FMPAuthority: true, ReceivedAt: now}, aman.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "third-first", ExpectedRevision: state.Revision},
		Callsign: state.Flights[2].Callsign, BeforeCallsign: &first.Callsign, RunwayGroupID: first.Slot.RunwayGroupID,
	})
	require.NoError(t, err)
	change, err := mutation(state)
	require.NoError(t, err)
	updated := cloneGapState(t, change.State)
	for range 2 {
		var previous time.Time
		for position, index := range []int{2, 0, 1} {
			f := updated.Flights[index]
			require.Equal(t, position+1, f.Slot.Sequence)
			require.Nil(t, f.Prediction.HoldingPlanBlockedBy, f.Callsign)
			require.True(t, heldStackReleaseAt(f).After(previous), f.Callsign)
			previous = heldStackReleaseAt(f)
		}
		service.resequence(&updated, now.Add(time.Second))
	}
}

func TestSwapCanResolveAnInfeasiblePriorOrder(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	state := runwayGapDisplacementState(now)
	delayed := gapCommandFlight("DELAYED", "north", now.Add(3*time.Minute), 1, aman.StateUnstable, aman.FreezeNone)
	stable := gapCommandFlight("STABLE", "north", now.Add(6*time.Minute), 2, aman.StateStable, aman.FreezeNone)
	delayed.SelectedSTARFamily, stable.SelectedSTARFamily = stringPointer("MONAK"), stringPointer("MONAK")
	delayed.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: stable.Callsign}
	delayed.Prediction.RawTETA = now.Add(12 * time.Minute)
	delayed.Prediction.OperationalTETA = delayed.Prediction.RawTETA
	inbound := gapCommandFlight("NEW", "north", now.Add(18*time.Minute), 0, aman.StateUnstable, aman.FreezeNone)
	later := gapCommandFlight("LATER", "north", now.Add(24*time.Minute), 0, aman.StateUnstable, aman.FreezeNone)
	inbound.Slot, later.Slot = nil, nil
	state.Flights = []aman.AMANFlight{later, stable, inbound, delayed}
	for i := range state.Flights {
		f := &state.Flights[i]
		f.UpdatedAt, f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now, now
	}
	service := &Service{}
	_, err := sequence.Generate(service.sequenceInput(state))
	require.ErrorContains(t, err, "could not allocate flight")

	command := aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: state.Revision},
		Callsign: delayed.Callsign, OtherCallsign: stable.Callsign,
	}
	t.Run("feasible swap", func(t *testing.T) {
		repository := &memoryRepository{has: true, state: cloneGapState(t, state)}
		publisher := &recordingPublisher{}
		actions := runwayGapActions(t, repository, publisher, now.Add(time.Second))
		_, err := actions.SwapFlights(t.Context(), closureAuth(now), command)
		require.NoError(t, err)
		require.Len(t, publisher.states, 1)
		reloaded := cloneGapState(t, repository.state)
		require.Equal(t, publisher.states[0], reloaded)
		service.resequence(&reloaded, now.Add(2*time.Second))
		for _, snapshot := range []aman.AirportState{publisher.states[0], reloaded} {
			for i, id := range []aman.Callsign{"STABLE", "DELAYED", "NEW", "LATER"} {
				slot := stateFlight(t, snapshot, id).Slot
				require.NotNil(t, slot)
				require.Equal(t, i+1, slot.Sequence)
			}
		}
	})
	t.Run("manual barrier", func(t *testing.T) {
		blocked := cloneGapState(t, state)
		locked := gapCommandFlight("LOCKED", "north", now.Add(9*time.Minute), 3, aman.StateStable, aman.FreezeManual)
		blocked.Flights = append(blocked.Flights, locked)
		repository := &memoryRepository{has: true, state: cloneGapState(t, blocked)}
		publisher := &recordingPublisher{}
		actions := runwayGapActions(t, repository, publisher, now.Add(time.Second))
		_, err := actions.SwapFlights(t.Context(), closureAuth(now), command)
		requireDomainErrorClass(t, err, aman.ErrorInvalidTransition)
		require.Empty(t, publisher.states)
		require.Empty(t, repository.commits)
		require.Equal(t, blocked, repository.state)
	})
}

func TestSwapPersistsBothPositionsAtomicallyAndDeduplicates(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	state := runwayGapDisplacementState(now)
	state.Flights = []aman.AMANFlight{
		gapCommandFlight("FIRST", "north", now, 1, aman.StateStable, aman.FreezeNone),
		gapCommandFlight("MIDDLE", "north", now.Add(3*time.Minute), 2, aman.StateStable, aman.FreezeNone),
		gapCommandFlight("LAST", "north", now.Add(6*time.Minute), 3, aman.StateStable, aman.FreezeNone),
	}
	family := "TESPI"
	for i := range state.Flights {
		state.Flights[i].SelectedSTARFamily = &family
		state.Flights[i].SelectedFeeder = &family
	}
	repository := &memoryRepository{has: true, state: state}
	actions := runwayGapActions(t, repository, &recordingPublisher{}, now.Add(time.Second))
	command := aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: state.Revision}, Callsign: "FIRST", OtherCallsign: "LAST"}
	result, err := actions.SwapFlights(context.Background(), closureAuth(now), command)
	require.NoError(t, err)
	require.Equal(t, state.Revision+1, result.CurrentRevision)
	require.Equal(t, 3, stateFlight(t, repository.state, "FIRST").Slot.Sequence)
	require.Equal(t, 2, stateFlight(t, repository.state, "MIDDLE").Slot.Sequence)
	require.Equal(t, 1, stateFlight(t, repository.state, "LAST").Slot.Sequence)
	committed := cloneGapState(t, repository.state)
	result, err = actions.SwapFlights(context.Background(), closureAuth(now), command)
	require.NoError(t, err)
	require.True(t, result.Duplicate)
	require.Equal(t, committed, repository.state)
	(&Service{}).resequence(&repository.state, now.Add(2*time.Second))
	for _, f := range repository.state.Flights {
		require.Equal(t, stateFlight(t, committed, f.Callsign).Slot, f.Slot)
	}
}

func TestSuperstableSwapSurvivesRestartPredictionRefreshAndResequencing(t *testing.T) {
	for _, freezes := range [][2]aman.FreezeReason{
		{aman.FreezeSuperstable, aman.FreezeNone},
		{aman.FreezeNone, aman.FreezeSuperstable},
		{aman.FreezeSuperstable, aman.FreezeSuperstable},
	} {
		t.Run(string(freezes[0])+"/"+string(freezes[1]), func(t *testing.T) {
			now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
			state := runwayGapDisplacementState(now)
			state.Flights = []aman.AMANFlight{
				gapCommandFlight("CCA808", "north", now.Add(10*time.Minute), 1, aman.StateStable, freezes[0]),
				gapCommandFlight("SAS1778", "north", now.Add(13*time.Minute), 2, aman.StateStable, freezes[1]),
			}
			family := "TESPI"
			for i := range state.Flights {
				state.Flights[i].SelectedSTARFamily, state.Flights[i].SelectedFeeder = &family, &family
			}
			before := cloneGapState(t, state)
			repository := &memoryRepository{has: true, state: state}
			command := aman.SwapFlightsCommand{Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: state.Revision}, Callsign: "CCA808", OtherCallsign: "SAS1778"}
			actions := runwayGapActions(t, repository, &recordingPublisher{}, now.Add(time.Second))
			result, err := actions.SwapFlights(context.Background(), closureAuth(now), command)
			require.NoError(t, err)
			require.Equal(t, state.Revision+1, result.CurrentRevision)
			require.Len(t, repository.commits, 1)
			require.Equal(t, 2, stateFlight(t, repository.state, "CCA808").Slot.Sequence)
			require.Equal(t, 1, stateFlight(t, repository.state, "SAS1778").Slot.Sequence)
			committed := cloneGapState(t, repository.state)
			for _, f := range committed.Flights {
				original := stateFlight(t, before, f.Callsign)
				require.Equal(t, original.FreezeReason, f.FreezeReason)
				require.Equal(t, original.FrozenAt, f.FrozenAt)
				require.Equal(t, original.FrozenOperationalTETA, f.FrozenOperationalTETA)
				if f.FreezeReason == aman.FreezeSuperstable {
					require.Equal(t, f.Slot.Time, f.FrozenSlot.Time)
					require.Equal(t, f.Slot.Sequence, f.FrozenSlot.Sequence)
					require.Equal(t, f.Slot.RunwayGroupID, f.FrozenSlot.RunwayGroupID)
					require.Equal(t, f.Slot.Reason, f.FrozenSlot.Reason)
				}
			}
			result, err = actions.SwapFlights(context.Background(), closureAuth(now), command)
			require.NoError(t, err)
			require.True(t, result.Duplicate)
			require.Equal(t, committed, repository.state)

			// Reload persisted captures, then exercise the same prediction reducer
			// and resequencing used by reconciliation with changed physical ETAs.
			restarted := cloneGapState(t, committed)
			for i, f := range restarted.Flights {
				reduced, err := prediction.Reduce(prediction.DefaultConfig(), f, prediction.Input{
					Raw: acceptedRawPrediction(now.Add(2*time.Second), now.Add(time.Duration(25-i*5)*time.Minute)), State: f.State, Slot: f.Slot,
				})
				require.NoError(t, err)
				restarted.Flights[i] = reduced.Flight
			}
			(&Service{}).resequence(&restarted, now.Add(2*time.Second))
			for _, f := range restarted.Flights {
				previous := stateFlight(t, committed, f.Callsign)
				require.Equal(t, previous.Slot, f.Slot)
				require.Equal(t, previous.FrozenSlot, f.FrozenSlot)
				require.Equal(t, previous.FrozenOperationalTETA, f.FrozenOperationalTETA)
			}
		})
	}
}

func TestRejectedSwapDoesNotPersistEitherPosition(t *testing.T) {
	now := time.Date(2026, time.September, 12, 12, 0, 0, 0, time.UTC)
	state := runwayGapDisplacementState(now)
	state.Flights = []aman.AMANFlight{
		gapCommandFlight("FIRST", "north", now, 1, aman.StateStable, aman.FreezeNone),
		gapCommandFlight("LAST", "north", now.Add(3*time.Minute), 2, aman.StateStable, aman.FreezeManual),
	}
	family := "TESPI"
	for i := range state.Flights {
		state.Flights[i].SelectedSTARFamily, state.Flights[i].SelectedFeeder = &family, &family
	}
	repository := &memoryRepository{has: true, state: state}
	before := cloneGapState(t, state)
	actions := runwayGapActions(t, repository, &recordingPublisher{}, now.Add(time.Second))
	_, err := actions.SwapFlights(context.Background(), closureAuth(now), aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: state.Revision}, Callsign: "FIRST", OtherCallsign: "LAST",
	})
	require.Error(t, err)
	require.Equal(t, before, repository.state)
}
