package frontend

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"FlightStrips/internal/aman"
	events "FlightStrips/pkg/events/frontend"
)

// forcedFMPRegistry caches the forced FMP grant of each session and writes
// changes through to the optional store, which keeps grants across restarts.
// Automatic revocations take effect in memory and retry a failed delete.
// A requested release takes effect once its delete succeeds.
type forcedFMPRegistry struct {
	mu           sync.Mutex
	store        aman.ForcedFMPStore
	loaded       map[int32]bool
	grants       map[int32]aman.ForcedFMPGrant
	pendingClear map[int32]bool
	// validateLoaded decides whether a grant read back from the store (after a
	// restart) may still authorize. It must not call the registry. An error
	// means "unknown": the grant is not used and is checked again later.
	validateLoaded func(context.Context, aman.ForcedFMPGrant) (bool, error)
	// retryTimers marks sessions with a scheduled background delete retry.
	retryTimers map[int32]bool
}

func newForcedFMPRegistry() *forcedFMPRegistry {
	return &forcedFMPRegistry{loaded: map[int32]bool{}, grants: map[int32]aman.ForcedFMPGrant{}, pendingClear: map[int32]bool{}}
}

func (r *forcedFMPRegistry) setStore(store aman.ForcedFMPStore) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.store = store
	r.loaded = map[int32]bool{}
	r.grants = map[int32]aman.ForcedFMPGrant{}
	r.pendingClear = map[int32]bool{}
}

// retryPendingClearLocked deletes a grant that was revoked in memory but not
// yet in the store. The caller holds r.mu.
func (r *forcedFMPRegistry) retryPendingClearLocked(ctx context.Context, session int32) {
	if !r.pendingClear[session] || r.store == nil {
		return
	}
	if err := r.store.ClearForcedFMP(ctx, session); err != nil {
		slog.WarnContext(ctx, "Retrying forced FMP delete failed", slog.Int("session", int(session)), slog.Any("error", err))
		return
	}
	delete(r.pendingClear, session)
}

func (r *forcedFMPRegistry) get(ctx context.Context, session int32) (aman.ForcedFMPGrant, bool) {
	if r == nil {
		return aman.ForcedFMPGrant{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pendingClear[session] {
		r.retryPendingClearLocked(ctx, session)
		return aman.ForcedFMPGrant{}, false
	}
	if !r.loaded[session] && r.store != nil {
		grant, ok, err := r.store.LoadForcedFMP(ctx, session)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to load forced FMP grant", slog.Int("session", int(session)), slog.Any("error", err))
			return aman.ForcedFMPGrant{}, false
		}
		if ok && r.validateLoaded != nil {
			valid, err := r.validateLoaded(ctx, grant)
			if err != nil {
				// Fail closed and look again on the next access.
				slog.WarnContext(ctx, "Could not validate stored forced FMP grant", slog.Int("session", int(session)), slog.Any("error", err))
				return aman.ForcedFMPGrant{}, false
			}
			if !valid {
				// The holder logged off or an FMP logged on while the grant
				// was only in the store, for example across a restart after
				// a failed delete. Drop it instead of restoring it.
				slog.InfoContext(ctx, "Dropping stale stored forced FMP grant", slog.Int("session", int(session)), slog.String("holder", grant.Callsign))
				r.pendingClear[session] = true
				r.retryPendingClearLocked(ctx, session)
				if r.pendingClear[session] {
					r.scheduleClearRetryLocked(session)
				}
				r.loaded[session] = true
				return aman.ForcedFMPGrant{}, false
			}
		}
		if ok {
			r.grants[session] = grant
		}
	}
	r.loaded[session] = true
	grant, ok := r.grants[session]
	return grant, ok
}

func (r *forcedFMPRegistry) set(ctx context.Context, grant aman.ForcedFMPGrant) error {
	if r == nil {
		return errors.New("forced FMP registry is not configured")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.store != nil {
		if err := r.store.SaveForcedFMP(ctx, grant); err != nil {
			return err
		}
	}
	r.grants[grant.SessionID] = grant
	r.loaded[grant.SessionID] = true
	delete(r.pendingClear, grant.SessionID)
	return nil
}

// clearIf revokes the session's grant when match accepts it and reports the
// revoked grant. Automatic revocations retry failed deletes in the background;
// explicit releases leave a grant in place if its delete fails.
func (r *forcedFMPRegistry) clearIf(ctx context.Context, session int32, requireDurable bool, match func(aman.ForcedFMPGrant) bool) (aman.ForcedFMPGrant, bool, error) {
	grant, ok := r.get(ctx, session)
	if !ok || !match(grant) {
		return aman.ForcedFMPGrant{}, false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if current, ok := r.grants[session]; !ok || current != grant {
		return aman.ForcedFMPGrant{}, false, nil
	}
	if r.store != nil {
		if err := r.store.ClearForcedFMP(ctx, session); err != nil {
			if requireDurable {
				return grant, false, err
			}
			delete(r.grants, session)
			r.pendingClear[session] = true
			r.scheduleClearRetryLocked(session)
			return grant, true, err
		}
	}
	delete(r.grants, session)
	return grant, true, nil
}

// forcedFMPClearRetryDelay is how often a failed delete is retried in the
// background. A variable so tests can shorten it.
var forcedFMPClearRetryDelay = 5 * time.Second

// scheduleClearRetryLocked keeps retrying a failed delete in the background,
// not only on the next access, so a revoked grant leaves the store as soon
// as the database recovers. The caller holds r.mu.
func (r *forcedFMPRegistry) scheduleClearRetryLocked(session int32) {
	if r.retryTimers == nil {
		r.retryTimers = map[int32]bool{}
	}
	if r.retryTimers[session] {
		return
	}
	r.retryTimers[session] = true
	time.AfterFunc(forcedFMPClearRetryDelay, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.retryTimers, session)
		r.retryPendingClearLocked(context.Background(), session)
		if r.pendingClear[session] {
			r.scheduleClearRetryLocked(session)
		}
	})
}

// SetAMANForcedFMPStore makes forced FMP grants survive a backend restart.
func (hub *Hub) SetAMANForcedFMPStore(store aman.ForcedFMPStore) {
	hub.forcedFMP.setStore(store)
	if hub.forcedFMP != nil {
		hub.forcedFMP.mu.Lock()
		hub.forcedFMP.validateLoaded = hub.storedForcedFMPStillValid
		hub.forcedFMP.mu.Unlock()
	}
}

// controllerRecordID returns the ID of the logged-on, non-observer controller
// record for callsign, or 0 when there is none.
func (hub *Hub) controllerRecordID(ctx context.Context, session int32, callsign string) (int32, error) {
	if hub.server == nil || hub.server.GetControllerRepository() == nil {
		return 0, errControllerPresenceUnavailable
	}
	controllers, err := hub.server.GetControllerRepository().ListBySession(ctx, session)
	if err != nil {
		return 0, errControllerPresenceUnavailable
	}
	for _, controller := range controllers {
		if controller != nil && !controller.Observer && sameCallsign(controller.Callsign, callsign) {
			return controller.ID, nil
		}
	}
	return 0, nil
}

// storedForcedFMPStillValid keeps a stored grant only while the same logon
// that forced it is still active and no FMP is online. Logging off deletes
// the controller record, so a matching record ID rules out a revocation
// that happened while the grant's delete was failing.
func (hub *Hub) storedForcedFMPStillValid(ctx context.Context, grant aman.ForcedFMPGrant) (bool, error) {
	if grant.ControllerID == 0 {
		return false, nil
	}
	id, err := hub.controllerRecordID(ctx, grant.SessionID, grant.Callsign)
	if err != nil {
		return false, err
	}
	if id != grant.ControllerID {
		return false, nil
	}
	fmpOnline, err := hub.fmpOnline(ctx, grant.SessionID, grant.Airport)
	if err != nil {
		return false, err
	}
	return !fmpOnline, nil
}

// forcedFMPEligibleRole reports whether a role may force FMP: approach and
// area (ACC) control positions that are not themselves FMP.
func (hub *Hub) forcedFMPEligible(identity clientIdentity) bool {
	role := hub.amanRoleForIdentity(identity)
	if role == "" || aman.IsFMPRole(role) {
		return false
	}
	definition, _ := hub.airports.Lookup(identity.airport)
	section := definition.PositionForFrequency(identity.position).Section
	return section == "APP" || section == "CTR"
}

func sameCallsign(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && strings.EqualFold(a, b)
}

func (hub *Hub) holdsForcedFMP(identity clientIdentity) bool {
	if identity.session == WaitingForEuroscopeConnectionSessionId || identity.readOnly || !hub.forcedFMPEligible(identity) {
		return false
	}
	grant, ok := hub.forcedFMP.get(context.Background(), identity.session)
	return ok && sameCallsign(grant.Callsign, identity.callsign)
}

var errControllerPresenceUnavailable = errors.New("controller presence is unavailable")

// fmpOnline reports whether a controller on an FMP position is logged on in
// the session. It returns an error when presence cannot be read, so callers
// can fail closed instead of treating the FMP as offline.
func (hub *Hub) fmpOnline(ctx context.Context, session int32, airport string) (bool, error) {
	online, err := hub.amanOnlinePositions(ctx, session, airport)
	return onlineFMPPosition(online), err
}

func onlineFMPPosition(online map[string]bool) bool {
	for position := range online {
		if aman.IsFMPRole(position) {
			return true
		}
	}
	return false
}

func (hub *Hub) amanFMPAuthorityEvent(ctx context.Context, client *Client, online, availableFamilies map[string]bool) events.AMANFMPAuthorityEvent {
	identity := client.identitySnapshot()
	fmpOnline := onlineFMPPosition(online)
	data := events.AMANFMPAuthority{FMPOnline: fmpOnline, ControllerSequencingFamilies: []string{}}
	if grant, ok := hub.forcedFMP.get(ctx, identity.session); ok && identity.session != WaitingForEuroscopeConnectionSessionId {
		holder := grant.Callsign
		data.ForcedHolder = &holder
	}
	data.HasFMPAuthority = hub.hasAMANFMPAuthorityForIdentity(client, identity)
	data.Forced = data.HasFMPAuthority && hub.holdsForcedFMP(identity)
	if online != nil && hub.amanMutations && client.IsAuthenticated() && !identity.readOnly && identity.session != WaitingForEuroscopeConnectionSessionId {
		data.CanForce = !fmpOnline && !data.Forced && hub.forcedFMPEligible(identity)
		data.ControllerSequencingFamilies = hub.controllerSequencingFamilies(identity, online, availableFamilies)
	}
	return events.AMANFMPAuthorityEvent{Type: events.AMANFMPAuthorityType, Version: events.AMANWireVersion, Data: data}
}

func (hub *Hub) sendAMANFMPAuthority(ctx context.Context, client *Client, availableFamilies map[string]bool) {
	online, err := hub.amanOnlinePositions(ctx, client.session, client.airport)
	client.Enqueue(hub.amanFMPAuthorityEvent(ctx, client, online, availableFamilies))
	if err != nil {
		hub.retryAMANFMPAuthority(client.session)
	} else {
		hub.amanAuthorityRefresh.presenceRecovered(client.session)
	}
}

const (
	authorityRetryDelay       = 5 * time.Second
	authorityRetryMaxAttempts = 60 // five minutes
)

// retryAMANFMPAuthority republishes a session's authority later when FMP
// presence could not be read, so FORCE FMP becomes available again once the
// controller repository recovers. Retries are bounded per session.
func (hub *Hub) retryAMANFMPAuthority(session int32) {
	queue := hub.amanAuthorityRefresh
	if queue == nil || !queue.reserveRetry(session) {
		return
	}
	time.AfterFunc(authorityRetryDelay, func() {
		queue.finishRetry(session)
		queue.add(session)
	})
}

// sessionRefreshQueue coalesces authority refreshes per session. Adding never
// blocks and never loses a session: the hub loop drains every pending session
// after each wake-up.
type sessionRefreshQueue struct {
	mu      sync.Mutex
	pending map[int32]bool
	signal  chan struct{}
	// retrying holds sessions with a scheduled presence retry; attempts
	// counts consecutive failed lookups per session.
	retrying map[int32]bool
	attempts map[int32]int
}

func newSessionRefreshQueue() *sessionRefreshQueue {
	return &sessionRefreshQueue{pending: map[int32]bool{}, signal: make(chan struct{}, 1), retrying: map[int32]bool{}, attempts: map[int32]int{}}
}

// reserveRetry reports whether a new retry may be scheduled: at most one at a
// time per session, and at most authorityRetryMaxAttempts in a row.
func (q *sessionRefreshQueue) reserveRetry(session int32) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.retrying[session] || q.attempts[session] >= authorityRetryMaxAttempts {
		return false
	}
	q.retrying[session] = true
	q.attempts[session]++
	return true
}

func (q *sessionRefreshQueue) finishRetry(session int32) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.retrying, session)
}

// presenceRecovered resets the retry budget after a successful lookup.
func (q *sessionRefreshQueue) presenceRecovered(session int32) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.attempts, session)
}

func (q *sessionRefreshQueue) add(session int32) {
	if q == nil {
		return
	}
	q.mu.Lock()
	q.pending[session] = true
	q.mu.Unlock()
	select {
	case q.signal <- struct{}{}:
	default: // A wake-up is already queued; it will drain this session too.
	}
}

// wake returns the channel the hub loop selects on; nil blocks forever.
func (q *sessionRefreshQueue) wake() <-chan struct{} {
	if q == nil {
		return nil
	}
	return q.signal
}

func (q *sessionRefreshQueue) drain() []int32 {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	sessions := make([]int32, 0, len(q.pending))
	for session := range q.pending {
		sessions = append(sessions, session)
	}
	q.pending = map[int32]bool{}
	return sessions
}

// refreshAMANFMPAuthority asks the hub loop to resend authority and
// coordination state to every client of the session.
func (hub *Hub) refreshAMANFMPAuthority(session int32) {
	hub.amanAuthorityRefresh.add(session)
}

// publishAMANFMPAuthority runs on the hub loop, which owns hub.clients.
func (hub *Hub) publishAMANFMPAuthority(ctx context.Context, session int32) {
	if hub.amanCommandService == nil {
		return
	}
	var online, availableFamilies map[string]bool
	var loaded bool
	for client := range hub.clients {
		if client.session != session || client.initialPending {
			continue
		}
		if !loaded {
			loaded = true
			var err error
			online, err = hub.amanOnlinePositions(ctx, session, client.airport)
			if err != nil {
				hub.retryAMANFMPAuthority(session)
			} else {
				hub.amanAuthorityRefresh.presenceRecovered(session)
			}
			if onlineFMPPosition(online) {
				hub.clearForcedFMP(session, "fmp_online", "", func(aman.ForcedFMPGrant) bool { return true })
			}
			if hub.amanStateProvider != nil {
				if state, err := hub.amanStateProvider.CurrentAMANState(aman.WithSession(ctx, session), client.airport); err == nil {
					availableFamilies = availableSTARFamilies(state.Data)
				}
			}
		}
		client.Enqueue(hub.amanFMPAuthorityEvent(ctx, client, online, availableFamilies))
		if hub.amanCoordination != nil {
			hub.sendAMANCoordinationSnapshot(ctx, client)
		}
	}
}

// Every logon can change sequencing permissions. Classify an FMP logon
// immediately as well, so it revokes any grant even without a connected UI.
func (hub *Hub) resetForcedFMPOnControllerOnline(session int32, callsign, frequency string) {
	if hub.server != nil && hub.server.GetSessionRepository() != nil {
		record, err := hub.server.GetSessionRepository().GetByID(context.Background(), session)
		if err == nil && record != nil && aman.IsFMPRole(hub.amanRoleForIdentity(clientIdentity{airport: record.Airport, position: frequency})) {
			hub.clearForcedFMP(session, "fmp_online", callsign, func(aman.ForcedFMPGrant) bool { return true })
		}
	}
	hub.refreshAMANFMPAuthority(session)
}

// Use current frequency presence on every logoff, including FMP logoffs
// under alternate callsigns and neighbors vacating a sequencing position.
func (hub *Hub) resetForcedFMPOnControllerOffline(session int32, callsign string) {
	hub.clearForcedFMP(session, "holder_offline", callsign, func(grant aman.ForcedFMPGrant) bool { return sameCallsign(grant.Callsign, callsign) })
	hub.refreshAMANFMPAuthority(session)
}

func (hub *Hub) clearForcedFMP(session int32, reason, callsign string, match func(aman.ForcedFMPGrant) bool) {
	ctx := context.Background()
	grant, cleared, err := hub.forcedFMP.clearIf(ctx, session, false, match)
	if !cleared {
		return
	}
	if err != nil {
		// The grant no longer authorizes; the store delete is retried later.
		slog.Error("Failed to delete forced FMP grant; it is revoked and the delete will be retried", slog.Int("session", int(session)), slog.String("reason", reason), slog.Any("error", err))
	}
	slog.Info("Forced FMP ended", slog.Int("session", int(session)), slog.String("airport", grant.Airport), slog.String("holder", grant.Callsign), slog.String("reason", reason), slog.String("trigger", callsign))
	hub.refreshAMANFMPAuthority(session)
}

func handleAMANForceFMP(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANForcedFMPMessage
	if err := decodeAMANMessage(message, events.AMANForceFMPType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	if strings.TrimSpace(wire.Data.CommandID) == "" {
		return invalidAMANPayload(errors.New("command_id is required"))
	}
	hub := client.hub
	identity := client.messageIdentity(ctx)
	auth, err := hub.coordinationContextForIdentity(client, identity)
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, err)
	}
	if identity.session == WaitingForEuroscopeConnectionSessionId {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "FORCE FMP requires a EuroScope session"})
	}
	if aman.IsFMPRole(auth.Role) {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidArgument, Message: "FMP positions already hold FMP authority"})
	}
	if !hub.forcedFMPEligible(identity) {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "Only APP and ACC controllers can force FMP"})
	}
	fmpOnline, presenceErr := hub.fmpOnline(ctx, identity.session, identity.airport)
	if presenceErr != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "FMP presence could not be checked; try again"})
	}
	if fmpOnline {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "FMP is online; FORCE FMP is only available while FMP is not manned"})
	}
	previous, hadPrevious := hub.forcedFMP.get(ctx, identity.session)
	grant := aman.ForcedFMPGrant{SessionID: identity.session, Airport: identity.airport, Callsign: strings.TrimSpace(identity.callsign), CID: client.GetCid(), GrantedAt: auth.ReceivedAt}
	// Without a controller record the grant still works now but is not
	// restored after a restart (ControllerID 0 fails validation).
	if id, err := hub.controllerRecordID(ctx, identity.session, grant.Callsign); err == nil {
		grant.ControllerID = id
	}
	if err := hub.forcedFMP.set(ctx, grant); err != nil {
		slog.ErrorContext(ctx, "Failed to store forced FMP grant", slog.Any("error", err))
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "FORCE FMP could not be saved"})
	}
	// An FMP logon between the first check and the save found no grant to
	// clear, so check again now the grant exists and undo it if needed.
	if fmpOnline, presenceErr := hub.fmpOnline(ctx, identity.session, identity.airport); presenceErr != nil || fmpOnline {
		hub.clearForcedFMP(identity.session, "fmp_online_during_force", grant.Callsign, func(current aman.ForcedFMPGrant) bool { return current == grant })
		if presenceErr != nil {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "FMP presence could not be checked; try again"})
		}
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "FMP is online; FORCE FMP is only available while FMP is not manned"})
	}
	// Likewise a holder logoff between reading the record ID and saving found
	// no grant to clear; undo the grant unless the same logon is still active.
	if id, recordErr := hub.controllerRecordID(ctx, identity.session, grant.Callsign); recordErr != nil || id != grant.ControllerID {
		hub.clearForcedFMP(identity.session, "holder_offline_during_force", grant.Callsign, func(current aman.ForcedFMPGrant) bool { return current == grant })
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "Your logon changed while forcing FMP; try again"})
	}
	attrs := []any{slog.Int("session", int(identity.session)), slog.String("airport", identity.airport), slog.String("holder", grant.Callsign), slog.String("actor", grant.CID)}
	if hadPrevious && !sameCallsign(previous.Callsign, grant.Callsign) {
		attrs = append(attrs, slog.String("previous_holder", previous.Callsign))
	}
	slog.InfoContext(ctx, "Forced FMP granted", attrs...)
	hub.refreshAMANFMPAuthority(identity.session)
	client.Enqueue(events.AMANForcedFMPResultEvent{Version: events.AMANWireVersion, Data: wire.Data})
	return nil
}

func handleAMANReleaseForcedFMP(ctx context.Context, client *Client, message Message) error {
	var wire events.AMANForcedFMPMessage
	if err := decodeAMANMessage(message, events.AMANReleaseForcedFMPType, &wire); err != nil {
		return rejectDecodedAMAN(ctx, client, commandIDFromMessage(message), err)
	}
	if strings.TrimSpace(wire.Data.CommandID) == "" {
		return invalidAMANPayload(errors.New("command_id is required"))
	}
	hub := client.hub
	identity := client.messageIdentity(ctx)
	if !client.IsAuthenticated() || identity.readOnly || identity.session == WaitingForEuroscopeConnectionSessionId {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorUnauthorized, Message: "Releasing FORCE FMP requires a EuroScope session"})
	}
	grant, cleared, err := hub.forcedFMP.clearIf(ctx, identity.session, true, func(grant aman.ForcedFMPGrant) bool {
		return sameCallsign(grant.Callsign, identity.callsign)
	})
	if err != nil {
		slog.ErrorContext(ctx, "Failed to delete forced FMP grant", slog.Any("error", err))
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "FORCE FMP could not be released; try again"})
	}
	if !cleared {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "You do not hold FORCE FMP"})
	}
	slog.InfoContext(ctx, "Forced FMP released", slog.Int("session", int(identity.session)), slog.String("airport", grant.Airport), slog.String("holder", grant.Callsign))
	hub.refreshAMANFMPAuthority(identity.session)
	client.Enqueue(events.AMANForcedFMPResultEvent{Version: events.AMANWireVersion, Data: wire.Data})
	return nil
}
