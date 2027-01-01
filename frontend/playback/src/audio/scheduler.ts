/**
 * Audio scheduler: keeps RX/TX audio locked to the playback engine, which stays the single authoritative clock (PRD section 8).
 *
 * How it works
 *  - The engine tells us (via `update`) the radar time, whether it is playing/scrubbing and the speed. We convert radar time to
 *    capture time with the clock mapping and anchor a straight line between the AUDIO clock and the capture timeline:
 *
 *        captureMs(audioTime) = C0 + (audioTime - A0) * 1000 * rate
 *
 *    Every source is scheduled on that line with `AudioBufferSourceNode.start(when, offset)`-style calls, so chunk
 *    boundaries and segment boundaries are sample-accurate and gapless without any per-frame timing work.
 *  - Audio is scheduled in short segments (<= `segmentSec`) at most `lookaheadSec` ahead of the audio clock. A stalled
 *    engine therefore runs dry on its own within `lookaheadSec`, and the watchdog silences it sooner.
 *  - Each update compares where the engine says we are with where the anchored line says we are. Beyond `jumpMs` (seek, skip,
 *    chunk of lost frames) or beyond `driftToleranceMs` for `driftTicks` consecutive updates (sustained drift: clock skew, a
 *    clamped frame) the line is re-anchored at the engine position: stop everything, re-schedule from there.
 *  - The audio clock says when a sample is RENDERED; the listener hears it `outputLatencySec` later (the device's own
 *    estimate, `AudioContext.baseLatency + outputLatency`). Sources are therefore scheduled so that what is heard at a given
 *    moment is the capture position the radar shows at that moment, and drift is measured on the heard position.
 *  - Silent by construction when paused, scrubbing, faster than `MAX_AUDIBLE_SPEED`, stalled, hidden, blocked by the
 *    browser's autoplay policy, outside chunk coverage and in capture gaps (no chunk, nothing scheduled).
 *
 * Everything time- or platform-dependent is injected (`AudioBackend`, `SchedulerClock`), so tests drive it deterministically.
 */
import { engineToCaptureMs, type ClockMapping, CAPTURE_TIME_MAPPING, sameMapping } from "./clock-map"
import { DEFAULT_GAINS, MAX_AUDIBLE_SPEED, UnreadableChunkError, type AudioGains, type AudioTimeline, type ChunkRecord, type StreamId } from "./types"

/** A decoded chunk. Opaque to the scheduler apart from its length. */
export interface PlayableBuffer {
  readonly durationSec: number
}

export interface ScheduledSource {
  /** Stop now (the backend may apply a few ms of fade to avoid a click). Idempotent. */
  stop(): void
}

export interface ScheduleRequest {
  stream: StreamId
  buffer: PlayableBuffer
  /** Audio-clock time (seconds) at which playback begins. */
  when: number
  /** Position inside the buffer, seconds. */
  offsetSec: number
  /** Buffer seconds to play (wall time = durationSec / rate). */
  durationSec: number
  /** Playback rate: 1 = normal, 2 = double speed with pitch shift. */
  rate: number
  /** The chunk this buffer was decoded from (tests and diagnostics). */
  chunk: ChunkRecord
}

export interface AudioBackend {
  /** The audio clock, seconds. Advances only while audio is actually running. */
  readonly currentTime: number
  /**
   * Seconds between a sample being rendered at `currentTime` and the listener hearing it, as the platform reports it
   * (`baseLatency + outputLatency`; 0 where it reports nothing). The device's own estimate: it can be wrong, and a real
   * offset needs a hardware measurement. The scheduler clamps it to [0, 1].
   */
  readonly outputLatencySec: number
  readonly state: "running" | "suspended" | "closed"
  /** Ask the platform to start audio (autoplay policy). Call from a user gesture. */
  resume(): void | Promise<void>
  /** Fetch and decode one chunk, with `read` instead of a plain fetch if given. Rejects on failure or abort. */
  load(url: string, signal: AbortSignal, read?: (signal: AbortSignal) => Promise<ArrayBuffer>): Promise<PlayableBuffer>
  schedule(request: ScheduleRequest): ScheduledSource
  /** Linear gain 0..1 for a whole stream. */
  setGain(stream: StreamId, gain: number): void
}

export interface SchedulerClock {
  /** Wall time, ms (monotonic). Used for the stall watchdog and load retry only. */
  now(): number
  setInterval(fn: () => void, ms: number): unknown
  clearInterval(handle: unknown): void
}

export interface TransportInput {
  /** Engine time, seconds on the radar clock. */
  engineSeconds: number
  playing: boolean
  scrubbing: boolean
  speed: number
}

export type AudioReason = "no-session" | "playing" | "paused" | "scrubbing" | "speed" | "stalled" | "blocked"

export interface SchedulerStatus {
  reason: AudioReason
  /** Audio is being (or is about to be) played. */
  audible: boolean
  /** Effective playback rate while audible (otherwise the engine speed). */
  rate: number
  /** True when audio plays at a rate other than 1x: pitch shifted and unverified. */
  pitchShifted: boolean
  /** A chunk needed right now is still being fetched/decoded. */
  buffering: boolean
  /** Chunks that failed to load or decode since the session was set. */
  loadErrors: number
  lastLoadError: string | null
}

export interface SchedulerOptions {
  backend: AudioBackend
  clock: SchedulerClock
  /** How far ahead of the audio clock sources are scheduled, seconds. */
  lookaheadSec?: number
  /** Longest single scheduled source, seconds of audio time. */
  segmentSec?: number
  /** Drift (ms) that must persist for `driftTicks` updates before re-anchoring. */
  driftToleranceMs?: number
  driftTicks?: number
  /** Drift (ms) that re-anchors immediately (seek, skipped frames). */
  jumpMs?: number
  /** No engine tick for this long (ms) while playing: silence. */
  stallMs?: number
  /** Watchdog period, ms. */
  watchdogMs?: number
  /** Audio-clock lead between "now" and the first scheduled sample, seconds. */
  startLeadSec?: number
  /** Chunks starting within this much capture time ahead of the playhead are decoded in advance. */
  preloadAheadMs?: number
  /** Decoded chunks that ended more than this long ago are dropped. */
  keepBehindMs?: number
  /** Failed chunks are retried after this long, ms, unless they are unreadable for good. */
  retryMs?: number
}

const DEFAULTS = {
  lookaheadSec: 1,
  segmentSec: 0.5,
  driftToleranceMs: 80,
  driftTicks: 3,
  jumpMs: 250,
  stallMs: 250,
  watchdogMs: 100,
  startLeadSec: 0.06,
  preloadAheadMs: 20_000,
  keepBehindMs: 2_000,
  retryMs: 5_000,
}

/** Never schedule closer than this to the audio clock (it would start in the past). */
const MIN_LEAD_SEC = 0.02

interface Sync {
  /** Audio-clock anchor, seconds. */
  a0: number
  /** Capture-timeline anchor (the capture position at `a0`), ms. */
  c0: number
  rate: number
}

interface CacheEntry {
  chunk: ChunkRecord
  state: "loading" | "ready" | "failed"
  buffer?: PlayableBuffer
  abort: AbortController
  failedAt?: number
}

interface Live {
  stream: StreamId
  endAudio: number
  src: ScheduledSource
}

export class AudioScheduler {
  private readonly o: Required<Omit<SchedulerOptions, "backend" | "clock">> & Pick<SchedulerOptions, "backend" | "clock">
  private timeline: AudioTimeline | null = null
  private chunks: Record<StreamId, ChunkRecord[]> = { rx: [], tx: [] }
  private mapping: ClockMapping = CAPTURE_TIME_MAPPING
  private gains: AudioGains = DEFAULT_GAINS
  private cache = new Map<string, CacheEntry>()
  private live: Live[] = []
  private sync: Sync | null = null
  private cursor: Record<StreamId, number> = { rx: 0, tx: 0 }
  private driftCount = 0
  private lastInput: TransportInput | null = null
  private lastTickAt = 0
  private buffering = false
  /** Chunks that currently cannot be read, by path: a chunk retried every `retryMs` is still ONE unreadable chunk. */
  private failedPaths = new Set<string>()
  private lastLoadError: string | null = null
  private hidden = false
  private generation = 0
  private status: SchedulerStatus
  private listeners = new Set<() => void>()
  private watchdog: unknown
  private disposed = false

  constructor(opts: SchedulerOptions) {
    this.o = { ...DEFAULTS, ...opts }
    this.status = this.computeStatus("no-session", 1)
    this.applyGains()
    this.watchdog = this.o.clock.setInterval(() => this.checkStall(), this.o.watchdogMs)
  }

  // --- public API ---------------------------------------------------------------------------------

  getStatus = (): SchedulerStatus => this.status

  /** Decoded or in-flight chunks currently held (diagnostics; stays small by design). */
  get cachedChunks(): number {
    return this.cache.size
  }

  subscribe = (fn: () => void): (() => void) => {
    this.listeners.add(fn)
    return () => void this.listeners.delete(fn)
  }

  /**
   * Switch session (or close it with null): silence, forget everything decoded, ignore in-flight loads. More chunks of the
   * same session, one still being recorded, join what is playing without a break.
   */
  setTimeline(timeline: AudioTimeline | null) {
    const by = (s: StreamId) => (timeline?.chunks ?? []).filter((c) => c.stream === s).sort((a, b) => a.startMs - b.startMs)
    if (timeline && this.timeline?.sessionId === timeline.sessionId) {
      this.timeline = timeline
      this.chunks = { rx: by("rx"), tx: by("tx") }
      return
    }
    this.silence()
    this.abortAll()
    this.generation++
    this.timeline = timeline
    this.chunks = { rx: by("rx"), tx: by("tx") }
    this.failedPaths.clear()
    this.lastLoadError = null
    this.buffering = false
    this.publish(timeline ? "paused" : "no-session")
  }

  /**
   * The window became hidden (true) or visible again (false). A hidden WebView stops requestAnimationFrame, so the engine's
   * clock freezes while timers (the stall watchdog among them) are throttled to about 1 s: audio must stop at once instead of
   * running up to `lookaheadSec` past a frozen radar. While hidden every update is ignored; on return the next engine tick
   * re-anchors at the engine's real position.
   */
  setHidden(hidden: boolean) {
    if (this.disposed || hidden === this.hidden) return
    this.hidden = hidden
    const input = this.lastInput
    const running = !!input && input.playing && !input.scrubbing
    if (hidden) {
      this.silence()
      if (running) this.publish("stalled", input.speed)
    } else if (input) {
      // A running engine ticks again within one frame and that tick re-anchors at its real position: do not re-anchor at
      // the frozen time now. Otherwise (paused, scrubbing) there is nothing to wait for.
      if (running) this.publish("stalled", input.speed)
      else this.apply(input)
    }
  }

  /** The radar<->capture mapping changed (offset adjustment). Re-anchors immediately if audio is playing. */
  setMapping(mapping: ClockMapping) {
    if (sameMapping(mapping, this.mapping)) return
    this.mapping = mapping
    this.silence()
    if (this.lastInput) this.apply(this.lastInput)
  }

  setGains(gains: AudioGains) {
    this.gains = gains
    this.applyGains()
  }

  /** Engine tick or state change. Cheap: arithmetic, plus scheduling when a new segment is due. */
  update(input: TransportInput) {
    this.lastTickAt = this.o.clock.now()
    this.apply(input)
  }

  /** Where the listener is hearing the capture timeline now, ms (null when nothing is anchored). For diagnostics and tests. */
  get heardPositionMs(): number | null {
    const s = this.sync
    return s ? this.heardAt(s, this.o.backend.currentTime) : null
  }

  dispose() {
    if (this.disposed) return
    this.disposed = true
    this.o.clock.clearInterval(this.watchdog)
    this.silence()
    this.abortAll()
    this.listeners.clear()
  }

  // --- core ---------------------------------------------------------------------------------------

  private apply(input: TransportInput) {
    this.lastInput = input
    if (this.disposed) return
    const tl = this.timeline
    if (!tl) return this.publish("no-session")
    if (this.hidden && input.playing && !input.scrubbing) {
      // Frozen clock: nothing is scheduled. (Seeks while hidden are picked up by the first tick after the window returns.)
      this.silence()
      return this.publish("stalled", input.speed)
    }
    if (input.scrubbing) {
      this.silence()
      return this.publish("scrubbing")
    }
    if (!input.playing) {
      this.silence()
      this.publish("paused")
      this.preload(engineToCaptureMs(input.engineSeconds, this.mapping), 1)
      return
    }
    if (!(input.speed > 0) || input.speed > MAX_AUDIBLE_SPEED) {
      this.silence()
      return this.publish("speed", input.speed)
    }
    const b = this.o.backend
    if (b.state !== "running") {
      // Autoplay policy / device change: no audio clock to schedule on. Ask again; the next tick retries.
      this.silence()
      if (b.state === "suspended") void Promise.resolve(b.resume()).catch(() => undefined)
      return this.publish("blocked", input.speed)
    }

    const rate = input.speed
    const engineMs = engineToCaptureMs(input.engineSeconds, this.mapping)
    const now = b.currentTime
    const s = this.sync
    if (!s || s.rate !== rate) {
      this.anchor(engineMs, rate, now)
    } else {
      const drift = engineMs - this.heardAt(s, now)
      if (Math.abs(drift) > this.o.jumpMs) this.anchor(engineMs, rate, now)
      else if (Math.abs(drift) > this.o.driftToleranceMs) {
        if (++this.driftCount >= this.o.driftTicks) this.anchor(engineMs, rate, now)
      } else this.driftCount = 0
    }
    this.pump(now)
    this.publish("playing", rate)
  }

  /** Capture position being RENDERED at audio-clock time `audioT` (what `schedule` is aimed at). */
  private renderedAt(s: Sync, audioT: number): number {
    return s.c0 + (audioT - s.a0) * 1000 * s.rate
  }

  /** Capture position the listener HEARS at audio-clock time `audioNow`: what was rendered `outputLatencySec` ago. */
  private heardAt(s: Sync, audioNow: number): number {
    return this.renderedAt(s, audioNow - this.latencySec())
  }

  private latencySec(): number {
    const l = this.o.backend.outputLatencySec
    return Number.isFinite(l) ? Math.min(1, Math.max(0, l)) : 0
  }

  /**
   * (Re-)anchor the audio clock to the capture timeline at `captureMs`, dropping everything scheduled before. The first
   * sample is rendered at `now + lead` and heard `latency` later, so it must be the capture position the radar will show
   * then: `captureMs` advanced by lead + latency.
   */
  private anchor(captureMs: number, rate: number, now: number) {
    this.stopSources()
    const lead = this.o.startLeadSec
    this.sync = { a0: now + lead, c0: captureMs + (lead + this.latencySec()) * 1000 * rate, rate }
    this.cursor = { rx: this.sync.c0, tx: this.sync.c0 }
    this.driftCount = 0
  }

  private pump(now: number) {
    const s = this.sync
    if (!s) return
    this.pruneLive(now)
    const horizon = this.renderedAt(s, now + this.o.lookaheadSec)
    const floor = this.renderedAt(s, now + MIN_LEAD_SEC)
    let buffering = false
    for (const stream of ["rx", "tx"] as const) {
      let cur = Math.max(this.cursor[stream], floor)
      while (cur < horizon) {
        const chunk = this.chunkCovering(stream, cur)
        if (!chunk) {
          const next = this.chunkAfter(stream, cur)
          if (!next || next.startMs >= horizon) {
            cur = horizon
            break
          }
          cur = next.startMs // jump over the hole (a gap or silence between chunks)
          continue
        }
        const entry = this.ensure(chunk)
        if (entry.state === "loading") {
          buffering = true
          break
        }
        const chunkEnd = chunk.startMs + chunk.durationMs
        if (entry.state === "failed" || !entry.buffer) {
          cur = chunkEnd // unreadable chunk: stay silent for its span
          continue
        }
        const segEnd = Math.min(chunkEnd, cur + this.o.segmentSec * 1000 * s.rate)
        const offsetSec = (cur - chunk.startMs) / 1000
        const durationSec = Math.min((segEnd - cur) / 1000, entry.buffer.durationSec - offsetSec)
        if (durationSec > 0.0005) {
          const when = s.a0 + (cur - s.c0) / 1000 / s.rate
          const src = this.o.backend.schedule({ stream, buffer: entry.buffer, when, offsetSec, durationSec, rate: s.rate, chunk })
          this.live.push({ stream, endAudio: when + durationSec / s.rate, src })
        }
        cur = segEnd
      }
      this.cursor[stream] = cur
    }
    this.buffering = buffering
    this.preload(this.heardAt(s, now), s.rate)
  }

  // --- chunks and decoding ------------------------------------------------------------------------

  private chunkCovering(stream: StreamId, ms: number): ChunkRecord | undefined {
    const list = this.chunks[stream]
    let lo = 0
    let hi = list.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (list[mid].startMs <= ms) lo = mid + 1
      else hi = mid
    }
    const c = list[lo - 1]
    return c && ms < c.startMs + c.durationMs ? c : undefined
  }

  private chunkAfter(stream: StreamId, ms: number): ChunkRecord | undefined {
    return this.chunks[stream].find((c) => c.startMs > ms)
  }

  private ensure(chunk: ChunkRecord): CacheEntry {
    const hit = this.cache.get(chunk.path)
    if (hit) {
      if (hit.state !== "failed" || this.o.clock.now() - (hit.failedAt ?? 0) < this.o.retryMs) return hit
      this.cache.delete(chunk.path) // retry
    }
    const tl = this.timeline!
    const entry: CacheEntry = { chunk, state: "loading", abort: new AbortController() }
    this.cache.set(chunk.path, entry)
    const gen = this.generation
    const { readMedia } = tl
    this.o.backend.load(tl.mediaBaseUrl + chunk.path, entry.abort.signal, readMedia && ((signal) => readMedia(chunk.path, signal))).then(
      (buffer) => {
        if (gen !== this.generation || this.disposed || this.cache.get(chunk.path) !== entry) return
        entry.state = "ready"
        entry.buffer = buffer
        this.failedPaths.delete(chunk.path) // a retry succeeded: it is readable after all
        this.afterLoad()
      },
      (err: unknown) => {
        if (gen !== this.generation || this.disposed || entry.abort.signal.aborted || this.cache.get(chunk.path) !== entry) return
        entry.state = "failed"
        entry.failedAt = err instanceof UnreadableChunkError ? Infinity : this.o.clock.now()
        this.failedPaths.add(chunk.path)
        this.lastLoadError = err instanceof Error ? err.message : String(err)
        this.afterLoad()
      },
    )
    return entry
  }

  /** A load finished: schedule what was waiting for it (the playhead has moved on while we waited, `pump` accounts for it). */
  private afterLoad() {
    if (this.sync && this.lastInput?.playing && !this.lastInput.scrubbing) this.pump(this.o.backend.currentTime)
    this.publish(this.status.reason, this.status.rate)
  }

  /** Decode ahead of the playhead and drop what is behind it, so only a small window stays in memory. */
  private preload(captureMs: number, rate: number) {
    const lo = captureMs - this.o.keepBehindMs
    const hi = captureMs + this.o.preloadAheadMs * Math.max(1, rate)
    for (const stream of ["rx", "tx"] as const) {
      for (const c of this.chunks[stream]) {
        const end = c.startMs + c.durationMs
        if (end <= lo || c.startMs > hi) continue
        // Only kick off loads here when we are not scrubbing; `ensure` is a no-op for chunks already requested.
        if (!this.lastInput?.scrubbing) this.ensure(c)
      }
    }
    for (const [path, e] of this.cache) {
      const end = e.chunk.startMs + e.chunk.durationMs
      if (end <= lo || e.chunk.startMs > hi) {
        e.abort.abort()
        this.cache.delete(path)
      }
    }
  }

  private abortAll() {
    for (const e of this.cache.values()) e.abort.abort()
    this.cache.clear()
  }

  // --- silence ------------------------------------------------------------------------------------

  private stopSources() {
    for (const l of this.live) l.src.stop()
    this.live = []
  }

  private pruneLive(now: number) {
    if (this.live.length > 0 && this.live[0].endAudio < now - 0.5) this.live = this.live.filter((l) => l.endAudio >= now - 0.5)
  }

  private silence() {
    this.stopSources()
    this.sync = null
    this.driftCount = 0
    this.buffering = false
  }

  /** Engine ticks stopped while we believe we are playing (hidden window, frozen main thread): never run ahead of the radar. */
  private checkStall() {
    if (this.disposed || !this.sync) return
    if (this.o.clock.now() - this.lastTickAt > this.o.stallMs) {
      this.silence()
      this.publish("stalled", this.lastInput?.speed ?? 1)
    }
  }

  // --- gain and status ----------------------------------------------------------------------------

  private applyGains() {
    const g = (x: { muted: boolean; volume: number }) => (x.muted ? 0 : Math.min(1, Math.max(0, x.volume)))
    this.o.backend.setGain("rx", g(this.gains.rx))
    this.o.backend.setGain("tx", g(this.gains.tx))
  }

  private computeStatus(reason: AudioReason, rate: number): SchedulerStatus {
    return {
      reason,
      audible: reason === "playing",
      rate,
      pitchShifted: reason === "playing" && rate !== 1,
      buffering: this.buffering && reason === "playing",
      loadErrors: this.failedPaths.size,
      lastLoadError: this.lastLoadError,
    }
  }

  private publish(reason: AudioReason, rate = this.lastInput?.speed ?? 1) {
    const next = this.computeStatus(reason, rate)
    const prev = this.status
    if (
      prev.reason === next.reason &&
      prev.rate === next.rate &&
      prev.buffering === next.buffering &&
      prev.loadErrors === next.loadErrors
    )
      return
    this.status = next
    this.listeners.forEach((l) => l())
  }
}
