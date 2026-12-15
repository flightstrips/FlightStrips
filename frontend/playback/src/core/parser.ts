/**
 * Streaming parser for EuroScope message-log recordings.
 *
 * Deliberately self-contained: the only import is `import type` (erased), so Node can execute
 * this file directly (type stripping) for real-file validation, and it has no DOM/Node API
 * dependencies other than TextDecoder/DOMException (available in browsers, workers and Node).
 *
 * File format (validated against the 235 MB EKDK recording, see CORE_NOTES.md):
 *   [HH:MM:SS >>>> EKDK_CTR]          <- header, one per message; clock has 1 s resolution
 *   @N:CALLSIGN:squawk:rating:lat:lon:altFt:gs:pbh:pressureDiff     (also @S standby, @Y ident)
 *   #STCALLSIGN:lat:lon:trueAltFt:aglFt:pbh:noseWheel                (fast "stopped" report)
 *   #APCALLSIGN:SERVER:cid:...        pilot connected
 *   #DPCALLSIGN:cid                   pilot disconnected
 *   %CALLSIGN:frequency:facility:...  controller position update
 *   #DACALLSIGN:cid                   controller disconnected
 *   $FPCALLSIGN:to:rules:type:tas:dep:etd:atd:alt:dest:hh:mm:fh:fm:alt2:remarks:route
 *   $AMfrom:SERVER:CALLSIGN:rules:type:...   flight plan amendment (same layout as $FP from `rules`)
 *   $CQ / #PC / $HO / $HA                    track ownership and tactical assignments (see src/control/types.ts)
 */
import type { AssignmentEvent, AssignmentKind, TrackingEvent, TrackingEventType } from '../control/types'
import type { ClearedLevelEvent, HoldEvent } from '../holds/types'
import type {
  CompactTrack,
  ControllerPresence,
  FlightPlan,
  FlightPlanRevision,
  ImportDiagnostics,
  ParseResult,
  SessionSummary,
} from './types'

/** A report gap larger than this (seconds) breaks the track: no interpolation, no trail across it. */
export const DEFAULT_MAX_GAP_SECONDS = 30
export const SECONDS_PER_DAY = 86400
export const FLAG_FAST = 1
export const FLAG_BREAK = 2
export const NO_SQUAWK = 0xffff
/** Lines longer than this are considered garbage (binary file?) and dropped. */
const MAX_LINE_BYTES = 1 << 20
const MAX_WARNINGS = 60
/** Controller positions normally report about every 25 seconds. Allow for several missed updates. */
const CONTROLLER_REPORT_TIMEOUT = 90
/** Reported ground speeds outside [0, this] are treated as client glitches and replaced. */
export const MAX_PLAUSIBLE_SPEED_KT = 3000
/** An `@` pressure delta beyond this many feet (either sign) is treated as garbage and ignored. */
export const MAX_PRESSURE_DELTA_FT = 3000
const KNOTS_PER_MPS = 1.943844
const EARTH_RADIUS_M = 6371008.8
const RAD = Math.PI / 180

export interface ParseOptions {
  id?: string
  name?: string
  /** Epoch ms stamped on the session; defaults to Date.now() at finish. */
  importedAt?: number
  maxGapSeconds?: number
}

export interface ParseStreamOptions extends ParseOptions {
  totalBytes?: number
  /** 0..1 */
  onProgress?: (progress: number) => void
  signal?: AbortSignal
}

/** Decode the packed pitch/bank/heading word to a true heading in degrees [0,360). */
export function decodeHeading(pbh: number): number {
  return (((pbh >>> 2) & 1023) * 360) / 1024
}

/** Squawk text -> compact code (digits as decimal integer) or NO_SQUAWK. Only 4-digit octal-ish codes are valid. */
export function squawkToCode(text: string | undefined): number {
  if (text === undefined) return NO_SQUAWK
  const s = text.trim()
  return /^[0-7]{1,4}$/.test(s) ? parseInt(s, 10) : NO_SQUAWK
}

export function codeToSquawk(code: number): string | undefined {
  return code === NO_SQUAWK ? undefined : String(code).padStart(4, '0')
}

// ---------------------------------------------------------------------------------------------
// line classification
// ---------------------------------------------------------------------------------------------

const K_OTHER = 0
const K_STANDARD = 1 // @
const K_FAST = 2 // #ST
const K_DP = 3
const K_AP = 4
const K_FP = 5
const K_AM = 6
const K_UNSUPPORTED = 7 // #SL, ^
const K_CQ = 8 // $CQ client query: SC scratchpad, TA cleared level, IT / DR / HT tracking, FA final level
const K_PC = 9 // #PC controller-to-controller: CCP:TA, CCP:SC, CCP:IH, CCP:FA
const K_ATC = 10 // % controller position
const K_DA = 11 // #DA controller disconnected
const K_HO = 12 // $HO transfer started
const K_HA = 13 // $HA transfer accepted

function classify(c0: number, c1: number, c2: number): number {
  switch (c0) {
    case 37: // %
      return K_ATC
    case 64: // @
      return K_STANDARD
    case 94: // ^
      return K_UNSUPPORTED
    case 35: // #
      if (c1 === 83) {
        if (c2 === 84) return K_FAST // #ST
        if (c2 === 76) return K_UNSUPPORTED // #SL
        return K_OTHER
      }
      if (c1 === 68 && c2 === 80) return K_DP // #DP
      if (c1 === 68 && c2 === 65) return K_DA // #DA
      if (c1 === 65 && c2 === 80) return K_AP // #AP
      if (c1 === 80 && c2 === 67) return K_PC // #PC
      return K_OTHER
    case 36: // $
      if (c1 === 70 && c2 === 80) return K_FP // $FP
      if (c1 === 65 && c2 === 77) return K_AM // $AM
      if (c1 === 67 && c2 === 81) return K_CQ // $CQ
      if (c1 === 72 && c2 === 79) return K_HO // $HO
      if (c1 === 72 && c2 === 65) return K_HA // $HA
      return K_OTHER
    default:
      return K_OTHER
  }
}

/** "[HH:MM:SS" at `get(0..8)` -> seconds of day, or -1. */
function clockFromCodes(len: number, at: (i: number) => number): number {
  if (len < 9 || at(0) !== 91 || at(3) !== 58 || at(6) !== 58) return -1
  const h1 = at(1) - 48
  const h2 = at(2) - 48
  const m1 = at(4) - 48
  const m2 = at(5) - 48
  const s1 = at(7) - 48
  const s2 = at(8) - 48
  if (h1 < 0 || h1 > 9 || h2 < 0 || h2 > 9 || m1 < 0 || m1 > 9 || m2 < 0 || m2 > 9 || s1 < 0 || s1 > 9 || s2 < 0 || s2 > 9) {
    return -1
  }
  const h = h1 * 10 + h2
  const m = m1 * 10 + m2
  const s = s1 * 10 + s2
  if (h > 23 || m > 59 || s > 59) return -1
  return h * 3600 + m * 60 + s
}

function num(s: string | undefined): number {
  return s === undefined || s.length === 0 ? NaN : Number(s)
}

function nz(s: string | undefined): string | undefined {
  if (s === undefined) return undefined
  const t = s.trim()
  return t.length === 0 ? undefined : t
}

const CALLSIGN_RE = /^[A-Z0-9_-]{1,16}$/

/** The header's callsign identifies the recording client, regardless of message direction or sender. */
function recorderFromCodes(len: number, at: (i: number) => number): string | undefined {
  if (len < 17 || len > 32 || at(9) !== 32 || at(14) !== 32 || at(len - 1) !== 93) return
  const direction = String.fromCharCode(at(10), at(11), at(12), at(13))
  if (!/^(?:>>>>|<<<[0-9A-Z]|[0-9]>>[0-9])$/.test(direction)) return
  let callsign = ''
  for (let i = 15; i < len - 1; i++) callsign += String.fromCharCode(at(i))
  return normCallsign(callsign)
}

function normCallsign(s: string | undefined): string | undefined {
  if (s === undefined) return undefined
  const c = s.trim().toUpperCase()
  return CALLSIGN_RE.test(c) ? c : undefined
}

function headingDiff(a: number, b: number): number {
  const d = Math.abs(a - b) % 360
  return d > 180 ? 360 - d : d
}

function distanceMeters(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dLat = (lat2 - lat1) * RAD
  const dLon = (lon2 - lon1) * RAD * Math.cos(((lat1 + lat2) / 2) * RAD)
  return EARTH_RADIUS_M * Math.sqrt(dLat * dLat + dLon * dLon)
}

// ---------------------------------------------------------------------------------------------
// holds (scratchpad) and cleared levels
// ---------------------------------------------------------------------------------------------

const HOLD_RE = /(?:^|\/)(HOLD_EAT|XHOLD|HOLD)\/([A-Z0-9]{1,12})(?:\/|$)/
/** Cleared-level values 1..99 are approach-clearance codes (1 = approach, 2 = ...), not feet. */
const MAX_APPROACH_CODE = 99
/** A hold event without an open connection binds to a track that starts within this many seconds. */
export const HOLD_TRACK_BIND_SECONDS = 120

/**
 * Cheap byte pre-filter so only the used `$CQ` / `#PC` subtypes are decoded (the bulk are `ACC`, `WH` and `ST`):
 * `$CQ<from>:<to>:<TYPE>:` with TYPE in SC TA IT DR HT FA, `#PC<from>:<to>:CCP:<TYPE>:` with TYPE in SC TA IH FA.
 */
function controlCandidate(pc: boolean, b: Uint8Array, s: number, e: number): boolean {
  let i = s + 3
  let colons = 0
  for (; i < e; i++) {
    if (b[i] === 58 && ++colons === 2) break
  }
  if (colons < 2) return false
  i++
  if (pc) {
    if (b[i] !== 67 || b[i + 1] !== 67 || b[i + 2] !== 80 || b[i + 3] !== 58) return false // "CCP:"
    i += 4
  }
  if (i + 2 >= e || b[i + 2] !== 58) return false
  const a = b[i]
  const c = b[i + 1]
  if (a === 83) return c === 67 // SC
  if (a === 84) return c === 65 // TA
  if (a === 70) return c === 65 // FA
  if (pc) return a === 73 && c === 72 // IH
  return (a === 73 && c === 84) || (a === 68 && c === 82) || (a === 72 && c === 84) // IT, DR, HT
}

// ---------------------------------------------------------------------------------------------
// track ownership and tactical assignments
// ---------------------------------------------------------------------------------------------

const CONTROLLER_RE = /^[A-Z0-9_-]{2,16}$/

function normController(s: string | undefined): string | undefined {
  if (s === undefined) return undefined
  const c = s.trim().toUpperCase()
  return CONTROLLER_RE.test(c) ? c : undefined
}

/** `H270` heading, `S250` speed, `M80` Mach, `R2000` rate. Zero cancels. */
const ASSIGN_RE = /^([HSMR])(\d{1,5})$/
const ASSIGN_KIND: Record<string, AssignmentKind> = { H: 'heading', S: 'speed', M: 'mach', R: 'rate' }
/** Five-letter name codes and terminal RNAV waypoints (`CH631`); three-letter navaid idents are checked against the word list. */
const FIX_RE = /^(?:[A-Z]{5}|[A-Z]{2}\d{3}|[A-Z]{3})$/
/** Three- and five-letter scratchpad words that are not fixes (ground states, plugin keywords, common free text). */
const NOT_A_FIX = new Set([
  'ARR', 'DEP', 'EXP', 'RWY', 'VOR', 'NDB', 'DCT', 'ILS', 'VIS', 'APP', 'GND', 'TWR', 'CTR', 'OBS', 'SID', 'RNP', 'RNV', 'OLD', 'NEW',
  'HMM', 'REL', 'MIL', 'MAY', 'BIG', 'YES', 'NIL', 'CLR', 'VFR', 'IFR', 'REQ', 'ACK', 'CPT', 'OPS', 'FPL', 'ATC', 'WX', 'TBN',
  'START', 'CLEAR', 'TAXIN', 'DEICE', 'ABORT', 'READY', 'CHECK', 'HELLO', 'SORRY',
])

interface OwnershipState {
  owner?: string
  /** Controller the track is offered to while a transfer is in progress. */
  offer?: string
}

/** A state sync in progress: `#PC<by>:<to>:CCP:IH:<CALL>` followed, in the same second, by what is in force. */
interface SyncBlock {
  key: string
  time: number
  callsign: string
  by: string
  /** A direct-to fix was part of the sync. */
  direct: boolean
}

interface AssignedState {
  heading?: number
  direct?: string
  speed?: number
  mach?: number
  rate?: number
  finalLevel?: number
}

// ---------------------------------------------------------------------------------------------
// flight plans
// ---------------------------------------------------------------------------------------------

/** "B738/M-SDE2E3FGHIRWXY/LB1" -> "B738"; "H/B744/L" -> "B744". */
export function aircraftTypeCode(raw: string): string {
  const parts = raw.split('/')
  const code = parts.length >= 3 && parts[0].length === 1 ? parts[1] : parts[0]
  return code.trim()
}

/** `hh`/`mm` enroute fields -> "HHMM", or undefined when absent or zero. */
function enrouteTime(hh: string | undefined, mm: string | undefined): string | undefined {
  const h = Number(hh)
  const m = Number(mm)
  if (!hh?.trim() || !mm?.trim() || !Number.isInteger(h) || !Number.isInteger(m) || h < 0 || m < 0 || m > 59 || h * 60 + m === 0) return undefined
  return String(h).padStart(2, '0') + String(m).padStart(2, '0')
}

/** `f[start]` is the flight rules field (I/V/...). Returns null if too short to contain a destination. */
function parseFlightPlanFields(f: string[], start: number): FlightPlan | null {
  if (f.length < start + 8) return null
  const raw = nz(f[start + 1])
  const plan: FlightPlan = {}
  if (raw) {
    plan.aircraft = aircraftTypeCode(raw) || undefined
    plan.aircraftRaw = raw
  }
  const set = <K extends keyof FlightPlan>(key: K, value: string | undefined) => {
    if (value !== undefined) plan[key] = value as FlightPlan[K]
  }
  set('rules', nz(f[start]))
  set('cruiseSpeed', nz(f[start + 2]))
  set('departure', nz(f[start + 3]))
  set('departureTime', nz(f[start + 4]))
  set('cruiseAltitude', nz(f[start + 6]))
  set('enrouteTime', enrouteTime(f[start + 8], f[start + 9]))
  set('destination', nz(f[start + 7]))
  set('alternate', nz(f[start + 12]))
  set('remarks', nz(f[start + 13]))
  if (f.length > start + 14) set('route', nz(f.slice(start + 14).join(':')))
  return plan
}

const FP_KEYS: (keyof FlightPlan)[] = [
  'aircraft',
  'aircraftRaw',
  'departure',
  'destination',
  'route',
  'rules',
  'cruiseSpeed',
  'cruiseAltitude',
  'alternate',
  'remarks',
  'departureTime',
  'enrouteTime',
]

function samePlan(a: FlightPlan, b: FlightPlan): boolean {
  for (const k of FP_KEYS) if (a[k] !== b[k]) return false
  return true
}

function stripRevision(r: FlightPlanRevision): FlightPlan {
  const { time: _t, message: _m, ...plan } = r
  void _t
  void _m
  return plan
}

// ---------------------------------------------------------------------------------------------
// track builder (growable struct-of-arrays)
// ---------------------------------------------------------------------------------------------

class TrackBuilder {
  readonly id: string
  readonly callsign: string
  readonly fps: FlightPlanRevision[]
  endTime: number | undefined
  n = 0
  private cap = 16
  private time = new Float64Array(16)
  private lat = new Float64Array(16)
  private lon = new Float64Array(16)
  private alt = new Float64Array(16)
  private pa = new Float64Array(16)
  private spd = new Float64Array(16)
  private hdg = new Float64Array(16)
  private sq = new Uint16Array(16)
  private flags = new Uint8Array(16)
  private readonly maxGap: number
  /** counters surfaced in diagnostics */
  merged = 0
  breaks = 0
  /** Latest accepted `@` pressure delta of this connection (NaN until one is seen); carried onto `#ST` reports. */
  private carriedDelta = NaN
  /** Points with a known pressure altitude (for diagnostics). */
  knownPressure = 0

  constructor(id: string, callsign: string, fps: FlightPlanRevision[], maxGap: number) {
    this.id = id
    this.callsign = callsign
    this.fps = fps
    this.maxGap = maxGap
  }

  private grow() {
    const cap = this.cap * 2
    const g64 = (a: Float64Array) => {
      const b = new Float64Array(cap)
      b.set(a)
      return b
    }
    this.time = g64(this.time)
    this.lat = g64(this.lat)
    this.lon = g64(this.lon)
    this.alt = g64(this.alt)
    this.pa = g64(this.pa)
    this.spd = g64(this.spd)
    this.hdg = g64(this.hdg)
    const sq = new Uint16Array(cap)
    sq.set(this.sq)
    this.sq = sq
    const fl = new Uint8Array(cap)
    fl.set(this.flags)
    this.flags = fl
    this.cap = cap
  }

  private same(i: number, lat: number, lon: number, alt: number, pa: number, spd: number, hdg: number, sq: number): boolean {
    return (
      this.lat[i] === lat &&
      this.lon[i] === lon &&
      Math.abs(this.alt[i] - alt) < 1 &&
      (Number.isNaN(pa) ? Number.isNaN(this.pa[i]) : Math.abs(this.pa[i] - pa) <= 1) &&
      Math.abs(this.spd[i] - spd) < 0.5 &&
      headingDiff(this.hdg[i], hdg) < 0.5 &&
      this.sq[i] === sq
    )
  }

  /**
   * Append a report. `spd` NaN means "not reported" (#ST): derived from displacement when the previous
   * point is 2-15 s old, otherwise carried from it. `sq` NO_SQUAWK means "not reported": carried.
   *
   * Consecutive reports that are indistinguishable (same position, <1 ft, <0.5 kt, <0.5 deg, same squawk)
   * are run-length merged: the 2nd point of a run keeps getting its time extended, so a parked aircraft
   * costs two points instead of one per second, while still reproducing every second of its presence.
   * Merging never crosses a gap break (and also requires the same pressure altitude within 1 ft).
   *
   * `delta` is the pressure delta (feet) of an `@` report, NaN when the report had none or it was rejected
   * (pressure altitude unknown). For `fast` reports it is ignored: the connection's latest accepted delta is
   * carried (also across gap breaks), unknown while none has been seen.
   */
  add(time: number, lat: number, lon: number, alt: number, delta: number, spd: number, hdg: number, sq: number, fast: boolean): void {
    if (fast) delta = this.carriedDelta
    else if (!Number.isNaN(delta)) this.carriedDelta = delta
    const pa = alt + delta // NaN when delta is NaN
    const n = this.n
    let flags = fast ? FLAG_FAST : 0
    if (n > 0) {
      const li = n - 1
      const dt = time - this.time[li]
      // squawk is carried within the connection, also across gap breaks
      if (sq === NO_SQUAWK) sq = this.sq[li]
      if (dt > this.maxGap) {
        flags |= FLAG_BREAK
        this.breaks++
        // Not reported (#ST) after a break: the displacement is meaningless across a gap, so carry the
        // previous point's speed (an estimate) instead of showing 0 kt.
        if (Number.isNaN(spd)) spd = this.spd[li]
      } else {
        if (Number.isNaN(spd)) {
          if (dt >= 2 && dt <= 15) {
            spd = (distanceMeters(this.lat[li], this.lon[li], lat, lon) / dt) * KNOTS_PER_MPS
          } else {
            spd = this.spd[li]
          }
        }
        if (n >= 2 && (this.flags[li] & FLAG_BREAK) === 0) {
          if (this.same(li, lat, lon, alt, pa, spd, hdg, sq) && this.same(li - 1, lat, lon, alt, pa, spd, hdg, sq)) {
            this.time[li] = time
            this.merged++
            return
          }
        }
      }
    } else if (Number.isNaN(spd)) {
      spd = 0
    }
    if (n === this.cap) this.grow()
    this.time[n] = time
    this.lat[n] = lat
    this.lon[n] = lon
    this.alt[n] = alt
    this.pa[n] = pa
    if (!Number.isNaN(pa)) this.knownPressure++
    this.spd[n] = spd
    this.hdg[n] = hdg
    this.sq[n] = sq
    this.flags[n] = flags
    this.n = n + 1
  }

  get firstTime(): number {
    return this.n > 0 ? this.time[0] : Infinity
  }

  toCompact(): CompactTrack {
    const n = this.n
    const t: CompactTrack = {
      id: this.id,
      callsign: this.callsign,
      count: n,
      time: this.time.slice(0, n),
      lat: this.lat.slice(0, n),
      lon: this.lon.slice(0, n),
      altitude: this.alt.slice(0, n),
      pressureAltitude: this.pa.slice(0, n),
      speed: this.spd.slice(0, n),
      heading: this.hdg.slice(0, n),
      squawk: this.sq.slice(0, n),
      flags: this.flags.slice(0, n),
    }
    if (this.fps.length > 0) {
      t.flightPlans = this.fps.map((r) => ({ ...r }))
      t.flightPlan = stripRevision(this.fps[this.fps.length - 1])
    }
    if (this.endTime !== undefined) t.endTime = this.endTime
    return t
  }
}

interface Connection {
  cid: string | undefined
  closed: boolean
  track: TrackBuilder | null
  fps: FlightPlanRevision[]
}

interface CallsignState {
  trackCount: number
  conn: Connection | null
}

// ---------------------------------------------------------------------------------------------
// parser
// ---------------------------------------------------------------------------------------------

export class RecordingParser {
  private readonly options: ParseOptions
  private readonly maxGap: number
  private readonly decoder = new TextDecoder('latin1')
  private carry: Uint8Array | null = null
  private firstLine = true

  private readonly states = new Map<string, CallsignState>()
  private readonly tracks: TrackBuilder[] = []

  // clock
  private headerCount = 0
  private prevRaw = -1
  private day = 0
  private time = 0
  private started = false
  private startTime = 0
  private endTime = 0

  // diagnostics
  private totalMessages = 0
  private positionReports = 0
  private fastReports = 0
  private malformed = 0
  private unsupported = 0
  private rollovers = 0
  private clockRegressions = 0
  private disconnects = 0
  private reconnects = 0
  private flightPlanRevisions = 0
  private droppedLongLines = 0
  private positionsBeforeHeader = 0
  private mismatchedDisconnects = 0
  private sanitizedSpeeds = 0
  private pressureDeltaRejected = 0
  private holdMessages = 0
  private clearedLevelMessages = 0
  private trackingMessages = 0
  private assignmentMessages = 0
  private readonly trackingEvents: TrackingEvent[] = []
  private readonly assignments: AssignmentEvent[] = []
  /** Per callsign: who tracks it and any transfer in progress (for de-duplication and the assignment owner check). */
  private readonly ownership = new Map<string, OwnershipState>()
  /** Per callsign: assignments in force (for de-duplication). */
  private readonly assigned = new Map<string, AssignedState>()
  private sync: SyncBlock | null = null
  private readonly holdEvents: HoldEvent[] = []
  private readonly clearedLevels: ClearedLevelEvent[] = []
  private readonly workingControllers = new Map<string, { frequencyKHz: number; from: number; lastReport: number }>()
  private readonly controllerPresence: ControllerPresence[] = []
  private readonly recorderCallsigns = new Set<string>()
  /** Per callsign de-duplication memory: last hold / cancel / eat key, and last raw cleared level. */
  private readonly holdMemory = new Map<string, { hold?: string; cancel?: string; eat?: string; ta?: number }>()
  private readonly warnings: string[] = []
  private readonly warned = new Set<string>()

  constructor(options: ParseOptions = {}) {
    this.options = options
    this.maxGap = options.maxGapSeconds ?? DEFAULT_MAX_GAP_SECONDS
  }

  // ---- input ---------------------------------------------------------------------------

  /** Feed raw bytes (any chunking; lines may span chunks). Text is decoded as latin1 (ASCII-safe). */
  pushChunk(chunk: Uint8Array): void {
    const len = chunk.length
    let pos = 0
    if (this.carry) {
      const nl = chunk.indexOf(10, 0)
      if (nl < 0) {
        if (this.carry.length + len > MAX_LINE_BYTES) {
          this.droppedLongLines++
          this.carry = null
          // keep discarding until a newline shows up
          this.discarding = true
          return
        }
        const joined = new Uint8Array(this.carry.length + len)
        joined.set(this.carry, 0)
        joined.set(chunk, this.carry.length)
        this.carry = joined
        return
      }
      const joined = new Uint8Array(this.carry.length + nl)
      joined.set(this.carry, 0)
      joined.set(chunk.subarray(0, nl), this.carry.length)
      this.carry = null
      this.processBytes(joined, 0, joined.length)
      pos = nl + 1
    } else if (this.discarding) {
      const nl = chunk.indexOf(10, 0)
      if (nl < 0) return
      this.discarding = false
      pos = nl + 1
    }
    while (pos < len) {
      const nl = chunk.indexOf(10, pos)
      if (nl < 0) {
        this.carry = chunk.slice(pos)
        break
      }
      this.processBytes(chunk, pos, nl)
      pos = nl + 1
    }
  }
  private discarding = false

  /** Feed one already-decoded line (no trailing newline). Used by tests and text-based callers. */
  pushLine(line: string): void {
    let l = line
    if (l.length > 0 && l.charCodeAt(l.length - 1) === 13) l = l.slice(0, -1)
    if (this.firstLine) {
      this.firstLine = false
      if (l.charCodeAt(0) === 0xfeff) l = l.slice(1)
    }
    if (l.length === 0) return
    const c0 = l.charCodeAt(0)
    if (c0 === 91) {
      this.onHeader(l.length, (i) => l.charCodeAt(i))
      return
    }
    this.totalMessages++
    const kind = classify(c0, l.charCodeAt(1), l.charCodeAt(2))
    if (kind !== K_OTHER) this.handle(kind, l)
  }

  private processBytes(b: Uint8Array, s: number, e: number): void {
    if (e > s && b[e - 1] === 13) e--
    if (this.firstLine) {
      this.firstLine = false
      if (e - s >= 3 && b[s] === 0xef && b[s + 1] === 0xbb && b[s + 2] === 0xbf) s += 3
    }
    if (e <= s) return
    const c0 = b[s]
    if (c0 === 91) {
      this.onHeader(e - s, (i) => b[s + i])
      return
    }
    this.totalMessages++
    const kind = classify(c0, b[s + 1], b[s + 2])
    if (kind === K_OTHER) return
    if ((kind === K_CQ || kind === K_PC) && !controlCandidate(kind === K_PC, b, s, e)) return
    this.handle(kind, this.decoder.decode(b.subarray(s, e)))
  }

  /** Flush a trailing unterminated line and build the result. */
  finish(): ParseResult {
    if (this.carry) {
      const c = this.carry
      this.carry = null
      this.processBytes(c, 0, c.length)
    }
    this.endSync()
    this.bindTracks()
    for (const callsign of this.workingControllers.keys()) this.closeController(callsign, this.endTime + 1)
    this.controllerPresence.sort((a, b) => a.from - b.from)
    let gapBreaks = 0
    let merged = 0
    let points = 0
    let knownPressure = 0
    const compact: CompactTrack[] = []
    for (const t of this.tracks) {
      gapBreaks += t.breaks
      merged += t.merged
      points += t.n
      knownPressure += t.knownPressure
      compact.push(t.toCompact())
    }
    if (this.clockRegressions > 0) {
      this.warn(`clockreg-summary`, `${this.clockRegressions} message clock value(s) went backwards and were clamped to the previous time.`)
    }
    if (this.positionsBeforeHeader > 0) {
      this.warn('pre-header', `${this.positionsBeforeHeader} position report(s) appeared before any [hh:mm:ss] header and were dropped.`)
    }
    if (this.sanitizedSpeeds > 0) {
      this.warn('speed-glitch', `${this.sanitizedSpeeds} @ report(s) carried an implausible ground speed (outside 0-${MAX_PLAUSIBLE_SPEED_KT} kt); positions kept, speed replaced by a derived value.`)
    }
    if (this.droppedLongLines > 0) {
      this.warn('long-lines', `${this.droppedLongLines} over-long line(s) (>1 MiB) were discarded; the file may not be a text log.`)
    }
    if (this.mismatchedDisconnects > 0) {
      this.warn('dp-mismatch', `${this.mismatchedDisconnects} #DP disconnect(s) carried a different CID than the connection on record and were ignored.`)
    }
    const diagnostics: ImportDiagnostics = {
      totalMessages: this.totalMessages,
      positionReports: this.positionReports,
      fastReports: this.fastReports,
      malformed: this.malformed,
      unsupported: this.unsupported,
      warnings: this.warnings,
      rollovers: this.rollovers,
      clockRegressions: this.clockRegressions,
      disconnects: this.disconnects,
      reconnects: this.reconnects,
      gapBreaks,
      mergedReports: merged,
      pointCount: points,
      flightPlanRevisions: this.flightPlanRevisions,
      sanitizedSpeeds: this.sanitizedSpeeds,
      holdMessages: this.holdMessages,
      clearedLevelMessages: this.clearedLevelMessages,
      trackingMessages: this.trackingMessages,
      assignmentMessages: this.assignmentMessages,
      pressureDeltaRejected: this.pressureDeltaRejected,
      pressureAltitude: { known: knownPressure, unknown: points - knownPressure },
    }
    const summary: SessionSummary = {
      id: this.options.id ?? makeId(),
      name: this.options.name ?? 'Recording',
      importedAt: this.options.importedAt ?? Date.now(),
      startTime: this.started ? this.startTime : 0,
      endTime: this.started ? this.endTime : 0,
      aircraftCount: compact.length,
      reportCount: this.positionReports + this.fastReports,
      diagnostics,
      holdEvents: this.holdEvents,
      clearedLevels: this.clearedLevels,
      controllerPresence: this.controllerPresence,
      recorderCallsigns: [...this.recorderCallsigns],
      trackingEvents: this.trackingEvents,
      assignments: this.assignments,
    }
    return { summary, tracks: compact, headerCount: this.headerCount }
  }

  // ---- clock ---------------------------------------------------------------------------

  private onHeader(len: number, at: (i: number) => number): void {
    const raw = clockFromCodes(len, at)
    if (raw < 0) {
      this.malformed++
      this.warn('bad-header', 'Unreadable [hh:mm:ss ...] header line(s) were ignored; following messages reuse the previous timestamp.')
      return
    }
    this.headerCount++
    const recorder = recorderFromCodes(len, at)
    if (recorder) this.recorderCallsigns.add(recorder)
    if (this.prevRaw >= 0 && raw < this.prevRaw && this.prevRaw - raw > SECONDS_PER_DAY / 2) {
      this.day++
      this.rollovers++
    }
    this.prevRaw = raw
    let t = raw + this.day * SECONDS_PER_DAY
    if (this.started && t < this.time) {
      this.clockRegressions++
      if (this.clockRegressions <= 5) {
        this.warn(`clockreg-${this.clockRegressions}`, `Log clock went backwards by ${this.time - t}s near ${formatClock(this.time)}; clamped so time never decreases.`)
      }
      t = this.time
    }
    if (!this.started) {
      this.started = true
      this.startTime = t
    }
    this.time = t
    if (t > this.endTime) this.endTime = t
  }

  private warn(key: string, message: string): void {
    if (this.warned.has(key) || this.warnings.length >= MAX_WARNINGS) return
    this.warned.add(key)
    this.warnings.push(message)
  }

  // ---- message handlers ----------------------------------------------------------------

  private handle(kind: number, text: string): void {
    switch (kind) {
      case K_STANDARD:
        this.onStandard(text)
        break
      case K_FAST:
        this.onFast(text)
        break
      case K_AP:
        this.onAddPilot(text)
        break
      case K_DP:
        this.onDeletePilot(text)
        break
      case K_ATC:
        this.onControllerPosition(text)
        break
      case K_DA: {
        const callsign = normCallsign(text.slice(3).split(':', 1)[0])
        if (this.started && callsign) this.closeController(callsign, this.time)
        break
      }
      case K_FP:
        this.onFlightPlan(text, 'FP')
        break
      case K_AM:
        this.onFlightPlan(text, 'AM')
        break
      case K_UNSUPPORTED:
        this.unsupported++
        break
      case K_CQ:
        this.onClientQuery(text)
        break
      case K_PC:
        this.onControllerMessage(text)
        break
      case K_HO:
      case K_HA: {
        // $HO<from>:<to>:<CALL> / $HA<accepting>:<previous>:<CALL>
        this.endSync()
        const f = text.slice(3).split(':')
        if (f.length >= 3 && this.started) this.onTracking(kind === K_HO ? 'handoff' : 'accept', f[0], f[2], f[1])
        break
      }
    }
  }

  private onControllerPosition(text: string): void {
    if (!this.started) return
    const [call, channel, facility] = text.slice(1).split(':', 3)
    const callsign = normCallsign(call)
    if (!callsign || !/^\d{5}$/.test(channel ?? '') || !/^[0-6]$/.test(facility ?? '')) return
    const frequencyKHz = 100000 + Number(channel)
    if (frequencyKHz < 118000 || frequencyKHz >= 137000 || facility === '0') {
      this.closeController(callsign, this.time)
      return
    }
    const current = this.workingControllers.get(callsign)
    if (current?.frequencyKHz === frequencyKHz && this.time < current.lastReport + CONTROLLER_REPORT_TIMEOUT) {
      current.lastReport = this.time
      return
    }
    this.closeController(callsign, this.time)
    this.workingControllers.set(callsign, { frequencyKHz, from: this.time, lastReport: this.time })
  }

  private closeController(callsign: string, time: number): void {
    const current = this.workingControllers.get(callsign)
    if (!current) return
    this.workingControllers.delete(callsign)
    const to = Math.min(time, current.lastReport + CONTROLLER_REPORT_TIMEOUT)
    if (current.from < to) this.controllerPresence.push({ callsign, frequencyKHz: current.frequencyKHz, from: current.from, to })
  }

  private memory(cs: string) {
    let m = this.holdMemory.get(cs)
    if (!m) {
      m = {}
      this.holdMemory.set(cs, m)
    }
    return m
  }

  /**
   * `$CQ<sender>:@94835:<TYPE>:<CALL>[:<value>]`: SC scratchpad (hold text, assignments), TA cleared level,
   * IT assume, DR free, HT transfer accepted (value = previous controller), FA final level.
   */
  private onClientQuery(text: string): void {
    this.endSync()
    const f = text.slice(3).split(':')
    if (f.length < 4 || !this.started) return
    switch (f[2]) {
      case 'TA':
        if (f.length >= 5) this.onClearedLevel(f[0], f[3], f[4])
        break
      case 'SC':
        if (f.length >= 5) {
          const pad = f.slice(4).join(':')
          this.onScratchpad(f[0], f[3], pad)
          this.onAssignmentPad(f[0], f[3], pad)
        }
        break
      case 'IT':
        this.onTracking('assume', f[0], f[3])
        break
      case 'DR':
        this.onTracking('drop', f[0], f[3])
        break
      case 'HT':
        if (f.length >= 5) this.onTracking('accept', f[0], f[3], f[4])
        break
      case 'FA':
        if (f.length >= 5) this.onFinalLevel(f[0], f[3], f[4])
        break
    }
  }

  /** `#PC<from>:<to>:CCP:<TYPE>:<CALL>[:<value>]`: TA cleared level, IH "I have", SC scratchpad assignments, FA final level. */
  private onControllerMessage(text: string): void {
    const f = text.slice(3).split(':')
    if (f.length < 5 || !this.started || f[2] !== 'CCP') {
      this.endSync()
      return
    }
    const key = `${f[0]}>${f[1]}:${f[4]}`
    // A sync is one burst; allow it to straddle a clock second.
    if (this.sync && (this.sync.key !== key || this.time - this.sync.time > 1)) this.endSync()
    switch (f[3]) {
      case 'TA':
        if (f.length >= 6) this.onClearedLevel(f[0], f[4], f[5])
        break
      case 'IH': {
        this.onTracking('tracked', f[0], f[4])
        const cs = normCallsign(f[4])
        const by = normController(f[0])
        if (cs && by && this.ownership.get(cs)?.owner === by) this.sync = { key, time: this.time, callsign: cs, by, direct: false }
        break
      }
      case 'SC':
        if (f.length >= 6) this.onAssignmentPad(f[0], f[4], f.slice(5).join(':'), this.sync ?? undefined)
        break
      case 'FA':
        if (f.length >= 6) this.onFinalLevel(f[0], f[4], f[5])
        break
    }
  }

  /**
   * Track ownership. Repeats that change nothing are dropped: "I have" is re-sent to every controller that
   * comes into range, and an accepted transfer arrives both as a broadcast `HT` and a directed `$HA`.
   */
  private onTracking(type: TrackingEventType, byRaw: string, callsign: string, peerRaw?: string): void {
    const cs = normCallsign(callsign)
    const by = normController(byRaw)
    if (!cs || !by) return
    this.trackingMessages++
    let st = this.ownership.get(cs)
    if (!st) {
      st = {}
      this.ownership.set(cs, st)
    }
    const peer = normController(peerRaw)
    const previous = st.owner
    switch (type) {
      case 'assume':
      case 'accept':
        // Assuming a track that is being offered cancels the transfer, so that is a change too.
        if (st.owner === by && st.offer === undefined) return
        st.owner = by
        st.offer = undefined
        break
      case 'tracked':
        if (st.owner === by) return
        st.owner = by
        st.offer = undefined
        break
      case 'drop':
        if (st.owner !== by) return
        st.owner = undefined
        st.offer = undefined
        break
      case 'handoff':
        if (!peer || (st.owner === by && st.offer === peer)) return
        st.owner = by
        st.offer = peer
        break
      default:
        return
    }
    // A direct has no cancel message (EuroScope drops it locally once the fix is passed). Our own state syncs show
    // when that happened (endSync); another controller's are not addressed to us, so there the direct is taken to
    // end when the track changes hands.
    if (type !== 'handoff' && type !== 'drop' && previous !== by && !this.recorderCallsigns.has(by)) {
      const a = this.assigned.get(cs)
      if (a) a.direct = undefined
    }
    const ev: TrackingEvent = { time: this.time, callsign: cs, type, by }
    if (peer && (type === 'handoff' || type === 'accept')) ev.peer = peer
    this.trackingEvents.push(ev)
  }

  /** The pilot disconnected: whatever was known about ownership and assignments ends with the connection. */
  private resetControl(cs: string): void {
    const hadOwnership = this.ownership.delete(cs)
    const hadAssigned = this.assigned.delete(cs)
    if (hadOwnership || hadAssigned) this.trackingEvents.push({ time: this.time, callsign: cs, type: 'reset', by: '' })
  }

  private assignedState(cs: string): AssignedState {
    let a = this.assigned.get(cs)
    if (!a) {
      a = {}
      this.assigned.set(cs, a)
    }
    return a
  }

  /**
   * EuroScope uses the scratchpad as transport for tactical data: `H270`, `S250`, `M80`, `R2000` or a fix name
   * (direct), usually followed at once by a message restoring the previous scratchpad text. Only the controller
   * tracking the aircraft can assign them, so the same text relayed by anyone else is ignored as stale.
   */
  private onAssignmentPad(byRaw: string, callsign: string, pad: string, sync?: SyncBlock): void {
    const text = pad.trim().toUpperCase()
    if (text.length < 2 || text.length > 6) return
    const m = ASSIGN_RE.exec(text)
    if (!m && (!FIX_RE.test(text) || NOT_A_FIX.has(text))) return
    const cs = normCallsign(callsign)
    const by = normController(byRaw)
    if (!cs || !by) return
    this.assignmentMessages++
    const owner = this.ownership.get(cs)?.owner
    if (owner !== undefined && owner !== by) return
    const a = this.assignedState(cs)
    const push = (ev: AssignmentEvent) => {
      if (sync) ev.sync = true
      this.assignments.push(ev)
    }
    if (!m) {
      if (sync) sync.direct = true
      if (a.direct === text) return
      a.direct = text
      a.heading = undefined
      push({ time: this.time, callsign: cs, kind: 'direct', value: null, fix: text, by })
      return
    }
    const kind = ASSIGN_KIND[m[1]] as 'heading' | 'speed' | 'mach' | 'rate'
    const n = Number(m[2])
    if (kind === 'heading' && n > 360) return
    const value = n === 0 ? undefined : n
    if (a[kind] === value) return
    a[kind] = value
    if (value !== undefined) {
      // A heading replaces a direct (and a direct replaces a heading, above); speed and Mach share one field.
      if (kind === 'heading') a.direct = undefined
      else if (kind === 'speed') a.mach = undefined
      else if (kind === 'mach') a.speed = undefined
    }
    push({ time: this.time, callsign: cs, kind, value: value ?? null, by })
  }

  /**
   * End of a state sync. The tracking controller replays everything in force, so a direct we still hold that was
   * not part of it has been dropped by EuroScope (the fix was passed, or the route was changed).
   */
  private endSync(): void {
    const s = this.sync
    if (!s) return
    this.sync = null
    if (s.direct) return
    const a = this.assigned.get(s.callsign)
    if (a?.direct === undefined || this.ownership.get(s.callsign)?.owner !== s.by) return
    a.direct = undefined
    this.assignments.push({ time: s.time, callsign: s.callsign, kind: 'direct', value: null, by: s.by, sync: true })
  }

  private onFinalLevel(byRaw: string, callsign: string, value: string): void {
    const cs = normCallsign(callsign)
    const by = normController(byRaw)
    const feet = /^\d{1,6}$/.test(value.trim()) ? Number(value) : NaN
    if (!cs || !by || !Number.isFinite(feet)) return
    this.assignmentMessages++
    const a = this.assignedState(cs)
    const level = feet > 0 ? feet : undefined
    if (a.finalLevel === level) return
    a.finalLevel = level
    this.assignments.push({ time: this.time, callsign: cs, kind: 'finalLevel', value: level ?? null, by })
  }

  private onScratchpad(by: string, callsign: string, pad: string): void {
    const cs = normCallsign(callsign)
    if (!cs) return
    const m = HOLD_RE.exec(pad.trim().toUpperCase())
    if (!m) return
    this.holdMessages++
    const mem = this.memory(cs)
    const kind = m[1]
    const value = m[2]
    const ev: HoldEvent = { time: this.time, callsign: cs, type: kind === 'HOLD' ? 'hold' : kind === 'XHOLD' ? 'cancel' : 'eat', by: by.trim() }
    if (ev.type === 'eat') {
      if (mem.eat === value) return
      mem.eat = value
      ev.eat = value
    } else if (ev.type === 'hold') {
      if (mem.hold === value) return
      mem.hold = value
      mem.cancel = undefined
      mem.eat = undefined
      ev.fix = value
    } else {
      if (mem.cancel === value) return
      mem.cancel = value
      mem.hold = undefined
      mem.eat = undefined
      ev.fix = value
    }
    this.holdEvents.push(ev)
  }

  private onClearedLevel(by: string, callsign: string, value: string): void {
    const cs = normCallsign(callsign)
    const raw = /^-?\d{1,6}$/.test(value.trim()) ? Number(value) : NaN
    if (!cs || !Number.isFinite(raw)) return
    this.clearedLevelMessages++
    const mem = this.memory(cs)
    if (mem.ta === raw) return
    mem.ta = raw
    const approach = raw >= 1 && raw <= MAX_APPROACH_CODE
    const ev: ClearedLevelEvent = { time: this.time, callsign: cs, altitude: raw > MAX_APPROACH_CODE ? raw : null, raw, by: by.trim() }
    if (approach) ev.approach = true
    this.clearedLevels.push(ev)
  }

  /**
   * Bind events to the connection (track) that was current at the event time: the track that had started and
   * not yet ended; else the next track of the callsign starting within HOLD_TRACK_BIND_SECONDS; else unbound.
   */
  private bindTracks(): void {
    const byCs = new Map<string, TrackBuilder[]>()
    for (const t of this.tracks) {
      const l = byCs.get(t.callsign)
      if (l) l.push(t)
      else byCs.set(t.callsign, [t])
    }
    const resolve = (cs: string, time: number): string | undefined => {
      const list = byCs.get(cs)
      if (!list) return undefined
      let open: TrackBuilder | undefined
      let next: TrackBuilder | undefined
      for (const t of list) {
        const start = t.firstTime
        if (start <= time) {
          if (t.endTime === undefined || time <= t.endTime) open = t
        } else if (!next || start < next.firstTime) next = t
      }
      if (open) return open.id
      if (next && next.firstTime - time <= HOLD_TRACK_BIND_SECONDS) return next.id
      return undefined
    }
    for (const e of this.holdEvents) {
      const id = resolve(e.callsign, e.time)
      if (id !== undefined) e.trackId = id
    }
    // Cleared levels are only useful with a track; drop the (many) ones for aircraft we never received positions for.
    let w = 0
    for (const e of this.clearedLevels) {
      const id = resolve(e.callsign, e.time)
      if (id === undefined) continue
      e.trackId = id
      this.clearedLevels[w++] = e
    }
    this.clearedLevels.length = w
  }

  private bad(reason: string): void {
    this.malformed++
    this.warn(`bad-${reason}`, `Malformed position report(s) skipped: ${reason}.`)
  }

  private onStandard(text: string): void {
    const mode = text.charCodeAt(1)
    if (text.charCodeAt(2) !== 58 || (mode !== 78 && mode !== 83 && mode !== 89)) {
      this.unsupported++ // @ with a mode other than N/S/Y
      return
    }
    const f = text.split(':')
    if (f.length < 10) return this.bad('too few fields in @ report')
    const cs = normCallsign(f[1])
    if (!cs) return this.bad('invalid callsign')
    const lat = num(f[4])
    const lon = num(f[5])
    const alt = num(f[6])
    const gs = num(f[7])
    const pbh = num(f[8])
    if (!(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180)) return this.bad('latitude/longitude out of range')
    if (!Number.isFinite(alt) || alt < -2000 || alt > 200000) return this.bad('altitude out of range')
    if (Number.isNaN(gs)) return this.bad('non-numeric ground speed')
    if (!Number.isInteger(pbh) || pbh < 0 || pbh > 4294967295) return this.bad('invalid pitch/bank/heading word')
    if (!this.started) {
      this.positionsBeforeHeader++
      this.malformed++
      return
    }
    let speed = gs
    if (!(gs >= 0 && gs <= MAX_PLAUSIBLE_SPEED_KT)) {
      // Glitched client value (e.g. 13001 kt at FL179). The position is still good: keep the report,
      // replace the speed by the derived/carried value and say so.
      speed = NaN
      this.sanitizedSpeeds++
    }
    // Pressure altitude = true altitude + delta. Implausible deltas are ignored (pressure altitude unknown).
    let delta = num(f[9])
    if (Math.abs(delta) > MAX_PRESSURE_DELTA_FT) {
      this.pressureDeltaRejected++
      delta = NaN
    } else if (!Number.isFinite(delta)) delta = NaN
    this.positionReports++
    this.track(cs).add(this.time, lat, lon, alt, delta, speed, decodeHeading(pbh), squawkToCode(f[2]), false)
  }

  private onFast(text: string): void {
    const f = text.slice(3).split(':')
    if (f.length < 6) return this.bad('too few fields in #ST report')
    const cs = normCallsign(f[0])
    if (!cs) return this.bad('invalid callsign')
    const lat = num(f[1])
    const lon = num(f[2])
    const alt = num(f[3])
    const pbh = num(f[5])
    if (!(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180)) return this.bad('latitude/longitude out of range')
    if (!Number.isFinite(alt) || alt < -2000 || alt > 200000) return this.bad('altitude out of range')
    if (!Number.isInteger(pbh) || pbh < 0 || pbh > 4294967295) return this.bad('invalid pitch/bank/heading word')
    if (!this.started) {
      this.positionsBeforeHeader++
      this.malformed++
      return
    }
    this.fastReports++
    this.track(cs).add(this.time, lat, lon, alt, NaN, NaN, decodeHeading(pbh), NO_SQUAWK, true)
  }

  private state(cs: string): CallsignState {
    let st = this.states.get(cs)
    if (!st) {
      st = { trackCount: 0, conn: null }
      this.states.set(cs, st)
    }
    return st
  }

  private openConnection(st: CallsignState, cid?: string): Connection {
    const c: Connection = { cid, closed: false, track: null, fps: [] }
    st.conn = c
    return c
  }

  /** Track for the callsign's current connection, creating connection/track as needed. */
  private track(cs: string): TrackBuilder {
    const st = this.state(cs)
    let c = st.conn
    if (!c || c.closed) c = this.openConnection(st)
    if (!c.track) {
      c.track = new TrackBuilder(`${cs}#${++st.trackCount}`, cs, c.fps, this.maxGap)
      this.tracks.push(c.track)
    }
    return c.track
  }

  private onAddPilot(text: string): void {
    const f = text.slice(3).split(':')
    const cs = normCallsign(f[0])
    if (!cs) return
    const cid = nz(f[2])
    const st = this.state(cs)
    const c = st.conn
    if (c && !c.closed) {
      if (cid !== undefined && c.cid === cid) return // duplicate announcement of the same connection
      if (c.cid === undefined) {
        // Connection opened implicitly by a $FP/$AM or a position that preceded this #AP: it is the same
        // connection, so adopt the CID and keep its plan revisions and track.
        c.cid = cid
        return
      }
      if (c.track) {
        // new connection announced while the old one was never disconnected: implicit disconnect
        c.track.endTime = this.time
        this.reconnects++
      }
      c.closed = true
      this.resetControl(cs)
    }
    this.openConnection(st, cid)
  }

  private onDeletePilot(text: string): void {
    const f = text.slice(3).split(':')
    const cs = normCallsign(f[0])
    if (!cs) return
    const st = this.states.get(cs)
    const c = st?.conn
    if (!st || !c || c.closed) return
    const cid = nz(f[1])
    if (c.cid !== undefined && cid !== undefined && c.cid !== cid) {
      this.mismatchedDisconnects++
      return
    }
    c.closed = true
    this.resetControl(cs)
    if (c.track) {
      c.track.endTime = this.time
      this.disconnects++
    }
  }

  private onFlightPlan(text: string, message: 'FP' | 'AM'): void {
    const f = text.slice(3).split(':')
    const cs = normCallsign(message === 'FP' ? f[0] : f[2])
    if (!cs || !this.started) return
    const plan = parseFlightPlanFields(f, message === 'FP' ? 2 : 3)
    if (!plan) {
      this.warn('fp-short', 'Some $FP/$AM flight plan messages had too few fields and were ignored.')
      return
    }
    const st = this.state(cs)
    let c = st.conn
    if (!c || c.closed) c = this.openConnection(st)
    const last = c.fps[c.fps.length - 1]
    if (last && samePlan(last, plan)) return
    c.fps.push({ ...plan, time: this.time, message })
    this.flightPlanRevisions++
  }
}

function makeId(): string {
  const c = (globalThis as { crypto?: { randomUUID?: () => string } }).crypto
  if (c?.randomUUID) return c.randomUUID()
  return `s-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`
}

function formatClock(t: number): string {
  const s = ((Math.floor(t) % SECONDS_PER_DAY) + SECONDS_PER_DAY) % SECONDS_PER_DAY
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(Math.floor(s / 3600))}:${p(Math.floor((s % 3600) / 60))}:${p(s % 60)}`
}

// ---------------------------------------------------------------------------------------------
// drivers
// ---------------------------------------------------------------------------------------------

/** Parse a whole log held in a string (tests / small inputs). */
export function parseRecordingText(text: string, options: ParseOptions = {}): ParseResult {
  const p = new RecordingParser(options)
  for (const line of text.split('\n')) p.pushLine(line)
  return p.finish()
}

export function abortError(): Error {
  return new DOMException('The import was aborted.', 'AbortError')
}

/** Stream raw chunks through the parser with progress and abort support. */
export async function parseByteChunks(
  chunks: AsyncIterable<Uint8Array> | Iterable<Uint8Array>,
  options: ParseStreamOptions = {},
): Promise<ParseResult> {
  const { totalBytes, onProgress, signal } = options
  if (signal?.aborted) throw abortError()
  const parser = new RecordingParser(options)
  let read = 0
  let lastReported = -1
  onProgress?.(0)
  for await (const chunk of chunks) {
    if (signal?.aborted) throw abortError()
    parser.pushChunk(chunk)
    read += chunk.length
    if (onProgress && totalBytes && totalBytes > 0) {
      const p = Math.min(0.999, read / totalBytes)
      if (p - lastReported >= 0.005) {
        lastReported = p
        onProgress(p)
      }
    }
  }
  if (signal?.aborted) throw abortError()
  const result = parser.finish()
  onProgress?.(1)
  return result
}

/** Adapter: ReadableStream (not async-iterable in every browser) -> async generator of chunks. */
export async function* readableStreamChunks(stream: ReadableStream<Uint8Array>): AsyncGenerator<Uint8Array> {
  const reader = stream.getReader()
  let done = false
  try {
    for (;;) {
      const r = await reader.read()
      if (r.done) {
        done = true
        return
      }
      yield r.value
    }
  } finally {
    if (!done) {
      try {
        await reader.cancel()
      } catch {
        /* ignore */
      }
    }
    try {
      reader.releaseLock()
    } catch {
      /* ignore */
    }
  }
}

/** Read a Blob/File as chunks without ever holding the whole file: stream() if present, else sliced reads. */
export async function* blobChunks(blob: Blob, sliceSize = 4 * 1024 * 1024): AsyncGenerator<Uint8Array> {
  if (typeof blob.stream === 'function') {
    yield* readableStreamChunks(blob.stream() as ReadableStream<Uint8Array>)
    return
  }
  for (let off = 0; off < blob.size; off += sliceSize) {
    const part = blob.slice(off, Math.min(blob.size, off + sliceSize))
    yield new Uint8Array(await readBlob(part))
  }
}

function readBlob(part: Blob): Promise<ArrayBuffer> {
  if (typeof part.arrayBuffer === 'function') return part.arrayBuffer()
  return new Promise((resolve, reject) => {
    const r = new FileReader()
    r.onload = () => resolve(r.result as ArrayBuffer)
    r.onerror = () => reject(r.error ?? new Error('Failed to read file'))
    r.readAsArrayBuffer(part)
  })
}
