import { describe, expect, it } from 'vitest'
import { detectMovements, detectRunwayUse, periodsFromMovements, runwayAt, runwaysAt } from './runways'
import type { RunwayMovement } from './runways'
import {
  RWY_09L,
  RWY_09R,
  RWY_27R,
  landingPoints,
  makeSector,
  makeSession,
  makeTrack,
  takeoffPoints,
  plainPoints,
} from './testFixtures'
import type { RunwayUsePeriod } from './types'

const sector = makeSector()

describe('movement detection on synthetic tracks', () => {
  it('detects takeoffs and landings, on the right runway end and direction', () => {
    const session = makeSession([
      makeTrack('dep1', 'DEP1', takeoffPoints(RWY_09L, 1000)),
      makeTrack('arr1', 'ARR1', landingPoints(RWY_09R, 1200)),
      makeTrack('dep2', 'DEP2', takeoffPoints(RWY_27R, 5000)),
      makeTrack('over', 'OVR', plainPoints(100)),
    ])
    const det = detectMovements(session, sector)
    const by = (id: string) => det.byTrack.get(id)
    expect(by('dep1')?.takeoff).toMatchObject({ airport: 'EKXX', runway: '09L', departure: true })
    expect(by('dep2')?.takeoff).toMatchObject({ runway: '27R', departure: true })
    expect(by('arr1')?.landing).toMatchObject({ runway: '09R', departure: false })
    expect(by('over')).toBeUndefined()
    // lift-off ~ 38 s after roll start; touchdown ~ at the given time
    expect(by('dep1')!.takeoff!.time).toBeGreaterThan(1020)
    expect(by('dep1')!.takeoff!.time).toBeLessThan(1045)
    expect(Math.abs(by('arr1')!.landing!.time - 1200)).toBeLessThanOrEqual(10)
    expect(det.elevations.get('EKXX')).toBeCloseTo(100, 0)
  })

  it('does not report a taxi along the runway as a movement', () => {
    const slow = takeoffPoints(RWY_09L, 1000).map((p) => ({ ...p, speed: Math.min(p.speed, 35), altitude: 100 }))
    const session = makeSession([makeTrack('taxi', 'TAXI', slow), makeTrack('dep', 'DEP', takeoffPoints(RWY_09L, 3000))])
    expect(detectMovements(session, sector).byTrack.has('taxi')).toBe(false)
  })

  it('ignores a rejected takeoff (no climb)', () => {
    const rejected = takeoffPoints(RWY_09L, 1000).map((p) => ({ ...p, altitude: 100 }))
    const session = makeSession([makeTrack('rto', 'RTO', rejected), makeTrack('dep', 'DEP', takeoffPoints(RWY_09L, 3000))])
    expect(detectMovements(session, sector).byTrack.has('rto')).toBe(false)
  })

  it('is cached per session and sector', () => {
    const session = makeSession([makeTrack('dep1', 'DEP1', takeoffPoints(RWY_09L, 1000))])
    expect(detectMovements(session, sector)).toBe(detectMovements(session, sector))
  })
})

describe('runway-use periods', () => {
  it('builds separate arrival/departure periods for mixed parallel operations and stretches them to meet', () => {
    const tracks = [
      ...[1000, 1300, 1600].map((t, i) => makeTrack(`d${i}`, `D${i}`, takeoffPoints(RWY_09L, t))),
      ...[5000, 5300].map((t, i) => makeTrack(`e${i}`, `E${i}`, takeoffPoints(RWY_27R, t))),
      ...[1100, 1400].map((t, i) => makeTrack(`a${i}`, `A${i}`, landingPoints(RWY_09R, t))),
    ]
    const periods = detectRunwayUse(makeSession(tracks), sector)
    const dep = periods.filter((p) => p.departure)
    const arr = periods.filter((p) => !p.departure)
    expect(dep.map((p) => p.runway)).toEqual(['09L', '27R'])
    expect(dep[0].movements).toBe(3)
    expect(dep[1].movements).toBe(2)
    expect(dep[0].to).toBe(dep[1].from) // contiguous
    expect(dep[0].to).toBeGreaterThan(1650)
    expect(dep[0].to).toBeLessThan(5000)
    expect(arr).toHaveLength(1)
    expect(arr[0]).toMatchObject({ runway: '09R', movements: 2, source: 'detected', airport: 'EKXX' })
  })
})

describe('periodsFromMovements', () => {
  const mv = (time: number, runway: string, departure = true): RunwayMovement => ({ trackId: `t${time}`, airport: 'EKCH', runway, departure, time })
  it('merges consecutive movements, midpoint change time, absorbs (and does not count) a lone crossing-runway movement', () => {
    const periods = periodsFromMovements([mv(100, '22R'), mv(200, '22R'), mv(250, '12'), mv(300, '22R'), mv(400, '22R'), mv(1000, '04L'), mv(1100, '04L')])
    expect(periods).toEqual([
      { airport: 'EKCH', runway: '22R', departure: true, from: 100, to: 700, source: 'detected', movements: 4 },
      { airport: 'EKCH', runway: '04L', departure: true, from: 700, to: 1100, source: 'detected', movements: 2 },
    ])
  })
  it('extends the first/last period to the session bounds when given', () => {
    const periods = periodsFromMovements([mv(100, '22R'), mv(200, '22R'), mv(1000, '04L'), mv(1100, '04L')], { from: 0, to: 5000 })
    expect(periods.map((p) => [p.runway, p.from, p.to])).toEqual([
      ['22R', 0, 600],
      ['04L', 600, 5000],
    ])
  })
  it('keeps arrivals and departures separate', () => {
    const periods = periodsFromMovements([mv(100, '22R', true), mv(110, '22L', false)])
    expect(periods).toHaveLength(2)
  })
})

describe('runwayAt precedence', () => {
  const periods: RunwayUsePeriod[] = [
    { airport: 'EKCH', runway: '22R', departure: true, from: 100, to: 500, source: 'detected', movements: 4 },
    { airport: 'EKCH', runway: '04L', departure: true, from: 500, to: 900, source: 'detected', movements: 4 },
  ]
  const rwy = [{ airport: 'EKCH', runway: '12', departure: true }, { airport: 'EKCH', runway: '30', departure: false }]
  it('manual override > detected > .rwy file', () => {
    expect(runwayAt(periods, 'EKCH', true, 200)).toBe('22R')
    expect(runwayAt(periods, 'EKCH', true, 700)).toBe('04L')
    expect(runwayAt(periods, 'EKCH', true, 700, [{ airport: 'EKCH', runway: '12', departure: true }], rwy)).toBe('12')
    expect(runwaysAt(periods, 'EKCH', true, 700, [{ airport: 'EKCH', runway: '22L', departure: true }, { airport: 'EKCH', runway: '22R', departure: true }])).toEqual([
      { runway: '22L', source: 'manual' },
      { runway: '22R', source: 'manual' },
    ])
    // an override for the other direction does not apply
    expect(runwayAt(periods, 'EKCH', true, 200, [{ airport: 'EKCH', runway: '12', departure: false }])).toBe('22R')
  })
  it('uses the .rwy file only for airports/directions without detection; detection wins outside its span', () => {
    expect(runwayAt(periods, 'EKCH', false, 200, undefined, rwy)).toBe('30')
    expect(runwayAt(periods, 'EKCH', true, 5000, undefined, rwy)).toBe('04L')
    expect(runwayAt(periods, 'EKCH', true, 5, undefined, rwy)).toBe('22R')
    expect(runwayAt(periods, 'EKCH', true, 5000)).toBe('04L')
    expect(runwayAt(periods, 'EKCH', false, 200)).toBeUndefined()
    expect(runwayAt(periods, 'ENGM', true, 200, undefined, rwy)).toBeUndefined()
  })
})

describe('detected direction beats the .rwy file for the whole session', () => {
  it('flights before the first / after the last movement use the detected runway, not the .rwy entry', () => {
    // .rwy says 09L for departures; detection says 27R.
    const sector = makeSector()
    const session = makeSession([
      makeTrack('d0', 'D0', takeoffPoints(RWY_27R, 1000)),
      makeTrack('d1', 'D1', takeoffPoints(RWY_27R, 1300)),
      makeTrack('early', 'E', plainPoints(100)),
      makeTrack('late', 'L', plainPoints(9000)),
    ])
    const periods = detectRunwayUse(session, sector)
    expect(sector.activeRunways.some((r) => r.departure && r.runway === '09L')).toBe(true)
    for (const t of [session.startTime, 500, 1100, 5000, session.endTime]) {
      expect(runwayAt(periods, 'EKXX', true, t, undefined, sector.activeRunways)).toBe('27R')
    }
    // the arrival direction has no detection: the .rwy file still applies
    expect(runwayAt(periods, 'EKXX', false, 500, undefined, sector.activeRunways)).toBe('09R')
  })
})
