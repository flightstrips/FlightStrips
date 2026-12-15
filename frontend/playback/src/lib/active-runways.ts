/**
 * Which runways count as active in a recording. Pure; no UI imports.
 *
 * Per airport and direction: runways with a detected period (movements > 0) in this session; if that direction has no
 * detection, the sector's .rwy entries for it; manual overrides are always included. Airports with none are absent.
 */
import type { ActiveRunway, RunwayOverride, RunwayUsePeriod } from "@/sector/types"

export type ActiveSource = "detected" | "rwy-file" | "manual"

export interface AirportActiveRunways {
  airport: string
  departure: string[]
  arrival: string[]
  /** Where each active runway comes from, per direction (manual > detected > rwy-file). */
  source: { departure: Record<string, ActiveSource>; arrival: Record<string, ActiveSource> }
}

const RANK: Record<ActiveSource, number> = { manual: 3, detected: 2, "rwy-file": 1 }

export function activeRunways(
  periods: readonly RunwayUsePeriod[],
  sector: { activeRunways: readonly ActiveRunway[] } | undefined,
  overrides: readonly RunwayOverride[],
): AirportActiveRunways[] {
  const byAirport = new Map<string, AirportActiveRunways>()
  const add = (airport: string, departure: boolean, runway: string, source: ActiveSource) => {
    let a = byAirport.get(airport)
    if (!a) byAirport.set(airport, (a = { airport, departure: [], arrival: [], source: { departure: {}, arrival: {} } }))
    const dir = departure ? "departure" : "arrival"
    const cur = a.source[dir][runway]
    if (cur === undefined) a[dir].push(runway)
    if (cur === undefined || RANK[source] > RANK[cur]) a.source[dir][runway] = source
  }

  const detected = new Set<string>()
  for (const p of periods) {
    if (p.source !== "detected" || !((p.movements ?? 0) > 0)) continue
    detected.add(`${p.airport}|${p.departure}`)
    add(p.airport, p.departure, p.runway, "detected")
  }
  for (const r of sector?.activeRunways ?? []) {
    if (!detected.has(`${r.airport}|${r.departure}`)) add(r.airport, r.departure, r.runway, "rwy-file")
  }
  for (const o of overrides) add(o.airport, o.departure, o.runway, "manual")

  const out = [...byAirport.values()].sort((a, b) => a.airport.localeCompare(b.airport))
  for (const a of out) {
    a.departure.sort()
    a.arrival.sort()
  }
  return out
}

/** All active runways of one airport, both directions, de-duplicated and sorted. */
export const allActive = (a: AirportActiveRunways | undefined): string[] => (a ? [...new Set([...a.departure, ...a.arrival])].sort() : [])
