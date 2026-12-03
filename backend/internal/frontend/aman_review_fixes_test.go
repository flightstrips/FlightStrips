package frontend

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"FlightStrips/internal/aman"
	internalModels "FlightStrips/internal/models"
	"FlightStrips/internal/testutil"
	frontendEvents "FlightStrips/pkg/events/frontend"
	"github.com/stretchr/testify/require"
)

var errLookup = errors.New("database unavailable")

func failControllerLookup(hub *Hub) {
	hub.server = &testutil.MockServer{ControllerRepoVal: &testutil.MockControllerRepository{
		ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) { return nil, errLookup },
	}}
}

// lockedFailingClearStore is safe for the background retry goroutine.
type lockedFailingClearStore struct {
	mu        sync.Mutex
	grants    map[int32]aman.ForcedFMPGrant
	failClear bool
	failLoad  bool
}

func (s *lockedFailingClearStore) LoadForcedFMP(_ context.Context, session int32) (aman.ForcedFMPGrant, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failLoad {
		return aman.ForcedFMPGrant{}, false, errLookup
	}
	grant, ok := s.grants[session]
	return grant, ok, nil
}

func (s *lockedFailingClearStore) SaveForcedFMP(_ context.Context, grant aman.ForcedFMPGrant, _ string, _ []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grants[grant.SessionID] = grant
	return nil
}

func (s *lockedFailingClearStore) ClearForcedFMP(_ context.Context, grant aman.ForcedFMPGrant) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failClear {
		return false, errLookup
	}
	if current, ok := s.grants[grant.SessionID]; !ok || current != grant {
		return false, nil
	}
	delete(s.grants, grant.SessionID)
	return true, nil
}

func (s *lockedFailingClearStore) setFail(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failClear = fail
}

func (s *lockedFailingClearStore) setLoadFailure(fail bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failLoad = fail
}

func (s *lockedFailingClearStore) has(session int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.grants[session]
	return ok
}

func TestForceFMPRejectedWhenFMPPresenceUnknown(t *testing.T) {
	online := []*internalModels.Controller{}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	failControllerLookup(hub)

	sendForcedFMP(t, hub, client, frontendEvents.AMANForceFMPType)

	require.Equal(t, string(aman.ErrorDependencyUnavailable), lastRejection(t, client).Data.Code)
	require.False(t, hub.hasAMANFMPAuthority(client))
	hub.sendAMANFMPAuthority(context.Background(), client, nil)
	event := (<-client.send).(frontendEvents.AMANFMPAuthorityEvent)
	require.False(t, event.Data.CanForce)
}

func TestControllerSequencingRejectedWhenPresenceUnknown(t *testing.T) {
	hub, client, service := newSequencingTestHub(t, "EKDK_D_CTR", nil)
	failControllerLookup(hub)

	// SAS3 is MONAK, which D_CTR only gets when its neighbours are offline.
	sendSequence(t, hub, client, frontendEvents.AMANLockFlightType, `"callsign":"SAS3"`)

	require.Empty(t, service.operation)
	require.Equal(t, string(aman.ErrorDependencyUnavailable), lastRejection(t, client).Data.Code)
}

func TestForcedFMPRevokedEvenWhenStoreDeleteFails(t *testing.T) {
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.True(t, hub.hasAMANFMPAuthority(holder))

	store.setFail(true)
	online = append(online, forcedFMPController(8, "EKDK_FMP", "131.040"))
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.False(t, hub.hasAMANFMPAuthority(holder), "revoked in memory although the delete failed")
	require.True(t, store.has(forcedFMPTestSession), "the row is still in the store")

	store.setFail(false)
	require.False(t, hub.hasAMANFMPAuthority(holder))
	require.False(t, store.has(forcedFMPTestSession), "the delete is retried on the next check")
}

func TestAuthorityRefreshesOnAlternateCallsignFMPLogoff(t *testing.T) {
	online := []*internalModels.Controller{{Callsign: "ALTERNATE_APP", Position: "131.040"}}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.clients = map[*Client]bool{client: true}

	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.Equal(t, []int32{forcedFMPTestSession}, hub.amanAuthorityRefresh.drain())
	hub.publishAMANFMPAuthority(context.Background(), forcedFMPTestSession)
	event := (<-client.send).(frontendEvents.AMANFMPAuthorityEvent)
	require.True(t, event.Data.FMPOnline)
	require.False(t, event.Data.CanForce)

	online = nil
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.Equal(t, []int32{forcedFMPTestSession}, hub.amanAuthorityRefresh.drain())
	hub.publishAMANFMPAuthority(context.Background(), forcedFMPTestSession)
	event = (<-client.send).(frontendEvents.AMANFMPAuthorityEvent)
	require.False(t, event.Data.FMPOnline)
	require.True(t, event.Data.CanForce)
}

func TestForcedFMPReleaseRequiresDurableDelete(t *testing.T) {
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.IsType(t, frontendEvents.AMANForcedFMPResultEvent{}, <-holder.send)

	store.setFail(true)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANReleaseForcedFMPType)
	require.Equal(t, string(aman.ErrorDependencyUnavailable), lastRejection(t, holder).Data.Code)
	require.Empty(t, holder.send)
	require.True(t, hub.hasAMANFMPAuthority(holder))

	restarted, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	restarted.SetAMANForcedFMPStore(store)
	require.True(t, restarted.hasAMANFMPAuthority(client), "the rejected release did not commit")
	store.setFail(false)
	sendForcedFMP(t, restarted, client, frontendEvents.AMANReleaseForcedFMPType)
	result := (<-client.send).(frontendEvents.AMANForcedFMPResultEvent)
	require.Equal(t, "force-1", result.Data.CommandID)

	restarted, client, _ = newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	restarted.SetAMANForcedFMPStore(store)
	require.False(t, restarted.hasAMANFMPAuthority(client), "an acknowledged release survives restart")
}

func TestRestartDoesNotRestoreARevokedGrantWhoseDeleteFailed(t *testing.T) {
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)

	// The holder logs off and the delete fails, then the backend restarts
	// before the retry.
	store.setFail(true)
	online = nil
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.True(t, store.has(forcedFMPTestSession))
	store.setFail(false)

	restarted, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	restarted.SetAMANForcedFMPStore(store)
	require.False(t, restarted.hasAMANFMPAuthority(client), "a holder who is offline is not restored")
	require.False(t, store.has(forcedFMPTestSession), "the stale row is deleted")
}

func TestRestartDoesNotRestoreGrantAfterHolderLogsOffAndOnAgain(t *testing.T) {
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	grant, found, err := store.LoadForcedFMP(context.Background(), forcedFMPTestSession)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, int32(7), grant.ControllerID)

	// 1. The holder logs off and the delete fails.
	store.setFail(true)
	online = nil
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	// 2. The holder logs on again (a new controller record) while deletes still fail.
	online = []*internalModels.Controller{forcedFMPController(8, "EKCH_W_APP", "119.805")}
	require.False(t, hub.hasAMANFMPAuthority(holder))
	require.True(t, store.has(forcedFMPTestSession))
	// 3. The backend restarts before a delete succeeds.
	restarted, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	restarted.SetAMANForcedFMPStore(store)

	require.False(t, restarted.hasAMANFMPAuthority(client), "a grant from an earlier logon is never restored")
}

func TestInitialLookupSuccessResetsRetryBudget(t *testing.T) {
	online := []*internalModels.Controller{}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	for range authorityRetryMaxAttempts {
		hub.amanAuthorityRefresh.reserveRetry(forcedFMPTestSession)
		hub.amanAuthorityRefresh.finishRetry(forcedFMPTestSession)
	}
	require.False(t, hub.amanAuthorityRefresh.reserveRetry(forcedFMPTestSession), "budget exhausted")

	hub.sendAMANFMPAuthority(context.Background(), client, nil)

	require.True(t, hub.amanAuthorityRefresh.reserveRetry(forcedFMPTestSession), "a successful initial lookup resets the budget")
}

func TestFailedDeleteIsRetriedInTheBackground(t *testing.T) {
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)

	// An FMP logs on and the delete fails; nothing touches the grant again.
	hub.forcedFMP.clearRetryDelay = 10 * time.Millisecond
	store.setFail(true)
	online = append(online, forcedFMPController(8, "EKDK_FMP", "131.040"))
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.True(t, store.has(forcedFMPTestSession))

	// The database recovers: the background retry removes the row without
	// any further access, so a later restart has nothing to restore.
	store.setFail(false)
	require.Eventually(t, func() bool { return !store.has(forcedFMPTestSession) }, time.Second, 5*time.Millisecond)
}

func TestForceFMPRejectedWhenHolderLogsOffDuringForce(t *testing.T) {
	online := []*internalModels.Controller{}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	lookups := 0
	hub.server = &testutil.MockServer{ControllerRepoVal: &testutil.MockControllerRepository{
		ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) {
			lookups++
			// The holder disappears after the initial presence check.
			if lookups == 1 {
				return []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}, nil
			}
			return nil, nil
		},
	}}

	sendForcedFMP(t, hub, client, frontendEvents.AMANForceFMPType)

	require.Equal(t, string(aman.ErrorInvalidTransition), lastRejection(t, client).Data.Code)
	_, held, err := hub.forcedFMP.get(context.Background(), forcedFMPTestSession)
	require.NoError(t, err)
	require.False(t, held)
}

func TestRestartDropsStoredGrantWhileFMPOnline(t *testing.T) {
	store := &memoryForcedFMPStore{grants: map[int32]aman.ForcedFMPGrant{
		forcedFMPTestSession: {SessionID: forcedFMPTestSession, Airport: "EKCH", Callsign: "EKCH_W_APP", CID: "1234567", ControllerID: 7},
	}}
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805"), {ID: 9, Callsign: "EKDK_FMP", Position: "131.040"}}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)

	require.False(t, hub.hasAMANFMPAuthority(client))
	require.Empty(t, store.grants)
}

func TestStoredGrantNotUsedWhilePresenceUnknown(t *testing.T) {
	store := &memoryForcedFMPStore{grants: map[int32]aman.ForcedFMPGrant{
		forcedFMPTestSession: {SessionID: forcedFMPTestSession, Airport: "EKCH", Callsign: "EKCH_W_APP", CID: "1234567", ControllerID: 7},
	}}
	online := []*internalModels.Controller{}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.SetAMANForcedFMPStore(store)
	failControllerLookup(hub)

	require.False(t, hub.hasAMANFMPAuthority(client), "fail closed while presence is unknown")
	require.Contains(t, store.grants, forcedFMPTestSession, "kept to be checked again later")
}

func TestForceFMPRejectedWhenFMPLogsOnDuringForce(t *testing.T) {
	online := []*internalModels.Controller{}
	hub, client, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	lookups := 0
	hub.server = &testutil.MockServer{ControllerRepoVal: &testutil.MockControllerRepository{
		ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) {
			lookups++
			controllers := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
			if lookups == 1 {
				return controllers, nil
			}
			return append(controllers, &internalModels.Controller{Callsign: "EKDK_FMP", Position: "131.040"}), nil
		},
	}}

	sendForcedFMP(t, hub, client, frontendEvents.AMANForceFMPType)

	require.Equal(t, string(aman.ErrorInvalidTransition), lastRejection(t, client).Data.Code)
	require.False(t, hub.hasAMANFMPAuthority(client))
}

func TestFMPPresenceUnknownWithoutControllerRepository(t *testing.T) {
	hub := &Hub{}
	_, err := hub.amanOnlinePositions(context.Background(), forcedFMPTestSession, "EKCH")
	require.ErrorIs(t, err, errControllerPresenceUnavailable)
}

func TestAuthorityRetriesAreBounded(t *testing.T) {
	queue := newSessionRefreshQueue()
	require.True(t, queue.reserveRetry(1))
	require.False(t, queue.reserveRetry(1), "one pending retry per session")
	for attempt := 1; attempt < authorityRetryMaxAttempts; attempt++ {
		queue.finishRetry(1)
		require.True(t, queue.reserveRetry(1))
	}
	queue.finishRetry(1)
	require.False(t, queue.reserveRetry(1), "stops after the maximum")

	queue.presenceRecovered(1)
	require.True(t, queue.reserveRetry(1), "a successful lookup resets the budget")
}

func TestSessionRefreshQueueNeverDropsASession(t *testing.T) {
	queue := newSessionRefreshQueue()
	for range 100 {
		queue.add(1)
	}
	queue.add(2)

	<-queue.wake()
	require.ElementsMatch(t, []int32{1, 2}, queue.drain())
	require.Empty(t, queue.drain())
}

func TestActiveForcedFMPRechecksPresenceWithoutControllerOnlineEvent(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, service := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.amanStateProvider = fixedAMANState{state: sequencingState()}
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.True(t, hub.hasAMANFMPAuthority(holder))

	online = append(online, &internalModels.Controller{ID: 8, Callsign: "ALTERNATE_APP", Position: "131.04"})
	swapAs(t, hub, holder)

	require.Empty(t, service.operation)
	require.Equal(t, string(aman.ErrorUnauthorized), lastRejection(t, holder).Data.Code)
	require.False(t, hub.hasAMANFMPAuthority(holder))
}

func TestActiveForcedFMPRechecksHolderRecord(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.True(t, hub.hasAMANFMPAuthority(holder))

	online[0] = forcedFMPController(8, "EKCH_W_APP", "119.805")
	require.False(t, hub.hasAMANFMPAuthority(holder))
}

func TestActiveForcedFMPObservesRevocationFromStore(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	store := &memoryForcedFMPStore{grants: map[int32]aman.ForcedFMPGrant{}}
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.True(t, hub.hasAMANFMPAuthority(holder))

	// The database can revoke the grant in a controller transaction that
	// never publishes a frontend event.
	delete(store.grants, forcedFMPTestSession)
	require.False(t, hub.hasAMANFMPAuthority(holder))
}

func TestAuthorityRetriesWhenGrantReadFails(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.clients = map[*Client]bool{holder: true}
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	hub.SetAMANForcedFMPStore(store)

	hub.sendAMANFMPAuthority(context.Background(), holder, nil)
	authority := (<-holder.send).(frontendEvents.AMANFMPAuthorityEvent).Data
	require.True(t, authority.CanForce)
	require.True(t, hub.amanAuthorityRefresh.reserveRetry(forcedFMPTestSession), "an absent grant did not schedule a retry")
	hub.amanAuthorityRefresh.finishRetry(forcedFMPTestSession)

	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	require.IsType(t, frontendEvents.AMANForcedFMPResultEvent{}, <-holder.send)
	store.setLoadFailure(true)
	hub.sendAMANFMPAuthority(context.Background(), holder, nil)
	authority = (<-holder.send).(frontendEvents.AMANFMPAuthorityEvent).Data
	require.False(t, authority.HasFMPAuthority)
	require.False(t, authority.CanForce)
	require.Nil(t, authority.ForcedHolder)
	require.False(t, hub.amanAuthorityRefresh.reserveRetry(forcedFMPTestSession), "a failed lookup armed a retry")

	hub.amanAuthorityRefresh.finishRetry(forcedFMPTestSession)
	hub.publishAMANFMPAuthority(context.Background(), forcedFMPTestSession)
	authority = (<-holder.send).(frontendEvents.AMANFMPAuthorityEvent).Data
	require.False(t, authority.HasFMPAuthority)
	require.False(t, hub.amanAuthorityRefresh.reserveRetry(forcedFMPTestSession), "a failed refresh armed another retry")

	store.setLoadFailure(false)
	hub.publishAMANFMPAuthority(context.Background(), forcedFMPTestSession)
	authority = (<-holder.send).(frontendEvents.AMANFMPAuthorityEvent).Data
	require.True(t, authority.HasFMPAuthority)
	require.True(t, authority.Forced)
	require.Equal(t, holder.callsign, *authority.ForcedHolder)
}

func TestAuthorityRefreshPreservesGrantSavedAfterFMPLogsOff(t *testing.T) {
	for _, mode := range []string{"memory", "store"} {
		t.Run(mode, func(t *testing.T) {
			online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
			hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
			hub.clients = map[*Client]bool{holder: true}
			if mode == "store" {
				hub.SetAMANForcedFMPStore(&memoryForcedFMPStore{grants: map[int32]aman.ForcedFMPGrant{}})
			}
			first := true
			hub.server = &testutil.MockServer{ControllerRepoVal: &testutil.MockControllerRepository{
				ListBySessionFn: func(context.Context, int32) ([]*internalModels.Controller, error) {
					if first {
						first = false
						stale := append([]*internalModels.Controller{forcedFMPController(8, "EKDK_FMP", "131.040")}, online...)
						sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
						return stale, nil
					}
					return online, nil
				},
			}}

			hub.publishAMANFMPAuthority(context.Background(), forcedFMPTestSession)

			require.IsType(t, frontendEvents.AMANForcedFMPResultEvent{}, <-holder.send)
			event := (<-holder.send).(frontendEvents.AMANFMPAuthorityEvent)
			require.True(t, event.Data.Forced)
			require.False(t, event.Data.FMPOnline)
			require.True(t, hub.hasAMANFMPAuthority(holder))
		})
	}
}

func TestHubShutdownStopsForcedFMPDeleteRetries(t *testing.T) {
	online := []*internalModels.Controller{forcedFMPController(7, "EKCH_W_APP", "119.805")}
	hub, holder, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	hub.forcedFMP.clearRetryDelay = time.Hour
	store := &lockedFailingClearStore{grants: map[int32]aman.ForcedFMPGrant{}}
	hub.SetAMANForcedFMPStore(store)
	sendForcedFMP(t, hub, holder, frontendEvents.AMANForceFMPType)
	store.setFail(true)
	online = nil
	hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	require.Contains(t, hub.forcedFMP.retryTimers, forcedFMPTestSession)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hub.Run(ctx)

	require.ErrorIs(t, hub.forcedFMP.lifetime.Err(), context.Canceled)
	hub.forcedFMP.mu.Lock()
	defer hub.forcedFMP.mu.Unlock()
	require.Empty(t, hub.forcedFMP.retryTimers)
	hub.forcedFMP.scheduleClearRetryLocked(forcedFMPTestSession)
	require.Empty(t, hub.forcedFMP.retryTimers, "a stopped hub must not schedule another retry")
}

func TestFailedForceFMPTakeoverKeepsCurrentHolder(t *testing.T) {
	online := []*internalModels.Controller{
		forcedFMPController(7, "EKCH_W_APP", "119.805"),
		forcedFMPController(8, "EKCH_O_APP", "118.455"),
	}
	hub, first, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	second := newForcedFMPPeer(hub, "EKCH_O_APP")
	sendForcedFMP(t, hub, first, frontendEvents.AMANForceFMPType)

	hub.forcedFMP.validateGrant = func(ctx context.Context, grant aman.ForcedFMPGrant) (bool, error) {
		if grant.Callsign == second.callsign {
			return false, errLookup
		}
		return hub.forcedFMPStillValid(ctx, grant)
	}
	sendForcedFMP(t, hub, second, frontendEvents.AMANForceFMPType)

	require.Equal(t, string(aman.ErrorDependencyUnavailable), lastRejection(t, second).Data.Code)
	require.True(t, hub.hasAMANFMPAuthority(first))
	require.False(t, hub.hasAMANFMPAuthority(second))
}

type blockingForcedFMPStore struct {
	memoryForcedFMPStore
	started chan struct{}
}

func (s *blockingForcedFMPStore) LoadForcedFMP(ctx context.Context, _ int32) (aman.ForcedFMPGrant, bool, error) {
	close(s.started)
	<-ctx.Done()
	return aman.ForcedFMPGrant{}, false, ctx.Err()
}

func TestHubShutdownCancelsForcedFMPPresenceLookup(t *testing.T) {
	var online []*internalModels.Controller
	hub, _, _ := newForcedFMPTestHub(t, "EKCH_W_APP", &online)
	store := &blockingForcedFMPStore{started: make(chan struct{})}
	hub.SetAMANForcedFMPStore(store)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		hub.Run(ctx)
	}()
	lookupDone := make(chan struct{})
	go func() {
		defer close(lookupDone)
		hub.controllerAMANPresenceChanged(forcedFMPTestSession)
	}()

	<-store.started
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("hub shutdown stalled on the grant lookup")
	}
	<-lookupDone
}
