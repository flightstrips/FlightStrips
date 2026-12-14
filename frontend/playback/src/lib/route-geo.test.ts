import { describe, expect, it } from "vitest"
import type { NavPoint, Procedure, SectorPackage } from "@/sector/types"
import { EMPTY_ROUTE_OVERLAY, buildRouteOverlay, nextRouteIndex, resolveRoute, routePathAhead } from "./route-geo"

// A synthetic west-to-east route along 55N (no real sector data): EKAA - ALFA - BRAVO - CHARL - DELTA - EKBB.
const nav = (name: string, lon: number, lat = 55, kind: NavPoint["kind"] = "fix"): NavPoint => ({ name, lon, lat, kind })
const star: Procedure = { id: "STAR:EKBB:27:DELTA1A", kind: "STAR", airport: "EKBB", runway: "27", name: "DELTA1A", fixes: ["CHARL", "DELTA"], path: [], unresolvedFixes: [] }
const sector: Pick<SectorPackage, "navPoints" | "procedures"> = {
  navPoints: [
    nav("EKAA", 8, 55, "airport"), nav("ALFA", 9), nav("BRAVO", 10), nav("CHARL", 11), nav("DELTA", 12), nav("EKBB", 13, 55, "airport"),
    nav("SIDEX", 10.5, 55.6), // off the route
    nav("BRAVO", 40, 30), // the same name in another region
    nav("TAU", 9.5, 55, "vor"),
  ],
  procedures: [star],
}
const plan = { departure: "EKAA", destination: "EKBB", route: "N0450F350 ALFA UN872 BRAVO DCT CHARL/N0430F250 DELTA1A" }
const names = (points: readonly { name: string }[]) => points.map((p) => p.name)

describe("route resolution", () => {
  it("keeps the fixes the sector knows, in order, between the airports", () => {
    const route = resolveRoute(plan, sector)
    expect(names(route)).toEqual(["EKAA", "ALFA", "BRAVO", "CHARL", "EKBB"])
    // The BRAVO next to the route, not its namesake elsewhere.
    expect(route[2]).toMatchObject({ lon: 10, lat: 55 })
  })

  it("joins the assigned STAR where the filed route meets it", () => {
    const route = resolveRoute(plan, sector, { star: { kind: "STAR", airport: "EKBB", procedureId: star.id, source: "filed" } })
    expect(names(route)).toEqual(["EKAA", "ALFA", "BRAVO", "CHARL", "DELTA", "EKBB"])
  })

  it("draws nothing without a sector or when no fix is known", () => {
    expect(resolveRoute(plan, undefined)).toEqual([])
    expect(resolveRoute({ ...plan, route: "UN872 XXXXX DCT" }, sector)).toEqual([])
    expect(resolveRoute(undefined, sector)).toEqual([])
  })
})

describe("route overlay", () => {
  const route = resolveRoute(plan, sector)
  const lines = (o: ReturnType<typeof buildRouteOverlay>) => o.lines.features.map((f) => [f.properties.kind, f.geometry.coordinates.map(([lon]) => lon)])
  const fixes = (o: ReturnType<typeof buildRouteOverlay>) => o.fixes.features.map((f) => f.properties.name + (f.properties.next ? "*" : ""))

  it("finds the next fix from the leg the aircraft is on", () => {
    expect(nextRouteIndex(route, 7.5, 55)).toBe(0) // before the departure airport
    expect(nextRouteIndex(route, 8.2, 55.01)).toBe(1)
    expect(nextRouteIndex(route, 9.6, 54.95)).toBe(2)
    expect(nextRouteIndex(route, 12.9, 55)).toBe(4)
    expect(nextRouteIndex(route, 13.5, 55)).toBe(5) // past the destination
  })

  it("joins the aircraft to the next fix on its own navigation", () => {
    const o = buildRouteOverlay(route, { lon: 9.4, lat: 55.05 })
    expect(lines(o)).toEqual([["leg", [9.4, 10]], ["route", [10, 11, 13]]])
    expect(fixes(o)).toEqual(["BRAVO*", "CHARL", "EKBB"])
  })

  it("joins the aircraft to the fix it is cleared direct to and drops what the direct skips", () => {
    const o = buildRouteOverlay(route, { lon: 8.4, lat: 55.2, control: { direct: "CHARL" } })
    expect(lines(o)).toEqual([["leg", [8.4, 11]], ["route", [11, 13]]])
    expect(fixes(o)).toEqual(["CHARL*", "EKBB"])
  })

  it("joins a direct to a fix off the route to the aircraft and draws the route apart from it", () => {
    const o = buildRouteOverlay(route, { lon: 9.4, lat: 55.05, control: { direct: "SIDEX" } }, sector)
    expect(lines(o)).toEqual([["leg", [9.4, 10.5]], ["route", [10, 11, 13]]])
    expect(fixes(o)).toEqual(["SIDEX*", "BRAVO", "CHARL", "EKBB"])
    // A direct the sector does not know: nothing to join the aircraft to, the route still stands apart.
    expect(lines(buildRouteOverlay(route, { lon: 9.4, lat: 55.05, control: { direct: "NOWHR" } }, sector))).toEqual([["route", [10, 11, 13]]])
  })

  it("leaves the route apart from an aircraft on a heading", () => {
    const o = buildRouteOverlay(route, { lon: 9.4, lat: 55.3, control: { heading: 120 } })
    expect(lines(o)).toEqual([["route", [10, 11, 13]]])
    expect(fixes(o)).toEqual(["BRAVO", "CHARL", "EKBB"])
  })

  it("is empty without an aircraft, without a route, and past the last fix", () => {
    expect(buildRouteOverlay(route, null)).toBe(EMPTY_ROUTE_OVERLAY)
    expect(buildRouteOverlay([], { lon: 9, lat: 55 })).toBe(EMPTY_ROUTE_OVERLAY)
    expect(buildRouteOverlay(route, { lon: 13.5, lat: 55 })).toBe(EMPTY_ROUTE_OVERLAY)
  })
})

describe("route path ahead", () => {
  const route = resolveRoute(plan, sector)
  it("follows the route from the aircraft on its own navigation", () => {
    expect(routePathAhead(route, { lon: 9.5, lat: 55.05 })).toEqual([[9.5, 55.05], [10, 55], [11, 55], [13, 55]])
  })
  it("goes to the fix of a direct, on the route or off it", () => {
    expect(routePathAhead(route, { lon: 9.5, lat: 55, control: { direct: "CHARL" } })).toEqual([[9.5, 55], [11, 55], [13, 55]])
    expect(routePathAhead(route, { lon: 9.5, lat: 55, control: { direct: "SIDEX" } }, sector)).toEqual([[9.5, 55], [10.5, 55.6]])
  })
  it("is null on a heading, to an unknown fix, past the end and without a route", () => {
    expect(routePathAhead(route, { lon: 9.5, lat: 55, control: { heading: 90 } })).toBeNull()
    expect(routePathAhead(route, { lon: 9.5, lat: 55, control: { direct: "NOWHR" } }, sector)).toBeNull()
    expect(routePathAhead(route, { lon: 14, lat: 55 })).toBeNull()
    expect(routePathAhead([], { lon: 9.5, lat: 55 })).toBeNull()
  })
})
