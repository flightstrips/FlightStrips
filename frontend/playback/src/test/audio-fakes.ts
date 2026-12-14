import type { EngineClock } from "@/lib/playback-engine"
import type { AudioBackend, PlayableBuffer, ScheduleRequest, ScheduledSource, SchedulerClock } from "@/audio/scheduler"
import type { ChunkRecord, StreamId } from "@/audio/types"

/** A deterministic world: one wall clock (ms), a rAF queue and interval timers, all advanced by `advance`. */
export class FakeWorld {
  timeMs = 0
  /**
   * Interval timers fire no more often than this (ms). A hidden Chromium page throttles timers to about 1 s while
   * requestAnimationFrame stops altogether; set 1000 (and `raf: false`) to model it. 0 = timers run on time.
   */
  timerFloorMs = 0
  private nextId = 1
  private raf = new Map<number, () => void>()
  private intervals: { id: number; fn: () => void; ms: number; next: number }[] = []

  readonly engineClock: EngineClock = {
    now: () => this.timeMs,
    raf: (cb) => {
      const id = this.nextId++
      this.raf.set(id, cb)
      return id
    },
    caf: (id) => void this.raf.delete(id),
  }

  readonly schedulerClock: SchedulerClock = {
    now: () => this.timeMs,
    setInterval: (fn, ms) => {
      const id = this.nextId++
      this.intervals.push({ id, fn, ms, next: this.timeMs + ms })
      return id
    },
    clearInterval: (h) => {
      this.intervals = this.intervals.filter((i) => i.id !== h)
    },
  }

  /**
   * Advance `totalMs` in frames. `frameMs` may be a function for jitter. `raf: false` freezes animation frames (a hidden
   * window) while timers keep running. `after` runs once per step, after rAF callbacks and timers.
   */
  advance(totalMs: number, opts: { frameMs?: number | (() => number); raf?: boolean; after?: () => void } = {}) {
    const end = this.timeMs + totalMs
    while (this.timeMs < end - 1e-9) {
      const dt = Math.min(typeof opts.frameMs === "function" ? opts.frameMs() : (opts.frameMs ?? 1000 / 60), end - this.timeMs)
      this.timeMs += dt
      for (const i of [...this.intervals]) {
        if (this.timerFloorMs > i.ms) {
          // A throttled timer runs once per (long) period however late it is; it does not catch up.
          if (i.next <= this.timeMs) {
            i.fn()
            i.next = this.timeMs + this.timerFloorMs
          }
        } else {
          while (i.next <= this.timeMs) {
            i.fn()
            i.next += i.ms
          }
        }
      }
      if (opts.raf !== false) {
        const cbs = [...this.raf.values()]
        this.raf.clear()
        cbs.forEach((cb) => cb())
      }
      opts.after?.()
    }
  }
}

/** Stand-in for `document` visibility: `set("hidden")` fires `visibilitychange` like a minimised or occluded window. */
export class FakeVisibility {
  visibilityState: string = "visible"
  private listeners = new Set<() => void>()
  addEventListener(_type: "visibilitychange", l: () => void) {
    this.listeners.add(l)
  }
  removeEventListener(_type: "visibilitychange", l: () => void) {
    this.listeners.delete(l)
  }
  set(state: "visible" | "hidden") {
    this.visibilityState = state
    this.listeners.forEach((l) => l())
  }
}

export interface FakeBuffer extends PlayableBuffer {
  readonly url: string
  readonly chunk: ChunkRecord | null
}

export interface FakeSource extends ScheduledSource {
  req: ScheduleRequest
  stoppedAt: number | null
}

/** Sample-accurate boundaries meet exactly; allow floating-point noise only. */
const OVERLAP_TOLERANCE_SEC = 0.001

/** In-memory AudioBackend. The audio clock is the world clock times (1 + skew). */
export class FakeBackend implements AudioBackend {
  state: "running" | "suspended" | "closed" = "running"
  /** Audio clock runs this much faster than the wall clock (0.0005 = 500 ppm). */
  skew = 0
  /** What the platform reports as the delay between rendering a sample and hearing it (seconds). Tests inject it. */
  outputLatencySec = 0
  /** Pairs of sources on the SAME stream that were audible at the same time. Must stay empty: that would be a double-play. */
  overlaps: string[] = []
  sources: FakeSource[] = []
  gains: Record<StreamId, number> = { rx: 1, tx: 1 }
  resumeCalls = 0
  loadCalls: string[] = []
  /** When true, `load` waits until `releaseLoads()`. */
  holdLoads = false
  failUrls = new Set<string>()
  private pending: { resolve: () => void }[] = []
  chunkByUrl = new Map<string, ChunkRecord>()

  constructor(private world: FakeWorld) {}

  get currentTime() {
    return (this.world.timeMs / 1000) * (1 + this.skew)
  }

  resume() {
    this.resumeCalls++
  }

  async load(url: string, signal: AbortSignal): Promise<PlayableBuffer> {
    this.loadCalls.push(url)
    if (this.holdLoads) await new Promise<void>((resolve) => this.pending.push({ resolve }))
    if (signal.aborted) throw new DOMException("aborted", "AbortError")
    if (this.failUrls.has(url)) throw new Error("decode failed")
    const chunk = this.chunkByUrl.get(url) ?? null
    return { durationSec: chunk ? chunk.durationMs / 1000 : 60, url, chunk } as FakeBuffer
  }

  releaseLoads() {
    const p = this.pending
    this.pending = []
    p.forEach((x) => x.resolve())
  }

  schedule(req: ScheduleRequest): ScheduledSource {
    const src: FakeSource = {
      req,
      stoppedAt: null,
      stop: () => {
        src.stoppedAt ??= this.currentTime
      },
    }
    // Two sources of one stream must never sound at once (a double-play is heard as an echo or a doubled level). Compare
    // against every earlier source on the stream, using when each one actually stops sounding.
    const span = (s: FakeSource) => ({ from: s.req.when, to: Math.min(s.req.when + s.req.durationSec / s.req.rate, s.stoppedAt ?? Infinity) })
    const mine = span(src)
    for (const other of this.sources) {
      if (other.req.stream !== req.stream) continue
      const o = span(other)
      const overlap = Math.min(mine.to, o.to) - Math.max(mine.from, o.from)
      if (overlap > OVERLAP_TOLERANCE_SEC) {
        this.overlaps.push(`${req.stream} ${other.req.chunk.path}@${o.from.toFixed(3)}-${o.to.toFixed(3)} overlaps ${req.chunk.path}@${mine.from.toFixed(3)}-${mine.to.toFixed(3)} by ${(overlap * 1000).toFixed(1)} ms`)
      }
    }
    this.sources.push(src)
    return src
  }

  setGain(stream: StreamId, gain: number) {
    this.gains[stream] = gain
  }

  /**
   * Capture-timeline position (ms) being RENDERED on `stream` at audio time `t`, or null when that stream is silent. What the
   * listener hears at `t` is the position rendered `outputLatencySec` earlier: see `heardAt`.
   */
  positionAt(stream: StreamId, t = this.currentTime): number | null {
    for (let i = this.sources.length - 1; i >= 0; i--) {
      const s = this.sources[i]
      if (s.req.stream !== stream) continue
      const end = Math.min(s.req.when + s.req.durationSec / s.req.rate, s.stoppedAt ?? Infinity)
      if (t >= s.req.when && t < end) return s.req.chunk.startMs + (s.req.offsetSec + (t - s.req.when) * s.req.rate) * 1000
    }
    return null
  }

  /** Capture position the listener hears on `stream` at audio time `t` (rendered `outputLatencySec` ago), or null when silent. */
  heardAt(stream: StreamId, t = this.currentTime): number | null {
    return this.positionAt(stream, t - this.outputLatencySec)
  }

  /** Sources that are audible now or will become audible (scheduled, not stopped). */
  liveSources(stream?: StreamId) {
    const t = this.currentTime
    return this.sources.filter((s) => (stream ? s.req.stream === stream : true) && s.stoppedAt === null && s.req.when + s.req.durationSec / s.req.rate > t)
  }
}
