import { describe, expect, it } from "vitest"
import { activeRunways } from "@/lib/active-runways"
import type { RunwayUsePeriod } from "@/sector/types"

// Synthetic data: EKXX, EKYY and EKZZ are invented.
const per = (airport: string, runway: string, departure: boolean, movements: number | undefined, source: RunwayUsePeriod["source"] = "detected"): RunwayUsePeriod => ({
  airport,
  runway,
  departure,
  from: 0,
  to: 100,
  source,
  movements,
})

describe("activeRunways", () => {
  it("uses detected periods with movements, per direction", () => {
    const r = activeRunways([per("EKXX", "22L", false, 5), per("EKXX", "22R", true, 3), per("EKXX", "04L", true, 0)], { activeRunways: [] }, [])
    expect(r).toEqual([{ airport: "EKXX", departure: ["22R"], arrival: ["22L"], source: { departure: { "22R": "detected" }, arrival: { "22L": "detected" } } }])
  })

  it("falls back to .rwy entries only for a direction without detection", () => {
    const rwy = [
      { airport: "EKXX", runway: "09", departure: true },
      { airport: "EKXX", runway: "27", departure: false },
      { airport: "EKYY", runway: "09", departure: true },
    ]
    const r = activeRunways([per("EKXX", "22L", false, 2)], { activeRunways: rwy }, [])
    expect(r.map((a) => [a.airport, a.departure, a.arrival])).toEqual([
      ["EKXX", ["09"], ["22L"]],
      ["EKYY", ["09"], []],
    ])
    expect(r[0].source.departure).toEqual({ "09": "rwy-file" })
    expect(r[0].source.arrival).toEqual({ "22L": "detected" })
  })

  it("always includes manual overrides, which win the source", () => {
    const r = activeRunways([per("EKXX", "22L", true, 2)], { activeRunways: [] }, [
      { airport: "EKXX", runway: "22L", departure: true },
      { airport: "EKZZ", runway: "18", departure: false },
    ])
    expect(r.find((a) => a.airport === "EKXX")?.source.departure).toEqual({ "22L": "manual" })
    expect(r.find((a) => a.airport === "EKZZ")?.arrival).toEqual(["18"])
  })

  it("ignores rwy-file and zero-movement periods and omits airports with nothing", () => {
    expect(activeRunways([per("EKXX", "22L", true, undefined), per("EKXX", "22R", true, 4, "rwy-file")], undefined, [])).toEqual([])
  })
})
