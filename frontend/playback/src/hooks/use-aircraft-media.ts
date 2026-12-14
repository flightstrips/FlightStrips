import { useEffect, useMemo, useState } from "react"
import { airlinePrefix } from "@/lib/aircraft-info"
import { lookupAirline, lookupAirport, type AirlineInfo, type AirportInfo } from "@/lib/aircraft-data"
import { cachedPhoto, fetchAircraftPhoto, type AircraftPhoto, type PhotoResult } from "@/lib/photo"
import type { SectorPackage } from "@/sector/types"

export type PhotoState =
  | { status: "idle" }
  | { status: "loading" }
  | { status: "none" }
  | { status: "ready"; photo: AircraftPhoto }

/**
 * Planespotters photo for a registration. `enabled = false` (the "Load aircraft photos" setting) or no registration
 * means no request at all. The request is aborted when the registration changes or the card goes away.
 */
export function useAircraftPhoto(registration: string | undefined, enabled: boolean): PhotoState {
  const [fetched, setFetched] = useState<{ reg: string; result: PhotoResult | "error" } | null>(null)

  useEffect(() => {
    if (!enabled || !registration || cachedPhoto(registration)) return
    const ac = new AbortController()
    fetchAircraftPhoto(registration, ac.signal).then(
      (result) => !ac.signal.aborted && setFetched({ reg: registration, result }),
      () => !ac.signal.aborted && setFetched({ reg: registration, result: "error" }),
    )
    return () => ac.abort()
  }, [registration, enabled])

  if (!enabled || !registration) return { status: "idle" }
  const result = cachedPhoto(registration) ?? (fetched?.reg === registration ? fetched.result : undefined)
  if (!result) return { status: "loading" }
  if (result === "error" || result.status === "none") return { status: "none" }
  return { status: "ready", photo: result.photo }
}

export interface AirportView {
  icao?: string
  name?: string
  lat?: number
  lon?: number
}

/**
 * Airport name and position. The position comes from the attached sector when it has the airport, else from the
 * bundled OurAirports table (lazy chunk); the name always comes from that table.
 */
export function useAirport(icao: string | undefined, sector: SectorPackage | undefined): AirportView {
  const code = icao?.trim().toUpperCase()
  const [found, setFound] = useState<{ code: string; info?: AirportInfo } | null>(null)
  useEffect(() => {
    if (!code) return
    let cancelled = false
    lookupAirport(code).then(
      (info) => !cancelled && setFound({ code, info }),
      () => !cancelled && setFound({ code }),
    )
    return () => {
      cancelled = true
    }
  }, [code])

  const sectorPoint = useMemo(
    () => (sector && code ? sector.navPoints.find((p) => p.kind === "airport" && p.name.toUpperCase() === code) : undefined),
    [sector, code],
  )
  if (!code) return {}
  const info = found?.code === code ? found.info : undefined
  return {
    icao: code,
    name: info?.name,
    lat: sectorPoint?.lat ?? info?.lat,
    lon: sectorPoint?.lon ?? info?.lon,
  }
}

/** Airline name, telephony and IATA code for a callsign (local lazy table; no network). */
export function useAirline(callsign: string): AirlineInfo | undefined {
  const prefix = airlinePrefix(callsign)
  const [found, setFound] = useState<{ prefix: string; info?: AirlineInfo } | null>(null)
  useEffect(() => {
    if (!prefix) return
    let cancelled = false
    lookupAirline(prefix).then(
      (info) => !cancelled && setFound({ prefix, info }),
      () => !cancelled && setFound({ prefix }),
    )
    return () => {
      cancelled = true
    }
  }, [prefix])
  return prefix && found?.prefix === prefix ? found.info : undefined
}
