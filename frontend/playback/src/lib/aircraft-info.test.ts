import { describe, expect, it } from "vitest"
import type { TrackPoint } from "@/lib/core-types"
import {
  airlinePrefix,
  computeProgress,
  detectTrackMovements,
  flightId,
  formatHm,
  formatSpan,
  greatCircleNm,
  nearestDay,
  parseHhmm,
  registrationCandidates,
  registrationOf,
} from "./aircraft-info"

describe("registrationCandidates", () => {
  it("hyphenates single and two letter prefixes", () => {
    expect(registrationCandidates("DAIZD")).toEqual(["DAIZD", "D-AIZD"])
    expect(registrationCandidates("oykbh")).toEqual(["OYKBH", "OY-KBH"])
    expect(registrationCandidates("G-EUUU")).toEqual(["G-EUUU"])
  })
  it("leaves other registrations alone and rejects empty input", () => {
    expect(registrationCandidates("N123AB")).toEqual(["N123AB"])
    expect(registrationCandidates(" ")).toEqual([])
  })
})

describe("registrationOf", () => {
  it("reads REG/ from remarks, else a callsign that is a registration", () => {
    expect(registrationOf({ remarks: "PBN/A1 REG/daizd RMK/X" }, "DLH5AC")).toBe("DAIZD")
    expect(registrationOf(undefined, "OYKBH")).toBe("OYKBH")
    expect(registrationOf(undefined, "N123AB")).toBe("N123AB")
    expect(registrationOf(undefined, "DLH5AC")).toBeUndefined()
  })
})

describe("flight id", () => {
  it("replaces the ICAO prefix with the IATA code", () => {
    expect(airlinePrefix("DLH5AC")).toBe("DLH")
    expect(flightId("DLH5AC", "LH")).toBe("LH5AC")
    expect(flightId("SAS123", "SK")).toBe("SK123")
  })
  it("is undefined without a prefix or IATA code", () => {
    expect(flightId("OYKBH", "XX")).toBeUndefined()
    expect(flightId("DLH5AC", undefined)).toBeUndefined()
    expect(flightId("DLH5AC", "")).toBeUndefined()
  })
})

describe("time formatting", () => {
  it("formats the log clock as HH:MM and wraps at 24 h", () => {
    expect(formatHm(17 * 3600 + 40 * 60 + 59)).toBe("17:40")
    expect(formatHm(86400 + 5 * 60)).toBe("00:05")
    expect(formatHm(NaN)).toBe("—")
  })
  it("formats spans as hh:mm, truncating and never negative", () => {
    expect(formatSpan(4 * 60 + 59)).toBe("00:04")
    expect(formatSpan(59 * 60)).toBe("00:59")
    expect(formatSpan(3600 + 125 * 60)).toBe("03:05")
    expect(formatSpan(-30)).toBe("00:00")
  })
  it("parses filed times and picks the nearest day", () => {
    expect(parseHhmm("1740")).toBe(17 * 3600 + 40 * 60)
    expect(parseHhmm("17:40")).toBe(17 * 3600 + 40 * 60)
    expect(parseHhmm("2460")).toBeUndefined()
    expect(parseHhmm("")).toBeUndefined()
    expect(nearestDay(23 * 3600 + 50 * 60, 86400 + 600)).toBe(23 * 3600 + 50 * 60)
    expect(nearestDay(600, 86400 - 600)).toBe(86400 + 600)
  })
})

describe("great circle", () => {
  it("matches known distances", () => {
    expect(greatCircleNm(0, 0, 0, 1)).toBeCloseTo(60, 0)
    expect(greatCircleNm(55.618, 12.656, 50.027, 8.558)).toBeGreaterThan(340)
    expect(greatCircleNm(55.618, 12.656, 50.027, 8.558)).toBeLessThan(380)
    expect(greatCircleNm(10, 10, 10, 10)).toBe(0)
  })
})

describe("computeProgress", () => {
  const dep = { lat: 0, lon: 0 }
  const arr = { lat: 0, lon: 10 }
  const base = { dep, arr, filedDeparture: 1000, filedEnroute: 7200 }

  it("computes distances, fraction, ETA and ago while airborne", () => {
    const p = computeProgress({ ...base, pos: { lat: 0, lon: 4 }, groundSpeed: 360, now: 2000, takeoff: 1100 })
    expect(p.phase).toBe("airborne")
    expect(p.flownNm).toBeCloseTo(240, 0)
    expect(p.remainingNm).toBeCloseTo(360, 0)
    expect(p.fraction).toBeCloseTo(0.4, 2)
    expect(p.sinceTakeoff).toBe(900)
    expect(p.actualDeparture).toBe(1100)
    expect(p.untilArrival).toBeCloseTo(3600, -1)
    expect(p.estimatedArrival).toBeCloseTo(2000 + 3600, -1)
    expect(p.filedArrival).toBe(8200)
    expect(p.actualArrival).toBeUndefined()
  })

  it("has no ETA when slow, and does not reveal a future takeoff", () => {
    const slow = computeProgress({ ...base, pos: { lat: 0, lon: 4 }, groundSpeed: 30, now: 2000, takeoff: 1100 })
    expect(slow.untilArrival).toBeUndefined()
    expect(slow.estimatedArrival).toBeUndefined()
    const before = computeProgress({ ...base, pos: dep, groundSpeed: 0, now: 500, takeoff: 1100 })
    expect(before.phase).toBe("ground")
    expect(before.actualDeparture).toBeUndefined()
    expect(before.sinceTakeoff).toBeUndefined()
  })

  it("uses the actual landing once it has happened", () => {
    const landed = computeProgress({ ...base, pos: arr, groundSpeed: 10, now: 9000, takeoff: 1100, landing: 8000 })
    expect(landed.phase).toBe("landed")
    expect(landed.actualArrival).toBe(8000)
    expect(landed.sinceLanding).toBe(1000)
    expect(landed.estimatedArrival).toBeUndefined()
    const notYet = computeProgress({ ...base, pos: { lat: 0, lon: 9 }, groundSpeed: 200, now: 7000, takeoff: 1100, landing: 8000 })
    expect(notYet.actualArrival).toBeUndefined()
    expect(notYet.estimatedArrival).toBeDefined()
  })

  it("falls back to ground speed when no takeoff is known, and omits missing pieces", () => {
    expect(computeProgress({ ...base, pos: { lat: 0, lon: 4 }, groundSpeed: 250, now: 2000 }).phase).toBe("airborne")
    const none = computeProgress({ pos: { lat: 0, lon: 4 }, groundSpeed: 250, now: 2000 })
    expect(none.fraction).toBeUndefined()
    expect(none.filedArrival).toBeUndefined()
  })
})

function pt(time: number, speed: number, altitude: number): TrackPoint {
  return { time, lat: 0, lon: 0, altitude, speed, heading: 0, source: "standard" }
}

describe("detectTrackMovements", () => {
  it("finds takeoff and landing from the track alone", () => {
    const pts = [
      pt(0, 0, 20), pt(60, 5, 20), pt(120, 80, 30), pt(150, 150, 600), pt(200, 200, 3000), pt(1000, 250, 20000),
      pt(2000, 180, 3000), pt(2100, 140, 500), pt(2160, 90, 25), pt(2220, 20, 20), pt(2280, 0, 20),
    ]
    expect(detectTrackMovements(pts)).toEqual({ takeoff: 120, landing: 2220 })
  })
  it("returns nothing for aircraft that appear airborne or never fly", () => {
    expect(detectTrackMovements([pt(0, 250, 20000), pt(60, 250, 20000)])).toEqual({})
    expect(detectTrackMovements([pt(0, 0, 20), pt(60, 0, 20)])).toEqual({})
    expect(detectTrackMovements([pt(0, 0, 20)])).toEqual({})
  })
})
