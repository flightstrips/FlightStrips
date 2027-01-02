package operational

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

func swapReleaseFixture(t *testing.T) (*Service, aman.AirportState, time.Time) {
	t.Helper()
	service, state, now := approachFixture(t)
	state.Flights = state.Flights[:2]
	first := &state.Flights[0]
	service.deps.Terminal.ConfigVersion = first.Prediction.ConfigVersion
	for i := range state.Flights {
		f := &state.Flights[i]
		f.SelectedSTARFamily, f.SelectedHolding, f.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
		f.HoldingStack.HoldingID, f.HoldingClearance.Hold = *first.SelectedHolding, *first.SelectedHolding
		f.HoldingStack.FirstObservedAt = now.Add(time.Duration(i-5) * time.Minute)
		basis := f.HoldingReleaseBasis
		basis.HoldingID, basis.Fix, basis.HoldingEntryTime = *first.SelectedHolding, *first.SelectedHolding, f.HoldingStack.FirstObservedAt
		transit := 4 * time.Minute
		basis.FeederFix, basis.FeederTransit = *f.SelectedFeederFix, &transit
		f.Slot.Time = now.Add(20*time.Minute + time.Duration(i)*90*time.Second)
		f.Prediction.OperationalReason = aman.OperationalReasonPredicted
		f.UpdatedAt = now
	}
	prepareApproachEventFixture(&state, now)
	service.refreshHoldingPlans(&state)
	require.NotNil(t, first.ApproachRelease)
	require.Equal(t, now, first.ApproachRelease.ReleaseAt)
	require.Equal(t, timePointer(now.Add(4*time.Minute)), aman.HoldingEAT(*first))
	require.True(t, heldStackReleaseAt(state.Flights[1]).After(now))
	return service, state, now
}

func TestSwapEstablishedHoldersUsesTheTwoPublishedPositions(t *testing.T) {
	s, state, now := swapReleaseFixture(t)
	state.RunwayGroups[0].ActiveRatePerHour = 30
	for i := range state.Flights {
		f := &state.Flights[i]
		f.LatestObservation.WakeCategory = stringPointer("M")
		f.Slot.Time = now.Add(time.Duration(23+2*i) * time.Minute)
		f.ApproachRelease, f.Prediction.HoldingPlan = nil, nil
		f.Prediction.OperationalTETA = now.Add(time.Duration(26+2*i) * time.Minute)
		f.Prediction.RawTETA = now.Add(time.Duration(14+4*i) * time.Minute)
		fix := f.Prediction.RawTETA.Add(-12 * time.Minute)
		f.Prediction.HoldingFixETA = &fix
	}
	s.refreshHoldingPlans(&state)
	require.NotNil(t, state.Flights[0].ApproachRelease)
	require.Equal(t, now.Add(time.Minute), state.Flights[0].ApproachRelease.ReleaseAt)
	after := gapCommandFlight("LOCKED", state.RunwayGroups[0].ID, now.Add(27*time.Minute), 3, aman.StateStable, aman.FreezeManual)
	after.LatestObservation = &aman.FlightObservation{WakeCategory: stringPointer("M"), Surveillance: state.Flights[0].LatestObservation.Surveillance}
	after.SelectedSTARFamily = after.SelectedFeeder
	after.FrozenAt, after.UpdatedAt = &now, now
	state.Flights = append(state.Flights, after)
	prepareApproachEventFixture(&state, now)
	repository := &memoryRepository{has: true, state: state}
	publisher := &recordingPublisher{}
	actions := recomputeActions(t, s, repository, publisher, now)
	_, err := actions.SwapFlights(context.Background(), closureAuth(now), aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "same-hold", ExpectedRevision: state.Revision},
		Callsign: state.Flights[0].Callsign, OtherCallsign: state.Flights[1].Callsign,
	})
	require.NoError(t, err)
	require.Len(t, publisher.states, 1)
	check := func(st aman.AirportState) {
		t.Helper()
		for i, j := range []int{1, 0, 2} {
			require.Equal(t, state.Flights[j].Slot.Time, st.Flights[i].Slot.Time)
			require.Equal(t, state.Flights[j].Slot.Sequence, st.Flights[i].Slot.Sequence)
		}
		leader, follower := st.Flights[1], st.Flights[0]
		require.True(t, heldStackReleaseAt(leader).Before(heldStackReleaseAt(follower)), "%s before %s", heldStackReleaseAt(leader), heldStackReleaseAt(follower))
		require.NotNil(t, aman.HoldingEAT(leader))
		require.NotNil(t, aman.HoldingEAT(follower))
		require.True(t, aman.HoldingEAT(leader).Before(*aman.HoldingEAT(follower)))
	}
	check(publisher.states[0])
	restarted := cloneGapState(t, repository.state)
	check(restarted)
	s.resequenceWithOptions(&restarted, now.Add(time.Second), "", true)
	check(restarted)
}

func TestSwapEstablishedHolderWithoutReleaseBasisKeepsEAT(t *testing.T) {
	s, state, now := swapReleaseFixture(t)
	for i := range state.Flights {
		f := &state.Flights[i]
		f.LatestObservation.WakeCategory = stringPointer("M")
		f.Slot.Time = now.Add(time.Duration(23+2*i) * time.Minute)
		f.ApproachRelease, f.Prediction.HoldingPlan = nil, nil
	}
	// A restored legacy holder still derives its EAT from the raw fix ETA.
	leader := &state.Flights[1]
	leader.Prediction.HoldingToFeederTransit = leader.HoldingReleaseBasis.FeederTransit
	leader.HoldingReleaseBasis = nil
	leader.Prediction.RawTETA = now.Add(24 * time.Minute)
	leader.Prediction.HoldingFixETA = timePointer(now.Add(12 * time.Minute))
	s.refreshHoldingPlans(&state)
	require.NotNil(t, aman.HoldingEAT(*leader))
	mutate, err := s.SwapFlights(closureAuth(now), aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "legacy-swap", ExpectedRevision: state.Revision},
		Callsign: state.Flights[0].Callsign, OtherCallsign: leader.Callsign,
	})
	require.NoError(t, err)
	change, err := mutate(state)
	require.NoError(t, err)
	restored := cloneGapState(t, change.State)
	s.refreshHoldingPlans(&restored)
	for _, st := range []aman.AirportState{change.State, restored} {
		require.Equal(t, 1, st.Flights[1].Slot.Sequence)
		require.True(t, st.Flights[1].Slot.Time.After(leader.Prediction.RawTETA))
		require.NotNil(t, aman.HoldingEAT(st.Flights[0]))
		require.NotNil(t, aman.HoldingEAT(st.Flights[1]))
	}
}

func TestHoldingSwapRequiresTwoEstablishedAircraftAtTheSameFix(t *testing.T) {
	s, original, now := swapReleaseFixture(t)
	cmd := aman.SwapFlightsCommand{Callsign: original.Flights[0].Callsign, OtherCallsign: original.Flights[1].Callsign}
	at := now.Add(-time.Minute)
	require.NotNil(t, s.holdingSwapPair(original, cmd, at))
	for _, scenario := range []string{"approaching", "different hold", "different fix", "stale", "observed", "due"} {
		t.Run(scenario, func(t *testing.T) {
			state := cloneGapState(t, original)
			f := &state.Flights[0]
			switch scenario {
			case "approaching":
				f.HoldingStack = nil
			case "different hold":
				f.SelectedHolding = stringPointer("OTHER")
				f.HoldingStack.HoldingID = "OTHER"
			case "different fix":
				f.HoldingClearance.Hold = "OTHER"
			case "stale":
				f.DataStatus = aman.DataStale
			case "observed":
				f.ApproachRelease.ReleasedAt = &at
			case "due":
				f.ApproachRelease.ReleaseAt = at
			}
			require.Nil(t, s.holdingSwapPair(state, cmd, at))
		})
	}
}

func TestSwapRejectsPassingDueHoldingRelease(t *testing.T) {
	for _, scenario := range []string{"due", "observed", "legacy", "queued", "late observed leader", "backdated leader"} {
		t.Run(scenario, func(t *testing.T) {
			service, state, now := swapReleaseFixture(t)
			received := now
			switch scenario {
			case "observed":
				state.Flights[0].ApproachRelease.ReleasedAt = &now
			case "legacy":
				state.Flights[0].ApproachRelease = nil
			case "queued":
				received = now.Add(-time.Second)
			case "backdated leader":
				// The requested leader's transit is longer than the time
				// remaining until the first landing. Its release cannot
				// retroactively precede the due holder.
				second := &state.Flights[1]
				second.Slot.Time = now.Add(40 * time.Minute)
				second.ApproachRelease = nil
				second.HoldingReleaseBasis.PostHoldingTransit = 20*time.Minute + 10*time.Second
				second.Prediction.GeneratedAt = now.Add(-15 * time.Second)
				second.Prediction.InputObservedAt = second.Prediction.GeneratedAt
				second.Prediction.HoldingPlan = nil
				service.refreshHoldingPlans(&state)
				require.Nil(t, second.ApproachRelease)
			case "late observed leader":
				// The requested leader had an earlier offer but left after
				// the other aircraft's release was already due.
				first, second := &state.Flights[0], &state.Flights[1]
				first.Slot, second.Slot = second.Slot, first.Slot
				now = now.Add(3 * time.Minute)
				received = now
				first.ApproachRelease.ReleasedAt = &now
				service.deps.Now = func() time.Time { return now }
				service.refreshHoldingPlans(&state)
			}
			repository := &memoryRepository{has: true, state: state}
			publisher := &recordingPublisher{}
			actions := recomputeActions(t, service, repository, publisher, now)
			before := cloneGapState(t, state)
			_, err := actions.SwapFlights(context.Background(), closureAuth(received), aman.SwapFlightsCommand{
				Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: state.Revision},
				Callsign: state.Flights[0].Callsign, OtherCallsign: state.Flights[1].Callsign,
			})
			requireDomainErrorClass(t, err, aman.ErrorInvalidTransition)
			require.ErrorContains(t, err, "committed holding release")
			require.Empty(t, publisher.states)
			reloaded, err := repository.LoadAirportState(context.Background(), state.Airport)
			require.NoError(t, err)
			restored := cloneGapState(t, reloaded)
			require.Equal(t, before, restored)
			health := aman.TechnicalHealth{DesiredMode: state.Mode, EffectiveMode: aman.EffectiveAuthoritative}
			web, err := frontendEvents.NewAMANStateEvent(restored, aman.EffectiveAuthoritative, health)
			require.NoError(t, err)
			original, err := frontendEvents.NewAMANStateEvent(before, aman.EffectiveAuthoritative, health)
			require.NoError(t, err)
			require.Equal(t, original.Data.Flights, web.Data.Flights)
			tags, err := euroscopeEvents.NewAMANGainLossEvent(restored)
			require.NoError(t, err)
			for i, f := range before.Flights {
				require.Equal(t, aman.HoldingEAT(f).Unix(), *tags.Values[i].HoldingEatUnixSeconds)
			}
		})
	}
}

func TestSwapCannotPassIntermediateDueHolder(t *testing.T) {
	service, state, now := swapReleaseFixture(t)
	// The first slot belongs to an aircraft outside the queue. Moving the
	// last aircraft there would pass the due holder in the middle.
	other := cloneGapState(t, state).Flights[0]
	other.Callsign, other.LatestObservation.Callsign = "OTHER", "OTHER"
	other.HoldingClearance, other.HoldingStack, other.HoldingReleaseBasis = nil, nil, nil
	other.ApproachRelease, other.Prediction.HoldingPlan = nil, nil
	other.Slot.Time = now.Add(18 * time.Minute)
	state.Flights[0].Slot.Sequence, state.Flights[1].Slot.Sequence = 2, 3
	state.Flights = append(state.Flights, other)
	service.refreshHoldingPlans(&state)
	mutation, err := service.SwapFlights(closureAuth(now), aman.SwapFlightsCommand{
		Metadata: aman.CommandMetadata{CommandID: "cross", ExpectedRevision: state.Revision},
		Callsign: other.Callsign, OtherCallsign: state.Flights[1].Callsign,
	})
	require.NoError(t, err)
	_, err = mutation(state)
	requireDomainErrorClass(t, err, aman.ErrorInvalidTransition)
	require.ErrorContains(t, err, "committed holding release for HELD0")
}

func TestSwapAllowsCompatibleHoldingReleases(t *testing.T) {
	for _, scenario := range []string{"cancelled", "different hold", "restore release order", "restore legacy order"} {
		t.Run(scenario, func(t *testing.T) {
			service, state, now := swapReleaseFixture(t)
			first, second := &state.Flights[0], &state.Flights[1]
			switch scenario {
			case "cancelled":
				first.HoldingClearance = nil
			case "different hold":
				second.SelectedHolding = stringPointer("OTHER")
				second.HoldingStack.HoldingID, second.HoldingClearance.Hold = "OTHER", "OTHER"
				second.HoldingReleaseBasis.HoldingID, second.HoldingReleaseBasis.Fix = "OTHER", "OTHER"
				second.ApproachRelease = nil
			case "restore release order", "restore legacy order":
				// Landing slots are reversed. The earlier physical release has
				// a longer trip to the feeder and crosses it second.
				first.Slot, second.Slot = second.Slot, first.Slot
				transit := time.Minute
				second.HoldingReleaseBasis.FeederTransit = &transit
				now = now.Add(90 * time.Second)
				service.deps.Now = func() time.Time { return now }
				service.refreshHoldingPlans(&state)
				require.True(t, aman.HoldingEAT(*first).After(*aman.HoldingEAT(*second)))
				if scenario == "restore legacy order" {
					first.ApproachRelease = nil
				}
			}
			accepted := heldStackReleaseAt(*first)
			mutation, err := service.SwapFlights(closureAuth(now), aman.SwapFlightsCommand{
				Metadata: aman.CommandMetadata{CommandID: "compatible", ExpectedRevision: state.Revision},
				Callsign: first.Callsign, OtherCallsign: second.Callsign,
			})
			require.NoError(t, err)
			change, err := mutation(state)
			require.NoError(t, err)
			require.Equal(t, second.Slot.Sequence, change.State.Flights[0].Slot.Sequence)
			require.Equal(t, accepted, change.State.Flights[0].ApproachRelease.ReleaseAt)
		})
	}
}
