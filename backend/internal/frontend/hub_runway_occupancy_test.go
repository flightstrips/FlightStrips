package frontend

import (
	"context"
	"testing"

	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/testutil"

	"github.com/stretchr/testify/require"
)

type runwayOccupancyRecorder struct {
	*testutil.MockEuroscopeHub
	reports []runwayOccupancyReport
}

type runwayOccupancyReport struct {
	session  int32
	callsign string
	strip    *internalModels.Strip
}

func (r *runwayOccupancyRecorder) StripRunwayOccupancyChanged(session int32, callsign string, strip *internalModels.Strip) {
	r.reports = append(r.reports, runwayOccupancyReport{session, callsign, strip})
}

func TestStripChangesReachRunwayOccupancy(t *testing.T) {
	// A removed strip is reported too: that is how it leaves the runway.
	strip := &internalModels.Strip{Callsign: "SAS1", Bay: "RUNWAY", BoardState: &internalModels.StripBoardState{RemovalReason: "manual"}}
	recorder := &runwayOccupancyRecorder{MockEuroscopeHub: &testutil.MockEuroscopeHub{}}
	hub := &Hub{
		server: &testutil.MockServer{
			StripRepoVal: &testutil.MockStripRepository{
				GetByCallsignFn: func(context.Context, int32, string) (*internalModels.Strip, error) { return strip, nil },
			},
			EuroscopeHubVal: recorder,
		},
		send: make(chan internalMessage, 4),
	}

	hub.SendStripUpdate(42, "SAS1")
	hub.SendAircraftDisconnect(42, "SAS1")

	require.Equal(t, []runwayOccupancyReport{{42, "SAS1", strip}, {42, "SAS1", nil}}, recorder.reports)
}
