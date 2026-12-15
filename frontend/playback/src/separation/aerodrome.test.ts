import { describe, expect, it } from 'vitest'
import type { AircraftTrack } from '../core/types'
import {
  buildContextData,
  createAerodromeFilter,
  createClassifier,
  createGroundElevation,
  estimateAirportElevations,
  extendAerodromeRefs,
  withAerodromeExclusion,
} from './aerodrome.ts'
import { scanSession } from './scan.ts'
import { LAT0, LON0, ac, at } from './testUtil.ts'

const ELEV = 100
const refs = { A: [{ icao: 'EKXX', lat: LAT0, lon: LON0, elevation: ELEV }], B: [{ icao: 'EKXX', lat: LAT0, lon: LON0, elevation: ELEV }] }
const on = { enabled: true, aglFt: 2000, radiusNm: 8 }

describe('aerodrome filter', () => {
  const f = createAerodromeFilter(refs, on)
  it('excludes below AGL and within the radius of the aircraft aerodrome', () => {
    expect(f(ac('A', { level: 1500, north: 3 }))).toBe(true)
  })
  it('keeps aircraft at/above the AGL limit (elevation-relative) or outside the radius or without a known aerodrome', () => {
    expect(f(ac('A', { level: ELEV + 2000, north: 3 }))).toBe(false)
    expect(f(ac('A', { level: ELEV + 1999, north: 3 }))).toBe(true)
    expect(f(ac('A', { level: 1500, north: 9 }))).toBe(false)
    expect(f(ac('Z', { level: 1500, north: 3 }))).toBe(false)
  })
  it('is inert when disabled and honours adjusted values', () => {
    expect(createAerodromeFilter(refs, { ...on, enabled: false })(ac('A', { level: 500 }))).toBe(false)
    expect(createAerodromeFilter(refs, { ...on, aglFt: 1000 })(ac('A', { level: 1500, north: 3 }))).toBe(false)
    expect(createAerodromeFilter(refs, { ...on, radiusNm: 2 })(ac('A', { level: 500, north: 3 }))).toBe(false)
  })
})

describe('scan with exclusion', () => {
  const states = (list: ReturnType<typeof ac>[]) => (t: number) => (t >= 0 ? list.map((a) => ({ ...a })) : [])
  // Two aircraft 1 NM apart, 200 ft apart vertically, both at ~FL0-FL20 near the aerodrome.
  const pair = [ac('A', { level: 1500, north: 0, east: 0 }), ac('B', { level: 1700, north: 1, east: 0 })]
  const run = (isExcluded: (a: ReturnType<typeof ac>) => boolean, list = pair) =>
    scanSession({ startTime: 0, endTime: 20 }, { statesAt: withAerodromeExclusion(states(list), isExcluded), stepSeconds: 5, yieldEveryMs: 0 })

  it('reports the event without the exclusion', async () => {
    expect((await run(() => false)).events).toHaveLength(1)
  })
  it('keeps the pair when only one aircraft is aerodrome traffic (arrival in-trail loss)', async () => {
    const f = createAerodromeFilter({ A: refs.A }, on) // only A has an aerodrome here
    expect((await run(f)).events).toHaveLength(1)
  })
  it('drops the pair when both aircraft are aerodrome traffic', async () => {
    expect((await run(createAerodromeFilter(refs, on))).events).toHaveLength(0)
  })
  it('hysteresis: stays excluded until 100 ft / 0.5 NM beyond the limits', () => {
    const f = createAerodromeFilter(refs, on)
    const at2050 = ac('A', { level: ELEV + 2050, north: 3 })
    expect(f(at2050)).toBe(false)
    expect(f(at2050, true)).toBe(true)
    expect(f(ac('A', { level: ELEV + 2100, north: 3 }), true)).toBe(false)
    expect(f(ac('A', { level: 500, north: 8.4 }))).toBe(false)
    expect(f(ac('A', { level: 500, north: 8.4 }), true)).toBe(true)
    expect(f(ac('A', { level: 500, north: 8.6 }), true)).toBe(false)
  })
  it('hovering at the threshold does not flicker (withAerodromeExclusion keeps state)', () => {
    const f = createAerodromeFilter(refs, on)
    const levels = [1500, 2150, 2050, 2150, 2050, 2250]
    const w = withAerodromeExclusion((t) => [ac('A', { level: levels[t / 5], north: 3 })], f)
    // 2150 agl-ish: ELEV 100 => agl 2050 (excluded only via hysteresis after a below-limit sample)
    const flags = levels.map((_, i) => !!w(i * 5)[0].aerodromeTraffic)
    expect(flags).toEqual([true, true, true, true, true, false])
  })
  it('keeps pairs of which neither is aerodrome traffic', async () => {
    const high = [ac('A', { level: 9000, north: 0 }), ac('B', { level: 9200, north: 1 })]
    expect((await run(createAerodromeFilter(refs, on), high)).events).toHaveLength(1)
  })
})

function track(id: string, plan: { departure?: string; destination?: string }, points: [number, number, number][]): AircraftTrack {
  return {
    id,
    callsign: id,
    flightPlan: plan,
    points: points.map(([time, altitude, speed]) => ({ time, altitude, speed, lat: LAT0, lon: LON0, heading: 90, source: 'standard' as const })),
  }
}

describe('aerodrome elevation + context', () => {
  const dep = track('D1', { departure: 'EKXX' }, [
    [0, 80, 0],
    [60, 85, 10],
    [200, 3000, 200],
  ])
  const arr = track('A1', { destination: 'EKXX' }, [
    [0, 4000, 200],
    [500, 90, 20],
    [560, 85, 0],
  ])
  it('estimates elevation from where tracks start / end on the ground (median), sector value wins', () => {
    expect(estimateAirportElevations([dep, arr]).get('EKXX')).toBe(85)
    expect(estimateAirportElevations([dep, arr], new Map([['EKXX', 12]])).get('EKXX')).toBe(12)
  })
  it('builds movement + aerodrome data and uses the nearest aerodrome as ground elevation', () => {
    const data = buildContextData([dep, arr], {
      movements: new Map([['D1', { takeoff: { time: 50 } }]]),
      airports: (icao) => (icao === 'EKXX' ? { lat: LAT0, lon: LON0 } : undefined),
    })
    expect(data.movements).toEqual({ D1: { takeoff: 50 } })
    expect(Object.keys(data.refs).sort()).toEqual(['A1', 'D1'])
    expect(data.refs.D1[0]).toMatchObject({ icao: 'EKXX', elevation: 85 })
    const g = createGroundElevation(data.ground)
    expect(g(LAT0, LON0)).toBe(85)
    expect(g(LAT0 + 1, LON0)).toBeUndefined()
    // The classifier uses it: 150 ft over the field at 200 kt is not airborne, 600 ft is.
    const isAirborne = createClassifier(data)
    const fast = track('X', {}, [[0, 85 + 150, 200]])
    expect(isAirborne(fast, 0)).toBe(false)
    expect(isAirborne(track('Y', {}, [[0, 85 + 600, 200]]), 0)).toBe(true)
  })
  it('gives aircraft added to a live session the aerodromes the context already knows', () => {
    const data = buildContextData([dep], { airports: (icao) => (icao === 'EKXX' ? { lat: LAT0, lon: LON0 } : undefined) })
    expect(extendAerodromeRefs(data.refs, [dep])).toBe(data.refs)
    const later = track('N1', { destination: 'EKXX' }, [[0, 1000, 150]])
    const unknown = track('N2', { destination: 'ESSA' }, [[0, 1000, 150]])
    const refs = extendAerodromeRefs(data.refs, [dep, later, unknown])
    expect(refs.N1).toEqual(data.refs.D1)
    expect(refs.N2).toBeUndefined()
    expect(data.refs.N1).toBeUndefined()
    // Both are aerodrome traffic now, so the live check ignores the pair.
    const excluded = createAerodromeFilter(refs, { enabled: true, aglFt: 2000, radiusNm: 8 })
    expect(excluded({ trackId: 'N1', lat: LAT0, lon: LON0, altitude: 600 })).toBe(true)
  })
  it('skips aerodromes without a position', () => {
    const data = buildContextData([dep], { airports: () => undefined })
    expect(data.refs).toEqual({})
    void at
    void LON0
  })
})
