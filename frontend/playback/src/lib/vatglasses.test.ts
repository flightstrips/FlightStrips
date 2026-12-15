import { afterEach, describe, expect, it, vi } from "vitest"
import { loadCoverage, sectorsAt } from "./vatglasses"

const points = [["551500", "-0013000"], ["551500", "0010000"], ["560000", "0010000"]]
const station = { callsign: "EKDK_X_CTR", frequencyKHz: 123450, from: 100, to: 200 }
const position = { pre: ["EKDK"], type: "CTR", frequency: "123.450" }
const signal = new AbortController().signal

afterEach(() => vi.unstubAllGlobals())

describe("VATGlasses coverage", () => {
  it("loads by prefix, matches frequency and suffix, and resolves a staffed split before top-down coverage", async () => {
    const response = {
      positions: { main: position, split: { ...position, frequency: "124.500" } },
      airspace: [{ id: "South", owner: ["split", "main"], sectors: [{ points, min: 95, max: 244 }] }],
    }
    const request = vi.fn(async () => Response.json(response))
    vi.stubGlobal("fetch", request)
    const coverage = await loadCoverage([
      station, { ...station, callsign: "EKDK_Y_CTR", frequencyKHz: 124500 },
      { ...station, callsign: "EKDK_X_APP" }, { ...station, frequencyKHz: 120000 },
    ], signal)
    expect(request).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledWith(expect.stringMatching(/\/data\/ek\.json$/), expect.objectContaining({ referrerPolicy: "no-referrer" }))
    expect(coverage.staffing).toHaveLength(2)
    const at = (level: number, active = [0, 1]) => sectorsAt(coverage, level, active, new Map()).overlay.features
    expect(at(94)).toHaveLength(0)
    expect(at(245)).toHaveLength(0)
    expect(at(95)[0].properties).toMatchObject({ callsign: "EKDK_Y_CTR", detail: "South · FL095–FL244" })
    expect(at(244, [0])[0].properties.callsign).toBe(station.callsign)
    expect(at(100, [])).toHaveLength(0)
    expect(at(100)[0].geometry.coordinates[0]).toEqual([[-1.5, 55.25], [1, 55.25], [1, 56], [-1.5, 55.25]])
  })

  it("uses split region files, flags assumed runways and respects an observed parallel runway", async () => {
    const files: Record<string, unknown> = {
      "positions.json": { positions: { upper: { pre: "EISN", type: "CTR" } } },
      "ownership/default.json": { airspace: { block: "upper" } },
      "airspace.json": {
        airspace: { block: { id: "Test", sectors: [{ points }, { points, runways: [{ icao: "EIDW", runway: ["28", "34"] }] }] } },
        airports: { EIDW: { runways: ["10", "28"] } },
      },
    }
    vi.stubGlobal("fetch", async (url: string) => Response.json(files[url.split("/ei/")[1]]))
    const coverage = await loadCoverage([{ ...station, callsign: "EISN_CTR" }], signal)
    const assumed = sectorsAt(coverage, 0, [0], new Map())
    expect(assumed.assumptions).toEqual(["EIDW 10"])
    expect(assumed.overlay.features).toHaveLength(1)
    const observed = sectorsAt(coverage, 350, [0], new Map([["EIDW", "28L"]]))
    expect(observed.assumptions).toEqual([])
    expect(observed.overlay.features).toHaveLength(2)
    expect(observed.overlay.features.filter(feature => feature.properties.showLabel)).toHaveLength(1)
  })

  it("uses cached regions offline and keeps available coverage when another region fails", async () => {
    const data = { positions: { main: position }, airspace: [{ id: "One", owner: ["main"], sectors: [{ points }] }] }
    const entries = new Map<string, Response>()
    vi.stubGlobal("caches", { open: async () => ({ match: async (url: string) => entries.get(url)?.clone(), put: async (url: string, value: Response) => entries.set(url, value) }) })
    vi.stubGlobal("fetch", async () => Response.json(data))
    await loadCoverage([station], signal)
    vi.stubGlobal("fetch", async () => { throw new Error("offline") })
    const coverage = await loadCoverage([station, { ...station, callsign: "EISN_CTR" }], signal)
    expect(coverage.incomplete).toBe(true)
    expect(coverage.volumes).toHaveLength(1)
  })
})
