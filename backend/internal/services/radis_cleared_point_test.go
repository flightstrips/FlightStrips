package services

import (
	"FlightStrips/internal/airportworkflow"
	"FlightStrips/internal/database"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/repository/postgres"
	"FlightStrips/internal/shared"
	"FlightStrips/internal/testutil"
	es "FlightStrips/pkg/events/euroscope"
	pkg "FlightStrips/pkg/models"
	"testing"

	"github.com/stretchr/testify/require"
)

// EKYT uses no SIDs: the first route waypoint written at CLD is the clearance.
func TestRADISEKYTClearedPointIsWrittenAtCLD(t *testing.T) {
	pool, q := testdata.SetupTestDB(t)
	ctx := t.Context()
	registry := radisWorkflowFixtures(t)
	repo := postgres.NewStripRepository(pool)
	s := NewStripService(repo, WithAirportWorkflows(registry), WithSessionReader(postgres.NewSessionRepository(pool)), WithStripEventPublisher(&productionWorkflowPublisher{}), WithControllerReader(postgres.NewControllerRepository(pool)), WithSectorOwnerRepository(postgres.NewSectorOwnerRepository(pool)), WithCoordinationStore(postgres.NewCoordinationRepository(pool)), WithEuroscopeCommander(&testutil.MockEuroscopeHub{}))
	require.NoError(t, q.InsertAirport(ctx, "EKYT"))
	session, err := q.InsertSession(ctx, database.InsertSessionParams{Airport: "EKYT", Name: "LIVE"})
	require.NoError(t, err)
	bound, _ := registry.Lookup("EKYT")
	read := func(callsign string) *models.Strip {
		v, err := repo.GetByCallsign(ctx, session, callsign)
		require.NoError(t, err)
		return v
	}
	revision := func(callsign string) pkg.StripRevision {
		v := read(callsign)
		return pkg.StripRevision{StripID: v.ID, Version: v.Version, Definition: bound.Definition().Revision()}
	}
	flight := func(callsign, route string, cleared bool) es.Strip {
		return es.Strip{Callsign: callsign, Origin: "EKYT", Destination: "EKCH", HasFp: true, Route: route, Sid: "GIPUG2A", Cleared: cleared, GroundState: es.GroundStateStartup, Position: &es.Position{Altitude: 10}}
	}
	human, err := shared.WithHumanCommand(ctx, &testutil.MockCommandBinding{SessionID: session, CIDValue: "ONE"})
	require.NoError(t, err)

	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT1", "N0120F060 DCT GIPUG DCT ODN", false), "EKYT"))
	require.Empty(t, read("YT1").BoardState.Annotations.ClearedPoint)

	// A route amended before CLD changes the waypoint CLD writes.
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT1", "N0120F060 DCT UPZIW DCT ODN", false), "EKYT"))
	require.NoError(t, s.AnnotateStrip(human, session, "YT1", "ONE", "EKYT", "", revision("YT1"), airportworkflow.StripAnnotation{Field: "cld", Enabled: true}))
	require.True(t, read("YT1").BoardState.Annotations.CLD)
	require.Equal(t, "UPZIW", read("YT1").BoardState.Annotations.ClearedPoint)

	// A route amended after CLD leaves what was written.
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT1", "N0120F060 DCT BAKIT", true), "EKYT"))
	require.Equal(t, "N0120F060 DCT BAKIT", *read("YT1").Route)
	require.Equal(t, "UPZIW", read("YT1").BoardState.Annotations.ClearedPoint)

	// EuroScope withdrawing and giving the clearance again rewrites it from the current route.
	require.NoError(t, s.UpdateClearedFlag(ctx, session, "YT1", false))
	require.False(t, read("YT1").BoardState.Annotations.CLD)
	require.Empty(t, read("YT1").BoardState.Annotations.ClearedPoint)
	require.NoError(t, s.UpdateClearedFlag(ctx, session, "YT1", true))
	require.Equal(t, "BAKIT", read("YT1").BoardState.Annotations.ClearedPoint)

	// Withdrawing CLD on the board empties the box.
	require.NoError(t, s.AnnotateStrip(human, session, "YT1", "ONE", "EKYT", "", revision("YT1"), airportworkflow.StripAnnotation{Field: "cld", Enabled: false}))
	require.Empty(t, read("YT1").BoardState.Annotations.ClearedPoint)

	// A flight already cleared in EuroScope joins the board with its point written.
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT2", "DCT EWTIQ", true), "EKYT"))
	require.True(t, read("YT2").BoardState.Annotations.CLD)
	require.Equal(t, "EWTIQ", read("YT2").BoardState.Annotations.ClearedPoint)

	// A strip on the board cleared by a full EuroScope update gets its point,
	// and loses it when that update withdraws the clearance.
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT3", "DCT GIPUG", false), "EKYT"))
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT3", "DCT GIPUG", true), "EKYT"))
	require.True(t, read("YT3").BoardState.Annotations.CLD)
	require.Equal(t, "GIPUG", read("YT3").BoardState.Annotations.ClearedPoint)
	require.NoError(t, s.SyncStrip(ctx, session, "MASTER", flight("YT3", "DCT GIPUG", false), "EKYT"))
	require.False(t, read("YT3").BoardState.Annotations.CLD)
	require.Empty(t, read("YT3").BoardState.Annotations.ClearedPoint)

	// Binning withdraws the clearance and its point.
	require.NoError(t, s.RemoveStripBoardEntry(human, session, "YT2", "ONE", "EKYT", "", revision("YT2")))
	require.False(t, read("YT2").BoardState.Annotations.CLD)
	require.Empty(t, read("YT2").BoardState.Annotations.ClearedPoint)
}
