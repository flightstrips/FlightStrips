package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

func TestRateIncreaseWhileManualOrderIsBlocked(t *testing.T) {
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)
	const group = "north"
	firstAt, approachAt := now.Add(6*time.Minute), now.Add(9*time.Minute)
	first := dispositionFlight("FIRST", group, now.Add(20*time.Minute), firstAt, 1)
	first.State, first.UpdatedAt = aman.StateUnstable, now
	first.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: "FIXED"}
	fixed := dispositionTMAFlight("FIXED", group, approachAt, approachAt, 2, "M", aman.FreezeTMA, now)
	for _, f := range []aman.AMANFlight{first, fixed} {
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
	}
	repository := dispositionRepository(now, group, first, fixed)
	repository.state.RunwayGroups[0].Gaps = nil
	repository.state.RunwayGroups[0].SameSTARSpacing = nil
	service := &Service{}
	_, err := sequence.Generate(service.sequenceInput(repository.state))
	require.ErrorContains(t, err, "could not allocate flight")

	publisher := &recordingPublisher{}
	actions := runwayGapActions(t, repository, publisher, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	result, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "raise", ExpectedRevision: 5},
		RunwayGroupID: group, ArrivalsPerHour: 30, EffectiveAt: now,
	})
	require.NoError(t, err)
	require.True(t, result.Changed)
	require.Len(t, publisher.states, 1)
	restored := cloneGapState(t, repository.state)
	// A subscribed client and a reconnect both get the rate with the old assignments.
	for _, state := range []aman.AirportState{publisher.states[0], restored} {
		require.Equal(t, []aman.RunwayGroupRatePoint{{EffectiveAt: now, ArrivalsPerHour: 30, ReplanFromRate: 20}}, state.RunwayGroups[0].RateSchedule)
		require.Equal(t, first.ManualPosition, state.Flights[0].ManualPosition)
		require.Equal(t, fixed.FrozenSlot, state.Flights[1].FrozenSlot)
		event, err := frontendEvents.NewAMANStateEvent(state, aman.EffectiveAuthoritative, aman.TechnicalHealth{
			DesiredMode: state.Mode, EffectiveMode: aman.EffectiveAuthoritative,
		})
		require.NoError(t, err)
		require.EqualValues(t, 30, *event.Data.RunwayGroups[0].ActiveRatePerHour)
		require.Equal(t, "2026-12-21T18:06:00.000Z", event.Data.Flights[0].Slot.Time)
		require.Equal(t, "2026-12-21T18:09:00.000Z", event.Data.Flights[1].Slot.Time)
	}
	require.Empty(t, service.retryDeferredRateReplans(&restored, now))
	require.EqualValues(t, 20, restored.RunwayGroups[0].RateSchedule[0].ReplanFromRate)

	// The estimate recovers. Normal reconciliation can now keep the order.
	other := legacyERNOVHolder("OTHER", "south", now.Add(12*time.Minute), now, 1)
	south := dispositionRepository(now, "south", other).state.RunwayGroups[0]
	restored.RunwayGroups = append(restored.RunwayGroups, south)
	restored.Flights = append(restored.Flights, other)
	prediction := restored.Flights[0].Prediction
	prediction.RawTETA, prediction.OperationalTETA = firstAt, firstAt
	require.Len(t, service.retryDeferredRateReplans(&restored, now), 1)
	require.Zero(t, restored.RunwayGroups[0].RateSchedule[0].ReplanFromRate)
	require.EqualValues(t, 30, restored.RunwayGroups[0].ActiveRatePerHour)
	require.True(t, restored.Flights[0].Slot.Time.Before(approachAt))
	require.Equal(t, approachAt, restored.Flights[1].Slot.Time)
	require.Equal(t, other, restored.Flights[2])
	require.Empty(t, service.retryDeferredRateReplans(&restored, now))
}

func legacyERNOVHolder(id string, group aman.RunwayGroupID, at, now time.Time, order int) aman.AMANFlight {
	f := dispositionHeldTMAFlight(id, group, at, now.Add(-time.Minute), now, order, aman.FreezeTMA)
	hold, family := "EKCH-ERNOV-PRIMARY", "ERNOV"
	f.SelectedHolding, f.HoldingStack.HoldingID = &hold, hold
	f.SelectedSTARFamily, f.SelectedFeeder = &family, &family
	f.Prediction.OperationalReason = aman.OperationalReasonTMAFreeze
	return f
}

func TestRateReductionWidensSequenceAfterLastTMAArrival(t *testing.T) {
	now := time.Date(2026, 12, 14, 20, 8, 23, 0, time.UTC)
	const group aman.RunwayGroupID = "ARRIVAL-22L"
	start := now.Add(10 * time.Minute)
	var flights []aman.AMANFlight
	for i, id := range []string{"INSIDE", "BETWEEN", "LAST", "HOLDING", "FOLLOWER", "TAIL"} {
		at := start.Add(time.Duration(i) * 82 * time.Second)
		f := dispositionTMAFlight(id, group, at, at, i+1, "M", aman.FreezeSuperstable, now)
		if id == "HOLDING" {
			f = legacyERNOVHolder(id, group, at, now, i+1)
		} else if id != "INSIDE" && id != "LAST" {
			f.TMAEntry.LastContainment = aman.TMAOutside
		}
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
		flights = append(flights, f)
	}
	repository := dispositionRepository(now, group, flights...)
	repository.state.GeneratedAt = now
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps, policy.SameSTARSpacing = nil, nil
	policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 44, 44
	actions := dispositionActions(t, repository, now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err := actions.SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "reduce", ExpectedRevision: 5},
		RunwayGroupID: group, ArrivalsPerHour: 42, EffectiveAt: now,
	})
	require.NoError(t, err)
	check := func(state aman.AirportState, interval int) {
		t.Helper()
		rates := state.RunwayGroups[0].RateSchedule
		require.Zero(t, rates[len(rates)-1].ReplanFromRate)
		require.Empty(t, state.RunwayGroups[0].SequenceWarnings)
		holder := stateFlight(t, state, "HOLDING")
		require.Equal(t, aman.TMAInside, holder.TMAEntry.LastContainment)
		require.Equal(t, aman.FreezeNone, holder.FreezeReason)
		require.Nil(t, holder.FrozenSlot)
		require.NotEqual(t, aman.OperationalReasonTMAFreeze, holder.Prediction.OperationalReason)
		require.Equal(t, holder.Slot.Time.Add(-5*time.Minute), holder.Prediction.HoldingPlan.ApproachReleaseTime)
		for i, seconds := range []int{0, 82, 164, 164 + interval, 164 + 2*interval, 164 + 3*interval} {
			f := stateFlight(t, state, flights[i].Callsign)
			require.Equal(t, start.Add(time.Duration(seconds)*time.Second), f.Slot.Time, f.Callsign)
			require.Equal(t, i+1, f.Slot.Sequence, f.Callsign)
		}
	}
	check(repository.state, 86)
	event, err := frontendEvents.NewAMANStateEvent(repository.state, aman.EffectiveAuthoritative, aman.TechnicalHealth{
		DesiredMode: repository.state.Mode, EffectiveMode: aman.EffectiveAuthoritative,
	})
	require.NoError(t, err)
	published := event.Data.Flights[3]
	require.Equal(t, "HOLDING", published.Callsign)
	require.Equal(t, frontendEvents.AMANFreezeNone, published.FreezeReason)
	require.Equal(t, "2026-12-14T20:22:33.000Z", published.Slot.Time)
	require.Equal(t, "2026-12-14T20:17:33.000Z", *published.ApproachReleaseTime)
	restored := cloneGapState(t, repository.state)
	(&Service{}).resequence(&restored, now.Add(time.Second))
	check(restored, 86)

	for _, scenario := range []string{"same boundary", "advanced boundary"} {
		t.Run(scenario, func(t *testing.T) {
			repository.state = cloneGapState(t, restored)
			auth.ReceivedAt = now.Add(2 * time.Second)
			if scenario == "advanced boundary" {
				repository.state.Flights[4].TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: auth.ReceivedAt}
			}
			_, err := dispositionActions(t, repository, auth.ReceivedAt).SetRate(t.Context(), auth, aman.SetRateCommand{
				Metadata:      aman.CommandMetadata{CommandID: "reduce-again-" + scenario, ExpectedRevision: restored.Revision},
				RunwayGroupID: group, ArrivalsPerHour: 40, EffectiveAt: auth.ReceivedAt,
			})
			require.NoError(t, err)
			if scenario == "same boundary" {
				check(repository.state, 90)
				return
			}
			reloaded := cloneGapState(t, repository.state)
			(&Service{}).resequence(&reloaded, auth.ReceivedAt.Add(time.Second))
			for _, state := range []aman.AirportState{repository.state, reloaded} {
				require.Empty(t, state.RunwayGroups[0].SequenceWarnings)
				rates := state.RunwayGroups[0].RateSchedule
				require.EqualValues(t, 40, rates[len(rates)-1].ArrivalsPerHour)
				require.Zero(t, rates[len(rates)-1].ReplanFromRate)
				for i, seconds := range []int{0, 82, 164, 250, 336, 426} {
					require.Equal(t, start.Add(time.Duration(seconds)*time.Second), stateFlight(t, state, flights[i].Callsign).Slot.Time, flights[i].Callsign)
				}
			}
		})
	}
}

func TestRateReductionUsesSixMinuteGapForReachableERNOVHolder(t *testing.T) {
	// Model the reported gap with a confirmed holder behind an approach
	// arrival. The incident log alone does not establish holding status.
	now := time.Date(2026, 12, 14, 20, 8, 23, 0, time.UTC)
	const group aman.RunwayGroupID = "ARRIVAL-22L"
	at := now.Add(15 * time.Minute)
	leader := dispositionTMAFlight("SAS237", group, at, at, 1, "M", aman.FreezeTMA, now)
	holder := legacyERNOVHolder("SAS1423", group, at.Add(6*time.Minute), now, 2)
	for _, f := range []*aman.AMANFlight{&leader, &holder} {
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
	}
	repository := dispositionRepository(now, group, leader, holder)
	policy := &repository.state.RunwayGroups[0]
	policy.Gaps = nil
	policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 44, 44
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err := dispositionActions(t, repository, now).SetRate(t.Context(), auth, aman.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "fill", ExpectedRevision: 5},
		RunwayGroupID: group, ArrivalsPerHour: 42, EffectiveAt: now,
	})
	require.NoError(t, err)
	require.Equal(t, at, stateFlight(t, repository.state, leader.Callsign).Slot.Time)
	got := stateFlight(t, repository.state, holder.Callsign)
	require.Equal(t, aman.FreezeNone, got.FreezeReason)
	require.Equal(t, at.Add(86*time.Second), got.Slot.Time)
	require.Equal(t, got.Slot.Time.Add(-5*time.Minute), got.Prediction.HoldingPlan.ApproachReleaseTime)
}

func TestRateReductionKeepsCommittedArrivalAheadOfIndependentHold(t *testing.T) {
	for _, path := range []string{"command", "routine repair"} {
		t.Run(path, func(t *testing.T) {
			// Reproduce the 14 December target times with an independent hold
			// behind the affected pair. Same-STAR spacing grows from 164 to 172s.
			at := func(minute, second int) time.Time {
				return time.Date(2026, 12, 14, 20, minute, second, 0, time.UTC)
			}
			now := at(8, 23)
			const group aman.RunwayGroupID = "ARRIVAL-22L"
			leadAt, target, raw := at(20, 29), at(23, 13), at(23, 4)
			first := dispositionTMAFlight("THY7VM", group, at(19, 7), at(19, 7), 1, "M", aman.FreezeTMA, now)
			lead := dispositionTMAFlight("SAS461", group, leadAt, leadAt, 2, "M", aman.FreezeTMA, now)
			inbound := dispositionTMAFlight("SAS237", group, raw, target, 3, "M", aman.FreezeSuperstable, now)
			inbound.TMAEntry = nil
			releaseAt := now.Add(time.Minute)
			inbound.ApproachRelease = &aman.ApproachReleaseReservation{
				Episode: "MONAK/1", HoldingID: "MONAK", STARFamily: "MONAK", FeederFix: "FF1", RunwayGroupID: group,
				HoldingEntryAt: now.Add(-time.Minute), ReleaseAt: releaseAt, Transit: raw.Sub(releaseAt),
				RouteDigest: "test", PolicyVersion: "test",
			}
			next := dispositionTMAFlight("SAS1423", group, at(22, 33), at(29, 19), 4, "M", aman.FreezeManual, now)
			trail := dispositionTMAFlight("NJE881L", group, at(26, 14), at(31, 19), 5, "M", aman.FreezeManual, now)
			heldAt := at(33, 33)
			held := dispositionHeldTMAFlight("AFR654", group, heldAt, now.Add(-time.Minute), now, 6, aman.FreezeManual)
			// Model the boundary after SAS461, with later controller targets
			// outside the TMA. The production log records times, not freezes.
			for _, f := range []*aman.AMANFlight{&next, &trail, &held} {
				f.TMAEntry.LastContainment = aman.TMAOutside
			}
			held.SelectedFeeder = held.SelectedHolding
			other := "TESPI"
			first.SelectedFeeder, next.SelectedFeeder = &other, &other
			state := dispositionRepository(now, group, first, lead, inbound, next, trail, held).state
			state.GeneratedAt = now
			for i := range state.Flights {
				p := state.Flights[i].Prediction
				p.InputObservedAt, p.GeneratedAt = now, now
			}
			policy := &state.RunwayGroups[0]
			policy.Gaps = nil
			policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 44, 44
			service, _, _ := approachFixture(t)
			if path == "command" {
				mutation, err := service.SetRate(aman.CommandContext{ReceivedAt: now}, aman.SetRateCommand{
					Metadata:      aman.CommandMetadata{CommandID: "reduce", ExpectedRevision: state.Revision},
					RunwayGroupID: group, ArrivalsPerHour: 42, EffectiveAt: now,
				})
				require.NoError(t, err)
				change, err := mutation(state)
				require.NoError(t, err)
				state = change.State
			} else {
				policy.ActiveRatePerHour, policy.RateSchedule[0].ArrivalsPerHour = 42, 42
				service.resequence(&state, now)
			}

			check := func(state aman.AirportState) {
				t.Helper()
				require.EqualValues(t, 42, state.RunwayGroups[0].ActiveRatePerHour)
				for _, fixed := range []aman.AMANFlight{first, lead, next, trail, held} {
					require.Equal(t, fixed.Slot.Time, stateFlight(t, state, fixed.Callsign).Slot.Time)
				}
				got := stateFlight(t, state, inbound.Callsign)
				require.Equal(t, target.Add(8*time.Second), got.Slot.Time)
				require.Equal(t, got.Slot.Time, got.FrozenSlot.Time)
				require.Equal(t, 3, got.Slot.Sequence)
				require.Equal(t, releaseAt, got.ApproachRelease.ReleaseAt)
				require.Equal(t, 17*time.Second, got.ApproachRelease.AdditionalApproachTime)
				require.Equal(t, "ready", state.ReleaseBuffer.Status)
				require.Empty(t, state.ReleaseBuffer.BlockedReasons)
				event, err := frontendEvents.NewAMANStateEvent(state, aman.EffectiveAuthoritative, aman.TechnicalHealth{
					DesiredMode: state.Mode, EffectiveMode: aman.EffectiveAuthoritative,
				})
				require.NoError(t, err)
				require.Equal(t, "ready", event.Data.Header.ReleaseBuffer.Status)
				require.Equal(t, inbound.Callsign, event.Data.Flights[2].Callsign)
				require.Equal(t, "2026-12-14T20:23:21.000Z", event.Data.Flights[2].Slot.Time)
			}
			check(state)
			reloaded := cloneGapState(t, state)
			service.resequence(&reloaded, now.Add(time.Second))
			check(reloaded)
		})
	}
}
