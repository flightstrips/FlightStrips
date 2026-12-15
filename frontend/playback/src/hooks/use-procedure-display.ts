import { useCallback, useEffect, useMemo, useRef } from "react"
import { activeRunways, allActive } from "@/lib/active-runways"
import { buildProcedureOverlay, selectShownProcedures, type ProcedureOverlay } from "@/lib/procedure-geo"
import {
  RUNWAY_IN_USE,
  airportOn,
  linkedIds,
  listProcedures,
  procedureCounts,
  resolveProcedurePrefs,
  shownProcedures,
  withProcedureIds,
  type ResolvedProcedurePrefs,
  type RunwaysInUse,
} from "@/lib/procedure-panel"
import { runwayAt, type SessionPrefs } from "@/lib/sector-api"
import type { Procedure, ProcedurePrefs, RunwayOverride, RunwayUsePeriod, SectorPackage, TrackAssignment, TrafficFilter } from "@/sector/types"

export interface ProcedureDisplayArgs {
  sector: SectorPackage | undefined
  assignments: ReadonlyMap<string, TrackAssignment>
  prefs: SessionPrefs
  prefsLoaded: boolean
  patchPrefs: (p: Partial<SessionPrefs>) => void
  /** Playback time (log clock seconds): decides "runway in use". */
  time: number
  periods: RunwayUsePeriod[]
  overrides: RunwayOverride[]
  filter: TrafficFilter
  selectedAssignment: TrackAssignment | undefined
}

/** One active airport with procedures, as the panel shows it. */
export interface AirportProcedures {
  airport: string
  enabled: boolean
  /** `in-use` or an active designator. */
  runway: string
  /** Active runways (both directions) for the runway select. */
  runways: string[]
  inUse: RunwaysInUse
  /** Enabled kinds on the chosen runway(s) (checked or not); empty while the airport is off. */
  procedures: Procedure[]
}

export interface ProceduresPanelModel {
  prefs: ResolvedProcedurePrefs
  /** Airports with procedures and active runways, busiest first (empty = nothing detected in this recording). */
  airports: AirportProcedures[]
  counts: ReadonlyMap<string, number>
  filter: TrafficFilter
  onChange: (patch: Partial<ProcedurePrefs>) => void
  onFilterChange: (f: TrafficFilter) => void
}

export interface ProcedureDisplay {
  overlay: ProcedureOverlay
  /** undefined when no sector with procedures is attached. */
  panel: ProceduresPanelModel | undefined
  enabled: boolean
  setEnabled: (on: boolean) => void
}

/** Wires the persisted Procedures panel state to the map overlay and (optionally) the traffic filter. */
export function useProcedureDisplay(a: ProcedureDisplayArgs): ProcedureDisplay {
  const { sector, assignments, prefs: sessionPrefs, prefsLoaded, patchPrefs, time, periods, overrides, filter, selectedAssignment } = a
  const stored = sessionPrefs.procedures

  const active = useMemo(() => activeRunways(periods, sector, overrides), [periods, sector, overrides])
  const activeOf = useMemo(() => new Map(active.map((a) => [a.airport, a])), [active])

  // Only airports with procedures and active runways; busiest (most departures + arrivals in the session) first,
  // ties alphabetical.
  const byAirport = useMemo(() => {
    const m = new Map<string, Procedure[]>()
    for (const p of sector?.procedures ?? []) {
      const l = m.get(p.airport)
      if (l) l.push(p)
      else m.set(p.airport, [p])
    }
    return m
  }, [sector])
  const airportIds = useMemo(() => {
    const traffic = new Map<string, number>()
    for (const t of assignments.values()) {
      if (t.departure) traffic.set(t.departure, (traffic.get(t.departure) ?? 0) + 1)
      if (t.destination) traffic.set(t.destination, (traffic.get(t.destination) ?? 0) + 1)
    }
    return [...byAirport.keys()]
      .filter((x) => activeOf.has(x))
      .sort((x, y) => (traffic.get(y) ?? 0) - (traffic.get(x) ?? 0) || x.localeCompare(y))
  }, [byAirport, assignments, activeOf])
  const prefs = useMemo(
    () => resolveProcedurePrefs(stored, airportIds, (a) => allActive(activeOf.get(a))),
    [stored, airportIds, activeOf],
  )

  // Runway in use per airport and direction at the playback time. Only the key string is recomputed per tick; the map
  // (and everything downstream) changes identity only when some airport's runway in use actually changes.
  const inUseKey = sector
    ? airportIds
        .map((a) => `${a}|${runwayAt(periods, a, true, time, overrides, sector.activeRunways) ?? ""}|${runwayAt(periods, a, false, time, overrides, sector.activeRunways) ?? ""}`)
        .join(";")
    : ""
  const inUseMap = useMemo(() => {
    const m = new Map<string, RunwaysInUse>()
    for (const e of inUseKey.split(";")) {
      if (!e) continue
      const [a, dep, arr] = e.split("|")
      m.set(a, { departure: dep || undefined, arrival: arr || undefined })
    }
    return m
  }, [inUseKey])

  const airports = useMemo<AirportProcedures[]>(
    () =>
      airportIds.map((airport) => {
        const act = activeOf.get(airport)
        const choice = { departure: act?.departure ?? [], arrival: act?.arrival ?? [] }
        const enabled = airportOn(prefs, airport)
        const runway = prefs.runways.get(airport) ?? RUNWAY_IN_USE
        const inUse = inUseMap.get(airport) ?? {}
        return {
          airport,
          enabled,
          runway,
          runways: allActive(act),
          inUse,
          procedures: enabled ? listProcedures({ procedures: byAirport.get(airport) ?? [] }, { airport, runway, sids: prefs.sids, stars: prefs.stars }, inUse, choice) : [],
        }
      }),
    [airportIds, activeOf, prefs, inUseMap, byAirport],
  )
  const shown = useMemo(() => airports.flatMap((a) => shownProcedures(a.procedures, prefs.hidden)), [airports, prefs.hidden])
  const counts = useMemo(() => procedureCounts(assignments), [assignments])

  const overlay = useMemo(
    () => buildProcedureOverlay(sector, selectShownProcedures(sector, selectedAssignment, prefs.enabled ? shown : [])),
    [sector, selectedAssignment, prefs.enabled, shown],
  )

  const onChange = useCallback(
    (patch: Partial<ProcedurePrefs>) => patchPrefs({ procedures: { ...stored, ...patch } }),
    [patchPrefs, stored],
  )
  const onFilterChange = useCallback((f: TrafficFilter) => patchPrefs({ filter: f }), [patchPrefs])

  // Link: keep the filter's procedure ids in step with the checked, enabled procedures. Runs when the target changes
  // (not on every filter edit), so a chip removed by hand stays removed until the map selection changes again.
  const target = useMemo(() => (prefs.enabled && prefs.linkFilter ? linkedIds(prefs, shown) : null), [prefs, shown])
  const filterRef = useRef(filter)
  filterRef.current = filter
  useEffect(() => {
    if (!target || !prefsLoaded || !sector) return
    const next = withProcedureIds(filterRef.current, target.sidIds, target.starIds)
    if (next !== filterRef.current) patchPrefs({ filter: next })
  }, [target, prefsLoaded, sector, patchPrefs])

  const setEnabled = useCallback((on: boolean) => onChange({ enabled: on, enabledSet: true }), [onChange])
  const panel = useMemo<ProceduresPanelModel | undefined>(
    () => (sector && sector.procedures.length > 0 ? { prefs, airports, counts, filter, onChange, onFilterChange } : undefined),
    [sector, airports, prefs, counts, filter, onChange, onFilterChange],
  )
  return { overlay, panel, enabled: prefs.enabled, setEnabled }
}
