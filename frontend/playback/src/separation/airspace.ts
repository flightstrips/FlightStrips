import type { ControllerPresence, Session } from '../core/types.ts'
import type { AirspaceVolume, SectorAirspace } from '../sector/types.ts'
import { distanceNm } from './rules.ts'
import type { SepAircraft } from './types.ts'

type TimeRange = Pick<ControllerPresence, 'from' | 'to'>

export interface ScopedAirspaceVolume extends AirspaceVolume {
  blocked?: readonly TimeRange[]
}

export type AirspaceFilter = (aircraft: SepAircraft, time: number) => boolean

function uniquePosition(ids: readonly string[]): string | undefined {
  const distinct = new Set(ids)
  return distinct.size === 1 ? ids[0] : undefined
}

function positionFor(airspace: SectorAirspace, { callsign, frequencyKHz }: ControllerPresence): string | undefined {
  const exact = airspace.stations?.filter((s) => s.callsign === callsign) ?? []
  const byCallAndFrequency = uniquePosition(exact.filter((s) => s.frequencyKHz === frequencyKHz).map((s) => s.positionId))
  if (byCallAndFrequency) return byCallAndFrequency
  const byPattern = airspace.stations?.filter((s) => s.frequencyKHz === frequencyKHz &&
    s.patterns.some(({ prefix, suffix }) => callsign.startsWith(prefix + '_') && callsign.endsWith('_' + suffix)))
  if (byPattern?.length) return uniquePosition(byPattern.map((s) => s.positionId))
  return uniquePosition(exact.map((s) => s.positionId)) ??
    uniquePosition(airspace.positions.filter((p) => p.label.toUpperCase() === callsign).map((p) => p.id))
}

/** A default scope is safe only when one recorded login worked one unambiguous position throughout. */
export function recordedPositionFor(
  airspace: SectorAirspace | undefined,
  session: Pick<Session, 'recorderCallsigns' | 'controllerPresence'> | null,
): string | undefined {
  if (!airspace || session?.recorderCallsigns?.length !== 1) return
  const callsign = session.recorderCallsigns[0]
  const working = session.controllerPresence?.filter((p) => p.callsign === callsign && p.to > p.from)
  if (!working?.length) return
  let position: string | undefined
  for (const { frequencyKHz } of working) {
    const stations = airspace.stations?.filter((s) => s.frequencyKHz === frequencyKHz &&
      (s.callsign === callsign || s.patterns.some(({ prefix, suffix }) =>
        callsign.startsWith(prefix + '_') && callsign.endsWith('_' + suffix)))) ?? []
    const match = uniquePosition(stations.map((s) => s.positionId))
    if (!match || (position && position !== match)) return
    position = match
  }
  if (!position) return
  return airspace.positions.some((p) => p.id === position) && airspace.volumes.some((v) => v.owners.includes(position))
    ? position : undefined
}

/** When several positions can own a volume, a staffed owner earlier in the ESE list takes precedence. */
export function scopeAirspace(
  airspace: SectorAirspace,
  positionId: string,
  presence: readonly ControllerPresence[] | undefined,
): ScopedAirspaceVolume[] {
  const staffing = new Map<string, TimeRange[]>()
  for (const interval of presence ?? []) {
    const owner = positionFor(airspace, interval)
    if (!owner || owner === positionId) continue
    const periods = staffing.get(owner) ?? []
    periods.push({ from: interval.from, to: interval.to })
    staffing.set(owner, periods)
  }
  const scoped: ScopedAirspaceVolume[] = []
  for (const volume of airspace.volumes) {
    const priority = volume.owners.indexOf(positionId)
    if (priority < 0) continue
    const blocked = volume.owners.slice(0, priority).flatMap((owner) => staffing.get(owner) ?? [])
    scoped.push(blocked.length ? { ...volume, blocked } : volume)
  }
  return scoped
}

const nearLongitude = (lon: number, ref: number) => lon + 360 * Math.round((ref - lon) / 360)
const EDGE_EPSILON = 1e-9

function polygonContains(vertices: [number, number][]): (lat: number, lon: number) => boolean {
  const ref = vertices[0][0]
  let west = Infinity, east = -Infinity, south = Infinity, north = -Infinity
  const points = vertices.map(([lon, lat]) => {
    const x = nearLongitude(lon, ref)
    west = Math.min(west, x)
    east = Math.max(east, x)
    south = Math.min(south, lat)
    north = Math.max(north, lat)
    return [x, lat] as const
  })
  return (lat, lon) => {
    const x = nearLongitude(lon, ref)
    if (x < west - EDGE_EPSILON || x > east + EDGE_EPSILON || lat < south - EDGE_EPSILON || lat > north + EDGE_EPSILON) return false
    let inside = false
    for (let i = 0, j = points.length - 1; i < points.length; j = i++) {
      const [x1, y1] = points[j]
      const [x2, y2] = points[i]
      const cross = (x - x1) * (y2 - y1) - (lat - y1) * (x2 - x1)
      if (Math.abs(cross) <= EDGE_EPSILON &&
        x >= Math.min(x1, x2) - EDGE_EPSILON && x <= Math.max(x1, x2) + EDGE_EPSILON &&
        lat >= Math.min(y1, y2) - EDGE_EPSILON && lat <= Math.max(y1, y2) + EDGE_EPSILON) return true
      if ((y1 > lat) !== (y2 > lat) && x < x1 + ((x2 - x1) * (lat - y1)) / (y2 - y1)) inside = !inside
    }
    return inside
  }
}

/** Matches an aircraft within the lateral and vertical limits of any supplied volume. */
export function createAirspaceFilter(volumes: readonly ScopedAirspaceVolume[] | undefined): AirspaceFilter | undefined {
  if (!volumes?.length) return undefined
  const checks = volumes.map(({ boundary, floorFt, ceilingFt, blocked }) => {
    const contains = boundary.kind === 'polygon'
      ? polygonContains(boundary.vertices)
      : (lat: number, lon: number) => distanceNm(lat, lon, boundary.lat, boundary.lon) <= boundary.radiusNm
    return { floorFt, ceilingFt, contains, blocked }
  })
  return (a, time) => {
    const altitude = a.pressureAltitude ?? a.altitude
    return checks.some((v) => altitude >= v.floorFt && altitude <= v.ceilingFt &&
      !v.blocked?.some(({ from, to }) => from <= time && time < to) && v.contains(a.lat, a.lon))
  }
}
