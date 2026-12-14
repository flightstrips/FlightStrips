/**
 * Core-backed `statesAt`: builds SepAircraft[] from getAircraftAtTime + flight plans.
 * Runtime-imports core/playback (itself Node-runnable), hence a separate file from the pure engine.
 */
import { getAircraftAtTime, lastPointAtOrBefore } from '../core/playback.ts'
import type { AircraftTrack, Session } from '../core/types'
import type { FinalResolver } from './finals.ts'
import { parseRvsm, parseWake } from './rules.ts'
import { scanSession } from './scan.ts'
import type { SepScanOptions } from './scan.ts'
import type { SepAircraft, SepScanResult, WakeCategory } from './types'

export interface StatesOptions {
  isAirborne: (track: AircraftTrack, time: number) => boolean
  /** Interpolate between reports (default true). */
  interpolate?: boolean
  /** Window for the vertical rate estimate, seconds (default 20). */
  verticalRateWindowS?: number
  /** Reduced-final lookup: sets `SepAircraft.final` for airborne aircraft established on final (see finals.ts). */
  final?: FinalResolver
}

/** Build `statesAt(time)` for a session. */
export function createStatesAt(session: Session, options: StatesOptions): (time: number) => SepAircraft[] {
  const byId = new Map<string, AircraftTrack>()
  for (const t of session.tracks) byId.set(t.id, t)
  const interpolate = options.interpolate ?? true
  const window = options.verticalRateWindowS ?? 20
  const finalOf = options.final
  const planCache = new Map<string, { wake?: WakeCategory; rvsm?: boolean }>()
  const planInfo = (raw: string | undefined) => {
    if (!raw) return {}
    let v = planCache.get(raw)
    if (!v) {
      v = { wake: parseWake(raw), rvsm: parseRvsm(raw) }
      planCache.set(raw, v)
    }
    return v
  }
  return (time) => {
    const states = getAircraftAtTime(session, time, interpolate, 0)
    const out: SepAircraft[] = []
    for (const s of states) {
      const track = byId.get(s.trackId)
      const airborne = track ? options.isAirborne(track, time) : false
      const info = planInfo(s.flightPlan?.aircraftRaw)
      const a: SepAircraft = {
        trackId: s.trackId,
        callsign: s.callsign,
        lat: s.lat,
        lon: s.lon,
        altitude: s.altitude,
        speed: s.speed,
        heading: s.heading,
        airborne,
      }
      if (s.pressureAltitude !== undefined) a.pressureAltitude = s.pressureAltitude
      if (info.wake) a.wake = info.wake
      if (info.rvsm !== undefined) a.rvsm = info.rvsm
      if (airborne && track) {
        const vr = verticalRateAt(track, time, s.pressureAltitude ?? s.altitude, s.pressureAltitude !== undefined, window)
        if (vr !== undefined) a.verticalRate = vr
      }
      if (airborne && finalOf) {
        const f = finalOf(a)
        if (f) a.final = f
      }
      out.push(a)
    }
    return out
  }
}

/** ft/min from the current level back to the newest report at least `window` s older (same continuous segment). */
export function verticalRateAt(track: AircraftTrack, time: number, level: number, pressure: boolean, window: number): number | undefined {
  const pts = track.points
  let i = lastPointAtOrBefore(pts, time)
  if (i < 0) return undefined
  while (i > 0 && time - pts[i].time < window) {
    if (pts[i].breakBefore) return undefined
    i--
  }
  const p = pts[i]
  const dt = time - p.time
  if (dt < window / 2) return undefined
  const prev = pressure ? p.pressureAltitude : p.altitude
  if (prev === undefined) return undefined
  return ((level - prev) / dt) * 60
}

/** Convenience: scan a session using core playback. */
export function scanFullSession(session: Session, options: StatesOptions & Omit<SepScanOptions, 'statesAt'>): Promise<SepScanResult> {
  return scanSession(session, { ...options, statesAt: createStatesAt(session, options) })
}
