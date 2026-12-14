/**
 * Shared contract for sector-file support (EuroScope .sct / .ese / .rwy) and procedure assignment.
 * Owned by the sector core (src/sector/**); the UI imports these types only.
 *
 * Sector files are licensed (AeroNav/GNG): they are only ever loaded from the user's machine and
 * stored in their own IndexedDB. Never bundle, commit, or use real sector files as test fixtures.
 */

import type { HoldDefinition } from '../holds/types'

export type ProcedureKind = 'SID' | 'STAR'

export interface NavPoint {
  name: string
  lat: number
  lon: number
  kind: 'vor' | 'ndb' | 'fix' | 'airport'
}

export interface RunwayEnd {
  airport: string
  /** e.g. "22R" */
  designator: string
  /** Threshold position of this end. */
  lat: number
  lon: number
  /** Magnetic heading as published in the .sct, degrees. */
  heading: number
  /** Designator of the opposite end, e.g. "04L". */
  opposite: string
}

export interface Procedure {
  /** Stable key: `${kind}:${airport}:${runway}:${name}` */
  id: string
  kind: ProcedureKind
  airport: string
  runway: string
  /** Name exactly as in the .ese, e.g. "LANGO2C" (may be truncated, e.g. "ODON1C" for ODDON1C). */
  name: string
  /** Fix names in order as in the .ese. */
  fixes: string[]
  /** Resolved fix-to-fix path `[lon, lat]`; fixes that could not be resolved are skipped. */
  path: [number, number][]
  /** Pre-drawn diagram from the .sct [SID]/[STAR] section when one matches (segments `[lon, lat]` pairs). */
  diagram?: [number, number][][]
  unresolvedFixes: string[]
}

/**
 * One approach from the Ground Radar plugin's settings (`AppPath=` in GRpluginSettings.txt): a straight line at a constant
 * vertical angle to an end point on the runway. This is what EuroScope's Approach Path Window draws.
 */
export interface ApproachPath {
  airport: string
  /** Name as shown in EuroScope's list and window title: "22L", "ILS 19R", "LOC 01". */
  name: string
  /** Runway designator the name ends with ("ILS 19R" -> "19R"); absent when the name has none. */
  runway?: string
  /** End point of the path. */
  lat: number
  lon: number
  /** Inbound course, degrees true [0,360). */
  courseTrue: number
  /** Which way the approach runs in the window: traffic flies towards the left ('L') or the right ('R'). */
  direction: 'L' | 'R'
  /** Altitude of the end point, feet AMSL. */
  endAltFt: number
  /** Vertical angle, degrees. */
  angleDeg: number
  /** The plugin hides tracks further than this left / right of the course, NM (its default is 1). */
  xteLeftNm?: number
  xteRightNm?: number
}

export interface ActiveRunway {
  airport: string
  runway: string
  /** true = departure, false = arrival (EuroScope .rwy flag 1 / 0). */
  departure: boolean
}

export interface SectorDiagnostics {
  lines: number
  navPoints: number
  runways: number
  sids: number
  stars: number
  diagrams: number
  /** Optional (added by the sector core): diagram blocks parsed from [SID]/[STAR], matched or not. */
  diagramsParsed?: number
  /** Optional: `HOLDING` diagram blocks parsed into `SectorPackage.holds`. */
  holds?: number
  /** Optional: approach paths read from GRpluginSettings.txt. Absent when no such file was supplied. */
  approaches?: number
  unresolvedFixes: number
  malformed: number
  warnings: string[]
}

export type AirspaceBoundary =
  | { kind: 'polygon'; vertices: [lon: number, lat: number][] }
  | { kind: 'circle'; lat: number; lon: number; radiusNm: number }

export interface AirspaceVolume {
  floorFt: number
  ceilingFt: number
  /** Highest-priority owner first. */
  owners: string[]
  boundary: AirspaceBoundary
}

export interface AirspacePosition {
  id: string
  label: string
}

export interface AirspaceStation {
  positionId: string
  callsign: string
  frequencyKHz: number
  patterns: { prefix: string; suffix: string }[]
}

export interface SectorAirspace {
  positions: AirspacePosition[]
  volumes: AirspaceVolume[]
  /** Frequency and callsign patterns for matching a recorded station to an owner id. */
  stations?: AirspaceStation[]
}

export interface SectorPackage {
  id: string
  /** Name from the .sct [INFO] or file name. */
  name: string
  importedAt: number
  airac?: string
  /** File names the package was built from (no contents of other files). */
  files: string[]
  navPoints: NavPoint[]
  runways: RunwayEnd[]
  procedures: Procedure[]
  /** Optional: holding patterns from `HOLDING` diagram blocks in [STAR]/[SID] (with a level band, or with a leg time only). Absent on packages imported before holds existed. */
  holds?: HoldDefinition[]
  /** Airspace from the .ese file. Absent on packages imported before airspace support. */
  airspace?: SectorAirspace
  /** From the .rwy file (empty if none was supplied). */
  activeRunways: ActiveRunway[]
  /** From GRpluginSettings.txt (full sector packages). Absent when the package was imported without it. */
  approaches?: ApproachPath[]
  diagnostics: SectorDiagnostics
}

export type SectorSummary = Omit<SectorPackage, 'navPoints' | 'runways' | 'procedures' | 'airspace'> & {
  procedureCount: number
  airports: string[]
}

/** A runway-in-use interval detected from takeoffs/landings in a session (or set manually). */
export interface RunwayUsePeriod {
  airport: string
  runway: string
  departure: boolean
  /** Session log-clock seconds (same clock as Session.startTime). */
  from: number
  to: number
  source: 'detected' | 'rwy-file' | 'manual'
  /** Number of movements supporting a detected period. */
  movements?: number
}

export type AssignmentSource = 'filed' | 'inferred' | 'unknown'

export interface ProcedureAssignment {
  kind: ProcedureKind
  airport: string
  /** Undefined when source === 'unknown'. */
  procedureId?: string
  /** Display name, e.g. "LANGO2C" (filed name if filed). */
  name?: string
  runway?: string
  source: AssignmentSource
  /** Human-readable reason, mainly for 'unknown' (e.g. "Route starts at EKCH", "No active runway"). */
  reason?: string
}

export interface TrackAssignment {
  trackId: string
  departure?: string
  destination?: string
  sid?: ProcedureAssignment
  star?: ProcedureAssignment
}

/** Per-session manual runway configuration overrides, persisted with the session filter. */
export interface RunwayOverride {
  airport: string
  runway: string
  departure: boolean
}

export interface TrafficFilter {
  departures: string[]
  destinations: string[]
  sids: string[]
  stars: string[]
  sources: AssignmentSource[]
  /**
   * Optional, additive: match by procedure identity (`Procedure.id`) instead of display name, so a filed name that
   * differs from the ESE name (e.g. ODDON1C vs ODON1C) still matches. When both `sidIds` and `starIds` are non-empty an
   * aircraft matches if it is on any of them (OR), otherwise the non-empty one must match. ANDed with the other criteria.
   */
  sidIds?: string[]
  starIds?: string[]
  /** 'hide' is the default. */
  mode: 'hide' | 'dim'
}

export type TrafficSortKey = 'callsign' | 'departure' | 'destination' | 'sid' | 'star' | 'altitude' | 'firstSeen'

/** Per-session procedure display panel state (what the map draws and the Procedures panel shows). */
export interface ProcedurePrefs {
  /** Master switch (map overlay). Honoured only with `enabledSet`; otherwise procedures default to on. */
  enabled?: boolean
  /** True once the user has toggled `enabled` (distinguishes "never touched" from "turned off"). */
  enabledSet?: boolean
  /** Active airports switched off; every other active airport is on (so newly active airports default on). */
  disabledAirports?: string[]
  /** Runway choice per airport: 'in-use' (default; per direction at the playback time) or a runway designator. */
  runways?: Record<string, string>
  /** Legacy single-airport prefs: migrated to `runways[airport]`; no airport is disabled by it. */
  airport?: string
  /** Legacy runway for `airport`. */
  runway?: string
  /** Kinds shown; both default to true. */
  sids?: boolean
  stars?: boolean
  /** Procedure ids unchecked on the map. */
  hiddenIds?: string[]
  /** Keep the traffic filter's sidIds/starIds in step with the checked, enabled procedures. */
  linkFilter?: boolean
}

/** Per-session sector prefs persisted in IndexedDB (store `sessionPrefs`, key = session id). */
export interface SessionPrefs {
  sectorId?: string
  /** Absent uses the recorded login; null (or a legacy explicit undefined) selects the whole session. */
  separationScope?: { sectorId: string; positionId: string } | null
  filter?: TrafficFilter
  runwayOverrides?: RunwayOverride[]
  sort?: { key: TrafficSortKey; dir: 'asc' | 'desc' }
  procedures?: ProcedurePrefs
  /** Hold filter: held traffic only and/or specific hold fixes. */
  holdFilter?: { heldOnly: boolean; fixes: string[] }
}
