/**
 * Separation rules (see types.ts for the agreed ruleset and SEPARATION_NOTES.md for the choices made here).
 *
 * Pure, Node-runnable (type stripping): no enums/namespaces/parameter properties, only `import type`.
 */
import type { SepAircraft, SepCpa, SepPairResult, SepRule, SepStatus, SepWarningMargins, WakeCategory } from './types'

/** Default reduced horizontal minimum for two aircraft established on final for the same runway end, NM. */
export const DEFAULT_FINAL_MINIMUM_NM = 2.5
export const DEFAULT_MARGINS: SepWarningMargins = { horizontalNm: 1, verticalFt: 500 }

/** Lower edge of the RVSM band (FL290) and its upper edge (FL410), feet. FL410 itself is still in the band. */
export const RVSM_BOTTOM_FT = 29000
export const RVSM_TOP_FT = 41000
/** Levels strictly above this use the 5 NM minimum (FL195 itself uses 3 NM). */
export const HORIZONTAL_5NM_ABOVE_FT = 19500
/** Wake minima only count when the follower is not more than this above the leader ("same level" jitter tolerance). */
export const WAKE_SAME_LEVEL_TOLERANCE_FT = 100
/** Wake minima only count when the follower is less than this below the leader. */
export const WAKE_BELOW_LIMIT_FT = 1000
/** "Behind" geometry half-angles, degrees. */
export const WAKE_TRACK_TOLERANCE_DEG = 60
export const WAKE_BEARING_TOLERANCE_DEG = 45
/** Levels are rounded to this many feet (Mode C resolution) before any vertical comparison or band selection. */
export const LEVEL_ROUND_FT = 100
/** Formation-like thresholds (see isFormationLike). */
export const FORMATION_MAX_NM = 0.5
export const FORMATION_MAX_VERTICAL_FT = 300
export const FORMATION_MAX_TRACK_DEG = 20
export const FORMATION_MAX_SPEED_KT = 20

/** Round a level to the nearest 100 ft. */
export function roundLevel(ft: number): number {
  return Math.round(ft / LEVEL_ROUND_FT) * LEVEL_ROUND_FT
}

const EARTH_RADIUS_NM = 3440.065
const DEG = Math.PI / 180

/** ICAO WTC radar minima, NM, [leader][follower]. Missing entry = no wake minimum. */
const WAKE_MIN_NM: Record<string, Record<string, number>> = {
  J: { H: 6, M: 7, L: 8 },
  H: { H: 4, M: 5, L: 6 },
  M: { L: 5 },
}

/** Wake minimum in NM for a leader/follower category pair (0 = none). */
export function wakeMinimumNm(leader: WakeCategory, follower: WakeCategory): number {
  return WAKE_MIN_NM[leader]?.[follower] ?? 0
}

// ---------------------------------------------------------------------------------------------
// Flight plan parsing
// ---------------------------------------------------------------------------------------------

const WAKE_LETTERS = 'LMHJ'

function planParts(raw: string): string[] {
  const parts = raw.trim().toUpperCase().split('/')
  // Leading formation count ("2/B738/M-...") or wake-letter prefix ("H/B744/H-..."): drop it when the rest is a full field.
  if (parts.length >= 3 && /^(\d{1,2}|[A-Z])$/.test(parts[0])) return parts.slice(1)
  return parts
}

/**
 * Wake category from the filed aircraft field: the first letter of the second "/" part
 * ("B738/M-SDE2E3FGHIRWXY/LB1" -> M). A one-letter prefix ("H/B744/H-...", "H/B744") is honoured as a fallback.
 * J = super (A388).
 */
export function parseWake(aircraftRaw?: string): WakeCategory | undefined {
  if (!aircraftRaw) return undefined
  const parts = planParts(aircraftRaw)
  if (parts.length >= 2) {
    const c = parts[1].charAt(0)
    if (c && WAKE_LETTERS.includes(c) && (parts[1].length === 1 || parts[1].charAt(1) === '-')) return c as WakeCategory
  }
  const orig = aircraftRaw.trim().toUpperCase().split('/')
  if (orig.length >= 2 && orig[0].length === 1 && WAKE_LETTERS.includes(orig[0])) return orig[0] as WakeCategory
  return undefined
}

/**
 * RVSM approval from the equipment part (text between "-" and the next "/"): "W" present -> true, absent -> false.
 * undefined when there is no equipment field.
 */
export function parseRvsm(aircraftRaw?: string): boolean | undefined {
  if (!aircraftRaw) return undefined
  for (const part of planParts(aircraftRaw)) {
    const dash = part.indexOf('-')
    if (dash < 0) continue
    const equipment = part.slice(dash + 1)
    if (equipment.length === 0) return undefined
    return equipment.includes('W')
  }
  return undefined
}

// ---------------------------------------------------------------------------------------------
// Geometry
// ---------------------------------------------------------------------------------------------

/** Great-circle distance, NM (haversine). */
export function distanceNm(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const p1 = lat1 * DEG
  const p2 = lat2 * DEG
  const dp = p2 - p1
  const dl = (lon2 - lon1) * DEG
  const h = Math.sin(dp / 2) ** 2 + Math.cos(p1) * Math.cos(p2) * Math.sin(dl / 2) ** 2
  return 2 * EARTH_RADIUS_NM * Math.asin(Math.min(1, Math.sqrt(h)))
}

function wrapLonDiff(d: number): number {
  return d > 180 ? d - 360 : d < -180 ? d + 360 : d
}

/** Bearing from point 1 to point 2, degrees [0,360), local equirectangular (ample at < 100 NM). */
export function bearingDeg(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dy = lat2 - lat1
  const dx = wrapLonDiff(lon2 - lon1) * Math.cos(((lat1 + lat2) / 2) * DEG)
  const b = Math.atan2(dx, dy) / DEG
  return b < 0 ? b + 360 : b
}

/** Smallest absolute difference between two angles, degrees [0,180]. */
export function angleDiff(a: number, b: number): number {
  return Math.abs((((a - b) % 360) + 540) % 360 - 180)
}

/** True when `follower` is behind `leader`: tracks within +-60 deg and the follower lies within +-45 deg of the leader's tail. */
export function isBehind(leader: SepAircraft, follower: SepAircraft): boolean {
  if (angleDiff(leader.heading, follower.heading) > WAKE_TRACK_TOLERANCE_DEG) return false
  const brg = bearingDeg(leader.lat, leader.lon, follower.lat, follower.lon)
  return angleDiff(brg, leader.heading + 180) <= WAKE_BEARING_TOLERANCE_DEG
}

// ---------------------------------------------------------------------------------------------
// Minima
// ---------------------------------------------------------------------------------------------

export interface RequiredVertical {
  ft: number
  rule: SepRule
  /** True when the result relies on an unknown RVSM status being treated as non-RVSM. */
  rvsmAssumed: boolean
}

/**
 * Vertical minimum for two levels (feet).
 * The HIGHER aircraft's level selects the band: above FL410 -> 2000 ft; FL290..FL410 inclusive -> 2000 ft when either
 * aircraft is not RVSM approved (unknown counts as not approved, flagged `rvsmAssumed`); otherwise 1000 ft.
 */
export function requiredVertical(levelA: number, levelB: number, rvsmA?: boolean, rvsmB?: boolean): RequiredVertical {
  const high = roundLevel(Math.max(levelA, levelB))
  if (high > RVSM_TOP_FT) return { ft: 2000, rule: 'vertical-2000-above-fl410', rvsmAssumed: false }
  if (high >= RVSM_BOTTOM_FT) {
    const knownNo = rvsmA === false || rvsmB === false
    const unknown = rvsmA === undefined || rvsmB === undefined
    if (knownNo) return { ft: 2000, rule: 'vertical-2000-non-rvsm', rvsmAssumed: false }
    if (unknown) return { ft: 2000, rule: 'vertical-2000-non-rvsm', rvsmAssumed: true }
  }
  return { ft: 1000, rule: 'vertical-1000', rvsmAssumed: false }
}

export interface RequiredHorizontal {
  nm: number
  rule: SepRule
  wake?: { leader: string; follower: string; leaderCat: WakeCategory; followerCat: WakeCategory }
  /** Set when the reduced final-approach minimum replaced the base. */
  final?: { airport: string; runway: string }
  /** Human-readable assumptions made while deciding the wake minimum (unknown categories). */
  assumptions: string[]
}

/**
 * Horizontal minimum. Base: 5 NM when EITHER aircraft is above FL195 (levels strictly > 19500 ft), else 3 NM.
 * The wake minimum applies when one aircraft (follower) is behind the other (leader) (see `isBehind`) and the follower
 * is at the leader's level (up to WAKE_SAME_LEVEL_TOLERANCE_FT above) or less than 1000 ft below; the greater wins
 * (rule 'wake' only when it exceeds the base). Unknown wake category = M, noted in `assumptions`.
 */
export function requiredHorizontal(a: SepAircraft, b: SepAircraft, levelA: number, levelB: number): RequiredHorizontal {
  levelA = roundLevel(levelA)
  levelB = roundLevel(levelB)
  const base = Math.max(levelA, levelB) > HORIZONTAL_5NM_ABOVE_FT ? 5 : 3
  let baseRule: SepRule = base === 5 ? 'horizontal-5nm' : 'horizontal-3nm'
  let baseNm = base
  let finalRef: { airport: string; runway: string } | undefined
  const fa = a.final
  const fb = b.final
  if (fa && fb && fa.airport === fb.airport && fa.runway === fb.runway) {
    // Both established on final for the same runway end: the reduced minimum replaces the base (never raises it).
    const reduced = Math.min(fa.minimumNm ?? DEFAULT_FINAL_MINIMUM_NM, fb.minimumNm ?? DEFAULT_FINAL_MINIMUM_NM)
    if (reduced < base) {
      baseNm = reduced
      baseRule = 'final-reduced'
      finalRef = { airport: fa.airport, runway: fa.runway }
    }
  }
  let best: RequiredHorizontal = { nm: baseNm, rule: baseRule, assumptions: [], ...(finalRef ? { final: finalRef } : {}) }
  const notes: string[] = []
  const orders: [SepAircraft, SepAircraft, number, number][] = [
    [a, b, levelA, levelB],
    [b, a, levelB, levelA],
  ]
  for (const [leader, follower, ll, fl] of orders) {
    const diff = fl - ll
    if (diff > WAKE_SAME_LEVEL_TOLERANCE_FT || diff <= -WAKE_BELOW_LIMIT_FT) continue
    if (!isBehind(leader, follower)) continue
    const lc = leader.wake ?? 'M'
    const fc = follower.wake ?? 'M'
    const min = wakeMinimumNm(lc, fc)
    // an unknown category is only worth a note when the assumed one actually produces a minimum above the base
    if (min > baseNm) {
      for (const x of [leader, follower]) {
        if (x.wake === undefined) notes.push(`Wake unknown for ${x.callsign} (M assumed)`)
      }
    }
    if (min > best.nm) {
      best = {
        nm: min,
        rule: 'wake',
        wake: { leader: leader.trackId, follower: follower.trackId, leaderCat: lc, followerCat: fc },
        assumptions: [],
      }
    }
  }
  best.assumptions = notes
  return best
}

// ---------------------------------------------------------------------------------------------
// Pair evaluation
// ---------------------------------------------------------------------------------------------

/** Levels used for a pair, rounded to 100 ft (Mode C resolution); rawA / rawB are the unrounded ones. */
function levelsOf(a: SepAircraft, b: SepAircraft): { la: number; lb: number; rawA: number; rawB: number; notes: string[] } {
  if (a.pressureAltitude !== undefined && b.pressureAltitude !== undefined) {
    return { la: roundLevel(a.pressureAltitude), lb: roundLevel(b.pressureAltitude), rawA: a.pressureAltitude, rawB: b.pressureAltitude, notes: [] }
  }
  const notes: string[] = []
  if (a.pressureAltitude === undefined) notes.push(`No flight level for ${a.callsign} (true altitude used)`)
  if (b.pressureAltitude === undefined) notes.push(`No flight level for ${b.callsign} (true altitude used)`)
  return { la: roundLevel(a.altitude), lb: roundLevel(b.altitude), rawA: a.altitude, rawB: b.altitude, notes }
}

/** Evaluate without the airborne check (used by evaluatePair; exported for callers that already filtered). */
export function evaluateCore(a: SepAircraft, b: SepAircraft, margins: SepWarningMargins = DEFAULT_MARGINS): SepPairResult {
  const { la, lb, rawA, rawB, notes } = levelsOf(a, b)
  const dist = distanceNm(a.lat, a.lon, b.lat, b.lon)
  const vert = Math.abs(la - lb)
  const rv = requiredVertical(la, lb, a.rvsm, b.rvsm)
  const rh = requiredHorizontal(a, b, la, lb)
  const assumptions = notes.slice()
  if (rv.rvsmAssumed) {
    if (a.rvsm === undefined) assumptions.push(`RVSM unknown for ${a.callsign}`)
    if (b.rvsm === undefined) assumptions.push(`RVSM unknown for ${b.callsign}`)
  }
  assumptions.push(...rh.assumptions)
  let status: SepStatus = 'ok'
  if (dist < rh.nm && vert < rv.ft) status = 'infringement'
  else if (dist < rh.nm + margins.horizontalNm && vert < rv.ft + margins.verticalFt) status = 'close'
  const result: SepPairResult = {
    a: a.trackId,
    b: b.trackId,
    distanceNm: dist,
    verticalFt: vert,
    rawVerticalFt: Math.abs(rawA - rawB),
    requiredHorizontalNm: rh.nm,
    requiredVerticalFt: rv.ft,
    verticalRule: rv.rule,
    horizontalRule: rh.rule,
    status,
    assumed: assumptions.length > 0,
    assumptions,
  }
  if (rh.wake) result.wake = rh.wake
  if (rh.rule === 'final-reduced' && rh.final) {
    result.finalAirport = rh.final.airport
    result.finalRunway = rh.final.runway
  }
  return result
}

/**
 * Evaluate one pair at one instant. Returns null when either aircraft is not airborne (ground traffic is never
 * evaluated). Levels are pressure altitudes when BOTH are known, otherwise true altitudes of both (flagged assumed).
 */
export function evaluatePair(a: SepAircraft, b: SepAircraft, margins: SepWarningMargins = DEFAULT_MARGINS): SepPairResult | null {
  if (!a.airborne || !b.airborne) return null
  return evaluateCore(a, b, margins)
}

/** The level (feet, rounded to 100) used for each aircraft of a pair by evaluateCore: pressure when both known, else true altitude. */
export function pairLevels(a: SepAircraft, b: SepAircraft): { a: number; b: number } {
  const l = levelsOf(a, b)
  return { a: l.la, b: l.lb }
}

// ---------------------------------------------------------------------------------------------
// CPA
// ---------------------------------------------------------------------------------------------

function project(a: SepAircraft, dtSeconds: number): SepAircraft {
  const vNm = (a.speed * dtSeconds) / 3600
  const hdg = a.heading * DEG
  const lat = a.lat + (vNm * Math.cos(hdg)) / 60
  const lon = a.lon + (vNm * Math.sin(hdg)) / (60 * Math.max(0.01, Math.cos(a.lat * DEG)))
  const dz = ((a.verticalRate ?? 0) * dtSeconds) / 60
  const p: SepAircraft = { ...a, lat, lon, altitude: a.altitude + dz }
  if (a.pressureAltitude !== undefined) p.pressureAltitude = a.pressureAltitude + dz
  return p
}

/**
 * Closest point of approach within `lookAheadSeconds`: both aircraft fly straight at constant ground speed/heading in
 * a local flat projection (error negligible < 100 NM); vertical uses `verticalRate` (0 when unknown). Time is clamped
 * to [0, lookAhead] (0 when diverging). `infringement` re-applies the minima (levels, wake geometry) at that moment.
 */
export function cpa(a: SepAircraft, b: SepAircraft, lookAheadSeconds = 300): SepCpa {
  const latMid = ((a.lat + b.lat) / 2) * DEG
  const k = 60 * Math.cos(latMid)
  const rx = wrapLonDiff(b.lon - a.lon) * k
  const ry = (b.lat - a.lat) * 60
  const va = a.speed / 3600
  const vb = b.speed / 3600
  const vx = vb * Math.sin(b.heading * DEG) - va * Math.sin(a.heading * DEG)
  const vy = vb * Math.cos(b.heading * DEG) - va * Math.cos(a.heading * DEG)
  const v2 = vx * vx + vy * vy
  let t = v2 > 1e-12 ? -(rx * vx + ry * vy) / v2 : 0
  t = Math.min(Math.max(t, 0), lookAheadSeconds)
  const dx = rx + vx * t
  const dy = ry + vy * t
  const distance = Math.sqrt(dx * dx + dy * dy)
  const pa = project(a, t)
  const pb = project(b, t)
  const { la, lb } = levelsOf(pa, pb)
  const vertical = Math.abs(la - lb)
  const rv = requiredVertical(la, lb, a.rvsm, b.rvsm)
  const rh = requiredHorizontal(pa, pb, la, lb)
  return { inSeconds: t, distanceNm: distance, verticalFt: vertical, infringement: distance < rh.nm && vertical < rv.ft }
}

/**
 * Instantaneous formation-like test for a pair (single sample): distance <= 0.5 NM, vertical (rounded levels) <= 300 ft,
 * track difference <= 20 deg and ground speed difference <= 20 kt. The scan flags an event as `formation` when >= 70 %
 * of its infringing samples satisfy this.
 */
export function isFormationLike(a: SepAircraft, b: SepAircraft): boolean {
  const { la, lb } = levelsOf(a, b)
  return formationSample(distanceNm(a.lat, a.lon, b.lat, b.lon), Math.abs(la - lb), a, b)
}

/** Formation test on precomputed distance / vertical (used by the scan to avoid recomputing them). */
export function formationSample(distNm: number, verticalFt: number, a: SepAircraft, b: SepAircraft): boolean {
  return (
    distNm <= FORMATION_MAX_NM &&
    verticalFt <= FORMATION_MAX_VERTICAL_FT &&
    angleDiff(a.heading, b.heading) <= FORMATION_MAX_TRACK_DEG &&
    Math.abs(a.speed - b.speed) <= FORMATION_MAX_SPEED_KT
  )
}
