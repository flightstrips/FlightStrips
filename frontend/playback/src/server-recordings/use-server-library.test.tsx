import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
import { useServerLibrary } from "./use-server-library"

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
