import type { Session } from "@/lib/core-types"
import type { ProcedureAssignment, TrackAssignment } from "@/sector/types"

/** Procedure-looking route token: 3-6 letters, a digit, an optional letter (e.g. LANGO2C). Airways (UN872, L123) do not match. */
const PROC_RE = /^[A-Z]{3,6}\d[A-Z]?$/

function filed(kind: "SID" | "STAR", airport: string, name: string): ProcedureAssignment {
  return { kind, airport, name, source: "filed" }
}

/**
 * Assignments without a sector package: departure/destination come from the flight plan; SID/STAR are only
 * what the filed route literally names (first token after DEP / last token before DEST). Always source "filed".
 */
export function baselineAssignments(session: Session | null): Map<string, TrackAssignment> {
  const out = new Map<string, TrackAssignment>()
  if (!session) return out
  for (const t of session.tracks) {
    const fp = t.flightPlan
    const a: TrackAssignment = {
      trackId: t.id,
      departure: fp?.departure?.toUpperCase() || undefined,
      destination: fp?.destination?.toUpperCase() || undefined,
    }
    const tokens = (fp?.route ?? "").toUpperCase().split(/\s+/).filter(Boolean)
    const first = tokens[0]
    const last = tokens[tokens.length - 1]
    if (a.departure && first && PROC_RE.test(first)) a.sid = filed("SID", a.departure, first)
    if (a.destination && last && last !== first && PROC_RE.test(last)) a.star = filed("STAR", a.destination, last)
    out.set(t.id, a)
  }
  return out
}

/** Fill departure/destination from flight plans where the core left them out, and ensure every track has an entry. */
export function withBaseline(core: Map<string, TrackAssignment>, session: Session): Map<string, TrackAssignment> {
  const base = baselineAssignments(session)
  const out = new Map<string, TrackAssignment>()
  for (const [id, b] of base) {
    const c = core.get(id)
    out.set(id, c ? { ...c, departure: c.departure ?? b.departure, destination: c.destination ?? b.destination } : b)
  }
  return out
}
