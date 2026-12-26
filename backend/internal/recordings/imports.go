package recordings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	MaxImportBytes     = 64 << 20
	MaxImportEvents    = 500000
	MaxImportsPerOwner = 1000
)

// Import is a final, radar-only resource. Dates are supplied explicitly by the
// controller after parsing a log; neither the server nor the parser guesses one.
type Import struct {
	Version   int     `json:"version"`
	Name      string  `json:"name"`
	StartedAt int64   `json:"startedAt"`
	EndedAt   int64   `json:"endedAt"`
	Events    []Event `json:"events"`
}

func (u *Import) validate(now time.Time) error {
	if len(u.Events) > MaxImportEvents {
		return fmt.Errorf("%w: maximum %d events", ErrTooLarge, MaxImportEvents)
	}
	u.Name = strings.TrimSpace(u.Name)
	if u.Version != 1 || !utf8.ValidString(u.Name) || utf8.RuneCountInString(u.Name) < 1 || utf8.RuneCountInString(u.Name) > 160 || strings.IndexFunc(u.Name, unicode.IsControl) >= 0 {
		return fmt.Errorf("%w: version must be 1 and name must contain 1–160 printable characters", ErrInvalid)
	}
	if u.StartedAt < 946684800000 || u.EndedAt < u.StartedAt || u.EndedAt > now.Add(5*time.Minute).UnixMilli() || u.EndedAt-u.StartedAt > int64(48*time.Hour/time.Millisecond) {
		return fmt.Errorf("%w: explicit UTC dates must be between 2000 and now + 5 minutes, with duration at most 48 hours", ErrInvalid)
	}
	if len(u.Events) == 0 {
		return fmt.Errorf("%w: at least one radar event is required", ErrInvalid)
	}
	for i, e := range u.Events {
		if e.Type != "position" && e.Type != "disconnect" {
			return fmt.Errorf("%w: event %d must be position or disconnect; board/activity uploads are not accepted", ErrInvalid, i)
		}
	}
	// Reuse the exact plugin position schema, bounds and normalization. Process in
	// plugin-sized slices without imposing the plugin's delivery-time policy.
	// validate drops implausible reports, so keep only what each slice returns.
	kept := make([]Event, 0, len(u.Events))
	for first := 0; first < len(u.Events); first += 500 {
		last := min(first+500, len(u.Events))
		chunk := append([]Event(nil), u.Events[first:last]...)
		b := Batch{Scope: "LIVE", ControllerCallsign: "UPLOAD", StartedAt: u.StartedAt, EndedAt: &u.EndedAt, CapturedThrough: u.EndedAt, Events: chunk}
		if err := b.validate(now); err != nil {
			return fmt.Errorf("%w: radar events %d–%d: %v", ErrInvalid, first, last-1, err)
		}
		kept = append(kept, b.Events...)
	}
	u.Events = kept
	if len(u.Events) == 0 {
		return fmt.Errorf("%w: no plausible radar reports remain after dropping out-of-range values", ErrInvalid)
	}
	return nil
}

func (s *Store) Import(ctx context.Context, owner, id string, upload Import) error {
	if err := upload.validate(time.Now()); err != nil {
		return err
	}
	raw, err := json.Marshal(upload)
	if err != nil {
		return err
	}
	if len(raw) > MaxImportBytes {
		return fmt.Errorf("%w: maximum 64 MiB", ErrTooLarge)
	}
	digest := sha256.Sum256(raw)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize this owner's imports so parallel requests cannot evade the quota.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "recording-import:"+owner); err != nil {
		return err
	}
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return err
	}
	// Upload ids are content hashes: uploading a deleted file again is a new,
	// deliberate upload, so the owner's tombstone is cleared.
	if deleted, err := tombstoned(ctx, tx, owner, id); err != nil {
		return err
	} else if deleted {
		if _, err = tx.Exec(ctx, `DELETE FROM controller_recording_tombstones WHERE id=$1`, id); err != nil {
			return err
		}
	}
	var existingOwner, source string
	var existingDigest []byte
	err = tx.QueryRow(ctx, `SELECT owner_cid,source,import_digest FROM controller_recordings WHERE id=$1 FOR UPDATE`, id).Scan(&existingOwner, &source, &existingDigest)
	if err == nil {
		if existingOwner != owner {
			return pgx.ErrNoRows
		}
		if source != "upload" || !bytes.Equal(existingDigest, digest[:]) {
			return ErrConflict
		}
		// The log is kept for a full lifetime from its latest upload.
		if _, err = tx.Exec(ctx, `UPDATE controller_recordings SET updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM controller_recordings WHERE owner_cid=$1 AND source='upload'`, owner).Scan(&count); err != nil {
		return err
	}
	if count >= MaxImportsPerOwner {
		return fmt.Errorf("%w: maximum %d uploaded recordings per account", ErrTooLarge, MaxImportsPerOwner)
	}
	result, err := tx.Exec(ctx, `INSERT INTO controller_recordings(id,owner_cid,name,controller_callsign,started_at,captured_through,ended_at,source,import_digest)
		VALUES($1,$2,$3,'',$4,$5,$5,'upload',$6) ON CONFLICT DO NOTHING`, id, owner, upload.Name, upload.StartedAt, upload.EndedAt, digest[:])
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	// An upload is complete on arrival, so it goes straight to compressed chunks.
	if err = appendChunks(ctx, tx, id, upload.Events, importChunkEvents); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
