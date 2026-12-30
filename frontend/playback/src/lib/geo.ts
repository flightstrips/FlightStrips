import type { AircraftState } from "@/lib/core-types"
import type { Session } from "@/lib/core-types"
import type { SectorState } from "@/control/types"
import { aircraftImage } from "./aircraft-icon"
import { assignedFields, requestedLevel, trackingText, typeText, verticalTrend } from "./control-format"
import { DEFAULT_TRANSITION_ALTITUDE, formatLevelShort } from "./level"

export type LngLatTuple = [number, number]
export type BoundsTuple = [[number, number], [number, number]] // [[west,south],[east,north]]

export interface PointProps {
  id: string
  callsign: string
  heading: number
  /** Map image of the position symbol (type and colour). */
  image: string
  level: string
  speed: string
  extra: string
  selected: 0 | 1
  /** 1 when a "dim" filter applies (drawn at low opacity). */
  dim: 0 | 1
  /** Sector state relative to the recording controller; "" when the recording has none (nothing is recoloured). */
  state: "" | SectorState
  /** Transfer in progress: offered to us ("in") or by us ("out"). */
  transfer: "" | "in" | "out"
  /** Climbing / descending per the reports. */
  trend: "" | "up" | "down"
  /** Cleared level ("380", "A40", "CA"), assigned heading or direct, speed or Mach, rate; "" when not assigned. */
  cfl: string
  ahdg: string
  asp: string
  arc: string
  /** Tracking controller, or both ends of a transfer in progress. */
  tracking: string
  /** Type, wake category and squawk ("A35K H 5153"). */
  type: string
  /** Requested level and destination ("340", "EKCH"). */
  rfl: string
  ades: string
}

export interface PointFeature {
  type: "Feature"
  id?: number
  properties: PointProps
  geometry: { type: "Point"; coordinates: LngLatTuple }
}

export interface TrailFeature {
  type: "Feature"
  properties: { id: string; selected: 0 | 1; dim: 0 | 1 }
  geometry: { type: "LineString"; coordinates: LngLatTuple[] }
}

export interface FC<F> {
  type: "FeatureCollection"
  features: F[]
}

/** AircraftState.trail is documented as [lat, lon] pairs, matching lat/lon naming of the state itself. */
export function trailToLngLat(trail: readonly [number, number][]): LngLatTuple[] {
  return trail.map(([lat, lon]) => [lon, lat] as LngLatTuple)
}

export interface BuildOptions {
  /** Filter predicate. "hide" aircraft (and their trails) are not emitted, "dim" ones are flagged. The selected aircraft is always shown. */
  visibility?: ((trackId: string) => "show" | "dim" | "hide") | null
  /** Extra line (e.g. "SID LANGO2C  RWY 22R") appended to the selected aircraft's labels only. */
  selectedExtra?: string
  /** Transition altitude, feet (labels show "360" at/above it, "A40" below). Default 5000. */
  transitionAltitude?: number
}

const visOf = (opts: BuildOptions | undefined, id: string, selectedId: string | null): "show" | "dim" | "hide" =>
  id === selectedId ? "show" : (opts?.visibility?.(id) ?? "show")

export function buildPointCollection(states: readonly AircraftState[], selectedId: string | null, opts?: BuildOptions): FC<PointFeature> {
  const features: PointFeature[] = []
  for (const s of states) {
    if (!Number.isFinite(s.lat) || !Number.isFinite(s.lon)) continue
    const vis = visOf(opts, s.trackId, selectedId)
    if (vis === "hide") continue
    const selected = s.trackId === selectedId
    const ta = opts?.transitionAltitude ?? DEFAULT_TRANSITION_ALTITUDE
    const alt = formatLevelShort(s, { transitionAltitude: ta })
    const spd = Number.isFinite(s.speed) ? String(Math.round(s.speed)).padStart(3, "0") : "---"
    const assigned = assignedFields(s.control, ta)
    features.push({
      type: "Feature",
      properties: {
        id: s.trackId,
        callsign: s.callsign,
        heading: Number.isFinite(s.heading) ? s.heading : 0,
        image: aircraftImage(s.flightPlan?.aircraft, s.control?.state ?? "", selected),
        level: alt,
        speed: spd,
        extra: selected ? (opts?.selectedExtra ?? "") : "",
        selected: selected ? 1 : 0,
        dim: vis === "dim" ? 1 : 0,
        state: s.control?.state ?? "",
        transfer: s.control?.transfer ?? "",
        trend: verticalTrend(s.verticalSpeed),
        cfl: assigned.cfl,
        ahdg: assigned.ahdg,
        asp: assigned.asp,
        arc: assigned.arc,
        tracking: trackingText(s.control),
        type: typeText(s),
        rfl: requestedLevel(s, ta),
        ades: s.flightPlan?.destination ?? "",
      },
      geometry: { type: "Point", coordinates: [s.lon, s.lat] },
    })
  }
  return { type: "FeatureCollection", features }
}

export function buildTrailCollection(states: readonly AircraftState[], selectedId: string | null, opts?: BuildOptions): FC<TrailFeature> {
  const features: TrailFeature[] = []
  for (const s of states) {
    if (!s.trail || s.trail.length < 2) continue
    const vis = visOf(opts, s.trackId, selectedId)
    if (vis === "hide") continue
    features.push({
      type: "Feature",
      properties: { id: s.trackId, selected: s.trackId === selectedId ? 1 : 0, dim: vis === "dim" ? 1 : 0 },
      geometry: { type: "LineString", coordinates: trailToLngLat(s.trail) },
    })
  }
  return { type: "FeatureCollection", features }
}

/** Below this ground speed an aircraft is treated as on the ground / stationary and gets no leader line. */
export const LEADER_MIN_SPEED_KT = 40
const EARTH_RADIUS_NM = 3440.065

/** Great-circle destination from `[lon, lat]` along `bearingDeg` for `distNm`. */
export function destination(lon: number, lat: number, bearingDeg: number, distNm: number): LngLatTuple {
  const d = distNm / EARTH_RADIUS_NM
  const b = (bearingDeg * Math.PI) / 180
  const p1 = (lat * Math.PI) / 180
  const l1 = (lon * Math.PI) / 180
  const p2 = Math.asin(Math.sin(p1) * Math.cos(d) + Math.cos(p1) * Math.sin(d) * Math.cos(b))
  const l2 = l1 + Math.atan2(Math.sin(b) * Math.sin(d) * Math.cos(p1), Math.cos(d) - Math.sin(p1) * Math.sin(p2))
  return [((((l2 * 180) / Math.PI + 540) % 360) - 180), (p2 * 180) / Math.PI]
}

export interface LeaderFeature {
  type: "Feature"
  properties: { id: string; selected: 0 | 1; dim: 0 | 1 }
  geometry: { type: "MultiLineString"; coordinates: LngLatTuple[][] }
}

/** Screen gap between leader-line ticks (one per NM or per minute). */
export const LEADER_GAP_PX = 2

/** NM covered by one screen pixel at `zoom` and `lat` (MapLibre: 512 px world at zoom 0). */
export function nmPerPixel(zoom: number, lat: number): number {
  return (40_075_016.686 * Math.cos((lat * Math.PI) / 180)) / (512 * 2 ** zoom) / 1852
}

/**
 * Leader lines: from each aircraft along its reported heading, either a fixed distance (`unit: "nm"`) or the distance it
 * covers at its ground speed in `length` minutes (`unit: "min"`). Aircraft slower than LEADER_MIN_SPEED_KT get none.
 *
 * The line is split into one piece per NM (or per minute flown), with a LEADER_GAP_PX gap between pieces at `zoom`, so
 * distance can be read off it. When a piece would be under three gaps long the line is drawn unbroken. Without
 * `zoom` the pieces touch.
 */
export function buildLeaderCollection(
  states: readonly AircraftState[],
  selectedId: string | null,
  leader: { unit: "nm" | "min"; length: number },
  opts?: BuildOptions & { zoom?: number },
): FC<LeaderFeature> {
  const features: LeaderFeature[] = []
  if (!(leader.length > 0)) return { type: "FeatureCollection", features }
  for (const s of states) {
    if (!Number.isFinite(s.lat) || !Number.isFinite(s.lon) || !Number.isFinite(s.heading) || !Number.isFinite(s.speed)) continue
    if (s.speed < LEADER_MIN_SPEED_KT) continue
    const vis = visOf(opts, s.trackId, selectedId)
    if (vis === "hide") continue
    const total = leader.unit === "nm" ? leader.length : (s.speed * leader.length) / 60
    const step = leader.unit === "nm" ? 1 : s.speed / 60
    const gap = opts?.zoom !== undefined && Number.isFinite(opts.zoom) ? LEADER_GAP_PX * nmPerPixel(opts.zoom, s.lat) : 0
    const at = (d: number) => (d === 0 ? ([s.lon, s.lat] as LngLatTuple) : destination(s.lon, s.lat, s.heading, d))
    const coordinates: LngLatTuple[][] = []
    if (total > step && step >= 3 * gap) {
      for (let start = 0; start < total - 1e-9; start += step) {
        const end = Math.min(start + step, total)
        const a = start === 0 ? 0 : start + gap / 2
        const b = end >= total - 1e-9 ? total : end - gap / 2
        if (b > a) coordinates.push([at(a), at(b)])
      }
    } else {
      coordinates.push([at(0), at(total)])
    }
    features.push({
      type: "Feature",
      properties: { id: s.trackId, selected: s.trackId === selectedId ? 1 : 0, dim: vis === "dim" ? 1 : 0 },
      geometry: { type: "MultiLineString", coordinates },
    })
  }
  return { type: "FeatureCollection", features }
}

export function boundsOfStates(states: readonly AircraftState[]): BoundsTuple | null {
  let w = Infinity
  let s = Infinity
  let e = -Infinity
  let n = -Infinity
  for (const a of states) {
    if (!Number.isFinite(a.lat) || !Number.isFinite(a.lon)) continue
    if (a.lon < w) w = a.lon
    if (a.lon > e) e = a.lon
    if (a.lat < s) s = a.lat
    if (a.lat > n) n = a.lat
  }
  return Number.isFinite(w) ? [[w, s], [e, n]] : null
}

/** Bounding box of every reported position in the session (strided for very large sessions). */
export function boundsOfSession(session: Session, maxSamples = 200_000): BoundsTuple | null {
  let total = 0
  for (const t of session.tracks) total += t.points.length
  const stride = Math.max(1, Math.ceil(total / maxSamples))
  let w = Infinity
  let s = Infinity
  let e = -Infinity
  let n = -Infinity
  for (const t of session.tracks) {
    for (let i = 0; i < t.points.length; i += stride) {
      const p = t.points[i]
      if (!Number.isFinite(p.lat) || !Number.isFinite(p.lon)) continue
      if (p.lon < w) w = p.lon
      if (p.lon > e) e = p.lon
      if (p.lat < s) s = p.lat
      if (p.lat > n) n = p.lat
    }
  }
  return Number.isFinite(w) ? [[w, s], [e, n]] : null
}
