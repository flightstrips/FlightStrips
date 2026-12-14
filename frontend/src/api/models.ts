import type {BoardContext, BoardDefinition} from "./sessions";
import type {AMANCommandMessage, AMANForcedFMPMessage} from "./aman";
import type {InboundDeparturesEvent, InboundDeparturesSnapshot} from "./inbound-departures";

export enum EventType {
  FrontendVacsResult = "vacs_result",
  FrontendActionReconciliation = "action_reconciliation",
  FrontendAircraftSelection = "aircraft_selection",
 FrontendConnectedFlightResults = "flight.connected-results",
  FrontendMasterInfo = "master_info",
  FrontendInitial = "initial",
  FrontendFrequencyMessageResult = "frequency_message_result",
  FrontendPrivateMessageResult = "private_message_result",
  FrontendGoAround = "go_around",
  FrontendStripUpdate = "strip_update",
  FrontendControllerOnline = "controller_online",
  FrontendControllerUpdate = "controller_update",
  FrontendControllerOffline = "controller_offline",
  FrontendAssignedSquawk = "assigned_squawk",
  FrontendSquawk = "squawk",
  FrontendRequestedAltitude = "requested_altitude",
  FrontendClearedAltitude = "cleared_altitude",
  FrontendBay = "bay",
  FrontendBulkBay = "bulk_bay",
  FrontendDisconnect = "disconnect",
  FrontendAircraftDisconnect = "aircraft_disconnect",
  FrontendStand = "stand",
  FrontendSetHeading = "set_heading",
  FrontendCommunicationType = "communication_type",
  FrontendOwnersUpdate = "owners_update",
  FrontendLayoutUpdate = "layout_update",
  FrontendBroadcast = "broadcast",
  FrontendCdmData = "cdm_data",
  FrontendInboundDepartures = "inbound_departures",
  FrontendCdmDataBatch = "cdm_data_batch",
  FrontendCdmWait = "cdm_wait",
  FrontendCdmDeicePlatformUpdate = "cdm_deice_platform_update",
  FrontendReleasePoint = "release_point",
  FrontendPdcStateChange = "pdc_state_change",
  FrontendMarked = "marked",
  FrontendCoordinationTransferBroadcast = "coordination_transfer_broadcast",
  FrontendCoordinationAssumeBroadcast = "coordination_assume_broadcast",
  FrontendCoordinationRejectBroadcast = "coordination_reject_broadcast",
  FrontendCoordinationFreeBroadcast = "coordination_free_broadcast",
  FrontendCoordinationForceAssumeResult = "coordination_force_assume_result",
  FrontendRunWayConfiguration = "run_way_configuration",
  FrontendTacticalStripCreated = "tactical_strip_created",
  FrontendTacticalStripDeleted = "tactical_strip_deleted",
  FrontendTacticalStripUpdated = "tactical_strip_updated",
  FrontendTacticalStripMoved = "tactical_strip_moved",
  FrontendMessageReceived = "message_received",
  FrontendAtisUpdate = "atis_update",
  FrontendActionRejected = "action_rejected",
  FrontendAvailableSids = "available_sids",
  FrontendCoordinationTagRequestBroadcast = "coordination_tag_request_broadcast",
  FrontendStandStatusSnapshot = "stand_status_snapshot",
  FrontendStandAssignmentUpdate = "stand_assignment_update",
  FrontendStandAssignmentRemoved = "stand_assignment_removed",
  FrontendStandBlockUpdate = "stand_block_update",
  FrontendAMANState = "aman.state",
  FrontendAMANCommandRejected = "aman.command_rejected",
 FrontendAMANArrivalSequenceRebuilt = "aman.arrival_sequence_rebuilt",
  FrontendAMANCoordinationState = "aman.coordination_state",
  FrontendAMANFMPAuthority = "aman.fmp_authority",
  FrontendAMANForcedFMPResult = "aman.forced_fmp_result",
}

export enum ActionType {
  FrontendVacsRequest = "vacs_request",
  FrontendActionReconciliation = "action_reconciliation",
  FrontendToken = "token",
  FrontendSendFrequencyMessage = "send_frequency_message",
  FrontendMove = "move",
  FrontendGenerateSquawk = "generate_squawk",
  FrontendUpdateStripData = "update_strip_data",
  FrontendUpdateOrder = "update_order",
  FrontendSendMessage = "send_message",
  FrontendAcknowledgeMessage = "acknowledge_message",
  FrontendSendPrivateMessage = "send_private_message",
  FrontendSubmitPrivateMessage = "submit_private_message",
  FrontendCdmReady = "cdm_ready",
  FrontendCdmOffBlock = "cdm_off_block",
  FrontendReleasePoint = "release_point",
  FrontendStartReq = "start_req",
  FrontendMarked = "marked",
  FrontendRunwayClearance = "runway_clearance",
  FrontendRunwayConfirmation = "runway_confirmation",
  FrontendResetRunwayClearance = "reset_runway_clearance",
  FrontendIssuePdcClearanceRequest = "issue_pdc_clearance",
  FrontendRevertToVoiceRequest = "revert_to_voice",
  FrontendCoordinationTransferRequest = "coordination_transfer_request",
  FrontendNextControllerSelect = "next_controller_select",
  FrontendCoordinationAssumeRequest = "coordination_assume_request",
  FrontendCoordinationFreeRequest = "coordination_free_request",
  FrontendCoordinationCancelTransferRequest = "coordination_cancel_transfer_request",
  FrontendCoordinationForceAssumeRequest = "coordination_force_assume_request",
  FrontendCreateTacticalStrip = "create_tactical_strip",
  FrontendDeleteTacticalStrip = "delete_tactical_strip",
  FrontendConfirmTacticalStrip = "confirm_tactical_strip",
  FrontendForceAssumeTacticalStrip = "force_assume_tactical_strip",
  FrontendMarkTacticalStrip = "mark_tactical_strip",
  FrontendStartTacticalTimer = "start_tactical_timer",
  FrontendMoveTacticalStrip = "move_tactical_strip",
  FrontendAcknowledgeUnexpectedChange = "acknowledge_unexpected_change",
  FrontendCoordinationTagRequest = "coordination_tag_request",
  FrontendCoordinationAcceptTagRequest = "coordination_accept_tag_request",
  FrontendCreateManualFPL = "create_manual_fpl",
  FrontendCreateVFRFPL = "create_vfr_fpl",
  FrontendMissedApproach = "missed_approach",
  FrontendUpdateRunwayStatus = "update_runway_status",
  FrontendAcknowledgeValidationStatus = "acknowledge_validation_status",
  FrontendClxOverrideValidation = "clx_override_validation",
  FrontendClxUpdateTobt = "clx_update_tobt",
  FrontendStandOccupy = "stand_occupy",
  FrontendStandVacate = "stand_vacate",
  FrontendStandAssignmentManualRequest = "stand_assignment_manual_request",
  FrontendStandAssignmentAutomaticRequest = "stand_assignment_auto_request",
  FrontendStandAssignmentConfirmedOverride = "stand_assignment_confirmed_override",
  FrontendStandAssignmentAcknowledge = "stand_assignment_acknowledge",
  FrontendStandBlockCreate = "stand_block_create",
  FrontendStandBlockRemove = "stand_block_remove",
}

export type PdcStatus = "NONE" | "REQUESTED" | "REQUESTED_WITH_FAULTS" | "CLEARED" | "CONFIRMED" | "NO_RESPONSE" | "FAILED" | "REVERT_TO_VOICE";

export type TacticalStripType = "MEMAID" | "CROSSING" | "START" | "LAND";

export interface StripRef {
  kind: "flight" | "tactical";
  callsign?: string; // set when kind = "flight"
  id?: number;       // set when kind = "tactical"
}

export interface TacticalStrip {
  id: number;
  session_id: number;
  type: TacticalStripType;
  bay: string;
  label: string;
  aircraft: string;
  produced_by: string;
  owner: string;
  marked: boolean;
  sequence: number;
  timer_start: string | null;
  confirmed: boolean;
  confirmed_by: string;
  created_at: string;
}

export enum Bay {
  Unknown = "UNKNOWN",
  NotCleared = "NOT_CLEARED",
  Cleared = "CLEARED",
  Push = "PUSH",
  Taxi = "TAXI",
  TaxiLwr = "TAXI_LWR",
  DeIce = "TAXI_TWR",
  Depart = "DEPART",
  Airborne = "AIRBORNE",
  Final = "FINAL",
  Stand = "STAND",
  Hidden = "HIDDEN",
  HiddenDep = "HIDDEN_DEP",
  DepHidden = "DEP_HIDDEN",
  ArrHidden = "ARR_HIDDEN",
  RwyDep = Depart, // alias — kept for backwards compat, same value
  RwyArr = "RWY_ARR",
  TwyArr = "TWY_ARR",
  Controlzone = "CONTROLZONE",
}

// Define interfaces for all event types
export interface RunwayConfiguration {
  departure: string[];
  arrival: string[];
  runway_status?: Record<string, string>;
  departure_mismatch?: boolean;
  arrival_mismatch?: boolean;
}

export interface FrontendStrip {
 id?: number;
 board_state?: import("./strip-board").StripBoardState;
  stand_assignment?: FrontendStandAssignmentEntry;
  callsign: string;
  origin: string;
  destination: string;
  alternate: string;
  route: string;
  remarks: string;
  runway: string;
  squawk: string;
  assigned_squawk: string;
  sid: string;
  star: string;
  cleared_altitude: number;
  requested_altitude: number;
  heading: number;
  position_altitude?: number;
  aircraft_type: string;
  aircraft_category: string;
  spoken_callsign?: string;
  stand: string;
  capabilities: string;
  communication_type: CommunicationType;
  eobt: string;
  flight_plan_eet?: string;
  tobt: string;
  tobt_set_by?: string;
  tsat: string;
  ttot?: string;
  ctot: string;
  /** CDM taxi time in minutes (taxi zone by stand and runway). */
  taxi_minutes?: number;
  /** Runway the taxi time was calculated for. */
  taxi_runway?: string;
  aobt?: string;
  /** Startup was given by a START REQ transfer, so the TSAT is frozen. */
  startup_given?: boolean;
  asat?: string;
  asrt?: string;
  tsac?: string;
  status?: string;
  most_penalizing_airspace?: string;
  ecfmp_id?: string;
  ctot_source?: string;
  phase?: string;
  deice_platform?: string;
  deice_platform_acknowledged?: boolean;
  ecfmp_restrictions?: EcfmpRestriction[];
  eldt: string;
  aldt?: string;
  bay: string;
  release_point: string;
  version: number;
  sequence: number;
  next_controllers: string[];
  previous_controllers: string[];
  /** Sectors of the computed ground route, in route order. */
  route_sectors?: string[];
  next_display?: NextDisplay;
  owner: string;
  pdc_state: PdcStatus;
  pdc_request_remarks?: string;
  start_req: boolean;
  marked: boolean;
  runway_cleared: boolean;
  runway_confirmed: boolean;
  registration: string;
  ob?: boolean;
  unexpected_change_fields?: string[];
  controller_modified_fields?: string[];
  is_manual?: boolean;
  persons_on_board?: number;
  fpl_type?: string;
  language?: string;
  has_fp?: boolean;
  flight_rules?: string;
  validation_status?: ValidationStatus;
  clx_validation?: ClxValidation;
}

export type ClxValidationField = "sid" | "runway" | "rnav" | "eobt" | "tobt";

export interface ClxValidation {
  faults: ClxValidationFault[];
}

export interface ClxValidationFault {
  code: string;
  message: string;
  nitos_remark: string;
  fields: ClxValidationField[];
  override_key?: string;
}

export interface ValidationStatus {
  issue_type: string;
  message: string;
  owning_position: string;
  active: boolean;
  activation_key: string;
  custom_action?: ValidationAction;
}

export interface ValidationAction {
  label: string;
  action_kind: string;
  payload?: unknown;
}

export interface EcfmpRestriction {
  measure_id?: number;
  ident?: string;
  type: "mandatory_route" | "ground_stop" | "prohibit";
  reason?: string;
  routes?: string[];
  destination?: string;
  max_level?: number;
  min_level?: number;
  exact_levels?: number[];
  has_ctot?: boolean;
}

export interface FrontendController {
  callsign: string;
  position: string;
  identifier: string;
  section: string;
  owned_sectors: string[];
  observer?: boolean;
}

export type MessageFormat = "SMALL" | "AUTO" | "LARGE";

export interface MessageReceived {
  id: number;
  sender: string;
  text: string;
  is_broadcast: boolean;
  recipients: string[];
  receipt_positions?: string[];
  acknowledged?: boolean;
  format?: MessageFormat;
}

export interface SidInfo {
  name: string;
  runway: string;
}

export interface TextPilotBox {
  label?: string; left: number; top: number; width: number; height: number;
  fontSize?: number; background?: string; color?: string; fontWeight?: number; phraseId?: string;
}
export interface TextPilotLayout {
  width: number; height: number; frame: TextPilotBox; boxes: TextPilotBox[]; dividers?: TextPilotBox[];
}
export interface TextPilotInputs {
  airport: string;
  preset_provider: "ekch/v1" | "static/v1";
  layouts: Record<string, TextPilotLayout>;
  presets?: Record<string, Array<{ id: string; label: string; text: string; tone: "light" | "phrase" | "point" }>>;
}

export interface AircraftSelection {
  callsign: string | null;
  revision: number;
}
export interface FrontendAircraftSelectionEvent extends AircraftSelection {
  type: EventType.FrontendAircraftSelection;
}

export interface FrontendInitialEvent {
  aircraft_selection?: AircraftSelection;
  text_pilot?: TextPilotInputs;
  own_plugin_ready?: boolean;
  observer?: boolean;
  board?: BoardContext;
  definition?: BoardDefinition;
  master_callsign?: string;
  inbound_departures?: InboundDeparturesSnapshot;
  session_id?: number;
  type: EventType.FrontendInitial;
  controllers: FrontendController[];
  strips: FrontendStrip[];
  tactical_strips: TacticalStrip[];
  me: FrontendController;
  airport: string;
  layout: string;
  reset_layout?: string;
  callsign: string;
  runway_setup: RunwayConfiguration;
  coordinations: Array<{ callsign: string; from: string; to: string; is_tag_request: boolean }>;
  messages: MessageReceived[];
  available_sids: SidInfo[];
  initial_cfl_by_runway: Record<string, number>;
  transition_altitude: number;
  read_only: boolean;
  position_available: boolean;
  local_ip?: string;
  stand_assignment_enabled: boolean;
  stand_assignments: FrontendStandAssignmentEntry[];
  stand_blocks: FrontendStandBlockEntry[];
  stand_arrival_restrictions?: FrontendStandArrivalRestrictionEntry[];
  capabilities?: {
    aman_fmp: boolean;
  };
}

export interface FrontendMasterInfoEvent {
  type: EventType.FrontendMasterInfo;
  master_callsign: string;
}

export interface FrontendStripUpdateEvent {
 id?: number;
 board_state?: import("./strip-board").StripBoardState;
  type: EventType.FrontendStripUpdate;
  callsign: string;
  origin: string;
  destination: string;
  alternate: string;
  route: string;
  remarks: string;
  runway: string;
  squawk: string;
  assigned_squawk: string;
  sid: string;
  star: string;
  cleared_altitude: number;
  requested_altitude: number;
  heading: number;
  aircraft_type: string;
  aircraft_category: string;
  spoken_callsign?: string;
  stand: string;
  capabilities: string;
  communication_type: CommunicationType;
  eobt: string;
  flight_plan_eet?: string;
  tobt: string;
  tsat: string;
  ctot: string;
  eldt: string;
  aldt?: string;
  bay: string;
  release_point: string;
  version: number;
  sequence: number;
  next_controllers: string[];
  previous_controllers: string[];
  owner: string;
  pdc_state: PdcStatus;
  start_req: boolean;
  marked: boolean;
  runway_cleared: boolean;
  runway_confirmed: boolean;
  registration: string;
  unexpected_change_fields?: string[];
  controller_modified_fields?: string[];
  validation_status?: ValidationStatus;
  clx_validation?: ClxValidation;
  pdc_request_remarks?: string;
}

export interface FrontendControllerOnlineEvent {
  type: EventType.FrontendControllerOnline;
  callsign: string;
  position: string;
  identifier: string;
  section: string;
  owned_sectors: string[];
  observer?: boolean;
}

export interface FrontendControllerUpdateEvent {
  type: EventType.FrontendControllerUpdate;
  callsign: string;
  position: string;
  identifier: string;
  section: string;
  owned_sectors: string[];
  observer?: boolean;
}

export interface FrontendControllerOfflineEvent {
  type: EventType.FrontendControllerOffline;
  callsign: string;
  position: string;
  identifier: string;
}

export interface FrontendAssignedSquawkEvent {
  type: EventType.FrontendAssignedSquawk;
  callsign: string;
  squawk: string;
}

export interface FrontendSquawkEvent {
  type: EventType.FrontendSquawk;
  callsign: string;
  squawk: string;
}

export interface FrontendRequestedAltitudeEvent {
  type: EventType.FrontendRequestedAltitude;
  callsign: string;
  altitude: number;
}

export interface FrontendClearedAltitudeEvent {
  type: EventType.FrontendClearedAltitude;
  callsign: string;
  altitude: number;
}

export interface FrontendBayEvent {
  type: EventType.FrontendBay;
  callsign: string;
  bay: string;
  sequence: number;
}

export interface BulkBayEntry {
  callsign: string;
  sequence: number;
}

export interface FrontendBulkBayEvent {
  type: EventType.FrontendBulkBay;
  bay: string;
  strips: BulkBayEntry[];
}

// Define authentication event interface
export interface FrontendAuthenticationEvent {
  type: ActionType.FrontendToken;
  token: string;
  version: string;
}

export interface FrontendDisconnectEvent {
  board?: BoardContext;
  type: EventType.FrontendDisconnect;
  read_only?: boolean;
}

export interface FrontendAircraftDisconnectEvent {
  type: EventType.FrontendAircraftDisconnect;
  callsign: string;
}

export interface FrontendStandEvent {
  type: EventType.FrontendStand;
  callsign: string;
  stand: string;
}

export interface FrontendSetHeadingEvent {
  type: EventType.FrontendSetHeading;
  callsign: string;
  heading: number;
  version?: number;
  clx_validation?: ClxValidation | null;
}

export enum CommunicationType {
  Voice = "V",
  Receive = "R",
  Text = "T",
  Unknown = ""
}

export interface FrontendCommunicationTypeEvent {
  type: EventType.FrontendCommunicationType;
  callsign: string;
  communication_type: CommunicationType;
}

export interface FrontendOwnersUpdateEvent {
  type: EventType.FrontendOwnersUpdate;
  callsign: string;
  owner: string;
  next_owners: string[];
  previous_owners: string[];
  next_display?: NextDisplay;
  /** Present only when the route was recomputed. */
  route_sectors?: string[];
}

export interface FrontendCoordinationForceAssumeResultEvent {
  type: EventType.FrontendCoordinationForceAssumeResult;
  callsign: string;
  request_id: string;
  owner: string;
  next_owners: string[];
}

export interface NextDisplay {
  label: string;
  frequency: string;
}

export interface FrontendLayoutUpdateEvent {
  type: EventType.FrontendLayoutUpdate;
  layout?: string;
  reset_layout?: string;
}

export interface FrontendBroadcastEvent {
  type: EventType.FrontendBroadcast;
  message: string;
  from: string;
}

export interface FrontendCdmDataEvent {
  type: EventType.FrontendCdmData;
  callsign: string;
  eobt: string;
  flight_plan_eet?: string;
  tobt: string;
  tobt_set_by?: string;
  tsat: string;
  ttot?: string;
  ctot: string;
  /** CDM taxi time in minutes (taxi zone by stand and runway). */
  taxi_minutes?: number;
  /** Runway the taxi time was calculated for. */
  taxi_runway?: string;
  aobt?: string;
  /** Startup was given by a START REQ transfer, so the TSAT is frozen. */
  startup_given?: boolean;
  asat?: string;
  asrt?: string;
  tsac?: string;
  status?: string;
  most_penalizing_airspace?: string;
  ecfmp_id?: string;
  ctot_source?: string;
  phase?: string;
  deice_platform?: string;
  deice_platform_acknowledged?: boolean;
  ecfmp_restrictions?: EcfmpRestriction[];
}

export interface FrontendCdmDataBatchEvent {
  type: EventType.FrontendCdmDataBatch;
  updates: FrontendCdmDataEvent[];
}

export interface FrontendCdmWaitEvent {
  type: EventType.FrontendCdmWait;
  callsign: string;
}

export interface FrontendCdmDeicePlatformUpdateEvent {
  type: EventType.FrontendCdmDeicePlatformUpdate;
  callsign: string;
  platform: string;
}

export interface FrontendReleasePointEvent {
  type: EventType.FrontendReleasePoint;
  callsign: string;
  release_point: string;
}

export interface FrontendMarkedEvent {
  type: EventType.FrontendMarked;
  callsign: string;
  marked: boolean;
}

export interface FrontendSendMarkedEvent {
  type: ActionType.FrontendMarked;
  callsign: string;
  marked: boolean;
}

export interface FrontendSendRunwayClearanceEvent {
  type: ActionType.FrontendRunwayClearance;
  callsign: string;
}

export interface FrontendSendRunwayConfirmationEvent {
  type: ActionType.FrontendRunwayConfirmation;
  callsign: string;
}

export interface FrontendSendResetRunwayClearanceEvent {
  type: ActionType.FrontendResetRunwayClearance;
  callsign: string;
}

export interface FrontendPdcStateUpdateEvent {
  type: EventType.FrontendPdcStateChange;
  callsign: string;
  state: PdcStatus;
  pdc_request_remarks?: string;
}

export interface FrontendCoordinationTransferBroadcastEvent {
  type: EventType.FrontendCoordinationTransferBroadcast;
  callsign: string;
  from: string;
  to: string;
}

export interface FrontendCoordinationAssumeBroadcastEvent {
  type: EventType.FrontendCoordinationAssumeBroadcast;
  callsign: string;
  position: string;
}

export interface FrontendCoordinationRejectBroadcastEvent {
  type: EventType.FrontendCoordinationRejectBroadcast;
  callsign: string;
  position: string;
}

export interface FrontendCoordinationFreeBroadcastEvent {
  type: EventType.FrontendCoordinationFreeBroadcast;
  callsign: string;
}

export interface FrontendCoordinationTagRequestBroadcastEvent {
  type: EventType.FrontendCoordinationTagRequestBroadcast;
  callsign: string;
  from: string;
  to: string;
}

export interface FrontendRunwayConfigurationEvent {
  type: EventType.FrontendRunWayConfiguration;
  runway_setup: RunwayConfiguration;
}

export interface FrontendTacticalStripCreatedEvent {
  type: EventType.FrontendTacticalStripCreated;
  strip: TacticalStrip;
}

export interface FrontendTacticalStripDeletedEvent {
  type: EventType.FrontendTacticalStripDeleted;
  id: number;
  bay: string;
}

export interface FrontendTacticalStripUpdatedEvent {
  type: EventType.FrontendTacticalStripUpdated;
  strip: TacticalStrip;
}

export interface FrontendTacticalStripMovedEvent {
  type: EventType.FrontendTacticalStripMoved;
  id: number;
  bay: string;
  sequence: number;
}

export interface FrontendMessageReceivedEvent extends MessageReceived {
  type: EventType.FrontendMessageReceived;
}

export interface FrontendAtisUpdateEvent {
  type: EventType.FrontendAtisUpdate;
  metar: string;
  arr_atis_code: string;
  dep_atis_code: string;
}

// Union type for all events that can be received
export type WebSocketEvent =
  | FrontendActionReconciliationEvent
  | FrontendAircraftSelectionEvent
  | FrontendMasterInfoEvent
  | InboundDeparturesEvent
  | FrontendInitialEvent
  | FrontendGoAroundEvent
  | FrontendStripUpdateEvent
  | FrontendControllerOnlineEvent
  | FrontendControllerUpdateEvent
  | FrontendControllerOfflineEvent
  | FrontendAssignedSquawkEvent
  | FrontendSquawkEvent
  | FrontendRequestedAltitudeEvent
  | FrontendClearedAltitudeEvent
  | FrontendBayEvent
  | FrontendDisconnectEvent
  | FrontendAircraftDisconnectEvent
  | FrontendStandEvent
  | FrontendSetHeadingEvent
  | FrontendCommunicationTypeEvent
  | FrontendOwnersUpdateEvent
  | FrontendCoordinationForceAssumeResultEvent
  | FrontendLayoutUpdateEvent
  | FrontendBroadcastEvent
  | FrontendCdmDataEvent
  | FrontendCdmDataBatchEvent
  | FrontendCdmWaitEvent
  | FrontendCdmDeicePlatformUpdateEvent
  | FrontendReleasePointEvent
  | FrontendMarkedEvent
  | FrontendPdcStateUpdateEvent
  | FrontendCoordinationTransferBroadcastEvent
  | FrontendCoordinationAssumeBroadcastEvent
  | FrontendCoordinationRejectBroadcastEvent
  | FrontendCoordinationFreeBroadcastEvent
  | FrontendCoordinationTagRequestBroadcastEvent
  | FrontendRunwayConfigurationEvent
  | FrontendTacticalStripCreatedEvent
  | FrontendTacticalStripDeletedEvent
  | FrontendTacticalStripUpdatedEvent
  | FrontendTacticalStripMovedEvent
  | FrontendMessageReceivedEvent
  | FrontendAtisUpdateEvent
  | ActionRejectedEvent
  | FrontendBulkBayEvent
  | FrontendStandStatusSnapshotEvent
  | FrontendStandAssignmentUpdateEvent
  | FrontendStandAssignmentRemovedEvent
  | FrontendStandBlockUpdateEvent
  | import("./aman").AMANStateEvent
  | import("./aman").AMANCommandRejectedEvent;

export interface ActionRejectedEvent {
  type: EventType.FrontendActionRejected;
  action: string;
  reason: string;
  request_id?: string;
  code?: string;
  callsign?: string;
  stand?: string;
  version?: number;
}

export type FrontendActionReconciliationEvent = Omit<FrontendInitialEvent, "type"> & {
  type: EventType.FrontendActionReconciliation;
  request_id: string;
};

export interface FrontendStandAssignmentEntry {
  id?: number;
  callsign: string;
  stand: string;
  direction: string;
  stage: string;
  source: string;
  manual?: boolean;
  rule_id?: string;
  tier?: number;
  matched_variant?: string;
  eta?: string;
  expires_at?: string;
  conflict_reason?: string;
  pending_acknowledgement?: boolean;
  version?: number;
  blocks?: string[];
  blocked_by?: string[];
}

export interface FrontendStandAutomaticRequestAction {
  assignment_id?: number;
  type: ActionType.FrontendStandAssignmentAutomaticRequest;
  callsign: string;
  version: number;
}

export interface FrontendStandManualRequestAction {
  assignment_id?: number;
  type: ActionType.FrontendStandAssignmentManualRequest;
  callsign: string;
  stand: string;
  version: number;
}

export interface FrontendStandConfirmedOverrideAction {
  assignment_id?: number;
  type: ActionType.FrontendStandAssignmentConfirmedOverride;
  callsign: string;
  stand: string;
  version: number;
  reason: string;
}

export interface FrontendStandAcknowledgeAction {
  type: ActionType.FrontendStandAssignmentAcknowledge;
  callsign: string;
  version: number;
}

export interface FrontendStandBlockCreateAction {
  type: ActionType.FrontendStandBlockCreate;
  stand: string;
  reason: string;
}

export interface FrontendStandBlockRemoveAction {
  type: ActionType.FrontendStandBlockRemove;
  block_id: number;
  stand: string;
  version: number;
}

export interface FrontendStandBlockEntry {
  id?: number;
  stand: string;
  block_type: string;
  blocks?: string[];
  reason?: string;
  callsign?: string;
  created_by?: string;
  expires_at?: string;
  version?: number;
}

export interface FrontendStandArrivalRestrictionEntry {
  stand: string;
  reason: string;
}

export interface FrontendStandStatusSnapshotEvent {
  type: EventType.FrontendStandStatusSnapshot;
  assignments: FrontendStandAssignmentEntry[];
  blocks: FrontendStandBlockEntry[];
}

export interface FrontendStandAssignmentUpdateEvent {
  type: EventType.FrontendStandAssignmentUpdate;
  assignment: FrontendStandAssignmentEntry;
}

export interface FrontendStandAssignmentRemovedEvent {
  type: EventType.FrontendStandAssignmentRemoved;
  callsign: string;
}

export interface FrontendStandBlockUpdateEvent {
  type: EventType.FrontendStandBlockUpdate;
  stand: string;
  block: FrontendStandBlockEntry | null;
  block_id?: number;
}

export interface FrontendStandOccupyAction {
  type: ActionType.FrontendStandOccupy;
  stand: string;
  reason: string;
}

export interface FrontendStandVacateAction {
  type: ActionType.FrontendStandVacate;
  stand: string;
}

export interface FrontendGoAroundEvent {
  type: EventType.FrontendGoAround;
  callsign: string;
}

export interface FrontendMoveEvent {
 revision?: import("./strip-board").StripRevision;
  type: ActionType.FrontendMove;
  callsign: string;
  bay: string;
  clearance?: boolean;
  confirmed_removal?: boolean;
  manual_placement?: boolean;
  /** A clearance makes the sending position the owner instead of the configured handover target. */
  assume_on_clear?: boolean;
  ordered?: boolean;
  insert_after?: StripRef | null;
}

export interface FrontendGenerateSquawkEvent {
  type: ActionType.FrontendGenerateSquawk;
  callsign: string;
}

export interface FrontendUpdateStripDataEvent {
 revision?: import("./strip-board").StripRevision;
 assigned_squawk?: string;
  type: ActionType.FrontendUpdateStripData;
  callsign: string;
  sid?: string;
  eobt?: string;
  route?: string;
  heading?: number;
  altitude?: number;
  stand?: string;
  runway?: string;
  ob?: boolean;
  remarks?: string;
  aircraft_type?: string;
}

export interface FrontendUpdateOrder {
  type: ActionType.FrontendUpdateOrder;
  callsign: string;
  insert_after: StripRef | null;
}

export interface FrontendSendMessageEvent {
  type: ActionType.FrontendSendMessage;
  text: string;
  recipients: string[];
  recipient_positions?: string[];
  format?: MessageFormat;
}

export interface FrontendAcknowledgeMessageEvent {
  type: ActionType.FrontendAcknowledgeMessage;
  id: number;
}

export type FrontendSendPrivateMessageEvent = {
  callsign: string;
  message: string;
} & ({type: ActionType.FrontendSendPrivateMessage} | {type: ActionType.FrontendSubmitPrivateMessage; request_id: string});

export interface PrivateMessageSubmissionResult {
  queued: boolean;
  error?: string;
}

export interface FrontendPrivateMessageResultEvent extends PrivateMessageSubmissionResult {
  type: EventType.FrontendPrivateMessageResult;
  request_id: string;
  callsign: string;
}

/** RADIS EOBT box: off_block stamps AOBT now and reports it to vIFF; false clears it. */
export interface FrontendCdmOffBlockEvent {
  type: ActionType.FrontendCdmOffBlock;
  revision: import("./strip-board").StripRevision;
  callsign: string;
  off_block: boolean;
}

export interface FrontendCdmReadyEvent {
  type: ActionType.FrontendCdmReady;
  callsign: string;
  rea?: boolean;
}

export interface FrontendSendReleasePointEvent {
  type: ActionType.FrontendReleasePoint;
  callsign: string;
  release_point: string;
}

export interface FrontendSetStartReqAction {
  type: ActionType.FrontendStartReq;
  callsign: string;
  start_req: boolean;
}

export interface FrontendIssuePdcClearanceRequest {
  type: ActionType.FrontendIssuePdcClearanceRequest;
  callsign: string;
  remarks: string | null;
  /** The issuing position keeps the strip once the pilot acknowledges. */
  assume_on_clear?: boolean;
}

export interface FrontendRevertToVoiceRequest {
  type: ActionType.FrontendRevertToVoiceRequest;
  callsign: string;
}

export interface FrontendCoordinationTransferRequestEvent {
  type: ActionType.FrontendCoordinationTransferRequest;
  callsign: string;
  to?: string;
  start_req_transfer?: boolean;
}

export interface FrontendNextControllerSelectEvent {
  type: ActionType.FrontendNextControllerSelect;
  callsign: string;
  sector: string;
}

export interface FrontendCoordinationAssumeRequestEvent {
  type: ActionType.FrontendCoordinationAssumeRequest;
  callsign: string;
}

export interface FrontendCoordinationForceAssumeRequestEvent {
  type: ActionType.FrontendCoordinationForceAssumeRequest;
  callsign: string;
  request_id?: string;
}

export interface FrontendCoordinationFreeRequestEvent {
  type: ActionType.FrontendCoordinationFreeRequest;
  callsign: string;
}

export interface FrontendCoordinationCancelTransferRequestEvent {
  type: ActionType.FrontendCoordinationCancelTransferRequest;
  callsign: string;
}

export interface FrontendCoordinationTagRequestEvent {
  type: ActionType.FrontendCoordinationTagRequest;
  callsign: string;
}

export interface FrontendCoordinationAcceptTagRequestEvent {
  type: ActionType.FrontendCoordinationAcceptTagRequest;
  callsign: string;
}

export interface FrontendCreateTacticalStripAction {
  type: ActionType.FrontendCreateTacticalStrip;
  strip_type: TacticalStripType;
  bay: string;
  label: string;
  aircraft: string;
}

export interface FrontendDeleteTacticalStripAction {
  type: ActionType.FrontendDeleteTacticalStrip;
  id: number;
}

export interface FrontendConfirmTacticalStripAction {
  type: ActionType.FrontendConfirmTacticalStrip;
  id: number;
}

export interface FrontendForceAssumeTacticalStripAction {
  type: ActionType.FrontendForceAssumeTacticalStrip;
  id: number;
}

export interface FrontendMarkTacticalStripAction {
  type: ActionType.FrontendMarkTacticalStrip;
  id: number;
  marked: boolean;
}

export interface FrontendStartTacticalTimerAction {
  type: ActionType.FrontendStartTacticalTimer;
  id: number;
}

export interface FrontendMoveTacticalStripAction {
  type: ActionType.FrontendMoveTacticalStrip;
  id: number;
  insert_after: StripRef | null;
  bay?: Bay;
}

export interface FrontendAcknowledgeUnexpectedChangeEvent {
  type: ActionType.FrontendAcknowledgeUnexpectedChange;
  callsign: string;
  field_name: string;
}

export interface FrontendCreateManualFPLAction {
  type: ActionType.FrontendCreateManualFPL;
  callsign: string;
  ades: string;
  sid: string;
  ssr: string;
  eobt: string;
  flight_plan_eet?: string;
  aircraft_type: string;
  fl: string;
  route: string;
  stand: string;
  rwy_dep: string;
}

export interface FrontendCreateVFRFPLAction {
  type: ActionType.FrontendCreateVFRFPL;
  callsign: string;
  aircraft_type: string;
  persons_on_board: number;
  ssr: string;
  fpl_type: string;
  language: string;
  remarks: string;
}

export interface FrontendMissedApproachEvent {
  type: ActionType.FrontendMissedApproach;
  callsign: string;
}

export interface FrontendUpdateRunwayStatusEvent {
  type: ActionType.FrontendUpdateRunwayStatus;
  pair: string;
  status: string;
}

export interface FrontendAcknowledgeValidationStatusEvent {
  type: ActionType.FrontendAcknowledgeValidationStatus;
  callsign: string;
  activation_key: string;
}

export interface FrontendClxOverrideValidationEvent {
  type: ActionType.FrontendClxOverrideValidation;
  callsign: string;
  override_key: string;
}

export interface FrontendClxUpdateTobtEvent {
  type: ActionType.FrontendClxUpdateTobt;
  callsign: string;
  tobt?: string;
}

// Union type for all events that can be sent
export interface FrontendSendFrequencyMessageEvent {
  type: ActionType.FrontendSendFrequencyMessage;
  request_id: string;
  callsign: string;
  message: string;
  actions?: FrontendSendEvent[];
  clearance?: boolean;
  prepare?: boolean;
}

export type FrontendVacsRequest = {type: ActionType.FrontendVacsRequest; request_id: string; action: import("@/vacs/types").VacsRelayAction; call_id?: string; client_id?: string};

export type FrontendSendEvent = { type: ActionType.FrontendActionReconciliation; request_id: string } | FrontendVacsRequest | import("./strip-board").StripVisibilityEvent | import("./strip-board").StripCreateLocalEvent | import("./strip-board").FindConnectedFlightsEvent | import("./strip-board").StripAdmitConnectedEvent | import("./strip-board").StripAnnotationEvent | FrontendNextControllerSelectEvent | FrontendSendFrequencyMessageEvent | FrontendUpdateRunwayStatusEvent | FrontendMissedApproachEvent |FrontendCreateManualFPLAction | FrontendCreateVFRFPLAction |FrontendAuthenticationEvent | FrontendMoveEvent | FrontendGenerateSquawkEvent | FrontendUpdateStripDataEvent | FrontendUpdateOrder | FrontendSendMessageEvent | FrontendAcknowledgeMessageEvent | FrontendSendPrivateMessageEvent | FrontendCdmReadyEvent | FrontendCdmOffBlockEvent | FrontendCdmDeicePlatformUpdateEvent | FrontendSendReleasePointEvent | FrontendSetStartReqAction | FrontendSendMarkedEvent | FrontendSendRunwayClearanceEvent | FrontendSendRunwayConfirmationEvent | FrontendSendResetRunwayClearanceEvent | FrontendIssuePdcClearanceRequest | FrontendRevertToVoiceRequest | FrontendCoordinationTransferRequestEvent | FrontendCoordinationAssumeRequestEvent | FrontendCoordinationForceAssumeRequestEvent | FrontendCoordinationFreeRequestEvent | FrontendCoordinationCancelTransferRequestEvent | FrontendCoordinationTagRequestEvent | FrontendCoordinationAcceptTagRequestEvent | FrontendCreateTacticalStripAction | FrontendDeleteTacticalStripAction | FrontendConfirmTacticalStripAction | FrontendForceAssumeTacticalStripAction | FrontendMarkTacticalStripAction | FrontendStartTacticalTimerAction | FrontendMoveTacticalStripAction | FrontendAcknowledgeUnexpectedChangeEvent | FrontendAcknowledgeValidationStatusEvent | FrontendClxOverrideValidationEvent | FrontendClxUpdateTobtEvent | FrontendStandOccupyAction | FrontendStandVacateAction | FrontendStandAutomaticRequestAction | FrontendStandManualRequestAction | FrontendStandConfirmedOverrideAction | FrontendStandAcknowledgeAction | FrontendStandBlockCreateAction | FrontendStandBlockRemoveAction | AMANCommandMessage | AMANForcedFMPMessage;


export type AnyStrip = FrontendStrip | TacticalStrip;
export const isFlight = (s: AnyStrip): s is FrontendStrip => 'callsign' in s;
/** Stable string ID for DnD frameworks — callsign for flights, "tactical-<id>" for tacticals. */
export const stripDndId = (s: AnyStrip): string =>
  isFlight(s) ? s.callsign : `tactical-${s.id}`;

export interface AvailableSidsEvent {
  type: EventType.FrontendAvailableSids;
  sids: SidInfo[];
}
