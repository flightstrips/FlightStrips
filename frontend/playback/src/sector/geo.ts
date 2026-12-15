/** Small geodesy helpers shared by the sector modules (pure, Node-runnable). */
export const EARTH_RADIUS_M = 6371008.8
const RAD = Math.PI / 180

/** Parses "N056.18.00.061" / "W010.05.30.5" (D.M.S[.fraction]) to signed decimal degrees, or NaN. */
export function parseCoord(token: string): number {
  const m = /^([NSEW])(\d{1,3})\.(\d{1,2})\.(\d{1,2}(?:\.\d+)?)$/i.exec(token)
  if (!m) return NaN
  const deg = Number(m[2]) + Number(m[3]) / 60 + Number(m[4]) / 3600
  const hemi = m[1].toUpperCase()
  return hemi === 'S' || hemi === 'W' ? -deg : deg
}

export function isLatToken(token: string): boolean {
  return /^[NS]\d{1,3}\.\d{1,2}\.\d{1,2}(?:\.\d+)?$/i.test(token)
}

export function isLonToken(token: string): boolean {
  return /^[EW]\d{1,3}\.\d{1,2}\.\d{1,2}(?:\.\d+)?$/i.test(token)
}

/** Equirectangular distance in metres (fine for < 100 km). */
export function distanceM(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dy = (lat2 - lat1) * RAD * EARTH_RADIUS_M
  const dx = (lon2 - lon1) * RAD * EARTH_RADIUS_M * Math.cos(((lat1 + lat2) / 2) * RAD)
  return Math.hypot(dx, dy)
}

/** Local east/north metres of (lat,lon) relative to an origin. */
export function toLocal(lat0: number, lon0: number, lat: number, lon: number): [number, number] {
  return [(lon - lon0) * RAD * EARTH_RADIUS_M * Math.cos(lat0 * RAD), (lat - lat0) * RAD * EARTH_RADIUS_M]
}

/** Runway designator number (heading/10) for "22R" -> 22. NaN if none. */
export function runwayNumber(designator: string): number {
  const m = /^(\d{1,2})/.exec(designator)
  return m ? Number(m[1]) : NaN
}
