package prediction

import (
	"encoding/json"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"github.com/stretchr/testify/require"
)

func TestReducePersistsMedianDeadbandRateLimitAndBypasses(t *testing.T) {
	now := predictionTime()
	config := DefaultConfig()
	config.Deadband = 30 * time.Second
	config.MaximumRoutineMove = 2 * time.Minute
	flight := predictionFlight(now)

	first, err := Reduce(config, flight, Input{Raw: rawPrediction(now, now.Add(20*time.Minute)), State: aman.StateStable})
	require.NoError(t, err)
	require.Equal(t, now.Add(20*time.Minute), first.Flight.Prediction.OperationalTETA)

	second, err := Reduce(config, first.Flight, Input{Raw: rawPrediction(now.Add(time.Minute), now.Add(20*time.Minute+10*time.Second)), State: aman.StateStable})
	require.NoError(t, err)
	require.Equal(t, now.Add(20*time.Minute), second.Flight.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonDeadband, second.Flight.Prediction.OperationalReason)

	third, err := Reduce(config, second.Flight, Input{Raw: rawPrediction(now.Add(2*time.Minute), now.Add(30*time.Minute)), State: aman.StateStable})
	require.NoError(t, err)
	require.Len(t, third.Flight.RawTETASamples, 3)
	require.Equal(t, now.Add(20*time.Minute), third.Flight.Prediction.OperationalTETA)

	fourth, err := Reduce(config, third.Flight, Input{Raw: rawPrediction(now.Add(3*time.Minute), now.Add(30*time.Minute)), State: aman.StateStable})
	require.NoError(t, err)
	require.Len(t, fourth.Flight.RawTETASamples, 3)
	require.Equal(t, now.Add(22*time.Minute), fourth.Flight.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonRateLimited, fourth.Flight.Prediction.OperationalReason)

	persisted, err := json.Marshal(third.Flight)
	require.NoError(t, err)
	var restored aman.AMANFlight
	require.NoError(t, json.Unmarshal(persisted, &restored))
	restarted, err := Reduce(config, restored, Input{Raw: rawPrediction(now.Add(3*time.Minute), now.Add(30*time.Minute)), State: aman.StateStable})
	require.NoError(t, err)
	require.Equal(t, fourth.Flight.RawTETASamples, restarted.Flight.RawTETASamples)
	require.Equal(t, fourth.Flight.Prediction.OperationalTETA, restarted.Flight.Prediction.OperationalTETA)

	route, err := Reduce(config, fourth.Flight, Input{Raw: rawPrediction(now.Add(4*time.Minute), now.Add(35*time.Minute)), State: aman.StateStable, RouteRevision: true})
	require.NoError(t, err)
	require.Equal(t, now.Add(35*time.Minute), route.Flight.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonRouteRevision, route.Flight.Prediction.OperationalReason)

	unstable, err := Reduce(config, route.Flight, Input{Raw: rawPrediction(now.Add(5*time.Minute), now.Add(40*time.Minute)), State: aman.StateUnstable})
	require.NoError(t, err)
	require.Equal(t, now.Add(40*time.Minute), unstable.Flight.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonFirstUnstable, unstable.Flight.Prediction.OperationalReason)
}

func TestReduceReplacesPreliminaryOperationalTimeWithFirstPhysicalPrediction(t *testing.T) {
	now := predictionTime()
	flight := predictionFlight(now)
	flight.Prediction = &aman.Prediction{
		RawTETA:           now.Add(8 * time.Hour),
		OperationalTETA:   now.Add(8 * time.Hour),
		OperationalReason: aman.OperationalReasonPredicted,
		GeneratedAt:       now.Add(-time.Minute),
		ModelVersion:      "aman-airborne-takeoff-eet-v1",
		ConfigVersion:     "test",
		Confidence:        aman.ConfidenceMedium,
		Publishable:       true,
	}

	firstPhysical, err := Reduce(DefaultConfig(), flight, Input{
		Raw:                          rawPrediction(now, now.Add(2*time.Hour)),
		State:                        aman.StateAirborne,
		ReplacePreliminaryPrediction: true,
	})
	require.NoError(t, err)
	require.Equal(t, now.Add(2*time.Hour), firstPhysical.Flight.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonPredicted, firstPhysical.Flight.Prediction.OperationalReason)

	next, err := Reduce(DefaultConfig(), firstPhysical.Flight, Input{
		Raw:   rawPrediction(now.Add(time.Minute), now.Add(2*time.Hour+10*time.Minute)),
		State: aman.StateAirborne,
	})
	require.NoError(t, err)
	require.Equal(t, now.Add(2*time.Hour+time.Minute), next.Flight.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonRateLimited, next.Flight.Prediction.OperationalReason)
}

func TestReacquiredRouteResetsStaleTimingWithoutReleasingFreezes(t *testing.T) {
	for _, freeze := range []aman.FreezeReason{aman.FreezeNone, aman.FreezeManual, aman.FreezeTMA, aman.FreezeSuperstable} {
		t.Run(string(freeze), func(t *testing.T) {
			now := predictionTime()
			oldETA, recoveredETA := now.Add(time.Hour), now.Add(20*time.Minute)
			flight := predictionFlight(now)
			old := rawPrediction(now.Add(-20*time.Minute), oldETA)
			old.OperationalTETA, old.OperationalReason = oldETA, aman.OperationalReasonRateLimited
			flight.Prediction, flight.FreezeReason = &old, freeze
			flight.RawTETASamples = []aman.RawTETASample{
				{TETA: oldETA, GeneratedAt: now.Add(-22 * time.Minute)},
				{TETA: oldETA, GeneratedAt: now.Add(-21 * time.Minute)},
				{TETA: oldETA, GeneratedAt: now.Add(-20 * time.Minute)},
			}
			if freeze != aman.FreezeNone {
				frozenAt := now.Add(-20 * time.Minute)
				flight.FrozenAt, flight.FrozenOperationalTETA = &frozenAt, &oldETA
			}
			result, err := Reduce(DefaultConfig(), flight, Input{Raw: rawPrediction(now, recoveredETA), State: aman.StateStable, ReacquiredRoute: true})
			require.NoError(t, err)
			require.Len(t, result.Flight.RawTETASamples, 1)
			require.Equal(t, freeze, result.Flight.FreezeReason)
			if freeze != aman.FreezeNone {
				require.Equal(t, oldETA, result.Flight.Prediction.OperationalTETA)
				return
			}
			require.Equal(t, recoveredETA, result.Flight.Prediction.OperationalTETA)
			require.Equal(t, aman.OperationalReasonRouteRecovery, result.Flight.Prediction.OperationalReason)
			next, err := Reduce(DefaultConfig(), result.Flight, Input{Raw: rawPrediction(now.Add(time.Minute), recoveredETA), State: aman.StateStable})
			require.NoError(t, err)
			require.Equal(t, recoveredETA, next.Flight.Prediction.OperationalTETA, "old samples must not reintroduce the obsolete ETA")
		})
	}
}

func TestReduceRestoresWindowAndSuperstableFreezeDeterministically(t *testing.T) {
	now := predictionTime()
	config := DefaultConfig()
	config.ExcessiveDrift = time.Minute
	slot := aman.Slot{Time: now.Add(25 * time.Minute), RunwayGroupID: "north", Sequence: 3, Reason: "spacing"}
	freezeRaw := rawPrediction(now, now.Add(20*time.Minute))

	frozen, err := Reduce(config, predictionFlight(now), Input{Raw: freezeRaw, State: aman.StateStable, Slot: &slot})
	require.NoError(t, err)
	freezeAt, frozenTETA, frozenSlot := now, frozen.Flight.Prediction.OperationalTETA, slot
	frozen.Flight.FreezeReason = aman.FreezeSuperstable
	frozen.Flight.FrozenAt, frozen.Flight.FrozenOperationalTETA, frozen.Flight.FrozenSlot = &freezeAt, &frozenTETA, &frozenSlot
	frozen.Flight.Prediction.OperationalReason = aman.OperationalReasonSuperstableFreeze
	require.Equal(t, aman.FreezeSuperstable, frozen.Flight.FreezeReason)
	require.Equal(t, aman.OperationalReasonSuperstableFreeze, frozen.Flight.Prediction.OperationalReason)
	require.NotNil(t, frozen.Flight.FrozenSlot)
	require.Equal(t, slot, *frozen.Flight.FrozenSlot)

	persisted, err := json.Marshal(frozen.Flight)
	require.NoError(t, err)
	var restored aman.AMANFlight
	require.NoError(t, json.Unmarshal(persisted, &restored))
	require.NoError(t, restored.Validate())

	drifted, err := Reduce(config, restored, Input{Raw: rawPrediction(now.Add(time.Minute), now.Add(24*time.Minute)), State: aman.StateStable, RouteRevision: true})
	require.NoError(t, err)
	require.Equal(t, now.Add(20*time.Minute), drifted.Flight.Prediction.OperationalTETA)
	require.True(t, drifted.ExcessiveDrift)
	require.Equal(t, 4*time.Minute, drifted.RawDrift)

	manual := now.Add(22 * time.Minute)
	overridden, err := Reduce(config, drifted.Flight, Input{Raw: rawPrediction(now.Add(2*time.Minute), now.Add(23*time.Minute)), State: aman.StateStable, ManualOverride: &manual})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeManual, overridden.Flight.FreezeReason)
	require.Equal(t, manual, overridden.Flight.Prediction.OperationalTETA)

	released, err := Reduce(config, overridden.Flight, Input{Raw: rawPrediction(now.Add(3*time.Minute), now.Add(23*time.Minute)), State: aman.StateStable, ReleaseFreeze: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, released.Flight.FreezeReason)
	require.NotEqual(t, aman.OperationalReasonManualOverride, released.Flight.Prediction.OperationalReason)

	goAround, err := Reduce(config, released.Flight, Input{Raw: rawPrediction(now.Add(4*time.Minute), now.Add(30*time.Minute)), State: aman.StateGoAround, ConfirmedGoAround: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, goAround.Flight.FreezeReason)
	require.Nil(t, goAround.Flight.Slot)
	require.Equal(t, now.Add(30*time.Minute), goAround.Flight.Prediction.OperationalTETA)
}

func TestReduceDoesNotDeriveSuperstableFromHoldingFixETA(t *testing.T) {
	now := predictionTime()
	config := DefaultConfig()
	raw := rawPrediction(now, now.Add(20*time.Minute))
	holdingFix := now.Add(10 * time.Minute)
	raw.HoldingFixETA = &holdingFix
	slot := aman.Slot{Time: now.Add(25 * time.Minute), RunwayGroupID: "north", Sequence: 1, Reason: "spacing"}

	result, err := Reduce(config, predictionFlight(now), Input{Raw: raw, State: aman.StateStable, Slot: &slot})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, result.Flight.FreezeReason)

	raw = rawPrediction(now.Add(time.Minute), now.Add(20*time.Minute))
	holdingFix = raw.GeneratedAt.Add(10 * time.Minute)
	raw.HoldingFixETA = &holdingFix
	result, err = Reduce(config, predictionFlight(now), Input{Raw: raw, State: aman.StateStable})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, result.Flight.FreezeReason)

	withoutSelectedHolding := predictionFlight(now)
	withoutSelectedHolding.SelectedHolding = nil
	result, err = Reduce(config, withoutSelectedHolding, Input{Raw: raw, State: aman.StateStable, Slot: &slot})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, result.Flight.FreezeReason)
}

func TestReduceTMAFreezeSurvivesRoutineReleaseUntilGoAround(t *testing.T) {
	now := predictionTime()
	slot := aman.Slot{Time: now.Add(25 * time.Minute), RunwayGroupID: "north", Sequence: 1, Reason: "spacing"}
	frozen, err := Reduce(DefaultConfig(), predictionFlight(now), Input{Raw: rawPrediction(now, now.Add(20*time.Minute)), State: aman.StateStable, Slot: &slot, FreezeForTMA: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeTMA, frozen.Flight.FreezeReason)
	require.Equal(t, aman.OperationalReasonTMAFreeze, frozen.Flight.Prediction.OperationalReason)
	require.Equal(t, slot, *frozen.Flight.FrozenSlot)

	stillFrozen, err := Reduce(DefaultConfig(), frozen.Flight, Input{Raw: rawPrediction(now.Add(time.Minute), now.Add(30*time.Minute)), State: aman.StateStable, ReleaseFreeze: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeTMA, stillFrozen.Flight.FreezeReason)
	require.Equal(t, frozen.Flight.Prediction.OperationalTETA, stillFrozen.Flight.Prediction.OperationalTETA)

	goAround, err := Reduce(DefaultConfig(), stillFrozen.Flight, Input{Raw: rawPrediction(now.Add(2*time.Minute), now.Add(35*time.Minute)), State: aman.StateGoAround, ConfirmedGoAround: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, goAround.Flight.FreezeReason)
	require.Nil(t, goAround.Flight.Slot)
}

func TestReduceConfirmedHoldingReleasesOnlyTMACapture(t *testing.T) {
	now := predictionTime()
	slot := aman.Slot{Time: now.Add(25 * time.Minute), RunwayGroupID: "north", Sequence: 1, Reason: "spacing"}
	initial, err := Reduce(DefaultConfig(), predictionFlight(now), Input{Raw: rawPrediction(now, now.Add(20*time.Minute)), State: aman.StateStable, Slot: &slot, FreezeForTMA: true})
	require.NoError(t, err)
	f := initial.Flight
	f.HoldingStack = &aman.HoldingStackState{HoldingID: *f.SelectedHolding, Confirmed: true, FirstObservedAt: now}
	raw := rawPrediction(now.Add(time.Minute), now.Add(22*time.Minute))
	raw.HoldingFixETA = &now
	got, err := Reduce(DefaultConfig(), f, Input{Raw: raw, State: aman.StateStable, FreezeForTMA: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, got.Flight.FreezeReason)
	require.Nil(t, got.Flight.FrozenOperationalTETA)
	require.Nil(t, got.Flight.FrozenAt)
	require.Nil(t, got.Flight.FrozenSlot)
	require.Equal(t, slot, *got.Flight.Slot)
	require.NotEqual(t, aman.OperationalReasonTMAFreeze, got.Flight.Prediction.OperationalReason)
	require.Equal(t, aman.OperationalReasonTMAFreeze, initial.Flight.Prediction.OperationalReason)

	for _, reason := range []aman.FreezeReason{aman.FreezeManual, aman.FreezeSuperstable} {
		f.FreezeReason = reason
		got, err = Reduce(DefaultConfig(), f, Input{Raw: raw, State: aman.StateStable, FreezeForTMA: true})
		require.NoError(t, err)
		require.Equal(t, reason, got.Flight.FreezeReason)
		require.Equal(t, slot, *got.Flight.FrozenSlot)
	}
}

func TestReduceTMAFreezeCanProtectAnUnsequencedFlight(t *testing.T) {
	now := predictionTime()
	frozen, err := Reduce(DefaultConfig(), predictionFlight(now), Input{Raw: rawPrediction(now, now.Add(20*time.Minute)), State: aman.StateStable, FreezeForTMA: true})
	require.NoError(t, err)
	require.Equal(t, aman.FreezeTMA, frozen.Flight.FreezeReason)
	require.Nil(t, frozen.Flight.FrozenSlot)
	require.NoError(t, frozen.Flight.Validate())
}

func TestReduceIgnoresStaleRawAndFrozenSlotUpdates(t *testing.T) {
	now := predictionTime()
	config := DefaultConfig()
	slot := aman.Slot{Time: now.Add(25 * time.Minute), RunwayGroupID: "north", Sequence: 1, Reason: "spacing"}
	raw := rawPrediction(now, now.Add(20*time.Minute))

	frozen, err := Reduce(config, predictionFlight(now), Input{Raw: raw, State: aman.StateStable, Slot: &slot})
	require.NoError(t, err)
	freezeAt, frozenTETA, frozenSlot := now, frozen.Flight.Prediction.OperationalTETA, slot
	frozen.Flight.FreezeReason = aman.FreezeSuperstable
	frozen.Flight.FrozenAt, frozen.Flight.FrozenOperationalTETA, frozen.Flight.FrozenSlot = &freezeAt, &frozenTETA, &frozenSlot
	frozen.Flight.Prediction.OperationalReason = aman.OperationalReasonSuperstableFreeze
	require.Equal(t, aman.FreezeSuperstable, frozen.Flight.FreezeReason)

	changedSlot := slot
	changedSlot.Time = changedSlot.Time.Add(time.Minute)
	current, err := Reduce(config, frozen.Flight, Input{Raw: rawPrediction(now.Add(time.Minute), now.Add(24*time.Minute)), State: aman.StateStable, Slot: &changedSlot})
	require.NoError(t, err)
	require.Equal(t, slot, *current.Flight.Slot)
	require.Equal(t, slot, *current.Flight.FrozenSlot)

	stale, err := Reduce(config, current.Flight, Input{Raw: rawPrediction(now, now.Add(40*time.Minute)), State: aman.StateStable})
	require.NoError(t, err)
	require.Equal(t, current.Flight, stale.Flight)
}

func TestOperationalOverrideActionsDoNotAcceptOrChangeRawPrediction(t *testing.T) {
	now := predictionTime()
	config := DefaultConfig()
	flight := predictionFlight(now)
	first, err := Reduce(config, flight, Input{Raw: rawPrediction(now, now.Add(30*time.Minute)), State: aman.StateUnstable})
	require.NoError(t, err)
	rawBefore := first.Flight.Prediction.RawTETA
	historyBefore := append([]aman.RawTETASample(nil), first.Flight.RawTETASamples...)

	manual := now.Add(25 * time.Minute)
	overridden, err := ApplyManualOperationalTETA(first.Flight, manual, now.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, manual, overridden.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonManualOverride, overridden.Prediction.OperationalReason)
	require.Equal(t, aman.FreezeManual, overridden.FreezeReason)
	require.Equal(t, rawBefore, overridden.Prediction.RawTETA)
	require.Equal(t, historyBefore, overridden.RawTETASamples)

	released, err := ReleaseManualOperationalTETA(config, overridden, now.Add(2*time.Minute))
	require.NoError(t, err)
	require.Equal(t, aman.FreezeNone, released.FreezeReason)
	require.Equal(t, rawBefore, released.Prediction.RawTETA)
	require.Equal(t, historyBefore, released.RawTETASamples)
	require.NotEqual(t, aman.OperationalReasonManualOverride, released.Prediction.OperationalReason)
}

func TestRecoverLateOperationalEstimate(t *testing.T) {
	now := predictionTime()
	eta := now.Add(40 * time.Minute)
	f := predictionFlight(now)
	f.State = aman.StateAirborne
	apply := func(f aman.AMANFlight, at, target time.Time) aman.AMANFlight {
		t.Helper()
		result, err := Reduce(DefaultConfig(), f, Input{Raw: rawPrediction(at, target), State: f.State})
		require.NoError(t, err)
		return result.Flight
	}
	f = apply(f, now.Add(-3*time.Minute), eta.Add(time.Hour))
	f = apply(f, now.Add(-2*time.Minute), eta.Add(-time.Minute))
	f = apply(f, now.Add(-time.Minute), eta.Add(30*time.Second))
	require.Equal(t, eta.Add(58*time.Minute), f.Prediction.OperationalTETA)
	wire, err := json.Marshal(f)
	require.NoError(t, err)
	var restarted aman.AMANFlight
	require.NoError(t, json.Unmarshal(wire, &restarted))
	fixed := apply(restarted, now, eta)
	require.Equal(t, eta, fixed.Prediction.OperationalTETA)
	require.Equal(t, aman.OperationalReasonSmoothed, fixed.Prediction.OperationalReason)
	require.Equal(t, fixed, apply(f, now, eta))
	require.Equal(t, fixed, apply(fixed, now, eta.Add(time.Hour)))

	// A planning refresh may recalculate the same radar observation.
	duplicate := rawPrediction(now, eta)
	duplicate.InputObservedAt = f.Prediction.InputObservedAt
	refresh, err := Reduce(DefaultConfig(), f, Input{Raw: duplicate, State: f.State, RefreshCalculation: true})
	require.NoError(t, err)
	require.Equal(t, f.RawTETASamples, refresh.Flight.RawTETASamples)
	require.Equal(t, eta.Add(57*time.Minute), refresh.Flight.Prediction.OperationalTETA)

	for name, change := range map[string]func(*aman.AMANFlight){
		"stale":      func(f *aman.AMANFlight) { f.DataStatus = aman.DataStale },
		"unreliable": func(f *aman.AMANFlight) { f.PredictionFilter = &aman.PredictionFilterState{Unreliable: true} },
		"holding":    func(f *aman.AMANFlight) { f.HoldingClearance = &aman.HoldingClearance{} },
		"approach":   func(f *aman.AMANFlight) { f.ApproachRelease = &aman.ApproachReleaseReservation{} },
		"manual":     func(f *aman.AMANFlight) { f.ManualOrder = new(int) },
		"inside":     func(f *aman.AMANFlight) { f.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside} },
		"stable":     func(f *aman.AMANFlight) { f.State = aman.StateStable },
		"old window": func(f *aman.AMANFlight) { f.RawTETASamples[1].ObservedAt = now.Add(-5 * time.Minute) },
	} {
		t.Run(name, func(t *testing.T) {
			var other aman.AMANFlight
			require.NoError(t, json.Unmarshal(wire, &other))
			change(&other)
			require.Equal(t, eta.Add(57*time.Minute), apply(other, now, eta).Prediction.OperationalTETA)
		})
	}
	require.Equal(t, eta.Add(57*time.Minute), apply(f, now, eta.Add(time.Minute)).Prediction.OperationalTETA)
}

func predictionTime() time.Time {
	return time.Date(2026, time.July, 22, 12, 0, 0, 0, time.UTC)
}

func predictionFlight(now time.Time) aman.AMANFlight {
	holding := "north-hold"
	return aman.AMANFlight{Callsign: "SAS123", State: aman.StateStable, DataStatus: aman.DataFresh, SelectedHolding: &holding, FreezeReason: aman.FreezeNone, UpdatedAt: now}
}

func rawPrediction(generatedAt, rawTETA time.Time) aman.Prediction {
	return aman.Prediction{RawTETA: rawTETA, GeneratedAt: generatedAt, InputObservedAt: generatedAt, Confidence: aman.ConfidenceHigh, Publishable: true, DatasetVersion: "2607", GeometryDigest: "geometry", ModelVersion: "performance-wind-v1", ConfigVersion: "ekch-v1", Sources: []string{"vatsim", "airacnet"}}
}
