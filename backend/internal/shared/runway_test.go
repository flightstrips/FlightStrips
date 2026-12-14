package shared

import (
	"FlightStrips/internal/database"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunwayArrivalEntryAndAcknowledgement(t *testing.T) {
	left, reciprocal := "04L", "22R"
	strip := database.Strip{Bay: BAY_FINAL, Runway: &left}
	traffic := []database.ListRunwayTrafficRow{
		{Bay: BAY_RWY_ARR, Runway: &reciprocal, RunwayCleared: true},
	}

	require.True(t, GrantRunwayClearance.Apply(&strip, traffic, false))
	require.Equal(t, BAY_RWY_ARR, strip.Bay)
	require.True(t, strip.RunwayCleared)
	require.False(t, strip.RunwayConfirmed, "an unconfirmed arrival still occupies the runway on entry")

	traffic[0].RunwayConfirmed = true
	before := strip
	require.False(t, ConfirmArrival.Apply(&strip, traffic, false))
	require.Equal(t, before, strip)

	traffic[0].RunwayConfirmed = false
	require.True(t, ConfirmArrival.Apply(&strip, traffic, false))
	require.True(t, strip.RunwayConfirmed)
}

func TestRepeatedArrivalGrantRequiresExplicitConfirmation(t *testing.T) {
	runway, reciprocal := "22R", "04L"
	for _, tc := range []struct {
		name     string
		traffic  []database.ListRunwayTrafficRow
		tactical bool
	}{
		{name: "tactical strip", tactical: true},
		{name: "unconfirmed arrival", traffic: []database.ListRunwayTrafficRow{
			{Bay: BAY_RWY_ARR, Runway: &reciprocal, RunwayCleared: true},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			strip := database.Strip{Bay: BAY_FINAL, Runway: &runway}
			require.True(t, GrantRunwayClearance.Apply(&strip, tc.traffic, tc.tactical))
			require.Equal(t, BAY_RWY_ARR, strip.Bay)
			require.True(t, strip.RunwayCleared)
			require.False(t, strip.RunwayConfirmed)

			red := strip
			require.True(t, GrantRunwayClearance.Apply(&strip, tc.traffic, tc.tactical))
			require.Equal(t, red, strip)
			require.True(t, GrantRunwayClearance.Apply(&strip, nil, false))
			require.Equal(t, red, strip, "clearing the obstacle must not turn a retry into confirmation")

			require.True(t, ConfirmArrival.Apply(&strip, nil, false))
			require.True(t, strip.RunwayConfirmed)
		})
	}
}

func TestRunwayArrivalEntryChecksOnlyConfirmedDepartures(t *testing.T) {
	arrival, departure := "22R", "04L"
	for _, confirmed := range []bool{false, true} {
		strip := database.Strip{Bay: BAY_RWY_ARR, Runway: &arrival}
		traffic := []database.ListRunwayTrafficRow{
			{Bay: BAY_DEPART, Runway: &departure, RunwayCleared: true, RunwayConfirmed: confirmed},
		}
		require.True(t, EnterArrivalRunway.Apply(&strip, traffic, false))
		require.True(t, strip.RunwayCleared)
		require.Equal(t, !confirmed, strip.RunwayConfirmed)
	}
}

func TestRunwayActionsRejectStaleBay(t *testing.T) {
	for _, tc := range []struct {
		action RunwayAction
		bay    string
	}{
		{ConfirmArrival, BAY_TWY_ARR},
		{EnterArrivalRunway, BAY_FINAL},
		{ConfirmDeparture, BAY_RWY_ARR},
		{ConfirmDeparture, BAY_AIRBORNE},
	} {
		strip := database.Strip{Bay: tc.bay}
		before := strip
		require.False(t, tc.action.Apply(&strip, nil, false))
		require.Equal(t, before, strip)
	}
}
