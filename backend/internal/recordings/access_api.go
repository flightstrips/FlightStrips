package recordings

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
)

type accessEntry struct {
	CID         string `json:"cid"`
	Status      string `json:"status"`
	RequestedAt int64  `json:"requestedAt"`
	DecidedAt   *int64 `json:"decidedAt"`
	// Active is false when the reviewer is no longer listed: the grant gives
	// no access until they are listed again.
	Active bool `json:"active"`
	// ExpiresAt is when approved access ends, or ended.
	ExpiresAt *int64 `json:"expiresAt"`
	// Expired tells access that ran out from access the owner revoked. Both
	// have status revoked, which players from before time limits understand.
	Expired bool `json:"expired"`
}

func newAccessEntry(cid string, grant AccessGrant, active bool) accessEntry {
	status := grant.Status
	if grant.Expired {
		status = AccessRevoked
	}
	return accessEntry{CID: cid, Status: status, RequestedAt: grant.RequestedAt, DecidedAt: grant.DecidedAt, Active: active, ExpiresAt: grant.ExpiresAt, Expired: grant.Expired}
}

type accessOverview struct {
	// Enabled is false when no reviewers are listed: nobody can request
	// access, though owners still see grants they can revoke.
	Enabled    bool          `json:"enabled"`
	IsReviewer bool          `json:"isReviewer"`
	Incoming   []accessEntry `json:"incoming"`
	Outgoing   []accessEntry `json:"outgoing"`
}

func (a *API) isReviewer(cid string) bool {
	_, listed := a.reviewers[cid]
	return listed
}

func (a *API) accessStore(w http.ResponseWriter) (AccessArchive, bool) {
	access, ok := a.store.(AccessArchive)
	if !ok {
		http.NotFound(w, nil)
	}
	return access, ok
}

// reader resolves whose recordings a request reads. Without an owner
// parameter, or with the caller's own CID, it is the caller. Another owner
// needs the caller to be listed and approved by that owner.
func (a *API) reader(w http.ResponseWriter, r *http.Request, deniedStatus int) (caller, owner string, ok bool) {
	caller, ok = a.owner(w, r)
	if !ok {
		return "", "", false
	}
	values, present := r.URL.Query()["owner"]
	if !present {
		return caller, caller, true
	}
	if len(values) == 1 && values[0] == caller {
		return caller, caller, true
	}
	if len(values) != 1 || !ValidCID(values[0]) {
		// A download must not tell a malformed owner from a missing
		// recording; a list reports the client error.
		if deniedStatus == http.StatusNotFound {
			deny(w, deniedStatus)
		} else {
			http.Error(w, "invalid owner", http.StatusBadRequest)
		}
		return "", "", false
	}
	owner = values[0]
	access, ok := a.store.(AccessArchive)
	if !ok || !a.isReviewer(caller) {
		deny(w, deniedStatus)
		return "", "", false
	}
	approved, err := access.HasAccess(r.Context(), owner, caller)
	if apiError(w, err) {
		return "", "", false
	}
	if !approved {
		deny(w, deniedStatus)
		return "", "", false
	}
	return caller, owner, true
}

// writer authenticates a request that changes the caller's own recordings.
// An owner parameter naming anyone else is refused rather than ignored, so a
// reviewer's client can never mistake its own archive for the owner's.
func (a *API) writer(w http.ResponseWriter, r *http.Request) (string, bool) {
	caller, ok := a.owner(w, r)
	if !ok {
		return "", false
	}
	for _, value := range r.URL.Query()["owner"] {
		if value != caller {
			http.Error(w, "only the controller who recorded a session can change it", http.StatusForbidden)
			return "", false
		}
	}
	return caller, true
}

func deny(w http.ResponseWriter, status int) {
	if status == http.StatusNotFound {
		http.Error(w, "not found", status)
		return
	}
	http.Error(w, "this controller has not shared their sessions with you", status)
}

func (a *API) accessOverview(w http.ResponseWriter, r *http.Request) {
	cid, ok := a.owner(w, r)
	if !ok {
		return
	}
	access, ok := a.accessStore(w)
	if !ok {
		return
	}
	grants, err := access.AccessGrants(r.Context(), cid)
	if apiError(w, err) {
		return
	}
	overview := accessOverview{Enabled: len(a.reviewers) > 0, IsReviewer: a.isReviewer(cid), Incoming: []accessEntry{}, Outgoing: []accessEntry{}}
	for _, grant := range grants {
		if grant.OwnerCID == cid {
			active := a.isReviewer(grant.ReviewerCID)
			// Owners see what still needs a decision and who can see their
			// sessions; declined, revoked and expired rows are history. A pending
			// request from a reviewer who is no longer listed cannot be approved.
			if (grant.Status == AccessApproved && !grant.Expired) || (grant.Status == AccessPending && active) {
				overview.Incoming = append(overview.Incoming, newAccessEntry(grant.ReviewerCID, grant, active))
			}
		} else {
			overview.Outgoing = append(overview.Outgoing, newAccessEntry(grant.OwnerCID, grant, overview.IsReviewer))
		}
	}
	_ = json.NewEncoder(w).Encode(overview)
}

func (a *API) requestAccess(w http.ResponseWriter, r *http.Request) {
	reviewer, ok := a.owner(w, r)
	if !ok {
		return
	}
	access, ok := a.accessStore(w)
	if !ok {
		return
	}
	owner := r.PathValue("owner")
	if !ValidCID(owner) {
		http.Error(w, "invalid CID", 400)
		return
	}
	if !a.isReviewer(reviewer) {
		http.Error(w, "your VATSIM account is not allowed to review other controllers' sessions", 403)
		return
	}
	if owner == reviewer {
		http.Error(w, "you already have access to your own sessions", 400)
		return
	}
	status, changed, err := access.RequestAccess(r.Context(), owner, reviewer)
	if apiError(w, err) {
		return
	}
	if changed {
		slog.Info("Recording access requested", "reviewer", reviewer, "owner", owner, "status", status)
	}
	// Created tells the reviewer whether this call made the request pending,
	// as opposed to finding it already pending or approved.
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "created": changed})
}

func (a *API) withdrawAccess(w http.ResponseWriter, r *http.Request) {
	reviewer, ok := a.owner(w, r)
	if !ok {
		return
	}
	access, ok := a.accessStore(w)
	if !ok {
		return
	}
	owner := r.PathValue("owner")
	if !ValidCID(owner) {
		http.Error(w, "not found", 404)
		return
	}
	status, err := access.WithdrawAccess(r.Context(), owner, reviewer)
	if apiError(w, err) {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

func (a *API) decideAccess(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.owner(w, r)
	if !ok {
		return
	}
	access, ok := a.accessStore(w)
	if !ok {
		return
	}
	reviewer := r.PathValue("reviewer")
	if !ValidCID(reviewer) {
		http.Error(w, "not found", 404)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	if err != nil {
		http.Error(w, "invalid decision", 400)
		return
	}
	var decision struct {
		Status string `json:"status"`
		// RequestedAt is the request time the owner saw. Approving or
		// declining needs it, so a decision never applies to a request the
		// reviewer sent again after the owner loaded the list. Revoking acts
		// on the grant the owner already approved and does not need it.
		RequestedAt *int64 `json:"requestedAt"`
		// Duration is how long an approval lasts.
		Duration *AccessDuration `json:"duration"`
	}
	if err = strictJSON(raw, &decision); err != nil {
		http.Error(w, "invalid decision", 400)
		return
	}
	if decision.Duration != nil && decision.Status != AccessApproved {
		http.Error(w, "invalid decision: only an approval has a duration", 400)
		return
	}
	lifetime := legacyAccessLifetime
	if decision.Duration != nil {
		if lifetime, err = decision.Duration.Lifetime(); err != nil {
			http.Error(w, "invalid decision: "+err.Error(), 400)
			return
		}
	}
	switch decision.Status {
	case AccessApproved, AccessDeclined:
		if decision.RequestedAt == nil {
			http.Error(w, "invalid decision: requestedAt is required", 400)
			return
		}
		if decision.Status == AccessApproved && !a.isReviewer(reviewer) {
			http.Error(w, "this CID is no longer allowed to review sessions", 409)
			return
		}
	case AccessRevoked:
		decision.RequestedAt = nil
	default:
		http.Error(w, "invalid decision", 400)
		return
	}
	if apiError(w, access.DecideAccess(r.Context(), owner, reviewer, decision.Status, decision.RequestedAt, lifetime)) {
		return
	}
	attributes := []any{"owner", owner, "reviewer", reviewer, "status", decision.Status}
	if decision.Status == AccessApproved {
		attributes = append(attributes, "lifetime", lifetime.String())
	}
	slog.Info("Recording access decided", attributes...)
	w.WriteHeader(http.StatusNoContent)
}
