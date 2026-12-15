import { describe, expect, it } from "vitest"
import { EMPTY_HOLD_FILTER, composeHoldVisibility, holdMatchIds, isHoldFilterActive, type VisibilityFn } from "@/lib/traffic-view"
import { buildHeldCollection, buildHoldOverlay } from "@/lib/hold-geo"
import { bandText, entryText, feetLabel, flLabel, layoutHold, patternText, scaleRange } from "@/lib/hold-layout"
import { hAircraft, hDef, levelGroupsFn } from "@/test/holds-mock"

const snaps = [
  {
    fix: "OLPIB",
    aircraft: [
      { trackId: "a", column: "holding" },
      { trackId: "b", column: "approaching" },
    ],
  },
  {
    fix: "LAM",
    aircraft: [
      { trackId: "c", column: "holding" },
      { trackId: "d", column: "leaving" },
    ],
  },
]

describe("hold filter", () => {
  it("is inactive by default and leaves the base predicate untouched", () => {
    expect(isHoldFilterActive(EMPTY_HOLD_FILTER)).toBe(false)
    const base: VisibilityFn = () => "show"
    expect(composeHoldVisibility(base, EMPTY_HOLD_FILTER, snaps, null, "hide")).toBe(base)
    expect(composeHoldVisibility(null, EMPTY_HOLD_FILTER, snaps, null, "hide")).toBeNull()
  })

  it("held traffic only keeps aircraft in the Hold column, of any fix", () => {
    expect([...holdMatchIds({ heldOnly: true, fixes: [] }, snaps)].sort()).toEqual(["a", "c"])
    const vis = composeHoldVisibility(null, { heldOnly: true, fixes: [] }, snaps, null, "hide")!
    expect(vis("a")).toBe("show")
    expect(vis("b")).toBe("hide")
    expect(vis("zzz")).toBe("hide")
  })

  it("per-fix filtering keeps every column of the chosen fixes; with held-only it narrows to the Hold column", () => {
    expect([...holdMatchIds({ heldOnly: false, fixes: ["OLPIB"] }, snaps)].sort()).toEqual(["a", "b"])
    expect([...holdMatchIds({ heldOnly: true, fixes: ["LAM"] }, snaps)]).toEqual(["c"])
    expect([...holdMatchIds({ heldOnly: false, fixes: ["OLPIB", "LAM"] }, snaps)].sort()).toEqual(["a", "b", "c", "d"])
  })

  it("dim mode dims instead of hiding; the selected aircraft keeps the base visibility; hide beats dim", () => {
    const f = { heldOnly: true, fixes: [] }
    const dim = composeHoldVisibility(null, f, snaps, "b", "dim")!
    expect(dim("b")).toBe("show")
    expect(dim("d")).toBe("dim")
    const base: VisibilityFn = (id) => (id === "a" ? "hide" : id === "c" ? "dim" : "show")
    const both = composeHoldVisibility(base, f, snaps, null, "dim")!
    expect(both("a")).toBe("hide")
    expect(both("c")).toBe("dim")
    expect(both("b")).toBe("dim")
  })
})

describe("hold layout and geo", () => {
  it("scaleRange: default with no data, otherwise a one-level margin around band and aircraft", () => {
    expect(scaleRange([], [])).toEqual({ bottom: 50, top: 150 })
    expect(scaleRange([hDef("X", 3500, 14000)], [])).toEqual({ bottom: 20, top: 150 })
    // A definition without a level band does not move the scale.
    expect(scaleRange([{ id: "X", fix: "X", turn: "L", inboundCourse: 93, legMin: 1.5 }], [])).toEqual({ bottom: 50, top: 150 })
    expect(bandText({ minAlt: undefined })).toBeUndefined()
    expect(bandText({ minAlt: 3500 })).toBe("3500+")
    expect(patternText({ inboundCourse: 93, turn: "L", legMin: 1.5 })).toBe("093° L 1.5 min")
    expect(patternText({ inboundCourse: 309, turn: "R" })).toBe("309° R")
    expect(scaleRange([hDef("X", 3500)], [hAircraft("A", { altitude: 6000, clearedLevel: 20000 })])).toEqual({ bottom: 20, top: 210 })
  })

  it("entryText: cleared level, APP and arrows", () => {
    expect(entryText(hAircraft("A", { altitude: 11000, clearedLevel: 8000, vertical: "descend", eat: "1927" }))).toEqual({
      callsign: "A",
      level: "080",
      arrow: "↓",
      eat: "1927",
    })
    expect(entryText(hAircraft("A", { approachCleared: true })).level).toBe("APP")
    expect(entryText(hAircraft("A", { altitude: 9000 })).level).toBe("090")
  })

  it("levels below the transition altitude read like own levels (A40)", () => {
    const ta = { transitionAltitude: 5000 }
    expect(entryText(hAircraft("A", { altitude: 6000, clearedLevel: 4000 }), ta).level).toBe("A40")
    expect(feetLabel(4000, ta)).toBe("A40")
    expect(feetLabel(8000, ta)).toBe("080")
    expect(flLabel(40, ta)).toBe("A40")
    expect(flLabel(50, ta)).toBe("050")
    expect(flLabel(40)).toBe("040")
  })

  it("layoutHold keeps stacked entries on distinct pixel rows", () => {
    const l = layoutHold([], [hAircraft("A", { altitude: 9000 }), hAircraft("B", { altitude: 9000 })], levelGroupsFn)
    expect(l.columns.holding.map((e) => e.stack)).toEqual([0, 1])
    expect(l.rowHeight.get(90)).toBe(36)
  })

  it("buildHoldOverlay: racetrack lines and one label per fix; empty without holds", () => {
    const d = {
      ...hDef("OLPIB", 3000, 9000),
      lat: 55,
      lon: 12,
      diagram: [
        [
          [12, 55],
          [12.1, 55.1],
        ] as [number, number][],
      ],
    }
    const o = buildHoldOverlay([d, { ...d, id: "OLPIB:9000", minAlt: 9000 }])
    expect(o.lines.features).toHaveLength(2)
    expect(o.fixes.features).toHaveLength(1)
    expect(o.fixes.features[0].properties.name).toBe("OLPIB")
    expect(buildHoldOverlay(undefined).lines.features).toHaveLength(0)
  })

  it("buildHeldCollection: only held, visible aircraft", () => {
    const st = (id: string) => ({ trackId: id, callsign: id, lat: 1, lon: 2, altitude: 0, speed: 0, heading: 0, trail: [] })
    const c = buildHeldCollection([st("a"), st("b"), st("c")], new Set(["a", "b"]), (id) => (id === "b" ? "hide" : "show"))
    expect(c.features.map((f) => f.properties.id)).toEqual(["a"])
    expect(buildHeldCollection([st("a")], undefined, null).features).toHaveLength(0)
  })
})
