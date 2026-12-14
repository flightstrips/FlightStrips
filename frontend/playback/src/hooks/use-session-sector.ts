import { useCallback, useEffect, useMemo, useState } from "react"
import type { Session } from "@/lib/core-types"
import { baselineAssignments, withBaseline } from "@/lib/baseline-assign"
import { assignProcedures, detectRunwayUse, loadSector, type SessionPrefs } from "@/lib/sector-api"
import type { RunwayOverride, RunwayUsePeriod, SectorPackage, SectorSummary, TrackAssignment } from "@/sector/types"

const EMPTY_OVERRIDES: RunwayOverride[] = []

export function computeAssignments(
  session: Session | null,
  sector: SectorPackage | undefined,
  periods: RunwayUsePeriod[],
  overrides: RunwayOverride[],
): Map<string, TrackAssignment> {
  if (!session) return new Map()
  if (!sector) return baselineAssignments(session)
  try {
    return withBaseline(assignProcedures(session, sector, periods, overrides), session)
  } catch (err) {
    console.error("Procedure assignment failed", err)
    return baselineAssignments(session)
  }
}

export interface SessionSectorApi {
  sector: SectorPackage | undefined
  /** Attached package is being read from storage. */
  sectorLoading: boolean
  periods: RunwayUsePeriod[]
  assignments: Map<string, TrackAssignment>
  overrides: RunwayOverride[]
  /** Attach a package ("" = none). */
  attach: (id: string) => void
  setOverride: (airport: string, departure: boolean, runway: string) => void
  resetOverride: (airport: string, departure: boolean) => void
}

interface Args {
  session: Session | null
  prefs: SessionPrefs
  prefsLoaded: boolean
  patchPrefs: (p: Partial<SessionPrefs>) => void
  /** Newest first, null while loading. */
  sectors: SectorSummary[] | null
  /** The listing failed: the list is unreliable, so no attach/repair decision is made from it. */
  listError?: string | null
}

/**
 * The package that best fits a session: the one whose airports appear most often as a filed departure or destination.
 * Ties, and sessions that match no package, go to the newest (the list is newest first).
 */
export function bestSectorFor(session: Pick<Session, "tracks">, sectors: readonly Pick<SectorSummary, "id" | "airports">[]): string | undefined {
  if (sectors.length === 0) return undefined
  const uses = new Map<string, number>()
  for (const t of session.tracks) {
    for (const icao of [t.flightPlan?.departure, t.flightPlan?.destination]) {
      if (icao) uses.set(icao.toUpperCase(), (uses.get(icao.toUpperCase()) ?? 0) + 1)
    }
  }
  let best = sectors[0].id
  let bestScore = 0
  for (const s of sectors) {
    let score = 0
    for (const a of s.airports ?? []) score += uses.get(a.toUpperCase()) ?? 0
    if (score > bestScore) {
      best = s.id
      bestScore = score
    }
  }
  return best
}

/**
 * Attaches a sector package to the session (auto-attaching the best-matching one if the session has none), loads it,
 * detects runway use and computes SID/STAR assignments. Overrides recompute assignments immediately (pure, memoised).
 */
export function useSessionSector({ session, prefs, prefsLoaded, patchPrefs, sectors, listError }: Args): SessionSectorApi {
  const sectorId = prefs.sectorId
  const overrides = prefs.runwayOverrides ?? EMPTY_OVERRIDES

  // Auto-attach only when the session has made no choice yet (undefined): the package covering the session's airports,
  // else the newest. A link to a deleted package is repaired to "" (explicit none, falls back to filed routes), never
  // silently to another package. While the listing is failing or unknown nothing is decided, so a saved attachment is
  // never wiped by a storage hiccup.
  useEffect(() => {
    if (!session || !prefsLoaded || !sectors || listError) return
    if (sectorId === undefined) {
      const best = bestSectorFor(session, sectors)
      if (best) patchPrefs({ sectorId: best })
    } else if (sectorId !== "" && !sectors.some((s) => s.id === sectorId)) {
      patchPrefs({ sectorId: "" })
    }
  }, [session, prefsLoaded, sectors, listError, sectorId, patchPrefs])

  const wantedId = session && prefsLoaded && sectorId ? sectorId : undefined
  // Reimporting the same files replaces the package under the same id.
  const importedAt = sectors?.find((s) => s.id === wantedId)?.importedAt
  const [loaded, setLoaded] = useState<{ id: string; importedAt: number | undefined; pkg: SectorPackage | undefined } | null>(null)
  useEffect(() => {
    if (!wantedId) return
    let cancelled = false
    Promise.resolve(loadSector(wantedId)).then(
      (pkg) => !cancelled && setLoaded({ id: wantedId, importedAt, pkg }),
      () => !cancelled && setLoaded({ id: wantedId, importedAt, pkg: undefined }),
    )
    return () => {
      cancelled = true
    }
  }, [wantedId, importedAt])
  const attached = loaded?.id === wantedId && loaded?.importedAt === importedAt ? loaded : null
  const sector = wantedId ? attached?.pkg : undefined
  const sectorLoading = !!wantedId && !attached

  // Overrides naming a runway the attached package does not have (after changing sector) are dropped.
  useEffect(() => {
    if (!sector || !prefsLoaded || overrides.length === 0) return
    const has = (airport: string, runway: string) =>
      sector.runways.some((r) => r.airport === airport && r.designator === runway) ||
      sector.procedures.some((p) => p.airport === airport && p.runway === runway)
    const kept = overrides.filter((o) => has(o.airport, o.runway))
    if (kept.length !== overrides.length) patchPrefs({ runwayOverrides: kept })
  }, [sector, prefsLoaded, overrides, patchPrefs])

  const periods = useMemo(() => {
    if (!session || !sector || !prefsLoaded) return []
    try {
      return detectRunwayUse(session, sector)
    } catch (err) {
      console.error("Runway detection failed", err)
      return []
    }
  }, [session, sector, prefsLoaded])

  // Without a sector (including while prefs load) this is the cheap filed-route baseline; the heavy path needs `sector`.
  const assignments = useMemo(() => computeAssignments(session, sector, periods, overrides), [session, sector, periods, overrides])

  const attach = useCallback((id: string) => patchPrefs({ sectorId: id }), [patchPrefs])
  const setOverride = useCallback(
    (airport: string, departure: boolean, runway: string) => {
      const rest = overrides.filter((o) => !(o.airport === airport && o.departure === departure))
      patchPrefs({ runwayOverrides: [...rest, { airport, departure, runway }] })
    },
    [overrides, patchPrefs],
  )
  const resetOverride = useCallback(
    (airport: string, departure: boolean) =>
      patchPrefs({ runwayOverrides: overrides.filter((o) => !(o.airport === airport && o.departure === departure)) }),
    [overrides, patchPrefs],
  )

  return { sector, sectorLoading, periods, assignments, overrides, attach, setOverride, resetOverride }
}
