package euroscope_test

import (
	"FlightStrips/internal/aman"
	"FlightStrips/pkg/events/euroscope"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestAMANGainLossGoldenFixture(t *testing.T) {
	now := time.Date(2026, time.September, 8, 12, 0, 0, 0, time.UTC)
	slot := aman.Slot{Time: now.Add(10 * time.Minute), RunwayGroupID: "22", Sequence: 1, Revision: 42, Reason: "sequence"}
	starFamily, feederFix, holdingFix := "TESPI", "TNO", "ROSBI"
	feederETA := now.Add(5 * time.Minute)
	state := aman.AirportState{
		Airport: "EKCH", Revision: 42, GeneratedAt: now, PolicyVersion: "test", Mode: aman.ModeAuthoritative,
		Authoritative: true,
		Flights: []aman.AMANFlight{
			{Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataFresh, FreezeReason: aman.FreezeNone, Slot: &slot,
				SelectedSTARFamily: &starFamily, SelectedFeederFix: &feederFix, SelectedHolding: &holdingFix,
				TMAEntry:   &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now},
				FeederETA:  &aman.FeederETAState{ETA: &feederETA, Source: aman.FeederETASourceHolding},
				Prediction: &aman.Prediction{RawTETA: slot.Time.Add(90 * time.Second), OperationalTETA: slot.Time.Add(90 * time.Second), Publishable: true, Calculation: &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: "ILS-22L-RUNWAY"}}}}},
			{Callsign: "DAT456", State: aman.StateUnstable, DataStatus: aman.DataStale, FreezeReason: aman.FreezeNone},
			{Callsign: "SAS789", State: aman.StateStable, DataStatus: aman.DataFresh, FreezeReason: aman.FreezeNone,
				SelectedSTARFamily: &starFamily, SelectedFeederFix: &feederFix,
				FeederETA: &aman.FeederETAState{Source: aman.FeederETASourcePassed, Passed: true}},
		},
	}
	event, err := euroscope.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	require.Equal(t, "ILS-22L-RUNWAY", *event.Values[0].ReferencePoint)
	targetTime, err := time.Parse(time.RFC3339Nano, *event.Values[0].TargetTime)
	require.NoError(t, err)
	predictedTime, err := time.Parse(time.RFC3339Nano, *event.Values[0].PredictedTime)
	require.NoError(t, err)
	require.Equal(t, *event.Values[0].GainLossSeconds, int64(predictedTime.Sub(targetTime)/time.Second))
	payload, err := event.Marshal()
	require.NoError(t, err)

	eventType, inner, err := euroscope.UnmarshalEnvelope(payload)
	require.NoError(t, err)
	require.Equal(t, euroscope.AMANGainLoss, eventType)
	var decoded euroscope.AMANGainLossEvent
	require.NoError(t, proto.Unmarshal(inner, &decoded))
	require.EqualValues(t, 1, decoded.Version)
	require.EqualValues(t, 42, decoded.Revision)
	require.True(t, decoded.Authoritative)
	require.Len(t, decoded.Values, 3)
	require.Empty(t, decoded.Values[0].FlightId, "the legacy wire field is no longer populated")
	require.Equal(t, "TESPI", decoded.Values[0].GetStarFamily())
	require.Equal(t, "TNO", decoded.Values[0].GetFeederFix())
	require.Equal(t, "ROSBI", decoded.Values[0].GetHoldingFix())
	require.Equal(t, "2026-09-08T12:05:00.000Z", decoded.Values[0].GetFeederFixEta())
	require.Equal(t, "holding", decoded.Values[0].GetFeederFixEtaSource())
	require.False(t, decoded.Values[0].GetFeederFixPassed())
	require.True(t, decoded.Values[0].GetInsideTma())
	require.Nil(t, decoded.Values[1].StarFamily, "old payloads omit additive identity fields")
	require.Nil(t, decoded.Values[1].FeederFix, "old payloads omit additive identity fields")
	require.Nil(t, decoded.Values[1].HoldingFix, "old payloads omit additive identity fields")
	require.Nil(t, decoded.Values[1].FeederFixEta, "old payloads omit additive feeder timing fields")
	require.Nil(t, decoded.Values[1].FeederFixEtaSource, "old payloads omit additive feeder timing fields")
	require.Nil(t, decoded.Values[1].FeederFixPassed, "old payloads omit additive feeder timing fields")
	require.Nil(t, decoded.Values[1].InsideTma, "old payloads omit additive TMA containment")
	require.Nil(t, decoded.Values[2].FeederFixEta, "passed state must not invent an ETA")
	require.Equal(t, "passed", decoded.Values[2].GetFeederFixEtaSource())
	require.True(t, decoded.Values[2].GetFeederFixPassed())
}

func TestAMANGainLossIsAlwaysAuthoritativeForEuroScope(t *testing.T) {
	event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{
		Airport: "EKCH", GeneratedAt: time.Date(2026, time.September, 8, 12, 0, 0, 0, time.UTC),
		Authoritative: false,
	})

	require.NoError(t, err)
	require.True(t, event.Authoritative)
}

func TestAMANGainLossPublishesHoldingEATIndependentlyOfLandingGuidance(t *testing.T) {
	now := time.Date(2026, time.November, 10, 23, 59, 0, 0, time.UTC)
	eat := now.Add(4 * time.Minute)
	feeder := "TNO"
	flight := aman.AMANFlight{
		Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataFresh,
		Slot:              &aman.Slot{Time: eat.Add(10 * time.Minute)},
		Prediction:        &aman.Prediction{Publishable: true, HoldingPlan: &aman.HoldingPlan{ApproachReleaseTime: eat.Add(-195 * time.Second)}},
		SelectedFeederFix: &feeder, FeederETA: &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: &eat},
	}
	for _, status := range []aman.DataStatus{aman.DataFresh, aman.DataStale, aman.DataDisconnected} {
		flight.DataStatus = status
		event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{flight}})
		require.NoError(t, err)
		payload, err := event.Marshal()
		require.NoError(t, err)
		_, inner, err := euroscope.UnmarshalEnvelope(payload)
		require.NoError(t, err)
		var decoded euroscope.AMANGainLossEvent
		require.NoError(t, proto.Unmarshal(inner, &decoded))
		require.NotNil(t, decoded.Values[0].HoldingEatUnixSeconds)
		require.Equal(t, eat.Unix(), decoded.Values[0].GetHoldingEatUnixSeconds())
		require.Nil(t, decoded.Values[0].GainLossSeconds)
		require.Nil(t, decoded.Values[0].LandingGainLossSeconds)
		require.Equal(t, string(status), decoded.Values[0].DataStatus)
	}

	for _, change := range []struct {
		name  string
		apply func(*aman.AMANFlight)
	}{
		{"no prediction", func(f *aman.AMANFlight) { f.Prediction = nil }},
		{"unpublishable", func(f *aman.AMANFlight) { f.Prediction.Publishable = false }},
		{"no plan", func(f *aman.AMANFlight) { f.Prediction.HoldingPlan = nil }},
		{"missing feeder", func(f *aman.AMANFlight) { f.SelectedFeederFix = nil }},
		{"missing timing", func(f *aman.AMANFlight) { f.FeederETA = nil }},
		{"zero release", func(f *aman.AMANFlight) { f.Prediction.HoldingPlan.ApproachReleaseTime = time.Time{} }},
		{"no slot", func(f *aman.AMANFlight) { f.Slot = nil }},
		{"landed", func(f *aman.AMANFlight) { f.State = aman.StateLanded }},
	} {
		t.Run(change.name, func(t *testing.T) {
			copy := flight
			prediction, plan := *flight.Prediction, *flight.Prediction.HoldingPlan
			copy.Prediction, prediction.HoldingPlan = &prediction, &plan
			change.apply(&copy)
			event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{copy}})
			require.NoError(t, err)
			require.Nil(t, event.Values[0].HoldingEatUnixSeconds)
		})
	}
}

func TestAMANGainLossForHoldsTracksCurrentRunwayPredictionAgainstSlot(t *testing.T) {
	now := time.Date(2026, time.September, 8, 12, 0, 0, 0, time.UTC)
	slot, release, eat := now.Add(20*time.Minute), now.Add(10*time.Minute), now.Add(13*time.Minute)
	feeder := "TNO"
	flight := aman.AMANFlight{
		Callsign: "SAS123", DataStatus: aman.DataFresh, SelectedFeederFix: &feeder,
		Slot:            &aman.Slot{Time: slot, RunwayGroupID: "22"},
		ApproachRelease: &aman.ApproachReleaseReservation{RunwayGroupID: "22", ReleaseAt: release, Transit: 7 * time.Minute},
		Prediction: &aman.Prediction{
			GeneratedAt: now, Publishable: true,
			HoldingPlan: &aman.HoldingPlan{ApproachReleaseTime: release, FeederEAT: &eat},
			Calculation: &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: "ROSBI"}, {To: "TNO"}, {To: "ILS-22L-RUNWAY"}}},
		},
	}
	for _, loss := range []time.Duration{6 * time.Minute, 4 * time.Minute, 3 * time.Minute} {
		flight.Prediction.RawTETA = slot.Add(-loss)
		event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{flight}})
		require.NoError(t, err)
		payload, err := event.Marshal()
		require.NoError(t, err)
		_, inner, err := euroscope.UnmarshalEnvelope(payload)
		require.NoError(t, err)
		var decoded euroscope.AMANGainLossEvent
		require.NoError(t, proto.Unmarshal(inner, &decoded))
		value := decoded.Values[0]
		require.Equal(t, eat.Unix(), value.GetHoldingEatUnixSeconds())
		require.EqualValues(t, -loss/time.Second, value.GetLandingGainLossSeconds())
		require.EqualValues(t, (3*time.Minute-loss)/time.Second, value.GetGainLossSeconds(), "ordinary guidance still accounts for approach absorption")
	}
	flight.Prediction.RawTETA = slot.Add(-4*time.Minute - 250*time.Millisecond)
	event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{flight}})
	require.NoError(t, err)
	require.EqualValues(t, -241, event.Values[0].GetLandingGainLossSeconds(), "a fractional loss above four minutes stays hidden")
	require.EqualValues(t, -60, event.Values[0].GetGainLossSeconds(), "ordinary guidance still rounds to the nearest second")
}

func TestAMANGainLossForLightAircraftUsesRETARoute(t *testing.T) {
	now := time.Date(2026, time.September, 8, 12, 0, 0, 0, time.UTC)
	reta, eat, feeder := now.Add(17*time.Minute), now.Add(8*time.Minute), "TNO"
	prediction := &aman.Prediction{
		Basis: aman.PredictionBasisRETA, RawRETA: &reta, RawTETA: reta, Publishable: true,
		RouteEstimate: []aman.PredictionLeg{{To: "TNO"}, {To: "ILS-22L-RUNWAY"}},
		HoldingPlan:   &aman.HoldingPlan{ApproachReleaseTime: eat, FeederEAT: &eat},
	}
	state := aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{{
		Callsign: "OYABC", DataStatus: aman.DataFresh, SelectedFeederFix: &feeder,
		Slot: &aman.Slot{Time: now.Add(20 * time.Minute)}, Prediction: prediction,
	}}}
	event, err := euroscope.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	value := event.Values[0]
	require.EqualValues(t, -180, value.GetLandingGainLossSeconds())
	require.Nil(t, value.GainLossSeconds, "RETA alone must not enable ordinary guidance outside a hold")
	require.Nil(t, value.ReferencePoint)
	require.Nil(t, value.PredictedTime)
	require.Nil(t, value.TargetTime)
	require.Equal(t, eat.Unix(), value.GetHoldingEatUnixSeconds())

	prediction.RouteEstimate = nil
	event, err = euroscope.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	require.Nil(t, event.Values[0].LandingGainLossSeconds)
	require.Nil(t, event.Values[0].GainLossSeconds)
	require.Equal(t, eat.Unix(), event.Values[0].GetHoldingEatUnixSeconds())
}

func TestAMANGainLossUsesLiveRawTETAWhenOperationalTETAIsFrozen(t *testing.T) {
	now := time.Date(2026, time.September, 8, 12, 0, 0, 0, time.UTC)
	slot := aman.Slot{Time: now.Add(10 * time.Minute), RunwayGroupID: "22", Sequence: 1, Revision: 42, Reason: "sequence"}
	state := aman.AirportState{
		Airport: "EKCH", GeneratedAt: now,
		Flights: []aman.AMANFlight{{
			Callsign: "SAS123", DataStatus: aman.DataFresh, Slot: &slot,
			FreezeReason: aman.FreezeSuperstable,
			Prediction: &aman.Prediction{
				RawTETA: slot.Time.Add(20 * time.Second), OperationalTETA: slot.Time.Add(-9 * time.Minute), Publishable: true,
				Calculation: &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: "ILS-22L-RUNWAY"}}},
			},
		}},
	}

	event, err := euroscope.NewAMANGainLossEvent(state)
	require.NoError(t, err)
	require.EqualValues(t, 20, *event.Values[0].GainLossSeconds)
	require.Equal(t, "2026-09-08T12:10:20.000Z", *event.Values[0].PredictedTime)
}

func TestAMANGainLossPublishesSmoothedRetainedGuidanceWithMatchingClock(t *testing.T) {
	now := time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)
	target := now.Add(20 * time.Minute)
	flight := aman.AMANFlight{Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataStale,
		Slot: &aman.Slot{Time: target}, Prediction: &aman.Prediction{RawTETA: target.Add(-15 * time.Minute), GeneratedAt: now,
			Calculation: &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: "ILS-22L-RUNWAY"}}}},
		RawTETASamples: []aman.RawTETASample{
			{TETA: target.Add(-time.Minute), GeneratedAt: now.Add(-20 * time.Second)},
			{TETA: target.Add(-50 * time.Second), GeneratedAt: now.Add(-10 * time.Second)},
			{TETA: target.Add(-15 * time.Minute), GeneratedAt: now},
		}}
	event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{flight}})
	require.NoError(t, err)
	require.EqualValues(t, -60, *event.Values[0].GainLossSeconds)
	require.EqualValues(t, -900, *event.Values[0].LandingGainLossSeconds, "the current position must not be smoothed across holding legs")
	require.Equal(t, "2026-10-04T12:19:00.000Z", *event.Values[0].PredictedTime)
	require.Equal(t, "stale", event.Values[0].DataStatus)
	flight.State = aman.StateLanded
	event, err = euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: []aman.AMANFlight{flight}})
	require.NoError(t, err)
	require.Nil(t, event.Values[0].GainLossSeconds)
	require.Nil(t, event.Values[0].LandingGainLossSeconds)
}

func TestAMANGainLossExcludesRemovedIdentitiesFromReplacement(t *testing.T) {
	now := time.Date(2026, time.September, 14, 18, 0, 0, 0, time.UTC)
	live := aman.AMANFlight{
		Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataFresh,
		Slot: &aman.Slot{Time: now.Add(10 * time.Minute)},
		Prediction: &aman.Prediction{
			RawTETA: now.Add(11 * time.Minute), OperationalTETA: now.Add(11 * time.Minute), Publishable: true,
			Calculation: &aman.PredictionCalculation{Legs: []aman.PredictionLeg{{To: "ILS-22L-RUNWAY"}}},
		},
	}
	removed := live
	removed.State, removed.Slot = aman.StateRemoved, nil
	for _, flights := range [][]aman.AMANFlight{{removed, live}, {live, removed}, {removed}} {
		event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{
			Airport: "EKCH", Revision: 42, GeneratedAt: now, Flights: flights,
		})
		require.NoError(t, err)
		payload, err := event.Marshal()
		require.NoError(t, err)
		_, inner, err := euroscope.UnmarshalEnvelope(payload)
		require.NoError(t, err)
		var decoded euroscope.AMANGainLossEvent
		require.NoError(t, proto.Unmarshal(inner, &decoded))
		if len(flights) == 1 {
			require.Empty(t, decoded.Values, "a complete empty replacement clears retired tags")
			continue
		}
		// EuroScope rejects the entire replacement on duplicate callsigns,
		// even when the retired identity has no gain/loss value.
		require.Len(t, decoded.Values, 1)
		require.Empty(t, decoded.Values[0].FlightId)
		require.EqualValues(t, 60, decoded.Values[0].GetGainLossSeconds())
	}
}

func TestAMANGainLossPublishesOneCurrentRowPerNormalizedCallsign(t *testing.T) {
	now := time.Date(2026, time.September, 14, 18, 0, 0, 0, time.UTC)
	old := aman.AMANFlight{Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataFresh, UpdatedAt: now.Add(-time.Minute)}
	current := old
	current.Callsign, current.UpdatedAt = " sas123 ", now
	other := old
	other.Callsign = "DAT456"
	for _, flights := range [][]aman.AMANFlight{{old, current, other}, {current, old, other}} {
		event, err := euroscope.NewAMANGainLossEvent(aman.AirportState{Airport: "EKCH", GeneratedAt: now, Flights: flights})
		require.NoError(t, err)
		require.Len(t, event.Values, 2)
		require.Equal(t, "SAS123", event.Values[0].Callsign)
		require.Empty(t, event.Values[0].FlightId)
		require.Equal(t, "DAT456", event.Values[1].Callsign)
	}
}
