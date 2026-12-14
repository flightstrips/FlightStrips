import { describe, expect, it } from 'vitest'
import { parseCoord } from './geo'
import { SectorImportError, parseSectorFiles, selectFileSet } from './parser'
import { ESE, RWY, SCT, makeSector } from './testFixtures'
import { createAirspaceFilter, scopeAirspace } from '../separation/airspace'
import { ac } from '../separation/testUtil'

describe('parseCoord', () => {
  it('parses N/E and S/W with fractional seconds', () => {
    expect(parseCoord('N056.18.00.061')).toBeCloseTo(56 + 18 / 60 + 0.061 / 3600, 9)
    expect(parseCoord('E010.37.08.428')).toBeCloseTo(10 + 37 / 60 + 8.428 / 3600, 9)
    expect(parseCoord('S033.30.00.000')).toBeCloseTo(-33.5, 9)
    expect(parseCoord('W070.30.00.000')).toBeCloseTo(-70.5, 9)
  })
  it('rejects junk', () => {
    expect(parseCoord('COLOR_SID')).toBeNaN()
    expect(parseCoord('N56.18')).toBeNaN()
  })
})

describe('parseSectorFiles', () => {
  const pkg = makeSector()

  it('reads nav points of every kind, including S/W coordinates, with CRLF input', () => {
    const kinds = new Set(pkg.navPoints.map((p) => p.kind))
    expect([...kinds].sort()).toEqual(['airport', 'fix', 'ndb', 'vor'])
    const ndb = pkg.navPoints.find((p) => p.name === 'NNN')!
    expect(ndb.lat).toBeCloseTo(-33.5)
    expect(ndb.lon).toBeCloseTo(-70.5)
    expect(pkg.name).toBe('Test Sector 2611/1-1 EKXX')
    expect(pkg.airac).toBe('2611/1-1')
    expect(pkg.files).toEqual(['test.sct', 'test.ese', 'test.rwy'])
  })

  it('creates two runway ends per [RUNWAY] line with the first coordinate at end 1', () => {
    expect(pkg.runways).toHaveLength(4)
    const e = pkg.runways.find((r) => r.designator === '09L')!
    expect(e).toMatchObject({ airport: 'EKXX', opposite: '27R', heading: 90, lat: 55, lon: 10 })
    const o = pkg.runways.find((r) => r.designator === '27R')!
    expect(o).toMatchObject({ opposite: '09L', heading: 270, lon: 10.05 })
    expect(pkg.diagnostics.runways).toBe(2)
  })

  it('parses SIDs/STARs, ignores other sections and counts malformed lines', () => {
    expect(pkg.diagnostics.sids).toBe(6)
    expect(pkg.diagnostics.stars).toBe(5)
    expect(pkg.procedures.map((p) => p.id)).toContain('SID:EKXX:09L:LANGO2C')
    expect(pkg.diagnostics.malformed).toBe(1) // "SID:BROKEN"
    expect(pkg.procedures.some((p) => p.airport === 'IGNORED')).toBe(false)
  })

  it('resolves owner positions and altitude limits for closed airspace, skipping a broken border', () => {
    const airspace = [
      '[POSITIONS]',
      'EKXX_CTR:Test Control:123.450:XX:-:EKXX:CTR',
      'EKXX_L_APP:Test Approach:124.550:AB:-:EKXX:APP',
      '[AIRSPACE]',
      'SECTORLINE:one',
      'COORD:N055.00.00:E010.00.00',
      'COORD:N055.00.00:E011.00.00',
      'SECTORLINE:two',
      'COORD:N056.00.00:E010.00.00',
      'COORD:N055.00.00:E011.00.00',
      'SECTORLINE:three',
      'COORD:N055.00.00:E010.00.00',
      'COORD:N056.00.00:E010.00.00',
      'CIRCLE_SECTORLINE:circle:EKXX:5',
      'SECTOR:central:8000:12000',
      'OWNER:AB:XX',
      'BORDER:one:three:two',
      'SECTOR:approach:0:4000',
      'OWNER:XX',
      'BORDER:circle',
      'SECTOR:broken:0:10000',
      'OWNER:OTHER',
      'BORDER:two:one',
    ].join('\n')
    const pkg = parseSectorFiles([{ name: 'test.sct', text: SCT }, { name: 'test.ese', text: ESE + '\n' + airspace }])
    expect(pkg.airspace?.positions).toEqual([{ id: 'XX', label: 'EKXX_CTR' }, { id: 'AB', label: 'EKXX_L_APP' }])
    expect(pkg.airspace?.volumes.map((v) => v.owners)).toEqual([['AB', 'XX'], ['XX']])
    expect(pkg.diagnostics.warnings).toContain('Skipped 1 airspace volume(s) with invalid boundaries or altitude limits.')
    const matches = createAirspaceFilter(pkg.airspace?.volumes)!
    const inside = ac('inside', { lat: 55.25, lon: 10.25, level: 10000 })
    const circle = ac('circle', { lat: 55, lon: 10, level: 3000 })
    expect(matches(inside, 0)).toBe(true)
    expect(matches(ac('edge', { lat: 55, lon: 10.5, level: 12000 }), 0)).toBe(true)
    expect(matches(ac('outside', { lat: 55.75, lon: 10.75, level: 10000 }), 0)).toBe(false)
    expect(matches(ac('high', { lat: 55.25, lon: 10.25, level: 10000, pressureAltitude: 13000 }), 0)).toBe(false)
    expect(matches(circle, 0)).toBe(true)

    const scoped = createAirspaceFilter(scopeAirspace(pkg.airspace!, 'XX', [
      { callsign: 'EKYY_APP', frequencyKHz: 124550, from: 0, to: 60 },
      { callsign: 'EKXX_APP', frequencyKHz: 124550, from: 10, to: 30 },
    ]))!
    expect(scoped(inside, 9)).toBe(true)
    expect(scoped(inside, 10)).toBe(false)
    expect(scoped(inside, 29)).toBe(false)
    expect(scoped(inside, 30)).toBe(true)
    expect(scoped(circle, 20)).toBe(true)
  })

  it('resolves colliding fix names to the candidate nearest the airport', () => {
    const sid = pkg.procedures.find((p) => p.id === 'SID:EKXX:09L:LANGO2C')!
    expect(sid.fixes).toEqual(['RUBAT', 'TOBIS', 'LANGO'])
    const last = sid.path[sid.path.length - 1]
    expect(last[1]).toBeCloseTo(55.2, 6) // [lon, lat] of the near LANGO, not the one at 10N 20E
    expect(last[0]).toBeCloseTo(10.5, 6)
  })

  it('reports unresolved fixes', () => {
    const p = pkg.procedures.find((x) => x.name === 'BADFIX1A')!
    expect(p.unresolvedFixes).toEqual(['NOFIX'])
    expect(p.path).toHaveLength(1)
    expect(pkg.diagnostics.unresolvedFixes).toBe(1)
    expect(pkg.diagnostics.warnings.some((w) => /not found/.test(w))).toBe(true)
  })

  it('attaches diagrams with continuation lines, chains segments and resolves fix names in diagram lines', () => {
    const sid = pkg.procedures.find((p) => p.id === 'SID:EKXX:09L:LANGO2C')!
    expect(sid.diagram).toBeDefined()
    // header segment + continuation chain into one polyline, plus the TOBIS->LANGO fix-name segment
    expect(sid.diagram).toHaveLength(2)
    expect(sid.diagram![0]).toHaveLength(3)
    expect(sid.diagram![0][0]).toEqual([10.05, 55])
    expect(sid.diagram![1]).toHaveLength(2)
    const star = pkg.procedures.find((p) => p.name === 'ERNOV4C')!
    expect(star.diagram).toHaveLength(1)
    expect(pkg.procedures.find((p) => p.name === 'LANGO2D')!.diagram).toBeUndefined()
    expect(pkg.diagnostics.diagrams).toBe(2)
    expect(pkg.diagnostics.diagramsParsed).toBe(2) // HOLDING is not a procedure
  })

  it('reads the .rwy file (departure flag) and ignores ACTIVE_AIRPORT lines', () => {
    expect(pkg.activeRunways).toEqual([
      { airport: 'EKXX', runway: '09L', departure: true },
      { airport: 'EKXX', runway: '09R', departure: false },
    ])
    expect(makeSector(false).activeRunways).toEqual([])
  })

  it('is tolerant of LF-only input, comments and a BOM', () => {
    const p = parseSectorFiles([
      { name: 'a.sct', text: '﻿' + SCT.replace(/\r\n/g, '\n') },
      { name: 'a.ese', text: ESE.replace(/\r\n/g, '\n') },
    ])
    expect(p.procedures).toHaveLength(pkg.procedures.length)
  })

  it('has a deterministic id from the contents', () => {
    expect(makeSector().id).toBe(pkg.id)
    expect(parseSectorFiles([{ name: 'a.sct', text: SCT }, { name: 'a.ese', text: ESE + '\n;x' }]).id).not.toBe(pkg.id)
  })

  it('throws typed errors', () => {
    const code = (f: () => unknown) => {
      try {
        f()
      } catch (e) {
        expect(e).toBeInstanceOf(SectorImportError)
        return (e as SectorImportError).code
      }
      return undefined
    }
    expect(code(() => parseSectorFiles([]))).toBe('no-files')
    expect(code(() => parseSectorFiles([{ name: 'readme.txt', text: 'x' }]))).toBe('unsupported')
    expect(code(() => parseSectorFiles([{ name: 'a.ese', text: ESE }]))).toBe('no-sct')
    expect(code(() => parseSectorFiles([{ name: 'a.rwy', text: RWY }]))).toBe('no-sct')
    expect(code(() => parseSectorFiles([{ name: 'a.sct', text: SCT }]))).toBe('no-ese')
    expect(code(() => parseSectorFiles([{ name: 'a.sct', text: '  \r\n' }, { name: 'a.ese', text: ESE }]))).toBe('empty')
    expect(code(() => parseSectorFiles([{ name: 'a.sct', text: '[INFO]\nName\n' }, { name: 'a.ese', text: ESE }]))).toBe('invalid')
  })
})

describe('selectFileSet', () => {
  it('prefers matching base names and warns about extras', () => {
    const f = (name: string) => ({ name, text: 'x' })
    const sel = selectFileSet([f('b.sct'), f('a.sct'), f('a.ese'), f('b.ese'), f('b.rwy')])
    expect(sel.sct?.name).toBe('b.sct')
    expect(sel.ese?.name).toBe('b.ese')
    expect(sel.rwy?.name).toBe('b.rwy')
    expect(sel.warnings.length).toBe(2)
  })
})
