import { renderHook } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { useSessionFraming } from "./use-session-framing"

type Bounds = [[number, number], [number, number]]
const box = (east: number): Bounds => [[12, 55], [east, 56]]

function setup(initial: { open: unknown; bounds: Bounds | null; camera?: string | null }) {
  const frame = { applyMaxBounds: vi.fn(), fit: vi.fn(), restore: vi.fn() }
  const view = renderHook(({ open, bounds, camera }) => useSessionFraming(open, bounds, camera ?? null, frame), { initialProps: initial })
  return { frame, ...view }
}

describe("useSessionFraming", () => {
  it("fits a session when it opens, but not when a live recording grows", () => {
    const { frame, rerender } = setup({ open: 1, bounds: box(13) })
    expect(frame.fit).toHaveBeenCalledTimes(1)
    for (let east = 14; east < 20; east++) rerender({ open: 1, bounds: box(east) })
    // Max bounds follow the new traffic on every update; the view does not move.
    expect(frame.applyMaxBounds).toHaveBeenCalledTimes(7)
    expect(frame.fit).toHaveBeenCalledTimes(1)
    rerender({ open: 2, bounds: box(19) })
    expect(frame.fit).toHaveBeenCalledTimes(2)
  })

  it("restores the camera of a session opened again instead of fitting it", () => {
    const { frame, rerender } = setup({ open: 1, bounds: box(13), camera: "left here" })
    expect(frame.restore).toHaveBeenCalledWith("left here")
    rerender({ open: 1, bounds: box(14), camera: "left here" })
    expect(frame.restore).toHaveBeenCalledTimes(1)
    expect(frame.fit).not.toHaveBeenCalled()
  })

  it("fits once the first traffic arrives in a session opened empty", () => {
    const { frame, rerender } = setup({ open: 1, bounds: null })
    expect(frame.fit).not.toHaveBeenCalled()
    rerender({ open: 1, bounds: box(13) })
    rerender({ open: 1, bounds: box(14) })
    expect(frame.fit).toHaveBeenCalledTimes(1)
    expect(frame.fit).toHaveBeenCalledWith(box(13))
  })

  it("treats every new set of bounds as an open without an open key", () => {
    const first = box(13)
    const { frame, rerender } = setup({ open: first, bounds: first })
    const second = box(14)
    rerender({ open: second, bounds: second })
    expect(frame.fit).toHaveBeenCalledTimes(2)
  })
})
