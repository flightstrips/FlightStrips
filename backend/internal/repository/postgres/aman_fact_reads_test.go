package postgres

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/pdc/testdata"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestHoldingFactSnapshotsBeforeFirstAMANSessionState(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	repo := NewAMANRepository(pool)
	session := testdata.SeedTestSession(t, queries)
	ctx := aman.WithSession(t.Context(), session)
	state := amanState(1, "1234567", "SAS123")
	state.Flights[0].HoldingClearance = &aman.HoldingClearance{
		Hold: "OLPIB", HoldType: aman.HoldingClearanceEnroute, ObservedAt: amanTestTime,
	}
	ids := []aman.Callsign{state.Flights[0].Callsign}

	// A different session already has a clearance for the same flight.
	state.SessionID = testdata.SeedTestSessionNamedWithSectors(t, queries, "OTHER", nil)
	_, err := repo.Commit(aman.WithSession(t.Context(), state.SessionID), aman.StateCommit{State: state})
	require.NoError(t, err)

	facts, err := repo.LoadHoldingFactSnapshots(ctx, state.Airport, ids)
	require.NoError(t, err)
	require.Empty(t, facts)

	state.SessionID = session
	_, err = repo.Commit(ctx, aman.StateCommit{State: state})
	require.NoError(t, err)
	facts, err = repo.LoadHoldingFactSnapshots(ctx, state.Airport, ids)
	require.NoError(t, err)
	require.Equal(t, []aman.HoldingFactSnapshot{{Callsign: ids[0], Clearance: state.Flights[0].HoldingClearance}}, facts)

	// A corrupt snapshot must still be reported to the AMAN caller.
	_, err = pool.Exec(ctx, "UPDATE aman_session_states SET payload='{}' WHERE session_id=$1", session)
	require.NoError(t, err)
	_, err = repo.LoadHoldingFactSnapshots(ctx, state.Airport, ids)
	var domain *aman.DomainError
	require.ErrorAs(t, err, &domain)
	require.Equal(t, aman.ErrorCorruptData, domain.Class)
}

func TestAMANFactReadsMatchPersistedFlight(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	repo := NewAMANRepository(pool)
	ctx := context.Background()
	state := amanState(1, "1234567", "SAS123")
	state.Flights[0].HoldingClearance = &aman.HoldingClearance{
		Hold: "OLPIB", HoldType: aman.HoldingClearanceEnroute, ObservedAt: amanTestTime,
		StripRevision: aman.StripRevision{ID: 42, Version: 17},
	}
	_, err := repo.Commit(ctx, aman.StateCommit{State: state})
	require.NoError(t, err)
	id, err := repo.FindActiveFactFlight(ctx, state.Airport, " sas123 ")
	require.NoError(t, err)
	require.Equal(t, state.Flights[0].Callsign, id)
	facts, err := repo.LoadHoldingFactSnapshots(ctx, state.Airport, []aman.Callsign{id, "absent"})
	require.NoError(t, err)
	require.Len(t, facts, 1)
	require.Equal(t, state.Flights[0].HoldingClearance, facts[0].Clearance)
	_, err = repo.FindActiveFactFlight(ctx, "XXXX", "SAS123")
	require.Error(t, err)
	_, err = pool.Exec(ctx, "UPDATE aman_flights SET state='landed' WHERE callsign=$1", id)
	require.NoError(t, err)
	_, err = repo.FindActiveFactFlight(ctx, state.Airport, "SAS123")
	var domain *aman.DomainError
	require.ErrorAs(t, err, &domain)
	require.Equal(t, aman.ErrorNotFound, domain.Class)
	// Holdings preserve existing behavior for landed rows and do not use the
	// route-fact active-flight filter.
	facts, err = repo.LoadHoldingFactSnapshots(ctx, state.Airport, []aman.Callsign{id})
	require.NoError(t, err)
	require.Len(t, facts, 1)
}
