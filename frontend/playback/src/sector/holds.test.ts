// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { parseSectorFiles } from './parser'
import { ESE, SCT } from './testFixtures'

/** Invented HOLDING blocks (EKXX is a made-up airport) added to the shared synthetic sector. */
const HOLDS = [
  'HOLDING EKXX ERNOV R 30 3500 14000      N055.30.00.000 E009.30.00.000 N055.31.00.000 E009.31.00.000 COLOR_STAR',
  '                                         N055.31.00.000 E009.31.00.000 N055.32.00.000 E009.30.00.000',
  'HOLDING EKXX ERNOV R 30 15000 19000     N055.30.00.000 E009.30.00.000 N055.31.30.000 E009.31.00.000',
  'HOLDING EKXX CH647 L 179 10000          N055.20.00.000 E009.40.00.000 N055.19.00.000 E009.41.00.000',
  'HOLDING EKXX NOWHERE L 90 5000          N054.00.00.000 E008.00.00.000 N054.01.00.000 E008.01.00.000',
].join('\r\n')

const parse = (sct: string) =>
  parseSectorFiles([
    { name: 't.sct', text: sct },
    { name: 't.ese', text: ESE },
  ])

describe('HOLDING diagram blocks', () => {
  const pkg = parse(SCT.replace('[ARTCC]', `${HOLDS}\r\n[ARTCC]`))
  const base = parse(SCT)
  const holds = pkg.holds!

  it('parses fix, turn, course, min and optional max altitude; two bands at one fix get distinct ids', () => {
    expect(holds.map((h) => h.id)).toEqual(['ERNOV:3500', 'ERNOV:15000', 'CH647:10000', 'NOWHERE:5000'])
    expect(holds[0]).toMatchObject({ fix: 'ERNOV', region: 'EKXX', turn: 'R', inboundCourse: 30, minAlt: 3500, maxAlt: 14000 })
    expect(holds[1]).toMatchObject({ minAlt: 15000, maxAlt: 19000 })
    expect(holds[2]).toMatchObject({ fix: 'CH647', turn: 'L', inboundCourse: 179, minAlt: 10000 })
    expect(holds[2].maxAlt).toBeUndefined()
  })

  it('resolves the fix position through the nav points and keeps the racetrack (continuation lines included)', () => {
    expect(holds[0].lat).toBeCloseTo(55.5, 6)
    expect(holds[0].lon).toBeCloseTo(9.5, 6)
    expect(holds[0].diagram!.flat().length).toBeGreaterThanOrEqual(3)
    expect(holds[3].lat).toBeUndefined() // unknown fix: kept, unresolved
    expect(holds[3].diagram).toBeDefined()
  })

  it('does not count them as procedure diagrams', () => {
    expect(pkg.diagnostics.diagramsParsed).toBe(base.diagnostics.diagramsParsed)
    expect(pkg.diagnostics.diagrams).toBe(base.diagnostics.diagrams)
    expect(pkg.diagnostics.holds).toBe(4)
    expect(pkg.procedures.map((p) => p.diagram)).toEqual(base.procedures.map((p) => p.diagram))
  })

  it('ignores a header-less "HOLDING" line (older synthetic fixture)', () => {
    expect(base.holds).toEqual([])
  })
})

describe('HOLDING blocks without a region or level band', () => {
  // `HOLDING <FIX> <inbound course> <L|R> <leg minutes>`: invented blocks in the shape some packages use.
  const blocks = [
    'HOLDING ERNOV 30 R 1.5                  N055.30.00.000 E009.30.00.000 N055.31.00.000 E009.31.00.000 COLOR_Hol',
    '                                         N055.31.00.000 E009.31.00.000 N055.32.00.000 E009.30.00.000 COLOR_Hol',
    'HOLDING CH647 179 L 1                   N055.20.00.000 E009.40.00.000 N055.19.00.000 E009.41.00.000 COLOR_Hol',
    'HOLDING ERNOV 210 L 1                   N055.30.00.000 E009.30.00.000 N055.29.00.000 E009.29.00.000 COLOR_Hol',
    'HOLDING ERNOV 400 R 1                   N055.30.00.000 E009.30.00.000 N055.29.00.000 E009.29.00.000 COLOR_Hol', // not a course
    'HOLDING ERNOV 30 X 1                    N055.30.00.000 E009.30.00.000 N055.29.00.000 E009.29.00.000 COLOR_Hol', // not a turn
  ].join('\r\n')
  const pkg = parse(SCT.replace('[ARTCC]', `${blocks}\r\n[ARTCC]`))
  const holds = pkg.holds!

  it('reads fix, inbound course, turn and leg time; the fix alone is the id', () => {
    expect(holds.map((h) => h.id)).toEqual(['ERNOV', 'CH647', 'ERNOV#2'])
    expect(holds[0]).toMatchObject({ fix: 'ERNOV', turn: 'R', inboundCourse: 30, legMin: 1.5 })
    expect(holds[1]).toMatchObject({ fix: 'CH647', turn: 'L', inboundCourse: 179, legMin: 1 })
    expect(holds[0].minAlt).toBeUndefined()
    expect(holds[0].region).toBeUndefined()
  })

  it('resolves the fix and keeps the racetrack, like the other form', () => {
    expect(holds[0].lat).toBeCloseTo(55.5, 6)
    expect(holds[0].lon).toBeCloseTo(9.5, 6)
    expect(holds[0].diagram!.flat()).toHaveLength(3)
    expect(pkg.diagnostics.holds).toBe(3)
    expect(pkg.diagnostics.diagramsParsed).toBe(parse(SCT).diagnostics.diagramsParsed)
  })
})
