package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"FlightStrips/internal/shared"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

	// No access yet: lists are refused, downloads look missing.
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", download, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", "/recordings/"+recordingID, accessReviewer, "").Code)
	require.Equal(t, 403, call("GET", "/recordings?owner=abc", accessReviewer, "").Code)

	// Only listed reviewers may ask, and never themselves.
	require.Equal(t, 403, call("POST", requestPath, accessOutsider, "").Code)
	require.Equal(t, 400, call("POST", "/recordings/access/requests/"+accessReviewer, accessReviewer, "").Code)
	require.Equal(t, 400, call("POST", "/recordings/access/requests/not-a-cid", accessReviewer, "").Code)
	response := call("POST", requestPath, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"status":"pending"}`, response.Body.String())
	// Asking again changes nothing.
	require.JSONEq(t, `{"status":"pending"}`, call("POST", requestPath, accessReviewer, "").Body.String())
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)

	overview := decodeOverview(t, call("GET", "/recordings/access", accessOwner, ""))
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
	require.Equal(t, 404, call("PUT", grantPath, accessOutsider, `{"status":"approved"}`).Code)
	require.Equal(t, 409, call("PUT", grantPath, accessOwner, `{"status":"revoked"}`).Code)

	// Decline, then the reviewer asks again.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"declined"}`).Code)
	require.Empty(t, decodeOverview(t, call("GET", "/recordings/access", accessOwner, "")).Incoming)
	overview = decodeOverview(t, call("GET", "/recordings/access", accessReviewer, ""))
	require.Equal(t, AccessDeclined, overview.Outgoing[0].Status)
	require.NotNil(t, overview.Outgoing[0].DecidedAt)
	require.Equal(t, 409, call("PUT", grantPath, accessOwner, `{"status":"approved"}`).Code)
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.JSONEq(t, `{"status":"pending"}`, call("POST", requestPath, accessReviewer, "").Body.String())
	overview = decodeOverview(t, call("GET", "/recordings/access", accessReviewer, ""))
	require.Equal(t, AccessPending, overview.Outgoing[0].Status)
	require.Nil(t, overview.Outgoing[0].DecidedAt)

	// Approved: the reviewer reads, but never writes or deletes.
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"approved"}`).Code)
	response = call("GET", list, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), recordingID)
	response = call("GET", download, accessReviewer, "")
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"id":"`+recordingID+`"`)
	require.Equal(t, 404, call("GET", "/recordings/"+recordingID, accessReviewer, "").Code, "without owner the reviewer reads their own archive")
	require.Equal(t, 404, call("DELETE", "/recordings/"+recordingID+"?owner="+accessOwner, accessReviewer, "").Code)
	require.Equal(t, 200, call("GET", download, accessOwner, "").Code, "the owner's recording survives the reviewer's delete")
	require.JSONEq(t, `{"status":"approved"}`, call("POST", requestPath, accessReviewer, "").Body.String())
	// Another listed reviewer gets nothing from this grant.
	listed = []string{accessReviewer, accessOutsider}
	require.Equal(t, 403, call("GET", list, accessOutsider, "").Code)

	// Removing the reviewer from the list ends access at once; the grant stays
	// visible to the owner, marked inactive, so it can still be revoked.
	listed = []string{accessOutsider}
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", download, accessReviewer, "").Code)
	require.Equal(t, 403, call("POST", requestPath, accessReviewer, "").Code)
	overview = decodeOverview(t, call("GET", "/recordings/access", accessOwner, ""))
	require.Len(t, overview.Incoming, 1)
	require.Equal(t, AccessApproved, overview.Incoming[0].Status)
	require.False(t, overview.Incoming[0].Active)
	require.False(t, decodeOverview(t, call("GET", "/recordings/access", accessReviewer, "")).IsReviewer)

	// Listed again, then revoked by the owner.
	listed = []string{accessReviewer}
	require.Equal(t, 200, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"revoked"}`).Code)
	require.Equal(t, 403, call("GET", list, accessReviewer, "").Code)
	require.Equal(t, 404, call("GET", download, accessReviewer, "").Code)
	require.JSONEq(t, `{"status":"pending"}`, call("POST", requestPath, accessReviewer, "").Body.String())

	// A pending request from a reviewer who is no longer listed is hidden
	// from the owner and cannot be approved.
	listed = nil
	require.Empty(t, decodeOverview(t, call("GET", "/recordings/access", accessOwner, "")).Incoming)
	require.Equal(t, 409, call("PUT", grantPath, accessOwner, `{"status":"approved"}`).Code)
	require.Equal(t, 204, call("PUT", grantPath, accessOwner, `{"status":"declined"}`).Code)

	// The reviewer can always withdraw, even when no longer listed.
	require.Equal(t, 204, call("DELETE", requestPath, accessReviewer, "").Code)
	require.Equal(t, 404, call("DELETE", requestPath, accessReviewer, "").Code)
	require.Empty(t, decodeOverview(t, call("GET", "/recordings/access", accessReviewer, "")).Outgoing)
}
