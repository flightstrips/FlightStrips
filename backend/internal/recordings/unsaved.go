package recordings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// unsavedLifetime is how long a session that was not saved can still be, from
// its end. One the controller asked to save waits as long again from then: the
// computer that has its radar may be off.
const unsavedLifetime = 30 * 24 * time.Hour

// ErrAlreadySaved refuses to discard a session that has become a recording.
var ErrAlreadySaved = errors.New("this session has already been saved; delete the recording instead")

// UnsavedStatus tells the plugin what to do with a session it has not uploaded.
type UnsavedStatus string

const (
	// StatusUnsaved: keep it on the computer.
	StatusUnsaved UnsavedStatus = "unsaved"
	// StatusSave: the controller asked for it to be saved, upload it.
	StatusSave UnsavedStatus = "save"
	// StatusSaved: a recording of it exists, continue uploading.
	StatusSaved UnsavedStatus = "saved"
	// StatusDiscarded: delete it. It expired, was discarded, or the controller
	// turned recording off.
	StatusDiscarded UnsavedStatus = "discarded"
)

// UnsavedSession is a session the server knows of without having its radar.
type UnsavedSession struct {
	ID                 string `json:"id"`
	ControllerCallsign string `json:"controllerCallsign"`
	StartedAt          int64  `json:"startedAt"`
	CapturedThrough    int64  `json:"capturedThrough"`
	// EndedAt is null while the session runs, or if its plugin stopped without
	// ending it.
	EndedAt       *int64 `json:"endedAt"`
	SaveRequested bool   `json:"saveRequested"`
	ExpiresAt     int64  `json:"expiresAt"`
}

// UnsavedArchive is the part of the archive that keeps unsaved sessions.
type UnsavedArchive interface {
	KeepUnsaved(ctx context.Context, owner, id string, b Batch) (UnsavedStatus, error)
	UnsavedSessions(ctx context.Context, owner string) ([]UnsavedSession, error)
	SaveUnsaved(ctx context.Context, owner, id string) (UnsavedStatus, error)
	DiscardUnsaved(ctx context.Context, owner, id string) error
}

// KeepUnsaved registers a session or moves its checkpoint. b describes the
// session like an upload does, but without events. The first call stores the
// opening board: without one the replay has no strips before the next snapshot.
func (s *Store) KeepUnsaved(ctx context.Context, owner, id string, b Batch) (UnsavedStatus, error) {
	// As in Append, build the boards before taking a lock or a connection.
	var boards []Event
	if b.EndedAt == nil {
		var known bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_unsaved_sessions WHERE id=$1)
            OR EXISTS(SELECT 1 FROM controller_recordings WHERE id=$1) OR EXISTS(SELECT 1 FROM controller_recording_tombstones WHERE id=$1)`, id).Scan(&known); err != nil {
			return "", err
		}
		if !known {
			var err error
			if boards, err = s.captureBoards(ctx, owner, b.ControllerCallsign, 0); err != nil {
				return "", err
			}
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err = lockSetting(ctx, tx, owner, false); err != nil {
		return "", err
	}
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return "", err
	}
	if discarded, err := tombstoned(ctx, tx, owner, id); err != nil {
		return "", err
	} else if discarded {
		return StatusDiscarded, nil
	}
	if saved, err := recorded(ctx, tx, owner, id); err != nil {
		return "", err
	} else if saved {
		return StatusSaved, nil
	}
	if refused, err := refuseUpload(ctx, tx, owner, id, b.StartedAt); err != nil {
		return "", err
	} else if refused {
		return StatusDiscarded, tx.Commit(ctx)
	}
	// Like a recording, an ended session stays ended, at or after its last
	// checkpoint.
	var saveRequested bool
	err = tx.QueryRow(ctx, `INSERT INTO controller_unsaved_sessions AS u(id,owner_cid,controller_callsign,started_at,captured_through,ended_at)
        VALUES($1,$2,$3,$4,$5,$6)
        ON CONFLICT(id) DO UPDATE SET updated_at=now(),
            captured_through=CASE WHEN u.ended_at IS NULL THEN greatest(u.captured_through,excluded.captured_through) ELSE u.captured_through END,
            ended_at=COALESCE(u.ended_at,CASE WHEN excluded.ended_at IS NOT NULL THEN greatest(u.captured_through,excluded.ended_at) END)
        WHERE u.owner_cid=excluded.owner_cid AND u.started_at=excluded.started_at AND u.controller_callsign=excluded.controller_callsign
        RETURNING save_requested_at IS NOT NULL`, id, owner, b.ControllerCallsign, b.StartedAt, b.CapturedThrough, b.EndedAt).Scan(&saveRequested)
	if errors.Is(err, pgx.ErrNoRows) {
		var mine bool
		if err = tx.QueryRow(ctx, `SELECT owner_cid=$2 FROM controller_unsaved_sessions WHERE id=$1`, id, owner).Scan(&mine); err != nil {
			return "", err
		}
		if !mine {
			return "", pgx.ErrNoRows
		}
		return "", ErrConflict
	}
	if err != nil {
		return "", err
	}
	for _, board := range boards {
		if _, err = tx.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data) VALUES($1,$2,$3,$4)`,
			owner, b.ControllerCallsign, board.Time, board.Data); err != nil {
			return "", err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	if saveRequested {
		return StatusSave, nil
	}
	return StatusUnsaved, nil
}

// recorded reports whether id is one of owner's recordings. Another owner's
// stays indistinguishable from an unknown one.
func recorded(ctx context.Context, tx pgx.Tx, owner, id string) (bool, error) {
	var mine bool
	err := tx.QueryRow(ctx, `SELECT owner_cid=$2 FROM controller_recordings WHERE id=$1`, id, owner).Scan(&mine)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err == nil && !mine {
		err = pgx.ErrNoRows
	}
	return mine, err
}

// UnsavedSessions lists owner's unsaved sessions, newest first.
func (s *Store) UnsavedSessions(ctx context.Context, owner string) ([]UnsavedSession, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text,controller_callsign,started_at,captured_through,ended_at,save_requested_at IS NOT NULL,
            greatest(COALESCE(ended_at,captured_through),ceil(extract(epoch FROM greatest(save_requested_at,CASE WHEN ended_at IS NULL THEN updated_at END))*1000)::bigint)+$2::bigint
        FROM controller_unsaved_sessions WHERE owner_cid=$1 ORDER BY started_at DESC,id`, owner, unsavedLifetime.Milliseconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (u UnsavedSession, err error) {
		err = row.Scan(&u.ID, &u.ControllerCallsign, &u.StartedAt, &u.CapturedThrough, &u.EndedAt, &u.SaveRequested, &u.ExpiresAt)
		return u, err
	})
}

// SaveUnsaved asks the plugin to upload a session. Only its first upload turns
// the session into a recording, since the radar is on the controller's computer.
func (s *Store) SaveUnsaved(ctx context.Context, owner, id string) (UnsavedStatus, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return "", err
	}
	if saved, err := recorded(ctx, tx, owner, id); err != nil {
		return "", err
	} else if saved {
		return StatusSaved, nil
	}
	requested, err := tx.Exec(ctx, `UPDATE controller_unsaved_sessions SET save_requested_at=COALESCE(save_requested_at,now()) WHERE id=$1 AND owner_cid=$2`, id, owner)
	if err != nil {
		return "", err
	}
	if requested.RowsAffected() == 0 {
		return "", pgx.ErrNoRows
	}
	return StatusSave, tx.Commit(ctx)
}

// DiscardUnsaved removes a session and the activity kept for it. Repeating it
// changes nothing. Later uploads and registrations of it count as discarded.
func (s *Store) DiscardUnsaved(ctx context.Context, owner, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return err
	}
	// Wait for a running compaction before this transaction gets an id.
	if err = lockJournalChunks(ctx, tx); err != nil {
		return err
	}
	if saved, err := recorded(ctx, tx, owner, id); err != nil {
		return err
	} else if saved {
		return ErrAlreadySaved
	}
	var callsign string
	var started, end int64
	var open bool
	err = tx.QueryRow(ctx, `DELETE FROM controller_unsaved_sessions WHERE id=$1 AND owner_cid=$2
        RETURNING controller_callsign,started_at,COALESCE(ended_at,captured_through),ended_at IS NULL`, id, owner).Scan(&callsign, &started, &end, &open)
	if errors.Is(err, pgx.ErrNoRows) {
		if discarded, err := tombstoned(ctx, tx, owner, id); err != nil || discarded {
			return err
		}
		return pgx.ErrNoRows
	}
	if err != nil {
		return err
	}
	if open {
		// Activity runs ahead of the last checkpoint.
		end = runningEnd(started, end, s.clock())
	}
	if err = removeActivity(ctx, tx, owner, callsign, id, started, end); err != nil {
		return err
	}
	if err = bury(ctx, tx, owner, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// dropUnsaved discards all of owner's unsaved sessions once recording is turned
// off. The caller holds their locks and that of lockJournalChunks.
func (s *Store) dropUnsaved(ctx context.Context, tx pgx.Tx, owner string) error {
	rows, err := tx.Query(ctx, `DELETE FROM controller_unsaved_sessions WHERE owner_cid=$1
        RETURNING id::text,controller_callsign,started_at,captured_through,ended_at`, owner)
	if err != nil {
		return err
	}
	dropped, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (u UnsavedSession, err error) {
		err = row.Scan(&u.ID, &u.ControllerCallsign, &u.StartedAt, &u.CapturedThrough, &u.EndedAt)
		return u, err
	})
	if err != nil {
		return err
	}
	for _, u := range dropped {
		end := runningEnd(u.StartedAt, u.CapturedThrough, s.clock())
		if u.EndedAt != nil {
			end = *u.EndedAt
		}
		if err = removeActivity(ctx, tx, owner, u.ControllerCallsign, u.ID, u.StartedAt, end); err != nil {
			return err
		}
		if err = bury(ctx, tx, owner, u.ID); err != nil {
			return err
		}
	}
	return nil
}

// unsavedEndedBefore selects sessions by age, like recordingEndedBefore: $1 is
// the limit as a timestamp and $2 the same in milliseconds.
const unsavedEndedBefore = `COALESCE(ended_at,captured_through)<$2 AND (ended_at IS NOT NULL OR updated_at<$1)
    AND (save_requested_at IS NULL OR save_requested_at<$1)`

// expireUnsaved removes the sessions nobody saved in time and the activity kept
// for them.
func (s *Store) expireUnsaved(ctx context.Context) (removed int, err error) {
	cutoff := s.clock().Add(-unsavedLifetime)
	ids, err := s.expiredUnsaved(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, id := range ids {
		expired, err := s.expireUnsavedSession(ctx, id, cutoff)
		if err != nil {
			failures = append(failures, fmt.Errorf("unsaved session %s: %w", id, err))
		} else if expired {
			removed++
		}
		if ctx.Err() != nil {
			return removed, ctx.Err()
		}
	}
	return removed, errors.Join(failures...)
}

func (s *Store) expiredUnsaved(ctx context.Context, cutoff time.Time) ([]string, error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM controller_unsaved_sessions WHERE `+unsavedEndedBefore+` ORDER BY started_at,id`, cutoff, cutoff.UnixMilli())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Store) expireUnsavedSession(ctx context.Context, id string, cutoff time.Time) (bool, error) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return false, err
	}
	if err = lockJournalChunks(ctx, tx); err != nil {
		return false, err
	}
	var owner, callsign string
	var started, end int64
	var open bool
	err = tx.QueryRow(ctx, `DELETE FROM controller_unsaved_sessions WHERE id=$3 AND `+unsavedEndedBefore+`
        RETURNING owner_cid,controller_callsign,started_at,COALESCE(ended_at,captured_through),ended_at IS NULL`, cutoff, cutoff.UnixMilli(), id).Scan(&owner, &callsign, &started, &end, &open)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // Saved, discarded or continued in the meantime.
	}
	if err != nil {
		return false, err
	}
	if open {
		end = runningEnd(started, end, s.clock())
	}
	if err = removeActivity(ctx, tx, owner, callsign, id, started, end); err != nil {
		return false, err
	}
	if err = bury(ctx, tx, owner, id); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func (s *Store) runUnsavedExpiry(ctx context.Context) {
	repeat(ctx, expiryInterval, func() {
		removed, err := s.expireUnsaved(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to remove expired unsaved sessions", "removed", removed, "error", err)
		} else if removed > 0 {
			slog.InfoContext(ctx, "Removed expired unsaved sessions", "removed", removed)
		}
	})
}

// unsavedStore authenticates a request on the caller's own unsaved sessions.
// Nobody else can see them, whatever access the caller has given.
func (a *API) unsavedStore(w http.ResponseWriter, r *http.Request) (store UnsavedArchive, owner string, ok bool) {
	if owner, ok = a.writer(w, r); !ok {
		return nil, "", false
	}
	if store, ok = a.store.(UnsavedArchive); !ok {
		http.NotFound(w, r)
	}
	return store, owner, ok
}

func unsavedID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return "", false
	}
	return id.String(), true
}

func (a *API) listUnsaved(w http.ResponseWriter, r *http.Request) {
	store, owner, ok := a.unsavedStore(w, r)
	if !ok {
		return
	}
	sessions, err := store.UnsavedSessions(r.Context(), owner)
	if apiError(w, err) {
		return
	}
	if sessions == nil {
		sessions = []UnsavedSession{}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"sessions": sessions})
}

func (a *API) keepUnsaved(w http.ResponseWriter, r *http.Request) {
	store, owner, ok := a.unsavedStore(w, r)
	if !ok {
		return
	}
	id, ok := unsavedID(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	// No events: radar of an unsaved session stays on the controller's computer.
	var body struct {
		Scope              string `json:"scope"`
		ControllerCallsign string `json:"controllerCallsign"`
		StartedAt          int64  `json:"startedAt"`
		CapturedThrough    int64  `json:"capturedThrough"`
		EndedAt            *int64 `json:"endedAt"`
	}
	if err == nil {
		err = strictJSON(raw, &body)
	}
	session := Batch{Scope: body.Scope, ControllerCallsign: body.ControllerCallsign, StartedAt: body.StartedAt, CapturedThrough: body.CapturedThrough, EndedAt: body.EndedAt}
	if err == nil {
		err = session.validate(time.Now())
	}
	if err != nil {
		http.Error(w, "invalid session", http.StatusBadRequest)
		return
	}
	status, err := store.KeepUnsaved(r.Context(), owner, id, session)
	writeUnsavedStatus(w, status, err)
}

func (a *API) saveUnsaved(w http.ResponseWriter, r *http.Request) {
	store, owner, ok := a.unsavedStore(w, r)
	if !ok {
		return
	}
	id, ok := unsavedID(w, r)
	if !ok {
		return
	}
	status, err := store.SaveUnsaved(r.Context(), owner, id)
	writeUnsavedStatus(w, status, err)
}

func (a *API) discardUnsaved(w http.ResponseWriter, r *http.Request) {
	store, owner, ok := a.unsavedStore(w, r)
	if !ok {
		return
	}
	id, ok := unsavedID(w, r)
	if !ok {
		return
	}
	if apiError(w, store.DiscardUnsaved(r.Context(), owner, id)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeUnsavedStatus(w http.ResponseWriter, status UnsavedStatus, err error) {
	if apiError(w, err) {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]UnsavedStatus{"status": status})
}
