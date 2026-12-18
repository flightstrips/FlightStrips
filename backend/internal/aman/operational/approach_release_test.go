package operational

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/terminal"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func approachFixture(t *testing.T) (*Service, aman.AirportState, time.Time) {
	at := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	cfg := terminal.Configuration{ApproachRelease: &aman.ApproachReleasePolicy{Enabled: true, TargetBuffer: 10, TaperStart: 6, MaxAdvanceSeconds: 600, LookaheadSeconds: 120}}
	svc := &Service{deps: Dependencies{Terminal: cfg, Now: func() time.Time { return at }}, tmaVolume: testTMAService(t).tmaVolume}
	state := aman.AirportState{Airport: "EKCH", Revision: 1, GeneratedAt: at, Authoritative: true}
	for i := 0; i < 6; i++ {
		f, _, _ := holdingReleaseFixture(at)
		f.Callsign = fmt.Sprintf("HELD%d", i)
		family, hold, feeder := fmt.Sprintf("STAR%d", i), fmt.Sprintf("HOLD%d", i), fmt.Sprintf("FF%d", i)
		f.SelectedSTARFamily = &family
		f.SelectedFeederFix = &feeder
		f.SelectedHolding = &hold
		f.HoldingClearance.Hold = hold
		f.HoldingStack.HoldingID = hold
		f.Slot.Time = at.Add(12*time.Minute + time.Duration(i)*90*time.Second)
		f.Slot.Sequence = i + 1
		f.Prediction.GeometryDigest = "physical-path"
		f.HoldingReleaseBasis = &aman.HoldingReleaseBasis{HoldingID: hold, Fix: hold, RunwayGroupID: *f.SelectedRunwayGroup, RouteDigest: "physical-path", HoldingEntryTime: f.HoldingStack.FirstObservedAt, PostHoldingTransit: 12 * time.Minute}
		observed, alt := at, 12000
		f.LatestObservation.Surveillance = &aman.SurveillanceFact{ObservedAt: &observed, AltitudeFeet: &alt}
		state.Flights = append(state.Flights, f)
	}
	effective := at.Add(-time.Hour)
	state.RunwayGroups = []aman.RunwayGroupPolicy{{ID: *state.Flights[0].SelectedRunwayGroup, ActiveRatePerHour: 40, RateEffectiveAt: &effective}}
	return svc, state, at
}

func TestFMPMoveAdmitsClearedAircraftBeforeSettledHolder(t *testing.T) {
	service, state, now := approachFixture(t)
	state.Flights = state.Flights[:2]
	settled, cleared := &state.Flights[0], &state.Flights[1]
	start := now.Add(25 * time.Minute)
	state.RunwayGroups[0].RateEffectiveAt = &start
	settled.Slot.Time, cleared.Slot.Time = start, start.Add(90*time.Second)
	hold := *settled.SelectedHolding
	entered := settled.HoldingStack.FirstObservedAt
	episode := aman.HoldingEpisodeID(settled.Callsign, hold, entered)
	settled.HoldingEpisode = &aman.HoldingEpisode{ID: episode, HoldingID: hold, Fix: hold, StartedAt: &entered}
	settled.HoldingStackReleaseOrder = &aman.HoldingStackReleaseOrder{EpisodeID: episode, Rank: 1}
	cleared.SelectedSTARFamily, cleared.SelectedHolding, cleared.SelectedFeederFix = settled.SelectedSTARFamily, settled.SelectedHolding, settled.SelectedFeederFix
	cleared.HoldingStack, cleared.HoldingReleaseBasis = nil, nil
	cleared.HoldingClearance.Hold = hold
	cleared.Prediction.HoldingFixETA, cleared.Prediction.RawTETA = &now, now.Add(12*time.Minute)

	move, err := service.MoveFlight(aman.CommandContext{FMPAuthority: true, ReceivedAt: now}, aman.MoveFlightCommand{
		Metadata: aman.CommandMetadata{CommandID: "cleared-first", ExpectedRevision: state.Revision},
		Callsign: cleared.Callsign, BeforeCallsign: &settled.Callsign, RunwayGroupID: settled.Slot.RunwayGroupID,
	})
	require.NoError(t, err)
	change, err := move(state)
	require.NoError(t, err)
	restored := cloneGapState(t, change.State)
	require.Equal(t, 1, restored.Flights[1].Slot.Sequence)
	require.Nil(t, restored.Flights[0].ApproachRelease)
	require.Nil(t, restored.Flights[1].ApproachRelease)
	at := now.Add(3 * time.Minute)
	for i := range restored.Flights {
		restored.Flights[i].LatestObservation.Surveillance.ObservedAt = &at
	}
	service.refreshApproachReleases(&restored, at)
	require.NotNil(t, restored.Flights[1].ApproachRelease)
	require.Equal(t, at, restored.Flights[1].ApproachRelease.ReleaseAt)
	require.True(t, heldStackReleaseAt(restored.Flights[0]).After(at))
}

func TestApproachReleaseIntegrationPreservesSlotsAndPhysicalTransit(t *testing.T) {
	svc, state, at := approachFixture(t)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, 6, state.ReleaseBuffer.Projected())
	for i, f := range state.Flights {
		require.NotNil(t, f.ApproachRelease)
		require.Equal(t, at, f.Prediction.HoldingPlan.ApproachReleaseTime)
		require.Equal(t, at.Add(12*time.Minute+time.Duration(i)*90*time.Second), f.Slot.Time)
		require.Equal(t, 12*time.Minute, f.Prediction.HoldingPlan.PostHoldingTransit)
		require.Equal(t, time.Duration(i)*90*time.Second, f.Prediction.HoldingPlan.AdditionalApproachTime)
	}
	raw, err := json.Marshal(state)
	require.NoError(t, err)
	var restored aman.AirportState
	require.NoError(t, json.Unmarshal(raw, &restored))
	svc.refreshHoldingPlans(&restored)
	require.Equal(t, state, restored)
}

func TestResequenceCapturesInitialFeederTimingFromFinalApproachRelease(t *testing.T) {
	for _, preserveTMA := range []bool{false, true} {
		t.Run(fmt.Sprintf("preserve TMA=%t", preserveTMA), func(t *testing.T) {
			svc, state, at := approachFixture(t)
			state.Flights = state.Flights[:1]
			flight := &state.Flights[0]
			flight.Slot.Time = at.Add(18 * time.Minute)
			slot := flight.Slot.Time
			state.RunwayGroups[0].RateEffectiveAt = &slot
			require.Nil(t, flight.InitialTiming)
			config := &svc.deps.Terminal
			config.ConfigVersion = flight.Prediction.ConfigVersion
			config.Paths = []terminal.Path{{
				STARFamily: navdata.STARFamilyID(*flight.SelectedSTARFamily), FeederFix: navdata.FixID(*flight.SelectedFeederFix),
				SelectedHolding: navdata.HoldingID(*flight.SelectedHolding), RunwayGroup: *flight.SelectedRunwayGroup,
				HoldingToFeederSeconds: int64Pointer(120),
			}}

			if preserveTMA {
				svc.resequencePreservingTMA(&state, at, *flight.SelectedRunwayGroup)
			} else {
				svc.resequence(&state, at)
			}

			flight = &state.Flights[0]
			require.Equal(t, slot, flight.Slot.Time)
			require.NotNil(t, flight.ApproachRelease)
			require.Equal(t, at, flight.ApproachRelease.ReleaseAt)
			want := at.Add(2 * time.Minute)
			require.Equal(t, &want, aman.ScheduledFeederTime(*flight))
			require.NotNil(t, flight.InitialTiming)
			require.Equal(t, &want, flight.InitialTiming.FeederETA)
			require.Equal(t, &want, flight.InitialTiming.FeederSTA)
		})
	}
}

func TestApproachGuidancePreviewsFutureArrivalWithoutPublishingAnAdmission(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:1]
	f := &state.Flights[0]
	f.Callsign = "NSZ5YB"
	f.HoldingStack, f.HoldingReleaseBasis, f.HoldingClearance = nil, nil, nil
	entry := at.Add(7 * time.Minute)
	f.Prediction.HoldingFixETA = &entry
	f.Prediction.RawTETA, f.Prediction.OperationalTETA = at.Add(17*time.Minute), at.Add(17*time.Minute)
	f.Prediction.InputObservedAt, f.Prediction.GeneratedAt = at, at
	f.Prediction.Calculation = &aman.PredictionCalculation{Legs: []aman.PredictionLeg{
		{To: *f.SelectedHolding, StartLatitude: 1, StartLongitude: -10, EndLatitude: 1, EndLongitude: -1, Duration: 7 * time.Minute},
		{To: "RWY", StartLatitude: 1, StartLongitude: -1, EndLatitude: 1, EndLongitude: 1, Duration: 10 * time.Minute},
	}}
	f.Slot.Time = at.Add(22 * time.Minute)
	slot, raw := *f.Slot, f.Prediction.RawTETA
	svc.refreshHoldingPlans(&state)
	f = &state.Flights[0]
	require.Equal(t, "ready", state.ReleaseBuffer.Status)
	require.Zero(t, state.ReleaseBuffer.Projected())
	require.Nil(t, f.ApproachRelease)
	require.NotNil(t, f.ApproachGuidance)
	require.NoError(t, f.ApproachGuidance.Validate())
	require.Equal(t, 299*time.Second, f.ApproachGuidance.Plan.AdditionalApproachTime)
	require.Equal(t, at.Add(12*time.Minute), f.Prediction.HoldingPlan.ApproachReleaseTime, "a preview must not write an earlier EAT")
	require.Zero(t, f.Prediction.HoldingPlan.AdditionalApproachTime)
	require.Equal(t, slot, *f.Slot)
	require.Equal(t, raw, f.Prediction.RawTETA)
	seconds, err := aman.GainLossGuidance(raw, aman.GainLossTarget(*f, raw))
	require.NoError(t, err)
	require.EqualValues(t, -1, seconds)

	// Derived previews survive persistence only while their inputs remain
	// usable; a disabled policy must clear them on the next refresh.
	state = cloneGapState(t, state)
	svc.refreshHoldingPlans(&state)
	require.NotNil(t, state.Flights[0].ApproachGuidance)
	svc.deps.Terminal.ApproachRelease.Enabled = false
	svc.refreshHoldingPlans(&state)
	require.Nil(t, state.Flights[0].ApproachGuidance)
	require.Nil(t, state.Flights[0].ApproachRelease)
	seconds, err = aman.GainLossGuidance(raw, aman.GainLossTarget(state.Flights[0], raw))
	require.NoError(t, err)
	require.EqualValues(t, -300, seconds)
}

// Rounded Copenhagen stress-scenario timings isolate the observed lifecycle:
// RYR25K's raw forecast crosses its fixed slot while EZY601 follows LUGAS.
// These are repeated physical predictions, not evidence of cleared holding.
func TestApproachPreviewSurvivesUnheldStreamLeaderCrossingItsSlot(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:2]
	for i := range state.Flights {
		f := &state.Flights[i]
		f.HoldingStack, f.HoldingReleaseBasis, f.HoldingClearance = nil, nil, nil
		f.SelectedHolding, f.SelectedSTARFamily, f.SelectedFeederFix = state.Flights[0].SelectedHolding, state.Flights[0].SelectedSTARFamily, state.Flights[0].SelectedFeederFix
		entry := at.Add(time.Duration(6+i*3) * time.Minute)
		f.Prediction.HoldingFixETA = &entry
		f.Prediction.OperationalReason = aman.OperationalReasonPredicted
		f.Prediction.RawTETA, f.Prediction.OperationalTETA = entry.Add(18*time.Minute), entry.Add(18*time.Minute)
		f.Slot.Time = entry.Add(time.Duration(18+i*5) * time.Minute)
		f.Prediction.Calculation = &aman.PredictionCalculation{Duration: entry.Sub(at) + 18*time.Minute, NoWindDuration: entry.Sub(at) + 18*time.Minute, Legs: []aman.PredictionLeg{
			{ID: "to-hold", From: "PPOS", To: *f.SelectedHolding, DistanceNM: 40, StartLatitude: 1, StartLongitude: -10, EndLatitude: 1, EndLongitude: -1, Duration: entry.Sub(at)},
			{ID: "to-runway", From: *f.SelectedHolding, To: "RWY", DistanceNM: 80, StartLatitude: 1, StartLongitude: -1, EndLatitude: 1, EndLongitude: 1, Duration: 18 * time.Minute},
		}}
	}
	transit := 255 * time.Second
	svc.deps.Terminal.ConfigVersion = state.Flights[1].Prediction.ConfigVersion
	state.Flights[1].Prediction.HoldingToFeederTransit = &transit
	state.Flights[0].Callsign, state.Flights[1].Callsign = "RYR25K", "EZY601"
	prepareApproachEventFixture(&state, at)
	leaderSlot, followerSlot := *state.Flights[0].Slot, *state.Flights[1].Slot
	for i, drift := range []int{-20, 44, -1, 1, 0, -12, 40} {
		tick := at.Add(time.Duration(i) * 15 * time.Second)
		svc.deps.Now = func() time.Time { return tick }
		state.GeneratedAt = tick
		for j := range state.Flights {
			f := &state.Flights[j]
			f.UpdatedAt = tick
			f.LatestObservation.Surveillance.ObservedAt = &tick
			f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = tick, tick
			f.Prediction.Calculation.Legs[0].Duration = f.Prediction.HoldingFixETA.Sub(tick)
			f.Prediction.Calculation.Duration = f.Prediction.Calculation.Legs[0].Duration + f.Prediction.Calculation.Legs[1].Duration
			f.Prediction.Calculation.NoWindDuration = f.Prediction.Calculation.Duration
		}
		state.Flights[0].Prediction.RawTETA = leaderSlot.Time.Add(time.Duration(drift) * time.Second)
		svc.refreshHoldingPlans(&state)
		leader, follower := state.Flights[0], state.Flights[1]
		require.Equal(t, drift < 0, leader.Prediction.HoldingPlan != nil)
		require.NotNil(t, follower.ApproachGuidance, "normal unheld passage must not block the stream: tick=%d drift=%ds", i, drift)
		require.Equal(t, follower.Prediction.HoldingFixETA.Add(time.Second), follower.ApproachGuidance.Plan.ApproachReleaseTime)
		require.NoError(t, follower.ApproachGuidance.Validate())
		require.Nil(t, follower.ApproachRelease)
		require.Nil(t, leader.ApproachRelease)
		require.Zero(t, state.ReleaseBuffer.Projected())
		require.Equal(t, leaderSlot, *leader.Slot)
		require.Equal(t, followerSlot, *follower.Slot)
		require.Nil(t, follower.HoldingClearance)
		require.Nil(t, follower.HoldingStack)
		web, err := frontendEvents.NewAMANStateEvent(state, aman.EffectiveAuthoritative, aman.TechnicalHealth{DesiredMode: state.Mode, EffectiveMode: aman.EffectiveAuthoritative})
		require.NoError(t, err)
		tags, err := euroscopeEvents.NewAMANGainLossEvent(state)
		require.NoError(t, err)
		require.EqualValues(t, -1, *web.Data.Flights[1].GainLossSeconds)
		require.Equal(t, web.Data.Flights[1].GainLossSeconds, tags.Values[1].GainLossSeconds)
		require.Equal(t, web.Data.Flights[1].GuidanceTargetTime, tags.Values[1].TargetTime)
		require.Equal(t, follower.ApproachGuidance.Plan.ApproachReleaseTime.Unix(), *tags.Values[1].ApproachReleaseForecastUnixSeconds)
		require.NotNil(t, web.Data.Flights[1].ApproachReleaseForecastTime)
		require.NotNil(t, tags.Values[1].HoldingEatUnixSeconds)
		require.Equal(t, follower.Prediction.HoldingPlan.ApproachReleaseTime.Add(transit).Unix(), *tags.Values[1].HoldingEatUnixSeconds, "a forecast must not replace the EAT in either feed")
		state = cloneGapState(t, state)
	}
	// Manual protection and actual holding remain valid stream blockers.
	for _, protection := range []string{"manual", "holding", "stale"} {
		t.Run(protection, func(t *testing.T) {
			next := cloneGapState(t, state)
			leader := &next.Flights[0]
			leader.Prediction.RawTETA = leader.Slot.Time.Add(time.Minute)
			switch protection {
			case "manual":
				leader.FreezeReason = aman.FreezeManual
			case "holding":
				leader.HoldingClearance = &aman.HoldingClearance{Hold: *leader.SelectedHolding, HoldType: aman.HoldingClearanceEnroute, ObservedAt: next.GeneratedAt}
			case "stale":
				leader.DataStatus = aman.DataStale
			}
			svc.refreshHoldingPlans(&next)
			require.Nil(t, next.Flights[1].ApproachGuidance, "withdraw a forecast when its stream is no longer usable")
		})
	}
}

func TestReleaseBufferDoesNotInferReleaseFromCancellationOrElapsedSlot(t *testing.T) {
	svc, state, at := approachFixture(t)
	svc.refreshHoldingPlans(&state)
	state.Flights[0].ReplaceHoldingClearance(&aman.HoldingClearance{ObservedAt: at.Add(time.Second)})
	svc.deps.Now = func() time.Time { return at.Add(40 * time.Minute) }
	svc.refreshHoldingPlans(&state)
	require.Equal(t, 6, state.ReleaseBuffer.Projected())
	require.Greater(t, state.ReleaseBuffer.Unknown, 0)
	require.Nil(t, state.Flights[0].ApproachRelease.ReleasedAt)
	require.Equal(t, at, state.Flights[1].ApproachRelease.ReleaseAt)
	state.Flights[0].State = aman.StateLanded
	svc.refreshHoldingPlans(&state)
	require.Equal(t, 5, state.ReleaseBuffer.Projected())
	require.Nil(t, state.Flights[0].ApproachRelease)
}

func TestUnknownGeometryAndManualProtectionPreventNewAdvance(t *testing.T) {
	svc, state, _ := approachFixture(t)
	// Keep slots far enough away that no legacy imminent EAT is reconstructed.
	for i := range state.Flights {
		state.Flights[i].Slot.Time = state.Flights[i].Slot.Time.Add(5 * time.Minute)
	}
	svc.tmaVolume = nil
	svc.refreshHoldingPlans(&state)
	require.Equal(t, "degraded", state.ReleaseBuffer.Status)
	for _, f := range state.Flights {
		require.Nil(t, f.ApproachRelease)
	}
	svc, state, _ = approachFixture(t)
	state.Flights[2].FreezeReason = aman.FreezeManual
	svc.refreshHoldingPlans(&state)
	require.Nil(t, state.Flights[2].ApproachRelease)
	require.NotNil(t, state.Flights[3].ApproachRelease, "another independent feeder remains eligible")
}

func TestCapacityChangeReplansFutureOfferButPreservesDueRelease(t *testing.T) {
	svc, state, at := approachFixture(t)
	svc.refreshHoldingPlans(&state)
	// This future offer can be retracted before it is due.
	state.Flights[0].ApproachRelease.ReleaseAt = at.Add(time.Minute)
	state.Flights[0].Slot.Time = at.Add(40 * time.Minute)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at.Add(18*time.Minute), state.Flights[0].ApproachRelease.ReleaseAt)
	require.Equal(t, 10*time.Minute, state.Flights[0].ApproachRelease.AdditionalApproachTime)
	require.Equal(t, 5, state.ReleaseBuffer.Projected(), "a postponed future offer no longer consumes the current intake window")
	// Aircraft already eligible for release cannot be recalled by a capacity
	// change. Expose the excessive absorption and stop additional advancement.
	state.Flights[1].Slot.Time = at.Add(40 * time.Minute)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, state.Flights[1].ApproachRelease.ReleaseAt)
	require.Equal(t, "degraded", state.ReleaseBuffer.Status)
	require.Contains(t, state.ReleaseBuffer.BlockedReasons, "approach_absorption_budget_exceeded")
}

func TestLegacyManualEATIsReservedBeforePhysicalPredictionRefresh(t *testing.T) {
	svc, state, at := approachFixture(t)
	f := &state.Flights[0]
	entry := at.Add(-4 * time.Minute)
	f.FreezeReason = aman.FreezeManual
	f.Prediction.HoldingPlan = &aman.HoldingPlan{HoldingEntryTime: entry, ApproachReleaseTime: at,
		ExpectedHoldingDuration: 4 * time.Minute, PostHoldingTransit: 12 * time.Minute}
	// A different new physical journey would otherwise replace the accepted EAT.
	f.HoldingReleaseBasis.PostHoldingTransit = 5 * time.Minute
	svc.refreshHoldingPlans(&state)
	require.NotNil(t, state.Flights[0].ApproachRelease)
	require.Equal(t, at, state.Flights[0].ApproachRelease.ReleaseAt)
	require.Equal(t, at, state.Flights[0].Prediction.HoldingPlan.ApproachReleaseTime)
	require.Equal(t, 6, state.ReleaseBuffer.Projected(), "the protected legacy release remains accounted for")
}

func TestDueEATRetainsAcceptedJourneyWhenNewTransitCannotMeetSlot(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:1]
	at = at.Add(20 * time.Minute)
	svc.deps.Now = func() time.Time { return at }
	f := &state.Flights[0]
	f.LatestObservation.Surveillance.ObservedAt = &at
	f.Slot.Time = at.Add(10 * time.Minute)
	f.HoldingReleaseBasis.PostHoldingTransit = 20 * time.Minute
	svc.deps.Terminal.ConfigVersion = f.Prediction.ConfigVersion
	rejectedTransit := 4 * time.Minute
	f.HoldingReleaseBasis.FeederFix = *f.SelectedFeederFix
	f.HoldingReleaseBasis.FeederTransit = &rejectedTransit
	entry := at.Add(-4 * time.Minute)
	acceptedEAT := at.Add(2 * time.Minute)
	f.Prediction.HoldingPlan = &aman.HoldingPlan{HoldingEntryTime: entry, ApproachReleaseTime: at, FeederEAT: &acceptedEAT, ExpectedHoldingDuration: 4 * time.Minute, PostHoldingTransit: 10 * time.Minute}
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, state.Flights[0].Prediction.HoldingPlan.ApproachReleaseTime)
	require.Equal(t, 10*time.Minute, state.Flights[0].Prediction.HoldingPlan.PostHoldingTransit)
	require.Equal(t, &acceptedEAT, aman.HoldingEAT(state.Flights[0]))
	require.Contains(t, state.ReleaseBuffer.AdvisoryReasons, "approach_release_timing_conflict")
	require.Empty(t, state.ReleaseBuffer.BlockedReasons)
	require.Equal(t, "ready", state.ReleaseBuffer.Status)

	state = cloneGapState(t, state)
	require.Equal(t, 2*time.Minute, *state.Flights[0].ApproachRelease.FeederTransit)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, &acceptedEAT, state.Flights[0].Prediction.HoldingPlan.FeederEAT)
	require.Equal(t, &acceptedEAT, state.Flights[0].DerivedFeederETA.ETA)
	tags, err := euroscopeEvents.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	require.Equal(t, acceptedEAT.Unix(), tags.Values[0].GetHoldingEatUnixSeconds())
}

func TestAutomaticReservationKeepsFeederEATUntilNewJourneyFits(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:1]
	prepareApproachEventFixture(&state, at)
	f := &state.Flights[0]
	f.UpdatedAt = at
	f.Prediction.OperationalReason = aman.OperationalReasonPredicted
	svc.deps.Terminal.ConfigVersion = f.Prediction.ConfigVersion
	// The baseline release is beyond the lookahead. Spare capacity allows
	// the planner to admit this aircraft now.
	f.Slot.Time = at.Add(17 * time.Minute)
	transit := 2 * time.Minute
	f.Prediction.HoldingToFeederTransit = &transit
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, f.ApproachRelease.ReleaseAt)
	require.Equal(t, &transit, f.ApproachRelease.FeederTransit)
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			restored := cloneGapState(t, state)
			flight := &restored.Flights[0]
			if legacy {
				flight.ApproachRelease.FeederTransit = nil
			}
			updated := 4 * time.Minute
			flight.Prediction.HoldingToFeederTransit = &updated
			flight.HoldingReleaseBasis.PostHoldingTransit = 20 * time.Minute
			flight.HoldingReleaseBasis.RouteDigest = "revised"
			svc.refreshHoldingPlans(&restored)
			require.Equal(t, "physical-path", flight.ApproachRelease.RouteDigest)
			require.Equal(t, at.Add(transit), *aman.HoldingEAT(*flight))
			web, err := frontendEvents.NewAMANStateEvent(restored, aman.EffectiveAuthoritative, aman.TechnicalHealth{DesiredMode: restored.Mode, EffectiveMode: aman.EffectiveAuthoritative})
			require.NoError(t, err)
			require.Equal(t, "2026-10-13T12:02:00.000Z", web.Data.HoldingInformation[0].FeederEAT.Time)

			flight.HoldingReleaseBasis.PostHoldingTransit = 16 * time.Minute
			svc.refreshHoldingPlans(&restored)
			require.Equal(t, "revised", flight.ApproachRelease.RouteDigest)
			require.Equal(t, at.Add(updated), *aman.HoldingEAT(*flight))
		})
	}
}

func TestReadinessSlipPostponesFutureEATButPreservesDueTarget(t *testing.T) {
	for _, due := range []bool{false, true} {
		t.Run(fmt.Sprintf("due=%v", due), func(t *testing.T) {
			svc, state, at := approachFixture(t)
			independent := state.Flights[1]
			independent.Slot.Time = at.Add(17 * time.Minute)
			state.Flights = state.Flights[:1]
			f := &state.Flights[0]
			f.HoldingStack, f.HoldingReleaseBasis = nil, nil
			entry := at.Add(30 * time.Second)
			f.Prediction.HoldingFixETA = &entry
			f.Prediction.RawTETA = entry.Add(12 * time.Minute)
			f.Slot.Time = at.Add(14 * time.Minute)
			svc.refreshHoldingPlans(&state)
			require.NotNil(t, f.ApproachRelease)
			target := at.Add(time.Minute)
			f.ApproachRelease.ReleaseAt = target
			f.ApproachRelease.HoldingEntryAt = entry
			entry = at.Add(90 * time.Second)
			f.Prediction.RawTETA = entry.Add(12 * time.Minute)
			if due {
				at = target
			}
			svc.deps.Now = func() time.Time { return at }
			f.LatestObservation.Surveillance.ObservedAt = &at
			independent.LatestObservation.Surveillance.ObservedAt = &at
			state.Flights = append(state.Flights, independent)
			svc.refreshHoldingPlans(&state)
			f = &state.Flights[0]
			require.NoError(t, f.ApproachRelease.Validate())
			require.NoError(t, f.Prediction.HoldingPlan.Validate())
			if due {
				require.Equal(t, target, f.ApproachRelease.ReleaseAt)
				require.Equal(t, target, f.Prediction.HoldingPlan.ApproachReleaseTime)
				require.Equal(t, "ready", state.ReleaseBuffer.Status)
				require.Contains(t, state.ReleaseBuffer.AdvisoryReasons, "approach_release_timing_conflict")
				require.NotNil(t, state.Flights[1].ApproachRelease, "a retained due target must not block independent intake")
			} else {
				require.Equal(t, entry.Add(time.Second), f.ApproachRelease.ReleaseAt)
				require.Equal(t, entry, f.Prediction.HoldingPlan.HoldingEntryTime)
				require.Equal(t, "ready", state.ReleaseBuffer.Status)
				require.NotNil(t, state.Flights[1].ApproachRelease, "an independent feeder can still release")
			}
		})
	}
}

func TestAcceptedEATSurvivesInfeasibleFreshHoldingPlan(t *testing.T) {
	for _, basis := range []bool{false, true} {
		t.Run(fmt.Sprintf("basis=%v", basis), func(t *testing.T) {
			svc, state, at := approachFixture(t)
			state.Flights = state.Flights[:2]
			state.Flights[1].Slot.Time = at.Add(17 * time.Minute)
			f := &state.Flights[0]
			entry := at.Add(-4 * time.Minute)
			f.Prediction.HoldingPlan = &aman.HoldingPlan{HoldingEntryTime: entry, ApproachReleaseTime: at, ExpectedHoldingDuration: 4 * time.Minute, PostHoldingTransit: 12 * time.Minute}
			*f = svc.captureLegacyApproachRelease(*f, state.Airport, at)
			if basis {
				f.HoldingReleaseBasis.PostHoldingTransit = 20 * time.Minute
			} else {
				f.HoldingStack, f.HoldingReleaseBasis = nil, nil
				f.Prediction.HoldingFixETA = &entry
				f.Prediction.RawTETA = at.Add(20 * time.Minute)
			}
			require.Nil(t, holdingPlanForFlight(*f, *f.Prediction), "the fresh journey cannot fit the assigned slot")
			svc.refreshHoldingPlans(&state)
			require.Equal(t, at, f.ApproachRelease.ReleaseAt)
			require.NotNil(t, f.Prediction.HoldingPlan, "the accepted EAT stays published")
			require.Equal(t, at, f.Prediction.HoldingPlan.ApproachReleaseTime)
			require.Equal(t, 12*time.Minute, f.Prediction.HoldingPlan.PostHoldingTransit)
			require.NoError(t, f.Prediction.HoldingPlan.Validate())
			require.Equal(t, "ready", state.ReleaseBuffer.Status)
			require.Contains(t, state.ReleaseBuffer.AdvisoryReasons, "approach_release_timing_conflict")
			require.NotNil(t, state.Flights[1].ApproachRelease)
			require.Equal(t, 2, state.ReleaseBuffer.Projected())
		})
	}
}

func prepareApproachEventFixture(state *aman.AirportState, at time.Time) {
	state.Mode, state.PolicyVersion = aman.ModeAuthoritative, "fixture"
	for i := range state.Flights {
		f := &state.Flights[i]
		f.LatestObservation.Callsign = f.Callsign
		f.LatestObservation.Origin, f.LatestObservation.Destination = "EGKK", "EKCH"
		f.LatestObservation.SourceStatus = aman.DataFresh
		f.LatestObservation.Provider = aman.ObservationProviderEuroScope
		f.LatestObservation.SurveillanceSource = aman.SurveillanceSourceEuroScope
		f.LatestObservation.ReconciledAt = at
		f.SelectedFeeder = f.SelectedSTARFamily
	}
}

func TestRateCutKeepsApproachIntakeReadyAcrossReload(t *testing.T) {
	svc, state, now := approachFixture(t)
	state.Flights = state.Flights[:3]
	prepareApproachEventFixture(&state, now)
	for i := range state.Flights {
		state.Flights[i].Prediction.OperationalReason = aman.OperationalReasonPredicted
	}
	group := &state.RunwayGroups[0]
	group.ActiveRatePerHour = 44
	group.RateSchedule = []aman.RunwayGroupRatePoint{{EffectiveAt: now.Add(-time.Hour), ArrivalsPerHour: 44}}
	for i := range state.Flights[:2] {
		f := &state.Flights[i]
		entry := now.Add(time.Duration(i-1) * 82 * time.Second)
		f.SelectedFeederFix = state.Flights[0].SelectedFeederFix
		f.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
		f.HoldingStack, f.HoldingClearance, f.HoldingReleaseBasis = nil, nil, nil
		f.Prediction.HoldingFixETA, f.Prediction.HoldingPlan = nil, nil
		f.Slot.Time = entry.Add(12 * time.Minute)
		f.ApproachRelease = &aman.ApproachReleaseReservation{
			Episode: f.Callsign, HoldingID: *f.SelectedHolding, STARFamily: *f.SelectedSTARFamily, FeederFix: *f.SelectedFeederFix,
			RunwayGroupID: group.ID, HoldingEntryAt: now.Add(-5 * time.Minute), ReleaseAt: entry, ReleasedAt: &entry,
			Transit: 12 * time.Minute, RouteDigest: f.Prediction.GeometryDigest, PolicyVersion: "test",
		}
	}
	state.Flights[2].Slot.Time = now.Add(17 * time.Minute)
	changeRate, err := svc.SetRate(aman.CommandContext{ReceivedAt: now}, aman.SetRateCommand{
		Metadata:      aman.CommandMetadata{CommandID: "reduce-approach", ExpectedRevision: state.Revision},
		RunwayGroupID: group.ID, ArrivalsPerHour: 42, EffectiveAt: now,
	})
	require.NoError(t, err)
	change, err := changeRate(state)
	require.NoError(t, err)
	require.True(t, change.Changed)
	check := func(got aman.AirportState) {
		t.Helper()
		require.EqualValues(t, 42, got.RunwayGroups[0].ActiveRatePerHour)
		require.Equal(t, "ready", got.ReleaseBuffer.Status)
		require.Empty(t, got.ReleaseBuffer.BlockedReasons)
		for i := range state.Flights[:2] {
			require.Equal(t, state.Flights[i].ApproachRelease, got.Flights[i].ApproachRelease)
			require.Equal(t, state.Flights[i].Slot.Time, got.Flights[i].Slot.Time)
		}
		require.NotNil(t, got.Flights[2].ApproachRelease)
		require.Equal(t, now, got.Flights[2].ApproachRelease.ReleaseAt)
		event, err := frontendEvents.NewAMANStateEvent(got, aman.EffectiveAuthoritative, aman.TechnicalHealth{
			DesiredMode: got.Mode, EffectiveMode: aman.EffectiveAuthoritative,
		})
		require.NoError(t, err)
		buffer := event.Data.Header.ReleaseBuffer
		require.Equal(t, "ready", buffer.Status)
		require.Equal(t, 2, buffer.InApproach)
		require.Equal(t, 3, buffer.Projected)
	}
	check(change.State)
	restored := cloneGapState(t, change.State)
	svc.resequence(&restored, now.Add(time.Second))
	check(restored)
}

func TestAdvancedReleaseUsesRateAtApproachEntry(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:2]
	first := &state.Flights[0]
	second := &state.Flights[1]
	second.SelectedSTARFamily, second.SelectedHolding, second.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
	second.HoldingClearance.Hold = first.HoldingClearance.Hold
	second.HoldingStack.HoldingID = first.HoldingStack.HoldingID
	second.HoldingStack.FirstObservedAt = at.Add(-3 * time.Minute)
	second.HoldingReleaseBasis.HoldingID, second.HoldingReleaseBasis.Fix = first.HoldingReleaseBasis.HoldingID, first.HoldingReleaseBasis.Fix
	second.HoldingReleaseBasis.HoldingEntryTime = second.HoldingStack.FirstObservedAt
	first.Slot.Time, second.Slot.Time = at.Add(20*time.Minute), at.Add(21*time.Minute)
	state.RunwayGroups[0].RateSchedule = []aman.RunwayGroupRatePoint{{EffectiveAt: at.Add(-time.Hour), ArrivalsPerHour: 30}, {EffectiveAt: at.Add(5 * time.Minute), ArrivalsPerHour: 60}}
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, first.ApproachRelease.ReleaseAt)
	require.Equal(t, at.Add(2*time.Minute), second.ApproachRelease.ReleaseAt)
	require.Equal(t, at.Add(20*time.Minute), first.Slot.Time)
	require.Equal(t, at.Add(21*time.Minute), second.Slot.Time)
}

func TestPostponementKeepsAcceptedFutureStreamOrder(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:2]
	first, second := &state.Flights[0], &state.Flights[1]
	second.SelectedSTARFamily, second.SelectedHolding, second.SelectedFeederFix = first.SelectedSTARFamily, first.SelectedHolding, first.SelectedFeederFix
	second.HoldingClearance.Hold = first.HoldingClearance.Hold
	second.HoldingStack.HoldingID = first.HoldingStack.HoldingID
	second.HoldingStack.FirstObservedAt = at.Add(-3 * time.Minute)
	second.HoldingReleaseBasis.HoldingID, second.HoldingReleaseBasis.Fix = first.HoldingReleaseBasis.HoldingID, first.HoldingReleaseBasis.Fix
	second.HoldingReleaseBasis.HoldingEntryTime = second.HoldingStack.FirstObservedAt
	first.Slot.Time, second.Slot.Time = at.Add(18*time.Minute), at.Add(20*time.Minute)
	svc.refreshHoldingPlans(&state)
	first.ApproachRelease.ReleaseAt = at.Add(time.Minute)
	second.ApproachRelease.ReleaseAt = at.Add(2 * time.Minute)
	// A capacity change pushes the leader beyond the follower's old offer.
	first.Slot.Time = at.Add(40 * time.Minute)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at.Add(18*time.Minute), first.ApproachRelease.ReleaseAt)
	require.Equal(t, at.Add(18*time.Minute+90*time.Second), second.ApproachRelease.ReleaseAt)
	require.Equal(t, "ready", state.ReleaseBuffer.Status, "the nominal landing mismatch must not stop intake")
	require.Contains(t, state.ReleaseBuffer.AdvisoryReasons, "approach_release_timing_conflict")
}

func TestCancelledHoldCannotBlockFreshSameStreamLeader(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:1]
	leader := &state.Flights[0]
	leader.Slot.Time = leader.Slot.Time.Add(5 * time.Minute)
	laterSlot := *leader.Slot
	laterSlot.Time = laterSlot.Time.Add(4 * time.Minute)
	missing := aman.AMANFlight{Callsign: "MISSING", State: aman.StateAirborne, DataStatus: aman.DataStale,
		SelectedSTARFamily: leader.SelectedSTARFamily, SelectedFeederFix: leader.SelectedFeederFix,
		SelectedRunwayGroup: leader.SelectedRunwayGroup, Slot: &laterSlot}
	state.Flights = append(state.Flights, missing)
	baseline := cloneGapState(t, state)
	svc.refreshHoldingPlans(&baseline)
	require.NotNil(t, baseline.Flights[0].ApproachRelease)
	state.Flights[1].HoldingClearance = &aman.HoldingClearance{ObservedAt: at.Add(-time.Hour)}
	svc.refreshHoldingPlans(&state)
	require.NotNil(t, state.Flights[0].ApproachRelease, "a cancelled hold must not be used as evidence of earlier hold entry")
}
