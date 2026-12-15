import { describe, expect, it } from "vitest"
import { activeVolumeKey, buildAirspaceOutline, volumesForKey } from "./airspace-geo"
import type { ScopedAirspaceVolume } from "@/separation/airspace"
import type { AirspaceBoundary } from "@/sector/types"

const square = (w: number, s: number, e: number, n: number): AirspaceBoundary => ({
  kind: "polygon",
  vertices: [[w, s], [e, s], [e, n], [w, n]],
})
const vol = (boundary: AirspaceBoundary, extra: Partial<ScopedAirspaceVolume> = {}): ScopedAirspaceVolume => ({
  floorFt: 0,
  ceilingFt: 10000,
  owners: ["A"],
  boundary,
  ...extra,
})

/** Total outline length in (unscaled) degrees, and whether every line is closed. */
function measure(volumes: { boundary: AirspaceBoundary }[]) {
  const { features } = buildAirspaceOutline(volumes)
  let length = 0
  for (const f of features) {
    const c = f.geometry.coordinates
    for (let i = 1; i < c.length; i++) length += Math.hypot(c[i][0] - c[i - 1][0], c[i][1] - c[i - 1][1])
  }
  const closed = features.every((f) => {
    const c = f.geometry.coordinates
    return Math.abs(c[0][0] - c[c.length - 1][0]) < 1e-9 && Math.abs(c[0][1] - c[c.length - 1][1]) < 1e-9
  })
  return { lines: features.length, length, closed }
}

describe("buildAirspaceOutline", () => {
  it("returns nothing without volumes", () => {
    expect(buildAirspaceOutline([]).features).toEqual([])
  })

  it("outlines a single polygon as one closed line", () => {
    const m = measure([vol(square(10, 55, 11, 56))])
    expect(m).toMatchObject({ lines: 1, closed: true })
    expect(m.length).toBeCloseTo(4, 6)
  })

  it("merges stacked volumes with the same lateral boundary", () => {
    const m = measure([vol(square(10, 55, 11, 56)), vol(square(10, 55, 11, 56), { floorFt: 10000, ceilingFt: 24500 })])
    expect(m).toMatchObject({ lines: 1, closed: true })
    expect(m.length).toBeCloseTo(4, 6)
  })

  it("drops the shared border between adjacent volumes", () => {
    const m = measure([vol(square(10, 55, 11, 56)), vol(square(11, 55, 12, 56))])
    expect(m).toMatchObject({ lines: 1, closed: true })
    expect(m.length).toBeCloseTo(6, 6)
  })

  it("drops the part of a border inside another volume when they partly overlap", () => {
    // Two 2x2 squares overlapping in a 1x1 corner: union perimeter 12.
    const m = measure([vol(square(0, 50, 2, 52)), vol(square(1, 51, 3, 53))])
    expect(m.closed).toBe(true)
    expect(m.length).toBeCloseTo(12, 6)
  })

  it("splits a long edge where a smaller adjacent volume touches it", () => {
    // A 1x2 strip beside the middle of a 2x4 rectangle: union perimeter 14.
    const m = measure([vol(square(0, 50, 2, 54)), vol(square(2, 51, 3, 53))])
    expect(m).toMatchObject({ lines: 1, closed: true })
    expect(m.length).toBeCloseTo(14, 6)
  })

  it("keeps a hole-free volume nested inside another out of the outline", () => {
    const m = measure([vol(square(0, 50, 4, 54)), vol(square(1, 51, 2, 52))])
    expect(m).toMatchObject({ lines: 1 })
    expect(m.length).toBeCloseTo(16, 6)
  })

  it("draws circles as closed rings", () => {
    const m = measure([vol({ kind: "circle", lat: 55.6, lon: 12.6, radiusNm: 10 })])
    expect(m).toMatchObject({ lines: 1, closed: true })
  })

  it("draws separate areas as separate lines", () => {
    expect(measure([vol(square(0, 50, 1, 51)), vol(square(5, 50, 6, 51))]).lines).toBe(2)
  })
})

describe("activeVolumeKey", () => {
  const volumes = [vol(square(0, 50, 1, 51)), vol(square(1, 50, 2, 51), { blocked: [{ from: 100, to: 200 }] })]

  it("leaves out volumes handed to a staffed higher-priority owner", () => {
    expect(activeVolumeKey(volumes, 50)).toBe("0,1")
    expect(activeVolumeKey(volumes, 100)).toBe("0")
    expect(activeVolumeKey(volumes, 200)).toBe("0,1")
    expect(volumesForKey(volumes, "0")).toEqual([volumes[0]])
  })

  it("is empty without volumes", () => {
    expect(activeVolumeKey(undefined, 0)).toBe("")
    expect(volumesForKey(volumes, "")).toEqual([])
  })
})
