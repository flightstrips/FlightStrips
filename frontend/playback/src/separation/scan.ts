/**
 * Background scan: sample the session every `stepSeconds`, prune pairs with a spatial grid, evaluate the
 * candidates and merge consecutive infringing samples of a pair into events.
 *
 * Decoupled from core: the caller injects `statesAt(time) => SepAircraft[]` (see states.ts for the core-backed one).
 * Pure, Node-runnable, no DOM APIs other than DOMException (AbortError, like core).
 */
import { DEFAULT_MARGINS, evaluateCore, formationSample, pairLevels } from './rules.ts'
import type { AirspaceFilter } from './airspace.ts'
import type { SepAircraft, SepEvent, SepPairResult, SepScanResult, SepWarningMargins } from './types'

export interface SepScanOptions {
  /** All aircraft at a log time. Non-airborne ones are ignored. */
  statesAt: (time: number) => SepAircraft[]
  /** A pair is in scope if at least one aircraft is inside the selected airspace. */
  inAirspace?: AirspaceFilter
  /** Default 5. */
  stepSeconds?: number
  margins?: SepWarningMargins
  /** Fraction 0..1, called roughly every 1 %. */
  onProgress?: (fraction: number) => void
  signal?: AbortSignal
  /** Yield to the event loop at least this often so an abort message can arrive in a worker. Default 50 ms; 0 = never. */
  yieldEveryMs?: number
  /** Infringing samples of a pair at most this many seconds apart belong to one event. Default 30 (never below one step). */
  mergeGapSeconds?: number
  /** Override the scanned range (default session.startTime..endTime). */
  startTime?: number
  endTime?: number
}

/** Largest horizontal minimum that can ever apply (J -> L wake, 8 NM). */
const MAX_REQUIRED_NM = 8
export const MIN_GRID_CELL_NM = 10
export const DEFAULT_MERGE_GAP_S = 30
/** Share of an event's samples that must look like formation flight to flag it. */
export const FORMATION_SHARE = 0.7

function abortError(): Error {
  return new DOMException('Separation scan aborted', 'AbortError')
}

interface Open {
  a: SepAircraft
  b: SepAircraft
  start: number
  lastInfr: number
  best: SepPairResult
  bestAt: number
  bestLevel: number
  assumed: boolean
  samples: number
  formationSamples: number
}

/**
 * Candidate pairs (indices into `list`) that could be within `maxNm` of each other, via a hash grid.
 * Conservative: x is scaled by cos(max |lat|) so projected distance never exceeds the true distance, hence no pair
 * closer than `maxNm` (true) is missed. Exported for tests (compared against brute force).
 */
export function candidatePairs(list: readonly SepAircraft[], maxNm: number, cellNm: number = Math.max(MIN_GRID_CELL_NM, maxNm)): [number, number][] {
  const out: [number, number][] = []
  const n = list.length
  if (n < 2) return out
  let maxLat = 0
  for (let i = 0; i < n; i++) maxLat = Math.max(maxLat, Math.abs(list[i].lat))
  const kx = 60 * Math.max(0.01, Math.cos((maxLat * Math.PI) / 180))
  const xs = new Float64Array(n)
  const ys = new Float64Array(n)
  const cx = new Int32Array(n)
  const cy = new Int32Array(n)
  const cells = new Map<number, number[]>()
  const STRIDE = 1 << 20
  for (let i = 0; i < n; i++) {
    xs[i] = list[i].lon * kx
    ys[i] = list[i].lat * 60
    cx[i] = Math.floor(xs[i] / cellNm)
    cy[i] = Math.floor(ys[i] / cellNm)
    const key = cx[i] * STRIDE + cy[i]
    const bucket = cells.get(key)
    if (bucket) bucket.push(i)
    else cells.set(key, [i])
  }
  const lim2 = maxNm * maxNm
  for (let i = 0; i < n; i++) {
    for (let dx = -1; dx <= 1; dx++) {
      for (let dy = -1; dy <= 1; dy++) {
        const bucket = cells.get((cx[i] + dx) * STRIDE + (cy[i] + dy))
        if (!bucket) continue
        for (let q = 0; q < bucket.length; q++) {
          const j = bucket[q]
          if (j <= i) continue
          const ddx = xs[i] - xs[j]
          const ddy = ys[i] - ys[j]
          if (ddx * ddx + ddy * ddy <= lim2) out.push([i, j])
        }
      }
    }
  }
  return out
}

function finish(o: Open): SepEvent {
  const r = o.best
  const ev: SepEvent = {
    id: `${o.a.trackId}|${o.b.trackId}|${o.start}`,
    a: o.a.trackId,
    b: o.b.trackId,
    callsignA: o.a.callsign,
    callsignB: o.b.callsign,
    start: o.start,
    end: o.lastInfr,
    closestAt: o.bestAt,
    minDistanceNm: r.distanceNm,
    verticalFtAtClosest: r.verticalFt,
    ...(r.rawVerticalFt !== undefined ? { rawVerticalFtAtClosest: r.rawVerticalFt } : {}),
    requiredHorizontalNm: r.requiredHorizontalNm,
    requiredVerticalFt: r.requiredVerticalFt,
    horizontalRule: r.horizontalRule,
    verticalRule: r.verticalRule,
    levelAtClosest: Math.round(o.bestLevel / 100),
    assumed: o.assumed,
  }
  if (o.samples > 0 && o.formationSamples / o.samples >= FORMATION_SHARE) ev.formation = true
  if (r.wake) ev.wake = { leaderCat: r.wake.leaderCat, followerCat: r.wake.followerCat }
  if (r.finalRunway !== undefined && r.finalAirport !== undefined) {
    ev.finalAirport = r.finalAirport
    ev.finalRunway = r.finalRunway
  }
  return ev
}

/**
 * Scan a session. Events are returned sorted by start time. Rejects with an AbortError DOMException when `signal` aborts.
 * Same-callsign pairs (a ghost duplicate connection) are skipped.
 */
export async function scanSession(
  session: { startTime: number; endTime: number },
  options: SepScanOptions,
): Promise<SepScanResult> {
  const step = options.stepSeconds && options.stepSeconds > 0 ? options.stepSeconds : 5
  const margins = options.margins ?? DEFAULT_MARGINS
  const maxNm = MAX_REQUIRED_NM + Math.max(0, margins.horizontalNm)
  const cellNm = Math.max(MIN_GRID_CELL_NM, maxNm + 0.5)
  const start = options.startTime ?? session.startTime
  const end = options.endTime ?? session.endTime
  const yieldMs = options.yieldEveryMs ?? 50
  const signal = options.signal
  if (signal?.aborted) throw abortError()

  const open = new Map<string, Open>()
  const events: SepEvent[] = []
  const counts: number[] = []
  let pairSamples = 0
  let lastYield = performance.now()
  let lastPct = -1
  const total = Math.max(1, end - start)
  const mergeGap = options.mergeGapSeconds ?? DEFAULT_MERGE_GAP_S
  const gapLimit = Math.max(mergeGap, step) // consecutive samples always merge

  const close = (key: string, o: Open) => {
    events.push(finish(o))
    open.delete(key)
  }

  for (let t = start; t <= end; t += step) {
    if (signal?.aborted) throw abortError()
    const all = options.statesAt(t)
    const list: SepAircraft[] = []
    for (let i = 0; i < all.length; i++) if (all[i].airborne) list.push(all[i])
    counts.push(list.length)
    const scope = options.inAirspace
    const outside = scope && new Set(list.filter((a) => !scope(a, t)).map((a) => a.trackId))

    const cand = candidatePairs(list, maxNm, cellNm)
    for (let c = 0; c < cand.length; c++) {
      let a = list[cand[c][0]]
      let b = list[cand[c][1]]
      if (outside && outside.has(a.trackId) && outside.has(b.trackId)) continue
      if (a.callsign === b.callsign) continue
      if (a.aerodromeTraffic && b.aerodromeTraffic) continue // both on aerodrome business: not an en-route conflict
      if (a.trackId > b.trackId) {
        const x = a
        a = b
        b = x
      }
      const r = evaluateCore(a, b, margins)
      pairSamples++
      if (r.status !== 'infringement') continue
      const key = a.trackId + '|' + b.trackId
      const form = formationSample(r.distanceNm, r.verticalFt, a, b) ? 1 : 0
      const lv = pairLevels(a, b)
      const lower = Math.min(lv.a, lv.b)
      let o = open.get(key)
      if (o && t - o.lastInfr > gapLimit) {
        close(key, o)
        o = undefined
      }
      if (!o) {
        open.set(key, { a, b, start: t, lastInfr: t, best: r, bestAt: t, bestLevel: lower, assumed: r.assumed, samples: 1, formationSamples: form })
      } else {
        o.lastInfr = t
        o.samples++
        o.formationSamples += form
        o.a = a
        o.b = b
        if (r.assumed) o.assumed = true
        if (r.distanceNm < o.best.distanceNm) {
          o.best = r
          o.bestAt = t
          o.bestLevel = lower
        }
      }
    }
    // Close events that have been quiet for longer than the tolerance or have left the selected airspace.
    for (const [key, o] of open) {
      if (t - o.lastInfr > gapLimit || (outside && outside.has(o.a.trackId) && outside.has(o.b.trackId))) close(key, o)
    }

    if (options.onProgress) {
      const pct = Math.floor(((t - start) / total) * 100)
      if (pct !== lastPct) {
        lastPct = pct
        options.onProgress(Math.min(1, (t - start) / total))
      }
    }
    if (yieldMs > 0) {
      const now = performance.now()
      if (now - lastYield >= yieldMs) {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
        lastYield = performance.now()
        if (signal?.aborted) throw abortError()
      }
    }
  }
  for (const [key, o] of open) close(key, o)
  options.onProgress?.(1)

  events.sort((x, y) => x.start - y.start || (x.id < y.id ? -1 : 1))
  const sorted = counts.slice().sort((x, y) => x - y)
  return {
    events,
    stepSeconds: step,
    pairSamples,
    steps: counts.length,
    airborneMax: sorted.length ? sorted[sorted.length - 1] : 0,
    airborneMedian: sorted.length ? sorted[sorted.length >> 1] : 0,
  }
}
