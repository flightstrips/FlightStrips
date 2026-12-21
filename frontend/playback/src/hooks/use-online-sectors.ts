import { useCallback, useEffect, useMemo, useState } from "react"
import type { Session } from "@/lib/core-types"
import { runwayAt } from "@/lib/sector-api"
import { EMPTY_ONLINE_SECTORS, coverageAirports, loadCoverage, sectorsAt, type Coverage } from "@/lib/vatglasses"
import type { SessionSectorApi } from "./use-session-sector"

type Presence = Session["controllerPresence"]

/** VATGlasses coverage of the recording's controllers, shared by the online-sector overlay and the statistics. */
export interface CoverageState {
  presence: Presence
  /** Undefined while loading, when not requested yet, or when loading failed. */
  coverage?: Coverage
  /** A load for `presence` finished (with or without coverage). */
  settled: boolean
  retry: () => void
}

/**
 * Loads coverage once `enabled` has been true for the current controller presence. Turning `enabled` off later keeps
 * what was loaded, so switching between the map overlay and the statistics does not load it again.
 */
export function useCoverage(presence: Presence, enabled: boolean): CoverageState {
  const [result, setResult] = useState<{ presence: Presence; coverage?: Coverage }>()
  const [requested, setRequested] = useState<Presence>()
  const [attempt, setAttempt] = useState(0)
  if (enabled && presence?.length && requested !== presence) setRequested(presence)
  const wanted = requested === presence ? presence : undefined
  useEffect(() => {
    if (!wanted?.length) return
    const request = new AbortController()
    loadCoverage(wanted, request.signal).then(
      coverage => { if (!request.signal.aborted) setResult({ presence: wanted, coverage }) },
      () => { if (!request.signal.aborted) setResult({ presence: wanted }) },
    )
    return () => request.abort()
  }, [wanted, attempt])
  const retry = useCallback(() => {
    setResult(undefined)
    setAttempt(value => value + 1)
  }, [])
  const settled = result?.presence === presence && presence !== undefined
  return { presence, coverage: settled ? result?.coverage : undefined, settled, retry }
}

export function useOnlineSectors(state: CoverageState, enabled: boolean, time: number, level: number, sector: SessionSectorApi) {
  const presence = enabled ? state.presence : undefined
  const coverage = enabled ? state.coverage : undefined
  const airports = useMemo(() => (coverage ? coverageAirports(coverage) : []), [coverage])
  const active = coverage?.staffing.flatMap(({ from, to }, index) => from <= time && time < to ? [index] : []).join(",")
  const configurations = airports.map(airport => runwayAt(sector.periods, airport, false, time, sector.overrides, sector.sector?.activeRunways) ?? "").join(",")
  const slice = useMemo(() => {
    if (!coverage || !active) return
    const runways = new Map<string, string>()
    const choices = configurations.split(",")
    airports.forEach((airport, index) => { if (choices[index]) runways.set(airport, choices[index]) })
    return sectorsAt(coverage, level, active.split(",").map(Number), runways)
  }, [coverage, active, level, airports, configurations])

  const overlay = slice?.overlay ?? EMPTY_ONLINE_SECTORS
  if (!presence) return { overlay, message: "Reimport the log to load controller positions." }
  if (!presence.length) return { overlay, message: "No controller positions recorded." }
  if (!state.settled) return { overlay, message: "Loading sector boundaries…" }
  if (!coverage || coverage.incomplete) {
    const message = coverage?.volumes.length ? "Some regions failed to load." : "Could not load sectors."
    return { overlay, message, retry: state.retry }
  }
  if (!coverage.volumes.length) return { overlay, message: "No matching VATGlasses sectors." }
  if (!active) return { overlay, message: "No matched positions online." }
  if (!overlay.features.length) return { overlay, message: "No coverage at this level." }
  return { overlay, message: slice?.assumptions.length ? `Assumed runway: ${slice.assumptions.join(", ")}` : undefined }
}
