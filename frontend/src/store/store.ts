import type {StripAnnotations,StripFieldEdit,StripRevision,LocalStripCreation,ConnectedFlightCandidate} from "@/api/strip-board";
import {stripRevision} from "@/api/strip-board";
import {VacsClient} from "@/vacs/vacs-client";
import type { PrivateMessageSubmissionResult, TextPilotInputs } from "@/api/models";
import type { TextPilotDraft, FrequencyMessageResult } from "@/lib/text-pilot";
import { isTextPilot } from "@/lib/text-pilot";
import {createStore} from 'zustand/vanilla';
import {produce} from 'immer';
import type {InboundDeparturesSnapshot} from "@/api/inbound-departures";
import {
  type AircraftSelection,
  ActionType,
  type ActionRejectedEvent,
  Bay,
  EventType,
  type FrontendAircraftDisconnectEvent,
  type FrontendAssignedSquawkEvent,
  type FrontendBayEvent, type FrontendBroadcastEvent, type FrontendBulkBayEvent, type FrontendCdmDataBatchEvent, type FrontendCdmDataEvent, type FrontendCdmWaitEvent,
  type FrontendClearedAltitudeEvent,
  type FrontendCommunicationTypeEvent,
  type FrontendController,
  type FrontendControllerOfflineEvent,
  type FrontendControllerOnlineEvent,
  type FrontendControllerUpdateEvent,
  type FrontendDisconnectEvent,
  type FrontendGoAroundEvent,
  type FrontendInitialEvent,
  type FrontendLayoutUpdateEvent,
  type FrontendOwnersUpdateEvent, type FrontendCoordinationForceAssumeResultEvent, type FrontendPdcStateUpdateEvent, type FrontendReleasePointEvent,
  type FrontendMarkedEvent,
  type FrontendSendEvent,
  type FrontendCoordinationTransferBroadcastEvent,
  type FrontendCoordinationAssumeBroadcastEvent,
  type FrontendCoordinationRejectBroadcastEvent,
  type FrontendCoordinationFreeBroadcastEvent,
  type FrontendCoordinationTagRequestBroadcastEvent,
  type FrontendRunwayConfigurationEvent,
  type FrontendRequestedAltitudeEvent,
  type FrontendSetHeadingEvent,
  type FrontendSquawkEvent,
  type FrontendStandEvent,
  type FrontendStandAssignmentEntry,
  type FrontendStandBlockEntry,
  type FrontendStandArrivalRestrictionEntry,
  type FrontendStandAssignmentUpdateEvent,
  type FrontendStandAssignmentRemovedEvent,
  type FrontendStandBlockUpdateEvent,
  type FrontendStandStatusSnapshotEvent,
  type FrontendStrip,
  type FrontendStripUpdateEvent,
  type MessageReceived,
  type MessageFormat,
  type FrontendMessageReceivedEvent,
  type RunwayConfiguration,
  type StripRef,
  type TacticalStrip,
  type TacticalStripType,
  type FrontendTacticalStripCreatedEvent,
  type FrontendTacticalStripDeletedEvent,
  type FrontendTacticalStripUpdatedEvent,
  type FrontendTacticalStripMovedEvent,
  type FrontendAtisUpdateEvent,
  type SidInfo,
} from '../api/models.ts';
import {WebSocketClient} from '../api/websocket.ts';
import {sameBoard} from '@/api/sessions';
import { hasOtherRwyArrStrip } from '../lib/rwyArrRunway.ts';
import {
  AMAN_SEQUENCE_ORDER_COMMANDS,
  createAMANCommand, isAMANCoordinationStateEvent,
  getAMANMutationBlockReason,
  isAMANCommandRejectedEvent,
  isAMANArrivalSequenceRebuiltEvent,
  isAMANFMPAuthorityEvent,
  isAMANForcedFMPResultEvent,
  createAMANForcedFMPCommand,
  type AMANFMPAuthority,
  type AMANRebuildResult,
  replaceAMANState,
  type AMANCommandIntent,
  type AMANCommandRejection,
  type AMANCommandType,
  type AMANConnectionState,
  type AMANPendingCommand,
  type AMANPresentationStatus,
  type AMANState,
} from '../api/aman.ts';
import missedApproachSound from "@/assets/missed_approach.mp3";
import { isAudioMuted } from "@/lib/audio-settings";
import {
  isValidationActionAllowed,
  isValidationBlockingForPosition,
  type ValidationAttemptedAction,
  type ValidationEditableField,
} from "@/lib/validation-status";
import { normalizeCdmTime } from "@/lib/cdmTime";
import { toast } from "sonner";
import {markAMANStateReceived} from "@/lib/aman-performance";
import {currentWarningsFromAMANState, type AMANCurrentWarnings} from "@/store/aman-warning-store";
import {
  AMAN_ALL_VIEW,
  readAMANViewPreference,
  resolveAMANView,
  writeAMANViewPreference,
  type AMANView,
} from "@/lib/aman-view-preference";

const MANUAL_COMPANION_LAYOUTS = new Set(["EST", "AMAN"]);
const KNOWN_LAYOUTS = new Set(["CLX", "SEQPLN", "AAAD", "AA", "AD", ...MANUAL_COMPANION_LAYOUTS, "GEGW", "TWTE", "TWRGND"]);

function normalizeLayout(layout: string) {
  switch (layout.trim().toUpperCase()) {
    case "TETW":
      return "TWTE";
    case "TWR+GND":
      return "TWRGND";
    default:
      return layout.trim().toUpperCase();
  }
}

function isServerSelectableLayout(layout: string) {
  const serverLayout = layout.trim().toUpperCase();
  const normalizedLayout = normalizeLayout(serverLayout);

  return normalizedLayout === "AMAN" || (
    KNOWN_LAYOUTS.has(normalizedLayout) && !MANUAL_COMPANION_LAYOUTS.has(normalizedLayout)
  );
}

function nextSequenceAtEndOfBay(strips: FrontendStrip[], tacticalStrips: TacticalStrip[], bay: Bay, movingCallsign?: string): number {
  const maxFlight = strips
    .filter((strip) => strip.bay === bay && strip.callsign !== movingCallsign)
    .reduce((maxSequence, strip) => Math.max(maxSequence, strip.sequence), 0);
  const maxTactical = tacticalStrips
    .filter((strip) => strip.bay === bay)
    .reduce((maxSequence, strip) => Math.max(maxSequence, strip.sequence), 0);

  return Math.max(maxFlight, maxTactical) + 1000;
}

/** Midpoint sequence for placing a strip right after `insertAfter` (null = top) in `bay`, or null if the reference is unknown. */
function sequenceAfter(strips: FrontendStrip[], tacticalStrips: TacticalStrip[], bay: Bay, movingCallsign: string, insertAfter: StripRef | null): number | null {
  const baySeqs = [
    ...strips.filter((s) => s.bay === bay && s.callsign !== movingCallsign).map((s) => s.sequence),
    ...tacticalStrips.filter((t) => t.bay === bay).map((t) => t.sequence),
  ].sort((a, b) => a - b);

  let prevSeq = 0;
  if (insertAfter !== null) {
    const ref = insertAfter.kind === "flight"
      ? strips.find((s) => s.callsign === insertAfter.callsign)
      : tacticalStrips.find((t) => t.id === insertAfter.id);
    if (!ref) return null;
    prevSeq = ref.sequence;
  }

  const nextSeq = baySeqs.find((seq) => seq > prevSeq) ?? null;
  return nextSeq === null ? prevSeq + 100 : Math.floor((prevSeq + nextSeq) / 2);
}

function runwayClearanceTargetBay(bay: string): Bay | null {
  if (bay === Bay.TaxiLwr) return Bay.Depart;
  if (bay === Bay.Final) return Bay.RwyArr;
  return null;
}

function shouldResetRunwayClearanceOnMove(currentBay: string, targetBay: Bay): boolean {
  if (currentBay === Bay.Depart) {
    return targetBay !== Bay.Depart && targetBay !== Bay.Airborne;
  }

  return currentBay === Bay.RwyArr && targetBay !== Bay.RwyArr;
}

export interface UpdateStrip {
  sid?: string
  eobt?: string;
  route?: string
  heading?: number;
  altitude?: number;
  stand?: string;
  ob?: boolean;
  remarks?: string;
  aircraft_type?: string;
  capabilities?: string;
}

export interface BroadcastNotification {
  message: string;
  from: string;
  receivedAt: number; // Unix timestamp in milliseconds from Date.now()
}

// Define the state interface for our store
export interface WebSocketState {
  removeStripBoardEntry:(callsign:string,expected?:StripRevision)=>boolean;
 restoreStripBoardEntry:(callsign:string)=>boolean;
 connectedFlightCandidates:ConnectedFlightCandidate[];
 connectedFlightSearchRequest:string|null;
 createLocalStrip:(local:LocalStripCreation)=>boolean;
 findConnectedFlights:(query:string)=>boolean;
 admitConnectedFlight:(flight:ConnectedFlightCandidate)=>boolean;
 ownPluginReady: boolean;
  observer: boolean;
  boardContext: import("@/api/sessions").BoardContext | null;
  boardDefinition: import("@/api/sessions").BoardDefinition | null;
  inboundDepartures: InboundDeparturesSnapshot | null;
  controllers: FrontendController[];
  strips: FrontendStrip[];
  tacticalStrips: TacticalStrip[];
  position: string;
  identifier: string;
  airport: string;
  textPilotInputs: TextPilotInputs | null;
  callsign: string;
  layout: string;
  resetLayoutRecommendation: string;
  displayedLayout: string;
  readOnly: boolean;
  reconciling: boolean;
  pendingAssumptions: Record<string, boolean>;
  positionAvailable: boolean;
  localIp: string;
  vacsClient: VacsClient;
  masterCallsign: string;
  followRecommendedLayout: boolean;
  layoutChooserOpen: boolean;
  layoutResetNonce: number;
  runwaySetup: RunwayConfiguration;
  initialCflByRunway: Record<string, number>;
  transitionAltitude: number;
  isInitialized: boolean;
  stripTransfers: Record<string, { from: string; to: string; isTagRequest: boolean }>;

  messages: MessageReceived[];
  broadcastNotifications: BroadcastNotification[];
  metar: string;
  arrAtisCode: string;
  depAtisCode: string;

  availableSids: SidInfo[];

  amanSelectedCallsign: string | null;
  amanEuroScopeSelectionRevision: number;
  amanEuroScopeSelectionGeneration: number;
  selectAMANFlight: (callsign: string | null) => void;
  amanSessionID: number | null;
  amanState: AMANState | null;
  amanPresentationStatus: AMANPresentationStatus;
  amanError: string | null;
  amanConnectionState: AMANConnectionState;
  amanAwaitingSnapshot: boolean;
  amanWarnings: AMANCurrentWarnings;
  amanFMPAuthority: boolean;
  /** FORCE FMP status for this client and its session, from the server. */
  amanForcedFMP: AMANFMPAuthority | null;
  /** Command ID of the FORCE FMP or release request awaiting a reply. */
  amanForceFMPCommandID: string | null;
  amanForceFMPRejection: string | null;
  /** Forces FMP (true) or releases a forced FMP (false). Returns false when not sent. */
  setAMANForcedFMP: (force: boolean) => boolean;
  amanPendingCommands: Record<string, AMANPendingCommand>;
  amanRebuildResult: AMANRebuildResult | null;
  amanCommandTypes: Record<string, AMANCommandType>;
  amanCommandRejections: Record<string, AMANCommandRejection>;
  amanSelectedView: AMANView;
  setAMANConnectionState: (connectionState: AMANConnectionState) => void;
  setAMANSelectedView: (view: AMANView) => void;
  sendAMANCommand: (intent: AMANCommandIntent) => string | null;
  dismissAMANCommandRejection: (commandID: string) => void;

  selectedCallsign: string | null;
  selectStrip: (callsign: string | null) => void;
  tagRequestArmed: boolean;
  setTagRequestArmed: (armed: boolean) => void;
  markArmed: boolean;
  setMarkArmed: (armed: boolean) => void;
  localMarked: Record<string, boolean>;
  setLocalMarked: (callsign: string, marked: boolean) => void;
  setDisplayedLayout: (layout: string) => void;
  setLayoutChooserOpen: (open: boolean) => void;
  resetLayout: () => void;

  contextMenu: { callsign: string; x: number; y: number } | null;
  openStripContextMenu: (callsign: string, pos: { x: number; y: number }) => void;
  closeStripContextMenu: () => void;
  validationDialogCallsign: string | null;
  openValidationDialog: (callsign: string) => void;
  closeValidationDialog: () => void;

  standAssignments: FrontendStandAssignmentEntry[];
  standBlocks: FrontendStandBlockEntry[];
  standArrivalRestrictions: FrontendStandArrivalRestrictionEntry[];
  satEnabled: boolean;

  occupyStand: (stand: string) => void;
  vacateStand: (stand: string, blockId: number, version: number) => void;
  requestManualStand: (callsign: string, stand: string, version: number, assignmentID?: number) => void;
  requestAutomaticStand: (callsign: string, version: number, assignmentID?: number) => void;
  confirmStandOverride: (callsign: string, stand: string, version: number, reason: string, assignmentID?: number) => void;
  acknowledgeStandAssignment: (callsign: string, version: number) => void;
  standActionRejection: ActionRejectedEvent | null;
  clearStandActionRejection: () => void;

  // actions
  move: (callsign: string, bay: Bay, clearance?: boolean, confirmedRemoval?: boolean, insertAfter?: StripRef | null, manualPlacement?: boolean) => void;
  moveToControlzone: (callsign: string) => void;
  generateSquawk: (callsign: string) => boolean;
  updateOrder: (callsign: string, insertAfter: StripRef | null) => void;
  sendMessage: (text: string, recipients: string[], format?: MessageFormat, recipientPositions?: string[]) => void;
  acknowledgeMessage: (id: number) => void;
  sendPrivateMessage: (callsign: string, message: string) => void;
  submitPrivateMessage: (callsign: string, message: string) => Promise<PrivateMessageSubmissionResult>;
  textPilotDraft: TextPilotDraft | null;
  textPilotReadbacks: Record<string, boolean>;
  openTextPilotMenu: (draft: TextPilotDraft) => void;
  closeTextPilotMenu: () => void;
  markTextPilotReadback: (key: string) => void;
  sendFrequencyMessage: (callsign: string, message: string, actions?: FrontendSendEvent[], clearance?: boolean, prepare?: boolean) => Promise<FrequencyMessageResult>;
  dismissMessage: (id: number) => void;
  updateStrip: (callsign: string, update: UpdateStrip) => void;
 annotateStrip:(callsign:string,field:keyof StripAnnotations,value?:string,enabled?:boolean,expected?:StripRevision)=>boolean;
 moveBoardStrip:(callsign:string,bay:string,after:string|null,expected?:StripRevision)=>boolean;
 updateBoardStrip:(callsign:string,fields:StripFieldEdit,expected?:StripRevision)=>boolean;
 /** RADIS ATC clearance (CLD): marks the strip cleared, then sets the airport's initial CFL. */
 giveRadisClearance:(callsign:string)=>boolean;
  setReleasePoint: (callsign: string, releasePoint: string) => void;
  setStartReq: (callsign: string, startReq: boolean) => void;
  issuePdcClearance: (callsign: string, remarks: string | null) => void;
  revertToVoice: (callsign: string) => void;
  transferStrip: (callsign: string, toPosition?: string) => void;
  selectNextController: (callsign: string, sector: string) => void;
  startRequestAndTransfer: (callsign: string) => Promise<boolean>;
  assumeStrip: (callsign: string) => void;
  forceAssumeStrip: (callsign: string) => void;
  pickupStrip: (callsign: string, bay: Bay) => void;
  freeStrip: (callsign: string) => void;
  cancelTransfer: (callsign: string) => void;
  requestTag: (callsign: string) => void;
  acceptTagRequest: (callsign: string) => void;
  toggleMarked: (callsign: string, marked: boolean) => void;
  runwayClearance: (callsign: string) => void;
  runwayConfirmation: (callsign: string) => void;
  resetRunwayClearance: (callsign: string) => void;
  cdmReady: (callsign: string, rea?: boolean) => void;
  /** RADIS off-block: stamp AOBT now (sent to vIFF), or clear it back to EOBT. */
  cdmOffBlock: (callsign: string, offBlock: boolean) => boolean;
  cdmDeicePlatformUpdate: (callsign: string, platform: string) => void;
  clxUpdateTobt: (callsign: string, tobt?: string) => void;
  clxOverrideValidation: (callsign: string, overrideKey: string) => void;
  assignRunway: (callsign: string, runway: string) => void;

  acknowledgeUnexpectedChange: (callsign: string, fieldName: string) => void;

  missedApproach: (callsign: string) => void;
  updateRunwayStatus: (pair: string, status: string) => void;

  // manual FPL actions
  createManualFPL: (callsign: string, ades: string, sid: string, ssr: string, eobt: string, aircraftType: string, fl: string, route: string, stand: string, rwyDep: string) => void;
  createVFRFPL: (callsign: string, aircraftType: string, personsOnBoard: number, ssr: string, fplType: string, language: string, remarks: string) => void;

  // tactical strip actions
  createTacticalStrip: (stripType: TacticalStripType, bay: string, label: string, aircraft: string) => void;
  deleteTacticalStrip: (id: number) => void;
  confirmTacticalStrip: (id: number) => void;
  forceAssumeTacticalStrip: (id: number) => void;
  markTacticalStrip: (id: number, marked: boolean) => void;
  startTacticalTimer: (id: number) => void;
  moveTacticalStrip: (id: number, insertAfter: StripRef | null, bay?: Bay) => void;

  acknowledgeValidationStatus: (callsign: string, activationKey: string) => void;
}

// Create the store using createVanilla
export const createWebSocketStore = (wsClient: WebSocketClient, retainedState?: WebSocketState, deferSubscriptions = false) => {
  const vacsClient = new VacsClient(wsClient);
  let disposed = false;
  let lifecycleVersion = 0;
  const subscriptions: Array<() => void> = [];
  const registrations: Array<() => (() => void) | undefined> = [];
  let attached = false;
  const on: WebSocketClient["on"] = (type, handler) => {
    registrations.push(() => wsClient.on(type, data => {if (!disposed) handler(data);}));
    return () => {};
  };
  const pendingFrequencyMessages = new Map<string, { callsign: string; session: number | null; position: string; resolve: (result: FrequencyMessageResult) => void; timeout: ReturnType<typeof setTimeout> }>();
  const pendingPrivateMessages = new Map<string, {
    callsign: string;
    session: number | null;
    position: string;
    resolve: (result: PrivateMessageSubmissionResult) => void;
    timeout: ReturnType<typeof setTimeout>;
  }>();
  const dismissedMessageIds = new Set<number>();
  const assumptionTimers = new Map<string, ReturnType<typeof setTimeout>>();
  const pendingReleasePoints = new Map<string, string[]>();
  const reconciliationToastID = `action-reconciliation-${crypto.randomUUID()}`;
  let reconciliationTimer: ReturnType<typeof setTimeout> | undefined;
  let reconciliationRequested = false;
  let reconciliationRequestID: string | null = null;
  let nextReconciliationRequestID = 0;
  let nextForceAssumeRequestId = 0;
  const pendingForceAssumeRoutes = new Map<string, {
    resolve: (nextOwners: string[]) => void;
    reject: (error: Error) => void;
    timeout: ReturnType<typeof setTimeout>;
  }>();
  // Initial state
  const initialState = {
    connectedFlightCandidates:[] as ConnectedFlightCandidate[], connectedFlightSearchRequest:null as string|null,
 ownPluginReady: false,
    observer: false,
    boardContext: null as import("@/api/sessions").BoardContext | null,
    boardDefinition: null as import("@/api/sessions").BoardDefinition | null,
    textPilotDraft: null,
    textPilotReadbacks: {},
    inboundDepartures: null as InboundDeparturesSnapshot | null,
    controllers: [],
    strips: [],
    tacticalStrips: [],
    position: '',
    identifier: '',
    airport: '',
    textPilotInputs: null as TextPilotInputs | null,
    callsign: '',
    layout: '',
    resetLayoutRecommendation: '',
    displayedLayout: '',
    readOnly: wsClient.hasBoardSelection?.() ?? false,
    reconciling: false,
    pendingAssumptions: {},
    positionAvailable: true,
    localIp: '',
    masterCallsign: '',
    followRecommendedLayout: true,
    layoutChooserOpen: false,
    layoutResetNonce: 0,
    runwaySetup: {
      departure: [],
      arrival: []
    },
    initialCflByRunway: {},
    transitionAltitude: 0,
    isInitialized: false,
    stripTransfers: {},
    messages: [],
    broadcastNotifications: [],
    metar: "",
    arrAtisCode: "",
    depAtisCode: "",
    availableSids: [],
    amanSelectedCallsign: null,
    amanEuroScopeSelectionRevision: 0,
    amanEuroScopeSelectionGeneration: 0,
    amanSessionID: null,
    amanState: null,
    amanPresentationStatus: "empty" as AMANPresentationStatus,
    amanError: null,
    amanConnectionState: "disconnected" as AMANConnectionState,
    amanAwaitingSnapshot: true,
    amanWarnings: currentWarningsFromAMANState(null),
    amanFMPAuthority: false,
    amanForcedFMP: null,
    amanForceFMPCommandID: null,
    amanForceFMPRejection: null,
    amanPendingCommands: {},
    amanRebuildResult: null,
    amanCommandTypes: {},
    amanCommandRejections: {},
    amanSelectedView: readAMANViewPreference() ?? AMAN_ALL_VIEW,
    selectedCallsign: null,
    tagRequestArmed: false,
    markArmed: false,
    localMarked: {},
    contextMenu: null,
    validationDialogCallsign: null,
    standAssignments: [],
    standActionRejection: null,
    standBlocks: [],
    standArrivalRestrictions: [],
    satEnabled: false,
  };

  // Carry only data into a fresh incarnation; never old closures, pending work,
  // drafts, menus or permissions. Airport/instance switches receive no seed.
  if (retainedState) {
    for (const key of Object.keys(initialState) as Array<keyof typeof initialState>) {
      if (key in retainedState) Object.assign(initialState, {[key]: retainedState[key]});
    }
    initialState.reconciling = false;
    initialState.pendingAssumptions = {};
    initialState.amanEuroScopeSelectionGeneration++;
    Object.assign(initialState, {connectedFlightCandidates:[],connectedFlightSearchRequest:null,readOnly:true, ownPluginReady:false, contextMenu:null, textPilotDraft:null, validationDialogCallsign:null, selectedCallsign:null, amanSelectedCallsign:null, amanEuroScopeSelectionRevision:0, markArmed:false, tagRequestArmed:false, amanPendingCommands:{}, amanCommandRejections:{}, amanCommandTypes:{}, amanFMPAuthority:false, amanForcedFMP:null, amanForceFMPCommandID:null, amanForceFMPRejection:null, amanAwaitingSnapshot:true, amanRebuildResult:null});
  }
  // Create the store
  const store = createStore<WebSocketState>()((set, get, api) => {
    const ensureWritable = () => !disposed && !get().readOnly && !get().reconciling;
    const sendIfWritable = (event: FrontendSendEvent) => {
      if (!ensureWritable()) {
        return false;
      }

      return wsClient.send(event) !== false;
    };

    const findStrip = (callsign: string) => get().strips.find((strip) => strip.callsign === callsign);
    const updateLocalStartReq = (callsign: string, startReq: boolean) => {
      store.setState(
        produce((state: WebSocketState) => {
          const stripIndex = state.strips.findIndex((strip) => strip.callsign === callsign);
          if (stripIndex !== -1) {
            state.strips[stripIndex].start_req = startReq;
          }
        }),
      );
    };
    const openValidationDialog = (callsign: string) => set({ validationDialogCallsign: callsign, contextMenu: null });

    const guardValidationAction = (callsign: string, action: ValidationAttemptedAction) => {
      const strip = findStrip(callsign);
      const myPosition = get().position;

      if (!strip || !isValidationBlockingForPosition(strip.validation_status, myPosition, strip.owner)) {
        return true;
      }

      if (action.type === "coordination_assume_request" && !strip.owner) {
        return true;
      }

      if (isValidationActionAllowed(strip.validation_status, action)) {
        return true;
      }

      openValidationDialog(callsign);
      return false;
    };

    const sendGuardedStripEvent = (
      callsign: string,
      attemptedAction: ValidationAttemptedAction,
      event: FrontendSendEvent,
    ) => {
      if (!guardValidationAction(callsign, attemptedAction)) {
        return false;
      }

      if (!sendIfWritable(event)) {
        return false;
      }

      return true;
    };

    const forceAssumeAndGetRoute = (callsign: string): Promise<string[]> => {
      if (!ensureWritable()) return Promise.reject(new Error("Own plugin is unavailable"));
      const requestId = `${callsign}-${++nextForceAssumeRequestId}`;

      return new Promise((resolve, reject) => {
        const timeout = setTimeout(() => {
          pendingForceAssumeRoutes.delete(requestId);
          toast.error("Timed out while assuming the strip.");
          reject(new Error("Timed out while assuming the strip."));
        }, 5_000);

        pendingForceAssumeRoutes.set(requestId, { resolve, reject, timeout });
        wsClient.send({
          type: ActionType.FrontendCoordinationForceAssumeRequest,
          callsign,
          request_id: requestId,
        });
      });
    };

    const updateStripFieldsFromPayload = (update: UpdateStrip): ValidationEditableField[] => {
      const fields: ValidationEditableField[] = [];

      if (update.sid !== undefined) fields.push("sid");
      if (update.eobt !== undefined) fields.push("eobt");
      if (update.route !== undefined) fields.push("route");
      if (update.heading !== undefined) fields.push("heading");
      if (update.altitude !== undefined) fields.push("altitude");
      if (update.stand !== undefined) fields.push("stand");
      if (update.remarks !== undefined) fields.push("remarks");
      if (update.aircraft_type !== undefined) fields.push("aircraft_type");
      if (update.capabilities !== undefined) fields.push("capabilities");

      return fields;
    };

    return {
     ...initialState,
     vacsClient,
     selectStrip: (callsign) => set((state) => {
       const transfer = callsign ? state.stripTransfers[callsign] : undefined;
       return { selectedCallsign: transfer && !transfer.isTagRequest ? null : callsign };
     }),
     selectAMANFlight: (callsign) => set({amanSelectedCallsign: callsign}),
     setAMANConnectionState: (connectionState) => set({
       amanConnectionState: connectionState,
       // React may publish the open state after the socket has already delivered
       // its snapshots. Only loss invalidates them; a late open effect must not
       // turn an accepted replacement back into a pending initialization.
       ...(connectionState === "disconnected" ? {amanAwaitingSnapshot: true, amanFMPAuthority: false, amanForcedFMP: null, amanForceFMPCommandID: null} : {}),
     }),
     setAMANSelectedView: (view) => {
       const selected = resolveAMANView(get().amanState, view);
       set({amanSelectedView: selected});
       writeAMANViewPreference(selected);
     },
     sendAMANCommand: (intent) => {
       const state = get();
       const coordinationDecision = intent.type === "aman.accept_coordination_request" || intent.type === "aman.reject_coordination_request";
       // Controllers may reorder their own STAR families; the server enforces which.
       const sequenceOrder = AMAN_SEQUENCE_ORDER_COMMANDS.has(intent.type);
       if (getAMANMutationBlockReason({
         state: state.amanState,
         connection_state: state.amanConnectionState,
         read_only: state.readOnly,
         has_fmp_authority: coordinationDecision || sequenceOrder || state.amanFMPAuthority,
       }) !== null || state.amanState === null) {
         return null;
       }

       const commandID = globalThis.crypto?.randomUUID?.()
         ?? `aman-${Date.now()}-${Object.keys(state.amanPendingCommands).length + 1}`;
       const message = createAMANCommand(intent, {
         command_id: commandID,
         expected_revision: intent.type.includes("coordination_request") ? state.amanState.coordination_revision ?? 0 : state.amanState.revision,
       });
       if (disposed || wsClient.send(message) === false) return null;
       set(produce((draft: WebSocketState) => {
         if (message.type === "aman.rebuild_arrival_sequence") draft.amanRebuildResult = null;
         draft.amanPendingCommands[commandID] = {
           command_id: commandID,
           type: message.type,
           expected_revision: message.data.expected_revision,
           ...("callsign" in message.data ? {callsign: message.data.callsign} : {}),
           ...("runway_group_id" in message.data ? {runway_group_id: message.data.runway_group_id} : {}),
           ...("runway_group_ids" in message.data ? {runway_group_ids: message.data.runway_group_ids} : {}),
           ...("arrivals_per_hour" in message.data ? {arrivals_per_hour: message.data.arrivals_per_hour} : {}),
           ...("effective_at" in message.data ? {effective_at: message.data.effective_at} : {}),
         };
         draft.amanCommandTypes[commandID] = message.type;
         const correlationIDs = Object.keys(draft.amanCommandTypes);
         if (correlationIDs.length > 100) {
           delete draft.amanCommandTypes[correlationIDs[0]];
         }
       }));
       return commandID;
     },
     dismissAMANCommandRejection: (commandID) => set(produce((state: WebSocketState) => {
       delete state.amanCommandRejections[commandID];
     })),
     setAMANForcedFMP: (force) => {
       const state = get();
       if (state.amanConnectionState !== "connected" || state.readOnly || state.amanForceFMPCommandID !== null) return false;
       const commandID = globalThis.crypto?.randomUUID?.() ?? `aman-force-fmp-${Date.now()}`;
       const message = createAMANForcedFMPCommand(force ? "aman.force_fmp" : "aman.release_forced_fmp", commandID);
       if (disposed || wsClient.send(message) === false) return false;
       set({amanForceFMPCommandID: commandID, amanForceFMPRejection: null});
       return true;
     },
     setTagRequestArmed: (armed) => set({ tagRequestArmed: armed, markArmed: armed ? false : get().markArmed, contextMenu: null }),
     setMarkArmed: (armed) => set({ markArmed: armed, tagRequestArmed: armed ? false : get().tagRequestArmed, contextMenu: null }),
    setLocalMarked: (callsign, marked) => set(produce((state: WebSocketState) => {
      state.localMarked[callsign] = marked;
    })),
    setDisplayedLayout: (layout) => {
      const normalizedLayout = normalizeLayout(layout);
      set({
        displayedLayout: normalizedLayout,
        // Manual companion views are not position-driven. Keep them open when
        // strip or controller updates change the recommended layout.
        followRecommendedLayout: !MANUAL_COMPANION_LAYOUTS.has(normalizedLayout) && normalizedLayout === get().layout,
      });
    },
    resetLayout: () => {
      for (const key of Object.keys(sessionStorage)) {
        if (key.includes("-bay-heights-")) sessionStorage.removeItem(key);
      }
      const state = get();
      const recommended = state.resetLayoutRecommendation || state.layout;
      set({
        displayedLayout: recommended,
        followRecommendedLayout: false,
        layoutResetNonce: get().layoutResetNonce + 1,
      });
    },
    setLayoutChooserOpen: (open) => set({ layoutChooserOpen: open }),
    openStripContextMenu: (callsign, pos) => set({ contextMenu: { callsign, x: pos.x, y: pos.y } }),
    closeStripContextMenu: () => set({ contextMenu: null }),
    openValidationDialog,
    closeValidationDialog: () => set({ validationDialogCallsign: null }),
    move: (callsign, bay, clearance = false, confirmedRemoval = false, insertAfter, manualPlacement = false) => set((state) => {
          const transfer = state.stripTransfers[callsign];
          if (transfer && !transfer.isTagRequest) return state;
          if (clearance && isTextPilot(state.strips.find(s => s.callsign === callsign))) {
            void get().sendFrequencyMessage(callsign, "", [{ type: ActionType.FrontendMove, callsign, bay, clearance: true }], true).then(result => {
              if (result.cancelled || disposed) return;
              if (!result.submitted) {
                toast.error(result.error ?? "Clearance text was not submitted");
                get().openTextPilotMenu({ callsign, variant: "clearance", actions: result.applied_actions ? [] : [{ type: ActionType.FrontendMove, callsign, bay, clearance: true }] });
              }
            });
            return state;
          }
          if (!sendGuardedStripEvent(callsign, { type: "move" }, {type: ActionType.FrontendMove, callsign, bay, clearance, confirmed_removal: confirmedRemoval, ...(manualPlacement ? { manual_placement: true } : {}), ...(insertAfter !== undefined ? { ordered: true, insert_after: insertAfter } : {})})) {
            return state;
          }

           return produce((state: WebSocketState) => {
             const stripIndex = state.strips.findIndex(strip => strip.callsign === callsign);
              if (stripIndex !== -1) {
                const currentBay = state.strips[stripIndex].bay;
                state.strips[stripIndex].bay = bay;
                state.strips[stripIndex].sequence = (insertAfter !== undefined ? sequenceAfter(state.strips, state.tacticalStrips, bay, callsign, insertAfter) : null)
                  ?? nextSequenceAtEndOfBay(state.strips, state.tacticalStrips, bay, callsign);
                if (currentBay === Bay.Stand && bay !== Bay.Stand) {
                  state.strips[stripIndex].start_req = false;
                }
                if (currentBay !== Bay.RwyArr && bay === Bay.RwyArr) {
                  state.strips[stripIndex].runway_cleared = true;
                  state.strips[stripIndex].runway_confirmed = !hasOtherRwyArrStrip(callsign, state.strips, state.tacticalStrips);
                } else if (shouldResetRunwayClearanceOnMove(currentBay, bay)) {
                  state.strips[stripIndex].runway_cleared = false;
                  state.strips[stripIndex].runway_confirmed = false;
                }
             }
             return state;
           })(state)
       }
     ),
     moveToControlzone: (callsign) => set((state) => {
         const bay = Bay.Controlzone;
         const transfer = state.stripTransfers[callsign];
         if (transfer && !transfer.isTagRequest) return state;
         if (!sendGuardedStripEvent(callsign, { type: "move" }, { type: ActionType.FrontendMove, callsign, bay })) {
           return state;
         }

         return produce((draft: WebSocketState) => {
           const stripIndex = draft.strips.findIndex((strip) => strip.callsign === callsign);
           if (stripIndex !== -1) {
             const currentBay = draft.strips[stripIndex].bay;
             draft.strips[stripIndex].bay = bay;
             draft.strips[stripIndex].sequence = nextSequenceAtEndOfBay(draft.strips, draft.tacticalStrips, bay, callsign);
             if (currentBay === Bay.Stand) {
               draft.strips[stripIndex].start_req = false;
             }
             if (shouldResetRunwayClearanceOnMove(currentBay, bay)) {
               draft.strips[stripIndex].runway_cleared = false;
               draft.strips[stripIndex].runway_confirmed = false;
             }
           }
         })(state);
      }),
    generateSquawk: (callsign) => {
      return sendGuardedStripEvent(callsign, { type: "generate_squawk" }, {type: ActionType.FrontendGenerateSquawk, callsign});
    },



    removeStripBoardEntry(callsign,expected){const state=get(),revision=expected??stripRevision(findStrip(callsign),state.boardDefinition);return !!revision && state.ownPluginReady && !!state.boardDefinition?.actions.includes("strip.remove") && sendIfWritable({type:"strip.remove",callsign,...revision});},
    restoreStripBoardEntry(callsign){const state=get(),revision=stripRevision(findStrip(callsign),state.boardDefinition);return !!revision && state.ownPluginReady && !!state.boardDefinition?.actions.includes("strip.restore") && sendIfWritable({type:"strip.restore",callsign,...revision});},
    createLocalStrip(local){const state=get(),definition=state.boardDefinition;if(!state.ownPluginReady || !definition?.actions.includes("strip.create-local"))return false;return sendIfWritable({type:"strip.create-local",...local,definition_revision:definition.definition_revision});},
    findConnectedFlights(query){const state=get(),definition=state.boardDefinition;if(!state.ownPluginReady || !definition?.actions.includes("flight.find-connected"))return false;const request_id=crypto.randomUUID();if(!sendIfWritable({type:"flight.find-connected",request_id,query,definition_revision:definition.definition_revision}))return false;set({connectedFlightSearchRequest:request_id,connectedFlightCandidates:[]});return true;},
    admitConnectedFlight(flight){const state=get(),definition=state.boardDefinition;if(!state.ownPluginReady || !definition?.actions.includes("strip.admit-connected"))return false;return sendIfWritable({type:"strip.admit-connected",flight,definition_revision:definition.definition_revision});},
    annotateStrip(callsign,field,value="",enabled=false,expected){
      const state=get(), strip=findStrip(callsign),revision=expected??stripRevision(strip,state.boardDefinition);
      return !!revision && state.ownPluginReady && !!state.boardDefinition?.actions.includes("strip.annotate") && sendIfWritable({type:"strip.annotate",callsign,...revision,field,value,enabled});
    },
    moveBoardStrip(callsign,bay,after,expected){
      const state=get(),revision=expected??stripRevision(findStrip(callsign),state.boardDefinition);
      return !!revision && state.ownPluginReady && !!state.boardDefinition?.board_state?.revisioned && sendIfWritable({type:ActionType.FrontendMove,callsign,bay,revision,ordered:true,insert_after:after?{kind:"flight",callsign:after}:null});
    },
    updateBoardStrip(callsign,fields,expected){
      const state=get(),revision=expected??stripRevision(findStrip(callsign),state.boardDefinition);
      return !!revision && state.ownPluginReady && !!state.boardDefinition?.board_state?.revisioned && sendIfWritable({type:ActionType.FrontendUpdateStripData,callsign,...fields,revision});
    },
    giveRadisClearance(callsign){
      const state=get(), strip=findStrip(callsign);
      if (!strip || !state.annotateStrip(callsign,"cld","",true)) return false;
      // The runway's initial CFL, or the airport's single standard level when the strip has no runway yet.
      const levels=[...new Set(Object.values(state.initialCflByRunway))];
      const cfl=(strip.runway && state.initialCflByRunway[strip.runway]) || (levels.length===1 ? levels[0] : 0);
      if (!cfl || strip.cleared_altitude===cfl) return true;
      // Both writes are fenced on the strip version, so the CFL waits for the CLD mark to land.
      let unsubscribe=()=>{};
      const timeout=setTimeout(()=>unsubscribe(),5000);
      unsubscribe=api.subscribe(next=>{
        const current=next.strips.find(s=>s.callsign===callsign);
        if (current && current.id===strip.id && (current.version===strip.version || !current.board_state?.annotations.cld)) return;
        clearTimeout(timeout); unsubscribe();
        if (current && current.id===strip.id && current.cleared_altitude!==cfl) get().updateBoardStrip(callsign,{altitude:cfl});
      });
      return true;
    },
    updateStrip(callsign: string, update: UpdateStrip) {
      const strip = findStrip(callsign);
      if (!strip || (strip.owner && strip.owner !== get().position)) return;
      // Compare against current store data, including changes since a dialog
      // opened. Never submit an unchanged blur or optimistic duplicate.
      update = Object.fromEntries(Object.entries(update).filter(([field, value]) => {
        if (value === undefined) return false;
        const current = field === "altitude" ? strip.cleared_altitude : strip[field as keyof FrontendStrip];
        return field === "eobt" ? normalizeCdmTime(String(value)) !== normalizeCdmTime(strip.eobt) : value !== current;
      })) as UpdateStrip;
      if (Object.keys(update).length === 0) return;
      const fields = updateStripFieldsFromPayload(update);
      const normalizedEobt = update.eobt === undefined ? undefined : normalizeCdmTime(update.eobt);
      if (!sendGuardedStripEvent(callsign, { type: "update_strip", fields }, {
        type: ActionType.FrontendUpdateStripData,
        callsign,
        eobt: normalizedEobt,
        route: update.route,
        sid: update.sid,
        heading: update.heading,
        altitude: update.altitude,
        stand: update.stand,
        ob: update.ob,
        remarks: update.remarks,
        aircraft_type: update.aircraft_type,
      })) {
        return;
      }

      set((state) =>
        produce(state, (draft: WebSocketState) => {
          const stripIndex = draft.strips.findIndex(strip => strip.callsign === callsign);
          if (stripIndex !== -1) {
            if (update.sid !== undefined) {
              draft.strips[stripIndex].sid = update.sid;
            }
            if (update.eobt !== undefined) {
              draft.strips[stripIndex].eobt = normalizeCdmTime(update.eobt);
            }
            if (update.route !== undefined) {
              draft.strips[stripIndex].route = update.route;
            }
            if ("heading" in update && update.heading !== undefined) {
              draft.strips[stripIndex].heading = update.heading;
            }
            if ("altitude" in update && update.altitude !== undefined) {
              draft.strips[stripIndex].cleared_altitude = update.altitude;
            }
            if (update.stand !== undefined) {
              draft.strips[stripIndex].stand = update.stand;
            }
            if (update.ob !== undefined) {
              draft.strips[stripIndex].ob = update.ob;
            }
            if (update.remarks !== undefined) {
              draft.strips[stripIndex].remarks = update.remarks;
            }
            if (update.aircraft_type !== undefined) {
              draft.strips[stripIndex].aircraft_type = update.aircraft_type;
            }
            if (update.capabilities !== undefined) {
              draft.strips[stripIndex].capabilities = update.capabilities;
            }
          }
        })
      );
    },
    updateOrder: (callsign, insertAfter) => set((state) => {
      if (!sendGuardedStripEvent(callsign, { type: "update_order" }, {type: ActionType.FrontendUpdateOrder, callsign: callsign, insert_after: insertAfter})) {
        return state;
      }

      return produce((draft: WebSocketState) => {
        // Optimistically update sequence using the same midpoint formula as the backend
        const stripIndex = draft.strips.findIndex(strip => strip.callsign === callsign)
        if (stripIndex === -1) return;

        const strip = draft.strips[stripIndex];
        const bay = strip.bay;

        // All sequences in the bay except the strip being moved, sorted ascending
        const baySeqs = [
          ...draft.strips.filter(s => s.bay === bay && s.callsign !== strip.callsign).map(s => s.sequence),
          ...draft.tacticalStrips.filter(t => t.bay === bay).map(t => t.sequence),
        ].sort((a, b) => a - b);

        let prevSeq: number;
        let nextSeq: number | null;

        if (insertAfter === null) {
          prevSeq = 0;
          nextSeq = baySeqs[0] ?? null;
        } else if (insertAfter.kind === 'flight' && insertAfter.callsign) {
          const afterStrip = draft.strips.find(s => s.callsign === insertAfter.callsign);
          if (!afterStrip) return;
          prevSeq = afterStrip.sequence;
          const afterIdx = baySeqs.indexOf(prevSeq);
          nextSeq = baySeqs[afterIdx + 1] ?? null;
        } else if (insertAfter.kind === 'tactical' && insertAfter.id !== undefined) {
          const afterTactical = draft.tacticalStrips.find(t => t.id === insertAfter.id);
          if (!afterTactical) return;
          prevSeq = afterTactical.sequence;
          const afterIdx = baySeqs.indexOf(prevSeq);
          nextSeq = baySeqs[afterIdx + 1] ?? null;
        } else {
          return;
        }

        draft.strips[stripIndex].sequence = nextSeq === null
          ? prevSeq + 100
          : Math.floor((prevSeq + nextSeq) / 2);
      })(state)
    }),
    sendMessage: (text, recipients, format = "AUTO", recipient_positions = []) => {
      sendIfWritable({type: ActionType.FrontendSendMessage, text, recipients, recipient_positions, format});
    },
    acknowledgeMessage: (id) => {
      sendIfWritable({type: ActionType.FrontendAcknowledgeMessage, id});
    },
    openTextPilotMenu: (draft) => { if (ensureWritable()) set({ textPilotDraft: draft }); },
    closeTextPilotMenu: () => set({ textPilotDraft: null }),
    markTextPilotReadback: (key) => set((state) => ({ textPilotReadbacks: { ...state.textPilotReadbacks, [key]: true } })),
    sendFrequencyMessage: (callsign, message, actions = [], clearance = false, prepare = false) => new Promise((resolve) => {
      const request_id = crypto.randomUUID();
      const failure = (error: string, applied_actions = 0): FrequencyMessageResult => ({ type: "frequency_message_result", request_id, callsign, submitted: false, error, applied_actions });
      if (!ensureWritable() || !wsClient.isConnected()) { resolve(failure("Connect to FlightStrips before sending")); return; }
      if ([...pendingFrequencyMessages.values()].some(p => p.callsign === callsign)) { resolve(failure("A message for this aircraft is already pending")); return; }
      const timeout = setTimeout(() => {
        pendingFrequencyMessages.delete(request_id);
        // Never replay operational actions when their outcome is unknown.
        resolve(failure("Submission unconfirmed. Check EuroScope before sending again.", actions.length));
      }, 12000);
      pendingFrequencyMessages.set(request_id, { callsign, session: get().amanSessionID, position: get().position, resolve, timeout });
      if (wsClient.send({ type: ActionType.FrontendSendFrequencyMessage, request_id, callsign, message, actions, clearance, prepare }) === false) {
        clearTimeout(timeout); pendingFrequencyMessages.delete(request_id); resolve(failure("Disconnected before sending"));
      }
    }),
    sendPrivateMessage: (callsign, message) => {
      sendIfWritable({type: ActionType.FrontendSendPrivateMessage, callsign, message});
    },
    submitPrivateMessage: (callsign, message) => new Promise(resolve => {
      const {amanSessionID: session, position, ownPluginReady} = get();
      if (!ensureWritable() || !ownPluginReady) {
        resolve({queued: false, error: "Connect your EuroScope plugin before sending"});
        return;
      }
      const request_id = crypto.randomUUID();
      const timeout = setTimeout(() => {
        pendingPrivateMessages.delete(request_id);
        resolve({queued: false, error: "No queue status received. Check EuroScope before sending again."});
      }, 12_000);
      pendingPrivateMessages.set(request_id, {callsign, session, position, resolve, timeout});
      if (!sendIfWritable({type: ActionType.FrontendSubmitPrivateMessage, callsign, message, request_id})) {
        clearTimeout(timeout);
        pendingPrivateMessages.delete(request_id);
        resolve({queued: false, error: "FlightStrips could not submit the message. Try again when connected."});
      }
    }),
    dismissMessage: (id) => {
      dismissedMessageIds.add(id);
      store.setState(
        produce((state: WebSocketState) => {
          state.messages = state.messages.filter(m => m.id !== id);
        })
      );
    },
    setReleasePoint: (callsign, releasePoint) => {
      const strip = findStrip(callsign);
      if (!strip) return;
      const pending = pendingReleasePoints.get(callsign) ?? [];
      if ((pending.at(-1) ?? strip.release_point) === releasePoint) return;
      // A non-owner can coordinate a change to an existing assignment.
      if (!strip.release_point && strip.owner && strip.owner !== get().position) return;
      if (sendGuardedStripEvent(callsign, { type: "release_point" }, {type: ActionType.FrontendReleasePoint, callsign: callsign, release_point: releasePoint})) {
        pending.push(releasePoint);
        pendingReleasePoints.set(callsign, pending);
      }
    },
    setStartReq: (callsign, startReq) => {
      if (!sendIfWritable({ type: ActionType.FrontendStartReq, callsign, start_req: startReq })) {
        return;
      }
      updateLocalStartReq(callsign, startReq);
    },
    issuePdcClearance: (callsign, remarks) => {
      if (!sendIfWritable({type: ActionType.FrontendIssuePdcClearanceRequest, callsign, remarks})) {
        return;
      }

      return produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === callsign)
        if (stripIndex !== -1) {
          state.strips[stripIndex].pdc_state = "CLEARED"
        }
      })
    },
    revertToVoice: (callsign) => {
      if (!sendIfWritable({type: ActionType.FrontendRevertToVoiceRequest, callsign})) {
        return;
      }

      return produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === callsign)
        if (stripIndex !== -1) {
          state.strips[stripIndex].pdc_state = "REVERT_TO_VOICE"
        }
      })
    },
    selectNextController: (callsign, sector) => {
      sendGuardedStripEvent(callsign, { type: "coordination_transfer_request" }, {
        type: ActionType.FrontendNextControllerSelect, callsign, sector,
      });
    },
    transferStrip: (callsign, toPosition) => {
      const version = lifecycleVersion;
      const strip = get().strips.find((candidate) => candidate.callsign === callsign);
      const isEstView = get().displayedLayout === "EST";

      if (!guardValidationAction(callsign, { type: "coordination_transfer_request" }) || !ensureWritable()) {
        return;
      }

      // The EST board is deliberately shared by every controller. The backend
      // still requires an owner for a transfer, so wait for the new route after
      // claiming a foreign strip before sending the transfer.
      if (isEstView && strip?.owner !== get().position) {
        void forceAssumeAndGetRoute(callsign)
          .then((nextOwners) => {
            if (disposed || version !== lifecycleVersion || !ensureWritable()) return;
            const target = toPosition ?? nextOwners[0];
            if (!target) {
              toast.error("Cannot transfer: no next controller.");
              return;
            }
            if (sendIfWritable({ type: ActionType.FrontendCoordinationTransferRequest, callsign, to: target })) {
              updateLocalStartReq(callsign, false);
            }
          })
          .catch(() => {});
        return;
      }

      sendIfWritable({
        type: ActionType.FrontendCoordinationTransferRequest,
        callsign,
        ...(toPosition ? { to: toPosition } : {}),
      });
      updateLocalStartReq(callsign, false);
    },
    startRequestAndTransfer: async (callsign) => {
      const version = lifecycleVersion;
      if (!guardValidationAction(callsign, { type: "coordination_transfer_request" }) || !ensureWritable()) {
        return false;
      }

      const strip = findStrip(callsign);
      if (!strip) {
        return false;
      }

      let nextOwners = strip.next_controllers;
      if (get().displayedLayout === "EST" && strip.owner !== get().position) {
        try {
          nextOwners = await forceAssumeAndGetRoute(callsign);
        } catch {
          return false;
        }
      }

      if (disposed || version !== lifecycleVersion || !ensureWritable()) return false;
      const target = nextOwners[0];
      if (!target) {
        toast.error("Cannot transfer: no next controller.");
        return false;
      }

      if (!sendIfWritable({ type: ActionType.FrontendCoordinationTransferRequest, callsign, to: target, start_req_transfer: true })) {
        return false;
      }
      return true;
    },
    assumeStrip: (callsign) => {
      const strip = findStrip(callsign);
      const transfer = get().stripTransfers[callsign];
      const incoming = transfer && !transfer.isTagRequest && transfer.to === get().position && transfer.from !== get().position;
      if (!strip || (strip.owner === get().position && !incoming) || get().pendingAssumptions[callsign]) return;
      if (sendGuardedStripEvent(callsign, { type: "coordination_assume_request" }, { type: ActionType.FrontendCoordinationAssumeRequest, callsign })) {
        set(state => ({ pendingAssumptions: { ...state.pendingAssumptions, [callsign]: true } }));
        assumptionTimers.set(callsign, setTimeout(() => requestReconciliation(), 5_000));
      }
    },
    // forceAssumeStrip: takes ownership regardless of next owners or any active transfer
    forceAssumeStrip: (callsign) => {
      sendIfWritable({ type: ActionType.FrontendCoordinationForceAssumeRequest, callsign });
    },
    // pickupStrip: assume if needed, then move to bay in one action (used when selecting from ARR/startup popups)
    pickupStrip: (callsign, bay) => {
      const transfer = get().stripTransfers[callsign];
      if (transfer && !transfer.isTagRequest) return;
      const strip = get().strips.find((candidate) => candidate.callsign === callsign);
      const myPosition = get().position;
      if (!strip || !myPosition || strip.owner !== myPosition) {
        get().forceAssumeStrip(callsign);
      }
      get().move(callsign, bay);
    },
    freeStrip: (callsign) => {
      sendGuardedStripEvent(callsign, { type: "coordination_free_request" }, { type: ActionType.FrontendCoordinationFreeRequest, callsign });
    },
     cancelTransfer: (callsign) => {
       sendIfWritable({ type: ActionType.FrontendCoordinationCancelTransferRequest, callsign });
     },
     requestTag: (callsign) => {
        if (!ensureWritable()) {
          return;
        }
        if (!guardValidationAction(callsign, { type: "coordination_tag_request" })) {
          return;
        }
        set({ tagRequestArmed: false });
        wsClient.send({ type: ActionType.FrontendCoordinationTagRequest, callsign });
       },
    acceptTagRequest: (callsign) => {
      sendGuardedStripEvent(callsign, { type: "coordination_accept_tag_request" }, { type: ActionType.FrontendCoordinationAcceptTagRequest, callsign });
    },
    cdmReady: (callsign, rea = false) => {
      sendGuardedStripEvent(callsign, { type: "cdm_ready" }, { type: ActionType.FrontendCdmReady, callsign, ...(rea ? { rea: true } : {}) });
    },
    cdmOffBlock: (callsign, offBlock) => sendIfWritable({ type: ActionType.FrontendCdmOffBlock, callsign, off_block: offBlock }),
    cdmDeicePlatformUpdate: (callsign, platform) => {
      sendIfWritable({
        type: EventType.FrontendCdmDeicePlatformUpdate,
        callsign,
        platform,
      });
    },
    clxUpdateTobt: (callsign, tobt) => {
      sendIfWritable({ type: ActionType.FrontendClxUpdateTobt, callsign, ...(tobt ? { tobt } : {}) });
    },
    clxOverrideValidation: (callsign, overrideKey) => {
      sendIfWritable({ type: ActionType.FrontendClxOverrideValidation, callsign, override_key: overrideKey });
    },
    assignRunway: (callsign, runway) => {
      const strip = findStrip(callsign);
      if (!strip || strip.runway === runway || (strip.owner && strip.owner !== get().position)) return;
      if (!sendGuardedStripEvent(callsign, { type: "update_strip", fields: ["runway"] }, { type: ActionType.FrontendUpdateStripData, callsign, runway })) {
        return;
      }
      store.setState(
        produce((state: WebSocketState) => {
          const idx = state.strips.findIndex(s => s.callsign === callsign);
          if (idx !== -1) state.strips[idx].runway = runway;
        })
      );
    },
    toggleMarked: (callsign, marked) => {
      if (!ensureWritable()) {
        return;
      }
      set({ markArmed: false });
      if (wsClient.send({ type: ActionType.FrontendMarked, callsign, marked }) === false) return;
      store.setState(
        produce((state: WebSocketState) => {
          const idx = state.strips.findIndex(s => s.callsign === callsign);
          if (idx !== -1) state.strips[idx].marked = marked;
        })
      );
    },
     runwayClearance: (callsign) => {
       if (isTextPilot(get().strips.find(s => s.callsign === callsign))) {
         void get().sendFrequencyMessage(callsign, "", [{ type: ActionType.FrontendRunwayClearance, callsign }], false, true).then(result => {
              if (result.cancelled || disposed) return;
           const strip = get().strips.find(s => s.callsign === callsign);
           if (!result.prepared || !strip) { toast.error(result.error ?? "Runway action rejected"); return; }
           get().openTextPilotMenu({ callsign, variant: "runway", confirmed: result.runway_confirmed, arrival: strip.destination === get().airport && strip.origin !== get().airport });
         });
         return;
       }

       if (!sendGuardedStripEvent(callsign, { type: "runway_clearance" }, { type: ActionType.FrontendRunwayClearance, callsign })) {
         return;
       }
       store.setState(
         produce((state: WebSocketState) => {
           const idx = state.strips.findIndex(s => s.callsign === callsign);
           if (idx !== -1) {
             // Auto-confirm if no other strips on the same runway are already confirmed.
             const thisRunway = state.strips[idx].runway;
             const hasConfirmed = !!thisRunway && state.strips.some(s => s.callsign !== callsign && s.runway_confirmed && s.runway === thisRunway);
             const targetBay = runwayClearanceTargetBay(state.strips[idx].bay);
             const hasRwyArrOccupant = targetBay === Bay.RwyArr && hasOtherRwyArrStrip(callsign, state.strips, state.tacticalStrips);
             state.strips[idx].runway_cleared = true;
             state.strips[idx].runway_confirmed = targetBay === Bay.RwyArr ? !hasRwyArrOccupant : !hasConfirmed;
             if (targetBay !== null) {
               state.strips[idx].bay = targetBay;
               state.strips[idx].sequence = nextSequenceAtEndOfBay(state.strips, state.tacticalStrips, targetBay, callsign);
             }
           }
         })
       );
     },
     runwayConfirmation: (callsign) => {
      const state = get();
      const strip = state.strips.find(candidate => candidate.callsign === callsign);
      if (strip?.bay === Bay.RwyArr && (!state.position || strip.owner !== state.position)) {
        return;
      }
      if (
        strip?.bay === Bay.RwyArr &&
        state.strips.some(candidate =>
          candidate.callsign !== callsign &&
          candidate.bay === Bay.RwyArr &&
          candidate.runway_cleared &&
          candidate.runway_confirmed
        )
      ) {
        return;
      }
       if (isTextPilot(get().strips.find(s => s.callsign === callsign))) {
         void get().sendFrequencyMessage(callsign, "", [{ type: ActionType.FrontendRunwayConfirmation, callsign }], false, true).then(result => {
              if (result.cancelled || disposed) return;
           const strip = get().strips.find(s => s.callsign === callsign);
           if (!result.prepared || !strip) { toast.error(result.error ?? "Runway action rejected"); return; }
           get().openTextPilotMenu({ callsign, variant: "runway", confirmed: result.runway_confirmed, arrival: strip.destination === get().airport && strip.origin !== get().airport });
         });
         return;
       }

      if (!sendGuardedStripEvent(callsign, { type: "runway_confirmation" }, { type: ActionType.FrontendRunwayConfirmation, callsign })) {
        return;
      }
      if (strip?.bay === Bay.RwyArr) {
        store.setState(
          produce((state: WebSocketState) => {
            const idx = state.strips.findIndex(s => s.callsign === callsign);
            if (idx !== -1) {
              state.strips[idx].runway_cleared = true;
              state.strips[idx].runway_confirmed = true;
            }
          })
        );
        return;
      }
      store.setState(
        produce((state: WebSocketState) => {
          const idx = state.strips.findIndex(s => s.callsign === callsign);
          if (idx !== -1) {
            state.strips[idx].runway_confirmed = true;
          }
        })
      );
    },
    resetRunwayClearance: (callsign) => {
      const state = get();
      const strip = state.strips.find(candidate => candidate.callsign === callsign);
      if (strip?.bay === Bay.RwyArr && (!state.position || strip.owner !== state.position)) return;
      if (!sendGuardedStripEvent(callsign, { type: "runway_clearance" }, { type: ActionType.FrontendResetRunwayClearance, callsign })) {
       return;
      }
      store.setState(
       produce((state: WebSocketState) => {
         const idx = state.strips.findIndex(strip => strip.callsign === callsign);
         if (idx !== -1) {
           state.strips[idx].runway_cleared = false;
           state.strips[idx].runway_confirmed = false;
         }
       })
      );
    },
    acknowledgeUnexpectedChange: (callsign, fieldName) => {
      if (!sendIfWritable({ type: ActionType.FrontendAcknowledgeUnexpectedChange, callsign, field_name: fieldName })) {
        return;
      }
      store.setState(
        produce((state: WebSocketState) => {
          const idx = state.strips.findIndex(s => s.callsign === callsign);
          if (idx !== -1) {
            state.strips[idx].unexpected_change_fields = (state.strips[idx].unexpected_change_fields ?? []).filter(f => f !== fieldName);
            if (!(state.strips[idx].controller_modified_fields ?? []).includes(fieldName)) {
              state.strips[idx].controller_modified_fields = [
                ...(state.strips[idx].controller_modified_fields ?? []),
                fieldName,
              ];
            }
          }
        })
      );
    },
    missedApproach: (callsign) => {
      sendIfWritable({ type: ActionType.FrontendMissedApproach, callsign });
    },
    updateRunwayStatus: (pair, status) => {
      sendIfWritable({ type: ActionType.FrontendUpdateRunwayStatus, pair, status });
    },
    createManualFPL: (callsign, ades, sid, ssr, eobt, aircraftType, fl, route, stand, rwyDep) => {
      sendIfWritable({ type: ActionType.FrontendCreateManualFPL, callsign, ades, sid, ssr, eobt: normalizeCdmTime(eobt), aircraft_type: aircraftType, fl, route, stand, rwy_dep: rwyDep });
    },
    createVFRFPL: (callsign, aircraftType, personsOnBoard, ssr, fplType, language, remarks) => {
      sendIfWritable({ type: ActionType.FrontendCreateVFRFPL, callsign, aircraft_type: aircraftType, persons_on_board: personsOnBoard, ssr, fpl_type: fplType, language, remarks });
    },
    createTacticalStrip:(stripType, bay, label, aircraft) => {
      sendIfWritable({ type: ActionType.FrontendCreateTacticalStrip, strip_type: stripType, bay, label, aircraft });
    },
    deleteTacticalStrip: (id) => {
      sendIfWritable({ type: ActionType.FrontendDeleteTacticalStrip, id });
    },
    confirmTacticalStrip: (id) => {
      sendIfWritable({ type: ActionType.FrontendConfirmTacticalStrip, id });
    },
    forceAssumeTacticalStrip: (id) => {
      sendIfWritable({ type: ActionType.FrontendForceAssumeTacticalStrip, id });
    },
    markTacticalStrip: (id, marked) => {
      sendIfWritable({ type: ActionType.FrontendMarkTacticalStrip, id, marked });
    },
    startTacticalTimer: (id) => {
      sendIfWritable({ type: ActionType.FrontendStartTacticalTimer, id });
    },
    moveTacticalStrip: (id, insertAfter, bay) => set((state) => {
      const tacticalStrip = state.tacticalStrips.find((strip) => strip.id === id);
      if (!tacticalStrip || tacticalStrip.owner !== state.position) {
        return state;
      }

      if (!sendIfWritable({ type: ActionType.FrontendMoveTacticalStrip, id, insert_after: insertAfter, bay })) {
        return state;
      }

      return produce((draft: WebSocketState) => {
        const idx = draft.tacticalStrips.findIndex(t => t.id === id);
        if (idx === -1) return;

        const targetBay = bay ?? draft.tacticalStrips[idx].bay;

        // All sequences in the bay except the strip being moved, sorted ascending
        const baySeqs = [
          ...draft.strips.filter(s => s.bay === targetBay).map(s => s.sequence),
          ...draft.tacticalStrips.filter(t => t.bay === targetBay && t.id !== id).map(t => t.sequence),
        ].sort((a, b) => a - b);

        let prevSeq: number;
        let nextSeq: number | null;

        if (insertAfter === null) {
          prevSeq = 0;
          nextSeq = baySeqs[0] ?? null;
        } else if (insertAfter.kind === 'flight' && insertAfter.callsign) {
          const afterStrip = draft.strips.find(s => s.callsign === insertAfter.callsign);
          if (!afterStrip) return;
          prevSeq = afterStrip.sequence;
          const afterIdx = baySeqs.indexOf(prevSeq);
          nextSeq = baySeqs[afterIdx + 1] ?? null;
        } else if (insertAfter.kind === 'tactical' && insertAfter.id !== undefined) {
          const afterTactical = draft.tacticalStrips.find(t => t.id === insertAfter.id);
          if (!afterTactical) return;
          prevSeq = afterTactical.sequence;
          const afterIdx = baySeqs.indexOf(prevSeq);
          nextSeq = baySeqs[afterIdx + 1] ?? null;
        } else {
          return;
        }

        draft.tacticalStrips[idx].bay = targetBay;
        draft.tacticalStrips[idx].sequence = nextSeq === null
          ? prevSeq + 100
          : Math.floor((prevSeq + nextSeq) / 2);
      })(state);
    }),

    acknowledgeValidationStatus: (callsign, activationKey) => {
      sendIfWritable({ type: ActionType.FrontendAcknowledgeValidationStatus, callsign, activation_key: activationKey });
    },

    occupyStand: (stand) => {
      sendIfWritable({ type: ActionType.FrontendStandBlockCreate, stand, reason: "Manual block" });
    },

    vacateStand: (stand, blockId, version) => {
      sendIfWritable({ type: ActionType.FrontendStandBlockRemove, stand, block_id: blockId, version });
    },
    requestManualStand: (callsign, stand, version, assignmentID) => {
      store.setState({ standActionRejection: null });
      sendIfWritable({ type: ActionType.FrontendStandAssignmentManualRequest, callsign, stand, version, ...(assignmentID === undefined ? {} : { assignment_id: assignmentID }) });
    },
    requestAutomaticStand: (callsign, version, assignmentID) => {
      store.setState({ standActionRejection: null });
      sendIfWritable({ type: ActionType.FrontendStandAssignmentAutomaticRequest, callsign, version, ...(assignmentID === undefined ? {} : { assignment_id: assignmentID }) });
    },
    confirmStandOverride: (callsign, stand, version, reason, assignmentID) => {
      store.setState({ standActionRejection: null });
      sendIfWritable({ type: ActionType.FrontendStandAssignmentConfirmedOverride, callsign, stand, version, reason, ...(assignmentID === undefined ? {} : { assignment_id: assignmentID }) });
    },
    acknowledgeStandAssignment: (callsign, version) => {
      sendIfWritable({ type: ActionType.FrontendStandAssignmentAcknowledge, callsign, version });
    },
    clearStandActionRejection: () => store.setState({ standActionRejection: null }),
  }});

  const clearAssumption = (callsign: string) => {
    clearTimeout(assumptionTimers.get(callsign));
    assumptionTimers.delete(callsign);
    store.setState(produce((state: WebSocketState) => { delete state.pendingAssumptions[callsign]; }));
  };
  const confirmAssumptionByOwnerChange = (callsign: string, owner: string | undefined) => {
    const state = store.getState();
    if (owner === state.position && state.strips.find(strip => strip.callsign === callsign)?.owner !== owner) {
      clearAssumption(callsign);
    }
  };
  const clearRecovery = () => {
    toast.dismiss(reconciliationToastID);
    clearTimeout(reconciliationTimer);
    reconciliationRequested = false;
    reconciliationRequestID = null;
    for (const timer of assumptionTimers.values()) clearTimeout(timer);
    assumptionTimers.clear();
    pendingReleasePoints.clear();
    store.setState({ reconciling: false, pendingAssumptions: {} });
  };
  const reconciliationFailed = () => {
    clearTimeout(reconciliationTimer);
    reconciliationRequested = false;
    // Keep writes fenced: the displayed optimistic state is not authoritative.
    toast.error("Unable to refresh strip state. Editing is paused until refreshed.", {
      id: reconciliationToastID,
      action: { label: "Retry refresh", onClick: () => requestReconciliation() },
      duration: Infinity,
      dismissible: false,
    });
  };
  const requestReconciliation = () => {
    if (disposed || store.getState().readOnly || reconciliationRequested) return;
    reconciliationRequested = true;
    reconciliationRequestID = `refresh-${++nextReconciliationRequestID}`;
    store.setState({ reconciling: true });
    wsClient.setReadOnly(true);
    if (wsClient.send({ type: ActionType.FrontendActionReconciliation, request_id: reconciliationRequestID }) === false) {
      reconciliationFailed();
      return;
    }
    reconciliationTimer = setTimeout(reconciliationFailed, 5_000);
  };

  const suspendBoard = () => {
    if (disposed) return;
    vacsClient.invalidate();
    clearRecovery();
    lifecycleVersion++;
    wsClient.setReadOnly?.(true);
    for (const [id, pending] of pendingFrequencyMessages) {
      clearTimeout(pending.timeout);
      pending.resolve({type:"frequency_message_result", request_id:id, callsign:pending.callsign, submitted:false, prepared:false, applied_actions:0, cancelled:true, error:"Connection changed; delivery outcome is unknown. Check EuroScope before sending again."});
    }
    pendingFrequencyMessages.clear();
    for (const pending of pendingPrivateMessages.values()) {
      clearTimeout(pending.timeout);
      pending.resolve({queued: false, error: "Connection changed. Check EuroScope before sending again."});
    }
    pendingPrivateMessages.clear();
    for (const pending of pendingForceAssumeRoutes.values()) {
      clearTimeout(pending.timeout);
      pending.reject(new Error("Board context changed"));
    }
    pendingForceAssumeRoutes.clear();
    // Keep the last board, layout and passive selections visible. No command is
    // replayed: authority and mutation continuations are invalid until resynced.
    store.setState(state => ({
      connectedFlightCandidates:[], connectedFlightSearchRequest:null, readOnly:true, ownPluginReady:false,
      contextMenu:null, textPilotDraft:null, amanEuroScopeSelectionRevision:0,
      amanEuroScopeSelectionGeneration:state.amanEuroScopeSelectionGeneration + 1,
      markArmed:false, tagRequestArmed:false, amanPendingCommands:{}, amanFMPAuthority:false, amanForcedFMP:null, amanForceFMPCommandID:null,
      amanAwaitingSnapshot:true, amanRebuildResult:null,
    }));
  };
  registrations.push(() => wsClient.onInvalidated?.(suspendBoard));

  // Private methods to handle WebSocket events
  const applyAircraftSelection = (state: WebSocketState, selection: AircraftSelection | undefined) => {
    if (!selection || !Number.isSafeInteger(selection.revision) || selection.revision <= state.amanEuroScopeSelectionRevision
      || !(selection.callsign === null || typeof selection.callsign === "string")) return;
    state.amanSelectedCallsign = selection.callsign || null;
    state.amanEuroScopeSelectionRevision = selection.revision;
    state.amanEuroScopeSelectionGeneration++;
  };
  const handleInitialEvent = (data: FrontendInitialEvent) => {
    clearRecovery();
    wsClient.setReadOnly(data.read_only ?? false);
    store.setState(
      produce((state: WebSocketState) => {
        const sessionID = data.session_id ?? null;
        const sameLogicalBoard = state.isInitialized && state.amanSessionID === sessionID &&
          state.airport === data.airport && state.boardContext?.instance_id === data.board?.instance_id &&
          state.boardDefinition?.definition_revision === data.definition?.definition_revision;
        if (state.amanSessionID !== sessionID || ((state.boardContext || data.board) && !sameBoard(state.boardContext ?? undefined, data.board))) {
          if (!sameLogicalBoard) state.amanSelectedCallsign = null;
          state.amanEuroScopeSelectionRevision = 0;
          state.amanEuroScopeSelectionGeneration++;
        }
        applyAircraftSelection(state, data.aircraft_selection);
        if (state.position !== data.me.position) state.textPilotDraft = null;
        if (state.amanSessionID !== sessionID) {
          state.textPilotReadbacks = {};
          state.textPilotDraft = null;
          state.amanState = null;
          state.amanWarnings = currentWarningsFromAMANState(null);
          state.amanPresentationStatus = "empty";
          state.amanError = null;
          state.amanAwaitingSnapshot = true;
          state.amanPendingCommands = {};
          state.amanRebuildResult = null;
          state.amanCommandRejections = {};
          state.amanCommandTypes = {};
        }
        state.amanSessionID = sessionID;
        state.inboundDepartures = data.inbound_departures ?? null;
        state.controllers = data.controllers.map(c => ({ ...c, owned_sectors: c.owned_sectors ?? [] }));
        state.strips = data.strips.map(strip => ({
          ...strip,
          eobt: normalizeCdmTime(strip.eobt),
          tobt: normalizeCdmTime(strip.tobt),
          tobt_set_by: strip.tobt_set_by ?? "",
          tsat: normalizeCdmTime(strip.tsat),
          ctot: normalizeCdmTime(strip.ctot),
        }));
        if (!sameLogicalBoard || !state.strips.some(strip => strip.callsign === state.selectedCallsign)) state.selectedCallsign = null;
        if (!sameLogicalBoard || !state.strips.some(strip => strip.callsign === state.validationDialogCallsign)) state.validationDialogCallsign = null;
        state.tacticalStrips = data.tactical_strips ?? [];
        state.position = data.me.position;
        state.identifier = data.me.identifier;
        state.airport = data.airport;
        state.textPilotInputs = data.text_pilot?.airport === data.airport ? data.text_pilot : null;
        state.boardDefinition = data.definition ?? null;
        state.boardContext = data.board ?? null;
        state.callsign = data.callsign;
        state.readOnly = data.read_only ?? false;
        state.ownPluginReady = data.own_plugin_ready ?? !state.readOnly;
        state.observer = data.observer ?? state.readOnly;
        state.amanFMPAuthority = data.capabilities?.aman_fmp ?? false;
        state.positionAvailable = data.position_available ?? true;
        state.localIp = data.local_ip ?? "";
        state.masterCallsign = data.master_callsign ?? "";
        const normalizedLayout = normalizeLayout(data.layout);
        state.layout = normalizedLayout;
        state.resetLayoutRecommendation = normalizeLayout(data.reset_layout || data.layout);
        if (sameLogicalBoard && state.displayedLayout && !state.followRecommendedLayout) {
          // A replacement snapshot reconciles data without discarding the
          // controller's chosen view on the same airport/physical instance.
        } else if (state.isInitialized && data.board && !state.observer && state.displayedLayout && (!state.ownPluginReady || retainedState && !isServerSelectableLayout(data.layout))) {
          // Own loss does not change the selected compiled board or its layout.
        } else if (MANUAL_COMPANION_LAYOUTS.has(state.displayedLayout) && !state.followRecommendedLayout) {
          // Preserve a manually opened companion board across reconnects.
          state.followRecommendedLayout = false;
        } else if (isServerSelectableLayout(data.layout)) {
          state.displayedLayout = normalizedLayout;
          state.followRecommendedLayout = true;
        } else {
          state.displayedLayout = "";
          state.followRecommendedLayout = true;
        }
        state.runwaySetup = data.runway_setup;
        state.initialCflByRunway = data.initial_cfl_by_runway ?? {};
        state.transitionAltitude = data.transition_altitude ?? 0;
        state.isInitialized = true;
        const transfers: Record<string, { from: string; to: string; isTagRequest: boolean }> = {};
        for (const coord of data.coordinations) {
          transfers[coord.callsign] = { from: coord.from, to: coord.to, isTagRequest: coord.is_tag_request };
        }
        state.stripTransfers = transfers;
        if (state.selectedCallsign && transfers[state.selectedCallsign] && !transfers[state.selectedCallsign].isTagRequest) {
          state.selectedCallsign = null;
        }
        state.messages = data.messages ?? [];
        state.availableSids = data.available_sids ?? [];
        state.standAssignments = data.stand_assignments ?? [];
        state.standBlocks = data.stand_blocks ?? [];
        state.standArrivalRestrictions = data.stand_arrival_restrictions ?? [];
        state.satEnabled = data.stand_assignment_enabled ?? false;
        state.standActionRejection = null;
      })
    );

    if ((data.read_only ?? false) && !(data.position_available ?? true) && data.me.position) {
      toast.error("Invalid observer frequency", {
        description: `Primary frequency ${data.me.position} does not match any online controller. Select a primary frequency that matches an active controller.`,
      });
    }
  };

  const handleStripUpdateEvent = (data: FrontendStripUpdateEvent) => {
    const state = store.getState();
    const current = state.strips.find(strip => strip.callsign === data.callsign);
    if (state.boardDefinition?.board_state?.revisioned && current && data.id === current.id && data.version < current.version) return;
    confirmAssumptionByOwnerChange(data.callsign, data.owner);
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);

        if (stripIndex !== -1) {
          // Update existing strip
          state.strips[stripIndex] = {
            ...data,
            eobt: normalizeCdmTime(data.eobt),
            tobt: normalizeCdmTime(data.tobt),
            tsat: normalizeCdmTime(data.tsat),
            ctot: normalizeCdmTime(data.ctot),
          };
        } else {
          // Add new strip
          state.strips.push({
            ...data,
            eobt: normalizeCdmTime(data.eobt),
            tobt: normalizeCdmTime(data.tobt),
            tsat: normalizeCdmTime(data.tsat),
            ctot: normalizeCdmTime(data.ctot),
          });
        }
      })
    );
  };

  const handleControllerOnlineEvent = (
    data: FrontendControllerOnlineEvent | FrontendControllerUpdateEvent
  ) => {
    store.setState(
      produce((state: WebSocketState) => {
        const controllerIndex = state.controllers.findIndex(
          controller => controller.callsign === data.callsign
        );

        if (controllerIndex === -1) {
          // Add new controller
          state.controllers.push({
            callsign: data.callsign,
            position: data.position,
            identifier: data.identifier,
            section: data.section,
            owned_sectors: data.owned_sectors ?? [],
            observer: data.observer ?? false,
          });
        } else {
          state.controllers[controllerIndex] = {
            ...state.controllers[controllerIndex],
            callsign: data.callsign,
            position: data.position,
            identifier: data.identifier,
            section: data.section,
            owned_sectors: data.owned_sectors ?? [],
            observer: data.observer ?? false,
          };
        }
      })
    );
  };

  const handleControllerOfflineEvent = (data: FrontendControllerOfflineEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.controllers = state.controllers.filter(
          controller => controller.callsign !== data.callsign
        );
      })
    );
  };

  const handleAssignedSquawkEvent = (data: FrontendAssignedSquawkEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);

        if (stripIndex !== -1) {
          state.strips[stripIndex].assigned_squawk = data.squawk;
        }
      })
    );
  };

  const handleSquawkEvent = (data: FrontendSquawkEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);

        if (stripIndex !== -1) {
          state.strips[stripIndex].squawk = data.squawk;
        }
      })
    );
  };

  const handleRequestedAltitudeEvent = (data: FrontendRequestedAltitudeEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);

        if (stripIndex !== -1) {
          state.strips[stripIndex].requested_altitude = data.altitude;
        }
      })
    );
  };

  const handleClearedAltitudeEvent = (data: FrontendClearedAltitudeEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);

        if (stripIndex !== -1) {
          state.strips[stripIndex].cleared_altitude = data.altitude;
        }
      })
    );
  };

  const handleBayEvent = (data: FrontendBayEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);

        if (stripIndex !== -1) {
          state.strips[stripIndex].bay = data.bay;
          state.strips[stripIndex].sequence = data.sequence;
        }
        if (state.selectedCallsign === data.callsign) {
          state.selectedCallsign = null;
        }
      })
    );
  };

  // Handle all sequence updates for a bay in a single setState call to prevent
  // transient ordering inconsistencies when strips are recalculated in bulk.
  const handleBulkBayEvent = (data: FrontendBulkBayEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        for (const entry of data.strips) {
          const stripIndex = state.strips.findIndex(s => s.callsign === entry.callsign);
          if (stripIndex !== -1) {
            state.strips[stripIndex].bay = data.bay;
            state.strips[stripIndex].sequence = entry.sequence;
          }
          if (state.selectedCallsign === entry.callsign) {
            state.selectedCallsign = null;
          }
        }
      })
    );
  };

  const handleDisconnectEvent = (data: FrontendDisconnectEvent) => {
    if (data.board && store.getState().isInitialized) {
      suspendBoard();
      return;
    }
    clearRecovery();
    const readOnly = data.read_only ?? false;
    wsClient.setReadOnly(readOnly);
    store.setState({
      ...initialState,
      readOnly,
    })
  }

  const handleAircraftDisconnectEvent = (data: FrontendAircraftDisconnectEvent) => {
    pendingReleasePoints.delete(data.callsign);
    store.setState(
      produce((state: WebSocketState) => {
        state.strips = state.strips.filter(strip => strip.callsign !== data.callsign);
      })
    )
  };

  const handleStandEvent = (data: FrontendStandEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);
        if (stripIndex !== -1) {
          state.strips[stripIndex].stand = data.stand;
        }
      })
    )
  };

  const handleSetHeadingEvent = (data: FrontendSetHeadingEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);
        if (stripIndex !== -1) {
          if (data.version !== undefined && data.version < state.strips[stripIndex].version) return;
          state.strips[stripIndex].heading = data.heading;
          if (data.version !== undefined) state.strips[stripIndex].version = data.version;
          if (data.clx_validation !== undefined) state.strips[stripIndex].clx_validation = data.clx_validation ?? undefined;
        }
      })
    )
  }

  const handleCommunicationTypeEvent = (data: FrontendCommunicationTypeEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);
        if (stripIndex !== -1) {
          state.strips[stripIndex].communication_type = data.communication_type;
        }
      })
    )
  }

  const handleOwnersUpdateEvent = (data: FrontendOwnersUpdateEvent) => {
    confirmAssumptionByOwnerChange(data.callsign, data.owner);
    store.setState(
      produce((state: WebSocketState) => {
        const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);
        if (stripIndex !== -1) {
          state.strips[stripIndex].owner = data.owner;
          state.strips[stripIndex].next_controllers = data.next_owners;
          state.strips[stripIndex].previous_controllers = data.previous_owners;
          state.strips[stripIndex].next_display = data.next_display;
        }
      })
    )
  }

  const handleForceAssumeResultEvent = (data: FrontendCoordinationForceAssumeResultEvent) => {
    const pending = pendingForceAssumeRoutes.get(data.request_id);
    if (!pending) {
      return;
    }

    pendingForceAssumeRoutes.delete(data.request_id);
    clearTimeout(pending.timeout);
    if (data.owner !== store.getState().position) {
      toast.error("The strip was not assumed by this position.");
      pending.reject(new Error("The strip was not assumed by this position."));
      return;
    }
    pending.resolve(data.next_owners);
  };

  const handleLayoutUpdateEvent = (data: FrontendLayoutUpdateEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        if (data.reset_layout !== undefined || data.layout !== undefined) {
          state.resetLayoutRecommendation = normalizeLayout(data.reset_layout || data.layout || state.layout);
        }
        if (data.layout !== undefined) {
          const normalizedLayout = normalizeLayout(data.layout);
          state.layout = normalizedLayout;
          if (isServerSelectableLayout(data.layout)) {
            if (state.followRecommendedLayout) {
              state.displayedLayout = normalizedLayout;
            }
          } else {
            if (state.followRecommendedLayout) {
              state.displayedLayout = "";
            }
          }
        }
      })
    )
  }

  const handleBroadcastEvent = (data: FrontendBroadcastEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.broadcastNotifications = [
          {
            message: data.message,
            from: data.from,
            receivedAt: Date.now(),
          },
          ...state.broadcastNotifications,
        ].slice(0, 50);

        // Also push into the messages panel so it is visible in the view.
        state.messages = [
          {
            id: Date.now(),
            sender: data.from,
            text: data.message,
            is_broadcast: true,
            recipients: [],
          },
          ...state.messages,
        ].slice(0, 100);
      })
    );
  }

  const handleMessageReceived = (data: FrontendMessageReceivedEvent) => {
    if (dismissedMessageIds.has(data.id)) return;
    store.setState(
      produce((state: WebSocketState) => {
        const index = state.messages.findIndex(message => message.id === data.id);
        if (index === -1) {
          state.messages = [data, ...state.messages].slice(0, 100);
        } else {
          state.messages[index] = { ...state.messages[index], ...data };
        }
      })
    );
  };

  const applyCdmUpdate = (state: WebSocketState, data: FrontendCdmDataEvent) => {
    const stripIndex = state.strips.findIndex(strip => strip.callsign === data.callsign);
    if (stripIndex !== -1) {
      state.strips[stripIndex].tobt = normalizeCdmTime(data.tobt)
      state.strips[stripIndex].eobt = normalizeCdmTime(data.eobt)
      state.strips[stripIndex].tsat = normalizeCdmTime(data.tsat)
      state.strips[stripIndex].ctot = normalizeCdmTime(data.ctot)
      state.strips[stripIndex].tobt_set_by = data.tobt_set_by ?? ""
      if (data.ttot !== undefined) state.strips[stripIndex].ttot = normalizeCdmTime(data.ttot)
      state.strips[stripIndex].taxi_minutes = data.taxi_minutes
      state.strips[stripIndex].taxi_runway = data.taxi_runway
      if (data.aobt !== undefined) state.strips[stripIndex].aobt = normalizeCdmTime(data.aobt)
      if (data.asat !== undefined) state.strips[stripIndex].asat = normalizeCdmTime(data.asat)
      if (data.asrt !== undefined) state.strips[stripIndex].asrt = normalizeCdmTime(data.asrt)
      if (data.tsac !== undefined) state.strips[stripIndex].tsac = normalizeCdmTime(data.tsac)
      if (data.status !== undefined) state.strips[stripIndex].status = data.status
      if (data.most_penalizing_airspace !== undefined) state.strips[stripIndex].most_penalizing_airspace = data.most_penalizing_airspace
      if (data.ecfmp_id !== undefined) state.strips[stripIndex].ecfmp_id = data.ecfmp_id
      if (data.ctot_source !== undefined) state.strips[stripIndex].ctot_source = data.ctot_source
      if (data.phase !== undefined) state.strips[stripIndex].phase = data.phase
      if (data.deice_platform !== undefined) state.strips[stripIndex].deice_platform = data.deice_platform
      if (data.deice_platform_acknowledged !== undefined) state.strips[stripIndex].deice_platform_acknowledged = data.deice_platform_acknowledged
      if (data.ecfmp_restrictions !== undefined) state.strips[stripIndex].ecfmp_restrictions = data.ecfmp_restrictions
    }
  };

  const handleCdmUpdateEvent = (data: FrontendCdmDataEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        applyCdmUpdate(state, data)
      })
    )
  }

  const handleCdmBatchUpdateEvent = (data: FrontendCdmDataBatchEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        data.updates.forEach(update => applyCdmUpdate(state, update));
      })
    )
  }

  const handleCdmWaitEvent = (_data: FrontendCdmWaitEvent) => {
    // TODO set marker on strip to indicate that we are waiting for CDM data
    // this is the case when a strip requests a new tobt
  }

  const handleReleasePointEvent = (data: FrontendReleasePointEvent) => {
    const pending = pendingReleasePoints.get(data.callsign);
    if (pending?.[0] === data.release_point) {
      pending.shift();
      if (pending.length === 0) pendingReleasePoints.delete(data.callsign);
    }
    store.setState(
        produce((state: WebSocketState) => {
          const stripIndex = state.strips.findIndex(strip => strip.callsign == data.callsign);
          if (stripIndex !== -1) {
            state.strips[stripIndex].release_point = data.release_point;
          }
        })
    )
  }

  const handleMarkedEvent = (data: FrontendMarkedEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const idx = state.strips.findIndex(s => s.callsign === data.callsign);
        if (idx !== -1) state.strips[idx].marked = data.marked;
      })
    );
  };

  const handlePdcStateUpdateEvent = (data: FrontendPdcStateUpdateEvent) => {
    store.setState(
        produce((state: WebSocketState) => {
          const stripIndex = state.strips.findIndex(strip => strip.callsign == data.callsign);
          if (stripIndex !== -1) {
            state.strips[stripIndex].pdc_state = data.state;
            state.strips[stripIndex].pdc_request_remarks = data.pdc_request_remarks ?? "";
          }
        })
    )
  }

  const handleCoordinationTransferBroadcastEvent = (data: FrontendCoordinationTransferBroadcastEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.stripTransfers[data.callsign] = { from: data.from, to: data.to, isTagRequest: false };
        if (state.selectedCallsign === data.callsign) {
          state.selectedCallsign = null;
        }
      })
    );
  };

  const handleCoordinationTagRequestBroadcastEvent = (data: FrontendCoordinationTagRequestBroadcastEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.stripTransfers[data.callsign] = { from: data.from, to: data.to, isTagRequest: true };
      })
    );
  };

  const handleCoordinationAssumeBroadcastEvent = (data: FrontendCoordinationAssumeBroadcastEvent) => {
    clearAssumption(data.callsign);
    store.setState(
      produce((state: WebSocketState) => {
        const transfer = state.stripTransfers[data.callsign];
        const strip = state.strips.find((candidate) => candidate.callsign === data.callsign);
        if (strip && transfer && !transfer.isTagRequest && transfer.to === data.position) {
          strip.owner = data.position;
          if (transfer.from && !strip.previous_controllers?.includes(transfer.from)) {
            strip.previous_controllers = [...(strip.previous_controllers ?? []), transfer.from];
          }
        }
        delete state.stripTransfers[data.callsign];
      })
    );
  };

  const handleCoordinationRejectBroadcastEvent = (data: FrontendCoordinationRejectBroadcastEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        delete state.stripTransfers[data.callsign];
      })
    );
  };

  const handleCoordinationFreeBroadcastEvent = (data: FrontendCoordinationFreeBroadcastEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        delete state.stripTransfers[data.callsign];
      })
    );
  };

  const handleRunwayConfigurationEvent = (data: FrontendRunwayConfigurationEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.runwaySetup = data.runway_setup;
      })
    );
  };

  const handleTacticalStripCreatedEvent = (data: FrontendTacticalStripCreatedEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        // A create replay may already be represented by a newer snapshot.
        if (!state.tacticalStrips.some(strip => strip.id === data.strip.id)) {
          state.tacticalStrips.push(data.strip);
        }
      })
    );
  };

  const handleTacticalStripDeletedEvent = (data: FrontendTacticalStripDeletedEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.tacticalStrips = state.tacticalStrips.filter(ts => ts.id !== data.id);
      })
    );
  };

  const handleTacticalStripUpdatedEvent = (data: FrontendTacticalStripUpdatedEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const idx = state.tacticalStrips.findIndex(ts => ts.id === data.strip.id);
        if (idx !== -1) {
          state.tacticalStrips[idx] = data.strip;
        }
      })
    );
  };

  const handleTacticalStripMovedEvent = (data: FrontendTacticalStripMovedEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const idx = state.tacticalStrips.findIndex(ts => ts.id === data.id);
        if (idx !== -1) {
          state.tacticalStrips[idx].bay = data.bay;
          state.tacticalStrips[idx].sequence = data.sequence;
        }
      })
    );
  };

  const handleGoAroundEvent = (_data: FrontendGoAroundEvent) => {
    if (!isAudioMuted()) {
      new Audio(missedApproachSound).play().catch(() => {});
    }
  };

  // Register event handlers
  on(EventType.FrontendConnectedFlightResults, event => {if(!store.getState().readOnly && event.request_id===store.getState().connectedFlightSearchRequest)store.setState({connectedFlightCandidates:event.flights,connectedFlightSearchRequest:null});});
  on(EventType.FrontendInitial, handleInitialEvent);
  on(EventType.FrontendMasterInfo, (data) => {
    store.setState({ masterCallsign: data.master_callsign });
  });
  on(EventType.FrontendGoAround, handleGoAroundEvent);
  on(EventType.FrontendStripUpdate, handleStripUpdateEvent);
  on(EventType.FrontendControllerOnline, handleControllerOnlineEvent);
  on(EventType.FrontendControllerUpdate, handleControllerOnlineEvent);
  on(EventType.FrontendControllerOffline, handleControllerOfflineEvent);
  on(EventType.FrontendAssignedSquawk, handleAssignedSquawkEvent);
  on(EventType.FrontendSquawk, handleSquawkEvent);
  on(EventType.FrontendRequestedAltitude, handleRequestedAltitudeEvent);
  on(EventType.FrontendClearedAltitude, handleClearedAltitudeEvent);
  on(EventType.FrontendBay, handleBayEvent);
  on(EventType.FrontendBulkBay, handleBulkBayEvent);
  on(EventType.FrontendDisconnect, handleDisconnectEvent);
  on(EventType.FrontendAircraftDisconnect, handleAircraftDisconnectEvent);
  on(EventType.FrontendStand, handleStandEvent);
  on(EventType.FrontendSetHeading, handleSetHeadingEvent);
  on(EventType.FrontendCommunicationType, handleCommunicationTypeEvent);
  on(EventType.FrontendOwnersUpdate, handleOwnersUpdateEvent);
  on(EventType.FrontendCoordinationForceAssumeResult, handleForceAssumeResultEvent);
  on(EventType.FrontendLayoutUpdate, handleLayoutUpdateEvent);
  on(EventType.FrontendBroadcast, handleBroadcastEvent);
  on(EventType.FrontendCdmData, handleCdmUpdateEvent);
  on(EventType.FrontendInboundDepartures, data => {
    const state = store.getState();
    if (data.airport !== state.airport || data.session_id !== state.amanSessionID) return;
    store.setState({inboundDepartures: data});
  });
  on(EventType.FrontendCdmDataBatch, handleCdmBatchUpdateEvent);
  on(EventType.FrontendCdmWait, handleCdmWaitEvent);
  on(EventType.FrontendReleasePoint, handleReleasePointEvent);
  on(EventType.FrontendMarked, handleMarkedEvent);
  on(EventType.FrontendPdcStateChange, handlePdcStateUpdateEvent);
  on(EventType.FrontendCoordinationTransferBroadcast, handleCoordinationTransferBroadcastEvent);
  on(EventType.FrontendCoordinationAssumeBroadcast, handleCoordinationAssumeBroadcastEvent);
  on(EventType.FrontendCoordinationRejectBroadcast, handleCoordinationRejectBroadcastEvent);
  on(EventType.FrontendCoordinationFreeBroadcast, handleCoordinationFreeBroadcastEvent);
  on(EventType.FrontendCoordinationTagRequestBroadcast, handleCoordinationTagRequestBroadcastEvent);
  on(EventType.FrontendRunWayConfiguration, handleRunwayConfigurationEvent);
  on(EventType.FrontendTacticalStripCreated, handleTacticalStripCreatedEvent);
  on(EventType.FrontendTacticalStripDeleted, handleTacticalStripDeletedEvent);
  on(EventType.FrontendTacticalStripUpdated, handleTacticalStripUpdatedEvent);
  on(EventType.FrontendTacticalStripMoved, handleTacticalStripMovedEvent);
  on(EventType.FrontendMessageReceived, handleMessageReceived);

  const handleAtisUpdateEvent = (data: FrontendAtisUpdateEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.metar = data.metar;
        state.arrAtisCode = data.arr_atis_code;
        state.depAtisCode = data.dep_atis_code;
      })
    );
  };

  on(EventType.FrontendAtisUpdate, handleAtisUpdateEvent);

  const handleActionRejectedEvent = (data: ActionRejectedEvent) => {
 if(data.action === "flight.find-connected") store.setState({connectedFlightSearchRequest:null});
    if (data.action === ActionType.FrontendSubmitPrivateMessage && data.request_id) {
      const pending = pendingPrivateMessages.get(data.request_id);
      if (pending) {
        clearTimeout(pending.timeout);
        pendingPrivateMessages.delete(data.request_id);
        pending.resolve({queued: false, error: data.reason});
      }
      return;
    }
    if (store.getState().readOnly) return;
    if (data.action.startsWith("stand_assignment_")) {
      store.setState({ standActionRejection: data });
      if (data.code === "stale_version") {
        requestReconciliation();
      }
      return;
    }
    toast.error(data.reason);
    if (data.action === ActionType.FrontendActionReconciliation) {
      if (data.request_id && data.request_id !== reconciliationRequestID) return;
      reconciliationFailed();
      return;
    }
    if (data.action === ActionType.FrontendCoordinationForceAssumeRequest) {
      if (data.request_id) {
        const pending = pendingForceAssumeRoutes.get(data.request_id);
        if (pending) {
          pendingForceAssumeRoutes.delete(data.request_id);
          clearTimeout(pending.timeout);
          pending.reject(new Error(data.reason));
        }
      }
      // Force-assume does not update the store optimistically, so its correlated
      // rejection can be handled without reconnecting.
      return;
    }
    requestReconciliation();
  };

  on(EventType.FrontendActionRejected, handleActionRejectedEvent);
  on(EventType.FrontendActionReconciliation, (data) => {
    if (!reconciliationRequestID || data.request_id !== reconciliationRequestID || store.getState().readOnly
      || data.session_id !== (store.getState().amanSessionID ?? undefined)) return;
    // Ordering and coordination couple several records. Replace operational
    // data together while retaining layout, selections, drafts and dialogs.
    store.setState(produce((state: WebSocketState) => {
      state.strips = data.strips.map(strip => ({ ...strip,
        eobt: normalizeCdmTime(strip.eobt), tobt: normalizeCdmTime(strip.tobt),
        tsat: normalizeCdmTime(strip.tsat), ctot: normalizeCdmTime(strip.ctot),
      }));
      state.tacticalStrips = data.tactical_strips ?? [];
      state.stripTransfers = Object.fromEntries(data.coordinations.map(coord => [coord.callsign,
        { from: coord.from, to: coord.to, isTagRequest: coord.is_tag_request }]));
      state.messages = (data.messages ?? []).filter(message => !dismissedMessageIds.has(message.id));
      state.runwaySetup = data.runway_setup;
      state.standAssignments = data.stand_assignments ?? [];
      state.standBlocks = data.stand_blocks ?? [];
      state.standArrivalRestrictions = data.stand_arrival_restrictions ?? [];
    }));
    clearRecovery();
    wsClient.setReadOnly(store.getState().readOnly);
  });

  on(EventType.FrontendAircraftSelection, (event) => {
    store.setState(produce((state: WebSocketState) => applyAircraftSelection(state, event)));
  });
  on(EventType.FrontendAMANState, (event) => {
    // Revisions belong to the current backend/session. A fresh connection
    // must accept its first complete snapshot even if the revision restarted.
    const previous = store.getState().amanAwaitingSnapshot ? null : store.getState().amanState;
    const replacement = replaceAMANState(previous, event);
    if (replacement.state?.session_id !== undefined && store.getState().amanSessionID !== null &&
      replacement.state.session_id !== store.getState().amanSessionID) return;
    if (replacement.accepted && replacement.state && previous?.session_id === replacement.state.session_id && previous?.coordination_revision !== undefined) {
      replacement.state.coordination_revision = previous.coordination_revision;
      replacement.state.coordination_requests = previous.coordination_requests;
    }
    if (replacement.accepted && replacement.state !== null) {
      markAMANStateReceived(replacement.state.revision);
    }
    store.setState(produce((state: WebSocketState) => {
      state.amanState = replacement.state;
      state.amanPresentationStatus = replacement.status;
      state.amanError = replacement.error;
      if (replacement.accepted) state.amanAwaitingSnapshot = false;
      if (replacement.accepted || replacement.state === null) {
        state.amanWarnings = currentWarningsFromAMANState(replacement.state);
      }
      if (replacement.accepted) {
        state.amanSelectedView = resolveAMANView(replacement.state, state.amanSelectedView);
      }
      if (replacement.accepted && replacement.state !== null) {
        for (const [commandID, pending] of Object.entries(state.amanPendingCommands)) {
          if (pending.type !== "aman.rebuild_arrival_sequence" && !pending.type.includes("coordination_request") && replacement.state.revision > pending.expected_revision) {
            delete state.amanPendingCommands[commandID];
          }
        }
      }
    }));
  });

  on(EventType.FrontendAMANArrivalSequenceRebuilt, (event) => {
    if (!isAMANArrivalSequenceRebuiltEvent(event)) return;
    const current = store.getState();
    if (current.amanCommandTypes[event.data.command_id] !== "aman.rebuild_arrival_sequence"
      || (!current.amanPendingCommands[event.data.command_id] && current.amanRebuildResult?.command_id !== event.data.command_id)) return;
    store.setState(produce((state: WebSocketState) => {
      state.amanRebuildResult = event.data;
      delete state.amanPendingCommands[event.data.command_id];
    }));
  });

  on(EventType.FrontendAMANCommandRejected, (event) => {
    if (!isAMANCommandRejectedEvent(event)) {
      return;
    }
    const current = store.getState();
    if (current.amanForceFMPCommandID === event.data.command_id) {
      store.setState({amanForceFMPCommandID: null, amanForceFMPRejection: event.data.message});
      return;
    }
    const knownType = current.amanCommandTypes[event.data.command_id] ?? current.amanPendingCommands[event.data.command_id]?.type;
    const currentRevision = current.amanState?.revision;
    if (!knownType?.includes("coordination_request") && currentRevision !== undefined && event.data.current_revision < currentRevision) {
      return;
    }
    store.setState(
      produce((state: WebSocketState) => {
        const commandType = state.amanCommandTypes[event.data.command_id]
          ?? state.amanPendingCommands[event.data.command_id]?.type;
        delete state.amanPendingCommands[event.data.command_id];
        delete state.amanCommandTypes[event.data.command_id];
        state.amanCommandRejections[event.data.command_id] = {
          ...event.data,
          ...(commandType ? {command_type: commandType} : {}),
        };
      }),
    );
  });

  on(EventType.FrontendAMANFMPAuthority, (event) => {
    if (!isAMANFMPAuthorityEvent(event)) return;
    store.setState({
      amanFMPAuthority: event.data.has_fmp_authority,
      amanForcedFMP: event.data,
    });
  });
  on(EventType.FrontendAMANForcedFMPResult, (event) => {
    if (isAMANForcedFMPResultEvent(event) && store.getState().amanForceFMPCommandID === event.data.command_id) {
      store.setState({amanForceFMPCommandID: null});
    }
  });

  on(EventType.FrontendAMANCoordinationState, (event) => {
    if (!isAMANCoordinationStateEvent(event)) return;
    store.setState(produce((state: WebSocketState) => {
      if (state.amanState === null || event.revision < (state.amanState.coordination_revision ?? 0)) return;
      state.amanState.coordination_revision = event.revision;
      state.amanState.coordination_requests = event.requests;
      for (const [id, command] of Object.entries(state.amanPendingCommands)) {
        if (command.type.includes("coordination_request") && event.revision > command.expected_revision) delete state.amanPendingCommands[id];
      }
    }));
  });

  on(EventType.FrontendAvailableSids, (data) => {
    store.setState({ availableSids: data.sids });
  });

  const handleStandStatusSnapshot = (data: FrontendStandStatusSnapshotEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.standAssignments = data.assignments;
        state.standBlocks = data.blocks;
      }),
    );
  };

  on(EventType.FrontendStandStatusSnapshot, handleStandStatusSnapshot);

  const handleStandAssignmentUpdate = (data: FrontendStandAssignmentUpdateEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        const idx = state.standAssignments.findIndex((a) => a.callsign === data.assignment.callsign);
        if (idx !== -1) {
          state.standAssignments[idx] = data.assignment;
        } else {
          state.standAssignments.push(data.assignment);
        }
      }),
    );
  };

  on(EventType.FrontendStandAssignmentUpdate, handleStandAssignmentUpdate);

  const handleStandAssignmentRemoved = (data: FrontendStandAssignmentRemovedEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        state.standAssignments = state.standAssignments.filter(
          (assignment) => assignment.callsign.toUpperCase() !== data.callsign.toUpperCase(),
        );
      }),
    );
  };

  on(EventType.FrontendStandAssignmentRemoved, handleStandAssignmentRemoved);

  const handleStandBlockUpdate = (data: FrontendStandBlockUpdateEvent) => {
    store.setState(
      produce((state: WebSocketState) => {
        if (data.block === null) {
          state.standBlocks = state.standBlocks.filter((b) =>
            data.block_id !== undefined ? b.id !== data.block_id : b.stand !== data.stand,
          );
        } else {
          const idx = state.standBlocks.findIndex((b) =>
            data.block!.id !== undefined
              ? b.id === data.block!.id
              : b.stand === data.block!.stand &&
                b.block_type === data.block!.block_type &&
                b.callsign === data.block!.callsign &&
                b.created_by === data.block!.created_by,
          );
          if (idx !== -1) {
            state.standBlocks[idx] = data.block;
          } else {
            state.standBlocks.push(data.block);
          }
        }
      }),
    );
  };

  on(EventType.FrontendStandBlockUpdate, handleStandBlockUpdate);

  on(EventType.FrontendFrequencyMessageResult, (result) => {
    const pending = pendingFrequencyMessages.get(result.request_id);
    if (!pending || pending.callsign !== result.callsign) return;
    clearTimeout(pending.timeout);
    pendingFrequencyMessages.delete(result.request_id);
    if (pending.session !== store.getState().amanSessionID || pending.position !== store.getState().position) {
      pending.resolve({ ...result, submitted: false, prepared: false, error: "Controller context changed. Check EuroScope before sending again." });
    } else pending.resolve(result);
  });
  on(EventType.FrontendPrivateMessageResult, result => {
    const pending = pendingPrivateMessages.get(result.request_id);
    if (!pending || pending.callsign !== result.callsign) return;
    clearTimeout(pending.timeout);
    pendingPrivateMessages.delete(result.request_id);
    const {amanSessionID: session, position} = store.getState();
    if (pending.session !== session || pending.position !== position) {
      pending.resolve({queued: false, error: "Controller context changed. Check EuroScope before sending again."});
      return;
    }
    pending.resolve({queued: result.queued === true, error: result.error});
  });
  const attach = () => {
    if (attached || disposed) return;
    attached = true;
    for (const register of registrations) {
      const off = register();
      if (typeof off === "function") subscriptions.push(off);
    }
  };
  if (!deferSubscriptions) attach();
  return Object.assign(store, {attach, suspendBoard, dispose: () => {
    if (disposed) return;
    suspendBoard();
    disposed = true;
    vacsClient.stop();
    for (const off of subscriptions) off();
  }});
};
