/**
 * Final approach view: the geometry of one approach (extended centreline + glide path) and the traffic on it.
 * Pure; no UI imports.
 *
 * Two sources:
 *  - An approach path from the sector package (`AppPath` in the Ground Radar plugin's settings, see src/sector/approach.ts):
 *    end point, end altitude, vertical angle and the display direction, exactly what EuroScope's Approach Path Window uses.
 *  - Without one, the runway thresholds of the .sct: the centreline between the two thresholds, and a glide path at a chosen
 *    angle through a point `THRESHOLD_CROSSING_FT` above the threshold.
 *
 * Distances are measured from the geometry's origin: the approach's end point (the touchdown point in most packages), or the
 * threshold when there is no approach path.
 */
import type { AircraftState, AircraftTrack, TrackPoint } from "@/lib/core-types"
import type { VisibilityFn } from "@/lib/traffic-view"
import type { ActiveRunway, ApproachPath, RunwayEnd, RunwayOverride, RunwayUsePeriod } from "@/sector/types"
import { DEFAULT_MARGINS, angleDiff, distanceNm, evaluateCore } from "@/separation/rules"
import type { FinalResolver } from "@/separation/finals"
import type { SepPairResult, SepWarningMargins } from "@/separation/types"
import { toSepAircraft } from "@/lib/separation-live"

const DEG = Math.PI / 180
export const FT_PER_NM = 6076.12
/** Height of the glide path over the threshold when there is no approach path (ICAO reference datum height, 15 m). */
export const THRESHOLD_CROSSING_FT = 50
/** Length of final shown, NM from the origin. */
export const FAP_RANGE_NM = 15
/** Lateral half-width of the plan panel, NM either side of the centreline. */
export const FAP_LATERAL_NM = 2
/** Shown beyond the origin (runway side), NM. */
export const FAP_RUNWAY_STUB_NM = 0.6
/** Glide path sector: half-width as a fraction of the glide path angle (ICAO Annex 10, 0.24 x angle). */
export const GLIDE_SECTOR_FRACTION = 0.24
/** Localizer course sector: half-width at the threshold, NM (210 m full width). */
export const LOC_HALF_WIDTH_AT_THRESHOLD_NM = 105 / 1852
/** Localizer antenna beyond the stop end of the runway, NM (about 300 m). */
export const LOC_ANTENNA_BEYOND_NM = 300 / 1852
/** Runway length assumed for the localizer sector when the runway is not in the .sct, NM. */
const DEFAULT_RUNWAY_NM = 1.5
/** In the sequence: within this of the centreline, NM (the plugin's own default), and within `SEQUENCE_TRACK_DEG` of the course. */
export const SEQUENCE_LATERAL_NM = 1
export const SEQUENCE_TRACK_DEG = 45
/** Slower than this is ground traffic (taxiing near the threshold), not shown. */
export const MIN_SPEED_KT = 50
/**
 * An approach path whose end point lies on its runway (this close to the centreline, and not further before the threshold)
 * is a straight-in approach: its course is then taken from the two thresholds. The typed courses in real packages are
 * rounded, and some are magnetic; the thresholds are surveyed. An end point away from the runway is an offset approach and
 * keeps its own course.
 */
const ON_RUNWAY_CROSS_NM = 300 / 1852
const ON_RUNWAY_BEFORE_NM = 300 / 1852

export interface ApproachGeometry {
  airport: string
  /** What the approach is called: the package's name for it ("ILS 19R"), or the runway designator. */
  name: string
  /** Runway designator, when the approach is for a runway. */
  runway?: string
  /** `approach` = from the package's approach path; `thresholds` = runway centreline and an assumed glide path. */
  source: "approach" | "thresholds"
  /** Where distances are measured from. */
  originLat: number
  originLon: number
  /** True inbound course (landing direction), degrees [0,360). */
  courseTrue: number
  /** Glide path angle, degrees. */
  glideDeg: number
  /** Glide path altitude at the origin, feet MSL. */
  originAltFt: number
  /** Runway elevation, feet MSL; 0 when it is not known (`elevationKnown` false). */
  groundFt: number
  elevationKnown: boolean
  /** Distance of the runway threshold and of its far end from the origin, NM (+ = approach side). Absent when the runway is not in the .sct. */
  thresholdNm?: number
  farEndNm?: number
  /** Which way traffic flies on screen: towards the left or the right. */
  direction: "L" | "R"
  /** The sequence takes aircraft up to this far left / right of the course, NM. */
  xteLeftNm: number
  xteRightNm: number
  /** Other runway ends of the airport on (nearly) the same course: centreline offset, NM (+ = right of the inbound course). */
  parallels: { runway: string; offsetNm: number }[]
}

type FinalFrame = Pick<ApproachGeometry, "originLat" | "originLon" | "courseTrue">

function courseBetween(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dy = lat2 - lat1
  const dx = (lon2 - lon1) * Math.cos(((lat1 + lat2) / 2) * DEG)
  const b = Math.atan2(dx, dy) / DEG
  return b < 0 ? b + 360 : b
}

/** Position relative to the origin: `dtg` NM along the extended centreline (+ = approach side), `xtk` NM off it (+ = right of the inbound course). */
export function projectToFinal(g: FinalFrame, lat: number, lon: number): { dtg: number; xtk: number } {
  const dx = (lon - g.originLon) * Math.cos(g.originLat * DEG) * 60
  const dy = (lat - g.originLat) * 60
  const c = g.courseTrue * DEG
  const ux = Math.sin(c)
  const uy = Math.cos(c)
  return { dtg: -(dx * ux + dy * uy), xtk: dx * uy - dy * ux }
}

/** Traffic heading east-ish is drawn flying to the right, as on a north-up map. */
const defaultDirection = (courseTrue: number): "L" | "R" => (courseTrue < 180 ? "R" : "L")

function runwayPair(runways: readonly RunwayEnd[], airport: string, runway: string | undefined): { end: RunwayEnd; opp: RunwayEnd } | undefined {
  if (!runway) return undefined
  const end = runways.find((r) => r.airport === airport && r.designator === runway)
  const opp = end && runways.find((r) => r.airport === airport && r.designator === end.opposite)
  return end && opp ? { end, opp } : undefined
}

function parallelsOf(runways: readonly RunwayEnd[], g: FinalFrame & { airport: string; runway?: string }): ApproachGeometry["parallels"] {
  const out: ApproachGeometry["parallels"] = []
  for (const r of runways) {
    if (r.airport !== g.airport || r.designator === g.runway) continue
    const o = runways.find((x) => x.airport === r.airport && x.designator === r.opposite)
    if (!o || angleDiff(courseBetween(r.lat, r.lon, o.lat, o.lon), g.courseTrue) > 3) continue
    const offsetNm = projectToFinal(g, r.lat, r.lon).xtk
    if (Math.abs(offsetNm) > 0.02 && Math.abs(offsetNm) <= FAP_LATERAL_NM + 1) out.push({ runway: r.designator, offsetNm })
  }
  return out.sort((a, b) => a.offsetNm - b.offsetNm)
}

/**
 * A runway end without an approach path: centreline from the two thresholds, glide path at `glideDeg` through 50 ft over the
 * threshold. Undefined when the runway end, or its opposite end (needed for the course), is not in `runways`.
 */
export function geometryFromThresholds(runways: readonly RunwayEnd[], airport: string, runway: string, glideDeg: number, elevationFt?: number): ApproachGeometry | undefined {
  const pair = runwayPair(runways, airport, runway)
  if (!pair) return undefined
  const { end, opp } = pair
  const known = elevationFt !== undefined && Number.isFinite(elevationFt)
  const groundFt = known ? elevationFt : 0
  const courseTrue = courseBetween(end.lat, end.lon, opp.lat, opp.lon)
  const frame = { airport, runway, originLat: end.lat, originLon: end.lon, courseTrue }
  return {
    ...frame,
    name: runway,
    source: "thresholds",
    glideDeg,
    originAltFt: groundFt + THRESHOLD_CROSSING_FT,
    groundFt,
    elevationKnown: known,
    thresholdNm: 0,
    farEndNm: -distanceNm(end.lat, end.lon, opp.lat, opp.lon),
    direction: defaultDirection(courseTrue),
    xteLeftNm: SEQUENCE_LATERAL_NM,
    xteRightNm: SEQUENCE_LATERAL_NM,
    parallels: parallelsOf(runways, frame),
  }
}

/** An approach path from the package. `runways` adds the runway itself (where it starts and ends) when the .sct has it. */
export function geometryFromApproach(a: ApproachPath, runways: readonly RunwayEnd[]): ApproachGeometry {
  const pair = runwayPair(runways, a.airport, a.runway)
  let courseTrue = a.courseTrue
  let thresholdNm: number | undefined
  let farEndNm: number | undefined
  if (pair) {
    const { end, opp } = pair
    const runwayCourse = courseBetween(end.lat, end.lon, opp.lat, opp.lon)
    const lengthNm = distanceNm(end.lat, end.lon, opp.lat, opp.lon)
    // Where the end point lies on the runway: distance down it from the threshold, and off its centreline.
    const onRunway = projectToFinal({ originLat: end.lat, originLon: end.lon, courseTrue: runwayCourse }, a.lat, a.lon)
    const past = -onRunway.dtg
    if (Math.abs(onRunway.xtk) <= ON_RUNWAY_CROSS_NM && past >= -ON_RUNWAY_BEFORE_NM && past <= lengthNm) courseTrue = runwayCourse
    thresholdNm = projectToFinal({ originLat: a.lat, originLon: a.lon, courseTrue }, end.lat, end.lon).dtg
    farEndNm = thresholdNm - lengthNm
  }
  const frame = { airport: a.airport, runway: a.runway, originLat: a.lat, originLon: a.lon, courseTrue }
  return {
    ...frame,
    name: a.name,
    source: "approach",
    glideDeg: a.angleDeg,
    originAltFt: a.endAltFt,
    groundFt: a.endAltFt,
    elevationKnown: true,
    ...(thresholdNm !== undefined && farEndNm !== undefined ? { thresholdNm, farEndNm } : {}),
    direction: a.direction,
    xteLeftNm: a.xteLeftNm ?? SEQUENCE_LATERAL_NM,
    xteRightNm: a.xteRightNm ?? SEQUENCE_LATERAL_NM,
    parallels: parallelsOf(runways, frame),
  }
}

/** Glide path altitude (feet MSL) at `dtgNm` from the origin. */
export function glideAltitudeFt(g: Pick<ApproachGeometry, "originAltFt" | "glideDeg">, dtgNm: number): number {
  return g.originAltFt + dtgNm * FT_PER_NM * Math.tan(g.glideDeg * DEG)
}

/** Where the glide path meets the runway, NM from the origin (0 for an approach path, just beyond the threshold otherwise). */
export function glideGroundNm(g: Pick<ApproachGeometry, "originAltFt" | "groundFt" | "glideDeg">): number {
  return -(g.originAltFt - g.groundFt) / (FT_PER_NM * Math.tan(g.glideDeg * DEG))
}

/** Altitude (feet MSL) of a line at `angleDeg` from where the glide path meets the runway: the edges of the glide path sector. */
export function glideSectorAltitudeFt(g: Pick<ApproachGeometry, "originAltFt" | "groundFt" | "glideDeg">, dtgNm: number, angleDeg: number): number {
  return g.groundFt + (dtgNm - glideGroundNm(g)) * FT_PER_NM * Math.tan(angleDeg * DEG)
}

/** Half-width of the localizer course sector at `dtgNm`, NM: nominal, from an antenna beyond the far end of the runway. */
export function localizerHalfWidthNm(g: Pick<ApproachGeometry, "thresholdNm" | "farEndNm">, dtgNm: number): number {
  const threshold = g.thresholdNm ?? 0
  const antenna = (g.farEndNm ?? threshold - DEFAULT_RUNWAY_NM) - LOC_ANTENNA_BEYOND_NM
  return LOC_HALF_WIDTH_AT_THRESHOLD_NM * Math.max(0, (dtgNm - antenna) / (threshold - antenna))
}

/** Top of the profile panel, feet MSL: the next 1,000 ft that leaves room above the glide path at the far end. */
export function profileCeilingFt(g: Pick<ApproachGeometry, "originAltFt" | "glideDeg">, rangeNm = FAP_RANGE_NM): number {
  return Math.ceil((glideAltitudeFt(g, rangeNm) + 700) / 1000) * 1000
}

/** Compass point (8) the given true bearing points to. */
export function compassPoint(bearingDeg: number): string {
  return ["N", "NE", "E", "SE", "S", "SW", "W", "NW"][Math.round((((bearingDeg % 360) + 360) % 360) / 45) % 8]
}

export interface ApproachAircraft {
  state: AircraftState
  /** NM to the origin along the extended centreline. */
  dtg: number
  /** NM off the centreline (+ = right of the inbound course). */
  xtk: number
  /** Inbound on this approach's centreline: part of the landing sequence. */
  sequenced: boolean
  /** Set when the aircraft is for another runway of this airport (it landed there, or a parallel centreline is nearer). */
  otherRunway?: string
  dim: boolean
}

export interface ApproachTrafficOptions {
  rangeNm?: number
  lateralNm?: number
  /** Aircraft above this (feet MSL) are not shown. */
  ceilingFt: number
  visibility?: VisibilityFn | null
  /** The runway an aircraft goes on to land on, when the recording shows it. Without it the nearest centreline decides. */
  landing?: (trackId: string) => { airport: string; runway: string } | undefined
}

/** Aircraft inside the view's box, nearest the origin first. */
export function approachTraffic(states: readonly AircraftState[], g: ApproachGeometry, opts: ApproachTrafficOptions): ApproachAircraft[] {
  const range = opts.rangeNm ?? FAP_RANGE_NM
  const lateral = opts.lateralNm ?? FAP_LATERAL_NM
  // Cheap reject before projecting: a degree of latitude is 60 NM.
  const reach = (range + lateral + 1) / 60
  const cosLat = Math.cos(g.originLat * DEG)
  const out: ApproachAircraft[] = []
  for (const s of states) {
    if (Math.abs(s.lat - g.originLat) > reach || Math.abs(s.lon - g.originLon) * cosLat > reach) continue
    if (!(s.speed >= MIN_SPEED_KT) || !(s.altitude <= opts.ceilingFt)) continue
    const vis = opts.visibility ? opts.visibility(s.trackId) : "show"
    if (vis === "hide") continue
    const { dtg, xtk } = projectToFinal(g, s.lat, s.lon)
    if (dtg < 0 || dtg > range || Math.abs(xtk) > lateral) continue
    const inbound = angleDiff(s.heading, g.courseTrue) <= SEQUENCE_TRACK_DEG
    let otherRunway: string | undefined
    let elsewhere = false
    const landing = g.runway ? opts.landing?.(s.trackId) : undefined
    if (landing) {
      // A replay knows where each aircraft landed: closely spaced parallels cannot be told apart by position alone.
      if (landing.airport !== g.airport) elsewhere = true
      else if (landing.runway !== g.runway) otherRunway = landing.runway
    } else if (inbound) {
      let nearest = Math.abs(xtk)
      for (const p of g.parallels) {
        const d = Math.abs(xtk - p.offsetNm)
        if (d < nearest) {
          nearest = d
          otherRunway = p.runway
        }
      }
    }
    out.push({
      state: s,
      dtg,
      xtk,
      sequenced: !elsewhere && !otherRunway && inbound && xtk <= g.xteRightNm && -xtk <= g.xteLeftNm,
      ...(otherRunway ? { otherRunway } : {}),
      dim: vis === "dim",
    })
  }
  return out.sort((a, b) => a.dtg - b.dtg)
}

export interface ApproachGap {
  /** Nearer the runway. */
  leader: ApproachAircraft
  follower: ApproachAircraft
  /** Distance between the two aircraft (not the difference of their distances to the runway), NM. */
  distanceNm: number
  /** The separation tool's verdict for the pair (same rules, same reduced-final settings). */
  result: SepPairResult
}

/** Spacing between each aircraft in the sequence and the one ahead of it. `traffic` must be sorted as `approachTraffic` returns it. */
export function approachGaps(traffic: readonly ApproachAircraft[], finalOf?: FinalResolver, margins: SepWarningMargins = DEFAULT_MARGINS): ApproachGap[] {
  const seq = traffic.filter((a) => a.sequenced)
  const gaps: ApproachGap[] = []
  for (let i = 1; i < seq.length; i++) {
    const leader = seq[i - 1]
    const follower = seq[i]
    const result = evaluateCore(toSepAircraft(leader.state, true, finalOf), toSepAircraft(follower.state, true, finalOf), margins)
    gaps.push({ leader, follower, distanceNm: result.distanceNm, result })
  }
  return gaps
}

/**
 * The reports of the last `seconds` up to `time`, oldest first, never across a recording gap. The view draws the trail in
 * both panels from these (the traffic snapshot's own trail has no altitudes).
 */
export function recentPoints(track: Pick<AircraftTrack, "points"> | undefined, time: number, seconds: number): TrackPoint[] {
  if (!track || seconds <= 0) return []
  const pts = track.points
  let lo = 0
  let hi = pts.length
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (pts[mid].time <= time) lo = mid + 1
    else hi = mid
  }
  const out: TrackPoint[] = []
  for (let i = lo - 1; i >= 0 && pts[i].time >= time - seconds; i--) {
    out.push(pts[i])
    if (pts[i].breakBefore) break
  }
  return out.reverse()
}

/** One entry of the runway menu: an approach path of the package, or a runway end the package has no approach path for. */
export interface ApproachOption {
  /** Stable within the airport: `app:<name>` or `rwy:<designator>`. */
  id: string
  /** "22L", "ILS 19R", "LOC 01". */
  label: string
  runway?: string
  approach?: ApproachPath
}

export interface ApproachAirportOption {
  airport: string
  /** Approach paths in the package's order, then the runway ends without one, sorted. */
  options: ApproachOption[]
  /** Detected landings in the recording (0 when none were detected). */
  arrivals: number
}

interface ApproachSources {
  runways: readonly RunwayEnd[]
  approaches?: readonly ApproachPath[]
  activeRunways?: readonly ActiveRunway[]
}

/** Airports whose final can be shown, busiest for arrivals first. Airports without any sign of traffic are left out. */
export function approachAirportOptions(sector: ApproachSources, periods: readonly RunwayUsePeriod[], overrides: readonly RunwayOverride[] = []): ApproachAirportOption[] {
  const arrivals = new Map<string, number>()
  for (const p of periods) if (!p.departure) arrivals.set(p.airport, (arrivals.get(p.airport) ?? 0) + (p.movements ?? 0))
  for (const r of [...(sector.activeRunways ?? []), ...overrides]) if (!arrivals.has(r.airport)) arrivals.set(r.airport, 0)
  const byAirport = new Map<string, ApproachOption[]>()
  const list = (airport: string) => {
    let l = byAirport.get(airport)
    if (!l) byAirport.set(airport, (l = []))
    return l
  }
  for (const a of sector.approaches ?? []) {
    if (!arrivals.has(a.airport)) continue
    list(a.airport).push({ id: `app:${a.name}`, label: a.name, approach: a, ...(a.runway ? { runway: a.runway } : {}) })
  }
  const all = new Set(sector.runways.map((r) => `${r.airport}|${r.designator}`))
  const bare = new Map<string, Set<string>>()
  for (const r of sector.runways) {
    if (!arrivals.has(r.airport) || !all.has(`${r.airport}|${r.opposite}`)) continue
    if (byAirport.get(r.airport)?.some((o) => o.approach && o.runway === r.designator)) continue
    let set = bare.get(r.airport)
    if (!set) bare.set(r.airport, (set = new Set()))
    set.add(r.designator)
  }
  for (const [airport, set] of bare) for (const r of [...set].sort()) list(airport).push({ id: `rwy:${r}`, label: r, runway: r })
  return [...byAirport.entries()]
    .map(([airport, options]) => ({ airport, options, arrivals: arrivals.get(airport) ?? 0 }))
    .sort((a, b) => b.arrivals - a.arrivals || a.airport.localeCompare(b.airport))
}

/** The entry to show for a runway in use: its ILS (or the approach named after the runway) when there are several. */
export function optionForRunway(airport: ApproachAirportOption | undefined, runway: string | undefined): ApproachOption | undefined {
  const forRunway = airport?.options.filter((o) => o.runway === runway) ?? []
  return forRunway.find((o) => o.approach && (o.label.toUpperCase() === runway || /\bILS\b/i.test(o.label))) ?? forRunway[0]
}

/** Geometry for a menu entry. `glideDeg` and `elevationFt` only matter for a runway end without an approach path. */
export function geometryForOption(sector: Pick<ApproachSources, "runways">, airport: string, option: ApproachOption, glideDeg: number, elevationFt?: number): ApproachGeometry | undefined {
  if (option.approach) return geometryFromApproach(option.approach, sector.runways)
  return option.runway ? geometryFromThresholds(sector.runways, airport, option.runway, glideDeg, elevationFt) : undefined
}
