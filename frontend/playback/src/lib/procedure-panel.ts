/** Pure logic behind the Procedures panel: which procedures are listed/drawn, counts, and the filter link. */
import type { Procedure, ProcedurePrefs, SectorPackage, TrackAssignment, TrafficFilter } from "@/sector/types"
import { NO_PROCEDURE_ID } from "@/lib/traffic-view"

export const RUNWAY_IN_USE = "in-use"

export interface ResolvedProcedurePrefs {
  /** Master switch: procedures drawn on the map. Default ON; only an explicit user toggle turns it off. */
  enabled: boolean
  /** Active airports (with procedures) the user switched off. Everything else is on. */
  disabled: ReadonlySet<string>
  /** Resolved runway choice per active airport: `in-use` or an active designator. */
  runways: ReadonlyMap<string, string>
  sids: boolean
  stars: boolean
  hidden: ReadonlySet<string>
  linkFilter: boolean
}

export const airportOn = (prefs: Pick<ResolvedProcedurePrefs, "disabled">, airport: string) => !prefs.disabled.has(airport)

/**
 * Applies defaults: panel on (unless the user switched it off: `enabledSet`), every active airport on, both kinds on,
 * runway "in use", nothing unchecked. Legacy single-airport prefs (`airport`/`runway`) keep that runway for that airport
 * and disable nothing. A stored runway that is not active at its airport (`runwaysFor`) falls back to "in use" (so does
 * the retired `all`); stored airports that are not in `airports` are ignored.
 */
export function resolveProcedurePrefs(
  p: ProcedurePrefs | undefined,
  airports: readonly string[],
  runwaysFor?: (airport: string) => readonly string[],
): ResolvedProcedurePrefs {
  const runways = new Map<string, string>()
  for (const a of airports) {
    const stored = p?.runways?.[a] ?? (p?.airport === a ? p.runway : undefined)
    runways.set(a, stored && stored !== RUNWAY_IN_USE && runwaysFor?.(a).includes(stored) ? stored : RUNWAY_IN_USE)
  }
  return {
    // Earlier versions defaulted to off and stored `enabled` without the marker: only a marked toggle is honoured.
    enabled: p?.enabledSet ? (p.enabled ?? true) : true,
    disabled: new Set((p?.disabledAirports ?? []).filter((a) => airports.includes(a))),
    runways,
    sids: p?.sids ?? true,
    stars: p?.stars ?? true,
    hidden: new Set(p?.hiddenIds ?? []),
    linkFilter: p?.linkFilter ?? false,
  }
}

/** Runway in use per direction at the playback time (undefined = unknown). */
export interface RunwaysInUse {
  departure?: string
  arrival?: string
}

/** Active runways of one airport per direction (see `activeRunways`). */
export interface ActiveRunwayChoice {
  departure: readonly string[]
  arrival: readonly string[]
}

/**
 * Procedures of the chosen airport for the enabled kinds on active runways only, filtered by the runway choice. With
 * "in use", SIDs follow the departure runway and STARs the arrival runway; a direction with no runway in use right now
 * falls back to its active runways.
 */
export function listProcedures(
  sector: Pick<SectorPackage, "procedures"> | undefined,
  prefs: Pick<ResolvedProcedurePrefs, "sids" | "stars"> & { airport: string | undefined; runway: string },
  inUse: RunwaysInUse,
  active: ActiveRunwayChoice,
): Procedure[] {
  if (!sector || !prefs.airport) return []
  const out = sector.procedures.filter((p) => {
    if (p.airport !== prefs.airport) return false
    if (p.kind === "SID" ? !prefs.sids : !prefs.stars) return false
    if (!active.departure.includes(p.runway) && !active.arrival.includes(p.runway)) return false
    if (prefs.runway === RUNWAY_IN_USE) {
      const rw = p.kind === "SID" ? inUse.departure : inUse.arrival
      return rw === undefined ? (p.kind === "SID" ? active.departure : active.arrival).includes(p.runway) : p.runway === rw
    }
    return p.runway === prefs.runway
  })
  return out.sort((a, b) => a.name.localeCompare(b.name, "en", { numeric: true }) || a.runway.localeCompare(b.runway))
}

/** Listed procedures that are checked (not hidden). */
export const shownProcedures = (list: readonly Procedure[], hidden: ReadonlySet<string>): Procedure[] => list.filter((p) => !hidden.has(p.id))

/** Aircraft per procedure id over the session's assignments. */
export function procedureCounts(assignments: ReadonlyMap<string, TrackAssignment>): Map<string, number> {
  const m = new Map<string, number>()
  for (const a of assignments.values()) {
    for (const p of [a.sid, a.star]) {
      if (p && p.source !== "unknown" && p.procedureId) m.set(p.procedureId, (m.get(p.procedureId) ?? 0) + 1)
    }
  }
  return m
}

/** The ids the filter should carry when linked to the map: checked procedures of enabled kinds (a sentinel when none). */
export function linkedIds(
  prefs: Pick<ResolvedProcedurePrefs, "sids" | "stars">,
  shown: readonly Procedure[],
): { sidIds: string[]; starIds: string[] } {
  const sidIds = prefs.sids ? shown.filter((p) => p.kind === "SID").map((p) => p.id) : []
  const starIds = prefs.stars ? shown.filter((p) => p.kind === "STAR").map((p) => p.id) : []
  if (sidIds.length === 0 && starIds.length === 0 && (prefs.sids || prefs.stars)) return { sidIds: [NO_PROCEDURE_ID], starIds: [] }
  return { sidIds, starIds }
}

const same = (a: readonly string[] | undefined, b: readonly string[]) => (a?.length ?? 0) === b.length && b.every((x, i) => a![i] === x)

/** Returns the filter with sidIds/starIds replaced, or the same object if nothing changed. */
export function withProcedureIds(f: TrafficFilter, sidIds: string[], starIds: string[]): TrafficFilter {
  if (same(f.sidIds, sidIds) && same(f.starIds, starIds)) return f
  return { ...f, sidIds, starIds }
}

/** Adds or removes one procedure id in the filter. */
export function toggleProcedureFilter(f: TrafficFilter, p: Pick<Procedure, "id" | "kind">): TrafficFilter {
  const key = p.kind === "SID" ? "sidIds" : "starIds"
  const cur = f[key] ?? []
  return { ...f, [key]: cur.includes(p.id) ? cur.filter((x) => x !== p.id) : [...cur, p.id] }
}

/** Adds these ids to the kind's filter, or removes them all when every one is already in it (other airports' ids stay). */
export function toggleIdsFilter(f: TrafficFilter, kind: "SID" | "STAR", ids: string[]): TrafficFilter {
  const key = kind === "SID" ? "sidIds" : "starIds"
  const cur = f[key] ?? []
  const all = ids.length > 0 && ids.every((id) => cur.includes(id))
  return { ...f, [key]: all ? cur.filter((x) => !ids.includes(x)) : [...cur, ...ids.filter((x) => !cur.includes(x))] }
}

/** Replaces one kind's id filter with these procedures, or clears it when it already equals them. */
export function toggleKindFilter(f: TrafficFilter, kind: "SID" | "STAR", ids: string[]): TrafficFilter {
  const key = kind === "SID" ? "sidIds" : "starIds"
  const cur = f[key] ?? []
  const equal = ids.length > 0 && cur.length === ids.length && ids.every((id) => cur.includes(id))
  return { ...f, [key]: equal ? [] : ids }
}
