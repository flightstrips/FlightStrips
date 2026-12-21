package frontend

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/navdata"
	"FlightStrips/internal/aman/release"
	euroscopeEvents "FlightStrips/pkg/events/euroscope"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestAMANSlotProtectionForRunwayPreview(t *testing.T) {
	state := goldenAMANState()
	flight := state.Flights[0]
	flight.State, flight.FreezeReason = aman.StateUnstable, aman.FreezeNone
	order := 1
	check := func(want string) {
		t.Helper()
		state.Flights[0] = flight
		event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
		require.NoError(t, err)
		require.Equal(t, want, event.Data.Flights[0].SlotProtectionReason)
	}
	check("none")
	flight.DataStatus = aman.DataStale
	check("retained_timing")
	flight.DataStatus = aman.DataFresh
	flight.LatestObservation = &aman.FlightObservation{
		Callsign: flight.Callsign, Origin: "ESSA", Destination: state.Airport, SourceStatus: aman.DataFresh, ReconciledAt: state.GeneratedAt,
	}
	flight.HoldingClearance = &aman.HoldingClearance{HoldType: aman.HoldingClearanceEnroute, Hold: "ROSBI", ObservedAt: state.GeneratedAt}
	check("holding")
	flight.HoldingClearance = nil
	flight.ManualPosition = &aman.ManualSequencePosition{AfterCallsign: "SAS456"}
	check("manual_order")
	flight.ManualPosition = nil
	flight.ManualOrder = &order
	check("manual_order")
	flight.State = aman.StateStable
	check("stable")
	flight.FreezeReason = aman.FreezeManual
	flight.FrozenAt, flight.FrozenSlot = &state.GeneratedAt, flight.Slot
	flight.FrozenOperationalTETA = &flight.Prediction.OperationalTETA
	check("manual")
}

func TestAMANAssignedSTARIsIndependentOfFamilyAndHold(t *testing.T) {
	state := goldenAMANState()
	flight := state.Flights[0]
	assigned, family, hold := "TESPI4C", "TESPI", "ROSBI"
	flight.LatestObservation = &aman.FlightObservation{AssignedSTAR: &assigned}
	flight.SelectedFeeder, flight.SelectedSTARFamily, flight.SelectedHolding = &family, &family, &hold
	mapped, err := mapAMANFlight(state.GeneratedAt, flight)
	require.NoError(t, err)
	require.Equal(t, assigned, *mapped.AssignedSTAR)
	require.Equal(t, family, *mapped.Star)
	require.Equal(t, hold, *mapped.HoldingFix)
	flight.LatestObservation.AssignedSTAR = nil
	mapped, err = mapAMANFlight(state.GeneratedAt, flight)
	require.NoError(t, err)
	require.Nil(t, mapped.AssignedSTAR)
}

func TestAMANOnlyPublishesFutureRateChangesInSchedule(t *testing.T) {
	state := goldenAMANState()
	later := state.GeneratedAt.Add(time.Hour)
	state.RunwayGroups[0].RateSchedule = []aman.RunwayGroupRatePoint{
		{EffectiveAt: state.GeneratedAt, ArrivalsPerHour: 30},
		{EffectiveAt: later, ArrivalsPerHour: 24},
	}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	at, err := aman.FormatTime(later)
	require.NoError(t, err)
	require.Equal(t, []AMANScheduledRate{{EffectiveAt: at, ArrivalsPerHour: 24}}, event.Data.RunwayGroups[0].ScheduledRates)
}

func TestAMANStateEventMatchesSharedV1Golden(t *testing.T) {
	event, err := NewAMANStateEvent(goldenAMANState(), aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)

	encoded, err := event.Marshal()
	require.NoError(t, err)
	expected, err := os.ReadFile("testdata/aman-state-v1.json")
	require.NoError(t, err)

	var actualJSON, expectedJSON any
	require.NoError(t, json.Unmarshal(encoded, &actualJSON))
	require.NoError(t, json.Unmarshal(expected, &expectedJSON))
	require.Equal(t, expectedJSON, actualJSON)
}

func TestReleaseTimingAdvisoryIsSeparateFromIntakeBlockers(t *testing.T) {
	state := goldenAMANState()
	state.ReleaseBuffer = &aman.ReleaseBufferSummary{Status: "ready", Target: 10, Reserved: 1,
		AdvisoryReasons: []string{"approach_release_timing_conflict"}}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, "ready", event.Data.Header.ReleaseBuffer.Status)
	require.Empty(t, event.Data.Header.ReleaseBuffer.BlockedReasons)
	require.Equal(t, state.ReleaseBuffer.AdvisoryReasons, event.Data.Header.ReleaseBuffer.AdvisoryReasons)
	require.Equal(t, 1, event.Data.Header.ReleaseBuffer.Projected)
}

func TestUnknownApproachWorkloadIdentifiesFlightsInHeader(t *testing.T) {
	state := goldenAMANState()
	state.ReleaseBuffer = &aman.ReleaseBufferSummary{Status: "degraded", Target: 10, Unknown: 2,
		UnknownCallsigns: []string{"GRL780", "SAS409"}}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	encoded, err := event.Marshal()
	require.NoError(t, err)
	var payload struct {
		Data struct {
			Header AMANHeader `json:"header"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(encoded, &payload))
	require.Equal(t, []string{"GRL780", "SAS409"}, payload.Data.Header.ReleaseBuffer.UnknownCallsigns)
}

// The times approximate the reported NSZ5YB case; this is not a live replay.
func TestApproachReleaseAdvanceExcludesAbsorptionFromBothGuidanceTransports(t *testing.T) {
	state := goldenAMANState()
	state.GeneratedAt = time.Date(2026, time.November, 13, 20, 11, 0, 0, time.UTC)
	flight := &state.Flights[0]
	flight.Callsign = "NSZ5YB"
	entry := state.GeneratedAt.Add(7 * time.Minute)
	flight.Slot.Time = state.GeneratedAt.Add(22 * time.Minute)
	flight.Prediction.RawTETA = state.GeneratedAt.Add(17 * time.Minute)
	flight.Prediction.OperationalTETA = flight.Prediction.RawTETA
	flight.Prediction.GeneratedAt, flight.Prediction.InputObservedAt = state.GeneratedAt, state.GeneratedAt
	flight.Prediction.HoldingFixETA = &entry
	flight.Prediction.GeometryDigest = "physical-path"
	flight.Prediction.Calculation = &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: "ILS-22L-RUNWAY"}}}
	baseline := flight.Slot.Time.Add(-10 * time.Minute)
	input := release.Input{
		Policy: &aman.ApproachReleasePolicy{Enabled: true, TargetBuffer: 10, TaperStart: 6, MaxAdvanceSeconds: 600, LookaheadSeconds: 120},
		Traffic: []release.Traffic{{
			Callsign: flight.Callsign, Active: true, Eligible: true,
			Episode: "future-hold", HoldingID: *flight.SelectedHolding, STARFamily: *flight.SelectedSTARFamily,
			FeederFix: *flight.SelectedFeederFix, RunwayGroupID: flight.Slot.RunwayGroupID, RouteDigest: "physical-path",
			EntryAt: entry, ReadyAt: entry, BaselineReleaseAt: baseline, SlotAt: flight.Slot.Time, Transit: 10 * time.Minute,
		}},
	}
	for _, test := range []struct {
		name     string
		elapsed  time.Duration
		reserved bool
	}{
		{"future readiness outside admission window", 0, false},
		{"one second outside admission window", 5 * time.Minute, false},
		{"early release enters admission window", 5*time.Minute + time.Second, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			input.At = state.GeneratedAt.Add(test.elapsed)
			planned := release.Plan(input)
			require.Equal(t, "ready", planned.Buffer.Status)
			reservation := planned.Decisions[0].Reservation
			flight.ApproachRelease = reservation
			flight.ApproachGuidance = nil
			if p, ok := release.GuidancePlans(input)[flight.Callsign]; ok && reservation == nil {
				flight.ApproachGuidance = &aman.ApproachGuidancePlan{HoldingID: *flight.SelectedHolding,
					RunwayGroupID: flight.Slot.RunwayGroupID, RouteDigest: "physical-path", SlotAt: flight.Slot.Time,
					PredictionAt: flight.Prediction.GeneratedAt, Plan: p}
			}
			plan := &aman.HoldingPlan{HoldingEntryTime: entry, ApproachReleaseTime: baseline,
				ExpectedHoldingDuration: 5 * time.Minute, PostHoldingTransit: 10 * time.Minute}
			if test.reserved {
				require.NotNil(t, reservation)
				require.NoError(t, reservation.Validate())
				require.Equal(t, entry.Add(time.Second), reservation.ReleaseAt)
				require.Equal(t, 299*time.Second, reservation.AdditionalApproachTime)
				plan.ApproachReleaseTime = reservation.ReleaseAt
				plan.ExpectedHoldingDuration = reservation.ReleaseAt.Sub(entry)
				plan.AdditionalApproachTime = reservation.AdditionalApproachTime
			} else {
				require.Nil(t, reservation, "spare capacity alone must not promise a distant admission")
			}
			require.NoError(t, plan.Validate())
			flight.Prediction.HoldingPlan = plan
			eat := plan.ApproachReleaseTime.Add(195 * time.Second)
			flight.DerivedFeederETA = &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: &eat}
			mapped, err := mapAMANFlight(input.At, *flight)
			require.NoError(t, err)
			require.EqualValues(t, -1, *mapped.GainLossSeconds, "controllers lose only time not planned for approach")
			require.EqualValues(t, 299, *mapped.ApproachAbsorptionSeconds)
			require.Equal(t, !test.reserved, mapped.ApproachReleaseForecastTime != nil)
			require.Equal(t, plan.AdditionalApproachTime > 0, mapped.AdditionalApproachSeconds != nil)
			if test.reserved {
				require.EqualValues(t, 299, *mapped.AdditionalApproachSeconds)
			}
			releaseTime, err := aman.FormatTime(plan.ApproachReleaseTime)
			require.NoError(t, err)
			require.Equal(t, releaseTime, *mapped.ApproachReleaseTime)
			feederTime, err := aman.FormatTime(eat)
			require.NoError(t, err)
			require.Equal(t, &AMANFeederEAT{Fix: *flight.SelectedFeederFix, Time: feederTime}, mapped.FeederEAT)
			es, err := euroscopeEvents.NewAMANGainLossEvent(aman.AirportState{Airport: state.Airport, GeneratedAt: input.At, Flights: []aman.AMANFlight{*flight}})
			require.NoError(t, err)
			require.EqualValues(t, -1, *es.Values[0].GainLossSeconds)
			require.Equal(t, *mapped.GuidanceTargetTime, *es.Values[0].TargetTime)
			require.Equal(t, eat.Unix(), *es.Values[0].HoldingEatUnixSeconds)
			if test.reserved {
				require.Nil(t, es.Values[0].ApproachReleaseForecastUnixSeconds)
			} else {
				require.Equal(t, entry.Add(time.Second).Unix(), *es.Values[0].ApproachReleaseForecastUnixSeconds)
			}
			predicted, err := time.Parse(time.RFC3339Nano, *es.Values[0].PredictedTime)
			require.NoError(t, err)
			target, err := time.Parse(time.RFC3339Nano, *es.Values[0].TargetTime)
			require.NoError(t, err)
			require.Equal(t, flight.Prediction.RawTETA, predicted)
			require.Equal(t, flight.Slot.Time.Add(-299*time.Second), target, "publish the effective runway target consistently with the guidance")
			require.Equal(t, "2026-11-13T20:33:00.000Z", mapped.Slot.Time, "the landing slot remains unchanged and inspectable")
		})
	}
}

func TestUnreliablePredictionSuppressesGuidanceInBothTransports(t *testing.T) {
	state := goldenAMANState()
	flight := &state.Flights[0]
	flight.PredictionFilter = &aman.PredictionFilterState{LastObservedAt: state.GeneratedAt, Unreliable: true, Pending: &aman.PredictionCandidate{TETA: flight.Prediction.RawTETA, FirstObservedAt: state.GeneratedAt, Since: state.GeneratedAt, Samples: 1}}
	flight.Prediction.Publishable = false
	reason := "prediction_unreliable"
	flight.Prediction.DegradationReason = &reason
	front, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	es, err := euroscopeEvents.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	require.Nil(t, front.Data.Flights[0].GainLossSeconds)
	require.Nil(t, es.Values[0].GainLossSeconds)
	require.NotNil(t, front.Data.Flights[0].Slot, "a degraded prediction never releases the reservation")
}

func TestFreshSurveillanceDoesNotMakeRetainedStaleGuidanceCurrentInEitherTransport(t *testing.T) {
	state := goldenAMANState()
	flight := &state.Flights[0]
	flight.DataStatus = aman.DataStale
	flight.FeederETA = &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: timePointer(flight.Prediction.HoldingPlan.ApproachReleaseTime.Add(195 * time.Second))}
	altitude, speed := 10000, 200.0
	flight.LatestObservation = &aman.FlightObservation{Callsign: flight.Callsign, Origin: "ESSA", Destination: state.Airport, SourceStatus: aman.DataFresh, ReconciledAt: state.GeneratedAt, Surveillance: &aman.SurveillanceFact{ObservedAt: &state.GeneratedAt, AltitudeFeet: &altitude, GroundspeedKnots: &speed, LatitudeDegrees: 56, LongitudeDegrees: 12}}
	reason := "route provider and cached terminal prediction unavailable"
	flight.PredictionFailureReason = &reason
	flight.Prediction.DegradationReason = &reason
	flight.Prediction.Calculation = &aman.PredictionCalculation{NoWindDuration: 20 * time.Minute, Duration: 20 * time.Minute, Legs: []aman.PredictionLeg{{ID: "terminal", From: "TESPI", To: "ILS-22L", DistanceNM: 80, NoWindDuration: 20 * time.Minute, Duration: 20 * time.Minute}}}
	front, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, "stale", front.Data.Flights[0].DataStatus)
	require.True(t, front.Data.Flights[0].SurveillanceFresh)
	require.Equal(t, reason, *front.Data.Flights[0].PredictionReason)
	require.NotNil(t, front.Data.Flights[0].GainLossSeconds)
	require.NotNil(t, front.Data.Flights[0].Slot)
	es, err := euroscopeEvents.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	wire, err := es.Marshal()
	require.NoError(t, err)
	_, payload, err := euroscopeEvents.UnmarshalEnvelope(wire)
	require.NoError(t, err)
	var decoded euroscopeEvents.AMANGainLossEvent
	require.NoError(t, proto.Unmarshal(payload, &decoded))
	require.Equal(t, "stale", decoded.Values[0].DataStatus)
	require.NotNil(t, decoded.Values[0].GainLossSeconds)
	require.NotNil(t, decoded.Values[0].HoldingEatUnixSeconds)
	require.Equal(t, aman.DataFresh, flight.LatestObservation.SourceStatus)
}

func TestAircraftDegradationIsScopedInBothTransports(t *testing.T) {
	for _, unreliable := range []bool{false, true} {
		t.Run(map[bool]string{false: "stale_input", true: "unreliable_prediction"}[unreliable], func(t *testing.T) {
			state := goldenAMANState()
			healthy := &state.Flights[0]
			healthy.Prediction.Calculation = &aman.PredictionCalculation{
				NoWindDuration: 20 * time.Minute, Duration: 20 * time.Minute,
				Legs: []aman.PredictionLeg{{ID: "terminal", From: "TESPI", To: "ILS-22L", DistanceNM: 80,
					NoWindDuration: 20 * time.Minute, Duration: 20 * time.Minute}},
			}
			affected := goldenAMANState().Flights[0]
			affected.Callsign = "AFFECTED"
			affected.Prediction.Calculation = healthy.Prediction.Calculation
			if unreliable {
				affected.PredictionFilter = &aman.PredictionFilterState{LastObservedAt: state.GeneratedAt, Unreliable: true,
					Pending: &aman.PredictionCandidate{TETA: affected.Prediction.RawTETA, FirstObservedAt: state.GeneratedAt, Since: state.GeneratedAt, Samples: 1}}
				affected.Prediction.Publishable = false
			} else {
				affected.DataStatus = aman.DataStale
			}
			reason := "missing_essential_data:groundspeed"
			if unreliable {
				reason = "prediction_unreliable"
			}
			affected.Prediction.DegradationReason = &reason
			state.Flights = append(state.Flights, affected)
			front, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
			require.NoError(t, err)
			require.True(t, front.Data.TechnicalHealth.Ready)
			require.True(t, front.Data.Authoritative)
			require.EqualValues(t, 120, *front.Data.Flights[0].GainLossSeconds)
			require.NotNil(t, front.Data.Flights[1].Slot)

			es, err := euroscopeEvents.NewAMANGainLossEvent(state)
			require.NoError(t, err)
			wire, err := es.Marshal()
			require.NoError(t, err)
			kind, payload, err := euroscopeEvents.UnmarshalEnvelope(wire)
			require.NoError(t, err)
			require.Equal(t, euroscopeEvents.AMANGainLoss, kind)
			var decoded euroscopeEvents.AMANGainLossEvent
			require.NoError(t, proto.Unmarshal(payload, &decoded))
			require.Len(t, decoded.Values, 2)
			require.True(t, decoded.Authoritative)
			require.EqualValues(t, 120, *decoded.Values[0].GainLossSeconds)
			require.Equal(t, "fresh", decoded.Values[0].DataStatus)
			if unreliable {
				require.Nil(t, decoded.Values[1].GainLossSeconds)
				require.Nil(t, decoded.Values[1].ReferencePoint)
				require.Nil(t, decoded.Values[1].TargetTime)
				require.Nil(t, decoded.Values[1].PredictedTime)
			} else {
				require.EqualValues(t, 120, *decoded.Values[1].GainLossSeconds)
				require.Equal(t, "stale", decoded.Values[1].DataStatus)
			}
		})
	}
}

func TestAMANStateEventAcceptsPostgresMicrosecondRoundTripWithoutAcceptingFutureInput(t *testing.T) {
	state := goldenAMANState()
	state.GeneratedAt = state.GeneratedAt.Add(695806 * time.Microsecond)
	state.Flights[0].Prediction.InputObservedAt = state.GeneratedAt.Add(700 * time.Nanosecond)
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err, "JSON retains source nanoseconds that the airport SQL timestamp loses")
	require.Equal(t, int64(0), *event.Data.Flights[0].InputAgeSeconds)
	state.Flights[0].Prediction.InputObservedAt = state.GeneratedAt.Add(time.Microsecond)
	_, err = NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.ErrorContains(t, err, "prediction input time follows state generation")
}

func TestAMANStateEventIncludesManualRemovalAndDiversionReason(t *testing.T) {
	for _, reason := range []aman.LifecycleReason{aman.LifecycleReasonManualRemoval, aman.LifecycleReasonDiverted} {
		t.Run(string(reason), func(t *testing.T) {
			state := goldenAMANState()
			flight := &state.Flights[0]
			flight.State, flight.FreezeReason = aman.StateRemoved, aman.FreezeNone
			flight.Slot, flight.Order, flight.ManualOrder, flight.QueueOffers = nil, nil, nil, nil
			flight.FrozenAt, flight.FrozenSlot, flight.FrozenOperationalTETA = nil, nil, nil
			flight.Lifecycle = &aman.LifecycleState{EnteredAt: state.GeneratedAt, Reason: reason, LastEventAt: state.GeneratedAt, LastEventID: "remove", LastEventFingerprint: "test"}
			event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
			require.NoError(t, err)
			require.Equal(t, "removed", event.Data.Flights[0].LifecycleState)
			require.Equal(t, string(reason), event.Data.Flights[0].LifecycleReason)
		})
	}
}

func TestAMANStateEventRemovesExpiredDisconnectedAircraftFromControllerView(t *testing.T) {
	state := goldenAMANState()
	flight := &state.Flights[0]
	flight.State, flight.DataStatus, flight.FreezeReason = aman.StateRemoved, aman.DataDisconnected, aman.FreezeNone
	flight.Slot, flight.Order, flight.ManualOrder = nil, nil, nil
	flight.FrozenSlot, flight.FrozenAt, flight.FrozenOperationalTETA = nil, nil, nil
	flight.Lifecycle = &aman.LifecycleState{
		EnteredAt: state.GeneratedAt, Reason: aman.LifecycleReasonSourceDisappearance,
		LastEventID: "expiry", LastEventFingerprint: "expiry", LastEventAt: state.GeneratedAt,
		Absence: &aman.AbsenceState{MissingSince: state.GeneratedAt.Add(-5 * time.Minute), RemovalDueAt: &state.GeneratedAt},
	}
	flight.LatestObservation = &aman.FlightObservation{Callsign: flight.Callsign, Origin: "ENGM", Destination: "EKCH", ReconciledAt: state.GeneratedAt, SourceStatus: aman.DataDisconnected}
	flight.HoldingClearance = &aman.HoldingClearance{Hold: "OLPIB", HoldType: aman.HoldingClearanceEnroute, ObservedAt: state.GeneratedAt.Add(-10 * time.Minute)}
	state.RunwayGroups[0].Selected, state.RunwayGroups[0].ActiveRatePerHour = true, 40

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Empty(t, event.Data.Flights)
	require.Empty(t, event.Data.HoldingInformation)
	for _, bucket := range event.Data.TrafficPrediction.Buckets {
		require.Empty(t, bucket.Flights)
	}
	for _, warning := range event.Data.Warnings {
		require.NotEqual(t, flight.Callsign, warning.Callsign)
	}
	// Mapping leaves the commit's removal marker available to lifecycle processing.
	require.Len(t, state.Flights, 1)
	flight.Lifecycle.Reason = aman.LifecycleReasonManualRemoval
	event, err = NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Len(t, event.Data.Flights, 1, "manual removal still needs its command confirmation")
}

func TestAMANStateEventProjectsCanonicalGapAndAuditedException(t *testing.T) {
	state := goldenAMANState()
	state.RunwayGroups[0].Gaps = []aman.RunwayGap{{ID: "gap-union", Start: testTime(10, 17), End: testTime(10, 19), Label: "approach stop", CreatedAt: testTime(9, 59), CreatedBy: "fmp-1"}}
	state.Flights[0].RunwayGapException = &aman.RunwayGapException{GapID: "gap-union", Callsign: state.Flights[0].Callsign, RunwayGroupID: state.RunwayGroups[0].ID, Opportunity: state.Flights[0].Slot.Time, CommandID: "manual-placement"}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, AMANRunwayGap{ID: "gap-union", Start: "2026-07-22T10:17:00.000Z", End: "2026-07-22T10:19:00.000Z", Label: "approach stop", CreatedAt: "2026-07-22T09:59:00.000Z", CreatedBy: "fmp-1"}, event.Data.RunwayGroups[0].Gaps[0])
	require.Equal(t, &AMANRunwayGapException{GapID: "gap-union", RunwayGroupID: "ARRIVAL-22", Opportunity: "2026-07-22T10:18:00.000Z", CommandID: "manual-placement"}, event.Data.Flights[0].RunwayGapException)
}

func TestAMANStateEventProjectsAircraftTargetFacts(t *testing.T) {
	state := goldenAMANState()
	aircraftType, wakeCategory, clearedAltitude := "B38M", "M", 7000
	state.Flights[0].LatestObservation = &aman.FlightObservation{
		Callsign: "SAS123", Origin: "ESSA", Destination: "EKCH",
		AircraftType: &aircraftType, WakeCategory: &wakeCategory, ClearedAltitude: &clearedAltitude, ReconciledAt: state.GeneratedAt, SourceStatus: aman.DataFresh,
	}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, &aircraftType, event.Data.Flights[0].AircraftType)
	require.Equal(t, &wakeCategory, event.Data.Flights[0].WakeCategory)
	require.Equal(t, &clearedAltitude, event.Data.Flights[0].ClearedAltitude)
}

func TestAMANStateEventProjectsFiniteAndIndefiniteRunwayClosures(t *testing.T) {
	state := goldenAMANState()
	end := testTime(10, 25)
	state.RunwayGroups[0].Closures = []aman.RunwayClosure{
		{ID: "finite", Start: testTime(10, 15), End: &end, Reason: "inspection", CreatedAt: testTime(9, 55), CreatedBy: "fmp-1"},
		{ID: "indefinite", Start: testTime(10, 30), Reason: "works", CreatedAt: testTime(9, 56), CreatedBy: "fmp-2"},
	}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, "2026-07-22T10:25:00.000Z", *event.Data.RunwayGroups[0].Closures[0].End)
	require.Nil(t, event.Data.RunwayGroups[0].Closures[1].End)
}

func TestAMANStateEventIncludesAuthoritativeTrafficPrediction(t *testing.T) {
	state := goldenAMANState()
	effective := state.GeneratedAt.Add(-time.Hour)
	state.RunwayGroups[0].Selected = true
	state.RunwayGroups[0].ActiveRatePerHour = 20
	state.RunwayGroups[0].RateEffectiveAt = &effective
	state.RunwayGroups[0].SelectionSchedule = []aman.RunwayGroupSelectionPoint{{EffectiveAt: effective}}
	state.RunwayGroups[0].RateSchedule = []aman.RunwayGroupRatePoint{{EffectiveAt: effective, ArrivalsPerHour: 20}}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, "2026-07-22T10:00:00.000Z", event.Data.TrafficPrediction.RangeStart)
	require.Equal(t, "2026-07-22T13:00:00.000Z", event.Data.TrafficPrediction.RangeEnd)
	require.Len(t, event.Data.TrafficPrediction.Buckets, 12)
	require.Equal(t, 1, event.Data.TrafficPrediction.Buckets[1].AirborneCount)
	require.Equal(t, "aman", event.Data.TrafficPrediction.Buckets[1].Flights[0].TimingSource)
	require.EqualValues(t, 20, event.Data.TrafficPrediction.Buckets[1].SelectedRate.ArrivalsPerHour)
	require.NotNil(t, event.Data.TrafficPrediction.DegradedReasons)
	require.Empty(t, event.Data.TrafficPrediction.DegradedReasons)
	encoded, err := event.Marshal()
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"degraded_reasons":[]`)
}

func TestAMANStateEventSerializesOptionalHoldingFacts(t *testing.T) {
	state := goldenAMANState()
	altitude := int32(12000)
	state.Flights[0].FeederETA = &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: timePointer(state.GeneratedAt.Add(21*time.Minute + 15*time.Second))}
	state.Flights[0].LatestObservation = &aman.FlightObservation{
		Callsign: "SAS123", Origin: "ESSA", Destination: " ekch ",
		ReconciledAt: state.GeneratedAt, SourceStatus: aman.DataFresh,
	}
	state.Flights[0].HoldingClearance = &aman.HoldingClearance{
		Hold: "ROSBI", HoldType: aman.HoldingClearanceEnroute, HoldEAT: "1015",
		ClearedAltitude: &altitude, ObservedAt: state.GeneratedAt,
	}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	releaseTime := "2026-07-22T10:18:00.000Z"
	require.Equal(t, []AMANHoldingEntry{{
		Callsign: "SAS123", Holding: "ROSBI", ReleaseTime: &releaseTime, FeederEAT: &AMANFeederEAT{Fix: "TNO", Time: "2026-07-22T10:21:15.000Z"},
		ClearedAltitude: &altitude, SourceStatus: "fresh", ObservedAt: "2026-07-22T10:00:00.000Z",
	}}, event.Data.HoldingInformation)

	encoded, err := event.Marshal()
	require.NoError(t, err)
	require.JSONEq(t, `{"callsign":"SAS123","holding":"ROSBI","eat":"2026-07-22T10:18:00.000Z","feeder_eat":{"fix":"TNO","time":"2026-07-22T10:21:15.000Z"},"cleared_altitude":12000,"source_status":"fresh","observed_at":"2026-07-22T10:00:00.000Z"}`, firstHoldingJSON(t, encoded))
}

func TestAMANStateEventSerializesMissingHoldingDataAsNull(t *testing.T) {
	state := goldenAMANState()
	state.Flights[0].Prediction.HoldingPlan = nil
	state.Flights[0].LatestObservation = &aman.FlightObservation{
		Callsign: "SAS123", Origin: "ESSA", Destination: "EKCH",
		ReconciledAt: state.GeneratedAt, SourceStatus: aman.DataFresh,
	}
	state.Flights[0].HoldingClearance = &aman.HoldingClearance{
		Hold: "OLPIB", HoldType: aman.HoldingClearanceEnroute, ObservedAt: state.GeneratedAt,
	}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Nil(t, event.Data.HoldingInformation[0].ReleaseTime)
	require.Nil(t, event.Data.HoldingInformation[0].FeederEAT)
	require.Nil(t, event.Data.HoldingInformation[0].ClearedAltitude)
	encoded, err := event.Marshal()
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"eat":null`)
	require.Contains(t, string(encoded), `"feeder_eat":null`)
	require.Contains(t, string(encoded), `"cleared_altitude":null`)
}

func firstHoldingJSON(t *testing.T, payload []byte) string {
	t.Helper()
	var event struct {
		Data struct {
			HoldingInformation []json.RawMessage `json:"holding_information"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(payload, &event))
	require.Len(t, event.Data.HoldingInformation, 1)
	return string(event.Data.HoldingInformation[0])
}

func TestAMANStateEventRejectsEffectiveModeHealthFromAnotherState(t *testing.T) {
	health := goldenAMANHealth()
	health.EffectiveMode = aman.EffectiveBlocked

	_, err := NewAMANStateEvent(goldenAMANState(), aman.EffectiveAuthoritative, health)
	require.EqualError(t, err, "map AMAN state event: effective mode and health must belong to the same state")
}

func TestAMANStateEventNormalizesDisabledComponentHealth(t *testing.T) {
	now := time.Date(2026, time.July, 22, 10, 0, 0, 0, time.UTC)
	state := aman.AirportState{
		Airport: "EKCH", GeneratedAt: now, PolicyVersion: "ekch-aman-v1", Mode: aman.ModeDisabled,
		Flights: []aman.AMANFlight{}, RunwayGroups: []aman.RunwayGroupPolicy{},
	}
	health := aman.EvaluateTechnicalHealth(aman.ModeDisabled, aman.ComponentHealth{}, aman.ComponentHealth{}, aman.ComponentHealth{}, aman.ComponentHealth{}, aman.ComponentHealth{}, aman.ComponentHealth{})

	event, err := NewAMANStateEvent(state, aman.EffectiveDisabled, health)
	require.NoError(t, err)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.Status)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.VATSIM.Status)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.Navigation.Status)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.Weather.Status)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.Repository.Status)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.Predictor.Status)
	require.Equal(t, "disabled", event.Data.TechnicalHealth.ReplayValidation.Status)
}

func TestAMANStateEventIncludesPersistedActiveRate(t *testing.T) {
	state := goldenAMANState()
	effective := state.GeneratedAt.Add(time.Minute)
	state.RunwayGroups[0].ActiveRatePerHour = 20
	state.RunwayGroups[0].RateEffectiveAt = &effective
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, uint32(20), *event.Data.RunwayGroups[0].ActiveRatePerHour)
	expected, err := aman.FormatTime(effective)
	require.NoError(t, err)
	require.Equal(t, expected, *event.Data.RunwayGroups[0].RateEffectiveAt)
}

func TestAMANStateEventProjectsImmutableCapacityReservation(t *testing.T) {
	state := goldenAMANState()
	state.RunwayGroups[0].CapacityReservations = []aman.RunwayCapacityReservation{{ID: "extra-1", Start: state.GeneratedAt.Add(time.Minute), End: state.GeneratedAt.Add(4 * time.Minute), Label: "FLIGHT", CreatedAt: state.GeneratedAt, CreatedBy: "1234567"}}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, AMANCapacityReservation{ID: "extra-1", Start: "2026-07-22T10:01:00.000Z", End: "2026-07-22T10:04:00.000Z", Label: "FLIGHT", CreatedAt: "2026-07-22T10:00:00.000Z", CreatedBy: "1234567"}, event.Data.RunwayGroups[0].CapacityReservations[0])
	require.Len(t, event.Data.Flights, 1, "capacity projection must not invent a flight")
}

func TestAMANStateEventIncludesRunwaySelectionStateAndSchedule(t *testing.T) {
	state := goldenAMANState()
	effective := state.GeneratedAt.Add(15 * time.Minute)
	conflict := "protected traffic conflict"
	state.RunwayGroups[0].SelectionSchedule = []aman.RunwayGroupSelectionPoint{{
		EffectiveAt: effective, CommandRevision: 7, Source: aman.RunwayGroupSelectionSourceFMPCommand,
	}}
	state.RunwayGroups[0].SelectionConflict = &conflict
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.True(t, event.Data.RunwayGroups[0].Selected)
	require.Equal(t, []string{"2026-07-22T10:15:00.000Z"}, event.Data.RunwayGroups[0].SelectionSchedule)
	require.Equal(t, conflict, *event.Data.RunwayGroups[0].SelectionConflict)
}

func TestAMANStateEventProjectsProtectedSameSTARWarningIdentity(t *testing.T) {
	state := goldenAMANState()
	state.RunwayGroups[0].SequenceWarnings = []aman.RunwayGroupSequenceWarning{{
		Code: "protected_same_star_spacing", Callsign: "TRAIL", RelatedCallsign: "LEAD", STARFamily: "MONAK",
	}}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, []AMANRunwayGroupSequenceWarning{{
		Code: "protected_same_star_spacing", Callsign: "TRAIL", RelatedCallsign: "LEAD", STARFamily: "MONAK",
	}}, event.Data.RunwayGroups[0].SequenceWarnings)
}

func TestAMANStateEventProjectsCompleteCurrentWarnings(t *testing.T) {
	state := goldenAMANState()
	state.RunwayGroups[0].SequenceWarnings = []aman.RunwayGroupSequenceWarning{{
		Code: "protected_same_star_spacing", Callsign: "TRAIL", RelatedCallsign: "LEAD", STARFamily: "MONAK",
	}}
	health := goldenAMANHealth()
	reason := "airac_expired"
	health.Status, health.Ready = aman.HealthDegraded, false
	health.Navigation = aman.ComponentHealth{Status: aman.HealthDegraded, Reason: reason}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, health)
	require.NoError(t, err)
	require.Len(t, event.Data.Warnings, 3)
	require.Equal(t, AMANWarning{
		ID:     `warning:"sequence"/-/"protected_same_star_spacing"/"ARRIVAL-22"/"TRAIL"/"LEAD"`,
		Source: "sequence", Severity: "error", Code: "protected_same_star_spacing",
		RunwayGroupID: stringPointer(&state.RunwayGroups[0].ID), Callsign: stringPointer(&state.RunwayGroups[0].SequenceWarnings[0].Callsign),
		RelatedCallsign: stringPointer(&state.RunwayGroups[0].SequenceWarnings[0].RelatedCallsign),
		Message:         "Flights TRAIL and LEAD conflict with protected MONAK spacing on runway group ARRIVAL-22",
	}, event.Data.Warnings[0])
	require.Equal(t, "technical_health", event.Data.Warnings[1].Source)
	require.Equal(t, "navigation", *event.Data.Warnings[1].Component)
	require.Equal(t, "airac_expired", event.Data.Warnings[1].Code)

	clearState := goldenAMANState()
	for index := range clearState.RunwayGroups {
		clearState.RunwayGroups[index].Selected = true
		clearState.RunwayGroups[index].ActiveRatePerHour = 40
		at := clearState.GeneratedAt.Add(-time.Hour)
		clearState.RunwayGroups[index].RateEffectiveAt = &at
	}
	clearEvent, err := NewAMANStateEvent(clearState, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.NotNil(t, clearEvent.Data.Warnings)
	require.Empty(t, clearEvent.Data.Warnings)
	encoded, err := clearEvent.Marshal()
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"warnings":[]`)
}

func TestAMANWarningsAreAdditiveForLegacyV1Decoders(t *testing.T) {
	event, err := NewAMANStateEvent(goldenAMANState(), aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	encoded, err := event.Marshal()
	require.NoError(t, err)

	var legacy struct {
		Version int `json:"version"`
		Data    struct {
			Airport string `json:"airport"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(encoded, &legacy))
	require.Equal(t, AMANWireVersion, legacy.Version)
	require.Equal(t, "EKCH", legacy.Data.Airport)
}

func TestAMANStateEventPublishesTrafficTimingDetailsInCurrentWarnings(t *testing.T) {
	state := goldenAMANState()
	state.Flights = []aman.AMANFlight{{Callsign: "BAW822", State: aman.StatePlanned, DataStatus: aman.DataFresh,
		FreezeReason: aman.FreezeNone, UpdatedAt: state.GeneratedAt}}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	var timing *AMANWarning
	for index := range event.Data.Warnings {
		if event.Data.Warnings[index].Callsign != nil && *event.Data.Warnings[index].Callsign == "BAW822" {
			timing = &event.Data.Warnings[index]
		}
	}
	require.NotNil(t, timing)
	require.Equal(t, "traffic_prediction", timing.Source)
	require.Equal(t, "missing_departure_timing", timing.Code)
	require.Contains(t, timing.Message, "off-block time (EOBT)")
	require.Contains(t, timing.Message, "enroute duration (EET)")
	require.Contains(t, event.Data.TrafficPrediction.DegradedReasons, "missing_timing:BAW822")
}

func TestAMANStateEventProjectsActiveRunwayGroupsInConfiguredOrder(t *testing.T) {
	state := goldenAMANState()
	state.RunwayGroups = append(state.RunwayGroups, aman.RunwayGroupPolicy{ID: "ARRIVAL-04"})
	state.ActiveRunwayGroups = []aman.RunwayGroupID{"ARRIVAL-04", "ARRIVAL-22"}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, []string{"ARRIVAL-22", "ARRIVAL-04"}, event.Data.ActiveRunwayGroups)
	require.Equal(t, []string{"ARRIVAL-22", "ARRIVAL-04"}, []string{
		event.Data.Header.ActiveRunwayGroups[0].ID, event.Data.Header.ActiveRunwayGroups[1].ID,
	})
}

func TestAMANStateEventProjectsAuthoritativeHeaderSummaryWithoutInventingWind(t *testing.T) {
	state := goldenAMANState()
	altitude := 2_000
	state.Flights[0].LatestObservation = &aman.FlightObservation{
		Callsign: "SAS123", Origin: "ESSA", Destination: "EKCH",
		ReconciledAt: state.GeneratedAt, SourceStatus: aman.DataFresh,
		Surveillance: &aman.SurveillanceFact{AltitudeFeet: &altitude, ObservedAt: &state.GeneratedAt},
	}
	state.Flights[0].TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: state.GeneratedAt}
	effective := state.GeneratedAt.Add(-time.Hour)
	state.RunwayGroups[0].ActiveRatePerHour, state.RunwayGroups[0].RateEffectiveAt = 20, &effective
	state.ActiveRunwayGroups = []aman.RunwayGroupID{"ARRIVAL-22"}
	health := goldenAMANHealth()
	health.Status, health.Ready, health.BlockedReasons = aman.HealthDegraded, false, []string{"weather_degraded"}

	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, health)
	require.NoError(t, err)
	require.Equal(t, AMANHeaderReadiness{Status: "degraded", Ready: false, BlockedReasons: []string{"weather_degraded"}}, event.Data.Header.Readiness)
	require.Equal(t, 1, event.Data.Header.TrafficSummary.TMAAbove1500FeetCount)
	require.Equal(t, 1, event.Data.Header.TrafficSummary.MaestroHorizonCount)
	require.EqualValues(t, 20, *event.Data.Header.ActiveRunwayGroups[0].ActiveRatePerHour)
	require.Nil(t, event.Data.Header.Wind, "the upper-wind predictor is not an authoritative surface-wind source")
}

func TestAMANStateEventOmitsActiveRunwayGroupsForLegacyState(t *testing.T) {
	event, err := NewAMANStateEvent(goldenAMANState(), aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	encoded, err := event.Marshal()
	require.NoError(t, err)
	var payload struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(encoded, &payload))
	require.NotContains(t, payload.Data, "active_runway_groups")
}

func TestAMANFlightProjectsTMAFreezeForNewAndLegacyV1Decoders(t *testing.T) {
	state := goldenAMANState()
	state.Flights[0].FreezeReason = aman.FreezeTMA
	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Equal(t, AMANFreezeTMA, mapped.FreezeReason)

	encoded, err := json.Marshal(mapped)
	require.NoError(t, err)
	var legacy struct {
		Callsign     string `json:"callsign"`
		FreezeReason string `json:"freeze_reason"`
	}
	require.NoError(t, json.Unmarshal(encoded, &legacy))
	require.Equal(t, "SAS123", legacy.Callsign)
	require.Equal(t, "tma", legacy.FreezeReason)
}

func TestAMANFlightProjectsDesequencedDispositionAdditively(t *testing.T) {
	state := goldenAMANState()
	state.Flights[0].SequenceDisposition = aman.SequenceDispositionDesequenced
	state.Flights[0].Expedited = true
	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Equal(t, "desequenced", mapped.SequenceDisposition)
	require.True(t, mapped.Expedited)

	encoded, err := json.Marshal(mapped)
	require.NoError(t, err)
	var legacy struct {
		Callsign string `json:"callsign"`
	}
	require.NoError(t, json.Unmarshal(encoded, &legacy))
	require.Equal(t, "SAS123", legacy.Callsign)
}

func TestAMANFlightRejectsUnknownFreezeReason(t *testing.T) {
	state := goldenAMANState()
	state.Flights[0].FreezeReason = aman.FreezeReason("future")
	_, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.EqualError(t, err, `unsupported freeze reason "future"`)
}

func TestAMANStateEventActiveSetIsAdditiveForLegacyV1Decoders(t *testing.T) {
	state := goldenAMANState()
	state.ActiveRunwayGroups = []aman.RunwayGroupID{"ARRIVAL-22"}
	event, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	encoded, err := event.Marshal()
	require.NoError(t, err)

	var legacy struct {
		Data struct {
			RunwayGroups []AMANRunwayGroup `json:"runway_groups"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(encoded, &legacy))
	require.Equal(t, "ARRIVAL-22", legacy.Data.RunwayGroups[0].ID)
	require.True(t, legacy.Data.RunwayGroups[0].Selected)
}

func TestProjectAMANTimelineConfigOrdersMappingsAndPreservesUnusedSides(t *testing.T) {
	tespi, tudlo, ernov := navdata.STARFamilyID("TESPI"), navdata.STARFamilyID("TUDLO"), navdata.STARFamilyID("ERNOV")
	source := []navdata.TimelineMapping{{ID: 3, Left: &ernov}, {ID: 1, Left: &tespi, Right: &tudlo}}
	projected := ProjectAMANTimelineConfig("EKCH-AIP-2609-V4", source)
	require.Equal(t, &AMANTimelineConfig{Version: "EKCH-AIP-2609-V4", Mappings: []AMANTimelineMapping{
		{ID: 1, Left: stringPointer(&tespi), Right: stringPointer(&tudlo)},
		{ID: 3, Left: stringPointer(&ernov), Right: nil},
	}}, projected)
	require.Equal(t, navdata.TimelineMappingID(3), source[0].ID, "projection must not mutate source order")
}

func TestAMANTimelineConfigIsOptionalAndAdditiveForLegacyV1Decoders(t *testing.T) {
	event, err := NewAMANStateEvent(goldenAMANState(), aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Nil(t, ProjectAMANTimelineConfig("", nil))
	tespi := navdata.STARFamilyID("TESPI")
	event.Data.TimelineConfig = ProjectAMANTimelineConfig("mapping-v1", []navdata.TimelineMapping{{ID: 1, Left: &tespi}})
	encoded, err := event.Marshal()
	require.NoError(t, err)

	var legacy struct {
		Version int `json:"version"`
		Data    struct {
			Airport string `json:"airport"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(encoded, &legacy))
	require.Equal(t, AMANWireVersion, legacy.Version)
	require.Equal(t, "EKCH", legacy.Data.Airport)
}

func TestAMANFlightOmitsNonPublishablePredictionData(t *testing.T) {
	state := goldenAMANState()
	state.Flights[0].Prediction.Publishable = false
	reason := "missing_essential_data:surveillance"
	state.Flights[0].Prediction.DegradationReason = &reason

	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Nil(t, mapped.RawTETA)
	require.Nil(t, mapped.OperationalTETA)
	require.Nil(t, mapped.Confidence)
	require.Nil(t, mapped.Provenance)
	require.Nil(t, mapped.InputAgeSeconds)
	require.Nil(t, mapped.DistanceToGoNM)
	require.NotNil(t, mapped.GainLossSeconds, "retain guidance against the protected slot during temporary prediction loss")
	require.NotNil(t, mapped.Slot, "protected slot publication is independent from prediction publication")
}

func TestAMANFlightRoundsLegacyFractionalInputAgeForWire(t *testing.T) {
	state := goldenAMANState()
	state.GeneratedAt = state.GeneratedAt.Add(time.Minute + 600*time.Millisecond)
	state.Flights[0].Prediction.RawTETA = state.Flights[0].Prediction.RawTETA.Add(600 * time.Millisecond)
	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Equal(t, "TESPI", *mapped.Star)
	require.Equal(t, "TESPI", *mapped.STARFamily)
	require.Equal(t, "TNO", *mapped.FeederFix)
	require.Equal(t, "ROSBI", *mapped.HoldingFix)
	require.EqualValues(t, 121, *mapped.InputAgeSeconds)
	require.EqualValues(t, 120, *mapped.GainLossSeconds)
}

func TestAMANFlightUsesLiveRawTETAForGainLossWhenOperationalTETAIsFrozen(t *testing.T) {
	state := goldenAMANState()
	state.Flights[0].FreezeReason = aman.FreezeSuperstable
	state.Flights[0].Prediction.OperationalTETA = state.Flights[0].Slot.Time.Add(-9 * time.Minute)
	state.Flights[0].Prediction.RawTETA = state.Flights[0].Slot.Time.Add(20 * time.Second)

	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.EqualValues(t, 20, *mapped.GainLossSeconds)
}

func TestAMANFlightSerializesFeederETAProvenanceWithoutInventingPassedTime(t *testing.T) {
	state := goldenAMANState()
	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Equal(t, "2026-07-22T10:12:00.000Z", *mapped.FeederFixETA)
	require.Equal(t, "route", *mapped.FeederFixETASource)
	require.False(t, *mapped.FeederFixPassed)

	state.Flights[0].FeederETA = &aman.FeederETAState{Source: aman.FeederETASourcePassed, Passed: true}
	mapped, err = mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Nil(t, mapped.FeederFixETA)
	require.Equal(t, "passed", *mapped.FeederFixETASource)
	require.True(t, *mapped.FeederFixPassed)
}

func TestAMANFlightPublishesPendingGoAroundEvidence(t *testing.T) {
	state := goldenAMANState()
	detectedAt := state.GeneratedAt.Add(-time.Minute)
	state.Flights[0].GoAroundConfirmation = &aman.GoAroundConfirmation{
		EpisodeID: "flight-123/go-around/1", Reason: "climb", DetectedAt: detectedAt,
		EvidenceTimes: []time.Time{detectedAt.Add(-time.Second), detectedAt}, Status: aman.GoAroundConfirmationPending,
	}

	mapped, err := mapAMANFlight(state.GeneratedAt, state.Flights[0])
	require.NoError(t, err)
	require.Equal(t, "flight-123/go-around/1", mapped.GoAroundConfirmation.EpisodeID)
	require.Equal(t, "pending", mapped.GoAroundConfirmation.Status)
	require.Len(t, mapped.GoAroundConfirmation.EvidenceTimes, 2)
	require.Nil(t, mapped.GoAroundConfirmation.DecidedAt)
}

func TestAMANCommandRejectionCarriesStableCorrelation(t *testing.T) {
	event, err := NewAMANCommandRejectedEvent("command-7", 9, &aman.DomainError{
		Class: aman.ErrorRevisionConflict, Message: "revision changed",
	}, true)
	require.NoError(t, err)
	require.Equal(t, AMANCommandRejectedEvent{Version: 1, Data: AMANCommandRejection{
		CommandID: "command-7", Code: "revision_conflict", Message: "revision changed", CurrentRevision: 9, Retryable: true,
	}}, event)
}

func goldenAMANState() aman.AirportState {
	now := time.Date(2026, time.July, 22, 10, 0, 0, 0, time.UTC)
	runwayGroup := aman.RunwayGroupID("ARRIVAL-22")
	starFamily, feederFix, holding := "TESPI", "TNO", "ROSBI"
	dtg := 87.5
	return aman.AirportState{
		Airport: "EKCH", Revision: 7, GeneratedAt: now, PolicyVersion: "ekch-aman-v1",
		Mode: aman.ModeAuthoritative, Authoritative: true,
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: runwayGroup, Selected: true}},
		Flights: []aman.AMANFlight{{
			Callsign: "SAS123",
			State:    aman.StateStable, DataStatus: aman.DataFresh, SelectedRunwayGroup: &runwayGroup,
			SelectedFeeder: &starFamily, SelectedSTARFamily: &starFamily, SelectedFeederFix: &feederFix, SelectedHolding: &holding,
			FeederETA:       &aman.FeederETAState{ETA: timePointer(now.Add(12 * time.Minute)), Source: aman.FeederETASourceRoute},
			ActiveRouteFact: &aman.RouteFact{ID: "route-fact-1", Fix: "SOK", ObservedAt: now.Add(-2 * time.Minute), State: aman.RouteFactActive},
			Prediction: &aman.Prediction{
				RawTETA: now.Add(20 * time.Minute), OperationalTETA: now.Add(19 * time.Minute), OperationalReason: aman.OperationalReasonSmoothed,
				GeneratedAt: now, InputObservedAt: now.Add(-time.Minute), Confidence: aman.ConfidenceHigh, Publishable: true,
				DatasetVersion: "2607", GeometryDigest: "geometry-sha256", DistanceToGoNM: &dtg,
				HoldingFixETA: timePointer(now.Add(10 * time.Minute)), HoldingPlan: &aman.HoldingPlan{HoldingEntryTime: now.Add(10 * time.Minute), ApproachReleaseTime: now.Add(18 * time.Minute), ExpectedHoldingDuration: 8 * time.Minute, PostHoldingTransit: 10 * time.Minute}, ModelVersion: "performance-wind-v1", ConfigVersion: "ekch-v1", Sources: []string{"vatsim", "airacnet"},
			},
			FreezeReason: aman.FreezeNone,
			Slot:         &aman.Slot{Time: now.Add(18 * time.Minute), RunwayGroupID: runwayGroup, Sequence: 3, Revision: 7, Reason: "rate_wtc"},
			Order:        intPointer(3), QueueOffers: []aman.QueueOffer{}, UpdatedAt: now,
		}},
	}
}

func goldenAMANHealth() aman.TechnicalHealth {
	now := time.Date(2026, time.July, 22, 10, 0, 0, 0, time.UTC)
	age := float64(0)
	ready := aman.ComponentHealth{Status: aman.HealthReady, UpdatedAt: &now, AgeSeconds: &age}
	return aman.TechnicalHealth{
		Enabled: true, Mode: aman.ModeAuthoritative, DesiredMode: aman.ModeAuthoritative,
		EffectiveMode: aman.EffectiveAuthoritative, AuthorityAllowed: true, Ready: true, Status: aman.HealthReady,
		BlockedReasons: []string{}, VATSIM: ready, Navigation: ready, Weather: ready,
		Repository: ready, Predictor: ready, ReplayValidation: ready,
	}
}

func timePointer(value time.Time) *time.Time { return &value }
func intPointer(value int) *int              { return &value }
func testTime(hour, minute int) time.Time {
	return time.Date(2026, 7, 22, hour, minute, 0, 0, time.UTC)
}

func TestSurveillanceEligibilityExpiresIndependentlyOfFreshPrediction(t *testing.T) {
	state := goldenAMANState()
	altitude, speed := 10000, 200.0
	observed := state.GeneratedAt.Add(-aman.ArrivalSurveillanceFreshness - time.Second)
	state.Flights[0].LatestObservation = &aman.FlightObservation{Callsign: state.Flights[0].Callsign, Origin: "ESSA", Destination: state.Airport, ReconciledAt: state.GeneratedAt, SourceStatus: aman.DataFresh, Surveillance: &aman.SurveillanceFact{ObservedAt: &observed, AltitudeFeet: &altitude, GroundspeedKnots: &speed, LatitudeDegrees: 56, LongitudeDegrees: 12}}
	front, err := NewAMANStateEvent(state, aman.EffectiveAuthoritative, goldenAMANHealth())
	require.NoError(t, err)
	require.Equal(t, "fresh", front.Data.Flights[0].DataStatus)
	require.False(t, front.Data.Flights[0].SurveillanceFresh)
}
