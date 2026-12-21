import { describe, expect, it } from "vitest"
import type { AircraftTrack } from "../core/types"
import type { TrackingEvent } from "../control/types"
import type { Coverage, Volume } from "../lib/vatglasses"
import { binCount, computeOccupancy, computeOccupancyAsync, defaultPosition, groupedPositions, insideRing, occupancyBinSeconds, positionFirs, sortedPositions, type OccupancyInput } from "./occupancy"

const ring: [number, number][] = [[10, 55], [13, 55], [13, 56], [10, 56], [10, 55]]
const volume = (patch: Partial<Volume> = {}): Volume => ({ name: "Box", owners: ["ek/main"], min: 0, max: 245, runways: [], ring, area: 3, ...patch })
const station = (callsign: string, positions: string[], from = 0, to = 1200) => ({ callsign, frequencyKHz: 123450, from, to, positions })

function coverage(volumes: Volume[], staffing = [station("EKDK_CTR", ["ek/main"])], defaults = new Map<string, string>()): Coverage {
  return { volumes, staffing, defaults, incomplete: false }
}

function track(id: string, lon: number, lat: number, { from = 0, to = 1200, altitude = 20000, speed = 300, callsign = id } = {}): AircraftTrack {
  const points = []
  for (let time = from; time <= to; time += 10) points.push({ time, lat, lon, altitude, speed, heading: 90, source: "standard" as const })
  return { id, callsign, points }
}

const assume = (callsign: string, by: string, time = 0): TrackingEvent => ({ time, callsign, type: "assume", by })

function session(tracks: AircraftTrack[], trackingEvents: TrackingEvent[] = [], extra: Partial<OccupancyInput["session"]> = {}): OccupancyInput["session"] {
  return { startTime: 0, endTime: 1200, tracks, trackingEvents, recorderCallsigns: ["EKDK_CTR"], controllerPresence: [{ callsign: "EKDK_CTR", frequencyKHz: 123450, from: 0, to: 1200 }], ...extra }
}

describe("occupancy", () => {
  it("sorts aircraft into assumed inside, inside only and assumed outside", () => {
    const result = computeOccupancy({
      session: session(
        [track("IN_ASSUMED", 11.5, 55.5), track("IN_ONLY", 12, 55.2), track("OUT_ASSUMED", 15, 55.5), track("ELSEWHERE", 15, 58)],
        [assume("IN_ASSUMED", "EKDK_CTR"), assume("OUT_ASSUMED", "EKDK_CTR"), assume("ELSEWHERE", "ESMM_CTR")],
      ),
      coverage: coverage([volume()]),
    })
    expect(result.binSeconds).toBe(120)
    expect(result.binCount).toBe(10)
    expect(result.ownership).toBe(true)
    expect(result.airspace).toBe(true)
    const own = result.positions.get("EKDK_CTR")!
    expect(own.bins[0]).toEqual({ assumedIn: ["IN_ASSUMED"], inOnly: ["IN_ONLY"], assumedOut: ["OUT_ASSUMED"] })
    expect(own.handled).toBe(2)
    expect(own.peak).toEqual({ count: 3, bin: 0 })
    expect(own.airspace).toBe(true)
    expect(own.online).toEqual([{ from: 0, to: 1200 }])
    expect(result.positions.get("ESMM_CTR")!.bins[0].assumedOut).toEqual(["ELSEWHERE"])
    expect(result.positions.get("ESMM_CTR")!.airspace).toBe(false)
  })

  it("gives shared airspace to the first online owner and follows staffing over time", () => {
    const result = computeOccupancy({
      session: session([track("SAS1", 11.5, 55.5)]),
      coverage: coverage([volume({ owners: ["ek/split", "ek/main"] })], [station("EKDK_CTR", ["ek/main"]), station("EKDK_W_CTR", ["ek/split"], 0, 600)]),
    })
    expect(result.positions.get("EKDK_W_CTR")!.bins[0].inOnly).toEqual(["SAS1"])
    expect(result.positions.get("EKDK_CTR")!.bins[0].inOnly).toEqual([])
    expect(result.positions.get("EKDK_CTR")!.bins[6].inOnly).toEqual(["SAS1"])
    expect(result.positions.get("EKDK_W_CTR")!.bins[6].inOnly).toEqual([])
  })

  it("respects level bands, runway conditions and leaves aircraft on the ground out of the airspace", () => {
    const tracks = [track("HIGH", 11.5, 55.5, { altitude: 30000 }), track("GROUND", 11.5, 55.5, { altitude: 100, speed: 10 })]
    const banded = computeOccupancy({ session: session(tracks), coverage: coverage([volume()]) })
    expect(binCount(banded.positions.get("EKDK_CTR")!.bins[0])).toBe(0)

    const runway = volume({ runways: [{ icao: "EKCH", runway: "22" }], max: 400 })
    const on22 = computeOccupancy({ session: session([tracks[0]]), coverage: coverage([runway]), runwaysAt: () => new Map([["EKCH", "22L"]]) })
    expect(on22.positions.get("EKDK_CTR")!.bins[0].inOnly).toEqual(["HIGH"])
    const on04 = computeOccupancy({ session: session([tracks[0]]), coverage: coverage([runway]), runwaysAt: () => new Map([["EKCH", "04L"]]) })
    expect(on04.positions.get("EKDK_CTR")!.bins[0].inOnly).toEqual([])
    const byDefault = computeOccupancy({ session: session([tracks[0]]), coverage: coverage([runway], undefined, new Map([["EKCH", "22R"]])) })
    expect(byDefault.positions.get("EKDK_CTR")!.bins[0].inOnly).toEqual(["HIGH"])
  })

  it("counts assumed time and aircraft from ownership alone when there is no coverage", () => {
    const result = computeOccupancy({
      session: session([track("A", 11, 55, { to: 580 }), track("B", 11, 55)], [assume("A", "EKDK_CTR"), assume("B", "EKDK_CTR", 600), { time: 900, callsign: "B", type: "drop", by: "EKDK_CTR" }]),
    })
    expect(result.airspace).toBe(false)
    const own = result.positions.get("EKDK_CTR")!
    expect(own.handled).toBe(2)
    expect(own.assumedSeconds).toBe(600 + 300)
    expect(own.bins[0].assumedOut).toEqual(["A"])
    expect(own.bins[5].assumedOut).toEqual(["B"])
    expect(own.bins[8].assumedOut).toEqual([])
  })

  it("leaves out ATIS, picks the recording's position first and merges presence", () => {
    const result = computeOccupancy({
      session: session([track("A", 11, 55)], [assume("A", "EKCH_APP")], {
        controllerPresence: [
          { callsign: "EKDK_CTR", frequencyKHz: 1, from: 0, to: 300 },
          { callsign: "EKDK_CTR", frequencyKHz: 1, from: 200, to: 500 },
          { callsign: "EKCH_ATIS", frequencyKHz: 2, from: 0, to: 1200 },
        ],
      }),
    })
    expect(result.positions.has("EKCH_ATIS")).toBe(false)
    expect(result.positions.get("EKDK_CTR")!.online).toEqual([{ from: 0, to: 500 }])
    expect(defaultPosition(result, ["EKDK_CTR"])).toBe("EKDK_CTR")
    expect(defaultPosition(result, ["OBSERVER"])).toBe("EKCH_APP")
    expect(sortedPositions(result, ["EKDK_CTR"]).map(position => position.callsign)).toEqual(["EKDK_CTR", "EKCH_APP"])
  })

  it("defaults to the recording's own position even without presence, preferring the callsign that tracked longest", () => {
    const result = computeOccupancy({
      session: session([track("A", 11, 55)], [assume("A", "EKDK_CTR", 600)], { recorderCallsigns: ["EKDK_OBS", "EKDK_CTR", "EKCH_DEL"], controllerPresence: [] }),
    })
    // An observer is no position; a controller position that tracked nothing still is.
    expect(result.positions.has("EKDK_OBS")).toBe(false)
    expect(result.positions.has("EKCH_DEL")).toBe(true)
    expect(defaultPosition(result, ["EKDK_OBS", "EKDK_CTR", "EKCH_DEL"])).toBe("EKDK_CTR")
  })

  it("falls back to the busiest position for an observer or pilot recording", () => {
    for (const recorder of ["EKDK_OBS", "SAS123"]) {
      const result = computeOccupancy({
        session: session([track("A", 11, 55), track("B", 11, 55)], [assume("A", "EKCH_APP"), assume("B", "EKCH_APP")], { recorderCallsigns: [recorder], controllerPresence: [] }),
      })
      expect(result.positions.has(recorder)).toBe(false)
      expect(defaultPosition(result, [recorder])).toBe("EKCH_APP")
    }
  })

  it("stops counting assumed aircraft while their controller is offline", () => {
    const result = computeOccupancy({
      session: session([track("A", 11, 55)], [assume("A", "ESMM_CTR")], {
        controllerPresence: [
          { callsign: "EKDK_CTR", frequencyKHz: 1, from: 0, to: 1200 },
          { callsign: "ESMM_CTR", frequencyKHz: 2, from: 0, to: 300 },
          { callsign: "ESMM_CTR", frequencyKHz: 2, from: 900, to: 1200 },
        ],
      }),
    })
    const esmm = result.positions.get("ESMM_CTR")!
    expect(esmm.bins[0].assumedOut).toEqual(["A"])
    // Offline from 300 (plus a minute of grace) to 900 (less a minute).
    expect(esmm.bins.slice(3, 7).map(binCount)).toEqual([0, 0, 0, 0])
    expect(esmm.bins[8].assumedOut).toEqual(["A"])
    expect(esmm.handled).toBe(1)
  })

  it("does not match a staffed station that owns no VATGlasses volume", () => {
    const result = computeOccupancy({
      session: session([track("A", 11.5, 55.5)], [], { controllerPresence: [{ callsign: "EKCH_DEL", frequencyKHz: 1, from: 0, to: 1200 }] }),
      coverage: coverage([volume()], [station("EKCH_DEL", ["ek/del"])]),
    })
    expect(result.airspace).toBe(false)
    expect(result.positions.get("EKCH_DEL")!.airspace).toBe(false)
  })

  it("samples a short last bin and counts a reconnected aircraft once", () => {
    const result = computeOccupancy({
      session: session(
        [track("A1", 11, 55, { to: 400, callsign: "SAS1" }), track("A2", 11, 55, { from: 600, to: 1205, callsign: "SAS1" })],
        [assume("SAS1", "EKDK_CTR")],
        { endTime: 1205 },
      ),
    })
    const own = result.positions.get("EKDK_CTR")!
    expect(result.binCount).toBe(11)
    expect(own.bins[10].assumedOut).toEqual(["SAS1"])
    expect(own.handled).toBe(1)
  })

  it("groups positions per FIR from the en-route sectors around them", () => {
    const north: [number, number][] = [[10, 58], [20, 58], [20, 62], [10, 62], [10, 58]]
    const south: [number, number][] = [[10, 54], [20, 54], [20, 58], [10, 58], [10, 54]]
    const small = (lon: number, lat: number): [number, number][] => [[lon, lat], [lon + 0.5, lat], [lon + 0.5, lat + 0.5], [lon, lat + 0.5], [lon, lat]]
    const cover = coverage(
      [
        volume({ owners: ["es/os"], ring: north, area: 40 }),
        volume({ owners: ["es/mm"], ring: south, area: 40 }),
        volume({ owners: ["es/sa"], ring: small(17.8, 59.5), area: 0.25 }),
        volume({ owners: ["es/gg"], ring: small(12.2, 57.5), area: 0.25 }),
      ],
      [station("ESOS_CTR", ["es/os"]), station("ESMM_CTR", ["es/mm"]), station("ESSA_APP", ["es/sa"]), station("ESGG_TWR", ["es/gg"])],
    )
    const callsigns = ["ESSA_APP", "ESGG_TWR", "ESOS_CTR", "ESMM_CTR", "EKDK_CTR", "EKCH_DEL", "ESKN_TWR", "LON_S_CTR", "EGLL_TWR", "EGKK_TWR"]
    expect(Object.fromEntries(positionFirs(callsigns, cover))).toEqual({
      ESSA_APP: "ESOS", ESGG_TWR: "ESMM", ESOS_CTR: "ESOS", ESMM_CTR: "ESMM", EKDK_CTR: "EKDK", EKCH_DEL: "EKDK",
      ESKN_TWR: "ES", LON_S_CTR: "LON", EGLL_TWR: "EG", EGKK_TWR: "EG",
    })
    // Without sectors of its own a station is placed by its airport; the lower FIR wins over upper airspace above it.
    const upper = volume({ owners: ["es/up"], ring: north, area: 40, min: 285 })
    const placed = positionFirs(["ESKN_TWR", "ESOS_CTR", "ESUP_CTR"], coverage([...cover.volumes, upper], [...cover.staffing, station("ESUP_CTR", ["es/up"])]), { ESKN: [58.79, 16.91] })
    expect(placed.get("ESKN_TWR")).toBe("ESOS")

    const result = computeOccupancy({
      session: session([], [], {
        recorderCallsigns: ["ESGG_TWR"],
        controllerPresence: ["ESSA_APP", "ESGG_TWR", "ESOS_CTR", "ESMM_CTR", "ESMM_W_CTR", "EKDK_CTR", "EKCH_TWR", "EKCH_DEL"].map(callsign => ({ callsign, frequencyKHz: 1, from: 0, to: 1200 })),
      }),
      coverage: cover,
    })
    expect(groupedPositions(result, ["ESGG_TWR"]).map(group => [group.fir, group.positions.map(position => position.callsign)])).toEqual([
      ["ESMM", ["ESGG_TWR", "ESMM_CTR", "ESMM_W_CTR"]],
      ["EKDK", ["EKCH_DEL", "EKCH_TWR", "EKDK_CTR"]],
      ["ESOS", ["ESOS_CTR", "ESSA_APP"]],
    ])
  })

  it("counts an aircraft for the owner of every overlapping volume it is inside", () => {
    const result = computeOccupancy({
      session: session([track("SAS1", 11.5, 55.5)], [], { controllerPresence: [] }),
      coverage: coverage([volume({ owners: ["ek/main"] }), volume({ name: "Overlap", owners: ["es/mm"] })], [station("EKDK_CTR", ["ek/main"]), station("ESMM_CTR", ["es/mm"])]),
    })
    expect(result.positions.get("EKDK_CTR")!.bins[0].inOnly).toEqual(["SAS1"])
    expect(result.positions.get("ESMM_CTR")!.bins[0].inOnly).toEqual(["SAS1"])
  })

  it("reads the runway in use at each sample, not once per bin", () => {
    const runway = volume({ runways: [{ icao: "EKCH", runway: "04" }], max: 400 })
    // A late arrival in the first bin (0-120): runway 22 is in use from 90, so it never was inside the runway 04 volume.
    const result = computeOccupancy({
      session: session([track("LATE", 11.5, 55.5, { from: 90 })]),
      coverage: coverage([runway]),
      runwaysAt: (time) => new Map([["EKCH", time < 90 ? "04L" : "22L"]]),
    })
    expect(result.positions.get("EKDK_CTR")!.bins[0].inOnly).toEqual([])
  })

  it("weights assumed time by the part of the recording a sample stands for", () => {
    const result = computeOccupancy({ session: session([track("A", 11, 55, { to: 5 })], [assume("A", "EKDK_CTR")], { endTime: 5 }) })
    expect(result.positions.get("EKDK_CTR")!.assumedSeconds).toBe(5)
    // A remainder past the last full sample interval still counts (35 s: one sample covering all of it).
    for (const length of [35, 40, 50, 125]) {
      const longer = computeOccupancy({ session: session([track("A", 11, 55, { to: length })], [assume("A", "EKDK_CTR")], { endTime: length }) })
      expect(longer.positions.get("EKDK_CTR")!.assumedSeconds).toBe(length)
    }
  })

  it("gives the same result when spread over slices", async () => {
    const input = { session: session([track("A", 11.5, 55.5), track("B", 12, 55.5, { from: 300 })], [assume("A", "EKDK_CTR")]), coverage: coverage([volume()]) }
    const progress: number[] = []
    const result = await computeOccupancyAsync(input, { sliceMs: -1, onProgress: value => progress.push(value) })
    expect(result).toEqual(computeOccupancy(input))
    expect(progress.at(-1)).toBeLessThanOrEqual(1)
    const abort = new AbortController()
    abort.abort()
    await expect(computeOccupancyAsync(input, { signal: abort.signal })).rejects.toThrow()
  })

  it("keeps long sessions to a bounded number of bins and tests points against rings", () => {
    expect(occupancyBinSeconds(5 * 3600)).toBe(120)
    expect(Math.ceil(86400 / occupancyBinSeconds(86400))).toBeLessThanOrEqual(240)
    expect(insideRing(ring, 11, 55.5)).toBe(true)
    expect(insideRing(ring, 9, 55.5)).toBe(false)
    expect(insideRing(ring, 11 + 360, 55.5)).toBe(true)
  })
})
