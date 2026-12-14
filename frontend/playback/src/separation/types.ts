/**
 * Separation tool contract (airborne surveillance separation, ICAO-based ruleset agreed with the user).
 *
 * Vertical minimum: 1000 ft; 2000 ft above FL410; 2000 ft in RVSM airspace (FL290–FL410) when either aircraft is not
 * RVSM approved (flight plan equipment lacks "W").
 * Horizontal minimum: 5 NM above FL195, 3 NM at or below FL195, or the ICAO wake turbulence radar minimum when it
 * applies and is greater (follower behind leader, same level or < 1000 ft below the leader).
 *   ICAO WTC minima (leader → follower): J→H 6, J→M 7, J→L 8; H→H 4, H→M 5, H→L 6; M→L 5 NM.
 * Reduced minimum on final (default 2.5 NM) replaces the 3/5 NM base when BOTH aircraft are established on final for the
 * same runway end (see finals.ts); the wake minimum still prevails when greater.
 * Loss of separation = horizontal < required horizontal AND vertical < required vertical.
 *
 * Vertical comparisons and band selection use the levels rounded to the nearest 100 ft (Mode C resolution).
 * Levels use PRESSURE altitude (`pressureAltitude`, feet, standard 1013.25 hPa) for both aircraft; when either aircraft
 * has none, true altitude is used and the pair is marked `assumed`.
 * Airborne: a detected takeoff, or ground speed > 50 kt and > 300 ft above the airport/ground.
 */

import type { FinalRef } from './finals.ts'

export type WakeCategory = 'L' | 'M' | 'H' | 'J'

/** Per-aircraft inputs for one instant (built by the UI/engine from AircraftState + flight plan). */
export interface SepAircraft {
  trackId: string
  callsign: string
  lat: number
  lon: number
  /** True altitude, feet. */
  altitude: number
  /** Pressure altitude, feet; undefined when unknown. */
  pressureAltitude?: number
  /** Ground speed, kt. */
  speed: number
  /** Track/heading, degrees true. */
  heading: number
  /** Vertical rate, ft/min (positive = climbing), if known. */
  verticalRate?: number
  /** From flight plan aircraft field ("B738/M-…" → M); undefined when unknown (treated as M, marked assumed). */
  wake?: WakeCategory
  /** From flight plan equipment ("W" present); undefined when unknown (treated as non-RVSM, marked assumed). */
  rvsm?: boolean
  airborne: boolean
  /** Set by the aerodrome exclusion: aerodrome traffic (low and close to its own aerodrome). A pair is ignored only when BOTH are. */
  aerodromeTraffic?: boolean
  /** Set by the states builder / live store: the runway end the aircraft is established on final for (reduced separation). */
  final?: FinalRef
}

export type SepRule =
  | 'vertical-1000'
  | 'vertical-2000-above-fl410'
  | 'vertical-2000-non-rvsm'
  | 'horizontal-5nm'
  | 'horizontal-3nm'
  | 'wake'
  | 'final-reduced'

export type SepStatus = 'ok' | 'close' | 'infringement'

export interface SepPairResult {
  a: string
  b: string
  /** Horizontal distance, NM. */
  distanceNm: number
  /** Absolute vertical difference, feet (pressure altitude when both known). */
  verticalFt: number
  /** Vertical difference before rounding the levels to 100 ft (Mode C resolution), feet. */
  rawVerticalFt?: number
  requiredHorizontalNm: number
  requiredVerticalFt: number
  verticalRule: SepRule
  horizontalRule: SepRule
  /** When `horizontalRule === 'wake'`: leader / follower track ids and categories. */
  wake?: { leader: string; follower: string; leaderCat: WakeCategory; followerCat: WakeCategory }
  /** When `horizontalRule === 'final-reduced'`: the runway both aircraft are established on. */
  finalAirport?: string
  finalRunway?: string
  status: SepStatus
  /** True when any input was assumed (unknown wake/RVSM, missing pressure altitude). */
  assumed: boolean
  assumptions: string[]
}

export interface SepWarningMargins {
  /** "close" when within this many NM above the horizontal minimum (and vertical also within its margin). Default 1. */
  horizontalNm: number
  /** "close" when within this many feet above the vertical minimum. Default 500. */
  verticalFt: number
}

/** Straight-line closest point of approach for a pair, within a look-ahead window. */
export interface SepCpa {
  /** Seconds from now (0 when diverging). */
  inSeconds: number
  distanceNm: number
  /** Vertical difference at CPA using current vertical rates (feet). */
  verticalFt: number
  /** Would the pair infringe at CPA under the minima at that moment. */
  infringement: boolean
}

/** A loss-of-separation event over the session (from the background scan). */
export interface SepEvent {
  id: string
  a: string
  b: string
  callsignA: string
  callsignB: string
  start: number
  end: number
  /** Time of minimum horizontal distance during the event. */
  closestAt: number
  minDistanceNm: number
  verticalFtAtClosest: number
  /** Unrounded vertical difference at closest approach, feet. */
  rawVerticalFtAtClosest?: number
  requiredHorizontalNm: number
  requiredVerticalFt: number
  horizontalRule: SepRule
  verticalRule: SepRule
  /** When `horizontalRule === 'wake'`: leader / follower categories at the closest approach. */
  wake?: { leaderCat: WakeCategory; followerCat: WakeCategory }
  /** When `horizontalRule === 'final-reduced'`: the runway both aircraft are established on. */
  finalAirport?: string
  finalRunway?: string
  /** Flight level (hundreds of feet, pressure) of the lower aircraft at closest approach. */
  levelAtClosest: number
  assumed: boolean
  /**
   * Formation-like traffic: at least 70 % of the event's samples have distance <= 0.5 NM, vertical <= 300 ft, track
   * difference <= 20 deg and ground speed difference <= 20 kt. The event is kept; only set when true.
   */
  formation?: boolean
}

export interface SepScanResult {
  events: SepEvent[]
  /** Sampling step used, seconds. */
  stepSeconds: number
  /** Number of pair-samples evaluated (diagnostics). */
  pairSamples: number
  /** Added by the engine (optional): number of time steps sampled. */
  steps?: number
  /** Added by the engine (optional): max / median number of airborne aircraft per step. */
  airborneMax?: number
  airborneMedian?: number
}
