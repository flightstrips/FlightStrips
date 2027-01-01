import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { PlaybackEngine } from "@/lib/playback-engine"
import { FakeBackend, FakeVisibility, FakeWorld } from "@/test/audio-fakes"
import { bindEngineToScheduler } from "./engine-binding"
import { mappingOf } from "./clock-map"
import { AudioScheduler } from "./scheduler"
import { UnreadableChunkError, type AudioTimeline, type ChunkRecord } from "./types"

function rxChunks(count: number, skip: number[] = [], len = 60_000): ChunkRecord[] {
  return Array.from({ length: count }, (_, i) => i)
    .filter((i) => !skip.includes(i))
    .map((i) => ({
      stream: "rx" as const,
      path: `audio/rx/${String(i + 1).padStart(6, "0")}.wav`,
      startMs: i * len,
      durationMs: len,
      sampleRate: 48000,
      channels: 2,
      frames: (len / 1000) * 48000,
    }))
}

function txChunk(n: number, startMs: number, durationMs: number): ChunkRecord {
  return { stream: "tx", path: `audio/tx/${String(n).padStart(6, "0")}.wav`, startMs, durationMs, sampleRate: 48000, channels: 1, frames: (durationMs / 1000) * 48000 }
}

function timeline(chunks: ChunkRecord[], durationMs: number, id = "s1"): AudioTimeline {
  return { sessionId: id, durationMs, chunks, transmissions: [], gaps: [], mediaBaseUrl: `esmedia://x/${id}/` }
}

interface Rig {
  world: FakeWorld
  engine: PlaybackEngine
  backend: FakeBackend
  scheduler: AudioScheduler
  visibility: FakeVisibility
  /** Capture position (ms) the engine is at. */
  engineMs: () => number
  load: (tl: AudioTimeline) => void
  stop: () => void
}

function rig(tl: AudioTimeline, opts: { skew?: number; latencySec?: number; mapping?: { firstLogTimeSeconds: number; firstLogTimeCaptureOffsetMs: number } } = {}): Rig {
  const world = new FakeWorld()
  const engine = new PlaybackEngine(world.engineClock)
  const backend = new FakeBackend(world)
  backend.skew = opts.skew ?? 0
  backend.outputLatencySec = opts.latencySec ?? 0
  const visibility = new FakeVisibility()
  const scheduler = new AudioScheduler({ backend, clock: world.schedulerClock })
  const m = opts.mapping ? mappingOf(opts.mapping) : mappingOf({ firstLogTimeSeconds: 0, firstLogTimeCaptureOffsetMs: 0 })
  const register = (t: AudioTimeline) => t.chunks.forEach((c) => backend.chunkByUrl.set(t.mediaBaseUrl + c.path, c))
  const load = (t: AudioTimeline) => {
    register(t)
    scheduler.setTimeline(t)
  }
  load(tl)
  scheduler.setMapping(m)
  engine.setRange(opts.mapping ? opts.mapping.firstLogTimeSeconds : 0, (opts.mapping ? opts.mapping.firstLogTimeSeconds : 0) + tl.durationMs / 1000)
  const unbind = bindEngineToScheduler(engine, scheduler, visibility)
  const engineMs = () => (engine.time - (opts.mapping?.firstLogTimeSeconds ?? 0)) * 1000 + (opts.mapping?.firstLogTimeCaptureOffsetMs ?? 0)
  return {
    world,
    engine,
    backend,
    scheduler,
    visibility,
    engineMs,
    load,
    stop: () => {
      unbind()
      scheduler.dispose()
      engine.dispose()
    },
  }
}

/** Let promise callbacks (decode completion) run. */
const flush = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve()
}

let r: Rig | null = null
afterEach(() => {
  // Whatever a test did, two sources of one stream were never audible at the same time (a double-play).
  const overlaps = r?.backend.overlaps ?? []
  r?.stop()
  r = null
  expect(overlaps).toEqual([])
})

describe("play and pause", () => {
  beforeEach(() => {
    r = rig(timeline(rxChunks(5), 300_000))
  })

  it("is silent until play, then follows the engine, and is silent again on pause", async () => {
    const { world, engine, backend } = r!
    world.advance(500)
    expect(backend.sources).toHaveLength(0)

    engine.seek(10)
    engine.play()
    await flush()
    world.advance(1000)
    const pos = backend.positionAt("rx")
    expect(pos).not.toBeNull()
    expect(Math.abs(pos! - r!.engineMs())).toBeLessThan(100)
    expect(r!.scheduler.getStatus()).toMatchObject({ reason: "playing", audible: true, rate: 1, pitchShifted: false })

    engine.pause()
    // Nothing scheduled for the future survives a pause: not now, and not a second later either.
    expect(backend.liveSources()).toHaveLength(0)
    expect(backend.positionAt("rx")).toBeNull()
    const count = backend.sources.length
    world.advance(2000)
    expect(backend.sources.length).toBe(count)
    expect(r!.scheduler.getStatus().reason).toBe("paused")
  })

  it("resumes from the current position, not from where it stopped", async () => {
    const { world, engine, backend } = r!
    engine.play()
    await flush()
    world.advance(2000)
    engine.pause()
    engine.seek(120) // moved while paused
    engine.play()
    await flush()
    world.advance(300)
    const pos = backend.positionAt("rx")!
    expect(Math.abs(pos - r!.engineMs())).toBeLessThan(100)
    expect(pos).toBeGreaterThan(120_000)
  })

  it("reaches the end, stops, and stays silent", async () => {
    const { world, engine, backend } = r!
    engine.seek(298)
    engine.play()
    await flush()
    world.advance(4000)
    expect(engine.getSnapshot().playing).toBe(false)
    expect(backend.liveSources()).toHaveLength(0)
    expect(backend.positionAt("rx")).toBeNull()
    expect(r!.scheduler.getStatus().reason).toBe("paused")
  })
})

describe("chunk transitions", () => {
  it("is gapless across a 60 s chunk boundary", async () => {
    r = rig(timeline(rxChunks(3), 180_000))
    const { world, engine, backend } = r
    engine.seek(57)
    engine.play()
    await flush()
    world.advance(100) // let the first segment start
    let silent = 0
    let last = -1
    world.advance(6000, {
      after: () => {
        const p = backend.positionAt("rx")
        if (p === null) silent++
        else {
          expect(p).toBeGreaterThanOrEqual(last) // never goes backwards
          last = p
        }
      },
    })
    expect(silent).toBe(0)
    expect(last).toBeGreaterThan(61_000) // crossed 60 s
    // Both chunks were decoded, and the first one was released once it was behind us (memory stays bounded).
    expect(backend.loadCalls.length).toBeGreaterThanOrEqual(2)
    expect(r.scheduler.cachedChunks).toBeLessThanOrEqual(3)
  })

  it("plays silence in a hole between chunks (capture gap) and resumes at the next chunk start", async () => {
    // chunk 1 (60-120 s) is missing: a capture gap.
    r = rig(timeline(rxChunks(3, [1]), 180_000))
    const { world, engine, backend } = r
    engine.seek(57)
    engine.play()
    await flush()
    world.advance(100)
    expect(backend.positionAt("rx")).not.toBeNull()
    world.advance(4000) // 61 s: inside the hole
    expect(backend.positionAt("rx")).toBeNull()
    expect(backend.liveSources()).toHaveLength(0)
    engine.seek(119.5)
    await flush()
    world.advance(300)
    await flush()
    world.advance(300)
    const p = backend.positionAt("rx")!
    expect(p).toBeGreaterThanOrEqual(120_000)
    expect(Math.abs(p - r.engineMs())).toBeLessThan(100)
  })

  it("does not play outside the recording (before 0 and after the duration)", async () => {
    r = rig(timeline(rxChunks(1), 60_000), { mapping: { firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 30_000 } })
    const { world, engine, backend } = r
    // The radar clock starts 30 s before the audio does (offset +30 s: the log's first header is at capture 30 s... so engine 1000 = capture 30 s)
    engine.setRange(900, 1100, 900) // radar range wider than the recording: capture -70 s .. 130 s
    engine.play()
    await flush()
    world.advance(3000) // capture -70..-67 s
    expect(backend.positionAt("rx")).toBeNull()
    engine.seek(1000 + 31) // capture 61 s: past the end of a 60 s recording
    await flush()
    world.advance(500)
    expect(backend.positionAt("rx")).toBeNull()
    engine.seek(1000) // capture 30 s: inside
    await flush()
    world.advance(500)
    await flush()
    world.advance(200)
    const p = backend.positionAt("rx")!
    expect(p).toBeGreaterThan(30_000)
    expect(p).toBeLessThan(31_500)
  })
})

describe("a session that is still being recorded", () => {
  it("takes new chunks without interrupting what plays, and plays them when it gets there", async () => {
    r = rig(timeline(rxChunks(1, [], 10_000), 10_000))
    const { world, engine, backend } = r
    engine.setRange(0, 60)
    engine.play()
    await flush()
    world.advance(3000)
    const playing = backend.sources.length
    r.load(timeline(rxChunks(3, [1], 10_000), 30_000))
    world.advance(200)
    await flush()
    expect(backend.sources.slice(0, playing).every((s) => s.stoppedAt === null)).toBe(true)
    expect(Math.abs(backend.positionAt("rx")! - r.engineMs())).toBeLessThan(100)
    expect(backend.loadCalls.filter((url) => url.endsWith("000001.wav"))).toHaveLength(1)
    world.advance(12_000)
    await flush()
    expect(backend.positionAt("rx")).toBeNull() // nothing was recorded between the two
    world.advance(7000)
    await flush()
    expect(Math.abs(backend.positionAt("rx")! - r.engineMs())).toBeLessThan(100)
    expect(r.engineMs()).toBeGreaterThan(20_000)
  })

  it("reads chunks through the timeline's own reader when it has one", async () => {
    const reads: (((signal: AbortSignal) => Promise<ArrayBuffer>) | undefined)[] = []
    const readMedia = vi.fn(async (_path: string, _signal: AbortSignal) => new ArrayBuffer(1))
    r = rig(timeline([], 1000))
    const { backend, scheduler, engine } = r
    const load = backend.load.bind(backend)
    backend.load = (url: string, signal: AbortSignal, read?: (signal: AbortSignal) => Promise<ArrayBuffer>) => {
      reads.push(read)
      return load(url, signal)
    }
    scheduler.setTimeline({ ...timeline(rxChunks(1), 60_000, "s2"), readMedia })
    engine.setRange(0, 60)
    engine.play()
    await flush()
    const { signal } = new AbortController()
    await reads[0]!(signal)
    expect(readMedia).toHaveBeenCalledExactlyOnceWith("audio/rx/000001.wav", signal)
  })
})

describe("jumps and scrubbing", () => {
  beforeEach(() => {
    r = rig(timeline(rxChunks(10), 600_000))
  })

  it("never plays stale audio after a seek while playing", async () => {
    const { world, engine, backend } = r!
    engine.seek(20)
    engine.play()
    await flush()
    world.advance(500)
    expect(backend.positionAt("rx")).not.toBeNull()

    engine.seek(400) // jump forward across several chunks
    // In the very same instant: nothing from the old position is audible any more.
    const t = backend.currentTime
    for (const s of backend.liveSources()) expect(s.req.chunk.startMs).toBeGreaterThanOrEqual(360_000)
    expect(backend.positionAt("rx", t)).toBeNull() // old audio stopped; the new position is still decoding
    await flush()
    world.advance(300)
    const p = backend.positionAt("rx")!
    expect(Math.abs(p - r!.engineMs())).toBeLessThan(100)

    engine.skip(-300) // and back
    await flush()
    world.advance(300)
    await flush()
    world.advance(200)
    expect(Math.abs(backend.positionAt("rx")! - r!.engineMs())).toBeLessThan(100)
  })

  it("is silent while scrubbing, including across chunk boundaries, and resumes at the release point", async () => {
    const { world, engine, backend } = r!
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(500)
    const before = backend.loadCalls.length

    engine.scrub(100)
    expect(backend.liveSources()).toHaveLength(0)
    for (const t of [130, 190, 250, 70, 310]) {
      engine.scrub(t)
      world.advance(100)
      expect(backend.positionAt("rx")).toBeNull()
      expect(backend.liveSources()).toHaveLength(0)
    }
    expect(r!.scheduler.getStatus().reason).toBe("scrubbing")
    // Scrubbing across 5 chunks did not decode them all.
    expect(backend.loadCalls.length - before).toBeLessThanOrEqual(1)

    engine.endScrub() // was playing before the scrub: resumes
    await flush()
    world.advance(300)
    await flush()
    world.advance(200)
    expect(Math.abs(backend.positionAt("rx")! - r!.engineMs())).toBeLessThan(100)
    expect(backend.positionAt("rx")!).toBeGreaterThan(300_000)
  })

  it("a paused scrub never starts audio", async () => {
    const { world, engine, backend } = r!
    engine.scrub(200)
    engine.scrub(210)
    engine.endScrub()
    world.advance(1000)
    expect(backend.sources).toHaveLength(0)
  })

  it("starts from the playhead even if decoding finishes late (no audio from before the playhead)", async () => {
    const { world, engine, backend } = r!
    backend.holdLoads = true
    engine.seek(200) // chunk 3 is not decoded yet
    engine.play()
    await flush()
    world.advance(800) // playhead is now at 200.8 s, nothing decoded yet
    expect(backend.positionAt("rx")).toBeNull()
    expect(r!.scheduler.getStatus().buffering).toBe(true)
    backend.holdLoads = false
    backend.releaseLoads()
    await flush()
    world.advance(100)
    const p = backend.positionAt("rx")!
    expect(p).toBeGreaterThan(200_800)
    expect(Math.abs(p - r!.engineMs())).toBeLessThan(100)
  })
})

describe("rate changes", () => {
  beforeEach(() => {
    r = rig(timeline(rxChunks(10), 600_000))
  })

  it("plays 2x through playbackRate and labels it as pitch shifted", async () => {
    const { world, engine, backend } = r!
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(500)
    engine.setSpeed(2)
    await flush()
    world.advance(1000)
    const live = backend.sources.at(-1)!
    expect(live.req.rate).toBe(2)
    expect(Math.abs(backend.positionAt("rx")! - r!.engineMs())).toBeLessThan(150)
    expect(r!.scheduler.getStatus()).toMatchObject({ reason: "playing", rate: 2, pitchShifted: true })
  })

  it("mutes automatically at 5x, 10x, 50x and 100x, and realigns without stale audio when it drops back to 1x", async () => {
    const { world, engine, backend } = r!
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(500)
    for (const speed of [5, 10, 50, 100]) {
      engine.setSpeed(speed)
      expect(backend.liveSources()).toHaveLength(0)
      expect(r!.scheduler.getStatus()).toMatchObject({ reason: "speed", audible: false })
      const n = backend.sources.length
      world.advance(1000)
      expect(backend.sources.length).toBe(n)
    }
    const at = r!.engineMs()
    expect(at).toBeGreaterThan(40_000) // the radar clock moved a long way while muted
    engine.setSpeed(1)
    await flush()
    world.advance(300)
    await flush()
    world.advance(200)
    const p = backend.positionAt("rx")!
    expect(p).toBeGreaterThan(at - 100) // nothing from the old position
    expect(Math.abs(p - r!.engineMs())).toBeLessThan(100)
  })
})

describe("session switch", () => {
  it("silences the old session and ignores its late decodes", async () => {
    r = rig(timeline(rxChunks(3), 180_000, "s1"))
    const { world, engine, backend, scheduler } = r
    backend.holdLoads = true
    engine.seek(5)
    engine.play()
    await flush()
    world.advance(300)
    // switch to another session while s1's first chunk is still decoding
    const s2 = timeline(rxChunks(3), 180_000, "s2")
    r.load(s2)
    backend.holdLoads = false
    backend.releaseLoads() // s1's decode completes now: it must be discarded
    await flush()
    world.advance(100)
    for (const s of backend.liveSources()) expect(s.req.chunk.path).toContain("audio/rx") // only s2 data is scheduled
    expect(backend.loadCalls.some((u) => u.includes("/s2/"))).toBe(true)
    expect(scheduler.cachedChunks).toBeLessThanOrEqual(3)
    // closing the session leaves nothing playing
    scheduler.setTimeline(null)
    expect(backend.liveSources()).toHaveLength(0)
    expect(scheduler.getStatus().reason).toBe("no-session")
  })

  it("a session switch while playing stops everything immediately", async () => {
    r = rig(timeline(rxChunks(3), 180_000, "s1"))
    const { world, engine, backend } = r
    engine.play()
    await flush()
    world.advance(500)
    expect(backend.liveSources().length).toBeGreaterThan(0)
    r.load(timeline(rxChunks(2), 120_000, "s2"))
    expect(backend.liveSources().filter((s) => s.req.chunk.path)).toHaveLength(0)
    expect(backend.positionAt("rx")).toBeNull()
  })
})

describe("tick stall watchdog", () => {
  it("silences audio when engine ticks stop arriving, and recovers in sync when they return", async () => {
    r = rig(timeline(rxChunks(5), 300_000))
    const { world, engine, backend } = r
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(1000)
    expect(backend.positionAt("rx")).not.toBeNull()

    // A hidden window: requestAnimationFrame stops and timers are throttled to about once a second (Chromium). The engine
    // time freezes at ~11 s and only the watchdog, which now runs at most once a second, can notice.
    world.timerFloorMs = 1000
    const frozenAt = r.engineMs()
    let heardAhead = 0
    world.advance(3000, {
      raf: false,
      after: () => {
        const p = backend.positionAt("rx")
        if (p !== null) heardAhead = Math.max(heardAhead, p - frozenAt)
      },
    })
    expect(backend.liveSources()).toHaveLength(0)
    expect(backend.positionAt("rx")).toBeNull()
    expect(r.scheduler.getStatus().reason).toBe("stalled")
    // With throttled timers the watchdog alone is bounded by what was already scheduled: the lookahead (1 s), not by the
    // 250 ms stall timeout. That is the worst case when no visibility event is delivered (frozen main thread).
    expect(heardAhead).toBeLessThan(1100)
    world.timerFloorMs = 0

    // Frames return. The engine clamps the first big frame (250 ms), then runs normally.
    world.advance(200)
    await flush()
    world.advance(300)
    const p = backend.positionAt("rx")!
    expect(Math.abs(p - r.engineMs())).toBeLessThan(100)
    expect(r.scheduler.getStatus().reason).toBe("playing")
  })

  it("a hidden window silences audio at once, ignores late ticks, and resyncs at the engine position when it returns", async () => {
    r = rig(timeline(rxChunks(5), 300_000))
    const { world, engine, backend, visibility } = r
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(1000)
    expect(backend.positionAt("rx")).not.toBeNull()

    // The window is hidden: timers are throttled and frames stop. No wait for the watchdog: silence immediately.
    world.timerFloorMs = 1000
    const frozenAt = r.engineMs()
    visibility.set("hidden")
    expect(backend.liveSources()).toHaveLength(0)
    expect(backend.positionAt("rx")).toBeNull()
    expect(r.scheduler.getStatus().reason).toBe("stalled")
    let heardAhead = 0
    const before = backend.sources.length
    world.advance(3000, {
      raf: false,
      after: () => {
        const p = backend.positionAt("rx")
        if (p !== null) heardAhead = Math.max(heardAhead, p - frozenAt)
      },
    })
    expect(heardAhead).toBe(0)
    expect(backend.sources.length).toBe(before) // nothing scheduled while hidden

    // Back in view: frames return. The first one re-anchors at the engine's real position (it did not advance meanwhile).
    world.timerFloorMs = 0
    visibility.set("visible")
    expect(backend.sources.length).toBe(before)
    world.advance(100)
    await flush()
    world.advance(300)
    const p = backend.positionAt("rx")!
    expect(Math.abs(p - r.engineMs())).toBeLessThan(100)
    expect(p).toBeLessThan(frozenAt + 1500) // from where the radar froze, not from 3 s later
    expect(r.scheduler.getStatus().reason).toBe("playing")
  })

  it("a window that starts hidden stays silent, and hiding while paused changes nothing", async () => {
    r = rig(timeline(rxChunks(5), 300_000))
    const { world, engine, backend, visibility } = r
    visibility.set("hidden")
    expect(r.scheduler.getStatus().reason).toBe("paused") // not "stalled": nothing was playing
    engine.play()
    world.advance(500, { raf: false })
    expect(backend.sources).toHaveLength(0)
    expect(r.scheduler.getStatus().reason).toBe("stalled")
    visibility.set("visible")
    world.advance(300)
    await flush()
    world.advance(300)
    expect(backend.positionAt("rx")).not.toBeNull()
  })

  it("without any further ticks the scheduled audio runs dry by itself within the lookahead", async () => {
    r = rig(timeline(rxChunks(5), 300_000))
    const { world, engine, backend, scheduler } = r
    engine.play()
    await flush()
    world.advance(500)
    scheduler.dispose() // watchdog gone: only the lookahead limit protects us
    world.advance(1500, { raf: false })
    expect(backend.positionAt("rx")).toBeNull()
  })
})

describe("output latency compensation", () => {
  it("renders ahead by the reported latency so that what is HEARD is the radar position", async () => {
    r = rig(timeline(rxChunks(5), 300_000), { latencySec: 0.18 })
    const { world, engine, backend, scheduler } = r
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(1500)
    const heard = backend.heardAt("rx")!
    const rendered = backend.positionAt("rx")!
    expect(Math.abs(heard - r.engineMs())).toBeLessThan(100)
    // The sample being rendered now is the one the engine will reach 180 ms from now.
    expect(rendered - r.engineMs()).toBeGreaterThan(130)
    expect(rendered - r.engineMs()).toBeLessThan(230)
    expect(Math.abs(scheduler.heardPositionMs! - r.engineMs())).toBeLessThan(100)
    // Without the compensation the heard position would lag the engine by the whole latency.
    expect(Math.abs(rendered - r.engineMs())).toBeGreaterThan(100)
  })

  it("is exact at the first heard sample after a seek, and keeps the heard position through chunk boundaries", async () => {
    r = rig(timeline(rxChunks(3), 180_000), { latencySec: 0.1 })
    const { world, engine, backend } = r
    engine.seek(57)
    engine.play()
    await flush()
    world.advance(200)
    let worst = 0
    world.advance(5000, {
      after: () => {
        const h = backend.heardAt("rx")
        if (h !== null) worst = Math.max(worst, Math.abs(h - r!.engineMs()))
      },
    })
    expect(worst).toBeLessThan(100)
    expect(backend.heardAt("rx")!).toBeGreaterThan(61_000)
  })

  it("re-anchors when the device reports a different latency while playing (for example a headset is connected)", async () => {
    r = rig(timeline(rxChunks(5), 300_000), { latencySec: 0.02 })
    const { world, engine, backend } = r
    engine.seek(10)
    engine.play()
    await flush()
    world.advance(1000)
    expect(Math.abs(backend.heardAt("rx")! - r.engineMs())).toBeLessThan(100)
    backend.outputLatencySec = 0.35
    world.advance(1500)
    await flush()
    world.advance(500)
    expect(Math.abs(backend.heardAt("rx")! - r.engineMs())).toBeLessThan(100)
  })

  it("ignores a nonsensical reported latency (negative, NaN, huge) instead of shifting audio by it", async () => {
    for (const bad of [-1, Number.NaN, 30]) {
      r = rig(timeline(rxChunks(5), 300_000), { latencySec: bad })
      const { world, engine, backend } = r
      engine.seek(10)
      engine.play()
      await flush()
      world.advance(1000)
      // Clamped to [0, 1] s (NaN -> 0): the rendered position is never more than 1 s ahead and never behind.
      const ahead = backend.positionAt("rx")! - r.engineMs()
      expect(ahead).toBeGreaterThan(-100)
      expect(ahead).toBeLessThan(1100)
      r.stop()
      r = null
    }
  })
})

describe("autoplay blocked", () => {
  it("stays silent and asks the platform to resume until the audio clock runs", async () => {
    r = rig(timeline(rxChunks(5), 300_000))
    const { world, engine, backend } = r
    backend.state = "suspended"
    engine.play()
    await flush()
    world.advance(500)
    expect(backend.resumeCalls).toBeGreaterThan(0)
    expect(backend.sources).toHaveLength(0)
    expect(r.scheduler.getStatus().reason).toBe("blocked")
    backend.state = "running"
    world.advance(300)
    await flush()
    world.advance(300)
    expect(backend.positionAt("rx")).not.toBeNull()
    expect(r.scheduler.getStatus().reason).toBe("playing")
  })
})

describe("TX track, gains and mapping", () => {
  it("plays sparse TX chunks at their capture time alongside RX", async () => {
    r = rig(timeline([...rxChunks(3), txChunk(1, 5_000, 2_000), txChunk(2, 20_000, 3_000)], 180_000))
    const { world, engine, backend } = r
    engine.seek(4)
    engine.play()
    await flush()
    world.advance(300)
    await flush()
    let sawTx = false
    let txOutside = false
    world.advance(5000, {
      after: () => {
        const tx = backend.positionAt("tx")
        const at = r!.engineMs()
        if (tx !== null) {
          sawTx = true
          if (tx < 5000 || tx > 7000) txOutside = true
          expect(Math.abs(tx - at)).toBeLessThan(100)
        }
        if (at > 7100) expect(tx).toBeNull() // silent between PTT intervals
      },
    })
    expect(sawTx).toBe(true)
    expect(txOutside).toBe(false)
  })

  it("applies independent mute and volume per stream", () => {
    r = rig(timeline(rxChunks(1), 60_000))
    r.scheduler.setGains({ rx: { muted: true, volume: 0.8 }, tx: { muted: false, volume: 0.25 } })
    expect(r.backend.gains).toEqual({ rx: 0, tx: 0.25 })
    r.scheduler.setGains({ rx: { muted: false, volume: 0.8 }, tx: { muted: true, volume: 2 } })
    expect(r.backend.gains).toEqual({ rx: 0.8, tx: 0 })
  })

  it("a mapping change (offset correction) re-anchors playback at the same radar time", async () => {
    r = rig(timeline(rxChunks(5), 300_000), { mapping: { firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 0 } })
    const { world, engine, backend, scheduler } = r
    engine.seek(1010)
    engine.play()
    await flush()
    world.advance(500)
    expect(Math.abs(backend.positionAt("rx")! - 10_500)).toBeLessThan(150)
    // The user decides the radar is 5 s late relative to audio: radar time 1010 now corresponds to capture 15 s.
    scheduler.setMapping(mappingOf({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 5000 }))
    await flush()
    world.advance(300)
    await flush()
    world.advance(200)
    const p = backend.positionAt("rx")!
    expect(p).toBeGreaterThan(15_000)
    expect(p).toBeLessThan(16_500)
  })

  it("counts unreadable chunks, stays silent for them and keeps going", async () => {
    const tl = timeline(rxChunks(3), 180_000)
    r = rig(tl)
    r.backend.failUrls.add(tl.mediaBaseUrl + tl.chunks[2].path)
    const { world, engine, backend, scheduler } = r
    engine.seek(112)
    engine.play()
    await flush()
    world.advance(100)
    await flush()
    world.advance(300)
    expect(scheduler.getStatus().loadErrors).toBeGreaterThan(0)
    world.advance(4000) // 116 s: chunk 1 plays
    expect(backend.positionAt("rx")).not.toBeNull()
    world.advance(6000) // crosses into the unreadable chunk 2: silent, no crash
    await flush()
    world.advance(500)
    expect(backend.positionAt("rx")).toBeNull()
    expect(scheduler.getStatus().loadErrors).toBeGreaterThan(0)
  })
})

describe("unreadable chunk accounting", () => {
  it("counts an unreadable chunk once however often it is retried", async () => {
    const tl = timeline(rxChunks(3), 180_000)
    r = rig(tl)
    const bad = tl.mediaBaseUrl + tl.chunks[2].path
    r.backend.failUrls.add(bad)
    const { world, engine, backend, scheduler } = r
    engine.seek(125) // inside the unreadable chunk (120-180 s)
    engine.play()
    await flush()
    // 40 s inside it: pump and preload ask for it again every 5 s (retryMs).
    for (let i = 0; i < 80; i++) {
      world.advance(500)
      await flush()
    }
    const attempts = backend.loadCalls.filter((u) => u === bad).length
    expect(attempts).toBeGreaterThanOrEqual(5)
    expect(scheduler.getStatus().loadErrors).toBe(1)
  })

  it("does not load a chunk again that will never be readable", async () => {
    r = rig(timeline([], 60_000))
    const { world, engine, backend, scheduler } = r
    let loads = 0
    backend.load = async () => {
      loads++
      throw new UnreadableChunkError("gone")
    }
    r.load(timeline(rxChunks(1), 60_000, "s2"))
    engine.play()
    await flush()
    for (let i = 0; i < 40; i++) {
      world.advance(500)
      await flush()
    }
    expect(loads).toBe(1)
    expect(scheduler.getStatus().loadErrors).toBe(1)
  })

  it("counts distinct unreadable chunks, and forgets one that later loads", async () => {
    const tl = timeline(rxChunks(4), 240_000)
    r = rig(tl)
    const bad1 = tl.mediaBaseUrl + tl.chunks[1].path
    const bad2 = tl.mediaBaseUrl + tl.chunks[2].path
    r.backend.failUrls.add(bad1)
    r.backend.failUrls.add(bad2)
    const { world, engine, backend, scheduler } = r
    engine.seek(100) // preloads chunks 1 and 2 (20 s ahead covers 120 s; chunk 1 starts at 60 s)
    engine.play()
    await flush()
    world.advance(500)
    await flush()
    engine.seek(115)
    await flush()
    world.advance(500)
    await flush()
    expect(scheduler.getStatus().loadErrors).toBe(2)
    backend.failUrls.delete(bad2)
    world.advance(6000) // past retryMs: chunk 2 loads this time
    await flush()
    world.advance(500)
    await flush()
    expect(scheduler.getStatus().loadErrors).toBe(1)
  })
})

describe("test double: overlap detection", () => {
  it("the fake backend flags two sources of one stream sounding at once (a double-play), but not back-to-back or cross-stream", () => {
    const world = new FakeWorld()
    const backend = new FakeBackend(world)
    const rx = rxChunks(1)[0]
    const buf = { durationSec: 60 }
    const req = (stream: "rx" | "tx", when: number, durationSec: number) => ({ stream, buffer: buf, when, offsetSec: 0, durationSec, rate: 1, chunk: { ...rx, stream } })
    backend.schedule(req("rx", 1, 0.5))
    backend.schedule(req("rx", 1.5, 0.5)) // gapless neighbour: fine
    backend.schedule(req("tx", 1.2, 0.5)) // other stream: fine
    expect(backend.overlaps).toEqual([])
    backend.schedule(req("rx", 1.9, 0.5)) // 100 ms over the previous one
    expect(backend.overlaps).toHaveLength(1)
    // A source cut off before the next starts does not count.
    const first = backend.schedule(req("tx", 5, 1))
    world.timeMs = 5200
    first.stop()
    backend.schedule(req("tx", 5.3, 1))
    expect(backend.overlaps).toHaveLength(1)
  })
})

describe("30 minute simulated run (AC-05)", () => {
  it("keeps audio within 250 ms of the engine at 1x with clock skew, frame jitter and stalls", async () => {
    const durationMs = 30 * 60_000
    // Capture gap in the RX track (chunk 7 missing) plus sparse TX chunks.
    const chunks = [...rxChunks(30, [7]), ...Array.from({ length: 20 }, (_, i) => txChunk(i + 1, 40_000 + i * 85_000, 2_500))]
    // The radar log starts 90 s into the recording; engine seconds are the unwrapped log clock.
    r = rig(timeline(chunks, durationMs), { skew: 0.0004, latencySec: 0.045, mapping: { firstLogTimeSeconds: 64_909, firstLogTimeCaptureOffsetMs: -90_000 } })
    const { world, engine, backend, scheduler } = r
    engine.setRange(64_909 + 90, 64_909 + 90 + 1800 - 90, 64_909 + 90) // radar covers capture 0 .. duration
    engine.play()
    await flush()

    // Deterministic pseudo-random frame jitter (8..33 ms) with occasional 280 ms hitches (clamped by the engine).
    let seed = 12345
    const rnd = () => (seed = (seed * 1664525 + 1013904223) >>> 0) / 2 ** 32
    const jitter = () => (rnd() < 0.002 ? 280 : 8 + rnd() * 25)

    let samples = 0
    let heardSamples = 0
    let maxDrift = 0
    let gapHeard = 0
    let maxCache = 0
    let sawResync = 0
    let lastSourceCount = 0
    const step = async (ms: number) => {
      world.advance(ms, {
        frameMs: jitter,
        after: () => {
          const engineMs = r!.engineMs()
          const p = backend.heardAt("rx") // what the listener hears: rendered position minus the 45 ms device latency
          samples++
          maxCache = Math.max(maxCache, scheduler.cachedChunks)
          if (p !== null) {
            heardSamples++
            maxDrift = Math.max(maxDrift, Math.abs(p - engineMs))
            if (p > 7 * 60_000 + 200 && p < 8 * 60_000 - 200) gapHeard++ // audio from inside the missing chunk
          }
        },
      })
      await flush()
    }
    // Run in 500 ms slices so decode promises settle between them.
    const slices = (durationMs - 90_000 - 5000) / 500
    for (let i = 0; i < slices; i++) {
      await step(500)
      if (backend.sources.length !== lastSourceCount) lastSourceCount = backend.sources.length
    }
    // Re-anchors = distinct instants at which not-yet-finished sources were stopped.
    sawResync = new Set(backend.sources.filter((s) => s.stoppedAt !== null && s.stoppedAt < s.req.when + s.req.durationSec / s.req.rate).map((s) => s.stoppedAt)).size

    expect(samples).toBeGreaterThan(80_000) // a real 30 minutes of frames
    expect(heardSamples / samples).toBeGreaterThan(0.9) // audio present outside the capture gap (1 of 30 minutes)
    expect(maxDrift).toBeLessThan(250) // the acceptance target
    // And with real margin: tolerance (80 ms) + a few frames, not just "under the line".
    expect(maxDrift).toBeLessThan(160)
    expect(gapHeard).toBe(0) // silence inside the capture gap
    expect(maxCache).toBeLessThanOrEqual(4) // bounded memory: current + next RX chunk plus a TX chunk or two
    expect(sawResync).toBeGreaterThan(0) // 400 ppm skew over 30 minutes needed corrections
    expect(sawResync).toBeLessThan(200) // ...but not constant re-anchoring
    expect(backend.loadCalls.length).toBeLessThan(60) // each chunk fetched ~once
  }, 120_000)
})
