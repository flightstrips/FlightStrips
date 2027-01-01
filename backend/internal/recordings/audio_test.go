package recordings

import (
	"FlightStrips/internal/pdc/testdata"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

type oggPage struct {
	flags   byte
	granule int64
	serial  uint32
	body    string
}

func oggFile(pages ...oggPage) (file []byte) {
	for i, p := range pages {
		page := append([]byte("OggS\x00"), p.flags)
		page = binary.LittleEndian.AppendUint64(page, uint64(p.granule))
		page = binary.LittleEndian.AppendUint32(page, p.serial)
		page = binary.LittleEndian.AppendUint32(page, uint32(i))
		page = append(page, 0, 0, 0, 0)
		segments := make([]byte, len(p.body)/255+1)
		for j := range segments {
			segments[j] = 255
		}
		segments[len(segments)-1] = byte(len(p.body) % 255)
		page = append(append(append(page, byte(len(segments))), segments...), p.body...)
		binary.LittleEndian.PutUint32(page[22:], oggChecksum(page))
		file = append(file, page...)
	}
	return file
}

const opusHead = "OpusHead\x01\x01\x38\x01\x80\xbb\x00\x00\x00\x00\x00"

// opusClip is the smallest file that plays for the given time.
func opusClip(length time.Duration) []byte {
	return oggFile(oggPage{flags: 2, body: opusHead}, oggPage{body: "OpusTags"},
		oggPage{flags: 4, granule: 312 + int64(length*opusRate/time.Second), body: "sound"})
}

func TestOpusDuration(t *testing.T) {
	length, err := opusDuration(opusClip(1500 * time.Millisecond))
	require.NoError(t, err)
	require.Equal(t, 1500*time.Millisecond, length)
	length, err = opusDuration(oggFile(oggPage{flags: 2, body: opusHead}, oggPage{body: "OpusTags"},
		oggPage{granule: 48312, body: strings.Repeat("x", 600)}, oggPage{flags: 4, granule: 96312, body: "x"}))
	require.NoError(t, err)
	require.Equal(t, 2*time.Second, length)

	good := opusClip(time.Second)
	damaged := append([]byte{}, good...)
	damaged[len(damaged)-1]++
	head, tags, sound := oggPage{flags: 2, body: opusHead}, oggPage{body: "OpusTags"}, oggPage{flags: 4, granule: 48312, body: "x"}
	for name, file := range map[string][]byte{
		"empty":              {},
		"html":               []byte("<script>alert(1)</script>"),
		"damaged":            damaged,
		"cut off":            good[:len(good)-1],
		"no end":             oggFile(head, tags, oggPage{granule: 48312, body: "x"}),
		"something after it": append(append([]byte{}, good...), good...),
		"trailing bytes":     append(append([]byte{}, good...), "more"...),
		"no sound":           oggFile(head, tags, oggPage{flags: 4, granule: 312, body: "x"}),
		"headers only":       oggFile(head, tags),
		"stereo":             oggFile(oggPage{flags: 2, body: strings.Replace(opusHead, "\x01\x01", "\x01\x02", 1)}, tags, sound),
		"vorbis":             oggFile(oggPage{flags: 2, body: "\x01vorbis............"}, tags, sound),
		"no comments":        oggFile(head, oggPage{body: "x"}, sound),
		"two streams":        oggFile(head, tags, oggPage{flags: 4, serial: 1, granule: 48312, body: "x"}),
		"backwards":          oggFile(head, tags, oggPage{granule: 48312, body: "x"}, oggPage{flags: 4, granule: 24312, body: "x"}),
		"negative":           oggFile(head, tags, oggPage{flags: 4, granule: -1, body: "x"}),
		"too long":           opusClip(maxClipLength + time.Second),
		"absurdly long":      oggFile(head, tags, oggPage{flags: 4, granule: 1<<63 - 1, body: "x"}),
	} {
		_, err := opusDuration(file)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

// The checksum of the files above is made by the code they test.
func TestOggChecksumMatchesTheStandard(t *testing.T) {
	require.Equal(t, uint32(0x89a1897f), oggChecksum([]byte("123456789")))
}

// A tone of 1.5 s compressed by the plugin (euroscope-plugin/src/plugin/recordings/OpusFile.cpp).
func TestOpusDurationOfAFileFromThePlugin(t *testing.T) {
	file, err := os.ReadFile("testdata/plugin.opus")
	require.NoError(t, err)
	length, err := opusDuration(file)
	require.NoError(t, err)
	require.Equal(t, 1500*time.Millisecond, length)
}

func FuzzOpusDuration(f *testing.F) {
	f.Add(opusClip(time.Second))
	f.Add([]byte("OggS"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if length, err := opusDuration(data); err == nil && (length <= 0 || length > maxClipLength) {
			t.Fatalf("accepted a clip of %v", length)
		}
	})
}

func TestClipNamesHaveOneSpelling(t *testing.T) {
	clip, ok := parseClipID("received-1735689600000")
	require.True(t, ok)
	require.Equal(t, Clip{ID: "received-1735689600000", Stream: "received", StartedAt: 1735689600000}, clip)
	for _, id := range []string{"", "received", "received-", "received-0", "received--5", "received-+5", "received-05", "received-5.wav", "Received-5", "other-5", "received-99999999999999999999"} {
		_, ok = parseClipID(id)
		require.False(t, ok, id)
	}
}

// audioSession stores a session of the test owner that started an hour ago.
func audioSession(t *testing.T, pool *pgxpool.Pool, id string) (started int64) {
	started = time.Now().Add(-time.Hour).UnixMilli()
	storeRecording(t, pool, id, "1234567", "EKCH_A_APP", started, started+50*60_000)
	return started
}

func clipPath(id, stream string, at int64) string {
	return fmt.Sprintf("/recordings/%s/audio/%s-%d", id, stream, at)
}

func transmissionsBody(lines ...string) string {
	return `{"transmissions":[` + strings.Join(lines, ",") + `]}`
}

func heard(line int, callsign string, at int64) string {
	return fmt.Sprintf(`{"line":%d,"direction":"received","callsign":%q,"frequencies":[118105000],"startedAt":%d,"endedAt":%d,"endReason":"released"}`, line, callsign, at, at+2000)
}

func readAudio(t *testing.T, store Archive, id, cid string) (audio Audio) {
	t.Helper()
	response := accessRequest(t, store, "GET", "/recordings/"+id+"/audio", cid, "")
	require.Equal(t, 200, response.Code, response.Body.String())
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &audio))
	return audio
}

func TestPostgresAudioIsStoredOnceAndPlayedBack(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	empty := accessRequest(t, store, "GET", "/recordings/"+recordingID+"/audio", "1234567", "")
	require.JSONEq(t, `{"version":1,"clips":[],"transmissions":[]}`, empty.Body.String())

	sound := opusClip(1500 * time.Millisecond)
	put := func(path, body string) {
		t.Helper()
		response := accessRequest(t, store, "PUT", path, "1234567", body)
		require.Equal(t, 204, response.Code, response.Body.String())
	}
	put(clipPath(recordingID, "transmitted", started+5000), string(opusClip(time.Second)))
	put(clipPath(recordingID, "received", started+1000), string(sound))
	// An id in capitals is the same recording, and the first copy stays.
	put(clipPath(strings.ToUpper(recordingID), "received", started+1000), string(opusClip(3*time.Second)))
	// Both sides can start in the same millisecond.
	put(clipPath(recordingID, "received", started+5000), string(sound))

	put("/recordings/"+recordingID+"/audio/transmissions", transmissionsBody(heard(7, "SAS123", started+1000),
		fmt.Sprintf(`{"line":3,"direction":"transmitted","frequencies":[],"startedAt":%d,"endedAt":%d,"endReason":"link-lost"}`, started+5000, started+6000)))
	put("/recordings/"+recordingID+"/audio/transmissions", transmissionsBody(heard(7, "OTHER", started+1000), heard(8, "<b>x</b>", started+9000)))
	put("/recordings/"+recordingID+"/audio/transmissions", transmissionsBody())

	require.Equal(t, Audio{Version: 1,
		Clips: []Clip{
			{ID: clipID("received", started+1000), Stream: "received", StartedAt: started + 1000, DurationMS: 1500},
			{ID: clipID("received", started+5000), Stream: "received", StartedAt: started + 5000, DurationMS: 1500},
			{ID: clipID("transmitted", started+5000), Stream: "transmitted", StartedAt: started + 5000, DurationMS: 1000},
		},
		Transmissions: []Transmission{
			{Direction: "received", Callsign: "SAS123", Frequencies: []int64{118105000}, StartedAt: started + 1000, EndedAt: started + 3000, EndReason: "released"},
			{Direction: "transmitted", Frequencies: []int64{}, StartedAt: started + 5000, EndedAt: started + 6000, EndReason: "link-lost"},
			{Direction: "received", Frequencies: []int64{118105000}, StartedAt: started + 9000, EndedAt: started + 11000, EndReason: "released"},
		}}, readAudio(t, store, recordingID, "1234567"))

	response := accessRequest(t, store, "GET", clipPath(recordingID, "received", started+1000), "1234567", "")
	require.Equal(t, 200, response.Code)
	require.Equal(t, sound, response.Body.Bytes())
	require.Equal(t, "audio/ogg", response.Header().Get("Content-Type"))
	require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, 404, accessRequest(t, store, "GET", clipPath(recordingID, "received", started+1), "1234567", "").Code)
}

func TestPostgresOnlyItsControllerHearsAudio(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	clip := clipPath(recordingID, "received", started)
	require.Equal(t, 204, accessRequest(t, store, "PUT", clip, "1234567", string(opusClip(time.Second))).Code)
	_, _, err := store.RequestAccess(ctx, "1234567", "7654321")
	require.NoError(t, err)
	require.NoError(t, store.DecideAccess(ctx, "1234567", "7654321", AccessApproved, nil, time.Hour))
	// The reviewer can open the session itself.
	require.Equal(t, 200, accessRequest(t, store, "GET", "/recordings/"+recordingID+"?owner=1234567", "7654321", "").Code)

	list, more := "/recordings/"+recordingID+"/audio", "/recordings/"+recordingID+"/audio/transmissions"
	for _, c := range []struct {
		method, path, cid string
		status            int
	}{
		{"GET", list + "?owner=1234567", "7654321", 403},
		{"GET", clip + "?owner=1234567", "7654321", 403},
		{"PUT", clip + "?owner=1234567", "7654321", 403},
		{"GET", list, "7654321", 404},
		{"GET", clip, "7654321", 404},
		{"PUT", clipPath(recordingID, "received", started+1), "7654321", 404},
		{"PUT", more, "7654321", 404},
		{"GET", list, "", 401},
		{"GET", clip, "", 401},
		{"PUT", clip, "", 401},
		{"PUT", more, "", 401},
	} {
		body := string(opusClip(time.Second))
		if c.path == more {
			body = transmissionsBody(heard(1, "SAS1", started))
		}
		require.Equal(t, c.status, accessRequest(t, store, c.method, c.path, c.cid, body).Code, c)
	}
	require.Equal(t, 1, countRows(t, pool, "controller_recording_audio"))
	require.Zero(t, countRows(t, pool, "controller_recording_transmissions"))
}

func TestPostgresAudioNeedsAWantedRecording(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	store1 := func(id string) (int, int) {
		clip := accessRequest(t, store, "PUT", clipPath(id, "received", started), "1234567", string(opusClip(time.Second)))
		lines := accessRequest(t, store, "PUT", "/recordings/"+id+"/audio/transmissions", "1234567", transmissionsBody(heard(1, "SAS1", started)))
		return clip.Code, lines.Code
	}
	check := func(want int, id string) {
		t.Helper()
		clip, lines := store1(id)
		require.Equal(t, []int{want, want}, []int{clip, lines})
		// The plugin asks with an empty list before it sends any audio.
		require.Equal(t, want, accessRequest(t, store, "PUT", "/recordings/"+id+"/audio/transmissions", "1234567", transmissionsBody()).Code)
	}
	// Its radar may still be on its way: worth trying again.
	check(404, otherRecordingID)
	_, err := store.KeepUnsaved(ctx, "1234567", otherRecordingID, unsavedBatch(started, started+1000, false))
	require.NoError(t, err)
	check(404, otherRecordingID)
	// Discarded: never.
	require.NoError(t, store.DiscardUnsaved(ctx, "1234567", otherRecordingID))
	check(410, otherRecordingID)

	check(204, recordingID)
	require.Equal(t, 1, countRows(t, pool, "controller_recording_audio"))
	require.NoError(t, store.Delete(ctx, "1234567", recordingID))
	require.Zero(t, countRows(t, pool, "controller_recording_audio"))
	require.Zero(t, countRows(t, pool, "controller_recording_transmissions"))
	check(410, recordingID)

	// A session from before recording was turned off keeps what it has.
	const older = "77777777-7777-4777-8777-777777777777"
	audioSession(t, pool, older)
	check(204, older)
	_, err = store.SetSetting(ctx, "1234567", false)
	require.NoError(t, err)
	check(410, older)
	_, err = store.SetSetting(ctx, "1234567", true)
	require.NoError(t, err)
	check(410, older)
	require.Len(t, readAudio(t, store, older, "1234567").Clips, 1)

	// While it is off, nothing is on its way.
	const unknown = "99999999-9999-4999-8999-999999999999"
	check(404, unknown)
	_, err = store.SetSetting(ctx, "1234567", false)
	require.NoError(t, err)
	check(410, unknown)
	_, err = store.SetSetting(ctx, "1234567", true)
	require.NoError(t, err)

	// Uploaded logs have no audio.
	const upload = "88888888-8888-4888-8888-888888888888"
	require.NoError(t, store.Import(ctx, "1234567", upload, historicalImport()))
	check(404, upload)
}

func TestPostgresRefusedAudio(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	put := func(path, body string) int {
		return accessRequest(t, store, "PUT", path, "1234567", body).Code
	}
	sound := string(opusClip(time.Second))
	require.Equal(t, 400, put(clipPath(recordingID, "received", started), "<script>alert(1)</script>"))
	require.Equal(t, 413, put(clipPath(recordingID, "received", started), strings.Repeat("x", maxClipBytes+1)))
	require.Equal(t, 400, put("/recordings/"+recordingID+"/audio/other-5", sound))
	require.Equal(t, 404, put(clipPath("nonsense", "received", started), sound))
	require.Equal(t, 400, put(clipPath(recordingID, "received", started-301_000), sound))
	require.Equal(t, 400, put(clipPath(recordingID, "received", time.Now().Add(time.Hour).UnixMilli()), sound))

	more := "/recordings/" + recordingID + "/audio/transmissions"
	valid := heard(1, "SAS1", started)
	for _, line := range []string{
		`{`, `null`, heard(-1, "SAS1", started),
		strings.Replace(valid, "received", "other", 1), strings.Replace(valid, "released", "<b>", 1),
		strings.Replace(valid, "118105000", "-1", 1), strings.Replace(valid, `"line"`, `"row"`, 1),
		strings.Replace(valid, fmt.Sprint(started+2000), fmt.Sprint(started-1), 1),
	} {
		require.Equal(t, 400, put(more, transmissionsBody(line)), line)
	}
	// A clock that was ahead when the session started, and lines that cannot belong to it.
	require.Equal(t, 204, put(more, transmissionsBody(heard(600, "SAS1", started-301_000), heard(601, "SAS2", started-60_000),
		heard(602, "SAS3", time.Now().Add(time.Hour).UnixMilli()))))
	kept := readAudio(t, store, recordingID, "1234567").Transmissions
	require.Len(t, kept, 1)
	require.Equal(t, "SAS2", kept[0].Callsign)
	lines := make([]string, 501)
	for i := range lines {
		lines[i] = heard(i, "SAS1", started)
	}
	require.Equal(t, 400, put(more, transmissionsBody(lines...)))
	require.Equal(t, 204, put(more, transmissionsBody(lines[:500]...)))
	require.Zero(t, countRows(t, pool, "controller_recording_audio"))
	require.Equal(t, 501, countRows(t, pool, "controller_recording_transmissions"))
}

func TestPostgresARecordingHasRoomForLimitedAudio(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	sound := string(opusClip(time.Second))
	put := func(at int64) int {
		return accessRequest(t, store, "PUT", clipPath(recordingID, "received", at), "1234567", sound).Code
	}
	require.Equal(t, 204, put(started))
	store.audioBytes = int64(2*len(sound) + 1)
	require.Equal(t, 204, put(started+1))
	require.Equal(t, 413, put(started+2))
	// What is there can still be repeated.
	require.Equal(t, 204, put(started))
	require.Equal(t, 2, countRows(t, pool, "controller_recording_audio"))

	_, err := pool.Exec(ctx, `INSERT INTO controller_recording_transmissions SELECT $1,g,'received',NULL,'{}',$2,$2,'released' FROM generate_series(1,$3::int) g`,
		recordingID, started, maxTransmissions)
	require.NoError(t, err)
	more := "/recordings/" + recordingID + "/audio/transmissions"
	require.Equal(t, 413, accessRequest(t, store, "PUT", more, "1234567", transmissionsBody(heard(0, "SAS1", started))).Code)
	require.Equal(t, 204, accessRequest(t, store, "PUT", more, "1234567", transmissionsBody(heard(1, "SAS1", started))).Code)
}

func TestPostgresAudioExpiresThirtyDaysAfterTheSession(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	audioSession(t, pool, otherRecordingID)
	// Still open: it lasts until its last checkpoint and its last batch are old.
	_, err := pool.Exec(ctx, `UPDATE controller_recordings SET ended_at=NULL,updated_at=now()+interval '2 days' WHERE id=$1`, otherRecordingID)
	require.NoError(t, err)
	for _, id := range []string{recordingID, otherRecordingID} {
		require.Equal(t, http.StatusNoContent, accessRequest(t, store, "PUT", clipPath(id, "received", started), "1234567", string(opusClip(time.Second))).Code)
		require.Equal(t, http.StatusNoContent, accessRequest(t, store, "PUT", "/recordings/"+id+"/audio/transmissions", "1234567", transmissionsBody(heard(1, "SAS1", started))).Code)
	}
	expire := func(at time.Time) int {
		store.now = func() time.Time { return at }
		removed, err := store.expireAudio(ctx, 0)
		require.NoError(t, err)
		return removed
	}
	ended := time.UnixMilli(started + 50*60_000)
	require.Zero(t, expire(ended.Add(audioLifetime)))
	require.Equal(t, 1, expire(ended.Add(audioLifetime+time.Millisecond)))
	require.Empty(t, readAudio(t, store, recordingID, "1234567").Clips)
	require.Empty(t, readAudio(t, store, recordingID, "1234567").Transmissions)
	require.Len(t, readAudio(t, store, otherRecordingID, "1234567").Clips, 1)
	// The rest of the session stays, and late audio is not stored again.
	require.Equal(t, 2, countRows(t, pool, "controller_recordings"))
	require.Equal(t, 410, accessRequest(t, store, "PUT", clipPath(recordingID, "received", started), "1234567", string(opusClip(time.Second))).Code)
	require.Equal(t, 1, expire(ended.Add(audioLifetime+3*24*time.Hour)))
	require.Zero(t, countRows(t, pool, "controller_recording_audio"))
	require.Zero(t, countRows(t, pool, "controller_recording_transmissions"))
}

func TestPostgresAControllerHasRoomForLimitedAudio(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	sound := string(opusClip(time.Second))
	put := func(id, cid string) int {
		return accessRequest(t, store, "PUT", clipPath(id, "received", started), cid, sound).Code
	}
	store.ownerAudioBytes = int64(2*len(sound) + 1)
	for _, id := range []string{"77777777-7777-4777-8777-777777777777", "88888888-8888-4888-8888-888888888888"} {
		audioSession(t, pool, id)
		require.Equal(t, 204, put(id, "1234567"))
	}
	require.Equal(t, 413, put(recordingID, "1234567"))
	// It is their own limit, and the audio of a deleted session makes room again.
	storeRecording(t, pool, otherRecordingID, "7654321", "EKCH_B_APP", started, started+1000)
	require.Equal(t, 204, put(otherRecordingID, "7654321"))
	require.NoError(t, store.Delete(ctx, "1234567", "77777777-7777-4777-8777-777777777777"))
	require.Equal(t, 204, put(recordingID, "1234567"))
}

func TestPostgresAudioExpiryPassesOverARecordingThatFails(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	storeRecording(t, pool, otherRecordingID, "1234567", "EKCH_A_APP", started+1, started+50*60_000)
	for _, id := range []string{recordingID, otherRecordingID} {
		require.Equal(t, 204, accessRequest(t, store, "PUT", clipPath(id, "received", started+1), "1234567", string(opusClip(time.Second))).Code)
	}
	_, err := pool.Exec(ctx, `CREATE FUNCTION refuse() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$ LANGUAGE plpgsql;
        CREATE TRIGGER refuse BEFORE DELETE ON controller_recording_audio FOR EACH ROW WHEN (OLD.recording_id='`+recordingID+`') EXECUTE FUNCTION refuse()`)
	require.NoError(t, err)
	store.now = func() time.Time { return time.Now().Add(audioLifetime + time.Hour) }
	removed, err := store.expireAudio(ctx, 0)
	require.ErrorContains(t, err, recordingID)
	require.Equal(t, 1, removed)
	// It is tried again next time.
	_, err = pool.Exec(ctx, `DROP TRIGGER refuse ON controller_recording_audio`)
	require.NoError(t, err)
	removed, err = store.expireAudio(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Zero(t, countRows(t, pool, "controller_recording_audio"))
}

// A session can go on after it was listed as old, when its plugin comes back.
func TestPostgresAudioExpiryLeavesASessionThatWentOn(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	storeRecording(t, pool, otherRecordingID, "1234567", "EKCH_A_APP", started+1, started+50*60_000)
	for _, id := range []string{recordingID, otherRecordingID} {
		require.Equal(t, 204, accessRequest(t, store, "PUT", clipPath(id, "received", started+1), "1234567", string(opusClip(time.Second))).Code)
	}
	// Removing the first one's audio is when the second one goes on.
	_, err := pool.Exec(ctx, `CREATE FUNCTION go_on() RETURNS trigger AS $$ BEGIN
            UPDATE controller_recordings SET ended_at=captured_through+5184000000 WHERE id='`+otherRecordingID+`'; RETURN OLD; END $$ LANGUAGE plpgsql;
        CREATE TRIGGER go_on BEFORE DELETE ON controller_recording_audio FOR EACH ROW WHEN (OLD.recording_id='`+recordingID+`') EXECUTE FUNCTION go_on()`)
	require.NoError(t, err)
	store.now = func() time.Time { return time.Now().Add(audioLifetime + time.Hour) }
	removed, err := store.expireAudio(ctx, 0)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Empty(t, readAudio(t, store, recordingID, "1234567").Clips)
	require.Len(t, readAudio(t, store, otherRecordingID, "1234567").Clips, 1)
}

// Audio that arrives while its recording is being deleted must not outlive it.
func TestPostgresAudioAndDeletionAtOnce(t *testing.T) {
	pool, _ := testdata.SetupTestDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	started := audioSession(t, pool, recordingID)
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			code := accessRequest(t, store, "PUT", clipPath(recordingID, "received", started+int64(i)), "1234567", string(opusClip(time.Second))).Code
			if code != 204 && code != 410 {
				t.Errorf("status %d", code)
			}
		})
	}
	group.Go(func() {
		if err := store.Delete(ctx, "1234567", recordingID); err != nil {
			t.Error(err)
		}
	})
	group.Wait()
	require.Zero(t, countRows(t, pool, "controller_recording_audio"))
}
