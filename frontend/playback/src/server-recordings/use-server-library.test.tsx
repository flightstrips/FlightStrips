import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
const reportPlaybackEvent = vi.hoisted(() => vi.fn())
vi.mock("./telemetry", () => ({ reportPlaybackEvent }))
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
  reportPlaybackEvent.mockClear()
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
    expect(result.current.error).toMatch(/could not complete/)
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
    expect(result.current.error).toBeNull()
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
    expect(result.current.error).toBe("The recording server could not complete the request. Try again.")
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
    expect(result.current.error).toBe("Your sign-in has expired. Sign in again to continue.")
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
      name: "EKDK_CTR · CID 7654321", serverRecording: { id: "a", accountKey: "user-a", ownerCid: "7654321", source: "plugin" },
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
    expect(fetch.mock.calls[1][0]).toBe("https://backend.example/api/recordings?limit=100&offset=100&owner=7654321")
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

  it("does not ask the account's own list to name its owner", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response({ recordings: [summary] })))
    const { result } = renderHook(() => useServerLibrary(false))
    await act(async () => { await result.current.refresh() })
    expect(result.current.recordings).toEqual([summary])
    expect(result.current.error).toBeNull()
  })

  it("explains a shared session that can no longer be opened", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("not found", { status: 404 })))
    const { result } = renderHook(() => useServerLibrary(false))
    act(() => { result.current.view("7654321") })
    await act(async () => { expect(await result.current.open("a")).toBeUndefined() })
    expect(result.current.error).toBe("This session is no longer shared with you, or CID 7654321 deleted it. Refresh the list.")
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
