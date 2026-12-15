import { describe, expect, it } from 'vitest'
import { evaluateCore, distanceNm } from './rules'
import { candidatePairs, scanSession } from './scan'
import { ac } from './testUtil'
import type { SepAircraft } from './types'

/** Two aircraft on the same level: A stationary-ish at origin, B passing by with given miss distance per time. */
function crossing(distanceAt: (t: number) => number | null, level = (_t: number) => 20000) {
  return (t: number): SepAircraft[] => {
    const d = distanceAt(t)
    const out = [ac('A', { level: level(t), speed: 0 })]
    if (d !== null) out.push(ac('B', { east: d, level: 20000, heading: 270, speed: 0, wake: 'M' }))
    return out
  }
}

describe('scanSession', () => {
  it('merges consecutive infringing samples into one event with the closest point', async () => {
    // infringement (dist < 5) for t = 100..150 (11 samples), closest at 125
    const statesAt = crossing((t) => (t >= 100 && t <= 150 ? 1 + Math.abs(t - 125) / 10 : 20))
    const r = await scanSession({ startTime: 0, endTime: 300 }, { statesAt, stepSeconds: 5 })
    expect(r.events).toHaveLength(1)
    const e = r.events[0]
    expect(e).toMatchObject({ a: 'A', b: 'B', start: 100, end: 150, closestAt: 125, horizontalRule: 'horizontal-5nm', verticalRule: 'vertical-1000' })
    expect(e.minDistanceNm).toBeCloseTo(1, 1)
    expect(e.requiredHorizontalNm).toBe(5)
    expect(e.levelAtClosest).toBe(200)
    expect(e.assumed).toBe(false)
    expect(r.stepSeconds).toBe(5)
    expect(r.steps).toBe(61)
    expect(r.airborneMax).toBe(2)
  })

  it('gap tolerance: one missing sample merges, two split', async () => {
    const gap = (g: number[]) => crossing((t) => (t >= 100 && t <= 150 && !g.includes(t) ? 2 : 20))
    const one = await scanSession({ startTime: 0, endTime: 300 }, { statesAt: gap([125]), mergeGapSeconds: 10 })
    expect(one.events).toHaveLength(1)
    expect(one.events[0]).toMatchObject({ start: 100, end: 150 })
    const two = await scanSession({ startTime: 0, endTime: 300 }, { statesAt: gap([125, 130]), mergeGapSeconds: 10 })
    expect(two.events).toHaveLength(2)
    expect(two.events.map((e) => [e.start, e.end])).toEqual([
      [100, 120],
      [135, 150],
    ])
  })

  it('keeps a border conflict while one aircraft is inside and closes it when both leave', async () => {
    const statesAt = (t: number) => [
      ac('A', { lat: 55, lon: t === 10 ? 10.01 : 10 }),
      ac('B', { lat: 55, lon: 10.02 }),
    ]
    const r = await scanSession({ startTime: 0, endTime: 20 }, { statesAt, inAirspace: (a) => a.lon <= 10 })
    expect(r.events.map((e) => [e.start, e.end, e.closestAt])).toEqual([[0, 5, 0], [15, 20, 15]])
  })

  it('does not report close-but-ok pairs, ground traffic or same-callsign ghosts', async () => {
    const close = await scanSession({ startTime: 0, endTime: 60 }, { statesAt: () => [ac('A'), ac('B', { east: 5.5 })] })
    expect(close.events).toHaveLength(0)
    const ground = await scanSession({ startTime: 0, endTime: 60 }, { statesAt: () => [ac('A'), ac('B', { east: 1, airborne: false })] })
    expect(ground.events).toHaveLength(0)
    const ghost = await scanSession({ startTime: 0, endTime: 60 }, { statesAt: () => [ac('A'), ac('B', { east: 1, callsign: 'A' })] })
    expect(ghost.events).toHaveLength(0)
  })

  it('records the rules at the closest sample, assumed flag, and sorts events', async () => {
    const statesAt = (t: number): SepAircraft[] => [
      ac('Z1', { level: 36000, rvsm: undefined, pressureAltitude: t < 50 ? undefined : 36000 }),
      ac('Z2', { level: 35000, east: 1 }),
    ]
    const r = await scanSession({ startTime: 0, endTime: 100 }, { statesAt })
    expect(r.events).toHaveLength(1)
    expect(r.events[0]).toMatchObject({ verticalRule: 'vertical-2000-non-rvsm', requiredVerticalFt: 2000, assumed: true, levelAtClosest: 350 })
  })

  it('progress and abort', async () => {
    const seen: number[] = []
    await scanSession({ startTime: 0, endTime: 1000 }, { statesAt: () => [], onProgress: (f) => seen.push(f) })
    expect(seen[seen.length - 1]).toBe(1)
    expect(seen.length).toBeGreaterThan(5)
    expect(seen).toEqual([...seen].sort((a, b) => a - b))

    const ctl = new AbortController()
    let calls = 0
    const p = scanSession(
      { startTime: 0, endTime: 100000 },
      {
        statesAt: () => {
          if (++calls === 10) ctl.abort()
          return []
        },
        signal: ctl.signal,
      },
    )
    await expect(p).rejects.toMatchObject({ name: 'AbortError' })
    expect(calls).toBeLessThan(20)

    const pre = new AbortController()
    pre.abort()
    await expect(scanSession({ startTime: 0, endTime: 10 }, { statesAt: () => [], signal: pre.signal })).rejects.toMatchObject({ name: 'AbortError' })
  })
})

function rng(seed: number) {
  let s = seed >>> 0
  return () => {
    s = (s * 1664525 + 1013904223) >>> 0
    return s / 4294967296
  }
}

describe('grid pruning', () => {
  it('finds exactly the pairs brute force finds (random data, several latitudes)', () => {
    for (const [seed, lat0, spread] of [
      [1, 55, 4],
      [2, 0, 3],
      [3, 70, 6],
      [4, -45, 2],
    ] as const) {
      const rand = rng(seed)
      const list: SepAircraft[] = []
      for (let i = 0; i < 300; i++) {
        list.push(
          ac('T' + i, {
            lat: lat0 + (rand() - 0.5) * spread,
            lon: 10 + (rand() - 0.5) * spread * 2,
            level: 10000 + Math.floor(rand() * 40) * 1000,
          }),
        )
      }
      const maxNm = 9
      const brute = new Set<string>()
      for (let i = 0; i < list.length; i++) {
        for (let j = i + 1; j < list.length; j++) {
          if (distanceNm(list[i].lat, list[i].lon, list[j].lat, list[j].lon) < maxNm) brute.add(i + '|' + j)
        }
      }
      const grid = new Set(candidatePairs(list, maxNm).map(([i, j]) => i + '|' + j))
      expect(brute.size).toBeGreaterThan(20)
      for (const k of brute) expect(grid.has(k)).toBe(true)
    }
  })

  it('scan events equal a brute-force scan on random moving traffic', async () => {
    const rand = rng(42)
    const base = Array.from({ length: 80 }, (_, i) => ({
      id: 'R' + i,
      north: (rand() - 0.5) * 120,
      east: (rand() - 0.5) * 120,
      heading: rand() * 360,
      level: 20000 + Math.floor(rand() * 3) * 1000,
      wake: (['L', 'M', 'H', 'J'] as const)[Math.floor(rand() * 4)],
    }))
    const statesAt = (t: number) =>
      base.map((b) => {
        const d = (250 * t) / 3600
        const h = (b.heading * Math.PI) / 180
        return ac(b.id, { north: b.north + d * Math.cos(h), east: b.east + d * Math.sin(h), heading: b.heading, level: b.level, wake: b.wake })
      })
    const r = await scanSession({ startTime: 0, endTime: 600 }, { statesAt, stepSeconds: 10 })

    const expected = new Set<string>()
    for (let t = 0; t <= 600; t += 10) {
      const s = statesAt(t)
      for (let i = 0; i < s.length; i++) {
        for (let j = i + 1; j < s.length; j++) {
          const [a, b] = s[i].trackId < s[j].trackId ? [s[i], s[j]] : [s[j], s[i]]
          if (evaluateCore(a, b).status === 'infringement') expected.add(a.trackId + '|' + b.trackId)
        }
      }
    }
    const got = new Set(r.events.map((e) => e.a + '|' + e.b))
    expect(expected.size).toBeGreaterThan(0)
    expect(got).toEqual(expected)
  })
})

describe('merge gap and formation', () => {
  const gapped = (gapEnd: number) => crossing((t) => ((t >= 100 && t <= 120) || (t >= gapEnd && t <= gapEnd + 20) ? 2 : 20))
  it('default merge gap is 30 s: a 30 s hole merges, a 35 s hole splits', async () => {
    const merged = await scanSession({ startTime: 0, endTime: 400 }, { statesAt: gapped(150) })
    expect(merged.events).toHaveLength(1)
    expect(merged.events[0]).toMatchObject({ start: 100, end: 170 })
    const split = await scanSession({ startTime: 0, endTime: 400 }, { statesAt: gapped(155) })
    expect(split.events).toHaveLength(2)
  })
  it('mergeGapSeconds is configurable', async () => {
    const r = await scanSession({ startTime: 0, endTime: 400 }, { statesAt: gapped(150), mergeGapSeconds: 10 })
    expect(r.events).toHaveLength(2)
  })
  it('flags formation events (>= 70 % formation-like samples) but keeps them', async () => {
    const pair = (_t: number, headingB: number): SepAircraft[] => [
      ac('A', { speed: 250, heading: 90 }),
      ac('B', { east: 0.3, level: 10100, speed: 250, heading: headingB }),
    ]
    const form = await scanSession({ startTime: 0, endTime: 100 }, { statesAt: (t) => pair(t, 90) })
    expect(form.events).toHaveLength(1)
    expect(form.events[0].formation).toBe(true)
    // 4 of 21 samples formation-like only -> not flagged
    const mixed = await scanSession({ startTime: 0, endTime: 100 }, { statesAt: (t) => pair(t, t < 20 ? 90 : 150) })
    expect(mixed.events).toHaveLength(1)
    expect(mixed.events[0].formation).toBeUndefined()
  })
  it('jittered levels do not create events at exactly 1000 ft and report raw values', async () => {
    const r = await scanSession({ startTime: 0, endTime: 60 }, { statesAt: () => [ac('A', { pressureAltitude: 20000 }), ac('B', { east: 2, pressureAltitude: 20990, heading: 270 })] })
    expect(r.events).toHaveLength(0)
    const r2 = await scanSession({ startTime: 0, endTime: 60 }, { statesAt: () => [ac('A', { pressureAltitude: 20000 }), ac('B', { east: 2, pressureAltitude: 20890, heading: 270 })] })
    expect(r2.events[0]).toMatchObject({ verticalFtAtClosest: 900, rawVerticalFtAtClosest: 890 })
  })
})
