import { describe, expect, it } from "vitest"
import type { AircraftTrack } from "../core/types"
import type { TrackingEvent } from "../control/types"
import type { DetectedMovements, RunwayMovement } from "../sector/runways"
import { UNATTRIBUTED, airportMovements, countAtOrBefore, countInRange, movementAirports, rateAt, rateCurve, splitMovements } from "./movements"

const track = (id: string, from: number, to: number): AircraftTrack => ({
  id,
  callsign: id,
  points: [from, to].map(time => ({ time, lat: 55, lon: 12, altitude: 0, speed: 0, heading: 0, source: "standard" as const })),
})
const event = (callsign: string, type: TrackingEvent["type"], by: string, time: number): TrackingEvent => ({ callsign, type, by, time })
const movement = (trackId: string, time: number, departure = false, runway = "22L", airport = "EKCH"): RunwayMovement => ({ trackId, airport, runway, departure, time })
const detected = (movements: RunwayMovement[]): DetectedMovements => ({ movements, byTrack: new Map(), elevations: new Map() })

describe("airport movements", () => {
  it("credits every radar position linked to the airport that worked the movement", () => {
    const tracks = [track("ARR", 0, 4000), track("DEP", 0, 4000), track("NONE", 0, 4000), track("TOPDOWN", 0, 4000)]
    const trackingEvents = [
      // A split TMA: centre sector, approach sector, final director, tower. The Swedish centre is another FIR.
      event("ARR", "assume", "ESMM_K_CTR", 100),
      event("ARR", "accept", "EKDK_B_CTR", 600),
      event("ARR", "accept", "EKCH_W_APP", 1000),
      event("ARR", "accept", "EKCH_P_APP", 1600),
      event("ARR", "accept", "EKCH_A1_TWR", 2000),
      event("DEP", "assume", "EKCH_TWR", 100),
      event("DEP", "accept", "EKCH_K_DEP", 1600),
      event("DEP", "accept", "EKDK_E_CTR", 2000),
      event("DEP", "accept", "ESMM_2_CTR", 2500),
      // Another airport's approach and another FIR's centre are not linked to EKCH.
      event("TOPDOWN", "assume", "ESMM_2_CTR", 100),
      event("TOPDOWN", "accept", "EKBI_APP", 600),
      event("TOPDOWN", "accept", "ESMS_APP", 900),
    ]
    const list = airportMovements({ tracks, trackingEvents }, detected([movement("DEP", 1500, true, "22R"), movement("ARR", 2200), movement("NONE", 3000), movement("TOPDOWN", 3100)]))
    expect(list.map(m => [m.callsign, m.kind, m.positions])).toEqual([
      ["DEP", "departure", ["EKCH_K_DEP", "EKDK_E_CTR"]],
      ["ARR", "arrival", ["EKDK_B_CTR", "EKCH_W_APP", "EKCH_P_APP"]],
      ["NONE", "arrival", []],
      ["TOPDOWN", "arrival", []],
    ])
    expect(movementAirports(list)).toEqual([{ airport: "EKCH", arrivals: 3, departures: 1 }])

    const byPosition = splitMovements(list, "EKCH", ["arrival"], "position")
    expect(byPosition.total).toEqual([2200, 3000, 3100])
    expect(byPosition.series.map(s => [s.key, s.times])).toEqual([
      ["EKCH_P_APP", [2200]], ["EKCH_W_APP", [2200]], ["EKDK_B_CTR", [2200]], [UNATTRIBUTED, [3000, 3100]],
    ])
    const byRunway = splitMovements(list, "EKCH", ["arrival", "departure"], "runway")
    expect(byRunway.series.map(s => [s.key, s.times])).toEqual([["22L", [2200, 3000, 3100]], ["22R", [1500]]])
    expect(splitMovements(list, "EKCH", ["departure"], "none")).toEqual({ total: [1500], series: [] })
  })

  it("credits the position already holding the track at lift-off or since the previous movement", () => {
    const tracks = [track("TOPDOWN", 0, 4000), track("CIRCUIT", 0, 4000)]
    const trackingEvents = [
      // A top-down approach assumes the departure on the ground and keeps it.
      event("TOPDOWN", "assume", "EKCH_APP", 100),
      // One approach position works every circuit.
      event("CIRCUIT", "assume", "EKCH_APP", 100),
    ]
    const list = airportMovements(
      { tracks, trackingEvents },
      detected([movement("TOPDOWN", 1500, true), movement("CIRCUIT", 500, true), movement("CIRCUIT", 900), movement("CIRCUIT", 1300, true), movement("CIRCUIT", 1700)]),
    )
    expect(list.map(m => [m.callsign, m.kind, m.time, m.positions])).toEqual([
      ["CIRCUIT", "departure", 500, ["EKCH_APP"]],
      ["CIRCUIT", "arrival", 900, ["EKCH_APP"]],
      ["CIRCUIT", "departure", 1300, ["EKCH_APP"]],
      ["TOPDOWN", "departure", 1500, ["EKCH_APP"]],
      ["CIRCUIT", "arrival", 1700, ["EKCH_APP"]],
    ])
  })

  it("uses the FIRs it is given and keeps an arrival apart from the same track's earlier departure", () => {
    const tracks = [track("UK", 0, 9000)]
    const trackingEvents = [
      event("UK", "assume", "EGKK_TWR", 0),
      // Before lift-off: counts for neither the departure nor the return.
      event("UK", "accept", "EGKK_D_APP", 300),
      event("UK", "accept", "EGKK_TWR", 400),
      event("UK", "accept", "LON_S_CTR", 1200),
      event("UK", "accept", "EGKK_APP", 5000),
      event("UK", "accept", "EGKK_TWR", 6000),
    ]
    const moves = detected([movement("UK", 600, true, "26L", "EGKK"), movement("UK", 6500, false, "26L", "EGKK")])
    const region = { firOf: (callsign: string) => (callsign.startsWith("LON") || callsign.startsWith("EGKK") ? "LON" : undefined), airportFir: () => "LON" }
    const [departure, arrival] = airportMovements({ tracks, trackingEvents }, moves, region)
    expect(departure.positions).toEqual(["LON_S_CTR", "EGKK_APP"])
    expect(arrival.positions).toEqual(["LON_S_CTR", "EGKK_APP"])
    // Without FIRs a centre callsign that is not an ICAO code is outside every airport's FIR.
    expect(airportMovements({ tracks, trackingEvents }, moves)[0].positions).toEqual(["EGKK_APP"])
    // Another airport's approach is never linked, whatever its FIR.
    const other = [track("GW", 0, 4000)]
    const handled = [event("GW", "assume", "EGLL_S_APP", 100), event("GW", "accept", "EGKK_APP", 900)]
    expect(airportMovements({ tracks: other, trackingEvents: handled }, detected([movement("GW", 2000, false, "26L", "EGKK")]), region)[0].positions).toEqual(["EGKK_APP"])
  })

  it("counts and weights movements into a rate per hour", () => {
    const times = [0, 600, 1200, 1800]
    expect(countAtOrBefore(times, 600)).toBe(2)
    expect(countAtOrBefore(times, -1)).toBe(0)
    expect(countInRange(times, 0, 1200)).toBe(2)

    // A steady flow of one movement every 2 minutes is 30 per hour.
    const steady = Array.from({ length: 200 }, (_, i) => i * 120)
    expect(rateAt(steady, 12000)).toBeCloseTo(30, 0)
    // Outside the ±20 min window a movement weighs nothing.
    expect(rateAt([0], 1201)).toBe(0)
    expect(rateAt([0], 0)).toBeGreaterThan(rateAt([0], 600))
    // One movement adds up to one over the curve (per-minute samples, rate per hour).
    const curve = rateCurve([3600], 0, 7200, 60)
    expect(curve).toHaveLength(121)
    expect(curve.reduce((sum, value) => sum + value / 60, 0)).toBeCloseTo(1, 1)
  })
})
