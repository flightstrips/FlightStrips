import { describe, expect, it } from "vitest"
import type { AircraftState } from "./core-types"
import { buildLeaderCollection, destination, LEADER_GAP_PX, LEADER_MIN_SPEED_KT, nmPerPixel, type LeaderFeature } from "./geo"
import { DEFAULT_SETTINGS, loadSettings, sanitizeLeader } from "./settings"

const state = (over: Partial<AircraftState> = {}): AircraftState => ({
  trackId: "t1",
  callsign: "SAS123",
  lat: 55.6,
  lon: 12.6,
  altitude: 5000,
  speed: 240,
  heading: 90,
  trail: [],
  ...over,
})

/** Haversine distance in NM between two [lon, lat] points. */
function nm([lon1, lat1]: [number, number], [lon2, lat2]: [number, number]) {
  const r = (d: number) => (d * Math.PI) / 180
  const a = Math.sin(r(lat2 - lat1) / 2) ** 2 + Math.cos(r(lat1)) * Math.cos(r(lat2)) * Math.sin(r(lon2 - lon1) / 2) ** 2
  return 2 * 3440.065 * Math.asin(Math.sqrt(a))
}

/** Start of the first piece and end of the last piece. */
const ends = (f: LeaderFeature): [[number, number], [number, number]] => {
  const c = f.geometry.coordinates
  return [c[0][0], c[c.length - 1][1]]
}
/** Length in NM of each piece. */
const pieces = (f: LeaderFeature) => f.geometry.coordinates.map(([a, b]) => nm(a, b))

describe("leader lines", () => {
  it("destination moves the given distance along the bearing", () => {
    const north = destination(12.6, 55.6, 0, 60)
    expect(north[0]).toBeCloseTo(12.6, 6)
    expect(north[1]).toBeCloseTo(56.6, 2) // 60 NM ≈ 1° of latitude
    const east = destination(12.6, 55.6, 90, 10)
    expect(east[0]).toBeGreaterThan(12.6)
    expect(nm([12.6, 55.6], east)).toBeCloseTo(10, 3)
  })

  it("draws a fixed distance in NM mode, regardless of speed", () => {
    const fc = buildLeaderCollection([state({ speed: 120 }), state({ trackId: "t2", speed: 480 })], null, { unit: "nm", length: 5 })
    expect(fc.features).toHaveLength(2)
    for (const f of fc.features) {
      const [a, b] = ends(f)
      expect(a).toEqual([12.6, 55.6])
      expect(nm(a, b)).toBeCloseTo(5, 3)
    }
  })

  it("draws the distance flown at ground speed in minutes mode", () => {
    // 240 kt for 2 min = 8 NM; 480 kt = 16 NM
    const fc = buildLeaderCollection([state({ speed: 240 }), state({ trackId: "t2", speed: 480 })], "t2", { unit: "min", length: 2 })
    const [slow, fast] = fc.features
    expect(nm(...ends(slow))).toBeCloseTo(8, 3)
    expect(nm(...ends(fast))).toBeCloseTo(16, 3)
    expect(fast.properties.selected).toBe(1)
  })

  it("splits the line into one piece per NM, with a gap of LEADER_GAP_PX pixels at the current zoom", () => {
    const zoom = 10
    const gap = LEADER_GAP_PX * nmPerPixel(zoom, 55.6)
    const [f] = buildLeaderCollection([state()], null, { unit: "nm", length: 3 }, { zoom }).features
    const p = pieces(f)
    expect(p).toHaveLength(3)
    expect(p[0]).toBeCloseTo(1 - gap / 2, 3)
    expect(p[1]).toBeCloseTo(1 - gap, 3)
    expect(p[2]).toBeCloseTo(1 - gap / 2, 3)
    expect(nm(...ends(f))).toBeCloseTo(3, 3)
    // The gap between piece 1 and 2 is centred on the 1 NM mark.
    expect(nm([12.6, 55.6], f.geometry.coordinates[0][1])).toBeCloseTo(1 - gap / 2, 3)
    expect(nm([12.6, 55.6], f.geometry.coordinates[1][0])).toBeCloseTo(1 + gap / 2, 3)
  })

  it("splits per minute flown in minutes mode, and draws unbroken when ticks would be too small to see", () => {
    // 240 kt: one piece per 4 NM; 2 min = 2 pieces, 0.5 min = 1 piece.
    expect(buildLeaderCollection([state()], null, { unit: "min", length: 2 }, { zoom: 10 }).features[0].geometry.coordinates).toHaveLength(2)
    expect(buildLeaderCollection([state()], null, { unit: "min", length: 0.5 }, { zoom: 10 }).features[0].geometry.coordinates).toHaveLength(1)
    // Zoomed far out, 1 NM is under 6 px: one unbroken 20 NM line.
    const [far] = buildLeaderCollection([state()], null, { unit: "nm", length: 20 }, { zoom: 4 }).features
    expect(far.geometry.coordinates).toHaveLength(1)
    expect(nm(...ends(far))).toBeCloseTo(20, 3)
  })

  it("is off at length 0, skips slow or stationary aircraft and honours the filter", () => {
    expect(buildLeaderCollection([state()], null, { unit: "nm", length: 0 }).features).toHaveLength(0)
    expect(buildLeaderCollection([state({ speed: LEADER_MIN_SPEED_KT - 1 })], null, { unit: "nm", length: 5 }).features).toHaveLength(0)
    const vis = (id: string) => (id === "t1" ? "hide" : "dim") as "hide" | "dim"
    const fc = buildLeaderCollection([state(), state({ trackId: "t2" })], null, { unit: "nm", length: 5 }, { visibility: vis })
    expect(fc.features.map((f) => [f.properties.id, f.properties.dim])).toEqual([["t2", 1]])
  })

  it("settings default to off and reject lengths that do not belong to the unit", () => {
    expect(DEFAULT_SETTINGS.leader).toEqual({ unit: "nm", length: 0 })
    expect(sanitizeLeader({ unit: "min", length: 2 })).toEqual({ unit: "min", length: 2 })
    expect(sanitizeLeader({ unit: "min", length: 20 })).toEqual({ unit: "min", length: 0 })
    expect(sanitizeLeader({ unit: "bogus" as "nm", length: 5 })).toEqual({ unit: "nm", length: 5 })
    const store = { getItem: () => JSON.stringify({ leader: { unit: "nm", length: 10 } }) }
    expect(loadSettings(store).leader).toEqual({ unit: "nm", length: 10 })
  })
})
