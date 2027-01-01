# FlightStrips playback and controller session recordings

Issues: https://github.com/flightstrips/FlightStrips/issues/1361 (unified playback),
https://github.com/flightstrips/FlightStrips/issues/1355 (automatic capture),
https://github.com/flightstrips/FlightStrips/issues/1362 (board replay),
https://github.com/flightstrips/FlightStrips/issues/1363 (external uploads).

With the API enabled, the EuroScope plugin captures the sessions of signed-in LIVE
controllers above observer level on a direct connection, and asks whether to record
them (see [Asking the controller](#asking-the-controller)). Until they say yes, a
session is [unsaved](#unsaved-sessions). In a multi-screen setup,
only the primary EuroScope instance records. Opening or closing a proxy client
leaves the primary recording running.

Switching to proxy mode, logging out, disconnecting, changing controllers or
accounts, or entering an exercise closes the recording. Long connections rotate
after 47 hours. Playback and SWEATBOX are excluded. Session recordings contain no
audio; radio audio is a separate, optional recording that stays on the
controller's PC unless they also choose to upload it (see [Radio audio](#radio-audio)).

The initial SDK radar-target sweep and unfiltered position callbacks include all
radar targets available to EuroScope, independently of FlightStrips airport,
membership, controller-range and strip-admission filters. Targets leaving the SDK
collection generate disconnect events within five seconds. Flight plans and
controller-assigned fields use unfiltered SDK callbacks. SDK handles stay on the
EuroScope thread; disk persistence and HTTP use separate workers.

Accepted public FlightStrips replacement states and broadcasts are journaled by
the backend for authenticated online LIVE controller memberships, including other
controllers' edits, EuroScope changes, CDM/stand workers and initial strip/tactical
state. The journal preserves changes while uploads are delayed and after an
airport session is deleted. Downloads combine that journal with the controller's
radar capture within its recorded time interval. Auth messages, arbitrary/private
messages, VACS and delivery results are excluded. Operational event types are an
explicit allowlist. Credentials (tokens, secrets, authorization), email, local IP
addresses, private messages and VACS data are removed recursively. CIDs and
attribution fields (for example who created an AMAN gap or decided a request) are
kept, so a replay shows who made each change.

## Asking the controller

Issue: https://github.com/flightstrips/FlightStrips/issues/1644.

The plugin asks in a window on every radar screen, also while its panel is minimized or
closed. It does not block EuroScope, and no answer means no.

- **Record this session?** appears once the server has answered that the session is unsaved.
  **Record** saves it from its start. Unsaved sessions before it in the same time online, for
  example from before EuroScope restarted, are saved with it only if the question mentioned
  them; otherwise they are asked about later. **Not now** leaves all of them unsaved. Either answer covers the
  time online: until the controller is disconnected for over 10 minutes, another controller
  signs in or EuroScope restarts.
- **Save your session?** appears 15 seconds after an unsaved session ended, only while
  disconnected, so never while controlling. **Save** uploads it. **Discard** deletes it here and on the server, with its radio audio. **Later** asks again
  when EuroScope next starts, as does closing EuroScope. Sessions less than 10 minutes apart are
  one question, and connecting again withdraws it until that session ends too.

Answers about ended sessions, and a save that cannot be completed at once, are stored as an
empty file, `saved` or `discarded`, in the session's folder. They are carried out at the next
contact with the server, also after a crash. A discard counts as done only on the API's own
answer, not on a proxy's 404. The plugin asks nothing on proxy instances, as
an observer, in SWEATBOX or in playback, and nothing about sessions the server could not be
asked about. What is asked is decided in `RecordingQuestion.cpp`.

## The recording icon

Issue: https://github.com/flightstrips/FlightStrips/issues/1658.

While there is a session that could be recorded, the title bar of the plugin panel has a
record button, also when the panel is minimized: a ring with a red center while the session is
recorded, with "REC" beside it, crossed out while it is not. It opens a window to stop or start recording, so that one
accidental click does neither. Starting while the session is unsaved records it from its start,
and saves the unsaved sessions before it, as long as each break was under 10 minutes.

Stopping ends the recording as a disconnect does. Radar and radio audio are no longer captured,
and the recording stays as it is. Starting again makes a new recording. The choice lasts as long
as EuroScope runs and the controller is connected to the network; a reconnect within 10 minutes,
another position, observing or signing out of the plugin does not change it. Strip activity after a stop belongs to no recording and is removed after two days,
unless an earlier recording without an end still covers it.

## Radio audio

Issue: https://github.com/flightstrips/FlightStrips/issues/1647.

Off by default. The controller turns it on with **Record radio audio** under
**Settings** in the plugin panel (`[recordings] radio_audio` in the plugin's user settings). It then
follows the session, recorded or unsaved: it starts and ends with it. Uploading it is a
[separate choice](#upload), and only happens for a recorded session.
It needs Windows 11; the plugin still loads on older versions.

- **Received:** WASAPI process loopback of `trackaudio.exe` and its child
  processes, so other programs' sound is not included. Silence is not stored.
- **Transmitted:** the plugin opens the microphone TrackAudio has in use, in
  shared mode, while TrackAudio is connected to voice. Audio is kept only between
  TrackAudio's `kTxBegin` and `kTxEnd`; everything else is dropped in memory. Each
  press is cut to its exact end before it is written. When it is uncertain whether
  audio was captured during the press, it is dropped. A lost connection, lost
  voice, an unreadable message or 120 seconds of push-to-talk also end it, and only
  a new press starts it again. The sound has no radio effect.
- **TrackAudio:** the plugin reads events from `ws://127.0.0.1:49080/ws` and sends
  only `kGetStationStates` and `kGetVoiceConnectedState`. It does not read or
  change TrackAudio's settings.

Files are written to `session-audio/<CID>/<recording ID>/` beside the plugin, in
16-bit mono WAV at 48 kHz (about 5.8 MB per minute of sound):

- `received-<time>.wav`, at most about 5 minutes each;
- `transmitted-<time>.wav`, one per press;
- `index.jsonl`, with one `session`, `audio` or `transmission` object per line. A
  transmission has its direction, start, end, frequencies, why it ended and, when
  received, the callsign.

Times are epoch milliseconds on the same clock as the session's radar data.
Audio is deleted when the controller discards the session in the plugin, and otherwise
30 days after the session's last audio was written. For the latter, the plugin
checks when it starts and every six hours while it runs, also when the setting is
off. Recording stops when less than
2 GiB is free.

### Upload

Also off by default, and separate from recording: **Upload radio audio** under **Settings** in
the plugin panel (`[recordings] upload_radio_audio`). `RadioAudioUploader` then sends the running session's files
to the server as they are completed, for [stored radio audio](#stored-radio-audio):

- It works from the files above, on its own thread, and compresses each to mono Ogg Opus at about
  24 kbit/s in memory. libopus is linked into the plugin; there is no extra program or file.
- `upload.json` in the session's folder permits the upload and remembers how far it has come.
  Without it nothing is sent. It is made only for the session that runs while uploading is on, so
  older sessions are never sent. Audio from before uploading was turned on is skipped.
- Turning it off breaks off the request in progress and closes every `upload.json`. If one cannot be
  written, that is tried again and nothing is sent until all are closed. What was still waiting is
  not sent when it is turned on again. What the server already has stays there.
- Several EuroScopes can share the folder. Each sends the sessions it recorded, and others once their
  `index.jsonl` has been untouched for 10 minutes, such as after a restart. Turning it off in one also
  closes the sessions of the others, but each follows its own switch for a session that starts later.
- When the controller stops the session recording, what was recorded until then is still sent. A session
  that starts while another request is in progress gets its `upload.json` when that request ends. If
  EuroScope closes before that, its audio is not sent.
- Only sessions of the signed-in controller are sent, also after a restart of EuroScope.
- The plugin first sends an empty list of transmissions. The server answers 404 until the session is
  saved, and until then none of its audio leaves the PC. Each session is tried again after 1 second
  to 1 minute. 410 and 413 end the upload of that session, and a file refused with 400 is skipped.
- After a crash, files that did not reach `index.jsonl` are added to it and sent once they have been
  untouched for 10 minutes.

Uploading never deletes or changes the WAV files: the 30 days above still apply to them.

## Configuration

Apply migrations `0069` to `0079`, `0081` and `0082` through the normal migration command before
running the updated backend. PostgreSQL stores metadata, ordered batch digests,
radar events and the operational journal. Radar is stored in zstd-compressed
chunks: a recording in progress keeps a short raw tail that is compacted every
2,000 reports and when it ends, and uploads are written straight to chunks of up
to 5,000 reports. The sqlc models include the new tables. No external storage
service or audio service is required, also for [stored audio](#stored-radio-audio). Back up these
tables with the application's PostgreSQL data, and keep in mind that a backup holds stored audio
for as long as the backup itself is kept. Recordings are removed after 365 days
(see [Retention](#retention)).

The plugin reuses `[api] enabled` and `baseurl`. For example,
`wss://api.flightstrips.dk/euroscopeEvents` uploads to
`https://api.flightstrips.dk/api/recordings/...`. Plain HTTP is permitted only for
localhost/127.0.0.1 development. The plugin obtains current bearer tokens from the
existing `AuthenticationService`; tokens are never written to recording files.
Recording spool files live beside the plugin under `session-recordings/<CID>/`, and
those of [unsaved sessions](#unsaved-sessions) under `unsaved-session-recordings/<CID>/`.
These directories must be writable and should remain outside source control.

For ESplayback, configure the FlightStrips API origin independently of its hosting
origin. Register an Auth0 SPA client at the existing `auth.flightstrips.dk` tenant,
using the VATSIM connection and API audience `backend`. Add the actual ESplayback
callback URL, logout URL and allowed web origin at
`https://playback.flightstrips.dk`, plus their local development equivalents
(typically `http://localhost:5173`). The existing Auth0 action must issue the
`vatsim/cid` and `vatsim/rating` access-token claims, as for FlightStrips. Reuse an
existing SPA registration only if those URLs are already authorized. No client
secret belongs in a browser build. Existing API CORS middleware permits bearer
Authorization from ESplayback and localhost; its existing behavior is preserved.
No production registration/configuration/deployment was performed by this change.
The PMTiles host must also allow `https://playback.flightstrips.dk` in its CORS
policy, including range requests and exposed `ETag`/`Content-Range` headers.
Read-only rollout verification found that the existing policy authorizes the
former ESplayback origin but rejects the new playback origin. Update that policy
before activating the prepared hostname route.

Every controller who signs in can ask another controller for read access to their
recordings; the owner alone decides. No server setting limits this.
`RECORDING_REVIEWER_CIDS` from earlier versions is ignored and can be removed from
the infrastructure stack. Remove it only once no replica runs a version that reads
it: there, an empty list turns shared access off. Until every replica is replaced,
the old ones keep enforcing the list, so requests, approvals, lists, downloads and live
follows of controllers who are not on it succeed or fail depending on the replica.

The server does not limit how many controllers someone asks or how often.

## Consumer API (bearer authentication)

`GET /api/recordings` returns
`{recordings:[{id,name,startedAt,endedAt,status,aircraftCount,eventCount}],owner}`.
`owner` is the CID whose library this is; a client viewing another
controller's sessions refuses a list whose `owner` is missing or different, so
a backend that ignores `?owner=` can never show the reviewer's own sessions
under someone else's CID. Times are epoch milliseconds; `endedAt` is nullable. Status is `recording`,
`complete` or `interrupted`. The newest 100 recordings are returned by default;
`?limit=1..100&before=<startedAt>,<id>` retrieves the rows after that one in the
list order (`startedAt` newest first, then `id`), so rows added or deleted above it
never shift the next page; the row named need not exist any more. `startedAt` is in
milliseconds and `id` is a uuid (any case; it is compared lowercased). A malformed or
repeated `before`, or `before` together with a non-zero `offset`, is a 400; a store
that cannot continue after a row answers 501. `?offset=N` still works. Counts include
the whole available archive; aircraft count counts distinct position callsigns.

`GET /api/recordings/{id}` returns
`{version:1,id,name,startedAt,endedAt,controllerCallsign,events:[...]}` in a single
download, sorted by timestamp and a stable source/event order. There is no event
pagination. The response is gzip-compressed when the client accepts it. It never loads another owner's recording; absent and wrong-owner IDs
both return 404. Recording responses use `Cache-Control: private, no-store`.

`GET /api/recordings/{id}/live?cursor=C` returns only what an earlier read did not:
`{version:1,id,name,startedAt,endedAt,controllerCallsign,source,status,capturedThrough,events,cursor,more,pending,serverTime}`.
Omit `cursor` for the first read; pass the returned `cursor` (opaque) to the next.
`serverTime` is the server's clock (epoch ms) read after the page's first query, so
waiting for a database connection does not make it lag; the player measures
the age of `endedAt` and `capturedThrough` against it, not the browser's clock.
`more` means the page was cut short and the next page is ready now: radar pages
hold at most 20,000 reports and activity pages at most about 2,000 journal rows,
cut between timestamps (more than a page of rows in one millisecond comes as one
page; the row limit does not bound bytes, so a page of board snapshots can be large,
never larger than the download). Rows that committed late inside an earlier window
come first and are paged too, in transaction order, so a long transaction that held
many rows back cannot make one huge page. Owner checks, 404s, gzip and cache headers
match the download. An invalid cursor or a malformed query string is 400. A cursor
that no longer matches the recording is 409 with its own message (`live cursor no
longer matches this recording`): from another copy of the recording (the id was
deleted and uploaded or imported again), ahead of the stored reports, past the
recording's checkpoint, or ahead of the database's transaction ids (a cursor from
before a restore). The player stops following and asks for the recording to be
opened again. Cursors are version 2 and
name the copy they belong to: the start of an imported recording's digest, or `p` for
one the plugin records (its id is never reused), so no migration is needed. A
version 1 cursor from before this change is 400, which the player treats the same way.

The cursor counts radar reports in storage order, chunks then tail, which
compaction keeps. Journal rows are not written in id or timestamp order (the
archiver stamps activity when it is published and writes it later), so each row
records its writing transaction (migration 0074). A read returns only rows whose
transaction is older than its snapshot's xmin; a row committed late, even with an
earlier timestamp, arrives on a later read and is never skipped or repeated.
The xmin covers every transaction holding a transaction id in the whole Postgres
cluster, not just this database: a long or idle-in-transaction session anywhere
delays journal rows on live reads until it ends (downloads are unaffected). Set
`idle_in_transaction_session_timeout` (for example `5min`) on the server so a leaked
session cannot hold live delivery back indefinitely. As in a download, activity
after `capturedThrough` waits until the plugin's uploads cover it.

`pending` is true when this read's snapshot holds stored activity inside the
returned window back (its transaction is not yet older than xmin), or when the
archiver of the backend that answered still has accepted activity at or before
`capturedThrough` queued for writing. The queue is checked before the read takes its
snapshot: a job that leaves the queue before the check has committed and is in the
snapshot, and one still queued at the check makes the read `pending`. The read takes
its clock reading before it looks at the queue, and the archiver stamps each job's
acceptance time (the activity's journal time) while holding the queue's lock, so
activity accepted after the check is stamped no earlier than the check. `pending` also
stays set while the check's time has not passed `capturedThrough` (a plugin clock
slightly ahead of the server's). The archiver's queue lives in memory, so with
more than one backend replica a read cannot see what another replica has queued; it
then relies on the settle reads below. A recording that had already ended when it
was opened (its `endedAt` more than 30 seconds before `serverTime`) and is not
`pending` opens as a replay at once, without further reads. Once a client following a
recording sees `endedAt`, it reads at least twice more, five seconds apart, and keeps
reading while `pending` is set, so activity committed just before or after the end
still arrives. Activity the archiver writes after that (it writes in one worker,
normally within a second) shows only when the session is opened again. Journal
reads plan each query with its real values (`plan_cache_mode = force_custom_plan`,
set in the read's first statement), so pgx's reused prepared statements cannot fall
back to a generic plan that scans the session's whole journal instead of the `xact`
index. A caught-up read costs about six queries.

Live reads need Postgres 13 or later (`xid8`, `pg_current_xact_id()`); production
runs 14. Migration 0074 only adds the nullable column and its default, a catalog
change, under `lock_timeout = 2s`: if a long download holds the journal, the deploy
fails fast instead of blocking journal writes while it queues, and can be run again.
Journal writes queue behind the waiting lock request for up to those 2 s, well inside
the archiver's 5 s write limit. Migration 0075 uses the same timeout for its lock.
Migration 0075 builds the partial `xact` index separately. The runner wraps each
migration in a transaction, so it cannot use `CONCURRENTLY`; the build holds a SHARE
lock that lets reads and downloads continue but makes journal writes wait for one
scan of the table (about a second for 4M rows on a warm cache). Activity the
archiver cannot write within its 5 s limit is dropped and logged, so apply it
outside busy hours on a large journal. Live reads work before 0075, only slower.
After restoring a dump into a new cluster, journal rows keep transaction ids
from the old cluster, which may be ahead of the new one: run
`UPDATE controller_activity_journal SET xact = NULL` and
`UPDATE controller_activity_chunks SET max_xact = NULL` after the restore, so live reads
treat them as long committed, and open sessions followed live again. Run `ANALYZE`
after a restore as well.

Pages are ordered like the download within themselves (time, snapshot first, then
journal id); across pages, late rows come after earlier pages. The player places late activity at its recorded time, and the
strip board puts a late snapshot before changes at the same instant and after
snapshots it already has at that instant, so a seek restores the last one, as in a
download. A radar report
or disconnect older than one already received (an upload retry, a late batch) makes
the player rebuild the tracks from every radar event in time order, so the result
equals a download: a late report joins the connection it belongs to and a late
disconnect splits its track. Track ids count connections per callsign
(`CALLSIGN#n`, the same in a download), and after a rebuild a selected or followed
aircraft and a picked separation pair move to the new track of the same callsign that
holds the old track's newest report (else the one sharing most of its time span); they
clear only if the aircraft is gone. Reports a rebuild drops as malformed are counted
once. A rebuild of a 3-hour session takes
about 50–150 ms; the plugin's timestamps never go backwards within a recording, so
it only happens after an out-of-order upload. Late activity that shares a
millisecond with activity already received is placed after it, while a download
orders same-millisecond rows by snapshot first, then id; only the player's activity
list shows the difference (the strip board orders snapshots itself, as above).

The player follows a session the library lists as being recorded, and one listed as
interrupted (its plugin stopped uploading; it may resume) that saved data in the last
ten minutes; an older interrupted session opens as a normal replay at its first
report. It opens a followed session at the newest
data, playing and following live, and polls every five seconds (every 30 seconds
while the recording shows as interrupted, when the Live control reads Paused, until
it has saved nothing for ten minutes and plays as a normal replay;
backing off to a minute after errors; not at all while the tab is hidden, which also
pauses between the pages of a long catch-up). A read that gets no answer within 30
seconds, including a response body that stalls, is abandoned and retried like an
error; each consecutive timeout doubles the next deadline, up to two minutes, so a
slow link can still finish a large page. A recording interrupted for ten minutes is still followed while the server
reports `pending`. New data
extends the timeline and the strip board without moving the playhead or the map view
(the map is framed only when a session opens). While
following live, the playhead stays on the newest data whatever the speed, and after
a hidden tab or a slow update it jumps to it. Pausing, scrubbing, or seeking or
skipping back leaves the live edge; Go live returns to it, and playback that catches
up with the end follows again. When the plugin ends the recording and the session
has settled, it becomes a normal replay; the notice says whether the controller ended
it, it had already ended when opened, or it was interrupted. The library list
refreshes itself every 30 seconds while it is shown and when the window regains focus
(at most every five seconds), quietly (no busy
controls and no alert if a refresh fails), and marks sessions being recorded as
Live. List pages continue after a row (`before`), never at an offset, so rows added
or deleted elsewhere above a page cannot make it skip or repeat a row. A refresh
re-reads every row already loaded from the top (up to ten pages) and reads one row past
them; if a page ends exactly on the oldest loaded row, that row past it is asked for on
its own, even after the tenth page. So a session further down, the last loaded one
included, shows its current status, one deleted elsewhere leaves, one imported in
between appears, one imported below the end makes Load older sessions appear, and the
list keeps its length: the row read past it only tells whether older sessions exist.
New sessions at the top lengthen the list instead of pushing loaded rows out. Within
the range a read covered, the server's rows are the truth: a shown row it no longer
lists is removed and a new one is added. When a refresh stops at its page limit
before the oldest loaded row, the rows below stay shown, unconfirmed, and Load older
sessions is offered. Load older sessions continues after the last confirmed
row; the pages it loads confirm or remove the unconfirmed rows they cover. If a page
holds only rows already shown, it reads on until a new one arrives. When nine pages
pass without one, its tenth request continues after the oldest row shown instead, so
each click adds sessions while older ones exist; the rows it skipped stay shown,
unconfirmed, and the next click continues confirming them. While unconfirmed rows
remain, Load older sessions stays offered. A page that does not start after the row it
was asked to continue after means the server ignored `before` (a backend older than the
player): the request fails with "The recording server is out of date; refresh later."
and the list stays as it was, and a row id is never shown twice. Merged
rows keep the server's order (ids compare as lowercase hex, the server's uuid order).
A refresh still running when the next one is due is left to finish, unless it has
run for more than a minute (presumed stuck), when it is started again; Refresh and
Load older sessions replace it. The server computes the per-row counts of a list
page only for the rows that page returns. Each update builds a new session snapshot. The track index, traffic density,
holds and the map update with it; runway use, assignments, movements and the
separation context follow at most every 20 seconds, and the separation scan at most
once a minute (a new context alone does not restart it), keeping its previous result
on screen while it runs again. Between context updates, a new aircraft still gets the
aerodrome references already known for its airports, so the aerodrome exclusion
applies to it at once. The previous result is released when the session closes (for
example on sign-out) or the recording is opened again. Opening the same recording again shows its newest data
at once.

Controllers can delete their own recordings from the playback library through
`DELETE /api/recordings/{id}`; absent and other owners' IDs return 404. Deleting a
plugin recording also removes the activity that no other recording or unsaved session of the
same controller and callsign needs. The ID
is kept as a tombstone: later plugin batches for it are accepted and discarded, so a
plugin that is still recording or recovering never retries forever. Deleting an
uploaded recording and uploading the same file again works: the re-import clears
the tombstone and stores the recording anew. Deleting a recording that is still in
progress cleans the journal up to the moment of deletion; activity journaled later
in that same session is removed after two days (see [Retention](#retention)).

Each event is `{time,type,callsign?,data}`. Positions/disconnects require the
top-level callsign. Position data is
`{lat,lon,altitude,pressureAltitude?,speed,heading,squawk?,flightPlan?}` with true
altitude/pressure altitude in feet, ground speed in knots and heading in degrees.
The SDK documents `GetPressureAltitude()` as true altitude and `GetFlightLevel()`
as standard-pressure altitude in feet. Flight plans contain
`{aircraft?,departure?,destination?,route?,remarks?,cruiseAltitude?}`. Activities
contain `{type,description,...}`; backend changes include sanitized replacement
`state` and `sessionId`. `board_snapshot` carries the complete recorded initial
frontend state, including definition/configuration and layout, with authority
and messages removed; CIDs and attribution keep their recorded values. Its optional `atis` field contains
the cached METAR and arrival/departure ATIS codes. `aman` and `amanCoordination`
contain the current AMAN initialization and coordination projection. Explicit
`null` records an unavailable auxiliary state. Older snapshots restore preceding
recorded replacements from the same airport.
Snapshots are captured at recording start, membership admission, relevant
controller/layout/runway/configuration changes and every 10 minutes while the
controller is online, without requiring an open browser. The periodic snapshots
bound how far the board has to replay after a seek; within a stretch between
snapshots the board also keeps checkpoints of its replayed state, so seeking
backward rebuilds from the nearest checkpoint instead of the snapshot. The board
holds at most 8 stretches of 32 checkpoints, each a full copy of the board data.
Snapshot timestamps are their actual
capture times. Only plugin checkpoints and its final capture time bound a
recording. Backend snapshots enter the journal and become visible when a later
plugin checkpoint covers them; they never extend a recording into another login.
Legacy incomplete
`session_snapshot` events cannot reconstruct a board and are labelled unavailable.

## Activity storage

The journal holds one full copy of each accepted change per controller online, so
live reads can follow it row by row. Every ten minutes the backend moves activity
older than six hours into `controller_activity_chunks` (migration 0077). A chunk
holds each change once, zstd-compressed together with its neighbours, and
`controller_activity_chunk_viewers` lists who may replay which part of it. Copies are
merged only when one transaction wrote the same content for the same time to
different controllers. A chunk holds about 8 MB of uncompressed activity; a batch that
is not full waits for more, up to 48 hours. Each batch is one transaction: a reader
sees its rows either in the journal or in a chunk, never in both. While a batch
writes, live reads hold back new activity as they do for any open transaction, usually
for well under a second. A row that cannot be stored stays in the journal, still
playable, and is logged.

Downloads, live reads and the listing's event counts combine both places. Chunks
never leave the server; only the events listed for the recording's owner and callsign
are returned. Deleting a recording takes the controller out of the viewer rows at once,
so the activity is no longer reachable. The next pass, normally within ten minutes,
rewrites the marked chunks and drops the changes no other controller may replay.
Deletion and compaction take the same advisory lock, so a deletion can wait a few
seconds for a running batch.
A live cursor that may still be owed late rows that have since been moved is answered
with 409, like any cursor that no longer matches.

A backend from before migration 0077 replays only what is still in the journal. After
a rollback, older sessions keep their radar but show no FlightStrips activity until
the newer backend runs again; the activity itself is kept. The older backend's delete
does not reach chunks, so a recording deleted during a rollback leaves its compacted
activity stored, and visible to the same controller in another recording that covers
the same time. Avoid deleting recordings until the newer backend runs again.

An existing journal is worked through in the background after the first deploy, at
one to several hours per ten million rows, depending on their size. PostgreSQL reuses the freed space but does not
return it to the operating system. To shrink the files once the backlog is done, run
`VACUUM FULL controller_activity_journal` outside busy hours. It blocks the journal
while it runs, so activity recorded in that time is lost after the archiver's 5 s limit,
and needs free disk space for the rows that remain. Check progress with
`SELECT count(*) FROM controller_activity_journal`.

## Packed radar

Radar is first stored as JSON in compressed chunks. 30 days after the session ended,
or for an uploaded log after its latest upload, the backend can rewrite it in a packed
form. It keeps the text of repeated reports once and stores each number as the
difference from what the same aircraft's previous reports predict. Nothing is rounded:
each new chunk is read back and compared with the original, byte for byte, before it
replaces it. A session stays in this form until it is removed after 365 days.
FlightStrips activity is already stored compactly (see
[Activity storage](#activity-storage)) and does not change.

In tests with simulated traffic, packed radar took about a quarter of the space when
coordinates had five or six decimals, and about half when they had full precision,
because their last digits are noise that cannot be compressed. It read back faster
than JSON in both cases.

Packing is off until `RECORDING_PACK_OLD_SESSIONS=true` is set, in production in the
infrastructure stack. Backends with migration 0078 read both forms, whether or not the
variable is set. Older ones fail to open a session with packed radar, so first
deploy this version, and turn packing on only once a rollback past it is ruled out.
Turning it off again stops the conversion; packed sessions stay readable.

An hourly pass converts up to 25,000 reports per transaction. PostgreSQL reuses the
freed space but does not return it to the operating system. A recording that cannot be
converted is left as it is and logged each hour. To see what packing saves:

```sql
SELECT packed, count(*) AS chunks, pg_size_pretty(sum(raw_bytes)) AS as_json,
       pg_size_pretty(sum(octet_length(events))) AS stored
FROM controller_recording_chunks GROUP BY packed;
```

## Retention

A session recorded by the plugin is kept for 365 days from its end. One that never
ended is kept until both its last checkpoint and its last received batch are that old.
Both the end and the checkpoint come from the clock of the controller's computer.
An uploaded log is kept for 365 days from its latest upload, however old its content
is: uploading the same log again renews it, or stores it anew once removed. The backend
looks for expired sessions every hour and removes them one at a time. A session that was
not saved is kept for 30 days instead (see [Unsaved sessions](#unsaved-sessions)). Each leaves a
tombstone, as a deletion does, so a plugin that still holds data for it has that data
accepted and discarded. Tombstones hold only the id, the owner's CID and the time, and
are kept.

Activity that none of the controller's own recordings can show is removed 48 hours after it
happened, or within the hour after that. It waits because a recording's first upload can
arrive late, for example after a crash or while the plugin cannot upload. This covers controllers whose plugin does not
record, activity after a deleted recording, and what earlier versions stored without a
recording. Activity of an unsaved session stays for as long as that session does.
A recording or unsaved session without an end counts as covering 48 hours from its start, because a
delayed upload may still extend it. If the first upload of a session that was not
registered as unsaved arrives more than 48 hours late, its older FlightStrips activity is gone; its radar is complete.

Activity of an expired or deleted recording that no other recording of the controller covers
goes the same way, normally within an hour of the expiry. As a fallback, all activity older
than 365 days plus 48 hours, the longest a session lasts, is removed by its age. That
fallback removes a chunk as a whole.

A removed session can only be restored from a database backup. Expiry follows the
server clock, so a clock set far ahead removes sessions early.

## Turning recording off

Recording is on until a controller turns it off for their CID. The choice covers the
recording of their own sessions; they can still appear in other controllers' recordings.
FlightStrips and the plugin have no control for it yet.

- `GET /api/recordings/setting` returns `{enabled,changedAt}` for the caller. `changedAt` is
  epoch milliseconds, or null while the choice was never changed.
- `PUT /api/recordings/setting` with `{"enabled":true|false}` changes it and returns the same.
  Repeating the current choice changes nothing. An `owner` naming anyone else is a 403.

The backend checks the choice on every write, so it holds for every plugin version and
replica. While it is off, no journal rows or board snapshots are written for that
controller and their plugin's batches are answered with 204 and discarded, before they are
validated and whatever they hold, up to the 2 MiB limit. Turning it off
ends recordings in progress at their last checkpoint. They stay replayable, as do older
ones, and approved access to them is unchanged. All unsaved sessions of the controller are
discarded at once; the request can wait a few seconds for a running compaction. That includes a saved one whose first batch has not arrived; one that is
still uploading ends at its last checkpoint and loses the rest. Activity journaled after that checkpoint,
normally at most ten seconds but more after a crash or while uploads are stuck, belongs to
no recording, so deleting the recording does not remove it.

A session that began before recording was turned back on is not saved, even if it is
uploaded later. An older plugin therefore has to reconnect to start a new recording, and it
keeps saying that recording started while it is off. Until it reconnects, new FlightStrips
activity is journaled again but belongs to no recording. The start comes from the computer's
clock, corrected once the plugin knows the server's; if it is behind and recording is
turned on just before connecting, that session can be discarded. If it is ahead, and none
of the session's uploads arrived while recording was off, the session can be saved.
`changedAt` is rounded up, so a session starting at that time is saved.
Uploading a log by hand works either way.

Migration `0079` adds the choice. A replica from before it does not check the choice, so
do not offer the control until every replica is replaced, and expect recording to
resume for everyone during a rollback.

## Unsaved sessions

A controller can save a session late because its radar waits on their computer and its
FlightStrips activity waits on the server. For that, the plugin registers a session it has
not uploaded. Every session starts like this, unless the controller already chose to record
this time online.

An unsaved session's files are beside the plugin under `unsaved-session-recordings/<CID>/`, not
in `session-recordings`, where earlier plugin versions upload everything they find. It is
written in batches of up to ten seconds, so a crash can lose that much. Saving moves its folder
to `session-recordings`, and it uploads from the start: a running one while the rest is
captured, and before any other backlog. While the folder cannot be moved, for example because
another program has a file open, the session continues in it and the move is tried again, also
after a restart. About every 30 seconds the plugin reports its running session and asks for the
decisions on ended ones. It deletes a discarded session's files, including quarantined ones; if
that session is still running, recording is stopped as with the icon. Without an answer it keeps the files. Sessions captured more than 60 days ago
by the server's clock are deleted whenever the plugin has contact with it, whoever they belong
to: a session can be saved up to 30 days after it ended, and uploaded up to 30 days after that.

All requests act on the caller's own sessions. Approved reviewers cannot see them, and an
`owner` naming anyone else is a 403.

- `PUT /api/recordings/unsaved/{uuid}` with
  `{"scope":"LIVE","controllerCallsign","startedAt","capturedThrough","endedAt"?}` registers a
  session, and repeated, moves its checkpoint. The id is the one its upload will use. The
  rules are those of an upload batch, but there is no `events` field: radar is refused. It
  returns `{status}`, which tells the plugin what to do:
  - `unsaved`: keep the session on the computer;
  - `save`: the controller asked for it to be saved, so upload it from sequence 0;
  - `saved`: a recording of it exists, so continue uploading;
  - `discarded`: delete it. It was discarded, has expired, or recording is turned off.
- `GET /api/recordings/unsaved` returns
  `{sessions:[{id,controllerCallsign,startedAt,capturedThrough,endedAt,saveRequested,expiresAt}]}`,
  newest first, with times in epoch milliseconds.
- `POST /api/recordings/unsaved/{uuid}/save` asks the plugin to upload the session and returns
  `{status}`: `save`, or `saved` if it already is a recording. An unknown session is a 404.
- `DELETE /api/recordings/unsaved/{uuid}` discards it (204, also when repeated). A session that
  is already a recording is a 409; delete the recording instead.

The first registration of a running session stores its opening board, like the first batch of a
recording. While it runs, and its plugin registered it again within the last two minutes, it
also gets the board snapshots taken every 10 minutes. An ended session stays ended. Registering
the same id with another start or callsign is a 409.

The session becomes a recording with its first uploaded batch, whether or not anyone asked for
that through the API. From then on it follows the rules for recordings. While a backlog is
uploading, the library shows the session as being recorded.

Discarding removes the session's activity at once, except what another recording or unsaved
session of the same controller and callsign needs. A session without an end counts as lasting
up to 48 hours here, or only to its last checkpoint if it began before the discarded one.
While an unsaved session is being uploaded, it reaches at least as far as it was registered.
Discarding leaves a tombstone, as a deletion does. Activity that was still waiting to be written at that
moment, or that follows while the controller stays online, is removed after two days, or with
an earlier session without an end that began less than 48 hours before it. The last request
counts: discarding a session that was asked to be saved, but has not started uploading,
discards it. A plugin that is asking the controller must therefore withdraw its question once
the status is `save`.

An unsaved session expires 30 days after its end. One without an end expires 30 days after both
its last checkpoint and its last registration. One that was asked to be saved waits for 30 days
from that request if that is later, because the computer with its radar may be off. Its
activity is removed with it, under the same rules as discarding. Expiry runs every
hour and follows the server clock; the session's own times come from the controller's computer.

Migration `0081` adds the sessions. Number `0080` is not part of recordings. Backends from
before it do not know unsaved sessions and remove their activity after 48 hours. Release a plugin
that registers sessions only once every replica is replaced, and expect a rollback to lose the
older part of their strip history. Their radar is not affected.

## Stored radio audio

Issue: https://github.com/flightstrips/FlightStrips/issues/1653.

A recording can hold its session's radio audio: clips of sound, and a list of the
transmissions in them. They are rows that refer to the recording, so they disappear with it.
Plugins up to 2.11 never upload audio.

All requests act on the caller's own recordings. Approved reviewers can neither list nor hear
audio, and an `owner` naming anyone else is a 403: they were given access to radar and strips,
and audio holds other people's voices.

- `PUT /api/recordings/{uuid}/audio/{clip}` stores one clip (204). `{clip}` is
  `received-<time>` or `transmitted-<time>`, with its start in epoch milliseconds on the
  recording's clock. The body is a complete Ogg Opus file with one mono stream, at most 6 minutes
  and 4 MiB. Its pages, checksums and headers are checked, and its length is taken from it.
- `PUT /api/recordings/{uuid}/audio/transmissions` with
  `{"transmissions":[{"line","direction","callsign"?,"frequencies","startedAt","endedAt","endReason"}]}`
  adds up to 500 transmissions (204). `line` is the place in the computer's own list,
  `direction` is `received` or `transmitted`, and frequencies are in Hz. `endReason` is
  `released`, or why the real end is unknown. A callsign with unusual characters is left out, and
  so is a line from outside the session.
- `GET /api/recordings/{uuid}/audio` returns `{version:1,clips:[{id,stream,startedAt,durationMs}],
  transmissions:[...]}`, by start time. Both lists are empty for a recording without audio. While
  a session is running, both grow.
- `GET /api/recordings/{uuid}/audio/{clip}` returns the sound as `audio/ogg`.

Repeating a clip or a line changes nothing: the first one stays. Audio may arrive in any order
and while the session runs. An upload is answered with:

- 404 if the caller has no such recording. Its radar may still be on its way, so try again later.
  That includes an unsaved session;
- 410 if the audio will never be stored, because the recording was deleted, the controller
  turned recording off, or the session ended more than 30 days ago;
- 413 if it is too large, the recording already has 200 MiB of audio, 20,000 clips or 50,000
  transmissions, or its controller already has 2 GiB of audio in all recordings together;
- 400 if it is not valid, or is a clip from more than 5 minutes before the session or 48 hours after
  its start.

Audio and transmissions are removed 30 days after the session ended. The rest of the recording
stays. One without an end counts as in [Retention](#retention): both its last checkpoint and its
last batch must be that old. This runs every hour and follows the server clock.

The player asks for the list when a controller opens a session of their own, and again every 15
seconds while that session is being recorded. It reads a clip shortly before it is played.

Speech takes about 180 kB per minute of sound at 24 kbit/s. To see how much is stored:

```sql
SELECT count(DISTINCT recording_id) AS recordings, count(*) AS clips,
       pg_size_pretty(sum(octet_length(audio))) AS stored
FROM controller_recording_audio;
```

Migration `0082` only adds tables. Release a plugin that uploads audio once every replica runs this version:
older ones answer 404, and the plugin tries again later. During a rollback audio stays stored, is
removed with its recording, and does not expire until the newer backend runs again.

## Shared access

Any signed-in controller, here the reviewer, asks another controller for access.
That controller, the owner, decides, and the reviewer then reads that controller's recordings. The controller sets how long
an approval lasts, from 1 hour to 90 days. Reading needs an approved grant that
has not expired, which is checked on every
read, so a live follow stops at its next poll after access ends. A complete
session already open in the browser stays on screen until it is closed. Reviewers never append, import or
delete another controller's recordings. Each reviewer download, and the first
read of each live follow, is logged with the reviewer, owner and recording id.

- `GET /api/recordings/access` returns `{enabled,isReviewer,incoming,outgoing}`.
  `incoming` holds the caller's pending requests and approved grants as owner;
  `outgoing` holds every request the caller made as reviewer. Each entry is
  `{cid,status,requestedAt,decidedAt,active,expiresAt,expired}` where `cid` is the other
  controller, `status` is `pending`, `approved`, `declined` or `revoked`, and times
  are epoch milliseconds. `enabled`, `isReviewer` and `active` are always true;
  players from before access was open to everyone need them.
  `expiresAt` is when approved access ends, or null. Access that ran out leaves
  `incoming`; in `outgoing` it has status `revoked` with `expired` true, so
  players from before time limits still offer to ask again.
- `POST /api/recordings/access/requests/{ownerCid}` asks for access and returns
  `{status, created}`. A declined, revoked or expired request becomes pending again;
  pending and approved ones are unchanged. `created` is true when this call made
  the request pending (new, or renewed after a decline, revoke or
  expiry) and false when
  it was already pending or approved. If the owner decides between the two
  statements the server uses, `status` can also be `declined` or `revoked` with
  `created` false: the request was not reopened, and asking again reopens it. There is no
  cooldown after a decline; the owner can decline again. The caller's own CID or
  an invalid CID gets 400; a caller whose account is not a VATSIM CID gets 403.
- `DELETE /api/recordings/access/requests/{ownerCid}` withdraws the reviewer's
  request or grant and returns `{status}` with the status the removed entry had
  (200, or 404 if there is none), so the reviewer learns whether the owner had
  approved it in the meantime.
- `PUT /api/recordings/access/grants/{reviewerCid}` with
  `{"status":"approved"|"declined"|"revoked","requestedAt":ms,"duration":{"value":3,"unit":"days"}}`
  records the owner's decision (204). `duration` is only for approvals: a whole
  number of `hours` (1-2160) or `days` (1-90, 24 hours each), counted from the
  approval. Anything else is a 400. An approval without it (or with `null`), from
  a player opened before time limits were released, lasts 1 day. Approving and
  declining apply to pending requests and need `requestedAt`, the request time from the owner's overview (400 without
  it). If the reviewer withdrew and asked again since the owner loaded the
  overview, the times differ and the decision is refused with 409 ("access
  request changed"), leaving the new request pending for the owner to review.
  Revoking applies to approved grants and ignores `requestedAt`; revoking one
  that already expired succeeds and leaves it expired. Any other change
  returns 409. An unknown request returns 404.
- `GET /api/recordings?owner={ownerCid}` and `GET /api/recordings/{id}?owner={ownerCid}`
  list and download another controller's recordings. Without access the list
  returns 403 and the download 404, the same as a missing recording. A malformed
  `owner` returns 400 on the list and 404 on the download. Uploads, batches and
  deletes always act on the caller's own recordings: an `owner` naming anyone
  else returns 403.
- `GET /api/recordings/{id}/live?owner={ownerCid}&cursor=C` follows another
  controller's recording in progress. Access is checked on every read, before
  the cursor: without it every read is 404, the same as a missing recording,
  so a malformed cursor cannot reveal whether a recording exists. Opened from
  another controller's list, the player names that owner on every poll, so a
  reviewer whose access ends (revoked or expired) is stopped by the next poll with "This session is no longer shared
  with you, or CID X deleted it." Going back to the reviewer's
  own sessions does not stop a session already on screen; it keeps following
  under the reviewer's access.

Migration `0076` adds the end time and gives approvals made before it 7 days. That
includes approvals of CIDs that had been taken off the former reviewer list: they
work again until they end or the owner revokes them. An
approval without an end time gives no access. During a rolling deploy a replica
that still runs the previous version writes approvals without an end, or keeps
the end of an earlier approval of the same reviewer; without one the reviewer has
to ask again. It also keeps ignoring end times until it is replaced, and refuses
approvals from the updated player, so finish releasing the backend before the
player.

## External uploads

`POST /api/recordings/imports/{uuid}` creates a complete private radar recording
for any authenticated VATSIM controller, without a plugin or online membership.
Body: `{version:1,name,startedAt,endedAt,events}`. The browser parses a EuroScope log
locally and the controller chooses its first UTC date. Event types are restricted
to `position` and `disconnect`; board/activity payloads are rejected. The request
limit is 64 MiB, 500,000 events and 48 hours; historical timestamps from 2000 to
now + five minutes are allowed. Names contain 1–160 printable characters. Each
account may retain up to 1,000 imported recordings. Flight-plan cruise altitude
accepts strings or integers and is normalized to a string.

A successful save or identical retry returns 204 with
`Location: /api/recordings/{uuid}`. A changed retry returns 409 and another
owner's ID returns 404. Metadata and all events commit in one transaction.
Imported recordings have `source: "upload"`; automatic recordings use `"plugin"`.
Uploads never join the live activity journal, even if account and dates overlap.
Both sources share the owner-authorized listing and download API.

The integrated player is in `frontend/playback/`, with the passive real strip
board in `frontend/src/playback/`. The board has no WebSocket client and every
store action is a no-op, so it cannot send anything to a live session. It runs
in a same-origin iframe, so this isolation rests on that code rather than on the
board page's `connect-src 'none'` policy alone. The versioned frontend image serves both the
controller and playback hostnames. See `frontend/playback/README.md` for runtime
configuration and rollout prerequisites. No production setup or deployment has
been performed.

## Upload/recovery behavior

The internal plugin API is `PUT /api/recordings/{uuid}/batches/{sequence}`. Its body
is `{scope:"LIVE",startedAt,capturedThrough,controllerCallsign,events,endedAt?,interrupted?}`.
Sequence starts at zero and must be contiguous. The server transaction locks the
recording, compares an existing batch's digest, inserts events and advances the
checkpoint atomically. Exact retries return 204. A batch that arrives after a gap
is answered 412 `expected sequence N`; the plugin re-sends the missing batches from
N onward, replaces any it no longer has with empty placeholder batches, and continues. 409 is reserved for conflicting data:
a changed retry of an accepted sequence or a batch for a closed session. Submitted CID/unknown fields are rejected, and the verified
bearer identity always determines ownership. Requests are limited to 2 MiB and 500
events; the plugin flushes at 250 events/1 MiB or once per UI timer, with ten-second
empty heartbeats. The checkpoint bounds journal playback during delayed uploads.

The disk worker flushes a temporary file before publishing it by rename. Only a
204 response acknowledges/removes a pending batch; the latest acknowledged batch
remains as a recovery checkpoint. Upload retries back off to 60 seconds. Logout
or switching account pauses the previous owner's files until that owner signs in
again. Windows process identity/creation time prevents recovery from closing a
different running EuroScope process's session in a shared spool directory.

After a process crash, the last timer buffer and any not-yet-persisted work may be
lost (normally at most the latest second). Previously persisted batches survive
and upload after restarting/signing in; recovery writes an interrupted terminal
checkpoint using the last persisted capture time. A stale server recording is
shown as interrupted after two minutes without uploads. Disk/HTTP failures are
visible in EuroScope and retain pending files. Files that cannot be read and
batches the server refuses with conflicting data are moved to the spool's
`quarantine` folder, reported once, and uploading continues. An unavailable backend/database cannot journal accepted changes; such
failures are logged. Large finished sessions are materialized as one download
and may require substantial browser/server memory; a session opened live loads
in pages.
The playback hostname's security headers are rendered at container start with
the sign-in origin from `PLAYBACK_OIDC_AUTH_DOMAIN`, the only deployment value
they contain. The container refuses to start unless that value is a bare host
name with an optional port. `PLAYBACK_API_BASE_URL` and `PLAYBACK_PMTILES_URL` are
passed to the player's configuration unchanged. The image's CSP is
`connect-src 'self' https:`, so a deployed container needs https API and basemap
URLs; plain http only works under the Vite dev server, which sends no such headers.
The image must start through its entrypoint, which renders
`/etc/nginx/playback-headers.conf`; nginx started directly fails on the missing
include, and `/etc/nginx` must be writable at start. No live EuroScope/VATSIM
session was connected during automated verification.

## Verification

From `backend`, run `go test ./internal/recordings ./internal/server`, and run
`go test ./internal/frontend -run TestRecordingSink`. Recording database tests use
real PostgreSQL through the existing testcontainers fixture (Docker required).
Existing `internal/services` authentication tests verify JWT signatures/audience.

Run `npm test` from both `frontend/` and `frontend/playback/`. The recording
regressions cover account cleanup, snapshot refresh, external upload conversion
and retries, private pagination, frame isolation, historical clock/seeking, and
following a live session (incremental decoding, late activity, polling, ending).
The live read tests in `internal/recordings/live_test.go` cover compaction and
ending between reads, page cuts and journal rows committed late.
`npm run build:playback-board` in `frontend/` builds the real passive board;
the frontend Docker build compiles all three browser entry points together.

Local browser verification with synthetic recordings exercised explicit log
upload through the real parser worker, radar-only replay without a strip board,
recorded stand changes, forward/backward seeking, airport switching, pause and
speed, reopening the same recording, and sign-out clearing the frame. Desktop
and 320px layouts were inspected. The board keeps a readable viewport and scrolls
horizontally in narrow panes; operational controls are disabled while recorded
text remains available to assistive technology. No live control socket was opened.
The built image was also checked for separate controller/playback host routing,
runtime configuration, board assets, CSP and cache headers.

The portable spool tests need only a C++20 compiler and CMake:
`cmake -S euroscope-plugin/test/recordings -B build-recording-tests`,
`cmake --build build-recording-tests --config Release`, then
`ctest --test-dir build-recording-tests -C Release --output-on-failure`.
The complete plugin uses the repository's normal Windows x86 CMake build.
