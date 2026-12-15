import { describe, expect, it } from 'vitest'
import { NONE_VALUE, compareTracks, emptyFilter, facets, isFilterActive, matchesFilter } from './filter'
import type { ProcedureAssignment, TrackAssignment } from './types'

const proc = (kind: 'SID' | 'STAR', name: string | undefined, source: ProcedureAssignment['source']): ProcedureAssignment => ({
  kind,
  airport: 'EKCH',
  name,
  source,
  procedureId: name ? `${kind}:EKCH:22R:${name}` : undefined,
})

const A: TrackAssignment = { trackId: 'a', departure: 'EKCH', destination: 'ENGM', sid: proc('SID', 'LANGO2C', 'inferred') }
const B: TrackAssignment = { trackId: 'b', departure: 'EKCH', destination: 'EGLL', sid: proc('SID', 'BETUD2C', 'filed') }
const C: TrackAssignment = { trackId: 'c', departure: 'EKCH', destination: 'ESSA', sid: proc('SID', undefined, 'unknown') }
const D: TrackAssignment = { trackId: 'd', departure: 'ENGM', destination: 'EKCH', star: proc('STAR', 'ERNOV4C', 'inferred') }
const E: TrackAssignment = { trackId: 'e' }
const ALL = [A, B, C, D, E]

describe('matchesFilter', () => {
  it('empty filter matches everything (including a missing assignment)', () => {
    const f = emptyFilter()
    expect(f.mode).toBe('hide')
    expect(isFilterActive(f)).toBe(false)
    expect(ALL.every((a) => matchesFilter(a, f))).toBe(true)
    expect(matchesFilter(undefined, f)).toBe(true)
  })

  it('ANDs criteria and ORs values within a criterion', () => {
    const f = { ...emptyFilter(), departures: ['EKCH'], sids: ['LANGO2C', 'BETUD2C'] }
    expect(ALL.filter((a) => matchesFilter(a, f)).map((a) => a.trackId)).toEqual(['a', 'b'])
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), destinations: ['EKCH'] })).map((a) => a.trackId)).toEqual(['d'])
  })

  it('"(none)" matches unknown or absent procedures', () => {
    const f = { ...emptyFilter(), sids: [NONE_VALUE] }
    expect(ALL.filter((a) => matchesFilter(a, f)).map((a) => a.trackId)).toEqual(['c', 'd', 'e'])
    expect(matchesFilter(undefined, f)).toBe(true)
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), stars: [NONE_VALUE] })).map((a) => a.trackId)).toEqual(['a', 'b', 'c', 'e'])
  })

  it('filters by source; flights without any procedure count as unknown', () => {
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), sources: ['filed'] })).map((a) => a.trackId)).toEqual(['b'])
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), sources: ['unknown'] })).map((a) => a.trackId)).toEqual(['c', 'e'])
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), sources: ['inferred', 'filed'] })).map((a) => a.trackId)).toEqual(['a', 'b', 'd'])
  })
})

describe('facets', () => {
  it('counts values sorted by count desc (ties alphabetical)', () => {
    const f = facets(ALL)
    expect(f.departures).toEqual([{ value: 'EKCH', count: 3 }, { value: NONE_VALUE, count: 1 }, { value: 'ENGM', count: 1 }])
    expect(f.destinations.map((x) => x.value)).toEqual([NONE_VALUE, 'EGLL', 'EKCH', 'ENGM', 'ESSA'])
    expect(f.sids).toEqual([
      { value: NONE_VALUE, count: 3 },
      { value: 'BETUD2C', count: 1 },
      { value: 'LANGO2C', count: 1 },
    ])
    expect(f.stars).toEqual([{ value: NONE_VALUE, count: 4 }, { value: 'ERNOV4C', count: 1 }])
    expect(f.sources).toEqual([{ value: 'unknown', count: 2 }, { value: 'filed', count: 1 }, { value: 'inferred', count: 2 }].sort((x, y) => y.count - x.count || x.value.localeCompare(y.value)))
  })

  it('offers "(none)" for departures/destinations and it round-trips through matchesFilter', () => {
    const f = facets(ALL)
    expect(f.departures.find((x) => x.value === NONE_VALUE)?.count).toBe(1)
    expect(f.destinations.find((x) => x.value === NONE_VALUE)?.count).toBe(1)
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), departures: [NONE_VALUE] })).map((a) => a.trackId)).toEqual(['e'])
    expect(ALL.filter((a) => matchesFilter(a, { ...emptyFilter(), destinations: [NONE_VALUE] })).map((a) => a.trackId)).toEqual(['e'])
  })

  it('accepts a Map', () => {
    expect(facets(new Map(ALL.map((a) => [a.trackId, a]))).departures[0]).toEqual({ value: 'EKCH', count: 3 })
  })
})

describe('compareTracks', () => {
  const rows = [
    { trackId: 'a', callsign: 'SAS1', altitude: 3000 },
    { trackId: 'b', callsign: 'DLH2', altitude: 10000 },
    { trackId: 'c', callsign: 'AAL3', altitude: undefined },
    { trackId: 'e', callsign: 'BAW5' },
  ]
  const map = new Map(ALL.map((a) => [a.trackId, a]))
  const sorted = (key: Parameters<typeof compareTracks>[0], dir: 'asc' | 'desc', first?: (id: string) => number | undefined) =>
    [...rows].sort(compareTracks(key, dir, map, first)).map((r) => r.trackId)

  it('sorts by callsign and altitude with missing values last in both directions', () => {
    expect(sorted('callsign', 'asc')).toEqual(['c', 'e', 'b', 'a'])
    expect(sorted('callsign', 'desc')).toEqual(['a', 'b', 'e', 'c'])
    expect(sorted('altitude', 'asc')).toEqual(['a', 'b', 'c', 'e'])
    expect(sorted('altitude', 'desc')).toEqual(['b', 'a', 'c', 'e'])
  })

  it('sorts by assignments (unknown/none last) and first-seen', () => {
    expect(sorted('sid', 'asc')).toEqual(['b', 'a', 'c', 'e'])
    expect(sorted('sid', 'desc')).toEqual(['a', 'b', 'c', 'e'])
    expect(sorted('destination', 'asc')).toEqual(['b', 'a', 'c', 'e'])
    const seen: Record<string, number> = { a: 30, b: 10, c: 20 }
    expect(sorted('firstSeen', 'asc', (id) => seen[id])).toEqual(['b', 'c', 'a', 'e'])
  })
})

describe('procedure id filters', () => {
  // ESE name is truncated (ODON1C) while the filed name differs (ODDON1C); the id is what identifies the procedure.
  const truncated: TrackAssignment = {
    trackId: 't',
    departure: 'EKCH',
    sid: { kind: 'SID', airport: 'EKCH', name: 'ODDON1C', procedureId: 'SID:EKCH:22R:ODON1C', source: 'filed' },
  }
  const other: TrackAssignment = { trackId: 'o', sid: proc('SID', 'LANGO2C', 'filed') }

  it('matches by procedure identity even when the display name differs', () => {
    const f = { ...emptyFilter(), sidIds: ['SID:EKCH:22R:ODON1C'] }
    expect(isFilterActive(f)).toBe(true)
    expect(matchesFilter(truncated, f)).toBe(true)
    expect(matchesFilter(other, f)).toBe(false)
    // name facet alone would not have matched the ESE name
    expect(matchesFilter(truncated, { ...emptyFilter(), sids: ['ODON1C'] })).toBe(false)
  })

  it('ORs SID and STAR ids, ignores unknown procedures, ANDs with other criteria', () => {
    const f = { ...emptyFilter(), sidIds: [A.sid!.procedureId!], starIds: [D.star!.procedureId!] }
    expect(ALL.filter((a) => matchesFilter(a, f)).map((a) => a.trackId)).toEqual(['a', 'd'])
    expect(matchesFilter(C, { ...emptyFilter(), sidIds: ['undefined'] })).toBe(false)
    expect(ALL.filter((a) => matchesFilter(a, { ...f, departures: ['EKCH'] })).map((a) => a.trackId)).toEqual(['a'])
    expect(matchesFilter(undefined, f)).toBe(false)
  })

  it('facets count procedure ids', () => {
    const f = facets([A, A, B, D])
    expect(f.sidIds).toEqual([
      { value: A.sid!.procedureId, count: 2 },
      { value: B.sid!.procedureId, count: 1 },
    ])
    expect(f.starIds).toEqual([{ value: D.star!.procedureId, count: 1 }])
  })
})
