/**
 * Airport throughput from detected runway movements (touchdowns and lift-offs, `sector/runways.ts`).
 *
 * A movement is credited from the recorded track ownership to every radar position (not tower, ground, delivery, apron
 * or ATIS) linked to the airport that tracked it before touchdown or after lift-off: the airport's own positions (their
 * callsign starts with the airport code) and the centre positions of the airport's FIR. An arrival through a split TMA
 * therefore counts for its centre sector, its approach sector and the final director; other airports' approach
 * positions and the centres of other FIRs on the way are left out. Pure and deterministic.
 */
import type { DetectedMovements } from "../sector/runways"
import type { Session } from "../core/types"

export type MovementKind = "arrival" | "departure"
export type MovementSplit = "none" | "position" | "runway"

export interface AirportMovement {
  trackId: string
  callsign: string
  airport: string
  runway: string
  kind: MovementKind
  /** Touchdown or lift-off, log clock seconds. */
  time: number
  /** Credited positions in the order they worked the movement; empty when the recording does not say. */
  positions: string[]
}

/** Where positions and airports belong. Without it, a centre belongs to an airport's FIR when it shares its ICAO country prefix. */
export interface MovementRegion {
  firOf(callsign: string): string | undefined
  airportFir(airport: string): string | undefined
}

const prefixOf = (callsign: string) => callsign.split("_")[0]

/** An approach or departure (TMA) sector of the airport itself, such as EKCH_W_APP for EKCH. */
export const isApproachSector = (callsign: string, airport: string) => prefixOf(callsign) === airport && /_(?:APP|DEP)$/.test(callsign)

/** The airport's own positions and the centre (CTR, FSS) positions of its FIR. */
function linkedToAirport(callsign: string, airport: string, region: MovementRegion | undefined): boolean {
  const prefix = prefixOf(callsign)
  if (prefix === airport) return true
  if (!/_(?:CTR|FSS)$/.test(callsign)) return false
  const fir = region?.airportFir(airport)
  if (fir) return region!.firOf(callsign) === fir
  return /^[A-Z]{4}$/.test(prefix) && prefix.slice(0, 2) === airport.slice(0, 2)
}

export interface MovementSeries {
  key: string
  label: string
  /** Ascending. */
  times: number[]
}

export const UNATTRIBUTED = "Unattributed"
/** Half-width of the rate window and the normal distribution's standard deviation, seconds. */
export const RATE_HALF_WINDOW_SECONDS = 20 * 60
export const RATE_SIGMA_SECONDS = 10 * 60

export const isAerodromePosition = (callsign: string) => /_(TWR|GND|DEL|RMP|APN|ATIS)$/i.test(callsign)

type OwnerChange = { time: number; owner: string | undefined }

function ownerHistory(events: Session["trackingEvents"]): Map<string, OwnerChange[]> {
  const byCallsign = new Map<string, OwnerChange[]>()
  for (const event of [...(events ?? [])].sort((a, b) => a.time - b.time)) {
    let owner: string | undefined
    if (event.type === "assume" || event.type === "tracked" || event.type === "accept") owner = event.by
    else if (event.type === "drop" || event.type === "reset") owner = undefined
    else continue
    const list = byCallsign.get(event.callsign) ?? []
    list.push({ time: event.time, owner })
    byCallsign.set(event.callsign, list)
  }
  return byCallsign
}

/** Owner in force at a time (changes ascending). */
function ownerAt(changes: readonly OwnerChange[], time: number): string | undefined {
  let owner: string | undefined
  for (const change of changes) {
    if (change.time > time) break
    owner = change.owner
  }
  return owner
}

export function airportMovements(session: Pick<Session, "tracks" | "trackingEvents">, detected: DetectedMovements, region?: MovementRegion): AirportMovement[] {
  const history = ownerHistory(session.trackingEvents)
  const tracks = new Map(session.tracks.map(track => [track.id, track]))
  const byTrack = new Map<string, number[]>()
  for (const movement of detected.movements) byTrack.set(movement.trackId, [...(byTrack.get(movement.trackId) ?? []), movement.time])
  for (const times of byTrack.values()) times.sort((a, b) => a - b)
  const out: AirportMovement[] = []
  for (const movement of detected.movements) {
    const track = tracks.get(movement.trackId)
    if (!track) continue
    const changes = history.get(track.callsign) ?? []
    const first = track.points[0]?.time ?? movement.time
    const last = track.endTime ?? track.points.at(-1)?.time ?? movement.time
    // Ownership between this movement and the track's previous (arrival) or next (departure) one.
    const times = byTrack.get(track.id) ?? []
    const from = movement.departure ? movement.time : Math.max(first - 3600, ...times.filter(time => time < movement.time))
    const to = movement.departure ? Math.min(last, ...times.filter(time => time > movement.time)) : movement.time
    const owners = changes.filter(change => change.time >= from && change.time <= to && (!movement.departure || change.time > movement.time))
      .map(change => change.owner)
    // The owner already holding the track at lift-off, or since the previous movement (circuits), tracked it too.
    const previous = times.filter(time => time < movement.time)
    const since = movement.departure ? movement.time : previous.length ? Math.max(...previous) : undefined
    if (since !== undefined) owners.unshift(ownerAt(changes, since))
    const radar = owners.filter((owner): owner is string => !!owner && !isAerodromePosition(owner))
    const positions = [...new Set(radar.filter(owner => linkedToAirport(owner, movement.airport, region)))]
    out.push({
      trackId: track.id,
      callsign: track.callsign,
      airport: movement.airport,
      runway: movement.runway,
      kind: movement.departure ? "departure" : "arrival",
      time: movement.time,
      positions,
    })
  }
  return out.sort((a, b) => a.time - b.time)
}

/** Airports with movements, busiest first. */
export function movementAirports(movements: readonly AirportMovement[]): { airport: string; arrivals: number; departures: number }[] {
  const counts = new Map<string, { airport: string; arrivals: number; departures: number }>()
  for (const movement of movements) {
    const entry = counts.get(movement.airport) ?? { airport: movement.airport, arrivals: 0, departures: 0 }
    if (movement.kind === "arrival") entry.arrivals++
    else entry.departures++
    counts.set(movement.airport, entry)
  }
  return [...counts.values()].sort((a, b) => b.arrivals + b.departures - (a.arrivals + a.departures) || a.airport.localeCompare(b.airport))
}

/** The airport's movements of the chosen kinds, grouped as asked. Largest group first, unattributed last. */
export function splitMovements(
  movements: readonly AirportMovement[],
  airport: string,
  kinds: readonly MovementKind[],
  split: MovementSplit,
): { total: number[]; series: MovementSeries[] } {
  const chosen = movements.filter(movement => movement.airport === airport && kinds.includes(movement.kind))
  const total = chosen.map(movement => movement.time)
  if (split === "none") return { total, series: [] }
  const groups = new Map<string, number[]>()
  for (const movement of chosen) {
    const keys = split === "runway" ? [movement.runway] : movement.positions.length ? movement.positions : [UNATTRIBUTED]
    for (const key of keys) {
      const list = groups.get(key) ?? []
      list.push(movement.time)
      groups.set(key, list)
    }
  }
  const series = [...groups].map(([key, times]) => ({ key, label: key, times }))
  series.sort((a, b) => Number(a.key === UNATTRIBUTED) - Number(b.key === UNATTRIBUTED) || b.times.length - a.times.length || a.key.localeCompare(b.key))
  return { total, series }
}

/** Number of times <= t in an ascending list. */
export function countAtOrBefore(times: readonly number[], t: number): number {
  let lo = 0
  let hi = times.length
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    if (times[mid] <= t) lo = mid + 1
    else hi = mid
  }
  return lo
}

export const countInRange = (times: readonly number[], from: number, to: number) => countAtOrBefore(times, to) - countAtOrBefore(times, from)

/** erf, Abramowitz and Stegun 7.1.26 (|error| < 1.5e-7). */
function erf(x: number): number {
  const t = 1 / (1 + 0.3275911 * Math.abs(x))
  const y = 1 - ((((1.061405429 * t - 1.453152027) * t + 1.421413741) * t - 0.284496736) * t + 0.254829592) * t * Math.exp(-x * x)
  return x >= 0 ? y : -y
}

/** Area of the truncated normal kernel, seconds: weights are divided by it so one movement adds up to one. */
const KERNEL_AREA = RATE_SIGMA_SECONDS * Math.sqrt(2 * Math.PI) * erf(RATE_HALF_WINDOW_SECONDS / (RATE_SIGMA_SECONDS * Math.SQRT2))

/** Movements per hour at `t`: each movement within ±20 min weighted by a normal distribution (σ 10 min). */
export function rateAt(times: readonly number[], t: number): number {
  let sum = 0
  for (let i = countAtOrBefore(times, t - RATE_HALF_WINDOW_SECONDS - 1e-9); i < times.length; i++) {
    const d = times[i] - t
    if (d > RATE_HALF_WINDOW_SECONDS) break
    if (d < -RATE_HALF_WINDOW_SECONDS) continue
    sum += Math.exp(-(d * d) / (2 * RATE_SIGMA_SECONDS * RATE_SIGMA_SECONDS))
  }
  return (sum / KERNEL_AREA) * 3600
}

/** `rateAt` sampled every `step` seconds from `start` through `end`. */
export function rateCurve(times: readonly number[], start: number, end: number, step = 60): number[] {
  const out: number[] = []
  for (let t = start; t <= end + 1e-9; t += step) out.push(rateAt(times, t))
  return out
}
