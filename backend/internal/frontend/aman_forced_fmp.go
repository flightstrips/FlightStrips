package frontend

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"FlightStrips/internal/aman"
	internalModels "FlightStrips/internal/models"
	events "FlightStrips/pkg/events/frontend"
)

// The store is authoritative when configured. Controller presence transactions
// can revoke grants independently of this hub.
type forcedFMPRegistry struct {
	mu              sync.Mutex
	store           aman.ForcedFMPStore
	grants          map[int32]aman.ForcedFMPGrant
	pendingClear    map[int32]aman.ForcedFMPGrant
	validateGrant   func(context.Context, aman.ForcedFMPGrant) (bool, error)
	retryContext    context.Context
	cancelRetries   context.CancelFunc
	clearRetryDelay time.Duration
	retryTimers     map[int32]*time.Timer
}

func newForcedFMPRegistry() *forcedFMPRegistry {
	ctx, cancel := context.WithCancel(context.Background())
	return &forcedFMPRegistry{
		grants: map[int32]aman.ForcedFMPGrant{}, pendingClear: map[int32]aman.ForcedFMPGrant{},
		retryContext: ctx, cancelRetries: cancel, clearRetryDelay: 5 * time.Second, retryTimers: map[int32]*time.Timer{},
	}
}

// The caller holds r.mu.
func (r *forcedFMPRegistry) retryPendingClearLocked(ctx context.Context, session int32) error {
	grant, pending := r.pendingClear[session]
	if !pending || r.store == nil {
		return nil
	}
	if _, err := r.store.ClearForcedFMP(ctx, grant); err != nil {
		slog.WarnContext(ctx, "Retrying forced FMP delete failed", slog.Int("session", int(session)), slog.Any("error", err))
		return err
	}
	delete(r.pendingClear, session)
	return nil
}

func (r *forcedFMPRegistry) loadLocked(ctx context.Context, session int32) (aman.ForcedFMPGrant, bool, error) {
	if r.store != nil {
		return r.store.LoadForcedFMP(ctx, session)
	}
	grant, ok := r.grants[session]
	return grant, ok, nil
}

func (r *forcedFMPRegistry) get(ctx context.Context, session int32) (aman.ForcedFMPGrant, bool, error) {
	if r == nil {
		return aman.ForcedFMPGrant{}, false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.retryPendingClearLocked(ctx, session); err != nil {
		return aman.ForcedFMPGrant{}, false, err
	}
	grant, ok, err := r.loadLocked(ctx, session)
	if err != nil || !ok {
		return aman.ForcedFMPGrant{}, false, err
	}
	if r.validateGrant != nil {
		valid, err := r.validateGrant(ctx, grant)
		if err != nil {
			return aman.ForcedFMPGrant{}, false, err
		}
		if !valid {
			cleared, err := r.revokeLocked(ctx, grant, false)
			if err != nil {
				slog.WarnContext(ctx, "Failed to delete invalid forced FMP grant", slog.Int("session", int(session)), slog.Any("error", err))
			}
			if cleared {
				slog.InfoContext(ctx, "Forced FMP ended", slog.Int("session", int(session)), slog.String("holder", grant.Callsign))
			}
			return aman.ForcedFMPGrant{}, false, nil
		}
	}
	if r.store != nil {
		// A presence transaction may have revoked the grant during the
		// live lookup, even if the FMP has already left by that lookup.
		current, exists, err := r.loadLocked(ctx, session)
		if err != nil || !exists || current != grant {
			return aman.ForcedFMPGrant{}, false, err
		}
	}
	return grant, true, nil
}

func (r *forcedFMPRegistry) set(ctx context.Context, grant aman.ForcedFMPGrant, fmpFrequencies []string) error {
	if r == nil {
		return errors.New("forced FMP registry is not configured")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.store != nil {
		if err := r.store.SaveForcedFMP(ctx, grant, fmpFrequencies); err != nil {
			return err
		}
	} else {
		r.grants[grant.SessionID] = grant
	}
	delete(r.pendingClear, grant.SessionID)
	return nil
}

func (r *forcedFMPRegistry) clearIf(ctx context.Context, session int32, requireDurable bool, match func(aman.ForcedFMPGrant) bool) (aman.ForcedFMPGrant, bool, error) {
	if r == nil {
		return aman.ForcedFMPGrant{}, false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	grant, ok, err := r.loadLocked(ctx, session)
	if err != nil || !ok || !match(grant) {
		return aman.ForcedFMPGrant{}, false, err
	}
	cleared, err := r.revokeLocked(ctx, grant, requireDurable)
	return grant, cleared, err
}

// revokeLocked only deletes the grant checked by the caller. An automatic
// revocation suppresses authority during any failed delete retry.
func (r *forcedFMPRegistry) revokeLocked(ctx context.Context, grant aman.ForcedFMPGrant, requireDurable bool) (bool, error) {
	if r.store == nil {
		if current, ok := r.grants[grant.SessionID]; !ok || current != grant {
			return false, nil
		}
		delete(r.grants, grant.SessionID)
		return true, nil
	}
	cleared, err := r.store.ClearForcedFMP(ctx, grant)
	if err != nil && !requireDurable {
		r.pendingClear[grant.SessionID] = grant
		r.scheduleClearRetryLocked(grant.SessionID)
		return true, err
	}
	return cleared, err
}

// The caller holds r.mu. Only one retry may be scheduled for each session.
func (r *forcedFMPRegistry) scheduleClearRetryLocked(session int32) {
	if r.retryContext.Err() != nil || r.retryTimers[session] != nil {
		return
	}
	r.retryTimers[session] = time.AfterFunc(r.clearRetryDelay, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.retryTimers, session)
		if r.retryContext.Err() == nil {
			if err := r.retryPendingClearLocked(r.retryContext, session); err != nil {
				r.scheduleClearRetryLocked(session)
			}
		}
	})
}

func (r *forcedFMPRegistry) stopClearRetries() {
	if r == nil {
		return
	}
	// Cancel the database operation before waiting for the registry lock.
	r.cancelRetries()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, timer := range r.retryTimers {
		timer.Stop()
	}
	clear(r.retryTimers)
}

// SetAMANForcedFMPStore makes forced FMP grants survive a backend restart.
func (hub *Hub) SetAMANForcedFMPStore(store aman.ForcedFMPStore) {
	if hub.forcedFMP == nil {
		return
	}
	hub.forcedFMP.mu.Lock()
	defer hub.forcedFMP.mu.Unlock()
	hub.forcedFMP.store = store
	hub.forcedFMP.validateGrant = hub.forcedFMPStillValid
}

var errFMPOnline = errors.New("FMP is online; FORCE FMP is only available while FMP is not manned")

func (hub *Hub) forceFMPHolder(ctx context.Context, session int32, airport, callsign, cid string) (*internalModels.Controller, error) {
	controllers, err := hub.amanControllers(ctx, session)
	if err != nil {
		return nil, err
	}
	if onlineFMPPosition(hub.amanPositions(airport, controllers)) {
		return nil, errFMPOnline
	}
	for _, controller := range controllers {
		if controller != nil && controller.ID > 0 && !controller.Observer &&
			controller.Cid != nil && *controller.Cid == cid && sameCallsign(controller.Callsign, callsign) &&
			hub.forcedFMPEligible(clientIdentity{airport: airport, position: controller.Position}) {
			return controller, nil
		}
	}
	return nil, nil
}

func (hub *Hub) forcedFMPStillValid(ctx context.Context, grant aman.ForcedFMPGrant) (bool, error) {
	holder, err := hub.forceFMPHolder(ctx, grant.SessionID, grant.Airport, grant.Callsign, grant.CID)
	if errors.Is(err, errFMPOnline) {
		return false, nil
	}
	return holder != nil && holder.ID == grant.ControllerID, err
}

func (hub *Hub) configuredFMPFrequencies(airport string) []string {
	frequencies := []string{}
	definition, ok := hub.airports.Lookup(airport)
	if !ok {
		return frequencies
	}
	for _, position := range definition.Document().Positions {
		if aman.IsFMPRole(definition.PositionForFrequency(position.Frequency).Name) {
			frequencies = append(frequencies, position.Frequency)
		}
	}
	return frequencies
}

// forcedFMPEligible reports whether a role may force FMP: approach and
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

func (hub *Hub) holdsForcedFMP(identity clientIdentity, cid string) bool {
	if identity.session == WaitingForEuroscopeConnectionSessionId || identity.readOnly || !hub.forcedFMPEligible(identity) {
		return false
	}
	grant, ok, _ := hub.forcedFMP.get(context.Background(), identity.session)
	return ok && grant.CID == cid && sameCallsign(grant.Callsign, identity.callsign)
}

var errControllerPresenceUnavailable = errors.New("controller presence is unavailable")

func onlineFMPPosition(online map[string]bool) bool {
	for position := range online {
		if aman.IsFMPRole(position) {
			return true
		}
	}
	return false
}

type amanFMPAuthoritySnapshot struct {
	online     map[string]bool
	grant      *aman.ForcedFMPGrant
	grantKnown bool
}

func (hub *Hub) loadAMANFMPAuthority(ctx context.Context, session int32, airport string) amanFMPAuthoritySnapshot {
	if session == WaitingForEuroscopeConnectionSessionId {
		return amanFMPAuthoritySnapshot{}
	}
	online, presenceErr := hub.amanOnlinePositions(ctx, session, airport)
	grant, found, grantErr := hub.forcedFMP.get(ctx, session)
	snapshot := amanFMPAuthoritySnapshot{online: online, grantKnown: grantErr == nil}
	if found {
		snapshot.grant = &grant
	}
	if err := errors.Join(presenceErr, grantErr); err != nil {
		slog.WarnContext(ctx, "Could not load AMAN authority", slog.Int("session", int(session)), slog.Any("error", err))
		hub.retryAMANFMPAuthority(session)
	} else {
		hub.amanAuthorityRefresh.presenceRecovered(session)
	}
	return snapshot
}

func (hub *Hub) amanFMPAuthorityEvent(client *Client, snapshot amanFMPAuthoritySnapshot, availableFamilies map[string]bool) events.AMANFMPAuthorityEvent {
	identity := client.identitySnapshot()
	// Grant validation reads current presence after the session snapshot.
	fmpOnline := snapshot.grant == nil && onlineFMPPosition(snapshot.online)
	data := events.AMANFMPAuthority{FMPOnline: fmpOnline, ControllerSequencingFamilies: []string{}}
	if identity.session != WaitingForEuroscopeConnectionSessionId {
		if grant := snapshot.grant; grant != nil {
			holder := grant.Callsign
			data.ForcedHolder = &holder
			data.Forced = !identity.readOnly && client.IsAuthenticated() && grant.CID == client.GetCid() &&
				sameCallsign(grant.Callsign, identity.callsign) && hub.forcedFMPEligible(identity)
		}
		data.HasFMPAuthority = data.Forced || (!identity.readOnly && client.IsAuthenticated() && aman.IsFMPRole(hub.amanRoleForIdentity(identity)))
	}
	if snapshot.online != nil && hub.amanMutations && client.IsAuthenticated() && !identity.readOnly && identity.session != WaitingForEuroscopeConnectionSessionId {
		data.CanForce = snapshot.grantKnown && !fmpOnline && !data.Forced && hub.forcedFMPEligible(identity)
		data.ControllerSequencingFamilies = hub.controllerSequencingFamilies(identity, snapshot.online, availableFamilies)
	}
	return events.AMANFMPAuthorityEvent{Type: events.AMANFMPAuthorityType, Version: events.AMANWireVersion, Data: data}
}

func (hub *Hub) sendAMANFMPAuthority(ctx context.Context, client *Client, availableFamilies map[string]bool) {
	snapshot := hub.loadAMANFMPAuthority(ctx, client.session, client.airport)
	client.Enqueue(hub.amanFMPAuthorityEvent(client, snapshot, availableFamilies))
}

const (
	authorityRetryDelay       = 5 * time.Second
	authorityRetryMaxAttempts = 60 // five minutes
)

// retryAMANFMPAuthority republishes session authority after a failed presence
// or grant lookup. Retries are bounded per session.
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
	if hub.amanCommandService != nil && session != WaitingForEuroscopeConnectionSessionId {
		hub.amanAuthorityRefresh.add(session)
	}
}

// publishAMANFMPAuthority runs on the hub loop, which owns hub.clients.
func (hub *Hub) publishAMANFMPAuthority(ctx context.Context, session int32) {
	if hub.amanCommandService == nil {
		return
	}
	var snapshot amanFMPAuthoritySnapshot
	var availableFamilies map[string]bool
	var loaded bool
	for client := range hub.clients {
		if client.session != session || client.initialPending {
			continue
		}
		if !loaded {
			loaded = true
			snapshot = hub.loadAMANFMPAuthority(ctx, session, client.airport)
			if hub.amanStateProvider != nil {
				if state, err := hub.amanStateProvider.CurrentAMANState(aman.WithSession(ctx, session), client.airport); err == nil {
					availableFamilies = availableSTARFamilies(state.Data)
				}
			}
		}
		client.Enqueue(hub.amanFMPAuthorityEvent(client, snapshot, availableFamilies))
		if hub.amanCoordination != nil {
			hub.sendAMANCoordinationSnapshot(ctx, client)
		}
	}
}

func (hub *Hub) controllerAMANPresenceChanged(session int32) {
	if hub.amanCommandService == nil {
		return
	}
	// The PostgreSQL trigger handles durable revocation. Validate any grant
	// against current presence for the in-memory path too, even with no
	// frontend clients. A delayed notification may describe an earlier logon.
	if _, _, err := hub.forcedFMP.get(context.Background(), session); err != nil {
		hub.retryAMANFMPAuthority(session)
	}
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
	holder, err := hub.forceFMPHolder(ctx, identity.session, identity.airport, identity.callsign, client.GetCid())
	if errors.Is(err, errFMPOnline) {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: err.Error()})
	}
	if err != nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "Controller presence could not be checked; try again"})
	}
	if holder == nil {
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "Your controller logon is unavailable; try again"})
	}
	previous, hadPrevious, _ := hub.forcedFMP.get(ctx, identity.session)
	grant := aman.ForcedFMPGrant{
		SessionID: identity.session, Airport: identity.airport, Callsign: holder.Callsign, CID: client.GetCid(),
		GrantedAt: auth.ReceivedAt.Truncate(time.Microsecond), ControllerID: holder.ID,
	}
	if err := hub.forcedFMP.set(ctx, grant, hub.configuredFMPFrequencies(identity.airport)); err != nil {
		if errors.Is(err, aman.ErrForcedFMPPresenceChanged) {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "Controller presence changed while granting FORCE FMP; try again"})
		}
		slog.ErrorContext(ctx, "Failed to store forced FMP grant", slog.Any("error", err))
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "FORCE FMP could not be saved"})
	}
	// A controller transition or a takeover may already have invalidated the
	// grant. Treat an unverifiable grant as a failed request and revoke it.
	if current, ok, lookupErr := hub.forcedFMP.get(ctx, identity.session); !ok || current != grant {
		hub.forcedFMP.mu.Lock()
		_, err := hub.forcedFMP.revokeLocked(ctx, grant, false)
		hub.forcedFMP.mu.Unlock()
		if err != nil {
			slog.WarnContext(ctx, "Failed to delete unconfirmed forced FMP grant", slog.Any("error", err))
		}
		hub.refreshAMANFMPAuthority(identity.session)
		if lookupErr != nil {
			return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorDependencyUnavailable, Message: "FORCE FMP could not be verified; try again"})
		}
		return rejectDecodedAMAN(ctx, client, wire.Data.CommandID, &aman.DomainError{Class: aman.ErrorInvalidTransition, Message: "Controller presence or the FORCE FMP holder changed; try again"})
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
		return grant.CID == client.GetCid() && sameCallsign(grant.Callsign, identity.callsign)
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
