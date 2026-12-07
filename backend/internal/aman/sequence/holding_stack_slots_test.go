package sequence_test

import (
	"slices"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestHoldingStackTrialCannotExposeAnInvalidPairAtVacatedSlot(t *testing.T) {
	start := testTime()
	lead := queueFlight("LEAD", "A", start, "M", 1, start)
	bridge := queueFlight("BRIDGE", "A", start.Add(3*time.Minute), "M", 2, start.Add(3*time.Minute))
	trail := queueFlight("TRAIL", "A", start.Add(4*time.Minute), "M", 3, start.Add(4*time.Minute))
	policy := simplePolicy("A", start, 60)
	policy.SameSTARSpacing = sequence.SameSTARSpacing{Enabled: true, ActivationRatePerHour: 4, MinimumEmptySlots: 4}
	lead.STARFamily, trail.STARFamily = "SAME", "SAME"
	lead.ActiveHoldingSince = &start
	before := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{lead, bridge, trail}}
	trial := before
	trial.Flights = slices.Clone(before.Flights)
	newSlot := *bridge.CurrentSlot
	newSlot.Time, newSlot.Sequence = start.Add(10*time.Minute), 3
	trial.Flights[1].CurrentSlot = &newSlot
	movable := map[aman.Callsign]bool{bridge.Callsign: true}

	require.True(t, sequence.HoldingStackSlotsValid(before, before, movable))
	require.False(t, sequence.HoldingStackSlotsValid(before, trial, movable))
}

func TestHoldingStackTrialChecksWakeSpacingForSwappedTMASlots(t *testing.T) {
	for _, gap := range []time.Duration{120 * time.Second, 180 * time.Second} {
		t.Run(gap.String(), func(t *testing.T) {
			start := testTime()
			first := start.Add(10 * time.Minute)
			second := first.Add(gap)
			light := queueFlight("LIGHT", "A", first, "L", 1, first)
			heavy := queueFlight("HEAVY", "A", second, "H", 2, second)
			for _, flight := range []*sequence.Flight{&light, &heavy} {
				flight.FreezeReason, flight.TMAContainment = aman.FreezeTMA, aman.TMAInside
				flight.CapturedSlot = cloneQueueSlot(flight.CurrentSlot)
			}
			policy := continuousCPHPolicy(start)
			policy.Rates[0].ArrivalsPerHour = 30
			before := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{light, heavy}}
			trial := before
			trial.Flights = slices.Clone(before.Flights)
			trial.Flights[0].CurrentSlot, trial.Flights[1].CurrentSlot = heavy.CurrentSlot, light.CurrentSlot
			for i := range trial.Flights {
				trial.Flights[i].CapturedSlot = cloneQueueSlot(trial.Flights[i].CurrentSlot)
			}
			movable := map[aman.Callsign]bool{light.Callsign: true, heavy.Callsign: true}

			require.True(t, sequence.HoldingStackSlotsValid(before, before, movable))
			require.Equal(t, gap == 180*time.Second, sequence.HoldingStackSlotsValid(before, trial, movable))
		})
	}
}
