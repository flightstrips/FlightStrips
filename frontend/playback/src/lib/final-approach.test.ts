import { describe, expect, it } from "vitest"
import type { AircraftState } from "@/lib/core-types"
import {
  FAP_RANGE_NM,
  FT_PER_NM,
  approachAirportOptions,
  approachGaps,
  approachTraffic,
  compassPoint,
  geometryForOption,
  geometryFromApproach,
  geometryFromThresholds,
  glideAltitudeFt,
  glideGroundNm,
  glideSectorAltitudeFt,
  localizerHalfWidthNm,
  optionForRunway,
  profileCeilingFt,
  projectToFinal,
  recentPoints,
} from "@/lib/final-approach"
import { clampGlideDeg } from "@/lib/glide-path"
import type { ApproachPath, RunwayEnd, RunwayUsePeriod } from "@/sector/types"
import { point } from "@/test/fixtures"

// Synthetic airport EKXX (never real sector data): runway 18/36 on a meridian, 1.5 NM long, landing 18 = flying south.
// 18R/36L is a parallel 0.3 NM to the west; 09/27 crosses.
const LAT = 55
const LON = 10
const COS = Math.cos((LAT * Math.PI) / 180)
const pos = (north: number, east: number) => ({ lat: LAT + north / 60, lon: LON + east / (60 * COS) })
const end = (designator: string, opposite: string, north: number, east: number, heading: number): RunwayEnd => ({
  airport: "EKXX",
  designator,
  opposite,
  heading,
  ...pos(north, east),
})
const RUNWAYS: RunwayEnd[] = [
  end("18L", "36R", 0, 0, 180),
  end("36R", "18L", -1.5, 0, 360),
  end("18R", "36L", 0, -0.3, 180),
  end("36L", "18R", -1.5, -0.3, 360),
  end("09", "27", -0.7, -1, 90),
  end("27", "09", -0.7, 1, 270),
  { airport: "EKYY", designator: "04", opposite: "22", heading: 40, lat: 56, lon: 11 },
]

const g = geometryFromThresholds(RUNWAYS, "EKXX", "18L", 3, 20)!

/** An aircraft `dtg` NM out on final 18L, `east` NM east of the centreline, flying south unless told otherwise. */
function ac(id: string, dtg: number, east = 0, over: Partial<AircraftState> = {}): AircraftState {
  const altitude = Math.round(glideAltitudeFt(g, dtg))
  return { trackId: id, callsign: id, ...pos(dtg, east), altitude, pressureAltitude: altitude, speed: 150, heading: 180, trail: [], ...over }
}

const approach = (over: Partial<ApproachPath> = {}): ApproachPath => ({
  airport: "EKXX",
  name: "ILS 18L",
  runway: "18L",
  // 0.2 NM down the runway from the threshold, on the centreline.
  ...pos(-0.2, 0),
  courseTrue: 184,
  direction: "L",
  endAltFt: 12,
  angleDeg: 3.2,
  ...over,
})

describe("geometry from the runway thresholds", () => {
  it("takes the course from the two thresholds and finds the parallel runway", () => {
    expect(g.courseTrue).toBeCloseTo(180, 3)
    expect(g).toMatchObject({ airport: "EKXX", name: "18L", runway: "18L", source: "thresholds", glideDeg: 3, groundFt: 20, originAltFt: 70, elevationKnown: true, thresholdNm: 0 })
    expect(g.farEndNm).toBeCloseTo(-1.5, 2)
    // Landing south is drawn flying to the left, landing north to the right (as on a north-up map).
    expect(g.direction).toBe("L")
    expect(geometryFromThresholds(RUNWAYS, "EKXX", "09", 3, 20)!.direction).toBe("R")
    // Landing south, the pilot's right is west: the parallel to the west has a positive offset. The crossing runway is not a parallel.
    expect(g.parallels).toHaveLength(1)
    expect(g.parallels[0].runway).toBe("18R")
    expect(g.parallels[0].offsetNm).toBeCloseTo(0.3, 3)
  })

  it("is undefined without the runway or its opposite end, and flags an unknown elevation", () => {
    expect(geometryFromThresholds(RUNWAYS, "EKXX", "22", 3, 20)).toBeUndefined()
    expect(geometryFromThresholds(RUNWAYS, "EKYY", "04", 3, 20)).toBeUndefined()
    expect(geometryFromThresholds(RUNWAYS, "EKXX", "36R", 3)).toMatchObject({ groundFt: 0, originAltFt: 50, elevationKnown: false })
  })

  it("projects positions to distance from the threshold and offset from the centreline", () => {
    const p = projectToFinal(g, pos(6, -0.5).lat, pos(6, -0.5).lon)
    expect(p.dtg).toBeCloseTo(6, 3)
    expect(p.xtk).toBeCloseTo(0.5, 3) // west = right of a southbound course
    // Past the threshold, on the runway.
    expect(projectToFinal(g, pos(-1, 0).lat, pos(-1, 0).lon).dtg).toBeCloseTo(-1, 3)
  })

  it("draws the glide path 50 ft over the threshold at the given angle", () => {
    expect(glideAltitudeFt(g, 0)).toBeCloseTo(70, 5)
    expect(glideAltitudeFt(g, 10) - 70).toBeCloseTo(10 * FT_PER_NM * Math.tan((3 * Math.PI) / 180), 3)
    // 3 degrees is about 318 ft per NM.
    expect(glideAltitudeFt(g, 1) - glideAltitudeFt(g, 0)).toBeCloseTo(318.4, 0)
    // It meets the runway about 290 m beyond the threshold.
    expect(glideGroundNm(g) * 1852).toBeCloseTo(-291, 0)
    expect(glideAltitudeFt(g, glideGroundNm(g))).toBeCloseTo(20, 5)
    expect(glideSectorAltitudeFt(g, glideGroundNm(g), 3.72)).toBeCloseTo(20, 5)
    expect(profileCeilingFt(g)).toBe(6000)
    expect(profileCeilingFt({ ...g, glideDeg: 5.5 })).toBe(10000)
  })

  it("widens the localizer sector away from the antenna beyond the far end", () => {
    expect(localizerHalfWidthNm(g, 0)).toBeCloseTo(105 / 1852, 5)
    expect(localizerHalfWidthNm(g, FAP_RANGE_NM)).toBeGreaterThan(localizerHalfWidthNm(g, 5))
    expect(localizerHalfWidthNm(g, -10)).toBe(0)
  })

  it("names compass points and clamps the glide path angle", () => {
    expect([0, 44, 90, 135, 225, 270, 359, -90].map(compassPoint)).toEqual(["N", "NE", "E", "SE", "SW", "W", "N", "W"])
    expect([3.04, 1, 9, Number.NaN, "3", undefined].map(clampGlideDeg)).toEqual([3, 2, 7, 3, 3, 3])
  })
})

describe("geometry from a package approach path", () => {
  it("uses the end point, end altitude, angle, direction and limits of the approach", () => {
    const a = geometryFromApproach(approach({ direction: "R", xteLeftNm: 0.5, xteRightNm: 2 }), RUNWAYS)
    expect(a).toMatchObject({ airport: "EKXX", name: "ILS 18L", runway: "18L", source: "approach", glideDeg: 3.2, originAltFt: 12, groundFt: 12, elevationKnown: true, direction: "R", xteLeftNm: 0.5, xteRightNm: 2 })
    expect(a.originLat).toBeCloseTo(pos(-0.2, 0).lat, 9)
    // The path ends on the runway: no height over the end point, and it is where the glide path meets the ground.
    expect(glideAltitudeFt(a, 0)).toBe(12)
    expect(glideGroundNm(a)).toBeCloseTo(0, 9)
    // The runway is placed around the end point: threshold 0.2 NM out, far end 1.3 NM beyond.
    expect(a.thresholdNm).toBeCloseTo(0.2, 3)
    expect(a.farEndNm).toBeCloseTo(-1.3, 2)
    expect(a.parallels.map((p) => p.runway)).toEqual(["18R"])
  })

  it("takes the course of a straight-in approach from the thresholds, not from the typed value", () => {
    // Real packages round the course, and some give it in degrees magnetic (14 degrees out in Iceland).
    expect(geometryFromApproach(approach({ courseTrue: 184 }), RUNWAYS).courseTrue).toBeCloseTo(180, 3)
    expect(geometryFromApproach(approach({ courseTrue: 194 }), RUNWAYS).courseTrue).toBeCloseTo(180, 3)
  })

  it("keeps the typed course of an offset approach and of an approach whose runway is not in the .sct", () => {
    // End point a mile abeam the runway: an approach to a point in space.
    const offset = geometryFromApproach(approach({ name: "LOC 18L", ...pos(1, 1.4), courseTrue: 205 }), RUNWAYS)
    expect(offset.courseTrue).toBe(205)
    expect(offset.runway).toBe("18L")
    const unknown = geometryFromApproach(approach({ airport: "EKZZ", name: "ILS 18", runway: "18", courseTrue: 177.5 }), RUNWAYS)
    expect(unknown.courseTrue).toBe(177.5)
    expect(unknown.thresholdNm).toBeUndefined()
    expect(unknown.parallels).toEqual([])
    // The localizer sector still has a shape without the runway.
    expect(localizerHalfWidthNm(unknown, 10)).toBeGreaterThan(localizerHalfWidthNm(unknown, 0))
  })
})

describe("approach traffic", () => {
  const opts = { ceilingFt: 7000 }

  it("keeps what is inside the box, nearest the threshold first", () => {
    const states = [
      ac("FAR", 12),
      ac("NEAR", 3),
      ac("BEYOND", 15.5),
      ac("PAST", -0.5),
      ac("WIDE", 5, 2.5),
      ac("HIGH", 6, 0, { altitude: 9000 }),
      ac("TAXI", 0.1, 0.2, { speed: 15 }),
      ac("ELSEWHERE", 300),
    ]
    expect(approachTraffic(states, g, opts).map((a) => a.state.trackId)).toEqual(["NEAR", "FAR"])
  })

  it("puts inbound aircraft on the centreline in the sequence and leaves the rest out of it", () => {
    const t = approachTraffic([ac("ON", 4), ac("BASE", 8, 1.5, { heading: 270 }), ac("OFFSET", 6, 1.4), ac("OUTBOUND", 5, 0, { heading: 0 })], g, opts)
    expect(Object.fromEntries(t.map((a) => [a.state.trackId, a.sequenced]))).toEqual({ ON: true, OUTBOUND: false, OFFSET: false, BASE: false })
    expect(t.find((a) => a.state.trackId === "ON")).toMatchObject({ dtg: expect.closeTo(4, 3), xtk: expect.closeTo(0, 3) })
  })

  it("uses the approach's own left and right limits for the sequence", () => {
    // Landing south: east is left of the course, west is right.
    const wide = geometryFromApproach(approach({ ...pos(0, 0), courseTrue: 180, xteLeftNm: 0.5, xteRightNm: 1.8 }), [])
    const t = approachTraffic([ac("LEFT", 4, 0.8), ac("RIGHT", 6, -1.5)], wide, opts)
    expect(t.map((a) => [a.state.trackId, a.sequenced])).toEqual([["LEFT", false], ["RIGHT", true]])
  })

  it("gives an aircraft nearer a parallel centreline to that runway", () => {
    const t = approachTraffic([ac("LEFT", 5, 0.05), ac("RIGHT", 6, -0.28)], g, opts)
    expect(t.map((a) => [a.state.trackId, a.sequenced, a.otherRunway])).toEqual([["LEFT", true, undefined], ["RIGHT", false, "18R"]])
  })

  it("believes the recorded landing runway over the position", () => {
    const landing = (id: string) =>
      id === "DRIFT" ? { airport: "EKXX", runway: "18L" } : id === "OTHER" ? { airport: "EKXX", runway: "18R" } : id === "TRANSIT" ? { airport: "EKYY", runway: "04" } : undefined
    // DRIFT is nearer the parallel but landed on 18L; OTHER is on this centreline but landed on 18R; TRANSIT landed at another airport.
    const t = approachTraffic([ac("DRIFT", 5, -0.25), ac("OTHER", 7, 0), ac("TRANSIT", 9, 0)], g, { ...opts, landing })
    expect(t.map((a) => [a.state.trackId, a.sequenced, a.otherRunway])).toEqual([
      ["DRIFT", true, undefined],
      ["OTHER", false, "18R"],
      ["TRANSIT", false, undefined],
    ])
  })

  it("applies the traffic filter: hidden aircraft are gone, dimmed ones are flagged", () => {
    const t = approachTraffic([ac("A", 3), ac("B", 6), ac("C", 9)], g, { ...opts, visibility: (id) => (id === "A" ? "hide" : id === "B" ? "dim" : "show") })
    expect(t.map((a) => [a.state.trackId, a.dim])).toEqual([["B", true], ["C", false]])
  })
})

describe("spacing in the sequence", () => {
  it("measures each aircraft against the one ahead with the separation rules", () => {
    // 2 NM behind on a 3 degree path is about 640 ft higher: inside 3 NM / 1000 ft. 4 NM behind is clear.
    const t = approachTraffic([ac("ONE", 3), ac("TWO", 5), ac("THREE", 9), ac("BASE", 4, 1.5, { heading: 270 })], g, { ceilingFt: 7000 })
    const gaps = approachGaps(t)
    expect(gaps.map((x) => [x.leader.state.trackId, x.follower.state.trackId, x.result.status])).toEqual([
      ["ONE", "TWO", "infringement"],
      ["TWO", "THREE", "ok"],
    ])
    expect(gaps[0].distanceNm).toBeCloseTo(2, 2)
    expect(gaps[0].result.requiredHorizontalNm).toBe(3)
  })

  it("uses the reduced final minimum when the separation tool has both aircraft established", () => {
    const finalOf = () => ({ airport: "EKXX", runway: "18L", minimumNm: 2.5 })
    const [gap] = approachGaps(approachTraffic([ac("ONE", 3), ac("TWO", 5.7)], g, { ceilingFt: 7000 }), finalOf)
    expect(gap.result).toMatchObject({ status: "close", requiredHorizontalNm: 2.5, horizontalRule: "final-reduced", finalRunway: "18L" })
  })

  it("has no gaps with fewer than two aircraft in the sequence", () => {
    expect(approachGaps(approachTraffic([ac("ONE", 3)], g, { ceilingFt: 7000 }))).toEqual([])
  })
})

describe("recent reports for the trail", () => {
  const track = { points: [point(100, 55, 10), point(110, 55.01, 10), point(120, 55.02, 10, { breakBefore: true }), point(130, 55.03, 10), point(140, 55.04, 10)] }

  it("returns the window up to the playback time, oldest first", () => {
    expect(recentPoints(track, 112, 60).map((p) => p.time)).toEqual([100, 110])
    expect(recentPoints(track, 112, 5).map((p) => p.time)).toEqual([110])
  })

  it("stops at a recording gap and handles the edges", () => {
    expect(recentPoints(track, 145, 600).map((p) => p.time)).toEqual([120, 130, 140])
    expect(recentPoints(track, 50, 60)).toEqual([])
    expect(recentPoints(track, 145, 0)).toEqual([])
    expect(recentPoints(undefined, 145, 60)).toEqual([])
  })
})

describe("runway menu", () => {
  const period = (airport: string, runway: string, departure: boolean, movements: number): RunwayUsePeriod => ({ airport, runway, departure, from: 0, to: 100, source: "detected", movements })
  const runways: RunwayEnd[] = [
    ...RUNWAYS,
    { airport: "EKYY", designator: "22", opposite: "04", heading: 220, lat: 56.02, lon: 11.02 },
    { airport: "EKZZ", designator: "09", opposite: "27", heading: 90, lat: 57, lon: 9 },
    { airport: "EKZZ", designator: "27", opposite: "09", heading: 270, lat: 57, lon: 9.05 },
  ]
  const labels = (o: { options: { label: string }[] }) => o.options.map((x) => x.label)

  it("lists airports with traffic, busiest for arrivals first, with every runway end that has an opposite", () => {
    const periods = [period("EKYY", "22", false, 30), period("EKXX", "18L", false, 4), period("EKXX", "18R", true, 99)]
    const opts = approachAirportOptions({ runways }, periods)
    expect(opts.map((o) => [o.airport, o.arrivals, labels(o)])).toEqual([
      ["EKYY", 30, ["04", "22"]],
      ["EKXX", 4, ["09", "18L", "18R", "27", "36L", "36R"]],
    ])
    expect(opts[1].options[1]).toEqual({ id: "rwy:18L", label: "18L", runway: "18L" })
  })

  it("includes airports known only from the .rwy file or a manual override", () => {
    const opts = approachAirportOptions({ runways, activeRunways: [{ airport: "EKZZ", runway: "09", departure: false }] }, [], [{ airport: "EKXX", runway: "36R", departure: true }])
    expect(opts.map((o) => [o.airport, o.arrivals])).toEqual([["EKXX", 0], ["EKZZ", 0]])
  })

  it("lists the package's approaches first, then the runway ends it has none for", () => {
    const approaches = [approach({ name: "LOC 18L" }), approach(), approach({ name: "RNP 36R", runway: "36R" }), approach({ airport: "EKQQ", name: "ILS 01", runway: "01" })]
    const [ekxx, ...rest] = approachAirportOptions({ runways, approaches }, [period("EKXX", "18L", false, 4)])
    expect(rest).toEqual([])
    expect(labels(ekxx)).toEqual(["LOC 18L", "ILS 18L", "RNP 36R", "09", "18R", "27", "36L"])
    expect(ekxx.options[1]).toMatchObject({ id: "app:ILS 18L", runway: "18L", approach: approaches[1] })

    // In use on 18L: the ILS, not the first approach listed. A runway without an approach gives its plain entry.
    expect(optionForRunway(ekxx, "18L")?.label).toBe("ILS 18L")
    expect(optionForRunway(ekxx, "36R")?.label).toBe("RNP 36R")
    expect(optionForRunway(ekxx, "27")?.id).toBe("rwy:27")
    expect(optionForRunway(ekxx, "04")).toBeUndefined()
    expect(optionForRunway(undefined, "18L")).toBeUndefined()

    expect(geometryForOption({ runways }, "EKXX", ekxx.options[1], 3.5, 20)).toMatchObject({ source: "approach", glideDeg: 3.2, name: "ILS 18L" })
    expect(geometryForOption({ runways }, "EKXX", ekxx.options[3], 3.5, 20)).toMatchObject({ source: "thresholds", glideDeg: 3.5, name: "09", groundFt: 20 })
  })
})
