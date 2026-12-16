// Package recordings archives operational controller sessions without audio,
// authentication payloads or private messages.
package recordings

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ErrConflict = errors.New("recording batch conflict")
var ErrInvalid = errors.New("invalid recording")
var ErrTooLarge = errors.New("recording too large")

// ErrGap reports a batch that arrived before an earlier sequence. It is not a
// conflict: the client still holds, or can replace, the missing batches.
var ErrGap = errors.New("recording sequence gap")

// GapError carries the next sequence the server accepts for a recording.
type GapError struct{ Expected int64 }

func (e *GapError) Error() string        { return fmt.Sprintf("expected sequence %d", e.Expected) }
func (e *GapError) Is(target error) bool { return target == ErrGap }

var callsignPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
var altitudePattern = regexp.MustCompile(`^[ -~]{1,16}$`)
var directPattern = regexp.MustCompile(`^[A-Z0-9_-]{1,32}$`)
var squawkPattern = regexp.MustCompile(`^[0-7]{4}$`)

type Event struct {
	Time     int64           `json:"time"`
	Type     string          `json:"type"`
	Callsign string          `json:"callsign,omitempty"`
	Data     json.RawMessage `json:"data"`
}
type Summary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	StartedAt     int64  `json:"startedAt"`
	EndedAt       *int64 `json:"endedAt"`
	Status        string `json:"status"`
	AircraftCount int64  `json:"aircraftCount"`
	EventCount    int64  `json:"eventCount"`
	Source        string `json:"source"`
}
type Download struct {
	Version            int     `json:"version"`
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	StartedAt          int64   `json:"startedAt"`
	EndedAt            *int64  `json:"endedAt"`
	Events             []Event `json:"events"`
	ControllerCallsign string  `json:"controllerCallsign,omitempty"`
	Source             string  `json:"source"`
}
type Batch struct {
	CapturedThrough    int64  `json:"capturedThrough"`
	Interrupted        bool   `json:"interrupted,omitempty"`
	StartedAt          int64  `json:"startedAt"`
	ControllerCallsign string `json:"controllerCallsign"`
	// LIVE is deliberately the only accepted scope. Exercise/playback must not
	// accidentally enter a controller's live session archive.
	Scope   string  `json:"scope"`
	EndedAt *int64  `json:"endedAt,omitempty"`
	Events  []Event `json:"events"`
}
type FlightPlan struct {
	Aircraft       string         `json:"aircraft,omitempty"`
	Departure      string         `json:"departure,omitempty"`
	Destination    string         `json:"destination,omitempty"`
	Route          string         `json:"route,omitempty"`
	Remarks        string         `json:"remarks,omitempty"`
	CruiseAltitude CruiseAltitude `json:"cruiseAltitude,omitempty"`
}

// EuroScope text logs use filed altitude strings (for example F350 or
// F350/M082), while the SDK sends integer feet. Keep both representations
// compatible on download. A filed value is display-only text, so an implausible
// one is cleared rather than failing the radar data it is attached to.
type CruiseAltitude string

func (a *CruiseAltitude) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		if !altitudePattern.MatchString(text) {
			text = ""
		}
		*a = CruiseAltitude(text)
		return nil
	}
	var feet int
	if err := json.Unmarshal(raw, &feet); err != nil {
		return errors.New("invalid cruise altitude")
	}
	*a = ""
	if feet >= 0 && feet <= 100000 {
		*a = CruiseAltitude(strconv.Itoa(feet))
	}
	return nil
}

type Position struct {
	Lat              float64     `json:"lat"`
	Lon              float64     `json:"lon"`
	Altitude         float64     `json:"altitude"`
	PressureAltitude *float64    `json:"pressureAltitude,omitempty"`
	Speed            float64     `json:"speed"`
	Heading          float64     `json:"heading"`
	Squawk           string      `json:"squawk,omitempty"`
	FlightPlan       *FlightPlan `json:"flightPlan,omitempty"`
}

func (b *Batch) validate(now time.Time) error {
	if b.CapturedThrough == 0 {
		b.CapturedThrough = b.StartedAt
		for _, e := range b.Events {
			if e.Time > b.CapturedThrough {
				b.CapturedThrough = e.Time
			}
		}
		if b.EndedAt != nil {
			b.CapturedThrough = *b.EndedAt
		}
	}
	if b.Interrupted && b.EndedAt == nil {
		return errors.New("interrupted recording must have an end")
	}
	if b.Scope != "LIVE" || !callsignPattern.MatchString(b.ControllerCallsign) || b.StartedAt < 946684800000 || b.StartedAt > now.Add(5*time.Minute).UnixMilli() || len(b.Events) > 500 {
		return errors.New("invalid recording metadata or batch size")
	}
	end := b.StartedAt + int64((48*time.Hour)/time.Millisecond)
	if b.EndedAt != nil {
		if *b.EndedAt < b.StartedAt || *b.EndedAt > end || *b.EndedAt > now.Add(5*time.Minute).UnixMilli() {
			return errors.New("invalid recording end")
		}
		end = *b.EndedAt
	}
	// Event and checkpoint times both come from the controller's clock. If a
	// time sync stepped it back between an event and the flush, the checkpoint
	// precedes its own events; that batch would be refused on every retry.
	for _, e := range b.Events {
		if e.Time > b.CapturedThrough {
			b.CapturedThrough = e.Time
		}
	}
	if b.CapturedThrough < b.StartedAt || b.CapturedThrough > end || b.CapturedThrough > now.Add(5*time.Minute).UnixMilli() {
		return errors.New("invalid capture checkpoint")
	}
	kept := b.Events[:0]
	for i := range b.Events {
		e := &b.Events[i]
		if e.Time < b.StartedAt || e.Time > b.CapturedThrough || !callsignPattern.MatchString(e.Callsign) {
			return fmt.Errorf("invalid event %d", i)
		}
		if len(e.Data) > 65536 {
			return errors.New("event data too large")
		}
		switch e.Type {
		case "position":
			var p Position
			if err := strictJSON(e.Data, &p); err != nil {
				return err
			}
			var fields map[string]json.RawMessage
			_ = json.Unmarshal(e.Data, &fields)
			for _, key := range []string{"lat", "lon", "altitude", "speed", "heading"} {
				if raw, ok := fields[key]; !ok || string(raw) == "null" {
					return errors.New("missing position field")
				}
			}
			if !finite(p.Lat, p.Lon, p.Altitude, p.Speed, p.Heading) {
				return errors.New("invalid position")
			}
			// Radar sources occasionally report glitches (a 2,800 kt jump, a
			// 120,000 ft altitude). Drop that one report instead of refusing the
			// whole batch, which would stall the plugin's upload queue or fail
			// an otherwise valid log upload.
			if math.Abs(p.Lat) > 90 || math.Abs(p.Lon) > 180 || p.Altitude < -2000 || p.Altitude > 100000 || p.Speed < 0 || p.Speed > 2500 || p.Heading < 0 || p.Heading > 360 {
				continue
			}
			if p.PressureAltitude != nil && (!finite(*p.PressureAltitude) || *p.PressureAltitude < -2000 || *p.PressureAltitude > 100000) {
				p.PressureAltitude = nil
			}
			if p.Squawk != "" && !squawkPattern.MatchString(p.Squawk) {
				p.Squawk = ""
			}
			e.Data, _ = json.Marshal(p)
		case "disconnect":
			if err := strictJSON(e.Data, &struct{}{}); err != nil {
				return err
			}
			e.Data = json.RawMessage(`{}`)
		case "activity":
			// Plugin activity has a closed schema. Descriptions are generated by
			// the server; arbitrary JSON/private messages cannot be uploaded.
			var a struct {
				Type            string      `json:"type"`
				FlightPlan      *FlightPlan `json:"flightPlan,omitempty"`
				GroundState     string      `json:"groundState,omitempty"`
				ClearedAltitude *int        `json:"clearedAltitude,omitempty"`
				AssignedHeading *int        `json:"assignedHeading,omitempty"`
				DirectTo        string      `json:"directTo,omitempty"`
				AssignedSquawk  string      `json:"assignedSquawk,omitempty"`
			}
			if err := strictJSON(e.Data, &a); err != nil {
				return err
			}
			if a.Type != "flight_plan" && a.Type != "controller_data" {
				return errors.New("invalid plugin activity")
			}
			// A bad assignment must not block the rest of the radar batch.
			if a.AssignedHeading != nil && (*a.AssignedHeading < 0 || *a.AssignedHeading > 360) {
				a.AssignedHeading = nil
			}
			a.DirectTo = strings.ToUpper(strings.TrimSpace(a.DirectTo))
			if !directPattern.MatchString(a.DirectTo) {
				a.DirectTo = ""
			}
			raw, _ := json.Marshal(a)
			var data map[string]any
			_ = json.Unmarshal(raw, &data)
			data["description"] = e.Callsign + " " + a.Type
			e.Data, _ = json.Marshal(data)
		default:
			return errors.New("invalid event type")
		}
		kept = append(kept, *e)
	}
	b.Events = kept
	return nil
}
func finite(values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
