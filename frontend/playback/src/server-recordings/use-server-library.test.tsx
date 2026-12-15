import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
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
  auth.value = {
    configured: true, loading: false, accountKey: "user-a", name: "Controller", error: null,
    apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token"), login: vi.fn(), logout: vi.fn(),
  }
})
afterEach(() => vi.unstubAllGlobals())

/** A server whose list follows its rows, in the server's order, for any limit and offset. */
function listServer(count: number) {
  const rows = Array.from({ length: count }, (_, n) => ({ ...summary, id: `r${String(n).padStart(4, "0")}`, status: "complete", endedAt: start, startedAt: start - n * 1000 }))
  const sorted = () => [...rows].sort((a, b) => b.startedAt - a.startedAt || (a.id < b.id ? -1 : 1))
  const urls: string[] = []
  const fetch = vi.fn(async (url: string) => {
    urls.push(url)
    const query = new URL(url).searchParams
    const limit = Number(query.get("limit") ?? 100)
    const offset = Number(query.get("offset") ?? 0)
    return response({ recordings: sorted().slice(offset, offset + limit) })
  })
  return { rows, urls, fetch, ids: () => sorted().map((recording) => recording.id) }
}

async function loadTo(result: { current: ReturnType<typeof useServerLibrary> }, count: number) {
  await waitFor(() => expect(result.current.recordings).toHaveLength(Math.min(count, 100)))
  while ((result.current.recordings?.length ?? 0) < count) {
    const loaded = result.current.recordings?.length ?? 0
    act(() => result.current.loadMore())
    await waitFor(() => expect(result.current.recordings?.length).toBeGreaterThan(loaded))
  }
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
    const livePage = { ...body, status: "recording", capturedThrough: start + 5000, cursor: "1.1.0.9", more: false,
      events: [{ time: start + 1000, type: "position", callsign: "SAS1", data: { lat: 55, lon: 12, altitude: 3000, speed: 200, heading: 90 } }] }
    const fetch = vi.fn().mockResolvedValueOnce(response({ recordings: [summary] })).mockResolvedValueOnce(response(livePage))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.recordings).toEqual([summary]))
    let opened: Awaited<ReturnType<typeof result.current.openLive>>
    await act(async () => { opened = await result.current.openLive("a") })
    expect(fetch.mock.calls[1][0]).toBe("https://backend.example/api/recordings/a/live")
    expect(opened!.ended).toBe(false)
    expect(opened!.session).toMatchObject({ serverRecording: { id: "a", accountKey: "user-a", live: true }, reportCount: 1 })
    expect(opened!.session.endTime - opened!.session.startTime).toBe(5)
    expect(result.current.openingId).toBeNull()
    opened!.feed!.stop()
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
    expect(opened!.session.serverRecording).toEqual({ id: "a", accountKey: "user-a" })
    expect(result.current.error).toBeNull()
  })

  it("refreshes the list by itself while shown, keeping older pages already loaded", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const page = (offset: number, count: number) => Array.from({ length: count }, (_, i) => ({ ...summary, id: `r${offset + i}`, status: "complete", endedAt: start, startedAt: start - (offset + i) * 1000 }))
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: page(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: page(100, 5) }))
        .mockResolvedValueOnce(response({ recordings: [{ ...summary, id: "new", startedAt: start + 1000 }, ...page(0, 99)] }))
        .mockResolvedValueOnce(response({ recordings: page(99, 6) }))
      vi.stubGlobal("fetch", fetch)
      const { result, rerender } = renderHook(({ active }) => useServerLibrary(active), { initialProps: { active: true } })
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(105))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.[0].id).toBe("new"))
      expect(result.current.recordings).toHaveLength(106)
      expect(result.current.recordings?.at(-1)?.id).toBe("r104")
      expect(fetch.mock.calls[2][0]).toBe("https://backend.example/api/recordings")
      // Each later page starts at the previous page's last row, so a row moved by a deletion is not skipped, and asks
      // only for the loaded rows still unread plus one past them.
      expect(fetch.mock.calls[3][0]).toBe("https://backend.example/api/recordings?limit=7&offset=99")
      rerender({ active: false })
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS * 3) })
      act(() => window.dispatchEvent(new Event("focus")))
      expect(fetch).toHaveBeenCalledTimes(4)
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

  it("keeps rows below the re-read pages, including one that shares its start time with the last re-read row", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const pages = Array.from({ length: LIBRARY_REFRESH_PAGES }, (_, p) => Array.from({ length: 100 }, (_, i) => ({ ...summary, id: `r${p * 100 + i}`, status: "complete", endedAt: start, startedAt: start - (p * 100 + i) * 1000 })))
      const last = pages[pages.length - 1]
      // The page after the limit starts with a row at the same time as the last row of the limit.
      const tie = { ...last[99], id: "tie" }
      const fetch = vi.fn()
      for (const rows of pages) fetch.mockResolvedValueOnce(response({ recordings: rows }))
      fetch.mockResolvedValueOnce(response({ recordings: [tie] }))
      for (const rows of pages) fetch.mockResolvedValueOnce(response({ recordings: rows }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      for (const loaded of [...pages.slice(1).map((_, p) => (p + 2) * 100), pages.length * 100 + 1]) {
        act(() => result.current.loadMore())
        await waitFor(() => expect(result.current.recordings).toHaveLength(loaded))
      }
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(pages.length * 2 + 1))
      expect(fetch.mock.calls.at(-1)?.[0]).toBe(`https://backend.example/api/recordings?limit=100&offset=${(pages.length - 1) * 99}`)
      expect(result.current.recordings).toHaveLength(pages.length * 100 + 1)
      expect(result.current.recordings?.at(-1)?.id).toBe("tie")
    } finally {
      vi.useRealTimers()
    }
  })

  it("keeps a row a deletion elsewhere moved past a page boundary during the refresh", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number) => ({ ...summary, id: `r${n}`, status: "complete", endedAt: start, startedAt: start - n * 1000 })
      const range = (from: number, to: number, without: number[] = []) => Array.from({ length: to - from }, (_, i) => row(from + i)).filter((r) => !without.includes(Number(r.id.slice(1))))
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(100, 150) }))
        // Refresh: the first page is read, then another device deletes r10 and r11 before the second read. Offset 99
        // now starts at r101, so r100 was on neither page the refresh read.
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(101, 150) }))
        // The next refresh sees the server as it is: r10 and r11 are gone, r100 is still there.
        .mockResolvedValueOnce(response({ recordings: range(0, 102, [10, 11]) }))
        .mockResolvedValueOnce(response({ recordings: range(101, 150) }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(150))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(4))
      await waitFor(() => expect(result.current.recordings?.map((r) => r.id)).toEqual(range(0, 150).map((r) => r.id)))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(6))
      await waitFor(() => expect(result.current.recordings?.map((r) => r.id)).toEqual(range(0, 150, [10, 11]).map((r) => r.id)))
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

  it("re-reads the loaded pages in the background: current status, rows deleted elsewhere, and the next offset", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number, status = "complete") => ({ ...summary, id: `r${n}`, status, endedAt: status === "complete" ? start : null, startedAt: start - n * 1000 })
      const range = (from: number, to: number, live?: number) => Array.from({ length: to - from }, (_, i) => row(from + i, from + i === live ? "recording" : "complete"))
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(100, 200, 150) }))
        // Another device deleted r120 and the live r150 ended. Offset 99 now holds r99 to r199 without r120; the last
        // page reads the rows the controller had loaded plus one past them.
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(99, 200).filter((recording) => recording.id !== "r120") }))
        .mockResolvedValueOnce(response({ recordings: range(199, 202) }))
        .mockResolvedValueOnce(response({ recordings: range(201, 230) }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(200))
      expect(result.current.recordings?.find((recording) => recording.id === "r150")?.status).toBe("recording")
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("r200"))
      expect(result.current.recordings).toHaveLength(200)
      expect(result.current.recordings?.some((recording) => recording.id === "r120")).toBe(false)
      expect(result.current.recordings?.find((recording) => recording.id === "r150")?.status).toBe("complete")
      expect(result.current.hasMore).toBe(true)
      expect(fetch.mock.calls[4][0]).toBe("https://backend.example/api/recordings?limit=3&offset=198")
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(229))
      expect(fetch.mock.calls[5][0]).toBe("https://backend.example/api/recordings?limit=100&offset=200")
      expect(result.current.hasMore).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("finds a session imported below the end of a fully loaded list", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number) => ({ ...summary, id: `r${n}`, status: "complete", endedAt: start, startedAt: start - n * 1000 })
      const first = Array.from({ length: 100 }, (_, i) => row(i))
      const tail = Array.from({ length: 5 }, (_, i) => row(100 + i))
      const imported = { ...row(500), id: "imported" }
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: first }))
        .mockResolvedValueOnce(response({ recordings: tail }))
        .mockResolvedValueOnce(response({ recordings: first }))
        .mockResolvedValueOnce(response({ recordings: [...tail, imported] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(105))
      expect(result.current.hasMore).toBe(false)
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("imported"))
      expect(result.current.recordings).toHaveLength(106)
    } finally {
      vi.useRealTimers()
    }
  })

  it("offers older sessions again when one is imported below the end of an exhausted 200-row library", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number) => ({ ...summary, id: `r${n}`, status: "complete", endedAt: start, startedAt: start - n * 1000 })
      const range = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => row(from + i))
      const imported = { ...row(500), id: "imported" }
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(100, 200) }))
        .mockResolvedValueOnce(response({ recordings: [] }))
        // Refresh: r199 is read (pages overlap, so it is on the third page) and one row past it, the imported session.
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(99, 199) }))
        .mockResolvedValueOnce(response({ recordings: [row(198), row(199), imported] }))
        .mockResolvedValueOnce(response({ recordings: [imported] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(200))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.hasMore).toBe(false))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.hasMore).toBe(true))
      expect(fetch.mock.calls.slice(3, 6).map(([url]) => url)).toEqual([
        "https://backend.example/api/recordings",
        "https://backend.example/api/recordings?limit=100&offset=99",
        "https://backend.example/api/recordings?limit=3&offset=198",
      ])
      expect(result.current.recordings).toHaveLength(200)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("imported"))
      expect(fetch.mock.calls[6][0]).toBe("https://backend.example/api/recordings?limit=100&offset=200")
      expect(result.current.hasMore).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("re-reads the last row of a full loaded page, so its status stays current", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number, status = "complete") => ({ ...summary, id: `r${n}`, status, endedAt: status === "complete" ? start : null, startedAt: start - n * 1000 })
      const range = (from: number, to: number, live?: number) => Array.from({ length: to - from }, (_, i) => row(from + i, from + i === live ? "recording" : "complete"))
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(100, 200, 199) }))
        // r199 has ended since; the server lists nothing below it.
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(99, 199) }))
        .mockResolvedValueOnce(response({ recordings: range(198, 200) }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(200))
      expect(result.current.recordings?.at(-1)?.status).toBe("recording")
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.at(-1)?.status).toBe("complete"))
      expect(result.current.recordings).toHaveLength(200)
      expect(result.current.hasMore).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("does not skip a row when the last loaded row was deleted elsewhere before loading older sessions", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number) => ({ ...summary, id: `r${n}`, status: "complete", endedAt: start, startedAt: start - n * 1000 })
      const range = (from: number, to: number, without?: number) => Array.from({ length: to - from }, (_, i) => row(from + i)).filter((r) => r.id !== `r${without}`)
      const fetch = vi.fn()
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(100, 200) }))
        // Another device deleted r199, the last loaded row: r200 moved up to offset 199 and r201 to offset 200.
        .mockResolvedValueOnce(response({ recordings: range(0, 100) }))
        .mockResolvedValueOnce(response({ recordings: range(99, 199) }))
        .mockResolvedValueOnce(response({ recordings: range(198, 202, 199) }))
        .mockResolvedValueOnce(response({ recordings: range(201, 250) }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(200))
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.at(-1)?.id).toBe("r200"))
      expect(result.current.recordings?.some((recording) => recording.id === "r199")).toBe(false)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(249))
      expect(fetch.mock.calls[5][0]).toBe("https://backend.example/api/recordings?limit=100&offset=200")
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(range(0, 250, 199).map((recording) => recording.id))
    } finally {
      vi.useRealTimers()
    }
  })

  it("does not count rows past the refresh page limit when loading older sessions", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const row = (n: number) => ({ ...summary, id: `r${n}`, status: "complete", endedAt: start, startedAt: start - n * 1000 })
      const range = (from: number, to: number) => Array.from({ length: to - from }, (_, i) => row(from + i))
      const fetch = vi.fn()
      for (let p = 0; p < LIBRARY_REFRESH_PAGES; p++) fetch.mockResolvedValueOnce(response({ recordings: range(p * 100, p * 100 + 100) }))
      // The refresh stops at its page limit: pages overlap by a row, so the last rows it reads end at r990.
      for (let p = 0; p < LIBRARY_REFRESH_PAGES; p++) fetch.mockResolvedValueOnce(response({ recordings: range(p * 99, p * 99 + 100) }))
      fetch.mockResolvedValueOnce(response({ recordings: range(991, 1050) }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await waitFor(() => expect(result.current.recordings).toHaveLength(100))
      for (let loaded = 200; loaded <= LIBRARY_REFRESH_PAGES * 100; loaded += 100) {
        act(() => result.current.loadMore())
        await waitFor(() => expect(result.current.recordings).toHaveLength(loaded))
      }
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(LIBRARY_REFRESH_PAGES * 2))
      // The rows below the limit stay shown, but the next page starts after the last row the refresh confirmed.
      expect(result.current.recordings).toHaveLength(LIBRARY_REFRESH_PAGES * 100)
      expect(result.current.hasMore).toBe(true)
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(1050))
      expect(fetch.mock.calls.at(-1)?.[0]).toBe("https://backend.example/api/recordings?limit=100&offset=991")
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
      // Rows 991 and down are kept unconfirmed. Each click still adds sessions: it reads on past the shown ones.
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(1388))
      expect(server.urls.slice(-4).map((url) => new URL(url).searchParams.get("offset"))).toEqual(["991", "1090", "1189", "1288"])
      act(() => result.current.loadMore())
      // The read pages confirmed the rows they covered, so the next click starts below them.
      await waitFor(() => expect(result.current.recordings).toHaveLength(1488))
      expect(server.urls.at(-1)).toBe("https://backend.example/api/recordings?limit=100&offset=1388")
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.hasMore).toBe(false))
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids())
    } finally {
      vi.useRealTimers()
    }
  }, 60_000)

  it("keeps every loaded row when new sessions arrive at the top", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const server = listServer(300)
      vi.stubGlobal("fetch", server.fetch)
      const { result } = renderHook(() => useServerLibrary(true))
      await loadTo(result, 200)
      for (let i = 1; i <= 5; i++) server.rows.push({ ...server.rows[0], id: `new${i}`, startedAt: start + i * 1000, endedAt: start + i * 1000 })
      await act(async () => { await vi.advanceTimersByTimeAsync(LIBRARY_REFRESH_MS) })
      await waitFor(() => expect(result.current.recordings?.[0].id).toBe("new5"))
      expect(result.current.recordings).toHaveLength(205)
      expect(result.current.recordings?.map((recording) => recording.id)).toEqual(server.ids().slice(0, 205))
      expect(result.current.hasMore).toBe(true)
      // The next page starts after the confirmed rows, so the four kept rows are read again, not skipped.
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(301))
      expect(server.urls.at(-1)).toBe("https://backend.example/api/recordings?limit=100&offset=201")
      act(() => result.current.loadMore())
      await waitFor(() => expect(result.current.recordings).toHaveLength(305))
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

  it("loads older pages, removes duplicate rows, and refreshes from the newest page", async () => {
    const newest = Array.from({ length: 100 }, (_, i) => ({ ...summary, id: `recording-${i}` }))
    const older = { ...summary, id: "older" }
    const fetch = vi.fn()
      .mockResolvedValueOnce(response({ recordings: newest }))
      .mockResolvedValueOnce(response({ recordings: [newest[99], older] }))
      .mockResolvedValueOnce(response({ recordings: [older] }))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useServerLibrary(true))
    await waitFor(() => expect(result.current.hasMore).toBe(true))
    act(() => result.current.loadMore())
    await waitFor(() => expect(result.current.recordings).toHaveLength(101))
    expect(fetch.mock.calls[1][0]).toBe("https://backend.example/api/recordings?limit=100&offset=100")
    expect(result.current.hasMore).toBe(false)
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toEqual([older])
    expect(fetch.mock.calls[2][0]).toBe("https://backend.example/api/recordings")
  })
})
