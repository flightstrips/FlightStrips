/** Aircraft-count profile of a session, for the strip above the timeline. */
export interface TrafficDensity {
  /** Session clock seconds covered by `bins[0]`. */
  start: number
  /** Width of one bin, seconds. */
  binSeconds: number
  /** Aircraft whose track overlaps each bin. */
  bins: number[]
  /** Largest bin value (0 for an empty session). */
  max: number
  /** Busiest window of `windowSeconds` (highest mean count); absent when there is no traffic. */
  peak?: { from: number; to: number; count: number }
}

const MAX_BINS = 400
const MIN_BIN_S = 60

/**
 * Bins the session into at most 400 slots (at least 60 s each) and counts the tracks that overlap every slot. The busiest
 * window is the run of slots spanning `windowSeconds` with the highest total; its `count` is the highest single slot in it.
 */
export function trafficDensity(
  spans: readonly { start: number; end: number }[],
  start: number,
  end: number,
  windowSeconds = 600,
): TrafficDensity | null {
  const duration = end - start
  if (!(duration > 0)) return null
  const binSeconds = Math.max(MIN_BIN_S, duration / MAX_BINS)
  const n = Math.max(1, Math.ceil(duration / binSeconds))
  const diff = new Array<number>(n + 1).fill(0)
  for (const s of spans) {
    if (s.end < start || s.start > end) continue
    const a = Math.min(n - 1, Math.max(0, Math.floor((s.start - start) / binSeconds)))
    const b = Math.min(n - 1, Math.max(0, Math.floor((Math.min(s.end, end) - start) / binSeconds)))
    diff[a]++
    diff[b + 1]--
  }
  const bins = new Array<number>(n)
  let run = 0
  let max = 0
  for (let i = 0; i < n; i++) {
    run += diff[i]
    bins[i] = run
    if (run > max) max = run
  }
  const out: TrafficDensity = { start, binSeconds, bins, max }
  if (max === 0) return out

  const w = Math.min(n, Math.max(1, Math.round(windowSeconds / binSeconds)))
  let sum = 0
  for (let i = 0; i < w; i++) sum += bins[i]
  let best = sum
  let bestAt = 0
  for (let i = w; i < n; i++) {
    sum += bins[i] - bins[i - w]
    if (sum > best) {
      best = sum
      bestAt = i - w + 1
    }
  }
  let count = 0
  for (let i = bestAt; i < bestAt + w; i++) count = Math.max(count, bins[i])
  out.peak = { from: start + bestAt * binSeconds, to: Math.min(end, start + (bestAt + w) * binSeconds), count }
  return out
}
