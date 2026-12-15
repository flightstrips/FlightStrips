package recordings

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Reviewer access: a CID listed in RECORDING_REVIEWER_CIDS asks a controller
// for read access to their recordings and the controller decides. Access needs
// both an approved grant and the reviewer still being listed. The list is read
// at startup, so removing a CID ends its access, approvals included, once the
// backend restarts with the new list; stored grants are left untouched.

const (
	AccessPending  = "pending"
	AccessApproved = "approved"
	AccessDeclined = "declined"
	AccessRevoked  = "revoked"
)

// ErrAccessState is returned when a decision does not apply to the request's
// current state, such as approving a revoked grant.
var ErrAccessState = errors.New("the access request is not in a state that allows this")

// ErrAccessChanged is returned when the reviewer asked again after the owner
// loaded the request, so the decision would apply to a request they never saw.
var ErrAccessChanged = errors.New("access request changed: the reviewer sent a new request")

// AccessGrant is one owner and reviewer pair as stored.
type AccessGrant struct {
	OwnerCID    string
	ReviewerCID string
	Status      string
	RequestedAt int64
	DecidedAt   *int64
}

// AccessArchive is implemented by stores that keep reviewer access.
type AccessArchive interface {
	RequestAccess(ctx context.Context, owner, reviewer string) (status string, changed bool, err error)
	WithdrawAccess(ctx context.Context, owner, reviewer string) (status string, err error)
	DecideAccess(ctx context.Context, owner, reviewer, status string, requestedAt *int64) error
	AccessGrants(ctx context.Context, cid string) ([]AccessGrant, error)
	HasAccess(ctx context.Context, owner, reviewer string) (bool, error)
}

// ValidCID reports whether value looks like a VATSIM CID.
func ValidCID(value string) bool {
	if len(value) == 0 || len(value) > 10 || value[0] == '0' {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ParseReviewerCIDs reads a comma or whitespace separated CID list.
func ParseReviewerCIDs(value string) ([]string, error) {
	fields := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ';' })
	seen := map[string]bool{}
	var cids []string
	for _, field := range fields {
		if !ValidCID(field) {
			return nil, fmt.Errorf("RECORDING_REVIEWER_CIDS: %q is not a VATSIM CID", field)
		}
		if !seen[field] {
			seen[field] = true
			cids = append(cids, field)
		}
	}
	return cids, nil
}

// RequestAccess records a reviewer's request. A declined or revoked request
// becomes pending again; a pending or approved one is left as it is. Changed
// reports whether the stored status moved. Reviewers are trusted staff, so a
// declined reviewer may ask again without a cooldown; the owner can decline
// again.
func (s *Store) RequestAccess(ctx context.Context, owner, reviewer string) (status string, changed bool, err error) {
	if owner == reviewer {
		return "", false, ErrInvalid
	}
	// Two statements, not one CTE: a concurrent first request commits after
	// this statement's snapshot, so a single statement would see neither the
	// conflicting row nor its own insert. The follow-up read takes a fresh
	// snapshot. If the row was withdrawn in between, try once more.
	for attempt := 0; attempt < 2; attempt++ {
		err = s.pool.QueryRow(ctx, `INSERT INTO controller_recording_access(owner_cid,reviewer_cid,status) VALUES($1,$2,'pending')
            ON CONFLICT (owner_cid,reviewer_cid) DO UPDATE SET status='pending',requested_at=now(),decided_at=NULL
            WHERE controller_recording_access.status IN ('declined','revoked')
            RETURNING status`, owner, reviewer).Scan(&status)
		if err == nil {
			return status, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
		err = s.pool.QueryRow(ctx, `SELECT status FROM controller_recording_access WHERE owner_cid=$1 AND reviewer_cid=$2`, owner, reviewer).Scan(&status)
		if !errors.Is(err, pgx.ErrNoRows) {
			return status, false, err
		}
	}
	return "", false, err
}

// WithdrawAccess removes the reviewer's request or grant entirely and returns
// the status it had, so the reviewer learns whether they gave up a pending
// request or access the owner had already approved.
func (s *Store) WithdrawAccess(ctx context.Context, owner, reviewer string) (status string, err error) {
	err = s.pool.QueryRow(ctx, `DELETE FROM controller_recording_access WHERE owner_cid=$1 AND reviewer_cid=$2 RETURNING status`, owner, reviewer).Scan(&status)
	return status, err
}

// DecideAccess applies the owner's decision: a pending request is approved or
// declined, and an approved grant can be revoked. RequestedAt, when given, is
// the request time the owner saw, in Unix milliseconds as the overview reports
// it. A request sent again since then has a newer time, so the decision is
// refused with ErrAccessChanged instead of applying to it.
func (s *Store) DecideAccess(ctx context.Context, owner, reviewer, status string, requestedAt *int64) error {
	var from string
	switch status {
	case AccessApproved, AccessDeclined:
		from = AccessPending
	case AccessRevoked:
		from = AccessApproved
	default:
		return ErrInvalid
	}
	// floor() matches time.UnixMilli, which the overview uses for requestedAt.
	tag, err := s.pool.Exec(ctx, `UPDATE controller_recording_access SET status=$3,decided_at=now()
        WHERE owner_cid=$1 AND reviewer_cid=$2 AND status=$4
        AND ($5::bigint IS NULL OR floor(extract(epoch FROM requested_at)*1000)::bigint=$5)`, owner, reviewer, status, from, requestedAt)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var current string
	var requested int64
	err = s.pool.QueryRow(ctx, `SELECT status,floor(extract(epoch FROM requested_at)*1000)::bigint FROM controller_recording_access
        WHERE owner_cid=$1 AND reviewer_cid=$2`, owner, reviewer).Scan(&current, &requested)
	if err != nil {
		return err
	}
	if current == from && requestedAt != nil && requested != *requestedAt {
		return ErrAccessChanged
	}
	return ErrAccessState
}

// AccessGrants lists every request where cid is the owner or the reviewer.
func (s *Store) AccessGrants(ctx context.Context, cid string) ([]AccessGrant, error) {
	rows, err := s.pool.Query(ctx, `SELECT owner_cid,reviewer_cid,status,requested_at,decided_at FROM controller_recording_access
        WHERE owner_cid=$1 OR reviewer_cid=$1 ORDER BY requested_at DESC,owner_cid,reviewer_cid`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	grants := []AccessGrant{}
	for rows.Next() {
		var grant AccessGrant
		var requested time.Time
		var decided *time.Time
		if err = rows.Scan(&grant.OwnerCID, &grant.ReviewerCID, &grant.Status, &requested, &decided); err != nil {
			return nil, err
		}
		grant.RequestedAt = requested.UnixMilli()
		if decided != nil {
			at := decided.UnixMilli()
			grant.DecidedAt = &at
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// HasAccess reports whether the owner approved the reviewer. Callers must also
// check that the reviewer is still listed.
func (s *Store) HasAccess(ctx context.Context, owner, reviewer string) (bool, error) {
	var approved bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_access WHERE owner_cid=$1 AND reviewer_cid=$2 AND status='approved')`, owner, reviewer).Scan(&approved)
	return approved, err
}
