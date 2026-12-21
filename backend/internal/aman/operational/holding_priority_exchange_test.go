package operational

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/terminal"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

func TestClearedInboundCannotJumpHoldsAfterRebuild(t *testing.T) {
	service, state, now := rebuildApproachStackFixture(t)
	mutation, err := service.RebuildArrivalSequence(context.Background(), aman.CommandContext{Role: "EKDK_FMP", ReceivedAt: now},
		aman.RebuildArrivalSequenceCommand{Metadata: aman.CommandMetadata{CommandID: "rebuild", ExpectedRevision: state.Revision}})
	require.NoError(t, err)
	change, err := mutation(state)
	require.NoError(t, err)
	got := change.State
	group, hold := *got.Flights[0].SelectedRunwayGroup, "OTHER-HOLD"
	incoming := operationalFlight("AUA460", group, "OTHER", "M", now.Add(12*time.Minute))
	clearForTestHold(&incoming, got.Airport, "OTHER")
	incoming.DataStatus, incoming.SelectedHolding = aman.DataFresh, &hold
	entry := now.Add(6 * time.Minute)
	incoming.Prediction.RawTETA, incoming.Prediction.HoldingFixETA = incoming.Prediction.OperationalTETA, &entry
	incoming.Prediction.GeneratedAt, incoming.Prediction.InputObservedAt = now, now
	got.Flights = append(got.Flights, incoming)
	service.resequence(&got, now.Add(time.Second))
	for _, held := range got.Flights[:2] {
		require.NotNil(t, held.HoldingReleaseReservation)
		require.True(t, got.Flights[2].Slot.Time.After(held.Slot.Time),
			"approach-release policy must not let new inbound traffic jump rebuilt holding reservations")
	}
}

func TestHeldAircraftTakesReachableInboundSlot(t *testing.T) {
	for _, sameHold := range []bool{false, true} {
		for _, stable := range []bool{false, true} {
			for _, reversed := range []bool{false, true} {
				t.Run(fmt.Sprintf("sameHold=%t/stable=%t/reversed=%t", sameHold, stable, reversed), func(t *testing.T) {
					service, state, now := holdingPriorityExchangeFixture()
					if sameHold {
						state.Flights[0].SelectedHolding = state.Flights[1].SelectedHolding
						state.Flights[0].HoldingClearance.Hold = "ROSBI"
					}
					if stable {
						state.Flights[0].State = aman.StateStable
					}
					if reversed {
						slices.Reverse(state.Flights)
					}
					service.resequence(&state, now)
					byID := map[aman.Callsign]aman.AMANFlight{}
					for _, f := range state.Flights {
						byID[f.Callsign] = f
					}
					require.False(t, byID["SAS891"].Slot.Time.After(now.Add(20*time.Minute)))
					require.False(t, byID["SAS891"].Slot.Time.Before(now.Add(10*time.Minute)))
					require.True(t, byID["AUA460"].Slot.Time.After(byID["SAS891"].Slot.Time))
					require.NotNil(t, byID["SAS891"].Prediction.HoldingPlan)
					require.Nil(t, byID["SAS891"].Prediction.HoldingPlanBlockedBy)
					firstSlots := []aman.Slot{*state.Flights[0].Slot, *state.Flights[1].Slot}
					service.resequence(&state, now.Add(time.Second))
					require.Equal(t, firstSlots, []aman.Slot{*state.Flights[0].Slot, *state.Flights[1].Slot})
				})
			}
		}
	}
}

func holdingPriorityExchangeFixture() (*Service, aman.AirportState, time.Time) {
	now := time.Date(2026, 11, 9, 19, 0, 0, 0, time.UTC)
	group, incomingHold, occupiedHold := aman.RunwayGroupID("ARRIVAL-04L"), "MONAK-HOLD", "ROSBI-HOLD"
	entry, incomingEntry := now.Add(-10*time.Minute), now.Add(10*time.Minute)
	incoming := operationalFlight("AUA460", group, "MONAK", "M", now.Add(20*time.Minute))
	clearForTestHold(&incoming, "EKCH", "MONAK")
	incoming.DataStatus, incoming.SelectedHolding = aman.DataFresh, &incomingHold
	incoming.Prediction.RawTETA, incoming.Prediction.GeneratedAt, incoming.Prediction.HoldingFixETA = incoming.Prediction.OperationalTETA, now, &incomingEntry
	incoming.Slot = &aman.Slot{Time: now.Add(20 * time.Minute), RunwayGroupID: group, Sequence: 1, Revision: 7, Reason: "rate_wtc"}
	held := operationalFlight("SAS891", group, "TESPI", "M", now.Add(52*time.Minute))
	held.DataStatus, held.SelectedHolding = aman.DataFresh, &occupiedHold
	held.LatestObservation.Destination = "EKCH"
	held.HoldingClearance = &aman.HoldingClearance{Hold: "ROSBI", HoldType: aman.HoldingClearanceEnroute, ObservedAt: entry}
	held.HoldingStack = &aman.HoldingStackState{HoldingID: occupiedHold, Confirmed: true, FirstObservedAt: entry, CandidateObservedAt: now}
	held.Prediction.RawTETA, held.Prediction.GeneratedAt, held.Prediction.HoldingFixETA = now.Add(10*time.Minute), now, &now
	held.Slot = &aman.Slot{Time: now.Add(52 * time.Minute), RunwayGroupID: group, Sequence: 2, Revision: 7, Reason: "stable"}
	service := &Service{deps: Dependencies{Terminal: terminal.Configuration{RunwayGroups: []terminal.RunwayGroup{{ID: group}},
		ApproachRelease: &aman.ApproachReleasePolicy{Enabled: true}}}}
	state := aman.AirportState{Airport: "EKCH", Revision: 7, GeneratedAt: now, Flights: []aman.AMANFlight{incoming, held},
		RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, ActiveRatePerHour: 20, RateEffectiveAt: &now}}}
	return service, state, now
}

func sameSTARInboundFixture() (*Service, aman.AirportState, time.Time) {
	service, state, now := holdingPriorityExchangeFixture()
	inbound, held := &state.Flights[0], &state.Flights[1]
	inbound.State, inbound.HoldingClearance = aman.StateStable, nil
	inbound.SelectedFeeder, inbound.SelectedHolding = held.SelectedFeeder, held.SelectedHolding
	inbound.SelectedSTARFamily, held.SelectedSTARFamily = held.SelectedFeeder, held.SelectedFeeder
	return service, state, now
}

func TestOccupiedHoldBeforeOrdinaryInboundOnSameSTAR(t *testing.T) {
	for _, scenario := range []string{"adjacent", "interleaved", "new arrival"} {
		t.Run(scenario, func(t *testing.T) {
			service, state, now := sameSTARInboundFixture()
			group := *state.Flights[0].SelectedRunwayGroup
			switch scenario {
			case "interleaved":
				other := operationalFlight("FIN318", group, "MONAK", "M", now.Add(35*time.Minute))
				other.State, other.DataStatus = aman.StateStable, aman.DataFresh
				other.Prediction.RawTETA = other.Prediction.OperationalTETA
				other.Slot = &aman.Slot{RunwayGroupID: group, Time: other.Prediction.RawTETA, Sequence: 2, Revision: 7}
				state.Flights[1].Slot.Sequence = 3
				state.Flights = append(state.Flights, other)
			case "new arrival":
				state.Flights[0].State, state.Flights[0].Slot = aman.StateUnstable, nil
				state.Flights[1].Slot.Sequence = 1
			}
			service.resequence(&state, now)
			for range 2 {
				inbound, held := state.Flights[0], state.Flights[1]
				require.NotNil(t, held.Slot)
				require.NotNil(t, inbound.Slot)
				require.True(t, held.Slot.Time.Before(inbound.Slot.Time), "holder %v, inbound %v", held.Slot, inbound.Slot)
				require.False(t, held.Slot.Time.After(now.Add(20*time.Minute)))
				require.NotNil(t, held.Prediction.HoldingPlan)
				require.Nil(t, inbound.HoldingClearance)
				if scenario == "interleaved" {
					require.Equal(t, now.Add(35*time.Minute), state.Flights[2].Slot.Time)
				}
				state = cloneGapState(t, state)
				service.resequence(&state, now.Add(time.Second))
			}
		})
	}
}

func TestClearedInboundBeforeOrdinaryArrivalAcrossSTARs(t *testing.T) {
	for _, scenario := range []string{"cleared", "established", "no inbound hold fix", "unreachable", "cancelled", "manual order", "in approach"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Date(2026, 11, 9, 19, 0, 0, 0, time.UTC)
			service, airport, observation, _ := arrivalChangeFixture(now)
			group := airport.ActiveRunwayGroups[0]
			early, late := now.Add(20*time.Minute), now.Add(52*time.Minute)
			state := dispositionRepository(now, group,
				dispositionFlight("AUA460", group, early, early, 1),
				dispositionFlight("SAS891", group, now.Add(10*time.Minute), late, 2)).state
			ordinary, priority := &state.Flights[0], &state.Flights[1]
			state.GeneratedAt = now
			for _, flight := range state.Flights {
				flight.Prediction.GeneratedAt, flight.Prediction.InputObservedAt = now, now
			}
			ordinary.SelectedHolding, ordinary.Prediction.HoldingFixETA = stringPointer("MONAK-HOLD"), timePointer(now.Add(10*time.Minute))
			observation.Callsign = priority.Callsign
			priority.LatestObservation, priority.SelectedFeeder = &observation, stringPointer("TESPI")
			priority.SelectedHolding, priority.Prediction.HoldingFixETA = stringPointer("ROSBI-HOLD"), timePointer(now.Add(5*time.Minute))
			priority.HoldingClearance = &aman.HoldingClearance{Hold: "ROSBI", HoldType: aman.HoldingClearanceEnroute, ObservedAt: now.Add(-time.Minute)}
			if scenario == "established" {
				priority.HoldingStack = &aman.HoldingStackState{HoldingID: "ROSBI-HOLD", Confirmed: true, ConsecutiveObservations: 3, FirstObservedAt: now.Add(-time.Minute), CandidateObservedAt: now}
			}
			wantPriority := false
			switch scenario {
			case "cleared", "established":
				wantPriority = true
			case "no inbound hold fix":
				ordinary.SelectedHolding, ordinary.Prediction.HoldingFixETA = nil, nil
				wantPriority = true
			case "unreachable":
				priority.Prediction.RawTETA = now.Add(25 * time.Minute)
			case "cancelled":
				priority.ReplaceHoldingClearance(&aman.HoldingClearance{ObservedAt: now.Add(-time.Second)})
				priority.Prediction.InputObservedAt = now
			case "manual order":
				ordinary.ManualPosition = &aman.ManualSequencePosition{BeforeCallsign: priority.Callsign}
			case "in approach":
				ordinary.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
			}
			service.resequence(&state, now)
			require.Equal(t, wantPriority, priority.Slot.Time.Before(ordinary.Slot.Time))
			require.Nil(t, service.sequenceInput(state).Flights[0].ArrivalQueueTime)
			if scenario != "established" {
				require.Nil(t, activeHoldingSince(*priority))
			}
			if !wantPriority {
				require.Equal(t, now.Add(20*time.Minute), ordinary.Slot.Time)
				return
			}
			require.False(t, priority.Slot.Time.After(now.Add(20*time.Minute)))
			require.False(t, priority.Slot.Time.Before(priority.Prediction.RawTETA))
			require.GreaterOrEqual(t, ordinary.Slot.Time.Sub(priority.Slot.Time), 3*time.Minute)
			for _, snapshot := range []aman.AirportState{state, cloneGapState(t, state)} {
				event, err := frontendEvents.NewAMANStateEvent(snapshot, aman.EffectiveAuthoritative, aman.TechnicalHealth{
					DesiredMode: snapshot.Mode, EffectiveMode: aman.EffectiveAuthoritative,
				})
				require.NoError(t, err)
				times := map[string]string{}
				for _, flight := range event.Data.Flights {
					times[flight.Callsign] = flight.Slot.Time
				}
				for _, f := range state.Flights {
					require.Equal(t, f.Slot.Time.Format("2006-01-02T15:04:05.000Z"), times[string(f.Callsign)])
				}
			}
		})
	}
}

func TestConfirmedHoldInsideTMAKeepsRoutineHoldingPriority(t *testing.T) {
	t.Run("slot exchange", func(t *testing.T) {
		service, state, now := holdingPriorityExchangeFixture()
		state.Flights[1].TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
		service.resequence(&state, now)
		require.False(t, state.Flights[1].Slot.Time.Before(now.Add(10*time.Minute)))
		require.False(t, state.Flights[1].Slot.Time.After(now.Add(20*time.Minute)))
		require.True(t, state.Flights[0].Slot.Time.After(state.Flights[1].Slot.Time))
	})
	t.Run("release order", func(t *testing.T) {
		service, state, now := holdingOrderRepairFixture(aman.FreezeNone)
		state.Flights[1].TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
		service.resequence(&state, now)
		require.Equal(t, now.Add(28*time.Minute), state.Flights[1].Slot.Time)
		require.Equal(t, now.Add(11*time.Minute), state.Flights[1].Prediction.HoldingPlan.ApproachReleaseTime)
		require.Nil(t, state.Flights[1].Prediction.HoldingPlanBlockedBy)
	})
}

func TestUnlistedAircraftCannotTakePartInHoldingPriorityExchange(t *testing.T) {
	for _, index := range []int{0, 1} {
		service, state, now := holdingPriorityExchangeFixture()
		state.Flights[0].State = aman.StateStable
		state.Flights[index].ReplaceHoldingClearance(&aman.HoldingClearance{ObservedAt: now.Add(-time.Second)})
		state.Flights[index].Prediction.InputObservedAt = now
		input := service.sequenceInput(state).Flights[index]
		require.Empty(t, input.HoldingStackID)
		require.Nil(t, input.HoldingQueueTime)
		require.Nil(t, input.ActiveHoldingSince)
		require.Nil(t, input.ArrivalQueueTime)
		require.False(t, input.HoldingPriorityExchange)
		service.resequence(&state, now)
		require.Equal(t, now.Add(20*time.Minute), state.Flights[0].Slot.Time)
	}
}

func TestHoldingPriorityRetainsOperationalCommitments(t *testing.T) {
	for _, scenario := range []string{"manual held", "manual inbound", "manual order", "manual ETA", "superstable", "TMA freeze", "in approach", "past hold", "accepted release", "stale held", "stale inbound", "disconnected", "ended holding", "unconfirmed holding", "physical bound"} {
		t.Run(scenario, func(t *testing.T) {
			service, state, now := holdingPriorityExchangeFixture()
			incoming, held := &state.Flights[0], &state.Flights[1]
			incoming.State = aman.StateStable
			switch scenario {
			case "manual held":
				held.FreezeReason, held.FrozenSlot = aman.FreezeManual, held.Slot
			case "manual inbound":
				incoming.FreezeReason, incoming.FrozenSlot = aman.FreezeManual, incoming.Slot
			case "manual order":
				order := 1
				incoming.ManualOrder = &order
			case "manual ETA":
				incoming.Prediction.OperationalReason = aman.OperationalReasonManualOverride
			case "superstable":
				held.FreezeReason, held.FrozenSlot = aman.FreezeSuperstable, held.Slot
			case "TMA freeze":
				incoming.FreezeReason, incoming.FrozenSlot = aman.FreezeTMA, incoming.Slot
			case "in approach":
				incoming.TMAEntry = &aman.TMAEntryState{LastContainment: aman.TMAInside, LastObservedAt: now}
			case "past hold":
				incoming.Prediction.HoldingFixETA = nil
			case "accepted release":
				incoming.ApproachRelease = &aman.ApproachReleaseReservation{ReleaseAt: now, ReleasedAt: &now}
			case "stale held":
				held.DataStatus = aman.DataStale
			case "stale inbound":
				incoming.DataStatus = aman.DataStale
			case "disconnected":
				held.DataStatus = aman.DataDisconnected
			case "ended holding":
				held.HoldingClearanceCanceledAt = &now
			case "unconfirmed holding":
				held.HoldingStack.Confirmed = false
			case "physical bound":
				held.Prediction.RawTETA = now.Add(30 * time.Minute)
			}
			service.resequence(&state, now)
			require.True(t, incoming.Slot.Time.Before(held.Slot.Time))
		})
	}
}
