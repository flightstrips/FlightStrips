/**
 * Small hand-written synthetic sector and flight generators for tests. The airport "EKXX", its fixes and
 * procedures are invented; nothing here comes from real (licensed) sector data.
 */
import type { AircraftTrack, FlightPlan, FlightPlanRevision, Session, TrackPoint } from '../core/types'
import { parseSectorFiles } from './parser'
import type { SectorPackage } from './types'

export const SCT = [
  '; synthetic test sector',
  '[INFO]',
  'Test Sector 2611/1-1 EKXX',
  'ZZZZ',
  '[VOR]',
  'VVV  112.000 N055.10.00.000 E010.20.00.000',
  '[NDB]',
  'NNN  320.000 S033.30.00.000 W070.30.00.000',
  '[FIXES]',
  'RUBAT N055.05.00.000 E010.10.00.000',
  'TOBIS N055.08.00.000 E010.15.00.000',
  'LANGO N055.12.00.000 E010.30.00.000',
  'ODDON N055.20.00.000 E010.40.00.000',
  'KEKUS N054.50.00.000 E010.30.00.000',
  'ERNOV N055.30.00.000 E009.30.00.000',
  'CH647 N055.20.00.000 E009.40.00.000',
  'CH2LF N055.05.00.000 E009.50.00.000',
  'SALLO N054.40.00.000 E009.30.00.000',
  'LANGO N010.00.00.000 E020.00.00.000', // same name far away (collision)
  '[AIRPORT]',
  'EKXX 000.000 N055.00.00.000 E010.01.30.000 D',
  '[RUNWAY]',
  '09L 27R 090 270 N055.00.00.000 E010.00.00.000 N055.00.00.000 E010.03.00.000 EKXX',
  '09R 27L 090 270 N054.59.38.000 E010.00.00.000 N054.59.38.000 E010.03.00.000 EKXX',
  '[SID]',
  'EKXX SID 09L LANGO2C                    N055.00.00.000 E010.03.00.000 N055.01.00.000 E010.05.00.000 COLOR_SID',
  '                                        N055.01.00.000 E010.05.00.000 N055.02.00.000 E010.07.00.000 COLOR_SID',
  '                                        TOBIS LANGO COLOR_SID',
  'HOLDING                                  N055.00.00.000 E010.00.00.000 N055.00.00.000 E010.00.10.000 COLOR_SID',
  '[STAR]',
  'EKXX STAR 09L ERNOV4C                   N055.30.00.000 E009.30.00.000 N055.20.00.000 E009.40.00.000 COLOR_STAR',
  '[ARTCC]',
  'IGNORED N055.00.00.000 E010.00.00.000 N055.00.00.000 E010.00.10.000',
  '',
].join('\r\n')

export const ESE = [
  '[POSITIONS]',
  'SomePos:ignored:123',
  '[SIDSSTARS]',
  '; comment line',
  'SID:EKXX:09L:LANGO2C:RUBAT TOBIS LANGO',
  'SID:EKXX:27R:LANGO2D:RUBAT LANGO',
  'SID:EKXX:09L:ODON1C:TOBIS ODDON',
  'SID:EKXX:27R:KEKUS1A:KEKUS',
  'SID:EKXX:09L:KEKUS1B:TOBIS KEKUS',
  'SID:EKXX:09L:KEKUS1D:RUBAT KEKUS',
  'STAR:EKXX:09L:ERNOV4C:ERNOV CH647 CH2LF',
  'STAR:EKXX:09L:CH647V1:CH647 CH2LF',
  'STAR:EKXX:27R:SALLO1A:SALLO CH2LF',
  'STAR:EKXX:09L:SALO1C:SALLO CH2LF',
  'STAR:EKXX:09L:BADFIX1A:ERNOV NOFIX',
  'SID:BROKEN',
  '[AIRSPACE]',
  'SID:IGNORED:1:X:Y',
  '',
].join('\r\n')

export const RWY = ['ACTIVE_AIRPORT:EKXX:1', 'ACTIVE_AIRPORT:EKXX:0', 'ACTIVE_RUNWAY:EKXX:09L:1', 'ACTIVE_RUNWAY:EKXX:09R:0', ''].join('\r\n')

export function makeSector(withRwy = true): SectorPackage {
  const files = [
    { name: 'test.sct', text: SCT },
    { name: 'test.ese', text: ESE },
    ...(withRwy ? [{ name: 'test.rwy', text: RWY }] : []),
  ]
  return parseSectorFiles(files, { now: 1 })
}

// ---------------------------------------------------------------------------------------------
// flight generators (metres along a runway frame -> lat/lon)
// ---------------------------------------------------------------------------------------------

const M_PER_DEG_LAT = 111194.9
const KT = 1.943844

export interface RunwayFrame {
  lat: number
  lon: number
  /** Direction of travel, degrees true (090 or 270). */
  heading: number
}

function at(f: RunwayFrame, alongM: number): { lat: number; lon: number } {
  const h = (f.heading * Math.PI) / 180
  const dEast = Math.sin(h) * alongM
  const dNorth = Math.cos(h) * alongM
  return { lat: f.lat + dNorth / M_PER_DEG_LAT, lon: f.lon + dEast / (M_PER_DEG_LAT * Math.cos((f.lat * Math.PI) / 180)) }
}

export const ELEV_FT = 100

function pt(time: number, f: RunwayFrame, along: number, altFt: number, speedMs: number): TrackPoint {
  const { lat, lon } = at(f, along)
  return { time, lat, lon, altitude: altFt, speed: speedMs * KT, heading: f.heading, source: 'standard' }
}

/** Takeoff: 30 s parked at the hold line (300 m before the threshold), roll, rotate, climb. `t0` = roll start. */
export function takeoffPoints(f: RunwayFrame, t0: number): TrackPoint[] {
  const pts: TrackPoint[] = []
  for (let i = 0; i < 6; i++) pts.push(pt(t0 - 30 + i * 5, f, -300, ELEV_FT, 0))
  const a = 2
  let t = 0
  for (; ; t += 5) {
    const v = a * t
    if (v >= 75) break
    pts.push(pt(t0 + t, f, -300 + 0.5 * a * t * t, ELEV_FT, v))
  }
  const alongLift = -300 + 0.5 * a * t * t
  for (let k = 0; k < 12; k++) pts.push(pt(t0 + t + k * 5, f, alongLift + 77 * k * 5, ELEV_FT + k * 5 * 15, 77))
  return pts
}

/** Landing: 3 degree approach, touchdown 300 m after the threshold at `tTouch`, then decelerate. */
export function landingPoints(f: RunwayFrame, tTouch: number): TrackPoint[] {
  const pts: TrackPoint[] = []
  const v = 70
  for (let k = 12; k >= 1; k--) {
    const along = 300 - v * k * 5
    const height = ((300 - along) * Math.tan((3 * Math.PI) / 180)) / 0.3048
    pts.push(pt(tTouch - k * 5, f, along, ELEV_FT + height, v))
  }
  let along = 300
  let speed = v
  for (let k = 0; speed > 12; k++) {
    pts.push(pt(tTouch + k * 5, f, along, ELEV_FT, speed))
    along += speed * 5 - 0.5 * 2.5 * 25
    speed -= 2.5 * 5
  }
  return pts
}

export function makeTrack(id: string, callsign: string, points: TrackPoint[], plans?: FlightPlanRevision[] | FlightPlan): AircraftTrack {
  const t: AircraftTrack = { id, callsign, points }
  if (Array.isArray(plans)) {
    t.flightPlans = plans
    t.flightPlan = plans[plans.length - 1]
  } else if (plans) {
    t.flightPlan = plans
    t.flightPlans = [{ ...plans, time: points[0]?.time ?? 0, message: 'FP' }]
  }
  return t
}

export function plainPoints(start: number, n = 3): TrackPoint[] {
  return Array.from({ length: n }, (_, i) => ({
    time: start + i * 10,
    lat: 56 + i * 0.01,
    lon: 11,
    altitude: 12000,
    speed: 250,
    heading: 0,
    source: 'standard' as const,
  }))
}

export function makeSession(tracks: AircraftTrack[]): Session {
  return {
    id: 's1',
    name: 'synthetic',
    importedAt: 0,
    startTime: Math.min(...tracks.map((t) => t.points[0]?.time ?? 0)),
    endTime: Math.max(...tracks.map((t) => t.points[t.points.length - 1]?.time ?? 0)),
    aircraftCount: tracks.length,
    reportCount: tracks.reduce((n, t) => n + t.points.length, 0),
    tracks,
    diagnostics: { totalMessages: 0, positionReports: 0, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
  }
}

/** Runway frames for the synthetic airport (direction of travel on the surface). */
export const RWY_09L: RunwayFrame = { lat: 55.0, lon: 10.0, heading: 90 }
export const RWY_09R: RunwayFrame = { lat: 54 + 59 / 60 + 38 / 3600, lon: 10.0, heading: 90 }
export const RWY_27R: RunwayFrame = { lat: 55.0, lon: 10.05, heading: 270 }
