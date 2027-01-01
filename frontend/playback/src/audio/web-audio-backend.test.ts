import { describe, expect, it, vi } from "vitest"
import { WebAudioBackend } from "./web-audio-backend"
import { loadAudioGains, saveAudioGains } from "./audio-settings"
import { UnreadableChunkError, type ChunkRecord } from "./types"

function fakeContext() {
  const calls: unknown[][] = []
  const param = () => ({ value: 1, cancelScheduledValues: vi.fn(), setValueAtTime: vi.fn(), linearRampToValueAtTime: vi.fn(), setTargetAtTime: vi.fn() })
  const node = () => ({ connect: vi.fn(), disconnect: vi.fn(), gain: param() })
  const ctx = {
    currentTime: 5,
    state: "suspended" as string,
    destination: {},
    resume: vi.fn(async () => {
      ctx.state = "running"
    }),
    createGain: vi.fn(node),
    createBufferSource: vi.fn(() => ({ ...node(), buffer: null, playbackRate: { value: 1 }, start: vi.fn((...a: unknown[]) => calls.push(["start", ...a])), stop: vi.fn((...a: unknown[]) => calls.push(["stop", ...a])), onended: null })),
    decodeAudioData: vi.fn(async () => ({ duration: 60 }) as unknown as AudioBuffer),
  }
  return { ctx, calls }
}

const chunk: ChunkRecord = { stream: "rx", path: "audio/rx/000001.wav", startMs: 0, durationMs: 60_000, sampleRate: 48000, channels: 2, frames: 2_880_000 }

describe("WebAudioBackend", () => {
  it("decodes what the given reader returns, without a fetch of its own", async () => {
    const { ctx } = fakeContext()
    const fetch = vi.spyOn(globalThis, "fetch")
    const sound = new ArrayBuffer(3)
    const read = vi.fn(async () => sound)
    const { signal } = new AbortController()
    try {
      await expect(new WebAudioBackend(() => ctx as never).load("received-1", signal, read)).resolves.toMatchObject({ durationSec: 60 })
      expect(read).toHaveBeenCalledExactlyOnceWith(signal)
      expect(ctx.decodeAudioData).toHaveBeenCalledExactlyOnceWith(sound)
      expect(fetch).not.toHaveBeenCalled()
    } finally {
      fetch.mockRestore()
    }
  })

  it("tells sound it cannot decode from sound it could not get", async () => {
    const { ctx } = fakeContext()
    const backend = new WebAudioBackend(() => ctx as never)
    const { signal } = new AbortController()
    ctx.decodeAudioData.mockRejectedValueOnce(new DOMException("unsupported", "EncodingError"))
    await expect(backend.load("received-1", signal, async () => new ArrayBuffer(1))).rejects.toBeInstanceOf(UnreadableChunkError)
    await expect(backend.load("received-1", signal, async () => { throw new TypeError("Failed to fetch") })).rejects.not.toBeInstanceOf(UnreadableChunkError)
  })

  it("creates no AudioContext until it is needed, and reports suspended meanwhile", () => {
    const factory = vi.fn()
    const b = new WebAudioBackend(factory as never)
    expect(b.state).toBe("suspended")
    expect(b.currentTime).toBe(0)
    b.setGain("rx", 0.5)
    expect(factory).not.toHaveBeenCalled()
  })

  it("resume creates the context, applies the remembered gains and starts it", async () => {
    const { ctx } = fakeContext()
    const b = new WebAudioBackend(() => ctx as never)
    b.setGain("tx", 0)
    await b.resume()
    expect(ctx.resume).toHaveBeenCalled()
    expect(b.state).toBe("running")
    const gains = ctx.createGain.mock.results.map((r) => r.value.gain.value)
    expect(gains).toEqual([1, 0]) // rx, tx
  })

  it("reports baseLatency + outputLatency as the output latency, tolerating a platform that reports less or nothing", async () => {
    const { ctx } = fakeContext()
    const b = new WebAudioBackend(() => ctx as never)
    expect(b.outputLatencySec).toBe(0) // no context yet
    await b.resume()
    const c = ctx as unknown as { baseLatency?: number; outputLatency?: number }
    c.baseLatency = 0.01
    c.outputLatency = 0.03
    expect(b.outputLatencySec).toBeCloseTo(0.04, 6)
    c.outputLatency = undefined // Safari: no outputLatency
    expect(b.outputLatencySec).toBeCloseTo(0.01, 6)
    c.baseLatency = Number.NaN
    c.outputLatency = -1
    expect(b.outputLatencySec).toBe(0)
  })

  it("asks for the lowest-latency output ('interactive'), so the reported latency it compensates for is as small as the device allows", async () => {
    const { ctx } = fakeContext()
    const seen: unknown[] = []
    vi.stubGlobal(
      "AudioContext",
      class {
        constructor(options: unknown) {
          seen.push(options)
          return ctx
        }
      },
    )
    try {
      await new WebAudioBackend().resume()
      expect(seen).toEqual([{ latencyHint: "interactive" }])
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("fetches and decodes a chunk, rejecting HTTP errors", async () => {
    const { ctx } = fakeContext()
    const b = new WebAudioBackend(() => ctx as never)
    const fetchMock = vi.fn(async (url: string) => (url.endsWith("ok.wav") ? new Response(new Uint8Array([1, 2, 3])) : new Response("no", { status: 404 })))
    vi.stubGlobal("fetch", fetchMock)
    try {
      const buf = await b.load("http://esmedia.localhost/s/ok.wav", new AbortController().signal)
      expect(buf.durationSec).toBe(60)
      await expect(b.load("http://esmedia.localhost/s/missing.wav", new AbortController().signal)).rejects.toThrow(/404/)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("schedules start(when, offset, duration) at the requested rate and fades out on stop", async () => {
    const { ctx, calls } = fakeContext()
    const b = new WebAudioBackend(() => ctx as never)
    vi.stubGlobal("fetch", async () => new Response(new Uint8Array([1])))
    try {
      const buffer = await b.load("http://x/a.wav", new AbortController().signal)
      const s = b.schedule({ stream: "rx", buffer, when: 7, offsetSec: 1.5, durationSec: 0.5, rate: 2, chunk })
      expect(calls[0]).toEqual(["start", 7, 1.5, 0.5])
      s.stop()
      s.stop() // idempotent
      const stops = calls.filter((c) => c[0] === "stop")
      expect(stops).toHaveLength(1)
      expect(stops[0][1] as number).toBeGreaterThan(5) // a few ms after "now" (5), not immediate
      expect(stops[0][1] as number).toBeLessThan(5.05)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

describe("audio settings", () => {
  const mem = () => {
    const m = new Map<string, string>()
    return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) }
  }
  it("round-trips RX/TX mute and volume independently", () => {
    const s = mem()
    saveAudioGains({ rx: { muted: true, volume: 0.3 }, tx: { muted: false, volume: 0.9 } }, s)
    expect(loadAudioGains(s)).toEqual({ rx: { muted: true, volume: 0.3 }, tx: { muted: false, volume: 0.9 } })
  })
  it("falls back to defaults and clamps bad values", () => {
    expect(loadAudioGains(mem())).toEqual({ rx: { muted: false, volume: 1 }, tx: { muted: false, volume: 1 } })
    const bad = { getItem: () => JSON.stringify({ rx: { muted: "yes", volume: 7 }, tx: { volume: -1 } }) }
    expect(loadAudioGains(bad)).toEqual({ rx: { muted: false, volume: 1 }, tx: { muted: false, volume: 0 } })
    expect(loadAudioGains({ getItem: () => "{nope" })).toEqual({ rx: { muted: false, volume: 1 }, tx: { muted: false, volume: 1 } })
  })
})
