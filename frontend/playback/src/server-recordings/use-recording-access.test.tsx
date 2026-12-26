import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
import { ACCESS_REFRESH_MS, useRecordingAccess } from "./use-recording-access"
import { SIGN_IN_EXPIRED, SignInExpiredError } from "./errors"

const at = Date.UTC(2026, 11, 15, 12)
const overview = { incoming: [{ cid: "2222222", status: "pending", requestedAt: at, decidedAt: null, expiresAt: null, expired: false }], outgoing: [] }
const response = (data: unknown, status = 200) => new Response(data === undefined ? null : JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } })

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
    expect(result.current.loadError).toBeNull()
  })

  it("rejects an unreadable overview", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response({ ...overview, incoming: [{ cid: "abc", status: "pending", requestedAt: at, decidedAt: null }] })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.loadError).toBe("The server returned unreadable access details."))
  })

  it("sends each change to the server, then reloads what the server decided", async () => {
    const fetch = vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response(init.method === "POST" ? { status: "pending" } : undefined, init.method === "POST" ? 200 : 204) : response(overview))
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.decide("2222222", "approved", { value: 3, unit: "days" })).toBe(true) })
    expect(result.current.notice).toBe("CID 2222222 can now see your sessions for 3 days.")
    expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/access/grants/2222222", expect.objectContaining({
      method: "PUT", body: JSON.stringify({ status: "approved", requestedAt: at, duration: { value: 3, unit: "days" } }), credentials: "omit", redirect: "error",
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
    expect(result.current.actionError).toBe("Your VATSIM account cannot request access to other controllers' sessions.")
    expect(result.current.actionList).toBe("outgoing")
    await act(async () => { expect(await result.current.decide("2222222", "approved")).toBe(false) })
    expect(result.current.actionError).toBe("This request was already decided.")
    expect(result.current.actionList).toBe("requests")
    expect(result.current.notice).toBeNull()
  })

  it.each([
    ["POST", 400, "request", "You can't request access to your own sessions."],
    ["PUT", 404, "approve", "This request was withdrawn."],
    ["PUT", 409, "decline", "This request was already decided."],
  ] as const)("explains a %s answered with %i", async (method, status, kind, message) => {
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method === method ? response("refused", status) : response(overview)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => {
      expect(await (kind === "request" ? result.current.request("1111111") : result.current.decide("2222222", kind === "approve" ? "approved" : "declined"))).toBe(false)
    })
    expect(result.current.actionError).toBe(message)
  })

  it("revokes without a request time and refuses a decision on a request sent again since", async () => {
    const grant = { cid: "4444444", status: "approved", requestedAt: at, decidedAt: at }
    const fetch = vi.fn().mockImplementation(async (url: string, init: RequestInit) => {
      if (!init.method) return response({ ...overview, incoming: [...overview.incoming, grant] })
      return url.endsWith("/2222222") ? response("access request changed: the reviewer sent a new request", 409) : response(undefined, 204)
    })
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.decide("4444444", "revoked")).toBe(true) })
    expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/access/grants/4444444", expect.objectContaining({ body: JSON.stringify({ status: "revoked" }) }))
    await act(async () => { expect(await result.current.decide("2222222", "declined")).toBe(false) })
    expect(result.current.actionError).toBe("CID 2222222 sent a new request. Review it again.")
    expect(result.current.actionList).toBe("requests")
  })

  it.each([
    ["declined", "CID 1111111 declined your request. Ask again to reopen it."],
    ["revoked", "CID 1111111 revoked your access. Ask again to reopen your request."],
  ] as const)("says a request was not reopened when the owner %s it meanwhile", async (status, notice) => {
    const outgoing = [{ cid: "1111111", status: "pending", requestedAt: at, decidedAt: null }]
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response({ status, created: false }) : response({ ...overview, outgoing })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.request("1111111")).toBe(true) })
    expect(result.current.notice).toBe(notice)
  })

  it("shows a refusal next to its list even after a Refresh during the change", async () => {
    const change = deferred<Response>()
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? change.promise : response({ ...overview, incoming: [{ ...overview.incoming[0], status: "approved" }] })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    let pending!: Promise<boolean>
    act(() => { pending = result.current.decide("2222222", "revoked") })
    await waitFor(() => expect(result.current.actionList).toBe("grants"))
    await act(async () => { await result.current.refresh() })
    expect(result.current.actionList).toBeNull()
    await act(async () => change.resolve(response("refused", 409)))
    expect(await pending).toBe(false)
    expect(result.current.actionError).toBe("This request was already decided.")
    expect(result.current.actionList).toBe("grants")
  })

  it("keeps the row busy when a Refresh replaces the reload after a change", async () => {
    const replaced = deferred<Response>()
    const refreshed = deferred<Response>()
    let overviews = 0
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => {
      if (init.method) return response(undefined, 204)
      overviews++
      return overviews === 1 ? response(overview) : overviews === 2 ? replaced.promise : refreshed.promise
    }))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    let first!: Promise<boolean>
    act(() => { first = result.current.decide("2222222", "approved") })
    await waitFor(() => expect(overviews).toBe(2))
    let refresh!: Promise<void>
    act(() => { refresh = result.current.refresh() })
    await waitFor(() => expect(overviews).toBe(3))
    // The aborted reload ends without a result; the row must stay busy.
    await act(async () => replaced.resolve(response(overview)))
    expect(result.current.busyCid).toBe("2222222")
    await act(async () => { expect(await result.current.decide("2222222", "approved")).toBe(false) })
    await act(async () => { refreshed.resolve(response({ ...overview, incoming: [{ ...overview.incoming[0], status: "approved" }] })); await refresh })
    expect(await first).toBe(true)
    expect(result.current.busyCid).toBeNull()
    expect(result.current.overview?.incoming[0].status).toBe("approved")
  })

  it("keeps the row busy until the server's result is reloaded, so a second click does nothing", async () => {
    const reload = deferred<Response>()
    let overviews = 0
    const fetch = vi.fn().mockImplementation(async (_url: string, init: RequestInit) => {
      if (init.method) return response(undefined, 204)
      overviews++
      return overviews === 1 ? response(overview) : reload.promise
    })
    vi.stubGlobal("fetch", fetch)
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    let first!: Promise<boolean>
    act(() => { first = result.current.decide("2222222", "approved") })
    await waitFor(() => expect(overviews).toBe(2))
    expect(result.current.busyCid).toBe("2222222")
    expect(result.current.busyAction).toBe("approved")
    await act(async () => { expect(await result.current.decide("2222222", "approved")).toBe(false) })
    expect(fetch.mock.calls.filter(([, init]) => init.method === "PUT")).toHaveLength(1)
    await act(async () => reload.resolve(response({ ...overview, incoming: [{ ...overview.incoming[0], status: "approved" }] })))
    expect(await first).toBe(true)
    expect(result.current.busyCid).toBeNull()
    expect(result.current.notice).toBe("CID 2222222 can now see your sessions.")
  })

  it("clears old results when the controller refreshes, and an old load error on a server without sharing", async () => {
    let answer = (_init: RequestInit) => response(overview)
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => answer(init)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    answer = (init) => init.method ? response("refused", 409) : response(overview)
    await act(async () => { await result.current.decide("2222222", "declined") })
    expect(result.current.actionError).not.toBeNull()
    await act(async () => { await result.current.refresh() })
    expect(result.current.actionError).toBeNull()
    answer = () => response("down", 503)
    await act(async () => { await result.current.refresh() })
    expect(result.current.loadError).not.toBeNull()
    answer = () => response("not found", 404)
    await act(async () => { await result.current.refresh() })
    expect(result.current.loadError).toBeNull()
    expect(result.current.overview).toBeNull()
  })

  it("drops a change's result after an account switch", async () => {
    const change = deferred<Response>()
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? change.promise : response(overview)))
    const { result, rerender } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    let pending!: Promise<boolean>
    act(() => { pending = result.current.decide("2222222", "approved") })
    auth.value = { ...auth.value, accountKey: "user-b" }
    rerender()
    await act(async () => change.resolve(response("refused", 409)))
    expect(await pending).toBe(false)
    expect(result.current.actionError).toBeNull()
    expect(result.current.busyCid).toBeNull()
  })

  it.each([
    ["a new request", undefined, "pending", "Request sent to CID 1111111."],
    ["a request already waiting", "pending", "pending", "Request to CID 1111111 is already pending."],
    ["a controller who already shares", "approved", "approved", "CID 1111111 already shares their sessions with you."],
    ["asking again after a decline", "declined", "pending", "Request sent to CID 1111111."],
  ] as const)("confirms %s from an older server by what the reviewer saw", async (_case, before, answer, notice) => {
    const outgoing = before ? [{ cid: "1111111", status: before, requestedAt: at, decidedAt: before === "pending" ? null : at }] : []
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response({ status: answer }) : response({ ...overview, outgoing })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.request("1111111")).toBe(true) })
    expect(result.current.notice).toBe(notice)
  })

  it.each([
    // The owner declined the pending request the reviewer still saw, then the reviewer asked again.
    ["a request declined since the reviewer loaded", "pending", { status: "pending", created: true }, "Request sent to CID 1111111."],
    // Another tab already sent it.
    ["a request sent elsewhere since", undefined, { status: "pending", created: false }, "Request to CID 1111111 is already pending."],
    ["a request approved since", "pending", { status: "approved", created: false }, "CID 1111111 already shares their sessions with you."],
  ] as const)("confirms %s by what the server says it did", async (_case, before, answer, notice) => {
    const outgoing = before ? [{ cid: "1111111", status: before, requestedAt: at, decidedAt: null }] : []
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response(answer) : response({ ...overview, outgoing })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.request("1111111")).toBe(true) })
    expect(result.current.notice).toBe(notice)
  })

  it.each([
    ["approved", "You no longer have access to CID 1111111's sessions."],
    ["declined", "Removed CID 1111111."],
  ] as const)("confirms withdrawing a pending request the owner has since %s by what the server removed", async (removed, notice) => {
    const outgoing = [{ cid: "1111111", status: "pending", requestedAt: at, decidedAt: null }]
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response({ status: removed }) : response({ ...overview, outgoing })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.withdraw("1111111")).toBe(true) })
    expect(result.current.notice).toBe(notice)
  })

  it.each([
    ["pending", "Could not withdraw the request. Try again."],
    ["approved", "Could not remove the entry. Try again."],
  ] as const)("explains a failed withdrawal of a %s entry", async (status, message) => {
    const outgoing = [{ cid: "1111111", status, requestedAt: at, decidedAt: status === "pending" ? null : at }]
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => {
      // A failure without a message of its own gets the action's wording.
      if (init.method) throw new Error("")
      return response({ ...overview, outgoing })
    }))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.withdraw("1111111")).toBe(false) })
    expect(result.current.actionError).toBe(message)
    expect(result.current.notice).toBeNull()
  })

  it.each([
    ["pending", "Withdrew request to CID 1111111."],
    ["approved", "You no longer have access to CID 1111111's sessions."],
    ["declined", "Removed CID 1111111."],
    ["revoked", "Removed CID 1111111."],
  ] as const)("confirms withdrawing a %s entry in its own words", async (status, notice) => {
    const outgoing = [{ cid: "1111111", status, requestedAt: at, decidedAt: status === "pending" ? null : at }]
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response(undefined, 204) : response({ ...overview, outgoing })))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.withdraw("1111111")).toBe(true) })
    expect(result.current.notice).toBe(notice)
  })

  it("counts a withdrawn request that is already gone as done", async () => {
    vi.stubGlobal("fetch", vi.fn().mockImplementation(async (_url: string, init: RequestInit) => init.method ? response("gone", 404) : response(overview)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    await act(async () => { expect(await result.current.withdraw("1111111")).toBe(true) })
    expect(result.current.actionError).toBeNull()
    expect(result.current.notice).toBe("Removed CID 1111111.")
  })

  it("reports an expired sign-in", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response("unauthorized", 401)))
    const { result } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.loadError).toBe(SIGN_IN_EXPIRED))
  })

  it("drops another account's overview", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response(overview)))
    const { result, rerender } = renderHook(() => useRecordingAccess(true))
    await waitFor(() => expect(result.current.overview).not.toBeNull())
    auth.value = { ...auth.value, accountKey: null }
    rerender()
    expect(result.current.overview).toBeNull()
  })

  it("notices a new request without a click, but not in a hidden tab", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const hidden = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
    try {
      const fetch = vi.fn().mockImplementation(async () => response(fetch.mock.calls.length > 1 ? overview : { incoming: [], outgoing: [] }))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useRecordingAccess(true))
      await waitFor(() => expect(result.current.loaded).toBe(true))
      expect(result.current.overview?.incoming).toEqual([])
      hidden.mockReturnValue("hidden")
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(1)
      hidden.mockReturnValue("visible")
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      await waitFor(() => expect(result.current.overview?.incoming).toHaveLength(1))
      expect(fetch).toHaveBeenCalledTimes(2)
    } finally {
      hidden.mockRestore()
      vi.useRealTimers()
    }
  })

  it("polls without turning anything busy, and keeps what is shown when a poll fails", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const poll = deferred<Response>()
      vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(response(overview)).mockReturnValueOnce(poll.promise))
      const { result } = renderHook(() => useRecordingAccess(true))
      await waitFor(() => expect(result.current.loaded).toBe(true))
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(2)
      expect(result.current.loading).toBe(false)
      await act(async () => poll.resolve(response("down", 503)))
      expect(result.current.overview).toEqual(overview)
      expect(result.current.loadError).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })

  it("does not poll while a decision is being sent, and ignores a poll answered after sign-out", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const decision = deferred<Response>()
      const late = deferred<Response>()
      const fetch = vi.fn().mockResolvedValueOnce(response(overview)).mockReturnValueOnce(decision.promise).mockResolvedValueOnce(response(overview)).mockReturnValueOnce(late.promise)
      vi.stubGlobal("fetch", fetch)
      const { result, rerender } = renderHook(() => useRecordingAccess(true))
      await waitFor(() => expect(result.current.loaded).toBe(true))
      act(() => { void result.current.decide("2222222", "declined") })
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(2)
      await act(async () => decision.resolve(response(undefined, 204)))
      await waitFor(() => expect(result.current.busyCid).toBeNull())
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(4)
      auth.value = { ...auth.value, accountKey: null }
      rerender()
      await act(async () => late.resolve(response(overview)))
      expect(result.current.overview).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })

  it("uses only a token already held for a poll, and skips it quietly without one", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const fetch = vi.fn().mockImplementation(async () => response(overview))
      vi.stubGlobal("fetch", fetch)
      const getToken = vi.fn(async (options?: { background?: boolean }) => { if (options?.background) throw new SignInExpiredError(); return "test-token" })
      auth.value = { ...auth.value, getToken }
      const { result } = renderHook(() => useRecordingAccess(true))
      await waitFor(() => expect(result.current.loaded).toBe(true))
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      expect(getToken).toHaveBeenLastCalledWith({ background: true })
      expect(fetch).toHaveBeenCalledTimes(1)
      expect(result.current).toMatchObject({ overview, loadError: null, loading: false })
    } finally {
      vi.useRealTimers()
    }
  })

  it("starts a stuck load again as the load the controller is waiting for, and shows when that fails", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const fetch = vi.fn().mockReturnValueOnce(new Promise(() => {})).mockResolvedValue(response("down", 503))
      vi.stubGlobal("fetch", fetch)
      const { result } = renderHook(() => useRecordingAccess(true))
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCESS_REFRESH_MS) })
      expect(fetch).toHaveBeenCalledTimes(1)
      await act(async () => { await vi.advanceTimersByTimeAsync(2 * ACCESS_REFRESH_MS) })
      await waitFor(() => expect(result.current.loadError).not.toBeNull())
    } finally {
      vi.useRealTimers()
    }
  })
})
