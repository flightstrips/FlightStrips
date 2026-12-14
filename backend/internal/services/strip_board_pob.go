package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/config"
	pkg "FlightStrips/pkg/models"
	"context"
	"math/rand/v2"
	"regexp"
	"strconv"
)

// SetAircraftPOB binds the startup-loaded persons-on-board table. When unset,
// new board strips get no persons-on-board value.
func (s *StripService) SetAircraftPOB(table *config.AircraftPOBTable, random func() float64) {
	if random == nil {
		random = rand.Float64
	}
	s.aircraftPOB = table
	s.aircraftPOBRandom = random
}

var filedEndurancePattern = regexp.MustCompile(`^[0-9]{2}[0-5][0-9]$`)

// filedEndurance returns the fuel endurance (HHMM) the pilot filed on VATSIM,
// or "" when the flight is not in a fresh live feed or filed none.
func (s *StripService) filedEndurance(ctx context.Context, session int32, callsign, origin, destination string) string {
	if s.connectedSource == nil || s.sessionRepo == nil {
		return ""
	}
	snapshot, err := s.connectedSnapshot(ctx, session)
	if err != nil {
		return ""
	}
	flight, ok := snapshot.FlightByCallsign(callsign)
	if !ok || !flight.Online() || flight.FlightPlan.Origin != origin || flight.FlightPlan.Destination != destination {
		return ""
	}
	return flight.FlightPlan.Endurance
}

// initialBoardAnnotations prefills END/POB as "<endurance>/<POB>" for a newly
// admitted board strip. Endurance is the filed VATSIM fuel time (HHMM) and is
// left empty when unknown; see config.AircraftPOBTable.POB for the persons on
// board rules. Existing values are kept.
func (s *StripService) initialBoardAnnotations(b *airportworkflow.Bound, callsign, aircraft, endurance string, base pkg.StripAnnotations) pkg.StripAnnotations {
	if base.EndurancePOB != "" || b == nil || !b.DeclaresAnnotation("endurance_pob", "string") {
		return base
	}
	if !filedEndurancePattern.MatchString(endurance) || endurance == "0000" {
		endurance = ""
	}
	pob := ""
	if s.aircraftPOB != nil {
		if v, ok := s.aircraftPOB.POB(callsign, aircraft, s.aircraftPOBRandom); ok {
			pob = strconv.Itoa(v)
		}
	}
	if endurance == "" && pob == "" {
		return base
	}
	base.EndurancePOB = endurance + "/" + pob
	return base
}
