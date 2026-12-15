// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { DEFAULT_STALE_SECONDS, flightPlanAt, formatTime, getAircraftAtTime, lastPointAtOrBefore } from './playback'
import { compactTrack, expandTrack } from './trackCodec'
import { parseRecordingText } from './parser'
import { expandSession } from './trackCodec'
import type { AircraftTrack, FlightPlanRevision, Session, TrackPoint } from './types'

function pt(time: number, lat: number, lon: number, extra: Partial<TrackPoint> = {}): TrackPoint {
  return { time, lat, lon, altitude: 1000, speed: 100, heading: 90, source: 'standard', ...extra }
}
function track(id: string, points: TrackPoint[], extra: Partial<AircraftTrack> = {}): AircraftTrack {
  return { id, callsign: id.split('#')[0], points, ...extra }
}
function session(...tracks: AircraftTrack[]): Session {
  return {
    id: 's',
    name: 's',
    importedAt: 0,
    startTime: 0,
    endTime: 1000,
    aircraftCount: tracks.length,
    reportCount: 0,
    tracks,
    diagnostics: { totalMessages: 0, positionReports: 0, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
  }
}
const at = (s: Session, t: number, interp = true, trail = 0) => getAircraftAtTime(s, t, interp, trail)

describe('presence', () => {
  const s = session(track('A#1', [pt(100, 55, 12), pt(105, 55.1, 12), pt(110, 55.2, 12)]))

  it('is absent before the first report and after last report + stale timeout', () => {
    expect(at(s, 99)).toHaveLength(0)
    expect(at(s, 100)).toHaveLength(1)
    expect(at(s, 110)).toHaveLength(1)
    expect(at(s, 110 + DEFAULT_STALE_SECONDS)).toHaveLength(1)
    expect(at(s, 110 + DEFAULT_STALE_SECONDS + 1)).toHaveLength(0)
  })

  it('holds the last position while stale and honours a custom timeout', () => {
    const held = at(s, 120)[0]
    expect(held.lat).toBe(55.2)
    expect(getAircraftAtTime(s, 120, true, 0, { staleSeconds: 5 })).toHaveLength(0)
    expect(getAircraftAtTime(s, 114, true, 0, { staleSeconds: 5 })).toHaveLength(1)
  })

  it('disappears at the disconnect time even inside the stale window', () => {
    const d = session(track('A#1', [pt(100, 55, 12), pt(110, 55.2, 12)], { endTime: 112 }))
    expect(at(d, 112)).toHaveLength(1)
    expect(at(d, 113)).toHaveLength(0)
  })

  it('returns [] for non-finite time and for tracks without points', () => {
    expect(at(s, NaN)).toEqual([])
    expect(at(session(track('E#1', [])), 5)).toEqual([])
  })

  it('never shows two tracks of a reconnected callsign at the same time', () => {
    const r = session(
      track('X#1', [pt(0, 55, 12), pt(10, 55.1, 12)], { endTime: 12 }),
      track('X#2', [pt(200, 56, 13), pt(210, 56.1, 13)]),
    )
    expect(at(r, 5).map((a) => a.trackId)).toEqual(['X#1'])
    expect(at(r, 100)).toHaveLength(0)
    expect(at(r, 205).map((a) => a.trackId)).toEqual(['X#2'])
  })
})

describe('reconnect handover and trail window', () => {
  it('hides the old track at endTime when a successor of the same callsign starts at or before it', () => {
    const r = session(
      track('N#1', [pt(100, 55, 12), pt(108, 55.1, 12)], { endTime: 110 }),
      track('N#2', [pt(110, 56, 13), pt(120, 56.1, 13)]),
    )
    expect(at(r, 109).map((a) => a.trackId)).toEqual(['N#1'])
    expect(at(r, 110).map((a) => a.trackId)).toEqual(['N#2'])
    expect(at(r, 111).map((a) => a.trackId)).toEqual(['N#2'])
  })

  it('keeps the inclusive endTime without a successor (final report in the #DP second)', () => {
    const d = session(track('A#1', [pt(100, 55, 12), pt(112, 55.2, 12)], { endTime: 112 }))
    expect(at(d, 112).map((a) => a.trackId)).toEqual(['A#1'])
    const later = session(track('A#1', [pt(100, 55, 12), pt(112, 55.2, 12)], { endTime: 112 }), track('A#2', [pt(300, 1, 1)]))
    expect(at(later, 112).map((a) => a.trackId)).toEqual(['A#1'])
  })

  it('trail window is (time - trail, time]: a point exactly at time - trail is excluded', () => {
    const s = session(track('T#1', [pt(40, 55, 12), pt(45, 55.1, 12), pt(50, 55.2, 12)]))
    expect(at(s, 50, false, 10)[0].trail).toEqual([[55.1, 12], [55.2, 12]])
    expect(at(s, 50, false, 11)[0].trail).toEqual([[55, 12], [55.1, 12], [55.2, 12]])
  })
})

describe('deterministic seeking', () => {
  it('returns identical results regardless of the order/direction of queries', () => {
    const real = expandSession(
      parseRecordingText(
        Array.from({ length: 120 }, (_, i) => {
          const t = 36000 + i * 5
          const clock = `${String(Math.floor(t / 3600)).padStart(2, '0')}:${String(Math.floor((t % 3600) / 60)).padStart(2, '0')}:${String(t % 60).padStart(2, '0')}`
          return `[${clock} >>>> X]\n@N:AB${i % 3}:7000:1:${55 + i * 0.001}:12:${1000 + i}:${100 + i}:${(i * 8) << 2}:-1\n`
        }).join(''),
        { id: 'r', name: 'r', importedAt: 0 },
      ),
    )
    const times = Array.from({ length: 200 }, (_, i) => 35990 + ((i * 37) % 700) + (i % 2 ? 0.5 : 0))
    const forward = [...times].sort((a, b) => a - b).map((t) => [t, getAircraftAtTime(real, t, true, 30)] as const)
    const shuffled = [...times].reverse().map((t) => [t, getAircraftAtTime(real, t, true, 30)] as const)
    const byTime = new Map(forward.map(([t, v]) => [t, JSON.stringify(v)]))
    for (const [t, v] of shuffled) expect(JSON.stringify(v)).toBe(byTime.get(t))
    // and repeated calls are stable
    expect(JSON.stringify(getAircraftAtTime(real, 36100, true, 30))).toBe(JSON.stringify(getAircraftAtTime(real, 36100, true, 30)))
  })

  it('does not mutate the session', () => {
    const s = session(track('A#1', [pt(0, 55, 12), pt(10, 55.1, 12)]))
    const before = JSON.stringify(s)
    getAircraftAtTime(s, 5, true, 60)
    expect(JSON.stringify(s)).toBe(before)
  })
})

describe('same-second reports', () => {
  const s = session(track('A#1', [pt(100, 55.0, 12), pt(100, 55.1, 12), pt(100, 55.2, 12), pt(105, 55.5, 12)]))

  it('uses the last report in file order at that second, with no NaN from zero-length segments', () => {
    const a = at(s, 100)[0]
    expect(a.lat).toBe(55.2)
    expect(Number.isFinite(a.heading)).toBe(true)
  })

  it('interpolates from the last same-second report towards the next second', () => {
    expect(at(s, 102.5)[0].lat).toBeCloseTo(55.35, 9)
  })

  it('keeps all same-second positions in the trail, in order', () => {
    expect(at(s, 100, true, 10)[0].trail).toEqual([
      [55.0, 12],
      [55.1, 12],
      [55.2, 12],
    ])
  })
})

describe('interpolation', () => {
  it('interpolates position, altitude, speed linearly', () => {
    const s = session(track('A#1', [pt(0, 55, 12, { altitude: 1000, speed: 100 }), pt(10, 56, 14, { altitude: 2000, speed: 200 })]))
    const a = at(s, 5)[0]
    expect(a).toMatchObject({ lat: 55.5, lon: 13, altitude: 1500, speed: 150 })
    const q = at(s, 2.5)[0]
    expect(q.lat).toBeCloseTo(55.25, 12)
  })

  it('takes the shortest arc for heading and normalises into [0,360)', () => {
    const s = session(track('A#1', [pt(0, 55, 12, { heading: 350 }), pt(10, 55, 12, { heading: 10 })]))
    expect(at(s, 5)[0].heading).toBeCloseTo(0, 9)
    expect(at(s, 2.5)[0].heading).toBeCloseTo(355, 9)
    expect(at(s, 7.5)[0].heading).toBeCloseTo(5, 9)
    const rev = session(track('A#1', [pt(0, 55, 12, { heading: 10 }), pt(10, 55, 12, { heading: 350 })]))
    expect(at(rev, 2.5)[0].heading).toBeCloseTo(5, 9)
    expect(at(rev, 5)[0].heading).toBeCloseTo(0, 9)
  })

  it('crosses the antimeridian the short way', () => {
    const s = session(track('A#1', [pt(0, 0, 179), pt(10, 0, -179)]))
    expect(Math.abs(at(s, 5)[0].lon)).toBeCloseTo(180, 9)
    expect(at(s, 7.5)[0].lon).toBeCloseTo(-179.5, 9)
  })

  it('holds the previous point when interpolation is off (step playback)', () => {
    const s = session(track('A#1', [pt(0, 55, 12), pt(10, 56, 14)]))
    expect(at(s, 9.9, false)[0].lat).toBe(55)
    expect(at(s, 10, false)[0].lat).toBe(56)
  })

  it('returns exactly the report values at report times', () => {
    const s = session(track('A#1', [pt(0, 55, 12, { altitude: 1234 }), pt(10, 56, 14)]))
    const a = at(s, 0)[0]
    expect(a).toMatchObject({ lat: 55, lon: 12, altitude: 1234 })
  })

  it('squawk and flags come from the preceding report (stepwise)', () => {
    const s = session(track('A#1', [pt(0, 55, 12, { squawk: '1000' }), pt(10, 55.1, 12, { squawk: '7700' })]))
    expect(at(s, 5)[0].squawk).toBe('1000')
    expect(at(s, 10)[0].squawk).toBe('7700')
  })
})

describe('gaps', () => {
  const s = session(
    track('A#1', [
      pt(0, 55, 12),
      pt(5, 55.001, 12),
      pt(100, 56, 13, { breakBefore: true }),
      pt(105, 56.001, 13),
    ]),
  )

  it('never interpolates across a gap break: holds, then disappears after the stale timeout', () => {
    expect(at(s, 20)[0].lat).toBe(55.001)
    expect(at(s, 5 + DEFAULT_STALE_SECONDS)[0].lat).toBe(55.001)
    expect(at(s, 5 + DEFAULT_STALE_SECONDS + 1)).toHaveLength(0)
    expect(at(s, 99)).toHaveLength(0)
    expect(at(s, 100)[0].lat).toBe(56)
  })

  it('cuts the trail at the break so no line is drawn across the gap', () => {
    const trail = at(s, 105, true, 1000)[0].trail
    expect(trail).toEqual([
      [56, 13],
      [56.001, 13],
    ])
    const before = at(s, 5, true, 1000)[0].trail
    expect(before).toEqual([
      [55, 12],
      [55.001, 12],
    ])
  })
})

describe('trails', () => {
  const pts = Array.from({ length: 11 }, (_, i) => pt(i * 5, 55 + i * 0.01, 12))
  const s = session(track('A#1', pts))

  it('covers only the requested window and ends at the current position', () => {
    const t = at(s, 50, true, 12)[0].trail
    expect(t.map((p) => p[0])).toEqual([55.08, 55.09, 55.1].map((v) => expect.closeTo(v, 9)))
    expect(at(s, 50, true, 0)[0].trail).toEqual([])
    expect(at(s, 50, true, -5)[0].trail).toEqual([])
  })

  it('appends the interpolated current position when between reports', () => {
    const t = at(s, 47.5, true, 12)[0].trail
    expect(t[t.length - 1][0]).toBeCloseTo(55.095, 9)
    expect(t[t.length - 2][0]).toBeCloseTo(55.09, 9)
    const stepped = at(s, 47.5, false, 12)[0].trail
    expect(stepped[stepped.length - 1][0]).toBeCloseTo(55.09, 9)
  })

  it('collapses consecutive identical positions (parked aircraft)', () => {
    const parked = session(track('P#1', [pt(0, 55, 12), pt(1, 55, 12), pt(2, 55, 12), pt(60, 55, 12)]))
    expect(at(parked, 60, true, 100)[0].trail).toEqual([[55, 12]])
  })

  it('always includes the current point even when it is older than the trail window (stale hold)', () => {
    const t = at(s, 60, true, 5)[0].trail
    expect(t).toEqual([[expect.closeTo(55.1, 9), 12]])
  })
})

describe('flight plans over time', () => {
  const rev = (time: number, destination: string, message: 'FP' | 'AM' = 'FP'): FlightPlanRevision => ({ time, message, destination, departure: 'ENGM' })
  const tr = track('A#1', [pt(0, 55, 12), pt(1000, 56, 12)], {
    flightPlans: [rev(100, 'EKCH'), rev(500, 'EKAH', 'AM')],
    flightPlan: { destination: 'EKAH', departure: 'ENGM' },
  })
  const s = session(tr)

  it('exposes the revision effective at the time (not the final plan)', () => {
    expect(at(s, 300)[0].flightPlan).toEqual({ destination: 'EKCH', departure: 'ENGM' })
    expect(at(s, 500)[0].flightPlan?.destination).toBe('EKAH')
    expect(at(s, 900)[0].flightPlan?.destination).toBe('EKAH')
  })

  it('backfills the first seen revision before it was observed (documented assumption)', () => {
    expect(at(s, 10)[0].flightPlan?.destination).toBe('EKCH')
  })

  it('strips bookkeeping fields and falls back to the single flightPlan', () => {
    expect(flightPlanAt(tr, 300)).not.toHaveProperty('time')
    expect(flightPlanAt(track('B#1', [], { flightPlan: { destination: 'X' } }), 5)).toEqual({ destination: 'X' })
    expect(flightPlanAt(track('C#1', []), 5)).toBeUndefined()
    expect(at(session(track('C#1', [pt(0, 1, 1)])), 0)[0]).not.toHaveProperty('flightPlan')
  })
})

describe('helpers', () => {
  it('binary search returns the last index among equal times', () => {
    const p = [pt(1, 0, 0), pt(2, 0, 0), pt(2, 1, 0), pt(2, 2, 0), pt(3, 0, 0)]
    expect(lastPointAtOrBefore(p, 0.5)).toBe(-1)
    expect(lastPointAtOrBefore(p, 2)).toBe(3)
    expect(lastPointAtOrBefore(p, 2.9)).toBe(3)
    expect(lastPointAtOrBefore(p, 99)).toBe(4)
    expect(lastPointAtOrBefore([], 1)).toBe(-1)
  })

  it('formatTime renders the unwrapped log clock', () => {
    expect(formatTime(64909)).toBe('18:01:49')
    expect(formatTime(0)).toBe('00:00:00')
    expect(formatTime(86405)).toBe('00:00:05')
    expect(formatTime(86405, true)).toBe('00:00:05 +1d')
    expect(formatTime(64909, true)).toBe('18:01:49')
    expect(formatTime(75481.9)).toBe('20:58:01')
    expect(formatTime(-5)).toBe('00:00:00')
    expect(formatTime(Number.NaN)).toBe('--:--:--')
  })
})

describe('track codec', () => {
  it('round-trips points losslessly through the compact form', () => {
    const t = track(
      'A#1',
      [
        pt(1, 55.123456789, 12.987654321, { squawk: '0033', altitude: 18.58, speed: 12.345678901234, heading: 349.453125, source: 'fast' }),
        pt(2, -55, -179.99999, { breakBefore: true }),
        pt(3, 0, 0, { squawk: '7700' }),
      ],
      {
        endTime: 9,
        flightPlan: { destination: 'EKCH' },
        flightPlans: [{ time: 1, message: 'FP', destination: 'EKCH' }],
      },
    )
    const back = expandTrack(compactTrack(t))
    expect(back).toEqual(t)
    expect(back.points[0].squawk).toBe('0033')
    expect('squawk' in back.points[1]).toBe(false)
    expect('breakBefore' in back.points[0]).toBe(false)
  })
})

describe('pressure altitude in playback', () => {
  it('interpolates pressure altitude like altitude and holds it otherwise', () => {
    const s = session(track('A#1', [pt(0, 55, 12, { altitude: 1000, pressureAltitude: 900 }), pt(10, 56, 14, { altitude: 2000, pressureAltitude: 2100 })]))
    expect(at(s, 5)[0].pressureAltitude).toBe(1500)
    expect(at(s, 5, false)[0].pressureAltitude).toBe(900)
    expect(at(s, 10)[0].pressureAltitude).toBe(2100)
  })

  it('is undefined when unknown, and not invented across an unknown end', () => {
    const s = session(
      track('A#1', [pt(0, 55, 12), pt(10, 56, 14)]),
      track('B#1', [pt(0, 55, 12, { pressureAltitude: 500 }), pt(10, 56, 14)]),
    )
    const [a, b] = at(s, 5)
    expect('pressureAltitude' in a).toBe(false)
    expect(b.pressureAltitude).toBe(500)
  })

  it('round-trips through the compact form (NaN = unknown)', () => {
    const t = track('A#1', [pt(1, 55, 12, { pressureAltitude: 35998 }), pt(2, 55, 12)])
    const c = compactTrack(t)
    expect(c.pressureAltitude[0]).toBe(35998)
    expect(Number.isNaN(c.pressureAltitude[1])).toBe(true)
    expect(expandTrack(c)).toEqual(t)
    // a record saved before flight levels existed has no array at all
    const old: Partial<typeof c> = { ...c }
    delete old.pressureAltitude
    const back = expandTrack(old as typeof c)
    expect(back.points.every((p) => !('pressureAltitude' in p))).toBe(true)
  })
})

describe('smoothed vertical speed', () => {
  // Level at 10,000 ft, then a steady 1,200 ft/min descent from t=100 (100 ft per 5 s report), with one noisy report.
  const pts: TrackPoint[] = []
  for (let t = 60; t <= 200; t += 5) pts.push(pt(t, 55, 12, { altitude: t <= 100 ? 10000 : 10000 - (t - 100) * 20 }))
  pts.find((p) => p.time === 160)!.altitude -= 150
  const s = session(track('A#1', pts))

  it('averages over the last 30 s of reports up to the shown position', () => {
    const a = at(s, 200, false)[0]
    expect(a.smoothedVerticalSpeed).toBeCloseTo(-1200, 6)
    // Over one report segment the noisy report swings the rate from -3,000 to +600; the window barely moves.
    expect(at(s, 155, false)[0].verticalSpeed).toBeCloseTo(-3000, 6)
    expect(at(s, 160, false)[0].verticalSpeed).toBeCloseTo(600, 6)
    expect(at(s, 155, false)[0].smoothedVerticalSpeed).toBeCloseTo(-1200, 6)
    expect(at(s, 160, false)[0].smoothedVerticalSpeed).toBeCloseTo(-1500, 6)
  })

  it('ends at the interpolated position between reports', () => {
    const a = at(s, 197.5, true)[0]
    expect(a.altitude).toBeCloseTo(8050, 6)
    expect(a.smoothedVerticalSpeed).toBeCloseTo(-1200, 6)
  })

  it('includes the level part while the descent is younger than the window', () => {
    // At 110: 10,000 at 80 to 9,800 at 110 = -400 ft/min.
    expect(at(s, 110, false)[0].smoothedVerticalSpeed).toBeCloseTo(-400, 6)
  })

  it('is undefined with under 10 s of history and never spans a gap break', () => {
    const g = session(track('B#1', [pt(100, 55, 12, { altitude: 5000 }), pt(105, 55, 12, { altitude: 4900 }), pt(200, 55, 12, { altitude: 3000, breakBefore: true }), pt(205, 55, 12, { altitude: 2900 }), pt(215, 55, 12, { altitude: 2700 })]))
    expect(at(g, 105, false)[0].smoothedVerticalSpeed).toBeUndefined()
    expect(at(g, 205, false)[0].smoothedVerticalSpeed).toBeUndefined()
    expect(at(g, 215, false)[0].smoothedVerticalSpeed).toBeCloseTo(-1200, 6)
  })
})
