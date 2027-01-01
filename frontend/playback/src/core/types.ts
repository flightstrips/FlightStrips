/**
 * Shared data contract for the EuroScope recording core.
 *
 * Time: every `time`/`startTime`/`endTime` is seconds on the *unwrapped log clock*,
 * i.e. seconds since 00:00:00 of the day of the first log message, with +86400 added
 * for every midnight rollover ("18:01:49" => 64909, "00:00:05" after midnight => 86405).
 *
 * Units: lat/lon degrees (WGS84), altitude feet (true altitude MSL), speed knots
 * (ground speed), heading degrees true [0,360).
 */

import type { AssignmentEvent, ControlInfo, TrackingEvent } from '../control/types'
import type { ClearedLevelEvent, HoldEvent } from '../holds/types'

export interface TrackPoint {
  time: number
  lat: number
  lon: number
  /** Feet, true altitude (MSL). */
  altitude: number
  /**
   * Feet, pressure altitude (true altitude + the reported pressure delta; FL = this / 100). Absent when unknown
   * (no delta reported yet, delta rejected as implausible, or the session predates this field).
   */
  pressureAltitude?: number
  /** Knots. `@` reports carry it; `#ST` reports do not, so it is derived/carried (see CORE_NOTES.md). */
  speed: number
  /** Degrees true, [0,360). Decoded from the packed pitch/bank/heading word. */
  heading: number
  squawk?: string
  source: 'standard' | 'fast'
  /**
   * True when the report gap before this point exceeded the import gap threshold (or this is
   * otherwise discontinuous). Never interpolate across it and never draw a trail across it.
   */
  breakBefore?: boolean
}

/** Flight plan as last seen in a `$FP`/`$AM` message. Extra fields beyond the four contract fields are optional. */
export interface FlightPlan {
  /** ICAO type designator, e.g. "B738" (taken from "B738/M-SDE2E3FGHIRWXY/LB1"). */
  aircraft?: string
  departure?: string
  destination?: string
  route?: string
  /** Raw aircraft field exactly as filed, e.g. "B738/M-SDE2E3FGHIRWXY/LB1". */
  aircraftRaw?: string
  rules?: string
  cruiseSpeed?: string
  cruiseAltitude?: string
  alternate?: string
  remarks?: string
  departureTime?: string
  /** Filed estimated enroute time as "HHMM" (from the `hh:mm` fields). Absent on sessions imported before this was parsed. */
  enrouteTime?: string
}

/** One observed state of a flight plan. `time` is when the log recorded it. */
export interface FlightPlanRevision extends FlightPlan {
  time: number
  /** `$FP` = filed/sent, `$AM` = amendment. */
  message: 'FP' | 'AM'
}

export interface AircraftTrack {
  id: string
  callsign: string
  points: TrackPoint[]
  /** Latest flight plan observed for this connection (equals the last element of `flightPlans`). */
  flightPlan?: FlightPlan
  /** Every distinct flight plan state observed for this connection, ascending by time (consecutive duplicates removed). */
  flightPlans?: FlightPlanRevision[]
  /** Log time of the `#DP` disconnect (or of a reconnecting `#AP`) that ended this track. Absent if the log ended first. */
  endTime?: number
}

export interface ImportDiagnostics {
  /** Every non-blank payload line (everything that is not a `[hh:mm:ss ...]` header). */
  totalMessages: number
  /** Accepted `@N`/`@S`/`@Y` reports (before duplicate merging). */
  positionReports: number
  /** Accepted `#ST` reports (before duplicate merging). */
  fastReports: number
  /** Position-like messages rejected as invalid, plus unreadable headers. */
  malformed: number
  /** Position-like messages in a format we recognise but deliberately do not decode (`#SL`, `^`, unknown `@` modes). */
  unsupported: number
  warnings: string[]
  /** Optional extras (never required by consumers). */
  rollovers?: number
  clockRegressions?: number
  disconnects?: number
  reconnects?: number
  gapBreaks?: number
  mergedReports?: number
  pointCount?: number
  flightPlanRevisions?: number
  /** Reports whose reported ground speed was implausible and was replaced by a derived value. */
  sanitizedSpeeds?: number
  /** Raw hold scratchpad messages seen (`/HOLD/`, `/HOLD_EAT/`, `/XHOLD/`), before de-duplication. Undefined = session predates hold parsing. */
  holdMessages?: number
  /** Raw cleared-level (`TA`) messages seen, before de-duplication. Undefined = session predates hold parsing. */
  clearedLevelMessages?: number
  /** `@` reports whose pressure delta exceeded +-3000 ft and was ignored (pressure altitude unknown for that point). */
  pressureDeltaRejected?: number
  /**
   * Points with / without a known pressure altitude. Undefined = session imported before flight levels existed
   * (offer "Re-import for flight levels").
   */
  pressureAltitude?: { known: number; unknown: number }
  /**
   * Raw track-ownership messages seen (assume / free / transfer / "I have"), before de-duplication.
   * Undefined = session imported before control data was read (offer "Re-import for sector states").
   */
  trackingMessages?: number
  /** Raw tactical assignment messages seen (heading / direct / speed / rate / final level), before de-duplication. */
  assignmentMessages?: number
}

export interface ControllerPresence {
  callsign: string
  frequencyKHz: number
  /** Observed working position, on the unwrapped log clock. The end is exclusive. */
  from: number
  to: number
}

export interface Session {
  id: string
  name: string
  /** Epoch milliseconds when imported. */
  importedAt: number
  startTime: number
  endTime: number
  /** Number of tracks (one per aircraft connection; a callsign that reconnects yields several). */
  aircraftCount: number
  /** positionReports + fastReports accepted from the log. */
  reportCount: number
  tracks: AircraftTrack[]
  diagnostics: ImportDiagnostics
  /**
   * Optional (added by the holds feature): hold assignment / EAT / cancel scratchpad events, ascending by time,
   * consecutive duplicates removed. Absent on sessions imported before holds existed (check
   * `diagnostics.holdMessages === undefined` to offer "re-import for hold data").
   */
  holdEvents?: HoldEvent[]
  /** Optional: cleared-level (temporary altitude, `TA`) changes, ascending by time, consecutive duplicates removed. */
  clearedLevels?: ClearedLevelEvent[]
  /** Absent on sessions imported before controller presence was recorded. */
  controllerPresence?: ControllerPresence[]
  /** Distinct local connection callsigns from message headers. Absent on older imports. */
  recorderCallsigns?: string[]
  /** Optional: track ownership changes (assume / free / transfer), ascending by time, no-op repeats removed. */
  trackingEvents?: TrackingEvent[]
  /** Optional: tactical assignments (heading / direct / speed / rate / final level), ascending by time, repeats removed. */
  assignments?: AssignmentEvent[]
  /** Timestamped FlightStrips changes, on the same UTC log clock as radar reports. */
  activityEvents?: { time: number; type: string; description: string; callsign?: string }[]
  /** Full recorded operational states for the historical strip board; never live commands. */
  stripEvents?: { time: number; type: "activity"; callsign?: string; data: Record<string, unknown> }[]
  /**
   * Private server recordings stay in memory and are cleared when this account signs out. `live`: the recording is still
   * being written and this session grows as it arrives. `open` numbers each open of a live recording, so opening the
   * same one again is told apart from an update. `source`: how it reached the server, when the server says. `ownerCid`
   * is set when a reviewer opened another controller's session. `startedAt` is `startTime` in epoch milliseconds.
   */
  serverRecording?: { id: string; accountKey: string; startedAt?: number; ownerCid?: string; live?: boolean; open?: number; source?: "plugin" | "upload" }
}

export type SessionSummary = Omit<Session, 'tracks'>

export interface AircraftState {
  trackId: string
  callsign: string
  lat: number
  lon: number
  altitude: number
  /** Pressure altitude in feet (interpolated like `altitude`); undefined when unknown. */
  pressureAltitude?: number
  speed: number
  heading: number
  squawk?: string
  /** Oldest first, ends at the current position. `[lat, lon]`. Empty when trailSeconds <= 0. */
  trail: [number, number][]
  /** Flight plan revision effective at the requested time. */
  flightPlan?: FlightPlan
  /** Vertical speed over the report segment around the requested time, ft/min (+ = climbing). Undefined when unknown. */
  verticalSpeed?: number
  /**
   * Vertical speed over the last 30 s of reports, ft/min (+ = climbing). Steadier than `verticalSpeed`, for
   * predictions such as where the aircraft reaches its cleared level. Undefined with under 10 s of history.
   */
  smoothedVerticalSpeed?: number
  /** Sector state, tracking controller and tactical assignments at the requested time. Absent when nothing is known. */
  control?: ControlInfo
}

/**
 * Struct-of-arrays form of a track, used inside the import worker, for transfer to the main
 * thread and for IndexedDB records. Lossless w.r.t. `AircraftTrack` (all numbers are float64).
 */
export interface CompactTrack {
  id: string
  callsign: string
  count: number
  time: Float64Array
  lat: Float64Array
  lon: Float64Array
  altitude: Float64Array
  /** Pressure altitude in feet, NaN = unknown. Absent on records saved before flight levels existed. */
  pressureAltitude: Float64Array
  speed: Float64Array
  heading: Float64Array
  /** Decimal digits of the squawk as an integer (7431 => 7431); 0xFFFF = none. */
  squawk: Uint16Array
  /** bit0 = fast (#ST) source, bit1 = breakBefore. */
  flags: Uint8Array
  flightPlan?: FlightPlan
  flightPlans?: FlightPlanRevision[]
  endTime?: number
}

export interface ParseResult {
  summary: SessionSummary
  tracks: CompactTrack[]
  /** Number of `[hh:mm:ss ...]` headers read. 0 means the input is not a EuroScope recording. */
  headerCount: number
}
