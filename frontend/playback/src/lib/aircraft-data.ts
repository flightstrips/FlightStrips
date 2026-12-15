/** Lazy lookups for the generated airport and airline tables (separate chunks; see scripts/generate-aircraft-data.mjs). */

/** ICAO -> [lat, lon, name] from OurAirports (public domain). */
export type AirportTable = Readonly<Record<string, readonly [number, number, string]>>
/** ICAO -> [IATA, name, telephony]. */
export type AirlineTable = Readonly<Record<string, readonly [string, string, string]>>

export interface AirportInfo {
  icao: string
  lat: number
  lon: number
  name: string
}

export interface AirlineInfo {
  icao: string
  iata: string
  name: string
  telephony: string
}

export function airlineLogoUrl(iata: string): string {
  return `https://images.kiwi.com/airlines/64x64/${encodeURIComponent(iata)}.png`
}

let airports: Promise<AirportTable> | undefined
let airlines: Promise<AirlineTable> | undefined

export function loadAirports(): Promise<AirportTable> {
  airports ??= import("@/data/airports.json")
    .then((m) => m.default as unknown as AirportTable)
    .catch((e) => {
      airports = undefined
      throw e
    })
  return airports
}

export function loadAirlines(): Promise<AirlineTable> {
  airlines ??= import("@/data/airlines.json")
    .then((m) => m.default as unknown as AirlineTable)
    .catch((e) => {
      airlines = undefined
      throw e
    })
  return airlines
}

export async function lookupAirport(icao: string | undefined): Promise<AirportInfo | undefined> {
  const key = icao?.trim().toUpperCase()
  if (!key || !/^[A-Z]{4}$/.test(key)) return undefined
  const row = (await loadAirports())[key]
  return row ? { icao: key, lat: row[0], lon: row[1], name: row[2] } : undefined
}

export async function lookupAirline(prefix: string | undefined): Promise<AirlineInfo | undefined> {
  const key = prefix?.trim().toUpperCase()
  if (!key) return undefined
  const row = (await loadAirlines())[key]
  return row ? { icao: key, iata: row[0], name: row[1], telephony: row[2] } : undefined
}

/** "Copenhagen Kastrup Airport" -> "Copenhagen Kastrup". */
export function shortAirportName(name: string): string {
  return name.replace(/\b(international\s+)?airport\b/gi, "").replace(/\s{2,}/g, " ").trim() || name
}
