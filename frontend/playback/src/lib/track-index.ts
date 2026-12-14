import type { AircraftTrack, Session } from "@/lib/core-types"

export interface TrackEntry {
  id: string
  callsign: string
  upper: string
  start: number
  end: number
  pointCount: number
}

export interface TrackIndex {
  entries: TrackEntry[]
  byId: Map<string, AircraftTrack>
}

export function trackSpan(track: AircraftTrack): { start: number; end: number } {
  const pts = track.points
  const start = pts.length ? pts[0].time : 0
  const last = pts.length ? pts[pts.length - 1].time : start
  return { start, end: Math.max(last, track.endTime ?? last) }
}

export function buildTrackIndex(session: Session | null): TrackIndex {
  const entries: TrackEntry[] = []
  const byId = new Map<string, AircraftTrack>()
  if (session) {
    for (const t of session.tracks) {
      const { start, end } = trackSpan(t)
      byId.set(t.id, t)
      entries.push({
        id: t.id,
        callsign: t.callsign,
        upper: t.callsign.toUpperCase(),
        start,
        end,
        pointCount: t.points.length,
      })
    }
    entries.sort((a, b) => a.callsign.localeCompare(b.callsign, undefined, { numeric: true }))
  }
  return { entries, byId }
}

/** Callsign search: prefix matches rank above substring matches. Whitespace-insensitive, case-insensitive. */
export function searchTracks(index: TrackIndex, query: string, limit = 200): { results: TrackEntry[]; total: number } {
  const q = query.replace(/\s+/g, "").toUpperCase()
  if (!q) return { results: [], total: 0 }
  const prefix: TrackEntry[] = []
  const contains: TrackEntry[] = []
  for (const e of index.entries) {
    const u = e.upper.replace(/\s+/g, "")
    if (u.startsWith(q)) prefix.push(e)
    else if (u.includes(q)) contains.push(e)
  }
  const all = prefix.concat(contains)
  return { results: all.slice(0, limit), total: all.length }
}

/** Time of the earliest position report, or null when the session has none. Used so a session opens on traffic, not on an empty map. */
export function firstReportTime(session: Session): number | null {
  let first = Infinity
  for (const t of session.tracks) {
    if (t.points.length && t.points[0].time < first) first = t.points[0].time
  }
  return Number.isFinite(first) ? first : null
}
