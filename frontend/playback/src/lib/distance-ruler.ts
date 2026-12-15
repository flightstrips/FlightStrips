import type * as GeoJSON from "geojson"
import type { AircraftState } from "@/lib/core-types"
import { distanceNm } from "@/separation/rules"

export interface RulerPoint {
  lat: number
  lon: number
  name?: string
}

type Endpoint = RulerPoint | { trackId: string }
export interface DistanceRuler {
  start?: Endpoint
  end?: Endpoint
}

export function addEndpoint(ruler: DistanceRuler, endpoint: Endpoint): DistanceRuler {
  return ruler.start ? { start: ruler.start, end: endpoint } : { start: endpoint }
}

export function resolveEndpoint(endpoint: Endpoint | undefined, states: readonly AircraftState[]): RulerPoint | undefined {
  if (!endpoint || !("trackId" in endpoint)) return endpoint
  const aircraft = states.find((state) => state.trackId === endpoint.trackId)
  if (aircraft) return { lat: aircraft.lat, lon: aircraft.lon, name: aircraft.callsign }
}

export function rulerDistance(start: RulerPoint, end: RulerPoint) {
  return `${distanceNm(start.lat, start.lon, end.lat, end.lon).toFixed(1)} NM`
}

export function rulerGeometry(ruler: DistanceRuler, states: readonly AircraftState[]): GeoJSON.FeatureCollection {
  const start = resolveEndpoint(ruler.start, states)
  const end = resolveEndpoint(ruler.end, states)
  const features: GeoJSON.Feature[] = []
  for (const point of [start, end]) {
    if (!point) continue
    features.push({ type: "Feature", properties: {}, geometry: { type: "Point", coordinates: [point.lon, point.lat] } })
  }
  if (start && end) {
    const lon = start.lon + ((end.lon - start.lon + 540) % 360 - 180)
    features.push({
      type: "Feature", properties: { label: rulerDistance(start, end) },
      geometry: { type: "LineString", coordinates: [[start.lon, start.lat], [lon, end.lat]] },
    })
  }
  return { type: "FeatureCollection", features }
}
