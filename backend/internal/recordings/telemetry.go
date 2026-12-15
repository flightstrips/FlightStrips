package recordings

import (
	"FlightStrips/internal/metrics"
	"io"
	"net/http"
	"time"
)

func (a *API) playbackTelemetry(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "https://playback.flightstrips.dk" {
		http.Error(w, "unsupported playback origin", http.StatusForbidden)
		return
	}
	if _, ok := a.owner(w, r); !ok {
		return
	}
	var report struct {
		Event      string `json:"event"`
		Source     string `json:"source"`
		DurationMS *int64 `json:"durationMs"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256))
	if err != nil || strictJSON(raw, &report) != nil {
		http.Error(w, "invalid playback telemetry", http.StatusBadRequest)
		return
	}
	switch report.Source {
	case "plugin", "upload", "unknown":
	default:
		http.Error(w, "invalid recording source", http.StatusBadRequest)
		return
	}
	var elapsed time.Duration
	switch report.Event {
	case "opened":
		if report.DurationMS == nil || *report.DurationMS < 0 || *report.DurationMS > time.Hour.Milliseconds() {
			http.Error(w, "invalid playback duration", http.StatusBadRequest)
			return
		}
		elapsed = time.Duration(*report.DurationMS) * time.Millisecond
	case "open_failed", "started":
		if report.DurationMS != nil {
			http.Error(w, "unexpected playback duration", http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "invalid playback event", http.StatusBadRequest)
		return
	}
	metrics.RecordPlaybackEvent(r.Context(), report.Event, report.Source, elapsed)
	w.WriteHeader(http.StatusNoContent)
}
