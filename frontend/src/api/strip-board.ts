import type {FrontendStrip} from "./models";
import type {BoardDefinition} from "./sessions";

export interface StripAnnotations {
  review_required?: boolean;
  notes: string; deicing: boolean; rea: string | null; ata: string | null;
  atd: string; endurance_pob: string; qnh: string; rnav: string; taxi: string; vfr: boolean;
  cld?: boolean;
  approach?: string;
  runway_mark?: "" | "GREEN" | "RED";
  /** VA or CA in the HDG box in place of a heading. */
  heading_mark?: string;
  /** Departure point picked from the HDG box's POINT map, shown in the SID/POINT box. */
  point?: string;
  /** What CLD wrote in the SID/POINT box where no SIDs are used: the route's first waypoint at that moment. */
  cleared_point?: string;
}
export interface StripBoardState {
 created_at?:string;

  manual_admission?: boolean;
  atd_manual?: boolean;
  /** Version at which each field was last requested, or the strip last moved ("position"). */
  edit_versions?: Record<string, number>;
  annotations: StripAnnotations; removed_at: string | null; removal_reason: string; local: boolean;
}
export interface StripRevision { strip_id: number; version: number; definition_revision: string }
export interface StripAnnotationEvent extends StripRevision {
  type: "strip.annotate"; callsign: string; field: keyof StripAnnotations; value: string; enabled: boolean;
}
export interface StripFieldEdit {
  route?: string; heading?: number; altitude?: number; sid?: string; runway?: string;
  assigned_squawk?: string; stand?: string; eobt?: string; remarks?: string; aircraft_type?: string;
}
export function stripRevision(strip: FrontendStrip | undefined, definition: BoardDefinition | null | undefined): StripRevision | null {
  return strip?.id && definition?.board_state?.revisioned && definition.definition_revision
    ? {strip_id: strip.id, version: strip.version, definition_revision: definition.definition_revision} : null;
}
/** A strip as it was when an edit began, kept until the edit is sent. */
export interface StripDraft { revision: StripRevision; strip: FrontendStrip }
export function stripDraft(strip: FrontendStrip | undefined, definition: BoardDefinition | null | undefined): StripDraft | null {
  const revision = stripRevision(strip, definition);
  return strip && revision ? {revision, strip} : null;
}

// EuroScope confirms a requested value later, so the strip shows a peer's
// request here before the value itself changes.
const requested = (strip: FrontendStrip, ...fields: string[]) => fields.map(field => strip.board_state?.edit_versions?.[field]);

// The HDG and SID/POINT boxes share one lateral clearance, so a change to any
// part of it conflicts with an edit of another part.
const lateral = (strip: FrontendStrip) => [strip.heading, strip.sid, strip.route, strip.board_state?.annotations.heading_mark, strip.board_state?.annotations.point, ...requested(strip, "heading", "sid", "route")];

/** What an edit of these fields replaces, for comparing two observations of a strip. */
export function editedFields(fields: StripFieldEdit): (strip: FrontendStrip) => unknown[] {
  return strip => (Object.keys(fields) as (keyof StripFieldEdit)[]).flatMap((field): unknown[] => {
    switch (field) {
      // Marking CLD requests the initial altitude when the strip has none.
      case "altitude": return [strip.cleared_altitude, strip.cleared_altitude ? null : strip.board_state?.annotations.cld, ...requested(strip, "altitude")];
      case "heading": case "route": return lateral(strip);
      // SIDs are offered for the strip's runway.
      case "sid": return [...lateral(strip), strip.runway, ...requested(strip, "runway")];
      default: return [strip[field], ...requested(strip, field)];
    }
  });
}
export function editedAnnotation(field: keyof StripAnnotations): (strip: FrontendStrip) => unknown[] {
  return strip => {
    if (field === "heading_mark" || field === "point") return lateral(strip);
    return [strip.board_state?.annotations[field]];
  };
}
// Moving another strip can renumber this one, so its sequence says nothing here.
export const editedPlacement = (strip: FrontendStrip): unknown[] => [strip.bay, ...requested(strip, "position")];

/**
 * The revision to send for an edit. Every strip change raises the version, so
 * an edit moves on to the current revision when nothing it replaces changed
 * since it began. Otherwise the observed revision is kept and the backend
 * rejects the edit.
 */
export function editRevision(draft: StripDraft | undefined, strip: FrontendStrip | undefined, definition: BoardDefinition | null | undefined, edited: (strip: FrontendStrip) => unknown[]): StripRevision | null {
  const current = stripRevision(strip, definition);
  if (!draft) return current;
  if (!strip || !current || current.strip_id !== draft.revision.strip_id || current.definition_revision !== draft.revision.definition_revision) return draft.revision;
  const before = edited(draft.strip), now = edited(strip);
  return before.every((value, i) => (value || null) === (now[i] || null)) ? current : draft.revision;
}
export function paperClock(stamp: string | null | undefined): string {
  return stamp ? stamp.slice(11, 16).replace(":", "") : "";
}

export interface LocalStripCreation {
 callsign:string; origin:string; destination:string; aircraft_type:string; route:string;
 registration:string; requested_altitude:number; runway:string; notes:string;
}
export interface ConnectedFlightCandidate {
  target_bay?: "ACTIVE";
 callsign:string;cid:string;logon_time:string;source_revision:string;origin:string;destination:string;aircraft_type:string;
}
export interface StripCreateLocalEvent extends LocalStripCreation {type:"strip.create-local";definition_revision:string}
export interface FindConnectedFlightsEvent {type:"flight.find-connected";definition_revision:string;request_id:string;query:string}
export interface StripAdmitConnectedEvent {type:"strip.admit-connected";definition_revision:string;flight:ConnectedFlightCandidate}
export interface ConnectedFlightSearchResult {type:import("./models").EventType.FrontendConnectedFlightResults;request_id:string;flights:ConnectedFlightCandidate[]}

export interface StripVisibilityEvent extends StripRevision {type:"strip.remove"|"strip.restore";callsign:string;target_bay?:"ACTIVE"|"PASSIVE_TOP"}
