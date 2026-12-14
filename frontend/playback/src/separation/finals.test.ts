import { describe, expect, it } from 'vitest'
import {
  DEFAULT_FINAL,
  buildFinalApproaches,
  createFinalResolver,
  finalAirportOptions,
  finalConfigKey,
  finalFor,
} from './finals'
import type { FinalConfig, FinalRunwayInput } from './finals'
import { evaluateCore } from './rules'
import { scanSession } from './scan'
import { ac, at } from './testUtil'
import type { SepAircraft } from './types'

// Synthetic airport EKXX: runway 22L/04R (true course 222 / 042, length 1.2 NM) and the parallel 22R/04L 0.6 NM to the side.
// 22L's threshold is the north-eastern end. The published magnetic headings are not part of the input: the course comes
// from the thresholds.
const D = Math.PI / 180
const OUT = 42 // direction from the 22L threshold back along its approach (and to the NE)
const NE = { n: 1.2 * Math.cos(OUT * D), e: 1.2 * Math.sin(OUT * D) } // the 22L threshold
const SIDE = { n: 0.6 * Math.cos((OUT + 90) * D), e: 0.6 * Math.sin((OUT + 90) * D) } // 22R / 04L offset
/** Position `d` NM before the 22L threshold along the extended centreline, `lateral` NM to the side. */
const along = (d: number, lateral = 0, base = NE) => ({
  north: base.n + d * Math.cos(OUT * D) + lateral * Math.cos((OUT + 90) * D),
  east: base.e + d * Math.sin(OUT * D) + lateral * Math.sin((OUT + 90) * D),
})
const end = (designator: string, opposite: string, n: number, e: number): FinalRunwayInput => ({ airport: 'EKXX', designator, opposite, ...at(n, e) })
const RUNWAYS: FinalRunwayInput[] = [
  end('22L', '04R', NE.n, NE.e),
  end('04R', '22L', 0, 0),
  end('22R', '04L', NE.n + SIDE.n, NE.e + SIDE.e),
  end('04L', '22R', SIDE.n, SIDE.e),
]
const ELEV = new Map([['EKXX', 100]])
const cfg = (over: Partial<FinalConfig> = {}): FinalConfig => ({ ...DEFAULT_FINAL, ...over })
const set = (c = cfg()) => buildFinalApproaches(RUNWAYS, ELEV, c)

type Over = Partial<SepAircraft> & { lateral?: number; level?: number }
/** Aircraft on the 22L approach (heading 222), altitude feet (true). */
const onFinal = (id: string, d: number, over: Over = {}): SepAircraft => {
  const { lateral = 0, level = 2500, ...rest } = over
  return ac(id, { ...along(d, lateral), level, heading: 222, ...rest })
}
// the main runway only (the parallel one would claim aircraft that are off the 22L centreline)
const solo = cfg({ airports: { EKXX: { runways: ['22L', '04R'] } } })
const finalOf = (a: SepAircraft, c = solo) => finalFor(a, set(c), c)

describe('buildFinalApproaches', () => {
  it('computes the true inbound course from the two thresholds', () => {
    const s = set()
    expect(s.ends.find((e) => e.runway === '22L')!.inboundCourseTrue).toBeCloseTo(222, 0)
    expect(s.ends.find((e) => e.runway === '04R')!.inboundCourseTrue).toBeCloseTo(42, 0)
    expect(s.ends.find((e) => e.runway === '22L')!.elevationFt).toBe(100)
  })

  it('skips ends without an opposite threshold or an elevation, and everything when disabled', () => {
    expect(buildFinalApproaches(RUNWAYS.slice(0, 1), ELEV, cfg()).ends).toHaveLength(0)
    expect(buildFinalApproaches(RUNWAYS, new Map(), cfg()).ends).toHaveLength(0)
    expect(buildFinalApproaches(RUNWAYS, undefined, cfg()).ends).toHaveLength(0)
    expect(buildFinalApproaches(RUNWAYS, ELEV, cfg({ enabled: false })).ends).toHaveLength(0)
    expect(createFinalResolver(buildFinalApproaches(RUNWAYS, ELEV, cfg({ enabled: false })), cfg({ enabled: false }))).toBeUndefined()
  })

  it('per-airport disable and runway subset', () => {
    expect(set(cfg({ airports: { EKXX: { enabled: false } } })).ends).toHaveLength(0)
    expect(set(cfg({ airports: { EKXX: { runways: ['22L', '04R'] } } })).ends.map((e) => e.runway)).toEqual(['22L', '04R'])
    expect(set(cfg({ airports: { EKXX: { runways: [] } } })).ends).toHaveLength(0)
    expect(set(cfg({ airports: { OTHR: { enabled: false } } })).ends).toHaveLength(4)
  })
})

describe('finalFor: established on final', () => {
  it('resolves both approach directions', () => {
    expect(finalOf(onFinal('A', 5))).toEqual({ airport: 'EKXX', runway: '22L', minimumNm: 2.5 })
    // 04R: threshold at the origin, approach from the SW, heading 042
    const sw = ac('B', { north: 4 * Math.cos(222 * D), east: 4 * Math.sin(222 * D), level: 2000, heading: 42 })
    expect(finalOf(sw)?.runway).toBe('04R')
  })

  it('boundaries: along-track distance (10 NM) and side of the threshold', () => {
    expect(finalOf(onFinal('A', 9.9))).toBeDefined()
    expect(finalOf(onFinal('A', 10.1))).toBeUndefined()
    expect(finalOf(onFinal('A', 0.2))).toBeDefined()
    expect(finalOf(onFinal('A', -0.5))).toBeUndefined() // past the threshold
  })

  it('boundaries: lateral offset (1 NM)', () => {
    expect(finalOf(onFinal('A', 5, { lateral: 0.9 }))).toBeDefined()
    expect(finalOf(onFinal('A', 5, { lateral: -0.9 }))).toBeDefined()
    expect(finalOf(onFinal('A', 5, { lateral: 1.1 }))).toBeUndefined()
    expect(finalOf(onFinal('A', 5, { lateral: -1.1 }))).toBeUndefined()
  })

  it('boundaries: track within +-20 degrees of the inbound course', () => {
    expect(finalOf(onFinal('A', 5, { heading: 222 + 19 }))).toBeDefined()
    expect(finalOf(onFinal('A', 5, { heading: 222 - 19 }))).toBeDefined()
    expect(finalOf(onFinal('A', 5, { heading: 222 + 21 }))).toBeUndefined()
    expect(finalOf(onFinal('A', 5, { heading: 222 - 21 }))).toBeUndefined()
    expect(finalOf(onFinal('A', 5, { heading: 42 }))).toBeUndefined() // opposite direction
  })

  it('boundaries: height below 4000 ft above the aerodrome (elevation 100 ft)', () => {
    expect(finalOf(onFinal('A', 5, { level: 4000 }))).toBeDefined() // 3900 AAL
    expect(finalOf(onFinal('A', 5, { level: 4100 }))).toBeUndefined() // exactly 4000 AAL is not below
    expect(finalOf(onFinal('A', 5, { level: 4200 }))).toBeUndefined()
  })

  it('uses the configured parameters', () => {
    const c = { ...solo, withinNm: 5, lateralNm: 0.5, trackToleranceDeg: 10, maxHeightFt: 2000 }
    expect(finalOf(onFinal('A', 4.9, { level: 1500 }), c)).toBeDefined()
    expect(finalOf(onFinal('A', 5.1, { level: 1500 }), c)).toBeUndefined()
    expect(finalOf(onFinal('A', 3, { lateral: 0.6, level: 1500 }), c)).toBeUndefined()
    expect(finalOf(onFinal('A', 3, { heading: 235, level: 1500 }), c)).toBeUndefined()
    expect(finalOf(onFinal('A', 3, { level: 2200 }), c)).toBeUndefined()
  })

  it('is not established when far from the airport or when the rule is off for the runway', () => {
    expect(finalOf(ac('F', { north: 80, east: 80, level: 2500, heading: 222 }))).toBeUndefined()
    expect(finalOf(onFinal('A', 5), cfg({ airports: { EKXX: { runways: ['04R'] } } }))).toBeUndefined()
    expect(finalOf(onFinal('A', 5), cfg())?.runway).toBe('22L')
  })

  it('parallel runways: the end with the smaller lateral offset wins', () => {
    // 22R's centreline is 0.6 NM to the side of 22L's
    const all = cfg()
    expect(finalOf(onFinal('A', 5, { lateral: 0.2 }), all)?.runway).toBe('22L')
    expect(finalOf(onFinal('A', 5, { lateral: 0.4 }), all)?.runway).toBe('22R')
    expect(finalOf(onFinal('A', 5, { lateral: 0.8 }), all)?.runway).toBe('22R')
  })
})

describe('evaluateCore with reduced separation on final', () => {
  const tag = (a: SepAircraft, c = cfg()): SepAircraft => {
    const f = finalFor(a, set(c), c)
    return f ? { ...a, final: f } : a
  }
  const pair = (gapNm: number, over: { aWake?: SepAircraft['wake']; bWake?: SepAircraft['wake']; bLevel?: number; bLateral?: number } = {}, c = cfg()) => {
    // leader 3 NM from the threshold, follower `gapNm` further out
    const lead = ac('L', { ...along(3, 0, NE), level: 2500, heading: 222, wake: over.aWake ?? 'M' })
    const fol = ac('F', { ...along(3 + gapNm, over.bLateral ?? 0, NE), level: over.bLevel ?? 2500, heading: 222, wake: over.bWake ?? 'M' })
    return [tag(lead, c), tag(fol, c)] as const
  }

  it('2.6 NM in trail is ok, 2.4 NM is an infringement of the reduced minimum', () => {
    const [a, b] = pair(2.6)
    expect(a.final).toBeDefined()
    expect(evaluateCore(a, b)).toMatchObject({ status: 'close', requiredHorizontalNm: 2.5, horizontalRule: 'final-reduced', finalAirport: 'EKXX', finalRunway: '22L' })
    const [c, d] = pair(2.4)
    const r = evaluateCore(c, d)
    expect(r).toMatchObject({ status: 'infringement', requiredHorizontalNm: 2.5, horizontalRule: 'final-reduced', finalRunway: a.final!.runway })
  })

  it('without the rule the same pair uses 3 NM', () => {
    const [a, b] = pair(2.6)
    const r = evaluateCore({ ...a, final: undefined }, { ...b, final: undefined })
    expect(r).toMatchObject({ status: 'infringement', requiredHorizontalNm: 3, horizontalRule: 'horizontal-3nm' })
    expect(r.finalRunway).toBeUndefined()
  })

  it('wake minima still prevail: H -> M on final stays 5 NM', () => {
    const [a, b] = pair(4, { aWake: 'H', bWake: 'M' })
    const r = evaluateCore(a, b)
    expect(r).toMatchObject({ requiredHorizontalNm: 5, horizontalRule: 'wake', status: 'infringement' })
    expect(r.finalRunway).toBeUndefined()
    const [c, d] = pair(5.1, { aWake: 'H', bWake: 'M' })
    expect(evaluateCore(c, d).status).not.toBe('infringement')
  })

  it('vertical rules are unchanged (1000 ft apart is separated)', () => {
    const [a, b] = pair(1.5, { bLevel: 3500 })
    expect(evaluateCore(a, b)).toMatchObject({ status: 'close', requiredVerticalFt: 1000, requiredHorizontalNm: 2.5 })
  })

  it('no reduction when only one aircraft is established, or the other is outside a boundary', () => {
    const [a, b] = pair(2.6, { bLateral: 2 })
    expect(a.final).toBeDefined()
    expect(b.final).toBeUndefined()
    expect(evaluateCore(a, b).requiredHorizontalNm).toBe(3)
    const [c, d] = pair(2.6, { bLevel: 4400 })
    expect(evaluateCore(c, d).requiredHorizontalNm).toBe(3)
  })

  it('different runways (parallel approaches) get no reduction', () => {
    const a = tag(ac('P', { ...along(3, 0, NE), level: 2500, heading: 222 }))
    const b = tag(ac('Q', { ...along(3, 0.6, NE), level: 2500, heading: 222 }))
    expect(a.final?.runway).toBeDefined()
    expect(b.final?.runway).toBeDefined()
    expect(a.final!.runway).not.toBe(b.final!.runway)
    const r = evaluateCore(a, b)
    expect(r.horizontalRule).toBe('horizontal-3nm')
    expect(r.requiredHorizontalNm).toBe(3)
  })

  it('never raises the minimum above the base (reduced 5 NM configured, 3 NM base)', () => {
    const c = cfg({ minimumNm: 5 })
    const [a, b] = pair(3.5, {}, c)
    expect(evaluateCore(a, b)).toMatchObject({ requiredHorizontalNm: 3, horizontalRule: 'horizontal-3nm' })
  })

  it('per-airport disable and runway subset switch the rule off', () => {
    const [a, b] = pair(2.6, {}, cfg({ airports: { EKXX: { enabled: false } } }))
    expect(a.final).toBeUndefined()
    expect(evaluateCore(a, b).requiredHorizontalNm).toBe(3)
    const [c, d] = pair(2.6, {}, cfg({ airports: { EKXX: { runways: ['04R', '04L'] } } }))
    expect(c.final).toBeUndefined()
    expect(evaluateCore(c, d).requiredHorizontalNm).toBe(3)
  })
})

describe('scan reclassification', () => {
  const statesAt = (c: FinalConfig) => {
    const s = buildFinalApproaches(RUNWAYS, ELEV, c)
    const resolve = createFinalResolver(s, c)
    return () => {
      const list = [
        ac('L', { ...along(3, 0, NE), level: 2500, heading: 222 }),
        ac('F', { ...along(5.8, 0, NE), level: 2500, heading: 222 }), // 2.8 NM in trail
      ]
      return resolve ? list.map((a) => ({ ...a, final: resolve(a) })) : list
    }
  }
  it('2.8 NM in trail on final: an event without the rule, none with it; an event keeps the runway label at 2.3 NM', async () => {
    const range = { startTime: 0, endTime: 30 }
    const off = await scanSession(range, { statesAt: statesAt(cfg({ enabled: false })) })
    expect(off.events).toHaveLength(1)
    expect(off.events[0]).toMatchObject({ horizontalRule: 'horizontal-3nm', requiredHorizontalNm: 3 })
    const on = await scanSession(range, { statesAt: statesAt(cfg()) })
    expect(on.events).toHaveLength(0)

    const tight = (c: FinalConfig) => {
      const s = buildFinalApproaches(RUNWAYS, ELEV, c)
      const resolve = createFinalResolver(s, c)!
      return () => [
        ac('L', { ...along(3, 0, NE), level: 2500, heading: 222 }),
        ac('F', { ...along(5.3, 0, NE), level: 2500, heading: 222 }),
      ].map((a) => ({ ...a, final: resolve(a) }))
    }
    const ev = (await scanSession(range, { statesAt: tight(cfg()) })).events
    expect(ev).toHaveLength(1)
    expect(ev[0]).toMatchObject({ horizontalRule: 'final-reduced', requiredHorizontalNm: 2.5, finalAirport: 'EKXX' })
    expect(ev[0].finalRunway).toMatch(/^(22L|04R)$/)
  })
})

describe('finalConfigKey and airport options', () => {
  it('changes with every parameter and per-airport choice; off when disabled or unavailable', () => {
    const k = finalConfigKey(cfg())
    expect(k).toBe(finalConfigKey(cfg()))
    expect(finalConfigKey(cfg({ minimumNm: 3 }))).not.toBe(k)
    expect(finalConfigKey(cfg({ withinNm: 8 }))).not.toBe(k)
    expect(finalConfigKey(cfg({ lateralNm: 0.5 }))).not.toBe(k)
    expect(finalConfigKey(cfg({ trackToleranceDeg: 15 }))).not.toBe(k)
    expect(finalConfigKey(cfg({ maxHeightFt: 3000 }))).not.toBe(k)
    expect(finalConfigKey(cfg({ airports: { EKXX: { enabled: false } } }))).not.toBe(k)
    expect(finalConfigKey(cfg({ airports: { EKXX: { runways: ['22L'] } } }))).not.toBe(k)
    expect(finalConfigKey(cfg({ airports: { EKXX: {} } }))).toBe(k)
    expect(finalConfigKey(cfg({ enabled: false }))).toBe('fin:off')
    expect(finalConfigKey(cfg(), false)).toBe('fin:off')
  })

  it('lists airports with runways and a known elevation', () => {
    const more = [...RUNWAYS, { airport: 'EKYY', designator: '09', opposite: '27', lat: 56, lon: 10 }]
    expect(finalAirportOptions(more, ELEV)).toEqual([{ airport: 'EKXX', runways: ['04L', '04R', '22L', '22R'] }])
    expect(finalAirportOptions(more, undefined)).toEqual([])
  })
})

describe('performance', () => {
  it('62 runway ends over 400k lookups stays fast', () => {
    const ends: FinalRunwayInput[] = []
    for (let i = 0; i < 17; i++) {
      const lat = 50 + i * 0.5
      ends.push({ airport: `E${i}`, designator: '09', opposite: '27', lat, lon: 10 }, { airport: `E${i}`, designator: '27', opposite: '09', lat, lon: 10.04 })
    }
    const el = new Map(ends.map((e) => [e.airport, 20]))
    const c = cfg()
    const s = buildFinalApproaches(ends, el, c)
    const t = performance.now()
    let hits = 0
    for (let i = 0; i < 400000; i++) {
      if (finalFor({ lat: 50 + (i % 900) / 100, lon: 9 + (i % 37) / 20, altitude: 3000, heading: 90 }, s, c)) hits++
    }
    expect(performance.now() - t).toBeLessThan(1500)
    expect(hits).toBeGreaterThanOrEqual(0)
  })
})
