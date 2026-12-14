package postgres

import (
	"FlightStrips/internal/database"
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/shared"
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestArrivalRunwayEntryAndConfirmation(t *testing.T) {
	ctx := context.Background()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "RWY-ARR-ENTRY", nil)
	testdata.SeedTestStrip(t, queries, session, "AEC1KL")
	testdata.SeedTestStrip(t, queries, session, "SAS1429")
	repo := NewStripRepository(pool)

	for _, tc := range []struct {
		name      string
		occupied  any
		arriving  string
		wantGreen bool
	}{
		{"parallel runways", "22L", "22R", true},
		{"opposite end", "04L", "22R", false},
		{"opposite end reversed", "22R", "04L", false},
		{"other parallel pair", "04R", "22L", false},
		{"different physical runways", "04L", "22L", true},
		{"no suffix", "12", "30", false},
		{"EKBI", "09", "27", false},
		{"EKYT left", "08L", "26R", false},
		{"EKYT right", "08R", "26L", false},
		{"centre runway", "18C", "36C", false},
		{"unpadded reciprocal", " 4l ", "22R", false},
		{"same runway", "22L", "22L", false},
		{"same runway with different formatting", " 22l ", "22L", false},
		{"unknown occupied runway", nil, "22R", false},
		{"unknown arriving runway", "22L", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, `
				UPDATE strips SET bay = 'RWY_ARR', runway_cleared = true,
					runway_confirmed = (callsign = 'AEC1KL'),
					runway = CASE WHEN callsign = 'AEC1KL' THEN $2::varchar ELSE $3::varchar END
				WHERE session = $1`, session, tc.occupied, tc.arriving)
			require.NoError(t, err)

			affected, err := repo.SetRwyArrRunwayStatusOnEntry(ctx, session, "SAS1429")
			require.NoError(t, err)
			require.EqualValues(t, 1, affected)
			strip, err := repo.GetByCallsign(ctx, session, "SAS1429")
			require.NoError(t, err)
			require.True(t, strip.RunwayCleared)
			require.Equal(t, tc.wantGreen, strip.RunwayConfirmed)

			_, err = repo.ResetRunwayClearance(ctx, session, "SAS1429")
			require.NoError(t, err)
			affected, err = repo.UpdateArrivalRunwayConfirmation(ctx, session, "SAS1429")
			require.NoError(t, err)
			require.Equal(t, tc.wantGreen, affected == 1)
			strip, err = repo.GetByCallsign(ctx, session, "SAS1429")
			require.NoError(t, err)
			require.Equal(t, tc.wantGreen, strip.RunwayConfirmed)
			require.Equal(t, tc.wantGreen, strip.RunwayCleared)
		})
	}
}

func TestRunwayClearanceArrivalAndDepartureOrder(t *testing.T) {
	ctx := t.Context()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "RWY-MIXED", nil)
	testdata.SeedTestStrip(t, queries, session, "ARR")
	testdata.SeedTestStrip(t, queries, session, "DEP")
	repo := NewStripRepository(pool)

	for _, tc := range []struct {
		name        string
		departure   string
		first       string
		second      string
		secondGreen bool
	}{
		{"same end departure first", "22R", "DEP", "ARR", false},
		{"same end arrival first", "22R", "ARR", "DEP", false},
		{"reciprocal departure first", "04L", "DEP", "ARR", false},
		{"reciprocal arrival first", "04L", "ARR", "DEP", false},
		{"parallel departure first", "22L", "DEP", "ARR", true},
		{"parallel arrival first", "22L", "ARR", "DEP", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, `
				UPDATE strips SET runway_cleared = false, runway_confirmed = false,
					bay = CASE WHEN callsign = 'ARR' THEN 'FINAL' ELSE 'TAXI_LWR' END,
					runway = CASE WHEN callsign = 'ARR' THEN '22R' ELSE $2 END
				WHERE session = $1`, session, tc.departure)
			require.NoError(t, err)
			for _, callsign := range []string{tc.first, tc.second} {
				n, err := repo.UpdateRunwayClearanceAtEndOfBay(ctx, session, callsign, 100)
				require.NoError(t, err)
				require.EqualValues(t, 1, n)
			}
			first, err := repo.GetByCallsign(ctx, session, tc.first)
			require.NoError(t, err)
			require.True(t, first.RunwayConfirmed)
			second, err := repo.GetByCallsign(ctx, session, tc.second)
			require.NoError(t, err)
			require.True(t, second.RunwayCleared)
			require.Equal(t, tc.secondGreen, second.RunwayConfirmed)
			if tc.secondGreen {
				return
			}
			confirm := repo.UpdateRunwayConfirmation
			if tc.second == "ARR" {
				confirm = repo.UpdateArrivalRunwayConfirmation
			}
			n, err := confirm(ctx, session, tc.second)
			require.NoError(t, err)
			require.Zero(t, n, "manual confirmation must respect the other clearance")
			_, err = repo.ResetRunwayClearance(ctx, session, tc.first)
			require.NoError(t, err)
			n, err = confirm(ctx, session, tc.second)
			require.NoError(t, err)
			require.EqualValues(t, 1, n)
		})
	}
}

func TestRunwayReassignmentRechecksGreenStrip(t *testing.T) {
	ctx := t.Context()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "RWY-REASSIGN", nil)
	testdata.SeedTestStrip(t, queries, session, "FIRST")
	testdata.SeedTestStrip(t, queries, session, "SECOND")
	repo := NewStripRepository(pool)
	for _, tc := range []struct {
		name      string
		firstBay  string
		secondBay string
		runway    string
		fullSync  bool
		green     bool
	}{
		{"active runways reduced to one", "RWY_ARR", "RWY_ARR", "22L", false, false},
		{"controller chooses reciprocal", "RWY_ARR", "RWY_ARR", "04R", false, false},
		{"controller chooses free runway", "RWY_ARR", "RWY_ARR", "12", false, true},
		{"EuroScope assigns reciprocal", "RWY_ARR", "RWY_ARR", "04R", true, false},
		{"EuroScope assigns free runway", "RWY_ARR", "RWY_ARR", "12", true, true},
		{"arrival reassigned onto departure", "DEPART", "RWY_ARR", "04R", false, false},
		{"arrival synced onto departure", "DEPART", "RWY_ARR", "04R", true, false},
		{"arrival stays parallel to departure", "DEPART", "RWY_ARR", "04L", false, true},
		{"departure reassigned onto arrival", "RWY_ARR", "DEPART", "04R", false, false},
		{"departure synced onto arrival", "RWY_ARR", "DEPART", "04R", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, `
				UPDATE strips SET bay = CASE WHEN callsign = 'FIRST' THEN $2::varchar ELSE $3::varchar END,
					runway_cleared = true, runway_confirmed = true,
					runway = CASE WHEN callsign = 'FIRST' THEN '22L' ELSE '22R' END
				WHERE session = $1`, session, tc.firstBay, tc.secondBay)
			require.NoError(t, err)
			var affected int64
			if tc.fullSync {
				basis, err := repo.GetByCallsign(ctx, session, "SECOND")
				require.NoError(t, err)
				update := *basis
				update.Runway = &tc.runway
				affected, err = repo.Update(shared.WithStripSyncWriteBasis(ctx, basis), &update)
				require.NoError(t, err)
				require.Equal(t, tc.green, update.RunwayConfirmed, "sync cache must match the committed strip")
			} else {
				affected, err = repo.UpdateRunway(ctx, session, "SECOND", &tc.runway, nil)
				require.NoError(t, err)
			}
			require.EqualValues(t, 1, affected)
			first, err := repo.GetByCallsign(ctx, session, "FIRST")
			require.NoError(t, err)
			require.True(t, first.RunwayConfirmed)
			second, err := repo.GetByCallsign(ctx, session, "SECOND")
			require.NoError(t, err)
			require.Equal(t, &tc.runway, second.Runway)
			require.True(t, second.RunwayCleared)
			require.Equal(t, tc.green, second.RunwayConfirmed)
		})
	}
}

func TestRunwayClearanceUnassignedDepartures(t *testing.T) {
	ctx := t.Context()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "RWY-UNASSIGNED", nil)
	testdata.SeedTestStrip(t, queries, session, "FIRST")
	testdata.SeedTestStrip(t, queries, session, "SECOND")
	_, err := pool.Exec(ctx, "UPDATE strips SET bay = 'TAXI_LWR', runway = '' WHERE session = $1", session)
	require.NoError(t, err)
	repo := NewStripRepository(pool)
	for _, callsign := range []string{"FIRST", "SECOND"} {
		n, err := repo.UpdateRunwayClearanceAtEndOfBay(ctx, session, callsign, 100)
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
		strip, err := repo.GetByCallsign(ctx, session, callsign)
		require.NoError(t, err)
		require.True(t, strip.RunwayCleared)
		require.Equal(t, callsign == "FIRST", strip.RunwayConfirmed)
	}
}

func TestRunwayClearanceChecksOppositeEnd(t *testing.T) {
	ctx := context.Background()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "RWY-CLEARANCE", nil)
	testdata.SeedTestStrip(t, queries, session, "FIRST")
	testdata.SeedTestStrip(t, queries, session, "SECOND")
	_, err := pool.Exec(ctx, `
		UPDATE strips SET bay = 'DEPART', runway_cleared = true,
			runway_confirmed = (callsign = 'FIRST'),
			runway = CASE WHEN callsign = 'FIRST' THEN '22R' ELSE '04L' END
		WHERE session = $1`, session)
	require.NoError(t, err)
	repo := NewStripRepository(pool)
	affected, err := repo.UpdateRunwayClearance(ctx, session, "SECOND")
	require.NoError(t, err)
	require.EqualValues(t, 1, affected)
	strip, err := repo.GetByCallsign(ctx, session, "SECOND")
	require.NoError(t, err)
	require.False(t, strip.RunwayConfirmed)
}

func TestRunwayClearanceAtEndOfBayFromFinal(t *testing.T) {
	ctx := context.Background()
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "FINAL-ENTRY", nil)
	testdata.SeedTestStrip(t, queries, session, "FIRST")
	testdata.SeedTestStrip(t, queries, session, "SECOND")
	repo := NewStripRepository(pool)
	_, err := pool.Exec(ctx, `
		UPDATE strips SET bay = 'RWY_ARR', sequence = 100, runway = '22R'
		WHERE session = $1 AND callsign = 'FIRST'`, session)
	require.NoError(t, err)

	enter := func(runway string, sequence int32, confirmed bool) {
		t.Helper()
		_, err := pool.Exec(ctx, `
			UPDATE strips SET bay = 'FINAL', sequence = 900, runway = $2,
				runway_cleared = false, runway_confirmed = false
			WHERE session = $1 AND callsign = 'SECOND'`, session, runway)
		require.NoError(t, err)
		affected, err := repo.UpdateRunwayClearanceAtEndOfBay(ctx, session, "SECOND", 10)
		require.NoError(t, err)
		require.EqualValues(t, 1, affected)
		strip, err := repo.GetByCallsign(ctx, session, "SECOND")
		require.NoError(t, err)
		require.Equal(t, "RWY_ARR", strip.Bay)
		require.Equal(t, &sequence, strip.Sequence)
		require.True(t, strip.RunwayCleared)
		require.Equal(t, confirmed, strip.RunwayConfirmed)

		// A second click can arrive before the first strip update reaches the client.
		affected, err = repo.UpdateRunwayClearanceAtEndOfBay(ctx, session, "SECOND", 10)
		require.NoError(t, err)
		require.EqualValues(t, 1, affected)
		retried, err := repo.GetByCallsign(ctx, session, "SECOND")
		require.NoError(t, err)
		require.Equal(t, strip.RunwayConfirmed, retried.RunwayConfirmed)
		require.Equal(t, strip.Sequence, retried.Sequence)
		require.Equal(t, strip.Version, retried.Version, "a duplicate grant must not write another revision")
		if !confirmed {
			affected, err = repo.UpdateArrivalRunwayConfirmation(ctx, session, "SECOND")
			require.NoError(t, err)
			require.EqualValues(t, 1, affected)
			acknowledged, err := repo.GetByCallsign(ctx, session, "SECOND")
			require.NoError(t, err)
			require.True(t, acknowledged.RunwayConfirmed)
		}
	}
	enter("22L", 110, true)
	enter("04L", 110, false)

	_, err = queries.CreateTacticalStrip(ctx, database.CreateTacticalStripParams{
		SessionID: session, Bay: "RWY_ARR", Type: "LAND", ProducedBy: "TWR", Sequence: 200,
	})
	require.NoError(t, err)
	enter("22L", 210, false)
}

func TestUpdateArrivalRunwayConfirmationSerializesSameRunway(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSessionNamedWithSectors(t, queries, "RWY-ARR-CONFIRMATION", nil)
	testdata.SeedTestStrip(t, queries, session, "SAS123")
	testdata.SeedTestStrip(t, queries, session, "NAX456")
	_, err := pool.Exec(context.Background(), `
		UPDATE strips SET bay = 'RWY_ARR', runway_cleared = true, runway_confirmed = false,
			runway = CASE WHEN callsign = 'SAS123' THEN '04L' ELSE '22R' END
		WHERE session = $1 AND callsign IN ('SAS123', 'NAX456')`, session)
	require.NoError(t, err)

	repo := NewStripRepository(pool)
	start := make(chan struct{})
	type result struct {
		affected int64
		err      error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for _, callsign := range []string{"SAS123", "NAX456"} {
		workers.Add(1)
		go func(callsign string) {
			defer workers.Done()
			<-start
			affected, err := repo.UpdateArrivalRunwayConfirmation(context.Background(), session, callsign)
			results <- result{affected: affected, err: err}
		}(callsign)
	}
	close(start)
	workers.Wait()
	close(results)

	var confirmed int64
	for result := range results {
		require.NoError(t, result.err)
		confirmed += result.affected
	}
	require.EqualValues(t, 1, confirmed, "only one concurrent arrival confirmation can succeed")

	var greenCount int64
	err = pool.QueryRow(context.Background(), `
		SELECT count(*) FROM strips
		WHERE session = $1 AND bay = 'RWY_ARR' AND runway_cleared AND runway_confirmed`, session).Scan(&greenCount)
	require.NoError(t, err)
	require.EqualValues(t, 1, greenCount)
}
