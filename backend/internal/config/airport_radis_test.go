package config

import (
	"bytes"
	"github.com/stretchr/testify/require"
	"os"
	"testing"
)

func TestRADISTypedConfigurationRejectsUnreviewedOrIncompatibleInputs(t *testing.T) {
	data, err := os.ReadFile("testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	d, err := DecodeAirport("synthetic", bytes.NewReader(data))
	require.NoError(t, err)
	require.IsType(t, RADISSettings{}, d.Workflow.Settings)
	for _, change := range []struct{ from, to string }{{"strips: none", "strips: route"}, {"recovery_seconds: 123", "recovery_seconds: 0"}, {"timestamp_semantics: annotation-utc", "timestamp_semantics: rea-eobt"}, {"departure_removal_agl_ft: 3100", "departure_removal_agl_ft: 100"}, {"type: timestamp", "type: string"}, {"admission_distance_nm: 37", "admission_distance_nm: 37\n    script: arbitrary"}} {
		mutated := bytes.Replace(data, []byte(change.from), []byte(change.to), 1)
		require.NotEqual(t, data, mutated)
		_, err := DecodeAirport("bad synthetic", bytes.NewReader(mutated))
		require.Error(t, err, change.from)
	}
}

// LAND is not a EuroScope ground state: sending it writes the text into the
// scratchpad, where it reads as the LAND waypoint.
func TestRADISConfigurationRejectsLANDGroundState(t *testing.T) {
	data, err := os.ReadFile("testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	runway := "      RUNWAY:\n        departure: LINEUP\n        arrival: ''\n"
	require.Contains(t, string(normalized), runway)
	for _, replacement := range []string{
		"      RUNWAY:\n        departure: LINEUP\n        arrival: LAND\n",
		"      RUNWAY:\n        departure: LAND\n        arrival: ''\n",
	} {
		mutated := bytes.Replace(normalized, []byte(runway), []byte(replacement), 1)
		_, err := DecodeAirport("land synthetic", bytes.NewReader(mutated))
		require.Error(t, err, replacement)
	}
	takeoff := bytes.Replace(normalized, []byte(runway), []byte("      RUNWAY:\n        departure: TKOFF\n        arrival: ''\n"), 1)
	_, err = DecodeAirport("takeoff synthetic", bytes.NewReader(takeoff))
	require.NoError(t, err, "TKOFF stays a valid RUNWAY departure state")
}

func TestRADISConfigurationRequiresBothActiveSections(t *testing.T) {
	data, err := os.ReadFile("testdata/radis-ekbi.yaml")
	require.NoError(t, err)
	d, err := DecodeAirport("synthetic", bytes.NewReader(data))
	require.NoError(t, err)
	require.Contains(t, d.Workflow.Settings.(RADISSettings).BayGroundStates, "ACTIVE_BOTTOM")
	// A RADIS configuration written before ACTIVE was split lacks ACTIVE_BOTTOM.
	for _, remove := range []string{"  - id: ACTIVE_BOTTOM\n    label: ACTIVE_BOTTOM\n", "      ACTIVE_BOTTOM:\n        departure: TAXI\n        arrival: TAXI\n"} {
		normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		mutated := bytes.Replace(normalized, []byte(remove), nil, 1)
		require.NotEqual(t, normalized, mutated)
		_, err := DecodeAirport("four-bay synthetic", bytes.NewReader(mutated))
		require.Error(t, err, remove)
	}
}
