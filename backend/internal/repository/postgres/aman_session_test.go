package postgres

import (
	"FlightStrips/internal/aman"
	"FlightStrips/internal/coordinationrequest"
	"FlightStrips/internal/pdc/testdata"
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestLoadDedicatedClearedAltitudesUsesSavedSessionAndRevision(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	other := testdata.SeedTestSessionNamedWithSectors(t, queries, "OTHER", nil)
	ctx := aman.WithSession(t.Context(), session)
	_, err := pool.Exec(ctx, `
		INSERT INTO strips(session,callsign,origin,destination,bay,hold,hold_type,cleared_altitude,version,dedicated_cfl_version)
		VALUES ($1,'SAS123','ENGM','EKCH','ARR','OLPIB','enroute',0,8,7),
		       ($1,'SAS456','ENGM','EKCH','ARR','','',12000,5,0),
		       ($2,'SAS123','ENGM','EKCH','ARR','OLPIB','enroute',18000,4,4),
		       ($1,'SAS789','ENGM','ESSA','ARR','','',13000,2,2)`, session, other)
	require.NoError(t, err)

	facts, err := NewAMANRepository(pool).LoadDedicatedClearedAltitudes(ctx, "EKCH")
	require.NoError(t, err)
	require.Len(t, facts, 1)
	require.Equal(t, "SAS123", facts[0].Callsign)
	require.Equal(t, "OLPIB", facts[0].Hold)
	require.Equal(t, aman.HoldingClearanceEnroute, facts[0].HoldType)
	require.EqualValues(t, 0, *facts[0].ClearedAltitude)
	require.True(t, facts[0].StripRevision.Known())
	require.EqualValues(t, 7, facts[0].StripRevision.Version)
}

func TestAMANSessionQueuesRestartIsolationAndCleanup(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	first := testdata.SeedTestSession(t, queries)
	var second int32
	err := pool.QueryRow(context.Background(), `INSERT INTO sessions(name,airport) VALUES('SECOND','EKCH') RETURNING id`).Scan(&second)
	require.NoError(t, err)
	contexts := []context.Context{aman.WithSession(context.Background(), first), aman.WithSession(context.Background(), second)}
	states := make([]aman.AirportState, 2)
	for i, ctx := range contexts {
		state := amanState(1, "unused", "SAS123")
		state.SessionID = aman.SessionID(ctx)
		enabled := i == 0
		state.HoldingEATWritebackEnabled = &enabled
		state.RunwayGroups[0].ActiveRatePerHour = uint32(20 + i*20)
		state.Flights[0].Slot.Time = state.Flights[0].Slot.Time.Add(time.Duration(i) * time.Hour)
		state.Flights[0].HoldingClearance = &aman.HoldingClearance{Hold: "OLPIB", HoldType: aman.HoldingClearanceEnroute, HoldEAT: []string{"1210", "1310"}[i], ObservedAt: state.GeneratedAt}
		states[i] = state
		outcome := &aman.CommandOutcome{CommandID: "same-command", Airport: "EKCH", Revision: 1, Payload: []byte(`{"accepted":true}`), RecordedAt: state.GeneratedAt}
		_, err := NewAMANRepository(pool).Commit(ctx, aman.StateCommit{State: state, CommandOutcome: outcome})
		require.NoError(t, err)
		// A controller in each session may use the same callsign and command ID.
		request, err := coordinationrequest.New("same-coordination-command", "EKCH", "SAS123", "EKCH_APP", "123", "EKCH_FMP", coordinationrequest.KindSpeed, coordinationrequest.Payload{Speed: &coordinationrequest.SpeedPayload{Requested: "220"}}, state.GeneratedAt)
		if err == nil {
			_, err = coordinationrequest.NewRepository(pool).Submit(ctx, request, 0)
		}
		require.NoError(t, err)
	}
	for i, ctx := range contexts {
		restored, err := NewAMANRepository(pool).LoadAirportState(ctx, "EKCH")
		require.NoError(t, err)
		require.Equal(t, states[i], restored, "restart retains only this session's queue and EAT")
		flight, err := NewAMANRepository(pool).FindActiveFactFlight(ctx, "EKCH", "SAS123")
		require.NoError(t, err)
		require.Equal(t, "SAS123", flight)
		replay, err := coordinationrequest.NewRepository(pool).ReplayAirport(ctx, "EKCH")
		require.NoError(t, err)
		require.Len(t, replay, 1)
	}
	wrong := states[0]
	_, err = NewAMANRepository(pool).Commit(contexts[1], aman.StateCommit{State: wrong})
	requireDomainErrorClass(t, err, aman.ErrorInvalidArgument)
	_, err = pool.Exec(context.Background(), `DELETE FROM sessions WHERE id=$1`, first)
	require.NoError(t, err)
	_, err = NewAMANRepository(pool).LoadAirportState(contexts[0], "EKCH")
	requireDomainErrorClass(t, err, aman.ErrorNotFound)
	replay, err := coordinationrequest.NewRepository(pool).ReplayAirport(contexts[0], "EKCH")
	require.NoError(t, err)
	require.Empty(t, replay)
	_, err = NewAMANRepository(pool).LoadCommandOutcome(contexts[0], "same-command")
	requireDomainErrorClass(t, err, aman.ErrorNotFound)
	remaining, err := NewAMANRepository(pool).LoadAirportState(contexts[1], "EKCH")
	require.NoError(t, err)
	require.Equal(t, states[1], remaining)
	var replacement int32
	err = pool.QueryRow(context.Background(), `INSERT INTO sessions(name,airport) VALUES('REPLACEMENT','EKCH') RETURNING id`).Scan(&replacement)
	require.NoError(t, err)
	_, err = NewAMANRepository(pool).LoadAirportState(aman.WithSession(context.Background(), replacement), "EKCH")
	requireDomainErrorClass(t, err, aman.ErrorNotFound)
}

func TestAMANSessionRemovalPersistsOnlyWithinOwningSession(t *testing.T) {
	for _, reason := range []aman.LifecycleReason{aman.LifecycleReasonManualRemoval, aman.LifecycleReasonDiverted, aman.LifecycleReasonSourceDisappearance} {
		t.Run(string(reason), func(t *testing.T) {
			pool, queries := testdata.SetupTestDB(t)
			session := testdata.SeedTestSession(t, queries)
			ctx := aman.WithSession(t.Context(), session)
			state := amanState(1, "unused", "SAS123")
			state.SessionID = session
			flight := &state.Flights[0]
			flight.State = aman.StateRemoved
			flight.Slot, flight.Order, flight.ManualOrder, flight.QueueOffers = nil, nil, nil, nil
			flight.FreezeReason, flight.FrozenAt, flight.FrozenOperationalTETA, flight.FrozenSlot = aman.FreezeNone, nil, nil, nil
			flight.Lifecycle = &aman.LifecycleState{EnteredAt: state.GeneratedAt, Reason: reason, LastEventAt: state.GeneratedAt, LastEventID: "remove", LastEventFingerprint: "test"}
			_, err := NewAMANRepository(pool).Commit(ctx, aman.StateCommit{State: state})
			require.NoError(t, err)
			loaded, err := NewAMANRepository(pool).LoadAirportState(ctx, "EKCH")
			require.NoError(t, err)
			if reason == aman.LifecycleReasonSourceDisappearance {
				require.Empty(t, loaded.Flights)
			} else {
				require.Equal(t, state.Flights, loaded.Flights)
			}
			var replacement int32
			require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO sessions(name,airport) VALUES('NEXT','EKCH') RETURNING id`).Scan(&replacement))
			_, err = NewAMANRepository(pool).LoadAirportState(aman.WithSession(t.Context(), replacement), "EKCH")
			requireDomainErrorClass(t, err, aman.ErrorNotFound)
		})
	}
}

func TestSessionAuditBatchPreservesEveryRecordAndOrder(t *testing.T) {
	pool, queries := testdata.SetupTestDB(t)
	session := testdata.SeedTestSession(t, queries)
	ctx := aman.WithSession(t.Context(), session)
	repo := NewAMANRepository(pool)
	state := amanState(1, "unused", "SAS123")
	state.SessionID = session
	records := make([]aman.AuditRecord, 30)
	for i := range records {
		records[i] = aman.AuditRecord{Airport: state.Airport, Revision: state.Revision, Category: "aman.prediction", Payload: []byte{byte(i)}, RecordedAt: state.GeneratedAt}
	}
	_, err := repo.Commit(ctx, aman.StateCommit{State: state, AuditRecords: records})
	require.NoError(t, err)
	stored, err := repo.ListAuditRecords(ctx, state.Airport)
	require.NoError(t, err)
	require.Equal(t, records, stored)
}
