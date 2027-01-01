# FlightStrips playback

Radar and historical FlightStrips boards share one playback timeline at
`https://playback.flightstrips.dk`. This browser package incorporates the
[ESplayback](https://github.com/flightstrips/esplayback) viewer; its MIT licence
is retained in `LICENSE`. The aircraft icons are from
[VATSIM Radar](https://github.com/VATSIM-Radar/vatsim-radar) under CC BY-NC 4.0; see
`src/assets/aircraft/README.md`. The real strip layouts are built from the sibling
FlightStrips frontend, using its existing store and presentation.

## Use

Sign in with VATSIM to open your private server sessions. **My sessions**, **Other
controllers** (request access, open what is shared with you) and **Sharing** (answer
requests, see who has access) are in the menu under your name; the first two also have
buttons in the sidebar. An updated FlightStrips
plugin saves LIVE controller sessions automatically. A recording with full board
snapshots opens radar and the historical strip board together. Play, pause,
speed and seek operate both views; the board also offers recorded-airport and
layout selection. Board controls cannot send live commands. Scroll horizontally
within a narrow board pane to see the remaining bays.

Controllers using other EuroScope setups can choose **My sessions → Upload your
recording**, select a `.txt` log and its first UTC date, and explicitly upload it
to their account. Only normalized radar reports and supported flight-plan fields
are sent. Raw messages, audio and sector files are excluded. Uploaded radar logs
do not acquire unrelated FlightStrips activity or invented strip history.

Local file imports remain available without signing in and are never uploaded
automatically. Server recordings and their viewing preferences stay in memory
and clear on sign-out. Local browser libraries belong to their origin: moving to
the new hostname does not transfer IndexedDB from the former ESplayback hostname.

## Development and verification

From this directory:

```sh
npm ci
cp .env.example .env.local
npm run dev
npm test
npm run build
```

From the parent `frontend/` directory, `npm run build:playback-board` creates the
historical board entry point. Production serves it at `/_strip-board/index.html`.
The player sends recorded events once and clock updates on seeks and during
playback. The frame accepts only its same-origin parent and has no live socket,
authentication, analytics or service-worker bootstrap. Recorded timestamps drive
CDM colours and dated tactical timers, including backward seeks.

The existing frontend Docker image builds both browser packages and the board.
Nginx selects the playback app for `Host: playback.flightstrips.dk`; the main
controller hostname continues to serve the normal frontend. The normal frontend
release therefore versions all three outputs together. CI runs both test suites
and builds all outputs. `npm run build:image` builds that combined image locally.

## Deployment configuration

The container writes `/config.js` from public runtime settings:

| Setting | Purpose |
| --- | --- |
| `PLAYBACK_API_BASE_URL` | Backend origin; defaults to `https://api.flightstrips.dk`. |
| `PLAYBACK_OIDC_AUTH_DOMAIN` | Auth0 authority; defaults to `auth.flightstrips.dk`. |
| `PLAYBACK_OIDC_CLIENT_ID` | Optional SPA client override; defaults to `OIDC_FRONTEND_CLIENT_ID`. |
| `OIDC_AUDIENCE`, `OIDC_CONNECTION` | The existing backend audience and VATSIM connection. |
| `PLAYBACK_PMTILES_URL` | Hosted basemap archive. |

`.env.example` contains equivalent `VITE_*` fallbacks for local development.
No client secret or access token belongs in these settings. Add
`https://playback.flightstrips.dk/` to the SPA's allowed callback and logout URLs,
and `https://playback.flightstrips.dk` to its allowed web origins. Add matching
localhost URLs for development. The container writes the authority into the
`frame-src` of `nginx-headers.conf` at start, so silent sign-in follows
`PLAYBACK_OIDC_AUTH_DOMAIN`.

Allow `https://playback.flightstrips.dk` in the PMTiles host's CORS policy before
activation. Preserve GET/HEAD range requests, allowed request headers and the
exposed `ETag`/`Content-Range` headers used by the archive reader. The former
ESplayback origin being allowed does not authorize the new playback origin.

Apply recording migrations `0069` to `0076` before the updated backend (the runner
applies files by number). Following a session live needs migration `0074` (`0075`
only adds its index) and a backend with `GET /api/recordings/{id}/live`; an older
backend answers 404 there, and the player then opens the session as a download that
does not update. Every signed-in controller can ask for access to another
controller's sessions, and follows shared sessions live too once approved. The controller
sets how long each approval lasts, in hours or days up to 90 days; approvals made
before migration `0076` end 7 days after it runs. Release the backend before the player:
an older backend refuses the player's approvals.
See `../../docs/session-recordings.md`. Release
the backend and frontend before enabling the prepared hostname route in the
authoritative `flightstrips/infrastructure` stack; its frontend image pin must
refer to a release containing this code. Set DNS to the existing proxy and allow
Traefik to issue the certificate. No production settings, DNS, Auth0 application,
image publication or deployment are changed by local builds.

The upload API accepts at most 64 MiB, 500,000 radar events and 48 hours per
recording, with up to 1,000 uploaded recordings per account. Automatic recording
has a persistent client spool and idempotent batches. Server retention is not
automatic. Complete recording downloads are materialized in memory. See
`../../docs/session-recordings.md` for the backend and recovery contract.

Radio audio that a controller chose to upload with their own session plays in step
with the radar, with its transmissions on the timeline. Approved reviewers do not get
it. Clips are read as they are played and are not stored in the browser. While a
session is being recorded, each clip appears once it is complete and uploaded.
Playing them needs Ogg Opus support: Safari 18.4 or later, or any current Chrome,
Edge or Firefox.

Tracked work: FlightStrips #1361, #1362, #1363, #1355 and #1657. The separate desktop
recorder is not built here.
