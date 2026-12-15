/**
 * The selected aircraft's flight plan route as map geometry, from its present position onwards.
 *
 * Fix positions come from the attached sector package (the recording has none), so nothing is drawn without one,
 * and a fix the sector does not know is skipped: the line then runs straight between its neighbours, as EuroScope's
 * own route draw does. Airways are not expanded for the same reason.
 *
 *  - on its own navigation: present position -> next fix -> the rest of the route;
 *  - cleared direct to a fix: present position -> that fix -> the rest of the route from there (a fix that is not
 *    on the route is joined to the aircraft if the sector knows it, and the route is drawn apart from it);
 *  - on a heading (vectors): the rest of the route, not joined to the aircraft.
 */
import type { ControlInfo } from "@/control/types"
import type { NavPoint, SectorPackage, TrackAssignment } from "@/sector/types"
import type { FlightPlan } from "./core-types"
import type { FC, LngLatTuple } from "./geo"

export interface RoutePoint {
  name: string
  lon: number
  lat: number
}

export interface RouteLineFeature {
  type: "Feature"
  /** `leg` = from the aircraft to the fix it is flying to; `route` = the plan beyond it. */
  properties: { kind: "leg" | "route" }
  geometry: { type: "LineString"; coordinates: LngLatTuple[] }
}
export interface RouteFixFeature {
  type: "Feature"
  /** `next` = 1 for the fix the aircraft is flying to. */
  properties: { name: string; next: 0 | 1; lon: number; lat: number }
  geometry: { type: "Point"; coordinates: LngLatTuple }
}
export interface RouteOverlay {
  lines: FC<RouteLineFeature>
  fixes: FC<RouteFixFeature>
}

export const EMPTY_ROUTE_OVERLAY: RouteOverlay = {
  lines: { type: "FeatureCollection", features: [] },
  fixes: { type: "FeatureCollection", features: [] },
}

type SectorNav = Pick<SectorPackage, "navPoints" | "procedures">

const indexCache = new WeakMap<object, Map<string, NavPoint[]>>()
function navIndex(sector: Pick<SectorPackage, "navPoints">): Map<string, NavPoint[]> {
  let m = indexCache.get(sector.navPoints)
  if (!m) {
    m = new Map()
    for (const p of sector.navPoints) {
      const list = m.get(p.name)
      if (list) list.push(p)
      else m.set(p.name, [p])
    }
    indexCache.set(sector.navPoints, m)
  }
  return m
}

const RAD = Math.PI / 180
/** Flat-earth offsets in NM from a reference position (fine for picking the nearest of a few candidates and legs of a route). */
function local(lon0: number, lat0: number, lon: number, lat: number): [number, number] {
  let dLon = lon - lon0
  if (dLon > 180) dLon -= 360
  else if (dLon < -180) dLon += 360
  return [dLon * 60 * Math.cos(((lat + lat0) / 2) * RAD), (lat - lat0) * 60]
}
const distNm = (a: { lon: number; lat: number }, b: { lon: number; lat: number }) => Math.hypot(...local(a.lon, a.lat, b.lon, b.lat))

/** A fix name occurs in several regions: take the one nearest to where the route already is. */
function nearest(candidates: readonly NavPoint[] | undefined, near: { lon: number; lat: number } | undefined, airport = false): NavPoint | undefined {
  if (!candidates?.length) return undefined
  const pool = airport ? candidates.filter((c) => c.kind === "airport") : candidates
  if (!pool.length) return undefined
  if (!near) return pool[0]
  let best = pool[0]
  let bestD = Infinity
  for (const c of pool) {
    const d = distNm(c, near)
    if (d < bestD) {
      bestD = d
      best = c
    }
  }
  return best
}

const SPEED_LEVEL_RE = /^[NKM]\d{3,4}[FASM]\d{3,4}$/
const NOISE = new Set(["DCT", "SID", "STAR", "VFR", "IFR", "IFPS"])

/** Names in the route field that may be fixes, in order (airways and procedure names simply do not resolve later). */
function routeNames(route: string | undefined): string[] {
  const out: string[] = []
  for (const raw of (route ?? "").toUpperCase().split(/\s+/)) {
    const text = raw.split("/", 1)[0]
    if (!text || NOISE.has(text) || SPEED_LEVEL_RE.test(text)) continue
    out.push(text)
  }
  return out
}

/**
 * The flight plan as positions: departure, assigned SID, the fixes of the filed route, assigned STAR, destination.
 * Empty without a sector, or when not one fix between the airports is known to it.
 */
export function resolveRoute(
  plan: Pick<FlightPlan, "route" | "departure" | "destination"> | undefined,
  sector: SectorNav | undefined,
  assignment?: Pick<TrackAssignment, "sid" | "star">,
): RoutePoint[] {
  if (!plan || !sector) return []
  const idx = navIndex(sector)
  const procedure = (id: string | undefined) => (id ? sector.procedures.find((p) => p.id === id) : undefined)
  const sid = procedure(assignment?.sid?.procedureId)?.fixes ?? []
  const star = procedure(assignment?.star?.procedureId)?.fixes ?? []
  const dep = plan.departure?.toUpperCase()
  const dest = plan.destination?.toUpperCase()

  let filed = routeNames(plan.route).filter((n) => n !== dep && n !== dest)
  // The SID ends where the filed route begins, and the STAR begins where it ends: join them there.
  const afterSid = sid.length ? filed.indexOf(sid[sid.length - 1]) : -1
  if (afterSid >= 0) filed = filed.slice(afterSid + 1)
  const beforeStar = star.length ? filed.lastIndexOf(star[0]) : -1
  if (beforeStar >= 0) filed = filed.slice(0, beforeStar)
  const names = [...sid, ...filed, ...star]

  const points: RoutePoint[] = []
  const origin = nearest(idx.get(dep ?? ""), undefined, true)
  const terminus = nearest(idx.get(dest ?? ""), undefined, true)
  if (origin) points.push({ name: origin.name, lon: origin.lon, lat: origin.lat })
  let fixes = 0
  for (const name of names) {
    const prev = points[points.length - 1] ?? terminus
    const hit = nearest(idx.get(name), prev)
    if (!hit || hit.kind === "airport") continue
    if (prev && points.length && prev.lon === hit.lon && prev.lat === hit.lat) continue
    points.push({ name: hit.name, lon: hit.lon, lat: hit.lat })
    fixes++
  }
  if (fixes === 0) return []
  if (terminus) points.push({ name: terminus.name, lon: terminus.lon, lat: terminus.lat })
  return points
}

/**
 * Index of the next route point ahead of the aircraft: the far end of the leg it is nearest to (the near end while
 * it has not reached that leg yet). `route.length` when it is past the last point.
 */
export function nextRouteIndex(route: readonly RoutePoint[], lon: number, lat: number): number {
  if (route.length === 0) return 0
  if (route.length === 1) return 0
  let best = 0
  let bestT = 0
  let bestD = Infinity
  for (let i = 0; i + 1 < route.length; i++) {
    const [ax, ay] = local(lon, lat, route[i].lon, route[i].lat)
    const [bx, by] = local(lon, lat, route[i + 1].lon, route[i + 1].lat)
    const dx = bx - ax
    const dy = by - ay
    const len2 = dx * dx + dy * dy
    // Position of the aircraft along the leg: 0 at its start, 1 at its end.
    const t = len2 > 0 ? -(ax * dx + ay * dy) / len2 : 0
    const c = Math.min(1, Math.max(0, t))
    const d = Math.hypot(ax + dx * c, ay + dy * c)
    if (d < bestD) {
      bestD = d
      best = i
      bestT = t
    }
  }
  return bestT >= 1 ? best + 2 : bestT <= 0 ? best : best + 1
}

export interface RouteAircraft {
  lon: number
  lat: number
  control?: Pick<ControlInfo, "heading" | "direct">
}

interface PlanAhead {
  /** Index into the route of the first point still ahead. */
  next: number
  /** The aircraft is flying the route (own navigation, or a direct to a fix on it). */
  joined: boolean
  /** A direct to a fix that is not on the route (resolved from the sector when it knows it). */
  off?: RoutePoint
}

function planAhead(route: readonly RoutePoint[], aircraft: RouteAircraft, sector?: Pick<SectorPackage, "navPoints">): PlanAhead {
  let next = nextRouteIndex(route, aircraft.lon, aircraft.lat)
  const direct = aircraft.control?.direct
  const vectors = aircraft.control?.heading !== undefined
  let joined = !vectors
  let off: RoutePoint | undefined
  if (direct && !vectors) {
    // A direct is to a fix ahead; the one behind the aircraft can share its name only on a route that doubles back.
    let k = route.findIndex((p, i) => i >= next - 1 && p.name === direct)
    if (k < 0) k = route.findIndex((p) => p.name === direct)
    if (k >= 0) next = k
    else {
      // Not on the route: the aircraft is not flying to the next route fix either, so the route stands apart.
      joined = false
      const hit = sector ? nearest(navIndex(sector).get(direct), aircraft) : undefined
      if (hit) off = { name: hit.name, lon: hit.lon, lat: hit.lat }
    }
  }
  return { next, joined, off }
}

/**
 * The path the aircraft is expected to fly from its present position, as drawn by `buildRouteOverlay`: along the
 * route on its own navigation or a direct to a route fix, to the fix of a direct off the route. Starts at the
 * aircraft. Null when nothing ahead is drawn joined to it (on a heading, an unknown direct fix, past the last point).
 */
export function routePathAhead(
  route: readonly RoutePoint[],
  aircraft: RouteAircraft | undefined | null,
  sector?: Pick<SectorPackage, "navPoints">,
): LngLatTuple[] | null {
  if (!aircraft || route.length === 0 || !Number.isFinite(aircraft.lon) || !Number.isFinite(aircraft.lat)) return null
  const here: LngLatTuple = [aircraft.lon, aircraft.lat]
  const plan = planAhead(route, aircraft, sector)
  if (plan.off) return [here, [plan.off.lon, plan.off.lat]]
  if (!plan.joined) return null
  const rest = route.slice(plan.next)
  if (rest.length === 0) return null
  return [here, ...rest.map((p): LngLatTuple => [p.lon, p.lat])]
}

/** Route geometry for the selected aircraft at its present position (see the file comment for the three cases). */
export function buildRouteOverlay(
  route: readonly RoutePoint[],
  aircraft: RouteAircraft | undefined | null,
  sector?: Pick<SectorPackage, "navPoints">,
): RouteOverlay {
  if (!aircraft || route.length === 0 || !Number.isFinite(aircraft.lon) || !Number.isFinite(aircraft.lat)) return EMPTY_ROUTE_OVERLAY
  const here: LngLatTuple = [aircraft.lon, aircraft.lat]
  const at = (p: RoutePoint): LngLatTuple => [p.lon, p.lat]
  const { next, joined, off } = planAhead(route, aircraft, sector)
  const lines: RouteLineFeature[] = []
  const fixes: RouteFixFeature[] = []
  const fix = (p: RoutePoint, isNext: boolean) =>
    fixes.push({ type: "Feature", properties: { name: p.name, next: isNext ? 1 : 0, lon: p.lon, lat: p.lat }, geometry: { type: "Point", coordinates: at(p) } })
  const leg = (to: RoutePoint) => lines.push({ type: "Feature", properties: { kind: "leg" }, geometry: { type: "LineString", coordinates: [here, at(to)] } })

  if (off) {
    leg(off)
    fix(off, true)
  }
  const rest = route.slice(next)
  if (joined && rest.length > 0) leg(rest[0])
  if (rest.length >= 2) lines.push({ type: "Feature", properties: { kind: "route" }, geometry: { type: "LineString", coordinates: rest.map(at) } })
  rest.forEach((p, i) => fix(p, joined && i === 0))
  if (lines.length === 0 && fixes.length === 0) return EMPTY_ROUTE_OVERLAY
  return { lines: { type: "FeatureCollection", features: lines }, fixes: { type: "FeatureCollection", features: fixes } }
}
