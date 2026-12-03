package postgres

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/pdc/testdata"
	"github.com/stretchr/testify/require"
)

func TestForcedFMPRevocationCommitsWithControllerPresence(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "FORCE-FMP", nil)
	ctx := context.Background()
	grant := aman.ForcedFMPGrant{
		SessionID: session, Airport: "EKCH", Callsign: "EKCH_W_APP",
		CID: "1234567", GrantedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO controllers (session, callsign, position, cid)
VALUES ($1, $2, '119.805', $3) RETURNING id`, session, grant.Callsign, grant.CID).Scan(&grant.ControllerID))
	store := NewAMANForcedFMPStore(pool)
	fmpFrequencies := []string{"131.040"}
	require.NoError(t, store.SaveForcedFMP(ctx, grant, "119.805", fmpFrequencies))

	// A candidate whose frequency changed before the transaction cannot
	// replace the current holder's grant.
	var candidateID int32
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO controllers (session, callsign, position, cid) VALUES ($1, 'EKCH_O_APP', '118.455', '7654321') RETURNING id`, session).Scan(&candidateID))
	candidate := grant
	candidate.ControllerID, candidate.Callsign, candidate.CID = candidateID, "EKCH_O_APP", "7654321"
	require.ErrorIs(t, store.SaveForcedFMP(ctx, candidate, "119.805", fmpFrequencies), aman.ErrForcedFMPPresenceChanged)

	// An alternate callsign on the FMP frequency as an observer may coexist
	// with the grant. Use the shorter MHz form a controller can report.
	var fmpID int32
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO controllers (session, callsign, position, observer)
VALUES ($1, 'ALTERNATE_APP', '131.04', true) RETURNING id`, session).Scan(&fmpID))
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `UPDATE controllers SET observer=false WHERE id=$1`, fmpID)
	require.NoError(t, err)
	require.NoError(t, tx.Rollback(ctx))
	loaded, ok, err := store.LoadForcedFMP(ctx, session)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, grant, loaded)

	// A committed logon revokes the grant even if the hub never sees the
	// transition and the FMP has left by the time the next process starts.
	_, err = pool.Exec(ctx, `UPDATE controllers SET observer=false WHERE id=$1`, fmpID)
	require.NoError(t, err)
	require.ErrorIs(t, store.SaveForcedFMP(ctx, grant, "119.805", fmpFrequencies), aman.ErrForcedFMPPresenceChanged)
	_, err = pool.Exec(ctx, `DELETE FROM controllers WHERE id=$1`, fmpID)
	require.NoError(t, err)
	restarted := NewAMANForcedFMPStore(pool)
	_, ok, err = restarted.LoadForcedFMP(ctx, session)
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, restarted.SaveForcedFMP(ctx, grant, "119.805", fmpFrequencies))
	_, err = pool.Exec(ctx, `UPDATE controllers SET cid=NULL WHERE id=$1`, grant.ControllerID)
	require.NoError(t, err)
	_, ok, err = restarted.LoadForcedFMP(ctx, session)
	require.NoError(t, err)
	require.False(t, ok, "detaching the holder revokes the grant even if the controller row remains")
	require.ErrorIs(t, restarted.SaveForcedFMP(ctx, grant, "119.805", fmpFrequencies), aman.ErrForcedFMPPresenceChanged)
}
