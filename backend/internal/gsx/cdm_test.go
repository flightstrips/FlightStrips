package gsx

import (
	"FlightStrips/internal/models"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const noTimes = `{"tobt":null,"tsat":null,"ctot":null}`

func departureWithTimes(tobt, tsat, ctot *string) *models.Strip {
	return &models.Strip{
		Callsign: "SAS1402", Origin: "EKCH", Destination: "ESSA",
		CdmData: &models.CdmData{Tobt: tobt, Tsat: tsat, Ctot: ctot},
	}
}

func oneStrip(strip *models.Strip) *stripFake {
	return &stripFake{strips: map[int32]map[string]*models.Strip{1: {strip.Callsign: strip}}}
}

func TestHandleCdm(t *testing.T) {
	arrival := departureWithTimes(ptr("1015"), ptr("1020"), nil)
	arrival.Origin, arrival.Destination = "ESSA", "EKCH"
	noData := departureWithTimes(nil, nil, nil)
	noData.CdmData = nil
	parked := departureWithTimes(ptr("1015"), nil, nil)
	parked.Stand, parked.ReleasePoint = ptr("A12"), ptr("Z2")

	tests := map[string]struct {
		strip *models.Strip
		want  string
	}{
		"all times, without a stand":     {departureWithTimes(ptr("101500"), ptr("1020"), ptr("110000")), `{"tobt":"1015","tsat":"1020","ctot":"1100"}`},
		"missing times are null":         {departureWithTimes(ptr("1015"), ptr(""), nil), `{"tobt":"1015","tsat":null,"ctot":null}`},
		"with a stand and release point": {parked, `{"tobt":"1015","tsat":null,"ctot":null}`},
		"malformed times are null":       {departureWithTimes(ptr("10:15"), ptr("99"), ptr("ASAP")), noTimes},
		"impossible times are null":      {departureWithTimes(ptr("2460"), ptr("9999"), ptr("101575")), noTimes},
		"no CDM data":                    {noData, noTimes},
		"arrival":                        {arrival, noTimes},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			recorder := get(t, newAPI(liveEKCH(), oneStrip(test.strip)), "/gsx/cdm?callsign=sas1402&icao=ekch", nil)
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d", recorder.Code)
			}
			if got := strings.TrimSpace(recorder.Body.String()); got != test.want {
				t.Fatalf("expected %s, got %s", test.want, got)
			}
		})
	}
}

func TestHandleCdmUnknownCallsignMatchesDepartureWithoutTimes(t *testing.T) {
	api := newAPI(liveEKCH(), oneStrip(departureWithTimes(nil, nil, nil)))
	known := get(t, api, "/gsx/cdm?callsign=SAS1402&icao=EKCH", nil)
	unknown := get(t, api, "/gsx/cdm?callsign=NOPE123&icao=EKCH", nil)

	if known.Code != unknown.Code || known.Body.String() != unknown.Body.String() || known.Header().Get("ETag") != unknown.Header().Get("ETag") {
		t.Fatalf("answers differ: %d %q and %d %q", known.Code, known.Body, unknown.Code, unknown.Body)
	}
}

// A regional strip can hold a TOBT and TSAT nobody is controlling to. Publishing
// them would stop a profile from falling back to vIFF.
func TestHandleCdmPublishesOnlyWhereFlightStripsIsCdmMaster(t *testing.T) {
	strips := oneStrip(departureWithTimes(ptr("1015"), ptr("1020"), ptr("1100")))
	for name, master := range map[string]func(string) bool{
		"not the master": func(string) bool { return false },
		"CDM disabled":   nil,
	} {
		api := NewWebAPI(liveEKCH(), strips, nil, true, master)
		if got := strings.TrimSpace(get(t, api, "/gsx/cdm?callsign=SAS1402&icao=EKCH", nil).Body.String()); got != noTimes {
			t.Errorf("%s: expected no times, got %s", name, got)
		}
	}
}

func TestHandleCdmRejectsNonGET(t *testing.T) {
	mux := http.NewServeMux()
	newAPI(liveEKCH(), &stripFake{}).RegisterRoutes(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/gsx/cdm?callsign=SAS1402", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", recorder.Code)
	}
}

func TestHandleCdmIgnoresNonLiveSessions(t *testing.T) {
	sessions := &sessionFake{sessions: []*models.Session{{ID: 1, Name: "Sweatbox", Airport: "EKCH"}}}
	api := newAPI(sessions, oneStrip(departureWithTimes(ptr("1015"), nil, nil)))

	for _, target := range []string{"/gsx/cdm?callsign=SAS1402&icao=EKCH", "/gsx/cdm?callsign=SAS1402"} {
		if got := strings.TrimSpace(get(t, api, target, nil).Body.String()); got != noTimes {
			t.Fatalf("%s: sweatbox times must not reach a pilot, got %s", target, got)
		}
	}
}

// Without icao, the callsign can have a strip at both ends of its flight. Only
// the airport it departs from holds its times.
func TestHandleCdmWithoutIcaoUsesTheDepartureAirport(t *testing.T) {
	sessions := &sessionFake{sessions: []*models.Session{
		{ID: 1, Name: "LIVE", Airport: "EKBI"},
		{ID: 2, Name: "LIVE", Airport: "EKCH"},
	}}
	atDestination := departureWithTimes(ptr("0900"), nil, nil)
	atDestination.Destination = "EKBI"
	atOrigin := departureWithTimes(ptr("1015"), nil, nil)
	atOrigin.Destination = "EKBI"
	strips := &stripFake{strips: map[int32]map[string]*models.Strip{1: {"SAS1402": atDestination}, 2: {"SAS1402": atOrigin}}}

	recorder := get(t, newAPI(sessions, strips), "/gsx/cdm?callsign=SAS1402", nil)
	if got := strings.TrimSpace(recorder.Body.String()); got != `{"tobt":"1015","tsat":null,"ctot":null}` {
		t.Fatalf("expected the times at EKCH, got %s", got)
	}
}

func TestHandleCdmETagFollowsTheTimes(t *testing.T) {
	strip := departureWithTimes(ptr("1015"), ptr("1020"), nil)
	api := newAPI(liveEKCH(), oneStrip(strip))
	const target = "/gsx/cdm?callsign=SAS1402&icao=EKCH"
	etag := map[string]string{"If-None-Match": get(t, api, target, nil).Header().Get("ETag")}

	unchanged := get(t, api, target, etag)
	if unchanged.Code != http.StatusNotModified || unchanged.Body.Len() != 0 {
		t.Fatalf("expected an empty 304, got %d %q", unchanged.Code, unchanged.Body)
	}
	// The same clock in another field is a different answer.
	strip.CdmData.Tsat, strip.CdmData.Ctot = nil, ptr("1020")
	if changed := get(t, api, target, etag); changed.Code != http.StatusOK {
		t.Fatalf("expected 200 after a change, got %d", changed.Code)
	}
}

func TestHandleCdmRejectsBadRequests(t *testing.T) {
	api := newAPI(liveEKCH(), oneStrip(departureWithTimes(nil, nil, nil)))
	for _, target := range []string{"/gsx/cdm", "/gsx/cdm?callsign=SAS-1402", "/gsx/cdm?callsign=SAS1402&icao=TOOLONG"} {
		if code := get(t, api, target, nil).Code; code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", target, code)
		}
	}
}

func TestHandleCdmLookupFailureIs503(t *testing.T) {
	failure := errors.New("database down")
	for name, api := range map[string]*WebAPI{
		"sessions": newAPI(&sessionFake{err: failure}, &stripFake{}),
		"strips":   newAPI(liveEKCH(), &stripFake{err: failure}),
	} {
		recorder := get(t, api, "/gsx/cdm?callsign=SAS1402&icao=EKCH", nil)
		if recorder.Code != http.StatusServiceUnavailable || strings.Contains(recorder.Body.String(), failure.Error()) {
			t.Errorf("%s: expected an opaque 503, got %d %q", name, recorder.Code, recorder.Body)
		}
	}
}
