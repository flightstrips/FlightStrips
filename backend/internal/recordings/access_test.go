package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/shared"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const (
	accessOwner    = "1111111"
	accessReviewer = "2222222"
	accessOutsider = "3333333"
)

// cidAuth accepts "cid-<CID>" tokens.
type cidAuth struct{}

func (cidAuth) Validate(token string) (shared.AuthenticatedUser, error) {
	cid, ok := strings.CutPrefix(token, "cid-")
	if !ok {
		return shared.AuthenticatedUser{}, errors.New("bad token")
	}
	return shared.NewAuthenticatedUser(cid, 5, nil), nil
}

func accessRequest(t *testing.T, store Archive, reviewers []string, method, path, cid, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewAPI(cidAuth{}, store, reviewers...).RegisterRoutes(mux)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cid != "" {
		req.Header.Set("Authorization", "Bearer cid-"+cid)
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	return response
}

func decodeOverview(t *testing.T, response *httptest.ResponseRecorder) accessOverview {
	t.Helper()
	require.Equal(t, 200, response.Code, response.Body.String())
	var overview accessOverview
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &overview))
	return overview
}

func TestParseReviewerCIDs(t *testing.T) {
	cids, err := ParseReviewerCIDs(" 1581824, 1234567 1581824;\n7654321 ")
	require.NoError(t, err)
	require.Equal(t, []string{"1581824", "1234567", "7654321"}, cids)
	cids, err = ParseReviewerCIDs("")
	require.NoError(t, err)
	require.Empty(t, cids)
	for _, invalid := range []string{"abc", "123x", "0123456", "12345678901", "-1"} {
		_, err = ParseReviewerCIDs("1581824," + invalid)
		require.Error(t, err, invalid)
	}
}

func TestAccessDurationLifetime(t *testing.T) {
	for _, valid := range []struct {
		duration AccessDuration
		want     time.Duration
	}{
		{AccessDuration{1, "hours"}, time.Hour},
		{AccessDuration{2160, "hours"}, 90 * 24 * time.Hour},
		{AccessDuration{1, "days"}, 24 * time.Hour},
		{AccessDuration{90, "days"}, 90 * 24 * time.Hour},
	} {
		got, err := valid.duration.Lifetime()
		require.NoError(t, err, valid.duration)
		require.Equal(t, valid.want, got, valid.duration)
	}
	for _, invalid := range []AccessDuration{
		{0, "hours"}, {-1, "days"}, {2161, "hours"}, {91, "days"}, {math.MaxInt64, "hours"}, {math.MaxInt64, "days"},
		{1, ""}, {1, "minutes"}, {1, "weeks"}, {1, "months"}, {1, "forever"}, {1, "Days"},
	} {
		_, err := invalid.Lifetime()
		require.Error(t, err, invalid)
	}
}

// expiresIn reads how long from now the stored grant lasts, by the database's clock.
func expiresIn(t *testing.T, pool *pgxpool.Pool) time.Duration {
	t.Helper()
	var seconds float64
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT extract(epoch FROM expires_at-now())::float8 FROM controller_recording_access
        WHERE owner_cid=$1 AND reviewer_cid=$2`, accessOwner, accessReviewer).Scan(&seconds))
	return time.Duration(seconds * float64(time.Second))
}

func TestPostgresAccessExpires(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	require.NoError(t, store.Append(ctx, accessOwner, recordingID, 0, validBatch()))
	settle(t, pool)
	listed := []string{accessReviewer}
	call := func(method, path, cid, body string) *httptest.ResponseRecorder {
		return accessRequest(t, store, listed, method, path, cid, body)
	}
	list := "/recordings?owner=" + accessOwner
	download := "/recordings/" + recordingID + "?owner=" + accessOwner
	live := "/recordings/" + recordingID + "/live?owner=" + accessOwner
	requestPath := "/recordings/access/requests/" + accessOwner
	grantPath := "/recordings/access/grants/" + accessReviewer
	overview := func(cid string) accessOverview {
		t.Helper()
		return decodeOverview(t, call("GET", "/recordings/access", cid, ""))
	}
	ask := func() int64 {
		t.Helper()
		require.JSONEq(t, `{"status":"pending","created":true}`, call("POST", requestPath, accessReviewer, "").Body.String())
		entry := overview(accessOwner).Incoming[0]
		require.Nil(t, entry.ExpiresAt, "a request has no end until it is approved")
		return entry.RequestedAt
	}
	approve := func(requested int64, duration string) *httptest.ResponseRecorder {
		return call("PUT", grantPath, accessOwner, fmt.Sprintf(`{"status":"approved","requestedAt":%d%s}`, requested, duration))
	}
	expire := func() {
		t.Helper()
		_, err := pool.Exec(ctx, `UPDATE controller_recording_access SET expires_at=now()`)
		require.NoError(t, err)
	}
	requireNoAccess := func() {
		t.Helper()
		require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
		expired := call("GET", download, accessReviewer, "")
		missing := call("GET", "/recordings/2f0c4b8e-6f7a-4c1d-9e2b-3a4b5c6d7e8f?owner="+accessOwner, accessReviewer, "")
		require.Equal(t, 404, expired.Code)
		require.Equal(t, missing.Body.String(), expired.Body.String(), "an expired reader cannot tell whether a recording exists")
		require.Equal(t, 404, call("GET", live, accessReviewer, "").Code)
	}

	requested := ask()
	for _, invalid := range []string{
		`{"value":0,"unit":"days"}`, `{"value":91,"unit":"days"}`, `{"value":2161,"unit":"hours"}`, `{"value":1,"unit":"weeks"}`,
		`{"value":1.5,"unit":"days"}`, `{"value":1}`, `{"unit":"days"}`, `{}`, `"1d"`,
	} {
		require.Equal(t, 400, approve(requested, `,"duration":`+invalid).Code, invalid)
	}
	require.Equal(t, 400, call("PUT", grantPath, accessOwner, fmt.Sprintf(`{"status":"declined","requestedAt":%d,"duration":{"value":1,"unit":"days"}}`, requested)).Code)
	require.Equal(t, AccessPending, overview(accessOwner).Incoming[0].Status, "a refused duration leaves the request waiting")

	require.Equal(t, 204, approve(requested, `,"duration":{"value":3,"unit":"hours"}`).Code)
	require.InDelta(t, 3*time.Hour, expiresIn(t, pool), float64(time.Minute))
	for _, path := range []string{list, download, live} {
		require.Equal(t, 200, call("GET", path, accessReviewer, "").Code, path)
	}
	// Both controllers see the same end.
	incoming, outgoing := overview(accessOwner).Incoming[0], overview(accessReviewer).Outgoing[0]
	require.NotNil(t, incoming.ExpiresAt)
	require.Equal(t, incoming.ExpiresAt, outgoing.ExpiresAt)
	require.False(t, outgoing.Expired)
	// Asking again never extends access that still stands.
	require.JSONEq(t, `{"status":"approved","created":false}`, call("POST", requestPath, accessReviewer, "").Body.String())
	require.InDelta(t, 3*time.Hour, expiresIn(t, pool), float64(time.Minute))

	expire()
	requireNoAccess()
	require.Empty(t, overview(accessOwner).Incoming)
	outgoing = overview(accessReviewer).Outgoing[0]
	require.Equal(t, AccessRevoked, outgoing.Status, "players from before time limits know this status")
	require.True(t, outgoing.Expired)
	require.NotNil(t, outgoing.ExpiresAt)

	// An owner's page from before it ran out can still revoke it: nothing is
	// left to end, and the reviewer still sees that it expired.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"revoked"}`).Code)
	require.Equal(t, outgoing, overview(accessReviewer).Outgoing[0])

	// Ask again after it ran out; the new approval has its own end.
	requested = ask()
	require.Equal(t, 204, approve(requested, `,"duration":{"value":90,"unit":"days"}`).Code)
	require.InDelta(t, 90*24*time.Hour, expiresIn(t, pool), float64(time.Minute))
	// Revoking ends it early.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"revoked"}`).Code)
	requireNoAccess()
	require.False(t, overview(accessReviewer).Outgoing[0].Expired)

	// A player opened before the release names no duration: one day.
	requested = ask()
	require.Equal(t, 204, approve(requested, "").Code)
	require.InDelta(t, 24*time.Hour, expiresIn(t, pool), float64(time.Minute))

	// A replica from before time limits writes no end: that gives no access.
	_, err := pool.Exec(ctx, `UPDATE controller_recording_access SET expires_at=NULL`)
	require.NoError(t, err)
	requireNoAccess()
	require.True(t, overview(accessReviewer).Outgoing[0].Expired)
	// Withdrawing access that already ended does not claim access was given up.
	require.JSONEq(t, `{"status":"revoked"}`, call("DELETE", requestPath, accessReviewer, "").Body.String())
}

func TestPostgresMigrationEndsExistingApprovals(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "0076-recording-access-expiry.sql"))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `ALTER TABLE controller_recording_access DROP COLUMN expires_at;
        INSERT INTO controller_recording_access(owner_cid,reviewer_cid,status) VALUES
        ('1111111','2222222','approved'),('1111111','3333333','pending'),('1111111','4444444','revoked')`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(migration))
	require.NoError(t, err)
	require.InDelta(t, 7*24*time.Hour, expiresIn(t, pool), float64(time.Minute))
	var others int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM controller_recording_access WHERE status<>'approved' AND expires_at IS NULL`).Scan(&others))
	require.Equal(t, 2, others)
	access, err := NewStore(pool).HasAccess(ctx, accessOwner, accessReviewer)
	require.NoError(t, err)
	require.True(t, access)
}

func TestAPIAccessNeedsAccessStore(t *testing.T) {
	store := &archiveStub{}
	require.Equal(t, 404, accessRequest(t, store, []string{accessReviewer}, "GET", "/recordings/access", accessReviewer, "").Code)
	require.Equal(t, 403, accessRequest(t, store, []string{accessReviewer}, "GET", "/recordings?owner="+accessOwner, accessReviewer, "").Code)
	require.Equal(t, 401, accessRequest(t, store, []string{accessReviewer}, "GET", "/recordings/access", "", "").Code)
	require.Zero(t, store.calls)
	// The caller's own CID as owner is the ordinary owner read.
	require.Equal(t, 200, accessRequest(t, store, nil, "GET", "/recordings?owner="+accessOwner, accessOwner, "").Code)
	require.Equal(t, accessOwner, store.owner)
}

func TestPostgresReviewerAccessLifecycle(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	require.NoError(t, store.Append(ctx, accessOwner, recordingID, 0, validBatch()))
	listed := []string{accessReviewer}
	call := func(method, path, cid, body string) *httptest.ResponseRecorder {
		return accessRequest(t, store, listed, method, path, cid, body)
	}
	list := "/recordings?owner=" + accessOwner
	download := "/recordings/" + recordingID + "?owner=" + accessOwner
	requestPath := "/recordings/access/requests/" + accessOwner
	grantPath := "/recordings/access/grants/" + accessReviewer
	// decide is the body the player sends: the decision and the request time
	// the owner saw, read the same way the overview reports it.
	decide := func(reviewer, status string) string {
		var requested int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT floor(extract(epoch FROM requested_at)*1000)::bigint FROM controller_recording_access
            WHERE owner_cid=$1 AND reviewer_cid=$2`, accessOwner, reviewer).Scan(&requested))
		return fmt.Sprintf(`{"status":%q,"requestedAt":%d}`, status, requested)
	}

	// No access yet: lists are refused, downloads look missing.
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", download, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", "/recordings/"+recordingID, accessReviewer, "").Code)
	// A malformed owner is a client error on lists and looks missing on downloads.
	require.Equal(t, 400, call("GET", "/recordings?owner=abc", accessReviewer, "").Code)
	require.Equal(t, 400, call("GET", "/recordings?owner=", accessReviewer, "").Code)
	require.Equal(t, 400, call("GET", "/recordings?owner="+accessOwner+"&owner="+accessOwner, accessReviewer, "").Code)
	noAccess := call("GET", download, accessReviewer, "")
	require.Equal(t, 404, call("GET", "/recordings/"+recordingID+"?owner=abc", accessReviewer, "").Code)

	// Only listed reviewers may ask, and never themselves.
	require.Equal(t, 403, call("POST", requestPath, accessOutsider, "").Code)
	require.Equal(t, 400, call("POST", "/recordings/access/requests/"+accessReviewer, accessReviewer, "").Code)
	require.Equal(t, 400, call("POST", "/recordings/access/requests/not-a-cid", accessReviewer, "").Code)
	response := call("POST", requestPath, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"status":"pending","created":true}`, response.Body.String())
	// Asking again changes nothing.
	require.JSONEq(t, `{"status":"pending","created":false}`, call("POST", requestPath, accessReviewer, "").Body.String())
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)

	overview := decodeOverview(t, call("GET", "/recordings/access", accessOwner, ""))
	require.True(t, overview.Enabled)
	require.False(t, overview.IsReviewer)
	require.Len(t, overview.Incoming, 1)
	require.Equal(t, accessReviewer, overview.Incoming[0].CID)
	require.Equal(t, AccessPending, overview.Incoming[0].Status)
	require.True(t, overview.Incoming[0].Active)
	require.Empty(t, overview.Outgoing)
	overview = decodeOverview(t, call("GET", "/recordings/access", accessReviewer, ""))
	require.True(t, overview.IsReviewer)
	require.Len(t, overview.Outgoing, 1)
	require.Equal(t, accessOwner, overview.Outgoing[0].CID)

	// Decide: only the owner of the request can, with a valid decision.
	require.Equal(t, 400, call("PUT", grantPath, accessOwner, `{"status":"granted"}`).Code)
	require.Equal(t, 400, call("PUT", grantPath, accessOwner, `{"status":"approved","extra":1}`).Code)
	require.Equal(t, 404, call("PUT", grantPath, accessOutsider, `{"status":"approved","requestedAt":1}`).Code)
	// Approving and declining need the request time the owner saw.
	require.Equal(t, 400, call("PUT", grantPath, accessOwner, `{"status":"approved"}`).Code)
	require.Equal(t, 400, call("PUT", grantPath, accessOwner, `{"status":"declined"}`).Code)
	require.Equal(t, 409, call("PUT", grantPath, accessOwner, `{"status":"revoked"}`).Code)

	// Decline, then the reviewer asks again.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, decide(accessReviewer, "declined")).Code)
	require.Empty(t, decodeOverview(t, call("GET", "/recordings/access", accessOwner, "")).Incoming)
	overview = decodeOverview(t, call("GET", "/recordings/access", accessReviewer, ""))
	require.Equal(t, AccessDeclined, overview.Outgoing[0].Status)
	require.NotNil(t, overview.Outgoing[0].DecidedAt)
	require.Equal(t, 409, call("PUT", grantPath, accessOwner, decide(accessReviewer, "approved")).Code)
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	// Asking again after a decline creates a new pending request.
	require.JSONEq(t, `{"status":"pending","created":true}`, call("POST", requestPath, accessReviewer, "").Body.String())
	overview = decodeOverview(t, call("GET", "/recordings/access", accessReviewer, ""))
	require.Equal(t, AccessPending, overview.Outgoing[0].Status)
	require.Nil(t, overview.Outgoing[0].DecidedAt)

	// Approved: the reviewer reads, but never writes or deletes.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, decide(accessReviewer, "approved")).Code)
	response = call("GET", list, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), recordingID)
	// The list names whose library it is, so the player can refuse a list
	// from a backend that ignored ?owner=.
	var shared struct {
		Owner string `json:"owner"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &shared))
	require.Equal(t, accessOwner, shared.Owner)
	response = call("GET", download, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"id":"`+recordingID+`"`)
	// With access, a missing recording looks exactly like having no access.
	missing := call("GET", "/recordings/2f0c4b8e-6f7a-4c1d-9e2b-3a4b5c6d7e8f?owner="+accessOwner, accessReviewer, "")
	require.Equal(t, noAccess.Code, missing.Code)
	require.Equal(t, noAccess.Body.String(), missing.Body.String())
	require.Equal(t, 404, call("GET", "/recordings/"+recordingID, accessReviewer, "").Code, "without owner the reviewer reads their own archive")
	require.Equal(t, 403, call("DELETE", "/recordings/"+recordingID+"?owner="+accessOwner, accessReviewer, "").Code)
	require.Equal(t, 200, call("GET", download, accessOwner, "").Code, "the owner's recording survives the reviewer's delete")
	require.JSONEq(t, `{"status":"approved","created":false}`, call("POST", requestPath, accessReviewer, "").Body.String())
	// Another listed reviewer gets nothing from this grant.
	listed = []string{accessReviewer, accessOutsider}
	require.Equal(t, 403, call("GET", list, accessOutsider, "").Code)

	// A backend running without the reviewer in its list (after the restart
	// that applies the change) refuses them; the grant stays visible to the
	// owner, marked inactive, so it can still be revoked.
	listed = []string{accessOutsider}
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", download, accessReviewer, "").Code)
	require.Equal(t, 403, call("POST", requestPath, accessReviewer, "").Code)
	overview = decodeOverview(t, call("GET", "/recordings/access", accessOwner, ""))
	require.Len(t, overview.Incoming, 1)
	require.Equal(t, AccessApproved, overview.Incoming[0].Status)
	require.False(t, overview.Incoming[0].Active)
	require.False(t, decodeOverview(t, call("GET", "/recordings/access", accessReviewer, "")).IsReviewer)

	// Listed again, then revoked by the owner. Revoking also works while the
	// reviewer is unlisted, so check that on a second reviewer's grant.
	listed = []string{accessReviewer, accessOutsider}
	require.Equal(t, 200, call("POST", "/recordings/access/requests/"+accessOwner, accessOutsider, "").Code)
	require.Equal(t, 204, call("PUT", "/recordings/access/grants/"+accessOutsider, accessOwner, decide(accessOutsider, "approved")).Code)
	listed = []string{accessReviewer}
	require.Equal(t, 204, call("PUT", "/recordings/access/grants/"+accessOutsider, accessOwner, `{"status":"revoked"}`).Code)
	require.Equal(t, 200, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"revoked"}`).Code)
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", download, accessReviewer, "").Code)
	require.JSONEq(t, `{"status":"pending","created":true}`, call("POST", requestPath, accessReviewer, "").Body.String())

	// A pending request from a reviewer who is no longer listed is hidden
	// from the owner and cannot be approved.
	// With nobody listed the feature is off.
	listed = nil
	overview = decodeOverview(t, call("GET", "/recordings/access", accessOwner, ""))
	require.False(t, overview.Enabled)
	require.Empty(t, overview.Incoming)
	require.Equal(t, 409, call("PUT", grantPath, accessOwner, decide(accessReviewer, "approved")).Code)
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, decide(accessReviewer, "declined")).Code)

	// The reviewer can always withdraw, even when no longer listed.
	// Withdrawing reports what was removed: here the declined request.
	response = call("DELETE", requestPath, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"status":"declined"}`, response.Body.String())
	require.Equal(t, 404, call("DELETE", requestPath, accessReviewer, "").Code)
	require.Equal(t, 404, call("DELETE", "/recordings/access/requests/not-a-cid", accessReviewer, "").Code)
	require.Empty(t, decodeOverview(t, call("GET", "/recordings/access", accessReviewer, "")).Outgoing)

	// A request the owner approved before the reviewer withdrew reports
	// approved, so the reviewer learns they gave up access.
	listed = []string{accessReviewer}
	require.Equal(t, 200, call("POST", requestPath, accessReviewer, "").Code)
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, decide(accessReviewer, "approved")).Code)
	response = call("DELETE", requestPath, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"status":"approved"}`, response.Body.String())
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
}

func TestPostgresReviewerFollowsLive(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	require.NoError(t, store.Append(ctx, accessOwner, recordingID, 0, validBatch()))
	settle(t, pool)
	listed := []string{accessReviewer}
	call := func(path, cid string) *httptest.ResponseRecorder {
		return accessRequest(t, store, listed, "GET", path, cid, "")
	}
	live := "/recordings/" + recordingID + "/live?owner=" + accessOwner
	missing := "/recordings/2f0c4b8e-6f7a-4c1d-9e2b-3a4b5c6d7e8f/live?owner=" + accessOwner

	// Without access a live read looks exactly like a missing recording,
	// whatever the cursor, so /live cannot tell whether a recording exists.
	noAccess := call(live, accessReviewer)
	require.Equal(t, 404, noAccess.Code)
	for _, path := range []string{missing, live + "&cursor=nonsense", live + "&cursor=%zz", live + "&cursor=a&cursor=b", "/recordings/" + recordingID + "/live?owner=abc"} {
		response := call(path, accessReviewer)
		require.Equal(t, noAccess.Code, response.Code, path)
		require.Equal(t, noAccess.Body.String(), response.Body.String(), path)
	}
	require.Equal(t, 404, call(live, accessOutsider).Code)

	require.Equal(t, 200, accessRequest(t, store, listed, "POST", "/recordings/access/requests/"+accessOwner, accessReviewer, "").Code)
	require.Equal(t, 404, call(live, accessReviewer).Code, "a pending request grants nothing")
	var requested int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT floor(extract(epoch FROM requested_at)*1000)::bigint FROM controller_recording_access
        WHERE owner_cid=$1 AND reviewer_cid=$2`, accessOwner, accessReviewer).Scan(&requested))
	grant := "/recordings/access/grants/" + accessReviewer
	require.Equal(t, 204, accessRequest(t, store, listed, "PUT", grant, accessOwner, fmt.Sprintf(`{"status":"approved","requestedAt":%d}`, requested)).Code)

	// Approved: the reviewer follows the owner's recording page by page.
	response := call(live, accessReviewer)
	require.Equal(t, 200, response.Code, response.Body.String())
	var page LivePage
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Equal(t, recordingID, page.ID)
	require.Equal(t, "recording", page.Status)
	require.Len(t, page.Events, 1)
	response = call(live+"&cursor="+page.Cursor, accessReviewer)
	require.Equal(t, 200, response.Code, response.Body.String())
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Empty(t, page.Events)

	// The reviewer reads the owner's activity journal, and pending follows the
	// owner's rows only. An older transaction holds the snapshot back so
	// committed rows are seen but not yet returned.
	poll := func() []string {
		t.Helper()
		response := call(live+"&cursor="+page.Cursor, accessReviewer)
		require.Equal(t, 200, response.Code, response.Body.String())
		page = LivePage{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		return labels(page.Events)
	}
	activity := func(owner, label string) {
		t.Helper()
		data := fmt.Sprintf(`{"type":"strip_update","description":"strip update","sessionId":1,"state":{"callsign":%q}}`, label)
		_, err := pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES($1,'EKCH_A_APP',$2,$3)`,
			owner, page.StartedAt+500, data)
		require.NoError(t, err)
	}
	blocker, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer blocker.Rollback(ctx)
	_, err = blocker.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES('7654321','EKDK_CTR',$1,'{}')`, page.StartedAt)
	require.NoError(t, err)
	activity(accessOutsider, "OTHER")
	require.Empty(t, poll())
	require.False(t, page.Pending, "another controller's activity is not the owner's")
	activity(accessOwner, "OWNER")
	require.Empty(t, poll())
	require.True(t, page.Pending, "the owner's held-back activity is pending")
	require.NoError(t, blocker.Rollback(ctx))
	settle(t, pool)
	require.Equal(t, []string{"OWNER"}, poll())
	require.False(t, page.Pending)

	// Every shared read is audited, whatever cursor it carries: a crafted
	// cursor that starts from the beginning is logged like an empty one.
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	mux := http.NewServeMux()
	NewAPI(cidAuth{}, store, listed...).RegisterRoutes(mux)
	serve := func(cursor string) {
		t.Helper()
		req := httptest.NewRequest("GET", live+"&cursor="+cursor, nil)
		req.Header.Set("Authorization", "Bearer cid-"+accessReviewer)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, req)
		require.Equal(t, 200, response.Code, response.Body.String())
	}
	serve(fmt.Sprintf("2.p.0.%d.0", page.StartedAt-1))
	serve(page.Cursor)
	type record struct {
		Level, Msg, Reviewer, Owner, Recording, Cursor string
	}
	var audited []record
	for _, line := range bytes.Split(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var entry record
		require.NoError(t, json.Unmarshal(line, &entry), string(line))
		if entry.Msg == "Reviewer followed recording" {
			audited = append(audited, entry)
		}
	}
	require.Equal(t, []record{
		{Level: "INFO", Msg: "Reviewer followed recording", Reviewer: accessReviewer, Owner: accessOwner, Recording: recordingID, Cursor: fmt.Sprintf("2.p.0.%d.0", page.StartedAt-1)},
		{Level: "DEBUG", Msg: "Reviewer followed recording", Reviewer: accessReviewer, Owner: accessOwner, Recording: recordingID, Cursor: page.Cursor},
	}, audited, "the first read of a recording is logged at info, later polls at debug")

	// With access, a missing recording still looks like having none.
	response = call(missing, accessReviewer)
	require.Equal(t, noAccess.Code, response.Code)
	require.Equal(t, noAccess.Body.String(), response.Body.String())
	require.Equal(t, 404, call("/recordings/"+recordingID+"/live", accessReviewer).Code, "without owner the reviewer reads their own archive")
	require.Equal(t, 200, call(live, accessOwner).Code, "the owner naming themselves reads as usual")

	// Delisted (after the restart that applies it): the next poll is refused.
	listed = []string{accessOutsider}
	require.Equal(t, 404, call(live+"&cursor="+page.Cursor, accessReviewer).Code)
	// Listed again, then revoked by the owner.
	listed = []string{accessReviewer}
	require.Equal(t, 200, call(live+"&cursor="+page.Cursor, accessReviewer).Code)
	require.Equal(t, 204, accessRequest(t, store, listed, "PUT", grant, accessOwner, `{"status":"revoked"}`).Code)
	require.Equal(t, 404, call(live+"&cursor="+page.Cursor, accessReviewer).Code)
}

func TestPostgresDecisionNeedsTheRequestTheOwnerSaw(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	listed := []string{accessReviewer}
	call := func(method, path, cid, body string) *httptest.ResponseRecorder {
		return accessRequest(t, store, listed, method, path, cid, body)
	}
	requestPath := "/recordings/access/requests/" + accessOwner
	grantPath := "/recordings/access/grants/" + accessReviewer
	require.Equal(t, 200, call("POST", requestPath, accessReviewer, "").Code)
	seen := decodeOverview(t, call("GET", "/recordings/access", accessOwner, "")).Incoming[0].RequestedAt

	// The reviewer withdraws and asks again after the owner loaded the list.
	time.Sleep(5 * time.Millisecond)
	require.Equal(t, 200, call("DELETE", requestPath, accessReviewer, "").Code)
	require.Equal(t, 200, call("POST", requestPath, accessReviewer, "").Code)
	newer := decodeOverview(t, call("GET", "/recordings/access", accessOwner, "")).Incoming[0].RequestedAt
	require.Greater(t, newer, seen)

	// A decision made on the old view is refused and changes nothing.
	for _, status := range []string{"approved", "declined"} {
		response := call("PUT", grantPath, accessOwner, fmt.Sprintf(`{"status":%q,"requestedAt":%d}`, status, seen))
		require.Equal(t, 409, response.Code)
		require.Contains(t, response.Body.String(), "access request changed")
	}
	overview := decodeOverview(t, call("GET", "/recordings/access", accessOwner, ""))
	require.Equal(t, AccessPending, overview.Incoming[0].Status)
	require.Nil(t, overview.Incoming[0].DecidedAt)

	// Deciding on what the owner now sees works.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, fmt.Sprintf(`{"status":"approved","requestedAt":%d}`, newer)).Code)
	// A request already decided is a state conflict, not a changed request.
	response := call("PUT", grantPath, accessOwner, fmt.Sprintf(`{"status":"declined","requestedAt":%d}`, newer))
	require.Equal(t, 409, response.Code)
	require.NotContains(t, response.Body.String(), "access request changed")
	// Revoking acts on the approved grant and ignores any time sent with it.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, fmt.Sprintf(`{"status":"revoked","requestedAt":%d}`, seen)).Code)
}

func TestPostgresConcurrentAccessRequests(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	// A double click or two tabs: every concurrent request must report the
	// stored status, and exactly one of them creates it.
	for round := 0; round < 5; round++ {
		owner := "44444" + string(rune('0'+round))
		const requests = 8
		var wg sync.WaitGroup
		var mu sync.Mutex
		changed := 0
		start := make(chan struct{})
		errs := make(chan error, requests)
		for i := 0; i < requests; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				status, created, err := store.RequestAccess(context.Background(), owner, accessReviewer)
				if err == nil && status != AccessPending {
					err = errors.New("unexpected status " + status)
				}
				if created {
					mu.Lock()
					changed++
					mu.Unlock()
				}
				errs <- err
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		require.Equal(t, 1, changed)
	}
}

func TestAPIWritesRefuseAnotherOwner(t *testing.T) {
	store := &archiveStub{}
	reviewers := []string{accessReviewer}
	other := "?owner=" + accessOwner
	require.Equal(t, 403, accessRequest(t, store, reviewers, "DELETE", "/recordings/"+recordingID+other, accessReviewer, "").Code)
	require.Equal(t, 403, accessRequest(t, store, reviewers, "PUT", "/recordings/"+recordingID+"/batches/0"+other, accessReviewer, "{}").Code)
	require.Equal(t, 403, accessRequest(t, store, reviewers, "POST", "/recordings/imports/"+recordingID+other, accessReviewer, "{}").Code)
	require.Zero(t, store.calls)
	// Naming yourself is the ordinary write.
	raw, err := json.Marshal(validBatch())
	require.NoError(t, err)
	response := accessRequest(t, store, reviewers, "PUT", "/recordings/"+recordingID+"/batches/0?owner="+accessReviewer, accessReviewer, string(raw))
	require.Equal(t, 204, response.Code, response.Body.String())
	require.Equal(t, accessReviewer, store.owner)
}

func TestAPIOwnCIDBypassesCIDFormat(t *testing.T) {
	store := &archiveStub{}
	// Test-mode accounts are not VATSIM CIDs; naming yourself still reads your own archive.
	require.Equal(t, 200, accessRequest(t, store, nil, "GET", "/recordings?owner=test-cid", "test-cid", "").Code)
	require.Equal(t, "test-cid", store.owner)
}
