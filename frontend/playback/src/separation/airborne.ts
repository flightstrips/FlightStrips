/**
 * Airborne classification for separation scanning.
 *
 * Rule (in order):
 *  1. movements known for the track: takeoff <= time and (no landing, or landing > time) -> airborne;
 *     takeoff <= time and landing in (takeoff, time] -> NOT airborne (landed, no fallback).
 *  2. otherwise (no takeoff before `time`): ground speed > 50 kt AND height above ground > 300 ft.
 *     Ground elevation: `groundElevation(lat, lon)` when it returns a number; else, for a track that starts on the
 *     ground (first report <= 50 kt), the minimum altitude in its first 120 s; else (track first seen already moving
 *     fast, i.e. picked up in the air) 0 ft MSL.
 *
 * Pure and Node-runnable: only `import type`.
 */
import type { AircraftTrack, TrackPoint } from '../core/types'

export interface TrackMovement {
  /** Log time of the detected takeoff. */
  takeoff?: number
  /** Log time of the detected landing. */
  landing?: number
}

export interface AirborneOptions {
  /** trackId -> detected movements (e.g. from runway/sector analysis). */
  movements?: ReadonlyMap<string, TrackMovement> | Record<string, TrackMovement>
  /** Ground elevation (feet MSL) at a position, e.g. airport elevation estimate. */
  groundElevation?: (lat: number, lon: number) => number | undefined
}

export const AIRBORNE_MIN_SPEED_KT = 50
export const AIRBORNE_MIN_AGL_FT = 300
export const GROUND_ESTIMATE_WINDOW_S = 120

function lastAtOrBefore(points: readonly TrackPoint[], t: number): number {
  let lo = 0
  let hi = points.length - 1
  let ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1
    if (points[mid].time <= t) {
      ans = mid
      lo = mid + 1
    } else hi = mid - 1
  }
  return ans
}

/** Ground elevation estimate from the track itself (see header). */
export function estimateTrackGroundElevation(track: AircraftTrack): number {
  const pts = track.points
  if (pts.length === 0) return 0
  if (pts[0].speed > AIRBORNE_MIN_SPEED_KT) return 0
  const t0 = pts[0].time
  let min = Infinity
  for (let i = 0; i < pts.length && pts[i].time <= t0 + GROUND_ESTIMATE_WINDOW_S; i++) {
    if (pts[i].altitude < min) min = pts[i].altitude
  }
  return Number.isFinite(min) ? min : 0
}

function movementOf(options: AirborneOptions | undefined, id: string): TrackMovement | undefined {
  const m = options?.movements
  if (!m) return undefined
  return m instanceof Map ? m.get(id) : (m as Record<string, TrackMovement>)[id]
}

/**
 * Create a cached `isAirborne(track, time)` for one session (the ground-elevation estimate is computed once per track).
 */
export function createAirborneClassifier(options?: AirborneOptions): (track: AircraftTrack, time: number) => boolean {
  const cache = new WeakMap<AircraftTrack, number>()
  return (track, time) => {
    const mv = movementOf(options, track.id)
    const moved = !!mv && mv.takeoff !== undefined && mv.takeoff <= time
    if (moved && mv!.landing !== undefined && mv!.landing > mv!.takeoff! && mv!.landing <= time) return false
    const pts = track.points
    const i = lastAtOrBefore(pts, time)
    if (i < 0) return false
    const p = pts[i]
    // Detected movements are only trusted with a sanity check (speed or height): circuits / touch-and-go / undetected
    // landings otherwise leave an aircraft "airborne" at 0 kt on the apron.
    if (!moved && !(p.speed > AIRBORNE_MIN_SPEED_KT)) return false
    let elev = options?.groundElevation?.(p.lat, p.lon)
    if (elev === undefined) {
      elev = cache.get(track)
      if (elev === undefined) {
        elev = estimateTrackGroundElevation(track)
        cache.set(track, elev)
      }
    }
    const high = p.altitude - elev > AIRBORNE_MIN_AGL_FT
    return moved ? p.speed > AIRBORNE_MIN_SPEED_KT || high : high
  }
}

/** One-off convenience (no caching across calls): is `track` airborne at `time`? */
export function isAirborneAt(track: AircraftTrack, time: number, options?: AirborneOptions): boolean {
  return createAirborneClassifier(options)(track, time)
}
