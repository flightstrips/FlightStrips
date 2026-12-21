import { describe, expect, it, vi } from "vitest"
import { renderHook, waitFor } from "@testing-library/react"
import type { AircraftTrack, Session } from "@/lib/core-types"
import type { Coverage } from "@/lib/vatglasses"
import type { CoverageState } from "./use-online-sectors"
import type { SessionSectorApi } from "./use-session-sector"
import { useOccupancy } from "./use-statistics"

vi.mock("@/lib/aircraft-data", () => ({ loadAirports: () => Promise.resolve({}) }))
const compute = vi.hoisted(() => ({ calls: 0 }))
vi.mock("@/stats/occupancy", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/stats/occupancy")>()
  return {
    ...actual,
    computeOccupancyAsync: (...args: Parameters<typeof actual.computeOccupancyAsync>) => {
      compute.calls++
      return actual.computeOccupancyAsync(...args)
    },
  }
})

const ring: [number, number][] = [[10, 55], [13, 55], [13, 56], [10, 56], [10, 55]]
const coverage: Coverage = {
  volumes: [{ name: "Box", owners: ["ek/main"], min: 0, max: 245, runways: [], ring, area: 3 }],
  staffing: [{ callsign: "EKDK_CTR", frequencyKHz: 123450, from: 0, to: 600, positions: ["ek/main"] }],
  defaults: new Map(),
  incomplete: false,
}

function track(id: string): AircraftTrack {
  const points = []
  for (let time = 0; time <= 600; time += 10) points.push({ time, lat: 55.5, lon: 11, altitude: 20000, speed: 300, heading: 90, source: "standard" as const })
  return { id, callsign: id, points }
}

function makeSession(id: string): Session {
  return {
    id, name: id, importedAt: 0, startTime: 0, endTime: 600, aircraftCount: 1, reportCount: 0,
    diagnostics: { totalMessages: 0, positionReports: 0, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
    tracks: [track("SAS1")],
    recorderCallsigns: ["EKDK_CTR"],
    controllerPresence: [{ callsign: "EKDK_CTR", frequencyKHz: 123450, from: 0, to: 600 }],
  }
}

const sector = { sector: undefined, sectorLoading: false, periods: [], assignments: new Map(), overrides: [], attach: () => {}, setOverride: () => {}, resetOverride: () => {} } satisfies SessionSectorApi
const loading = (presence: Session["controllerPresence"]): CoverageState => ({ presence, coverage: undefined, settled: false, retry: () => {} })
const loaded = (presence: Session["controllerPresence"]): CoverageState => ({ presence, coverage, settled: true, retry: () => {} })

describe("useOccupancy", () => {
  it("waits for the sectors, calculates once per input set and hides another recording's result", async () => {
    compute.calls = 0
    const a = makeSession("a")
    const { result, rerender } = renderHook(({ session, cov, enabled }) => useOccupancy(session, cov, sector, enabled), {
      initialProps: { session: a, cov: loading(a.controllerPresence), enabled: true },
    })
    expect(result.current.waitingForSectors).toBe(true)
    expect(result.current.result).toBeUndefined()
    expect(compute.calls).toBe(0)

    const ready = loaded(a.controllerPresence)
    rerender({ session: a, cov: ready, enabled: true })
    await waitFor(() => expect(result.current.result?.positions.get("EKDK_CTR")?.bins[0].inOnly).toEqual(["SAS1"]))
    expect(compute.calls).toBe(1)

    // Closing and reopening the view keeps the result without calculating again.
    rerender({ session: a, cov: ready, enabled: false })
    rerender({ session: a, cov: ready, enabled: true })
    expect(result.current.result).toBeDefined()
    expect(compute.calls).toBe(1)

    const b = makeSession("b")
    rerender({ session: b, cov: loaded(b.controllerPresence), enabled: true })
    // Never a frame with recording a's numbers.
    expect(result.current.result).toBeUndefined()
    await waitFor(() => expect(result.current.result).toBeDefined())
    expect(compute.calls).toBe(2)
  })

  it("does nothing while disabled", () => {
    compute.calls = 0
    const a = makeSession("a")
    const { result } = renderHook(() => useOccupancy(a, loaded(a.controllerPresence), sector, false))
    expect(result.current.result).toBeUndefined()
    expect(compute.calls).toBe(0)
  })
})
