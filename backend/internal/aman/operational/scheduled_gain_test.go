package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"FlightStrips/internal/aman/terminal"
	"github.com/stretchr/testify/require"
)

func TestScheduledGainUsesLivePredictionInsteadOfRetainedOperationalETA(t *testing.T) {
	start := time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("ARRIVAL-22")
	for _, drift := range []time.Duration{2 * time.Minute, 2*time.Minute + time.Nanosecond, 10 * time.Minute} {
		t.Run(drift.String(), func(t *testing.T) {
			flight := operationalFlight("ARRIVAL", group, "MONAK", "M", start.Add(5*time.Minute))
			flight.DataStatus = aman.DataFresh
			flight.Prediction.RawTETA = flight.Prediction.OperationalTETA.Add(drift)
			state := aman.AirportState{RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 60, RateEffectiveAt: &start}}, Flights: []aman.AMANFlight{flight}}
			input := sequenceInput(state, terminal.Configuration{})
			result, err := sequence.Generate(input)
			require.NoError(t, err)
			require.False(t, result.HasConflicts())
			require.Len(t, result.Entries, 1)
			require.LessOrEqual(t, flight.Prediction.RawTETA.Sub(result.Entries[0].Time), aman.MaxScheduledGain)
			if drift == aman.MaxScheduledGain {
				require.Equal(t, flight.Prediction.OperationalTETA, result.Entries[0].Time)
			}
		})
	}
}

func TestFallbackInsertionRefreshKeepsPhysicalReadinessAndRelease(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("ARRIVAL-22L")
	anchor := operationalFlight("SAS101", group, "TESPI", "M", now.Add(30*time.Minute))
	anchor.DataStatus = aman.DataFresh
	anchor.Prediction.RawTETA = anchor.Prediction.OperationalTETA
	anchor.Slot = &aman.Slot{RunwayGroupID: group, Time: anchor.Prediction.RawTETA, Sequence: 1}
	target := operationalFlight("SAS202", group, "TESPI", "M", now.Add(32*time.Minute))
	target.DataStatus = aman.DataFresh
	target.Prediction.Basis = aman.PredictionBasisFallback
	target.Prediction.RawTETA = now.Add(37*time.Minute + 44513*time.Millisecond)
	hold := now.Add(19 * time.Minute)
	target.Prediction.HoldingFixETA = &hold
	ready := now.Add(37*time.Minute + 45*time.Second)
	target.Slot = &aman.Slot{RunwayGroupID: group, Time: ready, Sequence: 2}
	state := aman.AirportState{Revision: 4, RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 40, RateEffectiveAt: &now}}, Flights: []aman.AMANFlight{anchor, target}}
	service := &Service{}
	insert, err := sequence.InsertAfter(service.sequenceInput(state), target.Callsign, anchor.Callsign, now)
	require.NoError(t, err)
	state = cloneGapState(t, service.applyDecision(state, insert))
	service.resequence(&state, now)
	require.Equal(t, ready, state.Flights[1].Slot.Time)
	require.NotNil(t, state.Flights[1].Prediction.HoldingPlan)
	require.Equal(t, hold.Add(487*time.Millisecond), state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime)

	departed := cloneGapState(t, state)
	departed.Flights[0].SequenceDisposition = aman.SequenceDispositionDesequenced
	service.resequence(&departed, now)
	require.Equal(t, ready.Add(-aman.MaxScheduledGain), departed.Flights[1].Slot.Time)

	state.Flights[1].ManualPosition = nil
	service.resequence(&state, now)
	require.Equal(t, ready.Add(-aman.MaxScheduledGain), state.Flights[1].Slot.Time)
}

func TestFallbackReordersKeepScheduledGain(t *testing.T) {
	now := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("ARRIVAL-22L")
	for _, action := range []string{"move", "swap", "legacy"} {
		t.Run(action, func(t *testing.T) {
			target := gapCommandFlight("TARGET", group, now.Add(5*time.Minute), 1, aman.StateUnstable, aman.FreezeNone)
			anchor := gapCommandFlight("ANCHOR", group, now.Add(7*time.Minute), 2, aman.StateUnstable, aman.FreezeNone)
			for _, f := range []*aman.AMANFlight{&target, &anchor} {
				f.LatestObservation = groundPriorityObservation(f.Callsign, now)
				f.SelectedSTARFamily = stringPointer("TESPI")
			}
			target.Prediction.Basis = aman.PredictionBasisFallback
			state := aman.AirportState{Revision: 4, RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 40, RateEffectiveAt: &now}}, Flights: []aman.AMANFlight{target, anchor}}
			service := &Service{}
			meta := aman.CommandMetadata{CommandID: action, ExpectedRevision: state.Revision}
			input := service.sequenceInput(state)
			switch action {
			case "move":
				decision, err := sequence.ApplyMove(input, sequence.MoveFlightCommand{Metadata: meta, RunwayGroupID: group, Callsign: target.Callsign, AfterCallsign: &anchor.Callsign})
				require.NoError(t, err)
				state = service.applyDecision(state, decision)
			case "swap":
				decision, err := sequence.ApplySwap(input, aman.SwapFlightsCommand{Metadata: meta, Callsign: target.Callsign, OtherCallsign: anchor.Callsign})
				require.NoError(t, err)
				state = service.applyDecision(state, decision)
			case "legacy":
				state.Flights[0].ManualPosition = &aman.ManualSequencePosition{AfterCallsign: anchor.Callsign}
			}
			require.Equal(t, anchor.Callsign, state.Flights[0].ManualPosition.AfterCallsign)
			state.Flights[0].Prediction.RawTETA = now.Add(15 * time.Minute)
			service.resequence(&state, now)
			require.Equal(t, now.Add(15*time.Minute-aman.MaxScheduledGain), state.Flights[0].Slot.Time)
		})
	}
}

func TestGainLimitDoesNotMoveStableTargetsOrFollowingReservations(t *testing.T) {
	start := time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("ARRIVAL-22")
	state := aman.AirportState{Revision: 7, RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 60, RateEffectiveAt: &start}}}
	for index, id := range []string{"FIRST", "SECOND"} {
		at := start.Add(time.Duration(5+index) * time.Minute)
		flight := operationalFlight(id, group, "MONAK", "M", at)
		flight.State, flight.DataStatus = aman.StateStable, aman.DataFresh
		flight.Prediction.RawTETA = at
		flight.Slot = &aman.Slot{Time: at, RunwayGroupID: group, Sequence: index + 1, Revision: 7, Reason: "stable"}
		state.Flights = append(state.Flights, flight)
	}
	state.Flights[0].Prediction.RawTETA = start.Add(12 * time.Minute)
	service := &Service{}
	service.resequence(&state, start)
	require.Equal(t, start.Add(5*time.Minute), state.Flights[0].Slot.Time)
	require.Equal(t, start.Add(6*time.Minute), state.Flights[1].Slot.Time)
	require.Equal(t, 1, state.Flights[0].Slot.Sequence)
	require.Equal(t, 2, state.Flights[1].Slot.Sequence)
	service.resequence(&state, start)
	require.Equal(t, start.Add(5*time.Minute), state.Flights[0].Slot.Time)
	require.Equal(t, start.Add(6*time.Minute), state.Flights[1].Slot.Time)
}

func TestQueueOffersRejectTargetsRequiringMoreThanTwoMinutesGain(t *testing.T) {
	start := time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)
	group := aman.RunwayGroupID("ARRIVAL-22")
	for _, candidateTime := range []time.Time{start.Add(10*time.Minute - time.Second), start.Add(10 * time.Minute)} {
		t.Run(candidateTime.Format("150405"), func(t *testing.T) {
			candidate := operationalFlight("OCCUPANT", group, "MONAK", "M", candidateTime)
			candidate.Slot = &aman.Slot{Time: candidateTime, RunwayGroupID: group, Sequence: 1, Revision: 7, Reason: "rate_wtc"}
			target := operationalFlight("TARGET", group, "MONAK", "M", start.Add(5*time.Minute))
			target.DataStatus = aman.DataFresh
			target.Prediction.RawTETA = start.Add(12 * time.Minute)
			target.Slot = &aman.Slot{Time: start.Add(20 * time.Minute), RunwayGroupID: group, Sequence: 2, Revision: 7, Reason: "rate_wtc"}
			state := aman.AirportState{Revision: 7, RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 60, RateEffectiveAt: &start}}, Flights: []aman.AMANFlight{candidate, target}}
			offers, err := sequence.CalculateQueueOffers(sequenceInput(state, terminal.Configuration{}), sequence.QueueOfferConfig{Validity: time.Minute}, start)
			require.NoError(t, err)
			if candidateTime.Before(start.Add(10 * time.Minute)) {
				require.Empty(t, offers)
			} else {
				require.Len(t, offers, 1)
				require.Equal(t, target.Callsign, offers[0].Callsign)
			}
		})
	}
}
