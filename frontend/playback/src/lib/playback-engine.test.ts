import { describe, expect, it, vi } from "vitest"
import { PlaybackEngine, type EngineClock } from "./playback-engine"

/** Manual clock: frames run only when `advance` is called. */
function fakeClock() {
  let t = 0
  let next = 1
  const queue = new Map<number, () => void>()
  const clock: EngineClock = {
    now: () => t,
    raf: (cb) => {
      const id = next++
      queue.set(id, cb)
      return id
    },
    caf: (id) => void queue.delete(id),
  }
  return {
    clock,
    /** Advance real time by ms and run one frame. */
    advance(ms: number) {
      t += ms
      const cbs = [...queue.values()]
      queue.clear()
      cbs.forEach((cb) => cb())
    },
    pending: () => queue.size,
  }
}

function setup(start = 100, end = 200) {
  const c = fakeClock()
  const engine = new PlaybackEngine(c.clock)
  engine.setRange(start, end)
  return { engine, ...c }
}

describe("PlaybackEngine", () => {
  it("advances at the selected speed and not at frame rate", () => {
    const { engine, advance } = setup()
    engine.setSpeed(10)
    engine.play()
    advance(100) // 0.1 s real * 10x = 1 s
    expect(engine.time).toBeCloseTo(101)
    advance(100)
    expect(engine.time).toBeCloseTo(102)
  })

  it("clamps one frame so a backgrounded tab does not leap", () => {
    const { engine, advance } = setup()
    engine.play()
    advance(60_000)
    expect(engine.time).toBeCloseTo(100.25)
  })

  it("stops at the end and replays from the start on the next play", () => {
    const { engine, advance } = setup(0, 1)
    engine.setSpeed(20)
    engine.play()
    advance(200)
    expect(engine.time).toBe(1)
    expect(engine.getSnapshot().playing).toBe(false)
    engine.play()
    expect(engine.time).toBe(0)
  })

  it("skips by ±10 s and clamps to the range", () => {
    const { engine } = setup(100, 130)
    engine.skip(10)
    expect(engine.time).toBe(110)
    engine.skip(-50)
    expect(engine.time).toBe(100)
    engine.skip(500)
    expect(engine.time).toBe(130)
  })

  it("scrubbing detaches the clock and resumes if it was playing", () => {
    const { engine, advance, pending } = setup()
    engine.play()
    advance(100)
    engine.scrub(150)
    expect(engine.time).toBe(150)
    expect(engine.getSnapshot().scrubbing).toBe(true)
    expect(pending()).toBe(0) // no frame loop during scrub
    advance(1000)
    expect(engine.time).toBe(150)
    engine.endScrub()
    expect(engine.getSnapshot().playing).toBe(true)
    advance(100)
    expect(engine.time).toBeGreaterThan(150)
  })

  it("scrubbing while paused stays paused", () => {
    const { engine, advance } = setup()
    engine.scrub(120)
    engine.endScrub()
    expect(engine.getSnapshot().playing).toBe(false)
    advance(500)
    expect(engine.time).toBe(120)
  })

  it("emits ticks to listeners but state subscribers only on control changes", () => {
    const { engine, advance } = setup()
    const tick = vi.fn()
    const state = vi.fn()
    engine.onTick(tick)
    engine.subscribe(state)
    engine.play()
    expect(state).toHaveBeenCalledTimes(1)
    advance(16)
    advance(16)
    advance(16)
    expect(tick.mock.calls.length).toBeGreaterThanOrEqual(3)
    expect(state).toHaveBeenCalledTimes(1) // frames did not touch React-facing state
    engine.setSpeed(5)
    expect(state).toHaveBeenCalledTimes(2)
  })

  it("ignores invalid speeds", () => {
    const { engine } = setup()
    engine.setSpeed(0)
    engine.setSpeed(-3)
    expect(engine.getSnapshot().speed).toBe(1)
  })
})

describe("PlaybackEngine.resizeRange", () => {
  it("widens the range while playing without stopping the clock or moving the playhead", () => {
    const { engine, advance } = setup(100, 200)
    engine.seek(150)
    engine.play()
    advance(1000)
    const at = engine.time
    engine.resizeRange(40, 260)
    expect(engine.getSnapshot()).toMatchObject({ start: 40, end: 260, playing: true })
    expect(engine.time).toBe(at)
    advance(200) // the clock still advances (one frame)
    expect(engine.time).toBeCloseTo(at + 0.2, 3)
  })

  it("clamps the playhead into a shrunken range and ends playback at the new end", () => {
    const { engine, advance } = setup(100, 200)
    engine.seek(190)
    engine.play()
    advance(100)
    const ticks = vi.fn()
    engine.onTick(ticks)
    engine.resizeRange(100, 150)
    expect(engine.time).toBe(150)
    expect(engine.getSnapshot()).toMatchObject({ end: 150, playing: false })
    expect(ticks).toHaveBeenCalledWith(150)
  })

  it("is a no-op for the same range", () => {
    const { engine } = setup(100, 200)
    const listener = vi.fn()
    engine.subscribe(listener)
    engine.resizeRange(100, 200)
    expect(listener).not.toHaveBeenCalled()
  })

  describe("live recordings", () => {
    it("holds at the end while following and stays pinned to the end as it grows", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.goLive()
      expect(engine.time).toBe(10)
      expect(engine.getSnapshot()).toMatchObject({ playing: true, following: true })
      advance(200)
      const ticks = vi.fn()
      engine.onTick(ticks)
      advance(100)
      // Held without ticking every frame.
      expect(ticks).not.toHaveBeenCalled()
      engine.resizeRange(0, 15)
      expect(engine.time).toBe(15)
      expect(ticks).toHaveBeenLastCalledWith(15)
      advance(100)
      expect(engine.time).toBe(15)
      expect(engine.getSnapshot()).toMatchObject({ playing: true, following: true })
    })

    it("catches up at once after a hidden tab or a slow update instead of staying behind", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.goLive()
      // No animation frames while hidden; the feed then catches up two minutes at once.
      engine.resizeRange(0, 130)
      expect(engine.time).toBe(130)
      // A long backoff after errors: the same.
      advance(100)
      engine.resizeRange(0, 200)
      expect(engine.time).toBe(200)
      expect(engine.getSnapshot().following).toBe(true)
    })

    it("stays on the newest data at speeds below 1x", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.setSpeed(0.5)
      engine.goLive()
      for (let update = 1; update <= 4; update++) {
        for (let frame = 0; frame < 20; frame++) advance(250)
        engine.resizeRange(0, 10 + update * 5)
        expect(engine.time).toBe(10 + update * 5)
      }
    })

    it("leaves the live edge on pause, scrub or seeking back, and a playhead behind it keeps its place", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.goLive()
      engine.pause()
      expect(engine.getSnapshot().following).toBe(false)
      engine.resizeRange(0, 12)
      expect(engine.time).toBe(10)
      engine.goLive()
      engine.seek(4)
      expect(engine.getSnapshot()).toMatchObject({ playing: true, following: false })
      engine.resizeRange(0, 15)
      advance(100)
      expect(engine.time).toBeCloseTo(4.1)
      engine.goLive()
      engine.scrub(6)
      expect(engine.getSnapshot().following).toBe(false)
      engine.endScrub()
      expect(engine.getSnapshot().following).toBe(false)
      // Catching up with the end while playing follows again.
      engine.seek(14.95)
      advance(100)
      expect(engine.getSnapshot().following).toBe(true)
      engine.resizeRange(0, 20)
      expect(engine.time).toBe(20)
    })

    it("plays from the end instead of rewinding, and skips forward to the end without stopping", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.seek(10)
      engine.play()
      expect(engine.time).toBe(10)
      engine.seek(2)
      engine.skip(60)
      expect(engine.time).toBe(10)
      expect(engine.getSnapshot().playing).toBe(true)
      engine.scrub(10)
      engine.endScrub()
      advance(100)
      expect(engine.getSnapshot().playing).toBe(true)
    })

    it("keeps playing when Go live ends a scrub that started while playing", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.goLive()
      engine.scrub(4)
      engine.goLive()
      expect(engine.getSnapshot()).toMatchObject({ playing: true, scrubbing: false, following: true })
      engine.seek(5)
      advance(100)
      advance(100)
      // The clock runs again: time moves on from where the seek put it.
      expect(engine.time).toBeCloseTo(5.2)
    })

    it("replays from the start when play is pressed at the end of a recording that is not live", () => {
      const { engine } = setup(0, 10)
      engine.seek(10)
      engine.play()
      expect(engine.time).toBe(0)
    })

    it("stops at the end once the recording is finished, and a new timeline is not live", () => {
      const { engine, advance } = setup(0, 10)
      engine.setLive(true)
      engine.seek(10)
      engine.play()
      advance(100)
      engine.setLive(false)
      expect(engine.getSnapshot().playing).toBe(false)
      expect(engine.getSnapshot().live).toBe(false)
      engine.setLive(true)
      engine.setRange(0, 20)
      expect(engine.getSnapshot().live).toBe(false)
    })
  })
})
