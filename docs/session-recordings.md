# FlightStrips playback and controller session recordings

Issues: https://github.com/flightstrips/FlightStrips/issues/1361 (unified playback),
https://github.com/flightstrips/FlightStrips/issues/1355 (automatic capture),
https://github.com/flightstrips/FlightStrips/issues/1362 (board replay),
https://github.com/flightstrips/FlightStrips/issues/1363 (external uploads).

With the API enabled, the EuroScope plugin automatically records signed-in,
online LIVE controllers (direct or proxy connections, facility above observer).
Logout, disconnect, controller/account changes and LIVE/exercise changes close
the recording. Long connections rotate after 47 hours. Playback and SWEATBOX are
excluded. There is no audio capture.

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

## Configuration

Apply migrations `0069` to `0073` through the normal migration command before
running the updated backend. PostgreSQL stores metadata, ordered batch digests,
radar events and the operational journal. Radar is stored in zstd-compressed
chunks: a recording in progress keeps a short raw tail that is compacted every
2,000 reports and when it ends, and uploads are written straight to chunks of up
to 5,000 reports. The sqlc models include the new tables. No external storage
service or audio service is required. Back up these
tables with the application's PostgreSQL data. This version does not automatically
expire recordings or journal data; storage retention needs an operational policy.

The plugin reuses `[api] enabled` and `baseurl`. For example,
`wss://api.flightstrips.dk/euroscopeEvents` uploads to
`https://api.flightstrips.dk/api/recordings/...`. Plain HTTP is permitted only for
localhost/127.0.0.1 development. The plugin obtains current bearer tokens from the
existing `AuthenticationService`; tokens are never written to recording files.
Recording spool files live beside the plugin under `session-recordings/<CID>/`.
That directory must be writable and should remain outside source control.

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

`RECORDING_REVIEWER_CIDS` lists the VATSIM CIDs that may ask controllers for
read access to their recordings, separated by commas or spaces. The backend
refuses to start if an entry is not a CID. Leave it empty to turn reviewer access
off. The backend reads the list when it starts, so a change takes effect with
the redeploy that applies it: once the backend restarts without a CID, that
reviewer's access ends, including sessions controllers had already approved.
During a rolling deploy, replicas still running keep the old list until they are
replaced. The controllers' stored approvals stay, so listing the CID again
restores the access they approved. In production the variable belongs in the
infrastructure stack.

## Consumer API (bearer authentication)

`GET /api/recordings` returns
`{recordings:[{id,name,startedAt,endedAt,status,aircraftCount,eventCount}],owner}`.
`owner` is the CID whose library this is; a client viewing another
controller's sessions refuses a list whose `owner` is missing or different, so
a backend that ignores `?owner=` can never show the reviewer's own sessions
under someone else's CID. Times are epoch milliseconds; `endedAt` is nullable. Status is `recording`,
`complete` or `interrupted`. The newest 100 recordings are returned by default;
`?limit=1..100&offset=N` retrieves subsequent pages. Counts include
the whole available archive; aircraft count counts distinct position callsigns.

`GET /api/recordings/{id}` returns
`{version:1,id,name,startedAt,endedAt,controllerCallsign,events:[...]}` in a single
download, sorted by timestamp and a stable source/event order. There is no event
pagination. The response is gzip-compressed when the client accepts it. It never loads another owner's recording; absent and wrong-owner IDs
both return 404. Recording responses use `Cache-Control: private, no-store`.

Controllers can delete their own recordings from the playback library through
`DELETE /api/recordings/{id}`; absent and other owners' IDs return 404. Deleting a
plugin recording also removes the journal rows only that recording covered. The ID
is kept as a tombstone: later plugin batches for it are accepted and discarded, so a
plugin that is still recording or recovering never retries forever. Deleting an
uploaded recording and uploading the same file again works: the re-import clears
the tombstone and stores the recording anew. Deleting a recording that is still in
progress cleans the journal up to the moment of deletion; activity journaled later
in that same session is kept, because the journal has no retention policy yet.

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

## Reviewer access

A listed reviewer asks a controller for access, the controller decides, and the
reviewer then reads that controller's recordings. Reading needs an approved
grant and the reviewer still being listed. Reviewers never append, import or
delete another controller's recordings. Each reviewer download is logged with
the reviewer, owner and recording id.

- `GET /api/recordings/access` returns `{enabled,isReviewer,incoming,outgoing}`.
  `enabled` is false when `RECORDING_REVIEWER_CIDS` is empty: nobody can ask
  for access, though owners still see approved grants they can revoke.
  `incoming` holds the caller's pending requests and approved grants as owner;
  `outgoing` holds every request the caller made as reviewer. Each entry is
  `{cid,status,requestedAt,decidedAt,active}` where `cid` is the other
  controller, `status` is `pending`, `approved`, `declined` or `revoked`, times
  are epoch milliseconds and `active` is false when the reviewer is no longer
  listed. Pending requests from reviewers no longer listed are left out.
- `POST /api/recordings/access/requests/{ownerCid}` asks for access and returns
  `{status, created}`. A declined or revoked request becomes pending again;
  pending and approved ones are unchanged. `created` is true when this call made
  the request pending (new, or renewed after a decline or revoke) and false when
  it was already pending or approved. If the owner decides between the two
  statements the server uses, `status` can also be `declined` or `revoked` with
  `created` false: the request was not reopened, and asking again reopens it. Reviewers are trusted, so there is no cooldown
  after a decline; the owner can decline again. Callers that are not listed get
  403; their own CID or an invalid CID gets 400.
- `DELETE /api/recordings/access/requests/{ownerCid}` withdraws the reviewer's
  request or grant and returns `{status}` with the status the removed entry had
  (200, or 404 if there is none), so the reviewer learns whether the owner had
  approved it in the meantime. It works even after the reviewer is no longer
  listed.
- `PUT /api/recordings/access/grants/{reviewerCid}` with
  `{"status":"approved"|"declined"|"revoked","requestedAt":ms}` records the
  owner's decision (204). Approving and declining apply to pending requests and
  need `requestedAt`, the request time from the owner's overview (400 without
  it). If the reviewer withdrew and asked again since the owner loaded the
  overview, the times differ and the decision is refused with 409 ("access
  request changed"), leaving the new request pending for the owner to review.
  Revoking applies to approved grants and ignores `requestedAt`. Any other change
  returns 409, as does approving a reviewer who is no longer listed. An unknown
  request returns 404.
- `GET /api/recordings?owner={ownerCid}` and `GET /api/recordings/{id}?owner={ownerCid}`
  list and download another controller's recordings. Without access the list
  returns 403 and the download 404, the same as a missing recording. A malformed
  `owner` returns 400 on the list and 404 on the download. Uploads, batches and
  deletes always act on the caller's own recordings: an `owner` naming anyone
  else returns 403.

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
failures are logged. Large sessions are currently materialized as one download
and may require substantial browser/server memory.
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
and retries, private pagination, frame isolation, and historical clock/seeking.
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
