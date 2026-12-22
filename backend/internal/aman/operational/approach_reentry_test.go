package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/trajectory"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

func TestApproachReleaseAfterHoldingReentry(t *testing.T) {
	svc, state, at := approachFixture(t)
	state.Flights = state.Flights[:1]
	prepareApproachEventFixture(&state, at)
	now := at
	svc.deps.Now = func() time.Time { return now }
	f := &state.Flights[0]
	f.UpdatedAt = at
	f.Prediction.OperationalReason = aman.OperationalReasonPredicted
	svc.deps.Terminal.ConfigVersion = f.Prediction.ConfigVersion
	transit := 3 * time.Minute
	f.Prediction.HoldingToFeederTransit = &transit
	hold := *f.SelectedHolding
	projection := trajectory.Result{
		SelectedHolding:    &navdata.HoldingPattern{ID: navdata.HoldingID(hold), Fix: navdata.FixID(hold)},
		HoldingFixPosition: &navdata.Coordinate{LatitudeDeg: 55, LongitudeDeg: 12},
	}
	observe := func(when time.Time, longitude float64) {
		now, state.GeneratedAt = when, when
		f.LatestObservation.Surveillance = &aman.SurveillanceFact{LatitudeDegrees: 55, LongitudeDegrees: longitude, ObservedAt: &when}
		observeHoldingEpisode(f, projection, *f.LatestObservation, now)
	}
	observe(at.Add(-time.Minute), 12)
	observe(at, 12)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, f.ApproachRelease.ReleaseAt)
	prior := f.ApproachRelease
	require.NoError(t, prior.Validate())
	original := cloneGapState(t, state)
	clearance := *f.HoldingClearance
	f.ReplaceHoldingClearance(&aman.HoldingClearance{ObservedAt: at.Add(time.Minute)})
	observe(at.Add(70*time.Second), 11.94)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, f.ApproachRelease.ReleaseAt)
	require.Equal(t, 1, state.ReleaseBuffer.Projected())
	state = cloneGapState(t, state)
	f = &state.Flights[0]
	clearance.ObservedAt = at.Add(75 * time.Second)
	f.ReplaceHoldingClearance(&clearance)
	svc.refreshHoldingPlans(&state)
	require.Nil(t, aman.ActiveHoldingEpisode(*f))
	require.Equal(t, prior.Episode, f.ApproachRelease.Episode)
	require.Equal(t, at, f.ApproachRelease.ReleaseAt)
	require.Equal(t, 1, state.ReleaseBuffer.Projected())

	// A level edit between the interpolated crossing and the next report
	// must not reset the time of the renewed clearance.
	edited := clearance
	level := int32(9000)
	edited.ClearedAltitude, edited.ObservedAt = &level, at.Add(115*time.Second)
	f.ReplaceHoldingClearance(&edited)

	// A fresh crossing starts another episode. The protected slot no longer
	// accommodates a hold, even if the surveillance stack kept its old clock.
	observe(at.Add(130*time.Second), 12.06)
	require.Equal(t, "fix_crossing", aman.ActiveHoldingEpisode(*f).Source)
	fixETA := now
	f.Prediction.HoldingFixETA = &fixETA
	f.Prediction.RawTETA = now.Add(12 * time.Minute)
	f.DataStatus = aman.DataStale
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, f.ApproachRelease.ReleaseAt)
	require.Equal(t, 1, state.ReleaseBuffer.Projected())
	f.DataStatus = aman.DataFresh
	reentry := cloneGapState(t, state)
	for _, scenario := range []string{"legacy", "estimated", "newer release"} {
		t.Run(scenario, func(t *testing.T) {
			kept := cloneGapState(t, reentry)
			flight := &kept.Flights[0]
			r := flight.ApproachRelease
			switch scenario {
			case "legacy":
				r.HoldingReentryAfter = nil
			case "estimated":
				flight.HoldingEpisode.Source = "estimated_detection"
			case "newer release":
				r.ReleasedAt = &now
			}
			svc.refreshHoldingPlans(&kept)
			require.Equal(t, r.Episode, flight.ApproachRelease.Episode)
			require.Equal(t, r.ReleaseAt, flight.ApproachRelease.ReleaseAt)
			require.Equal(t, 1, kept.ReleaseBuffer.Projected())
		})
	}
	svc.refreshHoldingPlans(&state)
	require.Nil(t, f.ApproachRelease)
	require.Nil(t, f.Prediction.HoldingPlan)
	require.Nil(t, aman.HoldingEAT(*f))
	require.Zero(t, state.ReleaseBuffer.Projected())

	t.Run("filtered prediction predates crossing", func(t *testing.T) {
		filtered := cloneGapState(t, reentry)
		flight := &filtered.Flights[0]
		flight.HoldingReleaseBasis = nil
		early := at.Add(80 * time.Second)
		flight.Prediction.HoldingFixETA = &early
		flight.Prediction.RawTETA = early.Add(10*time.Minute + 30*time.Second)
		// The derived release at +90s is before the observed crossing at +100s.
		for range 2 {
			svc.refreshHoldingPlans(&filtered)
			require.Nil(t, flight.Prediction.HoldingPlan)
			require.Nil(t, flight.ApproachRelease)
			require.Zero(t, filtered.ReleaseBuffer.Projected())
		}
		flight.Slot.Time = flight.Slot.Time.Add(20 * time.Minute)
		svc.refreshHoldingPlans(&filtered)
		require.Equal(t, at.Add(21*time.Minute+30*time.Second), flight.Prediction.HoldingPlan.ApproachReleaseTime)
		require.Empty(t, filtered.ReleaseBuffer.BlockedReasons)
	})

	t.Run("manual freeze at reentry", func(t *testing.T) {
		trial := cloneGapState(t, reentry)
		trial.Flights[0].FreezeReason = aman.FreezeManual
		trial.Flights[0].Slot.Time = now.Add(13 * time.Minute)
		for range 2 {
			svc.refreshHoldingPlans(&trial)
			require.Nil(t, trial.Flights[0].ApproachRelease)
			require.Zero(t, trial.ReleaseBuffer.Projected())
			trial = cloneGapState(t, trial)
		}
		trial.Flights[0].FreezeReason = aman.FreezeNone
		svc.refreshHoldingPlans(&trial)
		require.Equal(t, now, trial.Flights[0].ApproachRelease.ReleaseAt)
		require.False(t, trial.Flights[0].HoldingEpisode.PendingApproachAdmission)
	})

	for _, conflict := range []string{"stream spacing", "holding order", "initially no forecast", "outside lookahead"} {
		t.Run("declined replacement for "+conflict, func(t *testing.T) {
			trial := cloneGapState(t, reentry)
			imminent := now.Add(12*time.Minute + 30*time.Second)
			if conflict == "holding order" {
				trial.Flights[0].HoldingStack.FirstObservedAt = *trial.Flights[0].HoldingEpisode.StartedAt
			}
			leader := cloneGapState(t, original).Flights[0]
			leader.Callsign = "LEADER"
			leader.Slot.Time = now.Add(12 * time.Minute)
			leader.ApproachRelease.ReleaseAt = now
			leader.LatestObservation.Surveillance.ObservedAt = &now
			trial.Flights = append(trial.Flights, leader)
			if conflict == "initially no forecast" {
				svc.refreshHoldingPlans(&trial)
				require.Nil(t, trial.Flights[0].Prediction.HoldingPlan)
				require.Nil(t, trial.Flights[0].ApproachRelease)
				trial = cloneGapState(t, trial)
			}
			// The leader's accepted release leaves too little stream spacing.
			for i := range 2 {
				if conflict == "outside lookahead" && i == 1 {
					trial.Flights[0].Slot.Time = now.Add(35 * time.Minute)
					svc.refreshHoldingPlans(&trial)
					require.Nil(t, trial.Flights[0].ApproachRelease)
					require.NotNil(t, aman.HoldingEAT(trial.Flights[0]))
					trial = cloneGapState(t, trial)
				}
				trial.Flights[0].Slot.Time = imminent
				svc.refreshHoldingPlans(&trial)
				require.Equal(t, now, trial.Flights[1].ApproachRelease.ReleaseAt)
				require.Nil(t, trial.Flights[0].ApproachRelease)
				if conflict == "holding order" {
					require.Equal(t, &leader.Callsign, trial.Flights[0].Prediction.HoldingPlanBlockedBy)
					require.NotNil(t, aman.HoldingEAT(trial.Flights[0]))
				} else {
					require.Nil(t, aman.HoldingEAT(trial.Flights[0]))
				}
				require.Equal(t, 1, trial.ReleaseBuffer.Projected())
				trial = cloneGapState(t, trial)
			}
			trial.Flights[0].Slot.Time = now.Add(14 * time.Minute)
			svc.refreshHoldingPlans(&trial)
			require.Equal(t, now.Add(90*time.Second), trial.Flights[0].ApproachRelease.ReleaseAt)
			require.False(t, trial.Flights[0].HoldingEpisode.PendingApproachAdmission)
			require.Equal(t, 2, trial.ReleaseBuffer.Projected())
		})
	}

	// Moving the landing target later makes a new plan feasible.
	f.Slot.Time = f.Slot.Time.Add(20 * time.Minute)
	svc.refreshHoldingPlans(&state)
	for _, snapshot := range []aman.AirportState{state, cloneGapState(t, state)} {
		svc.refreshHoldingPlans(&snapshot)
		web, err := frontendEvents.NewAMANStateEvent(snapshot, aman.EffectiveAuthoritative, aman.TechnicalHealth{DesiredMode: snapshot.Mode, EffectiveMode: aman.EffectiveAuthoritative})
		require.NoError(t, err)
		require.Equal(t, "ready", web.Data.Header.ReleaseBuffer.Status)
		require.Zero(t, web.Data.Header.ReleaseBuffer.Projected)
		require.Empty(t, web.Data.Header.ReleaseBuffer.BlockedReasons)
		require.Equal(t, "2026-10-13T12:20:00.000Z", *web.Data.HoldingInformation[0].ReleaseTime)
		require.Equal(t, "2026-10-13T12:23:00.000Z", web.Data.HoldingInformation[0].FeederEAT.Time)
		tags, err := euroscopeEvents.NewAMANGainLossEvent(snapshot)
		require.NoError(t, err)
		require.Equal(t, at.Add(23*time.Minute).Unix(), tags.Values[0].GetHoldingEatUnixSeconds())
	}

	// A feasible new admission replaces the old one exactly once.
	state = reentry
	f = &state.Flights[0]
	f.Slot.Time = now.Add(14 * time.Minute)
	svc.refreshHoldingPlans(&state)
	require.NotNil(t, f.ApproachRelease)
	require.NotEqual(t, prior.Episode, f.ApproachRelease.Episode)
	require.Equal(t, now, f.ApproachRelease.ReleaseAt)
	require.Equal(t, 1, state.ReleaseBuffer.Projected())
	svc.refreshHoldingPlans(&state)
	require.Equal(t, now, f.ApproachRelease.ReleaseAt)
	require.Equal(t, 1, state.ReleaseBuffer.Projected())

	// Delayed strip events can reproject a position the previous episode
	// already used. Replaying it is not evidence of another physical entry.
	state = original
	f = &state.Flights[0]
	observe(at.Add(2*time.Minute), 12)
	f.ReplaceHoldingClearance(&aman.HoldingClearance{ObservedAt: at.Add(time.Minute)})
	f.ReplaceHoldingClearance(&clearance)
	observe(now, 12)
	svc.refreshHoldingPlans(&state)
	require.Equal(t, at, f.ApproachRelease.ReleaseAt)
	require.Equal(t, 1, state.ReleaseBuffer.Projected())
}
