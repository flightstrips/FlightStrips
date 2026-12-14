import { beforeEach, describe, expect, it, vi } from "vitest"
import type { AircraftState } from "@/lib/core-types"
import type { TrackAssignment } from "@/sector/types"
import { baselineAssignments } from "@/lib/baseline-assign"
import { buildPointCollection, buildTrailCollection } from "@/lib/geo"
import { buildProcedureOverlay, procedureSummary, selectProcedures } from "@/lib/procedure-geo"
import { applyVisibility, buildVisibility, filterChips, sortStates } from "@/lib/traffic-view"
import { emptyFilterFn, makeSector, resetSectorApi } from "@/test/sector-mock"
import { makeSession, track } from "@/test/fixtures"

vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

const state = (id: string, callsign: string, altitude = 10000): AircraftState => ({
  trackId: id,
  callsign,
  lat: 55,
  lon: 12,
  altitude,
  speed: 200,
  heading: 90,
  trail: [
    [55, 12],
    [55.1, 12.1],
  ],
})

const A = (id: string, departure: string, destination: string, sid?: string): TrackAssignment => ({
  trackId: id,
  departure,
  destination,
  sid: sid ? { kind: "SID", airport: departure, name: sid, source: "filed" } : undefined,
})

const states = [state("a", "AAA1", 9000), state("b", "BBB2", 3000), state("c", "CCC3", 20000)]
const assignments = new Map([
  ["a", A("a", "EKCH", "ESSA", "LANGO2C")],
  ["b", A("b", "EKCH", "EGLL")],
  ["c", A("c", "EDDF", "ESSA")],
])

beforeEach(() => resetSectorApi())

describe("buildVisibility + map data", () => {
  it("returns null (fast path) when no filter is active", () => {
    expect(buildVisibility(emptyFilterFn(), assignments, null)).toBeNull()
  })

  it("hide mode: non-matching aircraft and their trails are not emitted; the selected one always is", () => {
    const f = { ...emptyFilterFn(), departures: ["EKCH"], mode: "hide" as const }
    const vis = buildVisibility(f, assignments, "c")! // c does not match but is selected
    expect(vis("a")).toBe("show")
    expect(vis("c")).toBe("show")
    const pts = buildPointCollection(states, "c", { visibility: vis })
    expect(pts.features.map((x) => x.properties.id).sort()).toEqual(["a", "b", "c"])

    const vis2 = buildVisibility(f, assignments, null)!
    expect(vis2("c")).toBe("hide")
    const pts2 = buildPointCollection(states, null, { visibility: vis2 })
    expect(pts2.features.map((x) => x.properties.id)).toEqual(["a", "b"])
    const trails2 = buildTrailCollection(states, null, { visibility: vis2 })
    expect(trails2.features.map((x) => x.properties.id)).toEqual(["a", "b"])
  })

  it("dim mode keeps every aircraft/trail but flags the non-matching ones", () => {
    const f = { ...emptyFilterFn(), destinations: ["ESSA"], mode: "dim" as const }
    const vis = buildVisibility(f, assignments, null)!
    const pts = buildPointCollection(states, null, { visibility: vis })
    expect(pts.features).toHaveLength(3)
    expect(Object.fromEntries(pts.features.map((x) => [x.properties.id, x.properties.dim]))).toEqual({ a: 0, b: 1, c: 0 })
    const trails = buildTrailCollection(states, null, { visibility: vis })
    expect(trails.features.find((x) => x.properties.id === "b")!.properties.dim).toBe(1)
  })

  it("never touches playback: it only wraps a predicate over states", () => {
    const vis = buildVisibility({ ...emptyFilterFn(), sids: ["LANGO2C"] }, assignments, null)!
    expect(applyVisibility(states, vis).map((r) => r.state.trackId)).toEqual(["a"])
    const dim = buildVisibility({ ...emptyFilterFn(), sids: ["LANGO2C"], mode: "dim" }, assignments, null)!
    expect(applyVisibility(states, dim).map((r) => [r.state.trackId, r.dim])).toEqual([
      ["a", false],
      ["b", true],
      ["c", true],
    ])
  })

  it("selected aircraft gets an extra label line", () => {
    const pts = buildPointCollection(states, "a", { selectedExtra: "SID LANGO2C 22R" })
    const a = pts.features.find((x) => x.properties.id === "a")!.properties
    expect(a.extra).toBe("SID LANGO2C 22R")
    expect(pts.features.find((x) => x.properties.id === "b")!.properties.extra).toBe("")
  })
})

describe("chips and sorting", () => {
  it("lists a chip per selected value", () => {
    const chips = filterChips({ ...emptyFilterFn(), departures: ["EKCH"], sids: ["(none)"], sources: ["inferred"] })
    expect(chips.map((c) => `${c.groupLabel}:${c.value}`)).toEqual(["Departure:EKCH", "SID:(none)", "Source:inferred"])
  })

  it("sorts by key and direction, missing values last", () => {
    const sid = (dir: "asc" | "desc") => sortStates(states, assignments, { key: "sid", dir }).map((s) => s.trackId)
    expect(sid("asc")).toEqual(["a", "b", "c"]) // b, c have no SID: last, then by callsign
    expect(sid("desc")).toEqual(["a", "b", "c"])
    expect(sortStates(states, assignments, { key: "altitude", dir: "desc" }).map((s) => s.trackId)).toEqual(["c", "a", "b"])
    expect(sortStates(states, assignments, { key: "destination", dir: "asc" }).map((s) => s.trackId)).toEqual(["b", "a", "c"])
    const index = { entries: [{ id: "a", start: 30 }, { id: "b", start: 10 }, { id: "c", start: 20 }] } as never
    expect(sortStates(states, assignments, { key: "firstSeen", dir: "asc" }, index).map((s) => s.trackId)).toEqual(["b", "c", "a"])
  })
})

describe("baseline assignments (no sector)", () => {
  it("takes departure/destination from flight plans and only filed procedure names from the route", () => {
    const session = makeSession({
      tracks: [
        track("x", "SAS1", 1000, 3, { flightPlan: { departure: "ekch", destination: "essa", route: "LANGO2C UN872 GIVAL ODN1A" } }),
        track("y", "SAS2", 1000, 3, { flightPlan: { departure: "EKCH", destination: "ESSA", route: "DCT" } }),
        track("z", "SAS3", 1000, 3),
      ],
    })
    const m = baselineAssignments(session)
    expect(m.get("x")).toMatchObject({ departure: "EKCH", destination: "ESSA", sid: { name: "LANGO2C", source: "filed" }, star: { name: "ODN1A" } })
    expect(m.get("y")!.sid).toBeUndefined()
    expect(m.get("z")).toEqual({ trackId: "z", departure: undefined, destination: undefined })
  })
})

describe("procedure overlay", () => {
  const sector = makeSector()
  it("draws the selected aircraft's procedure and labels fixes that sit on the path", () => {
    const a: TrackAssignment = { trackId: "t", sid: { kind: "SID", airport: "EKXX", name: "AAAAA1A", procedureId: "SID:EKXX:22L:AAAAA1A", source: "inferred" } }
    const chosen = selectProcedures(sector, a, null)
    expect(chosen.map((c) => c.procedure.name)).toEqual(["AAAAA1A"])
    const o = buildProcedureOverlay(sector, chosen)
    expect(o.lines.features).toHaveLength(1)
    expect(o.lines.features[0].properties).toMatchObject({ kind: "SID", sel: 1 })
    expect(o.fixes.features.map((f) => f.properties.name)).toEqual(["AAAAA", "BBBBB"])
  })

  it("airport + runway view draws all matching procedures; null runway means every runway", () => {
    expect(selectProcedures(sector, undefined, { airport: "EKXX", runway: "22R" }).map((c) => c.procedure.kind)).toEqual(["STAR"])
    expect(selectProcedures(sector, undefined, { airport: "EKXX", runway: null })).toHaveLength(2)
    expect(selectProcedures(sector, undefined, { airport: "EKYY", runway: null })).toHaveLength(0)
  })

  it("prefers a diagram over the path", () => {
    const withDiagram = makeSector()
    withDiagram.procedures[0].diagram = [
      [
        [12, 55],
        [12.5, 55.5],
      ],
      [
        [12.5, 55.5],
        [13, 56],
      ],
    ]
    const o = buildProcedureOverlay(withDiagram, selectProcedures(withDiagram, undefined, { airport: "EKXX", runway: "22L" }))
    expect(o.lines.features).toHaveLength(2)
  })

  it("summarises SID/STAR for the label", () => {
    expect(procedureSummary({ trackId: "t", sid: { kind: "SID", airport: "E", name: "X1A", runway: "22L", source: "filed" } })).toBe("SID X1A 22L")
    expect(procedureSummary({ trackId: "t" })).toBeUndefined()
  })
})
