import { describe, expect, it } from "vitest"
import type { AircraftTrack, Session } from "@/core/types"
import { carryTrackIds } from "./track-identity"

const track = (id: string, callsign: string, times: number[], endTime?: number): AircraftTrack =>
  ({ id, callsign, points: times.map((time) => ({ time, lat: 55, lon: 12, altitude: 1000, speed: 200, heading: 0 })), endTime }) as AircraftTrack
const session = (tracks: AircraftTrack[]) => ({ tracks }) as Session

describe("carryTrackIds", () => {
  it("keeps ids that still exist", () => {
    const tracks = [track("SAS1#0", "SAS1", [1, 2])]
    expect(carryTrackIds(session(tracks), session(tracks))("SAS1#0")).toBe("SAS1#0")
  })

  it("follows an aircraft whose connection was renumbered or split by a late report", () => {
    const before = session([track("NAX1#0", "NAX1", [1, 5]), track("NAX1#1", "NAX1", [400, 410])])
    // A late report before the first connection starts a new earlier one: the old #1 is now #2.
    const after = session([track("NAX1#0", "NAX1", [-50]), track("NAX1#1", "NAX1", [1, 5]), track("NAX1#2", "NAX1", [400, 410])])
    const carry = carryTrackIds(before, after)
    expect(carry("NAX1#1")).toBe("NAX1#2")
    // A late disconnect splits #0 of a single-connection aircraft: the selection stays on its newest part.
    const split = carryTrackIds(session([track("SAS1#0", "SAS1", [1, 5, 9, 13])]), session([track("SAS1#0", "SAS1", [1, 5], 7), track("SAS1#1", "SAS1", [9, 13])]))
    expect(split("SAS1#0")).toBe("SAS1#1")
  })

  it("drops ids of aircraft that are gone", () => {
    expect(carryTrackIds(session([track("SAS1#0", "SAS1", [1])]), session([track("NAX1#0", "NAX1", [1])]))("SAS1#0")).toBeNull()
    expect(carryTrackIds(session([]), session([]))("SAS1#0")).toBeNull()
  })
})
