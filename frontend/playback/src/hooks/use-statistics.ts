import { useEffect, useMemo, useRef, useState } from "react"
import type { Session } from "@/lib/core-types"
import { runwayAt } from "@/lib/sector-api"
import { loadAirports } from "@/lib/aircraft-data"
import { coverageAirports } from "@/lib/vatglasses"
import { computeOccupancyAsync, type OccupancyResult } from "@/stats/occupancy"
import type { CoverageState } from "./use-online-sectors"
import type { SessionSectorApi } from "./use-session-sector"

export interface OccupancyState {
  /** Latest finished result; kept while a newer one is calculated (a live recording grows). */
  result?: OccupancyResult
  /** 0-1 while calculating. */
  progress?: number
  error?: string
  /** Waiting for VATGlasses sectors before calculating. */
  waitingForSectors: boolean
}

/**
 * Occupancy of every position in the session, calculated in slices once `enabled` and the VATGlasses coverage has
 * settled (or there is none to load). The last result stays until the inputs change.
 */
export function useOccupancy(session: Session | null, coverage: CoverageState, sector: SessionSectorApi, enabled: boolean): OccupancyState {
  const [state, setState] = useState<{ key: object; sessionId: string; result?: OccupancyResult; progress?: number; error?: string }>()
  const presence = session?.controllerPresence
  const waitingForSectors = !!presence?.length && !coverage.settled
  const cov = coverage.coverage
  const periods = sector.periods
  const overrides = sector.overrides
  const rwyFile = sector.sector?.activeRunways
  /** Inputs of the last finished calculation: reopening the view does not calculate again. */
  const done = useRef<object | null>(null)
  const inputs = useMemo(() => (session ? { session, cov, periods, overrides, rwyFile } : null), [session, cov, periods, overrides, rwyFile])

  useEffect(() => {
    if (!enabled || !inputs || waitingForSectors || done.current === inputs) return
    const airports = inputs.cov ? coverageAirports(inputs.cov) : []
    const runwaysAt = (time: number) => {
      const map = new Map<string, string>()
      for (const airport of airports) {
        const runway = runwayAt(inputs.periods, airport, false, time, inputs.overrides, inputs.rwyFile)
        if (runway) map.set(airport, runway)
      }
      return map
    }
    const abort = new AbortController()
    const sessionId = inputs.session.id
    setState((previous) => ({ key: inputs, sessionId, result: previous?.sessionId === sessionId ? previous.result : undefined, progress: 0 }))
    loadAirports().catch(() => undefined).then((airportTable) => {
      abort.signal.throwIfAborted()
      return computeOccupancyAsync(
        { session: inputs.session, coverage: inputs.cov, runwaysAt, airports: airportTable },
        { signal: abort.signal, onProgress: (progress) => setState((previous) => (previous?.key === inputs ? { ...previous, progress } : previous)) },
      )
    }).then(
      (result) => {
        if (abort.signal.aborted) return
        done.current = inputs
        setState({ key: inputs, sessionId, result })
      },
      (error: unknown) => {
        if (abort.signal.aborted) return
        console.error("Occupancy calculation failed", error)
        setState((previous) => ({ key: inputs, sessionId, result: previous?.result, error: error instanceof Error ? error.message : String(error) }))
      },
    )
    return () => abort.abort()
  }, [enabled, inputs, waitingForSectors])

  // A result, progress or error of another recording never shows.
  const own = session && state?.sessionId === session.id ? state : undefined
  return { result: own?.result, progress: own?.progress, error: own?.error, waitingForSectors }
}
