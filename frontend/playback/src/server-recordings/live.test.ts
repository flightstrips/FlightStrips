import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { decodeRecording, RecordingDecoder } from "./decode"
import { decodeLivePage, LIVE_POLL_MS, LIVE_REQUEST_TIMEOUT_MAX_MS, LIVE_REQUEST_TIMEOUT_MS, LiveRecordingFeed, SETTLE_READS, STALE_INTERRUPTED_MS, STALE_POLL_MS } from "./live"

const start = Date.UTC(2026, 11, 15, 12)
const point = (time: number, callsign = "SAS123", extra: Record<string, unknown> = {}) => ({
  time, type: "position", callsign, data: { lat: 55.6, lon: 12.6, altitude: 10000, speed: 250, heading: 350, ...extra },
})
const activity = (time: number, description: string) => ({ time, type: "activity", callsign: "SAS123", data: { type: "bay", description, sessionId: 1 } })
const page = (events: unknown[], over: Record<string, unknown> = {}) => ({
  version: 1, id: "rec", name: "EKCH_TWR", startedAt: start, endedAt: null, controllerCallsign: "EKCH_TWR", source: "plugin",
  status: "recording", capturedThrough: start + 60_000, events, cursor: "1.0.0.1", more: false, ...over,
})

describe("live pages", () => {
  it("rejects unreadable pages and other recordings", () => {
    expect(decodeLivePage(page([]), "rec").cursor).toBe("1.0.0.1")
    for (const bad of [page([], { id: "other" }), page([], { cursor: "" }), page([], { more: "no" }), page([], { status: "x" }), page([], { capturedThrough: null }), page([], { version: 2 }), page([], { pending: "yes" }), page([], { serverTime: "now" })]) {
      expect(() => decodeLivePage(bad, "rec")).toThrow("unreadable recording")
    }
  })
})

describe("incremental decoding", () => {
  it("produces the same session as one complete download, whatever the parts", () => {
    const events = [point(start + 1000), activity(start + 2000, "Cleared"), point(start + 5000), point(start + 5000, "NAX1"),
      { time: start + 6000, type: "disconnect", callsign: "NAX1", data: {} }, point(start + 50_000), point(start + 52_000, "NAX1")]
    const whole = decodeRecording({ version: 1, id: "rec", name: "EKCH_TWR", startedAt: start, endedAt: null, events }, "rec", "a")
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    decoder.append(events.slice(0, 2))
    decoder.session(true)
    decoder.append(events.slice(2, 5))
    decoder.session(true)
    decoder.append(events.slice(5))
    const parts = decoder.session()
    expect({ ...parts, importedAt: 0 }).toEqual({ ...whole, importedAt: 0 })
  })

  it("never changes a session already handed out, and keeps unchanged tracks", () => {
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    decoder.append([point(start + 1000), point(start + 1000, "NAX1")])
    const first = decoder.session(true)
    const frozen = JSON.stringify(first)
    decoder.append([point(start + 6000), activity(start + 6000, "Pushed")])
    decoder.extend(null, start + 9000)
    const second = decoder.session(true)
    expect(JSON.stringify(first)).toBe(frozen)
    expect(second.tracks[0]).not.toBe(first.tracks[0])
    expect(second.tracks[1]).toBe(first.tracks[1])
    expect(second.tracks[0].points).toHaveLength(2)
    expect(second.endTime - second.startTime).toBe(9)
    expect(second.serverRecording).toEqual({ id: "rec", accountKey: "a", startedAt: expect.any(Number), live: true, open: expect.any(Number) })
    expect(second.serverRecording!.open).toBe(first.serverRecording!.open)
    const reopened = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    reopened.append([point(start + 1000)])
    expect(reopened.session(true).serverRecording!.open).not.toBe(first.serverRecording!.open)
  })

  it("places late reports and activity at their recorded time", () => {
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    decoder.append([point(start + 1000), point(start + 60_000), activity(start + 60_000, "Later")])
    const before = decoder.session(true)
    decoder.append([point(start + 40_000), activity(start + 30_000, "Earlier")])
    const after = decoder.session(true)
    const clock = (time: number) => before.startTime + (time - start) / 1000
    expect(after.tracks[0].points.map((p) => p.time)).toEqual([clock(start + 1000), clock(start + 40_000), clock(start + 60_000)])
    // 39 s, then 20 s: the break moves to the new gap, and the old point object is not modified.
    expect(after.tracks[0].points.map((p) => !!p.breakBefore)).toEqual([false, true, false])
    expect(before.tracks[0].points[1].breakBefore).toBe(true)
    expect(after.diagnostics.gapBreaks).toBe(1)
    expect(after.activityEvents!.map((e) => e.description)).toEqual(["Earlier", "Later"])
    expect(after.stripEvents!.map((e) => e.data.description)).toEqual(["Earlier", "Later"])
  })
})

describe("late radar events", () => {
  const disconnect = (time: number, callsign = "SAS123") => ({ time, type: "disconnect", callsign, data: {} })
  const whole = (events: unknown[]) =>
    decodeRecording({ version: 1, id: "rec", name: "EKCH_TWR", startedAt: start, endedAt: null, events }, "rec", "a")
  const parts = (...chunks: unknown[][]) => {
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    let last = decoder.session(true)
    for (const chunk of chunks) {
      decoder.append(chunk)
      last = decoder.session(true)
    }
    return { session: decoder.session(), last }
  }
  const comparable = (session: ReturnType<typeof whole>) => ({ ...session, importedAt: 0 })

  it("joins a late report to the connection it belongs to, across a disconnect and reconnect", () => {
    const early = [point(start + 1000), point(start + 5000), disconnect(start + 6000), point(start + 400_000)]
    const late = [point(start + 3000)]
    const { session, last } = parts(early, late)
    expect(comparable(session)).toEqual(comparable(whole([...early, ...late])))
    const clock = (time: number) => session.startTime + (time - start) / 1000
    expect(session.tracks.map((track) => track.points.map((p) => p.time))).toEqual([
      [clock(start + 1000), clock(start + 3000), clock(start + 5000)],
      [clock(start + 400_000)],
    ])
    expect(last.tracks).toHaveLength(2)
  })

  it("splits a track at a late disconnect, as a download would", () => {
    const early = [point(start + 1000), point(start + 5000), point(start + 9000), point(start + 13_000)]
    const late = [disconnect(start + 7000)]
    const { session } = parts(early, late)
    expect(comparable(session)).toEqual(comparable(whole([...early, ...late])))
    expect(session.tracks).toHaveLength(2)
    expect(session.tracks[0].endTime).toBe(session.startTime + 7)
  })

  it("starts a track earlier for a late report before the first connection, and counts nothing twice", () => {
    const early = [point(start + 5000), { time: start + 6000, type: "position", callsign: "SAS123", data: { lat: "x" } }, point(start + 9000, "NAX1")]
    const late = [point(start + 2000, "NAX1"), point(start + 1000)]
    const { session } = parts(early, late)
    const download = whole([...early, ...late])
    expect(comparable(session)).toEqual(comparable(download))
    expect(session.diagnostics.malformed).toBe(1)
    expect(session.reportCount).toBe(4)
  })

  it("counts a malformed report that first arrives late, once", () => {
    const early = [point(start + 2000)]
    const late = [{ time: start + 1000, type: "position", callsign: "SAS123", data: { lat: "x" } }]
    const { session } = parts(early, late, [point(start + 500)])
    const download = whole([...early, ...late, point(start + 500)])
    expect(session.diagnostics.malformed).toBe(1)
    expect(comparable(session)).toEqual(comparable(download))
  })

  it("numbers each aircraft's connections on their own, so a late report of one keeps the others' ids", () => {
    const early = [point(start + 5000), point(start + 9000, "NAX1")]
    const { session, last } = parts(early, [point(start + 2000, "NAX1")])
    expect(last.tracks.map((track) => track.id).sort()).toEqual(["NAX1#0", "SAS123#0"])
    expect(session.tracks.find((track) => track.callsign === "NAX1")!.id).toBe("NAX1#0")
  })

  it("leaves sessions handed out before a rebuild unchanged", () => {
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    decoder.append([point(start + 1000), point(start + 5000), disconnect(start + 6000), point(start + 400_000)])
    const before = decoder.session(true)
    const frozen = JSON.stringify(before)
    decoder.append([point(start + 3000)])
    decoder.session(true)
    expect(JSON.stringify(before)).toBe(frozen)
  })
})

describe("late flight plans", () => {
  const plan = (route: string) => ({ flightPlan: { aircraft: "A320", departure: "EKCH", destination: "ESSA", route } })
  it("keeps a plan carried by a report that arrives after newer reports, as a download would", () => {
    const events = [point(start + 1000, "SAS123", plan("DCT")), point(start + 5000), point(start + 9000, "SAS123", plan("DCT TEST"))]
    const whole = decodeRecording({ version: 1, id: "rec", name: "EKCH_TWR", startedAt: start, endedAt: null, events }, "rec", "a")
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    decoder.append([events[1]])
    decoder.session(true)
    decoder.append([events[2]])
    const before = decoder.session(true)
    decoder.append([events[0]])
    const parts = decoder.session()
    expect(parts.tracks[0].flightPlans).toEqual(whole.tracks[0].flightPlans)
    expect(parts.tracks[0].flightPlan).toEqual(whole.tracks[0].flightPlan)
    expect(parts.tracks[0].flightPlans!.map((p) => p.message)).toEqual(["FP", "AM"])
    // The session handed out earlier still shows its own history.
    expect(before.tracks[0].flightPlans!.map((p) => p.message)).toEqual(["FP"])
  })

  it("drops a later revision that only repeated the late plan, and takes the newest plan when it is the last", () => {
    const decoder = new RecordingDecoder({ name: "EKCH_TWR", startedAt: start, endedAt: null }, "rec", "a")
    decoder.append([point(start + 9000, "SAS123", plan("DCT"))])
    decoder.session(true)
    decoder.append([point(start + 1000, "SAS123", plan("DCT"))])
    let track = decoder.session(true).tracks[0]
    expect(track.flightPlans!.map((p) => [p.time - track.points[0].time, p.message])).toEqual([[0, "FP"]])
    decoder.append([point(start + 12_000), point(start + 10_000, "SAS123", plan("DCT NEW"))])
    track = decoder.session(true).tracks[0]
    expect(track.flightPlan?.route).toBe("DCT NEW")
    expect(track.flightPlans!.map((p) => p.message)).toEqual(["FP", "AM"])
  })
})

describe("live feed", () => {
  const fetchMock = vi.fn<typeof fetch>()
  let hidden = false
  let visible: (() => void) | null = null
  const visibility = { hidden: () => hidden, onVisible: (callback: () => void) => { visible = callback; return () => { visible = null } } }
  const MAX_RETRY = 60_000
  const respond = (body: unknown, status = 200) => Promise.resolve(new Response(JSON.stringify(body), { status }))
  const feed = () => new LiveRecordingFeed({ apiUrl: "https://api.example", id: "rec", accountKey: "a", getToken: async () => "token", visibility })

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal("fetch", fetchMock)
    fetchMock.mockReset()
    hidden = false
    visible = null
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it("opens with every page saved so far, then polls with the cursor until the recording ends", async () => {
    fetchMock
      .mockImplementationOnce(() => respond(page([point(start + 1000)], { cursor: "c1", more: true })))
      .mockImplementationOnce(() => respond(page([point(start + 6000)], { cursor: "c2" })))
    const live = feed()
    const opened = await live.load(new AbortController().signal)
    expect(opened.ended).toBe(false)
    expect(opened.session.tracks[0].points).toHaveLength(2)
    expect(opened.session.serverRecording?.live).toBe(true)
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual(["https://api.example/api/recordings/rec/live", "https://api.example/api/recordings/rec/live?cursor=c1"])

    const onUpdate = vi.fn()
    live.start({ onUpdate, onGone: vi.fn() })
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 11_000)], { cursor: "c3", capturedThrough: start + 70_000 })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(fetchMock.mock.calls[2][0]).toBe("https://api.example/api/recordings/rec/live?cursor=c2")
    expect(onUpdate).toHaveBeenCalledOnce()
    expect(onUpdate.mock.calls[0][0].tracks[0].points).toHaveLength(3)
    expect(onUpdate.mock.calls[0][1]).toBe(false)

    // Nothing new and the same end: no update.
    fetchMock.mockImplementationOnce(() => respond(page([], { cursor: "c4", capturedThrough: start + 70_000 })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onUpdate).toHaveBeenCalledOnce()

    const ended = page([], { cursor: "c5", endedAt: start + 72_000, capturedThrough: start + 72_000, status: "complete" })
    fetchMock.mockImplementation(() => respond(ended))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    // The end moves the timeline, but activity written just after the end may still come: not finished yet.
    expect(onUpdate).toHaveBeenCalledTimes(2)
    expect(onUpdate.mock.calls[1][1]).toBe(false)
    for (let read = 1; read <= SETTLE_READS; read++) await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onUpdate).toHaveBeenCalledTimes(3)
    expect(onUpdate.mock.calls[2][1]).toBe(true)
    expect(onUpdate.mock.calls[2][2]).toBe("complete")
    expect(onUpdate.mock.calls[2][0].serverRecording.live).toBeUndefined()
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS * 4)
    expect(fetchMock).toHaveBeenCalledTimes(5 + SETTLE_READS)
  })

  it("keeps reading after the end while the server holds activity back", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onUpdate = vi.fn()
    live.start({ onUpdate, onGone: vi.fn() })
    const ended = { endedAt: start + 30_000, capturedThrough: start + 30_000, status: "complete" }
    fetchMock.mockImplementation(() => respond(page([], { ...ended, pending: true })))
    for (let read = 0; read < SETTLE_READS * 3; read++) await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onUpdate.mock.calls.every(([, done]) => done === false)).toBe(true)
    const reads = fetchMock.mock.calls.length
    // Still held back: less often now.
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS)
    expect(fetchMock.mock.calls.length).toBe(reads + 1)
    fetchMock.mockImplementation(() => respond(page([activity(start + 20_000, "Held")], { ...ended, pending: false })))
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS)
    const last = onUpdate.mock.calls.at(-1)!
    expect(last[1]).toBe(true)
    expect(last[0].activityEvents.map((e: { description: string }) => e.description)).toEqual(["Held"])
  })

  it("opens a recording that ended long ago as complete, and a just-ended one as still settling", async () => {
    const now = start + 3_600_000
    vi.setSystemTime(now)
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { endedAt: start + 60_000, status: "complete" })))
    expect((await feed().load(new AbortController().signal)).ended).toBe(true)
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { endedAt: now - 2000, capturedThrough: now - 2000, status: "complete" })))
    expect((await feed().load(new AbortController().signal)).ended).toBe(false)
  })

  it("reports pages applied before a failed page on the next successful read", async () => {
    // Interrupted moments ago: still followed.
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { status: "interrupted", capturedThrough: Date.now() - 60_000 })))
    const live = feed()
    await live.load(new AbortController().signal)
    const onUpdate = vi.fn()
    live.start({ onUpdate, onGone: vi.fn(), onError: vi.fn() })
    // One checkpoint for both reads, so only the applied page can make the retry report anything.
    const checkpoint = Date.now()
    fetchMock
      .mockImplementationOnce(() => respond(page([point(start + 2000)], { status: "interrupted", capturedThrough: checkpoint, cursor: "c2", more: true })))
      .mockImplementationOnce(() => respond("down", 503))
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS)
    expect(onUpdate).not.toHaveBeenCalled()
    // The retry from the second page's cursor brings nothing new, yet the first page's report must appear.
    fetchMock.mockImplementationOnce(() => respond(page([], { status: "interrupted", capturedThrough: checkpoint, cursor: "c3" })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 2)
    expect(fetchMock.mock.calls.at(-1)![0]).toContain("cursor=c2")
    expect(onUpdate).toHaveBeenCalledOnce()
    expect(onUpdate.mock.calls[0][0].tracks[0].points).toHaveLength(2)
    live.stop()
  })

  it("opens a recording interrupted long ago as a normal replay, without polling", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { status: "interrupted", capturedThrough: Date.now() - STALE_INTERRUPTED_MS - 1000 })))
    const live = feed()
    const opened = await live.load(new AbortController().signal)
    expect(opened.ended).toBe(true)
    expect(opened.session.serverRecording?.live).toBeUndefined()
    live.start({ onUpdate: vi.fn(), onGone: vi.fn() })
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS * 2)
    expect(fetchMock).toHaveBeenCalledOnce()
  })

  it("finishes a followed recording once it has been interrupted for too long, as on open", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { capturedThrough: Date.now() })))
    const live = feed()
    const opened = await live.load(new AbortController().signal)
    expect(opened.ended).toBe(false)
    const onUpdate = vi.fn()
    live.start({ onUpdate, onGone: vi.fn() })
    // The plugin stops uploading: the recording stays interrupted and its last save gets older.
    const stalled = Date.now()
    fetchMock.mockImplementation(() => respond(page([], { status: "interrupted", capturedThrough: stalled })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onUpdate).toHaveBeenLastCalledWith(expect.anything(), false, "interrupted")
    await vi.advanceTimersByTimeAsync(STALE_INTERRUPTED_MS + STALE_POLL_MS)
    expect(onUpdate).toHaveBeenLastCalledWith(expect.objectContaining({ serverRecording: expect.not.objectContaining({ live: true }) }), true, "interrupted")
    expect(live.isEnded).toBe(true)
    const reads = fetchMock.mock.calls.length
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS * 3)
    expect(fetchMock.mock.calls.length).toBe(reads)
  })

  it("tells whether the recording had already ended when it was opened", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { endedAt: Date.now() - 1000, capturedThrough: Date.now() - 1000, status: "complete" })))
    const ended = feed()
    await ended.load(new AbortController().signal)
    expect(ended.endedWhenOpened).toBe(true)
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const running = feed()
    await running.load(new AbortController().signal)
    expect(running.endedWhenOpened).toBe(false)
  })

  it("reports a status change without new data, and stops on a cursor the server rejects", async () => {
    // The checkpoint stays the same across the change, so only the status can cause the update.
    vi.setSystemTime(start + 120_000)
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onUpdate = vi.fn()
    const onGone = vi.fn()
    live.start({ onUpdate, onGone })
    fetchMock.mockImplementationOnce(() => respond(page([], { status: "interrupted" })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onUpdate).toHaveBeenCalledOnce()
    expect(onUpdate.mock.calls[0][2]).toBe("interrupted")
    fetchMock.mockImplementationOnce(() => respond("invalid cursor", 400))
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS)
    expect(onGone).toHaveBeenCalledWith("This session changed on the server. Open it again.")
    const reads = fetchMock.mock.calls.length
    await vi.advanceTimersByTimeAsync(MAX_RETRY)
    expect(fetchMock.mock.calls.length).toBe(reads)
  })

  it("backs off after failures, reports recovery, and checks a stalled recording less often", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onError = vi.fn()
    live.start({ onUpdate: vi.fn(), onGone: vi.fn(), onError })
    fetchMock.mockImplementationOnce(() => respond("down", 503))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onError).toHaveBeenLastCalledWith(expect.stringContaining("could not complete"))
    fetchMock.mockImplementationOnce(() => respond(page([], { status: "interrupted", capturedThrough: Date.now() })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 2 - 1)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(1)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(onError).toHaveBeenLastCalledWith(null)
    fetchMock.mockImplementation(() => respond(page([], { status: "interrupted", capturedThrough: Date.now() })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS - LIVE_POLL_MS)
    expect(fetchMock).toHaveBeenCalledTimes(4)
    live.stop()
  })

  it("stops when the recording is deleted, and waits while the tab is hidden", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onGone = vi.fn()
    live.start({ onUpdate: vi.fn(), onGone })
    hidden = true
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 10)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    hidden = false
    fetchMock.mockImplementationOnce(() => respond("gone", 404))
    visible!()
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(onGone).toHaveBeenCalledWith("This session was deleted from the server.")
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 10)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it("follows another controller's recording with their CID on every read, marks it as theirs, and stops once access ends", async () => {
    fetchMock
      .mockImplementationOnce(() => respond(page([point(start + 1000)], { cursor: "c/1", more: true })))
      .mockImplementationOnce(() => respond(page([point(start + 6000)], { cursor: "c2" })))
    const live = new LiveRecordingFeed({ apiUrl: "https://api.example", id: "rec", accountKey: "a", owner: "7654321", getToken: async () => "token", visibility })
    const opened = await live.load(new AbortController().signal)
    expect(opened.session.name).toBe("EKCH_TWR · CID 7654321")
    expect(opened.session.serverRecording).toMatchObject({ id: "rec", accountKey: "a", ownerCid: "7654321", live: true })
    const onUpdate = vi.fn()
    const onGone = vi.fn()
    live.start({ onUpdate, onGone })
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 11_000)], { cursor: "c3", capturedThrough: start + 70_000 })))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(onUpdate.mock.calls[0][0].name).toBe("EKCH_TWR · CID 7654321")
    expect(onUpdate.mock.calls[0][0].serverRecording.ownerCid).toBe("7654321")
    // The owner stops sharing (or the access expires): the server answers 404, as for a deleted recording.
    fetchMock.mockImplementationOnce(() => respond("not found", 404))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      "https://api.example/api/recordings/rec/live?owner=7654321",
      "https://api.example/api/recordings/rec/live?owner=7654321&cursor=c%2F1",
      "https://api.example/api/recordings/rec/live?owner=7654321&cursor=c2",
      "https://api.example/api/recordings/rec/live?owner=7654321&cursor=c3",
    ])
    expect(onGone).toHaveBeenCalledExactlyOnceWith("This session is no longer shared with you, or CID 7654321 deleted it.")
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 10)
    expect(fetchMock).toHaveBeenCalledTimes(4)
  })

  it("pauses between pages when the tab is hidden, and continues from the last page applied", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onUpdate = vi.fn()
    live.start({ onUpdate, onGone: vi.fn() })
    fetchMock.mockImplementationOnce(() => {
      // The controller switches tabs while this page is on its way.
      hidden = true
      return respond(page([point(start + 2000)], { cursor: "c2", more: true }))
    })
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 4)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(onUpdate).toHaveBeenCalledOnce()
    expect(onUpdate.mock.calls[0][0].tracks[0].points).toHaveLength(2)
    hidden = false
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 3000)], { cursor: "c3" })))
    visible!()
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock.mock.calls.at(-1)![0]).toContain("cursor=c2")
    expect(onUpdate.mock.calls.at(-1)![0].tracks[0].points).toHaveLength(3)
    live.stop()
  })

  it("judges how long ago a recording ended or stalled by the server's clock", async () => {
    // This device's clock is a minute fast.
    const server = start + 3_600_000
    vi.setSystemTime(server + 60_000)
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { endedAt: server - 2000, capturedThrough: server - 2000, status: "complete", serverTime: server })))
    expect((await feed().load(new AbortController().signal)).ended).toBe(false)
    vi.setSystemTime(server - 60_000)
    // Nine minutes without a save on the server is not yet abandoned, whatever this clock says.
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { status: "interrupted", capturedThrough: server - 9 * 60_000, serverTime: server })))
    expect((await feed().load(new AbortController().signal)).ended).toBe(false)
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { status: "interrupted", capturedThrough: server - 11 * 60_000, serverTime: server })))
    expect((await feed().load(new AbortController().signal)).ended).toBe(true)
  })

  it("keeps following an abandoned recording while the server still holds its activity back", async () => {
    const stalled = { status: "interrupted", capturedThrough: Date.now() - STALE_INTERRUPTED_MS - 1000 }
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)], { ...stalled, pending: true })))
    const live = feed()
    expect((await live.load(new AbortController().signal)).ended).toBe(false)
    const onUpdate = vi.fn()
    live.start({ onUpdate, onGone: vi.fn() })
    fetchMock.mockImplementationOnce(() => respond(page([activity(start + 2000, "Held")], { ...stalled, pending: false })))
    await vi.advanceTimersByTimeAsync(STALE_POLL_MS)
    const last = onUpdate.mock.calls.at(-1)!
    expect(last[1]).toBe(true)
    expect(last[0].activityEvents.map((e: { description: string }) => e.description)).toEqual(["Held"])
  })

  it("retries a read whose response stalls", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onError = vi.fn()
    live.start({ onUpdate: vi.fn(), onGone: vi.fn(), onError })
    fetchMock.mockImplementationOnce((_url, init) => new Promise((_resolve, reject) => {
      init!.signal!.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")))
    }))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS + LIVE_REQUEST_TIMEOUT_MS)
    expect(onError).toHaveBeenLastCalledWith("The recording server did not answer in time. Retrying.")
    fetchMock.mockImplementationOnce(() => respond(page([])))
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS * 2)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(onError).toHaveBeenLastCalledWith(null)
    live.stop()
  })

  it("gives the same page longer after each timeout, up to a cap, and resets once a read finishes", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const onError = vi.fn()
    live.start({ onUpdate: vi.fn(), onGone: vi.fn(), onError })
    const deadlines: number[] = []
    const stall = () => fetchMock.mockImplementationOnce((_url, init) => {
      const began = Date.now()
      return new Promise((_resolve, reject) => {
        init!.signal!.addEventListener("abort", () => {
          deadlines.push(Date.now() - began)
          reject(new DOMException("aborted", "AbortError"))
        })
      })
    })
    for (let attempt = 0; attempt < 4; attempt++) stall()
    // Poll at 5 s; deadlines 30, 60, 120, 120 s with backoffs of 10, 20, 40 s between them: the fourth ends at 405 s,
    // and the next read starts 60 s later.
    await vi.advanceTimersByTimeAsync(450_000)
    expect(deadlines).toEqual([LIVE_REQUEST_TIMEOUT_MS, LIVE_REQUEST_TIMEOUT_MS * 2, LIVE_REQUEST_TIMEOUT_MAX_MS, LIVE_REQUEST_TIMEOUT_MAX_MS])
    expect(onError).toHaveBeenCalledWith("The recording server did not answer in time. Retrying.")
    fetchMock.mockImplementationOnce(() => respond(page([])))
    // That read starts at 465 s and succeeds; the next poll is 5 s later.
    await vi.advanceTimersByTimeAsync(16_000)
    expect(onError).toHaveBeenLastCalledWith(null)
    // A finished read resets the deadline.
    stall()
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS + LIVE_REQUEST_TIMEOUT_MS)
    expect(deadlines.at(-1)).toBe(LIVE_REQUEST_TIMEOUT_MS)
    live.stop()
  })

  it("fails an open that times out with a message that does not promise a retry", async () => {
    fetchMock.mockImplementationOnce((_url, init) => new Promise((_resolve, reject) => {
      init!.signal!.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")))
    }))
    const live = feed()
    const opening = live.load(new AbortController().signal)
    const failure = expect(opening).rejects.toThrow("The recording server did not answer in time. Try opening the session again.")
    await vi.advanceTimersByTimeAsync(LIVE_REQUEST_TIMEOUT_MS)
    await failure
    live.stop()
  })

  it("stop cancels a request in flight without reporting it", async () => {
    fetchMock.mockImplementationOnce(() => respond(page([point(start + 1000)])))
    const live = feed()
    await live.load(new AbortController().signal)
    const handlers = { onUpdate: vi.fn(), onGone: vi.fn(), onError: vi.fn() }
    live.start(handlers)
    let signal: AbortSignal | undefined
    fetchMock.mockImplementationOnce((_url, init) => {
      signal = init?.signal ?? undefined
      return new Promise((_resolve, reject) => signal!.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))))
    })
    await vi.advanceTimersByTimeAsync(LIVE_POLL_MS)
    live.stop()
    await vi.advanceTimersByTimeAsync(0)
    expect(signal?.aborted).toBe(true)
    expect(handlers.onUpdate).not.toHaveBeenCalled()
    expect(handlers.onError).not.toHaveBeenCalled()
    expect(handlers.onGone).not.toHaveBeenCalled()
  })
})
