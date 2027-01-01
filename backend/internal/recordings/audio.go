package recordings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// audioLifetime is how long radio audio is kept, from the session's end.
	// The rest of the recording stays much longer (recordingLifetime).
	audioLifetime = 30 * 24 * time.Hour
	// maxClipBytes is well above a clip of the longest length at speech rates.
	maxClipBytes = 4 << 20
	// maxAudioBytes bounds one recording: about 19 hours of uninterrupted sound.
	maxAudioBytes = 200 << 20
	// maxOwnerAudioBytes bounds everything one controller has stored: about 190
	// hours of uninterrupted sound within audioLifetime.
	maxOwnerAudioBytes = 2 << 30
	// maxAudioClips and maxTransmissions bound one recording's rows.
	maxAudioClips    = 20_000
	maxTransmissions = 50_000
	// audioClockTolerance is how much before the session its audio may start. A
	// computer whose clock is ahead corrects it just after the session started,
	// and it may be as far ahead as a batch allows.
	audioClockTolerance = 5 * time.Minute
)

// ErrAudioGone refuses audio that will never be stored: its recording was
// deleted or is not wanted, or the audio has outlived audioLifetime. Unlike an
// unknown recording, whose radar may still be on its way, it is not worth
// sending again.
var ErrAudioGone = errors.New("audio of this recording is no longer stored")

// ErrAudioFull refuses more audio for a recording or a controller.
var ErrAudioFull = fmt.Errorf("%w: there is no room for more audio", ErrTooLarge)

// The two sides of a conversation. Received audio is everything heard, mixed.
const (
	streamReceived    = "received"
	streamTransmitted = "transmitted"
)

// Clip is a stretch of sound. Its id names it within the recording.
type Clip struct {
	ID         string `json:"id"`
	Stream     string `json:"stream"`
	StartedAt  int64  `json:"startedAt"`
	DurationMS int64  `json:"durationMs"`
}

// Transmission is one call on a frequency, heard or made.
type Transmission struct {
	Direction string `json:"direction"`
	// Callsign is who was heard. Absent for the controller's own.
	Callsign    string  `json:"callsign,omitempty"`
	Frequencies []int64 `json:"frequencies"`
	StartedAt   int64   `json:"startedAt"`
	EndedAt     int64   `json:"endedAt"`
	// EndReason is released, or why the real end is unknown.
	EndReason string `json:"endReason"`
}

// UploadedTransmission is a transmission with its place in the computer's list.
type UploadedTransmission struct {
	Line int32 `json:"line"`
	Transmission
}

// Audio is everything there is to hear in a recording, without the sound.
type Audio struct {
	Version       int            `json:"version"`
	Clips         []Clip         `json:"clips"`
	Transmissions []Transmission `json:"transmissions"`
}

// AudioArchive is the part of the archive that keeps radio audio. Every method
// acts on owner's own recordings.
type AudioArchive interface {
	StoreClip(ctx context.Context, owner, id string, clip Clip, audio []byte) error
	StoreTransmissions(ctx context.Context, owner, id string, transmissions []UploadedTransmission) error
	Audio(ctx context.Context, owner, id string) (Audio, error)
	ClipAudio(ctx context.Context, owner, id string, clip Clip) ([]byte, error)
}

var endReasonPattern = regexp.MustCompile(`^[a-z-]{1,32}$`)

// Names come from the radio program, which takes them from the network.
var heardCallsignPattern = regexp.MustCompile(`^[A-Za-z0-9_*.-]{1,32}$`)

func knownStream(name string) bool { return name == streamReceived || name == streamTransmitted }

// parseClipID reads <stream>-<start in epoch milliseconds>.
func parseClipID(id string) (Clip, bool) {
	stream, start, _ := strings.Cut(id, "-")
	startedAt, err := strconv.ParseInt(start, 10, 64)
	// One spelling only, so that an id names one clip.
	if err != nil || !knownStream(stream) || startedAt <= 0 || strconv.FormatInt(startedAt, 10) != start {
		return Clip{}, false
	}
	return Clip{ID: id, Stream: stream, StartedAt: startedAt}, true
}

func clipID(stream string, startedAt int64) string {
	return stream + "-" + strconv.FormatInt(startedAt, 10)
}

func (t *UploadedTransmission) validate() error {
	if t.Line < 0 || !knownStream(t.Direction) || t.EndedAt < t.StartedAt || !endReasonPattern.MatchString(t.EndReason) || len(t.Frequencies) > 32 {
		return fmt.Errorf("%w: unreadable transmission", ErrInvalid)
	}
	for _, frequency := range t.Frequencies {
		if frequency <= 0 {
			return fmt.Errorf("%w: unreadable frequency", ErrInvalid)
		}
	}
	// A name nobody can read must not cost the whole list.
	if !heardCallsignPattern.MatchString(t.Callsign) {
		t.Callsign = ""
	}
	if t.Frequencies == nil {
		t.Frequencies = []int64{}
	}
	return nil
}

// storeAudio runs write if owner's recording id still takes audio, and gives it
// when the session started.
func (s *Store) storeAudio(ctx context.Context, owner, id string, write func(tx pgx.Tx, startedAt int64) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// The same locks, in the same order, as an uploaded batch.
	if err = lockSetting(ctx, tx, owner, false); err != nil {
		return err
	}
	if err = lockRecordingID(ctx, tx, id); err != nil {
		return err
	}
	// A recording that ended because its controller turned recording off has a
	// tombstone too.
	if deleted, err := tombstoned(ctx, tx, owner, id); err != nil {
		return err
	} else if deleted {
		return ErrAudioGone
	}
	cutoff := s.clock().Add(-audioLifetime)
	var startedAt int64
	var refused bool
	if err = tx.QueryRow(ctx, `SELECT started_at,(`+recordingEndedBefore+`) OR EXISTS(`+notRecorded("$4", "started_at")+`)
        FROM controller_recordings WHERE id=$3 AND owner_cid=$4 AND source='plugin'`, cutoff, cutoff.UnixMilli(), id, owner).Scan(&startedAt, &refused); errors.Is(err, pgx.ErrNoRows) {
		// While recording is off, its radar is not on its way either.
		var off bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recording_settings WHERE owner_cid=$1 AND NOT enabled)`, owner).Scan(&off); err != nil {
			return err
		}
		if !off {
			return pgx.ErrNoRows
		}
		refused = true
	} else if err != nil {
		return err
	}
	if refused {
		return ErrAudioGone
	}
	if err = write(tx, startedAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// inSession reports whether audio from the given time can belong to a session.
func (s *Store) inSession(startedAt, at int64) bool {
	return at >= startedAt-audioClockTolerance.Milliseconds() && at <= startedAt+maxRecordingSpan.Milliseconds() &&
		at <= s.clock().Add(5*time.Minute).UnixMilli()
}

// StoreClip adds sound to a recording. A clip that is already there stays as it
// is, since the computer sends one again only when it missed the answer.
func (s *Store) StoreClip(ctx context.Context, owner, id string, clip Clip, audio []byte) error {
	return s.storeAudio(ctx, owner, id, func(tx pgx.Tx, startedAt int64) error {
		if !s.inSession(startedAt, clip.StartedAt) {
			return fmt.Errorf("%w: audio from outside the session", ErrInvalid)
		}
		added, err := tx.Exec(ctx, `INSERT INTO controller_recording_audio(recording_id,stream,started_at,duration_ms,audio) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
			id, clip.Stream, clip.StartedAt, clip.DurationMS, audio)
		if err != nil || added.RowsAffected() == 0 {
			return err
		}
		var full bool
		if err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE r.id=$1)>$2 OR sum(octet_length(a.audio)) FILTER (WHERE r.id=$1)>$3 OR sum(octet_length(a.audio))>$4
            FROM controller_recordings r JOIN controller_recording_audio a ON a.recording_id=r.id WHERE r.owner_cid=$5`,
			id, maxAudioClips, s.audioBytes, s.ownerAudioBytes, owner).Scan(&full); err != nil {
			return err
		}
		if full {
			return ErrAudioFull
		}
		return nil
	})
}

// StoreTransmissions adds to a recording's list of transmissions. Lines that
// are already there stay as they are, and those from outside the session are
// left out, so that they don't cost the whole list.
func (s *Store) StoreTransmissions(ctx context.Context, owner, id string, transmissions []UploadedTransmission) error {
	return s.storeAudio(ctx, owner, id, func(tx pgx.Tx, startedAt int64) error {
		rows := &pgx.Batch{}
		for _, t := range transmissions {
			if !s.inSession(startedAt, t.StartedAt) || !s.inSession(startedAt, t.EndedAt) {
				continue
			}
			rows.Queue(`INSERT INTO controller_recording_transmissions(recording_id,line,direction,callsign,frequencies,started_at,ended_at,end_reason)
                VALUES($1,$2,$3,nullif($4,''),$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
				id, t.Line, t.Direction, t.Callsign, t.Frequencies, t.StartedAt, t.EndedAt, t.EndReason)
		}
		if err := tx.SendBatch(ctx, rows).Close(); err != nil {
			return err
		}
		var full bool
		if err := tx.QueryRow(ctx, `SELECT count(*)>$2 FROM controller_recording_transmissions WHERE recording_id=$1`, id, maxTransmissions).Scan(&full); err != nil {
			return err
		}
		if full {
			return ErrAudioFull
		}
		return nil
	})
}

// Audio lists what can be heard in owner's recording. One without audio, which
// is most of them, gives empty lists.
func (s *Store) Audio(ctx context.Context, owner, id string) (Audio, error) {
	audio := Audio{Version: 1}
	var found bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM controller_recordings WHERE id=$1 AND owner_cid=$2)`, id, owner).Scan(&found); err != nil {
		return audio, err
	}
	if !found {
		return audio, pgx.ErrNoRows
	}
	rows, err := s.pool.Query(ctx, `SELECT stream,started_at,duration_ms FROM controller_recording_audio WHERE recording_id=$1 ORDER BY started_at,stream`, id)
	if err != nil {
		return audio, err
	}
	audio.Clips, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Clip, err error) {
		err = row.Scan(&c.Stream, &c.StartedAt, &c.DurationMS)
		c.ID = clipID(c.Stream, c.StartedAt)
		return c, err
	})
	if err != nil {
		return audio, err
	}
	rows, err = s.pool.Query(ctx, `SELECT direction,COALESCE(callsign,''),frequencies,started_at,ended_at,end_reason
        FROM controller_recording_transmissions WHERE recording_id=$1 ORDER BY started_at,line`, id)
	if err != nil {
		return audio, err
	}
	audio.Transmissions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (t Transmission, err error) {
		err = row.Scan(&t.Direction, &t.Callsign, &t.Frequencies, &t.StartedAt, &t.EndedAt, &t.EndReason)
		return t, err
	})
	return audio, err
}

// ClipAudio returns the sound of one clip of owner's recording.
func (s *Store) ClipAudio(ctx context.Context, owner, id string, clip Clip) (audio []byte, err error) {
	err = s.pool.QueryRow(ctx, `SELECT a.audio FROM controller_recording_audio a JOIN controller_recordings r ON r.id=a.recording_id
        WHERE r.id=$1 AND r.owner_cid=$2 AND a.stream=$3 AND a.started_at=$4`, id, owner, clip.Stream, clip.StartedAt).Scan(&audio)
	return audio, err
}

// expireAudio removes the audio and the transmissions of sessions that ended
// longer ago than audioLifetime, one session at a time. One that fails is tried
// again next time and does not keep the others.
func (s *Store) expireAudio(ctx context.Context, pause time.Duration) (removed int, err error) {
	cutoff := s.clock().Add(-audioLifetime)
	var ids []string
	if err = s.audioMaintenance(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text FROM controller_recordings r WHERE `+recordingEndedBefore+`
            AND (EXISTS(SELECT 1 FROM controller_recording_audio a WHERE a.recording_id=r.id)
                OR EXISTS(SELECT 1 FROM controller_recording_transmissions t WHERE t.recording_id=r.id)) ORDER BY started_at,id`, cutoff, cutoff.UnixMilli())
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}); err != nil {
		return 0, err
	}
	var failures []error
	for _, id := range ids {
		var deleted int64
		if err = s.audioMaintenance(ctx, func(ctx context.Context, tx pgx.Tx) error {
			deleted = 0
			// The session may have gone on since it was listed.
			for _, table := range []string{"controller_recording_audio", "controller_recording_transmissions"} {
				result, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE recording_id=(SELECT id FROM controller_recordings WHERE id=$3 AND `+recordingEndedBefore+`)`,
					cutoff, cutoff.UnixMilli(), id)
				if err != nil {
					return err
				}
				deleted += result.RowsAffected()
			}
			return nil
		}); err != nil {
			failures = append(failures, fmt.Errorf("recording %s: %w", id, err))
		} else if deleted > 0 {
			removed++
		}
		select {
		case <-ctx.Done():
			return removed, ctx.Err()
		case <-time.After(pause):
		}
	}
	return removed, errors.Join(failures...)
}

// audioMaintenance runs work in a transaction, never at the same time as the
// other background workers.
func (s *Store) audioMaintenance(ctx context.Context, work func(context.Context, pgx.Tx) error) error {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return work(ctx, tx) })
}

func (s *Store) runAudioExpiry(ctx context.Context) {
	repeat(ctx, expiryInterval, func() {
		removed, err := s.expireAudio(ctx, journalCompactPause)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Failed to remove expired radio audio", "sessions", removed, "error", err)
		} else if removed > 0 {
			slog.InfoContext(ctx, "Removed expired radio audio", "sessions", removed)
		}
	})
}

// audioRequest authenticates a request on the audio of the caller's own
// recording. Nobody else can list or hear it, whatever access the caller has
// given: it holds voices, and access was given to radar and strips.
func (a *API) audioRequest(w http.ResponseWriter, r *http.Request) (store AudioArchive, owner, id string, ok bool) {
	if owner, ok = a.writer(w, r); !ok {
		return nil, "", "", false
	}
	store, ok = a.store.(AudioArchive)
	// The id's lock hashes its text, so use one spelling everywhere.
	parsed, err := uuid.Parse(r.PathValue("id"))
	if !ok || err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return nil, "", "", false
	}
	return store, owner, parsed.String(), true
}

func (a *API) audio(w http.ResponseWriter, r *http.Request) {
	store, owner, id, ok := a.audioRequest(w, r)
	if !ok {
		return
	}
	audio, err := store.Audio(r.Context(), owner, id)
	if apiError(w, err) {
		return
	}
	writeJSON(w, r, audio)
}

func (a *API) clip(w http.ResponseWriter, r *http.Request) {
	store, owner, id, ok := a.audioRequest(w, r)
	if !ok {
		return
	}
	clip, ok := parseClipID(r.PathValue("clip"))
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	audio, err := store.ClipAudio(r.Context(), owner, id, clip)
	if apiError(w, err) {
		return
	}
	w.Header().Set("Content-Type", "audio/ogg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(audio)))
	_, _ = w.Write(audio)
}

func (a *API) storeClip(w http.ResponseWriter, r *http.Request) {
	store, owner, id, ok := a.audioRequest(w, r)
	if !ok {
		return
	}
	clip, ok := parseClipID(r.PathValue("clip"))
	if !ok {
		http.Error(w, "invalid clip name", http.StatusBadRequest)
		return
	}
	audio, ok := readAudioBody(w, r, maxClipBytes)
	if !ok {
		return
	}
	duration, err := opusDuration(audio)
	if apiError(w, err) {
		return
	}
	// Never 0, or a very short clip would take no time at all.
	clip.DurationMS = max(1, duration.Milliseconds())
	if apiError(w, store.StoreClip(r.Context(), owner, id, clip, audio)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) storeTransmissions(w http.ResponseWriter, r *http.Request) {
	store, owner, id, ok := a.audioRequest(w, r)
	if !ok {
		return
	}
	raw, ok := readAudioBody(w, r, 1<<20)
	if !ok {
		return
	}
	var body struct {
		Transmissions []UploadedTransmission `json:"transmissions"`
	}
	if err := strictJSON(raw, &body); err != nil || len(body.Transmissions) > 500 {
		http.Error(w, "invalid transmissions", http.StatusBadRequest)
		return
	}
	for i := range body.Transmissions {
		if apiError(w, body.Transmissions[i].validate()) {
			return
		}
	}
	if apiError(w, store.StoreTransmissions(r.Context(), owner, id, body.Transmissions)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readAudioBody reads a request up to the limit. One that is too large will
// always be, while one that broke off can be sent again.
func readAudioBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "upload too large", http.StatusRequestEntityTooLarge)
	} else if err != nil {
		http.Error(w, "upload incomplete", http.StatusRequestTimeout)
	}
	return raw, err == nil
}
