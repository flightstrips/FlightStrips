import { describe, expect, it } from 'vitest'
import { createAirborneClassifier, estimateTrackGroundElevation, isAirborneAt } from './airborne'
import type { AircraftTrack, TrackPoint } from '../core/types'

function pt(time: number, altitude: number, speed: number): TrackPoint {
  return { time, lat: 55, lon: 10, altitude, speed, heading: 90, source: 'standard' }
}
function track(id: string, points: TrackPoint[]): AircraftTrack {
  return { id, callsign: id, points }
}

// departure from a 300 ft airport: taxi, roll, climb, cruise
const dep = track('D', [pt(0, 300, 5), pt(60, 301, 20), pt(100, 300, 120), pt(110, 500, 150), pt(120, 800, 160), pt(200, 5000, 250)])
// starts in the air
const enr = track('E', [pt(0, 35000, 450), pt(300, 35000, 450)])

describe('airborne', () => {
  it('fallback: speed > 50 and > 300 ft above the track ground elevation', () => {
    expect(estimateTrackGroundElevation(dep)).toBe(300)
    const f = createAirborneClassifier()
    expect(f(dep, 30)).toBe(false) // taxi
    expect(f(dep, 100)).toBe(false) // rolling, still on the ground
    expect(f(dep, 110)).toBe(false) // 200 ft agl
    expect(f(dep, 120)).toBe(true) // 500 ft agl
    expect(f(dep, 150)).toBe(true)
    expect(f(dep, -5)).toBe(false) // before the first report
  })
  it('tracks first seen moving are assumed to start at 0 ft', () => {
    expect(estimateTrackGroundElevation(enr)).toBe(0)
    expect(isAirborneAt(enr, 10)).toBe(true)
  })
  it('explicit ground elevation lookup wins', () => {
    const f = createAirborneClassifier({ groundElevation: () => 4800 })
    expect(f(dep, 200)).toBe(false) // 5000 - 4800 = 200
  })
  it('detected movements: takeoff before time and no landing before time', () => {
    const f = createAirborneClassifier({ movements: new Map([['D', { takeoff: 105, landing: 190 }]]) })
    expect(f(dep, 104)).toBe(false) // fallback: on the ground
    expect(f(dep, 105)).toBe(true) // before the speed/height rule would say so
    expect(f(dep, 110)).toBe(true)
    expect(f(dep, 189)).toBe(true)
    expect(f(dep, 190)).toBe(false) // landed, even though the fallback would say airborne
    expect(f(dep, 200)).toBe(false)
    const g = createAirborneClassifier({ movements: { D: { takeoff: 105 } } })
    expect(g(dep, 1000)).toBe(true)
  })
  it('detected movements need a sanity check: stopped on the ground after an undetected landing is not airborne', () => {
    const apron = track('P', [pt(0, 300, 120), pt(60, 1000, 150), pt(100, 300, 0), pt(200, 300, 0)])
    const f = createAirborneClassifier({ movements: { P: { takeoff: 10 } } })
    expect(f(apron, 60)).toBe(true) // fast
    expect(f(apron, 150)).toBe(false) // 0 kt, 0 ft AGL, no landing detected
    const high = track('H', [pt(0, 300, 20), pt(60, 2000, 30)])
    expect(createAirborneClassifier({ movements: { H: { takeoff: 10 } } })(high, 60)).toBe(true) // slow but high
  })
})
