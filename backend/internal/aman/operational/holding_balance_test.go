package operational

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"github.com/stretchr/testify/require"
)

func TestOccupiedHoldGapOnlyOnRoutineRefresh(t *testing.T) {
	service, state, now := holdingPriorityExchangeFixture()
	group := state.RunwayGroups[0].ID
	state.RunwayGroups[0].SameSTARSpacing = &aman.SameSTARSpacingPolicy{Enabled: true, ActivationRatePerHour: 20, MinimumEmptySlots: 1}
	makeHolder := func(id, family string, age, slot, order int) aman.AMANFlight {
		target := now.Add(time.Duration(slot) * time.Minute)
		f := operationalFlight(id, group, family, "M", target)
		f.DataStatus, f.State = aman.DataFresh, aman.StateStable
		f.LatestObservation.Destination = "EKCH"
		f.SelectedSTARFamily, f.SelectedHolding = &family, &family
		entered := now.Add(-time.Duration(age) * time.Minute)
		f.HoldingClearance = &aman.HoldingClearance{Hold: family, HoldType: aman.HoldingClearanceEnroute, ObservedAt: entered}
		f.HoldingStack = &aman.HoldingStackState{HoldingID: family, Confirmed: true, FirstObservedAt: entered, CandidateObservedAt: now}
		f.Prediction.RawTETA, f.Prediction.GeneratedAt, f.Prediction.HoldingFixETA = now.Add(10*time.Minute), now, &now
		f.Slot = &aman.Slot{Time: target, RunwayGroupID: group, Sequence: order, Revision: 7, Reason: "stable"}
		return f
	}
	first, tail, lead := makeHolder("FIRST", "MONAK", 30, 20, 1), makeHolder("TAIL", "MONAK", 5, 26, 2), makeHolder("LEAD", "TESPI", 20, 29, 3)
	first.FreezeReason, first.FrozenSlot = aman.FreezeManual, first.Slot
	rank := 2
	tail.ManualOrder = &rank
	state.Flights = []aman.AMANFlight{first, tail, lead}
	command := cloneGapState(t, state)
	service.resequenceWithAcceptedReleases(&command, now, group)
	require.Equal(t, lead.Slot.Time, stateFlight(t, command, lead.Callsign).Slot.Time)

	service.resequenceWithOptions(&state, now, "", true)
	require.Equal(t, now.Add(23*time.Minute), stateFlight(t, state, lead.Callsign).Slot.Time)
	require.Equal(t, first.Slot.Time, stateFlight(t, state, first.Callsign).Slot.Time)
	require.Equal(t, tail.Slot.Time, stateFlight(t, state, tail.Callsign).Slot.Time)
}
