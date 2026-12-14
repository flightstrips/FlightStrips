/**
 * SID/STAR assignment per track. Pure and Node-runnable; cheap enough to recompute on every runway
 * override change (sector indexes are cached per package, route parsing is cached per call).
 *
 * Order: (a) filed procedure token in the route, (b) inferred like EuroScope does it (SID whose last
 * fix is the route's first fix; STAR whose first fix appears in the route, latest occurrence wins) on the
 * runway that is active at that moment, (c) unknown with a reason.
 */
import type { AircraftTrack, Session } from '../core/types.ts'
import { flightPlanAt } from '../core/playback.ts'
import type {
  Procedure,
  ProcedureAssignment,
  ProcedureKind,
  RunwayOverride,
  RunwayUsePeriod,
  SectorPackage,
  TrackAssignment,
} from './types.ts'
import { detectMovements, runwaysAt } from './runways.ts'
import type { RunwayMovement } from './runways.ts'

interface SectorIndex {
  /** `${kind}:${airport}` -> procedures */
  byAirport: Map<string, Procedure[]>
  /** Names of every nav point and procedure fix (to tell fixes from airways). */
  knownFixes: Set<string>
}

const indexCache = new WeakMap<SectorPackage, SectorIndex>()

function indexOf(sector: SectorPackage): SectorIndex {
  const hit = indexCache.get(sector)
  if (hit) return hit
  const byAirport = new Map<string, Procedure[]>()
  const knownFixes = new Set<string>()
  for (const p of sector.navPoints) knownFixes.add(p.name)
  for (const proc of sector.procedures) {
    const key = `${proc.kind}:${proc.airport}`
    const list = byAirport.get(key)
    if (list) list.push(proc)
    else byAirport.set(key, [proc])
    for (const f of proc.fixes) knownFixes.add(f)
  }
  const idx = { byAirport, knownFixes }
  indexCache.set(sector, idx)
  return idx
}

const AIRWAY_RE = /^[A-Z]{1,2}\d{1,3}$/
const SPEED_LEVEL_RE = /^[NKM]\d{3,4}[FASM]\d{3,4}$/
const PROC_NAME_RE = /^([A-Z]{2,6})(\d)([A-Z])$/
const RUNWAY_SUFFIX_RE = /^\d{2}[LRC]?$/
const ICAO_RE = /^[A-Z]{4}$/
const NOISE = new Set(['DCT', 'SID', 'STAR', 'VFR', 'IFR', 'IFPS', '.', '+'])

interface RouteToken {
  /** Token without any "/..." suffix. */
  text: string
  /** The part after "/" if any. */
  suffix?: string
}

function routeTokens(route: string | undefined): RouteToken[] {
  if (!route) return []
  const out: RouteToken[] = []
  for (const raw of route.toUpperCase().split(/\s+/)) {
    if (!raw) continue
    const slash = raw.indexOf('/')
    const text = slash >= 0 ? raw.slice(0, slash) : raw
    const suffix = slash >= 0 ? raw.slice(slash + 1) : undefined
    if (!text) continue
    out.push({ text, suffix })
  }
  return out
}

function isNoise(t: RouteToken, known: Set<string>): boolean {
  if (NOISE.has(t.text) || SPEED_LEVEL_RE.test(t.text)) return true
  return AIRWAY_RE.test(t.text) && !known.has(t.text)
}

/** Truncated ESE names: same trailing digit+letter, one stem is a subsequence of the other. */
function isSubsequence(small: string, big: string): boolean {
  let j = 0
  for (let i = 0; i < big.length && j < small.length; i++) if (big[i] === small[j]) j++
  return j === small.length
}

function splitName(name: string): { stem: string; tail: string } | undefined {
  const m = PROC_NAME_RE.exec(name)
  return m ? { stem: m[1], tail: m[2] + m[3] } : undefined
}

function sameNameFamily(filed: string, ese: string): boolean {
  if (filed === ese) return true
  const f = splitName(filed)
  const e = splitName(ese)
  if (!f || !e || f.tail !== e.tail || f.stem[0] !== e.stem[0] || f.stem === e.stem) return false
  if (Math.abs(f.stem.length - e.stem.length) > 2) return false
  return e.stem.length < f.stem.length ? isSubsequence(e.stem, f.stem) : isSubsequence(f.stem, e.stem)
}

function matchFiled(
  procs: Procedure[],
  kind: ProcedureKind,
  filed: string,
  suffixRunway: string | undefined,
  activeRunways: string[],
): Procedure | undefined {
  let cands = procs.filter((p) => p.name === filed)
  if (cands.length === 0) {
    const fuzzy = procs.filter((p) => sameNameFamily(filed, p.name))
    // Prefer the candidate whose defining fix (SID last / STAR first) is the filed stem.
    const f = splitName(filed)
    const strong = f
      ? fuzzy.filter((p) => (kind === 'SID' ? p.fixes[p.fixes.length - 1] : p.fixes[0]) === f.stem)
      : []
    cands = strong.length > 0 ? strong : fuzzy
  }
  if (cands.length === 0) return undefined
  const byRunway = (rwy: string | undefined) => (rwy ? cands.filter((p) => p.runway === rwy) : [])
  let pool = byRunway(suffixRunway)
  if (pool.length === 0) {
    for (const r of activeRunways) {
      pool = cands.filter((p) => p.runway === r)
      if (pool.length > 0) break
    }
  }
  if (pool.length === 0) pool = cands
  // Callers report the returned procedure's own runway, so runway and procedureId can never disagree.
  return [...pool].sort((a, b) => a.id.localeCompare(b.id))[0]
}

function nameLooksLikeProcedure(text: string, known: Set<string>, suffix: string | undefined): boolean {
  if (!PROC_NAME_RE.test(text)) return false
  if (suffix !== undefined && RUNWAY_SUFFIX_RE.test(suffix)) return true
  return !known.has(text)
}


const isRunwayDesignator = (v: string | undefined): v is string => v !== undefined && RUNWAY_SUFFIX_RE.test(v)

/**
 * Leading "EKCH/22R"-style departure token (the departure ICAO, or any ICAO followed by /RWY): dropped, its
 * runway suffix becomes a runway hint (only when the ICAO is the departure airport; another airport's runway is meaningless).
 */
function splitDepartureToken(tokens: RouteToken[], airport: string): { tokens: RouteToken[]; hint?: string; skipped: boolean } {
  const t = tokens[0]
  if (t && (t.text === airport || (ICAO_RE.test(t.text) && isRunwayDesignator(t.suffix)))) {
    return { tokens: tokens.slice(1), hint: t.text === airport && isRunwayDesignator(t.suffix) ? t.suffix : undefined, skipped: true }
  }
  return { tokens, skipped: false }
}

/**
 * Trailing destination token ("EKBI/09", "EKCH/30", bare "EKCH") is dropped and its runway becomes a hint. A
 * following approach-style token that is not a procedure ("OLDIPXILS/32") stays in the route as an unknown token
 * (it never matches a fix), is skipped when looking for the filed STAR, and also contributes its runway as a hint.
 */
function splitArrivalTokens(
  tokens: RouteToken[],
  airport: string,
  known: Set<string>,
): { tokens: RouteToken[]; filedSearch: RouteToken[]; hint?: string } {
  let trimmed = tokens
  let hint: string | undefined
  const last = tokens[tokens.length - 1]
  if (last && (last.text === airport || (ICAO_RE.test(last.text) && isRunwayDesignator(last.suffix)))) {
    if (last.text === airport && isRunwayDesignator(last.suffix)) hint = last.suffix
    trimmed = tokens.slice(0, -1)
  }
  let filedSearch = trimmed
  const tail = trimmed[trimmed.length - 1]
  if (tail && isRunwayDesignator(tail.suffix) && !nameLooksLikeProcedure(tail.text, known, tail.suffix)) {
    hint = tail.suffix
    filedSearch = trimmed.slice(0, -1)
  }
  return { tokens: trimmed, filedSearch, hint }
}

/**
 * Runways to try, best first. Manual overrides win; then the track's own detected movement, the route's runway
 * hint, and finally the runway-use period (detected, else .rwy file). Inference only uses the highest-priority
 * non-empty tier; filed matching may fall through all of them (`all`).
 */
function runwayTiers(
  moved: string | undefined,
  hint: string | undefined,
  periods: readonly RunwayUsePeriod[],
  airport: string,
  departure: boolean,
  time: number,
  overrides: readonly RunwayOverride[] | undefined,
  rwyFile: SectorPackage['activeRunways'],
): { tiers: string[][]; all: string[] } {
  const inUse = runwaysAt(periods, airport, departure, time, overrides, rwyFile)
  const manual = inUse.length > 0 && inUse[0].source === 'manual'
  const raw: string[][] = manual
    ? [inUse.map((r) => r.runway)]
    : [moved ? [moved] : [], hint ? [hint] : [], inUse.map((r) => r.runway)]
  const tiers = raw.filter((t) => t.length > 0)
  return { tiers, all: [...new Set(tiers.flat())] }
}

function assignSid(
  route: string | undefined,
  airport: string,
  time: number,
  procs: Procedure[],
  known: Set<string>,
  periods: readonly RunwayUsePeriod[],
  overrides: readonly RunwayOverride[] | undefined,
  rwyFile: SectorPackage['activeRunways'],
  moved: string | undefined,
): ProcedureAssignment {
  const base = { kind: 'SID' as const, airport }
  const raw = routeTokens(route)
  if (raw.length === 0) return { ...base, source: 'unknown', reason: 'No route filed' }
  const split = splitDepartureToken(raw, airport)
  const tokens = split.tokens
  const { tiers, all: active } = runwayTiers(moved, split.hint, periods, airport, true, time, overrides, rwyFile)

  // (a) filed
  const first = tokens[0]
  if (first && nameLooksLikeProcedure(first.text, known, first.suffix)) {
    const suffixRunway = isRunwayDesignator(first.suffix) ? first.suffix : undefined
    const proc = matchFiled(procs, 'SID', first.text, suffixRunway, active)
    if (proc) return { ...base, procedureId: proc.id, name: first.text, runway: proc.runway, source: 'filed' }
    if (suffixRunway || !known.has(first.text)) {
      return { ...base, name: first.text, runway: suffixRunway, source: 'filed', reason: 'Filed SID is not defined in the sector files' }
    }
  }

  // (b) inferred from the first route fix
  const rest = tokens.filter((t) => !isNoise(t, known))
  const firstFix = rest[0]
  if (!firstFix) {
    return { ...base, source: 'unknown', reason: split.skipped && tokens.length === 0 ? `Route starts at ${airport}` : 'Route has no fix to match' }
  }
  if (firstFix.text === airport) return { ...base, source: 'unknown', reason: `Route starts at ${airport}` }
  if (tiers.length === 0) return { ...base, source: 'unknown', reason: `No active departure runway at ${airport}` }
  const runways = tiers[0]
  const cands = procs.filter((p) => runways.includes(p.runway) && p.fixes[p.fixes.length - 1] === firstFix.text)
  if (cands.length === 0) {
    return { ...base, source: 'unknown', reason: `No SID on runway ${runways.join('/')} ends at ${firstFix.text}` }
  }
  const pick = [...cands].sort((a, b) => a.id.localeCompare(b.id))[0]
  const res: ProcedureAssignment = { ...base, procedureId: pick.id, name: pick.name, runway: pick.runway, source: 'inferred' }
  if (cands.length > 1) res.reason = `ambiguous: ${cands.length} candidates`
  return res
}

function assignStar(
  route: string | undefined,
  airport: string,
  time: number,
  procs: Procedure[],
  known: Set<string>,
  periods: readonly RunwayUsePeriod[],
  overrides: readonly RunwayOverride[] | undefined,
  rwyFile: SectorPackage['activeRunways'],
  moved: string | undefined,
): ProcedureAssignment {
  const base = { kind: 'STAR' as const, airport }
  const raw = routeTokens(route)
  if (raw.length === 0) return { ...base, source: 'unknown', reason: 'No route filed' }
  const split = splitArrivalTokens(raw, airport, known)
  const tokens = split.tokens
  const { tiers, all: active } = runwayTiers(moved, split.hint, periods, airport, false, time, overrides, rwyFile)

  // (a) filed: last token (ignoring a trailing destination ICAO / approach token)
  const last = split.filedSearch[split.filedSearch.length - 1]
  if (last && nameLooksLikeProcedure(last.text, known, last.suffix)) {
    const suffixRunway = isRunwayDesignator(last.suffix) ? last.suffix : undefined
    const proc = matchFiled(procs, 'STAR', last.text, suffixRunway, active)
    if (proc) return { ...base, procedureId: proc.id, name: last.text, runway: proc.runway, source: 'filed' }
    if (suffixRunway || !known.has(last.text)) {
      return { ...base, name: last.text, runway: suffixRunway, source: 'filed', reason: 'Filed STAR is not defined in the sector files' }
    }
  }

  // (b) inferred: STAR whose first fix appears in the route (latest occurrence wins)
  if (tiers.length === 0) return { ...base, source: 'unknown', reason: `No active arrival runway at ${airport}` }
  const runways = tiers[0]
  const positions = new Map<string, number>()
  tokens.forEach((t, i) => positions.set(t.text, i)) // later occurrences overwrite earlier ones
  let bestIdx = -1
  let cands: Procedure[] = []
  for (const p of procs) {
    if (!runways.includes(p.runway)) continue
    const at = positions.get(p.fixes[0])
    if (at === undefined) continue
    if (at > bestIdx) {
      bestIdx = at
      cands = [p]
    } else if (at === bestIdx) cands.push(p)
  }
  if (cands.length === 0) {
    return { ...base, source: 'unknown', reason: `No STAR on runway ${runways.join('/')} starts at a route fix` }
  }
  const pick = [...cands].sort((a, b) => a.id.localeCompare(b.id))[0]
  const res: ProcedureAssignment = { ...base, procedureId: pick.id, name: pick.name, runway: pick.runway, source: 'inferred' }
  if (cands.length > 1) res.reason = `ambiguous: ${cands.length} candidates`
  return res
}

function lastTime(track: AircraftTrack): number {
  const n = track.points.length
  return n > 0 ? track.points[n - 1].time : 0
}

function firstTime(track: AircraftTrack): number {
  return track.points.length > 0 ? track.points[0].time : 0
}

/** Runway of the track's own movement, only when it happened at the procedure airport. */
function movedAt(m: RunwayMovement | undefined, airport: string | undefined): string | undefined {
  return m && airport && m.airport === airport ? m.runway : undefined
}

export function assignProcedures(
  session: Session,
  sector: SectorPackage,
  periods: readonly RunwayUsePeriod[],
  overrides?: readonly RunwayOverride[],
): Map<string, TrackAssignment> {
  const idx = indexOf(sector)
  const moves = detectMovements(session, sector).byTrack
  const out = new Map<string, TrackAssignment>()
  for (const track of session.tracks) {
    const m = moves.get(track.id)
    const a: TrackAssignment = { trackId: track.id }
    // Departure side: plan effective at the detected takeoff (else when the track first appears).
    const sidTime = m?.takeoff ? m.takeoff.time : firstTime(track)
    const sidPlan = flightPlanAt(track, sidTime) ?? track.flightPlan
    const departure = (sidPlan?.departure ?? '').toUpperCase() || undefined
    if (departure) a.departure = departure
    const sidAirport = departure
    if (sidAirport) {
      const procs = idx.byAirport.get(`SID:${sidAirport}`)
      if (procs && procs.length > 0) {
        a.sid = assignSid(sidPlan?.route, sidAirport, sidTime, procs, idx.knownFixes, periods, overrides, sector.activeRunways, movedAt(m?.takeoff, sidAirport))
      }
    }

    // Arrival side: plan effective at landing (or the last report).
    const landT = m?.landing ? m.landing.time : lastTime(track)
    const arrPlan = flightPlanAt(track, landT) ?? track.flightPlan
    const destination = (arrPlan?.destination ?? '').toUpperCase() || undefined
    if (destination) {
      a.destination = destination
      const procs = idx.byAirport.get(`STAR:${destination}`)
      if (procs && procs.length > 0) {
        const starTime = m?.landing && m.landing.airport === destination ? m.landing.time : landT
        a.star = assignStar(arrPlan?.route, destination, starTime, procs, idx.knownFixes, periods, overrides, sector.activeRunways, movedAt(m?.landing, destination))
      }
    }
    out.set(track.id, a)
  }
  return out
}
