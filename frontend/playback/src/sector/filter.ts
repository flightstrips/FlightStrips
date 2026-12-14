/** Traffic filter, facets and sorting over SID/STAR assignments. Pure and Node-runnable. */
import type { AssignmentSource, TrackAssignment, TrafficFilter, TrafficSortKey } from './types.ts'

/** Facet/filter value for "no procedure" (unknown, or not applicable). */
export const NONE_VALUE = '(none)'

export function emptyFilter(): TrafficFilter {
  return { departures: [], destinations: [], sids: [], stars: [], sources: [], mode: 'hide' }
}

export function isFilterActive(f: TrafficFilter): boolean {
  return (
    f.departures.length + f.destinations.length + f.sids.length + f.stars.length + f.sources.length + (f.sidIds?.length ?? 0) + (f.starIds?.length ?? 0) > 0
  )
}

/** Procedure id of an assignment's SID/STAR; undefined when unknown or absent. */
export function procedureIdOf(a: TrackAssignment | undefined, kind: 'sid' | 'star'): string | undefined {
  const p = a?.[kind]
  return p && p.source !== 'unknown' ? p.procedureId : undefined
}

/** Display value of the SID/STAR of an assignment; NONE_VALUE when unknown or absent. */
export function procedureValue(a: TrackAssignment | undefined, kind: 'sid' | 'star'): string {
  const p = a?.[kind]
  return p && p.source !== 'unknown' && p.name ? p.name : NONE_VALUE
}

function sourcesOf(a: TrackAssignment | undefined): AssignmentSource[] {
  const out: AssignmentSource[] = []
  if (a?.sid) out.push(a.sid.source)
  if (a?.star && a.star.source !== out[0]) out.push(a.star.source)
  return out.length > 0 ? out : ['unknown']
}

/** Empty arrays impose no constraint; the criteria are ANDed, values within one criterion are ORed. */
export function matchesFilter(a: TrackAssignment | undefined, f: TrafficFilter): boolean {
  if (f.departures.length > 0 && !f.departures.includes(a?.departure ?? NONE_VALUE)) return false
  if (f.destinations.length > 0 && !f.destinations.includes(a?.destination ?? NONE_VALUE)) return false
  if (f.sids.length > 0 && !f.sids.includes(procedureValue(a, 'sid'))) return false
  if (f.stars.length > 0 && !f.stars.includes(procedureValue(a, 'star'))) return false
  const sidIds = f.sidIds ?? []
  const starIds = f.starIds ?? []
  if (sidIds.length > 0 || starIds.length > 0) {
    const sid = procedureIdOf(a, 'sid')
    const star = procedureIdOf(a, 'star')
    const onSid = sid !== undefined && sidIds.includes(sid)
    const onStar = star !== undefined && starIds.includes(star)
    if (!onSid && !onStar) return false
  }
  if (f.sources.length > 0 && !sourcesOf(a).some((s) => f.sources.includes(s))) return false
  return true
}

export interface FacetValue<T extends string = string> {
  value: T
  count: number
}

export interface Facets {
  departures: FacetValue[]
  destinations: FacetValue[]
  sids: FacetValue[]
  stars: FacetValue[]
  /** Optional: counts per procedure id (SIDs / STARs with a known procedure only). */
  sidIds?: FacetValue[]
  starIds?: FacetValue[]
  sources: FacetValue<AssignmentSource>[]
}

function tally<T extends string>(counts: Map<T, number>): FacetValue<T>[] {
  return [...counts]
    .map(([value, count]) => ({ value, count }))
    .sort((a, b) => b.count - a.count || a.value.localeCompare(b.value))
}

/** Counts per value over all tracks; `(none)` counts tracks without a (known) value. */
export function facets(assignments: Iterable<TrackAssignment> | Map<string, TrackAssignment>): Facets {
  const list: Iterable<TrackAssignment> = assignments instanceof Map ? assignments.values() : assignments
  const dep = new Map<string, number>()
  const dst = new Map<string, number>()
  const sid = new Map<string, number>()
  const star = new Map<string, number>()
  const sidId = new Map<string, number>()
  const starId = new Map<string, number>()
  const src = new Map<AssignmentSource, number>()
  const bump = <K>(m: Map<K, number>, k: K) => m.set(k, (m.get(k) ?? 0) + 1)
  for (const a of list) {
    bump(dep, a.departure ?? NONE_VALUE)
    bump(dst, a.destination ?? NONE_VALUE)
    bump(sid, procedureValue(a, 'sid'))
    bump(star, procedureValue(a, 'star'))
    const si = procedureIdOf(a, 'sid')
    if (si) bump(sidId, si)
    const ti = procedureIdOf(a, 'star')
    if (ti) bump(starId, ti)
    for (const s of new Set(sourcesOf(a))) bump(src, s)
  }
  return { departures: tally(dep), destinations: tally(dst), sids: tally(sid), stars: tally(star), sidIds: tally(sidId), starIds: tally(starId), sources: tally(src) }
}

export interface SortRow {
  trackId: string
  callsign: string
  altitude?: number
}

/**
 * Comparator for traffic rows. Rows without a value for the key always sort last (both directions).
 * `firstSeen` maps a trackId to the track's first report time.
 */
export function compareTracks<R extends SortRow>(
  key: TrafficSortKey,
  dir: 'asc' | 'desc',
  assignments: ReadonlyMap<string, TrackAssignment> | undefined,
  firstSeen?: (trackId: string) => number | undefined,
): (a: R, b: R) => number {
  const sign = dir === 'asc' ? 1 : -1
  const value = (r: R): string | number | undefined => {
    const a = assignments?.get(r.trackId)
    switch (key) {
      case 'callsign':
        return r.callsign
      case 'departure':
        return a?.departure
      case 'destination':
        return a?.destination
      case 'sid': {
        const v = procedureValue(a, 'sid')
        return v === NONE_VALUE ? undefined : v
      }
      case 'star': {
        const v = procedureValue(a, 'star')
        return v === NONE_VALUE ? undefined : v
      }
      case 'altitude':
        return r.altitude
      case 'firstSeen':
        return firstSeen?.(r.trackId)
    }
  }
  return (a, b) => {
    const va = value(a)
    const vb = value(b)
    if (va === undefined && vb === undefined) return a.callsign.localeCompare(b.callsign) || a.trackId.localeCompare(b.trackId)
    if (va === undefined) return 1
    if (vb === undefined) return -1
    let c = 0
    if (typeof va === 'number' && typeof vb === 'number') c = va - vb
    else c = String(va).localeCompare(String(vb), 'en', { numeric: true })
    if (c !== 0) return c * sign
    return a.callsign.localeCompare(b.callsign) || a.trackId.localeCompare(b.trackId)
  }
}
