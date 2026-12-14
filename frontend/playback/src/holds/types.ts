/**
 * Shared contract for holding visualisation.
 *
 * Sources (verified in the sample recording):
 *  - TopSky scratchpad messages relayed as `$CQ<sender>:@94835:SC:<CALLSIGN>:<text>`:
 *      `/HOLD/<FIX>/`        hold assigned at FIX
 *      `/HOLD_EAT/<HHMM>/`   expected approach time
 *      `/XHOLD/<FIX>/`       hold cancelled
 *  - Cleared (temporary) altitude: `$CQ<sender>:@94835:TA:<CALLSIGN>:<feet>` and
 *    `#PC<from>:<to>:CCP:TA:<CALLSIGN>:<feet>`; 0 = none, small values (1, 2) are approach clearances.
 *  - Hold geometry: `.sct` [STAR] diagram blocks named `HOLDING <region> <FIX> <L|R> <inboundCourse> <minAlt> [<maxAlt>]`
 *    or `HOLDING <FIX> <inboundCourse> <L|R> <legMinutes>` (no level band).
 *
 * Times are session log-clock seconds (see src/core/types.ts).
 */

export type HoldEventType = 'hold' | 'eat' | 'cancel'

export interface HoldEvent {
  time: number
  callsign: string
  /** Track (connection) the event belongs to, resolved at import; absent if the callsign had no track then. */
  trackId?: string
  type: HoldEventType
  /** For 'hold' and 'cancel'. */
  fix?: string
  /** For 'eat': "HHMM" as sent. */
  eat?: string
  /** Sending controller callsign. */
  by: string
}

export interface ClearedLevelEvent {
  time: number
  callsign: string
  trackId?: string
  /** Feet; null when cleared altitude was removed (0) or is an approach clearance. */
  altitude: number | null
  /** True for approach-clearance codes (1, 2, ...) instead of an altitude. */
  approach?: boolean
  /** Raw value as sent. */
  raw: number
  by: string
}

export interface HoldDefinition {
  /** Stable key: `${fix}:${minAlt}` (a fix can have several level bands, e.g. two at one fix), or the fix alone without a band. */
  id: string
  fix: string
  /** Absent in the header form without a region (`HOLDING <FIX> <course> <L|R> <leg>`). */
  region?: string
  turn: 'L' | 'R'
  /** Inbound course, degrees (as published). */
  inboundCourse: number
  /** Level band, feet. Absent when the package gives none: the hold window then has no shaded band. */
  minAlt?: number
  maxAlt?: number
  /** Leg time in minutes, where the package gives it instead of a level band. */
  legMin?: number
  /** Fix position (resolved via nav points); absent if unresolved. */
  lat?: number
  lon?: number
  /** Drawn racetrack from the .sct, segments of `[lon, lat]`. */
  diagram?: [number, number][][]
}

export type HoldColumn = 'approaching' | 'holding' | 'leaving'

export interface HoldAircraft {
  trackId: string
  callsign: string
  column: HoldColumn
  /** Current level altitude, feet: pressure altitude when the track has it, else true altitude (cleared levels are flight levels). */
  altitude: number
  /** Current true altitude, feet (shown below the transition altitude). Absent in hand-built objects: `altitude` is then used. */
  trueAltitude?: number
  /** Cleared level in feet, if any. */
  clearedLevel?: number
  approachCleared: boolean
  vertical: 'climb' | 'descend' | 'level'
  /** "HHMM" expected approach time, if sent. */
  eat?: string
  /** Blocked band in feet: min/max of current level altitude and cleared level (equal when level / no cleared level). */
  blockLow: number
  blockHigh: number
  /** True when this aircraft is in the Hold column and its blocked band is within 1,000 ft of another holding aircraft's. */
  conflict: boolean
  /** Distance to the hold fix, NM (if fix position known). */
  distanceNm?: number
  /** Time the hold was assigned / cancelled. */
  assignedAt: number
  cancelledAt?: number
}

export interface HoldSnapshot {
  fix: string
  /** Definitions for this fix (possibly several level bands); empty without a sector package. */
  definitions: HoldDefinition[]
  aircraft: HoldAircraft[]
}

export interface HoldSummary {
  fix: string
  /** Distinct tracks ever assigned this hold in the session. */
  aircraftCount: number
  firstAssigned: number
  lastActivity: number
}
