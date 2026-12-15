import type { AircraftTrack, CompactTrack, ParseResult, Session, TrackPoint } from './types'
import { FLAG_BREAK, FLAG_FAST, NO_SQUAWK, codeToSquawk, squawkToCode } from './parser'

/** Struct-of-arrays -> contract points. Lossless (all numeric fields are float64). */
export function expandTrack(c: CompactTrack): AircraftTrack {
  const points: TrackPoint[] = new Array(c.count)
  for (let i = 0; i < c.count; i++) {
    const flags = c.flags[i]
    const p: TrackPoint = {
      time: c.time[i],
      lat: c.lat[i],
      lon: c.lon[i],
      altitude: c.altitude[i],
      speed: c.speed[i],
      heading: c.heading[i],
      source: (flags & FLAG_FAST) !== 0 ? 'fast' : 'standard',
    }
    const pa = c.pressureAltitude?.[i]
    if (pa !== undefined && !Number.isNaN(pa)) p.pressureAltitude = pa
    const sq = c.squawk[i]
    if (sq !== NO_SQUAWK) p.squawk = codeToSquawk(sq)
    if ((flags & FLAG_BREAK) !== 0) p.breakBefore = true
    points[i] = p
  }
  const t: AircraftTrack = { id: c.id, callsign: c.callsign, points }
  if (c.flightPlan) t.flightPlan = c.flightPlan
  if (c.flightPlans) t.flightPlans = c.flightPlans
  if (c.endTime !== undefined) t.endTime = c.endTime
  return t
}

/** Contract points -> struct-of-arrays (for IndexedDB records). */
export function compactTrack(t: AircraftTrack): CompactTrack {
  const n = t.points.length
  const c: CompactTrack = {
    id: t.id,
    callsign: t.callsign,
    count: n,
    time: new Float64Array(n),
    lat: new Float64Array(n),
    lon: new Float64Array(n),
    altitude: new Float64Array(n),
    pressureAltitude: new Float64Array(n),
    speed: new Float64Array(n),
    heading: new Float64Array(n),
    squawk: new Uint16Array(n),
    flags: new Uint8Array(n),
  }
  for (let i = 0; i < n; i++) {
    const p = t.points[i]
    c.time[i] = p.time
    c.lat[i] = p.lat
    c.lon[i] = p.lon
    c.altitude[i] = p.altitude
    c.pressureAltitude[i] = p.pressureAltitude ?? NaN
    c.speed[i] = p.speed
    c.heading[i] = p.heading
    c.squawk[i] = squawkToCode(p.squawk)
    c.flags[i] = (p.source === 'fast' ? FLAG_FAST : 0) | (p.breakBefore ? FLAG_BREAK : 0)
  }
  if (t.flightPlan) c.flightPlan = t.flightPlan
  if (t.flightPlans) c.flightPlans = t.flightPlans
  if (t.endTime !== undefined) c.endTime = t.endTime
  return c
}

export function expandSession(result: ParseResult): Session {
  return { ...result.summary, tracks: result.tracks.map(expandTrack) }
}

/** ArrayBuffers backing the tracks, for `postMessage(..., transfer)`. */
export function transferablesOf(tracks: CompactTrack[]): ArrayBuffer[] {
  const out: ArrayBuffer[] = []
  for (const t of tracks) {
    for (const a of [t.time, t.lat, t.lon, t.altitude, t.pressureAltitude, t.speed, t.heading, t.squawk, t.flags]) {
      out.push(a.buffer as ArrayBuffer)
    }
  }
  return out
}
