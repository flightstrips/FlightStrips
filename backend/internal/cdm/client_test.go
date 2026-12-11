package cdm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAirportMasterByICAO_UsesSharedBaseURLCache(t *testing.T) {
	var airportCalls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/airport", r.URL.Path)
		airportCalls.Add(1)
		require.NoError(t, json.NewEncoder(w).Encode([]AirportMaster{
			{ICAO: "EKCH", Position: "EKCH_SP_GND"},
		}))
	}))
	defer server.Close()

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
		WithAirportMasterCacheTTL(time.Minute),
	)

	ctx := context.Background()

	first, err := client.AirportMasterByICAO(ctx, "EKCH")
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, "EKCH_SP_GND", first.Position)

	second, err := client.AirportMasterByICAO(ctx, "ekch")
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, "EKCH_SP_GND", second.Position)

	assert.Equal(t, int32(1), airportCalls.Load(), "expected /airport to be fetched once due to cache")
}

func TestIFPSSetTobt_UsesDpiEndpoint(t *testing.T) {
	var captured url.Values

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/ifps/dpi", r.URL.Path)
		captured = r.URL.Query()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("true"))
	}))
	defer server.Close()

	client := NewClient(
		WithAPIKey("test-key"),
		WithBaseURL(server.URL),
	)

	err := client.IFPSSetTobt(context.Background(), "EIN123", "1030", 12)
	require.NoError(t, err)
	require.NotNil(t, captured)
	assert.Equal(t, "EIN123", captured.Get("callsign"))
	assert.Equal(t, "OBT/1030/12", captured.Get("value"))
}

func TestIFPSSetCdmData_UsesPluginQueryShape(t *testing.T) {
	var captured url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/ifps/setCdmData", r.URL.Path)
		assert.Equal(t, "test-key", r.Header.Get("x-api-key"))
		captured = r.URL.Query()
		_, _ = w.Write([]byte("true"))
	}))
	defer server.Close()

	client := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	require.NoError(t, client.IFPSSetCdmData(context.Background(), SetCdmDataParams{
		Callsign: "EIN123", Tobt: "103000", Tsat: "103500", Ttot: "104500",
		Asrt: "1028", DepInfo: "22R/MIKLA1A",
	}))
	assert.Equal(t, url.Values{
		"callsign": {"EIN123"}, "tobt": {"103000"}, "tsat": {"103500"},
		"ttot": {"104500"}, "ctot": {""}, "reason": {""},
		"asrt": {"1028"}, "depInfo": {"22R/MIKLA1A"},
	}, captured)
}

func TestIFPSDpi_RejectsNegativeAcknowledgment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("false"))
	}))
	defer server.Close()

	client := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	require.ErrorIs(t, client.IFPSDpi(context.Background(), "EIN123", "REA/1"), errViffUpdatePending)
	require.ErrorIs(t, client.IFPSSetCdmData(context.Background(), SetCdmDataParams{Callsign: "EIN123"}), errViffUpdatePending)
}

func TestRequireViffConfirmationOnlyTreatsFalseAsPending(t *testing.T) {
	for _, response := range []string{"false", " false\n"} {
		require.ErrorIs(t, requireViffConfirmation([]byte(response)), errViffUpdatePending)
	}
	for _, response := range []string{"true", "", " \n"} {
		require.NoError(t, requireViffConfirmation([]byte(response)))
	}
	err := requireViffConfirmation([]byte("invalid request"))
	require.Error(t, err)
	require.NotErrorIs(t, err, errViffUpdatePending)
}

func TestClearMasterAirport_UsesRemoveMasterEndpoint(t *testing.T) {
	var captured url.Values

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/airport/removeMaster", r.URL.Path)
		captured = r.URL.Query()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient(WithAPIKey("test-key"), WithBaseURL(server.URL))
	require.NoError(t, client.ClearMasterAirport(context.Background(), "EKCH", DefaultMasterPosition))
	require.NotNil(t, captured)
	assert.Equal(t, "EKCH", captured.Get("airport"))
	assert.Equal(t, DefaultMasterPosition, captured.Get("position"))
}
