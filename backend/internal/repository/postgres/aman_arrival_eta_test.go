package postgres

import (
	"context"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/compatibility"
	"FlightStrips/internal/models"
	"FlightStrips/internal/pdc/testdata"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectAMANArrivalETAsSkipsNoOpsAndStalePredictions(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	ctx := aman.WithSession(t.Context(), session)
	now := time.Now().UTC().Truncate(time.Second)
	clock := func() time.Time { return now }
	state := amanState(1, "", "SAS1")
	state.SessionID = session
	amanRepo := NewAMANRepository(pool)
	_, err := amanRepo.Commit(ctx, aman.StateCommit{State: state})
	require.NoError(t, err)

	store := NewStripRepository(pool)
	visible := &models.Strip{Session: session, Callsign: "SAS1", EuroscopeSeenAt: &now}
	planningOnly := &models.Strip{Session: session, Callsign: "SAS2"}
	expired := &models.Strip{Session: session, Callsign: "SAS3"}
	for _, strip := range []*models.Strip{visible, planningOnly, expired} {
		require.NoError(t, store.Create(ctx, strip))
	}
	read := func(callsign string) *models.Strip {
		t.Helper()
		strip, err := store.GetByCallsign(ctx, session, callsign)
		require.NoError(t, err)
		return strip
	}
	timingRevision := func() int64 {
		t.Helper()
		revision, err := store.ArrivalETARevision(ctx, session)
		require.NoError(t, err)
		return revision
	}
	project := func(revision aman.SequenceRevision, updates map[int32]models.ArrivalETA) []string {
		t.Helper()
		changed, retry, err := store.ProjectAMANArrivalETAs(ctx, ctx, session, "EKCH", revision, updates, clock)
		require.NoError(t, err)
		require.False(t, retry, "stale or duplicate updates do not need a retry")
		return changed
	}

	eta := models.ArrivalETA{
		Time: now.Add(time.Hour).Add(987654321 * time.Nanosecond), Source: compatibility.ArrivalETASource,
		CalculatedAt: now.Add(-3 * time.Minute).Add(123456789 * time.Nanosecond),
	}
	stale := eta
	stale.CalculatedAt = now.Add(-compatibility.FreshFor - time.Second)
	fallback := models.ArrivalETA{Time: now.Add(30 * time.Minute), Source: "FILED", CalculatedAt: now}
	_, err = store.UpdateArrivalETA(ctx, session, expired.Callsign, fallback)
	require.NoError(t, err)
	updates := map[int32]models.ArrivalETA{visible.ID: eta, planningOnly.ID: eta, expired.ID: stale}
	require.Equal(t, []string{visible.Callsign}, project(state.Revision, updates))
	require.Equal(t, &eta, read(visible.Callsign).ArrivalETA)
	require.Equal(t, &eta, read(planningOnly.Callsign).ArrivalETA)
	require.Equal(t, &fallback, read(expired.Callsign).ArrivalETA)
	version := read(visible.Callsign).Version
	generation := timingRevision()
	require.Empty(t, project(state.Revision, updates), "replaying identical values should generate no notification")
	require.Equal(t, version, read(visible.Callsign).Version)
	require.Equal(t, generation, timingRevision())

	older := eta
	older.Time = now.Add(90 * time.Minute)
	older.CalculatedAt = eta.CalculatedAt.Add(-time.Nanosecond)
	require.Empty(t, project(state.Revision, map[int32]models.ArrivalETA{visible.ID: older}))
	require.Equal(t, version, read(visible.Callsign).Version)
	require.Equal(t, generation, timingRevision())

	refreshed := eta
	refreshed.CalculatedAt = now
	state.Revision++
	state.Flights[0].Slot.Revision = state.Revision
	_, err = amanRepo.Commit(ctx, aman.StateCommit{ExpectedRevision: 1, State: state})
	require.NoError(t, err)
	require.Empty(t, project(1, map[int32]models.ArrivalETA{visible.ID: refreshed}), "a newer calculation from an obsolete revision must still be rejected")
	require.Equal(t, version, read(visible.Callsign).Version)
	require.Equal(t, []string{visible.Callsign}, project(state.Revision, map[int32]models.ArrivalETA{visible.ID: refreshed}))
	require.Equal(t, &refreshed, read(visible.Callsign).ArrivalETA, "same TETA needs the new prediction timestamp near expiry")

	premature := refreshed
	premature.CalculatedAt = now.Add(time.Second)
	require.Empty(t, project(state.Revision, map[int32]models.ArrivalETA{visible.ID: premature}))
	actual, written, err := store.UpdateFallbackArrivalETA(ctx, session, visible.Callsign, &fallback, now)
	require.NoError(t, err)
	require.False(t, written)
	require.Equal(t, &refreshed, actual)
}

func TestProjectAMANArrivalETAsCanRetryConcurrentStripAndRevisionChanges(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	ctx := aman.WithSession(t.Context(), session)
	now := time.Now().UTC().Truncate(time.Second)
	state := amanState(1, "", "SAS1")
	state.SessionID = session
	_, err := NewAMANRepository(pool).Commit(ctx, aman.StateCommit{State: state})
	require.NoError(t, err)
	store := NewStripRepository(pool)
	first := &models.Strip{Session: session, Callsign: "SAS1", EuroscopeSeenAt: &now}
	second := &models.Strip{Session: session, Callsign: "SAS2", EuroscopeSeenAt: &now}
	for _, strip := range []*models.Strip{first, second} {
		require.NoError(t, store.Create(ctx, strip))
	}

	stale := models.ArrivalETA{Time: now.Add(time.Hour), Source: compatibility.ArrivalETASource, CalculatedAt: now.Add(-time.Minute)}
	fresh := models.ArrivalETA{Time: now.Add(90 * time.Minute), Source: compatibility.ArrivalETASource, CalculatedAt: now}
	batch := map[int32]models.ArrivalETA{first.ID: stale, second.ID: stale}
	project := func(expectRetry bool) []string {
		t.Helper()
		deadline, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		changed, retry, err := store.ProjectAMANArrivalETAs(deadline, deadline, session, "EKCH", state.Revision, batch, func() time.Time { return now })
		require.NoError(t, err, "busy strips or their timing revision must not stall this batch")
		require.Equal(t, expectRetry, retry)
		return changed
	}
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(context.Background())
	_, err = store.WithTx(tx).UpdateArrivalETA(ctx, session, first.Callsign, fresh)
	require.NoError(t, err)
	require.Empty(t, project(true), "the competing update owns the stand timing revision")
	require.NoError(t, tx.Commit(ctx))

	require.Equal(t, []string{second.Callsign}, project(false), "retry must not overwrite the concurrent fresher AMAN update")
	firstAfter, err := store.GetByCallsign(ctx, session, first.Callsign)
	require.NoError(t, err)
	require.Equal(t, &fresh, firstAfter.ArrivalETA)
	require.Equal(t, first.Version+1, firstAfter.Version)
	secondAfter, err := store.GetByCallsign(ctx, session, second.Callsign)
	require.NoError(t, err)
	require.Equal(t, &stale, secondAfter.ArrivalETA)
	require.Equal(t, second.Version+1, secondAfter.Version)
	require.Empty(t, project(false))
}

func TestProjectAMANArrivalETAsConfirmsCommitAfterWritesAreCanceled(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	ctx := aman.WithSession(t.Context(), session)
	now := time.Now().UTC().Truncate(time.Second)
	state := amanState(1, "", "SAS1")
	state.SessionID = session
	_, err := NewAMANRepository(pool).Commit(ctx, aman.StateCommit{State: state})
	require.NoError(t, err)
	store := NewStripRepository(pool)
	strip := &models.Strip{Session: session, Callsign: "SAS1", EuroscopeSeenAt: &now}
	require.NoError(t, store.Create(ctx, strip))

	// A deferred trigger lets the test close the gate after the update
	// statement has finished and the worker is already committing.
	_, err = pool.Exec(ctx, `
		CREATE FUNCTION hold_aman_eta_test_commit() RETURNS trigger AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(62125);
			RETURN NULL;
		END;
		$$ LANGUAGE plpgsql;
		CREATE CONSTRAINT TRIGGER hold_aman_eta_test_commit
		AFTER UPDATE ON strips DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW EXECUTE FUNCTION hold_aman_eta_test_commit();
	`)
	require.NoError(t, err)
	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer blocker.Rollback(context.Background())
	_, err = blocker.Exec(ctx, "SELECT pg_advisory_xact_lock(62125)")
	require.NoError(t, err)

	type result struct {
		changed []string
		retry   bool
		err     error
	}
	done := make(chan result, 1)
	writeCtx, closeGate := context.WithCancel(ctx)
	defer closeGate()
	eta := models.ArrivalETA{Time: now.Add(time.Hour), Source: compatibility.ArrivalETASource, CalculatedAt: now}
	go func() {
		changed, retry, err := store.ProjectAMANArrivalETAs(writeCtx, ctx, session, "EKCH", state.Revision,
			map[int32]models.ArrivalETA{strip.ID: eta}, func() time.Time { return now })
		done <- result{changed, retry, err}
	}()

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var committing bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM pg_locks
				WHERE locktype = 'advisory' AND NOT granted AND classid = 0 AND objid = 62125
				AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))
		`).Scan(&committing)
		assert.NoError(c, err)
		assert.True(c, committing)
	}, 5*time.Second, 10*time.Millisecond)
	closeGate()
	require.NoError(t, blocker.Commit(ctx))
	select {
	case applied := <-done:
		require.NoError(t, applied.err)
		require.False(t, applied.retry)
		require.Equal(t, []string{strip.Callsign}, applied.changed)
	case <-time.After(5 * time.Second):
		t.Fatal("commit was not confirmed after the gate closed")
	}

	stored, err := store.GetByCallsign(ctx, session, strip.Callsign)
	require.NoError(t, err)
	require.Equal(t, &eta, stored.ArrivalETA)
}
