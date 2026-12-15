/**
 * Holding-pattern logic (pure, deterministic, Node-runnable). See HOLDS_NOTES.md.
 *
 * Inputs: `session.holdEvents` / `session.clearedLevels` (parsed at import), the tracks, and optionally the
 * sector's `HoldDefinition[]`. Everything is a pure function of (session, time, defs, options); per-session
 * indices are cached in WeakMaps so repeated calls (playback frames) are cheap.
 */
import type { AircraftTrack, Session, TrackPoint } from '../core/types.ts'
import { DEFAULT_STALE_SECONDS, lastPointAtOrBefore } from '../core/playback.ts'
import type {
  ClearedLevelEvent,
  HoldAircraft,
  HoldColumn,
  HoldDefinition,
  HoldEvent,
  HoldSnapshot,
  HoldSummary,
} from './types.ts'

export interface HoldOptions {
  /** Seconds an aircraft stays in the 'leaving' column after a cancel. Default 120. */
  leaveSeconds?: number
  /** Seconds an aircraft that left the hold area without a cancel stays listed (as 'leaving'). Default 300. */
  lingerSeconds?: number
  /** Minimum radius (NM) of the hold area around the fix. Default 7. */
  minAreaRadiusNm?: number
  /** Interpolate position/altitude between reports like the map does. Default true. */
  interpolate?: boolean
  /** Staleness window, as in getAircraftAtTime. Default DEFAULT_STALE_SECONDS. */
  staleSeconds?: number
  /** Window (s) over which the vertical rate is measured. Default 20. */
  verticalWindowSeconds?: number
  /** Vertical rate (ft/min) above which an aircraft counts as climbing/descending. Default 300. */
  verticalRateFpm?: number
  /** |cleared - current| (ft) above which the cleared level implies climb/descend while level. Default 200. */
  clearedToleranceFt?: number
  /** Blocked bands closer than this (ft) conflict. Default 1000. */
  separationFt?: number
  /**
   * Transition altitude (ft). When the cleared level is BELOW it, the cleared level is an altitude (QNH-like), so the
   * aircraft's TRUE altitude is compared with it (vertical arrows, blocked band); at or above it the pressure altitude
   * (flight level) is used. Default 5000.
   */
  transitionAltitude?: number
}

export const DEFAULT_TRANSITION_ALTITUDE_FT = 5000

export const DEFAULT_LEAVE_SECONDS = 120
export const DEFAULT_LINGER_SECONDS = 300
export const DEFAULT_AREA_RADIUS_NM = 7
/** Extra margin (NM) beyond the racetrack extent for the hold area. */
const RACETRACK_MARGIN_NM = 2
/** Hysteresis (NM) beyond the area radius before an aircraft counts as having left. */
const EXIT_MARGIN_NM = 1
/** Cumulative heading change that counts as "has turned in a hold" when the fix position is unknown. */
const TURN_DEGREES = 180
const NM_PER_DEG_LAT = 60

// ---------------------------------------------------------------------------------------------
// index
// ---------------------------------------------------------------------------------------------

interface Episode {
  /** Position in Index.episodes (key into the geometry arrays). */
  ord: number
  trackId: string
  track: AircraftTrack
  callsign: string
  fix: string
  assignedAt: number
  cancelledAt?: number
  eats: { time: number; eat: string }[]
  /** Time cumulative heading change since assignment first reached TURN_DEGREES (Infinity if never). */
  turnTime: number
}

interface Geometry {
  fixLat?: number
  fixLon?: number
  radiusNm: number
  /** First time at/after assignment the aircraft was inside the area; Infinity if never. */
  enterTime: number
  /** First time after entering that it was outside area + margin; Infinity if never. */
  exitTime: number
}

interface Index {
  tracksRef: readonly AircraftTrack[]
  holdRef: readonly HoldEvent[] | undefined
  taRef: readonly ClearedLevelEvent[] | undefined
  episodes: Episode[]
  /** Episodes per track, ascending by assignedAt. */
  byTrack: Map<string, Episode[]>
  /** Cleared-level events per track, ascending by time. */
  levels: Map<string, ClearedLevelEvent[]>
  handedOver: Map<AircraftTrack, boolean>
  geometry: Map<string, Geometry[]>
}

const indexCache = new WeakMap<Session, Index>()

function buildIndex(session: Session): Index {
  const trackById = new Map<string, AircraftTrack>()
  for (const t of session.tracks) trackById.set(t.id, t)

  const events = (session.holdEvents ?? [])
    .map((e, i) => ({ e, i }))
    .sort((a, b) => a.e.time - b.e.time || a.i - b.i)
    .map((x) => x.e)

  const episodes: Episode[] = []
  const byTrack = new Map<string, Episode[]>()
  const open = new Map<string, Episode>()
  for (const ev of events) {
    if (!ev.trackId) continue
    const track = trackById.get(ev.trackId)
    if (!track) continue
    const cur = open.get(ev.trackId)
    if (ev.type === 'hold' && ev.fix) {
      if (cur && cur.fix === ev.fix) continue
      if (cur) cur.cancelledAt = ev.time // re-assigned to another fix
      const ep: Episode = {
        ord: episodes.length,
        trackId: track.id,
        track,
        callsign: track.callsign,
        fix: ev.fix,
        assignedAt: ev.time,
        eats: [],
        turnTime: turnTimeSince(track.points, ev.time),
      }
      open.set(ev.trackId, ep)
      episodes.push(ep)
      const l = byTrack.get(ev.trackId)
      if (l) l.push(ep)
      else byTrack.set(ev.trackId, [ep])
    } else if (ev.type === 'cancel') {
      if (cur && (!ev.fix || cur.fix === ev.fix)) {
        cur.cancelledAt = ev.time
        open.delete(ev.trackId)
      }
    } else if (ev.type === 'eat' && ev.eat) {
      if (cur) cur.eats.push({ time: ev.time, eat: ev.eat })
    }
  }

  const levels = new Map<string, ClearedLevelEvent[]>()
  const ta = (session.clearedLevels ?? [])
    .map((e, i) => ({ e, i }))
    .sort((a, b) => a.e.time - b.e.time || a.i - b.i)
  for (const { e } of ta) {
    if (!e.trackId) continue
    const l = levels.get(e.trackId)
    if (l) l.push(e)
    else levels.set(e.trackId, [e])
  }

  return {
    tracksRef: session.tracks,
    holdRef: session.holdEvents,
    taRef: session.clearedLevels,
    episodes,
    byTrack,
    levels,
    handedOver: handoverFor(session.tracks, episodes),
    geometry: new Map(),
  }
}

function getIndex(session: Session): Index {
  let idx = indexCache.get(session)
  if (!idx || idx.tracksRef !== session.tracks || idx.holdRef !== session.holdEvents || idx.taRef !== session.clearedLevels) {
    idx = buildIndex(session)
    indexCache.set(session, idx)
  }
  return idx
}

/** Same rule as src/core/playback.ts: a track is superseded at its endTime when a later track of the callsign already started. */
function handoverFor(tracks: readonly AircraftTrack[], episodes: Episode[]): Map<AircraftTrack, boolean> {
  const out = new Map<AircraftTrack, boolean>()
  const wanted = new Set(episodes.map((e) => e.track))
  const starts = new Map<string, { idx: number; start: number }[]>()
  tracks.forEach((t, idx) => {
    if (t.points.length === 0) return
    const l = starts.get(t.callsign)
    const e = { idx, start: t.points[0].time }
    if (l) l.push(e)
    else starts.set(t.callsign, [e])
  })
  tracks.forEach((t, idx) => {
    if (!wanted.has(t) || t.endTime === undefined) return
    const l = starts.get(t.callsign)
    out.set(t, !!l && l.some((e) => e.idx > idx && e.start <= t.endTime!))
  })
  return out
}

function angleDiff(a: number, b: number): number {
  let d = (b - a) % 360
  if (d > 180) d -= 360
  else if (d < -180) d += 360
  return d
}

function turnTimeSince(points: readonly TrackPoint[], since: number): number {
  let i = lastPointAtOrBefore(points, since)
  if (i < 0) i = 0
  let cum = 0
  for (let k = i + 1; k < points.length; k++) {
    if (points[k].breakBefore) {
      cum = 0
      continue
    }
    const dt = points[k].time - points[k - 1].time
    const d = angleDiff(points[k - 1].heading, points[k].heading)
    // Only sustained turning counts (a hold turns at ~3 deg/s); slow en-route bends reset the sum. Signed: a hold turns one way.
    if (dt <= 0 || Math.abs(d) / dt < 1) cum = 0
    else cum += d
    if (Math.abs(cum) >= TURN_DEGREES) return points[k].time
  }
  return Infinity
}

// ---------------------------------------------------------------------------------------------
// geometry helpers
// ---------------------------------------------------------------------------------------------

function distNm(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dLat = (lat2 - lat1) * NM_PER_DEG_LAT
  const dLon = (lon2 - lon1) * NM_PER_DEG_LAT * Math.cos(((lat1 + lat2) / 2) * (Math.PI / 180))
  return Math.hypot(dLat, dLon)
}

function defsSignature(defs: readonly HoldDefinition[] | undefined, minRadius: number): string {
  if (!defs || defs.length === 0) return `-|${minRadius}`
  let s = `${minRadius}`
  for (const d of defs) s += `|${d.id}:${d.lat ?? ''}:${d.lon ?? ''}:${d.diagram ? d.diagram.length : 0}`
  return s
}

interface FixGeo {
  lat: number
  lon: number
  radiusNm: number
}

function fixGeometries(defs: readonly HoldDefinition[] | undefined, minRadius: number): Map<string, FixGeo> {
  const out = new Map<string, FixGeo>()
  if (!defs) return out
  for (const d of defs) {
    if (d.lat === undefined || d.lon === undefined) continue
    let extent = 0
    for (const seg of d.diagram ?? []) {
      for (const [lon, lat] of seg) extent = Math.max(extent, distNm(d.lat, d.lon, lat, lon))
    }
    const radius = Math.max(minRadius, extent + RACETRACK_MARGIN_NM)
    const cur = out.get(d.fix)
    if (!cur || radius > cur.radiusNm) out.set(d.fix, { lat: d.lat, lon: d.lon, radiusNm: radius })
  }
  return out
}

function geometryFor(idx: Index, defs: readonly HoldDefinition[] | undefined, minRadius: number): Geometry[] {
  const sig = defsSignature(defs, minRadius)
  const cached = idx.geometry.get(sig)
  if (cached) return cached
  const fixes = fixGeometries(defs, minRadius)
  const out: Geometry[] = idx.episodes.map((ep) => {
    const f = fixes.get(ep.fix)
    if (!f) return { radiusNm: minRadius, enterTime: Infinity, exitTime: Infinity }
    const g: Geometry = { fixLat: f.lat, fixLon: f.lon, radiusNm: f.radiusNm, enterTime: Infinity, exitTime: Infinity }
    const pts = ep.track.points
    let i = lastPointAtOrBefore(pts, ep.assignedAt)
    if (i < 0) i = 0
    for (; i < pts.length; i++) {
      const p = pts[i]
      const d = distNm(f.lat, f.lon, p.lat, p.lon)
      if (g.enterTime === Infinity) {
        if (d <= f.radiusNm) g.enterTime = Math.max(p.time, ep.assignedAt)
      } else if (d > f.radiusNm + EXIT_MARGIN_NM) {
        g.exitTime = p.time
        break
      }
    }
    return g
  })
  if (idx.geometry.size >= 8) idx.geometry.clear()
  idx.geometry.set(sig, out)
  return out
}

// ---------------------------------------------------------------------------------------------
// track state at a time (same presence rules as getAircraftAtTime)
// ---------------------------------------------------------------------------------------------

interface Where {
  lat: number
  lon: number
  /** Level altitude: pressure altitude when known, else true altitude (cleared levels are flight levels). */
  altitude: number
  /** True altitude (QNH-ish), for display below the transition altitude. */
  trueAltitude: number
}

/** Altitude used for levels: pressure altitude when the point has one, else true altitude. */
const levelAlt = (p: TrackPoint): number => p.pressureAltitude ?? p.altitude

function lerp(a: number, b: number, f: number): number {
  return a + (b - a) * f
}

function whereAt(track: AircraftTrack, handedOver: boolean, time: number, interpolate: boolean, stale: number): Where | undefined {
  const pts = track.points
  const n = pts.length
  if (n === 0 || time < pts[0].time) return undefined
  if (time > pts[n - 1].time + stale) return undefined
  if (track.endTime !== undefined && (time > track.endTime || (time === track.endTime && handedOver))) return undefined
  const i = lastPointAtOrBefore(pts, time)
  if (i < 0) return undefined
  const p = pts[i]
  const next = i + 1 < n ? pts[i + 1] : undefined
  const continuous = next !== undefined && !next.breakBefore
  if (!continuous && time - p.time > stale) return undefined
  if (interpolate && continuous && next.time > p.time && time > p.time) {
    const f = (time - p.time) / (next.time - p.time)
    let dLon = next.lon - p.lon
    if (dLon > 180) dLon -= 360
    else if (dLon < -180) dLon += 360
    return {
      lat: lerp(p.lat, next.lat, f),
      lon: p.lon + dLon * f,
      altitude: lerp(levelAlt(p), levelAlt(next), f),
      trueAltitude: lerp(p.altitude, next.altitude, f),
    }
  }
  return { lat: p.lat, lon: p.lon, altitude: levelAlt(p), trueAltitude: p.altitude }
}

/** Level altitude at `time` without presence rules (clamped into the track), for rate measurement. */
function altitudeAt(pts: readonly TrackPoint[], time: number, interpolate: boolean, useTrue = false): number {
  const alt = useTrue ? (q: TrackPoint) => q.altitude : levelAlt
  const i = lastPointAtOrBefore(pts, time)
  if (i < 0) return alt(pts[0])
  const p = pts[i]
  const next = i + 1 < pts.length ? pts[i + 1] : undefined
  if (interpolate && next && !next.breakBefore && next.time > p.time && time > p.time) {
    return lerp(alt(p), alt(next), (time - p.time) / (next.time - p.time))
  }
  return alt(p)
}

function latestAtOrBefore<T extends { time: number }>(list: readonly T[] | undefined, t: number): T | undefined {
  if (!list || list.length === 0) return undefined
  let lo = 0
  let hi = list.length - 1
  let ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1
    if (list[mid].time <= t) {
      ans = mid
      lo = mid + 1
    } else hi = mid - 1
  }
  return ans < 0 ? undefined : list[ans]
}

// ---------------------------------------------------------------------------------------------
// public API
// ---------------------------------------------------------------------------------------------

/** One entry per fix that was ever assigned a hold in the session, busiest first (then by fix name). */
export function holdSummaries(session: Session): HoldSummary[] {
  const byFix = new Map<string, { tracks: Set<string>; first: number; last: number }>()
  const touch = (fix: string, key: string | undefined, time: number) => {
    let s = byFix.get(fix)
    if (!s) {
      s = { tracks: new Set(), first: Infinity, last: -Infinity }
      byFix.set(fix, s)
    }
    if (key !== undefined) s.tracks.add(key)
    if (time < s.first) s.first = time
    if (time > s.last) s.last = time
  }
  const lastFixOf = new Map<string, string>() // per track/callsign: fix of its latest hold, for attributing EATs
  for (const ev of session.holdEvents ?? []) {
    const key = ev.trackId ?? ev.callsign
    if (ev.type === 'hold' && ev.fix) {
      lastFixOf.set(key, ev.fix)
      touch(ev.fix, key, ev.time)
    } else if (ev.type === 'cancel' && ev.fix) {
      byFix.get(ev.fix) ? touch(ev.fix, undefined, ev.time) : touch(ev.fix, key, ev.time)
    } else if (ev.type === 'eat') {
      const fix = lastFixOf.get(key)
      if (fix) touch(fix, undefined, ev.time)
    }
  }
  return [...byFix.entries()]
    .map(([fix, s]) => ({ fix, aircraftCount: s.tracks.size, firstAssigned: s.first, lastActivity: s.last }))
    .sort((a, b) => b.aircraftCount - a.aircraftCount || a.fix.localeCompare(b.fix))
}

/** Hold board at log time `time`: aircraft per fix, each with column, vertical movement, blocked band and conflict. */
export function holdSnapshotAt(
  session: Session,
  time: number,
  holdDefs?: HoldDefinition[],
  options: HoldOptions = {},
): HoldSnapshot[] {
  if (!Number.isFinite(time)) return []
  const idx = getIndex(session)
  if (idx.episodes.length === 0) return []
  const leave = options.leaveSeconds ?? DEFAULT_LEAVE_SECONDS
  const linger = options.lingerSeconds ?? DEFAULT_LINGER_SECONDS
  const minRadius = options.minAreaRadiusNm ?? DEFAULT_AREA_RADIUS_NM
  const interpolate = options.interpolate ?? true
  const stale = options.staleSeconds ?? DEFAULT_STALE_SECONDS
  const vWindow = options.verticalWindowSeconds ?? 20
  const vFpm = options.verticalRateFpm ?? 300
  const clearedTol = options.clearedToleranceFt ?? 200
  const separation = options.separationFt ?? 1000
  const transition = options.transitionAltitude ?? DEFAULT_TRANSITION_ALTITUDE_FT
  const geos = geometryFor(idx, holdDefs, minRadius)

  const byFix = new Map<string, HoldAircraft[]>()
  for (const [trackId, list] of idx.byTrack) {
    // latest episode assigned at or before `time`
    let ei = -1
    for (let k = 0; k < list.length; k++) {
      if (list[k].assignedAt <= time) ei = k
      else break
    }
    if (ei < 0) continue
    const ep = list[ei]
    const g = geos[ep.ord]
    const cancelled = ep.cancelledAt !== undefined && ep.cancelledAt <= time
    if (cancelled && time >= ep.cancelledAt! + leave) continue
    if (!cancelled && g.exitTime !== Infinity && time >= g.exitTime + linger) continue

    const where = whereAt(ep.track, idx.handedOver.get(ep.track) === true, time, interpolate, stale)
    if (!where) continue

    let column: HoldColumn
    if (cancelled) column = 'leaving'
    else if (g.fixLat !== undefined) {
      column = g.exitTime <= time ? 'leaving' : g.enterTime <= time ? 'holding' : 'approaching'
    } else {
      column = ep.turnTime <= time ? 'holding' : 'approaching'
    }

    // cleared level
    const ta = latestAtOrBefore(idx.levels.get(trackId), time)
    const approachCleared = ta?.approach === true
    const clearedLevel = ta && !ta.approach && ta.altitude !== null ? ta.altitude : undefined

    // basis of the comparison with the cleared level: true altitude below the transition altitude, else pressure altitude
    const useTrue = clearedLevel !== undefined && clearedLevel < transition
    const curAlt = useTrue ? where.trueAltitude : where.altitude

    // vertical
    const t0 = Math.max(time - vWindow, ep.track.points[0].time)
    let vertical: HoldAircraft['vertical'] = 'level'
    let moved = false
    if (time - t0 >= 5) {
      const rate = ((curAlt - altitudeAt(ep.track.points, t0, interpolate, useTrue)) / (time - t0)) * 60
      if (rate >= vFpm) {
        vertical = 'climb'
        moved = true
      } else if (rate <= -vFpm) {
        vertical = 'descend'
        moved = true
      }
    }
    if (!moved && clearedLevel !== undefined && Math.abs(clearedLevel - curAlt) > clearedTol) {
      vertical = clearedLevel > curAlt ? 'climb' : 'descend'
    }

    const eat = latestAtOrBefore(ep.eats, time)
    const ac: HoldAircraft = {
      trackId,
      callsign: ep.callsign,
      column,
      altitude: where.altitude,
      trueAltitude: where.trueAltitude,
      approachCleared,
      vertical,
      blockLow: clearedLevel === undefined ? where.altitude : Math.min(curAlt, clearedLevel),
      blockHigh: clearedLevel === undefined ? where.altitude : Math.max(curAlt, clearedLevel),
      conflict: false,
      assignedAt: ep.assignedAt,
    }
    if (clearedLevel !== undefined) ac.clearedLevel = clearedLevel
    if (eat) ac.eat = eat.eat
    if (cancelled) ac.cancelledAt = ep.cancelledAt
    if (g.fixLat !== undefined && g.fixLon !== undefined) ac.distanceNm = distNm(g.fixLat, g.fixLon, where.lat, where.lon)
    const l = byFix.get(ep.fix)
    if (l) l.push(ac)
    else byFix.set(ep.fix, [ac])
  }

  const defsByFix = new Map<string, HoldDefinition[]>()
  for (const d of holdDefs ?? []) {
    const l = defsByFix.get(d.fix)
    if (l) l.push(d)
    else defsByFix.set(d.fix, [d])
  }

  const out: HoldSnapshot[] = []
  for (const fix of [...byFix.keys()].sort()) {
    const aircraft = byFix.get(fix)!
    markConflicts(aircraft, separation)
    aircraft.sort((a, b) => b.altitude - a.altitude || a.callsign.localeCompare(b.callsign) || a.trackId.localeCompare(b.trackId))
    out.push({ fix, definitions: defsByFix.get(fix) ?? [], aircraft })
  }
  return out
}

/**
 * Sets `conflict` on aircraft in the Hold column whose blocked bands are closer than `separationFt` to another's.
 * Approaching aircraft are excluded: they are still descending en route, and including them flagged a conflict
 * in ~67% of the sample session, which made the warning meaningless.
 */
function markConflicts(aircraft: HoldAircraft[], separationFt: number): void {
  const live = aircraft.filter((a) => a.column === 'holding')
  for (let i = 0; i < live.length; i++) {
    for (let j = i + 1; j < live.length; j++) {
      const a = live[i]
      const b = live[j]
      const gap = Math.max(a.blockLow, b.blockLow) - Math.min(a.blockHigh, b.blockHigh)
      if (gap < separationFt) {
        a.conflict = true
        b.conflict = true
      }
    }
  }
}

export interface LevelGroup {
  /** Rounded level, feet (e.g. 7000). */
  level: number
  aircraft: HoldAircraft[]
}

/** Groups aircraft by current altitude rounded to `roundTo` feet, highest level first (stable within a group). */
export function levelGroups(aircraft: readonly HoldAircraft[], roundTo = 1000): LevelGroup[] {
  const step = roundTo > 0 ? roundTo : 1000
  const groups = new Map<number, HoldAircraft[]>()
  for (const a of aircraft) {
    const level = Math.round(a.altitude / step) * step
    const l = groups.get(level)
    if (l) l.push(a)
    else groups.set(level, [a])
  }
  return [...groups.entries()].sort((a, b) => b[0] - a[0]).map(([level, list]) => ({ level, aircraft: list }))
}
