import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { AircraftState, Session } from "./core-types"
import { PlaybackEngine, type EngineClock } from "./playback-engine"
import { TrafficController } from "./traffic-controller"

const session = { id: "s", tracks: [] } as unknown as Session

describe("TrafficController", () => {
  let nowMs = 0
  const now = () => nowMs
  const clock: EngineClock = { now: () => 0, raf: () => 1, caf: () => {} }

  beforeEach(() => {
    vi.useFakeTimers()
    nowMs = 0
  })
  afterEach(() => vi.useRealTimers())

  function make(cost = 0) {
    const engine = new PlaybackEngine(clock)
    engine.setRange(0, 1000)
    const compute = vi.fn((_s: Session, t: number): AircraftState[] => {
      nowMs += cost
      return [{ trackId: "a", callsign: "A", lat: 0, lon: 0, altitude: t, speed: 0, heading: 0, trail: [] }]
    })
    const controller = new TrafficController(engine, { compute, now, minIntervalMs: 50, maxIntervalMs: 400 })
    controller.setSession(session)
    compute.mockClear()
    return { engine, controller, compute }
  }

  it("coalesces many ticks into a leading run plus one trailing run", () => {
    const { engine, compute } = make()
    nowMs = 1000
    for (let i = 0; i < 20; i++) engine.seek(i + 1) // 20 ticks in the same instant
    expect(compute).toHaveBeenCalledTimes(1) // leading
    nowMs = 1060
    vi.advanceTimersByTime(60)
    expect(compute).toHaveBeenCalledTimes(2) // single trailing run reflects the latest time
    expect(compute.mock.calls[1][1]).toBe(20)
  })

  it("backs off when computation is expensive", () => {
    const { engine, controller, compute } = make(100) // each run costs 100 ms => interval 300 ms
    nowMs = 1000
    engine.seek(1)
    expect(controller.lastCostMs).toBe(100)
    compute.mockClear()
    nowMs += 150
    engine.seek(2) // inside the backed-off window => deferred
    expect(compute).not.toHaveBeenCalled()
  })

  it("recomputes immediately when options change, and publishes to subscribers", () => {
    const { controller, compute } = make()
    const seen = vi.fn()
    controller.subscribe(seen)
    controller.setOptions({ interpolate: true, trailSeconds: 300 })
    expect(compute).toHaveBeenCalledWith(session, 0, true, 300)
    expect(seen).toHaveBeenCalledTimes(1)
    controller.setOptions({ interpolate: true, trailSeconds: 300 }) // unchanged => no work
    expect(compute).toHaveBeenCalledTimes(1)
  })

  it("survives a throwing compute and yields no aircraft", () => {
    const engine = new PlaybackEngine(clock)
    const spy = vi.spyOn(console, "error").mockImplementation(() => {})
    const controller = new TrafficController(engine, {
      compute: () => {
        throw new Error("boom")
      },
      now,
    })
    controller.setSession(session)
    expect(controller.states).toEqual([])
    spy.mockRestore()
  })
})
