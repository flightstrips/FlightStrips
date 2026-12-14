import { useMemo } from "react"
import type { Session } from "@/lib/core-types"
import { holdSnapshotAt, holdSummaries, type HoldDefinition, type HoldSnapshot, type HoldSummary } from "@/lib/holds-api"
import type { SectorPackage } from "@/sector/types"

/** `unavailable`: recorded before hold data was extracted (re-import needed). `none`: no holds in this recording. */
export type HoldDataStatus = "no-session" | "unavailable" | "none" | "ready"

export interface HoldsModel {
  status: HoldDataStatus
  summaries: HoldSummary[]
  /** Snapshots for every hold fix at the (bucketed) playback time. */
  snapshots: HoldSnapshot[]
  /** Hold definitions of the attached sector (empty when none). */
  definitions: HoldDefinition[]
}

const EMPTY: never[] = []
/** Snapshot refresh rate: playback time is bucketed to quarter seconds (matches the 4 Hz throttled clock). */
const BUCKETS_PER_SECOND = 4

/** The sector's holds (SectorPackage.holds is optional and absent on packages imported before hold support). */
export const sectorHolds = (sector: SectorPackage | undefined): HoldDefinition[] | undefined =>
  sector?.holds

/** Old sessions have no `diagnostics.holdMessages` at all; new ones always have a number (possibly 0). */
export function holdDataStatus(session: Session | null): HoldDataStatus {
  if (!session) return "no-session"
  const msgs = (session.diagnostics as { holdMessages?: number } | undefined)?.holdMessages
  return msgs === undefined ? "unavailable" : "ready"
}

/**
 * Hold summaries (once per session) and snapshots (once per time bucket and sector). Failures in the core are
 * contained: the UI shows no holds rather than crashing.
 */
export function useHolds(session: Session | null, time: number, sector: SectorPackage | undefined): HoldsModel {
  const base = holdDataStatus(session)
  const defs = sectorHolds(sector)
  const bucket = Math.floor(time * BUCKETS_PER_SECOND) / BUCKETS_PER_SECOND

  const summaries = useMemo<HoldSummary[]>(() => {
    if (!session || base !== "ready") return EMPTY
    try {
      return holdSummaries(session)
    } catch {
      return EMPTY
    }
  }, [session, base])

  const snapshots = useMemo<HoldSnapshot[]>(() => {
    if (!session || base !== "ready" || summaries.length === 0) return EMPTY
    try {
      return holdSnapshotAt(session, bucket, defs)
    } catch {
      return EMPTY
    }
  }, [session, base, summaries, bucket, defs])

  const status: HoldDataStatus = base === "ready" && summaries.length === 0 ? "none" : base
  return useMemo(() => ({ status, summaries, snapshots, definitions: defs ?? EMPTY }), [status, summaries, snapshots, defs])
}

/** Track ids shown with a "held" ring on the map: aircraft currently in the Hold column of any fix. */
export function heldTrackIds(snapshots: readonly HoldSnapshot[]): Set<string> {
  const out = new Set<string>()
  for (const s of snapshots) for (const a of s.aircraft) if (a.column === "holding") out.add(a.trackId)
  return out
}
