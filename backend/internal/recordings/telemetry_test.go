package recordings

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlaybackTelemetryAcceptsOnlyBoundedAuthenticatedReports(t *testing.T) {
	const origin = "https://playback.flightstrips.dk"
	const opened = `{"event":"opened","source":"plugin","durationMs":1520}`
	store := &archiveStub{}
	mux := http.NewServeMux()
	NewAPI(authStub{}, store).RegisterRoutes(mux)

	for _, test := range []struct {
		name, origin, token, body string
		status                    int
	}{
		{"opened", origin, "owner-token", opened, http.StatusNoContent},
		{"failed", origin, "owner-token", `{"event":"open_failed","source":"unknown"}`, http.StatusNoContent},
		{"started", origin, "owner-token", `{"event":"started","source":"upload"}`, http.StatusNoContent},
		{"no token", origin, "", opened, http.StatusUnauthorized},
		{"wrong origin", "https://esplayback.flightstrips.dk", "owner-token", opened, http.StatusForbidden},
		{"unknown event", origin, "owner-token", `{"event":"custom","source":"plugin"}`, http.StatusBadRequest},
		{"unknown source", origin, "owner-token", `{"event":"started","source":"EKCH_TWR"}`, http.StatusBadRequest},
		{"unexpected field", origin, "owner-token", `{"event":"started","source":"plugin","recordingId":"1"}`, http.StatusBadRequest},
		{"missing time", origin, "owner-token", `{"event":"opened","source":"plugin"}`, http.StatusBadRequest},
		{"invalid time", origin, "owner-token", `{"event":"opened","source":"plugin","durationMs":-1}`, http.StatusBadRequest},
		{"excessive time", origin, "owner-token", `{"event":"opened","source":"plugin","durationMs":3600001}`, http.StatusBadRequest},
		{"unexpected time", origin, "owner-token", `{"event":"started","source":"plugin","durationMs":0}`, http.StatusBadRequest},
		{"oversized body", origin, "owner-token", opened + strings.Repeat(" ", 256), http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/recordings/telemetry", strings.NewReader(test.body))
			req.Header.Set("Origin", test.origin)
			if test.token != "" {
				req.Header.Set("Authorization", "Bearer "+test.token)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			require.Equal(t, test.status, rec.Code, rec.Body.String())
		})
	}
	require.Zero(t, store.calls)
}
