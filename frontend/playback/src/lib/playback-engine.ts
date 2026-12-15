/**
 * Animation clock for session playback.
 *
 * Deliberately framework-free: time advances outside React so that playing a
 * session never re-renders component trees at frame rate. Consumers either
 * subscribe to `onTick` (map/controller, throttled by themselves) or read
 * low-frequency control state through `subscribe`/`getSnapshot`
 * (useSyncExternalStore friendly).
 */

import { captureUsage } from "./analytics"

export interface EngineState {
  start: number
  end: number
  speed: number
  playing: boolean
  scrubbing: boolean
  /**
   * The timeline is a recording still being written and its end keeps moving. Playback that reaches the end holds
   * there and continues as the end grows, which follows the recording live.
   */
  live: boolean
  /**
   * The playhead is pinned to the newest data of a live recording: when the end moves the playhead moves with it,
   * whatever the speed and however long the tab was hidden. Pausing, scrubbing, or seeking or skipping away from the
   * end leaves it; `goLive` (or playing from the end) returns to it.
   */
  following: boolean
}

export interface EngineClock {
  now: () => number
  raf: (cb: () => void) => number
  caf: (id: number) => void
}

const browserClock = (): EngineClock => ({
  now: () => performance.now(),
  raf: (cb) => requestAnimationFrame(() => cb()),
  caf: (id) => cancelAnimationFrame(id),
})

/** Longest real-time gap (ms) applied in one frame; avoids a jump after a backgrounded tab. */
const MAX_FRAME_MS = 250

export class PlaybackEngine {
  private _time = 0
  private _state: EngineState = { start: 0, end: 0, speed: 1, playing: false, scrubbing: false, live: false, following: false }
  private stateListeners = new Set<() => void>()
  private tickListeners = new Set<(time: number) => void>()
  private rafId: number | null = null
  private last = 0
  private resumeAfterScrub = false
  private readonly clock: EngineClock

  constructor(clock: EngineClock = browserClock()) {
    this.clock = clock
  }

  get time(): number {
    return this._time
  }

  /** Stable between control changes (not on time ticks). */
  getSnapshot = (): EngineState => this._state

  subscribe = (fn: () => void): (() => void) => {
    this.stateListeners.add(fn)
    return () => this.stateListeners.delete(fn)
  }

  onTick(fn: (time: number) => void): () => void {
    this.tickListeners.add(fn)
    return () => this.tickListeners.delete(fn)
  }

  /** Load a new timeline. Stops playback and rewinds to `time` (default start). */
  setRange(start: number, end: number, time = start) {
    this.stopLoop()
    this.resumeAfterScrub = false
    this._time = clamp(time, start, Math.max(start, end))
    this.setState({ start, end: Math.max(start, end), playing: false, scrubbing: false, live: false, following: false })
    this.emitTick()
  }

  /** Mark the timeline as live (still growing) or finished. A finished timeline stops playback held at its end. */
  setLive(live: boolean) {
    if (live === this._state.live) return
    this.setState(live ? { live } : { live, following: false })
    if (!live && this._state.playing && this._time >= this._state.end) this.pause()
  }

  /** Jump to the newest data of a live recording, play, and stay pinned to it as it grows. */
  goLive() {
    if (!this._state.live) return
    const moved = this._time !== this._state.end
    this._time = this._state.end
    this.last = this.clock.now()
    if (this._state.scrubbing) {
      this.resumeAfterScrub = false
      this.setState({ scrubbing: false })
    }
    if (!this._state.following) this.setState({ following: true })
    if (!this._state.playing) this.play()
    else {
      // Playing, but a scrub that just ended above had detached the clock: start it again.
      this.startLoop()
      if (moved) this.emitTick()
    }
  }

  /**
   * Change the range WITHOUT interrupting playback: a running clock keeps running and the playhead keeps its place (clamped
   * into the new range). Used when a mapping change moves where the audio lies on the radar clock (desktop recordings).
   */
  resizeRange(start: number, end: number) {
    const e = Math.max(start, end)
    if (start === this._state.start && e === this._state.end) return
    const before = this._time
    // Following live keeps the playhead on the newest data, even when playback fell behind (a hidden tab stops
    // animation frames; speeds below 1x drift back between updates).
    this._time = this._state.following ? e : clamp(before, start, e)
    this.setState({ start, end: e })
    if (this._time !== before) this.emitTick()
    // A playhead pushed to the end of a shrunken range ends playback exactly as reaching the end does.
    if (this._state.playing && this._time >= e && !this._state.live) this.pause()
  }

  play() {
    const { playing, end } = this._state
    if (playing) return
    captureUsage("playback_started")
    // Replay from the top, unless the recording is live: then play waits at the end for new data.
    if (this._time >= end && !this._state.live) this._time = this._state.start
    // Playing from the newest data of a live recording follows it.
    this.setState(this._state.live && this._time >= end ? { playing: true, following: true } : { playing: true })
    if (!this._state.scrubbing) this.startLoop()
    this.emitTick()
  }

  pause() {
    if (!this._state.playing) return
    this.stopLoop()
    this.setState({ playing: false, following: false })
  }

  toggle() {
    if (this._state.playing) this.pause()
    else this.play()
  }

  seek(time: number) {
    const t = clamp(time, this._state.start, this._state.end)
    if (this._state.following && t < this._state.end) this.setState({ following: false })
    if (t === this._time) return
    this._time = t
    this.last = this.clock.now()
    this.emitTick()
  }

  skip(deltaSeconds: number) {
    this.seek(this._time + deltaSeconds)
    // Skipping forward past the end while playing stops cleanly at the end (or follows a live recording).
    if (this._state.playing && this._time >= this._state.end) {
      if (!this._state.live) this.pause()
      else if (!this._state.following) this.setState({ following: true })
    }
  }

  setSpeed(speed: number) {
    if (!(speed > 0) || speed === this._state.speed) return
    this.setState({ speed })
  }

  /** Begin/continue scrubbing: clock detaches so the thumb is not fought by playback. */
  scrub(time: number) {
    if (!this._state.scrubbing) {
      this.resumeAfterScrub = this._state.playing
      this.stopLoop()
      this.setState({ scrubbing: true, following: false })
    }
    this.seek(time)
  }

  /** Finish scrubbing; resumes playback if it was running before the scrub started. */
  endScrub() {
    if (!this._state.scrubbing) return
    const resume = this.resumeAfterScrub
    this.resumeAfterScrub = false
    const playing = resume && (this._time < this._state.end || this._state.live)
    this.setState({ scrubbing: false, playing, following: playing && this._state.live && this._time >= this._state.end })
    if (this._state.playing) this.startLoop()
  }

  dispose() {
    this.stopLoop()
    this.stateListeners.clear()
    this.tickListeners.clear()
  }

  // --- internals ---------------------------------------------------------

  private setState(patch: Partial<EngineState>) {
    this._state = { ...this._state, ...patch }
    this.stateListeners.forEach((fn) => fn())
  }

  private emitTick() {
    const t = this._time
    this.tickListeners.forEach((fn) => fn(t))
  }

  private startLoop() {
    if (this.rafId !== null) return
    this.last = this.clock.now()
    const frame = () => {
      this.rafId = null
      if (!this._state.playing || this._state.scrubbing) return
      const now = this.clock.now()
      const realMs = Math.min(MAX_FRAME_MS, Math.max(0, now - this.last))
      this.last = now
      const next = Math.min(this._state.end, this._time + (realMs / 1000) * this._state.speed)
      // Held at the end of a live recording: wait for the end to move without ticking every frame.
      const holding = this._state.live && next === this._time
      this._time = next
      if (!holding) this.emitTick()
      // Playback that catches up with the newest data follows it from then on.
      if (this._state.live && !this._state.following && this._time >= this._state.end) this.setState({ following: true })
      if (this._time >= this._state.end && !this._state.live) {
        this.setState({ playing: false })
        return
      }
      this.rafId = this.clock.raf(frame)
    }
    this.rafId = this.clock.raf(frame)
  }

  private stopLoop() {
    if (this.rafId !== null) {
      this.clock.caf(this.rafId)
      this.rafId = null
    }
  }
}

function clamp(v: number, lo: number, hi: number) {
  return Math.min(hi, Math.max(lo, v))
}
