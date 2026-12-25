# Product: FlightStrips playback

## What it is

FlightStrips playback integrates the ESplayback radar viewer and the historical FlightStrips strip board
at playback.flightstrips.dk. Controllers sign in with VATSIM to replay automatic plugin sessions or upload
their own EuroScope logs. Both views follow one timeline. Local imports remain available without an account.

## Who and when

Virtual-ATC controllers, event organisers and pilots reviewing a past session: "what was that aircraft doing at
18:42?", "show me the busiest ten minutes", "who was inbound to EKCH when the sector got saturated?". They are at a
desktop, usually with the recording already on disk, and want an answer quickly, not a dashboard.

## Approved scope (MVP)

* Import a `.txt` recording locally; show progress, allow cancelling, report failures plainly.
* Calculate tracks in the browser and save them to an IndexedDB library; reopen and delete saved sessions
  (delete asks for confirmation); handle storage quota errors; show storage usage and request persistence.
* Map-first layout: session sidebar, persistent bottom transport/timeline.
* Playback: play/pause, ±10 s, speeds 1/2/5/10/20×, scrub timeline (resumes if it was playing).
* Aircraft: heading-rotated symbols, labels, select for details and flight plan, callsign search, follow,
  fit traffic, configurable trails, *recorded* (default) vs *interpolated* positions.
* Keyboard shortcuts that never fire while typing.
* Basemap from a user-hosted Protomaps PMTiles archive via `VITE_PMTILES_URL`; honest notice when unset.
* Static hosting and local imports without an account or uploads.
* Optional VATSIM sign-in to the FlightStrips backend for automatically archived radar and strip activity;
  private server library, radar replay, and a timestamped activity journal. Automatic server recording excludes audio.
* Reuse the actual FlightStrips board and recorded configuration for passive historical replay, with deterministic
  forward/backward seeking and isolated recorded airports. Playback never operates a live session.
* Explicit server upload of external controllers' radar logs, with a chosen UTC date. Radar-only logs do not invent strip history.
* Shared sessions: any signed-in controller can ask for another controller's sessions. The owner approves the request
  for read access and chooses how many hours or days it lasts (at most 90 days). The server ends it. The main screen
  shows the owner when a request is waiting.
* Statistics view for a session: occupancy per controller position (aircraft it assumed and aircraft inside its
  VATGlasses sectors), with peaks and totals for the whole recording or a selected time range.
* Airport throughput in the statistics view: accumulated arrivals and departures and an operational rate per hour
  (weighted ±20 min), split by handling position or runway. Needs an attached sector package for the runways.
* A floating occupancy window over the map that follows the playhead.

## Principles

1. **The data is the product.** Recorded positions are shown as recorded; interpolation is opt-in and labelled as
   an estimate.
2. **Honest states.** An unconfigured basemap, a failed import, a full disk and a vanished saved session each
   say what happened and what to do. Nothing pretends to work.
3. **Local and private.** Imported files stay on the device. Server recordings are restricted to their controller's
   authenticated account and the controllers they approve, stay in memory while viewed, and are cleared on sign-out.
4. **Fast under load.** A 234 MB recording (≈1,300 aircraft) imports in ≈15 s and plays at 20× with the clock
   kept out of React.

## Non-goals

Live VATSIM/network data, public or group sharing, editing recordings, general analytics dashboards beyond the session
statistics, sector/airspace overlays, exporting video.

## Success looks like

Open the app, drop a file, see aircraft moving within seconds of the import finishing, find a callsign, jump to
the moment it appears, and reopen the same session tomorrow without the file.
