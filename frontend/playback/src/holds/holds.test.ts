// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { holdSnapshotAt, holdSummaries, levelGroups } from './holds'
import type { ClearedLevelEvent, HoldAircraft, HoldDefinition, HoldEvent } from './types'
import type { AircraftTrack, Session, TrackPoint } from '../core/types'

// Invented geometry: fix "ABCDE" at 55N 10E. 1 deg lon at 55N = ~34.4 NM.
const FIX = { lat: 55, lon: 10 }
const NM_PER_LON = 60 * Math.cos((55 * Math.PI) / 180)
const def = (over: Partial<HoldDefinition> = {}): HoldDefinition => ({
  id: 'ABCDE:3500',
  fix: 'ABCDE',
  region: 'EKXX',
  turn: 'R',
  inboundCourse: 90,
  minAlt: 3500,
  maxAlt: 14000,
  lat: FIX.lat,
  lon: FIX.lon,
  ...over,
})

interface TrackSpec {
  id: string
  callsign: string
  from: number
  to: number
  /** distance from the fix, NM, as function of time (flown due east of the fix) */
  dist: (t: number) => number
  alt: (t: number) => number
  /** pressure altitude as function of time (absent = unknown) */
  pa?: (t: number) => number
  heading?: (t: number) => number
  endTime?: number
}
function mkTrack(s: TrackSpec): AircraftTrack {
  const points: TrackPoint[] = []
  for (let t = s.from; t <= s.to; t += 10) {
    points.push({
      time: t,
      lat: FIX.lat,
      lon: FIX.lon + s.dist(t) / NM_PER_LON,
      altitude: s.alt(t),
      ...(s.pa ? { pressureAltitude: s.pa(t) } : {}),
      speed: 250,
      heading: s.heading ? s.heading(t) : 270,
      source: 'standard',
    })
  }
  const tr: AircraftTrack = { id: s.id, callsign: s.callsign, points }
  if (s.endTime !== undefined) tr.endTime = s.endTime
  return tr
}
const hold = (callsign: string, trackId: string, time: number, fix = 'ABCDE'): HoldEvent => ({ time, callsign, trackId, type: 'hold', fix, by: 'APP' })
const cancel = (callsign: string, trackId: string, time: number, fix = 'ABCDE'): HoldEvent => ({ time, callsign, trackId, type: 'cancel', fix, by: 'APP' })
const eat = (callsign: string, trackId: string, time: number, e: string): HoldEvent => ({ time, callsign, trackId, type: 'eat', eat: e, by: 'APP' })
const ta = (callsign: string, trackId: string, time: number, raw: number): ClearedLevelEvent => ({
  time,
  callsign,
  trackId,
  altitude: raw > 99 ? raw : null,
  ...(raw >= 1 && raw <= 99 ? { approach: true } : {}),
  raw,
  by: 'APP',
})
function session(tracks: AircraftTrack[], holdEvents: HoldEvent[], clearedLevels: ClearedLevelEvent[] = []): Session {
  return {
    id: 's',
    name: 's',
    importedAt: 0,
    startTime: 0,
    endTime: 5000,
    aircraftCount: tracks.length,
    reportCount: 0,
    tracks,
    diagnostics: { totalMessages: 0, positionReports: 0, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
    holdEvents,
    clearedLevels,
  }
}
const only = (s: Session, t: number, defs?: HoldDefinition[], opts = {}) => holdSnapshotAt(s, t, defs, opts)[0]?.aircraft ?? []
const one = (s: Session, t: number, cs: string, defs?: HoldDefinition[], opts = {}): HoldAircraft | undefined =>
  holdSnapshotAt(s, t, defs, opts)
    .flatMap((x) => x.aircraft)
    .find((a) => a.callsign === cs)

// A: inbound at 360 kt from 40 NM (t=1000) to 2 NM (t=1380), loiters until t=1600, then departs outbound; never cancelled.
const A = mkTrack({
  id: 'A#1',
  callsign: 'AAA1',
  from: 1000,
  to: 3000,
  dist: (t) => (t < 1380 ? 40 - 0.1 * (t - 1000) : t < 1600 ? 2 : 2 + 0.1 * (t - 1600)),
  alt: () => 8000,
})

describe('columns', () => {
  const s = session([A], [hold('AAA1', 'A#1', 1100), eat('AAA1', 'A#1', 1110, '1827')])
  const defs = [def()]

  it('approaching -> holding -> leaving (left the area without a cancel) -> gone after the linger time', () => {
    expect(only(s, 1099, defs)).toEqual([]) // not assigned yet
    expect(one(s, 1100, 'AAA1', defs)!.column).toBe('approaching')
    expect(one(s, 1300, 'AAA1', defs)!.column).toBe('approaching') // 40-30 = 10 NM
    expect(one(s, 1340, 'AAA1', defs)!.column).toBe('holding') // 6 NM: inside the 7 NM area
    expect(one(s, 1500, 'AAA1', defs)!.column).toBe('holding')
    expect(one(s, 1640, 'AAA1', defs)!.column).toBe('holding') // 6 NM outbound: still inside
    expect(one(s, 1700, 'AAA1', defs)!.column).toBe('leaving') // > 8 NM
    expect(one(s, 1950, 'AAA1', defs)!.column).toBe('leaving')
    expect(one(s, 2100, 'AAA1', defs)).toBeUndefined() // exit at ~1660 + 300 s
  })

  it('reports distance, EAT (only once sent) and the assignment time', () => {
    const a = one(s, 1300, 'AAA1', defs)!
    expect(a.distanceNm).toBeCloseTo(10, 0)
    expect(a.eat).toBe('1827')
    expect(a.assignedAt).toBe(1100)
    expect(one(s, 1105, 'AAA1', defs)!.eat).toBeUndefined()
  })

  it('uses the racetrack extent to size the hold area', () => {
    const wide = def({ diagram: [[[10, 55], [10 + 12 / NM_PER_LON, 55]]] }) // 12 NM racetrack -> radius 14 NM
    expect(one(s, 1300, 'AAA1', [wide])!.column).toBe('holding') // 10 NM
    expect(one(s, 1700, 'AAA1', [wide])!.column).toBe('holding') // 12 NM outbound: still inside 14
  })

  it('without hold definitions falls back to "has turned" (>= 180 degrees of sustained turning)', () => {
    const turning = mkTrack({
      id: 'T#1',
      callsign: 'TTT1',
      from: 1000,
      to: 2000,
      dist: () => 5,
      alt: () => 8000,
      heading: (t) => (t < 1300 ? 270 : (270 + (t - 1300) * 3) % 360), // 3 deg/s from t=1300
    })
    const st = session([turning], [hold('TTT1', 'T#1', 1100)])
    expect(one(st, 1250, 'TTT1')!.column).toBe('approaching')
    expect(one(st, 1330, 'TTT1')!.column).toBe('approaching') // 90 deg so far
    expect(one(st, 1380, 'TTT1')!.column).toBe('holding') // >= 180
    expect(one(st, 1380, 'TTT1')!.distanceNm).toBeUndefined()
  })

  it('a cancel puts the aircraft into "leaving" for leaveSeconds, then drops it', () => {
    const c = session([A], [hold('AAA1', 'A#1', 1100), cancel('AAA1', 'A#1', 1500)])
    expect(one(c, 1499, 'AAA1', defs)!.column).toBe('holding')
    expect(one(c, 1499, 'AAA1', defs)!.cancelledAt).toBeUndefined() // no look-ahead
    const l = one(c, 1500, 'AAA1', defs)!
    expect(l.column).toBe('leaving')
    expect(l.cancelledAt).toBe(1500)
    expect(one(c, 1619, 'AAA1', defs)!.column).toBe('leaving')
    expect(one(c, 1620, 'AAA1', defs)).toBeUndefined()
    expect(one(c, 1500, 'AAA1', defs, { leaveSeconds: 30 })!.column).toBe('leaving')
    expect(one(c, 1531, 'AAA1', defs, { leaveSeconds: 30 })).toBeUndefined()
  })

  it('a new hold after a cancel starts a new episode; re-assignment to another fix moves the aircraft', () => {
    const c = session([A], [hold('AAA1', 'A#1', 1100), cancel('AAA1', 'A#1', 1200), hold('AAA1', 'A#1', 1400, 'OTHER')])
    expect(one(c, 1250, 'AAA1')!.column).toBe('leaving')
    const snap = holdSnapshotAt(c, 1450)
    expect(snap.map((x) => x.fix)).toEqual(['OTHER'])
    expect(snap[0].aircraft[0].assignedAt).toBe(1400)
  })

  it('hides aircraft that are not on the map (before first report, after stale timeout, after disconnect)', () => {
    const short = mkTrack({ id: 'S#1', callsign: 'SSS1', from: 1000, to: 1200, dist: () => 20, alt: () => 8000 })
    const ss = session([short], [hold('SSS1', 'S#1', 900)])
    expect(one(ss, 950, 'SSS1')).toBeUndefined()
    expect(one(ss, 1100, 'SSS1')).toBeDefined()
    expect(one(ss, 1230, 'SSS1')).toBeDefined() // within the 30 s stale window
    expect(one(ss, 1231, 'SSS1')).toBeUndefined()
    const dc = mkTrack({ id: 'D#1', callsign: 'DDD1', from: 1000, to: 1200, dist: () => 20, alt: () => 8000, endTime: 1100 })
    expect(one(session([dc], [hold('DDD1', 'D#1', 900)]), 1101, 'DDD1')).toBeUndefined()
  })

  it('ignores events without a resolved trackId', () => {
    const e: HoldEvent = { time: 1100, callsign: 'AAA1', type: 'hold', fix: 'ABCDE', by: 'APP' }
    expect(holdSnapshotAt(session([A], [e]), 1200)).toEqual([])
  })
})

describe('levels, vertical movement, blocked band', () => {
  const mk = (id: string, cs: string, alt: (t: number) => number) => mkTrack({ id, callsign: cs, from: 1000, to: 2000, dist: () => 5, alt })
  const tracks = [
    mk('L#1', 'LVL1', () => 7000),
    mk('D#1', 'DSC1', (t) => 9000 - (t - 1000) * 10), // 600 ft/min down
    mk('C#1', 'CLB1', (t) => 5000 + (t - 1000) * 10),
    mk('P#1', 'PEN1', () => 9000), // level, but cleared lower
    mk('G#1', 'APP1', () => 4000),
  ]
  const events = tracks.map((t) => hold(t.callsign, t.id, 1000))
  const levels = [ta('PEN1', 'P#1', 1000, 7000), ta('DSC1', 'D#1', 1000, 6000), ta('APP1', 'G#1', 1000, 1), ta('LVL1', 'L#1', 1000, 7100)]
  const s = session(tracks, events, levels)

  it('derives climb/descend/level from the altitude change, and from the cleared level when level', () => {
    const at = (cs: string) => one(s, 1500, cs, [def()])!
    expect(at('LVL1').vertical).toBe('level') // cleared 7100, within 200 ft
    expect(at('DSC1').vertical).toBe('descend')
    expect(at('CLB1').vertical).toBe('climb')
    expect(at('PEN1').vertical).toBe('descend') // level now, cleared 2000 ft lower
  })

  it('computes the blocked band, cleared level and approach clearance', () => {
    const pen = one(s, 1500, 'PEN1')!
    expect(pen.clearedLevel).toBe(7000)
    expect([pen.blockLow, pen.blockHigh]).toEqual([7000, 9000])
    const dsc = one(s, 1500, 'DSC1')!
    expect(dsc.altitude).toBeCloseTo(4000, 0)
    expect([Math.round(dsc.blockLow), Math.round(dsc.blockHigh)]).toEqual([4000, 6000]) // cleared 6000 is above the current 4000
    const lvl = one(s, 1500, 'LVL1')!
    expect([lvl.blockLow, lvl.blockHigh]).toEqual([7000, 7100])
    const clb = one(s, 1500, 'CLB1')!
    expect(clb.clearedLevel).toBeUndefined()
    expect(clb.blockLow).toBe(clb.blockHigh)
    const app = one(s, 1500, 'APP1')!
    expect(app.approachCleared).toBe(true)
    expect(app.clearedLevel).toBeUndefined()
    expect(app.blockLow).toBe(4000)
  })

  it('uses pressure altitude when known (cleared levels are flight levels) and true altitude otherwise', () => {
    // true altitude reads 200 ft above the pressure altitude: a level aircraft at FL070 cleared FL070
    const mkp = (id: string, cs: string, pa?: (t: number) => number) =>
      mkTrack({ id, callsign: cs, from: 1000, to: 2000, dist: () => 5, alt: () => 7200, pa })
    const sp = session(
      [mkp('K#1', 'KNW1', () => 7000), mkp('U#1', 'UNK1')],
      [hold('KNW1', 'K#1', 1000), hold('UNK1', 'U#1', 1000)],
      [ta('KNW1', 'K#1', 1000, 7000), ta('UNK1', 'U#1', 1000, 7000)],
    )
    const k = one(sp, 1500, 'KNW1')!
    expect(k.altitude).toBe(7000)
    expect(k.trueAltitude).toBe(7200)
    expect(k.vertical).toBe('level') // 0 ft from the cleared level
    expect([k.blockLow, k.blockHigh]).toEqual([7000, 7000])
    const u = one(sp, 1500, 'UNK1')!
    expect(u.altitude).toBe(7200)
    expect(u.vertical).toBe('level') // within the 200 ft tolerance
    expect([u.blockLow, u.blockHigh]).toEqual([7000, 7200])
    // level groups follow the pressure altitude: 6,600 true would round to 7,000 but 6,400 pressure rounds to 6,000
    const g = levelGroups([{ ...k, altitude: 6400, trueAltitude: 6600 }])
    expect(g[0].level).toBe(6000)
  })

  it('uses the latest cleared level at or before the time, and 0 clears it', () => {
    const t = mk('X#1', 'XXX1', () => 8000)
    const sx = session([t], [hold('XXX1', 'X#1', 1000)], [ta('XXX1', 'X#1', 1000, 6000), ta('XXX1', 'X#1', 1200, 0)])
    expect(one(sx, 1100, 'XXX1')!.clearedLevel).toBe(6000)
    expect(one(sx, 1200, 'XXX1')!.clearedLevel).toBeUndefined()
  })

  it('groups aircraft by rounded level, highest first', () => {
    const list = only(s, 1500, [def()])
    const groups = levelGroups(list)
    expect(groups.map((g) => g.level)).toEqual([...groups.map((g) => g.level)].sort((a, b) => b - a))
    expect(groups.flatMap((g) => g.aircraft)).toHaveLength(list.length)
    expect(levelGroups(list.filter((a) => a.callsign === 'LVL1' || a.callsign === 'PEN1'))[1].aircraft[0].callsign).toBe('LVL1')
    const same = levelGroups([{ ...list[0], altitude: 6900 }, { ...list[1], altitude: 7100 }, { ...list[2], altitude: 8000 }])
    expect(same.map((g) => [g.level, g.aircraft.length])).toEqual([[8000, 1], [7000, 2]])
    expect(levelGroups([{ ...list[0], altitude: 6200 }, { ...list[1], altitude: 5900 }], 500).map((g) => g.level)).toEqual([6000, 6000].slice(0, 1))
  })
})

describe('conflicts', () => {
  const mk = (id: string, cs: string, alt: number) => mkTrack({ id, callsign: cs, from: 1000, to: 2000, dist: () => 5, alt: () => alt })
  const base = (ts: AircraftTrack[], levels: ClearedLevelEvent[] = [], extra: HoldEvent[] = []) =>
    session(ts, [...ts.map((t) => hold(t.callsign, t.id, 1000)), ...extra], levels)

  it('flags aircraft whose blocked bands are closer than 1000 ft, including identical levels', () => {
    const s = base([mk('1#1', 'AAA', 7000), mk('2#1', 'BBB', 7000), mk('3#1', 'CCC', 8500), mk('4#1', 'DDD', 10000)])
    const r = Object.fromEntries(only(s, 1500, [def()]).map((a) => [a.callsign, a.conflict]))
    expect(r).toEqual({ AAA: true, BBB: true, CCC: false, DDD: false })
  })

  it('1000 ft apart is not a conflict; 999 ft is', () => {
    expect(only(base([mk('1#1', 'AAA', 7000), mk('2#1', 'BBB', 8000)]), 1500, [def()]).some((a) => a.conflict)).toBe(false)
    expect(only(base([mk('1#1', 'AAA', 7000), mk('2#1', 'BBB', 7999)]), 1500, [def()]).every((a) => a.conflict)).toBe(true)
  })

  it('a cleared level sweeps a band: a descending aircraft conflicts with a lower one it will cross', () => {
    const s = base([mk('1#1', 'HIGH', 12000), mk('2#1', 'LOW', 8000)], [ta('HIGH', '1#1', 1000, 7000)])
    expect(only(s, 1500, [def()]).every((a) => a.conflict)).toBe(true)
  })

  it('approaching aircraft do not take part in conflicts', () => {
    const far = (id: string, cs: string) => mkTrack({ id, callsign: cs, from: 1000, to: 2000, dist: () => 40, alt: () => 7000 })
    const snap = only(base([far('1#1', 'AAA'), far('2#1', 'BBB')]), 1500, [def()])
    expect(snap.every((a) => a.column === 'approaching')).toBe(true)
    expect(snap.some((a) => a.conflict)).toBe(false)
  })

  it('aircraft at different fixes never conflict; leaving aircraft do not take part', () => {
    const two = session([mk('1#1', 'AAA', 7000), mk('2#1', 'BBB', 7000)], [hold('AAA', '1#1', 1000, 'ONE'), hold('BBB', '2#1', 1000, 'TWO')])
    expect(holdSnapshotAt(two, 1500).flatMap((x) => x.aircraft).some((a) => a.conflict)).toBe(false)
    const lv = base([mk('1#1', 'AAA', 7000), mk('2#1', 'BBB', 7000)], [], [cancel('BBB', '2#1', 1400)])
    const snap = only(lv, 1450)
    expect(snap.find((a) => a.callsign === 'BBB')!.column).toBe('leaving')
    expect(snap.some((a) => a.conflict)).toBe(false)
  })
})

describe('snapshots and summaries', () => {
  const t2 = mkTrack({ id: 'B#1', callsign: 'BBB1', from: 1000, to: 3000, dist: () => 20, alt: () => 9000 })
  const s = session(
    [A, t2],
    [hold('AAA1', 'A#1', 1100), hold('BBB1', 'B#1', 1200), cancel('BBB1', 'B#1', 1900), hold('AAA1', 'A#1', 2500, 'OTHER'), eat('BBB1', 'B#1', 2000, '1900')],
  )

  it('groups by fix, attaches definitions and orders aircraft by altitude', () => {
    const defs = [def(), def({ id: 'ABCDE:15000', minAlt: 15000, maxAlt: 19000 })]
    const snap = holdSnapshotAt(s, 1500, defs)
    expect(snap).toHaveLength(1)
    expect(snap[0].fix).toBe('ABCDE')
    expect(snap[0].definitions.map((d) => d.id)).toEqual(['ABCDE:3500', 'ABCDE:15000'])
    expect(snap[0].aircraft.map((a) => a.callsign)).toEqual(['BBB1', 'AAA1']) // 9000 before 8000
    expect(holdSnapshotAt(s, 1500)[0].definitions).toEqual([])
  })

  it('summarises per fix: distinct tracks, first assignment, last activity', () => {
    expect(holdSummaries(s)).toEqual([
      { fix: 'ABCDE', aircraftCount: 2, firstAssigned: 1100, lastActivity: 2000 },
      { fix: 'OTHER', aircraftCount: 1, firstAssigned: 2500, lastActivity: 2500 },
    ])
    expect(holdSummaries(session([A], []))).toEqual([])
    const noData = session([A], [])
    delete noData.holdEvents
    expect(holdSnapshotAt(noData, 1500)).toEqual([])
    expect(holdSummaries(noData)).toEqual([])
  })

  it('is pure: the same result whatever order the times are asked in, and it never mutates the session', () => {
    const defs = [def()]
    const times = [1100, 1250, 1340, 1500, 1700, 1950, 2100, 2600]
    const forward = times.map((t) => JSON.stringify(holdSnapshotAt(s, t, defs)))
    const shuffled = [...times].reverse().map((t) => JSON.stringify(holdSnapshotAt(s, t, defs)))
    expect(shuffled.reverse()).toEqual(forward)
    const copy = JSON.stringify(s)
    holdSnapshotAt(s, 1500, defs)
    expect(JSON.stringify(s)).toBe(copy)
  })

  it('is fast (cached indices): thousands of calls in well under a second', () => {
    holdSnapshotAt(s, 1500, [def()])
    const t0 = performance.now()
    for (let i = 0; i < 2000; i++) holdSnapshotAt(s, 1000 + (i % 1500), [def()])
    expect(performance.now() - t0).toBeLessThan(1000)
  })
})

describe('transition altitude', () => {
  // true altitude 3000 ft with pressure altitude 2700 (low QNH): "cleared 3000" is an altitude -> level
  const mkp = (id: string, cs: string) => mkTrack({ id, callsign: cs, from: 1000, to: 2000, dist: () => 5, alt: () => 3000, pa: () => 2700 })
  it('below the transition altitude the cleared level is compared with TRUE altitude', () => {
    const s = session([mkp('Q#1', 'QNH1')], [hold('QNH1', 'Q#1', 1000)], [ta('QNH1', 'Q#1', 1000, 3000)])
    const q = one(s, 1500, 'QNH1')!
    expect(q.vertical).toBe('level')
    expect([q.blockLow, q.blockHigh]).toEqual([3000, 3000])
  })
  it('at/above the transition altitude pressure altitude is used (default 5000, configurable)', () => {
    const s = session([mkp('Q#1', 'QNH1')], [hold('QNH1', 'Q#1', 1000)], [ta('QNH1', 'Q#1', 1000, 3000)])
    const q = one(s, 1500, 'QNH1', undefined, { transitionAltitude: 3000 })!
    expect(q.vertical).toBe('climb') // 3000 cleared vs 2700 pressure
    expect([q.blockLow, q.blockHigh]).toEqual([2700, 3000])
  })
})
