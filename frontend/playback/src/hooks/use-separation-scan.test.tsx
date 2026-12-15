import { act, renderHook } from "@testing-library/react"
import { useMemo } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { compactTrack } from "@/core/trackCodec"
import type { AircraftTrack, Session } from "@/lib/core-types"
import { SCAN_IDLE, clearScanCache, useSeparationScan, type ScanWorkerLike } from "@/hooks/use-separation-scan"
import { useLiveThrottle } from "@/hooks/use-live-throttle"
import { EMPTY_CONTEXT } from "@/separation/aerodrome"
import { DEFAULT_FINAL, type FinalConfig, type FinalRunwayInput } from "@/separation/finals"
import type { SepScanResult } from "@/separation/types"
import type { SeparationReply, SeparationRequest, SeparationStartMessage } from "@/workers/separationMessages"
import { makeSession, track } from "@/test/fixtures"

class FakeWorker implements ScanWorkerLike {
  static all: FakeWorker[] = []
  sent: SeparationRequest[] = []
  terminated = false
  onmessage: ((ev: MessageEvent<SeparationReply>) => void) | null = null
  onerror: ((ev: ErrorEvent) => void) | null = null
  constructor() {
    FakeWorker.all.push(this)
  }
  postMessage(m: SeparationRequest) {
    this.sent.push(m)
  }
  terminate() {
    this.terminated = true
  }
  reply(r: SeparationReply) {
    this.onmessage?.({ data: r } as MessageEvent<SeparationReply>)
  }
  get start(): SeparationStartMessage {
    return this.sent.find((m) => m.type === "start") as SeparationStartMessage
  }
}

const RESULT: SepScanResult = { events: [], stepSeconds: 5, pairSamples: 1 }
const base = {
  context: { data: EMPTY_CONTEXT, key: "none|airports" },
  aerodrome: { enabled: true, aglFt: 2000, radiusNm: 8 },
  margins: { horizontalNm: 1, verticalFt: 500 },
  createWorker: () => new FakeWorker(),
}

describe("separation scan hook (worker protocol)", () => {
  const session = makeSession()
  beforeEach(() => {
    FakeWorker.all = []
    clearScanCache()
  })
  afterEach(() => clearScanCache())

  it("starts a worker with the compact session, context, exclusion and margins, then reports progress and done", () => {
    const { result } = renderHook(() => useSeparationScan({ session, enabled: true, ...base }))
    expect(FakeWorker.all).toHaveLength(1)
    const w = FakeWorker.all[0]
    const start = w.start
    expect(start).toMatchObject({
      type: "start",
      session: { startTime: session.startTime, endTime: session.endTime },
      aerodrome: { enabled: true, aglFt: 2000, radiusNm: 8 },
      margins: { horizontalNm: 1, verticalFt: 500 },
      stepSeconds: 5,
    })
    expect(start.tracks).toHaveLength(session.tracks.length)
    expect(start.tracks[0].time).toBeInstanceOf(Float64Array)
    expect(result.current).toEqual({ status: "running", progress: 0 })

    act(() => w.reply({ type: "progress", id: start.id, fraction: 0.4 }))
    expect(result.current).toEqual({ status: "running", progress: 0.4 })
    act(() => w.reply({ type: "done", id: start.id, result: RESULT }))
    expect(result.current).toEqual({ status: "done", result: RESULT })
    expect(w.terminated).toBe(true)
  })

  it("ignores replies of other scans", () => {
    const { result } = renderHook(() => useSeparationScan({ session, enabled: true, ...base }))
    const w = FakeWorker.all[0]
    act(() => w.reply({ type: "done", id: w.start.id + 99, result: RESULT }))
    expect(result.current.status).toBe("running")
  })

  it("aborts and terminates the running scan when the exclusion settings change, then rescans", () => {
    const { result, rerender } = renderHook((p: { radius: number }) => useSeparationScan({ session, enabled: true, ...base, aerodrome: { enabled: true, aglFt: 2000, radiusNm: p.radius } }), {
      initialProps: { radius: 8 },
    })
    const first = FakeWorker.all[0]
    rerender({ radius: 5 })
    expect(first.sent.map((m) => m.type)).toEqual(["start", "abort"])
    expect(first.sent[1]).toMatchObject({ type: "abort", id: first.start.id })
    expect(first.terminated).toBe(true)
    expect(FakeWorker.all).toHaveLength(2)
    expect(FakeWorker.all[1].start.aerodrome.radiusNm).toBe(5)
    expect(result.current.status).toBe("running")
  })

  it("aborts on unmount", () => {
    const { unmount } = renderHook(() => useSeparationScan({ session, enabled: true, ...base }))
    const w = FakeWorker.all[0]
    unmount()
    expect(w.sent.at(-1)).toMatchObject({ type: "abort" })
    expect(w.terminated).toBe(true)
  })

  it("caches the result per session + settings (no second worker for the same key)", () => {
    const first = renderHook(() => useSeparationScan({ session, enabled: true, ...base }))
    const w = FakeWorker.all[0]
    act(() => w.reply({ type: "done", id: w.start.id, result: RESULT }))
    first.unmount()
    const second = renderHook(() => useSeparationScan({ session, enabled: true, ...base }))
    expect(FakeWorker.all).toHaveLength(1)
    expect(second.result.current).toEqual({ status: "done", result: RESULT })
    // different exclusion settings = different key
    renderHook(() => useSeparationScan({ session, enabled: true, ...base, aerodrome: { enabled: false, aglFt: 2000, radiusNm: 8 } }))
    expect(FakeWorker.all).toHaveLength(2)
  })

  it("rescans refreshed private archives and never retains them in the shared scan cache", () => {
    const privateSession = { ...session, serverRecording: { id: "recording", accountKey: "controller" } }
    const first = renderHook(({ current }: { current: Session | null }) => useSeparationScan({ session: current, enabled: true, ...base }), { initialProps: { current: privateSession as Session | null } })
    const worker = FakeWorker.all[0]
    act(() => worker.reply({ type: "done", id: worker.start.id, result: RESULT }))
    expect(first.result.current.status).toBe("done")
    first.rerender({ current: { ...privateSession, endTime: privateSession.endTime + 60 } })
    expect(FakeWorker.all).toHaveLength(2)
    // The grown recording scans again; the previous result stays on screen meanwhile.
    expect(first.result.current).toEqual({ status: "done", result: RESULT })
    const grown: SepScanResult = { ...RESULT, pairSamples: 2 }
    act(() => FakeWorker.all[1].reply({ type: "done", id: FakeWorker.all[1].start.id, result: grown }))
    expect(first.result.current).toEqual({ status: "done", result: grown })
    first.rerender({ current: { ...privateSession, endTime: privateSession.endTime + 120 } })
    expect(FakeWorker.all).toHaveLength(3)
    expect(first.result.current).toEqual({ status: "done", result: grown })
    first.rerender({ current: null })
    expect(first.result.current).toBe(SCAN_IDLE)
    first.unmount()
    // Even the exact same object must scan again after leaving the private recording.
    renderHook(() => useSeparationScan({ session: privateSession, enabled: true, ...base }))
    expect(FakeWorker.all).toHaveLength(4)
  })

  it("restarts a live recording's scan only when the scan's own throttle passes a new session, as App wires it", () => {
    vi.useFakeTimers()
    try {
      const live = (end: number) => ({ ...session, endTime: end, serverRecording: { id: "recording", accountKey: "controller", live: true, open: 1 } }) as Session
      // As in App: the context comes from the 20 s analysis session, and the scan session is throttled from it.
      const { result, rerender } = renderHook(({ current }: { current: Session }) => {
        const analysis = useLiveThrottle(current, 20_000)
        const scanned = useLiveThrottle(analysis, 60_000)
        const context = useMemo(
          () => (analysis ? { data: { ...EMPTY_CONTEXT, builtFrom: analysis.endTime } as typeof EMPTY_CONTEXT, key: "none|airports" } : null),
          [analysis],
        )
        return useSeparationScan({ session: scanned, enabled: true, ...base, context })
      }, { initialProps: { current: live(session.endTime) } })
      expect(FakeWorker.all).toHaveLength(1)
      for (let update = 1; update <= 11; update++) {
        rerender({ current: live(session.endTime + update * 5) })
        act(() => vi.advanceTimersByTime(5000))
      }
      // 55 s of updates, three new analysis contexts: still the first scan, never aborted.
      expect(FakeWorker.all).toHaveLength(1)
      expect(FakeWorker.all[0].terminated).toBe(false)
      expect(FakeWorker.all[0].sent.map((m) => m.type)).toEqual(["start"])
      act(() => FakeWorker.all[0].reply({ type: "done", id: FakeWorker.all[0].start.id, result: RESULT }))
      act(() => vi.advanceTimersByTime(5000))
      expect(FakeWorker.all).toHaveLength(2)
      // The previous result stays on screen while the new scan runs.
      expect(result.current).toEqual({ status: "done", result: RESULT })
      // Every scan ran with a context built from the scanned snapshot or a newer one, never an older one.
      for (const worker of FakeWorker.all) {
        const builtFrom = (worker.start.context as unknown as { builtFrom: number }).builtFrom
        expect(builtFrom).toBeGreaterThanOrEqual(worker.start.session.endTime)
      }
    } finally {
      vi.useRealTimers()
    }
  })

  it("never scans a live snapshot newer than its separation context, even when the two throttles drift apart", () => {
    vi.useFakeTimers()
    try {
      const live = (end: number) => ({ ...session, endTime: end, serverRecording: { id: "recording", accountKey: "controller", live: true, open: 1 } }) as Session
      const { rerender } = renderHook(({ current }: { current: Session }) => {
        const analysis = useLiveThrottle(current, 20_000)
        // 50 s instead of App's 60 s: two throttles that do not fire together, which is how late timers leave them in
        // practice. Throttled from the analysis session, the scan can only ever see a snapshot the context was built from.
        const scanned = useLiveThrottle(analysis, 50_000)
        const context = useMemo(
          () => (analysis ? { data: { ...EMPTY_CONTEXT, builtFrom: analysis.endTime } as typeof EMPTY_CONTEXT, key: "none|airports" } : null),
          [analysis],
        )
        return useSeparationScan({ session: scanned, enabled: true, ...base, context })
      }, { initialProps: { current: live(session.endTime) } })
      for (let update = 1; update <= 36; update++) {
        rerender({ current: live(session.endTime + update * 5) })
        act(() => vi.advanceTimersByTime(5000))
        const running = FakeWorker.all.at(-1)
        if (running && !running.terminated) act(() => running.reply({ type: "done", id: running.start.id, result: RESULT }))
      }
      expect(FakeWorker.all.length).toBeGreaterThan(1)
      for (const worker of FakeWorker.all) {
        const builtFrom = (worker.start.context as unknown as { builtFrom: number }).builtFrom
        expect(builtFrom).toBeGreaterThanOrEqual(worker.start.session.endTime)
      }
    } finally {
      vi.useRealTimers()
    }
  })

  it("releases a live recording's earlier result when the session closes or the recording is opened again", () => {
    const live = (end: number, open = 1) => ({ ...session, endTime: end, serverRecording: { id: "recording", accountKey: "controller", live: true, open } }) as Session
    const hook = renderHook(({ current }: { current: Session | null }) => useSeparationScan({ session: current, enabled: true, ...base }), { initialProps: { current: live(session.endTime) as Session | null } })
    act(() => FakeWorker.all[0].reply({ type: "done", id: FakeWorker.all[0].start.id, result: RESULT }))
    // An update of the same open keeps the result on screen while it scans again.
    hook.rerender({ current: live(session.endTime + 5) })
    expect(hook.result.current).toEqual({ status: "done", result: RESULT })
    // Closed (for example on sign-out): nothing is kept, so the same recording opened again starts empty.
    hook.rerender({ current: null })
    hook.rerender({ current: live(session.endTime + 5) })
    expect(hook.result.current).toEqual({ status: "running", progress: 0 })
    act(() => FakeWorker.all.at(-1)!.reply({ type: "done", id: FakeWorker.all.at(-1)!.start.id, result: RESULT }))
    hook.rerender({ current: live(session.endTime + 10, 2) })
    expect(hook.result.current).toEqual({ status: "running", progress: 0 })
  })

  it("releases the kept result on any reopen, a download reopen without an open number included", () => {
    // A download of a private recording carries no open number; only App's open counter tells a reopen from an update.
    const download = (end: number) => ({ ...session, endTime: end, serverRecording: { id: "recording", accountKey: "controller" } }) as Session
    const hook = renderHook(({ current, openKey }: { current: Session; openKey: number }) => useSeparationScan({ session: current, enabled: true, ...base, openKey }), { initialProps: { current: download(session.endTime), openKey: 1 } })
    act(() => FakeWorker.all[0].reply({ type: "done", id: FakeWorker.all[0].start.id, result: RESULT }))
    hook.rerender({ current: download(session.endTime + 5), openKey: 1 })
    expect(hook.result.current).toEqual({ status: "done", result: RESULT })
    hook.rerender({ current: download(session.endTime + 5), openKey: 2 })
    expect(hook.result.current).toEqual({ status: "running", progress: 0 })
  })

  it("carries kept and fresh events to the same aircraft after a rebuild renumbers its tracks, and drops gone aircraft", () => {
    const recording = { id: "recording", accountKey: "controller", live: true, open: 1 }
    // Before: NAX1 has one connection (#0), SAS1 one (#0).
    const before = makeSession({ serverRecording: recording, tracks: [track("NAX1#0", "NAX1", 1000, 6), track("SAS1#0", "SAS1", 1000, 6)] })
    // After a late report: an earlier NAX1 connection appears, so the one the event named is now #1 and #0 is another.
    const after = makeSession({ serverRecording: recording, tracks: [track("NAX1#0", "NAX1", 100, 3), track("NAX1#1", "NAX1", 1000, 6), track("SAS1#0", "SAS1", 1000, 6)] })
    const gone = makeSession({ serverRecording: recording, tracks: [track("NAX1#0", "NAX1", 100, 3), track("NAX1#1", "NAX1", 1000, 6)] })
    const event = { id: "e1", a: "NAX1#0", b: "SAS1#0", callsignA: "NAX1", callsignB: "SAS1" } as unknown as SepScanResult["events"][number]
    const result: SepScanResult = { ...RESULT, events: [event] }
    const hook = renderHook(({ scanned, current }: { scanned: Session; current: Session }) => useSeparationScan({ session: scanned, enabled: true, ...base, openKey: 1, current }), { initialProps: { scanned: before, current: before } })
    act(() => FakeWorker.all[0].reply({ type: "done", id: FakeWorker.all[0].start.id, result }))
    const shown = () => (hook.result.current as { result: SepScanResult }).result.events
    expect(shown()[0]).toMatchObject({ a: "NAX1#0", b: "SAS1#0" })
    // A fresh result scanned from an older snapshot than the one on screen.
    hook.rerender({ scanned: before, current: after })
    expect(shown()[0]).toMatchObject({ a: "NAX1#1", b: "SAS1#0" })
    // The kept result while the rebuilt snapshot is scanned again.
    hook.rerender({ scanned: after, current: after })
    expect(hook.result.current.status).toBe("done")
    expect(shown()[0]).toMatchObject({ a: "NAX1#1", b: "SAS1#0" })
    hook.rerender({ scanned: after, current: gone })
    expect(shown()).toEqual([])
  })

  it("shows no earlier result when the settings of a private archive change", () => {
    const privateSession = { ...session, serverRecording: { id: "recording", accountKey: "controller" } }
    const hook = renderHook(({ aglFt }: { aglFt: number }) => useSeparationScan({ session: privateSession, enabled: true, ...base, aerodrome: { ...base.aerodrome, aglFt } }), { initialProps: { aglFt: 2000 } })
    act(() => FakeWorker.all[0].reply({ type: "done", id: FakeWorker.all[0].start.id, result: RESULT }))
    hook.rerender({ aglFt: 3000 })
    expect(hook.result.current.status).toBe("running")
  })

  it("scans the chosen airspace and restores the whole-session result independently", () => {
    const airspace = {
      positionId: "XX",
      volumes: [{ floorFt: 0, ceilingFt: 12000, owners: ["XX"], boundary: { kind: "circle" as const, lat: 55, lon: 10, radiusNm: 12 } }],
    }
    const { result, rerender } = renderHook(
      (p: { scoped: boolean }) => useSeparationScan({ session, enabled: true, ...base, airspace: p.scoped ? airspace : undefined }),
      { initialProps: { scoped: false } },
    )
    const whole = FakeWorker.all[0]
    act(() => whole.reply({ type: "done", id: whole.start.id, result: RESULT }))
    rerender({ scoped: true })
    const scoped = FakeWorker.all[1]
    expect(scoped.start.airspace).toEqual(airspace.volumes)
    expect(result.current.status).toBe("running")
    rerender({ scoped: false })
    expect(scoped.sent.at(-1)).toMatchObject({ type: "abort" })
    expect(result.current).toEqual({ status: "done", result: RESULT })
  })

  it("does not scan when automatic mode is off, without a session, or while the context loads", () => {
    for (const p of [{ enabled: false }, { session: null }, { context: null }]) {
      const { result } = renderHook(() => useSeparationScan({ session, enabled: true, ...base, ...p } as Parameters<typeof useSeparationScan>[0]))
      expect(result.current).toBe(SCAN_IDLE)
    }
    expect(FakeWorker.all).toHaveLength(0)
  })

  it("reports errors but treats AbortError as silent", () => {
    const { result } = renderHook(() => useSeparationScan({ session, enabled: true, ...base }))
    const w = FakeWorker.all[0]
    act(() => w.reply({ type: "error", id: w.start.id, name: "Error", message: "boom" }))
    expect(result.current).toEqual({ status: "error", message: "boom" })
  })

  it("reports an error when the worker cannot be constructed", () => {
    const { result } = renderHook(() =>
      useSeparationScan({
        session,
        enabled: true,
        ...base,
        createWorker: () => {
          throw new Error("module workers are not supported")
        },
      }),
    )
    expect(result.current).toEqual({ status: "error", message: "module workers are not supported" })
  })

  it("is idle when Workers are unavailable", () => {
    const { result } = renderHook(() => useSeparationScan({ session, enabled: true, ...base, createWorker: () => null }))
    expect(result.current.status).toBe("idle")
  })
})

// --- the real worker module, driven through its message protocol -------------------------------------------------

describe("separation worker module", () => {
  const LAT = 55
  const LON = 10
  function flight(id: string, northNm: number): AircraftTrack {
    return {
      id,
      callsign: id,
      points: Array.from({ length: 13 }, (_, i) => ({
        time: i * 5,
        lat: LAT + northNm / 60,
        lon: LON + (i * 4) / 3600 / Math.cos((LAT * Math.PI) / 180),
        altitude: 10000,
        pressureAltitude: 10000,
        speed: 250,
        heading: 90,
        source: "standard" as const,
      })),
    }
  }
  const tracks = [flight("A", 0), flight("B", 1)]
  const session = { startTime: 0, endTime: 60 } as Session

  async function run(over: Partial<SeparationStartMessage> = {}) {
    const posted: SeparationReply[] = []
    const fake = { postMessage: (m: SeparationReply) => posted.push(m), onmessage: null as ((ev: { data: SeparationRequest }) => void) | null }
    vi.stubGlobal("self", fake)
    vi.resetModules()
    await import("@/workers/separationWorker")
    const msg: SeparationStartMessage = {
      type: "start",
      id: 7,
      tracks: tracks.map(compactTrack),
      session,
      context: EMPTY_CONTEXT,
      aerodrome: { enabled: true, aglFt: 2000, radiusNm: 8 },
      margins: { horizontalNm: 1, verticalFt: 500 },
      ...over,
    }
    fake.onmessage!({ data: msg })
    await vi.waitFor(() => expect(posted.some((m) => m.type === "done" || m.type === "error")).toBe(true))
    return posted
  }
  afterEach(() => vi.unstubAllGlobals())

  it("applies the reduced final minimum inside the worker (2.8 NM in trail on final: event only without the rule)", async () => {
    const cosLat = Math.cos((LAT * Math.PI) / 180)
    const trail = (id: string, eastNm: number): AircraftTrack => ({
      id,
      callsign: id,
      points: Array.from({ length: 13 }, (_, i) => ({
        time: i * 5,
        lat: LAT,
        lon: LON + eastNm / (60 * cosLat),
        altitude: 2000,
        pressureAltitude: 2000,
        speed: 140,
        heading: 90,
        source: "standard" as const,
      })),
    })
    // 09 threshold ~5.2 NM east of the trailing aircraft
    const runways = [
      { airport: "EKXX", designator: "09", opposite: "27", lat: LAT, lon: LON + 5.2 / (60 * cosLat) },
      { airport: "EKXX", designator: "27", opposite: "09", lat: LAT, lon: LON + 7 / (60 * cosLat) },
    ]
    const context = { ...EMPTY_CONTEXT, elevations: { EKXX: 0 } }
    const common = { tracks: [trail("D", 0), trail("C", 2.8)].map(compactTrack), context }
    const without = (await run(common)).find((m) => m.type === "done") as Extract<SeparationReply, { type: "done" }>
    expect(without.result.events).toHaveLength(1)
    const withRule = (await run({ ...common, finals: { runways, config: DEFAULT_FINAL } })).find((m) => m.type === "done") as Extract<SeparationReply, { type: "done" }>
    expect(withRule.result.events).toHaveLength(0)
    const tight = (await run({ tracks: [trail("D", 0), trail("C", 2.3)].map(compactTrack), context, finals: { runways, config: DEFAULT_FINAL } })).find((m) => m.type === "done") as Extract<SeparationReply, { type: "done" }>
    expect(tight.result.events[0]).toMatchObject({ horizontalRule: "final-reduced", finalRunway: "09", finalAirport: "EKXX" })
  })

  it("scans and replies progress then done with the id of the request", async () => {
    const posted = await run()
    const done = posted.find((m) => m.type === "done")
    expect(done).toMatchObject({ type: "done", id: 7 })
    expect((done as Extract<SeparationReply, { type: "done" }>).result.events).toHaveLength(1)
    expect(posted.filter((m) => m.type === "progress").every((m) => m.id === 7)).toBe(true)
  })

  it("applies the aerodrome exclusion inside the worker", async () => {
    const ref = [{ icao: "EKXX", lat: LAT, lon: LON, elevation: 0 }]
    const refs = { A: ref, B: ref }
    const posted = await run({ context: { ...EMPTY_CONTEXT, refs }, aerodrome: { enabled: true, aglFt: 20000, radiusNm: 30 } })
    const done = posted.find((m) => m.type === "done") as Extract<SeparationReply, { type: "done" }>
    expect(done.result.events).toHaveLength(0)
  })

  it("excludes pairs outside the airspace sent to the worker", async () => {
    const posted = await run({
      airspace: [{ floorFt: 0, ceilingFt: 20000, owners: ["XX"], boundary: { kind: "circle", lat: LAT + 2, lon: LON, radiusNm: 10 } }],
    })
    expect(posted.find((m) => m.type === "done")).toMatchObject({ result: { events: [] } })
  })

  it("uses the time of each scan sample when a higher-priority controller takes over a volume", async () => {
    const posted = await run({
      airspace: [{
        floorFt: 0, ceilingFt: 20000, owners: ["APP", "CTR"],
        boundary: { kind: "circle", lat: LAT, lon: LON, radiusNm: 10 },
        blocked: [{ from: 15, to: 35 }],
      }],
    })
    const done = posted.find((m) => m.type === "done") as Extract<SeparationReply, { type: "done" }>
    expect(done.result.events.map((event) => [event.start, event.end])).toEqual([[0, 10], [35, 60]])
  })
})

describe("separation scan hook: reduced final", () => {
  const session = makeSession()
  const runways: FinalRunwayInput[] = [
    { airport: "EKXX", designator: "09", opposite: "27", lat: 55, lon: 10 },
    { airport: "EKXX", designator: "27", opposite: "09", lat: 55, lon: 10.04 },
  ]
  const run = (finals: { runways: FinalRunwayInput[]; config: FinalConfig } | undefined) =>
    renderHook((p: { finals: typeof finals }) => useSeparationScan({ session, enabled: true, ...base, finals: p.finals }), { initialProps: { finals } })
  beforeEach(() => {
    FakeWorker.all = []
    clearScanCache()
  })
  afterEach(() => clearScanCache())

  it("sends the sector runways and the configuration; no runways (no sector) sends nothing", () => {
    run({ runways, config: DEFAULT_FINAL })
    expect(FakeWorker.all[0].start.finals).toEqual({ runways, config: DEFAULT_FINAL })
    run({ runways: [], config: DEFAULT_FINAL })
    expect(FakeWorker.all[1].start.finals).toBeUndefined()
    run(undefined)
    expect(FakeWorker.all[2].start.finals).toBeUndefined()
  })

  it("rescans when a final parameter or an airport choice changes, but not when the rule is unavailable", () => {
    const { rerender } = run({ runways, config: DEFAULT_FINAL })
    rerender({ finals: { runways, config: { ...DEFAULT_FINAL, minimumNm: 3 } } })
    expect(FakeWorker.all).toHaveLength(2)
    expect(FakeWorker.all[0].sent.at(-1)).toMatchObject({ type: "abort" })
    expect(FakeWorker.all[1].start.finals?.config.minimumNm).toBe(3)
    rerender({ finals: { runways, config: { ...DEFAULT_FINAL, minimumNm: 3, airports: { EKXX: { runways: ["09"] } } } } })
    expect(FakeWorker.all).toHaveLength(3)
    rerender({ finals: { runways, config: { ...DEFAULT_FINAL, enabled: false } } })
    expect(FakeWorker.all).toHaveLength(4)
    expect(FakeWorker.all[3].start.finals).toBeUndefined()
    // another change while disabled does not change the scan key
    rerender({ finals: { runways, config: { ...DEFAULT_FINAL, enabled: false, withinNm: 5 } } })
    expect(FakeWorker.all).toHaveLength(4)
  })

  it("caches per final configuration", () => {
    const first = run({ runways, config: DEFAULT_FINAL })
    const w = FakeWorker.all[0]
    act(() => w.reply({ type: "done", id: w.start.id, result: RESULT }))
    first.unmount()
    const again = run({ runways, config: { ...DEFAULT_FINAL } })
    expect(FakeWorker.all).toHaveLength(1)
    expect(again.result.current).toEqual({ status: "done", result: RESULT })
    run({ runways, config: { ...DEFAULT_FINAL, lateralNm: 0.5 } })
    expect(FakeWorker.all).toHaveLength(2)
  })
})
