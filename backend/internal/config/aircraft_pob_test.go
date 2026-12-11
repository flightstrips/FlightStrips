package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShippedAircraftPOBFileLoadsWithRequiredCrew(t *testing.T) {
	table, err := LoadAircraftPOBFile(filepath.Join(testAirportRoot(t), "backend", "config", "data", "radis-aircraft-pob.txt"))
	require.NoError(t, err)
	require.Equal(t, 50, table.LoadFactorMin)
	require.Equal(t, 100, table.LoadFactorMax)
	require.NotEmpty(t, table.types)
	for icao, v := range table.types {
		require.Equal(t, 2, v.Pilots, icao)
		require.Equal(t, (v.Seats+49)/50, v.CabinCrew, "%s cabin crew must be 1 per 50 seats", icao)
	}
}

func TestAircraftPOBCrewFixedAndLoadWithinRange(t *testing.T) {
	table, err := ParseAircraftPOB(strings.NewReader("LOAD_FACTOR_MIN 50\nLOAD_FACTOR_MAX 100\n# comment\nB738 189 2 4 Boeing 737-800\n"))
	require.NoError(t, err)

	low, ok := table.POB("B738", func() float64 { return 0 })
	require.True(t, ok)
	require.Equal(t, 6+95, low) // 50% of 189 rounds to 95

	high, _ := table.POB("B738", func() float64 { return 0.999999 })
	require.Equal(t, 6+189, high)

	viaPlan, ok := table.POB("h/b738/m", func() float64 { return 0 })
	require.True(t, ok)
	require.Equal(t, low, viaPlan)

	_, ok = table.POB("C172", func() float64 { return 0 })
	require.False(t, ok)
}

func TestAircraftPOBRejectsInvalidTables(t *testing.T) {
	for name, input := range map[string]string{
		"missing load factors": "B738 189 2 4\n",
		"inverted range":       "LOAD_FACTOR_MIN 90\nLOAD_FACTOR_MAX 50\n",
		"bad count":            "LOAD_FACTOR_MIN 50\nLOAD_FACTOR_MAX 100\nB738 x 2 4\n",
		"duplicate":            "LOAD_FACTOR_MIN 50\nLOAD_FACTOR_MAX 100\nB738 189 2 4\nB738 189 2 4\n",
		"too few fields":       "LOAD_FACTOR_MIN 50\nLOAD_FACTOR_MAX 100\nB738 189\n",
	} {
		_, err := ParseAircraftPOB(strings.NewReader(input))
		require.Error(t, err, name)
	}
}
