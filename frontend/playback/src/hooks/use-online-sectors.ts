import { useEffect, useMemo, useState } from "react"
import type { Session } from "@/lib/core-types"
import { runwayAt } from "@/lib/sector-api"
import { EMPTY_ONLINE_SECTORS, loadCoverage, sectorsAt, type Coverage } from "@/lib/vatglasses"
import type { SessionSectorApi } from "./use-session-sector"

export function useOnlineSectors(presence: Session["controllerPresence"], time: number, level: number, sector: SessionSectorApi) {
  const [result, setResult] = useState<{ presence: typeof presence; coverage?: Coverage }>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    setResult(undefined)
    if (!presence?.length) return
    const request = new AbortController()
    loadCoverage(presence, request.signal).then(
      coverage => { if (!request.signal.aborted) setResult({ presence, coverage }) },
      () => { if (!request.signal.aborted) setResult({ presence }) },
    )
    return () => request.abort()
  }, [presence, attempt])

  const coverage = result?.presence === presence ? result?.coverage : undefined
  const airports = useMemo(() => [...new Set(coverage?.volumes.flatMap(volume => volume.runways.map(rule => rule.icao)))], [coverage])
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
  if (result?.presence !== presence) return { overlay, message: "Loading sector boundaries…" }
  if (!coverage || coverage.incomplete) {
    const message = coverage?.volumes.length ? "Some regions failed to load." : "Could not load sectors."
    return { overlay, message, retry: () => setAttempt(value => value + 1) }
  }
  if (!coverage.volumes.length) return { overlay, message: "No matching VATGlasses sectors." }
  if (!active) return { overlay, message: "No matched positions online." }
  if (!overlay.features.length) return { overlay, message: "No coverage at this level." }
  return { overlay, message: slice?.assumptions.length ? `Assumed runway: ${slice.assumptions.join(", ")}` : undefined }
}
