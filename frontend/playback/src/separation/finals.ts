/**
 * Reduced separation on final approach: which runway end an aircraft is "established on final" for.
 *
 * Established (all must hold): approach side of the threshold and within `withinNm` along the extended centreline,
 * lateral offset <= `lateralNm`, track within `trackToleranceDeg` of the inbound course (true, from the two threshold
 * coordinates, not the published magnetic heading), true altitude < aerodrome elevation + `maxHeightFt`.
 * Pure, Node-runnable (no enums, only `import type`).
 */
import { DEFAULT_FINAL_MINIMUM_NM, angleDiff } from './rules.ts'

export { DEFAULT_FINAL_MINIMUM_NM }
import type { SepAircraft } from './types'

export interface FinalAirportConfig {
  /** false = rule off at this airport. Absent = on. */
  enabled?: boolean
  /** Runway designators the rule applies to. Absent = all runways of the airport; [] = none. */
  runways?: string[]
}

export interface FinalConfig {
  /** Master switch. */
  enabled: boolean
  /** Reduced horizontal minimum, NM. */
  minimumNm: number
  /** Along-track distance to the threshold, NM. */
  withinNm: number
  /** Lateral offset from the extended centreline, NM. */
  lateralNm: number
  /** Track tolerance around the inbound course, degrees. */
  trackToleranceDeg: number
  /** Height above the aerodrome (true altitude - elevation), feet; strictly below. */
  maxHeightFt: number
  /** Per-airport overrides keyed by ICAO. */
  airports: Record<string, FinalAirportConfig>
}

export const DEFAULT_FINAL: FinalConfig = {
  enabled: true,
  minimumNm: DEFAULT_FINAL_MINIMUM_NM,
  withinNm: 10,
  lateralNm: 1,
  trackToleranceDeg: 20,
  maxHeightFt: 4000,
  airports: {},
}

/** The runway end an aircraft is established on (carried by `SepAircraft.final`). */
export interface FinalRef {
  airport: string
  runway: string
  /** Reduced minimum, NM (absent = DEFAULT_FINAL_MINIMUM_NM). */
  minimumNm?: number
}

/** Structural subset of the sector's RunwayEnd (the separation engine does not depend on the sector module). */
export interface FinalRunwayInput {
  airport: string
  designator: string
  lat: number
  lon: number
  opposite: string
}

export interface FinalApproach {
  airport: string
  runway: string
  thresholdLat: number
  thresholdLon: number
  /** True course from this threshold to the opposite one, degrees [0,360). */
  inboundCourseTrue: number
  elevationFt: number
}

interface FinalGroup {
  airport: string
  lat: number
  lon: number
  ends: FinalApproach[]
}

export interface FinalApproachSet {
  ends: FinalApproach[]
  /** Spatial lookup: one group per airport (centre = mean threshold). */
  groups: FinalGroup[]
}

export const EMPTY_FINALS: FinalApproachSet = { ends: [], groups: [] }

type ElevationSource = ReadonlyMap<string, number> | Readonly<Record<string, number>>

const DEG = Math.PI / 180

function elevationOf(src: ElevationSource, icao: string): number | undefined {
  return src instanceof Map ? src.get(icao) : (src as Record<string, number>)[icao]
}

/** Stable string for caches: everything that changes which aircraft count as established. */
export function finalConfigKey(c: FinalConfig, available = true): string {
  if (!available || !c.enabled) return 'fin:off'
  const ap = Object.keys(c.airports)
    .sort()
    .map((k) => {
      const o = c.airports[k]
      if (o.enabled === false) return `${k}:off`
      return o.runways ? `${k}:${[...o.runways].sort().join(',')}` : null
    })
    .filter((x) => x !== null)
    .join(';')
  return `fin:${c.minimumNm}:${c.withinNm}:${c.lateralNm}:${c.trackToleranceDeg}:${c.maxHeightFt}:${ap}`
}

/** True when the rule applies to this runway end under the per-airport settings. */
export function finalRunwayEnabled(c: FinalConfig, airport: string, runway: string): boolean {
  if (!c.enabled) return false
  const o = c.airports[airport]
  if (!o) return true
  if (o.enabled === false) return false
  return o.runways === undefined || o.runways.includes(runway)
}

/** True course from point 1 to point 2, degrees [0,360), local flat projection (runways are a few km long). */
function courseTrue(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dy = lat2 - lat1
  const dx = (lon2 - lon1) * Math.cos(((lat1 + lat2) / 2) * DEG)
  const b = Math.atan2(dx, dy) / DEG
  return b < 0 ? b + 360 : b
}

/**
 * Precompute the runway ends the rule can apply to: every end whose opposite end exists in `runways`, whose airport has a
 * known elevation, and that the per-airport settings allow. Empty when the rule is disabled.
 */
export function buildFinalApproaches(
  runways: readonly FinalRunwayInput[],
  elevations: ElevationSource | undefined,
  config: FinalConfig,
): FinalApproachSet {
  if (!config.enabled || !elevations) return EMPTY_FINALS
  const byKey = new Map<string, FinalRunwayInput>()
  for (const r of runways) byKey.set(`${r.airport}|${r.designator}`, r)
  const ends: FinalApproach[] = []
  const groups = new Map<string, FinalGroup>()
  for (const r of runways) {
    if (!finalRunwayEnabled(config, r.airport, r.designator)) continue
    const opp = byKey.get(`${r.airport}|${r.opposite}`)
    const elev = elevationOf(elevations, r.airport)
    if (!opp || elev === undefined || !Number.isFinite(elev)) continue
    const end: FinalApproach = {
      airport: r.airport,
      runway: r.designator,
      thresholdLat: r.lat,
      thresholdLon: r.lon,
      inboundCourseTrue: courseTrue(r.lat, r.lon, opp.lat, opp.lon),
      elevationFt: elev,
    }
    ends.push(end)
    let g = groups.get(r.airport)
    if (!g) groups.set(r.airport, (g = { airport: r.airport, lat: 0, lon: 0, ends: [] }))
    g.ends.push(end)
  }
  for (const g of groups.values()) {
    g.lat = g.ends.reduce((s, e) => s + e.thresholdLat, 0) / g.ends.length
    g.lon = g.ends.reduce((s, e) => s + e.thresholdLon, 0) / g.ends.length
  }
  return { ends, groups: [...groups.values()] }
}

/**
 * The runway end the aircraft is established on, or undefined. When two ends qualify (close parallels) the one with the
 * smaller lateral offset wins. Airports are pre-filtered by a bounding box around their thresholds.
 */
export function finalFor(
  a: Pick<SepAircraft, 'lat' | 'lon' | 'altitude' | 'heading'>,
  finals: FinalApproachSet,
  config: FinalConfig,
): FinalRef | undefined {
  const groups = finals.groups
  if (groups.length === 0) return undefined
  // within + lateral + slack for the spread of thresholds around the airport centre
  const radiusDeg = (config.withinNm + config.lateralNm + 3) / 60
  let best: FinalApproach | undefined
  let bestCross = Infinity
  for (let gi = 0; gi < groups.length; gi++) {
    const g = groups[gi]
    if (Math.abs(a.lat - g.lat) > radiusDeg) continue
    const cosLat = Math.cos(g.lat * DEG)
    if (Math.abs(a.lon - g.lon) * cosLat > radiusDeg) continue
    for (let i = 0; i < g.ends.length; i++) {
      const e = g.ends[i]
      if (a.altitude - e.elevationFt >= config.maxHeightFt) continue
      const dx = (a.lon - e.thresholdLon) * cosLat * 60
      const dy = (a.lat - e.thresholdLat) * 60
      const c = e.inboundCourseTrue * DEG
      const ux = Math.sin(c)
      const uy = Math.cos(c)
      const toThreshold = -(dx * ux + dy * uy) // positive on the approach side
      if (toThreshold < 0 || toThreshold > config.withinNm) continue
      const cross = Math.abs(dx * uy - dy * ux)
      if (cross > config.lateralNm || cross >= bestCross) continue
      if (angleDiff(a.heading, e.inboundCourseTrue) > config.trackToleranceDeg) continue
      best = e
      bestCross = cross
    }
  }
  return best ? { airport: best.airport, runway: best.runway, minimumNm: config.minimumNm } : undefined
}

/** `finalFor` bound to a set + config, as the states builder / live store call it. */
export type FinalResolver = (a: Pick<SepAircraft, 'lat' | 'lon' | 'altitude' | 'heading'>) => FinalRef | undefined

/** Undefined when the rule is off or no runway end qualifies (callers skip the lookup entirely). */
export function createFinalResolver(finals: FinalApproachSet, config: FinalConfig): FinalResolver | undefined {
  if (!config.enabled || finals.groups.length === 0) return undefined
  return (a) => finalFor(a, finals, config)
}

export interface FinalAirportOption {
  airport: string
  runways: string[]
}

/** Airports with sector runways and a known elevation (i.e. traffic in the session) and their runway designators, for the settings list. */
export function finalAirportOptions(runways: readonly FinalRunwayInput[], elevations: ElevationSource | undefined): FinalAirportOption[] {
  if (!elevations) return []
  const by = new Map<string, string[]>()
  for (const r of runways) {
    if (elevationOf(elevations, r.airport) === undefined) continue
    const l = by.get(r.airport)
    if (l) l.push(r.designator)
    else by.set(r.airport, [r.designator])
  }
  return [...by.entries()]
    .map(([airport, list]) => ({ airport, runways: [...new Set(list)].sort() }))
    .sort((x, y) => x.airport.localeCompare(y.airport))
}
