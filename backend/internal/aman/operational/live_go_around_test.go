package operational

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/terminal"
	"github.com/stretchr/testify/require"
)

func TestLiveGoAroundDetectionCreatesOnePendingConfirmationWithoutMutatingFlight(t *testing.T) {
	base := time.Date(2026, time.September, 10, 12, 0, 0, 0, time.UTC)
	service := liveGoAroundTestService(t, base)
	flight := operationalFlight("SAS123", "ARRIVAL-22", "MONAK", "M", base.Add(3*time.Minute))
	flight.State = aman.StateStable
	flight.Slot = &aman.Slot{Time: base.Add(3 * time.Minute), RunwayGroupID: "ARRIVAL-22", Sequence: 1, Revision: 4, Reason: string(sequence.ReasonRateWTC)}
	originalSlot := *flight.Slot

	for index, sample := range []struct {
		latitude float64
		altitude int
	}{{-0.030, 1200}, {-0.020, 1100}, {-0.010, 1250}, {-0.005, 1400}} {
		at := base.Add(time.Duration(index+1) * time.Second)
		observation := liveObservation(at, uint64(index+1), sample.latitude, sample.altitude)
		require.NoError(t, service.detectLiveGoAround(&flight, observation, "ARRIVAL-22", false, false, at))
	}

	require.NotNil(t, flight.GoAroundConfirmation)
	require.Equal(t, aman.GoAroundConfirmationPending, flight.GoAroundConfirmation.Status)
	require.Equal(t, "climb", flight.GoAroundConfirmation.Reason)
	require.Len(t, flight.GoAroundConfirmation.EvidenceTimes, 2)
	require.Equal(t, aman.StateStable, flight.State)
	require.Equal(t, originalSlot, *flight.Slot)

	continuedEpisode := liveObservation(base.Add(5*time.Second), 5, -0.004, 1600)
	require.NoError(t, service.detectLiveGoAround(&flight, continuedEpisode, "ARRIVAL-22", false, false, base.Add(5*time.Second)))
	require.Equal(t, "SAS123/go-around/1", flight.GoAroundConfirmation.EpisodeID)
	require.Equal(t, uint64(1), flight.GoAroundDetection.Episode)
}

func TestReconcilePersistsAndAuditsPendingGoAroundAcrossRestart(t *testing.T) {
	base := time.Date(2026, time.September, 10, 12, 0, 0, 0, time.UTC)
	clock := base
	repository := &memoryRepository{}
	service := liveGoAroundService(t, repository, func() time.Time { return clock })
	for index, sample := range []struct {
		latitude float64
		altitude int
	}{{-0.030, 1200}, {-0.020, 1100}, {-0.010, 1250}, {-0.005, 1400}} {
		clock = base.Add(time.Duration(index+1) * time.Second)
		observation := liveObservation(clock, uint64(index+1), sample.latitude, sample.altitude)
		takeoff := base.Add(-time.Hour)
		observation.TakeoffDetected = &takeoff
		require.NoError(t, service.Observe(context.Background(), observation))
		service.Reconcile(context.Background())
	}

	require.Equal(t, aman.GoAroundConfirmationPending, repository.state.Flights[0].GoAroundConfirmation.Status)
	require.Equal(t, aman.StateAirborne, repository.state.Flights[0].State)
	lastCommit := repository.commits[len(repository.commits)-1]
	require.Len(t, lastCommit.AuditRecords, 1)
	require.Equal(t, "aman.go_around_confirmation_pending", lastCommit.AuditRecords[0].Category)

	restarted := liveGoAroundService(t, repository, func() time.Time { return clock.Add(time.Second) })
	require.NoError(t, restarted.Observe(context.Background(), liveObservation(clock, 4, -0.005, 1400)))
	restarted.Reconcile(context.Background())
	require.Equal(t, "SAS123/go-around/1", repository.state.Flights[0].GoAroundConfirmation.EpisodeID)
	require.Equal(t, uint64(1), repository.state.Flights[0].GoAroundDetection.Episode)
}

func TestGoAroundPendingDecisionRejectsWithoutMutationAndConfirmsExactlyOnce(t *testing.T) {
	base := time.Date(2026, time.September, 10, 12, 0, 0, 0, time.UTC)
	service := liveGoAroundTestService(t, base)
	state := service.initialState("EKCH", base)
	state.Revision = 4
	flight := operationalFlight("SAS123", "ARRIVAL-22", "MONAK", "M", base.Add(3*time.Minute))
	flight.State = aman.StateStable
	flight.Slot = &aman.Slot{Time: base.Add(3 * time.Minute), RunwayGroupID: "ARRIVAL-22", Sequence: 1, Revision: 4, Reason: string(sequence.ReasonRateWTC)}
	flight.GoAroundConfirmation = pendingConfirmation(base)
	state.Flights = []aman.AMANFlight{flight}
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: base.Add(time.Minute)}

	reject, err := service.RejectGoAround(auth, aman.RejectGoAroundCommand{Metadata: aman.CommandMetadata{CommandID: "reject-1", ExpectedRevision: 4}, Callsign: flight.Callsign, EpisodeID: "SAS123/go-around/1"})
	require.NoError(t, err)
	rejected, err := reject(state)
	require.NoError(t, err)
	require.Equal(t, aman.StateStable, rejected.State.Flights[0].State)
	require.Equal(t, flight.Slot, rejected.State.Flights[0].Slot)
	require.Equal(t, aman.GoAroundConfirmationRejected, rejected.State.Flights[0].GoAroundConfirmation.Status)
	require.Equal(t, aman.SequenceRevision(5), *rejected.State.Flights[0].GoAroundConfirmation.ResultingRevision)
	require.Nil(t, rejected.QueueOffers, "rejection must not trigger unrelated queue projection")

	state.Flights[0].GoAroundConfirmation = pendingConfirmation(base)
	confirm, err := service.ConfirmGoAround(auth, aman.ConfirmGoAroundCommand{Metadata: aman.CommandMetadata{CommandID: "confirm-1", ExpectedRevision: 4}, Callsign: flight.Callsign, EpisodeID: "SAS123/go-around/1"})
	require.NoError(t, err)
	confirmed, err := confirm(state)
	require.NoError(t, err)
	require.Equal(t, aman.StateGoAround, confirmed.State.Flights[0].State)
	require.Equal(t, base.Add(10*time.Minute), confirmed.State.Flights[0].Prediction.OperationalTETA)
	require.NotNil(t, confirmed.State.Flights[0].Slot)
	require.True(t, confirmed.State.Flights[0].Slot.Time.After(flight.Slot.Time), "a confirmed go-around can replace the committed Stable target")
	require.Equal(t, aman.GoAroundConfirmationConfirmed, confirmed.State.Flights[0].GoAroundConfirmation.Status)
	_, _, err = pendingGoAround(confirmed.State, flight.Callsign, "SAS123/go-around/1")
	require.Error(t, err)
	reportAgain, err := service.ReportGoAround(auth, aman.ReportGoAroundCommand{Metadata: aman.CommandMetadata{CommandID: "report-again", ExpectedRevision: 4}, Callsign: flight.Callsign, DetectedAt: base})
	require.NoError(t, err)
	_, err = reportAgain(confirmed.State)
	require.ErrorContains(t, err, "already confirmed")

	resetFlight := confirmed.State.Flights[0]
	outsideFinal := liveObservation(base.Add(2*time.Minute), 10, 0.02, 1800)
	require.NoError(t, service.detectLiveGoAround(&resetFlight, outsideFinal, "ARRIVAL-22", false, false, outsideFinal.ReconciledAt))
	require.False(t, resetFlight.GoAroundDetection.AwaitingReset)
	require.Nil(t, resetFlight.GoAroundConfirmation)
	resetFlight.State = aman.StateStable
	confirmed.State.Flights[0] = resetFlight
	reportNext, err := service.ReportGoAround(auth, aman.ReportGoAroundCommand{Metadata: aman.CommandMetadata{CommandID: "report-next", ExpectedRevision: 4}, Callsign: flight.Callsign, DetectedAt: base.Add(2 * time.Minute)})
	require.NoError(t, err)
	secondEpisode, err := reportNext(confirmed.State)
	require.NoError(t, err)
	require.Equal(t, aman.StateGoAround, secondEpisode.State.Flights[0].State)
}

func TestStripReportAfterManualGoAroundAndSurveillance(t *testing.T) {
	service, state, now := recomputeFlightFixture(t)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	command := aman.ReportGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "manual", ExpectedRevision: state.Revision},
		Callsign: state.Flights[0].Callsign, DetectedAt: now,
	}
	report, err := service.ReportGoAround(auth, command)
	require.NoError(t, err)
	first, err := report(state)
	require.NoError(t, err)
	flight := first.State.Flights[0]
	require.Nil(t, flight.GoAroundConfirmation)
	at := now.Add(15 * time.Second)
	observation := *flight.LatestObservation
	position := *observation.Surveillance
	position.ObservedAt = &at
	observation.Surveillance, observation.ReconciledAt = &position, at
	refreshed, err := service.reconcileFlight(t.Context(), first.State, flight, observation, at)
	require.NoError(t, err)
	require.Equal(t, aman.StateUnstable, refreshed.State)
	require.True(t, refreshed.GoAroundDetection.AwaitingReset)
	first.State.Flights[0] = refreshed

	auth.Actor, auth.Role, auth.ReceivedAt = "7654321", "EKCH_A_TWR", at
	command.Metadata.CommandID, command.DetectedAt = "strip-go-around:1", at
	stripReport, err := service.ReportGoAround(auth, command)
	require.NoError(t, err)
	_, err = stripReport(first.State)
	require.ErrorContains(t, err, "already confirmed")
}

func TestTowerGoAroundReportPublishesOneResequencedArrival(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	detected := now.Add(-15 * time.Second)
	target := detected.Add(DefaultGoAroundDelay)
	const group = "ARRIVAL-22"
	arrival := dispositionTMAFlight("SAS123", group, now, now, 1, "M", aman.FreezeTMA, now)
	arrival.State = aman.StateStable
	// A new detection can retain the command ID from an earlier approach.
	arrival.GoAroundDetection = &aman.GoAroundDetectionState{
		PolicyVersion: liveGoAroundPolicyVersion + "/test-v1", AwaitingReset: true, LastControllerCommandID: "previous-report",
	}
	arrival.GoAroundConfirmation = pendingConfirmation(detected)
	between := now.Add(5 * time.Minute)
	next := dispositionTMAFlight("SAS456", group, between, between, 2, "M", aman.FreezeTMA, now)
	conflict := dispositionTMAFlight("SAS789", group, target, target, 3, "M", aman.FreezeTMA, now)
	repository := dispositionRepository(now, group, arrival, next, conflict)
	repository.state.RunwayGroups[0].Gaps = nil
	repository.state.RunwayGroups[0].SameSTARSpacing = nil
	publisher := &recordingPublisher{}
	coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
		States: repository, Outcomes: repository, Committer: repository, Publisher: publisher, Now: func() time.Time { return now },
	})
	require.NoError(t, err)
	actions, err := sequence.NewActionService(coordinator, liveGoAroundTestService(t, now))
	require.NoError(t, err)
	auth := aman.CommandContext{SessionID: 17, Airport: "EKCH", Actor: "1234567", Role: "EKCH_A_TWR", ReceivedAt: now}
	command := aman.ReportGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "strip-go-around:1", ExpectedRevision: repository.state.Revision},
		Callsign: arrival.Callsign, DetectedAt: now,
	}
	result, err := actions.ReportGoAround(t.Context(), auth, command)
	require.NoError(t, err)
	require.True(t, result.Changed)
	require.Len(t, publisher.states, 1)
	published := publisher.states[0]
	restored, err := coordinator.CurrentState(aman.WithSession(t.Context(), auth.SessionID), auth.Airport)
	require.NoError(t, err)
	require.Equal(t, published, restored)
	updated := published.Flights[0]
	require.Equal(t, aman.StateGoAround, updated.State)
	require.Equal(t, aman.GoAroundConfirmationConfirmed, updated.GoAroundConfirmation.Status)
	require.Equal(t, target, updated.Prediction.OperationalTETA)
	require.Equal(t, target, updated.Slot.Time)
	require.Equal(t, 2, updated.Slot.Sequence)
	require.Equal(t, between, published.Flights[1].Slot.Time)
	require.Equal(t, 1, published.Flights[1].Slot.Sequence)
	require.True(t, published.Flights[2].Slot.Time.After(target))

	command.Metadata = aman.CommandMetadata{CommandID: "second-report", ExpectedRevision: result.CurrentRevision}
	_, err = actions.ReportGoAround(t.Context(), auth, command)
	require.ErrorContains(t, err, "already confirmed")
	require.Len(t, repository.commits, 1)
	require.Len(t, publisher.states, 1)
}

func TestGoAroundDoesNotBlockLaterArrivalsAndSwapsWhenEstimatesDrift(t *testing.T) {
	now := time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)
	const group = "ARRIVAL-22"
	inbound := func(id string, minutes, order int) aman.AMANFlight {
		at := now.Add(time.Duration(minutes) * time.Minute)
		f := dispositionFlight(id, group, at, at, order)
		f.State, f.UpdatedAt = aman.StateUnstable, now
		f.SelectedSTARFamily = stringPointer("MONAK")
		f.Prediction.GeneratedAt, f.Prediction.InputObservedAt = now, now
		return f
	}
	arrival := dispositionTMAFlight("GO", group, now, now, 1, "M", aman.FreezeTMA, now)
	repository := dispositionRepository(now, group, arrival, inbound("FIRST", 30, 2), inbound("SECOND", 33, 3))
	repository.state.SessionID, repository.state.Authoritative = 17, true
	repository.state.RunwayGroups[0].Gaps = nil
	service := &Service{deps: Dependencies{Terminal: terminal.Configuration{ConfigVersion: "test"}}}
	publisher := &recordingPublisher{}
	coordinator, err := sequence.NewCoordinator(sequence.CoordinatorDependencies{
		States: repository, Outcomes: repository, Committer: repository, Publisher: publisher, Now: func() time.Time { return now },
	})
	require.NoError(t, err)
	actions, err := sequence.NewActionService(coordinator, service)
	require.NoError(t, err)
	auth := aman.CommandContext{SessionID: 17, Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	_, err = actions.ReportGoAround(t.Context(), auth, aman.ReportGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "go", ExpectedRevision: repository.state.Revision}, Callsign: "GO", DetectedAt: now,
	})
	require.NoError(t, err)
	state := cloneGapState(t, repository.state)
	require.Equal(t, now.Add(DefaultGoAroundDelay), state.Flights[0].Slot.Time)

	// The first arrival can no longer land before the second's stable slot.
	// Neither had a controller instruction when the missed approach occurred.
	first := state.Flights[1].Prediction
	first.RawTETA, first.OperationalTETA = now.Add(40*time.Minute), now.Add(40*time.Minute)
	state.Flights[2].State = aman.StateStable
	next := inbound("NEW", 34, 0)
	next.Order, next.Slot = nil, nil
	next.SelectedFeederFix = stringPointer("MONAK")
	next.Prediction.HoldingFixETA = timePointer(now.Add(24 * time.Minute))
	transit := 2 * time.Minute
	next.Prediction.HoldingToFeederTransit = &transit
	state.Flights = append(state.Flights, next)

	t.Run("automatic allocation", func(t *testing.T) {
		updated := cloneGapState(t, state)
		service.resequence(&updated, now)
		require.Equal(t, now.Add(33*time.Minute), updated.Flights[2].Slot.Time)
		f := updated.Flights[3]
		require.NotNil(t, f.Slot)
		predicted, ok := aman.GainLossPrediction(f)
		require.True(t, ok)
		require.True(t, predicted.Before(aman.GainLossTarget(f, predicted)))
		require.Equal(t, timePointer(f.Slot.Time.Add(-8*time.Minute)), aman.HoldingEAT(f))
	})
	t.Run("same STAR swap", func(t *testing.T) {
		repository.state = state
		_, err := actions.SwapFlights(t.Context(), auth, aman.SwapFlightsCommand{
			Metadata: aman.CommandMetadata{CommandID: "swap", ExpectedRevision: state.Revision},
			Callsign: "FIRST", OtherCallsign: "SECOND",
		})
		require.NoError(t, err)
		require.Len(t, publisher.states, 2)
		published := publisher.states[1]
		restored, err := coordinator.CurrentState(aman.WithSession(t.Context(), auth.SessionID), auth.Airport)
		require.NoError(t, err)
		require.Equal(t, published, restored)
		restored = cloneGapState(t, restored)
		// A failed refresh also keeps the old slots. Require new traffic to
		// join the sequence while the controller's swap stays in effect.
		later := inbound("LATER", 50, 0)
		later.Order, later.Slot = nil, nil
		restored.Flights = append(restored.Flights, later)
		service.resequence(&restored, now)
		require.NotNil(t, restored.Flights[4].Slot)
		for _, snapshot := range []aman.AirportState{published, restored} {
			require.NotNil(t, snapshot.Flights[1].ManualPosition)
			require.Equal(t, snapshot.Flights[2].Callsign, snapshot.Flights[1].ManualPosition.AfterCallsign)
			require.True(t, snapshot.Flights[2].Slot.Time.Before(snapshot.Flights[1].Slot.Time))
			require.NotNil(t, snapshot.Flights[3].Slot)
		}
	})
}

func TestConfirmGoAroundClearsRouteEstimateUntilNextProjection(t *testing.T) {
	service, state, now := recomputeFlightFixture(t)
	flight := &state.Flights[0]
	require.Equal(t, aman.PredictionBasisRETA, flight.Prediction.Basis)
	require.NotEmpty(t, flight.Prediction.RouteEstimate)
	flight.GoAroundConfirmation = pendingConfirmation(now)
	auth := aman.CommandContext{Airport: "EKCH", Actor: "1234567", Role: "EKDK_FMP", ReceivedAt: now}
	confirm, err := service.ConfirmGoAround(auth, aman.ConfirmGoAroundCommand{
		Metadata: aman.CommandMetadata{CommandID: "confirm-1", ExpectedRevision: state.Revision},
		Callsign: flight.Callsign, EpisodeID: flight.GoAroundConfirmation.EpisodeID,
	})
	require.NoError(t, err)
	confirmed, err := confirm(state)
	require.NoError(t, err)
	updated := confirmed.State.Flights[0]
	require.Equal(t, aman.StateGoAround, updated.State)
	require.True(t, updated.Prediction.Publishable)
	require.False(t, updated.HasCurrentPredictionRoute())
	require.Empty(t, updated.Prediction.RouteEstimate)
	require.NotEmpty(t, flight.Prediction.RouteEstimate, "confirmation must preserve the input state")

	at := now.Add(15 * time.Second)
	observation := *updated.LatestObservation
	position := *observation.Surveillance
	position.ObservedAt = &at
	observation.Surveillance, observation.ReconciledAt = &position, at
	refreshed, err := service.reconcileFlight(t.Context(), confirmed.State, updated, observation, at)
	require.NoError(t, err)
	require.Equal(t, at, refreshed.Prediction.InputObservedAt)
	require.True(t, refreshed.HasCurrentPredictionRoute())
	require.NotEmpty(t, refreshed.Prediction.RouteEstimate)
}

func TestReconcileInvalidatesPendingGoAroundWhenEvidenceBecomesStaleOrLands(t *testing.T) {
	base := time.Date(2026, time.September, 10, 12, 0, 0, 0, time.UTC)
	service := liveGoAroundTestService(t, base)
	state := service.initialState("EKCH", base)
	flight := operationalFlight("SAS123", "ARRIVAL-22", "MONAK", "M", base.Add(3*time.Minute))
	flight.State = aman.StateStable
	flight.GoAroundConfirmation = pendingConfirmation(base)
	flight.GoAroundDetection = &aman.GoAroundDetectionState{PolicyVersion: "aman-go-around-v1/test-v1", Episode: 1, LastEmittedEpisode: 1, AwaitingReset: true}

	t.Run("stale source", func(t *testing.T) {
		observation := liveObservation(base.Add(time.Minute), 5, -0.004, 1500)
		observation.SourceStatus = aman.DataStale
		updated, err := service.reconcileFlight(context.Background(), state, flight, observation, observation.ReconciledAt)
		require.NoError(t, err)
		require.Nil(t, updated.GoAroundConfirmation)
		require.False(t, updated.GoAroundDetection.AwaitingReset)
	})

	t.Run("landing", func(t *testing.T) {
		observation := liveObservation(base.Add(time.Minute), 5, -0.001, 20)
		groundspeed := 4.0
		observation.Surveillance.GroundspeedKnots = &groundspeed
		takeoff := base.Add(-time.Hour)
		observation.TakeoffDetected = &takeoff
		updated, err := service.reconcileFlight(context.Background(), state, flight, observation, observation.ReconciledAt)
		require.NoError(t, err)
		require.Equal(t, aman.StateLanded, updated.State)
		require.Nil(t, updated.GoAroundConfirmation)
		require.False(t, updated.GoAroundDetection.AwaitingReset)
	})
}

func liveGoAroundTestService(t *testing.T, now time.Time) *Service {
	t.Helper()
	return liveGoAroundService(t, &memoryRepository{}, func() time.Time { return now })
}

func liveGoAroundService(t *testing.T, repository *memoryRepository, now func() time.Time) *Service {
	t.Helper()
	service, err := New(Dependencies{
		Repository: repository, Materializer: unavailableNavigation{}, Geometry: unavailableGeometry{}, Wind: unavailableWind{}, Publisher: &recordingPublisher{},
		Terminal: terminal.Configuration{
			Airport: "EKCH", ConfigVersion: "test-v1",
			RunwayGroups: []terminal.RunwayGroup{{
				ID: "ARRIVAL-22",
				FinalApproaches: []terminal.FinalApproachDefinition{{
					Runway: "22L", CourseTrueDeg: 0,
					Threshold: terminal.ThresholdDefinition{Position: terminal.CoordinateDefinition{LatitudeDeg: 0, LongitudeDeg: 0}},
				}},
			}},
		},
		Airports: []string{"EKCH"}, Mode: aman.ModeShadow, Now: now,
	})
	require.NoError(t, err)
	return service
}

func liveObservation(at time.Time, sequence uint64, latitude float64, altitude int) aman.FlightObservation {
	groundspeed, track := 160.0, 0.0
	return aman.FlightObservation{Callsign: "SAS123", Origin: "ESSA", Destination: "EKCH", ReconciledAt: at, SourceStatus: aman.DataFresh, Surveillance: &aman.SurveillanceFact{LatitudeDegrees: latitude, LongitudeDegrees: 0, AltitudeFeet: &altitude, GroundspeedKnots: &groundspeed, TrackTrueDegrees: &track, Sequence: &sequence, ObservedAt: &at}}
}

func pendingConfirmation(at time.Time) *aman.GoAroundConfirmation {
	return &aman.GoAroundConfirmation{EpisodeID: "SAS123/go-around/1", Reason: "climb", DetectedAt: at, EvidenceTimes: []time.Time{at.Add(-time.Second), at}, Status: aman.GoAroundConfirmationPending}
}
