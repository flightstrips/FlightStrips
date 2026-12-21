import type { SidebarTab } from "@/components/SessionSidebar"

export const WELCOME_KEY = "session-viewer:welcome-seen:v1"

/** Storage can throw (private mode, blocked site data). Unknown counts as "not seen"; callers guard against looping. */
export function hasSeenWelcome(): boolean {
  try {
    return localStorage.getItem(WELCOME_KEY) === "1"
  } catch {
    return false
  }
}

export function markWelcomeSeen(): void {
  try {
    localStorage.setItem(WELCOME_KEY, "1")
  } catch {
    // Ignore: the splash is then limited to once per page load by the caller.
  }
}

export interface TourStep {
  id: string
  /** Value of a `data-tour` attribute; null = centered callout with no spotlight. */
  target: string | null
  /** Sidebar tab this step describes. */
  tab?: SidebarTab
  title: string
  body: string
}

export const TOUR_STEPS: readonly TourStep[] = [
  {
    id: "library",
    target: "library",
    title: "Library",
    body: "Click the recording name to open the library: saved recordings, import (.txt), sector files (.sct, .ese, .rwy or a .zip) and storage. You can also drop files anywhere on the window. The session you had open last reopens on the next visit.",
  },
  {
    id: "config",
    target: "sidebar",
    tab: "config",
    title: "Configuration",
    body: "Choose the sector package for this session at the top. Active runways are detected from the recording and can be overridden. SID/STAR display and per-procedure traffic filters appear once a sector package is attached.",
  },
  {
    id: "traffic",
    target: "sidebar",
    tab: "traffic",
    title: "Traffic",
    body: "Search by callsign, filter and sort, and click a row to select the aircraft. Its details dock under the list.",
  },
  {
    id: "map",
    target: "map-controls",
    title: "Map tools",
    body: "Zoom, fit traffic and follow the selected aircraft. Holds opens hold windows once a session is loaded; Layers holds everything the map draws: traffic, overlays and the base map; the gear opens Settings for preferences you set once. B hides the sidebar for a full-width map. Click an aircraft on the map for its card.",
  },
  {
    id: "separation",
    target: "separation",
    title: "Separation",
    body: "Automatic loss-of-separation detection and manual pair checks (Ctrl/Shift-click aircraft). The Events tab lists every event in the session; [ and ] step through them.",
  },
  {
    id: "transport",
    target: "transport",
    title: "Playback",
    body: "Play or pause, skip 10 s, change speed and drag the timeline to scrub. Press ? for all keyboard shortcuts.",
  },
]

export interface Box {
  left: number
  top: number
  width: number
  height: number
}

/** Place a callout beside the target (right, left, below, above); null when none fits so the caller centers it. */
export function placeCallout(
  target: Box,
  size: { width: number; height: number },
  viewport: { width: number; height: number },
  gap = 12,
  margin = 8,
): { left: number; top: number } | null {
  const clamp = (v: number, min: number, max: number) => Math.max(min, Math.min(max, v))
  const maxLeft = viewport.width - size.width - margin
  const maxTop = viewport.height - size.height - margin
  const candidates = [
    { left: target.left + target.width + gap, top: clamp(target.top, margin, maxTop) },
    { left: target.left - gap - size.width, top: clamp(target.top, margin, maxTop) },
    { left: clamp(target.left + target.width / 2 - size.width / 2, margin, maxLeft), top: target.top + target.height + gap },
    { left: clamp(target.left + target.width / 2 - size.width / 2, margin, maxLeft), top: target.top - gap - size.height },
  ]
  return (
    candidates.find(
      (c) => c.left >= margin && c.top >= margin && c.left + size.width <= viewport.width - margin && c.top + size.height <= viewport.height - margin,
    ) ?? null
  )
}
