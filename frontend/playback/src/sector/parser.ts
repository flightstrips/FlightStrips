/**
 * EuroScope sector-file parser (.sct / .ese / .rwy). Pure and Node-runnable (no enums, no namespaces,
 * no parameter properties). Text must already be decoded (the importer decodes Latin-1).
 *
 * Licensing: sector files are AeroNav/GNG licensed. This module never embeds any real content.
 */
import type {
  ActiveRunway,
  NavPoint,
  Procedure,
  ProcedureKind,
  RunwayEnd,
  SectorDiagnostics,
  SectorPackage,
} from './types.ts'
import type { HoldDefinition } from '../holds/types.ts'
import { distanceM, isLatToken, isLonToken, parseCoord, toLocal } from './geo.ts'
import { parseAirspace } from './airspace.ts'
import { isApproachSettingsFile, parseApproachPaths } from './approach.ts'
import type { ApproachPath } from './types'

export type SectorImportErrorCode = 'no-files' | 'no-sct' | 'no-ese' | 'empty' | 'invalid' | 'unsupported' | 'zip' | 'read'

export class SectorImportError extends Error {
  readonly code: SectorImportErrorCode
  constructor(code: SectorImportErrorCode, message: string, cause?: unknown) {
    super(message, cause === undefined ? undefined : { cause })
    this.code = code
    this.name = 'SectorImportError'
  }
}

export interface SectorTextFile {
  name: string
  text: string
}

export interface ParseSectorOptions {
  /** Override the package id (default: deterministic hash of the file contents). */
  id?: string
  /** Override import time (tests). */
  now?: number
}

function baseName(name: string): string {
  const leaf = name.split(/[\\/]/).pop() ?? name
  return leaf.replace(/\.[^.]+$/, '').toLowerCase()
}

export function extOf(name: string): string {
  const m = /\.([^.\\/]+)$/.exec(name)
  return m ? m[1].toLowerCase() : ''
}

/** Pick one .sct, .ese and .rwy: prefers files sharing the first .sct's base name; warns when several exist. */
export function selectFileSet(files: SectorTextFile[]): {
  sct?: SectorTextFile
  ese?: SectorTextFile
  rwy?: SectorTextFile
  warnings: string[]
} {
  const warnings: string[] = []
  const sct = files.filter((f) => ['sct', 'sct2'].includes(extOf(f.name)))
  const ese = files.filter((f) => extOf(f.name) === 'ese')
  const rwy = files.filter((f) => extOf(f.name) === 'rwy')
  const chosenSct = sct[0]
  const base = chosenSct ? baseName(chosenSct.name) : undefined
  const pick = (list: SectorTextFile[], what: string) => {
    if (list.length === 0) return undefined
    const same = base !== undefined ? list.find((f) => baseName(f.name) === base) : undefined
    const chosen = same ?? list[0]
    if (list.length > 1) warnings.push(`Several ${what} files were supplied; using "${chosen.name}".`)
    return chosen
  }
  if (sct.length > 1) warnings.push(`Several .sct files were supplied; using "${chosenSct.name}".`)
  return { sct: chosenSct, ese: pick(ese, '.ese'), rwy: pick(rwy, '.rwy'), warnings }
}

function stripComment(line: string): string {
  const i = line.indexOf(';')
  return i >= 0 ? line.slice(0, i) : line
}

function splitLines(text: string): string[] {
  return text.replace(/^﻿/, '').split(/\r\n|\n|\r/)
}

function fnv1a(parts: string[]): string {
  let h = 0x811c9dc5
  for (const s of parts) {
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i)
      h = Math.imul(h, 0x01000193) >>> 0
    }
    h ^= 0xff
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return h.toString(16).padStart(8, '0')
}

interface RawDiagram {
  airport?: string
  kind?: ProcedureKind
  runway: string
  name: string
  lines: string[][]
  /** Set for `HOLDING` blocks (see parseHoldingHeader for the two header forms). */
  holding?: { region?: string; fix: string; turn: 'L' | 'R'; inboundCourse: number; minAlt?: number; maxAlt?: number; legMin?: number }
}

const isCourse = (t: string) => /^\d{1,3}$/.test(t) && Number(t) <= 360

/**
 * Header of a holding block -> definition fields (coordinates come from the following tokens). Two forms are in use:
 *   `HOLDING EKDK OLPIB R 30 3500 14000`   region, fix, turn, inbound course, level band
 *   `HOLDING MILNU 93 L 1.5`               fix, inbound course, turn, leg time in minutes (no level band)
 */
function parseHoldingHeader(head: string[]): RawDiagram['holding'] | undefined {
  if (head.length < 5 || head[0].toUpperCase() !== 'HOLDING') return undefined
  const turn = head[3].toUpperCase()
  if (turn !== 'L' && turn !== 'R') return undefined
  if (head.length === 5) {
    if (!isCourse(head[2]) || !/^\d{1,2}(\.\d+)?$/.test(head[4])) return undefined
    const legMin = Number(head[4])
    return { fix: head[1].toUpperCase(), turn, inboundCourse: Number(head[2]), ...(legMin > 0 ? { legMin } : {}) }
  }
  if (!/^\d{1,3}$/.test(head[4]) || !/^\d{1,6}$/.test(head[5])) return undefined
  const maxOk = head.length >= 7 && /^\d{1,6}$/.test(head[6])
  const h: NonNullable<RawDiagram['holding']> = {
    region: head[1].toUpperCase(),
    fix: head[2].toUpperCase(),
    turn,
    inboundCourse: Number(head[4]),
    minAlt: Number(head[5]),
  }
  if (maxOk) h.maxAlt = Number(head[6])
  return h
}

interface SctResult {
  name?: string
  navPoints: NavPoint[]
  runways: RunwayEnd[]
  diagrams: RawDiagram[]
  lines: number
  malformed: number
}

function parseSct(text: string): SctResult {
  const out: SctResult = { navPoints: [], runways: [], diagrams: [], lines: 0, malformed: 0 }
  const lines = splitLines(text)
  out.lines = lines.length
  let section = ''
  let infoCount = 0
  let currentDiagram: RawDiagram | undefined
  for (const rawLine of lines) {
    const noComment = stripComment(rawLine)
    if (noComment.trim() === '') continue
    const header = /^\s*\[([^\]]+)\]/.exec(noComment)
    if (header) {
      section = header[1].trim().toUpperCase()
      infoCount = 0
      currentDiagram = undefined
      continue
    }
    const tokens = noComment.trim().split(/\s+/)
    switch (section) {
      case 'INFO': {
        if (infoCount === 0) out.name = noComment.trim()
        infoCount++
        break
      }
      case 'VOR':
      case 'NDB':
      case 'AIRPORT': {
        const i = tokens.findIndex(isLatToken)
        const lat = i >= 1 ? parseCoord(tokens[i]) : NaN
        const lon = i >= 1 ? parseCoord(tokens[i + 1] ?? '') : NaN
        if (!Number.isFinite(lat) || !Number.isFinite(lon)) out.malformed++
        else out.navPoints.push({ name: tokens[0].toUpperCase(), lat, lon, kind: section === 'VOR' ? 'vor' : section === 'NDB' ? 'ndb' : 'airport' })
        break
      }
      case 'FIXES': {
        const lat = parseCoord(tokens[1] ?? '')
        const lon = parseCoord(tokens[2] ?? '')
        if (!Number.isFinite(lat) || !Number.isFinite(lon)) out.malformed++
        else out.navPoints.push({ name: tokens[0].toUpperCase(), lat, lon, kind: 'fix' })
        break
      }
      case 'RUNWAY': {
        // d1 d2 hdg1 hdg2 lat1 lon1 lat2 lon2 airport
        const lat1 = parseCoord(tokens[4] ?? '')
        const lon1 = parseCoord(tokens[5] ?? '')
        const lat2 = parseCoord(tokens[6] ?? '')
        const lon2 = parseCoord(tokens[7] ?? '')
        const h1 = Number(tokens[2])
        const h2 = Number(tokens[3])
        const airport = (tokens[8] ?? '').toUpperCase()
        if (![lat1, lon1, lat2, lon2, h1, h2].every(Number.isFinite) || !airport) {
          out.malformed++
          break
        }
        out.runways.push({ airport, designator: tokens[0].toUpperCase(), lat: lat1, lon: lon1, heading: h1, opposite: tokens[1].toUpperCase() })
        out.runways.push({ airport, designator: tokens[1].toUpperCase(), lat: lat2, lon: lon2, heading: h2, opposite: tokens[0].toUpperCase() })
        break
      }
      case 'SID':
      case 'STAR': {
        if (/^\s/.test(noComment)) {
          if (currentDiagram) currentDiagram.lines.push(tokens)
          else out.malformed++
          break
        }
        const isProc = /^[A-Z0-9]{3,4}$/i.test(tokens[0]) && /^(SID|STAR)$/i.test(tokens[1] ?? '')
        let diagram: RawDiagram
        let rest: string[]
        if (isProc) {
          const hasRwy = /^\d{1,2}[LRCT]?$/i.test(tokens[2] ?? '') || /^(ALL|XX)$/i.test(tokens[2] ?? '')
          const nameIdx = hasRwy ? 3 : 2
          // Some packages draw every procedure of a runway under the same "<airport> SID <runway>" header, without a
          // name: the drawing then starts right away, with a coordinate or a fix name (written twice, as lat and lon).
          const first = tokens[nameIdx] ?? ''
          const unnamed = isLatToken(first) || (first !== '' && first.toUpperCase() === (tokens[nameIdx + 1] ?? '').toUpperCase())
          diagram = {
            airport: tokens[0].toUpperCase(),
            kind: tokens[1].toUpperCase() as ProcedureKind,
            runway: hasRwy ? tokens[2].toUpperCase() : '',
            name: unnamed ? '' : first.toUpperCase(),
            lines: [],
          }
          rest = tokens.slice(unnamed ? nameIdx : nameIdx + 1)
        } else {
          // Not a procedure diagram (e.g. a holding pattern): kept only so its continuation lines are consumed.
          const firstCoord = tokens.findIndex(isLatToken)
          const nameEnd = firstCoord >= 0 ? firstCoord : Math.max(1, tokens.length - 3)
          diagram = { runway: '', name: tokens.slice(0, nameEnd).join(' ').toUpperCase(), lines: [] }
          rest = tokens.slice(nameEnd)
          const holding = parseHoldingHeader(tokens.slice(0, nameEnd))
          if (holding) diagram.holding = holding
        }
        if (rest.length > 0) diagram.lines.push(rest)
        out.diagrams.push(diagram)
        currentDiagram = diagram
        break
      }
      default:
        break
    }
  }
  return out
}

interface EseProcedure {
  kind: ProcedureKind
  airport: string
  runway: string
  name: string
  fixes: string[]
}

function parseEse(lines: string[]): { procs: EseProcedure[]; malformed: number; lines: number } {
  const procs: EseProcedure[] = []
  let malformed = 0
  let inSection = false
  for (const rawLine of lines) {
    const line = stripComment(rawLine).trim()
    if (line === '') continue
    const header = /^\[([^\]]+)\]/.exec(line)
    if (header) {
      inSection = header[1].trim().toUpperCase() === 'SIDSSTARS'
      continue
    }
    if (!inSection) continue
    const parts = line.split(':')
    const kind = parts[0].trim().toUpperCase()
    if (kind !== 'SID' && kind !== 'STAR') continue
    if (parts.length < 5 || !parts[1].trim() || !parts[3].trim()) {
      malformed++
      continue
    }
    const fixes = parts
      .slice(4)
      .join(':')
      .trim()
      .split(/\s+/)
      .filter(Boolean)
      .map((f) => f.toUpperCase())
    procs.push({ kind, airport: parts[1].trim().toUpperCase(), runway: parts[2].trim().toUpperCase(), name: parts[3].trim().toUpperCase(), fixes })
  }
  return { procs, malformed, lines: lines.length }
}

function parseRwy(text: string): ActiveRunway[] {
  const out: ActiveRunway[] = []
  for (const rawLine of splitLines(text)) {
    const line = stripComment(rawLine).trim()
    const m = /^ACTIVE_RUNWAY\s*:\s*([A-Za-z0-9]+)\s*:\s*([A-Za-z0-9]+)\s*:\s*([01])/i.exec(line)
    if (m) out.push({ airport: m[1].toUpperCase(), runway: m[2].toUpperCase(), departure: m[3] === '1' })
  }
  return out
}

function extractAirac(name: string | undefined): string | undefined {
  if (!name) return undefined
  const m = /\b\d{4}\/\d+(?:-\d+)?\b/.exec(name)
  return m ? m[0] : undefined
}

function chain(segments: [[number, number], [number, number]][]): [number, number][][] {
  const lines: [number, number][][] = []
  for (const [a, b] of segments) {
    const last = lines[lines.length - 1]
    const end = last?.[last.length - 1]
    if (last && end && end[0] === a[0] && end[1] === a[1]) last.push(b)
    else lines.push([a, b])
  }
  return lines
}

/** Metres from a `[lon, lat]` point to the nearest part of drawn lines. */
function offLinesM(p: [number, number], lines: [number, number][][]): number {
  let best = Infinity
  for (const line of lines) {
    for (let i = 0; i + 1 < line.length; i++) {
      const [ax, ay] = toLocal(p[1], p[0], line[i][1], line[i][0])
      const [bx, by] = toLocal(p[1], p[0], line[i + 1][1], line[i + 1][0])
      const dx = bx - ax
      const dy = by - ay
      const len2 = dx * dx + dy * dy
      const t = len2 > 0 ? Math.min(1, Math.max(0, -(ax * dx + ay * dy) / len2)) : 0
      best = Math.min(best, Math.hypot(ax + t * dx, ay + t * dy))
    }
  }
  return best
}

/** A drawing starts or ends on a fix of the procedure when it is within this of it (metres). */
const DIAGRAM_END_TOLERANCE_M = 400
/** A fix counts as lying on a drawing within this (metres). Drawings pass through their fixes; the slack is for a rounded turn. */
const DIAGRAM_FIX_TOLERANCE_M = 1500
/** A drawing may stray this far, on average, from the fix-to-fix path (metres): initial turns and DME arcs do. */
const DIAGRAM_SHAPE_TOLERANCE_M = 10000
/** A SID drawing that stops before the last fix ranks this much worse per fix it leaves out (metres). */
const DIAGRAM_SHORT_PENALTY_M = 3000
/** A fix off the drawing counts this many times more than the drawing being off the path. */
const DIAGRAM_FIX_WEIGHT = 4

/** Whether fit `a` is no worse than fit `b` by more than a margin (scores in metres, lower is closer). */
const asClose = (a: number, b: number) => a <= b * 1.5 + 300

export interface DiagramMatch {
  /** Index of the last path point the drawing reaches. */
  upTo: number
  /** Lower is closer (metres). */
  score: number
}

/**
 * Whether an unnamed diagram block draws this procedure (`path` and `block` are `[lon, lat]`), and how far along it.
 * A SID block runs from the runway and ends on one of the procedure's fixes, normally the last. A STAR block starts on
 * the first fix and may stop before the last one (the rest is the approach). Every fix up to there must lie on the drawing.
 */
export function matchUnnamedDiagram(kind: ProcedureKind, path: [number, number][], block: [number, number][][]): DiagramMatch | undefined {
  const firstLine = block[0]
  const lastLine = block[block.length - 1]
  if (!firstLine || firstLine.length < 2 || path.length === 0) return undefined
  const start = firstLine[0]
  const end = lastLine[lastLine.length - 1]
  const near = (a: [number, number], b: [number, number]) => distanceM(a[1], a[0], b[1], b[0]) <= DIAGRAM_END_TOLERANCE_M
  const off = path.map((p) => offLinesM(p, block))
  let upTo: number
  let reference: [number, number][]
  if (kind === 'SID') {
    upTo = path.length - 1
    while (upTo >= 0 && !near(end, path[upTo])) upTo--
    if (upTo < 0) return undefined
    // The drawing starts at the runway, before the first fix.
    reference = [start, ...path.slice(0, upTo + 1)]
  } else {
    if (!near(start, path[0])) return undefined
    upTo = 0
    while (upTo + 1 < path.length && off[upTo + 1] <= DIAGRAM_FIX_TOLERANCE_M) upTo++
    if (upTo === 0) return undefined
    // It may stop part of the way along the next leg.
    reference = path.slice(0, upTo + 2)
  }
  let fixSum = 0
  for (let i = 0; i <= upTo; i++) {
    if (off[i] > DIAGRAM_FIX_TOLERANCE_M) return undefined
    fixSum += off[i]
  }
  let shapeSum = 0
  let vertices = 0
  for (const line of block) {
    for (const v of line) {
      shapeSum += offLinesM(v, [reference])
      vertices++
    }
  }
  const shape = shapeSum / vertices
  // With one fix there is no path to compare with: the caller settles those by what is left over.
  if (upTo > 0 && shape > DIAGRAM_SHAPE_TOLERANCE_M) return undefined
  return { upTo, score: (fixSum / (upTo + 1)) * DIAGRAM_FIX_WEIGHT + shape }
}

/** Parse the supplied sector files into a SectorPackage. Throws SectorImportError for unusable input. */
export function parseSectorFiles(files: SectorTextFile[], options: ParseSectorOptions = {}): SectorPackage {
  if (!files || files.length === 0) throw new SectorImportError('no-files', 'No sector files were supplied.')
  // The Local file is the user's own overrides: read it after the shipped one so its lines win.
  const settings = files.filter((f) => isApproachSettingsFile(f.name)).sort((a, b) => Number(/local\.txt$/i.test(a.name)) - Number(/local\.txt$/i.test(b.name)))
  const known = files.filter((f) => ['sct', 'sct2', 'ese', 'rwy'].includes(extOf(f.name)))
  if (known.length === 0) {
    throw new SectorImportError('unsupported', 'None of the files is a EuroScope sector file (.sct, .ese or .rwy).')
  }
  const sel = selectFileSet(known)
  if (!sel.sct) {
    throw new SectorImportError('no-sct', 'The sector (.sct) file is missing. It holds the coordinates for fixes, runways and procedure diagrams.')
  }
  if (!sel.ese) {
    throw new SectorImportError('no-ese', 'The extension (.ese) file is missing. It holds the SID/STAR definitions.')
  }
  if (sel.sct.text.trim() === '') throw new SectorImportError('empty', `"${sel.sct.name}" is empty.`)
  if (sel.ese.text.trim() === '') throw new SectorImportError('empty', `"${sel.ese.name}" is empty.`)

  const warnings = [...sel.warnings]
  const sct = parseSct(sel.sct.text)
  if (sct.navPoints.length === 0 && sct.runways.length === 0) {
    throw new SectorImportError('invalid', `"${sel.sct.name}" has no [VOR]/[NDB]/[FIXES]/[AIRPORT]/[RUNWAY] entries, so it does not look like a sector file.`)
  }
  const eseLines = splitLines(sel.ese.text)
  const ese = parseEse(eseLines)
  const { airspace, invalid } = parseAirspace(eseLines, sct.navPoints)
  if (invalid > 0) warnings.push(`Skipped ${invalid} airspace volume(s) with invalid boundaries or altitude limits.`)
  if (ese.procs.length === 0) {
    warnings.push(`"${sel.ese.name}" has no SID/STAR lines in a [SIDSSTARS] section.`)
  }
  const activeRunways = sel.rwy ? parseRwy(sel.rwy.text) : []
  if (sel.rwy && activeRunways.length === 0) warnings.push(`"${sel.rwy.name}" has no ACTIVE_RUNWAY lines.`)

  // --- nav index -------------------------------------------------------------------------
  const nav = new Map<string, NavPoint[]>()
  for (const p of sct.navPoints) {
    const list = nav.get(p.name)
    if (list) list.push(p)
    else nav.set(p.name, [p])
  }
  const airportRef = new Map<string, [number, number]>()
  for (const p of sct.navPoints) if (p.kind === 'airport') airportRef.set(p.name, [p.lat, p.lon])
  const rwyByAirport = new Map<string, RunwayEnd[]>()
  for (const r of sct.runways) {
    const list = rwyByAirport.get(r.airport)
    if (list) list.push(r)
    else rwyByAirport.set(r.airport, [r])
  }
  const refFor = (airport: string): [number, number] | undefined => {
    const a = airportRef.get(airport)
    if (a) return a
    const rs = rwyByAirport.get(airport)
    if (rs && rs.length > 0) return [rs.reduce((s, r) => s + r.lat, 0) / rs.length, rs.reduce((s, r) => s + r.lon, 0) / rs.length]
    return undefined
  }
  const resolve = (name: string, near: [number, number] | undefined): NavPoint | undefined => {
    const list = nav.get(name)
    if (!list) return undefined
    if (list.length === 1 || !near) return list[0]
    let best = list[0]
    let bestD = Infinity
    for (const c of list) {
      const d = distanceM(near[0], near[1], c.lat, c.lon)
      if (d < bestD) {
        bestD = d
        best = c
      }
    }
    return best
  }

  // --- diagrams ----------------------------------------------------------------------------
  const diagramMap = new Map<string, [number, number][][]>()
  const diagramByName = new Map<string, [number, number][][][]>()
  const unnamedDiagrams = new Map<string, [number, number][][][]>()
  let diagramsParsed = 0
  const holds: HoldDefinition[] = []
  for (const d of sct.diagrams) {
    if (!d.holding && (!d.airport || !d.kind)) continue
    const near = d.airport ? refFor(d.airport) : undefined
    const segments: [[number, number], [number, number]][] = []
    for (const line of d.lines) {
      let tokens = line
      const last = tokens[tokens.length - 1]
      // A trailing token that is neither a coordinate nor a known fix is the colour name.
      if (tokens.length > 0 && !isLatToken(last) && !isLonToken(last) && !nav.has(last.toUpperCase())) tokens = tokens.slice(0, -1)
      const pts: ([number, number] | undefined)[] = []
      for (let i = 0; i < tokens.length; i++) {
        if (isLatToken(tokens[i]) && i + 1 < tokens.length && isLonToken(tokens[i + 1])) {
          pts.push([parseCoord(tokens[i + 1]), parseCoord(tokens[i])])
          i++
        } else {
          const name = tokens[i].toUpperCase()
          // A fix name stands in for a latitude and a longitude, so real files write it twice for one point.
          if (i + 1 < tokens.length && tokens[i + 1].toUpperCase() === name) i++
          const p = resolve(name, near)
          pts.push(p ? [p.lon, p.lat] : undefined)
        }
      }
      for (let i = 0; i + 1 < pts.length; i += 2) {
        const a = pts[i]
        const b = pts[i + 1]
        if (a && b) segments.push([a, b])
      }
    }
    if (d.holding) {
      // Holding pattern, not a procedure: keep it out of diagramMap / diagramsParsed.
      const polylines = segments.length > 0 ? chain(segments) : undefined
      const first = segments.length > 0 ? segments[0][0] : undefined
      const fixRef = resolve(d.holding.fix, first ? [first[1], first[0]] : d.holding.region ? refFor(d.holding.region) : undefined)
      let id = d.holding.minAlt !== undefined ? `${d.holding.fix}:${d.holding.minAlt}` : d.holding.fix
      for (let n = 2; holds.some((h) => h.id === id); n++) id = `${id.replace(/#\d+$/, '')}#${n}`
      const def: HoldDefinition = { id, ...d.holding }
      if (fixRef) {
        def.lat = fixRef.lat
        def.lon = fixRef.lon
      }
      if (polylines) def.diagram = polylines
      holds.push(def)
      continue
    }
    if (segments.length === 0) continue
    diagramsParsed++
    const polylines = chain(segments)
    if (d.name === '') {
      // One procedure of this runway, not named: matched to its procedure by where it runs (below).
      const uk = `${d.kind}:${d.airport}:${d.runway}`
      const blocks = unnamedDiagrams.get(uk)
      if (blocks) blocks.push(polylines)
      else unnamedDiagrams.set(uk, [polylines])
      continue
    }
    const key = `${d.kind}:${d.airport}:${d.runway}:${d.name}`
    const existing = diagramMap.get(key)
    if (existing) existing.push(...polylines)
    else diagramMap.set(key, polylines)
    const nk = `${d.kind}:${d.airport}:${d.name}`
    const byName = diagramByName.get(nk)
    if (byName) byName.push(polylines)
    else diagramByName.set(nk, [polylines])
  }

  // --- procedures -------------------------------------------------------------------------
  const procedures: Procedure[] = []
  const seenIds = new Set<string>()
  let unresolvedTotal = 0
  let sids = 0
  let stars = 0
  for (const e of ese.procs) {
    let id = `${e.kind}:${e.airport}:${e.runway}:${e.name}`
    if (seenIds.has(id)) {
      let n = 2
      while (seenIds.has(`${id}#${n}`)) n++
      id = `${id}#${n}`
      warnings.push(`Duplicate procedure ${e.kind} ${e.airport} ${e.runway} ${e.name}; kept as a separate entry.`)
    }
    seenIds.add(id)
    const near = refFor(e.airport)
    const path: [number, number][] = []
    const unresolved: string[] = []
    let prev = near
    for (const f of e.fixes) {
      const p = resolve(f, prev)
      if (p) {
        path.push([p.lon, p.lat])
        prev = [p.lat, p.lon]
      } else unresolved.push(f)
    }
    unresolvedTotal += unresolved.length
    const proc: Procedure = { id, kind: e.kind, airport: e.airport, runway: e.runway, name: e.name, fixes: e.fixes, path, unresolvedFixes: unresolved }
    const exact = diagramMap.get(`${e.kind}:${e.airport}:${e.runway}:${e.name}`)
    if (exact) proc.diagram = exact
    else {
      // Fall back to a diagram of the same name when exactly one exists (runway field missing/different).
      const loose = diagramByName.get(`${e.kind}:${e.airport}:${e.name}`)
      if (loose && loose.length === 1) proc.diagram = loose[0]
    }
    if (e.kind === 'SID') sids++
    else stars++
    procedures.push(proc)
  }
  // --- unnamed diagrams -------------------------------------------------------------------
  // Each drawing goes to the route of its runway that it fits best, closest fits first. Entries with the same fixes are
  // one route and get the same drawing. Nothing is assigned where the file does not settle which drawing is whose.
  for (const [key, blocks] of unnamedDiagrams) {
    const routes = new Map<string, Procedure[]>()
    for (const proc of procedures) {
      if (proc.diagram || proc.path.length === 0 || `${proc.kind}:${proc.airport}:${proc.runway}` !== key) continue
      const rk = proc.path.map((p) => p.join(',')).join(' ')
      const same = routes.get(rk)
      if (same) same.push(proc)
      else routes.set(rk, [proc])
    }
    interface Candidate extends DiagramMatch {
      procs: Procedure[]
      block: number
      /** Path points after the one the drawing reaches. */
      left: number
      /** Only the end of the drawing ties it to the route (a SID drawing ending on the route's first fix). */
      weak: boolean
      order: number
    }
    const candidates: Candidate[] = []
    for (const procs of routes.values()) {
      const { kind, path } = procs[0]
      blocks.forEach((b, block) => {
        const m = matchUnnamedDiagram(kind, path, b)
        if (!m) return
        const left = path.length - 1 - m.upTo
        // A SID drawing normally reaches the last fix; one that stops earlier is a second choice. A STAR drawing often
        // stops where the approach starts, so that says nothing about its fit.
        candidates.push({ ...m, procs, block, left, weak: kind === 'SID' && m.upTo === 0, order: m.score + (kind === 'SID' ? left * DIAGRAM_SHORT_PENALTY_M : 0) })
      })
    }
    candidates.sort((a, b) => Number(a.weak) - Number(b.weak) || a.order - b.order)
    const assign = (c: Candidate) => {
      // Where the drawing stops short, the remaining fixes stay joined fix to fix.
      for (const proc of c.procs) proc.diagram = c.left > 0 ? [...blocks[c.block], proc.path.slice(c.upTo)] : blocks[c.block]
    }
    /** Fit of the route each drawing went to. */
    const owner = new Map<number, number>()
    const settled = new Set<Procedure[]>()
    for (const c of candidates) {
      if (settled.has(c.procs) || owner.has(c.block)) continue
      settled.add(c.procs)
      // A second drawing that could equally be this route's: which is which cannot be told, so neither is used.
      const rival = candidates.some((o) => o.procs === c.procs && o.block !== c.block && !owner.has(o.block) && (c.weak || (c.procs.length > 1 && asClose(o.order, c.order))))
      if (rival) continue
      owner.set(c.block, c.score)
      assign(c)
    }
    // A route left without a drawing of its own takes one already given out only when it fits it as well as its owner
    // (an entry that continues past the drawn procedure, say).
    for (const c of candidates) {
      const own = owner.get(c.block)
      if (settled.has(c.procs) || own === undefined || c.weak || !asClose(c.score, own)) continue
      settled.add(c.procs)
      assign(c)
    }
  }
  const withDiagram = procedures.filter((p) => p.diagram).length

  if (unresolvedTotal > 0) warnings.push(`${unresolvedTotal} procedure fix reference(s) were not found in the .sct and are skipped when drawing.`)

  const diagnostics: SectorDiagnostics = {
    lines: sct.lines + ese.lines,
    navPoints: sct.navPoints.length,
    runways: sct.runways.length / 2,
    sids,
    stars,
    diagrams: withDiagram,
    diagramsParsed,
    holds: holds.length,
    unresolvedFixes: unresolvedTotal,
    malformed: sct.malformed + ese.malformed,
    warnings,
  }
  const fileNames = [sel.sct.name, sel.ese.name, ...(sel.rwy ? [sel.rwy.name] : [])]
  let approaches: ApproachPath[] | undefined
  if (settings.length > 0) {
    const parsed = parseApproachPaths(settings.map((f) => f.text))
    approaches = parsed.approaches
    diagnostics.approaches = approaches.length
    if (parsed.malformed > 0) warnings.push(`${parsed.malformed} AppPath line(s) in the Ground Radar plugin settings could not be read.`)
    // Only a settings file that contributed something is named: an empty Local file is not part of the package.
    fileNames.push(...settings.filter((f) => /^\s*AppPath\s*=/im.test(f.text)).map((f) => f.name))
  }
  return {
    id: options.id ?? `sector-${fnv1a([sel.sct.text, sel.ese.text, sel.rwy?.text ?? ''])}`,
    name: sct.name || baseName(sel.sct.name),
    importedAt: options.now ?? Date.now(),
    airac: extractAirac(sct.name),
    files: fileNames,
    navPoints: sct.navPoints,
    runways: sct.runways,
    procedures,
    holds,
    airspace,
    activeRunways,
    ...(approaches ? { approaches } : {}),
    diagnostics,
  }
}
