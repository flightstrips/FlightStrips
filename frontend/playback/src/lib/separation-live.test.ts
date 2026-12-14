import { describe, expect, it } from "vitest"
import type { AircraftState, AircraftTrack } from "@/lib/core-types"
import { buildSeparationOverlay, buildSeparationRings, pairLabel } from "@/lib/separation-geo"
import { SeparationLiveStore, computeLiveSeparation, type LiveContext } from "@/lib/separation-live"
import { eventSeekTime, eventRuleLabel, filterEvents, levelBandOf, sortEvents } from "@/lib/separation-format"
import { isSelectionModifier, toggleInSelection } from "@/lib/separation-selection"
import { createAerodromeFilter } from "@/separation/aerodrome"
import type { FinalResolver } from "@/separation/finals"
import { DEFAULT_MARGINS } from "@/separation/rules"
import type { SepEvent } from "@/separation/types"

const LAT0 = 55
const LON0 = 10
const at = (north: number, east: number) => ({ lat: LAT0 + north / 60, lon: LON0 + east / (60 * Math.cos((LAT0 * Math.PI) / 180)) })

function st(id: string, north: number, east: number, level: number, over: Partial<AircraftState> = {}): AircraftState {
  return { trackId: id, callsign: id, ...at(north, east), altitude: level, pressureAltitude: level, speed: 250, heading: 90, trail: [], ...over }
}

const tracks = new Map<string, AircraftTrack>()
const trackOf = (id: string) => {
  let t = tracks.get(id)
  if (!t) tracks.set(id, (t = { id, callsign: id, points: [] }))
  return t
}

function ctx(over: Partial<LiveContext> = {}): LiveContext {
  return {
    time: () => 1000,
    tracks,
    isAirborne: () => true,
    excluded: () => false,
    auto: true,
    margins: DEFAULT_MARGINS,
    visibility: null,
    selectedId: null,
    manualIds: [],
    ...over,
  }
}

describe("automatic live evaluation", () => {
  const states = [st("A", 0, 0, 10000), st("B", 2, 0, 10200), st("C", 3.5, 0, 10200), st("D", 40, 0, 10000)]
  for (const s of states) trackOf(s.trackId)

  it("scopes automatic pairs and still evaluates manual pairs outside the airspace", () => {
    const live = computeLiveSeparation(states, ctx({ inAirspace: (a) => a.trackId === "A", manualIds: ["B", "C"] }))
    expect(live.infringements).toBe(1)
    expect(live.pairs.map((p) => [p.key, p.source])).toEqual([["B|C", "manual"], ["A|B", "auto"], ["A|C", "auto"]])
    expect(live.manual[0].result?.status).toBe("infringement")
  })

  it("finds infringing and close pairs and ignores far/ok pairs", () => {
    const live = computeLiveSeparation(states, ctx())
    // A-B 2 NM / 200 ft infringes (3 NM / 1000 ft); A-C 3.5 NM is within the 1 NM margin -> close; B-C 1.5 NM infringes.
    const byKey = Object.fromEntries(live.pairs.map((p) => [p.key, p.result.status]))
    expect(byKey).toEqual({ "A|B": "infringement", "A|C": "close", "B|C": "infringement" })
    expect(live.infringements).toBe(2)
    expect(live.close).toBe(1)
    expect([...live.infringingIds].sort()).toEqual(["A", "B", "C"])
  })

  it("feeds map data: one line + one midpoint label per pair, coloured by status", () => {
    const live = computeLiveSeparation(states, ctx())
    const o = buildSeparationOverlay(live)
    expect(o.lines.features).toHaveLength(3)
    const ab = o.labels.features.find((f) => f.properties.key === "A|B")!
    expect(ab.properties).toMatchObject({ status: "infringement", label: "2.0 NM / 200 ft" })
    const [lon, lat] = ab.geometry.coordinates
    expect(lat).toBeCloseTo(LAT0 + 1 / 60, 5)
    expect(lon).toBeCloseTo(at(0, 0).lon, 5)
    const rings = buildSeparationRings(live, ["D"], new Map(states.map((s) => [s.trackId, [s.lon, s.lat] as [number, number]])))
    expect(rings.features.filter((f) => f.properties.kind === "infringement").map((f) => f.properties.id).sort()).toEqual(["A", "B", "C"])
    expect(rings.features.filter((f) => f.properties.kind === "set").map((f) => f.properties.id)).toEqual(["D"])
  })

  it("label format", () => {
    expect(pairLabel(3.24, 640)).toBe("3.2 NM / 600 ft")
  })

  it("does nothing when automatic mode is off", () => {
    const live = computeLiveSeparation(states, ctx({ auto: false }))
    expect(live.pairs).toHaveLength(0)
    expect(live.infringements).toBe(0)
  })

  it("only evaluates visible and dimmed aircraft (hidden ones neither draw nor count), the selected one always", () => {
    const vis = (id: string) => (id === "B" ? "hide" : id === "C" ? "dim" : "show")
    expect(computeLiveSeparation(states, ctx({ visibility: vis })).pairs.map((p) => p.key).sort()).toEqual(["A|C"])
    expect(computeLiveSeparation(states, ctx({ visibility: vis, selectedId: "B" })).pairs).toHaveLength(3)
  })

  it("ignores non-airborne aircraft and aerodrome traffic", () => {
    const grounded = computeLiveSeparation(states, ctx({ isAirborne: (t) => t.id !== "A" }))
    expect(grounded.pairs.map((p) => p.key)).toEqual(["B|C"])
    const ref = [{ icao: "EKXX", lat: LAT0, lon: LON0, elevation: 0 }]
    const settingsEx = { enabled: true, aglFt: 20000, radiusNm: 8 }
    // One aerodrome aircraft still conflicts with en-route traffic; only a pair of two aerodrome aircraft is ignored.
    const one = computeLiveSeparation(states, ctx({ excluded: createAerodromeFilter({ A: ref }, settingsEx) }))
    expect(one.pairs.map((p) => p.key)).toEqual(["A|B", "A|C", "B|C"])
    const both = computeLiveSeparation(states, ctx({ excluded: createAerodromeFilter({ A: ref, B: ref }, settingsEx) }))
    expect(both.pairs.map((p) => p.key)).toEqual(["A|C", "B|C"])
  })

  it("skips pairs with the same callsign (duplicate connection)", () => {
    const dup = [st("A", 0, 0, 10000), st("A2", 1, 0, 10000, { callsign: "A" })]
    for (const x of dup) trackOf(x.trackId)
    expect(computeLiveSeparation(dup, ctx()).pairs).toHaveLength(0)
  })
})

describe("manual selection", () => {
  const s = [st("A", 0, 0, 10000, { heading: 90, speed: 300 }), st("B", 10, 0, 10000, { heading: 180, speed: 300 }), st("C", 60, 0, 30000)]
  for (const x of s) trackOf(x.trackId)

  it("evaluates every pair of the set with CPA within five minutes, regardless of automatic mode", () => {
    const live = computeLiveSeparation(s, ctx({ auto: false, manualIds: ["A", "B", "C"] }))
    expect(live.members.map((m) => m.id)).toEqual(["A", "B", "C"])
    expect(live.manual.map((p) => p.key)).toEqual(["A|B", "A|C", "B|C"])
    const ab = live.manual[0]
    expect(ab.result).toMatchObject({ status: "ok", requiredHorizontalNm: 3 })
    expect(ab.cpa!.inSeconds).toBeGreaterThan(0)
    expect(ab.cpa!.inSeconds).toBeLessThanOrEqual(300)
    expect(live.pairs).toHaveLength(3) // every manual pair is drawn
  })

  it("members missing from the traffic are skipped; unairborne pairs have no result", () => {
    const live = computeLiveSeparation(s, ctx({ manualIds: ["A", "B", "GONE"], isAirborne: (t) => t.id !== "B" }))
    expect(live.members.map((m) => m.id)).toEqual(["A", "B"])
    expect(live.manual[0].result).toBeNull()
  })

  it("a manual pair is not drawn twice when it is also an automatic pair", () => {
    const close = [st("A", 0, 0, 10000), st("B", 2, 0, 10200)]
    const live = computeLiveSeparation(close, ctx({ manualIds: ["A", "B"] }))
    expect(live.pairs).toHaveLength(1)
    expect(live.pairs[0].source).toBe("manual")
    expect(live.infringements).toBe(1)
  })
})

describe("store", () => {
  it("recomputes on update/configure and notifies subscribers", () => {
    const store = new SeparationLiveStore()
    const seen: number[] = []
    store.subscribe((d) => seen.push(d.pairs.length))
    const a = [st("A", 0, 0, 10000), st("B", 2, 0, 10000)]
    store.configure(ctx(), a)
    store.update([a[0]])
    store.configure(null)
    expect(seen).toEqual([1, 0, 0])
    expect(store.data.pairs).toHaveLength(0)
  })
})

describe("selection helpers", () => {
  it("toggles ids; the first modifier-click pairs with the selected aircraft", () => {
    expect(toggleInSelection([], "B", "A")).toEqual(["A", "B"])
    expect(toggleInSelection([], "A", "A")).toEqual(["A"])
    expect(toggleInSelection([], "B", null)).toEqual(["B"])
    expect(toggleInSelection(["A", "B"], "B", "A")).toEqual(["A"])
    expect(toggleInSelection(["A", "B"], "C", "X")).toEqual(["A", "B", "C"])
  })
  it("modifiers", () => {
    expect(isSelectionModifier({ ctrlKey: true, metaKey: false, shiftKey: false })).toBe(true)
    expect(isSelectionModifier({ ctrlKey: false, metaKey: true, shiftKey: false })).toBe(true)
    expect(isSelectionModifier({ ctrlKey: false, metaKey: false, shiftKey: true })).toBe(true)
    expect(isSelectionModifier({ ctrlKey: false, metaKey: false, shiftKey: false })).toBe(false)
  })
})

export function ev(over: Partial<SepEvent> = {}): SepEvent {
  return {
    id: "a|b|0",
    a: "a",
    b: "b",
    callsignA: "AAA1",
    callsignB: "BBB2",
    start: 100,
    end: 130,
    closestAt: 110,
    minDistanceNm: 2,
    verticalFtAtClosest: 300,
    requiredHorizontalNm: 3,
    requiredVerticalFt: 1000,
    horizontalRule: "horizontal-3nm",
    verticalRule: "vertical-1000",
    levelAtClosest: 100,
    assumed: false,
    ...over,
  }
}

describe("event formatting", () => {
  it("compact rule labels", () => {
    expect(eventRuleLabel(ev())).toBe("3 NM / 1000 ft")
    expect(eventRuleLabel(ev({ horizontalRule: "horizontal-5nm", requiredHorizontalNm: 5, verticalRule: "vertical-2000-non-rvsm", requiredVerticalFt: 2000 }))).toBe("5 NM / 2000 ft RVSM")
    expect(
      eventRuleLabel(ev({ horizontalRule: "wake", requiredHorizontalNm: 5, wake: { leaderCat: "H", followerCat: "M" }, verticalRule: "vertical-2000-above-fl410", requiredVerticalFt: 2000 })),
    ).toBe("Wake H→M 5 NM / 2000 ft >FL410")
  })
  it("level bands: <=FL195, FL195-FL290, RVSM, >FL410", () => {
    expect([100, 195, 196, 289, 290, 410, 411].map(levelBandOf)).toEqual(["low", "low", "mid", "mid", "rvsm", "rvsm", "high"])
    const list = [ev({ id: "1", levelAtClosest: 100 }), ev({ id: "2", levelAtClosest: 350 }), ev({ id: "3", levelAtClosest: 450 })]
    expect(filterEvents(list, "rvsm").map((e) => e.id)).toEqual(["2"])
    expect(filterEvents(list, "all")).toHaveLength(3)
  })
  it("sorts by time, duration and minimum distance", () => {
    const list = [
      ev({ id: "x", start: 300, end: 310, minDistanceNm: 1 }),
      ev({ id: "y", start: 100, end: 400, minDistanceNm: 2.5 }),
      ev({ id: "z", start: 200, end: 230, minDistanceNm: 0.5 }),
    ]
    expect(sortEvents(list, "time").map((e) => e.id)).toEqual(["y", "z", "x"])
    expect(sortEvents(list, "duration").map((e) => e.id)).toEqual(["y", "z", "x"])
    expect(sortEvents(list, "distance").map((e) => e.id)).toEqual(["z", "x", "y"])
  })
  it("seeks 30 s before the closest approach, never before the session start", () => {
    expect(eventSeekTime({ closestAt: 500 }, 0)).toBe(470)
    expect(eventSeekTime({ closestAt: 10 }, 0)).toBe(0)
  })
})

describe("reduced separation on final (live)", () => {
  const finalOf: FinalResolver = (a) => (a.altitude < 4000 ? { airport: "EKXX", runway: "22L", minimumNm: 2.5 } : undefined)
  const pair = (gap: number) => [st("FA", 0, 0, 2500, { heading: 222 }), st("FB", gap, 0, 2500, { heading: 222 })]
  for (const s of pair(2)) trackOf(s.trackId)

  it("uses the reduced minimum in automatic and manual pairs and labels the rule", () => {
    const live = computeLiveSeparation(pair(2.6), ctx({ final: finalOf, manualIds: ["FA", "FB"] }))
    const p = live.pairs.find((x) => x.key === "FA|FB")!
    expect(p.result).toMatchObject({ requiredHorizontalNm: 2.5, horizontalRule: "final-reduced", finalRunway: "22L", status: "close" })
    expect(live.manual[0].result).toMatchObject({ horizontalRule: "final-reduced" })
    expect(live.infringements).toBe(0)
    const tight = computeLiveSeparation(pair(2.4), ctx({ final: finalOf }))
    expect(tight.infringements).toBe(1)
    expect(tight.pairs[0].result).toMatchObject({ horizontalRule: "final-reduced", finalAirport: "EKXX" })
    expect(eventRuleLabel({ ...({} as SepEvent), horizontalRule: "final-reduced", requiredHorizontalNm: 2.5, finalRunway: "22L", verticalRule: "vertical-1000", requiredVerticalFt: 1000 })).toBe("2.5 NM final 22L / 1000 ft")
  })

  it("without a resolver (no sector / rule off) the base minimum applies", () => {
    const live = computeLiveSeparation(pair(2.6), ctx())
    expect(live.pairs[0].result).toMatchObject({ requiredHorizontalNm: 3, horizontalRule: "horizontal-3nm", status: "infringement" })
  })
})
