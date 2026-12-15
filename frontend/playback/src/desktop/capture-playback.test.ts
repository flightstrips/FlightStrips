import { describe, expect, it, vi } from "vitest"
import { makeSession } from "@/test/fixtures"
import { FakeBridge } from "./fake-bridge"
import { alignment, detail, manifest, SESSION_ID } from "@/test/capture-fixtures"
import {
  buildPlayback,
  captureCacheId,
  fetchRadarFile,
  isCaptureCacheId,
  RADAR_RANGE_BYTES,
  loadRadar,
  prepareCapturePlayback,
  withAlignment,
  type RadarDeps,
} from "./capture-playback"

const radar = makeSession({ id: "imported-id", startTime: 1000, endTime: 1100 })

describe("buildPlayback", () => {
  it("no log: runs on capture time with no aircraft and says it is awaiting the log", () => {
    const p = buildPlayback(detail(), null, null)
    expect(p.radarStatus).toBe("awaiting-log")
    expect(p.session.tracks).toEqual([])
    expect(p.range).toEqual({ start: 0, end: 180 })
    expect(p.mapping).toEqual({ anchorSeconds: 0, anchorCaptureMs: 0 })
    expect(p.initialTime).toBe(0)
    expect(p.coverage).toBeNull()
    expect(p.timeline.chunks).toHaveLength(3)
    expect(p.session.id).toBe(captureCacheId(SESSION_ID))
  })

  it("log attached but not aligned: still capture time, keeps the parsed log for the alignment dialog", () => {
    const p = buildPlayback(detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: null } }) }), radar, null)
    expect(p.radarStatus).toBe("needs-alignment")
    expect(p.radar).toBe(radar)
    expect(p.session.tracks).toEqual([])
    expect(p.range).toEqual({ start: 0, end: 180 })
  })

  it("aligned: the map shows the log, the engine range is the union with the recording, coverage is reported", () => {
    const a = alignment({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 20_000 }) // log starts 20 s into the recording
    const p = buildPlayback(detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: a } }) }), radar, null)
    expect(p.radarStatus).toBe("aligned")
    expect(p.session.tracks.length).toBeGreaterThan(0)
    expect(p.session.id).toBe(captureCacheId(SESSION_ID))
    expect(p.mapping).toEqual({ anchorSeconds: 1000, anchorCaptureMs: 20_000 })
    expect(p.range).toEqual({ start: 980, end: 1160 }) // audio spans 980..1160 on the radar clock
    expect(p.coverage?.coverage).toBe("surrounds-radar")
    expect(p.initialTime).toBe(1000) // first position report of the log
  })

  it("ignores a stored alignment that belongs to a different log", () => {
    const a = alignment({ firstLogTimeSeconds: 5000 }) // the log starts at 1000
    const p = buildPlayback(detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: a } }) }), radar, null)
    expect(p.radarStatus).toBe("needs-alignment")
    expect(p.alignment).toBeNull()
  })

  it("a log that cannot be read: audio-only with the reason", () => {
    const p = buildPlayback(detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: alignment() } }) }), null, "Not a EuroScope log")
    expect(p.radarStatus).toBe("load-failed")
    expect(p.radarError).toBe("Not a EuroScope log")
    expect(p.range.end).toBe(180)
  })

  it("withAlignment applies a new alignment without re-reading the log", () => {
    const p0 = buildPlayback(detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: null } }) }), radar, null)
    const p1 = withAlignment(p0, alignment())
    expect(p1.radarStatus).toBe("aligned")
    expect(p1.radar).toBe(radar)
    expect(withAlignment(p1, null).radarStatus).toBe("needs-alignment")
  })
})

describe("cache ids", () => {
  it("keys the parsed radar by the capture session id and recognises it", () => {
    expect(captureCacheId("abc")).toBe("capture:abc")
    expect(isCaptureCacheId("capture:abc")).toBe(true)
    expect(isCaptureCacheId("5f3c")).toBe(false)
  })
})

describe("loadRadar", () => {
  const attached = detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: null } }) })
  const parsed = makeSession({ id: "random", name: "euroscope", startTime: 1000, endTime: 1100 })
  const deps = (over: Partial<RadarDeps> = {}): RadarDeps => ({
    loadCached: vi.fn(async () => undefined),
    saveCached: vi.fn(async () => undefined),
    fetchFile: vi.fn(async () => new File(["x"], "euroscope.txt")),
    importFile: vi.fn(async (_f, onProgress) => {
      onProgress(1)
      return parsed
    }),
    ...over,
  })

  it("fetches through mediaBaseUrl, imports with the existing importer and caches under the capture id", async () => {
    const d = deps()
    const progress: number[] = []
    const r = await loadRadar(attached, d, { onProgress: (p) => progress.push(p) })
    expect(d.fetchFile).toHaveBeenCalledWith(`http://esmedia.localhost/${SESSION_ID}/radar/euroscope.txt`, expect.anything())
    expect(r.session.id).toBe(captureCacheId(SESSION_ID))
    expect(r.session.name).toContain("EKCH_APP")
    expect(d.saveCached).toHaveBeenCalledWith(expect.objectContaining({ id: captureCacheId(SESSION_ID) }))
    expect(r.fromCache).toBe(false)
    expect(progress.at(-1)).toBe(1)
  })

  it("uses the cache and never touches the network when the log was parsed before", async () => {
    const d = deps({ loadCached: vi.fn(async () => makeSession({ id: captureCacheId(SESSION_ID) })) })
    const r = await loadRadar(attached, d)
    expect(r.fromCache).toBe(true)
    expect(d.fetchFile).not.toHaveBeenCalled()
    expect(d.importFile).not.toHaveBeenCalled()
  })

  it("a full or unavailable cache is a warning, not a failure", async () => {
    const d = deps({ saveCached: vi.fn(async () => Promise.reject(new Error("quota"))) })
    const r = await loadRadar(attached, d)
    expect(r.cacheWarning).toMatch(/quota/)
    expect(r.session.tracks.length).toBeGreaterThan(0)
  })

  it("a damaged cache entry falls back to re-reading the log", async () => {
    const d = deps({ loadCached: vi.fn(async () => Promise.reject(new Error("corrupt"))) })
    const r = await loadRadar(attached, d)
    expect(r.fromCache).toBe(false)
    expect(d.importFile).toHaveBeenCalled()
  })
})

describe("prepareCapturePlayback", () => {
  it("opens an audio-only session without touching the radar machinery", async () => {
    const bridge = new FakeBridge()
    bridge.addSession(detail())
    const d: RadarDeps = { loadCached: vi.fn(), saveCached: vi.fn(), fetchFile: vi.fn(), importFile: vi.fn() }
    const p = await prepareCapturePlayback(bridge, SESSION_ID, { deps: d })
    expect(p.radarStatus).toBe("awaiting-log")
    expect(d.fetchFile).not.toHaveBeenCalled()
  })

  it("turns a radar failure into radarStatus instead of failing the open", async () => {
    const bridge = new FakeBridge()
    bridge.addSession(detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: null } }) }))
    const d: RadarDeps = {
      loadCached: vi.fn(async () => undefined),
      saveCached: vi.fn(),
      fetchFile: vi.fn(async () => new File(["x"], "e.txt")),
      importFile: vi.fn(async () => Promise.reject(new Error("No message headers"))),
    }
    const p = await prepareCapturePlayback(bridge, SESSION_ID, { deps: d })
    expect(p.radarStatus).toBe("load-failed")
    expect(p.radarError).toBe("No message headers")
    expect(p.timeline.chunks).toHaveLength(3)
  })

  it("rejects when native cannot return the session", async () => {
    const bridge = new FakeBridge()
    await expect(prepareCapturePlayback(bridge, "nope")).rejects.toMatchObject({ code: "not-found" })
  })
})

describe("fetchRadarFile", () => {
  it("streams the body, reports progress and returns a File for the importer", async () => {
    const enc = new TextEncoder()
    const chunks = [enc.encode("[18:01:49 >>>> A] "), enc.encode("@N:SAS1:1000:1:55:12:1000:200:0:0\n")]
    const total = chunks.reduce((n, c) => n + c.length, 0)
    const body = new ReadableStream<Uint8Array>({
      start(c) {
        chunks.forEach((x) => c.enqueue(x))
        c.close()
      },
    })
    vi.stubGlobal("fetch", vi.fn(async () => new Response(body, { headers: { "content-length": String(total) } })))
    try {
      const progress: number[] = []
      const f = await fetchRadarFile("http://esmedia.localhost/s/radar/euroscope.txt", { onProgress: (p) => progress.push(p) })
      expect(f.name).toBe("euroscope.txt")
      expect(f.size).toBe(total)
      expect(progress.at(-1)).toBe(1)
      expect(progress).toEqual([...progress].sort((a, b) => a - b))
    } finally {
      vi.unstubAllGlobals()
    }
  })

  /**
   * A stand-in for native's esmedia: whole-file reads (no Range) are refused above `wholeFileLimit` (native: 512 MiB, 413), and
   * every ranged answer is capped at `cap` (native: 16 MiB). The file content is a byte pattern so the result can be checked.
   */
  function esmedia(size: number, { cap = RADAR_RANGE_BYTES, wholeFileLimit = 20 * 1024 * 1024, ignoreRange = false } = {}) {
    const bytes = new Uint8Array(size)
    for (let i = 0; i < size; i++) bytes[i] = i % 251
    const requests: { range: string | null; status: number; bytes: number }[] = []
    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
      const range = new Headers(init?.headers).get("range")
      const reply = (res: Response, n: number) => {
        requests.push({ range, status: res.status, bytes: n })
        return res
      }
      if (!range || ignoreRange) {
        if (size > wholeFileLimit) return reply(new Response("use Range", { status: 413 }), 0)
        return reply(new Response(bytes, { status: 200, headers: { "content-length": String(size) } }), size)
      }
      const m = /^bytes=(\d+)-(\d*)$/.exec(range)!
      const a = Number(m[1])
      if (a >= size) return reply(new Response(null, { status: 416, headers: { "content-range": `bytes */${size}` } }), 0)
      const b = Math.min(size - 1, m[2] === "" ? size - 1 : Number(m[2]), a + cap - 1)
      return reply(new Response(bytes.slice(a, b + 1), { status: 206, headers: { "content-range": `bytes ${a}-${b}/${size}`, "content-length": String(b - a + 1) } }), b - a + 1)
    })
    return { bytes, requests, fetchMock }
  }
  const sameBytes = async (f: File, bytes: Uint8Array) => {
    const got = new Uint8Array(await f.arrayBuffer())
    expect(got.length).toBe(bytes.length)
    for (const i of [0, 1, 250, 251, 16 * 1024 * 1024 - 1, 16 * 1024 * 1024, 32 * 1024 * 1024 + 7, bytes.length - 1].filter((x) => x < bytes.length)) expect(got[i]).toBe(bytes[i])
    expect(got.every((v, i) => v === bytes[i])).toBe(true)
  }

  it("reads a log larger than native will serve in one answer as consecutive ranges of at most 16 MiB", async () => {
    // 40 MiB + 13 B: above the (scaled) whole-file limit, so a request without Range would be refused with 413.
    const srv = esmedia(40 * 1024 * 1024 + 13)
    vi.stubGlobal("fetch", srv.fetchMock)
    try {
      const progress: number[] = []
      const f = await fetchRadarFile("http://esmedia.localhost/s/radar/euroscope.txt", { onProgress: (p) => progress.push(p) })
      expect(f.name).toBe("euroscope.txt")
      await sameBytes(f, srv.bytes)
      // Every request carried a Range, none asked for more than 16 MiB, and they were consecutive.
      expect(srv.requests.every((r) => r.range !== null && r.status === 206)).toBe(true)
      expect(srv.requests.map((r) => r.range)).toEqual(["bytes=0-16777215", "bytes=16777216-33554431", "bytes=33554432-50331647"])
      expect(Math.max(...srv.requests.map((r) => r.bytes))).toBeLessThanOrEqual(RADAR_RANGE_BYTES)
      expect(progress.at(-1)).toBe(1)
      expect(progress).toEqual([...progress].sort((a, b) => a - b))
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("follows Content-Range when native answers with less than was asked for", async () => {
    const srv = esmedia(1_000_003, { cap: 300_000 })
    vi.stubGlobal("fetch", srv.fetchMock)
    try {
      const f = await fetchRadarFile("http://esmedia.localhost/s/radar/euroscope.txt")
      await sameBytes(f, srv.bytes)
      expect(srv.requests).toHaveLength(4)
      expect(srv.requests.map((r) => r.range)).toEqual(["bytes=0-16777215", "bytes=300000-17077215", "bytes=600000-17377215", "bytes=900000-17677215"])
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("accepts a whole-body answer when the server ignores Range (small file), and an empty file", async () => {
    const small = esmedia(5000, { ignoreRange: true })
    vi.stubGlobal("fetch", small.fetchMock)
    try {
      await sameBytes(await fetchRadarFile("http://x/y"), small.bytes)
      const empty = esmedia(0)
      vi.stubGlobal("fetch", empty.fetchMock)
      expect((await fetchRadarFile("http://x/y")).size).toBe(0)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("fails plainly on a part that is cut short, a reply without Content-Range, or a range that does not continue", async () => {
    try {
      vi.stubGlobal("fetch", vi.fn(async () => new Response(new Uint8Array(10), { status: 206, headers: { "content-range": "bytes 0-99/200" } })))
      await expect(fetchRadarFile("http://x/y")).rejects.toThrow(/cut short/)
      vi.stubGlobal("fetch", vi.fn(async () => new Response(new Uint8Array(10), { status: 206 })))
      await expect(fetchRadarFile("http://x/y")).rejects.toThrow(/bad range reply/)
      vi.stubGlobal("fetch", vi.fn(async () => new Response(new Uint8Array(10), { status: 206, headers: { "content-range": "bytes 5-14/20" } })))
      await expect(fetchRadarFile("http://x/y")).rejects.toThrow(/bad range reply/)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("passes the abort signal to every ranged request", async () => {
    const srv = esmedia(3_000_000, { cap: 1_000_000 })
    const seen: (AbortSignal | null | undefined)[] = []
    vi.stubGlobal("fetch", vi.fn(async (u: string, init?: RequestInit) => (seen.push(init?.signal), srv.fetchMock(u, init))))
    try {
      const ac = new AbortController()
      await fetchRadarFile("http://x/y", { signal: ac.signal })
      expect(seen).toHaveLength(3)
      expect(seen.every((s) => s === ac.signal)).toBe(true)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("reports an HTTP failure plainly", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("nope", { status: 404 })))
    try {
      await expect(fetchRadarFile("http://x/y")).rejects.toThrow(/HTTP 404/)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
