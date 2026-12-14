import { describe, expect, it } from "vitest"
import type { AircraftState } from "./core-types"
import { destination, nmPerPixel, type LngLatTuple } from "./geo"
import { LEVEL_OFF_ARC_RADIUS_PX, buildLevelOffArc, pointAlong, predictLevelOff } from "./level-off"

const TA = 5000
const RAD = Math.PI / 180
/** Flat-earth NM between two positions (accurate enough over the few NM these tests use). */
const nm = ([lon1, lat1]: LngLatTuple, [lon2, lat2]: LngLatTuple) =>
  Math.hypot((lon2 - lon1) * 60 * Math.cos(((lat1 + lat2) / 2) * RAD), (lat2 - lat1) * 60)

// Descending through FL150 for FL100 at 1,500 ft/min and 300 kt: 200 s, 16.7 NM to the level.
const descending: AircraftState = {
  trackId: "SAS1#1",
  callsign: "SAS1",
  lat: 55,
  lon: 12,
  altitude: 14600,
  pressureAltitude: 15000,
  speed: 300,
  heading: 90,
  trail: [],
  verticalSpeed: -1100,
  smoothedVerticalSpeed: -1500,
  control: { clearedLevel: 10000 },
}

describe("level-off prediction", () => {
  it("uses ground speed, feet to go and the 30 s vertical speed, against pressure altitude above the TA", () => {
    const p = predictLevelOff(descending, TA)!
    expect(p.toGo).toBe(-5000)
    expect(p.seconds).toBeCloseTo(200, 6)
    expect(p.distanceNm).toBeCloseTo(300 * (200 / 3600), 6)
  })

  it("compares a level below the TA with true altitude, and covers climbs", () => {
    const p = predictLevelOff({ ...descending, altitude: 1000, pressureAltitude: 1400, smoothedVerticalSpeed: 2000, speed: 180, control: { clearedLevel: 4000 } }, TA)!
    expect(p.toGo).toBe(3000)
    expect(p.seconds).toBeCloseTo(90, 6)
    expect(p.distanceNm).toBeCloseTo(4.5, 6)
  })

  it("falls back to true altitude above the TA when the pressure altitude is unknown", () => {
    expect(predictLevelOff({ ...descending, pressureAltitude: undefined }, TA)!.toGo).toBe(-4600)
  })

  it("ignores an assigned rate: the arc shows what the aircraft is doing", () => {
    const withRate = predictLevelOff({ ...descending, control: { clearedLevel: 10000, rate: 3000 } }, TA)!
    expect(withRate.seconds).toBeCloseTo(200, 6)
  })

  it("has no prediction without a level, rate or speed, away from the level, too slowly, levelling off or too far out", () => {
    expect(predictLevelOff({ ...descending, control: { approach: "CA" } }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, control: undefined }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, smoothedVerticalSpeed: undefined }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, smoothedVerticalSpeed: 1500 }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, smoothedVerticalSpeed: -400 }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, pressureAltitude: 10150 }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, speed: 20 }, TA)).toBeNull()
    expect(predictLevelOff({ ...descending, pressureAltitude: 40000, control: { clearedLevel: 10000 }, smoothedVerticalSpeed: -1000 }, TA)).toBeNull()
  })
})

describe("point along the path", () => {
  const start = { lon: 12, lat: 55, heading: 90 }

  it("goes straight along the heading without a path", () => {
    const { point, bearing } = pointAlong(null, start, 10)
    expect(bearing).toBe(90)
    expect(nm([12, 55], point)).toBeCloseTo(10, 1)
    expect(point[1]).toBeCloseTo(55, 1)
  })

  it("follows the legs of the path and turns with it", () => {
    const corner = destination(12, 55, 90, 5)
    const path: LngLatTuple[] = [[12, 55], corner, destination(corner[0], corner[1], 0, 20)]
    const { point, bearing } = pointAlong(path, start, 8)
    expect(bearing).toBeCloseTo(0, 0)
    expect(nm(corner, point)).toBeCloseTo(3, 1)
    expect(point[0]).toBeCloseTo(corner[0], 4)
  })

  it("carries straight on past the end of the path", () => {
    const end = destination(12, 55, 0, 4)
    const { point, bearing } = pointAlong([[12, 55], end], start, 10)
    expect(bearing).toBeCloseTo(0, 0)
    expect(nm(end, point)).toBeCloseTo(6, 1)
  })
})

describe("level-off arc", () => {
  it("draws a bow through the predicted point, curving back towards the aircraft", () => {
    const zoom = 9
    const fc = buildLevelOffArc(descending, { transitionAltitude: TA, zoom })
    expect(fc.features).toHaveLength(1)
    const f = fc.features[0]
    expect(f.properties).toEqual({ id: "SAS1#1", climb: 0 })
    const c = f.geometry.coordinates
    const mid = c[Math.floor(c.length / 2)]
    const predicted = destination(12, 55, 90, 300 * (200 / 3600))
    expect(nm(mid, predicted)).toBeLessThan(0.01)
    // The ends sit behind the middle (west of it, towards the aircraft) and either side of the track.
    expect(c[0][0]).toBeLessThan(mid[0])
    expect(c[c.length - 1][0]).toBeLessThan(mid[0])
    expect(c[0][1]).toBeGreaterThan(55)
    expect(c[c.length - 1][1]).toBeLessThan(55)
    // A fixed size on screen: the ends are radius x sqrt(3) apart at 60 degrees either side.
    const r = LEVEL_OFF_ARC_RADIUS_PX * nmPerPixel(zoom, predicted[1])
    expect(nm(c[0], c[c.length - 1])).toBeCloseTo(r * Math.sqrt(3), 2)
    const closer = buildLevelOffArc(descending, { transitionAltitude: TA, zoom: zoom + 1 }).features[0].geometry.coordinates
    expect(nm(c[0], c[c.length - 1]) / nm(closer[0], closer[closer.length - 1])).toBeCloseTo(2, 2)
  })

  it("places the arc along the route when one is given", () => {
    const corner = destination(12, 55, 90, 5)
    const path: LngLatTuple[] = [[12, 55], corner, destination(corner[0], corner[1], 180, 40)]
    const c = buildLevelOffArc(descending, { transitionAltitude: TA, zoom: 9, path }).features[0].geometry.coordinates
    const mid = c[Math.floor(c.length / 2)]
    expect(mid[0]).toBeCloseTo(corner[0], 3)
    expect(nm(corner, mid)).toBeCloseTo(300 * (200 / 3600) - 5, 1)
  })

  it("is empty without an aircraft or a prediction", () => {
    expect(buildLevelOffArc(null, { transitionAltitude: TA, zoom: 9 }).features).toEqual([])
    expect(buildLevelOffArc({ ...descending, control: undefined }, { transitionAltitude: TA, zoom: 9 }).features).toEqual([])
  })
})
