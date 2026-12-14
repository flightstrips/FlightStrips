package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShippedAircraftPOBFileLoadsWithRequiredCrew(t *testing.T) {
	table, err := LoadAircraftPOBFile(filepath.Join(testAirportRoot(t), "backend", "config", "radis-aircraft-pob.txt"))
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

	low, ok := table.POB("SAS123", "B738", func() float64 { return 0 })
	require.True(t, ok)
	require.Equal(t, 6+95, low) // 50% of 189 rounds to 95

	high, _ := table.POB("SAS123", "B738", func() float64 { return 0.999999 })
	require.Equal(t, 6+189, high)

	viaPlan, ok := table.POB("SAS123", "h/b738/m", func() float64 { return 0 })
	require.True(t, ok)
	require.Equal(t, low, viaPlan)

	_, ok = table.POB("SAS123", "C172", func() float64 { return 0 })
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

func TestAircraftPOBExceptions(t *testing.T) {
	table, err := ParseAircraftPOB(strings.NewReader("LOAD_FACTOR_MIN 50\nLOAD_FACTOR_MAX 100\nB738 189 2 4 Boeing 737-800\n"))
	require.NoError(t, err)
	table.SetLightAircraft(map[string]bool{"C172": true})
	random := func() float64 { return 0.5 }

	ferry, ok := table.POB("99SAS", "B738/M", random)
	require.True(t, ok)
	require.Equal(t, 6, ferry, "99 callsign carries crew only")

	light, ok := table.POB("OYABC", "C172/L", random)
	require.True(t, ok)
	require.Equal(t, LightAircraftPOB, light)

	lightFerry, _ := table.POB("99ABC", "C172", random)
	require.Equal(t, LightAircraftPOB, lightFerry)

	_, ok = table.POB("OYABC", "ZZZZ", random)
	require.False(t, ok, "unknown non-light type stays blank")
}

func TestICAOAircraftMarksLightTypes(t *testing.T) {
	// The full ICAO_Aircraft.json is installed outside git; the test copy has the same shape.
	light, err := LoadLightAircraftFile(filepath.Join(testAirportRoot(t), "backend", "config", "test", "ICAO_Aircraft.json"))
	require.NoError(t, err)
	require.True(t, light["C172"])
	require.False(t, light["B738"])
}
