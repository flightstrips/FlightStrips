/**
 * Runway-in-use detection from recorded tracks. Pure and Node-runnable.
 *
 * A "movement" is a takeoff (ground roll along a runway axis that accelerates and is followed by a
 * climb) or a landing (decelerating roll on a runway axis that was preceded by an approach in the air).
 * Movements are grouped per airport + direction (departure/arrival), consecutive movements on the same
 * runway are merged into periods and the periods are stretched to touch each other.
 */
import type { AircraftTrack, Session, TrackPoint } from '../core/types.ts'
import type { ActiveRunway, RunwayOverride, RunwayUsePeriod, SectorPackage } from './types.ts'
import { EARTH_RADIUS_M } from './geo.ts'

export interface RunwayMovement {
  trackId: string
  airport: string
  runway: string
  departure: boolean
  /** Takeoff: about lift-off. Landing: about touchdown. */
  time: number
}

export interface TrackMovements {
  /** First detected takeoff of the track (if any). */
  takeoff?: RunwayMovement
  /** Last detected landing of the track (if any). */
  landing?: RunwayMovement
}

export interface DetectedMovements {
  movements: RunwayMovement[]
  byTrack: Map<string, TrackMovements>
  /** Estimated airport elevation (ft MSL) for airports that had usable data. */
  elevations: Map<string, number>
}

interface PhysRunway {
  airport: string
  end1: string
  end2: string
  /** origin = end1 threshold; axis unit vector (east, north); length in metres. */
  lat0: number
  lon0: number
  ux: number
  uy: number
  length: number
  cosLat: number
  /** Axis bearing end1->end2, degrees true. */
  bearing: number
}

interface AirportBox {
  airport: string
  runways: PhysRunway[]
  minLat: number
  maxLat: number
  minLon: number
  maxLon: number
  cLat: number
  cLon: number
  radiusM: number
}

const RAD = Math.PI / 180
const CROSS_MAX_M = 80
/** Rolls often start/end beyond the surveyed thresholds (lineup, displaced thresholds), so be generous. */
const ALONG_MARGIN_M = 600
const HEADING_TOL_DEG = 25
const MIN_ROLL_SPEED = 30
const MAX_SEQ_GAP_S = 30
const BOX_MARGIN_DEG = 0.03

function angDiff(a: number, b: number): number {
  const d = Math.abs((((a - b) % 360) + 540) % 360 - 180)
  return d
}

function buildAirports(sector: SectorPackage): AirportBox[] {
  const byAirport = new Map<string, PhysRunway[]>()
  const seen = new Set<string>()
  for (const e of sector.runways) {
    const opp = sector.runways.find((o) => o.airport === e.airport && o.designator === e.opposite)
    if (!opp) continue
    const key = `${e.airport}:${[e.designator, opp.designator].sort().join('/')}`
    if (seen.has(key)) continue
    seen.add(key)
    const cosLat = Math.cos(e.lat * RAD)
    const dx = (opp.lon - e.lon) * RAD * EARTH_RADIUS_M * cosLat
    const dy = (opp.lat - e.lat) * RAD * EARTH_RADIUS_M
    const length = Math.hypot(dx, dy)
    if (length < 300) continue
    const rw: PhysRunway = {
      airport: e.airport,
      end1: e.designator,
      end2: opp.designator,
      lat0: e.lat,
      lon0: e.lon,
      ux: dx / length,
      uy: dy / length,
      length,
      cosLat,
      bearing: ((Math.atan2(dx, dy) / RAD) % 360 + 360) % 360,
    }
    const list = byAirport.get(e.airport)
    if (list) list.push(rw)
    else byAirport.set(e.airport, [rw])
  }
  const boxes: AirportBox[] = []
  for (const [airport, runways] of byAirport) {
    let minLat = Infinity
    let maxLat = -Infinity
    let minLon = Infinity
    let maxLon = -Infinity
    for (const e of sector.runways) {
      if (e.airport !== airport) continue
      minLat = Math.min(minLat, e.lat)
      maxLat = Math.max(maxLat, e.lat)
      minLon = Math.min(minLon, e.lon)
      maxLon = Math.max(maxLon, e.lon)
    }
    const cLat = (minLat + maxLat) / 2
    const cLon = (minLon + maxLon) / 2
    const maxLen = Math.max(...runways.map((r) => r.length))
    boxes.push({
      airport,
      runways,
      minLat: minLat - BOX_MARGIN_DEG,
      maxLat: maxLat + BOX_MARGIN_DEG,
      minLon: minLon - BOX_MARGIN_DEG / Math.cos(cLat * RAD),
      maxLon: maxLon + BOX_MARGIN_DEG / Math.cos(cLat * RAD),
      cLat,
      cLon,
      radiusM: maxLen / 2 + 1500,
    })
  }
  return boxes
}

function localOf(rw: PhysRunway, lat: number, lon: number): { along: number; cross: number } {
  const dx = (lon - rw.lon0) * RAD * EARTH_RADIUS_M * rw.cosLat
  const dy = (lat - rw.lat0) * RAD * EARTH_RADIUS_M
  return { along: dx * rw.ux + dy * rw.uy, cross: -dx * rw.uy + dy * rw.ux }
}

function median(values: number[]): number {
  const s = [...values].sort((a, b) => a - b)
  return s[Math.floor(s.length / 2)]
}

function percentile(values: number[], p: number): number {
  const s = [...values].sort((a, b) => a - b)
  return s[Math.min(s.length - 1, Math.floor(s.length * p))]
}

interface TrackAirportHits {
  track: AircraftTrack
  box: AirportBox
  /** Indices into track.points inside the airport box, ascending. */
  idx: number[]
}

function classifyAndEmit(
  hit: TrackAirportHits,
  rw: PhysRunway,
  seq: number[],
  elevation: number,
  out: RunwayMovement[],
): void {
  if (seq.length < 2) return
  const pts = hit.track.points
  const first = pts[seq[0]]
  const last = pts[seq[seq.length - 1]]
  const a0 = localOf(rw, first.lat, first.lon).along
  const a1 = localOf(rw, last.lat, last.lon).along
  const dAlong = a1 - a0
  if (Math.abs(dAlong) < 300) return
  const toEnd2 = dAlong > 0
  const runway = toEnd2 ? rw.end1 : rw.end2 // direction of travel starts at end1 when moving towards end2
  const v0 = first.speed
  const v1 = last.speed
  let maxV = 0
  for (const i of seq) maxV = Math.max(maxV, pts[i].speed)
  const firstIdx = seq[0]
  const lastIdx = seq[seq.length - 1]

  // Takeoff: accelerating, started on the ground, climbs afterwards.
  if (v1 >= v0 + 15 && maxV >= 70 && first.altitude <= elevation + 80) {
    let climbed = false
    for (let j = lastIdx + 1; j < pts.length && pts[j].time <= last.time + 120; j++) {
      if (pts[j].altitude >= elevation + 120) {
        climbed = true
        break
      }
    }
    if (climbed) {
      // Lift-off ~ last point of the sequence still on the ground.
      let liftIdx = firstIdx
      for (const i of seq) if (pts[i].altitude <= elevation + 50) liftIdx = i
      out.push({ trackId: hit.track.id, airport: rw.airport, runway, departure: true, time: pts[liftIdx].time })
      return
    }
  }
  // Landing: decelerating, last point on the ground, was airborne on approach before.
  if (v0 >= v1 + 15 && v0 >= 60 && last.altitude <= elevation + 100) {
    let airborne = firstIdx === 0
    for (let j = firstIdx - 1; j >= 0 && pts[j].time >= first.time - 240; j--) {
      if (pts[j].altitude >= elevation + 150) {
        airborne = true
        break
      }
    }
    if (airborne) {
      // Touchdown ~ first point of the sequence on the ground.
      let tdIdx = lastIdx
      for (let k = seq.length - 1; k >= 0; k--) if (pts[seq[k]].altitude <= elevation + 50) tdIdx = seq[k]
      for (const i of seq) {
        if (pts[i].altitude <= elevation + 50) {
          tdIdx = i
          break
        }
      }
      out.push({ trackId: hit.track.id, airport: rw.airport, runway, departure: false, time: pts[tdIdx].time })
    }
  }
}

function detectInTrack(hit: TrackAirportHits, elevation: number, out: RunwayMovement[]): void {
  const pts = hit.track.points
  for (const rw of hit.box.runways) {
    let seq: number[] = []
    let prev: TrackPoint | undefined
    for (const i of hit.idx) {
      const p = pts[i]
      const { along, cross } = localOf(rw, p.lat, p.lon)
      const on =
        Math.abs(cross) <= CROSS_MAX_M &&
        along >= -ALONG_MARGIN_M &&
        along <= rw.length + ALONG_MARGIN_M &&
        p.speed >= MIN_ROLL_SPEED &&
        Math.min(angDiff(p.heading, rw.bearing), angDiff(p.heading, rw.bearing + 180)) <= HEADING_TOL_DEG
      const contiguous = prev !== undefined && p.time - prev.time <= MAX_SEQ_GAP_S && !p.breakBefore
      if (on) {
        if (seq.length > 0 && !contiguous) {
          classifyAndEmit(hit, rw, seq, elevation, out)
          seq = []
        }
        seq.push(i)
      } else if (seq.length > 0) {
        classifyAndEmit(hit, rw, seq, elevation, out)
        seq = []
      }
      prev = p
    }
    if (seq.length > 0) classifyAndEmit(hit, rw, seq, elevation, out)
  }
}

const cache = new WeakMap<Session, WeakMap<SectorPackage, DetectedMovements>>()

/** Detects every takeoff/landing on the sector's runways. Cached per (session, sector). */
export function detectMovements(session: Session, sector: SectorPackage): DetectedMovements {
  let perSector = cache.get(session)
  const hit = perSector?.get(sector)
  if (hit) return hit

  const boxes = buildAirports(sector)
  const hits: TrackAirportHits[] = []
  const groundAlt = new Map<string, number[]>()
  const stripAlt = new Map<string, number[]>()
  for (const track of session.tracks) {
    const pts = track.points
    const per = new Map<AirportBox, number[]>()
    for (let i = 0; i < pts.length; i++) {
      const p = pts[i]
      for (const b of boxes) {
        if (p.lat < b.minLat || p.lat > b.maxLat || p.lon < b.minLon || p.lon > b.maxLon) continue
        const list = per.get(b)
        if (list) list.push(i)
        else per.set(b, [i])
      }
    }
    for (const [box, idx] of per) {
      hits.push({ track, box, idx })
      for (const i of idx) {
        const p = pts[i]
        if (p.speed < 20) {
          const dy = (p.lat - box.cLat) * RAD * EARTH_RADIUS_M
          const dx = (p.lon - box.cLon) * RAD * EARTH_RADIUS_M * Math.cos(box.cLat * RAD)
          if (Math.hypot(dx, dy) <= box.radiusM) {
            const g = groundAlt.get(box.airport)
            if (g) g.push(p.altitude)
            else groundAlt.set(box.airport, [p.altitude])
          }
        } else if (p.speed >= MIN_ROLL_SPEED) {
          for (const rw of box.runways) {
            const { along, cross } = localOf(rw, p.lat, p.lon)
            if (Math.abs(cross) <= 150 && along >= 0 && along <= rw.length) {
              const s = stripAlt.get(box.airport)
              if (s) s.push(p.altitude)
              else stripAlt.set(box.airport, [p.altitude])
              break
            }
          }
        }
      }
    }
  }
  const elevations = new Map<string, number>()
  for (const b of boxes) {
    const g = groundAlt.get(b.airport)
    const s = stripAlt.get(b.airport)
    if (g && g.length >= 5) elevations.set(b.airport, median(g))
    else if (s && s.length >= 3) elevations.set(b.airport, percentile(s, 0.15))
  }
  const movements: RunwayMovement[] = []
  for (const h of hits) {
    const e = elevations.get(h.box.airport)
    if (e === undefined) continue
    detectInTrack(h, e, movements)
  }
  movements.sort((a, b) => a.time - b.time || a.trackId.localeCompare(b.trackId))
  const byTrack = new Map<string, TrackMovements>()
  for (const m of movements) {
    const t = byTrack.get(m.trackId) ?? {}
    if (m.departure) {
      if (!t.takeoff) t.takeoff = m
    } else t.landing = m
    byTrack.set(m.trackId, t)
  }
  const result: DetectedMovements = { movements, byTrack, elevations }
  if (!perSector) {
    perSector = new WeakMap()
    cache.set(session, perSector)
  }
  perSector.set(sector, result)
  return result
}

/**
 * Builds periods from movements (per airport + direction). Exported for tests.
 * With `bounds` (the session's time span) the first period of every airport + direction is extended back to
 * `bounds.from` and the last forward to `bounds.to`, so a detected direction covers the whole session and the
 * .rwy file is never consulted for it.
 */
export function periodsFromMovements(movements: RunwayMovement[], bounds?: { from: number; to: number }): RunwayUsePeriod[] {
  const groups = new Map<string, RunwayMovement[]>()
  for (const m of movements) {
    const key = `${m.airport}|${m.departure ? 'D' : 'A'}`
    const g = groups.get(key)
    if (g) g.push(m)
    else groups.set(key, [m])
  }
  const out: RunwayUsePeriod[] = []
  for (const [, list] of [...groups].sort((a, b) => a[0].localeCompare(b[0]))) {
    list.sort((a, b) => a.time - b.time)
    interface Run {
      runway: string
      from: number
      to: number
      movements: number
    }
    let runs: Run[] = []
    for (const m of list) {
      const r = runs[runs.length - 1]
      if (r && r.runway === m.runway) {
        r.to = m.time
        r.movements++
      } else runs.push({ runway: m.runway, from: m.time, to: m.time, movements: 1 })
    }
    // Absorb isolated single movements (a crossing runway used once) that sit between two longer runs of one runway.
    let changed = true
    while (changed) {
      changed = false
      for (let i = 1; i + 1 < runs.length; i++) {
        const a = runs[i - 1]
        const b = runs[i]
        const c = runs[i + 1]
        if (b.movements === 1 && a.runway === c.runway && a.movements >= 2 && c.movements >= 2) {
          runs.splice(i - 1, 3, { runway: a.runway, from: a.from, to: c.to, movements: a.movements + c.movements })
          changed = true
          break
        }
      }
    }
    runs = runs.filter((r) => r.movements > 0)
    for (let i = 0; i < runs.length; i++) {
      const r = runs[i]
      const next = runs[i + 1]
      const to = next ? (r.to + next.from) / 2 : r.to
      const from = i === 0 ? r.from : (runs[i - 1].to + r.from) / 2
      out.push({
        airport: list[0].airport,
        runway: r.runway,
        departure: list[0].departure,
        from,
        to,
        source: 'detected',
        movements: r.movements,
      })
    }
    if (bounds && runs.length > 0) {
      const first = out.length - runs.length
      out[first].from = Math.min(out[first].from, bounds.from)
      out[out.length - 1].to = Math.max(out[out.length - 1].to, bounds.to)
    }
  }
  return out
}

export function detectRunwayUse(session: Session, sector: SectorPackage): RunwayUsePeriod[] {
  return periodsFromMovements(detectMovements(session, sector).movements, { from: session.startTime, to: session.endTime })
}

export interface RunwayInUse {
  runway: string
  source: 'manual' | 'detected' | 'rwy-file'
}

/**
 * All runways in use at (airport, direction, time). Precedence: manual overrides (all matching ones,
 * time-independent) > detected period covering `time` > nearest detected period (when detection exists for
 * that airport + direction) > the .rwy file entries. The .rwy file only applies to airports/directions with
 * no detection at all.
 */
export function runwaysAt(
  periods: readonly RunwayUsePeriod[],
  airport: string,
  departure: boolean,
  time: number,
  overrides?: readonly RunwayOverride[],
  rwyFile?: readonly ActiveRunway[],
): RunwayInUse[] {
  const manual = (overrides ?? []).filter((o) => o.airport === airport && o.departure === departure)
  if (manual.length > 0) return manual.map((o) => ({ runway: o.runway, source: 'manual' as const }))
  const mine = periods.filter((p) => p.airport === airport && p.departure === departure && p.source !== 'rwy-file')
  const covering = mine.filter((p) => p.from <= time && time <= p.to)
  if (covering.length > 0) {
    // Boundaries touch; prefer the one that starts latest (the new configuration).
    covering.sort((a, b) => b.from - a.from)
    const best = covering.filter((p) => p.source === 'manual')
    const pick = best.length > 0 ? best[0] : covering[0]
    return [{ runway: pick.runway, source: pick.source === 'manual' ? 'manual' : 'detected' }]
  }
  if (mine.length > 0) {
    // Detection exists for this airport + direction: it wins over the .rwy file even outside its span.
    let best = mine[0]
    let bestD = Infinity
    for (const p of mine) {
      const d = time < p.from ? p.from - time : time - p.to
      if (d < bestD) {
        bestD = d
        best = p
      }
    }
    return [{ runway: best.runway, source: best.source === 'manual' ? 'manual' : 'detected' }]
  }
  const file = (rwyFile ?? []).filter((r) => r.airport === airport && r.departure === departure)
  if (file.length > 0) return file.map((r) => ({ runway: r.runway, source: 'rwy-file' as const }))
  return []
}

/** First runway in use (see runwaysAt) with its source, or undefined. */
export function runwayInUseAt(
  periods: readonly RunwayUsePeriod[],
  airport: string,
  departure: boolean,
  time: number,
  overrides?: readonly RunwayOverride[],
  rwyFile?: readonly ActiveRunway[],
): RunwayInUse | undefined {
  return runwaysAt(periods, airport, departure, time, overrides, rwyFile)[0]
}

/** Runway designator in use at (airport, direction, time): manual override > detected > .rwy file. */
export function runwayAt(
  periods: readonly RunwayUsePeriod[],
  airport: string,
  departure: boolean,
  time: number,
  overrides?: readonly RunwayOverride[],
  rwyFile?: readonly ActiveRunway[],
): string | undefined {
  return runwaysAt(periods, airport, departure, time, overrides, rwyFile)[0]?.runway
}
