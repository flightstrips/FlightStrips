import { useEffect, useMemo, useState } from "react"
import type { Session } from "@/lib/core-types"
import { loadAirports, type AirportTable } from "@/lib/aircraft-data"
import type { detectMovements } from "@/lib/sector-api"
import type { SectorPackage } from "@/sector/types"
import { buildContextData, type SepContextData } from "@/separation/aerodrome"

export interface SeparationContext {
  data: SepContextData
  /** Changes whenever the data may have changed (sector attached, airport table loaded). */
  key: string
}

/**
 * Inputs the airborne classifier and the aerodrome exclusion need: detected takeoffs/landings and aerodrome elevations
 * (attached sector), aerodrome positions (bundled airport table). Null until the airport table has loaded
 * (or failed to), so a scan never starts on half the data.
 */
export function useSeparationContext(
  session: Session | null,
  sector: SectorPackage | undefined,
  /** Movements already detected for (session, sector) by the caller; shared so the main thread computes them once. */
  detected: ReturnType<typeof detectMovements> | undefined,
  /** false while the session prefs / attached sector are still resolving: returns null so only one scan runs. */
  ready = true,
): SeparationContext | null {
  const [airports, setAirports] = useState<AirportTable | null | undefined>(undefined)
  useEffect(() => {
    let cancelled = false
    loadAirports().then(
      (t) => !cancelled && setAirports(t),
      () => !cancelled && setAirports(null),
    )
    return () => {
      cancelled = true
    }
  }, [])
  return useMemo(() => {
    if (!session || airports === undefined || !ready) return null
    const data = buildContextData(session.tracks, {
      movements: detected?.byTrack,
      elevations: detected?.elevations,
      airports: airports
        ? (icao) => {
            const a = airports[icao]
            return a ? { lat: a[0], lon: a[1] } : undefined
          }
        : undefined,
    })
    return { data, key: `${sector?.id ?? "none"}|${sector?.importedAt ?? ""}|${airports ? "airports" : "no-airports"}` }
  }, [session, sector, airports, detected, ready])
}
