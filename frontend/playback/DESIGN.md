# Design: ESplayback

The interface has two layers that follow different rules. The **chrome** (sidebar, toolbar, menus, transport,
panels, dialogs, window frames) follows the Control Center look. The **scope** and everything read like it (the map,
the final approach view, the level grid of a hold window) keeps its own notation and is not themed by the chrome.

## Direction

**Chrome.** A warm gray canvas with white (dark: near-black) hairline cards. Lines separate, fills do not: one 1 px
hairline between the sidebar and the scope, between the scope and the transport, and around every card. No shadows,
gradients, glass blur or decorative imagery. Controls are pills. There is **one ink pill**: the primary action of a
surface and the active item take `--ink` with `--on-ink` text; everything else is outlined, soft or ghost.
Blue (`--blue`) means "this is on" (an active filter, following, a switch) and is the focus ring. Orange is a
warning, red is an alert or destructive. Sentence case everywhere, no uppercase tracked labels.

**Scope.** A muted dark radar scope with low-contrast geography; aircraft and overlays are the brightest things on
it. **Green is scope notation**: the selected aircraft (ring, trail, label, route), blocked-level bands, and the
live state of playback. It reaches the chrome only where the chrome points at that same aircraft or state: the
selected dot in the traffic list, the route progress in the aircraft card, and the play button while playing.

The app has no page header and no KPI row: the shell is the sidebar on the canvas, one hairline, and the scope.

The mark (`EsPlaybackMark`, `public/favicon.svg`) is own artwork: scope range rings, a sweep wedge and a play glyph,
on an ink square in the app. The wordmark is "ES" in the data font + "playback" in the UI font, in ink at weight 600,
the only use of that weight in the chrome. The favicon and the desktop app icons still carry the earlier artwork,
green on the scope colour. No EuroScope/TopSky logos, icons or names are used as branding.

### Tokens (`src/index.css`; dark is the default, `html.dark` is set in `index.html`)

Part 1 holds the framework tokens, part 2 points the shadcn variables at them, so components keep their class names
and dark needs no second mapping. Light values come from the framework mockups; dark values are derived.

| Token | Light | Dark | Use |
| --- | --- | --- | --- |
| `--bg` | `#f3f2ef` | `#151514` | canvas: app background, sidebar, transport (`--background`, `--sidebar`) |
| `--surface` | `#ffffff` | `#1d1d1b` | cards, menus, dialogs, floating windows (`--card`, `--popover`) |
| `--sunken` | `#f7f6f3` | `#191918` | recessed areas inside a card (`--muted`) |
| `--track` | `#efede8` | `#242422` | segmented-control track, hover on a surface (`--secondary`, `--accent`) |
| `--chip` | `#e8e6e1` | `#2e2e2b` | neutral chips, slider and progress track |
| `--hover` | `#eae8e3` | `#1f1f1d` | hover on the canvas (`--sidebar-accent`) |
| `--segment` | `#ffffff` | `#3a3a36` | selected segment of a segmented control |
| `--line` / `--line-strong` | `#e7e5e0` / `#d8d6d0` | `#2c2c29` / `#3b3b37` | hairlines (`--border`) / inputs and anything floating on the scope (`--input`) |
| `--ink` / `--on-ink` | `#19191b` / `#ffffff` | `#f1f0ec` / `#19191b` | text, the ink pill (`--foreground`, `--primary`) |
| `--ink-2` / `--ink-3` / `--ink-4` | `#47474c` / `#6b6b70` / `#8f8d87` | `#c5c4be` / `#9b9a94` / `#76756f` | secondary text / tertiary text (`--muted-foreground`) / icons and placeholders only |
| `--blue` / `-soft` / `-ink` | `#3a6bc5` / `#e9f0fb` / `#2b56a6` | `#6c96e2` / `#1d2a41` / `#a8c3f4` | "on" state, focus ring (`--ring`), first data series |
| `--orange` / `-soft` / `-ink` | `#cf7f2e` / `#fbefe1` / `#8f5214` | `#cf8d48` / `#382a1a` / `#ebbc85` | warning (`--warning` is `--orange-ink`), second data series |
| `--green` / `-soft` | `#1f7a4d` / `#e4f3ea` | `#6bc495` / `#173023` | "ok" status text and chips in chrome |
| `--red` / `-soft` | `#b23a2e` / `#fbe9e6` | `#ee8b7f` / `#3a1e1a` | errors, delete (`--destructive`) |
| `--scope` | `#d9dee1` | `#12161a` | map background (notation, not chrome) |
| `--live` / `--live-foreground` | `#0b7a43` / `#ffffff` | `#22d07a` / `#04180d` | the selected aircraft and the playing state (notation, not chrome) |

Two values are this app's own, not the framework's. `--segment` exists because the dark surface is darker than the
dark track, so a selected segment drawn in `--surface` would sink instead of lift. `--scope` and `--live` carry the
notation described under *Scope notation* below.

`--ink-3` on `--hover` or `--chip` is under 4.5:1 in light. Text on a hovered or selected canvas row is therefore
`--ink-2` or `--ink`: rows set `hover:[--muted-foreground:var(--ink-2)]`.

### Shape

Radius by role: cards, dialogs and floating windows 16 px (`rounded-2xl`), panels and menus 12 (`rounded-xl`), inputs
10 (`rounded-lg`), icon buttons and menu items 8 (`rounded-md`), tags and keys 6 (`rounded-sm`); buttons, chips,
switches, sliders and segmented controls are full pills.

* **Buttons** (`ui/button.tsx`): `default` is the ink pill, `outline` a hairline pill, `secondary` a `--track` fill,
  `ghost` text only, `soft` blue-soft for something that is on, `destructive` red-soft. Ink pill hover is 88 % opacity.
* **Segmented control** (`ui/tabs.tsx`, `ui/toggle-group.tsx`): a `--track` pill with a 3 px inset; the selected
  segment is `--segment` with `--lift`, the only shadow in the app. Sidebar tabs, speeds and two-way settings use it.
* **Chips and tags** (`ui/badge.tsx`): a chip is a filled pill (blue-soft, neutral, ok, warn, destructive) and states
  something; a tag is outlined at radius 6 and names something. Keyboard keys (`ui/kbd.tsx`) are tags.
* **Menus, popovers, tooltips, dialogs**: `--surface` with a 1 px hairline, never a shadow as well. Dialogs sit on
  `--overlay`. Open and close fade only; the sheet slides.
* **Empty states**: a dashed hairline box with a circle icon, one line of text and at most one action.
* **Motion**: 120-160 ms on colour and opacity only.

### Floating windows

Hold, separation and occupancy windows are hairline cards: `rounded-2xl border border-line-strong bg-card`, a head row with the
title and a close button over a hairline, no title-bar fill and no corner handles. The head row is the drag handle.
Everything that floats on the scope (windows, the map toolbar, the aircraft card when the sidebar is collapsed) uses
`--line-strong` and no shadow: the surface and the dark scope are nearly the same lightness, and the stronger
hairline is what separates them.

### Scope notation

The final approach view's `<svg>` and the level grid inside a hold window carry the class `.scope-notation`, which
pins the slate palette they were drawn with (`--foreground`, `--muted-foreground`, `--card`, `--border`, `--muted`,
`--accent`, `--warning`, `--destructive`) and maps `--primary` back to `--live`. Inside it the Tailwind classes mean
what they meant before the chrome changed: level grid in `border-border`, blocked bands outlined in green 2 px,
conflicts in amber with a warning glyph and text, the selected entry green. Anything new that is read like the scope
goes inside this class; anything that is a control stays outside it. Map layer colours are literals in the map code
(see *Map styling*) and are not tokens.

## Layout

```
┌────────────┬──────────────────────────────────────────────┐
│ name ⇕  ⟨B │(Map|Final)│[▤][Holds▾][Separation▾]│[Layers▾]⚙│[Name▾]│
│ Traffic    │                                          [+]  │
│ Events     │              MAP (fills everything)      [−]  │
│ Config     │                                          [⤢]  │
│ ────────── │                                          [⌖]  │
│ aircraft   │                                               │
├────────────┴──────────────────────────────────────────────┤
│                     ▁▂▅▇▆▃▂▁ | |    |   (density + events) │
│ ⟲10  ▶  ⟳10  [1× 2× 5× 10× 20×]  18:02:20 ━━●━━━━━━ 0:31 / 9:02 │
└───────────────────────────────────────────────────────────┘
```

* **≥ 1024 px:** sidebar with review tasks only (tabs *Traffic* / *Events* / *Configuration*) + map + bottom
  transport. The recording name in the sidebar header is a switcher: it opens the **Library** dialog (saved
  recordings, import, sector files, storage). *My sessions* and *Other controllers* sit under it for a
  signed-in controller. The selected-aircraft card docks under the tabs, so the map stays clear;
  the list gets shorter while an aircraft is selected. The sidebar collapses (header button or `B`) for a full-width
  map; then a "Show sidebar" button sits top-left and the aircraft card floats there.
* **No session:** one centred panel on the map (recent recordings + import); nothing else floats over the map.
* **Map toolbar (top right):** four kinds of control, each with one look, in up to four groups split by a hairline: the
  view (segmented control, plus the runway menu in the final view) | panels (*Strip board*, *Holds*, *Separation*,
  *Occupancy*) | display (*Layers*, the gear) | the account, where server
  sign-in is configured. A panel toggle such as *Strip board* or *Occupancy* shows a pressed
  (`soft`) state and has no chevron; a button that opens a menu or popover ends in a chevron; the gear opens the
  Settings dialog. The account control is the ink pill *Sign in with VATSIM*, or the controller's name with a menu of
  the server session views and *Sign out*. Waiting access requests show as a button beside it. With the sidebar
  collapsed, the two session buttons move into the toolbar. While a session is open, a failed sign-in shows in a card
  under the row; the start panel shows it otherwise. *Separation* has its own icon (`UnfoldHorizontal`, also on the aircraft card and traffic rows); the
  ruler belongs to the distance ruler in the icon column. Labels give way to icons as soon as the row would wrap,
  measured, so the runway menu, count badges and a docked strip board all count: the panel labels go first, then the
  view and *Layers* labels and the controller's name with the hairlines (*Sign in* always keeps its text); the buttons wrap only after that. Map actions stay as an icon column
  below (zoom, fit, follow, ruler). The menus hold only what is used while
  reviewing; preferences that are set once (position source, transition altitude, separation rules, glide path angle,
  photos, single-key shortcuts) live in the **Settings** dialog behind the gear button at the end of the toolbar.
  *Layers* is the one place for everything the map draws: traffic (trail lines, leader lines, labels, level-off arc),
  overlays (holds, procedures, online sectors, the separation scope's airspace; each only when the session can draw
  it) and the base map. The map's right-click menu is a shortcut to the traffic options and opens *Layers*. The
  Statistics view draws no traffic, so it has no *Layers*.
* **View switch (first in the map toolbar, only with a session open):** a segmented control that says what fills the
  main area: *Map* (default), *Final* (approach) or *Stats* (statistics); `V` cycles, and each segment's tooltip names
  the view and the key. It is not remembered between visits. The map stays mounted underneath,
  so its position and zoom are unchanged on return. In the final approach view a runway button follows it (*In use* or a
  runway end of an airport with traffic), the zoom / fit / follow column is gone, and *Layers* keeps only the trail
  lines. When the runway has no approach path in the package, the runway menu says the glide path is assumed and
  opens its angle in Settings.
* **Timeline:** an overview row above the slider: aircraft-count density (busiest 10 minutes outlined, click to jump)
  with the separation-event ticks on top.
* **< 1024 px:** the sidebar becomes a left Sheet opened by one button on the map (only with a session open); selected-aircraft details float
  above the transport; speeds collapse into a Select; the timeline moves above the buttons.
* The transport is always visible, disabled (not hidden) with no session, so the layout never jumps.

## Components

All UI primitives come from shadcn/ui via the official CLI (`button, input, slider, select, switch, tabs,
tooltip, badge, progress, alert, alert-dialog, dialog, sheet, scroll-area, separator, toggle, toggle-group,
sonner, skeleton, popover, label, card, dropdown-menu, kbd`). The generated files in `src/components/ui/` carry
the Control Center shapes (see *Shape*): `button.tsx` has the extra `soft` variant, `tabs.tsx` and `toggle-group.tsx`
are segmented controls without the stock `variant` / `spacing` props, `tooltip.tsx` has no arrow. Two also differ
for accessibility: `slider.tsx` (accepts `thumbLabel` / `thumbValueText` so the thumb has a name and a clock-time
value) and `progress.tsx` (forwards `value` to Radix so `aria-valuenow` exists). Re-running the CLI with
`--overwrite` would revert all of this. Icons are Lucide.

## Map styling

* Basemap: Protomaps flavor re-tinted by `scopeFlavor()` in `src/lib/map-style.ts` for the dark/black/grayscale
  flavors: scope background `#12161a`, land `#171c20`, water `#10151a`, roads `#242b30`-`#323d44`, boundaries
  `#4a565d`, labels `#76828a`. Light flavors ship unchanged.
* Aircraft: VATSIM Radar icon of the filed type (`src/assets/aircraft`, credited in Settings → Credits), light
  `#d5dade` with a near-black outline, rotated to heading and sized by type. An unknown type, or an icon that has not
  loaded, shows an airliner silhouette. Selected = green `#22d07a` + ring.
* Labels: callsign; when zoomed in, a second line with level, trend, cleared level and ground speed, and a third
  with what is assigned (heading or direct, speed, rate) when anything is. Aircraft we have assumed show these
  lines at every zoom. The selected aircraft gets the extended label on a backing box, joined to the symbol by a
  leader line: tracking controller, type / wake / squawk, level / ground speed / requested level / destination,
  then `CFL AHDG ASP ARC` with the field names dimmed where unset. Tracking controller and assignments are shown
  on the label only, not in the aircraft card. Zeros are slashed. Halo `#0b0e10`, collision-hidden when crowded;
  the selected label wins, then assumed aircraft. Any label can be dragged to another spot around its symbol; it then
  keeps that screen offset as the aircraft moves, pans and zooms, joined to the symbol by a leader line pointing in
  whatever direction it sits. Moved labels last for the open session; the map's right-click menu resets them.
* Selected aircraft's route (needs a sector for fix positions; `src/lib/route-geo.ts`): green like its trail, from
  the present position to the next fix and on along the plan (assigned SID / STAR included), fix names labelled.
  A direct joins the aircraft to that fix and drops what it skips; on a heading the route is drawn apart from the
  aircraft.
* Sector state colours (labels and position symbols, `--sector-*` in `src/index.css`): unconcerned grey `#98a3aa`,
  concerned light green `#a8e89f`, assumed white, transferred light blue `#8ecbfa`. During a transfer only the
  callsign changes: white when offered to us, orange `#ff9d47` when offered by us. Recordings without ownership
  data keep the neutral look: light grey labels, selected green.
* Trails: thin grey (`#8a959c`) lines; the selected aircraft's trail is green and thicker.
* Overlays on dark: SID amber `#e0a53a`, STAR teal `#4ec9c0` (dashed), holds muted violet `#b9a6e8`.

## Final approach view

One approach, 15 NM, running to the left or the right as the sector package defines it for EuroScope's Approach Path Window
(by course when the package has no approach path for the runway), in two panels that share the distance axis: **profile** (altitude against distance to the threshold) and **plan** (offset from the centreline, +/- 2 NM, compass
sides labelled). Colours follow EuroScope's approach path window: glide path sector steel blue (`--fap-glide`),
localizer sector tan (`--fap-loc`), both at 40% over the scope with a light centre line; the runway is a thick light
bar. A parallel runway is a dashed line in the plan with its designator.

Aircraft are diamonds: filled light when inbound on this centreline (the *sequence*), hollow grey otherwise (on base,
for a parallel runway, passing through). Sequence labels: callsign + wake category, then distance to the threshold, ground
speed and the assigned speed when there is one. Between the panels, a dimension line joins each aircraft to the one
ahead with the distance between them: neutral, amber when close, red when the separation tool would call it an
infringement (same rules and reduced-final settings; the required minimum is in the tooltip). Selected = green with a
ring and a dashed guide through both panels; trails use the map's trail length. No legend: the notation is the map's.

## Statistics view

One scrolling page in the main area, in this order:

* **Header:** *Statistics*, the position picker (positions grouped per FIR, the recording's own FIR first, the
  recording's position marked *you*) and, while a range is selected, its times with *Clear range*.
* **Occupancy** (bars, like the TopSky occupancy window): aircraft per bin (2 minutes, longer for long recordings, at
  most 240 bins) for the chosen position, stacked *assumed, in sector* (`--stat-assumed`), *in sector, not assumed*
  (`--stat-inside`) and *assumed, outside sector* (`--stat-outside`). Hatched where the position was offline.
* **Summary:** at playback time, then the whole recording or the selected range. Numbers count up when they change.
* **Airport movements:** the airport picker, then *Show* (arrivals, departures, both) and *Split by* (none, position,
  runway) on one line. Two cards: *Accumulated movements* always shows arrivals, departures and the total;
  *Operational rate per hour* follows *Show* and *Split by*, and split by position it shows only the airport's own
  approach and departure sectors. Each chart has its own legend; a legend entry hides or shows its line.
* **Positions in this recording:** a table, 5 rows by default (5 / 10 / 25) with pages. A row shows that position's
  occupancy.

Cards carry a title and nothing else. Warnings (no ownership data, no VATGlasses match, regions that failed to load)
are the only extra text and are amber. Every chart has the same interaction: hover or the arrow keys inspect a bin or
minute (the tooltip changes side past 62 % of the width, an `aria-live` line reads the values), a click moves the
playhead, a drag of at least a minute selects a range for every chart and the summary, Escape ends the inspection.
The playhead is the green `--live` line. Bars rise from the baseline one after another and lines draw from left to
right; reduced motion turns both off. Line series use blue and orange first (`--blue`, `--orange`), then
`--stat-3` to `--stat-6`; the total is `--ink`.

The **occupancy window** (*Occupancy* in the map toolbar) is the same chart for 3 hours around the playhead, with the
aircraft count now and the position picker; it shares the chosen position with the view.

## Type and density

Geist Variable at 13 px base (the framework sets 13.5; the lists beside the scope keep their row counts at 13).
Weights are 450 for text and 550 for emphasis and titles. Nothing in the chrome is under 11.5 px. Callsigns, levels,
clocks and numeric fields use **JetBrains Mono Variable** (`@fontsource-variable`, bundled) as `font-mono` with
tabular numerals, so values do not jitter while playing.

This is a dense tool, so controls keep compact heights where the framework's 36-40 px would cost scope: buttons are
32 px by default, 28 (`sm`) and 24 (`xs`) in toolbars and rows, 40 (`lg`) for the one action of an empty state; menu
items are 32 px; inputs 32 px. Shape, colour and type come from the framework at every size. Hit areas are >= 24 px.

## Accessibility

* Every icon-only control has an `aria-label` and a tooltip with its shortcut.
* Timeline is a real slider with a name and spoken clock value; arrow keys work and never strand the clock.
* One focus ring for the whole app: 2 px `--blue` with a 2 px gap, set once on `:focus-visible` in `src/index.css`,
  visible on every interactive element including the map canvas. Rows that fill a scrolling list draw it 2 px inside
  so the list does not clip it. It is not green: on the scope green means "selected".
* Alerts use `role="alert"`/`status`; progress is a real progressbar with a value.
* Colour is never the only signal: selected state also has a ring, "Following" text and `aria-pressed`.
* `prefers-reduced-motion` disables map easing and CSS transitions.
