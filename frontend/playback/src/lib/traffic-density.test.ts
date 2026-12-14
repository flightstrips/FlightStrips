import { describe, expect, it } from "vitest"
import { trafficDensity } from "./traffic-density"

describe("trafficDensity", () => {
  it("returns null for an empty range", () => {
    expect(trafficDensity([], 100, 100)).toBeNull()
  })

  it("counts the tracks overlapping each 60 s bin", () => {
    const d = trafficDensity(
      [
        { start: 0, end: 179 },
        { start: 60, end: 119 },
        { start: 240, end: 299 },
      ],
      0,
      300,
    )!
    expect(d.binSeconds).toBe(60)
    expect(d.bins).toEqual([1, 2, 1, 0, 1])
    expect(d.max).toBe(2)
  })

  it("finds the busiest window", () => {
    const spans = [
      { start: 0, end: 60 },
      ...Array.from({ length: 5 }, () => ({ start: 1800, end: 2400 })),
    ]
    const d = trafficDensity(spans, 0, 3600)!
    expect(d.peak).toEqual({ from: 1800, to: 2400, count: 5 })
  })

  it("has no peak without traffic and clamps spans outside the range", () => {
    expect(trafficDensity([], 0, 600)!.peak).toBeUndefined()
    const d = trafficDensity([{ start: -500, end: 30 }, { start: 590, end: 9000 }], 0, 600)!
    expect(d.bins[0]).toBe(1)
    expect(d.bins[d.bins.length - 1]).toBe(1)
  })

  it("never uses more than 400 bins", () => {
    expect(trafficDensity([{ start: 0, end: 100_000 }], 0, 100_000)!.bins.length).toBeLessThanOrEqual(400)
  })
})
