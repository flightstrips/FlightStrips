/**
 * Aerodrome traffic exclusion + the data the airborne classifier needs (movements, ground elevation).
 *
 * An aircraft is "aerodrome traffic" when it is below `aglFt` above the elevation of its departure or destination
 * aerodrome AND within `radiusNm` of that aerodrome. A pair is ignored only when BOTH aircraft are aerodrome traffic
 * (each at its own aerodrome): such aircraft are tagged `aerodromeTraffic` and the scan skips the pair. A pair of one
 * aerodrome aircraft and one en-route aircraft (e.g. an arrival in-trail loss) is still evaluated.
 * `withAerodromeExclusion` applies hysteresis (+100 ft / +0.5 NM to leave) so aircraft at the threshold do not flicker.
 *
 * Aerodrome elevation: the sector/runway analysis estimate when available, else the median of the ground levels
 * observed at the aerodrome (tracks that start on the ground there / end on the ground there); aerodromes without an
 * elevation or position are not used for the exclusion. Pure and Node-runnable: only `import type` + `.ts` imports.
 */
import type { AircraftTrack, FlightPlan } from '../core/types'
import { createAirborneClassifier, estimateTrackGroundElevation } from './airborne.ts'
import type { TrackMovement } from './airborne.ts'
import { distanceNm } from './rules.ts'
import type { SepAircraft } from './types'

export interface AerodromeSettings {
  /** Master switch. */
  enabled: boolean
  /** Height above the aerodrome elevation below which traffic is excluded, feet. */
  aglFt: number
  /** Distance from the aerodrome within which traffic is excluded, NM. */
  radiusNm: number
}

/** Hysteresis for leaving "aerodrome traffic": extra height (ft) and distance (NM). */
export const AERODROME_HYSTERESIS_FT = 100
export const AERODROME_HYSTERESIS_NM = 0.5

export const DEFAULT_AERODROME: AerodromeSettings = { enabled: true, aglFt: 2000, radiusNm: 8 }

export interface AerodromeRef {
  icao: string
  lat: number
  lon: number
  /** Feet MSL. */
  elevation: number
}

export interface GroundPoint {
  lat: number
  lon: number
  elevation: number
}

/** Serializable inputs (structured-clone safe) shared by the worker, the live check and the validation script. */
export interface SepContextData {
  /** trackId -> detected takeoff / landing times. */
  movements: Record<string, TrackMovement>
  /** trackId -> departure / destination aerodromes with a known position and elevation. */
  refs: Record<string, AerodromeRef[]>
  /** Known aerodrome elevations, for the airborne classifier's ground level. */
  ground: GroundPoint[]
  /** Aerodrome elevations (ft MSL) by ICAO: sector estimate, else seen in the tracks (reduced-final height check). Absent in old data. */
  elevations?: Record<string, number>
}

export type AirportLookup = (icao: string) => { lat: number; lon: number } | undefined
/** Sector movement shape (src/sector/runways.ts TrackMovements), reduced to what is needed. */
export type SectorMovementsLike = ReadonlyMap<string, { takeoff?: { time: number }; landing?: { time: number } }>

export const EMPTY_CONTEXT: SepContextData = { movements: {}, refs: {}, ground: [] }

function planOf(track: AircraftTrack): FlightPlan | undefined {
  const revs = track.flightPlans
  return (revs && revs.length > 0 ? revs[revs.length - 1] : undefined) ?? track.flightPlan
}

const icaoOf = (v: string | undefined) => (v ? v.trim().toUpperCase() : undefined)

function endGroundElevation(track: AircraftTrack): number | undefined {
  const pts = track.points
  if (pts.length === 0 || pts[pts.length - 1].speed > 50) return undefined
  const t1 = pts[pts.length - 1].time
  let min = Infinity
  for (let i = pts.length - 1; i >= 0 && pts[i].time >= t1 - 120; i--) if (pts[i].altitude < min) min = pts[i].altitude
  return Number.isFinite(min) ? min : undefined
}

function median(v: number[]): number {
  const s = v.slice().sort((a, b) => a - b)
  return s[s.length >> 1]
}

/** Aerodrome elevations (ft MSL): `known` (sector estimate) wins, else the median of ground levels seen in the tracks. */
export function estimateAirportElevations(tracks: readonly AircraftTrack[], known?: ReadonlyMap<string, number>): Map<string, number> {
  const seen = new Map<string, number[]>()
  const add = (icao: string | undefined, v: number | undefined) => {
    if (!icao || v === undefined) return
    const l = seen.get(icao)
    if (l) l.push(v)
    else seen.set(icao, [v])
  }
  for (const t of tracks) {
    const plan = planOf(t)
    if (!plan || t.points.length === 0) continue
    if (t.points[0].speed <= 50) add(icaoOf(plan.departure), estimateTrackGroundElevation(t))
    add(icaoOf(plan.destination), endGroundElevation(t))
  }
  const out = new Map<string, number>()
  for (const [icao, v] of seen) out.set(icao, median(v))
  if (known) for (const [icao, v] of known) out.set(icao, v)
  return out
}

/** Build the serializable context for a session. */
export function buildContextData(
  tracks: readonly AircraftTrack[],
  opts: { movements?: SectorMovementsLike; elevations?: ReadonlyMap<string, number>; airports?: AirportLookup } = {},
): SepContextData {
  const movements: Record<string, TrackMovement> = {}
  if (opts.movements) {
    for (const [id, m] of opts.movements) {
      const mv: TrackMovement = {}
      if (m.takeoff) mv.takeoff = m.takeoff.time
      if (m.landing) mv.landing = m.landing.time
      if (mv.takeoff !== undefined || mv.landing !== undefined) movements[id] = mv
    }
  }
  const refs: Record<string, AerodromeRef[]> = {}
  const ground: GroundPoint[] = []
  const lookup = opts.airports
  let elevationRecord: Record<string, number> | undefined
  if (lookup) {
    const elevations = estimateAirportElevations(tracks, opts.elevations)
    elevationRecord = Object.fromEntries(elevations)
    const refOf = new Map<string, AerodromeRef | null>()
    const ref = (icao: string | undefined): AerodromeRef | undefined => {
      if (!icao) return undefined
      let r = refOf.get(icao)
      if (r === undefined) {
        const pos = lookup(icao)
        const elev = elevations.get(icao)
        r = pos && elev !== undefined ? { icao, lat: pos.lat, lon: pos.lon, elevation: elev } : null
        refOf.set(icao, r)
        if (r) ground.push({ lat: r.lat, lon: r.lon, elevation: r.elevation })
      }
      return r ?? undefined
    }
    for (const t of tracks) {
      const plan = planOf(t)
      if (!plan) continue
      const list: AerodromeRef[] = []
      for (const icao of [icaoOf(plan.departure), icaoOf(plan.destination)]) {
        const r = ref(icao)
        if (r && !list.includes(r)) list.push(r)
      }
      if (list.length > 0) refs[t.id] = list
    }
  }
  if (!elevationRecord && opts.elevations) elevationRecord = Object.fromEntries(opts.elevations)
  return { movements, refs, ground, ...(elevationRecord ? { elevations: elevationRecord } : {}) }
}

/**
 * Aerodrome references for tracks that `refs` does not cover yet, from the aerodromes it already knows (a live session's
 * context is rebuilt only every so often, but a new aircraft at a known aerodrome is aerodrome traffic at once).
 * Returns `refs` itself when nothing is added.
 */
export function extendAerodromeRefs(
  refs: Readonly<Record<string, readonly AerodromeRef[]>>,
  tracks: readonly AircraftTrack[],
): Readonly<Record<string, readonly AerodromeRef[]>> {
  let known: Map<string, AerodromeRef> | null = null
  let extended: Record<string, readonly AerodromeRef[]> | null = null
  for (const t of tracks) {
    if (refs[t.id]) continue
    const plan = planOf(t)
    if (!plan) continue
    if (!known) {
      known = new Map()
      for (const list of Object.values(refs)) for (const r of list) known.set(r.icao, r)
    }
    const list: AerodromeRef[] = []
    for (const icao of [icaoOf(plan.departure), icaoOf(plan.destination)]) {
      const r = icao ? known.get(icao) : undefined
      if (r && !list.includes(r)) list.push(r)
    }
    if (list.length > 0) (extended ??= { ...refs })[t.id] = list
  }
  return extended ?? refs
}

/** Ground elevation at a position: the nearest known aerodrome within 10 NM, else undefined. */
export function createGroundElevation(ground: readonly GroundPoint[]): (lat: number, lon: number) => number | undefined {
  return (lat, lon) => {
    let best: number | undefined
    let bestD = 10
    for (const g of ground) {
      if (Math.abs(g.lat - lat) > 0.3) continue
      const d = distanceNm(lat, lon, g.lat, g.lon)
      if (d < bestD) {
        bestD = d
        best = g.elevation
      }
    }
    return best
  }
}

export function createClassifier(data: SepContextData) {
  return createAirborneClassifier({ movements: data.movements, groundElevation: createGroundElevation(data.ground) })
}

/** True when the aircraft is aerodrome traffic at one of its aerodromes. Uses true altitude (elevations are MSL). */
export function createAerodromeFilter(
  refs: Readonly<Record<string, readonly AerodromeRef[]>>,
  settings: AerodromeSettings,
): (a: Pick<SepAircraft, 'trackId' | 'lat' | 'lon' | 'altitude'>, wasExcluded?: boolean) => boolean {
  if (!settings.enabled) return () => false
  return (a, wasExcluded) => {
    const list = refs[a.trackId]
    if (!list) return false
    // hysteresis: an aircraft that was aerodrome traffic stays so until clearly above / outside
    const agl = settings.aglFt + (wasExcluded ? AERODROME_HYSTERESIS_FT : 0)
    const radius = settings.radiusNm + (wasExcluded ? AERODROME_HYSTERESIS_NM : 0)
    for (const r of list) {
      if (a.altitude - r.elevation >= agl) continue
      if (distanceNm(a.lat, a.lon, r.lat, r.lon) <= radius) return true
    }
    return false
  }
}

/**
 * Wrap `statesAt` so aerodrome traffic is tagged `aerodromeTraffic` (the scan ignores a pair only when both are).
 * Keeps the previous state per track (forward in time) to apply the filter's hysteresis; a backwards jump resets it.
 */
export function withAerodromeExclusion(
  statesAt: (time: number) => SepAircraft[],
  isExcluded: (a: SepAircraft, wasExcluded?: boolean) => boolean,
): (time: number) => SepAircraft[] {
  let prev = new Set<string>()
  let lastTime = -Infinity
  return (time) => {
    if (time < lastTime) prev = new Set()
    lastTime = time
    const list = statesAt(time)
    const now = new Set<string>()
    for (let i = 0; i < list.length; i++) {
      const a = list[i]
      if (a.airborne && isExcluded(a, prev.has(a.trackId))) {
        now.add(a.trackId)
        list[i] = { ...a, aerodromeTraffic: true }
      }
    }
    prev = now
    return list
  }
}
