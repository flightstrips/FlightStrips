package sequence_test

import (
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/sequence"
	"github.com/stretchr/testify/require"
)

func TestResumeBeforeClosureWhileAnotherArrivalHasNoGrid(t *testing.T) {
	start := testTime()
	policy := wtcPolicy("A", start, 60)
	policy.Closures = []aman.RunwayClosure{{Start: start.Add(10 * time.Minute)}}
	pending := flight("PENDING", "A", start.Add(15*time.Minute), "M")
	leader := queueFlight("HEAVY", "A", start, "H", 1, start)
	leader.ProtectCurrentSlot = true
	target := flight("BACK", "A", start.Add(time.Minute), "M")
	input := sequence.Input{Policies: []sequence.Policy{policy}, Flights: []sequence.Flight{pending, leader, target}}
	_, err := sequence.Generate(input)
	require.ErrorContains(t, err, "no slot grid")
	result, err := sequence.GenerateForResume(input, target.Callsign)
	require.NoError(t, err)
	require.Len(t, result.Entries, 2)
	require.Equal(t, target.Callsign, result.Entries[1].Callsign)
	require.Equal(t, start.Add(3*time.Minute), result.Entries[1].Time)

	// A pending older holder on the same queue cannot be passed.
	later := start.Add(time.Minute)
	input.Flights[0].HoldingQueueID, input.Flights[0].HoldingQueueTime = "HOLD", &start
	input.Flights[2].HoldingQueueID, input.Flights[2].HoldingQueueTime = "HOLD", &later
	_, err = sequence.GenerateForResume(input, target.Callsign)
	require.ErrorContains(t, err, "no slot grid")

	// Restoring the older holder behind an existing reservation would
	// invalidate the latter's release order.
	input.Flights[0] = pending
	input.Flights[1].HoldingQueueID, input.Flights[1].HoldingQueueTime = "HOLD", &later
	input.Flights[2].HoldingQueueTime = &start
	_, err = sequence.GenerateForResume(input, target.Callsign)
	require.ErrorContains(t, err, "could not allocate flight \"BACK\"")
}
