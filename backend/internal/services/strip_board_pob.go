package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	pkg "FlightStrips/pkg/models"
	"math/rand/v2"
	"strconv"
)

// SetAircraftPOB binds the startup-loaded persons-on-board table. When unset,
// new board strips keep an empty END/POB annotation.
func (s *StripService) SetAircraftPOB(table *config.AircraftPOBTable, random func() float64) {
	if random == nil {
		random = rand.Float64
	}
	s.aircraftPOB = table
	s.aircraftPOBRandom = random
}

// initialBoardAnnotations prefills END/POB as "/<POB>" for a newly admitted
// board strip, leaving endurance for the controller. Existing values are kept.
func (s *StripService) initialBoardAnnotations(b *airportworkflow.Bound, aircraft string, base pkg.StripAnnotations) pkg.StripAnnotations {
	if s.aircraftPOB == nil || base.EndurancePOB != "" || b == nil || !b.DeclaresAnnotation("endurance_pob", "string") {
		return base
	}
	pob, ok := s.aircraftPOB.POB(aircraft, s.aircraftPOBRandom)
	if !ok {
		return base
	}
	base.EndurancePOB = "/" + strconv.Itoa(pob)
	return base
}
