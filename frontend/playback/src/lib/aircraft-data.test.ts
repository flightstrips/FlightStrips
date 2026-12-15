import { describe, expect, it } from "vitest"
import { loadAirports, lookupAirline, lookupAirport, shortAirportName } from "./aircraft-data"

describe("lazy airport and airline lookup", () => {
  it("loads the table once on first use and resolves names and positions", async () => {
    expect(loadAirports()).toBe(loadAirports())
    const a = await lookupAirport("ekch")
    expect(a?.name).toMatch(/Copenhagen/)
    expect(a?.lat).toBeCloseTo(55.6, 0)
    expect(a?.lon).toBeCloseTo(12.6, 0)
  })
  it("returns undefined for unknown or malformed codes", async () => {
    expect(await lookupAirport("ZZZZ")).toBeUndefined()
    expect(await lookupAirport("EK")).toBeUndefined()
    expect(await lookupAirport(undefined)).toBeUndefined()
  })
  it("looks up airlines by ICAO prefix", async () => {
    expect(await lookupAirline("DLH")).toEqual({ icao: "DLH", iata: "LH", name: "Lufthansa", telephony: "LUFTHANSA" })
    expect(await lookupAirline("QQQ")).toBeUndefined()
  })
  it("drops the word airport from display names", () => {
    expect(shortAirportName("Copenhagen Kastrup Airport")).toBe("Copenhagen Kastrup")
    expect(shortAirportName("Frankfurt am Main International Airport")).toBe("Frankfurt am Main")
    expect(shortAirportName("Airport")).toBe("Airport")
  })
})
