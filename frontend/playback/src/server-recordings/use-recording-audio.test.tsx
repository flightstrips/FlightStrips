import { act, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { Session } from "@/core/types"
import { makeSession } from "@/test/fixtures"
import { UnreadableChunkError } from "@/audio/types"
import { SignInExpiredError } from "./errors"
import { AUDIO_POLL_MS, AUDIO_SETTLE_READS, AUDIO_TIMEOUT_MS, AUDIO_TRIES, useRecordingAudio } from "./use-recording-audio"

const { auth, toast } = vi.hoisted(() => ({
  auth: { accountKey: "user-a" as string | null, apiUrl: "https://backend.example", getToken: vi.fn(async (_options?: { background?: boolean }) => "test-token") },
  toast: { warning: vi.fn(), dismiss: vi.fn() },
}))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth }))
vi.mock("sonner", () => ({ toast }))

const startedAt = Date.UTC(2026, 11, 14, 18)
const clip = (at: number) => ({ id: `received-${startedAt + at}`, stream: "received", startedAt: startedAt + at, durationMs: 1000 })
type Recording = NonNullable<Session["serverRecording"]>
const opened = (recording: Partial<Recording> = {}): Session => ({
  ...makeSession({ id: "server:user-a:a", startTime: 64_800, endTime: 65_000 }), recorderCallsigns: ["EKCH_A_APP"],
  serverRecording: { id: "a", accountKey: "user-a", startedAt, source: "plugin", ...recording },
})
let clips: unknown[]
let status: number
let fetch = vi.spyOn(globalThis, "fetch")
const tick = (ms = 0) => act(async () => { await vi.advanceTimersByTimeAsync(ms) })
const mount = (session: Session | null, open = 1) =>
  renderHook((p: { session: Session | null; open: number }) => useRecordingAudio(p.session, p.open), { initialProps: { session, open } })

beforeEach(() => {
  vi.useFakeTimers()
  auth.accountKey = "user-a"
  clips = [clip(1000)]
  status = 200
  toast.warning.mockClear()
  auth.getToken.mockReset().mockResolvedValue("test-token")
  fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => status !== 200 ? new Response(null, { status })
    : String(url).endsWith("/audio") ? new Response(JSON.stringify({ version: 1, clips, transmissions: [] })) : new Response("sound"))
})
afterEach(() => {
  fetch.mockRestore()
  vi.useRealTimers()
})

describe("radio audio of the open server recording", () => {
  it("is listed once for a finished session, and its clips are read with the sign-in", async () => {
    const { result } = mount(opened())
    expect(result.current).toBeNull()
    await tick()
    expect(result.current).toMatchObject({ mapping: { anchorSeconds: 64_800, anchorCaptureMs: 0 }, timeline: { chunks: [{ stream: "rx", startMs: 1000 }] } })
    await tick(AUDIO_POLL_MS * 5)
    expect(fetch).toHaveBeenCalledTimes(1)
    const sound = await result.current!.timeline.readMedia!(`received-${startedAt + 1000}`, new AbortController().signal)
    expect(new TextDecoder().decode(sound)).toBe("sound")
    expect(fetch).toHaveBeenLastCalledWith(`https://backend.example/api/recordings/a/audio/received-${startedAt + 1000}`,
      expect.objectContaining({ cache: "no-store", headers: expect.objectContaining({ Authorization: "Bearer test-token" }) }))
    // Asking Auth0 for a new token could sign the controller out and close the session.
    expect(auth.getToken.mock.calls).toEqual([[{ background: true }], [{ background: true }]])
  })

  it("leaves renewing an expired sign-in to the controller", async () => {
    const { result } = mount(opened())
    await tick()
    const { readMedia } = result.current!.timeline
    const signal = new AbortController().signal
    let expired = true
    auth.getToken.mockImplementation(async (options) => {
      if (options?.background && expired) throw new SignInExpiredError()
      expired = false
      return "new-token"
    })
    await expect(readMedia!("received-1", signal)).rejects.toThrow()
    await expect(readMedia!("received-1", signal)).rejects.toThrow() // tried again, but asked for once
    expect(expired).toBe(true)
    const [, { action }] = toast.warning.mock.calls[0] as [string, { action: { onClick: () => void } }]
    action.onClick()
    await tick()
    await expect(readMedia!("received-1", signal)).resolves.toBeInstanceOf(ArrayBuffer)
    expect(toast.warning).toHaveBeenCalledTimes(1)
  })

  it("asks for it once a followed session has ended, not while its own updates renew it", async () => {
    const { result, rerender } = mount(opened({ live: true }))
    await tick()
    const { readMedia } = result.current!.timeline
    const signal = new AbortController().signal
    const expire = () => auth.getToken.mockRejectedValue(new SignInExpiredError())
    expire()
    await expect(readMedia!("received-1", signal)).rejects.toThrow()
    expect(toast.warning).not.toHaveBeenCalled()
    auth.getToken.mockResolvedValue("test-token")
    rerender({ session: opened(), open: 1 })
    await tick()
    expect(result.current!.timeline.readMedia).toBe(readMedia) // the same list
    expire()
    await expect(readMedia!("received-1", signal)).rejects.toThrow()
    expect(toast.warning).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("sign-in"), expect.anything())
  })

  it("asks again when renewing failed, also for a list that was never read", async () => {
    auth.getToken.mockRejectedValue(new SignInExpiredError())
    const { result } = mount(opened())
    await tick(AUDIO_POLL_MS * 5)
    const renew = () => (toast.warning.mock.calls.at(-1) as [string, { action: { onClick: () => void } }])[1].action.onClick()
    expect(toast.warning).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("sign-in"), expect.anything())
    auth.getToken.mockRejectedValue(new TypeError("Failed to fetch"))
    renew()
    await tick()
    expect(toast.warning).toHaveBeenCalledTimes(2)
    auth.getToken.mockResolvedValue("test-token")
    renew()
    await tick()
    expect(result.current!.timeline.chunks).toHaveLength(1)
  })

  it("gives up on a request that never ends, and tries again", async () => {
    const never = (_url: unknown, init?: RequestInit) => new Promise<Response>((_, reject) => init!.signal!.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))))
    fetch.mockImplementationOnce(never)
    const { result } = mount(opened({ live: true }))
    await tick(AUDIO_TIMEOUT_MS + AUDIO_POLL_MS)
    expect(result.current!.timeline.chunks).toHaveLength(1)
    fetch.mockImplementationOnce(never)
    const sound = expect(result.current!.timeline.readMedia!("received-1", new AbortController().signal)).rejects.toThrow()
    await tick(AUDIO_TIMEOUT_MS)
    await sound
  })

  it("does not read a clip again that is gone", async () => {
    const { result } = mount(opened())
    await tick()
    const { readMedia } = result.current!.timeline
    status = 404
    await expect(readMedia!("received-1", new AbortController().signal)).rejects.toBeInstanceOf(UnreadableChunkError)
    status = 503
    await expect(readMedia!("received-1", new AbortController().signal)).rejects.not.toBeInstanceOf(UnreadableChunkError)
  })

  it("is gone once the controller signs out or another account signs in", async () => {
    for (const account of [null, "user-b"]) {
      auth.accountKey = "user-a"
      const session = opened()
      const { result, rerender } = mount(session)
      await tick()
      expect(result.current).not.toBeNull()
      auth.accountKey = account
      rerender({ session, open: 1 })
      expect(result.current).toBeNull()
    }
  })

  it("is never asked for when it is another controller's session, an uploaded log or a local one", async () => {
    for (const session of [opened({ ownerCid: "7654321" }), opened({ source: "upload" }), opened({ accountKey: "user-b" }), makeSession({ id: "local" }), null]) {
      const { result } = mount(session)
      await tick(AUDIO_POLL_MS)
      expect(result.current).toBeNull()
    }
    expect(fetch).not.toHaveBeenCalled()
  })

  it("is absent without a word when the session has none or the server does not know audio", async () => {
    clips = []
    const without = mount(opened())
    await tick()
    status = 404
    const older = mount(opened({ live: true }))
    await tick(AUDIO_POLL_MS * 5)
    expect([without.result.current, older.result.current]).toEqual([null, null])
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(toast.warning).not.toHaveBeenCalled()
  })

  it("grows while the session is being recorded, and for a while after it ended", async () => {
    const { result, rerender } = mount(opened({ live: true }))
    await tick()
    const first = result.current!
    await tick(AUDIO_POLL_MS)
    expect(result.current).toBe(first) // nothing new: nothing that plays it runs again
    clips = [clip(1000), clip(9000)]
    rerender({ session: opened({ live: true }), open: 1 }) // the radar grew too
    await tick(AUDIO_POLL_MS)
    expect(result.current!.timeline.chunks).toHaveLength(2)
    expect(result.current!.timeline.sessionId).toBe(first.timeline.sessionId)

    rerender({ session: opened(), open: 1 })
    expect(result.current!.timeline.chunks).toHaveLength(2)
    clips = [...clips, clip(15_000)]
    fetch.mockClear()
    await tick(AUDIO_POLL_MS * (AUDIO_SETTLE_READS + 5))
    expect(result.current!.timeline.chunks).toHaveLength(3)
    expect(fetch).toHaveBeenCalledTimes(AUDIO_SETTLE_READS)
  })

  it("does not poll in a hidden tab", async () => {
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden")
    try {
      mount(opened({ live: true }))
      await tick(AUDIO_POLL_MS * 5)
      expect(fetch).toHaveBeenCalledTimes(1)
      visibility.mockReturnValue("visible")
      await tick(AUDIO_POLL_MS)
      expect(fetch).toHaveBeenCalledTimes(2)
    } finally {
      visibility.mockRestore()
    }
  })

  it("tries again after a failure, and says so once when it keeps failing", async () => {
    status = 500
    const { result } = mount(opened())
    await tick()
    status = 200
    await tick(AUDIO_POLL_MS)
    expect(result.current!.timeline.chunks).toHaveLength(1)
    expect(toast.warning).not.toHaveBeenCalled()

    status = 500
    fetch.mockClear()
    mount(opened(), 2)
    await tick(AUDIO_POLL_MS * 10)
    expect(fetch).toHaveBeenCalledTimes(AUDIO_TRIES)
    expect(toast.warning).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("Open the session again"), expect.anything())

    // A live session goes on trying, and gets its audio without being opened again.
    toast.warning.mockClear()
    const live = mount(opened({ live: true }), 3)
    await tick(AUDIO_POLL_MS * 5)
    expect(toast.warning).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("Trying again"), expect.anything())
    status = 200
    await tick(AUDIO_POLL_MS)
    expect(live.result.current!.timeline.chunks).toHaveLength(1)
  })

  it("goes with its session, and an answer for an earlier one is ignored", async () => {
    const { result, rerender } = mount(opened())
    await tick()
    let answer = (_: Response) => {}
    fetch.mockImplementationOnce(() => new Promise((resolve) => { answer = resolve }))
    rerender({ session: opened({ id: "b" }), open: 2 })
    expect(result.current).toBeNull()
    await tick()
    rerender({ session: null, open: 2 })
    answer(new Response(JSON.stringify({ version: 1, clips, transmissions: [] })))
    await tick()
    expect(result.current).toBeNull()
    // The same session opened again starts over.
    rerender({ session: opened(), open: 3 })
    await tick()
    expect(result.current!.timeline.sessionId).toBe("user-a:a:3")
  })
})
