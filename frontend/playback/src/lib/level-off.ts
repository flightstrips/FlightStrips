/**
 * Level-off arc (VSD): where the selected aircraft is estimated to reach its cleared level, from its present
 * vertical speed and ground speed, drawn as a short bow across its path.
 *
 *  - distance = ground speed x (feet to go / vertical speed). The vertical speed is the 30 s look-back value
 *    (`smoothedVerticalSpeed`): on the 30 Nov 2026 EKDK recording it lands within a median 13-15 % of the actual
 *    level-off distance, as close as the per-report value, but moves ~0.4 NM per report instead of ~1.4 NM.
 *  - The measured rate is used even when a controller assigned one: the arc shows what the aircraft is doing.
 *  - The level is compared like every displayed level: pressure altitude at/above the transition altitude (true
 *    altitude when it is unknown), true altitude below it.
 *  - Along the drawn route when the aircraft is flying it (see `routePathAhead`), straight ahead on its heading
 *    otherwise, and straight on beyond the end of the route.
 */
import type { AircraftState } from "./core-types"
import { destination, LEADER_MIN_SPEED_KT, nmPerPixel, type FC, type LngLatTuple } from "./geo"

/** Slower than this (ft/min) towards the level is not a climb or descent to it: no arc. */
export const LEVEL_OFF_MIN_RATE_FPM = 500
/** Within this many feet of the cleared level the aircraft is levelling off: no arc. */
export const LEVEL_OFF_CAPTURE_FT = 200
/** Further out than this the estimate is mostly guesswork (median error > 7 NM past 7 min): no arc. */
export const LEVEL_OFF_MAX_SECONDS = 15 * 60
/** Radius of the bow on screen, pixels; it spans LEVEL_OFF_ARC_HALF_ANGLE_DEG either side of the path. */
export const LEVEL_OFF_ARC_RADIUS_PX = 16
export const LEVEL_OFF_ARC_HALF_ANGLE_DEG = 60
const ARC_STEPS = 12

export interface LevelOffPrediction {
  /** Cleared level, feet. */
  level: number
  /** Feet to go, + = climbing to it. */
  toGo: number
  /** Vertical speed used, ft/min. */
  rate: number
  /** Seconds and NM to the level at the present rates. */
  seconds: number
  distanceNm: number
}

/** Where the aircraft reaches its cleared level at its present rates; null when it is not climbing or descending to one. */
export function predictLevelOff(s: AircraftState, transitionAltitude: number): LevelOffPrediction | null {
  const level = s.control?.clearedLevel
  const rate = s.smoothedVerticalSpeed
  if (level === undefined || !Number.isFinite(level) || rate === undefined || !Number.isFinite(rate)) return null
  if (!Number.isFinite(s.speed) || s.speed < LEADER_MIN_SPEED_KT) return null
  const pressure = s.pressureAltitude !== undefined && Number.isFinite(s.pressureAltitude) ? s.pressureAltitude : undefined
  const reference = level >= transitionAltitude ? (pressure ?? s.altitude) : s.altitude
  if (!Number.isFinite(reference)) return null
  const toGo = level - reference
  if (Math.abs(toGo) < LEVEL_OFF_CAPTURE_FT) return null
  if (Math.sign(rate) !== Math.sign(toGo) || Math.abs(rate) < LEVEL_OFF_MIN_RATE_FPM) return null
  const seconds = (Math.abs(toGo) / Math.abs(rate)) * 60
  if (seconds > LEVEL_OFF_MAX_SECONDS) return null
  return { level, toGo, rate, seconds, distanceNm: (s.speed * seconds) / 3600 }
}

const RAD = Math.PI / 180
const EARTH_RADIUS_NM = 3440.065

function distanceNm([lon1, lat1]: LngLatTuple, [lon2, lat2]: LngLatTuple): number {
  const a = Math.sin(((lat2 - lat1) * RAD) / 2) ** 2 + Math.cos(lat1 * RAD) * Math.cos(lat2 * RAD) * Math.sin(((lon2 - lon1) * RAD) / 2) ** 2
  return 2 * EARTH_RADIUS_NM * Math.asin(Math.min(1, Math.sqrt(a)))
}

function bearingDeg([lon1, lat1]: LngLatTuple, [lon2, lat2]: LngLatTuple): number {
  const y = Math.sin((lon2 - lon1) * RAD) * Math.cos(lat2 * RAD)
  const x = Math.cos(lat1 * RAD) * Math.sin(lat2 * RAD) - Math.sin(lat1 * RAD) * Math.cos(lat2 * RAD) * Math.cos((lon2 - lon1) * RAD)
  return ((Math.atan2(y, x) / RAD) % 360 + 360) % 360
}

/**
 * The point `distNm` along `path` (which starts at the aircraft) and the direction of travel there. Past the end of
 * the path it carries straight on along the last leg; without a usable path it goes straight along `heading`.
 */
export function pointAlong(
  path: readonly LngLatTuple[] | null | undefined,
  start: { lon: number; lat: number; heading: number },
  distNm: number,
): { point: LngLatTuple; bearing: number } {
  let from: LngLatTuple = [start.lon, start.lat]
  let course = start.heading
  let left = distNm
  for (let k = 1; path && k < path.length; k++) {
    const to = path[k]
    const len = distanceNm(from, to)
    if (len < 1e-6) continue
    course = bearingDeg(from, to)
    if (left <= len) return { point: destination(from[0], from[1], course, left), bearing: course }
    left -= len
    // Direction of travel on arrival at `to`, to carry on along if the path ends here.
    course = (bearingDeg(to, from) + 180) % 360
    from = to
  }
  return { point: left > 0 ? destination(from[0], from[1], course, left) : from, bearing: course }
}

export interface LevelOffArcFeature {
  type: "Feature"
  properties: { id: string; climb: 0 | 1 }
  geometry: { type: "LineString"; coordinates: LngLatTuple[] }
}

const EMPTY: FC<LevelOffArcFeature> = { type: "FeatureCollection", features: [] }

/**
 * The level-off bow for one aircraft: a short arc through the predicted point, square to the path and curving back
 * towards the aircraft, LEVEL_OFF_ARC_RADIUS_PX on screen at `zoom`. Empty when there is no prediction.
 */
export function buildLevelOffArc(
  s: AircraftState | null | undefined,
  opts: { transitionAltitude: number; zoom: number; path?: readonly LngLatTuple[] | null },
): FC<LevelOffArcFeature> {
  if (!s || !Number.isFinite(s.lat) || !Number.isFinite(s.lon) || !Number.isFinite(opts.zoom)) return EMPTY
  const prediction = predictLevelOff(s, opts.transitionAltitude)
  if (!prediction) return EMPTY
  const heading = Number.isFinite(s.heading) ? s.heading : 0
  const { point, bearing } = pointAlong(opts.path, { lon: s.lon, lat: s.lat, heading }, prediction.distanceNm)
  const r = LEVEL_OFF_ARC_RADIUS_PX * nmPerPixel(opts.zoom, point[1])
  const [cLon, cLat] = destination(point[0], point[1], bearing + 180, r)
  const coordinates: LngLatTuple[] = []
  for (let k = 0; k <= ARC_STEPS; k++) {
    const a = -LEVEL_OFF_ARC_HALF_ANGLE_DEG + (2 * LEVEL_OFF_ARC_HALF_ANGLE_DEG * k) / ARC_STEPS
    coordinates.push(destination(cLon, cLat, bearing + a, r))
  }
  return {
    type: "FeatureCollection",
    features: [{ type: "Feature", properties: { id: s.trackId, climb: prediction.toGo > 0 ? 1 : 0 }, geometry: { type: "LineString", coordinates } }],
  }
}
