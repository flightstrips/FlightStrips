package recordings

import (
	"FlightStrips/internal/shared"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const recordingID = "26eddd0a-bf34-4f82-a89f-a21fbe55f1fb"

type authStub struct{}

func (authStub) Validate(token string) (shared.AuthenticatedUser, error) {
	if token != "owner-token" {
		return shared.AuthenticatedUser{}, errors.New("bad token")
	}
	return shared.NewAuthenticatedUser("1234567", 5, nil), nil
}

type archiveStub struct {
	owner       string
	batch       Batch
	sequence    int64
	calls       int
	upload      Import
	importError error
	cursor      string
}

func (s *archiveStub) Import(_ context.Context, owner, id string, upload Import) error {
	s.owner = owner
	s.calls++
	s.upload = upload
	return s.importError
}

func (s *archiveStub) List(_ context.Context, owner string) ([]Summary, error) {
	s.owner = owner
	s.calls++
	return nil, nil
}
func (s *archiveStub) Download(_ context.Context, owner, id string) (Download, error) {
	s.owner = owner
	s.calls++
	return Download{}, pgx.ErrNoRows
}
func (s *archiveStub) Delete(_ context.Context, owner, id string) error {
	s.owner = owner
	s.calls++
	return pgx.ErrNoRows
}
func (s *archiveStub) Live(_ context.Context, owner, id, cursor string) (LivePage, error) {
	s.owner = owner
	s.calls++
	s.cursor = cursor
	return LivePage{}, pgx.ErrNoRows
}
func (s *archiveStub) Append(_ context.Context, owner, id string, sequence int64, b Batch) error {
	s.owner = owner
	s.calls++
	s.batch = b
	s.sequence = sequence
	return nil
}
func request(t *testing.T, store Archive, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewAPI(authStub{}, store).RegisterRoutes(mux)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	return response
}
func TestAPIAuthenticationAndOwnerIsolation(t *testing.T) {
	store := &archiveStub{}
	for _, token := range []string{"", "invalid", "submitted-cid"} {
		response := request(t, store, "GET", "/recordings", token, "")
		require.Equal(t, 401, response.Code)
		require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	}
	require.Zero(t, store.calls)
	response := request(t, store, "GET", "/recordings?cid=9999999", "owner-token", "")
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"recordings":[],"owner":"1234567"}`, response.Body.String())
	require.Equal(t, "1234567", store.owner)
	response = request(t, store, "GET", "/recordings/"+recordingID, "owner-token", "")
	require.Equal(t, 404, response.Code)
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
}
func validBatch() Batch {
	now := time.Now().UnixMilli() - 1000
	return Batch{StartedAt: now, CapturedThrough: now + 1000, ControllerCallsign: "EKCH_A_APP", Scope: "LIVE", Events: []Event{
		{Time: now + 50, Type: "position", Callsign: "SAS123", Data: json.RawMessage(`{"lat":55.6,"lon":12.6,"altitude":5000,"pressureAltitude":5100,"speed":230,"heading":180}`)},
	}}
}
func TestControllerAssignments(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`"clearedAltitude":12000`, `"clearedAltitude":12000`},
		{`"assignedHeading":360`, `"assignedHeading":360`},
		{`"assignedHeading":0,"directTo":" tudlo "`, `"assignedHeading":0,"directTo":"TUDLO"`},
		{`"assignedHeading":0,"directTo":""`, `"assignedHeading":0`},
		{`"assignedHeading":361,"directTo":"not a fix","clearedAltitude":0`, `"clearedAltitude":0`},
	} {
		b := validBatch()
		b.Events[0].Type = "activity"
		b.Events[0].Data = json.RawMessage(`{"type":"controller_data",` + tc.input + `}`)
		require.NoError(t, b.validate(time.Now()))
		require.JSONEq(t, `{"type":"controller_data","description":"SAS123 controller_data",`+tc.want+`}`, string(b.Events[0].Data))
	}
}

func TestAPIBatchClosedSchema(t *testing.T) {
	store := &archiveStub{}
	batch := validBatch()
	raw, err := json.Marshal(batch)
	require.NoError(t, err)
	response := request(t, store, "PUT", "/recordings/"+recordingID+"/batches/0", "owner-token", string(raw))
	require.Equal(t, 204, response.Code, response.Body.String())
	require.Equal(t, "1234567", store.owner)
	require.Equal(t, "SAS123", store.batch.Events[0].Callsign)
	for _, change := range []func(map[string]any){
		func(b map[string]any) { b["cid"] = "9999999" },
		func(b map[string]any) { b["scope"] = "SWEATBOX" },
		func(b map[string]any) { b["events"].([]any)[0].(map[string]any)["callsign"] = "" },
		func(b map[string]any) {
			b["events"].([]any)[0].(map[string]any)["data"].(map[string]any)["token"] = "secret"
		},
		func(b map[string]any) { b["events"].([]any)[0].(map[string]any)["data"].(map[string]any)["lat"] = nil },
		func(b map[string]any) { b["events"].([]any)[0].(map[string]any)["type"] = "private_message" },
		func(b map[string]any) { b["interrupted"] = true },
	} {
		var object map[string]any
		require.NoError(t, json.Unmarshal(raw, &object))
		change(object)
		bad, _ := json.Marshal(object)
		response = request(t, store, "PUT", "/recordings/"+recordingID+"/batches/0", "owner-token", string(bad))
		require.Equal(t, 400, response.Code, string(bad))
	}
	require.Equal(t, 1, store.calls)
	response = request(t, store, "PUT", "/recordings/"+recordingID+"/batches/0", "owner-token", string(raw)+` {}`)
	require.Equal(t, 400, response.Code)
}
