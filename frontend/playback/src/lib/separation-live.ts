/**
 * Live separation: evaluates the aircraft of each traffic snapshot (automatic pairs + the manual selection).
 * Pure functions plus a tiny store that the map and the React hooks subscribe to; it runs at the traffic
 * controller's cadence (never per animation frame).
 */
import type { AircraftState, AircraftTrack } from "@/lib/core-types"
import type { VisibilityFn } from "@/lib/traffic-view"
import { candidatePairs } from "@/separation/scan"
import type { AirspaceFilter } from "@/separation/airspace"
import { DEFAULT_MARGINS, cpa as computeCpa, evaluateCore, isFormationLike, parseRvsm, parseWake } from "@/separation/rules"
import type { FinalResolver } from "@/separation/finals"
import { verticalRateAt } from "@/separation/states"
import type { SepAircraft, SepCpa, SepPairResult, SepStatus, SepWarningMargins, WakeCategory } from "@/separation/types"

/** Largest horizontal minimum that can apply (J -> L wake). */
const MAX_REQUIRED_NM = 8
/** CPA look-ahead for the manual window, seconds. */
export const CPA_LOOKAHEAD_S = 300

export interface LiveContext {
  /** Current log time (the traffic snapshot's time). */
  time: () => number
  tracks: ReadonlyMap<string, AircraftTrack>
  isAirborne: (track: AircraftTrack, time: number) => boolean
  /** Aerodrome traffic (automatic mode only); `wasExcluded` applies the filter's hysteresis. A pair is ignored only when both are. */
  excluded: (a: SepAircraft, wasExcluded?: boolean) => boolean
  /** Automatic mode on. */
  auto: boolean
  inAirspace?: AirspaceFilter
  /** Reduced-final lookup (undefined = rule off / no sector); sets `SepAircraft.final` for automatic and manual pairs. */
  final?: FinalResolver
  margins: SepWarningMargins
  /** Traffic filter: hidden aircraft are not evaluated automatically. */
  visibility: VisibilityFn | null
  selectedId: string | null
  /** Manual separation selection (ordered). */
  manualIds: readonly string[]
}

export interface LivePair {
  key: string
  a: string
  b: string
  callsignA: string
  callsignB: string
  result: SepPairResult
  /** Midpoint of the two aircraft (label position). */
  lat: number
  lon: number
  /** [lon, lat] of each end. */
  from: [number, number]
  to: [number, number]
  source: "auto" | "manual"
  /** Looks like a formation (engine `isFormationLike`); drawn amber with a FORM label, not counted as an infringement. */
  formation?: boolean
}



export interface ManualPair {
  key: string
  a: string
  b: string
  callsignA: string
  callsignB: string
  /** null while either aircraft is not airborne (no minima apply). */
  result: SepPairResult | null
  cpa?: SepCpa
}

export interface LiveSeparation {
  time: number
  /** Automatic pairs currently infringing / close. */
  infringements: number
  close: number
  /** Everything drawn on the map: automatic infringing + close pairs, and every manual pair. */
  pairs: LivePair[]
  /** Aircraft in a drawn pair that infringes. */
  infringingIds: ReadonlySet<string>
  /** Manual selection members that exist in the current traffic. */
  members: { id: string; callsign: string }[]
  manual: ManualPair[]
  /** Aerodrome traffic of this evaluation (hysteresis input for the next one). */
  excludedIds?: ReadonlySet<string>
}

export const EMPTY_LIVE: LiveSeparation = {
  time: 0,
  infringements: 0,
  close: 0,
  pairs: [],
  infringingIds: new Set(),
  members: [],
  manual: [],
}

const planCache = new Map<string, { wake?: WakeCategory; rvsm?: boolean }>()
function planInfo(raw: string | undefined): { wake?: WakeCategory; rvsm?: boolean } {
  if (!raw) return {}
  let v = planCache.get(raw)
  if (!v) {
    if (planCache.size > 2000) planCache.clear()
    v = { wake: parseWake(raw), rvsm: parseRvsm(raw) }
    planCache.set(raw, v)
  }
  return v
}

export function toSepAircraft(s: AircraftState, airborne: boolean, finalOf?: FinalResolver): SepAircraft {
  const info = planInfo(s.flightPlan?.aircraftRaw)
  const a: SepAircraft = {
    trackId: s.trackId,
    callsign: s.callsign,
    lat: s.lat,
    lon: s.lon,
    altitude: s.altitude,
    speed: s.speed,
    heading: s.heading,
    airborne,
  }
  if (s.pressureAltitude !== undefined) a.pressureAltitude = s.pressureAltitude
  if (info.wake) a.wake = info.wake
  if (info.rvsm !== undefined) a.rvsm = info.rvsm
  if (airborne && finalOf) {
    const f = finalOf(a)
    if (f) a.final = f
  }
  return a
}

const pairKey = (a: string, b: string) => (a < b ? `${a}|${b}` : `${b}|${a}`)

function makePair(a: SepAircraft, b: SepAircraft, result: SepPairResult, source: LivePair["source"]): LivePair {
  return {
    key: pairKey(a.trackId, b.trackId),
    a: a.trackId,
    b: b.trackId,
    callsignA: a.callsign,
    callsignB: b.callsign,
    result,
    lat: (a.lat + b.lat) / 2,
    lon: (a.lon + b.lon) / 2,
    from: [a.lon, a.lat],
    to: [b.lon, b.lat],
    source,
    ...(isFormationLike(a, b) ? { formation: true } : {}),
  }
}

export function computeLiveSeparation(states: readonly AircraftState[], ctx: LiveContext, prevExcluded?: ReadonlySet<string>): LiveSeparation {
  const time = ctx.time()
  const pairs: LivePair[] = []
  const infringing = new Set<string>()
  let infringements = 0
  let close = 0
  const excludedIds = new Set<string>()

  const byId = new Map<string, AircraftState>()
  for (const s of states) if (Number.isFinite(s.lat) && Number.isFinite(s.lon)) byId.set(s.trackId, s)
  const airborneOf = (s: AircraftState) => {
    const t = ctx.tracks.get(s.trackId)
    return t ? ctx.isAirborne(t, time) : false
  }

  // --- manual selection (every pair, whatever the traffic filter / aerodrome setting) ------------------------
  const memberIds = ctx.manualIds.filter((id) => byId.has(id))
  const members = memberIds.map((id) => ({ id, callsign: byId.get(id)!.callsign }))
  const manual: ManualPair[] = []
  const manualKeys = new Set<string>()
  if (memberIds.length >= 2) {
    const sep = memberIds.map((id) => {
      const s = byId.get(id)!
      const a = toSepAircraft(s, airborneOf(s), ctx.final)
      const track = ctx.tracks.get(id)
      if (a.airborne && track) {
        const vr = verticalRateAt(track, time, s.pressureAltitude ?? s.altitude, s.pressureAltitude !== undefined, 20)
        if (vr !== undefined) a.verticalRate = vr
      }
      return a
    })
    for (let i = 0; i < sep.length; i++) {
      for (let j = i + 1; j < sep.length; j++) {
        const a = sep[i]
        const b = sep[j]
        const key = pairKey(a.trackId, b.trackId)
        manualKeys.add(key)
        const mp: ManualPair = { key, a: a.trackId, b: b.trackId, callsignA: a.callsign, callsignB: b.callsign, result: null }
        if (a.airborne && b.airborne) {
          const result = evaluateCore(a, b, ctx.margins)
          mp.result = result
          mp.cpa = computeCpa(a, b, CPA_LOOKAHEAD_S)
          const mpair = makePair(a, b, result, "manual")
          pairs.push(mpair)
          if (result.status === "infringement" && !mpair.formation) {
            infringing.add(a.trackId)
            infringing.add(b.trackId)
          }
        }
        manual.push(mp)
      }
    }
  }

  // --- automatic -----------------------------------------------------------------------------------------
  if (ctx.auto) {
    const list: SepAircraft[] = []
    for (const s of byId.values()) {
      if (ctx.visibility && s.trackId !== ctx.selectedId && ctx.visibility(s.trackId) === "hide") continue
      if (!airborneOf(s)) continue
      const a = toSepAircraft(s, true, ctx.final)
      if (ctx.excluded(a, prevExcluded?.has(a.trackId))) {
        a.aerodromeTraffic = true
        excludedIds.add(a.trackId)
      }
      list.push(a)
    }
    const scope = ctx.inAirspace
    const outside = scope && new Set(list.filter((a) => !scope(a, time)).map((a) => a.trackId))
    const cand = candidatePairs(list, MAX_REQUIRED_NM + Math.max(0, ctx.margins.horizontalNm))
    for (const [i, j] of cand) {
      const a = list[i]
      const b = list[j]
      if (outside && outside.has(a.trackId) && outside.has(b.trackId)) continue
      if (a.callsign === b.callsign) continue
      if (a.aerodromeTraffic && b.aerodromeTraffic) continue
      const result = evaluateCore(a, b, ctx.margins)
      if (result.status === "ok") continue
      const pair = makePair(a, b, result, "auto")
      if (result.status === "infringement" && !pair.formation) {
        infringements++
        infringing.add(a.trackId)
        infringing.add(b.trackId)
      } else close++
      if (!manualKeys.has(pair.key)) pairs.push(pair)
    }
  }

  return { time, infringements, close, pairs, infringingIds: infringing, members, manual, excludedIds }
}

export const DEFAULT_LIVE_MARGINS = DEFAULT_MARGINS

// --- store ---------------------------------------------------------------------------------------------------

/** Holds the latest live result; recomputed on every traffic snapshot and whenever the context changes. */
export class SeparationLiveStore {
  data: LiveSeparation = EMPTY_LIVE
  private ctx: LiveContext | null = null
  private states: readonly AircraftState[] = []
  /** The traffic snapshot `data` was computed from. */
  get lastStates(): readonly AircraftState[] {
    return this.states
  }
  private listeners = new Set<(d: LiveSeparation) => void>()

  subscribe = (fn: (d: LiveSeparation) => void): (() => void) => {
    this.listeners.add(fn)
    return () => {
      this.listeners.delete(fn)
    }
  }

  getSnapshot = () => this.data

  /** New context (settings, selection, filter, session changed): recompute against the last traffic snapshot. */
  configure(ctx: LiveContext | null, states?: readonly AircraftState[]) {
    this.ctx = ctx
    if (states) this.states = states
    this.recompute()
  }

  /** New traffic snapshot (called by the traffic controller's listener). */
  update(states: readonly AircraftState[]) {
    this.states = states
    this.recompute()
  }

  private recompute() {
    if (!this.ctx) {
      if (this.data === EMPTY_LIVE) return
      this.data = EMPTY_LIVE
    } else {
      try {
        // Hysteresis input: only while time moves forward (a seek back starts fresh).
        const prev = this.data.excludedIds && this.data.time <= this.ctx.time() ? this.data.excludedIds : undefined
        this.data = computeLiveSeparation(this.states, this.ctx, prev)
      } catch (err) {
        console.error("Separation check failed", err)
        this.data = EMPTY_LIVE
      }
    }
    this.listeners.forEach((fn) => fn(this.data))
  }
}

export const STATUS_LABEL: Record<SepStatus, string> = { ok: "OK", close: "Close", infringement: "Infringement" }
