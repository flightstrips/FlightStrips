package airportworkflow

import (
	"FlightStrips/pkg/helpers"
	"strings"
)

// DepartureSquawk describes a flight at a moment when FlightStrips may ask
// EuroScope to assign it a departure squawk without controller action.
type DepartureSquawk struct {
	Origin, Bay, AssignedSquawk string
	// ATD is the flight's actual departure time on the board, if any.
	ATD string
	// Altitude is the flight's last reported altitude in feet.
	Altitude int32
}

// departureSquawkPolicy is implemented by workflows that assign departure
// squawks automatically. A workflow without it never requests one.
type departureSquawkPolicy interface {
	departureSquawk(DepartureSquawk) bool
}

// WantsDepartureSquawk reports whether the airport's workflow requests an
// automatic squawk for this flight. Only departures from the airport without
// a valid assigned squawk are ever eligible.
func (b *Bound) WantsDepartureSquawk(r DepartureSquawk) bool {
	if b == nil || !strings.EqualFold(strings.TrimSpace(r.Origin), strings.TrimSpace(b.definition.Airport())) {
		return false
	}
	if helpers.IsValidAssignedSquawk(r.AssignedSquawk) {
		return false
	}
	policy, ok := b.handler.(departureSquawkPolicy)
	return ok && policy.departureSquawk(r)
}
