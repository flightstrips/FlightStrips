/** Pure helpers behind the aircraft card: identifiers, times, great-circle progress and ETA. */
import type { FlightPlan, TrackPoint } from "@/lib/core-types"

const DAY = 86400
const NM_RADIUS = 3440.065
const RAD = Math.PI / 180

// ---- identifiers ---------------------------------------------------------------------------------------------

/** "DLH5AC" -> "DLH"; undefined when the callsign has no 3-letter airline prefix followed by a digit. */
export function airlinePrefix(callsign: string): string | undefined {
  const m = /^([A-Z]{3})\d/.exec(callsign.trim().toUpperCase())
  return m?.[1]
}

/** IATA-style flight id: IATA prefix + the callsign remainder, "DLH5AC" -> "LH5AC". Undefined without an IATA code. */
export function flightId(callsign: string, iata: string | undefined): string | undefined {
  const prefix = airlinePrefix(callsign)
  if (!prefix || !iata) return undefined
  return iata.toUpperCase() + callsign.trim().toUpperCase().slice(prefix.length)
}

const SINGLE_LETTER = new Set(["D", "F", "G", "I"])
const TWO_LETTER = new Set([
  "CS", "EC", "EI", "ES", "HA", "HB", "LN", "LY", "LZ", "OE", "OH", "OK", "OM", "OY", "PH", "SE", "SP", "SX", "TC", "YL", "YR",
  "OO", "LX", "TF", "UR", "VH", "VT", "ZS",
])

/** Registrations to try in order: as given, then hyphenated for the common prefixes (DAIZD -> D-AIZD). */
export function registrationCandidates(registration: string): string[] {
  const reg = registration.trim().toUpperCase().replace(/[^A-Z0-9-]/g, "")
  if (!reg) return []
  const compact = reg.replaceAll("-", "")
  const out = new Set([reg])
  if (compact.length === 5 && SINGLE_LETTER.has(compact[0])) out.add(`${compact[0]}-${compact.slice(1)}`)
  if (compact.length === 5 && TWO_LETTER.has(compact.slice(0, 2))) out.add(`${compact.slice(0, 2)}-${compact.slice(2)}`)
  return [...out]
}

/** Aircraft registration: `REG/` in the flight plan remarks, else the callsign when it is itself a registration. */
export function registrationOf(plan: FlightPlan | undefined, callsign: string): string | undefined {
  const m = /\bREG\/([A-Z0-9-]{3,8})/i.exec(plan?.remarks ?? "")
  if (m) return m[1].toUpperCase()
  const cs = callsign.trim().toUpperCase()
  if (/^[A-Z]{1,2}-[A-Z0-9]{2,5}$/.test(cs) || /^[A-Z]{5}$/.test(cs) || /^N\d{1,5}[A-Z]{0,2}$/.test(cs)) return cs
  return undefined
}

// ---- times (log clock, UTC) ----------------------------------------------------------------------------------

/** Seconds on the log clock -> "HH:MM" (wraps at 24 h). */
export function formatHm(seconds: number): string {
  if (!Number.isFinite(seconds)) return "—"
  const s = ((Math.floor(seconds) % DAY) + DAY) % DAY
  return `${String(Math.floor(s / 3600)).padStart(2, "0")}:${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}`
}

/** A span in seconds -> "hh:mm" (minutes truncated, never negative). */
export function formatSpan(seconds: number): string {
  if (!Number.isFinite(seconds)) return "—"
  const m = Math.floor(Math.max(0, seconds) / 60)
  return `${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}`
}

/** "1740" / "174000" / "17:40" -> seconds after midnight; undefined if not a time. */
export function parseHhmm(value: string | undefined): number | undefined {
  const m = /^(\d{2}):?(\d{2})(?::?(\d{2}))?$/.exec((value ?? "").trim())
  if (!m) return undefined
  const [h, mi, s] = [Number(m[1]), Number(m[2]), Number(m[3] ?? 0)]
  if (h > 23 || mi > 59 || s > 59) return undefined
  return h * 3600 + mi * 60 + s
}

/** Picks the day (the log clock is unwrapped past midnight) that puts a time-of-day nearest to `reference`. */
export function nearestDay(secondsOfDay: number, reference: number): number {
  return secondsOfDay + DAY * Math.round((reference - secondsOfDay) / DAY)
}

// ---- distance and progress -----------------------------------------------------------------------------------

export function greatCircleNm(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const dLat = (lat2 - lat1) * RAD
  const dLon = (lon2 - lon1) * RAD
  const a = Math.sin(dLat / 2) ** 2 + Math.cos(lat1 * RAD) * Math.cos(lat2 * RAD) * Math.sin(dLon / 2) ** 2
  return 2 * NM_RADIUS * Math.asin(Math.min(1, Math.sqrt(a)))
}

export interface LatLon {
  lat: number
  lon: number
}

export interface ProgressInput {
  dep?: LatLon
  arr?: LatLon
  /** Current position; undefined when the aircraft has no report at this time. */
  pos?: LatLon
  groundSpeed?: number
  now: number
  takeoff?: number
  landing?: number
  /** Filed departure (log seconds) and filed enroute time (seconds). */
  filedDeparture?: number
  filedEnroute?: number
}

export type FlightPhase = "ground" | "airborne" | "landed"

export interface Progress {
  phase: FlightPhase
  flownNm?: number
  remainingNm?: number
  /** 0..1 along DEP -> ARR, undefined without both airports and a position. */
  fraction?: number
  /** Actual departure; only once it has happened at `now`. */
  actualDeparture?: number
  /** Actual arrival; only once it has happened at `now`. */
  actualArrival?: number
  estimatedArrival?: number
  filedArrival?: number
  /** Seconds since actual departure. */
  sinceTakeoff?: number
  /** Seconds since actual arrival. */
  sinceLanding?: number
  /** Seconds until the estimated arrival. */
  untilArrival?: number
}

export const MIN_ETA_SPEED = 50

export function computeProgress(i: ProgressInput): Progress {
  const landed = i.landing !== undefined && i.landing <= i.now
  const departed = i.takeoff !== undefined && i.takeoff <= i.now
  const gs = i.groundSpeed
  const airborne = !landed && (i.takeoff !== undefined ? departed : gs !== undefined && gs > MIN_ETA_SPEED)
  const phase: FlightPhase = landed ? "landed" : airborne ? "airborne" : "ground"

  const flownNm = i.dep && i.pos ? greatCircleNm(i.dep.lat, i.dep.lon, i.pos.lat, i.pos.lon) : undefined
  const remainingNm = i.arr && i.pos ? greatCircleNm(i.pos.lat, i.pos.lon, i.arr.lat, i.arr.lon) : undefined
  let fraction: number | undefined
  if (flownNm !== undefined && remainingNm !== undefined) {
    const total = flownNm + remainingNm
    fraction = total > 0 ? Math.min(1, Math.max(0, flownNm / total)) : 0
  }

  const out: Progress = { phase, flownNm, remainingNm, fraction }
  if (departed) {
    out.actualDeparture = i.takeoff
    out.sinceTakeoff = i.now - i.takeoff!
  }
  if (landed) {
    out.actualArrival = i.landing
    out.sinceLanding = i.now - i.landing!
  }
  if (i.filedDeparture !== undefined && i.filedEnroute !== undefined) out.filedArrival = i.filedDeparture + i.filedEnroute
  if (phase === "airborne" && remainingNm !== undefined && gs !== undefined && gs > MIN_ETA_SPEED) {
    out.untilArrival = (remainingNm / gs) * 3600
    out.estimatedArrival = i.now + out.untilArrival
  }
  return out
}

// ---- movement detection without a sector ----------------------------------------------------------------------

export interface TrackMovementTimes {
  takeoff?: number
  landing?: number
}

const SLOW = 40
const ROLL = 60

/**
 * Takeoff and landing from the track alone. Takeoff: the track starts on the ground (slow), then passes 60 kt and
 * climbs 500 ft within 3 minutes. Landing: the track ends slow after having flown (above 100 kt); the landing is the
 * first report of the final slow run below 60 kt.
 */
export function detectTrackMovements(points: readonly TrackPoint[]): TrackMovementTimes {
  const out: TrackMovementTimes = {}
  const n = points.length
  if (n < 2) return out
  if (points[0].speed < SLOW) {
    let ground = points[0].altitude
    for (let i = 0; i < n && points[i].speed < SLOW; i++) ground = Math.min(ground, points[i].altitude)
    for (let i = 1; i < n; i++) {
      if (points[i].speed <= ROLL) continue
      for (let j = i; j < n && points[j].time - points[i].time <= 180; j++) {
        if (points[j].altitude >= ground + 500) {
          out.takeoff = points[i].time
          break
        }
      }
      break
    }
  }
  const last = points[n - 1]
  if (last.speed < SLOW) {
    let k = n - 1
    while (k > 0 && points[k - 1].speed < ROLL) k--
    const flew = points.slice(0, k).some((p) => p.speed > 100 && p.altitude > last.altitude + 500)
    if (flew && k > 0) out.landing = points[k].time
  }
  return out
}
