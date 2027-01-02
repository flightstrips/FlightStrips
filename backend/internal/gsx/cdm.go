package gsx

import (
	"FlightStrips/internal/models"
	"context"
	"net/http"
	"strings"
	"time"
)

// cdmResponse is a departure's CDM times as HHMM UTC, for a GSX profile to show
// on the stand display. A time FlightStrips does not hold, or does not decide, is
// null, which tells the profile to use its own source.
type cdmResponse struct {
	Tobt *string `json:"tobt"`
	Tsat *string `json:"tsat"`
	Ctot *string `json:"ctot"`
}

// handleCdm answers with the times alone. An unknown callsign, an arrival, a
// departure without times and an airport where FlightStrips is not the CDM master
// are the same empty answer, so the endpoint does not reveal which callsigns
// FlightStrips knows.
func (a *WebAPI) handleCdm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	callsign := normalizeCallsign(r.URL.Query().Get("callsign"))
	if callsign == "" {
		writeJSONError(w, http.StatusBadRequest, "callsign is required")
		return
	}
	airport := normalizeAirport(r.URL.Query().Get("icao"))
	if airport == "" && strings.TrimSpace(r.URL.Query().Get("icao")) != "" {
		writeJSONError(w, http.StatusBadRequest, "icao must be a 3-4 character airport code")
		return
	}

	times, err := a.lookupCdm(r.Context(), callsign, airport)
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "CDM lookup unavailable")
		return
	}

	etag := `"cdm:` + clockTag(times.Tobt) + ":" + clockTag(times.Tsat) + ":" + clockTag(times.Ctot) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if matchesETag(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, times)
}

// lookupCdm returns the times on callsign's departure strip, if it has one. The
// strip needs no stand: a departure can have a TOBT before it has either.
func (a *WebAPI) lookupCdm(ctx context.Context, callsign, airport string) (cdmResponse, error) {
	var times cdmResponse
	err := a.eachStrip(ctx, callsign, airport, func(session *models.Session, strip *models.Strip) bool {
		if !isDeparture(session, strip) || a.cdmMaster == nil || !a.cdmMaster(session.Airport) {
			return false
		}
		times = cdmResponse{
			Tobt: clock(strip.EffectiveTobt()),
			Tsat: clock(strip.EffectiveTsat()),
			Ctot: clock(strip.EffectiveCtot()),
		}
		return true
	})
	return times, err
}

// clock reduces a stored HHMM or HHMMSS time to HHMM. Anything else is no time.
func clock(value *string) *string {
	if value == nil {
		return nil
	}
	stored := strings.TrimSpace(*value)
	for _, layout := range []string{"1504", "150405"} {
		if len(stored) != len(layout) {
			continue
		}
		if _, err := time.Parse(layout, stored); err == nil {
			hhmm := stored[:4]
			return &hhmm
		}
	}
	return nil
}

func clockTag(value *string) string {
	if value == nil {
		return "-"
	}
	return *value
}
