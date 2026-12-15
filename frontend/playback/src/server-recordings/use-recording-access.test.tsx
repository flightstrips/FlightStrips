import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
import { useRecordingAccess } from "./use-recording-access"
import { SIGN_IN_EXPIRED } from "./errors"

const at = Date.UTC(2026, 11, 15, 12)
const overview = { isReviewer: true, incoming: [{ cid: "2222222", status: "pending", requestedAt: at, decidedAt: null, active: true }], outgoing: [] }
const response = (data: unknown, status = 200) => new Response(data === undefined ? null : JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } })

beforeEach(() => {
  auth.value = {
    configured: true, loading: false, accountKey: "user-a", name: "Controller", error: null,
    apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token"), login: vi.fn(), logout: vi.fn(),
  }
})
afterEach(() => vi.unstubAllGlobals())

describe("session sharing", () => {
  it("loads the overview with bearer auth only", async () => {
    const fetch = vi.fn().mockResolvedValue(response(overview))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).toEqual(overview))
    expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/access", expect.objectContaining({
      headers: { Authorization: "Bearer test-token", Accept: "application/json" }, credentials: "omit", redirect: "error",
    }))
  })

  it("hides sharing on a server without it", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response("not found", 404)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.overview).toBeNull()
    expect(result.current.error).toBeNull()
  })

  it("rejects an unreadable overview", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response({ ...overview, incoming: [{ cid: "abc", status: "pending", requestedAt: at, decidedAt: null, active: true }] })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.error).toBe("The server returned unreadable access details."))
  })

  it("sends each change to the server, then reloads what the server decided", async () => {
    const fetch = vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response(init.method === "POST" ? { status: "pending" } : undefined, init.method === "POST" ? 200 : 204) : response(overview))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.decide("2222222", "approved")).toBe(true) })
    expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/access/grants/2222222", expect.objectContaining({
      method: "PUT", body: JSON.stringify({ status: "approved" }), credentials: "omit", redirect: "error",
      headers: { Authorization: "Bearer test-token", "Content-Type": "application/json" },
    }))
    await act(async () => { expect(await result.current.request("1111111")).toBe(true) })
    expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/access/requests/1111111", expect.objectContaining({ method: "POST" }))
    await act(async () => { expect(await result.current.withdraw("1111111")).toBe(true) })
    expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/access/requests/1111111", expect.objectContaining({ method: "DELETE" }))
    await waitFor(() => expect(fetch.mock.calls.filter(([, init]) => !init.method)).toHaveLength(4))
  })

  it("explains refused changes", async () => {
    const fetch = vi.fn().mockImplementation(async (_url: string, init: RequestInit) => {
      if (!init.method) return response(overview)
      return response("refused", init.method === "POST" ? 403 : 409)
    })
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.request("1111111")).toBe(false) })
    expect(result.current.error).toBe("Your VATSIM account is not allowed to review other controllers' sessions.")
    await act(async () => { expect(await result.current.decide("2222222", "approved")).toBe(false) })
    expect(result.current.error).toBe("This CID can no longer review sessions, or the request changed. Refresh and try again.")
  })

  it("counts a withdrawn request that is already gone as done", async () => {
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response("gone", 404) : response(overview)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.withdraw("1111111")).toBe(true) })
    expect(result.current.error).toBeNull()
  })

  it("reports an expired sign-in", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response("unauthorized", 401)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.error).toBe(SIGN_IN_EXPIRED))
  })

  it("drops another account's overview", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response(overview)))
    const { result, rerender } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    auth.value = { ...auth.value, accountKey: null }
    rerender()
    expect(result.current.overview).toBeNull()
  })
})
