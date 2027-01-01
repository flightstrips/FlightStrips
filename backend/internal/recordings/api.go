package recordings

import (
	"FlightStrips/internal/shared"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Archive interface {
	List(context.Context, string) ([]Summary, error)
	Download(context.Context, string, string) (Download, error)
	Append(context.Context, string, string, int64, Batch) error
	Import(context.Context, string, string, Import) error
	Delete(context.Context, string, string) error
	Live(context.Context, string, string, string) (LivePage, error)
}
type API struct {
	auth  shared.AuthenticationService
	store Archive
	// followed holds the reviewer, owner and recording of every shared live
	// read this process has served, so each is logged once at info level.
	followed sync.Map
}

// NewAPI serves the recording archive.
func NewAPI(auth shared.AuthenticationService, store Archive) *API {
	return &API{auth: auth, store: store}
}
func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /recordings", a.list)
	mux.HandleFunc("GET /recordings/setting", a.setting)
	mux.HandleFunc("PUT /recordings/setting", a.changeSetting)
	mux.HandleFunc("GET /recordings/unsaved", a.listUnsaved)
	mux.HandleFunc("PUT /recordings/unsaved/{id}", a.keepUnsaved)
	mux.HandleFunc("POST /recordings/unsaved/{id}/save", a.saveUnsaved)
	mux.HandleFunc("DELETE /recordings/unsaved/{id}", a.discardUnsaved)
	mux.HandleFunc("GET /recordings/access", a.accessOverview)
	mux.HandleFunc("POST /recordings/access/requests/{owner}", a.requestAccess)
	mux.HandleFunc("DELETE /recordings/access/requests/{owner}", a.withdrawAccess)
	mux.HandleFunc("PUT /recordings/access/grants/{reviewer}", a.decideAccess)
	mux.HandleFunc("GET /recordings/{id}", a.download)
	mux.HandleFunc("GET /recordings/{id}/live", a.live)
	mux.HandleFunc("PUT /recordings/{id}/batches/{sequence}", a.append)
	mux.HandleFunc("POST /recordings/imports/{id}", a.importRecording)
	mux.HandleFunc("POST /recordings/telemetry", a.playbackTelemetry)
	mux.HandleFunc("DELETE /recordings/{id}", a.deleteRecording)
	mux.HandleFunc("GET /recordings/{id}/audio", a.audio)
	mux.HandleFunc("GET /recordings/{id}/audio/{clip}", a.clip)
	mux.HandleFunc("PUT /recordings/{id}/audio/{clip}", a.storeClip)
	mux.HandleFunc("PUT /recordings/{id}/audio/transmissions", a.storeTransmissions)
}
func strictJSON(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("expected one JSON object")
	}
	return nil
}
func (a *API) owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		http.Error(w, "unauthorized", 401)
		return "", false
	}
	user, err := a.auth.Validate(parts[1])
	if err != nil || user.GetCid() == "" {
		http.Error(w, "unauthorized", 401)
		return "", false
	}
	return user.GetCid(), true
}
func (a *API) list(w http.ResponseWriter, r *http.Request) {
	_, owner, ok := a.reader(w, r, http.StatusForbidden)
	if !ok {
		return
	}
	limit, offset := 100, 0
	for key, target := range map[string]*int{"limit": &limit, "offset": &offset} {
		if values, exists := r.URL.Query()[key]; exists {
			if len(values) != 1 {
				http.Error(w, "invalid "+key, 400)
				return
			}
			value, err := strconv.Atoi(values[0])
			if err != nil || value < 0 || (key == "limit" && (value == 0 || value > 100)) || (key == "offset" && value > 1000000) {
				http.Error(w, "invalid "+key, 400)
				return
			}
			*target = value
		}
	}
	cursor, hasCursor, err := listCursor(r.URL.Query()["before"])
	if err != nil || (hasCursor && offset != 0) {
		http.Error(w, "invalid before", 400)
		return
	}
	var recordings []Summary
	if hasCursor {
		keyset, ok := a.store.(interface {
			ListBefore(context.Context, string, int, ListCursor) ([]Summary, error)
		})
		if !ok {
			http.Error(w, "listing after a row is not supported", http.StatusNotImplemented)
			return
		}
		recordings, err = keyset.ListBefore(r.Context(), owner, limit, cursor)
	} else if paged, ok := a.store.(interface {
		ListPage(context.Context, string, int, int) ([]Summary, error)
	}); ok {
		recordings, err = paged.ListPage(r.Context(), owner, limit, offset)
	} else {
		recordings, err = a.store.List(r.Context(), owner)
	}
	if apiError(w, err) {
		return
	}
	if recordings == nil {
		recordings = []Summary{}
	}
	// owner names whose library this is, so a client viewing another
	// controller can refuse a list from a backend that ignored ?owner=.
	_ = json.NewEncoder(w).Encode(map[string]any{"recordings": recordings, "owner": owner})
}

// listCursor parses before=<startedAtMs>,<uuid>: the row the page continues
// after, as the list showed it.
func listCursor(values []string) (ListCursor, bool, error) {
	if len(values) == 0 {
		return ListCursor{}, false, nil
	}
	if len(values) != 1 {
		return ListCursor{}, true, errors.New("repeated cursor")
	}
	at, id, found := strings.Cut(values[0], ",")
	if !found {
		return ListCursor{}, true, errors.New("malformed cursor")
	}
	startedAt, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return ListCursor{}, true, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil || len(id) != 36 {
		return ListCursor{}, true, errors.New("malformed cursor id")
	}
	return ListCursor{StartedAt: startedAt, ID: parsed.String()}, true, nil
}

func (a *API) importRecording(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.writer(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid recording id", 400)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxImportBytes))
	if err != nil {
		http.Error(w, "upload exceeds 64 MiB request limit", 413)
		return
	}
	var upload Import
	if err = strictJSON(raw, &upload); err != nil {
		http.Error(w, "invalid upload JSON: "+err.Error(), 400)
		return
	}
	if apiError(w, upload.validate(time.Now())) {
		return
	}
	if apiError(w, a.store.Import(r.Context(), owner, id.String(), upload)) {
		return
	}
	w.Header().Set("Location", "/api/recordings/"+id.String())
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) download(w http.ResponseWriter, r *http.Request) {
	// Without access another controller's recording is indistinguishable from
	// a missing one.
	caller, owner, ok := a.reader(w, r, http.StatusNotFound)
	if !ok {
		return
	}
	if _, err := uuid.Parse(r.PathValue("id")); err != nil {
		http.NotFound(w, r)
		return
	}
	recording, err := a.store.Download(r.Context(), owner, r.PathValue("id"))
	if apiError(w, err) {
		return
	}
	if caller != owner {
		slog.Info("Reviewer downloaded recording", "reviewer", caller, "owner", owner, "recording", recording.ID)
	}
	writeJSON(w, r, recording)
}

// live returns the part of a recording after the client's cursor, so a
// recording in progress can be followed without downloading it again. An
// approved reviewer follows another controller's recording with ?owner=.
func (a *API) live(w http.ResponseWriter, r *http.Request) {
	// Like a download: without access another controller's recording is
	// indistinguishable from a missing one.
	caller, owner, ok := a.reader(w, r, http.StatusNotFound)
	if !ok {
		return
	}
	if _, err := uuid.Parse(r.PathValue("id")); err != nil {
		http.NotFound(w, r)
		return
	}
	// URL.Query drops pairs it cannot decode, which would turn a malformed
	// cursor into "from the start".
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid cursor", 400)
		return
	}
	values := query["cursor"]
	if len(values) > 1 || (len(values) == 1 && len(values[0]) > 128) {
		http.Error(w, "invalid cursor", 400)
		return
	}
	cursor := ""
	if len(values) == 1 {
		cursor = values[0]
	}
	page, err := a.store.Live(r.Context(), owner, r.PathValue("id"), cursor)
	if apiError(w, err) {
		return
	}
	if caller != owner {
		// Audit every shared read whatever cursor it carries, since a client
		// can craft one: the first read of a recording by a reviewer in this
		// process at info, the polls after it at debug.
		level := slog.LevelDebug
		if _, seen := a.followed.LoadOrStore(caller+" "+owner+" "+page.ID, struct{}{}); !seen {
			level = slog.LevelInfo
		}
		slog.Log(r.Context(), level, "Reviewer followed recording", "reviewer", caller, "owner", owner, "recording", page.ID, "cursor", cursor)
	}
	writeJSON(w, r, page)
}

// A long session is tens of MiB of JSON and the API host has no compressing
// proxy in front of it.
func writeJSON(w http.ResponseWriter, r *http.Request, value any) {
	w.Header().Add("Vary", "Accept-Encoding")
	if acceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer gz.Close()
		_ = json.NewEncoder(gz).Encode(value)
		return
	}
	_ = json.NewEncoder(w).Encode(value)
}
func (a *API) deleteRecording(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.writer(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if apiError(w, a.store.Delete(r.Context(), owner, id.String())) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (a *API) append(w http.ResponseWriter, r *http.Request) {
	owner, ok := a.writer(w, r)
	if !ok {
		return
	}
	// The id's lock hashes its text, so use one spelling everywhere.
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", 400)
		return
	}
	sequence, err := strconv.ParseInt(r.PathValue("sequence"), 10, 64)
	if err != nil || sequence < 0 {
		http.Error(w, "invalid sequence", 400)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		http.Error(w, "batch too large", 413)
		return
	}
	if discarder, ok := a.store.(interface {
		DiscardUpload(context.Context, string, string) (bool, error)
	}); ok {
		discard, err := discarder.DiscardUpload(r.Context(), owner, id.String())
		if apiError(w, err) {
			return
		}
		if discard {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	var batch Batch
	if err = strictJSON(raw, &batch); err == nil {
		err = batch.validate(time.Now())
	}
	if err != nil {
		http.Error(w, "invalid recording batch", 400)
		return
	}
	if apiError(w, a.store.Append(r.Context(), owner, id.String(), sequence, batch)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		params := strings.Split(part, ";")
		if !strings.EqualFold(strings.TrimSpace(params[0]), "gzip") {
			continue
		}
		for _, param := range params[1:] {
			key, value, _ := strings.Cut(param, "=")
			if strings.EqualFold(strings.TrimSpace(key), "q") {
				q, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				return err == nil && q > 0
			}
		}
		return true
	}
	return false
}
func apiError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	var gap *GapError
	switch {
	case errors.As(err, &gap):
		// The plugin parses this body to fill the gap.
		http.Error(w, gap.Error(), http.StatusPreconditionFailed)
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "not found", 404)
	case errors.Is(err, ErrStaleCursor):
		http.Error(w, "live cursor no longer matches this recording; open it again", 409)
	case errors.Is(err, ErrAccessChanged), errors.Is(err, ErrAccessState), errors.Is(err, ErrAlreadySaved):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, ErrConflict):
		http.Error(w, "recording conflict: this id already contains different data", 409)
	case errors.Is(err, ErrInvalid):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, ErrAudioGone):
		http.Error(w, err.Error(), http.StatusGone)
	case errors.Is(err, ErrTooLarge):
		http.Error(w, err.Error(), 413)
	default:
		slog.Error("Recording archive operation failed", "error", err)
		http.Error(w, "recording unavailable", 503)
	}
	return true
}
