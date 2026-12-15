/**
 * Query structure over a session's transmission intervals and capture gaps (PLY-02).
 *
 * All times are capture-timeline ms. Intervals still open (`endMs === null`) are closed at the session duration. Nothing
 * here touches audio: filtering by callsign or frequency only selects metadata (the RX track is a mixed signal).
 */
import type { Gap, Transmission } from "./types"

export interface Interval {
  t: Transmission
  startMs: number
  /** Resolved end (open intervals end at the session duration). */
  endMs: number
}

export interface GapInterval {
  gap: Gap
  startMs: number
  endMs: number
}

export interface OverlapRange {
  startMs: number
  endMs: number
  /** Number of intervals active at once (>= 2). */
  count: number
}

export interface LaneItem extends Interval {
  /** Sub-row inside its direction's lane; overlapping intervals get different rows. */
  row: number
}

export interface ActiveAt {
  rx: Transmission[]
  tx: Transmission[]
  /** At least two intervals are active (any direction). */
  overlap: boolean
}

/** Frequency in Hz -> "119.800". */
export function formatFrequency(hz: number): string {
  return (hz / 1_000_000).toFixed(3)
}

/** Callsign and frequency search. Accepts "SAS", "sas12", "119.8", "119.800" or "119800000". Empty matches everything. */
export function matchesQuery(t: Transmission, query: string): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  if (t.callsign?.toLowerCase().includes(q)) return true
  if (t.activeTransmitters?.some((c) => c.toLowerCase().includes(q))) return true
  if (/^[\d.]+$/.test(q)) {
    return t.frequenciesHz.some((hz) => formatFrequency(hz).startsWith(q) || String(hz).startsWith(q))
  }
  return false
}

export class TransmissionIndex {
  readonly durationMs: number
  /** Sorted by start, then end. */
  readonly items: readonly Interval[]
  readonly gaps: readonly GapInterval[]
  private readonly starts: number[]
  private readonly maxEndBefore: number[]
  private overlapCache: OverlapRange[] | null = null
  private laneCache = new Map<"RX" | "TX", { items: LaneItem[]; rows: number }>()

  constructor(transmissions: readonly Transmission[], gaps: readonly Gap[], durationMs: number) {
    this.durationMs = Math.max(0, durationMs)
    const items = transmissions
      .map((t): Interval => {
        const end = t.endMs ?? this.durationMs
        return { t, startMs: t.startMs, endMs: Math.max(t.startMs, end) }
      })
      .sort((a, b) => a.startMs - b.startMs || a.endMs - b.endMs)
    this.items = items
    this.starts = items.map((i) => i.startMs)
    // maxEndBefore[i] = greatest end among items[0..i]; lets activeAt stop scanning backwards early.
    let max = -Infinity
    this.maxEndBefore = items.map((i) => (max = Math.max(max, i.endMs)))
    this.gaps = gaps
      .map((g) => ({ gap: g, startMs: g.startMs, endMs: Math.max(g.startMs, g.endMs ?? this.durationMs) }))
      .sort((a, b) => a.startMs - b.startMs)
  }

  get isEmpty(): boolean {
    return this.items.length === 0
  }

  /** Index of the last item with start <= ms, or -1. */
  private lastStartAtOrBefore(ms: number): number {
    let lo = 0
    let hi = this.starts.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (this.starts[mid] <= ms) lo = mid + 1
      else hi = mid
    }
    return lo - 1
  }

  /** Intervals with start <= ms < end (an interval that ends exactly at `ms` is no longer active). */
  intervalsAt(ms: number): Interval[] {
    const out: Interval[] = []
    for (let i = this.lastStartAtOrBefore(ms); i >= 0; i--) {
      if (this.maxEndBefore[i] <= ms) break
      const it = this.items[i]
      if (it.endMs > ms) out.push(it)
    }
    return out.reverse()
  }

  activeAt(ms: number): ActiveAt {
    const active = this.intervalsAt(ms)
    return {
      rx: active.filter((i) => i.t.direction === "RX").map((i) => i.t),
      tx: active.filter((i) => i.t.direction === "TX").map((i) => i.t),
      overlap: active.length >= 2,
    }
  }

  /** The capture gap containing `ms`, if any (any stream). */
  gapAt(ms: number): GapInterval | undefined {
    return this.gaps.find((g) => ms >= g.startMs && ms < g.endMs)
  }

  /** Ranges where two or more intervals are active at the same time (merged, ascending). */
  overlaps(): OverlapRange[] {
    if (this.overlapCache) return this.overlapCache
    const events: { at: number; d: 1 | -1 }[] = []
    for (const i of this.items) {
      if (i.endMs <= i.startMs) continue
      events.push({ at: i.startMs, d: 1 }, { at: i.endMs, d: -1 })
    }
    events.sort((a, b) => a.at - b.at || a.d - b.d) // ends before starts at the same instant
    const out: OverlapRange[] = []
    let active = 0
    let from = 0
    let peak = 0
    for (const e of events) {
      const was = active
      active += e.d
      if (was < 2 && active >= 2) {
        from = e.at
        peak = active
      } else if (active >= 2) peak = Math.max(peak, active)
      else if (was >= 2 && active < 2 && e.at > from) out.push({ startMs: from, endMs: e.at, count: peak })
    }
    this.overlapCache = out
    return out
  }

  /** Greedy row assignment per direction so overlapping intervals are drawn on separate rows. */
  lane(direction: "RX" | "TX"): { items: LaneItem[]; rows: number } {
    const cached = this.laneCache.get(direction)
    if (cached) return cached
    const rowEnds: number[] = []
    const items: LaneItem[] = []
    for (const i of this.items) {
      if (i.t.direction !== direction) continue
      let row = rowEnds.findIndex((end) => end <= i.startMs)
      if (row < 0) {
        row = rowEnds.length
        rowEnds.push(i.endMs)
      } else rowEnds[row] = i.endMs
      items.push({ ...i, row })
    }
    const out = { items, rows: rowEnds.length }
    this.laneCache.set(direction, out)
    return out
  }

  /** First interval starting at or after `ms` (for "next transmission"). */
  nextStartAfter(ms: number): Interval | undefined {
    const i = this.lastStartAtOrBefore(ms)
    return this.items[i + 1]
  }
}

/**
 * The interval to jump to for a click at `ms` on the lanes: one that contains it, else the nearest start/end within
 * `toleranceMs` (short transmissions are only a pixel wide). Earlier start wins ties.
 */
export function intervalNear(index: TransmissionIndex, ms: number, toleranceMs: number): Interval | undefined {
  const inside = index.intervalsAt(ms)
  if (inside.length > 0) return inside[0]
  let best: Interval | undefined
  let bestDist = toleranceMs
  for (const i of index.items) {
    if (i.startMs - toleranceMs > ms) break
    const d = ms < i.startMs ? i.startMs - ms : ms - i.endMs
    if (d >= 0 && d <= bestDist) {
      best = i
      bestDist = d
    }
  }
  return best
}
