export const AMAN_WIRE_VERSION = 1 as const;

export type AMANEffectiveMode = "disabled" | "shadow" | "read_only" | "authoritative" | "blocked";
export type AMANLifecycleState = "planned" | "airborne" | "unstable" | "stable" | "landed" | "go_around" | "removed";
const lifecycleReasonValues = ["initial", "airborne_detected", "unstable_horizon", "stable_horizon", "go_around_confirmed", "landing_confirmed", "sudden_appearance", "manual_removal", "diverted", "landed_timeout", "planned_cancellation", "source_disappearance"] as const;
export type AMANLifecycleReason = typeof lifecycleReasonValues[number];
const lifecycleReasons = new Set<string>(lifecycleReasonValues);
export type AMANSequenceDisposition = "active" | "desequenced";
export type AMANDataStatus = "fresh" | "stale" | "disconnected";
export type AMANFreezeReason = "none" | "superstable" | "tma" | "manual";
export type AMANConfidence = "unknown" | "low" | "medium" | "high";
export type AMANFeederETASource = "route" | "holding" | "manual" | "passed";
export type AMANHealthStatus = "disabled" | "ready" | "degraded" | "unavailable";
export type AMANWarningSource = "technical_health" | "sequence" | "traffic_prediction";
export type AMANWarningSeverity = "error" | "warning";

export interface AMANStateEvent {
  type: "aman.state";
  version: typeof AMAN_WIRE_VERSION;
  data: AMANState;
}

export interface AMANWakeSpacing {
  categories: string;
  seconds: number[][];
  defaults: number[][];
  max_seconds: number;
}

export interface AMANState {
  wake_spacing?: AMANWakeSpacing;
  insertion_star_families?: Record<string, string[]>;
  holding_eat_writeback_enabled?: boolean;
  holding_eat_writeback_available?: boolean;
  session_id?: number;
  airport: string;
  revision: number;
  generated_at: string;
  policy_version: string;
  effective_mode: AMANEffectiveMode;
  authoritative: boolean;
  flights: AMANFlight[];
  runway_groups: AMANRunwayGroup[];
  /** Optional while V1 clients and servers roll through multi-runway support. */
  active_runway_groups?: string[];
  /** Optional while V1 clients and servers roll through the MAESTRO header projection. */
  header?: AMANHeader;
  /** Optional while V1 clients and servers roll through configured timelines. */
  timeline_configuration?: AMANTimelineConfiguration;
  /** Optional while V1 clients and servers roll through the TMT extension. */
  traffic_prediction?: AMANTrafficPrediction;
  /** Optional while V1 clients and servers roll through the holding extension. */
  holding_information?: AMANHoldingEntry[];
  /** Complete current replacement; an empty array clears previously published warnings. */
  warnings?: AMANWarning[];
  /** Audience-filtered coordination replacement for the authenticated FMP. */
  coordination_requests?: AMANCoordinationRequest[];
  coordination_revision?: number;
  technical_health: AMANTechnicalHealth;
}

export type AMANCoordinationKind = "route_direct" | "speed";
export type AMANCoordinationState = "pending" | "accepted" | "rejected" | "superseded" | "expired";
export interface AMANCoordinationRequest {
  id: string;
  callsign: string;
  recipient_controller: string;
  recipient_status: "assigned" | "unassigned";
  kind: AMANCoordinationKind;
  state: AMANCoordinationState;
  payload: {route_direct?: {route?: string; direct_to?: string}; speed?: {requested: string}};
  created_at: string;
  updated_at: string;
  supersedes?: string;
  superseded_by?: string;
	clearance?: {fact_id: string; kind: AMANCoordinationKind; value: string; issuer: string; observed_at: string};
}

export interface AMANCoordinationStateEvent {
  type: "aman.coordination_state";
  version: typeof AMAN_WIRE_VERSION;
  revision: number;
  requests: AMANCoordinationRequest[];
}

/** Server-computed FMP authority for this client and its session. */
export interface AMANFMPAuthority {
  has_fmp_authority: boolean;
  /** True when this client's authority comes from FORCE FMP. */
  forced: boolean;
  /** Callsign currently holding FORCE FMP, if any. */
  forced_holder: string | null;
  /** True while an FMP position is logged on. */
  fmp_online: boolean;
  /** True when this client may force FMP now. */
  can_force: boolean;
  controller_sequencing_families: string[];
}

export interface AMANFMPAuthorityEvent {
  type: "aman.fmp_authority";
  version: typeof AMAN_WIRE_VERSION;
  data: AMANFMPAuthority;
}

export interface AMANForcedFMPResultEvent {
  type: "aman.forced_fmp_result";
  version: typeof AMAN_WIRE_VERSION;
  data: {command_id: string};
}

/**
 * Commands that only change the order of flights. Controllers without FMP
 * authority may send them for flights on their own STAR families.
 */
export const AMAN_SEQUENCE_ORDER_COMMANDS: ReadonlySet<string> = new Set([
  "aman.swap_flights", "aman.move_flight", "aman.insert_flight_after",
  "aman.place_flight_at_time", "aman.lock_flight", "aman.unlock_flight",
]);

export type AMANForcedFMPCommandType ="aman.force_fmp" | "aman.release_forced_fmp";

export interface AMANForcedFMPMessage {
  type: AMANForcedFMPCommandType;
  version: typeof AMAN_WIRE_VERSION;
  data: {command_id: string};
}

export function createAMANForcedFMPCommand(type: AMANForcedFMPCommandType, commandID: string): AMANForcedFMPMessage {
  return {type, version: AMAN_WIRE_VERSION, data: {command_id: commandID}};
}

export interface AMANReleaseBuffer {
  blocked_reasons?: string[];
  unknown_callsigns?: string[];
  status: "ready" | "degraded" | "disabled";
  target: number;
  in_approach: number;
  reserved: number;
  incoming: number;
  projected: number;
  unknown: number;
}

export interface AMANHeader {
  active_runway_groups: AMANHeaderRunwayGroup[];
  readiness: {status: AMANHealthStatus; ready: boolean; blocked_reasons: string[]};
  traffic_summary: {
    status: AMANTrafficStatus;
    tma_above_1500_feet_count: number;
    maestro_horizon_count: number;
  };
  release_buffer?: AMANReleaseBuffer;
  wind: AMANHeaderWind | null;
}

export interface AMANHeaderRunwayGroup {
  id: string;
  active_rate_per_hour: number | null;
  rate_effective_at: string | null;
}

export interface AMANHeaderWind {
  surface_direction_degrees: number;
  surface_speed_knots: number;
  direction_10000_degrees: number;
  speed_10000_knots: number;
  observed_at: string;
  source: string;
}

export type AMANHeaderAvailability = "ready" | "degraded" | "unavailable";
export interface AMANHeaderReadModel {
  availability: AMANHeaderAvailability;
  airport: string;
  generated_at: string;
  effective_mode: AMANEffectiveMode;
  authoritative: boolean;
  active_runway_groups: AMANHeaderRunwayGroup[];
  readiness: AMANHeader["readiness"];
  traffic_summary: AMANHeader["traffic_summary"] | {status: "unavailable"; tma_above_1500_feet_count: null; maestro_horizon_count: null};
  release_buffer?: AMANReleaseBuffer;
  wind: AMANHeaderWind | null;
}

export interface AMANWarning {
  id: string;
  source: AMANWarningSource;
  component?: string;
  severity: AMANWarningSeverity;
  code: string;
  runway_group_id?: string;
  callsign?: string;
  related_callsign?: string;
  message: string;
}

export interface AMANTimelineConfiguration {
  version: string;
  mappings: AMANTimelineMapping[];
}

export interface AMANTimelineMapping {
  id: number;
  left: string | null;
  right: string | null;
}

export interface AMANFeederEAT {
  fix: string;
  time: string;
}

export interface AMANHoldingEntry {
  callsign: string;
  holding: string;
  /** Legacy release at the holding fix. */
  eat: string | null;
  feeder_eat?: AMANFeederEAT | null;
  cleared_altitude: number | null;
  source_status: AMANDataStatus;
  observed_at: string;
}

/** Only an older server omits the crossing. An explicit null means unavailable. */
export function holdingEAT(entry: Pick<AMANHoldingEntry, "feeder_eat" | "eat" | "holding">) {
  if (entry.feeder_eat !== undefined) return entry.feeder_eat;
  return entry.eat === null ? null : {fix: entry.holding, time: entry.eat};
}

export type AMANTrafficStatus = "ready" | "degraded" | "disconnected";
export type AMANTrafficAlert = "none" | "yellow" | "red";
export type AMANTrafficTimingSource = "aman" | "vatsim_planned" | "vatsim_airborne" | "airborne_position";

export interface AMANTrafficPrediction {
  generated_at: string;
  range_start: string;
  range_end: string;
  bucket_minutes: 15;
  source_status: AMANDataStatus;
  status: AMANTrafficStatus;
  degraded_reasons: string[];
  buckets: AMANTrafficBucket[];
}

export interface AMANTrafficBucket {
  start: string;
  end: string;
  planned_count: number;
  airborne_count: number;
  count: number;
  load_factor: number;
  selected_rate: AMANTrafficSelectedRate | null;
  bucket_high: boolean;
  window_high: boolean;
  alert: AMANTrafficAlert;
  flights: AMANTrafficFlight[];
}

export interface AMANTrafficSelectedRate {
  runway_group_id: string;
  arrivals_per_hour: number;
  effective_at: string;
}

export interface AMANTrafficFlight {
  callsign: string;
  airborne: boolean;
  landing_at: string;
  timing_source: AMANTrafficTimingSource;
  data_status: AMANDataStatus;
}

export interface AMANFlight {
  /** Current usable surveillance, independent of retained prediction quality. */
  surveillance_fresh?: boolean;
  basic_estimate?: boolean;
  star_selection_required?: boolean;
  prediction_reason?: string;
  controller_star_family?: string;
  /** Full EuroScope assignment. Older publishers only expose the family. */
  assigned_star?: string;
  callsign: string;
  /** Optional for compatibility with older AMAN state publishers. */
  aircraft_type?: string;
  /** Optional for compatibility with older AMAN state publishers. */
  wake_category?: string;
  /** EuroScope CFL in feet, or 1 (cleared ILS) / 2 (cleared visual). Absent when none is set. */
  cleared_altitude?: number;
  lifecycle_state: AMANLifecycleState;
  lifecycle_reason?: AMANLifecycleReason;
  /** Missing on older V1 publishers and therefore interpreted as active. */
  sequence_disposition?: AMANSequenceDisposition;
  expedited?: boolean;
  data_status: AMANDataStatus;
  runway_group_id: string | null;
  /** @deprecated Deployed alias for the STAR family; retained for older V1 clients. */
  feeder: string | null;
  /** @deprecated Deployed alias for the STAR family; retained for older V1 clients. */
  star: string | null;
  /** Optional while V1 clients and servers roll through explicit terminal identities. */
  star_family?: string | null;
  /** Optional while V1 clients and servers roll through explicit terminal identities. */
  feeder_fix?: string | null;
  /** Optional while V1 clients and servers roll through feeder-fix timing. */
  feeder_fix_eta?: string | null;
  /** Optional while V1 clients and servers roll through feeder-fix timing. */
  feeder_fix_eta_source?: AMANFeederETASource;
  /** Optional while V1 clients and servers roll through feeder-fix timing. */
  feeder_fix_passed?: boolean;
  holding_fix: string | null;
  holding_fix_eta: string | null;
  holding_started_at?: string;
  holding_start_source?: "fix_crossing" | "near_fix" | "estimated_detection";
  holding_elapsed_seconds?: number;
  holding_entry_time: string | null;
  approach_release_time: string | null;
  feeder_eat?: AMANFeederEAT | null;
  expected_holding_seconds: number | null;
  post_holding_transit_seconds: number | null;
  additional_approach_seconds?: number;
  route_fact: AMANRouteFact | null;
  raw_teta: string | null;
  operational_teta: string | null;
  gain_loss_seconds: number | null;
  /** Effective guidance target after downstream absorption; slot stays authoritative. */
  guidance_target_time?: string;
  approach_absorption_seconds?: number;
  /** Provisional release used in guidance, separate from the calculated EAT. */
  approach_release_forecast_time?: string;
  freeze_reason: AMANFreezeReason;
  slot_protection_reason?: string;
  frozen_at: string | null;
  confidence: AMANConfidence | null;
  provenance: AMANProvenance | null;
  input_age_seconds: number | null;
  geometry_version: string | null;
  geometry_digest: string | null;
  distance_to_go_nm: number | null;
  slot: AMANSlot | null;
  order: number | null;
  eta_review: AMANETAReview | null;
  queue_offers: AMANQueueOffer[];
  go_around_confirmation: AMANGoAroundConfirmation | null;
  /** Optional while V1 clients and servers roll through GAP presentation. */
  runway_gap_exception?: AMANRunwayGapException;
}

export interface AMANRunwayGapException {
  gap_id: string;
  runway_group_id: string;
  opportunity: string;
  command_id: string;
}

export interface AMANGoAroundConfirmation {
  episode_id: string;
  reason: string;
  detected_at: string;
  evidence_times: string[];
  status: "pending" | "confirmed" | "rejected";
  decided_at: string | null;
  decided_by: string | null;
  resulting_revision: number | null;
}

export interface AMANRouteFact {
  id: string;
  fix: string;
  observed_at: string;
	state: "active" | "cleared" | "expired";
}

export interface AMANProvenance {
  model_version: string;
  config_version: string;
  performance_profile_id: string | null;
  weather_source: string | null;
  sources: string[];
}

export interface AMANSlot {
  time: string;
  runway_group_id: string;
  sequence: number;
  revision: number;
  reason: string;
}

export interface AMANETAReview {
  status: string;
  created_at: string;
  deadline_at: string;
  resolved_at: string | null;
  actor: string | null;
  note: string | null;
  initial_baseline_teta: string;
  calculated_operational_teta: string;
  selected_teta: string;
  manual_teta: string | null;
}

export interface AMANQueueOffer {
  callsign: string;
  runway_group_id: string;
  candidate_slot: AMANSlot;
  queue_position: number;
  expires_at: string;
  airport_revision: number;
  reason: string;
}

export interface AMANRunwayGroup {
  scheduled_rates?: {effective_at: string; arrivals_per_hour: number}[];
  id: string;
  selected?: boolean;
  selection_schedule?: string[];
  selection_conflict?: string;
  active_rate_per_hour?: number;
  rate_effective_at?: string;
  /** Backend-normalized, canonical [start,end) unions. */
  gaps?: AMANRunwayGap[];
  closures?: AMANRunwayClosure[];
  capacity_reservations?: AMANCapacityReservation[];
}

export interface AMANCapacityReservation {id: string; start: string; end: string; label: string; created_at: string; created_by: string}

export interface AMANRunwayGap {
  id: string;
  start: string;
  end: string;
  label: string;
  created_at: string;
  created_by: string;
}

export interface AMANRunwayClosure { id: string; start: string; end: string | null; reason: string; created_at: string; created_by: string }

export interface AMANTechnicalHealth {
  status: AMANHealthStatus;
  ready: boolean;
  blocked_reasons: string[];
  /** Source-neutral readiness; absent on older V1 servers. */
  observation_source?: AMANComponentHealth;
  /** Compatibility mirror of observation_source, not a promise of VATSIM use. */
  vatsim: AMANComponentHealth;
  navigation: AMANComponentHealth;
  weather: AMANComponentHealth;
  repository: AMANComponentHealth;
  predictor: AMANComponentHealth;
  replay_validation: AMANComponentHealth;
}

export interface AMANComponentHealth {
  status: AMANHealthStatus;
  reason: string | null;
  updated_at: string | null;
  age_seconds: number | null;
}

export interface AMANCommandRejectedEvent {
  type: "aman.command_rejected";
  version: typeof AMAN_WIRE_VERSION;
  data: AMANCommandRejection;
}

export interface AMANCommandRejection {
  command_id: string;
  code: string;
  message: string;
  current_revision: number;
  retryable: boolean;
  command_type?: AMANCommandType;
}

export type AMANCommandType =
  | "aman.rebuild_arrival_sequence"
  | "aman.insert_flight_after"
  | "aman.move_flight"
  | "aman.swap_flights"
  | "aman.lock_flight"
  | "aman.unlock_flight"
  | "aman.expedite_flight"
  | "aman.desequence_flight"
  | "aman.resume_flight"
  | "aman.remove_flight"
  | "aman.set_holding_eat_writeback"
  | "aman.set_wake_spacing"
  | "aman.set_rate"
  | "aman.select_runway_group"
  | "aman.set_active_runway_groups"
  | "aman.accept_teta"
  | "aman.keep_fpl_eta"
  | "aman.set_manual_eta"
  | "aman.reset_teta_override"
  | "aman.set_manual_feeder_eta"
  | "aman.reset_manual_feeder_eta"
  | "aman.recompute_flight"
  | "aman.change_runway"
  | "aman.report_go_around"
  | "aman.confirm_go_around"
  | "aman.reject_go_around"
  | "aman.create_gap"
  | "aman.remove_gap"
  | "aman.create_runway_closure"
  | "aman.remove_runway_closure"
  | "aman.create_capacity_reservation"
  | "aman.remove_capacity_reservation"
  | "aman.place_flight_at_time"
  | "aman.submit_coordination_request"
  | "aman.accept_coordination_request"
  | "aman.reject_coordination_request";

export interface AMANCommandMeta {
  command_id: string;
  expected_revision: number;
}

export type AMANRelativeMove = {callsign: string} & ({before_callsign: string} | {after_callsign: string});

export type AMANCommandIntent =
  | {type: "aman.rebuild_arrival_sequence"}
  | {type: "aman.insert_flight_after"; callsign: string; after_callsign: string; star_family?: string}
  | ({type: "aman.move_flight"; runway_group_id: string; additional_moves?: AMANRelativeMove[]} & AMANRelativeMove)
  | {type: "aman.swap_flights"; callsign: string; other_callsign: string}
  | {type: "aman.lock_flight" | "aman.unlock_flight" | "aman.expedite_flight" | "aman.desequence_flight" | "aman.resume_flight" | "aman.remove_flight" | "aman.accept_teta" | "aman.keep_fpl_eta" | "aman.reset_teta_override"; callsign: string}
  | {type: "aman.set_holding_eat_writeback"; enabled: boolean}
  | {type: "aman.set_wake_spacing"; changes: {leader: string; follower: string; seconds: number}[]}
  | {type: "aman.set_rate"; runway_group_id: string; arrivals_per_hour: number; effective_at: string}
  | {type: "aman.select_runway_group"; runway_group_id: string; effective_at: string}
  | {type: "aman.set_active_runway_groups"; runway_group_ids: string[]}
  | {type: "aman.set_manual_eta"; callsign: string; manual_eta: string}
  | {type: "aman.set_manual_feeder_eta"; callsign: string; feeder_eta: string}
  | {type: "aman.reset_manual_feeder_eta"; callsign: string}
  | {type: "aman.recompute_flight"; callsign: string}
  | {type: "aman.change_runway"; callsign: string; runway_group_id: string}
  | {type: "aman.report_go_around"; callsign: string; detected_at: string}
  | {type: "aman.confirm_go_around" | "aman.reject_go_around"; callsign: string; episode_id: string}
  | ({type: "aman.create_gap"; runway_group_id: string; start: string; label: string} & ({end: string; slot_count?: never} | {slot_count: number; end?: never}))
  | {type: "aman.remove_gap"; runway_group_id: string; gap_id: string}
  | ({type: "aman.create_runway_closure"; runway_group_id: string; end?: string; reason: string} & ({start: string; after_callsign?: never} | {after_callsign: string; start?: never}))
  | {type: "aman.remove_runway_closure"; runway_group_id: string; closure_id: string; reason: string}
  | {type: "aman.create_capacity_reservation"; runway_group_id: string; after_callsign: string; label?: string; reason: string}
  | {type: "aman.remove_capacity_reservation"; runway_group_id: string; reservation_id: string; reason: string}
  | {type: "aman.place_flight_at_time"; callsign: string; runway_group_id: string; slot_time: string; allow_gap: boolean}
  | {type: "aman.accept_coordination_request" | "aman.reject_coordination_request"; request_id: string; reason?: string}
  | ({type: "aman.submit_coordination_request"; callsign: string} & (
      {kind: "route_direct"; route?: string; direct_to?: string; requested?: never}
      | {kind: "speed"; requested: string; route?: never; direct_to?: never}
    ));

export type AMANCommandMessage = AMANCommandIntent extends infer Intent
  ? Intent extends {type: AMANCommandType}
    ? {
        type: Intent["type"];
        version: typeof AMAN_WIRE_VERSION;
        data: AMANCommandMeta & Omit<Intent, "type">;
      }
    : never
  : never;

export interface AMANPendingCommand {
  command_id: string;
  type: AMANCommandType;
  expected_revision: number;
  callsign?: string;
  runway_group_id?: string;
  runway_group_ids?: string[];
  arrivals_per_hour?: number;
  effective_at?: string;
}

export type AMANConnectionState = "connected" | "disconnected";

export type AMANMutationBlockReason =
  | "no_state"
  | "disconnected"
  | "observer"
  | "unauthorized"
  | "not_authoritative"
  | "not_ready";

export const amanMutationBlockLabels: Record<AMANMutationBlockReason, string> = {
  no_state: "waiting for AMAN state", disconnected: "disconnected", observer: "observer session",
  unauthorized: "FMP authority is required", not_authoritative: "AMAN is not authoritative", not_ready: "AMAN is technically degraded",
};

export interface AMANMutationGateInput {
  state: AMANState | null;
  connection_state: AMANConnectionState;
  read_only: boolean;
  has_fmp_authority: boolean;
}

export function getAMANMutationBlockReason(input: AMANMutationGateInput): AMANMutationBlockReason | null {
  if (input.state === null) return "no_state";
  if (input.connection_state !== "connected") return "disconnected";
  if (input.read_only) return "observer";
  if (!input.has_fmp_authority) return "unauthorized";
  if (!input.state.authoritative || input.state.effective_mode !== "authoritative") return "not_authoritative";
  if (!input.state.technical_health.ready) return "not_ready";
  return null;
}

export function createAMANCommand(intent: AMANCommandIntent, meta: AMANCommandMeta): AMANCommandMessage {
  const {type, ...fields} = intent;
  return {
    type,
    version: AMAN_WIRE_VERSION,
    data: {...meta, ...fields},
  } as AMANCommandMessage;
}

export type AMANPresentationStatus = "empty" | "ready" | "degraded";

export interface AMANReplacementResult {
  state: AMANState | null;
  status: AMANPresentationStatus;
  error: string | null;
  accepted: boolean;
}

const effectiveModes = new Set<AMANEffectiveMode>(["disabled", "shadow", "read_only", "authoritative", "blocked"]);
const lifecycleStates = new Set<AMANLifecycleState>(["planned", "airborne", "unstable", "stable", "landed", "go_around", "removed"]);
const sequenceDispositions = new Set<AMANSequenceDisposition>(["active", "desequenced"]);
const dataStatuses = new Set<AMANDataStatus>(["fresh", "stale", "disconnected"]);
const freezeReasons = new Set<AMANFreezeReason>(["none", "superstable", "tma", "manual"]);
const confidences = new Set<AMANConfidence>(["unknown", "low", "medium", "high"]);
const feederETASources = new Set<AMANFeederETASource>(["route", "holding", "manual", "passed"]);
const healthStatuses = new Set<AMANHealthStatus>(["disabled", "ready", "degraded", "unavailable"]);
const routeFactStates = new Set(["active", "cleared", "expired"]);
const trafficStatuses = new Set<AMANTrafficStatus>(["ready", "degraded", "disconnected"]);
const trafficAlerts = new Set<AMANTrafficAlert>(["none", "yellow", "red"]);
const trafficSources = new Set<AMANTrafficTimingSource>(["aman", "vatsim_planned", "vatsim_airborne", "airborne_position"]);
const warningSources = new Set<AMANWarningSource>(["technical_health", "sequence", "traffic_prediction"]);
const warningSeverities = new Set<AMANWarningSeverity>(["error", "warning"]);

const isObject = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
const isString = (value: unknown): value is string => typeof value === "string";
const isNullableString = (value: unknown): value is string | null => value === null || isString(value);
const isIdentity = (value: unknown): value is string => isString(value) && value !== "" && value.trim() === value;
const isNullableIdentity = (value: unknown): value is string | null => value === null || isIdentity(value);
const isOptionalNullableIdentity = (value: unknown): value is string | null | undefined => value === undefined || isNullableIdentity(value);
const isFiniteNumber = (value: unknown): value is number => typeof value === "number" && Number.isFinite(value);
const isNonNegativeInteger = (value: unknown): value is number => Number.isSafeInteger(value) && Number(value) >= 0;
const isNullableFiniteNumber = (value: unknown): value is number | null => value === null || isFiniteNumber(value);
const isStringArray = (value: unknown): value is string[] => Array.isArray(value) && value.every(isString);
const isTimestamp = (value: unknown): value is string => isString(value) && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/.test(value);
const isNullableTimestamp = (value: unknown): value is string | null => value === null || isTimestamp(value);
const isOptionalNullableTimestamp = (value: unknown): value is string | null | undefined => value === undefined || isNullableTimestamp(value);
const isOptionalIdentity = (value: unknown): value is string | undefined => value === undefined || isIdentity(value);

function hasValidFeederETA(value: Record<string, unknown>): boolean {
  if (value.feeder_fix_eta === undefined && value.feeder_fix_eta_source === undefined && value.feeder_fix_passed === undefined) return true;
  if (!isOptionalNullableTimestamp(value.feeder_fix_eta) || !isString(value.feeder_fix_eta_source)
    || !feederETASources.has(value.feeder_fix_eta_source as AMANFeederETASource) || typeof value.feeder_fix_passed !== "boolean") return false;
  return value.feeder_fix_passed
    ? value.feeder_fix_eta_source === "passed" && value.feeder_fix_eta == null
    : value.feeder_fix_eta_source !== "passed" && isTimestamp(value.feeder_fix_eta);
}

function isSlot(value: unknown): value is AMANSlot {
  return isObject(value) && isTimestamp(value.time) && isString(value.runway_group_id)
    && isNonNegativeInteger(value.sequence) && isNonNegativeInteger(value.revision) && isString(value.reason);
}

function isRouteFact(value: unknown): value is AMANRouteFact {
  return isObject(value) && isString(value.id) && isString(value.fix) && isTimestamp(value.observed_at)
	&& isString(value.state) && routeFactStates.has(value.state)
	&& (value.state === "cleared" ? value.fix === "" : isIdentity(value.fix));
}

function isProvenance(value: unknown): value is AMANProvenance {
  return isObject(value) && isString(value.model_version) && isString(value.config_version)
    && isNullableString(value.performance_profile_id) && isNullableString(value.weather_source) && isStringArray(value.sources);
}

function isETAReview(value: unknown): value is AMANETAReview {
  return isObject(value) && isString(value.status) && isTimestamp(value.created_at) && isTimestamp(value.deadline_at)
    && isNullableTimestamp(value.resolved_at) && isNullableString(value.actor) && isNullableString(value.note)
    && isTimestamp(value.initial_baseline_teta) && isTimestamp(value.calculated_operational_teta)
    && isTimestamp(value.selected_teta) && isNullableTimestamp(value.manual_teta);
}

function isQueueOffer(value: unknown): value is AMANQueueOffer {
  return isObject(value) && isString(value.callsign) && isString(value.runway_group_id) && isSlot(value.candidate_slot)
    && isNonNegativeInteger(value.queue_position) && isTimestamp(value.expires_at)
    && isNonNegativeInteger(value.airport_revision) && isString(value.reason);
}

function isGoAroundConfirmation(value: unknown): value is AMANGoAroundConfirmation {
  return isObject(value) && isString(value.episode_id) && value.episode_id !== "" && isString(value.reason)
    && isTimestamp(value.detected_at) && Array.isArray(value.evidence_times) && value.evidence_times.length > 0
    && value.evidence_times.every(isTimestamp) && (value.status === "pending" || value.status === "confirmed" || value.status === "rejected")
    && isNullableTimestamp(value.decided_at) && isNullableString(value.decided_by)
    && (value.resulting_revision === null || isNonNegativeInteger(value.resulting_revision));
}

function isOptionalFeederEAT(value: unknown): value is AMANFeederEAT | null | undefined {
  return value === undefined || value === null || (isObject(value) && isIdentity(value.fix) && isTimestamp(value.time));
}

function isFlight(value: unknown): value is AMANFlight {
  return isObject(value) && isString(value.callsign) && value.callsign !== "" && isString(value.callsign)
    && (value.aircraft_type === undefined || isIdentity(value.aircraft_type))
    && (value.wake_category === undefined || isIdentity(value.wake_category))
    && (value.cleared_altitude === undefined || (isNonNegativeInteger(value.cleared_altitude) && value.cleared_altitude > 0))
    && isString(value.lifecycle_state) && lifecycleStates.has(value.lifecycle_state as AMANLifecycleState)
    && (value.lifecycle_reason === undefined || (isString(value.lifecycle_reason) && lifecycleReasons.has(value.lifecycle_reason)))
    && (value.sequence_disposition === undefined || (isString(value.sequence_disposition) && sequenceDispositions.has(value.sequence_disposition as AMANSequenceDisposition)))
    && (value.expedited === undefined || typeof value.expedited === "boolean")
    && isString(value.data_status) && dataStatuses.has(value.data_status as AMANDataStatus)
    && isNullableString(value.runway_group_id) && isNullableString(value.feeder) && isNullableString(value.star)
    && (value.surveillance_fresh === undefined || typeof value.surveillance_fresh === "boolean")
    && (value.star_selection_required === undefined || typeof value.star_selection_required === "boolean")
    && (value.basic_estimate === undefined || typeof value.basic_estimate === "boolean")
    && (value.prediction_reason === undefined || isString(value.prediction_reason))
    && (value.controller_star_family === undefined || isIdentity(value.controller_star_family))
    && (value.assigned_star === undefined || isIdentity(value.assigned_star))
    && isOptionalNullableIdentity(value.star_family) && isOptionalNullableIdentity(value.feeder_fix) && isNullableIdentity(value.holding_fix)
    && hasValidFeederETA(value)
    && (value.holding_started_at === undefined || isTimestamp(value.holding_started_at))
    && (value.holding_start_source === undefined || ["fix_crossing", "near_fix", "estimated_detection"].includes(String(value.holding_start_source)))
    && (value.holding_elapsed_seconds === undefined || isNonNegativeInteger(value.holding_elapsed_seconds))
    && isNullableTimestamp(value.holding_fix_eta) && isNullableTimestamp(value.holding_entry_time) && isNullableTimestamp(value.approach_release_time)
    && isOptionalFeederEAT(value.feeder_eat)
    && (value.additional_approach_seconds === undefined || isNonNegativeInteger(value.additional_approach_seconds))
    && isNullableFiniteNumber(value.expected_holding_seconds) && isNullableFiniteNumber(value.post_holding_transit_seconds) && (value.route_fact === null || isRouteFact(value.route_fact))
    && isNullableTimestamp(value.raw_teta) && isNullableTimestamp(value.operational_teta)
    && isNullableFiniteNumber(value.gain_loss_seconds)
    && (value.guidance_target_time === undefined || isTimestamp(value.guidance_target_time))
    && (value.approach_release_forecast_time === undefined || isTimestamp(value.approach_release_forecast_time))
    && (value.approach_absorption_seconds === undefined || isNonNegativeInteger(value.approach_absorption_seconds))
    && isString(value.freeze_reason)
    && (value.slot_protection_reason === undefined || isIdentity(value.slot_protection_reason))
    && freezeReasons.has(value.freeze_reason as AMANFreezeReason) && isNullableTimestamp(value.frozen_at)
    && (value.confidence === null || (isString(value.confidence) && confidences.has(value.confidence as AMANConfidence)))
    && (value.provenance === null || isProvenance(value.provenance)) && isNullableFiniteNumber(value.input_age_seconds)
    && isNullableString(value.geometry_version) && isNullableString(value.geometry_digest)
    && isNullableFiniteNumber(value.distance_to_go_nm) && (value.slot === null || isSlot(value.slot))
    && (value.order === null || isNonNegativeInteger(value.order)) && (value.eta_review === null || isETAReview(value.eta_review))
    && Array.isArray(value.queue_offers) && value.queue_offers.every(isQueueOffer)
    && (value.go_around_confirmation === null || isGoAroundConfirmation(value.go_around_confirmation))
    && (value.runway_gap_exception === undefined || (isObject(value.runway_gap_exception)
      && isIdentity(value.runway_gap_exception.gap_id) && isIdentity(value.runway_gap_exception.runway_group_id)
      && isTimestamp(value.runway_gap_exception.opportunity) && isIdentity(value.runway_gap_exception.command_id)));
}

function isComponentHealth(value: unknown): value is AMANComponentHealth {
  return isObject(value) && isString(value.status) && healthStatuses.has(value.status as AMANHealthStatus)
    && isNullableString(value.reason) && isNullableTimestamp(value.updated_at) && isNullableFiniteNumber(value.age_seconds);
}

function isTechnicalHealth(value: unknown): value is AMANTechnicalHealth {
  return isObject(value) && isString(value.status) && healthStatuses.has(value.status as AMANHealthStatus)
    && typeof value.ready === "boolean" && isStringArray(value.blocked_reasons) && isComponentHealth(value.vatsim)
    && (value.observation_source === undefined || isComponentHealth(value.observation_source))
    && isComponentHealth(value.navigation) && isComponentHealth(value.weather) && isComponentHealth(value.repository)
    && isComponentHealth(value.predictor) && isComponentHealth(value.replay_validation);
}

function isRunwayGroup(value: unknown): value is AMANRunwayGroup {
  return isObject(value) && isIdentity(value.id)
    && (value.selected === undefined || typeof value.selected === "boolean")
    && (value.selection_schedule === undefined || (Array.isArray(value.selection_schedule) && value.selection_schedule.every(isTimestamp)))
    && (value.selection_conflict === undefined || isString(value.selection_conflict))
    && (value.active_rate_per_hour === undefined || (isNonNegativeInteger(value.active_rate_per_hour) && value.active_rate_per_hour > 0))
    && (value.rate_effective_at === undefined || isTimestamp(value.rate_effective_at))
    && (value.scheduled_rates === undefined || (Array.isArray(value.scheduled_rates) && value.scheduled_rates.every(point =>
      isObject(point) && isTimestamp(point.effective_at) && isNonNegativeInteger(point.arrivals_per_hour) && point.arrivals_per_hour > 0)))
    && (value.gaps === undefined || (Array.isArray(value.gaps) && value.gaps.every((gap) => isObject(gap)
      && isIdentity(gap.id) && isTimestamp(gap.start) && isTimestamp(gap.end) && Date.parse(gap.start) < Date.parse(gap.end)
      && isIdentity(gap.label) && isTimestamp(gap.created_at) && isIdentity(gap.created_by))))
    && (value.capacity_reservations === undefined || (Array.isArray(value.capacity_reservations) && value.capacity_reservations.every((item) => isObject(item)
      && isIdentity(item.id) && isTimestamp(item.start) && isTimestamp(item.end) && Date.parse(item.start) < Date.parse(item.end)
      && isIdentity(item.label) && isTimestamp(item.created_at) && isIdentity(item.created_by))));
}

function hasValidActiveRunwayGroups(data: Record<string, unknown>): boolean {
  if (data.active_runway_groups === undefined) return true;
  if (!Array.isArray(data.active_runway_groups) || data.active_runway_groups.length === 0
    || !Array.isArray(data.runway_groups)) return false;
  const configured = new Set(data.runway_groups.map((group) => isObject(group) ? group.id : undefined));
  const active = new Set<string>();
  for (const id of data.active_runway_groups) {
    if (!isIdentity(id) || active.has(id) || !configured.has(id)) return false;
    active.add(id);
  }
  return data.runway_groups.every((group) => !isObject(group) || group.selected !== true || active.has(group.id as string));
}

function isHeaderWind(value: unknown): value is AMANHeaderWind {
  return isObject(value) && isNonNegativeInteger(value.surface_direction_degrees) && value.surface_direction_degrees < 360
    && isNonNegativeInteger(value.surface_speed_knots) && isNonNegativeInteger(value.direction_10000_degrees)
    && value.direction_10000_degrees < 360 && isNonNegativeInteger(value.speed_10000_knots)
    && isTimestamp(value.observed_at) && isIdentity(value.source);
}

function isReleaseBuffer(value: unknown): value is AMANReleaseBuffer {
  return isObject(value) && ["ready", "degraded", "disabled"].includes(value.status as string)
    && [value.target, value.in_approach, value.reserved, value.incoming, value.projected, value.unknown].every(isNonNegativeInteger)
    && (value.blocked_reasons === undefined || isStringArray(value.blocked_reasons))
    && (value.unknown_callsigns === undefined || isStringArray(value.unknown_callsigns))
    && (value.target as number) > 0
    && value.projected === (value.in_approach as number) + (value.reserved as number) + (value.incoming as number);
}

function hasValidHeader(data: Record<string, unknown>): boolean {
  if (data.header === undefined) return true;
  if (!isObject(data.header) || !Array.isArray(data.header.active_runway_groups)
    || !isObject(data.header.readiness) || !isObject(data.header.traffic_summary)) return false;
  const header = data.header as Record<string, unknown>;
  const headerRunways = header.active_runway_groups as unknown[];
  const activeIDs = data.active_runway_groups as string[] | undefined;
  const expectedGroups = (data.runway_groups as AMANRunwayGroup[])
    .filter((group) => activeIDs === undefined ? group.selected === true : activeIDs.includes(group.id));
  const runwaysValid = headerRunways.every((group, index) => isObject(group)
    && group.id === expectedGroups[index]?.id && group.active_rate_per_hour === (expectedGroups[index]?.active_rate_per_hour ?? null)
    && group.rate_effective_at === (expectedGroups[index]?.rate_effective_at ?? null)
    && (group.active_rate_per_hour === null
      || (isNonNegativeInteger(group.active_rate_per_hour) && group.active_rate_per_hour > 0))
    && isNullableTimestamp(group.rate_effective_at));
  const readiness = header.readiness as Record<string, unknown>;
  const traffic = header.traffic_summary as Record<string, unknown>;
  return runwaysValid && headerRunways.length === expectedGroups.length
    && isString(readiness.status) && healthStatuses.has(readiness.status as AMANHealthStatus)
    && readiness.status === (data.technical_health as AMANTechnicalHealth).status
    && readiness.ready === (data.technical_health as AMANTechnicalHealth).ready
    && isStringArray(readiness.blocked_reasons)
    && JSON.stringify(readiness.blocked_reasons) === JSON.stringify((data.technical_health as AMANTechnicalHealth).blocked_reasons)
    && isString(traffic.status) && trafficStatuses.has(traffic.status as AMANTrafficStatus)
    && (data.traffic_prediction === undefined || traffic.status === (data.traffic_prediction as AMANTrafficPrediction).status)
    && isNonNegativeInteger(traffic.tma_above_1500_feet_count) && isNonNegativeInteger(traffic.maestro_horizon_count)
    && (header.release_buffer === undefined || isReleaseBuffer(header.release_buffer))
    && (header.wind === null || isHeaderWind(header.wind));
}

function isTimelineConfiguration(value: unknown): value is AMANTimelineConfiguration {
  if (!isObject(value) || !isIdentity(value.version) || !Array.isArray(value.mappings) || value.mappings.length === 0) return false;
  const families = new Set<string>();
  let previousID = 0;
  return value.mappings.every((mapping) => {
    if (!isObject(mapping) || !Number.isSafeInteger(mapping.id) || Number(mapping.id) <= previousID
      || !isNullableIdentity(mapping.left) || !isNullableIdentity(mapping.right)
      || (mapping.left === null && mapping.right === null)) return false;
    previousID = Number(mapping.id);
    for (const family of [mapping.left, mapping.right]) {
      if (family === null) continue;
      if (families.has(family)) return false;
      families.add(family);
    }
    return true;
  });
}

function isTrafficPrediction(value: unknown): value is AMANTrafficPrediction {
  if (!isObject(value) || !isTimestamp(value.generated_at) || !isTimestamp(value.range_start) || !isTimestamp(value.range_end)
    || value.bucket_minutes !== 15 || !isString(value.source_status) || !dataStatuses.has(value.source_status as AMANDataStatus)
    || !isString(value.status) || !trafficStatuses.has(value.status as AMANTrafficStatus)
    || !isStringArray(value.degraded_reasons) || !Array.isArray(value.buckets) || value.buckets.length !== 12) return false;
  const rangeStart = value.range_start;
  return value.buckets.every((bucket, index) => {
    if (!isObject(bucket) || !isTimestamp(bucket.start) || !isTimestamp(bucket.end)
      || !isNonNegativeInteger(bucket.planned_count) || !isNonNegativeInteger(bucket.airborne_count)
      || !isNonNegativeInteger(bucket.count) || bucket.count !== bucket.planned_count + bucket.airborne_count
      || !isNonNegativeInteger(bucket.load_factor) || bucket.load_factor !== bucket.count * 4
      || typeof bucket.bucket_high !== "boolean" || typeof bucket.window_high !== "boolean"
      || !isString(bucket.alert) || !trafficAlerts.has(bucket.alert as AMANTrafficAlert) || !Array.isArray(bucket.flights)) return false;
    const expectedStart = Date.parse(rangeStart) + index * 15 * 60_000;
    if (Date.parse(bucket.start) !== expectedStart || Date.parse(bucket.end) !== expectedStart + 15 * 60_000) return false;
    const rate = bucket.selected_rate;
    if (rate !== null && (!isObject(rate) || !isString(rate.runway_group_id) || !isNonNegativeInteger(rate.arrivals_per_hour)
      || rate.arrivals_per_hour === 0 || !isTimestamp(rate.effective_at))) return false;
    return bucket.flights.every((flight) => isObject(flight) && isString(flight.callsign) && isString(flight.callsign)
      && typeof flight.airborne === "boolean" && isTimestamp(flight.landing_at) && isString(flight.timing_source)
      && trafficSources.has(flight.timing_source as AMANTrafficTimingSource) && isString(flight.data_status)
      && dataStatuses.has(flight.data_status as AMANDataStatus));
  }) && Date.parse(value.range_end) === Date.parse(value.range_start) + 3 * 60 * 60_000;
}

function isHoldingEntry(value: unknown): value is AMANHoldingEntry {
  return isObject(value) && isString(value.callsign) && value.callsign.length > 0
    && isString(value.callsign) && isString(value.holding) && value.holding.length > 0
    && isOptionalFeederEAT(value.feeder_eat)
    && isNullableTimestamp(value.eat) && isNullableFiniteNumber(value.cleared_altitude)
    && isString(value.source_status) && dataStatuses.has(value.source_status as AMANDataStatus)
    && isTimestamp(value.observed_at);
}

function warningIdentity(warning: AMANWarning): string {
  const optional = (value: string | undefined) => value === undefined ? "-" : JSON.stringify(value);
  return `warning:${[
    JSON.stringify(warning.source), optional(warning.component), JSON.stringify(warning.code),
    optional(warning.runway_group_id), optional(warning.callsign), optional(warning.related_callsign),
  ].join("/")}`;
}

function hasValidWarningScope(warning: AMANWarning): boolean {
  if (warning.source === "traffic_prediction") {
    // Flight prediction diagnostics share the replacement with airport-wide
    // TMT warnings. A runway inference also identifies the forecast runway.
    if (warning.component === "prediction") {
      return warning.severity === "warning" && warning.callsign !== undefined && warning.related_callsign === undefined
        && (warning.code === "prediction_unreliable" && warning.runway_group_id === undefined
          || warning.code === "star_runway_inferred" && warning.runway_group_id !== undefined);
    }
    return warning.component === "traffic_prediction" && warning.runway_group_id === undefined && warning.related_callsign === undefined;
  }
  if (warning.source === "technical_health") {
    return warning.runway_group_id === undefined && warning.callsign === undefined && warning.related_callsign === undefined;
  }

  if (warning.source === "sequence" && warning.component === "holding_release") {
    return warning.callsign !== undefined && warning.runway_group_id === undefined
      && (warning.code === "holding_release_unavailable" && warning.related_callsign === undefined
        || warning.code === "holding_release_order_conflict" && warning.related_callsign !== undefined);
  }
  return warning.component === undefined && warning.runway_group_id !== undefined
    && warning.callsign !== undefined && warning.related_callsign !== undefined;
}

function hasValidWarnings(value: unknown): value is AMANWarning[] {
  if (!Array.isArray(value)) return false;
  return value.every((warning) => {
    if (!isObject(warning) || !isIdentity(warning.id)
      || !isString(warning.source) || !warningSources.has(warning.source as AMANWarningSource)
      || !isString(warning.severity) || !warningSeverities.has(warning.severity as AMANWarningSeverity)
      || !isIdentity(warning.code) || !isOptionalIdentity(warning.component)
      || !isOptionalIdentity(warning.runway_group_id) || !isOptionalIdentity(warning.callsign)
      || !isOptionalIdentity(warning.related_callsign) || !isIdentity(warning.message)) return false;
    const typed = warning as unknown as AMANWarning;
    if (!hasValidWarningScope(typed) || typed.id !== warningIdentity(typed)) return false;
    return true;
  });
}

function hasValidCoordinationRequests(value: unknown): value is AMANCoordinationRequest[] {
  return Array.isArray(value) && value.every((request) => isObject(request) && isIdentity(request.id)
    && isIdentity(request.callsign) && isString(request.recipient_controller)
    && (request.recipient_status === "assigned" ? isIdentity(request.recipient_controller) : request.recipient_status === "unassigned" && request.recipient_controller === "")
    && (request.kind === "route_direct" || request.kind === "speed")
    && ["pending", "accepted", "rejected", "superseded", "expired"].includes(String(request.state))
    && isObject(request.payload) && isTimestamp(request.created_at) && isTimestamp(request.updated_at)
    && (request.supersedes === undefined || isIdentity(request.supersedes))
	&& (request.superseded_by === undefined || isIdentity(request.superseded_by))
	&& (request.clearance === undefined || request.state === "accepted" && isObject(request.clearance) && isIdentity(request.clearance.fact_id)
	  && request.clearance.kind === request.kind && isIdentity(request.clearance.value)
	  && isIdentity(request.clearance.issuer) && isTimestamp(request.clearance.observed_at) && request.clearance.observed_at >= request.updated_at));
}

export function isAMANCoordinationStateEvent(value: unknown): value is AMANCoordinationStateEvent {
  return isObject(value) && value.type === "aman.coordination_state" && value.version === AMAN_WIRE_VERSION
    && isNonNegativeInteger(value.revision) && hasValidCoordinationRequests(value.requests);
}

export function isAMANFMPAuthorityEvent(value: unknown): value is AMANFMPAuthorityEvent {
  if (!isObject(value) || value.type !== "aman.fmp_authority" || value.version !== AMAN_WIRE_VERSION || !isObject(value.data)) return false;
  const data = value.data;
  return typeof data.has_fmp_authority === "boolean" && typeof data.forced === "boolean" && typeof data.fmp_online === "boolean"
    && typeof data.can_force === "boolean" && (data.forced_holder === null || typeof data.forced_holder === "string")
    && Array.isArray(data.controller_sequencing_families) && data.controller_sequencing_families.every(family => typeof family === "string");
}

export function isAMANForcedFMPResultEvent(value: unknown): value is AMANForcedFMPResultEvent {
  return isObject(value) && value.type === "aman.forced_fmp_result" && value.version === AMAN_WIRE_VERSION
    && isObject(value.data) && typeof value.data.command_id === "string" && value.data.command_id !== "";
}

function isWakeSpacing(value: unknown): value is AMANWakeSpacing {
  if (!isObject(value) || value.categories !== "LMHJ" || !isNonNegativeInteger(value.max_seconds)) return false;
  const size = value.categories.length;
  return [value.seconds, value.defaults].every(matrix => Array.isArray(matrix) && matrix.length === size
    && matrix.every(row => Array.isArray(row) && row.length === size
      && row.every(seconds => isNonNegativeInteger(seconds) && seconds <= Number(value.max_seconds))));
}

export function isAMANStateEvent(value: unknown): value is AMANStateEvent {
  if (!isObject(value) || value.type !== "aman.state" || value.version !== AMAN_WIRE_VERSION || !isObject(value.data)) return false;
  const data = value.data;
  return isString(data.airport) && data.airport.length === 4 && isNonNegativeInteger(data.revision)
    && (data.session_id === undefined || (isNonNegativeInteger(data.session_id) && data.session_id > 0))
    && isTimestamp(data.generated_at) && isString(data.policy_version) && isString(data.effective_mode)
    && (data.wake_spacing === undefined || isWakeSpacing(data.wake_spacing))
    && (data.holding_eat_writeback_enabled === undefined || typeof data.holding_eat_writeback_enabled === "boolean")
    && (data.holding_eat_writeback_available === undefined || typeof data.holding_eat_writeback_available === "boolean")
    && effectiveModes.has(data.effective_mode as AMANEffectiveMode) && typeof data.authoritative === "boolean"
    && Array.isArray(data.flights) && data.flights.every(isFlight)
    && Array.isArray(data.runway_groups) && data.runway_groups.every(isRunwayGroup)
    && hasValidActiveRunwayGroups(data)
    && (data.insertion_star_families === undefined || isObject(data.insertion_star_families) && Object.values(data.insertion_star_families).every(value => Array.isArray(value) && value.every(isIdentity)))
    && (data.timeline_configuration === undefined || isTimelineConfiguration(data.timeline_configuration))
    && (data.traffic_prediction === undefined || isTrafficPrediction(data.traffic_prediction))
    && isTechnicalHealth(data.technical_health)
    && hasValidHeader(data)
    && (data.holding_information === undefined || (Array.isArray(data.holding_information) && data.holding_information.every(isHoldingEntry)))
    && (data.warnings === undefined || hasValidWarnings(data.warnings))
    && (data.coordination_requests === undefined || hasValidCoordinationRequests(data.coordination_requests))
    && (data.coordination_revision === undefined || isNonNegativeInteger(data.coordination_revision));
}

// Warnings are diagnostic metadata. Validate the operational replacement first
// and isolate unreadable warnings rather than discarding valid flight timings.
// isAMANStateEvent remains strict so producer/consumer contract checks still fail.
function withUsableAMANWarnings(value: unknown): AMANStateEvent | null {
  if (!isObject(value) || !isObject(value.data)) return null;
  const candidate: unknown = {...value, data: {...value.data, warnings: []}};
  if (!isAMANStateEvent(candidate)) return null;
  const usable = Array.isArray(value.data.warnings)
    ? value.data.warnings.filter((warning): warning is AMANWarning => hasValidWarnings([warning]))
    : [];
  const notice: AMANWarning = {
    id: "", source: "technical_health", component: "warning_snapshot", severity: "warning",
    code: "warning_snapshot_unavailable",
    message: "Some AMAN warnings are unavailable. Valid flight timings remain displayed.",
  };
  notice.id = warningIdentity(notice);
  candidate.data.warnings = [...usable, notice];
  return candidate;
}

export function replaceAMANState(current: AMANState | null, input: unknown): AMANReplacementResult {
  const event = isAMANStateEvent(input) ? input : withUsableAMANWarnings(input);
  if (event === null) {
    return {state: null, status: "degraded", error: "invalid_aman_state", accepted: false};
  }
  if (current !== null && current.session_id === event.data.session_id && (event.data.revision < current.revision ||
    event.data.revision === current.revision && Date.parse(event.data.generated_at) <= Date.parse(current.generated_at))) {
    return {state: current, status: presentationStatus(current), error: null, accepted: false};
  }
  const state = structuredClone(event.data);
  const active = new Set(state.active_runway_groups
    ?? state.runway_groups.filter((group) => group.selected).map((group) => group.id));
  state.active_runway_groups = state.runway_groups.filter((group) => active.has(group.id)).map((group) => group.id);
  return {state, status: presentationStatus(state), error: null, accepted: true};
}

export function getActiveAMANRunwayGroups(state: AMANState): AMANRunwayGroup[] {
  const active = new Set(state.active_runway_groups
    ?? state.runway_groups.filter((group) => group.selected).map((group) => group.id));
  return state.runway_groups.filter((group) => active.has(group.id));
}

export function isExcludedAMANFlight(flight: AMANFlight): boolean {
  return flight.lifecycle_state === "removed"
    ? flight.lifecycle_reason === "manual_removal"
    : flight.lifecycle_state !== "landed" && flight.sequence_disposition === "desequenced";
}

export function canInsertAMANFlight(flight: AMANFlight | null): boolean {
  return flight !== null && (flight.surveillance_fresh ?? flight.data_status === "fresh")
    && ["airborne", "unstable", "stable", "go_around"].includes(flight.lifecycle_state)
    && flight.sequence_disposition !== "desequenced" && !flight.expedited;
}

export function isUnslottedAMANFlight(flight: AMANFlight): boolean {
  return !flight.slot && ["airborne", "unstable", "stable", "go_around"].includes(flight.lifecycle_state)
    && flight.sequence_disposition !== "desequenced" && !flight.expedited;
}

export function canSwapAMANFlight(flight: AMANFlight | null): flight is AMANFlight {
  return getAMANSwapBlockReason(flight) === null;
}

/** Keep the explanation and eligibility check together so a disabled swap always has a reason. */
export function getAMANSwapBlockReason(flight: AMANFlight | null, mutationBlockReason: AMANMutationBlockReason | null = null): string | null {
  if (mutationBlockReason !== null) {
    const messages: Record<AMANMutationBlockReason, string> = {
      no_state: "Current AMAN state is unavailable.",
      disconnected: "AMAN is disconnected. Reconnect to change the sequence.",
      observer: "Observer mode cannot change the sequence.",
      unauthorized: "FMP authority is required to change the sequence.",
      not_authoritative: "AMAN must be in authoritative mode to change the sequence.",
      not_ready: "AMAN is not ready for sequence changes.",
    };
    return messages[mutationBlockReason];
  }
  if (flight === null) return "This aircraft is no longer available in AMAN.";
  if (flight.freeze_reason === "manual") return "A manual freeze protects this aircraft. Release the manual freeze in FMP controls to swap it.";
  if (flight.freeze_reason === "tma") return "A TMA freeze protects this aircraft from sequence changes.";
  if (flight.expedited) return "This aircraft is expedited and outside the sequence. Resume sequencing to swap it.";
  if ((flight.sequence_disposition ?? "active") !== "active") return "This aircraft is de-sequenced. Resume sequencing to swap it.";
  if (!flight.slot) return "This aircraft has no assigned sequence slot.";
  if (!flight.star_family) return "This aircraft has no selected STAR family.";
  if (!flight.runway_group_id) return "This aircraft has no selected runway group.";
  if (flight.freeze_reason !== "none" && flight.freeze_reason !== "superstable") return "This aircraft's protection status is unavailable.";
  switch (flight.lifecycle_state) {
    case "unstable": case "stable": case "go_around": return null;
    case "airborne": return "This aircraft is airborne but has not entered an eligible sequencing state yet.";
    case "planned": return "This aircraft is still planned and has not entered the arrival sequence.";
    case "landed": return "This aircraft has landed and cannot be swapped.";
    case "removed": return "This aircraft has been removed from AMAN.";
    default: return "This aircraft's arrival state is unavailable.";
  }
}

/** Return only backend-projected header values; operational counts are never reconstructed in React. */
export function getAMANHeaderReadModel(state: AMANState): AMANHeaderReadModel {
  const context = {
    airport: state.airport, generated_at: state.generated_at,
    effective_mode: state.effective_mode, authoritative: state.authoritative,
  };
  if (state.header === undefined) {
    return {
      ...context, availability: "unavailable", active_runway_groups: [], wind: null,
      readiness: {status: "unavailable", ready: false, blocked_reasons: ["header_projection_unavailable"]},
      traffic_summary: {status: "unavailable", tma_above_1500_feet_count: null, maestro_horizon_count: null},
    };
  }
  const degraded = !state.header.readiness.ready;
  return {...context, ...state.header, availability: degraded ? "degraded" : "ready"};
}

function presentationStatus(state: AMANState): AMANPresentationStatus {
  return !state.technical_health.ready && state.technical_health.status !== "disabled"
    ? "degraded"
    : "ready";
}

export function isAMANCommandRejectedEvent(value: unknown): value is AMANCommandRejectedEvent {
  return isObject(value) && value.type === "aman.command_rejected" && value.version === AMAN_WIRE_VERSION
    && isObject(value.data) && isString(value.data.command_id) && value.data.command_id !== ""
    && isString(value.data.code) && isString(value.data.message)
    && isNonNegativeInteger(value.data.current_revision) && typeof value.data.retryable === "boolean";
}

export interface AMANRebuildResult {
  command_id: string;
  revision: number;
  changed: boolean;
  duplicate: boolean;
  publication_status: "published" | "snapshot_required" | "recovery_required";
  release_order: string[];
  diagnostics: Array<{code: string; callsign: string; blocker?: string; message: string}>;
}
export interface AMANArrivalSequenceRebuiltEvent {
  type: "aman.arrival_sequence_rebuilt";
  version: typeof AMAN_WIRE_VERSION;
  data: AMANRebuildResult;
}
export function isAMANArrivalSequenceRebuiltEvent(value: unknown): value is AMANArrivalSequenceRebuiltEvent {
  if (!isObject(value) || value.type !== "aman.arrival_sequence_rebuilt" || value.version !== AMAN_WIRE_VERSION || !isObject(value.data)) return false;
  const d = value.data;
  return isIdentity(d.command_id) && isNonNegativeInteger(d.revision) && typeof d.changed === "boolean" && typeof d.duplicate === "boolean"
    && ["published", "snapshot_required", "recovery_required"].includes(String(d.publication_status))
    && Array.isArray(d.release_order) && d.release_order.every(isIdentity)
    && Array.isArray(d.diagnostics) && d.diagnostics.every((item: unknown) => isObject(item) && isIdentity(item.code) && isIdentity(item.callsign) && isString(item.message) && (item.blocker === undefined || isIdentity(item.blocker)));
}
