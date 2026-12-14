import { describe, expect, it } from 'vitest'
import type { FlightPlanRevision } from '../core/types'
import { assignProcedures } from './assign'
import { detectRunwayUse } from './runways'
import { RWY_09L, RWY_27R, landingPoints, makeSector, makeSession, makeTrack, plainPoints, takeoffPoints } from './testFixtures'
import type { RunwayUsePeriod } from './types'

const sector = makeSector()
const dep = (runway: string, from: number, to: number): RunwayUsePeriod => ({ airport: 'EKXX', runway, departure: true, from, to, source: 'detected', movements: 3 })
const arr = (runway: string, from: number, to: number): RunwayUsePeriod => ({ airport: 'EKXX', runway, departure: false, from, to, source: 'detected', movements: 3 })

function flight(id: string, route: string, opts: { dep?: string; dest?: string; start?: number } = {}) {
  return makeTrack(id, id, plainPoints(opts.start ?? 100), { departure: opts.dep ?? 'EKXX', destination: opts.dest ?? 'ESSA', route })
}

function run(tracks: ReturnType<typeof flight>[], periods: RunwayUsePeriod[], overrides?: Parameters<typeof assignProcedures>[3]) {
  return assignProcedures(makeSession(tracks), sector, periods, overrides)
}

const P = [dep('09L', 0, 10000), arr('09L', 0, 10000)]

describe('SIDs', () => {
  it('uses a filed SID and takes the runway from the "/RWY" suffix', () => {
    const a = run([flight('f1', 'LANGO2D/27R DCT KEKUS')], P).get('f1')!
    expect(a.departure).toBe('EKXX')
    expect(a.sid).toMatchObject({ source: 'filed', procedureId: 'SID:EKXX:27R:LANGO2D', name: 'LANGO2D', runway: '27R', kind: 'SID', airport: 'EKXX' })
  })

  it('matches truncated ESE names (ODON1C vs filed ODDON1C) but reports the filed name', () => {
    const a = run([flight('f2', 'ODDON1C/09L ODDON')], P).get('f2')!
    expect(a.sid).toMatchObject({ source: 'filed', procedureId: 'SID:EKXX:09L:ODON1C', name: 'ODDON1C' })
  })

  it('reports an undefined filed SID as filed without a procedureId', () => {
    const a = run([flight('f3', 'ZZZZZ1A/09L DCT')], P).get('f3')!
    expect(a.sid).toMatchObject({ source: 'filed', name: 'ZZZZZ1A', runway: '09L' })
    expect(a.sid?.procedureId).toBeUndefined()
  })

  it('infers the SID whose last fix is the first route fix on the active runway, skipping airways/DCT/levels', () => {
    const a = run([flight('i1', 'N0451F340 DCT LANGO L996 TOBIS')], P).get('i1')!
    expect(a.sid).toMatchObject({ source: 'inferred', procedureId: 'SID:EKXX:09L:LANGO2C', name: 'LANGO2C' })
    expect(a.sid?.reason).toBeUndefined()
  })

  it('picks deterministically and flags ambiguity', () => {
    const a = run([flight('amb', 'KEKUS DCT')], P).get('amb')!
    expect(a.sid).toMatchObject({ source: 'inferred', procedureId: 'SID:EKXX:09L:KEKUS1B', reason: 'ambiguous: 2 candidates' })
  })

  it('uses the runway active at the (first-seen) time', () => {
    const periods = [dep('09L', 0, 1000), dep('27R', 1000, 2000)]
    const res = run([flight('early', 'LANGO', { start: 500 }), flight('late', 'LANGO', { start: 1500 })], periods)
    expect(res.get('early')!.sid).toMatchObject({ procedureId: 'SID:EKXX:09L:LANGO2C', source: 'inferred' })
    expect(res.get('late')!.sid).toMatchObject({ procedureId: 'SID:EKXX:27R:LANGO2D', source: 'inferred' })
  })

  it('manual runway overrides change the result', () => {
    const t = [flight('x', 'LANGO')]
    expect(run(t, P).get('x')!.sid?.runway).toBe('09L')
    expect(run(t, P, [{ airport: 'EKXX', runway: '27R', departure: true }]).get('x')!.sid?.runway).toBe('27R')
  })

  it('falls back to the .rwy file when nothing was detected', () => {
    expect(run([flight('x', 'LANGO')], []).get('x')!.sid).toMatchObject({ source: 'inferred', runway: '09L' })
  })

  it('explains unknowns', () => {
    const res = run(
      [flight('apt', 'EKXX'), flight('nofix', 'ERNOV DCT'), flight('empty', ''), flight('onlyairways', 'DCT L996 N0450F300')],
      P,
    )
    expect(res.get('apt')!.sid).toMatchObject({ source: 'unknown', reason: 'Route starts at EKXX' })
    expect(res.get('nofix')!.sid).toMatchObject({ source: 'unknown' })
    expect(res.get('nofix')!.sid?.reason).toMatch(/No SID on runway 09L ends at ERNOV/)
    expect(res.get('empty')!.sid).toMatchObject({ source: 'unknown', reason: 'No route filed' })
    expect(res.get('onlyairways')!.sid).toMatchObject({ source: 'unknown', reason: 'Route has no fix to match' })
    // a leading departure airport token is skipped: 'EKXX DCT LANGO' is inferred from LANGO
    expect(run([flight('apt2', 'EKXX DCT LANGO')], P).get('apt2')!.sid).toMatchObject({ source: 'inferred', name: 'LANGO2C' })
    const noRwy = assignProcedures(makeSession([flight('n', 'LANGO')]), makeSector(false), [])
    expect(noRwy.get('n')!.sid).toMatchObject({ source: 'unknown', reason: 'No active departure runway at EKXX' })
  })

  it('does not assign a SID when the departure airport has no procedures in the sector', () => {
    const a = run([flight('far', 'LANGO', { dep: 'ESSA', dest: 'EKXX' })], P).get('far')!
    expect(a.departure).toBe('ESSA')
    expect(a.sid).toBeUndefined()
    const none = run([makeTrack('np', 'NP', plainPoints(0))], P).get('np')!
    expect(none).toEqual({ trackId: 'np' })
  })
})

describe('STARs', () => {
  it('uses a filed STAR with a runway suffix and matches truncated names', () => {
    const a = run([flight('s1', 'ERNOV DCT SALLO1C/09L', { dep: 'ESSA', dest: 'EKXX' })], P).get('s1')!
    expect(a.destination).toBe('EKXX')
    expect(a.star).toMatchObject({ source: 'filed', procedureId: 'STAR:EKXX:09L:SALO1C', name: 'SALLO1C', runway: '09L' })
  })

  it('ignores a trailing destination airport token when looking for the filed STAR', () => {
    const a = run([flight('s2', 'ERNOV4C EKXX', { dep: 'ESSA', dest: 'EKXX' })], P).get('s2')!
    expect(a.star).toMatchObject({ source: 'filed', procedureId: 'STAR:EKXX:09L:ERNOV4C' })
  })

  it('infers the STAR whose first fix is in the route, the latest occurrence wins', () => {
    const a = run([flight('s3', 'ERNOV DCT CH647 DCT CH2LF', { dep: 'ESSA', dest: 'EKXX' })], P).get('s3')!
    expect(a.star).toMatchObject({ source: 'inferred', procedureId: 'STAR:EKXX:09L:CH647V1' })
    expect(a.star?.reason).toBeUndefined()
  })

  it('only considers STARs of the active arrival runway; unknown otherwise, with reason', () => {
    const periods = [arr('27R', 0, 10000)]
    const res = run(
      [flight('r1', 'SALLO DCT CH2LF', { dep: 'ESSA', dest: 'EKXX' }), flight('r2', 'ERNOV DCT', { dep: 'ESSA', dest: 'EKXX' })],
      periods,
    )
    expect(res.get('r1')!.star).toMatchObject({ source: 'inferred', procedureId: 'STAR:EKXX:27R:SALLO1A' })
    expect(res.get('r2')!.star).toMatchObject({ source: 'unknown' })
    expect(res.get('r2')!.star?.reason).toMatch(/No STAR on runway 27R/)
  })

  it('does not assign a STAR for destinations without procedures', () => {
    const a = run([flight('s5', 'ERNOV', { dep: 'EKXX', dest: 'ESSA' })], P).get('s5')!
    expect(a.star).toBeUndefined()
  })
})

describe('flight plan revisions and detection', () => {
  it('uses the plan effective at the detected takeoff and the runway detected at that time', () => {
    const pts = takeoffPoints(RWY_09L, 1000)
    const plans: FlightPlanRevision[] = [
      { time: 0, message: 'FP', departure: 'EKXX', destination: 'ESSA', route: 'LANGO' },
      { time: 1500, message: 'AM', departure: 'EKXX', destination: 'ESSA', route: 'KEKUS' },
    ]
    const session = makeSession([makeTrack('t', 'T', pts, plans)])
    const periods = detectRunwayUse(session, sector)
    expect(periods.some((p) => p.departure && p.runway === '09L')).toBe(true)
    const a = assignProcedures(session, sector, periods).get('t')!
    expect(a.sid).toMatchObject({ procedureId: 'SID:EKXX:09L:LANGO2C', source: 'inferred', runway: '09L' })
  })

  it('is fast for ~1,300 tracks', () => {
    const tracks = Array.from({ length: 1300 }, (_, i) => flight(`k${i}`, i % 2 ? 'LANGO DCT' : 'ERNOV DCT CH647', { dest: i % 3 ? 'EKXX' : 'ESSA' }))
    const session = makeSession(tracks)
    assignProcedures(session, sector, P) // warm caches
    const t0 = performance.now()
    assignProcedures(session, sector, P, [{ airport: 'EKXX', runway: '27R', departure: true }])
    expect(performance.now() - t0).toBeLessThan(50)
  })
})

describe('airport tokens with runway suffixes in the route', () => {
  it('skips a leading "ICAO/RWY" token for filed SID detection and keeps the suffix as a runway hint', () => {
    const filed = run([flight('a', 'EKXX/09L LANGO2C DCT KEKUS')], P).get('a')!
    expect(filed.sid).toMatchObject({ source: 'filed', procedureId: 'SID:EKXX:09L:LANGO2C', name: 'LANGO2C', runway: '09L' })
    // hint beats the detected period for inference (period says 09L, route says 27R)
    const inferred = run([flight('b', 'EKXX/27R LANGO L996 TOBIS')], P).get('b')!
    expect(inferred.sid).toMatchObject({ source: 'inferred', procedureId: 'SID:EKXX:27R:LANGO2D' })
    // any other ICAO/RWY leading token is skipped too, and a bare departure ICAO as well
    expect(run([flight('c', 'EKYY/22R LANGO')], P).get('c')!.sid).toMatchObject({ source: 'inferred', procedureId: 'SID:EKXX:09L:LANGO2C' })
    expect(run([flight('d', 'EKXX/22R')], P).get('d')!.sid).toMatchObject({ source: 'unknown', reason: 'Route starts at EKXX' })
  })

  it('uses a trailing destination "ICAO/RWY" suffix as the STAR runway hint, before the detected period', () => {
    const opts = { dep: 'ESSA', dest: 'EKXX' }
    const a = run([flight('s1', 'ERNOV DCT SALLO EKXX/27R', opts)], P).get('s1')!
    expect(a.star).toMatchObject({ source: 'inferred', procedureId: 'STAR:EKXX:27R:SALLO1A' })
    const b = run([flight('s2', 'ERNOV DCT SALLO1C EKXX/09L', opts)], P).get('s2')!
    expect(b.star).toMatchObject({ source: 'filed', procedureId: 'STAR:EKXX:09L:SALO1C', name: 'SALLO1C', runway: '09L' })
  })

  it('treats an approach-style token ("OLDIPXILS/27R") as an unknown token that still gives a runway hint', () => {
    const opts = { dep: 'ESSA', dest: 'EKXX' }
    const a = run([flight('s3', 'ERNOV4C OLDIPXILS/09L EKXX', opts)], P).get('s3')!
    expect(a.star).toMatchObject({ source: 'filed', procedureId: 'STAR:EKXX:09L:ERNOV4C' })
    const b = run([flight('s4', 'SALLO OLDIPXILS/27R', opts)], P).get('s4')!
    expect(b.star).toMatchObject({ source: 'inferred', procedureId: 'STAR:EKXX:27R:SALLO1A' })
  })
})

describe('runway used for the procedure', () => {
  const plans = (dep: string, dest: string, route: string): FlightPlanRevision[] => [{ time: 0, message: 'FP', departure: dep, destination: dest, route }]

  it('uses the own landing runway instead of the runway-use period for the STAR', () => {
    const t = makeTrack('l', 'L', landingPoints(RWY_27R, 3000), plans('ESSA', 'EKXX', 'SALLO DCT'))
    const session = makeSession([t])
    const a = assignProcedures(session, sector, [arr('09L', 0, 10000)]).get('l')!
    expect(a.star).toMatchObject({ source: 'inferred', procedureId: 'STAR:EKXX:27R:SALLO1A', runway: '27R' })
    // manual override still wins
    const o = assignProcedures(session, sector, [arr('09L', 0, 10000)], [{ airport: 'EKXX', runway: '09L', departure: false }]).get('l')!
    expect(o.star).toMatchObject({ procedureId: 'STAR:EKXX:09L:SALO1C', runway: '09L' })
    // and a movement beats the route hint
    const h = makeTrack('h', 'H', landingPoints(RWY_27R, 3000), plans('ESSA', 'EKXX', 'SALLO EKXX/09L'))
    expect(assignProcedures(makeSession([h]), sector, []).get('h')!.star).toMatchObject({ procedureId: 'STAR:EKXX:27R:SALLO1A' })
  })

  it('uses the own takeoff runway for the SID', () => {
    const t = makeTrack('t', 'T', takeoffPoints(RWY_27R, 3000), plans('EKXX', 'ESSA', 'LANGO'))
    const a = assignProcedures(makeSession([t]), sector, [dep('09L', 0, 10000)]).get('t')!
    expect(a.sid).toMatchObject({ source: 'inferred', procedureId: 'SID:EKXX:27R:LANGO2D', runway: '27R' })
  })

  it('reports the matched runway when the filed suffix runway has no such procedure', () => {
    const a = run([flight('m', 'LANGO2D/09L DCT KEKUS')], P).get('m')!
    expect(a.sid).toMatchObject({ source: 'filed', procedureId: 'SID:EKXX:27R:LANGO2D', runway: '27R' })
    const s = run([flight('n', 'ERNOV SALLO1A/09L', { dep: 'ESSA', dest: 'EKXX' })], P).get('n')!
    expect(s.star).toMatchObject({ source: 'filed', procedureId: 'STAR:EKXX:27R:SALLO1A', runway: '27R' })
  })
})
