import type { AircraftState } from "@/lib/core-types"
import type { TrafficFilter, TrackAssignment, TrafficSortKey } from "@/sector/types"
import { matchesFilter } from "@/lib/sector-api"
import type { TrackIndex } from "@/lib/track-index"

export type Visibility = "show" | "dim" | "hide"
/** trackId -> how to draw it. `null` where a predicate is accepted means "everything shown". */
export type VisibilityFn = (trackId: string) => Visibility

export const SORT_KEYS: { key: TrafficSortKey; label: string }[] = [
  { key: "callsign", label: "Callsign" },
  { key: "departure", label: "Departure" },
  { key: "destination", label: "Destination" },
  { key: "sid", label: "SID" },
  { key: "star", label: "STAR" },
  { key: "altitude", label: "Altitude" },
  { key: "firstSeen", label: "First seen" },
]
export type SortSpec = { key: TrafficSortKey; dir: "asc" | "desc" }
export const DEFAULT_SORT: SortSpec = { key: "callsign", dir: "asc" }

export const isFilterActive = (f: TrafficFilter | undefined | null): boolean =>
  !!f &&
  (f.departures.length > 0 ||
    f.destinations.length > 0 ||
    f.sids.length > 0 ||
    f.stars.length > 0 ||
    f.sources.length > 0 ||
    (f.sidIds?.length ?? 0) > 0 ||
    (f.starIds?.length ?? 0) > 0)

/** The filter with every criterion cleared (mode kept). Id lists are only emitted if the filter had them. */
export function clearCriteria(f: TrafficFilter): TrafficFilter {
  const out: TrafficFilter = { ...f, departures: [], destinations: [], sids: [], stars: [], sources: [] }
  if (f.sidIds !== undefined) out.sidIds = []
  if (f.starIds !== undefined) out.starIds = []
  return out
}

/**
 * Builds the predicate handed to the map layer. The selected aircraft is always shown. Returns null when no filter is
 * active so the map takes its fast path. Pure: never touches playback timing or the traffic controller's clock.
 */
export function buildVisibility(
  filter: TrafficFilter | undefined | null,
  assignments: ReadonlyMap<string, TrackAssignment>,
  selectedId: string | null,
): VisibilityFn | null {
  if (!filter || !isFilterActive(filter)) return null
  const miss: Visibility = filter.mode === "dim" ? "dim" : "hide"
  return (id) => {
    if (id === selectedId) return "show"
    const a = assignments.get(id) ?? { trackId: id }
    return matchesFilter(a, filter) ? "show" : miss
  }
}

const firstSeenCache = new WeakMap<object, Map<string, number>>()
/** trackId -> first report time, built once per track index (the entries array identifies a session). */
function firstSeenMap(index: Pick<TrackIndex, "entries">): Map<string, number> {
  let m = firstSeenCache.get(index.entries)
  if (!m) {
    m = new Map()
    for (const e of index.entries) m.set(e.id, e.start)
    firstSeenCache.set(index.entries, m)
  }
  return m
}

/** Sorts live states. Missing values always sort last, regardless of direction. */
export function sortStates(
  states: readonly AircraftState[],
  assignments: ReadonlyMap<string, TrackAssignment>,
  sort: SortSpec,
  index?: Pick<TrackIndex, "entries">,
): AircraftState[] {
  const first = sort.key === "firstSeen" && index ? firstSeenMap(index) : new Map<string, number>()
  const val = (s: AircraftState): string | number | undefined => {
    const a = assignments.get(s.trackId)
    switch (sort.key) {
      case "callsign":
        return s.callsign
      case "departure":
        return a?.departure
      case "destination":
        return a?.destination
      case "sid":
        return a?.sid?.name
      case "star":
        return a?.star?.name
      case "altitude":
        return s.pressureAltitude ?? s.altitude
      case "firstSeen":
        return first.get(s.trackId)
    }
  }
  const dir = sort.dir === "asc" ? 1 : -1
  return [...states].sort((x, y) => {
    const a = val(x)
    const b = val(y)
    const am = a === undefined || a === ""
    const bm = b === undefined || b === ""
    if (am !== bm) return am ? 1 : -1
    let c = 0
    if (!am) c = typeof a === "number" && typeof b === "number" ? a - b : String(a).localeCompare(String(b), undefined, { numeric: true })
    return c !== 0 ? c * dir : x.callsign.localeCompare(y.callsign, undefined, { numeric: true })
  })
}

/** Rows to show in the sidebar for the active filter: hidden ones removed, dimmed ones kept (flagged). */
export function applyVisibility(states: readonly AircraftState[], vis: VisibilityFn | null): { state: AircraftState; dim: boolean }[] {
  const out: { state: AircraftState; dim: boolean }[] = []
  for (const s of states) {
    const v = vis ? vis(s.trackId) : "show"
    if (v !== "hide") out.push({ state: s, dim: v === "dim" })
  }
  return out
}

export type FilterGroup = "departures" | "destinations" | "sids" | "stars" | "sidIds" | "starIds" | "sources"
export const FILTER_GROUPS: { group: FilterGroup; label: string }[] = [
  { group: "departures", label: "Departure" },
  { group: "destinations", label: "Arrival" },
  { group: "sids", label: "SID" },
  { group: "stars", label: "STAR" },
  { group: "sidIds", label: "SID" },
  { group: "starIds", label: "STAR" },
  { group: "sources", label: "Source" },
]

export function filterChips(f: TrafficFilter): { group: FilterGroup; groupLabel: string; value: string }[] {
  const out: { group: FilterGroup; groupLabel: string; value: string }[] = []
  for (const g of FILTER_GROUPS) for (const v of (f[g.group] ?? []) as string[]) out.push({ group: g.group, groupLabel: g.label, value: v })
  return out
}

/** Id value meaning "no procedure is visible": matches no aircraft (used by the visibility link). */
export const NO_PROCEDURE_ID = "(none)"

/** Readable form of a procedure id `KIND:AIRPORT:RUNWAY:NAME` -> "LANGO2C · 22R" (falls back to the raw id). */
export function procedureIdLabel(id: string): string {
  if (id === NO_PROCEDURE_ID) return "none visible"
  const [kind, , runway, ...rest] = id.split(":")
  const name = rest.join(":")
  return (kind === "SID" || kind === "STAR") && runway && name ? `${name} · ${runway}` : id
}

// --- hold filter (UI-side; the sector core's TrafficFilter knows nothing about holds) ----------------------

/** "Held traffic only" and per-fix filtering. Composed on top of the sector filter predicate. */
export interface HoldFilter {
  heldOnly: boolean
  /** Hold fixes to keep (empty = any). An aircraft matches when it is assigned to one of them (any column). */
  fixes: string[]
}
export const EMPTY_HOLD_FILTER: HoldFilter = { heldOnly: false, fixes: [] }
export const isHoldFilterActive = (f: HoldFilter | undefined | null): boolean => !!f && (f.heldOnly || f.fixes.length > 0)

/** Minimal snapshot shape the predicate needs (kept structural so tests need no core types). */
export interface HoldSnapshotLike {
  fix: string
  aircraft: readonly { trackId: string; column: string }[]
}

/** Track ids matching the hold filter at one snapshot set. `heldOnly` = in the Hold column; fixes = assigned there. */
export function holdMatchIds(f: HoldFilter, snapshots: readonly HoldSnapshotLike[]): Set<string> {
  const fixes = new Set(f.fixes)
  const out = new Set<string>()
  for (const s of snapshots) {
    if (fixes.size > 0 && !fixes.has(s.fix)) continue
    for (const a of s.aircraft) if (!f.heldOnly || a.column === "holding") out.add(a.trackId)
  }
  return out
}

/**
 * Adds the hold filter to an existing visibility predicate. Hide beats dim; the selected aircraft is never made
 * less visible than the base predicate allows. Returns `base` unchanged when the hold filter is inactive.
 */
export function composeHoldVisibility(
  base: VisibilityFn | null,
  holdFilter: HoldFilter | undefined | null,
  snapshots: readonly HoldSnapshotLike[],
  selectedId: string | null,
  mode: "hide" | "dim",
): VisibilityFn | null {
  if (!holdFilter || !isHoldFilterActive(holdFilter)) return base
  const ids = holdMatchIds(holdFilter, snapshots)
  const miss: Visibility = mode === "dim" ? "dim" : "hide"
  return (id) => {
    const v = base ? base(id) : "show"
    if (v === "hide" || id === selectedId || ids.has(id)) return v
    return miss
  }
}
