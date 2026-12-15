import type { SepAircraft } from './types'

export const LAT0 = 55
export const LON0 = 10

/** Position `northNm`/`eastNm` from the origin. */
export function at(northNm: number, eastNm: number): { lat: number; lon: number } {
  return { lat: LAT0 + northNm / 60, lon: LON0 + eastNm / (60 * Math.cos((LAT0 * Math.PI) / 180)) }
}

export function ac(id: string, over: Partial<SepAircraft> & { north?: number; east?: number; level?: number } = {}): SepAircraft {
  const { north = 0, east = 0, level = 10000, ...rest } = over
  const base: SepAircraft = {
    trackId: id,
    callsign: id,
    ...at(north, east),
    altitude: level,
    pressureAltitude: level,
    speed: 250,
    heading: 90,
    wake: 'M',
    rvsm: true,
    airborne: true,
  }
  return { ...base, ...rest }
}
