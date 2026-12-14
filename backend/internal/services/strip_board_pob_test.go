package services

import (
	"FlightStrips/internal/config"
	pkg "FlightStrips/pkg/models"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInitialBoardAnnotationsPrefillsPOB(t *testing.T) {
	registry := radisWorkflowFixtures(t)
	bound, ok := registry.Lookup("EKBI")
	require.True(t, ok)
	table, err := config.ParseAircraftPOB(strings.NewReader("LOAD_FACTOR_MIN 50\nLOAD_FACTOR_MAX 100\nAT76 72 2 2 ATR 72-600\n"))
	require.NoError(t, err)

	s := &StripService{}
	require.Equal(t, "", s.initialBoardAnnotations(bound, "SAS123", "AT76", "", pkg.StripAnnotations{}).EndurancePOB, "no table loaded")
	require.Equal(t, "0430/", s.initialBoardAnnotations(bound, "SAS123", "AT76", "0430", pkg.StripAnnotations{}).EndurancePOB, "endurance without table")

	table.SetLightAircraft(map[string]bool{"C172": true})
	s.SetAircraftPOB(table, func() float64 { return 0 })
	got := s.initialBoardAnnotations(bound, "SAS123", "AT76/M", "", pkg.StripAnnotations{Notes: "keep"})
	require.Equal(t, "/40", got.EndurancePOB) // 4 crew + 36 passengers
	require.Equal(t, "keep", got.Notes)

	require.Equal(t, "/4", s.initialBoardAnnotations(bound, "99SAS", "AT76", "", pkg.StripAnnotations{}).EndurancePOB, "99 callsign is crew only")
	require.Equal(t, "", s.initialBoardAnnotations(bound, "SAS123", "ZZZZ", "", pkg.StripAnnotations{}).EndurancePOB, "unknown type stays blank")
	require.Equal(t, "2.5/9", s.initialBoardAnnotations(bound, "SAS123", "AT76", "", pkg.StripAnnotations{EndurancePOB: "2.5/9"}).EndurancePOB, "existing value kept")

	require.Equal(t, "0215/40", s.initialBoardAnnotations(bound, "SAS123", "AT76", "0215", pkg.StripAnnotations{}).EndurancePOB, "filed endurance")
	require.Equal(t, "0130/1", s.initialBoardAnnotations(bound, "OYABC", "C172", "0130", pkg.StripAnnotations{}).EndurancePOB, "light aircraft with endurance")
	for _, invalid := range []string{"0000", "1269", "4:30", "430", "12345"} {
		require.Equal(t, "/40", s.initialBoardAnnotations(bound, "SAS123", "AT76", invalid, pkg.StripAnnotations{}).EndurancePOB, "invalid endurance %q dropped", invalid)
	}
}
