import { act, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { Session } from "@/lib/core-types"
import { useLiveThrottle } from "./use-live-throttle"

const session = (id: string, end: number, live = true, open = 1) =>
  ({ id, endTime: end, serverRecording: live ? { id, accountKey: "a", live: true, open } : { id, accountKey: "a" } }) as unknown as Session

describe("useLiveThrottle", () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it("passes a growing live session on at most once per interval, and the end at once", () => {
    const first = session("s", 10)
    const { result, rerender } = renderHook(({ value }) => useLiveThrottle(value, 60_000), { initialProps: { value: first as Session | null } })
    expect(result.current).toBe(first)
    let latest = first
    for (let update = 1; update <= 11; update++) {
      latest = session("s", 10 + update * 5)
      rerender({ value: latest })
      act(() => vi.advanceTimersByTime(5000))
    }
    // 55 s after opening: still the first.
    expect(result.current).toBe(first)
    act(() => vi.advanceTimersByTime(5000))
    expect(result.current).toBe(latest)
    const ended = session("s", 80, false)
    rerender({ value: ended })
    expect(result.current).toBe(ended)
  })

  it("never holds back another session", () => {
    const { result, rerender } = renderHook(({ value }) => useLiveThrottle(value, 60_000), { initialProps: { value: session("a", 10) as Session | null } })
    const other = session("b", 10)
    rerender({ value: other })
    expect(result.current).toBe(other)
    rerender({ value: null })
    expect(result.current).toBeNull()
  })

  it("passes the same recording opened again straight through", () => {
    const first = session("s", 10, true, 1)
    const { result, rerender } = renderHook(({ value }) => useLiveThrottle(value, 60_000), { initialProps: { value: first as Session | null } })
    rerender({ value: session("s", 15, true, 1) })
    expect(result.current).toBe(first)
    // Closed and opened again: the new open is shown at once, not the earlier open's held snapshot.
    const reopened = session("s", 40, true, 2)
    rerender({ value: reopened })
    expect(result.current).toBe(reopened)
    act(() => vi.advanceTimersByTime(1000))
    expect(result.current).toBe(reopened)
  })
})
