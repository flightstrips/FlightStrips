import type { Session } from "@/lib/core-types"
import { getAircraftAtTime } from "@/core/playback"
import type { AircraftState } from "@/lib/core-types"
import type { PlaybackEngine } from "./playback-engine"

export interface TrafficOptions {
  interpolate: boolean
  trailSeconds: number
}

type ComputeFn = (session: Session, time: number, interpolate: boolean, trailSeconds: number) => AircraftState[]

export interface TrafficControllerDeps {
  compute?: ComputeFn
  now?: () => number
  /** Lower bound between computations in ms (default 50 = 20 Hz). */
  minIntervalMs?: number
  /** Upper bound the adaptive interval can grow to (default 500). */
  maxIntervalMs?: number
}

/**
 * Turns engine ticks into AircraftState snapshots. The interval between
 * computations adapts to how expensive the last one was, so a heavy session at
 * 100x playback degrades map refresh rate instead of freezing the UI thread.
 */
export class TrafficController {
  states: AircraftState[] = []
  /** Duration of the last compute() in ms, for diagnostics. */
  lastCostMs = 0

  private session: Session | null = null
  private options: TrafficOptions = { interpolate: false, trailSeconds: 0 }
  private listeners = new Set<(states: AircraftState[]) => void>()
  private timer: ReturnType<typeof setTimeout> | null = null
  private lastRun = -Infinity
  private interval: number
  private unsub: (() => void) | null = null
  private readonly compute: ComputeFn
  private readonly now: () => number
  private readonly minInterval: number
  private readonly maxInterval: number

  constructor(
    private readonly engine: PlaybackEngine,
    deps: TrafficControllerDeps = {},
  ) {
    this.compute = deps.compute ?? getAircraftAtTime
    this.now = deps.now ?? (() => performance.now())
    this.minInterval = deps.minIntervalMs ?? 50
    this.maxInterval = deps.maxIntervalMs ?? 500
    this.interval = this.minInterval
    this.unsub = engine.onTick(() => this.schedule())
  }

  subscribe(fn: (states: AircraftState[]) => void): () => void {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  setSession(session: Session | null) {
    this.session = session
    this.states = []
    this.run()
  }

  setOptions(options: TrafficOptions) {
    if (options.interpolate === this.options.interpolate && options.trailSeconds === this.options.trailSeconds) return
    this.options = options
    this.run()
  }

  /** Force an immediate recompute (e.g. after seeking while paused). */
  refresh() {
    this.run()
  }

  dispose() {
    this.unsub?.()
    this.unsub = null
    if (this.timer !== null) clearTimeout(this.timer)
    this.timer = null
    this.listeners.clear()
  }

  private schedule() {
    if (this.timer !== null) return // a trailing run is already queued
    const wait = this.interval - (this.now() - this.lastRun)
    if (wait <= 0) {
      this.run()
      return
    }
    this.timer = setTimeout(() => {
      this.timer = null
      this.run()
    }, wait)
  }

  private run() {
    if (this.timer !== null) {
      clearTimeout(this.timer)
      this.timer = null
    }
    const started = this.now()
    this.lastRun = started
    if (!this.session) {
      this.states = []
    } else {
      try {
        this.states = this.compute(this.session, this.engine.time, this.options.interpolate, this.options.trailSeconds)
      } catch (err) {
        console.error("Failed to compute aircraft states", err)
        this.states = []
      }
    }
    const cost = this.now() - started
    this.lastCostMs = cost
    this.interval = Math.min(this.maxInterval, Math.max(this.minInterval, cost * 3))
    this.listeners.forEach((fn) => fn(this.states))
  }
}
