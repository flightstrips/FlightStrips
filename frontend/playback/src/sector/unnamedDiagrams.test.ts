// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { matchUnnamedDiagram, parseSectorFiles } from './parser'
import { ESE, SCT } from './testFixtures'

/**
 * Some packages draw every SID or STAR of a runway under the same "<airport> SID <runway>" header, without the
 * procedure's name. All blocks here are invented, on the synthetic EKXX sector.
 */
const THR_09L = 'N055.00.00.000 E010.00.00.000'
const THR_27R = 'N055.00.00.000 E010.03.00.000'
const pad = (head: string) => head.padEnd(40)

function parse(sid: string[], star: string[] = [], ese: string[] = []) {
  const sct = SCT.replace('[STAR]', `${sid.join('\r\n')}\r\n[STAR]`).replace('[ARTCC]', `${star.join('\r\n')}\r\n[ARTCC]`)
  return parseSectorFiles([
    { name: 't.sct', text: sct },
    { name: 't.ese', text: ESE.replace('SID:BROKEN', [...ese, 'SID:BROKEN'].join('\r\n')) },
  ])
}
const base = parseSectorFiles([
  { name: 't.sct', text: SCT },
  { name: 't.ese', text: ESE },
])
const RUBAT: [number, number] = [10 + 10 / 60, 55 + 5 / 60]
const TOBIS: [number, number] = [10.25, 55 + 8 / 60]
const ODDON: [number, number] = [10 + 40 / 60, 55 + 20 / 60]
const KEKUS: [number, number] = [10.5, 54 + 50 / 60]
const LANGO: [number, number] = [10.5, 55.2]
const ERNOV: [number, number] = [9.5, 55.5]
const CH647: [number, number] = [9 + 40 / 60, 55 + 20 / 60]
const CH2LF: [number, number] = [9 + 50 / 60, 55 + 5 / 60]
const close = (got: [number, number][][] | undefined, want: [number, number][][]) => {
  expect(got?.map((l) => l.length)).toEqual(want.map((l) => l.length))
  got!.flat().forEach((p, i) => {
    expect(p[0]).toBeCloseTo(want.flat()[i][0], 6)
    expect(p[1]).toBeCloseTo(want.flat()[i][1], 6)
  })
}
const diagramOf = (pkg: ReturnType<typeof parse>, id: string) => pkg.procedures.find((p) => p.id === id)!.diagram

describe('unnamed per-runway diagram blocks', () => {
  it('gives each drawing to the procedure whose fixes lie on it, and reads a fix name written twice as one point', () => {
    const pkg = parse([
      `${pad('EKXX SID 09L')}${THR_27R} TOBIS TOBIS COLOR_SID`,
      `${pad('')}TOBIS TOBIS ODDON ODDON COLOR_SID`,
      `${pad('EKXX SID 09L')}${THR_27R} RUBAT RUBAT COLOR_SID`,
      `${pad('')}RUBAT RUBAT KEKUS KEKUS COLOR_SID`,
      `${pad('EKXX SID 09L')}${THR_27R} TOBIS TOBIS COLOR_SID`,
      `${pad('')}TOBIS TOBIS KEKUS KEKUS COLOR_SID`,
    ])
    close(diagramOf(pkg, 'SID:EKXX:09L:ODON1C'), [[[10.05, 55], TOBIS, ODDON]])
    close(diagramOf(pkg, 'SID:EKXX:09L:KEKUS1D'), [[[10.05, 55], RUBAT, KEKUS]])
    close(diagramOf(pkg, 'SID:EKXX:09L:KEKUS1B'), [[[10.05, 55], TOBIS, KEKUS]])
    // The named diagram is untouched, and other runways get nothing from these blocks.
    expect(diagramOf(pkg, 'SID:EKXX:09L:LANGO2C')).toEqual(diagramOf(base, 'SID:EKXX:09L:LANGO2C'))
    expect(diagramOf(pkg, 'SID:EKXX:27R:KEKUS1A')).toBeUndefined()
    expect(pkg.diagnostics.diagramsParsed).toBe(base.diagnostics.diagramsParsed! + 3)
    expect(pkg.diagnostics.diagrams).toBe(base.diagnostics.diagrams + 3)
    expect(pkg.diagnostics.malformed).toBe(base.diagnostics.malformed)
  })

  it('keeps the fixes after a STAR drawing joined fix to fix, and needs the drawing to start on the first fix', () => {
    const pkg = parse(
      [],
      [`${pad('EKXX STAR 27R')}ERNOV ERNOV CH647 CH647 COLOR_STAR`, `${pad('')}CH647 CH647 CH2LF CH2LF COLOR_STAR`],
      ['STAR:EKXX:27R:ERNOV1A:ERNOV CH647 CH2LF RUBAT', 'STAR:EKXX:27R:CH6471A:CH647 CH2LF RUBAT'],
    )
    close(diagramOf(pkg, 'STAR:EKXX:27R:ERNOV1A'), [
      [ERNOV, CH647, CH2LF],
      [CH2LF, RUBAT],
    ])
    expect(diagramOf(pkg, 'STAR:EKXX:27R:CH6471A')).toBeUndefined()
    expect(diagramOf(pkg, 'STAR:EKXX:27R:SALLO1A')).toBeUndefined()
  })

  it('settles a one-fix departure by which drawing is left over', () => {
    const pkg = parse(
      [
        `${pad('EKXX SID 27R')}${THR_09L} N055.10.00.000 E010.00.00.000 COLOR_SID`,
        `${pad('')}N055.10.00.000 E010.00.00.000 LANGO LANGO COLOR_SID`,
        `${pad('EKXX SID 27R')}${THR_09L} RUBAT RUBAT COLOR_SID`,
        `${pad('')}RUBAT RUBAT LANGO LANGO COLOR_SID`,
      ],
      [],
      ['SID:EKXX:27R:LANGO9X:LANGO'],
    )
    close(diagramOf(pkg, 'SID:EKXX:27R:LANGO2D'), [[[10, 55], RUBAT, LANGO]])
    close(diagramOf(pkg, 'SID:EKXX:27R:LANGO9X'), [[[10, 55], [10, 55 + 10 / 60], LANGO]])
  })

  it('gives entries with the same fixes the same drawing, and none when two drawings could be theirs', () => {
    const one = [`${pad('EKXX SID 27R')}${THR_09L} KEKUS KEKUS COLOR_SID`]
    const two = [...one, `${pad('EKXX SID 27R')}${THR_09L} N054.55.00.000 E010.10.00.000 COLOR_SID`, `${pad('')}N054.55.00.000 E010.10.00.000 KEKUS KEKUS COLOR_SID`]
    const ese = ['SID:EKXX:27R:KEKUS2A:KEKUS']
    const shared = parse(one, [], ese)
    close(diagramOf(shared, 'SID:EKXX:27R:KEKUS1A'), [[[10, 55], KEKUS]])
    expect(diagramOf(shared, 'SID:EKXX:27R:KEKUS2A')).toEqual(diagramOf(shared, 'SID:EKXX:27R:KEKUS1A'))
    const unclear = parse(two, [], ese)
    expect(diagramOf(unclear, 'SID:EKXX:27R:KEKUS1A')).toBeUndefined()
    expect(diagramOf(unclear, 'SID:EKXX:27R:KEKUS2A')).toBeUndefined()
    expect(unclear.diagnostics.diagramsParsed).toBe(base.diagnostics.diagramsParsed! + 2)
    // A single entry with two candidate drawings is no clearer.
    expect(diagramOf(parse(two), 'SID:EKXX:27R:KEKUS1A')).toBeUndefined()
  })

  it('lets an entry that continues past a drawn SID share its drawing', () => {
    const pkg = parse([`${pad('EKXX SID 27R')}${THR_09L} RUBAT RUBAT COLOR_SID`, `${pad('')}RUBAT RUBAT LANGO LANGO COLOR_SID`], [], ['SID:EKXX:27R:LANGO2D·ODDON:RUBAT LANGO ODDON'])
    close(diagramOf(pkg, 'SID:EKXX:27R:LANGO2D'), [[[10, 55], RUBAT, LANGO]])
    close(diagramOf(pkg, 'SID:EKXX:27R:LANGO2D·ODDON'), [
      [[10, 55], RUBAT, LANGO],
      [LANGO, ODDON],
    ])
  })
})

describe('matchUnnamedDiagram', () => {
  const sidDrawing: [number, number][][] = [[[10, 55], RUBAT, LANGO]]
  it('SID: the drawing must end on a fix of the path, with every fix before it on the drawing', () => {
    expect(matchUnnamedDiagram('SID', [RUBAT, LANGO], sidDrawing)).toMatchObject({ upTo: 1 })
    expect(matchUnnamedDiagram('SID', [RUBAT, LANGO, ODDON], sidDrawing)).toMatchObject({ upTo: 1 })
    expect(matchUnnamedDiagram('SID', [RUBAT, KEKUS], sidDrawing)).toBeUndefined()
    expect(matchUnnamedDiagram('SID', [TOBIS, LANGO], sidDrawing)).toBeUndefined()
    expect(matchUnnamedDiagram('SID', [], sidDrawing)).toBeUndefined()
  })

  it('SID: a closer drawing scores lower', () => {
    const direct = matchUnnamedDiagram('SID', [LANGO], [[[10, 55], LANGO]])!
    const detour = matchUnnamedDiagram('SID', [LANGO], sidDrawing)!
    expect(direct.score).toBeLessThan(detour.score)
  })

  it('STAR: the drawing must start on the first fix and reach at least the next one', () => {
    const drawing: [number, number][][] = [[ERNOV, CH647, CH2LF]]
    expect(matchUnnamedDiagram('STAR', [ERNOV, CH647, CH2LF, RUBAT], drawing)).toMatchObject({ upTo: 2 })
    expect(matchUnnamedDiagram('STAR', [ERNOV, CH647], drawing)).toMatchObject({ upTo: 1 })
    expect(matchUnnamedDiagram('STAR', [CH647, CH2LF], drawing)).toBeUndefined()
    expect(matchUnnamedDiagram('STAR', [ERNOV, KEKUS], drawing)).toBeUndefined()
    expect(matchUnnamedDiagram('STAR', [ERNOV], drawing)).toBeUndefined()
  })
})
