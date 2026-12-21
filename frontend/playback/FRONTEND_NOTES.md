# Frontend notes

Scope: everything outside `src/core/**` and `src/workers/**` (see `CORE_NOTES.md` for those). The UI is built
against the fixed core contract and imports core *types* only through `src/lib/core-types.ts`.

## Architecture in one page

```
file ──► importRecording (worker) ──► Session ──► IndexedDB (core/storage)
                                         │
       PlaybackEngine (rAF clock, speed, scrub) ──tick──► TrafficController ──► getAircraftAtTime
                                                                │   (adaptive throttle, 50–500 ms)
                                   ┌────────────────────────────┼───────────────────┐
                              MapView (GeoJSON setData)   useTrafficStates(1 s)   useTrafficStates(250 ms)
                                                              sidebar list          selected-aircraft readout
```

* **Clock outside React.** `src/lib/playback-engine.ts` owns time, speed, play/scrub state. Components read control
  state via `useSyncExternalStore` (changes only on play/pause/speed/range) and time via `useThrottledTime`
  (≤ 4–10 Hz). A frame never re-renders the component tree.
* **Throttled heavy work.** `TrafficController` coalesces ticks into one `getAircraftAtTime` per interval
  (default 50 ms) and backs off to `3 × last cost` (max 500 ms) if a session is expensive. Seeks while paused,
  scrubbing, and option changes recompute immediately. Map updates are a single `setData` per source per compute.
* **Map errors are handled, not swallowed:** WebGL/startup failure, unreachable/blocked PMTiles archive
  (preflight reads the header and explains CORS/Range), repeated tile failures, label-font failures, and a lazy
  chunk load failure each produce a visible message. Importing and the library keep working in every case.
* **MapLibre/Vite specifics worth knowing:**
  * MapLibre 6 finds its worker via `import.meta.url`, which bundling breaks, so `MapView.tsx` imports
    `maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url` and calls `setWorkerUrl`. Without it the map renders nothing.
  * MapLibre's unlayered CSS sets `.maplibregl-map { position: relative }`, overriding Tailwind's layered
    `absolute`; the map element is therefore sized (`h-full w-full`) inside a positioned wrapper.
  * The map chunk (~1.1 MB, 310 KB gzip) is lazy-loaded so the shell is interactive first.
* **Positions:** `AircraftState.trail` is `[lat, lon]`; GeoJSON needs `[lon, lat]`, converted in `src/lib/geo.ts`
  (tested).
* **Units assumed from the core contract:** altitude feet, speed knots, heading degrees true. Labels show altitude
  in hundreds of feet and ground speed; details show `FL350` at/above 6,000 ft, feet below.

## Features → where

| Requirement | Implementation |
| --- | --- |
| Play/pause, ±10 s, 1/2/5/10/20× | `TransportBar.tsx`, `playback-engine.ts` |
| Scrub; resume if it was playing | `engine.scrub/endScrub`; ended on commit, key-up and blur so the clock can't strand |
| Shortcuts ignoring inputs | `hooks/use-hotkeys.ts` (inputs, textareas, selects, menus, dialogs, modifiers; slider keeps arrows). The map is created with `keyboard: false` so MapLibre never preventDefaults arrows/+/-; shortcuts work with the canvas focused |
| Drag-and-drop anywhere | `hooks/use-file-drop.ts` (window-level, always preventDefault) + `DropOverlay.tsx`; a dropped `.txt`/`.log` starts an import; its progress shows in the map empty-state panel, or in the Library dialog when a session is open |
| Heading symbols, labels, selection, flight plan | `MapView.tsx` layers, `AircraftDetails.tsx` |
| Callsign search | `TrafficPanel.tsx` + `lib/track-index.ts` (whole session, not just active; jumps to first report if inactive) |
| Follow / fit traffic | `MapView` handle; follow released when the user drags the map |
| Configurable trails (Layers, `DisplayMenu.tsx`; shortcut in `MapContextMenu.tsx`), recorded vs interpolated (Settings dialog, `SettingsDialog.tsx`) | persisted in `localStorage` (`lib/settings.ts`) |
| Continue where you left off (playhead and map view per session, playback speed) | `lib/resume.ts` (localStorage `session-viewer:resume:v1`, the 20 most recent sessions), `hooks/use-resume-saver.ts`, read in `App.openSession`, map side in `MapView` (`sessionCamera`, `getCamera`, `onCameraChange`) |
| Import progress / cancel / failure / empty | `ImportPanel.tsx`, `hooks/use-importer.ts`. Cancel releases the slot immediately (late results of the aborted run are ignored); `start()` returns false if busy and the caller shows feedback |
| Library open / delete(confirm) / quota | `LibraryDialog.tsx` (opened from the session switcher in `SessionSidebar`), `MapEmptyState.tsx` (recent 5 + import, no session), `LibraryList.tsx`, `hooks/use-library.ts`, `SessionSidebar.tsx` alert + Retry |
| Storage status + persistence request | `StoragePanel.tsx`, `lib/storage-status.ts`; `App.tsx` requests persistence once after the first successful save and passes the result to the panel (button stays as retry) |
| Basemap config + honest notice | `lib/config.ts`, `lib/map-style.ts`, `MapNotice.tsx` |

## Async-safety rules (App.tsx)

* `epochRef` is bumped every time a session becomes the open one (`openSession`). A save's result (`saveState`,
  `savedId`) is applied only if the epoch is unchanged, so finishing a save never marks another session as saved.
* An import remembers the epoch it started in. If it finishes after the user opened a different session it is saved
  in the background and a toast with an **Open** action is shown; the current session is not replaced.
* Timeline: the slider shows a local scrub value while dragging (and until the throttled clock delivers a new time),
  so the thumb does not rubber-band. Session start, end and current time are real text, not aria-hidden.
* Map: aircraft sources/layers are added on `style.load` (idempotent) so traffic renders even if the basemap fails.
  Follow zooms once on start (`jumpTo`); it is cleared when the followed aircraft leaves the current traffic.
* Resume (`lib/resume.ts`): the position lives in localStorage, not in the IndexedDB session prefs, because it must be
  written synchronously on `pagehide` (a refresh gives an IndexedDB transaction no time to commit) and read
  synchronously in `openSession`, before the playhead and the map are placed. Changes only mark the state dirty; it is
  written at most every 2 s, and at once on `pagehide`, a hidden tab, and before another session opens. A position is
  tied to the timeline it was saved on (the engine range): a desktop recording whose log was attached, replaced or
  realigned keeps its id but opens at its start. Reopening the session that is already open (confirming an alignment)
  starts over as before. `MapHandle.getCamera()` returns null until the map has applied the session's first view, so the
  map's start position is never saved as somebody's view. Only sessions that can be opened again are written (saved, or
  a desktop recording); deleting one removes its position.

## Map configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `VITE_PMTILES_URL` | unset | PMTiles archive URL. **Unset ⇒ no basemap, notice shown, everything else works.** |
| `VITE_MAP_FLAVOR` | `dark` | `light`, `dark`, `white`, `grayscale`, `black` |
| `VITE_MAP_GLYPHS_URL` | Protomaps `basemaps-assets` fonts | Needed for aircraft labels (and basemap labels) |
| `VITE_MAP_SPRITE_URL` | Protomaps `basemaps-assets` sprite for the flavor | Basemap icons |
| `VITE_MAP_ATTRIBUTION` | Protomaps + OpenStreetMap | Attribution HTML |

All are **build-time**. R2 CORS/Range requirements and a verified policy are in `README.md`. The default
glyph/sprite host (`protomaps.github.io/basemaps-assets`) was checked to return 200 with
`Access-Control-Allow-Origin: *`. No demo PMTiles endpoint is configured: the Protomaps docs discourage hotlinking
their downloads, and there was no endpoint verified as permitted for this use.

## Tests

`npm test` (Vitest + jsdom + Testing Library) — 140 tests pass including the core's. UI-side:

* `lib/playback-engine.test.ts` — speed maths, frame clamp, end-of-timeline, skip clamp, scrub detach/resume,
  state-vs-tick subscriptions.
* `lib/traffic-controller.test.ts` — tick coalescing, adaptive back-off, option changes, throwing compute.
* `lib/lib.test.ts` — formatting, map config (unset URL ⇒ no sources/layers beyond background), GeoJSON/trail
  coordinate order, bounds, callsign search ranking, settings persistence, error classifiers.
* `components/TransportBar.test.tsx` — accessible names, ±10 s, the five speeds, slider semantics and keyboard
  scrub resuming, disabled state; `useHotkeys` mapping, input/modifier/button suppression.
* `components/StoragePanel.test.tsx` — usage display, persistence request granted/declined, API missing.
* `App.test.tsx` — integration with mocked storage/importer and a stubbed map: empty states and the no-basemap
  notice, import progress → cancel → failure, wrong file type, auto-save + traffic list, search jump to an inactive
  aircraft, flight plan details, **quota failure keeps the session and Retry works**, open/delete with confirm,
  session vanished from storage, Space toggles playback but not while typing.

Not covered by automated tests: the real WebGL map. It was exercised manually in headless Chrome (software GL)
against the real 234 MB recording and a 12 MB slice: import, aircraft + labels rendering, click selection,
ring/trail, follow, desktop (1440×900, 1280×720) and phone (390×844) layouts, unreachable-PMTiles message.
No visual regression suite exists.

Measured on the real file (headless Chrome, software rendering, so a floor rather than a ceiling): import
≈ 14.5 s for 1,297 tracks, auto-saved to IndexedDB; 20× playback ≈ 28 fps with ≈ 0.7 ms per traffic computation
and ≈ 240 MB JS heap.

## Known limits

* **No basemap until you host one.** There is deliberately no fake or demo fallback.
* **Label fonts/sprites are third-party at runtime** (Protomaps GitHub Pages) unless you self-host them.
* **Whole sessions live in memory.** The 234 MB log needs ≈ 240 MB of heap; very large logs on small devices may
  struggle. Opening a saved session loads all of its tracks (no partial load).
* **Sidebar list is capped at 250 rows** (search to reach the rest); it refreshes at 1 Hz, selected-aircraft
  readout at 4 Hz, map at up to 20 Hz.
* **Trails** are capped at 30 min in the UI; very long trails on many aircraft cost compute and GeoJSON size.
* **Interpolation is linear** (as implemented in the core); no great-circle smoothing or extrapolation.
* **Time is the log clock** (HH:MM:SS, wrapping at 24 h in display). No timezone/date is shown because the log
  header has none.
* **Map labels collide-hide** when crowded; use zoom or the sidebar list for dense areas.
* **Generated shadcn files edited by hand:** `ui/slider.tsx` (thumb label/value text) and `ui/progress.tsx`
  (forward `value`). Re-adding those components with `--overwrite` reverts the fixes.
* `import.meta.env.DEV` or `VITE_E2E=1` exposes `window.__viewerMap` / `window.__viewer` for diagnostics; they are
  absent from normal production builds.
* Not verified: Safari/Firefox, touch gestures beyond MapLibre defaults, screen reader sessions, Cloudflare Pages
  deployment (nothing has been deployed), real R2 CORS (policy follows the Cloudflare and Protomaps docs).
* The core's tests are included in `npm test`; `npm run build` type-checks them too (via `tsc -b`), so a type
  error in a core test file will fail the build.

## Sector, runways, procedures, filter (second feature set)

The UI talks to the sector core only through **`src/lib/sector-api.ts`** (re-exports from `src/sector/*`); every
component/hook imports from there so tests do `vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)`.

| Piece | File |
| --- | --- |
| Per-session prefs (sectorId, filter, sort, runwayOverrides); merges edits made before the stored value loads | `hooks/use-session-prefs.ts` |
| Saved packages + import (abort, errors as state) | `hooks/use-sectors.ts`, `components/SectorPanel.tsx` (Library dialog, "Sector files"; choosing the session's package is `SectorPicker` in Configuration) |
| Attach (auto-attach the package matching the session's filed airports, `bestSectorFor`, else newest; `sectorId === ""` = explicit none), load, `detectRunwayUse`, `assignProcedures` (memoised; recomputes on override) | `hooks/use-session-sector.ts` |
| Airport cards (runways in use + override, SIDs/STARs) | `components/ProceduresPanel.tsx`, `components/RunwaysPanel.tsx` (`AirportRunways`) |
| Without a sector: departure/destination from flight plans, SID/STAR only if the route literally names one (first/last token shaped like `LANGO2C`) | `lib/baseline-assign.ts` |
| Filter bar (facet popovers with native checkboxes, chips, Hide/Dim, quick actions, sort) | `components/TrafficFilterBar.tsx`, `lib/traffic-view.ts` |
| Hide/Dim on the map | `lib/geo.ts` builders take `visibility`; MapView layers use a `dim` feature property (icon/label/trail opacity) |
| Procedure layers (below trails/aircraft; SID solid, STAR dashed; light/dark from `VITE_MAP_FLAVOR`) | `lib/procedure-geo.ts`, `MapView.tsx` |
| Procedures panel (Configuration tab, below Runways): one collapsible section per active airport (switch, runway `in-use` default / active designator), SIDs and STARs switches, per-procedure show checkbox + count + filter toggle, group actions, link switch. Logic in `lib/procedure-panel.ts` (pure), wiring in `hooks/use-procedure-display.ts`, UI `components/ProceduresPanel.tsx`; `DisplayMenu` keeps only an on/off switch | see left |
| Drop routing: if the drop has any `.sct/.sct2/.ese/.rwy/.zip`, only those go to sector import (opens the Library dialog) and the rest is ignored with a toast; otherwise the first `.txt/.log` is imported and further files are ignored with a toast. A `.zip` that holds no sector files fails with a message that recordings must be plain `.txt` | `hooks/use-file-drop.ts` (`classifyDrop`; the hook now delivers all files) |

Rules worth knowing:

* **Filtering never touches the clock or the controller.** `TrafficController.states` stays unfiltered (sidebar
  counts, follow, search use it); the predicate `trackId -> show|dim|hide` is applied when GeoJSON is built, and to the
  sidebar rows. The selected aircraft is always `show`. With no active filter the predicate is `null`.
* The selected aircraft's label gets an extra `SID x RWY y STAR z` line; other labels are unchanged.
* Facet value `(none)` (unknown SID/STAR, or missing departure/destination) is selectable like any value.
* Sorting is the UI's own (`sortStates`, missing values last) rather than the core's `compareTracks`.
* Keyboard: facets are Popovers of real checkboxes (Tab/Space, Esc closes); `isEditableTarget` already excludes
  inputs and dialogs, so global hotkeys are suspended inside them.
* Tests: `lib/traffic-view.test.ts`, `components/sector-ui.test.tsx`, `hooks/session-sector.test.tsx`,
  `App.sector.test.tsx` (all with the sector API mocked; fixtures are synthetic, never real sector data).
* Known: `App.test.tsx` "no-basemap notice" assumes `VITE_PMTILES_URL` is unset and fails when a `.env` defines it.
  The new map layers are not covered by an automated WebGL test (verify visually).

### Procedures panel and procedure filter

* State lives in `SessionPrefs.procedures` (`ProcedurePrefs`: enabled + `enabledSet`, `disabledAirports`, `runways`
  (per airport), sids, stars, hiddenIds, linkFilter; legacy `airport`/`runway` still read), saved with the session
  filter. **Multi-airport, on by default:** with a sector that has procedures, every active airport that has procedures
  is on (runway `in-use`, both kinds, nothing unchecked). `disabledAirports` (not an enabled list) keeps newly active
  airports on. `enabled` is honoured only with `enabledSet` (set by any user toggle of the master switch / the Layers
  menu's "Procedures" switch under Overlays), so older stored `enabled: false` (the former default) counts as on; an explicit off persists.
  Legacy `airport`/`runway` migrate to `runways[airport]` and disable nothing. Stale airports/runways are ignored or
  fall back to "In use".
* **Panel layout:** global SIDs/STARs switches and the link switch cover all enabled airports; one collapsible section
  per active airport (chevron, on/off switch, runway Select, then its SID/STAR groups with show/hide all, filter to
  shown, per-row checkbox/count/filter). Order: most traffic first (departures + arrivals in the session's
  assignments), ties alphabetical; only the first section starts expanded. "Filter to shown" adds/removes only that
  airport's ids (`toggleIdsFilter`). Region labels are `EKXX SIDs` etc.
* **Perf:** procedures are grouped per airport once per sector; runway-in-use is evaluated per tick only as a key string
  and the per-airport lists/overlay are recomputed only when some airport's in-use runway actually changes.
* **Active runways** (`lib/active-runways.ts`, `activeRunways(periods, sector, overrides)`): per airport and direction,
  runways with a detected period (`movements > 0`) in this session; a direction without detection falls back to the
  `.rwy` entries; manual overrides are always included. Airports with none are not active. The Runways panel lists only
  active airports that have procedures (override Select = that airport's active runways of both directions); the
  Procedures panel offers only those airports, and its runway Select is "In use" plus the airport's active runways (the
  old "All runways" entry is gone). Rows are listed only for active runways. Stored airport/runway prefs that are no
  longer active (including the retired `all`) fall back to the first active airport / "In use". With nothing active,
  both panels show "No active runways detected in this recording".
* **Runway "in use"** is resolved per direction with `runwayAt` at the (throttled) playback time: SIDs use the departure
  runway, STARs the arrival runway. A direction with no runway in use at that moment shows its active runways.
* **Filtering is by procedure id.** `TrafficFilter.sidIds/starIds` (optional, see `SECTOR_NOTES.md`) match
  `ProcedureAssignment.procedureId`, so filed `ODDON1C` and ESE `ODON1C` are the same procedure. Chips read
  `SID ODON1C · 22R` (id parsed by `procedureIdLabel`). Name facets (`sids`/`stars`) keep working unchanged.
  SID ids and STAR ids are ORed with each other (an aircraft is never on both), ANDed with the other criteria.
* **Link switch:** when on, an effect rewrites `sidIds/starIds` to the checked procedures of enabled kinds whenever that
  set changes (not on every filter edit, so a chip removed by hand stays removed until the selection changes). If nothing
  is visible the sentinel id `(none)` matches no aircraft. Per-procedure filter buttons are disabled while linked.
* Map draws only enabled kinds and checked procedures when enabled; the selected aircraft's own procedure is always
  drawn (even for an off kind or an unchecked procedure). Filtering still never touches playback.
* Tests: `components/procedures-panel.test.tsx` (synthetic airports EKXX, EKYY), `sector/filter.test.ts` (id matching).

### Review fixes (sector integration)

* **Attachment repair:** a dangling `sectorId` is repaired to `""` (explicit none, filed routes), never to another
  package; auto-attach happens only when `sectorId === undefined`. No attach/repair decision is made while the sector
  list is unknown (`null`) or `listError` is set; a failed listing keeps `sectors` null instead of `[]`.
* **Prefs are keyed by session id:** `useSessionPrefs` returns `{prefs: {}, loaded: false}` whenever its state belongs to
  another session id, and heavy work (`detectRunwayUse`, `assignProcedures`) is gated on `loaded`. Edits made before
  stored prefs loaded are written as `{...stored, ...patch}` to that session when the user switches away.
* **Runway overrides** naming a runway missing from the newly attached package are pruned.
* **Fit traffic** uses visible aircraft only (hidden excluded, dimmed included, selected always).
* **Map `style.load`** pushes aircraft and procedure data on every load, not only the first.
* **Traffic list perf/a11y:** rows get a stable `pick(id)` callback and are memoised; `sortStates` caches the first-seen
  map per track index; `useSectors` returns a memoised object so `sectorUi` is stable. Dimmed rows carry visually hidden
  "Dimmed by the active filter." text. The `(none)` departure/destination facet shows as "No flight plan" and is not
  used for quick filters.
* Starting a sector import while one runs shows a toast.

## Holds (hold windows, map layer, filter)

The UI talks to the holds core only through **`src/lib/holds-api.ts`** (re-exports `holdSummaries`, `holdSnapshotAt`,
`levelGroups` and the hold types); tests use `vi.mock("@/lib/holds-api", async () => (await import("@/test/holds-mock")).holdsApiMock)`.

| Piece | File |
| --- | --- |
| Status + summaries (once per session) + snapshots (once per quarter-second bucket and sector holds); core errors degrade to "no holds" | `hooks/use-holds.ts` |
| Holds map-toolbar button (popover: fix list with assigned / active now / held now, notices; badge = active aircraft) | `components/HoldsMenuButton.tsx`, `components/HoldsPanel.tsx` |
| Open windows + z-order (`order`, last = top) | `hooks/use-hold-windows.ts`, `components/HoldWindowsLayer.tsx` |
| Window (drag via pointer events, clamped to viewport, position per fix in localStorage `session-viewer:hold-windows:v1`, Esc closes, `role="dialog" aria-modal="false"`) | `components/HoldWindow.tsx`, `lib/hold-positions.ts` |
| Level scale, stacking, blocked bands (pure) | `lib/hold-layout.ts` |
| Racetracks, fix labels, held rings (GeoJSON) | `lib/hold-geo.ts`, layers `hold-lines`, `hold-fix-labels`, `held-ring` in `MapView.tsx` |
| Held-only / per-fix filter predicate | `composeHoldVisibility` in `lib/traffic-view.ts`, UI in `TrafficFilterBar.tsx` |

* **One snapshot computation** in `App` feeds the tab, every window, the map ring and the filter. Windows are
  `position: fixed` and hold no data of their own.
* **Status:** `session.diagnostics.holdMessages === undefined` -> "Re-import this recording to see holds"; `0`/no
  summaries -> "No holds in this recording".
* **Scale:** from the lowest to the highest of definition min/max and all aircraft current/cleared levels, +/- one
  level (10 FL), grid every 10 FL; no data -> FL050-150. Each level row is as tall as its deepest stack (18 px per
  stacked entry), so same-level aircraft never overlap. Entries sit at the *current* level (rounded to 1,000 ft);
  the blocked band rectangle spans current to cleared level; a level aircraft gets a single line instead.
  Conflicts (`HoldAircraft.conflict`) use amber outline/text plus a warning glyph and accessible text, not colour alone.
  Approach-cleared shows `APP`.
* **Map:** `Holds` (Layers → Overlays, `ViewerSettings.showHolds`, default on) appears only when the attached sector
  has hold geometry. Layers are added idempotently on every `style.load` and data is re-pushed each time.
  Held ring = aircraft in the Hold column (not approaching/leaving).
* **Hold filter state is component state in `App`** (reset per session), not in `SessionPrefs`: that type lives in
  `src/sector/types.ts`. Hold filter semantics: *Held traffic only* = in the Hold column of any fix; *Hold fix* = assigned
  to that fix in any column; both = Hold column of those fixes. ANDed with the sector filter; Hide/Dim follows the
  sector filter's mode; the selected aircraft is never hidden by it.
* Tests: `components/hold-window.test.tsx`, `lib/hold-filter.test.ts`, `hooks/use-holds.test.tsx` (mocked API, synthetic data).
  Not covered: the WebGL layers (verify visually with a sector that has holds).

## Aircraft card

`AircraftDetails` = `AircraftCard` (header, Planespotters photo, DEP/ARR tiles, UTC times, progress bar, metrics) + procedures, hold row, filed route, Follow. Pure logic in `lib/aircraft-info.ts` (registration candidates, flight id, ETA/progress, track-only takeoff/landing heuristic), photo fetch + memory cache in `lib/photo.ts`, lazy airport/airline tables in `lib/aircraft-data.ts` (`src/data/*.json`, generated by `scripts/generate-aircraft-data.mjs`), hooks in `hooks/use-aircraft-media.ts`. `ViewerSettings.loadMedia` gates every external request. The core now also parses the filed enroute time (`FlightPlan.enrouteTime`, "HHMM"). App computes `AircraftExtras` (sector movements, hold, loadMedia); `sector-api` exports `detectMovements`.

## Welcome splash and tour

First-run orientation: `components/WelcomeTour.tsx` (intro dialog + spotlight tour), copy/steps/placement in `lib/welcome.ts`, state (`welcome: closed | intro | tour`) in `App`.

* **Auto-show:** once per page load, when the library listing has resolved and there are no saved sessions, no open session, the importer is idle, and the `session-viewer:welcome-seen:v1` flag is unset. The flag is written when the splash is shown. Storage access is try/catch; if it throws the splash still shows at most once per page load (`welcomeChecked` ref). A library listing error means "unknown", so nothing is shown.
* **Re-open:** "Welcome tour" button in the shortcuts dialog (`?`).
* **Targets:** `data-tour="library"` (session switcher), `data-tour="sidebar"` (Tabs in `SessionSidebar`), `map-controls` (`MapControls`), `transport` (`TransportBar`). Each step may switch the sidebar tab; the user's tab is restored on Done/Skip/Esc. A missing or zero-size target, or the sidebar below 1024 px (it lives in a modal sheet the tour does not open), falls back to a centred callout.
* **"Open a recording":** sets `pickerRequested`; `ImportPanel` clicks its file input when it mounts and calls `onPickerHandled`. Only one ImportPanel gets the request: the Library dialog's when it is open, else the map empty-state panel's.
* **A11y:** the callout is `role=dialog aria-modal` with a labelled title; Tab is trapped (also via a `focusin` guard), Esc skips, arrows navigate, Enter activates the focused button. Global hotkeys are disabled while the welcome is open (`useHotkeys(..., enabled)`). Focus returns to the element focused before it opened. Animations and the spotlight transition honour `prefers-reduced-motion`.
* Existing App tests set the flag in `beforeEach`; welcome behaviour is covered by `App.welcome.test.tsx`.

## Levels and transition altitude

* One rule, `src/lib/level.ts`: `formatLevel(state, {transitionAltitude})` -> "FL360" when the reference altitude (pressure altitude, else true altitude when unknown) is >= the transition altitude (rounded to 100 ft, 3 digits), otherwise the true altitude as "4,000 ft". `formatLevelShort` is the compact form for map labels and hold entries: **"360"** for a flight level, **"A40"** for an altitude (hundreds, A + 2 digits), `---` unknown. `classifyLevel` returns the parts.
* Setting `ViewerSettings.transitionAltitude` (default 5000, clamped 1000-18000, persisted in `session-viewer:settings:v1`; missing/invalid -> 5000). Numeric field "Transition altitude" in Settings → Playback, committed on blur/Enter.
* Plumbing: the map takes `transitionAltitude` (label text; `BuildOptions.transitionAltitude` in `lib/geo.ts`); everything else reads it from `LevelSettingsProvider` / `useLevelSettings()` (`src/hooks/use-level-settings.tsx`, provided in `App`): aircraft card ("Level" metric), traffic list rows and search results, hold window entries (own level when no cleared level; cleared levels stay "hundreds of feet" FL labels) and their aria labels. Traffic sort by altitude uses pressure altitude when known.
* Session info shows "Flight levels: Re-import for flight levels" for sessions without `diagnostics.pressureAltitude`; such sessions fall back to true altitude everywhere.
* Also removed a duplicated "Load aircraft photos" block in `DisplayMenu` (duplicate element id).

## Separation tool (UI)

Engine: `src/separation/**` (see SEPARATION_NOTES.md). Entry point: toolbar button (UnfoldHorizontal icon, `SeparationMenuButton`) with a red badge = automatic pairs infringing right now; popover = Automatic switch, scan summary (N events / progress, "Show events" opens the Events tab), Manual row (N selected / Open / Clear), and a "Separation settings" button that opens Settings → Separation (margins, aerodrome exclusion, reduced final). The events list itself is the sidebar **Events** tab (`SeparationEventsPanel`, list fills the tab, the event last jumped to is highlighted); `[` / `]` step from that event (or from the current time) via `stepEvent` in App.

* **Settings** (`ViewerSettings.separation`, persisted, sanitised on load): `auto` (default on), `marginNm` 1 / `marginFt` 500 (the "close" margins), `excludeAerodrome` (default **on**) with `aerodromeAglFt` 2000 and `aerodromeRadiusNm` 8. Exclusion: a pair is ignored only when BOTH aircraft are aerodrome traffic (tagged `aerodromeTraffic`; the live check mirrors the scan, including its hysteresis via `LiveSeparation.excludedIds`); an aircraft is aerodrome traffic when it is below `aglFt` above the elevation of its departure or destination aerodrome AND within `radiusNm` of it (`separation/aerodrome.ts`, applied to the scan via `withAerodromeExclusion(statesAt, filter)` and to the live check). Aerodrome position = bundled airport table; elevation = sector runway analysis (`detectMovements().elevations`) else the median ground level of tracks that start/end on the ground there; aerodromes without both are not used.
* **Airborne**: `createClassifier(SepContextData)` = `createAirborneClassifier` with detected movements (when a sector is attached, `detectMovements` is reused/cached) and a ground elevation from the nearest known aerodrome within 10 NM. `useSeparationContext` builds the (structured-clone-safe) `SepContextData` and returns null until the airport table has loaded, so a scan never starts on half the data.
* **Live (automatic)**: `SeparationLiveStore` (`lib/separation-live.ts`) listens to the traffic controller (same adaptive cadence as the map, never per frame) and recomputes `computeLiveSeparation(states, ctx)`: airborne, not aerodrome traffic, **visible or dimmed per the traffic filter (hidden aircraft are neither drawn nor counted; the selected aircraft is always evaluated)**, `candidatePairs` + `evaluateCore`; same-callsign pairs skipped. MapView subscribes to the store and draws (beneath trails/aircraft) `separation-lines` (red infringement, amber close, green ok for manual), `separation-labels` ("3.2 NM / 600 ft" at the midpoint), a red ring (`separation-infringement-ring`) and a blue ring for the manual set (`separation-set-ring`). React sees the store through `useLiveSeparation` (throttled 250 ms; selection/count edges immediate). `lib/separation-geo.ts` builds the GeoJSON.
* **Scan**: `useSeparationScan` posts `{type:'start', id, tracks (compactTrack, structured-cloned), session range, context, aerodrome, margins}` to `workers/separationWorker.ts` (module worker, protocol in `workers/separationMessages.ts`: `progress` / `done` / `error`, `abort`; replies carry the request id and stale ids are ignored). A new worker per scan; settings change/unmount posts `abort` and terminates it. Result cached in memory per `session.id | sector+airports | exclusion settings` (6 entries; margins are not part of the key: events do not depend on them). Runs only while Automatic is on; idle when `Worker` is missing (jsdom).
* **Events list** (`SeparationEvents`): callsign pair, start (log clock), duration, minimum NM / ft, rule ("5 NM / 1000 ft", "Wake H→M 5 NM / 1000 ft", "3 NM / 2000 ft RVSM", "... / 2000 ft >FL410"), "assumed" marker. Sort Time / Duration / Distance; level band All / <=FL195 / FL195-FL290 / RVSM / >FL410 (by the event's lower aircraft level). Click: pause, seek to `closestAt - 30 s`, selection = both aircraft, window opens. Pure helpers in `lib/separation-format.ts`.
* **Timeline markers**: `TransportBar` `markers` / `onMarkerClick`: 3 px red ticks in a thin strip under the slider (positions follow the slider's thumb inset), `title` tooltip, click = same as an event click; not focusable (the list is the keyboard path), `aria-hidden`.
* **Manual**: Ctrl/Cmd/Shift-click an aircraft on the map (`MapView.onToggleSeparation`; box zoom (Shift+drag) is enabled, Shift-click without a drag still toggles; macOS Ctrl-click arrives as `contextmenu` and is handled there, suppressing the browser menu only over an aircraft; a modifier-click on empty map does nothing, it never deselects) or a traffic-list row toggles it in `sepSet` (App state, ordered; separate from `selectedId`, which a plain click still sets, so the card is unchanged). The first modifier-click with an empty set while another aircraft is selected adds that one too (`toggleInSelection`), so click + Ctrl-click gives a pair. Rows in the set get `data-separation="true"` and a ring. The window (`SeparationWindow`, ES chrome, draggable, position remembered like hold windows under key "separation") opens when the set reaches two, lists every pair (callsigns, now NM / ft, required with rule, status text + colour, assumptions as an Info button + tooltip with the same text in its aria-label, "CPA 2.1 NM in 3:40, 800 ft" + "infringement" when the CPA infringes, "Diverging", "Not airborne" for a pair with a non-airborne member), chips with Remove, Clear. Esc in the window clears the set and closes it (stops propagation). The global Esc (`clearSelection`) peels one layer: a non-empty separation set first, then the single selection; hold windows, the tour and dialogs still own Esc when focused. The window does not take focus when it opens automatically; only the menu button's Open/Raise moves focus into it (`focusToken`). The window root carries `data-global-hotkeys`, so `isEditableTarget` lets global shortcuts through when the event target is the window container itself (inputs, buttons, menus and other dialogs inside still block). Touch / no-keyboard: the aircraft card has "Add to separation" / "Remove from separation", the window "Add selected aircraft". Clicking an event replaces the set; the set from before the first event click is kept and "Restore previous selection" (window) puts it back (one step; any manual edit drops it). The set is pruned against the session's tracks when a session opens; members that exist but are not in the current traffic are listed as "CALLSIGN (not in traffic)" chips (not evaluated, kept in the set). X only hides the window (set and map lines stay). Manual pairs ignore the aerodrome exclusion and the traffic filter and are evaluated even with Automatic off.
* **Shortcuts dialog** lists the modifier-click.
* Tests: `lib/separation-live.test.ts` (live pairs, map data, filter, exclusion, manual/CPA, store, selection, formatting), `components/separation-ui.test.tsx` (popover list/sort/filter/click and the link to Settings, window, timeline markers, list modifier-click), `components/settings-dialog.test.tsx` (separation settings: margins, aerodrome exclusion, reduced final), `hooks/use-separation-scan.test.tsx` (worker protocol with a fake Worker + the real worker module via a stubbed `self`), `separation/aerodrome.test.ts`, App test for Ctrl-click + Esc. The map layers themselves need WebGL and are not exercised in jsdom.

### Separation UI details (review round)

* **Displayed vs scanned states**: the live checks (badge, map lines, manual window) use the *displayed* states of the traffic controller, so they follow the Interpolation setting (off = last report, positions stay stepped); the session scan (events list, timeline ticks) always interpolates. The two can therefore differ marginally around a report boundary.
* **Context / scans**: `useSeparationContext(session, sector, detected, ready)` returns null until the airport table has loaded and `ready` is true (App: prefs loaded, no sector load in progress, no pending auto-attach), so a session with an attached sector starts ONE scan. `detectMovements` runs once in App (`detectedMovements`) and is shared by the aircraft card and the context. `createScanWorker` failures (module workers unsupported) become scan status "error" with the message shown in the popover.
* **Formation**: events with `SepEvent.formation` get a "Formation" tag in the list and a "Hide formation" switch (shown only when such events exist; local, not persisted). Live pairs for which `isFormationLike` holds are drawn amber (close colour) with a "FORM 0.3 NM / 0 ft" label and are not counted in the badge / red rings.
* **Timeline ticks** (`TransportBar` `MarkerStrip`, memoised, not re-rendered by the 100 ms clock): ticks within 4 px collapse into one (slightly wider); each tick has a 12 px wide hit area and a tooltip listing its events; a cluster click jumps to its first event and opens the Events tab. The strip is `aria-hidden` with non-focusable buttons; the keyboard path is the Events tab. A `DensityStrip` above the slider draws `trafficDensity()` (`lib/traffic-density.ts`) with the busiest 10-minute window as a focusable button that seeks there. Pure helper `clusterMarkers`.
* **Map**: separation overlays skip `setData` when nothing was drawn before and nothing is now; ring positions come from the store's own snapshot (`SeparationLiveStore.lastStates`) so rings and lines always agree.
* **Levels**: hold windows show cleared levels and scale rows below the transition altitude as "A40" like own levels (`feetLabel` / `flLabel` take the level settings); `classifyLevel` tolerates a NaN altitude (falls back to the pressure altitude).
* **Welcome tour**: sixth step "Separation" (target `data-tour="separation"`).

### Reduced final (separation settings)

`SeparationSettings.final` (`FinalConfig`, sanitised on load: numbers clamped, ICAO keys `[A-Z0-9]{3,4}`, runway designators `NN[LRC]`) holds the global parameters AND the per-airport overrides keyed by ICAO (`airports[icao] = {enabled?: false, runways?: string[]}`). Choice: viewer settings (localStorage), not session prefs, because the runway designators and the on/off preference belong to the controller's setup rather than to one recording; entries for airports that a session does not have are ignored.
Settings group "Reduced final" (`ReducedFinal` in `SettingsDialog`, Separation section, below the aerodrome exclusion): switch, then "Final minimum" (NM), "Final within" (NM), "Final lateral" (NM), "Final track" (deg), "Final below" (ft AAL), then one row per airport (sector runways AND a known elevation, `finalAirportOptions`) with a switch and a runway multi-select (all selected = nothing stored). No sector: the fields are dimmed and the header shows "Needs sector file". `SettingsDialog.finalApproach = {available, airports}` (absent without a recording: no airport list) (App: `sector.runways` + `sepContext.data.elevations`). Rule label in the events list, the manual window and the aria text: "2.5 NM final 22L / 1000 ft" (`horizontalRuleLabel`). Map labels are unchanged (distance / vertical). App builds one resolver (`buildFinalApproaches` + `createFinalResolver`) for the live store (`LiveContext.final`) and passes `{runways, config}` to `useSeparationScan`.

## Views (map / final approach)

`App` holds `viewMode` (`lib/views.ts`: `"map" | "final" | "stats"`, not persisted; forced to `"map"` without a session). The view switch
(`ViewSwitch` in `components/ViewMenu.tsx`, a single-choice ToggleGroup) is the first item of the `MapControls` toolbar; `V` cycles
(`useHotkeys.cycleView`). Adding a view = a new id in `lib/views.ts` (with `VIEW_LABEL` and the shorter `VIEW_SHORT_LABEL`
the switch shows), an icon in `ViewMenu`, and a branch next to the final approach one in `App`'s `<main>`. A tooltip on a
ToggleGroup item must hang off an inner element: as `TooltipTrigger asChild` on the item it overwrites the item's
`data-state`, and the selected segment loses its look.

Toolbar affordances (`MapControls`): buttons that open a menu end in `MenuChevron` (`data-menu-chevron`, tested in
`map-toolbar.test.tsx`); panel toggles use `aria-pressed`. The outer `MapControls` div is the space the toolbar may take
(what the map leaves, at least `min(22rem, 50%)`) and lets clicks through to the map; the content-sized inner div takes
them and is the tour target. `useToolbarFit` (`hooks/use-toolbar-fit.ts`) sets `data-labels` (`all` / `view` / `none`)
on the row to the first stage whose groups all sit on one line, re-measured by a ResizeObserver on the row and its
bounds; labels use `PANEL_LABEL_CLASS` / `VIEW_LABEL_CLASS` (`group-data-[labels=…]/toolbar:` variants). Fixed
breakpoints were tried and failed: the runway menu and badges change the width the row needs.

* **The map stays mounted.** Its wrapper gets `invisible`, `inert` and `isolate` (MapLibre controls and the aircraft tags set
  their own `visibility` / `z-index`, so the view on top must also be opaque). `MapView` takes `paused`: while set, traffic and
  separation pushes are skipped; they run once when it clears. `F` and `T` do nothing outside the map view.
* **Final approach** (`components/FinalApproachView.tsx`, pure logic in `lib/final-approach.ts`, tests next to both):
  * Geometry (`ApproachGeometry`), two sources. **Approach path** of the package (`SectorPackage.approaches`, from the
    Ground Radar plugin settings in a full package zip, see SECTOR_NOTES.md): end point (distances are measured to it),
    end altitude, vertical angle, display direction (L / R, as in EuroScope's window) and lateral limits. The course of a
    straight-in approach (end point on its runway) comes from the thresholds, because the typed courses are rounded or
    magnetic in real packages; an offset approach keeps its own. **Thresholds only** (no approach path for the runway):
    centreline between the two thresholds, a glide path at `ViewerSettings.glidePathDeg` (default 3.0, 2-7,
    `lib/glide-path.ts`; the field is in Settings → Final approach; in this case the view says "assumed" and the runway menu has a "Glide path … (assumed)" item that opens it) through 50 ft over the
    threshold, elevation from `detectMovements().elevations` (else the separation context's; unknown = 0 ft with a warning),
    direction by course (east-ish flies right). The sector widths drawn are nominal in both cases (glide path +/- 0.24 x
    angle, localizer 210 m wide at the threshold from an antenna 300 m beyond the far end).
  * Direction R mirrors the distance axis; the plan stays a turned map, never a mirror image (the pilot's right is up when
    flying left, down when flying right), with the compass sides labelled.
  * Runway menu (`approachAirportOptions`): per airport that has detected runway use, a `.rwy` entry or a manual override,
    the package's approaches by name, then the runway ends without one. *In use* = the approach of the arrival runway
    (`runwayAt`) at the playback time of the airport with the most detected landings (its ILS when there are several); a
    picked entry is App state, reset when a session opens.
  * Traffic (`approachTraffic`): ground speed >= 50 kt, 0-15 NM from the threshold, within 2 NM of the centreline, below the
    top of the profile panel; the traffic filter applies (hidden = gone, dimmed = faded). *Sequenced* = track within 45 deg of
    the course and within the approach's lateral limits (1 NM unless the package says otherwise), and for this runway: the detected landing runway decides when the recording
    has one (parallels 0.3 NM apart cannot be told apart by position), otherwise the nearest centreline. Aircraft that landed at
    another airport are never sequenced.
  * Spacing (`approachGaps`): each sequenced aircraft against the one ahead, distance between the two aircraft (not the
    difference of their distances to the threshold), evaluated with `evaluateCore` and App's `sepFinalResolver` / margins, so
    the colour agrees with the separation tool. It is shown whether or not Automatic separation is on.
  * Rendering: one SVG, re-rendered from `useTrafficStates(controller, 60)`; the backdrop is memoised on runway and size.
    Trails are the track's own reports of the last `trailSeconds` (the snapshot trail has no altitudes). Profile labels that
    would overlap one already placed are raised in 15 px steps (max 90) and joined to the aircraft by a line. The SVG is
    `aria-hidden`; a visually hidden table lists the sequence. Aircraft are not focusable (keyboard path = the Traffic tab,
    as with the map). Click selects, Ctrl/Cmd/Shift-click toggles the separation selection, a click on nothing deselects.
  * The selected-aircraft card floats top-left on desktop, so the plot is inset by its width while an aircraft is selected
    (the plot rescales). Below 1024 px the card covers the lower part of the view, as it does the map.
  * Not covered by tests: real layout sizes (jsdom has none; the view falls back to 960 x 560).

## Statistics (view, airport movements, occupancy window)

* **Occupancy** (`stats/occupancy.ts`, pure, tests next to it): `occupancySteps` yields after each bin and
  `computeOccupancyAsync` runs it in slices of about 12 ms on the main thread (no worker; a 3-hour, 1,300-aircraft
  recording takes about 4 s with the VATGlasses download). Each bin is sampled every 30 s. An aircraft counts for a
  position when `controlAt` says the position tracked it, or when it is inside a VATGlasses volume the position owns at
  that time and level: the first online owner of the volume (VATGlasses priority), runway conditions from the runway
  in use (`runwayConditionsHold`, region default when the recording has none). Aircraft under 50 kt are never inside
  airspace. ATIS positions are left out.
* **Positions:** `positionFirs` groups the picker per FIR. A CTR/FSS callsign prefix is a FIR; any other station
  belongs to the FIR whose online centre sectors contain its airport (`data/airports.json`) or its own sectors, else
  to the only FIR seen in its ICAO country, else to the country. `defaultPosition` is the recording's own callsign
  (the one that tracked longest when there are several), else the busiest position.
* **Hooks** (`hooks/use-statistics.ts`): `useOccupancy` waits for the VATGlasses coverage when the recording has
  controller presence, calculates once per input set and keeps the last result of the same session while a live
  recording recalculates. `useCoverage` (`hooks/use-online-sectors.ts`) loads the coverage once and shares it with the
  online sectors map layer; it loads while either needs it.
* **Movements** (`stats/movements.ts`): runway touchdowns and lift-offs from `detectMovements` (needs a sector
  package). A movement is credited to every radar position linked to the airport that tracked it before touchdown or
  after lift-off: the airport's own positions (callsign prefix = airport) and the centres of its FIR
  (`useAirportMovements` places both with `positionFirs`; without coverage, a centre in the airport's ICAO country).
  Other airports' approaches and other FIRs' centres are not credited. The rate is a normal kernel (sigma 10 min,
  cut at ±20 min, normalised to the cut kernel) in movements per hour; split by position the rate chart keeps only
  the airport's `_APP` / `_DEP` sectors (`isApproachSector`).
* **UI** (`components/stats/`): `TimeChart` (scale, pointer and keyboard inspection, click to seek, drag to select a
  range, tooltip), `charts.tsx` (occupancy bars, accumulated and rate lines, legends), `StatisticsView`,
  `PositionSelect`, `AnimatedNumber` and `OccupancyWindow`. The view's choices (`StatsPrefs`) live in App state for the
  open recording and are not saved. The window's head row is its drag handle; it ignores pointer events that bubble
  from its position list (a portal). Window position is saved with the hold window positions (key `occupancy`).
* **Not covered by tests:** real chart sizes (jsdom has no layout; tests fix `clientWidth` at 800).

## Desktop edition (frontend)

Contract: `docs/desktop/IPC_CONTRACT.md`. Status of every acceptance criterion and what is not verified: `docs/desktop/ACCEPTANCE.md`.

* **Platform adapter** (`src/desktop/`): `isDesktop()` (`runtime.ts`) checks `window.__TAURI_INTERNALS__`. `bridge.ts` has the typed `DesktopBridge` (one method per command, event subscriptions returning an unsubscribe), `getBridge()` (dynamic `import("./tauri-bridge")`, rejects in the browser) and `setBridgeForTests`. `tauri-bridge.ts` is the only file importing `@tauri-apps/*`, so the entry chunk has none (checked in `dist`). `fake-bridge.ts` is the in-memory implementation used by every desktop test. `useDesktopBridge()` returns null in the browser and never calls `getBridge` there: no Record button, indicator, quit dialog, desktop library, lanes or audio hook output, and no native call.
* **Recorder status** (`recorder-store.ts`, `use-recorder.ts`): native emits `recorder://status` at 5 Hz in every state except idle/recoverable (also in `completed` and `failed`), so the status lives in an external `RecorderStore` (`useSyncExternalStore`), not in `App`'s state. `useRecorder` returns a stable handle `{ store, run, clearError }`; components subscribe with selectors (`useRecorderSelector(store, selectState)`, `useRecorderStatus(store, enabled)`, `selectActiveStatus`) and re-render only when their selected value changes. `App` subscribes to nothing; `RecordingIndicator` selects "the status while recording, else null"; `RecordPanel` follows the full status only while it is open. `recoverable` is native's idle (IPC_CONTRACT deviation 5): the panel treats it exactly like `idle`, with a non-blocking notice linking to the Library (the count comes from the Library listing, which survives the move to `preflight`).
* **Record panel** (`RecordPanel`, `use-record-setup`, `use-recorder`): a pure view of native `RecorderStatus`. Only the selections (process, microphone, callsign, log) are local; they are sent with `start_preflight` after a 350 ms debounce, and Start stays disabled until native says `canStart`, the selection has reached native, and a microphone and callsign are set. The microphone is never auto-picked. Native lets a recording start without the SDK or voice; when `canStart` is true but either is not ready the panel shows a warning (TX is not saved, RX has no callsigns) and the disclosure repeats it (`missingSourceWarnings`). Start opens `DisclosureDialog` (checkbox required, asked for every recording); only then `start_recording(disclosureAccepted)`, with the checkbox value the dialog reports (the bridge never defaults it). `RecordingIndicator` is fixed top-centre in every mode while recording/degraded/finalizing. `QuitDialog` answers `app://quit-requested` with `confirm_quit` (its wording does not promise a tray: a tray Quit shows the window first, and Cancel leaves it visible).
* **Library**: `CaptureLibrary` (desktop sessions, "Recorded on this computer"; attach and export are disabled with an explanation for an unrecovered `recoverable` session, which native refuses) sits under the browser list inside `LibraryDialog` (new optional `desktopRecordings` node). The two lists are grouped, not interleaved. The parsed radar of a capture session is cached in the same IndexedDB under `capture:<sessionId>` (`desktop/cache-id.ts`); `useLibrary` hides those ids, and attach, import and delete drop them (`use-capture-library.ts`; delete asks native first).
* **Opening a capture** (`capture-playback.ts`): `radar/euroscope.txt` is fetched through `mediaBaseUrl` in consecutive `Range` requests of at most 16 MiB driven by `Content-Range` (native refuses a whole-file read above 512 MiB), assembled into a `File` and given to the unchanged import worker (the worker takes a Blob; progress comes from the bytes read). `buildPlayback` gives the session the map shows, the engine range (union of radar and audio when aligned, else capture time `[0, durationMs/1000]`), the clock mapping and the audio timeline. A stored alignment that does not match the parsed log's first time is ignored. App passes the playback to `openSession(session, false, playback)`; the capture state is cleared by any other open.
* **Clock mapping** (`src/audio/clock-map.ts`, pure, 23 tests): `captureMs = firstLogTimeCaptureOffsetMs + (engineSeconds - firstLogTimeSeconds) * 1000`. Engine seconds are the unwrapped log clock, so midnight needs no special case; it only matters for proposing the log date (`proposeLogDate` picks the day that puts the first header closest to `startedAtUtc`). File modification time is never used. `AlignmentDialog` confirms date and zone; it initialises its form in one place (`initialAlignmentForm`: the stored alignment when there is one, so a re-opened dialog keeps the date the user confirmed even if it differs from the proposal) and derives the proposed date instead of copying it into state. `CaptureNotice` has the live offset nudge, which replaces the manual offset, resizes the engine range to the audio (`PlaybackEngine.resizeRange`, playback continues) and is persisted 0.5 s after the last change. Every `set_radar_alignment` goes through `AlignmentSaver`: writes are chained, and a confirmed alignment drops a nudge that was still waiting (it would otherwise land afterwards and restore the old date).
* **Audio** (`src/audio/`): `AudioScheduler` is driven by the engine's `onTick`/`subscribe` (`engine-binding.ts`) and never owns time. It schedules short segments (0.5 s, at most 1 s ahead) on the audio clock, re-anchors on seek/rate/resume or sustained drift (80 ms for 3 ticks, immediately above 250 ms), has a 250 ms stall watchdog (timers in a hidden window are throttled to about 1 s, so the page `visibilitychange` stops audio at once and the first tick after the window returns resyncs; the watchdog alone bounds run-on to the 1 s lookahead), is silent when paused, scrubbing, above 2x, hidden, outside coverage and in gaps. The audio clock says when a sample is rendered, the listener hears it `AudioBackend.outputLatencySec` (`baseLatency + outputLatency`, the device's own estimate, clamped to [0, 1] s) later: sources are scheduled that much ahead and drift is measured on the heard position. `AudioContext` uses `latencyHint: "interactive"`: nothing is latency-critical, but a smaller reported latency means a smaller error in the compensation. An unreadable chunk is counted once however often it is retried (distinct paths; a later success removes it). `WebAudioBackend` (lazy `AudioContext`, per-stream gain, 12 ms fade-out) is the only browser-API file; everything else takes an injected `AudioBackend` and clock, so `scheduler.test.ts` is deterministic. Gains persist under `esplayback:audio:v1` (a separate key; `ViewerSettings` is unchanged). React only sees low-frequency status; there is no per-frame render.
* **Transport**: `TransportBar` takes an optional `audio` prop. Without it nothing changes. With it: transmission lanes under the overview (RX teal and TX violet rows, overlap outline, dashed uncertain, hatched capture gaps), the active strip ("RX (mixed)", chips become buttons when the callsign is on the radar), RX/TX mute and volume, and the accessible transmission list (click seeks to the interval start; its filter only affects the list and the lane highlighting). `MapView` takes `talkingIds` for a ring on aircraft named by the current transmission (WebGL, untested). `useCaptureAudioView` builds `talkingIds` and the transport props so that they keep their identity across the 250 ms traffic updates (latest traffic is read through a ref; `talkingIds` is replaced only when its members change; `TransportBar` derives `onSeekCapture` from the mapping and engine only), so the memoised lanes and the map's data push do not re-run (`render-stability.test.tsx`). `App` itself still re-renders about 4 Hz while playing: it reads the clock and traffic state for the sidebar, as before the desktop edition.
* **Tests**: `src/audio/*.test.ts(x)`, `src/desktop/*.test.ts(x)`; fakes in `src/test/audio-fakes.ts` and `src/test/capture-fixtures.ts`. Nothing here proves real WebView2 audio behaviour or the native side.
