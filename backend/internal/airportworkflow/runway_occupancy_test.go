package airportworkflow

import (
	"testing"
	"time"

	pkg "FlightStrips/pkg/models"

	"github.com/stretchr/testify/require"
)

func TestRADISRunwayOccupancy(t *testing.T) {
	removed := time.Now()
	h := radis{airport: "EKYT"}
	strip := func(origin, destination, bay, atd string) Snapshot {
		return Snapshot{Exists: true, Origin: origin, Destination: destination, Bay: bay, Annotations: pkg.StripAnnotations{ATD: atd}}
	}
	gone := strip("EKYT", "EKCH", "RUNWAY", "")
	gone.RemovedAt = &removed
	for name, test := range map[string]struct {
		strip Snapshot
		want  bool
	}{
		"departure":                    {strip("EKYT", "EKCH", "RUNWAY", ""), true},
		"departure in another bay":     {strip("EKYT", "EKCH", "ACTIVE", ""), false},
		"airborne departure":           {strip("EKYT", "EKCH", "RUNWAY", "1015"), false},
		"removed":                      {gone, false},
		"arrival":                      {strip("EKCH", "EKYT", "RUNWAY", ""), true},
		"arrival with an ATD":          {strip("EKCH", "EKYT", "RUNWAY", "0930"), true},
		"circuit after its departure":  {strip("EKYT", "EKYT", "RUNWAY", "1015"), true},
		"circuit that left the runway": {strip("EKYT", "EKYT", "ACTIVE", "1015"), false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, h.occupiesRunway(test.strip))
		})
	}
}

func TestRunwayOccupancyNeedsAWorkflowThatTracksIt(t *testing.T) {
	onRunway := Snapshot{Exists: true, Bay: "RUNWAY"}
	tracking := &Bound{handler: radis{airport: "EKYT"}}
	require.True(t, tracking.ReportsRunwayOccupancy())
	require.True(t, tracking.OccupiesRunway(onRunway))
	require.False(t, tracking.OccupiesRunway(Snapshot{Bay: "RUNWAY"}), "a strip that does not exist")
	for _, bound := range []*Bound{nil, {handler: ekch{}}} {
		require.False(t, bound.ReportsRunwayOccupancy())
		require.False(t, bound.OccupiesRunway(onRunway))
	}
}
