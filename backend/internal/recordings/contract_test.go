package recordings

import (
	fe "FlightStrips/pkg/events/frontend"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The real player consumes this fixture through its AMAN validator and store.
// Regenerate with UPDATE_RECORDING_FIXTURES=1 go test ./internal/recordings -run TestPlaybackWireContract.
func TestPlaybackWireContract(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/events/frontend/testdata/aman-state-v1.json")
	require.NoError(t, err)
	var state fe.AMANStateEvent
	require.NoError(t, json.Unmarshal(raw, &state))
	state.Data.RunwayGroups[0].Gaps = []fe.AMANRunwayGap{{ID: "gap-1", Start: "2026-07-22T10:12:00.000Z", End: "2026-07-22T10:18:00.000Z", Label: "approach stop", CreatedAt: "2026-07-22T10:01:00.000Z", CreatedBy: "1234567"}}
	state.Data.RunwayGroups[0].CapacityReservations = []fe.AMANCapacityReservation{{ID: "extra-1", Start: "2026-07-22T10:21:00.000Z", End: "2026-07-22T10:24:00.000Z", Label: "FLIGHT", CreatedAt: "2026-07-22T10:00:00.000Z", CreatedBy: "1234567"}}
	actor := "1234567"
	state.Data.Flights[0].ETAReview = &fe.AMANETAReview{Status: "pending", CreatedAt: "2026-07-22T10:00:00.000Z", DeadlineAt: "2026-07-22T10:05:00.000Z", Actor: &actor,
		InitialBaselineTETA: "2026-07-22T10:17:00.000Z", CalculatedOperationalTETA: "2026-07-22T10:18:00.000Z", SelectedTETA: "2026-07-22T10:17:00.000Z"}
	messages := map[string]fe.OutgoingMessage{
		"aman":    state,
		"heading": fe.SetHeadingEvent{Callsign: "SAS123", Heading: 220},
		"inbound": fe.InboundDeparturesEvent{SessionID: 1, Airport: "EKCH", Enabled: true, UpdatedAt: "2026-07-22T10:00:00.000Z", Flights: []fe.InboundDeparture{}, CtotFlights: []fe.InboundCtotFlight{{Callsign: "SAS123", Arrival: "EKCH", Ctot: "1030", Status: "pending"}}},
	}
	events := map[string]Event{}
	for name, message := range messages {
		event, accepted := OperationalEvent(message, time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC))
		require.True(t, accepted, name)
		events[name] = event
	}
	raw, err = json.MarshalIndent(events, "", "  ")
	require.NoError(t, err)
	// Attribution is archived as the acting controller's CID.
	require.Contains(t, string(raw), `"created_by": "1234567"`)
	file := filepath.Join("testdata", "playback-events.json")
	if os.Getenv("UPDATE_RECORDING_FIXTURES") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0755))
		require.NoError(t, os.WriteFile(file, append(raw, '\n'), 0644))
	}
	expected, err := os.ReadFile(file)
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(raw), "regenerate the fixture when the archival wire contract changes")
}
