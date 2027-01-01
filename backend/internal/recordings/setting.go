package recordings

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Setting is a controller's choice whether their own sessions are recorded.
// They are until the controller turns it off.
type Setting struct {
	Enabled bool `json:"enabled"`
	// ChangedAt is when the choice last changed (Unix ms, rounded up), or null.
	// A session starting at or after it is saved when Enabled.
	ChangedAt *int64 `json:"changedAt"`
}

// SettingArchive is the part of the archive that keeps the choice.
type SettingArchive interface {
	Setting(context.Context, string) (Setting, error)
	SetSetting(context.Context, string, bool) (Setting, error)
}

// notRecorded selects the setting row that keeps something of the controller
// owner, from the time at (Unix ms), out of the archive. Both are SQL
// expressions. Without such a row it is recorded.
func notRecorded(owner, at string) string {
	return `SELECT 1 FROM controller_recording_settings rs WHERE rs.owner_cid=` + owner +
		` AND (NOT rs.enabled OR rs.changed_at>to_timestamp(` + at + `::bigint/1000.0))`
}

const settingColumns = `enabled,ceil(extract(epoch FROM changed_at)*1000)::bigint`

// lockSetting makes an upload and a change of the setting wait for each other,
// so nothing is stored after a change that turned recording off. It is taken
// before any recording's lock.
func lockSetting(ctx context.Context, tx pgx.Tx, owner string, exclusive bool) error {
	lock := `pg_advisory_xact_lock_shared`
	if exclusive {
		lock = `pg_advisory_xact_lock`
	}
	_, err := tx.Exec(ctx, `SELECT `+lock+`(hashtextextended($1,0))`, "recording-setting:"+owner)
	return err
}

// Setting returns owner's choice.
func (s *Store) Setting(ctx context.Context, owner string) (Setting, error) {
	setting := Setting{Enabled: true}
	err := s.pool.QueryRow(ctx, `SELECT `+settingColumns+` FROM controller_recording_settings WHERE owner_cid=$1`, owner).Scan(&setting.Enabled, &setting.ChangedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return setting, nil
	}
	return setting, err
}

// SetSetting stores owner's choice. Turning recording off also ends the
// recordings in progress where they are: what was uploaded stays, and what the
// plugin still sends for them is accepted and discarded. Unsaved sessions are
// discarded. Repeating the current choice changes nothing.
func (s *Store) SetSetting(ctx context.Context, owner string, enabled bool) (Setting, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Setting{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockSetting(ctx, tx, owner, true); err != nil {
		return Setting{}, err
	}
	// Take every lock before the first write: from then on this transaction
	// holds back live reads until it commits. No recording can start meanwhile.
	var open []string
	if !enabled {
		if open, err = lockOpenRecordings(ctx, tx, owner); err != nil {
			return Setting{}, err
		}
		// Only removing activity needs to wait for a running compaction. No
		// session can be registered meanwhile.
		var unsaved bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_unsaved_sessions WHERE owner_cid=$1)`, owner).Scan(&unsaved); err != nil {
			return Setting{}, err
		}
		if unsaved {
			if err = lockJournalChunks(ctx, tx); err != nil {
				return Setting{}, err
			}
		}
	}
	// clock_timestamp: now() is from before the wait for the locks.
	if _, err = tx.Exec(ctx, `INSERT INTO controller_recording_settings(owner_cid,enabled,changed_at)
        SELECT $1,$2,clock_timestamp() WHERE NOT $2 OR EXISTS(SELECT 1 FROM controller_recording_settings WHERE owner_cid=$1)
        ON CONFLICT(owner_cid) DO UPDATE SET enabled=excluded.enabled,changed_at=excluded.changed_at
        WHERE controller_recording_settings.enabled<>excluded.enabled`, owner, enabled); err != nil {
		return Setting{}, err
	}
	for _, id := range open {
		if err = stopRecording(ctx, tx, owner, id); err != nil {
			return Setting{}, err
		}
	}
	if !enabled {
		if err = s.dropUnsaved(ctx, tx, owner); err != nil {
			return Setting{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return Setting{}, err
	}
	return s.Setting(ctx, owner)
}

// lockOpenRecordings locks owner's recordings in progress and unsaved sessions,
// in id order, and returns their ids.
func lockOpenRecordings(ctx context.Context, tx pgx.Tx, owner string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id::text FROM controller_recordings WHERE owner_cid=$1 AND source='plugin' AND ended_at IS NULL
        UNION SELECT id::text FROM controller_unsaved_sessions WHERE owner_cid=$1 ORDER BY 1`, owner)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err = lockRecordingID(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// stopRecording ends one open recording at its last checkpoint. One whose
// plugin had already gone quiet stays marked as interrupted. The tombstone
// makes later batches count as delivered; a conflict would send each of them
// to the plugin's quarantine folder.
func stopRecording(ctx context.Context, tx pgx.Tx, owner, id string) error {
	ended, err := tx.Exec(ctx, `UPDATE controller_recordings SET ended_at=captured_through,interrupted=interrupted OR updated_at<now()-interval '2 minutes',updated_at=now()
        WHERE id=$1 AND ended_at IS NULL`, id)
	if err != nil || ended.RowsAffected() == 0 { // Deleted in the meantime.
		return err
	}
	if err = compactTail(ctx, tx, id, true); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO controller_recording_tombstones(id,owner_cid) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, owner)
	return err
}

// DiscardUpload reports whether a batch for the recording id is to be accepted
// and discarded whatever it holds: owner turned recording off, or the id has a
// tombstone. It runs before the batch is validated. A refused batch would stay
// in the plugin's queue, and one stamped by a clock that is ahead would be
// saved once recording is back on.
func (s *Store) DiscardUpload(ctx context.Context, owner, id string) (bool, error) {
	var check bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_settings WHERE owner_cid=$1 AND NOT enabled)
        OR EXISTS(SELECT 1 FROM controller_recording_tombstones WHERE id=$2 AND owner_cid=$1)`, owner, id).Scan(&check); err != nil || !check {
		return false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if err = lockSetting(ctx, tx, owner, false); err != nil {
		return false, err
	}
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return false, err
	}
	if deleted, err := tombstoned(ctx, tx, owner, id); err != nil || deleted {
		return deleted, err
	}
	var off bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_settings WHERE owner_cid=$1 AND NOT enabled)`, owner).Scan(&off); err != nil || !off {
		return false, err
	}
	refused, err := refuseUpload(ctx, tx, owner, id, 0)
	if err != nil || !refused {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// refuseUpload reports whether a session that began at startedAt must not be
// saved because of owner's setting, and remembers that for its later batches.
// The caller holds the setting's and the recording's lock. An ended recording
// keeps answering its retries as before.
func refuseUpload(ctx context.Context, tx pgx.Tx, owner, id string, startedAt int64) (bool, error) {
	refused, err := tx.Exec(ctx, `INSERT INTO controller_recording_tombstones(id,owner_cid) SELECT $1::uuid,$2::text
        WHERE EXISTS(`+notRecorded("$2", "$3")+`)
          AND NOT EXISTS(SELECT 1 FROM controller_recordings WHERE id=$1 AND (owner_cid<>$2 OR ended_at IS NOT NULL))
        ON CONFLICT DO NOTHING`, id, owner, startedAt)
	return refused.RowsAffected() > 0, err
}

// journalBoard stores a board unless the controller turned recording off while
// it was built.
func (s *Store) journalBoard(ctx context.Context, r SnapshotRequest, event Event) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO controller_activity_journal(owner_cid,controller_callsign,happened_at,data)
        SELECT $1::text,$2::text,$3::bigint,$4::jsonb WHERE NOT EXISTS(`+notRecorded("$1", "$3")+`)`, r.UserCID, r.Callsign, event.Time, event.Data)
	return err
}

func (a *API) settingStore(w http.ResponseWriter, r *http.Request) (store SettingArchive, owner string, ok bool) {
	if owner, ok = a.writer(w, r); !ok {
		return nil, "", false
	}
	if store, ok = a.store.(SettingArchive); !ok {
		http.NotFound(w, r)
	}
	return store, owner, ok
}

func (a *API) setting(w http.ResponseWriter, r *http.Request) {
	store, owner, ok := a.settingStore(w, r)
	if !ok {
		return
	}
	setting, err := store.Setting(r.Context(), owner)
	if apiError(w, err) {
		return
	}
	_ = json.NewEncoder(w).Encode(setting)
}

func (a *API) changeSetting(w http.ResponseWriter, r *http.Request) {
	store, owner, ok := a.settingStore(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err != nil || strictJSON(raw, &body) != nil || body.Enabled == nil {
		http.Error(w, "enabled must be true or false", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	setting, err := store.SetSetting(ctx, owner, *body.Enabled)
	if apiError(w, err) {
		return
	}
	_ = json.NewEncoder(w).Encode(setting)
}
