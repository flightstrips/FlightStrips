package app

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/maestro"
	"FlightStrips/internal/aman/terminal"
	"FlightStrips/internal/models"
)

type topSkySessions interface {
	GetByNameAndAirport(context.Context, string, string) (*models.Session, error)
}

// TopSky polls with an unauthenticated GET. Only publish the allowlisted
// LIVE EKCH projection. Never accept a session from a caller.
func newTopSkyFeed(enabled bool, transport *amanTransport, sessions topSkySessions, cfg terminal.Configuration, now func() time.Time) http.Handler {
	if !enabled || transport == nil || transport.mode != aman.ModeAuthoritative || cfg.Airport != "EKCH" {
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		state, ok := liveTopSkyState(r.Context(), transport, sessions, now)
		if !ok {
			// A failed download may leave previous instructions on screen. Send a
			// fresh empty replacement, never a new timestamp on the last good rows.
			state = aman.AirportState{Airport: "EKCH", GeneratedAt: now().UTC()}
		}
		_ = json.NewEncoder(w).Encode(maestro.Project(state, cfg))
	})
}

// Three default 30-second polls, well below TopSky's default 600-second
// rejection threshold. A new AMAN revision can contain retained predictions.
const maxTopSkyAge = 90 * time.Second

func liveTopSkyState(ctx context.Context, t *amanTransport, sessions topSkySessions, now func() time.Time) (aman.AirportState, bool) {
	// Share one read budget below TopSky's minimum five-second poll interval.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	session, err := sessions.GetByNameAndAirport(ctx, "LIVE", "EKCH")
	if err != nil || ctx.Err() != nil || session == nil || session.ID <= 0 || session.Name != "LIVE" || session.Airport != "EKCH" {
		return aman.AirportState{}, false
	}
	ctx = aman.WithSession(ctx, session.ID)
	if t.scope == nil || t.scope(ctx, "EKCH") != nil || !t.currentTechnicalHealth(ctx).AuthorityAllowed {
		return aman.AirportState{}, false
	}
	state, err := t.repository.LoadAirportState(ctx, "EKCH")
	at := now().UTC()
	fresh := func(stamp time.Time) bool {
		return !stamp.After(at) && at.Sub(stamp) <= maxTopSkyAge
	}
	if err != nil || ctx.Err() != nil || state.SessionID != session.ID || state.Airport != "EKCH" || state.Mode != aman.ModeAuthoritative || !state.Authoritative ||
		!fresh(state.GeneratedAt) {
		return aman.AirportState{}, false
	}
	flights := make([]aman.AMANFlight, 0, len(state.Flights))
	for i := range state.Flights {
		f := &state.Flights[i]
		if f.RetainedTimingUnavailable() || f.Slot == nil || !f.Slot.Time.After(at) ||
			!fresh(f.Prediction.GeneratedAt) || !fresh(f.Prediction.InputObservedAt) {
			continue
		}
		// Passage can fall between the committed snapshot and this GET.
		route := f.Prediction.RouteFeederETA
		if route != nil && route.ETA != nil && route.ETA.After(at) {
			flights = append(flights, *f)
		}
	}
	state.Flights = flights
	return state, true
}
