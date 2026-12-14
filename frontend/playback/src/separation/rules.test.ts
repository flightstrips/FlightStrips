import { describe, expect, it } from 'vitest'
import {
  angleDiff,
  cpa,
  distanceNm,
  evaluatePair,
  isBehind,
  isFormationLike,
  parseRvsm,
  parseWake,
  requiredHorizontal,
  requiredVertical,
  wakeMinimumNm,
} from './rules'
import { ac } from './testUtil'
import type { WakeCategory } from './types'

describe('parseWake / parseRvsm', () => {
  it('reads wake from the second part', () => {
    expect(parseWake('B738/M-SDE2E3FGHIRWXY/LB1')).toBe('M')
    expect(parseWake('A388/J-SDE3FGHIJ3J5RWXY/LB1')).toBe('J')
    expect(parseWake('B744/H-SDE3FGHIRWXY/LB1')).toBe('H')
    expect(parseWake('C172/L-S/C')).toBe('L')
    expect(parseWake('B738/M')).toBe('M')
  })
  it('handles prefixes', () => {
    expect(parseWake('H/B744/H-SDE3FGHIRWXY/LB1')).toBe('H')
    expect(parseWake('2/B738/M-SDE/LB1')).toBe('M')
    expect(parseWake('H/B744')).toBe('H')
  })
  it('undefined when unknown', () => {
    expect(parseWake(undefined)).toBeUndefined()
    expect(parseWake('')).toBeUndefined()
    expect(parseWake('B738')).toBeUndefined()
    expect(parseWake('B738/-SDE')).toBeUndefined()
  })
  it('RVSM from W in the equipment part only', () => {
    expect(parseRvsm('B738/M-SDE2E3FGHIRWXY/LB1')).toBe(true)
    expect(parseRvsm('B738/M-SDE2E3FGHIRXY/LB1')).toBe(false)
    expect(parseRvsm('H/B744/H-SDRW/LB1')).toBe(true)
    // W only in the transponder part does not count
    expect(parseRvsm('B738/M-SDE/WB1')).toBe(false)
    expect(parseRvsm('B738')).toBeUndefined()
    expect(parseRvsm('B738/M')).toBeUndefined()
    expect(parseRvsm(undefined)).toBeUndefined()
  })
})

describe('requiredVertical', () => {
  it('1000 ft below FL290', () => {
    expect(requiredVertical(28000, 27000, false, false)).toMatchObject({ ft: 1000, rule: 'vertical-1000' })
    expect(requiredVertical(28900, 5000, undefined, undefined).ft).toBe(1000)
  })
  it('FL290 boundary: the higher aircraft decides', () => {
    expect(requiredVertical(29000, 28000, false, true)).toMatchObject({ ft: 2000, rule: 'vertical-2000-non-rvsm' })
    expect(requiredVertical(28949, 28000, false, true).ft).toBe(1000)
    expect(requiredVertical(28950, 28000, false, true).ft).toBe(2000) // rounds to FL290
    expect(requiredVertical(29000, 28000, true, true).ft).toBe(1000)
  })
  it('FL410 exactly stays in the RVSM band, FL411 does not', () => {
    expect(requiredVertical(41000, 40000, true, true)).toMatchObject({ ft: 1000, rule: 'vertical-1000' })
    expect(requiredVertical(41000, 40000, true, false)).toMatchObject({ ft: 2000, rule: 'vertical-2000-non-rvsm' })
    expect(requiredVertical(41100, 40000, true, true)).toMatchObject({ ft: 2000, rule: 'vertical-2000-above-fl410' })
    expect(requiredVertical(35000, 41100, true, true).rule).toBe('vertical-2000-above-fl410')
  })
  it('unknown RVSM is non-RVSM, flagged assumed; known non-RVSM is not an assumption', () => {
    expect(requiredVertical(35000, 34000, undefined, true)).toMatchObject({ ft: 2000, rvsmAssumed: true })
    expect(requiredVertical(35000, 34000, true, true).rvsmAssumed).toBe(false)
    expect(requiredVertical(35000, 34000, false, undefined)).toMatchObject({ ft: 2000, rvsmAssumed: false })
    expect(requiredVertical(20000, 19000, undefined, undefined).rvsmAssumed).toBe(false)
  })
})

describe('requiredHorizontal', () => {
  const lead = ac('L', { east: 0 })
  const far = ac('F', { east: 20, heading: 90 }) // ahead, not behind
  it('3 NM at/below FL195, 5 NM above', () => {
    expect(requiredHorizontal(lead, far, 19500, 19500)).toMatchObject({ nm: 3, rule: 'horizontal-3nm' })
    expect(requiredHorizontal(lead, far, 19600, 15000)).toMatchObject({ nm: 5, rule: 'horizontal-5nm' })
    expect(requiredHorizontal(lead, far, 5000, 19549).nm).toBe(3) // rounds to FL195
    expect(requiredHorizontal(lead, far, 5000, 19550).nm).toBe(5) // rounds to 19600
  })
})

describe('wake', () => {
  const cats: WakeCategory[] = ['L', 'M', 'H', 'J']
  const expected: Record<string, number> = { JH: 6, JM: 7, JL: 8, HH: 4, HM: 5, HL: 6, ML: 5 }
  it('full leader -> follower table (follower behind, same level, below FL195)', () => {
    for (const l of cats) {
      for (const f of cats) {
        const leader = ac('lead', { wake: l, east: 0, level: 15000 })
        const follower = ac('fol', { wake: f, east: -2, level: 15000 }) // west of an eastbound leader = behind
        const h = requiredHorizontal(leader, follower, 15000, 15000)
        const want = expected[l + f] ?? 0
        expect(wakeMinimumNm(l, f)).toBe(want)
        if (want > 3) {
          expect(h.nm).toBe(want)
          expect(h.rule).toBe('wake')
          expect(h.wake).toMatchObject({ leader: 'lead', follower: 'fol', leaderCat: l, followerCat: f })
        } else {
          expect(h.rule).toBe('horizontal-3nm')
          expect(h.wake).toBeUndefined()
        }
      }
    }
  })
  it('greater of base and wake: H->H 4 NM loses to 5 NM above FL195', () => {
    const l = ac('l', { wake: 'H', level: 30000 })
    const f = ac('f', { wake: 'H', east: -2, level: 30000 })
    expect(requiredHorizontal(l, f, 30000, 30000)).toMatchObject({ nm: 5, rule: 'horizontal-5nm' })
    const j = ac('j', { wake: 'J', level: 30000 })
    expect(requiredHorizontal(j, f, 30000, 30000)).toMatchObject({ nm: 6, rule: 'wake' })
  })
  it('behind geometry', () => {
    const l = ac('l', { wake: 'J', heading: 90 })
    expect(isBehind(l, ac('f', { east: -3 }))).toBe(true)
    expect(isBehind(l, ac('f', { east: 3 }))).toBe(false) // ahead
    expect(isBehind(l, ac('f', { north: 3 }))).toBe(false) // abeam
    expect(isBehind(l, ac('f', { east: -3, heading: 270 }))).toBe(false) // opposite direction
  })
  it('angle limits: track 60 deg ok, 61 not; bearing from the tail 44 ok, 47 not', () => {
    const l = ac('l', { heading: 90 })
    expect(isBehind(l, ac('f', { east: -3, heading: 150 }))).toBe(true)
    expect(isBehind(l, ac('f', { east: -3, heading: 151 }))).toBe(false)
    expect(isBehind(l, ac('f', { east: -3, heading: 30 }))).toBe(true)
    const t44 = Math.tan((44 * Math.PI) / 180)
    expect(isBehind(l, ac('f', { east: -3, north: 3 * t44 }))).toBe(true)
    const t47 = Math.tan((47 * Math.PI) / 180)
    expect(isBehind(l, ac('f', { east: -3, north: 3 * t47 }))).toBe(false)
  })
  it('follower above leader excluded, 1000 ft below excluded, 999 below applies', () => {
    const l = ac('l', { wake: 'J', level: 15000 })
    const w = (lvl: number) => requiredHorizontal(l, ac('f', { wake: 'L', east: -3, level: lvl }), 15000, lvl)
    expect(w(15000).rule).toBe('wake')
    expect(w(15100).rule).toBe('wake') // jitter tolerance
    expect(w(15149).rule).toBe('wake') // rounds to 15100
    expect(w(15150).rule).toBe('horizontal-3nm') // rounds to 15200
    expect(w(15500).rule).toBe('horizontal-3nm')
    expect(w(14050).rule).toBe('wake') // rounds to 14100
    expect(w(14049).rule).toBe('horizontal-3nm') // rounds to 14000: exactly 1000 below
    expect(w(14000).rule).toBe('horizontal-3nm')
  })
  it('unknown wake -> M assumed, only noted when the geometry applies', () => {
    const l = ac('l', { wake: undefined })
    const f = ac('f', { wake: 'L', east: -3 })
    const h = requiredHorizontal(l, f, 10000, 10000)
    expect(h).toMatchObject({ nm: 5, rule: 'wake' })
    expect(h.assumptions).toEqual(['Wake unknown for l (M assumed)'])
    expect(requiredHorizontal(l, ac('f', { wake: 'L', north: 30 }), 10000, 10000).assumptions).toEqual([])
  })
})

describe('evaluatePair', () => {
  it('null when either is on the ground', () => {
    expect(evaluatePair(ac('a'), ac('b', { airborne: false }))).toBeNull()
  })
  it('ok / close / infringement', () => {
    const a = ac('a', { level: 20000 })
    const ev = (dist: number, dz: number) => evaluatePair(a, ac('b', { east: dist, level: 20000 + dz, heading: 270 }))!
    expect(ev(10, 0).status).toBe('ok')
    expect(ev(5.5, 0).status).toBe('close') // 5 NM + 1 margin
    expect(ev(6.5, 0).status).toBe('ok')
    expect(ev(4.9, 0).status).toBe('infringement')
    expect(ev(4.9, 1000).status).toBe('close') // vertical exactly at the minimum, within the 500 ft margin
    expect(ev(4.9, 1449).status).toBe('close')
    expect(ev(4.9, 1450).status).toBe('ok') // rounds to 1500
    expect(ev(4.9, 949).status).toBe('infringement')
    expect(ev(4.9, 999).status).toBe('close') // rounds to 1000
    const r = ev(4.9, 949)
    expect(r.requiredHorizontalNm).toBe(5)
    expect(r.requiredVerticalFt).toBe(1000)
    expect(r.distanceNm).toBeCloseTo(4.9, 1)
    expect(r.verticalFt).toBe(900)
    expect(r.rawVerticalFt).toBe(949)
    expect(r.assumed).toBe(false)
  })
  it('custom margins', () => {
    const a = ac('a', { level: 20000 })
    const b = ac('b', { east: 5.5, level: 20000 })
    expect(evaluatePair(a, b, { horizontalNm: 0.2, verticalFt: 100 })!.status).toBe('ok')
  })
  it('assumptions: missing pressure altitude, unknown RVSM and wake', () => {
    const a = ac('a', { level: 35000, rvsm: undefined, pressureAltitude: undefined })
    const b = ac('b', { level: 34500, east: -3, wake: undefined })
    const r = evaluatePair(a, b)!
    expect(r.assumed).toBe(true)
    expect(r.assumptions).toContain('No flight level for a (true altitude used)')
    expect(r.assumptions).toContain('RVSM unknown for a')
    expect(r.requiredVerticalFt).toBe(2000)
    // a has no pressure altitude: true altitudes are used for both
    expect(r.verticalFt).toBe(500)
  })
  it('uses pressure altitude when both known (not true altitude)', () => {
    const a = ac('a', { altitude: 10000, pressureAltitude: 9000 })
    const b = ac('b', { altitude: 10000, pressureAltitude: 11000, east: 1 })
    expect(evaluatePair(a, b)!.verticalFt).toBe(2000)
  })
  it('distance matches great circle', () => {
    expect(distanceNm(55, 10, 56, 10)).toBeCloseTo(60, 0)
    expect(angleDiff(350, 10)).toBe(20)
  })
})

describe('cpa', () => {
  it('converging head-on', () => {
    const a = ac('a', { east: 0, heading: 90, speed: 300, level: 20000 })
    const b = ac('b', { east: 40, heading: 270, speed: 300, level: 20000 })
    const c = cpa(a, b)
    expect(c.inSeconds).toBeCloseTo(240, 0)
    expect(c.distanceNm).toBeLessThan(0.2)
    expect(c.verticalFt).toBe(0)
    expect(c.infringement).toBe(true)
  })
  it('look-ahead clamps the time', () => {
    const a = ac('a', { east: 0, heading: 90, speed: 300 })
    const b = ac('b', { east: 40, heading: 270, speed: 300 })
    const c = cpa(a, b, 60)
    expect(c.inSeconds).toBe(60)
    expect(c.distanceNm).toBeCloseTo(30, 0)
    expect(c.infringement).toBe(false)
  })
  it('diverging: CPA is now', () => {
    const a = ac('a', { east: 0, heading: 270, speed: 300 })
    const b = ac('b', { east: 4, heading: 90, speed: 300 })
    const c = cpa(a, b)
    expect(c.inSeconds).toBe(0)
    expect(c.distanceNm).toBeCloseTo(4, 1)
  })
  it('vertical rates are extrapolated; vertically separated at CPA is no infringement', () => {
    const a = ac('a', { east: 0, heading: 90, speed: 300, level: 20000, verticalRate: 0 })
    const b = ac('b', { east: 40, heading: 270, speed: 300, level: 20000, verticalRate: 1500 })
    const c = cpa(a, b)
    expect(c.inSeconds).toBeCloseTo(240, 0)
    expect(c.verticalFt).toBeCloseTo(6000, -1)
    expect(c.infringement).toBe(false)
  })
  it('crossing laterally with more than the minimum', () => {
    const a = ac('a', { north: 0, heading: 90, speed: 300 })
    const b = ac('b', { north: 8, east: 20, heading: 270, speed: 300 })
    const c = cpa(a, b)
    expect(c.distanceNm).toBeCloseTo(8, 1)
    expect(c.infringement).toBe(false)
  })
  it('identical velocities: CPA is now', () => {
    const c = cpa(ac('a'), ac('b', { east: 2 }))
    expect(c.inSeconds).toBe(0)
    expect(c.distanceNm).toBeCloseTo(2, 1)
    expect(c.infringement).toBe(true)
  })
})

describe('level rounding (Mode C resolution)', () => {
  const a = ac('a', { level: 20000, pressureAltitude: 20000 })
  const pair = (pa: number, pb: number) => evaluatePair({ ...a, pressureAltitude: pa }, ac('b', { east: 2, pressureAltitude: pb, heading: 270 }))!
  it('jittered exactly-1000-ft pairs measure 1000 ft and do not infringe', () => {
    for (const [pa, pb] of [[20000, 21003], [20000, 20995], [19994, 21006], [20041, 21039]]) {
      const r = pair(pa, pb)
      expect(r.verticalFt).toBe(1000)
      expect(r.status).not.toBe('infringement')
    }
    expect(pair(20000, 20995).rawVerticalFt).toBe(995)
  })
  it('a real 900 ft difference still infringes', () => {
    expect(pair(20000, 20900).status).toBe('infringement')
  })
  it('FL410 / FL290 / FL195 boundaries use rounded levels', () => {
    expect(requiredVertical(41049, 40000, true, true).ft).toBe(1000) // rounds to 41000: RVSM
    expect(requiredVertical(41050, 40000, true, true).ft).toBe(2000) // rounds to 41100: above FL410
    expect(requiredVertical(28949, 20000, false, false).ft).toBe(1000) // 28900
    expect(requiredVertical(28950, 20000, false, false).ft).toBe(2000) // 29000, inclusive
  })
  it('CPA compares rounded projected levels', () => {
    const l = ac('l', { level: 20000, pressureAltitude: 20004, speed: 0 })
    const m = ac('m', { east: 1, level: 21000, pressureAltitude: 20996, speed: 0, heading: 270 })
    expect(cpa(l, m, 60).verticalFt).toBe(1000)
    expect(cpa(l, m, 60).infringement).toBe(false)
  })
})

describe('wake assumptions', () => {
  it('records unknown wake only when the assumed category produces a minimum above the base', () => {
    const l = ac('l', { wake: undefined })
    // unknown follower behind an M leader: M->M has no minimum, nothing to note
    expect(requiredHorizontal(ac('lead', { wake: 'M' }), ac('f', { wake: undefined, east: -3 }), 10000, 10000).assumptions).toEqual([])
    // unknown leader (M) ahead of a light follower: 5 NM > 3 -> noted
    expect(requiredHorizontal(l, ac('f', { wake: 'L', east: -3 }), 10000, 10000).assumptions).toEqual(['Wake unknown for l (M assumed)'])
    // H -> unknown (M): 5 NM, but above FL195 the base is already 5 -> not noted
    expect(requiredHorizontal(ac('h', { wake: 'H', level: 30000 }), ac('f', { wake: undefined, east: -3, level: 30000 }), 30000, 30000).assumptions).toEqual([])
  })
  it('behind cone is +-45 deg from the tail', () => {
    const l = ac('l', { heading: 90 })
    expect(isBehind(l, ac('f', { east: -3, north: 3 * Math.tan((46 * Math.PI) / 180) }))).toBe(false)
  })
})

describe('isFormationLike', () => {
  const a = ac('a', { speed: 250, heading: 90 })
  it('close, level, same track and speed', () => {
    expect(isFormationLike(a, ac('b', { east: 0.3, level: 10200, speed: 260, heading: 100 }))).toBe(true)
  })
  it('each threshold breaks it', () => {
    expect(isFormationLike(a, ac('b', { east: 0.6 }))).toBe(false)
    expect(isFormationLike(a, ac('b', { east: 0.3, level: 10400 }))).toBe(false)
    expect(isFormationLike(a, ac('b', { east: 0.3, heading: 115 }))).toBe(false)
    expect(isFormationLike(a, ac('b', { east: 0.3, speed: 275 }))).toBe(false)
  })
})
