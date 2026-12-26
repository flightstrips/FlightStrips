package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"FlightStrips/internal/aman"
	"FlightStrips/internal/aman/maestro"
	"FlightStrips/internal/aman/terminal"
	"FlightStrips/internal/models"
	"github.com/stretchr/testify/require"
)

const topSkyPath = "/api/aman/topsky"

type topSkyStore struct {
	session    models.Session
	state      aman.AirportState
	readErr    error
	beforeRead func(context.Context) error
}

func (s *topSkyStore) GetByNameAndAirport(ctx context.Context, name, airport string) (*models.Session, error) {
	if s.beforeRead != nil {
		if err := s.beforeRead(ctx); err != nil {
			return nil, err
		}
	}
	if name != "LIVE" || airport != "EKCH" {
		return nil, errors.New("unexpected lookup")
	}
	return &s.session, nil
}
func (s *topSkyStore) LoadAirportState(ctx context.Context, airport string) (aman.AirportState, error) {
	if s.beforeRead != nil {
		if err := s.beforeRead(ctx); err != nil {
			return aman.AirportState{}, err
		}
	}
	if aman.SessionID(ctx) != s.session.ID || airport != "EKCH" {
		return aman.AirportState{}, errors.New("wrong scope")
	}
	return s.state, s.readErr
}

func TestTopSkyLiveFeed(t *testing.T) {
	cfg, err := terminal.LoadFile("../../config/aman/ekch-terminal-2612.json")
	require.NoError(t, err)
	now := time.Unix(1800000000, 0).UTC()
	clock := func() time.Time { return now }
	const group = "ARRIVAL-22L"
	fix := "ERNOV"
	eta, sta := now.Add(8*time.Minute), now.Add(10*time.Minute)
	s := &topSkyStore{session: models.Session{ID: 7, Name: "LIVE", Airport: "EKCH"},
		state: aman.AirportState{SessionID: 7, Airport: "EKCH", Mode: aman.ModeAuthoritative, Authoritative: true, GeneratedAt: now,
			RunwayGroups: []aman.RunwayGroupPolicy{{ID: group, Selected: true, ActiveRatePerHour: 36}},
			Flights: []aman.AMANFlight{{
				Callsign: "SAS1", State: aman.StateStable, DataStatus: aman.DataFresh,
				SelectedSTARFamily: &fix, SelectedFeederFix: &fix,
				LatestObservation: &aman.FlightObservation{Callsign: "SAS1", Destination: "EKCH", FiledRoute: new("PRIVATE")},
				Slot:              &aman.Slot{RunwayGroupID: group, Sequence: 1, Time: now.Add(22 * time.Minute)},
				DerivedFeederETA:  &aman.FeederETAState{Source: aman.FeederETASourceHolding, ETA: &sta},
				Prediction:        &aman.Prediction{GeneratedAt: now, InputObservedAt: now, Publishable: true, RawTETA: now.Add(21 * time.Minute), RouteFeederETA: &aman.FeederETAState{Source: aman.FeederETASourceRoute, ETA: &eta}},
			}},
		}}
	transport := &amanTransport{mode: aman.ModeAuthoritative, repository: s, health: testAMANHealthReporter{authorityAllowed: true},
		scope: func(ctx context.Context, airport string) error {
			if aman.SessionID(ctx) != s.session.ID || airport != "EKCH" {
				return errors.New("wrong scope")
			}
			return nil
		}}
	handler := func(enabled bool) http.Handler {
		return buildHandler(buildHandlerConfig{topSkyFeed: newTopSkyFeed(enabled, transport, s, cfg, clock), now: clock})
	}
	request := func(h http.Handler, method, url string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	require.Equal(t, 404, request(handler(false), "GET", topSkyPath).Code)
	transport.mode = aman.ModeReadOnly
	require.Equal(t, 404, request(handler(true), "GET", topSkyPath).Code)
	transport.mode = aman.ModeAuthoritative
	h := handler(true)
	require.Equal(t, 405, request(h, "POST", topSkyPath).Code)
	require.Equal(t, 404, request(h, "GET", "/api/aman/topsky/MAESTRO_sequence_data_EKCH.json").Code)
	require.Equal(t, 404, request(h, "GET", "/api/aman/topsky/MAESTRO_sequence_data_ESSA.json").Code)
	require.Equal(t, 404, request(h, "GET", "/api/aman/ekch/topsky/maestro_sequence_data.json").Code)
	require.Equal(t, 404, request(h, "GET", "/api/aman/ekch/topsky/MAESTRO_sequence_data_EKCH.json").Code)
	require.Equal(t, 200, request(h, "GET", topSkyPath).Code)
	poll := func(h http.Handler) maestro.Snapshot {
		w := request(h, "GET", topSkyPath+"?session=99&airport=ESSA")
		require.Equal(t, 200, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.Equal(t, "application/json", w.Header().Get("Content-Type"))
		require.NotContains(t, w.Body.String(), "PRIVATE")
		var snapshot maestro.Snapshot
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &snapshot))
		require.NotNil(t, snapshot.Sequence)
		return snapshot
	}
	first := poll(h)
	require.Len(t, first.Sequence, 1)
	require.Equal(t, int64(120), first.Sequence[0].Guidance)
	t.Run("non-holding light arrival with RETA legs", func(t *testing.T) {
		original := s.state.Flights
		defer func() { s.state.Flights = original }()
		f := original[0]
		f.DerivedFeederETA = nil
		f.LatestObservation = &aman.FlightObservation{Callsign: f.Callsign, Destination: "EKCH", WakeCategory: new("L")}
		p := *f.Prediction
		p.RouteEstimate = []aman.PredictionLeg{{To: fix, Duration: 8 * time.Minute}, {To: "22L", Duration: 13 * time.Minute}}
		f.Prediction = &p
		s.state.Flights = []aman.AMANFlight{f}
		rows := poll(h).Sequence
		require.Len(t, rows, 1)
		require.Equal(t, "L", rows[0].Wake)
		require.Equal(t, now.Add(9*time.Minute).Unix(), rows[0].STA)
		require.Equal(t, int64(60), rows[0].Guidance)
	})
	t.Run("repository reads share a deadline", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			defer func() { s.beforeRead = nil }()
			start := time.Now()
			reads := 0
			s.beforeRead = func(ctx context.Context) error {
				reads++
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.Equal(t, start.Add(2*time.Second), deadline)
				if reads == 1 {
					time.Sleep(time.Second)
					return nil
				}
				<-ctx.Done()
				return ctx.Err()
			}
			require.Empty(t, poll(h).Sequence)
			require.Equal(t, 2, reads)
			require.Equal(t, 2*time.Second, time.Since(start))
		})
	})
	now = now.Add(30 * time.Second)
	require.Equal(t, first, poll(handler(true)))
	sta = eta.Add(-time.Minute)
	s.state.GeneratedAt = now
	require.Equal(t, int64(-60), poll(h).Sequence[0].Guidance)
	require.Equal(t, poll(h), poll(handler(true)))
	s.state.Flights[0].State = aman.StateRemoved
	require.Empty(t, poll(h).Sequence)
	require.Empty(t, poll(handler(true)).Sequence)
	s.state.Flights[0].State = aman.StateStable
	f := &s.state.Flights[0]
	f.PredictionFailureReason = new("retained timing")
	require.Empty(t, poll(h).Sequence)
	f.PredictionFailureReason = nil
	for _, observed := range []time.Time{now.Add(-91 * time.Second), now.Add(time.Second), {}} {
		f.Prediction.InputObservedAt = observed
		require.Empty(t, poll(h).Sequence)
	}
	f.Prediction.InputObservedAt = now
	s.state.GeneratedAt = now.Add(-time.Second)
	f.Prediction.RouteFeederETA.ETA = &now
	require.Empty(t, poll(h).Sequence)
	f.Prediction.RouteFeederETA.ETA = &eta
	require.Len(t, poll(h).Sequence, 1)

	for name, change := range map[string]func(){
		"training":            func() { s.session.Name = "SWEATBOX" },
		"wrong airport":       func() { s.session.Airport = "EKBI" },
		"different session":   func() { s.state.SessionID = 9 },
		"wrong state":         func() { s.state.Airport = "EKBI" },
		"unhealthy":           func() { transport.health = testAMANHealthReporter{} },
		"scope disabled":      func() { transport.scope = func(context.Context, string) error { return errors.New("disabled") } },
		"shadow":              func() { s.state.Mode = aman.ModeShadow },
		"lost authority":      func() { s.state.Authoritative = false },
		"read failure":        func() { s.readErr = errors.New("PRIVATE") },
		"stale snapshot":      func() { s.state.GeneratedAt = now.Add(-91 * time.Second) },
		"future":              func() { s.state.GeneratedAt = now.Add(time.Minute) },
		"retained prediction": func() { now = now.Add(61 * time.Second); s.state.GeneratedAt = now },
	} {
		t.Run(name, func(t *testing.T) {
			original, scope, health, at := *s, transport.scope, transport.health, now
			defer func() { *s, transport.scope, transport.health, now = original, scope, health, at }()
			change()
			require.Empty(t, poll(h).Sequence)
		})
	}
	s.session.ID, s.state.SessionID = 11, 11
	require.Equal(t, int64(-60), poll(h).Sequence[0].Guidance)
}
