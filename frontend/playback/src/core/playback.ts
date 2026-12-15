import { controlAt, hasOwnControl, UNCONCERNED } from '../control/control'
import type { AircraftState, AircraftTrack, FlightPlan, FlightPlanRevision, Session, TrackPoint } from './types'

export type { AircraftState } from './types'

/**
 * How long (seconds) an aircraft stays on the map after its last report when nothing newer is
 * known (end of track, or next report is behind a gap break). Matches the importer's gap threshold.
 */
export const DEFAULT_STALE_SECONDS = 30

export interface PlaybackOptions {
  /** Override DEFAULT_STALE_SECONDS. */
  staleSeconds?: number
}

/** "HH:MM:SS" of the unwrapped log clock (wraps at 24 h). `showDay` appends " +1d", " +2d" after midnight. */
export function formatTime(seconds: number, showDay = false): string {
  if (!Number.isFinite(seconds)) return '--:--:--'
  const whole = Math.floor(Math.max(0, seconds))
  const day = Math.floor(whole / 86400)
  const s = whole % 86400
  const p = (n: number) => String(n).padStart(2, '0')
  const text = `${p(Math.floor(s / 3600))}:${p(Math.floor((s % 3600) / 60))}:${p(s % 60)}`
  return showDay && day > 0 ? `${text} +${day}d` : text
}

/** Index of the last point with time <= t, or -1. Among equal times this is the last one (file order). */
export function lastPointAtOrBefore(points: readonly TrackPoint[], t: number): number {
  let lo = 0
  let hi = points.length - 1
  let ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1
    if (points[mid].time <= t) {
      ans = mid
      lo = mid + 1
    } else {
      hi = mid - 1
    }
  }
  return ans
}

/** Flight plan revision effective at `t`: the latest with time <= t, else (nothing earlier known) the first seen. */
export function flightPlanAt(track: AircraftTrack, t: number): FlightPlan | undefined {
  const revs = track.flightPlans
  if (!revs || revs.length === 0) return track.flightPlan
  let ans = 0
  for (let i = 0; i < revs.length; i++) {
    if (revs[i].time <= t) ans = i
    else break
  }
  return stripRevision(revs[ans])
}

function stripRevision(r: FlightPlanRevision): FlightPlan {
  const { time: _time, message: _message, ...plan } = r
  return plan
}

function normHeading(h: number): number {
  const m = h % 360
  return m < 0 ? m + 360 : m
}

function lerp(a: number, b: number, f: number): number {
  return a + (b - a) * f
}

function lerpHeading(a: number, b: number, f: number): number {
  let d = (b - a) % 360
  if (d > 180) d -= 360
  else if (d < -180) d += 360
  return normHeading(a + d * f)
}

function lerpLon(a: number, b: number, f: number): number {
  let d = b - a
  if (d > 180) d -= 360
  else if (d < -180) d += 360
  const v = a + d * f
  return v > 180 ? v - 360 : v < -180 ? v + 360 : v
}

const handoverCache = new WeakMap<readonly AircraftTrack[], Uint8Array>()

/**
 * Per track: 1 if a later track of the same callsign starts at or before this track's `endTime`
 * (a reconnect). At exactly `endTime` the old track is then hidden so both are never shown for the
 * same second. Computed once per tracks array.
 */
function handoverFlags(tracks: readonly AircraftTrack[]): Uint8Array {
  let flags = handoverCache.get(tracks)
  if (flags && flags.length === tracks.length) return flags
  flags = new Uint8Array(tracks.length)
  const firstStarts = new Map<string, { idx: number; start: number }[]>()
  tracks.forEach((t, idx) => {
    if (t.points.length === 0) return
    const l = firstStarts.get(t.callsign)
    const e = { idx, start: t.points[0].time }
    if (l) l.push(e)
    else firstStarts.set(t.callsign, [e])
  })
  tracks.forEach((t, idx) => {
    if (t.endTime === undefined) return
    const l = firstStarts.get(t.callsign)
    if (l && l.some((e) => e.idx > idx && e.start <= t.endTime!)) flags![idx] = 1
  })
  handoverCache.set(tracks, flags)
  return flags
}

/**
 * State of every aircraft at log time `time`.
 *
 * Pure and deterministic: the result depends only on (session, time, flags) - never on previous
 * calls - so scrubbing, seeking backwards and resuming all agree.
 *
 * Presence rules for a track at time t:
 *  - before its first report: absent;
 *  - between two reports with no gap break between them: present (held, or interpolated);
 *  - after its last report, or after a report followed by a gap break: present for `staleSeconds`,
 *    held at its last position, then absent; never beyond `endTime` (disconnect) if known;
 *  - among reports sharing the same second, the last one in file order wins.
 *
 * At a reconnect (a later track of the same callsign starting at or before this track's `endTime`) the
 * old track is hidden from `endTime` on instead of being shown together with its successor for that second.
 *
 * Trails contain the points in (time - trailSeconds, time], cut at the most recent gap break, ending
 * with the current position. Empty when trailSeconds <= 0.
 */
export function getAircraftAtTime(
  session: Session,
  time: number,
  interpolate: boolean,
  trailSeconds: number,
  options: PlaybackOptions = {},
): AircraftState[] {
  const stale = options.staleSeconds ?? DEFAULT_STALE_SECONDS
  const out: AircraftState[] = []
  if (!Number.isFinite(time)) return out
  const handedOver = handoverFlags(session.tracks)
  // While the recording client was controlling, an aircraft without any ownership message is unconcerned.
  const fallbackControl = hasOwnControl(session) ? UNCONCERNED : undefined
  for (let ti = 0; ti < session.tracks.length; ti++) {
    const track = session.tracks[ti]
    const pts = track.points
    const n = pts.length
    if (n === 0 || time < pts[0].time) continue
    const last = pts[n - 1].time
    if (time > last + stale) continue
    if (track.endTime !== undefined && (time > track.endTime || (time === track.endTime && handedOver[ti]))) continue
    const i = lastPointAtOrBefore(pts, time)
    if (i < 0) continue
    const p = pts[i]
    const next = i + 1 < n ? pts[i + 1] : undefined
    const continuous = next !== undefined && !next.breakBefore
    if (!continuous && time - p.time > stale) continue

    let lat = p.lat
    let lon = p.lon
    let altitude = p.altitude
    let pressureAltitude = p.pressureAltitude
    let speed = p.speed
    let heading = p.heading
    let moved = false
    if (interpolate && continuous && next.time > p.time && time > p.time) {
      const f = (time - p.time) / (next.time - p.time)
      lat = lerp(p.lat, next.lat, f)
      lon = lerpLon(p.lon, next.lon, f)
      altitude = lerp(p.altitude, next.altitude, f)
      // Interpolate pressure altitude only when both ends know it; otherwise hold the known value of the segment start.
      if (pressureAltitude !== undefined && next.pressureAltitude !== undefined) {
        pressureAltitude = lerp(pressureAltitude, next.pressureAltitude, f)
      }
      speed = lerp(p.speed, next.speed, f)
      heading = lerpHeading(p.heading, next.heading, f)
      moved = true
    }

    const state: AircraftState = {
      trackId: track.id,
      callsign: track.callsign,
      lat,
      lon,
      altitude,
      speed,
      heading,
      trail: trailSeconds > 0 ? buildTrail(pts, i, time, trailSeconds, lat, lon, moved) : [],
    }
    if (pressureAltitude !== undefined) state.pressureAltitude = pressureAltitude
    if (p.squawk !== undefined) state.squawk = p.squawk
    const plan = flightPlanAt(track, time)
    if (plan) state.flightPlan = plan
    // Vertical speed over the segment being flown; at the last report of a run, over the segment that led to it.
    const from = continuous ? p : i > 0 && !p.breakBefore ? pts[i - 1] : undefined
    const to = continuous ? next : p
    if (from && to.time > from.time) state.verticalSpeed = ((to.altitude - from.altitude) / (to.time - from.time)) * 60
    const smoothed = smoothedVerticalSpeed(pts, i, moved ? time : p.time, altitude)
    if (smoothed !== undefined) state.smoothedVerticalSpeed = smoothed
    const control = controlAt(session, track.callsign, time) ?? fallbackControl
    if (control) state.control = control
    out.push(state)
  }
  return out
}

/** Look-back window of `smoothedVerticalSpeed`, seconds. */
export const SMOOTHED_VS_WINDOW_S = 30
/** Shortest look-back that gives a smoothed vertical speed (just after a gap there is not enough history). */
export const SMOOTHED_VS_MIN_SPAN_S = 10

/**
 * Vertical speed over the last SMOOTHED_VS_WINDOW_S seconds of reports up to the shown position (`endTime`,
 * `endAltitude`), never across a gap break. Undefined when less than SMOOTHED_VS_MIN_SPAN_S of history.
 */
function smoothedVerticalSpeed(pts: readonly TrackPoint[], i: number, endTime: number, endAltitude: number): number | undefined {
  let j = i
  while (j > 0 && !pts[j].breakBefore && endTime - pts[j - 1].time <= SMOOTHED_VS_WINDOW_S) j--
  const span = endTime - pts[j].time
  if (!(span >= SMOOTHED_VS_MIN_SPAN_S)) return undefined
  return ((endAltitude - pts[j].altitude) / span) * 60
}

function buildTrail(
  pts: readonly TrackPoint[],
  i: number,
  time: number,
  trailSeconds: number,
  lat: number,
  lon: number,
  includeCurrent: boolean,
): [number, number][] {
  const from = time - trailSeconds
  let start = i
  while (start >= 0) {
    if (pts[start].time <= from) {
      start++
      break
    }
    if (pts[start].breakBefore) break
    start--
  }
  if (start < 0) start = 0
  if (start > i) start = i // point i itself is always eligible
  const trail: [number, number][] = []
  for (let k = start; k <= i; k++) {
    const q = pts[k]
    const prev = trail[trail.length - 1]
    if (prev && prev[0] === q.lat && prev[1] === q.lon) continue
    trail.push([q.lat, q.lon])
  }
  if (includeCurrent) {
    const prev = trail[trail.length - 1]
    if (!prev || prev[0] !== lat || prev[1] !== lon) trail.push([lat, lon])
  }
  return trail
}
