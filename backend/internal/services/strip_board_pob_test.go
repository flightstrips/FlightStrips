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
	require.Equal(t, "", s.initialBoardAnnotations(bound, "AT76", pkg.StripAnnotations{}).EndurancePOB, "no table loaded")

	s.SetAircraftPOB(table, func() float64 { return 0 })
	got := s.initialBoardAnnotations(bound, "AT76/M", pkg.StripAnnotations{Notes: "keep"})
	require.Equal(t, "/40", got.EndurancePOB) // 4 crew + 36 passengers
	require.Equal(t, "keep", got.Notes)

	require.Equal(t, "", s.initialBoardAnnotations(bound, "C172", pkg.StripAnnotations{}).EndurancePOB, "unknown type stays blank")
	require.Equal(t, "2.5/9", s.initialBoardAnnotations(bound, "AT76", pkg.StripAnnotations{EndurancePOB: "2.5/9"}).EndurancePOB, "existing value kept")
}
