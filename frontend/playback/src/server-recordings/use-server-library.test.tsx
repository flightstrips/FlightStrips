import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
const reportPlaybackEvent = vi.hoisted(() => vi.fn())
vi.mock("./telemetry", () => ({ reportPlaybackEvent }))
import { LiveRecordingFeed } from "./live"
import { FOCUS_REFRESH_MIN_MS, LIBRARY_REFRESH_MS, LIBRARY_REFRESH_PAGES, LIBRARY_STUCK_MS, useServerLibrary } from "./use-server-library"

const start = Date.UTC(2026, 11, 14, 18)
const summary = { id: "a", name: "EKDK_CTR", startedAt: start, endedAt: null, status: "recording", aircraftCount: 1, eventCount: 1 }
const body = { version: 1, id: "a", name: "EKDK_CTR", startedAt: start, endedAt: null, events: [] }
const response = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } })
const deferred = <T,>() => {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

beforeEach(() => {
  reportPlaybackEvent.mockClear()
  auth.value = {
    configured: true, loading: false, accountKey: "user-a", name: "Controller", error: null,
    apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token"), login: vi.fn(), logout: vi.fn(),
  }
})
afterEach(() => vi.unstubAllGlobals())

type Row = Omit<typeof summary, "status" | "endedAt"> & { status: string, endedAt: number | null }
/** Row n starts n seconds before `start`. */
const row = (n: number, status = "complete"): Row => ({ ...summary, id: `r${n}`, status, endedAt: status === "complete" ? start - n * 1000 + 500 : null, startedAt: start - n * 1000 })
const range = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => row(from + i))
const order = (a: Pick<Row, "startedAt" | "id">, b: Pick<Row, "startedAt" | "id">) => b.startedAt - a.startedAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
const list = (query = "") => `https://backend.example/api/recordings${query && "?"}${query}`
/** The `before` cursor for the list page after row n. */
const after = (n: number) => `before=${start - n * 1000}%2Cr${n}`

/** A server whose list follows its rows, in the server's order, for any limit and `before` cursor. */
function listServer(count: number) {
  const server = {
    rows: range(0, count),
    urls: [] as string[],
    /** Runs before each list page is served: a change another device makes while a refresh reads its pages. */
    beforeList: null as (() => void) | null,
    sorted: () => [...server.rows].sort(order),
    ids: () => server.sorted().map((recording) => recording.id),
    remove: (id: string) => { server.rows = server.rows.filter((recording) => recording.id !== id) },
    fetch: vi.fn(async (url: string) => {
      server.beforeList?.()
      server.urls.push(url)
      const query = new URL(url).searchParams
      const limit = Number(query.get("limit") ?? 100)
      const [at, id] = query.get("before")?.split(",") ?? []
      const cursor = id === undefined ? null : { startedAt: Number(at), id }
      return response({ recordings: server.sorted().filter((recording) => !cursor || order(cursor, recording) < 0).slice(0, limit) })
    }),
  }
  return server
}

async function loadTo(result: { current: ReturnType<typeof useServerLibrary> }, count: number) {
  await waitFor(() => expect(result.current.recordings).toHaveLength(Math.min(count, 100)))
  while ((result.current.recordings?.length ?? 0) < count) {
    const loaded = result.current.recordings?.length ?? 0
    act(() => result.current.loadMore())
    await waitFor(() => expect(result.current.recordings?.length).toBeGreaterThan(loaded))
  }
}

/** Loads every row and waits until the library knows there are no older ones. */
async function loadAll(result: { current: ReturnType<typeof useServerLibrary> }, count: number) {
  await loadTo(result, count)
  if (result.current.hasMore) act(() => result.current.loadMore())
  await waitFor(() => expect(result.current.hasMore).toBe(false))
}

describe("private server library", () => {
  it("sends bearer auth without cookies, caching or redirects, and opens an account-bound recording", async () => {
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockResolvedValueOnce(response(body))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    expect(fetch).toHaveBeenNthCalledWith(1, "https://backend.example/api/recordings", expect.objectContaining({
      headers: { Authorization: "Bearer test-token", Accept: "application/json" }, cache: "no-store", credentials: "omit", redirect: "error",
    }))
    let session
    await act(async () => { session = await result.current.open("a") })
    expect(session).toMatchObject({ serverRecording: { id: "a", accountKey: "user-a" } })
  })

  it("opens a recording in progress through its live pages and hands over a feed that continues from there", async () => {
    const livePage = { ...body, source: "plugin", status: "recording", capturedThrough: start + 5000, cursor: "1.1.0.9", more: false,
      events: [{ time: start + 1000, type: "position", callsign: "SAS1", data: { lat: 55, lon: 12, altitude: 3000, speed: 200, heading: 90 } }] }
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockResolvedValueOnce(response(livePage))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    let opened: Awaited<ReturnType<typeof result.current.openLive>>
    await act(async () => { opened = await result.current.openLive("a") })
    expect(fetch.mock.calls[1][0]).toBe("https://backend.example/api/recordings/a/live")
    expect(opened!.ended).toBe(false)
    expect(opened!.session).toMatchObject({ serverRecording: { id: "a", accountKey: "user-a", live: true, source: "plugin" }, reportCount: 1 })
    expect(opened!.session.endTime - opened!.session.startTime).toBe(5)
    expect(result.current.openingId).toBeNull()
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) })
    opened!.feed!.stop()
  })

  it("stops the feed of a live open that was superseded, and reports nothing for it", async () => {
    const livePage = { ...body, status: "recording", capturedThrough: start + 5000, cursor: "1.1.0.9", more: false, events: [] }
    const pending = deferred<Response>()
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockReturnValueOnce(pending.promise)
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    let anotherSessionOpened = false
    const install = vi.fn()
    let opening!: ReturnType<typeof result.current.openLive>
    act(() => { opening = result.current.openLive("a", { isCurrent: () => !anotherSessionOpened, install }) })
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    anotherSessionOpened = true
    const stop = vi.spyOn(LiveRecordingFeed.prototype, "stop")
    await act(async () => pending.resolve(response(livePage)))
    await expect(opening).resolves.toBeUndefined()
    expect(install).not.toHaveBeenCalled()
    expect(stop).toHaveBeenCalled()
    expect(reportPlaybackEvent).not.toHaveBeenCalled()
    stop.mockRestore()
  })

  it("reports a failed live open once, using the source from the library", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [{ ...summary, source: "upload" }] }))
      .mockResolvedValueOnce(response({}, 503))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    const install = vi.fn()
    await act(async () => { expect(await result.current.openLive("a", { isCurrent: () => true, install })).toBeUndefined() })
    expect(fetch.mock.calls[1][0]).toBe("https://backend.example/api/recordings/a/live")
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(install).not.toHaveBeenCalled()
    expect(result.current.actionError).not.toBeNull()
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", "upload", { event: "open_failed" })
  })

  it("reports opening the same live recording again as a new open", async () => {
    const livePage = () => response({ ...body, source: "plugin", status: "recording", capturedThrough: start + 5000, cursor: "1.1.0.9", more: false,
      events: [{ time: start + 1000, type: "position", callsign: "SAS1", data: { lat: 55, lon: 12, altitude: 3000, speed: 200, heading: 90 } }] })
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockImplementation(async () => livePage())
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    const install = vi.fn()
    for (let open = 0; open < 2; open++) {
      let opened: Awaited<ReturnType<typeof result.current.openLive>>
      await act(async () => { opened = await result.current.openLive("a", { isCurrent: () => true, install }) })
      opened!.feed!.stop()
    }
    expect(install).toHaveBeenCalledTimes(2)
    expect(reportPlaybackEvent.mock.calls).toEqual([
      ["https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) }],
      ["https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) }],
    ])
  })

  it("opens a live session as a download when the backend has no live reads yet", async () => {
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockResolvedValueOnce(response("not found", 404)).mockResolvedValueOnce(response(body))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    let opened: Awaited<ReturnType<typeof result.current.openLive>>
    await act(async () => { opened = await result.current.openLive("a") })
    expect(fetch.mock.calls.map(([url]) => url).slice(1)).toEqual(["https://backend.example/api/recordings/a/live", "https://backend.example/api/recordings/a"])
    expect(opened!.feed).toBeNull()
    expect(opened!.session.serverRecording).toEqual({ id: "a", accountKey: "user-a", startedAt: expect.any(Number) })
    expect(result.current.error).toBeNull()
  })

  it("refreshes the list by itself while shown, keeping older pages already loaded", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(105)
      vi.stubGlobal("fetch", server.fetch)
      const { result, rerender } = renderHook(({ active }) => useServerLibrary(active), { initialProps: { active: true } })
      await loadAll(result, 105)
      server.rows.push({ ...row(-1), id: "new" })
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.[0].id).toBe("new"))
      expect(result.current.recordings).toHaveLength(106)
      expect(result.current.recordings?.at(-1)?.id).toBe("r104")
      // Each later page continues after the previous page's last row, so rows added or deleted above it never shift it.
      expect(server.urls.slice(2)).toEqual([list(), list(after(98))])
      rerender({ active: false })
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS * 3) })
      act(() => window.dispatchEvent(new Event("focus")))
      expect(server.fetch).toHaveBeenCalledTimes(4)
    } finally {
      vi.useRealTimers()
    }
  })

  it("refreshes on window focus at most every few seconds", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const fetch = vi.fn().mockImplementation(async () => response({ recordings: [summary] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(1))
      // Focus coming back from the strip board frame right after the list loaded: no new request.
      act(() => window.dispatchEvent(new Event("focus")))
      act(() => window.dispatchEvent(new Event("focus")))
      expect(fetch).toHaveBeenCalledTimes(1)
      await act(async () => { await vi.advanceTimersByTimeAsync(FOCUS_REFRESH_MIN_MS) })
      act(() => window.dispatchEvent(new Event("focus")))
      act(() => window.dispatchEvent(new Event("focus")))
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    } finally {
      vi.useRealTimers()
    }
  })

  it("keeps rows below a capped refresh unconfirmed, including one that shares its start time with the last re-read row, and loads on after them", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const count = LIBRARY_REFRESH_PAGES * 100
      const server = listServer(count)
      // Sorts right after the oldest row: same start time, larger id.
      server.rows.push({ ...row(count - 1), id: "tie" })
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadAll(result, count + 1)
      server.rows.push({ ...row(-1), id: "new" })
      const before = server.urls.length
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.[0].id).toBe("new"))
      // The page limit ends the refresh one row above the oldest rows: they stay shown, and older sessions are offered.
      expect(server.urls.length).toBe(before + LIBRARY_REFRESH_PAGES)
      expect(server.urls.at(-1)).toBe(list(after(count - 102)))
      expect(result.current.recordings).toHaveLength(count + 2)
      expect(result.current.recordings?.at(-1)?.id).toBe("tie")
      expect(result.current.hasMore).toBe(true)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.hasMore).toBe(false))
      expect(server.urls.at(-1)).toBe(list(after(count - 2)))
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids())
    } finally {
      vi.useRealTimers()
    }
  }, 60_000)

  it("does not skip a row when rows above a page are deleted elsewhere during the refresh", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(150)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadAll(result, 150)
      // Another device deletes r10 and r11 after the refresh read its first page. With offsets, r100 would have moved
      // onto that page and been missed; the next page continues after r99, so it is still read.
      let pages = 0
      server.beforeList = () => {
        if (++pages !== 2) return
        server.remove("r10")
        server.remove("r11")
        server.rows = server.rows.map((recording) => recording.id === "r140" ? row(140, "recording") : recording)
      }
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.find((recording) => recording.id === "r140")?.status).toBe("recording"))
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(range(0, 150).map((recording) => recording.id))
      server.beforeList = null
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids()))
      expect(result.current.recordings).toHaveLength(148)
    } finally {
      vi.useRealTimers()
    }
  })

  it("starts a list request again when it has hung for longer than the stuck limit", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      let hung: AbortSignal | undefined
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: [summary] }))
        .mockImplementationOnce((_url: string, init: RequestInit) => {
          hung = init.signal ?? undefined
          return new Promise(() => {})
        })
        .mockResolvedValueOnce(response({ recordings: [{ ...summary, status: "complete", endedAt: start }] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(1))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
      // Refreshes up to the limit leave it alone; the first one after it starts the list again.
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_STUCK_MS) })
      expect(fetch).toHaveBeenCalledTimes(2)
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3))
      expect(hung?.aborted).toBe(true)
      await waitFor(() => expect(result.current.recordings?.[0].status).toBe("complete"))
      expect(result.current.error).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })

  it("re-reads the loaded pages in the background: current status and rows deleted elsewhere, but no rows past them", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(230)
      server.rows = server.rows.map((recording) => recording.id === "r150" ? row(150, "recording") : recording)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 200)
      expect(result.current.recordings?.find((recording) => recording.id === "r150")?.status).toBe("recording")
      // Another device deleted r120, and the live r150 ended.
      server.remove("r120")
      server.rows = server.rows.map((recording) => recording.id === "r150" ? row(150) : recording)
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.find((recording) => recording.id === "r150")?.status).toBe("complete"))
      expect(server.urls.slice(2)).toEqual([list(), list(after(99))])
      // The second page reached r200, past the oldest loaded row: it is not shown, it only says older sessions exist.
      expect(result.current.recordings).toHaveLength(199)
      expect(result.current.recordings?.at(-1)?.id).toBe("r199")
      expect(result.current.recordings?.some((recording) => recording.id === "r120")).toBe(false)
      expect(result.current.hasMore).toBe(true)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(229))
      expect(server.urls.at(-1)).toBe(list(after(199)))
      expect(result.current.hasMore).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("offers a session imported below the end of a fully loaded list", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(105)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadAll(result, 105)
      server.rows.push({ ...row(500), id: "imported" })
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.hasMore).toBe(true))
      expect(result.current.recordings).toHaveLength(105)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("imported"))
      expect(server.urls.at(-1)).toBe(list(after(104)))
      expect(result.current.recordings).toHaveLength(106)
      expect(result.current.hasMore).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("asks for one row past a refresh page that ends on the oldest loaded row, to find sessions imported below it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(200)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadAll(result, 200)
      server.rows.push({ ...row(500), id: "imported" })
      const before = server.urls.length
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.hasMore).toBe(true))
      expect(server.urls.slice(before)).toEqual([list(), list(after(99)), list(`limit=1&${after(199)}`)])
      expect(result.current.recordings).toHaveLength(200)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("imported"))
      expect(server.urls.at(-1)).toBe(list(after(199)))
      expect(result.current.hasMore).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("re-reads the last row of a full loaded page, so its status stays current", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(200)
      server.rows = server.rows.map((recording) => recording.id === "r199" ? row(199, "recording") : recording)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 200)
      expect(result.current.recordings?.at(-1)?.status).toBe("recording")
      expect(result.current.hasMore).toBe(true)
      // r199 has ended since; the server lists nothing below it.
      server.rows = server.rows.map((recording) => recording.id === "r199" ? row(199) : recording)
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.at(-1)?.status).toBe("complete"))
      expect(result.current.recordings).toHaveLength(200)
      await waitFor(() => expect(result.current.hasMore).toBe(false))
    } finally {
      vi.useRealTimers()
    }
  })

  it("does not skip a row when the last loaded row was deleted elsewhere before loading older sessions", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(250)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 200)
      server.remove("r199")
      // Loading on continues after r199 even though it is gone, so r200 is not skipped.
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(250))
      expect(server.urls.at(-1)).toBe(list(after(199)))
      expect(result.current.recordings?.[200].id).toBe("r200")
      // The next refresh covers r199 and drops it.
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids()))
    } finally {
      vi.useRealTimers()
    }
  })

  it("drops the last loaded row when a refresh finds it deleted elsewhere, then loads on after the row above it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(250)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 200)
      server.remove("r199")
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("r198"))
      expect(result.current.hasMore).toBe(true)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(249))
      expect(server.urls.at(-1)).toBe(list(after(198)))
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids())
    } finally {
      vi.useRealTimers()
    }
  })

  it("adds older sessions on every click after a capped refresh left rows unconfirmed", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(1500)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 1300)
      const before = server.urls.length
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(server.urls.length).toBe(before + LIBRARY_REFRESH_PAGES))
      await waitFor(() => expect(result.current.recordings).toHaveLength(1300))
      // Rows r1000 and down are kept unconfirmed. Each click still adds sessions: it reads on past the shown ones.
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(1400))
      expect(server.urls.slice(-4)).toEqual([999, 1099, 1199, 1299].map((n) => list(after(n))))
      act(() => result.current.loadMore())
      // The read pages confirmed the rows they covered, so the next click starts below them.
      await waitFor(() => expect(result.current.recordings).toHaveLength(1500))
      expect(server.urls.at(-1)).toBe(list(after(1399)))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.hasMore).toBe(false))
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids())
    } finally {
      vi.useRealTimers()
    }
  }, 60_000)

  it("shows an error and keeps the list when the server ignores the list cursor, without retrying in a loop", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(300)
      // A backend from before keyset paging: it ignores `before` and serves the newest rows again.
      const fetch = vi.fn(async (url: string) => {
        const plain = new URL(url)
        plain.searchParams.delete("before")
        return server.fetch(plain.toString())
      })
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      const shown = result.current.recordings
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.error).toBe("The recording server is out of date; refresh later."))
      expect(result.current.recordings).toBe(shown)
      expect(fetch).toHaveBeenCalledTimes(2)
      // A background refresh fails quietly after two pages and changes nothing either.
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4))
      await act(async () => { await vi.advanceTimersByTimeAsync(1_000) })
      expect(fetch).toHaveBeenCalledTimes(4)
      expect(result.current.recordings).toBe(shown)
      expect(new Set(result.current.recordings?.map((recording) => recording.id)).size).toBe(100)
    } finally {
      vi.useRealTimers()
    }
  })

  it("keeps every loaded row when new sessions arrive at the top", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(300)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 200)
      for (let i = 1; i <= 5; i++) server.rows.push({ ...row(-i), id: `new${i}` })
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.[0].id).toBe("new5"))
      expect(result.current.recordings).toHaveLength(205)
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids().slice(0, 205))
      expect(result.current.hasMore).toBe(true)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(305))
      expect(server.urls.at(-1)).toBe(list(after(199)))
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids())
    } finally {
      vi.useRealTimers()
    }
  }, 60_000)

  it("lets a slow background refresh finish, while a refresh the controller asks for still replaces it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const slow = deferred<Response>()
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: [summary] }))
        .mockReturnValueOnce(slow.promise)
        .mockResolvedValueOnce(response({ recordings: [{ ...summary, id: "new", startedAt: start + 1000 }, summary] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(1))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(2)
      const signal = (fetch.mock.calls[1][1] as RequestInit).signal!
      // The next tick and a focus change leave the slow request alone.
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      act(() => window.dispatchEvent(new Event("focus")))
      expect(fetch).toHaveBeenCalledTimes(2)
      expect(signal.aborted).toBe(false)
      await act(async () => { await result.current.refresh() })
      expect(signal.aborted).toBe(true)
      expect(result.current.recordings?.[0].id).toBe("new")
      slow.resolve(response({ recordings: [] }))
    } finally {
      vi.useRealTimers()
    }
  })

  it("refreshes in the background without busy controls or alerts, and keeps refreshing after a failure", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const pending = deferred<Response>()
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: [summary] }))
        .mockReturnValueOnce(pending.promise)
        .mockResolvedValueOnce(new Response("", { status: 503 }))
        .mockResolvedValueOnce(response({ recordings: [{ ...summary, id: "new", startedAt: start + 1000 }, summary] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(1))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(2)
      expect(result.current.loading).toBe(false)
      await act(async () => pending.resolve(new Response("", { status: 503 })))
      expect(result.current.error).toBeNull()
      // A failed open does not stop the background refresh either.
      await act(async () => { await result.current.open("a") })
      expect(result.current.actionError).toBe("The recording server could not complete the request. Try again.")
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.[0].id).toBe("new"))
      expect(result.current.actionError).toBe("The recording server could not complete the request. Try again.")
    } finally {
      vi.useRealTimers()
    }
  })

  it("clears account data and ignores a late listing after sign-out even if fetch ignores abort", async () => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockReturnValue(pending.promise)
    vi.stubGlobal("fetch", fetch)
    const { result, rerender } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce())
    auth.value = { ...auth.value, accountKey: null }
    rerender()
    expect(result.current.recordings).toBeNull()
    expect(fetch.mock.calls[0][1].signal.aborted).toBe(true)
    await act(async () => pending.resolve(response({ recordings: [summary] })))
    expect(result.current.recordings).toBeNull()
  })

  it("does not return a pending download after an account switch", async () => {
    const pending = deferred<Response>()
    vi.stubGlobal("fetch", vi.fn().mockReturnValue(pending.promise))
    const { result, rerender } = renderHook(() => useServerLibrary(false))
    let opening!: ReturnType<typeof result.current.open>
    act(() => { opening = result.current.open("a") })
    await waitFor(() => expect(globalThis.fetch).toHaveBeenCalledOnce())
    auth.value = { ...auth.value, accountKey: "user-b" }
    rerender()
    await act(async () => pending.resolve(response(body)))
    await expect(opening).resolves.toBeUndefined()
    expect(result.current.openingId).toBeNull()
  })

  it("cancels a download and immediately allows another without applying the late first response", async () => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValueOnce(response(body))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    let first!: ReturnType<typeof result.current.open>
    act(() => { first = result.current.open("a") })
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce())
    act(() => result.current.cancel())
    expect(result.current.openingId).toBeNull()
    await act(async () => { expect(await result.current.open("a")).toMatchObject({ name: "EKDK_CTR" }) })
    await act(async () => pending.resolve(response(body)))
    await expect(first).resolves.toBeUndefined()
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", undefined, { event: "opened", durationMs: expect.any(Number) })
  })

  it("reports a failed open using the source from the library", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [{ ...summary, source: "upload" }] }))
      .mockResolvedValueOnce(response({}, 503))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    await act(async () => { expect(await result.current.open("a")).toBeUndefined() })
    expect(result.current.actionError).toMatch(/could not complete/)
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", "upload", { event: "open_failed" })
  })

  it.each([200, 503])("ignores an open that has been superseded before the %i response", async (status) => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockReturnValue(pending.promise)
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    let anotherSessionOpened = false
    const install = vi.fn()
    let opening!: ReturnType<typeof result.current.open>
    act(() => { opening = result.current.open("a", { isCurrent: () => !anotherSessionOpened, install }) })
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce())
    anotherSessionOpened = true
    await act(async () => pending.resolve(response(body, status)))
    await expect(opening).resolves.toBeUndefined()
    expect(install).not.toHaveBeenCalled()
    expect(reportPlaybackEvent).not.toHaveBeenCalled()
    expect(result.current.actionError).toBeNull()
    expect(result.current.openingId).toBeNull()
  })

  it("reports authorization errors without disguising them as an empty library", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response({}, 401)))
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.error).toMatch(/sign-in has expired/))
    expect(result.current.recordings).toBeNull()
    expect(result.current.loading).toBe(false)
  })

  it("explains an unreachable server instead of the browser's fetch error", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")))
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.error).toBe("Couldn't reach the FlightStrips server. Check your connection and try again."))
  })

  it.each([204, 404])("deletes with bearer auth and drops the row on %i", async (status) => {
    const other = { ...summary, id: "b", name: "EKCH_TWR" }
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary, other] })).mockResolvedValueOnce(new Response(null, { status }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(2))
    let deleted
    await act(async () => { deleted = await result.current.remove("a") })
    expect(deleted).toBe(true)
    expect(fetch).toHaveBeenLastCalledWith("https://backend.example/api/recordings/a", expect.objectContaining({
      method: "DELETE", headers: { Authorization: "Bearer test-token" }, credentials: "omit", redirect: "error", cache: "no-store",
    }))
    expect(result.current.recordings).toEqual([other])
    expect(result.current.deletingId).toBeNull()
    expect(result.current.error).toBeNull()
  })

  it("keeps the row and explains a failed deletion", async () => {
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockResolvedValueOnce(new Response("", { status: 503 }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    let deleted
    await act(async () => { deleted = await result.current.remove("a") })
    expect(deleted).toBe(false)
    expect(result.current.recordings).toEqual([summary])
    // The list is fine; only the action failed.
    expect(result.current.actionError).toBe("The recording server could not complete the request. Try again.")
    expect(result.current.error).toBeNull()
  })

  it("stops opening a recording that is deleted meanwhile", async () => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockReturnValueOnce(pending.promise).mockResolvedValueOnce(new Response(null, { status: 204 }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    let opening!: ReturnType<typeof result.current.open>
    act(() => { opening = result.current.open("a") })
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    await act(async () => { await result.current.remove("a") })
    expect(fetch.mock.calls[1][1].signal.aborted).toBe(true)
    await act(async () => pending.resolve(response(body)))
    await expect(opening).resolves.toBeUndefined()
    expect(result.current.openingId).toBeNull()
    expect(result.current.recordings).toEqual([])
  })

  it("asks for a new sign-in when a deletion is refused with 401", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockResolvedValueOnce(new Response("", { status: 401 })))
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    await act(async () => { await result.current.remove("a") })
    expect(result.current.actionError).toBe("Your sign-in has expired. Sign in again to continue.")
    expect(result.current.recordings).toEqual([summary])
  })

  it("refuses to open a recording only while its deletion runs", async () => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockReturnValueOnce(pending.promise)
      .mockResolvedValueOnce(new Response("", { status: 404 }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    let removing!: Promise<boolean>
    act(() => { removing = result.current.remove("a") })
    await waitFor(() => expect(result.current.deletingId).toBe("a"))
    await act(async () => { await expect(result.current.open("a")).resolves.toBeUndefined() })
    expect(fetch).toHaveBeenCalledTimes(2)
    await act(async () => { pending.resolve(new Response(null, { status: 204 })); await removing })
    // Afterwards the server decides: the id may have been uploaded again elsewhere.
    await act(async () => { await expect(result.current.open("a")).resolves.toBeUndefined() })
    expect(fetch).toHaveBeenCalledTimes(3)
    expect(fetch.mock.calls[2][0]).toBe("https://backend.example/api/recordings/a")
    expect(result.current.openingId).toBeNull()
  })

  it("keeps a deleted row out of a list that was already loading, but not out of later lists", async () => {
    const other = { ...summary, id: "b", name: "EKCH_TWR" }
    const slowList = deferred<Response>()
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [summary, other] }))
      .mockReturnValueOnce(slowList.promise)
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(response({ recordings: [summary, other] }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(2))
    let refreshing!: Promise<void>
    act(() => { refreshing = result.current.refresh() })
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    await act(async () => { await result.current.remove("a") })
    await act(async () => { slowList.resolve(response({ recordings: [summary, other] })); await refreshing })
    expect(result.current.recordings).toEqual([other])
    // Re-uploaded from another tab or device, or by an upload that was cancelled after it reached the server.
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toEqual([summary, other])
  })

  it("lists an own re-upload again even while an older list is still loading", async () => {
    const slowList = deferred<Response>()
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [summary] }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockReturnValueOnce(slowList.promise)
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    await act(async () => { await result.current.remove("a") })
    let uploading!: Promise<void>
    act(() => { uploading = result.current.uploaded("a") })
    await act(async () => { slowList.resolve(response({ recordings: [summary] })); await uploading })
    expect(result.current.recordings).toEqual([summary])
  })

  it("keeps offering older sessions when a full page arrives with a just-deleted row", async () => {
    const page = Array.from({ length: 100 }, (_, i) => ({ ...summary, id: `recording-${i}` }))
    const slowList = deferred<Response>()
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: page }))
      .mockReturnValueOnce(slowList.promise)
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toHaveLength(100))
    let refreshing!: Promise<void>
    act(() => { refreshing = result.current.refresh() })
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    await act(async () => { await result.current.remove("recording-0") })
    await act(async () => { slowList.resolve(response({ recordings: page })); await refreshing })
    expect(result.current.recordings).toHaveLength(99)
    expect(result.current.hasMore).toBe(true)
  })

  it("loads older pages after the last row shown and refreshes from the newest page", async () => {
    const newest = Array.from({ length: 100 }, (_, i) => ({ ...summary, id: `recording-${i}` }))
    const older = { ...summary, id: "older", startedAt: start - 1000 }
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: newest }))
      .mockResolvedValueOnce(response({ recordings: [older] }))
      .mockResolvedValueOnce(response({ recordings: [older] }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.hasMore).toBe(true))
    act(() => result.current.loadMore())
    await waitFor(() => expect(result.current.recordings).toHaveLength(101))
    // Rows sharing a start time are ordered by id, so the page ends on recording-99.
    expect(fetch.mock.calls[1][0]).toBe(`https://backend.example/api/recordings?before=${start}%2Crecording-99`)
    expect(result.current.hasMore).toBe(false)
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toEqual([older])
    expect(fetch.mock.calls[2][0]).toBe("https://backend.example/api/recordings")
  })
})

describe("another controller's shared library", () => {
  it("lists and opens with the owner's CID, marks the session as theirs, and never deletes", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [] }))
      .mockResolvedValueOnce(response({ recordings: [summary], owner: "7654321" }))
      .mockResolvedValueOnce(response(body))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([]))
    act(() => result.current.view("7654321"))
    expect(result.current.owner).toBe("7654321")
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    expect(fetch).toHaveBeenNthCalledWith(2, "https://backend.example/api/recordings?owner=7654321", expect.anything())
    let session
    await act(async () => { session = await result.current.open("a") })
    expect(fetch).toHaveBeenNthCalledWith(3, "https://backend.example/api/recordings/a?owner=7654321", expect.anything())
    expect(session).toMatchObject({ name: "EKDK_CTR · CID 7654321", serverRecording: { id: "a", accountKey: "user-a", ownerCid: "7654321" } })
    await act(async () => { expect(await result.current.remove("a")).toBe(false) })
    expect(fetch).toHaveBeenCalledTimes(3)
  })

  it("reports playback of another controller's session with the listed source and the signed-in account", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [] }))
      .mockResolvedValueOnce(response({ recordings: [{ ...summary, source: "plugin" }], owner: "7654321" }))
      .mockResolvedValueOnce(response(body))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([]))
    act(() => result.current.view("7654321"))
    await waitFor(() => expect(result.current.recordings).toHaveLength(1))
    const install = vi.fn()
    await act(async () => { await result.current.open("a", { isCurrent: () => true, install }) })
    expect(install).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      name: "EKDK_CTR · CID 7654321", serverRecording: { id: "a", accountKey: "user-a", startedAt: expect.any(Number), ownerCid: "7654321", source: "plugin" },
    }))
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) })
    reportPlaybackEvent.mockClear()
    act(() => result.current.reportStart(install.mock.calls[0][0].serverRecording))
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", expect.any(Function), "plugin", { event: "started" })
    // The token is for the signed-in account, even while another controller's list is viewed.
    await expect(reportPlaybackEvent.mock.calls[0][1]()).resolves.toBe("test-token")
  })

  it("pages another controller's sessions with the owner kept", async () => {
    const page = Array.from({ length: 100 }, (_, index) => ({ ...summary, id: `r${index}` }))
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: page, owner: "7654321" })).mockResolvedValueOnce(response({ recordings: [], owner: "7654321" }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => result.current.view("7654321"))
    await act(async () => { await result.current.refresh() })
    act(() => result.current.loadMore())
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    // Keyset paging continues after the last row, with the owner kept on every page.
    expect(fetch.mock.calls[1][0]).toBe(`https://backend.example/api/recordings?before=${summary.startedAt}%2Cr99&owner=7654321`)
  })

  it("drops a late listing of the previous view and returns to the account's own sessions on sign-in change", async () => {
    let resolveFirst!: (value: Response) => void
    const fetch = vi.fn()
      .mockReturnValueOnce(new Promise<Response>((done) => { resolveFirst = done }))
      .mockResolvedValue(response({ recordings: [], owner: "7654321" }))
    vi.stubGlobal("fetch", fetch)
    const { result, rerender } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce())
    act(() => result.current.view("7654321"))
    await act(async () => resolveFirst(response({ recordings: [summary] })))
    await waitFor(() => expect(result.current.recordings).toEqual([]))
    auth.value = { ...auth.value, accountKey: "user-b" }
    rerender()
    expect(result.current.owner).toBeNull()
  })

  it("starts with the controller's own sessions after signing out and in with the same account", async () => {
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async () => response({ recordings: [] })))
    const { result, rerender } = renderHook(() => useServerLibrary(true))
    act(() => { result.current.view("7654321") })
    expect(result.current.owner).toBe("7654321")
    auth.value = { ...auth.value, accountKey: null }
    rerender()
    auth.value = { ...auth.value, accountKey: "user-a" }
    rerender()
    expect(result.current.owner).toBeNull()
    await waitFor(() => expect(result.current.loading).toBe(false))
  })

  it("clears the list and says so when the controller stops sharing", async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: [summary], owner: "7654321" }))
      .mockResolvedValueOnce(new Response("forbidden", { status: 403 }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toEqual([summary])
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toBeNull()
    expect(result.current.error).toBe("CID 7654321 no longer shares their sessions with you.")
  })

  it.each([
    ["without an owner", { recordings: [summary] }],
    ["for a different owner", { recordings: [summary], owner: "1234567" }],
  ])("refuses a shared list %s, so the reviewer's own sessions are never shown as another controller's", async (_case, listing) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response(listing)))
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toBeNull()
    expect(result.current.hasMore).toBe(false)
    expect(result.current.error).toBe("The recording server did not confirm these are CID 7654321's sessions, so they are not shown. The server may need updating; try again later.")
  })

  it("refuses a later page that names a different owner and clears the list", async () => {
    const page = Array.from({ length: 100 }, (_, index) => ({ ...summary, id: `r${index}` }))
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: page, owner: "7654321" }))
      .mockResolvedValueOnce(response({ recordings: [summary] }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toHaveLength(100)
    expect(result.current.hasMore).toBe(true)
    act(() => result.current.loadMore())
    await waitFor(() => expect(result.current.recordings).toBeNull())
    expect(result.current.hasMore).toBe(false)
    expect(result.current.error).toBe("The recording server did not confirm these are CID 7654321's sessions, so they are not shown. The server may need updating; try again later.")
  })

  it.each([
    ["names no owner", () => response({ recordings: [summary] })],
    ["is refused because sharing ended", () => new Response("forbidden", { status: 403 })],
  ])("clears the shared list when a background refresh %s", async (_case, refreshed) => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary], owner: "7654321" })).mockImplementation(async () => refreshed())
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      act(() => { result.current.view("7654321") })
      await waitFor(() => expect(result.current.recordings).toEqual([summary]))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      expect(fetch.mock.calls.at(-1)![0]).toBe(list("owner=7654321"))
      await waitFor(() => expect(result.current.recordings).toBeNull())
      expect(result.current.hasMore).toBe(false)
      expect(result.current.error).toMatch(/CID 7654321/)
    } finally {
      vi.useRealTimers()
    }
  })

  it("does not ask the account's own list to name its owner", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response({ recordings: [summary] })))
    const { result } = renderHook(() => useServerLibrary(false))
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toEqual([summary])
    expect(result.current.error).toBeNull()
  })

  it("opens another controller's recording in progress live, with their CID on every read", async () => {
    const livePage = { ...body, source: "plugin", status: "recording", capturedThrough: start + 5000, cursor: "1.1.0.9", more: false,
      events: [{ time: start + 1000, type: "position", callsign: "SAS1", data: { lat: 55, lon: 12, altitude: 3000, speed: 200, heading: 90 } }] }
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary], owner: "7654321" })).mockResolvedValueOnce(response(livePage))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { await result.current.refresh() })
    let opened: Awaited<ReturnType<typeof result.current.openLive>>
    await act(async () => { opened = await result.current.openLive("a") })
    expect(fetch.mock.calls[1][0]).toBe("https://backend.example/api/recordings/a/live?owner=7654321")
    expect(opened!.feed).not.toBeNull()
    expect(opened!.session).toMatchObject({ name: "EKDK_CTR · CID 7654321", serverRecording: { id: "a", accountKey: "user-a", ownerCid: "7654321", live: true } })
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) })
    opened!.feed!.stop()
  })

  it("explains a shared session in progress that can no longer be opened", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("not found", { status: 404 })))
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { expect(await result.current.openLive("a")).toBeUndefined() })
    // The live read and the download it falls back to both name the owner.
    expect(vi.mocked(fetch).mock.calls.map(([url]) => url)).toEqual([
      "https://backend.example/api/recordings/a/live?owner=7654321", "https://backend.example/api/recordings/a?owner=7654321",
    ])
    expect(result.current.actionError).toBe("This session is no longer shared with you, or CID 7654321 deleted it. Refresh the list.")
  })

  it("does not follow a live open started in the previous view", async () => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockReturnValue(pending.promise)
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    const install = vi.fn()
    const stop = vi.spyOn(LiveRecordingFeed.prototype, "stop")
    let opening!: ReturnType<typeof result.current.openLive>
    act(() => { opening = result.current.openLive("a", { isCurrent: () => true, install }) })
    // The feed's first read is under way when the reviewer goes back to their own sessions.
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce())
    act(() => { result.current.view(null) })
    await act(async () => pending.resolve(response({ ...body, status: "recording", capturedThrough: start + 5000, cursor: "1.1.0.9", more: false })))
    expect(await opening).toBeUndefined()
    expect(install).not.toHaveBeenCalled()
    expect(stop).toHaveBeenCalled()
    expect(reportPlaybackEvent).not.toHaveBeenCalled()
    stop.mockRestore()
  })

  it("explains a shared session that can no longer be opened", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("not found", { status: 404 })))
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { expect(await result.current.open("a")).toBeUndefined() })
    expect(result.current.actionError).toBe("This session is no longer shared with you, or CID 7654321 deleted it. Refresh the list.")
    expect(result.current.error).toBeNull()
  })

  it("drops an opening started in the previous view", async () => {
    const pending = deferred<Response>()
    vi.stubGlobal("fetch", vi.fn().mockReturnValue(pending.promise))
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    const install = vi.fn()
    let opening!: ReturnType<typeof result.current.open>
    act(() => { opening = result.current.open("a", { isCurrent: () => true, install }) })
    act(() => { result.current.view(null) })
    await act(async () => pending.resolve(response(body)))
    expect(await opening).toBeUndefined()
    expect(result.current.openingId).toBeNull()
    expect(install).not.toHaveBeenCalled()
    expect(reportPlaybackEvent).not.toHaveBeenCalled()
  })

  it("sends no playback start when the account changes before its token arrives", async () => {
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async () => response({ recordings: [] })))
    const token = deferred<string>()
    auth.value = { ...auth.value, getToken: vi.fn(() => token.promise) }
    const { result, rerender } = renderHook(() => useServerLibrary(false))
    act(() => result.current.reportStart({ id: "a", accountKey: "user-a", source: "plugin" }))
    expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", expect.any(Function), "plugin", { event: "started" })
    const authorize = reportPlaybackEvent.mock.calls[0][1] as () => Promise<string | null>
    const pendingToken = authorize()
    auth.value = { ...auth.value, accountKey: "user-b" }
    rerender()
    token.resolve("user-a-token")
    // The telemetry helper sends nothing when its token step yields null.
    await expect(pendingToken).resolves.toBeNull()
  })

  it("does not switch views while a delete runs", async () => {
    const pending = deferred<Response>()
    const fetch = vi.fn().mockReturnValue(pending.promise)
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(false))
    let removing!: Promise<boolean>
    act(() => { removing = result.current.remove("a") })
    await waitFor(() => expect(result.current.deletingId).toBe("a"))
    let switched = true
    act(() => { switched = result.current.view("7654321") })
    expect(switched).toBe(false)
    expect(result.current.owner).toBeNull()
    await act(async () => pending.resolve(new Response(null, { status: 204 })))
    expect(await removing).toBe(true)
  })
})
