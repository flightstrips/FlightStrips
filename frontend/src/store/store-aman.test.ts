import {readFileSync} from "node:fs";
import {resolve} from "node:path";
import {beforeEach, describe, expect, it, vi} from "vitest";
import type {StoreApi} from "zustand/vanilla";

import type {AMANStateEvent} from "@/api/aman";
import {EventType, type FrontendInitialEvent} from "@/api/models";
import type {WebSocketClient} from "@/api/websocket";
import {createWebSocketStore, type WebSocketState} from "./store";

const golden = JSON.parse(readFileSync(
  resolve(process.cwd(), "../backend/pkg/events/frontend/testdata/aman-state-v1.json"),
  "utf8",
)) as AMANStateEvent;

function replacement(revision: number): AMANStateEvent {
  const event = structuredClone(golden);
  event.data.revision = revision;
  event.data.flights[0].slot!.revision = revision;
  return event;
}

function initialSnapshot(amanFMP: boolean, readOnly = false): FrontendInitialEvent {
  return {
    type: EventType.FrontendInitial,
    controllers: [],
    strips: [],
    tactical_strips: [],
    me: {callsign: "EKDK_FMP", position: "131.040", identifier: "FMP", section: "", owned_sectors: []},
    airport: "EKCH",
    layout: "AA",
    callsign: "EKDK_FMP",
    runway_setup: {departure: [], arrival: [], runway_status: {}},
    coordinations: [],
    messages: [],
    available_sids: [],
    initial_cfl_by_runway: {},
    transition_altitude: 7000,
    read_only: readOnly,
    position_available: true,
    stand_assignment_enabled: false,
    stand_assignments: [],
    stand_blocks: [],
    capabilities: {aman_fmp: amanFMP},
  };
}

function createMockClient() {
  const handlers = new Map<string, Array<(data: unknown) => void>>();
  let invalidate: (() => void) | undefined;
  return {
    on: vi.fn((eventType: string, handler: (data: unknown) => void) => {
      handlers.set(eventType, [...(handlers.get(eventType) ?? []), handler]);
    }),
    onInvalidated: (handler: () => void) => { invalidate = handler; return () => { invalidate = undefined; }; },
    _invalidate: () => invalidate?.(),
    send: vi.fn(),
    reconnect: vi.fn(),
    setReadOnly: vi.fn(),
    _emit: (eventType: string, data: unknown) => handlers.get(eventType)?.forEach((handler) => handler(data)),
  } as unknown as WebSocketClient & {_emit: (eventType: string, data: unknown) => void; _invalidate: () => void};
}

describe("AMAN command store", () => {
 it("does not complete rebuild on unrelated revisions, and acknowledges unchanged results", () => {
  const client = createMockClient();
  const store = createWebSocketStore(client);
  store.getState().setAMANConnectionState("connected");
  client._emit(EventType.FrontendInitial, initialSnapshot(true));
  client._emit(EventType.FrontendAMANState, replacement(7));
  const commandID = store.getState().sendAMANCommand({type: "aman.rebuild_arrival_sequence"})!;
  client._emit(EventType.FrontendAMANState, replacement(8));
  expect(store.getState().amanPendingCommands[commandID]).toBeDefined();
  client._emit(EventType.FrontendAMANArrivalSequenceRebuilt, {type: "aman.arrival_sequence_rebuilt",version: 1,data: {command_id: commandID,revision: 8,changed: false,duplicate: false,publication_status: "published",release_order: [],diagnostics: []}});
  expect(store.getState().amanPendingCommands[commandID]).toBeUndefined();
  expect(store.getState().amanRebuildResult?.changed).toBe(false);
  const nextID = store.getState().sendAMANCommand({type: "aman.rebuild_arrival_sequence"})!;
  client._emit(EventType.FrontendAMANArrivalSequenceRebuilt, {type: "aman.arrival_sequence_rebuilt",version: 1,data: {command_id: commandID,revision: 8,changed: false,duplicate: true,publication_status: "published",release_order: [],diagnostics: []}});
  expect(store.getState().amanRebuildResult).toBeNull();
  expect(store.getState().amanPendingCommands[nextID]).toBeDefined();
 });

  let client: ReturnType<typeof createMockClient>;
  let store: StoreApi<WebSocketState>;

  beforeEach(() => {
    localStorage.clear();
    client = createMockClient();
    store = createWebSocketStore(client);
    store.getState().setAMANConnectionState("connected");
    client._emit(EventType.FrontendInitial, initialSnapshot(true));
    client._emit(EventType.FrontendAMANState, replacement(7));
  });

  it("does not rebase a reviewed move onto a snapshot that has not rendered", () => {
    const reviewed = store.getState().amanState!;
    const intent = {type: "aman.move_flight", callsign: "SAS123", before_callsign: "SAS456", runway_group_id: "ARRIVAL-22"} as const;
    client._emit(EventType.FrontendAMANState, replacement(8));
    expect(store.getState().sendAMANCommand(intent, reviewed)).toBeNull();
    expect(store.getState().amanPendingCommands).toEqual({});
    expect(store.getState().sendAMANCommand(intent, store.getState().amanState!)).toBeTruthy();
    expect(client.send).toHaveBeenCalledWith(expect.objectContaining({data: expect.objectContaining({expected_revision: 8})}));
  });

  it("clears guidance and pending commands when the server changes sessions at the same airport", () => {
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 12});
    const first = replacement(42);
    first.data.session_id = 12;
    client._emit(EventType.FrontendAMANState, first);
    expect(store.getState().amanState?.revision).toBe(42);
    store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"});
    expect(Object.keys(store.getState().amanPendingCommands)).toHaveLength(1);
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 13});
    expect(store.getState().amanState).toBeNull();
    expect(store.getState().amanPendingCommands).toEqual({});
    client._emit(EventType.FrontendAMANState, first);
    expect(store.getState().amanState).toBeNull();
    const second = replacement(1);
    second.data.session_id = 13;
    client._emit(EventType.FrontendAMANState, second);
    expect(store.getState().amanState?.revision).toBe(1);
  });

  it("retains the same session's guidance when its initial snapshot is refreshed", () => {
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 12});
    const event = replacement(42);
    event.data.session_id = 12;
    client._emit(EventType.FrontendAMANState, event);
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 12});
    expect(store.getState().amanState?.revision).toBe(42);
  });

  it("replaces missing timing reasons on an unchanged-revision websocket refresh", () => {
    const missing = replacement(8);
    missing.data.traffic_prediction!.degraded_reasons = ["missing_timing:AFR15", "missing_timing:SAS031"];
    client._emit(EventType.FrontendAMANState, missing);
    expect(store.getState().amanState?.traffic_prediction?.degraded_reasons).toContain("missing_timing:AFR15");

    const refreshed = structuredClone(missing);
    refreshed.data.generated_at = new Date(Date.parse(missing.data.generated_at) + 15_000).toISOString();
    refreshed.data.traffic_prediction!.degraded_reasons = [];
    client._emit(EventType.FrontendAMANState, refreshed);
    expect(store.getState().amanState?.traffic_prediction?.degraded_reasons).toEqual([]);
    client._emit(EventType.FrontendAMANState, missing);
    expect(store.getState().amanState?.traffic_prediction?.degraded_reasons).toEqual([]);
  });

  it("accepts a fresh reconnect snapshot when the backend revision restarts", () => {
    const planned = replacement(8);
    planned.data.flights[0].feeder_eat = {fix: "TNO", time: "2026-07-22T10:14:15.000Z"};
    client._emit(EventType.FrontendAMANState, planned);
    expect(store.getState().amanState?.flights[0].feeder_eat).toEqual(planned.data.flights[0].feeder_eat);
    store.getState().setAMANConnectionState("disconnected");
    store.getState().setAMANConnectionState("connected");
    client._emit(EventType.FrontendInitial, initialSnapshot(true));
    const restored = replacement(1);
    restored.data.flights[0].feeder_eat = {fix: "TNO", time: "2026-07-22T10:16:15.000Z"};
    client._emit(EventType.FrontendAMANState, restored);
    expect(store.getState().amanState?.revision).toBe(1);
    expect(store.getState().amanState?.flights[0].feeder_eat).toEqual(restored.data.flights[0].feeder_eat);
    client._emit(EventType.FrontendAMANState, replacement(2));
    expect(store.getState().amanState?.revision).toBe(2);
    client._emit(EventType.FrontendAMANState, replacement(1));
    expect(store.getState().amanState?.revision).toBe(2);
  });

  it("submits coordination against its own revision and applies the authoritative replacement", () => {
    client._emit(EventType.FrontendAMANCoordinationState, {type: "aman.coordination_state", version: 1, revision: 3, requests: []});
    const commandID = store.getState().sendAMANCommand({type: "aman.submit_coordination_request", callsign: "SAS123", kind: "speed", requested: "220 KT"})!;
    expect(client.send).toHaveBeenLastCalledWith(expect.objectContaining({data: expect.objectContaining({expected_revision: 3, kind: "speed", requested: "220 KT"})}));
    client._emit(EventType.FrontendAMANCoordinationState, {type: "aman.coordination_state", version: 1, revision: 4, requests: [{
      id: `coordination-request/${commandID}`, callsign: "SAS123", recipient_controller: "", recipient_status: "unassigned",
      kind: "speed", state: "pending", payload: {speed: {requested: "220 KT"}}, created_at: "2026-07-22T12:00:00.000Z", updated_at: "2026-07-22T12:00:00.000Z",
    }]});
    expect(store.getState().amanPendingCommands[commandID]).toBeUndefined();
    expect(store.getState().amanState?.coordination_requests?.[0]).toMatchObject({recipient_status: "unassigned", state: "pending"});
  });

  it("allows controller decisions against the coordination revision without FMP authority", () => {
    client._emit(EventType.FrontendInitial, initialSnapshot(false));
    client._emit(EventType.FrontendAMANCoordinationState, {type: "aman.coordination_state", version: 1, revision: 4, requests: []});
    const commandID = store.getState().sendAMANCommand({type: "aman.reject_coordination_request", request_id: "request-1", reason: "Traffic"});
    expect(client.send).toHaveBeenLastCalledWith({
      type: "aman.reject_coordination_request", version: 1,
      data: {command_id: commandID, expected_revision: 4, request_id: "request-1", reason: "Traffic"},
    });
    client._emit(EventType.FrontendAMANCoordinationState, {type: "aman.coordination_state", version: 1, revision: 5, requests: []});
    expect(store.getState().amanPendingCommands[commandID!]).toBeUndefined();
  });

  it("replaces current warnings, retains the snapshot through reconnect, and clears empty or omitted snapshots", () => {
    const warned = replacement(8);
    warned.data.warnings = [{
      id: 'warning:"technical_health"/"weather"/"weather_stale"/-/-/-',
      source: "technical_health", component: "weather", severity: "warning",
      code: "weather_stale", message: "AMAN weather is degraded: weather_stale",
    }];
    client._emit(EventType.FrontendAMANState, warned);
    expect(store.getState().amanWarnings).toMatchObject({snapshot: "available", items: [{code: "weather_stale"}]});

    store.getState().setAMANConnectionState("disconnected");
    store.getState().setAMANConnectionState("connected");
    expect(store.getState().amanWarnings.items).toHaveLength(1);

    const cleared = replacement(9);
    cleared.data.warnings = [];
    client._emit(EventType.FrontendAMANState, cleared);
    expect(store.getState().amanWarnings).toEqual({items: [], snapshot: "available"});

    const legacy = replacement(10);
    delete legacy.data.warnings;
    client._emit(EventType.FrontendAMANState, legacy);
    expect(store.getState().amanWarnings).toEqual({items: [], snapshot: "omitted"});
  });

  it("restores a valid local view and rejects selections absent from server mappings", () => {
    localStorage.setItem("flightstrips.aman.selected-view.v1", JSON.stringify({version: 1, view: "EAST"}));
    client = createMockClient();
    store = createWebSocketStore(client);
    const event = replacement(8);
    event.data.timeline_configuration = {version: "mapping-v1", mappings: [{id: 1, left: "NORTH", right: "EAST"}]};
    client._emit(EventType.FrontendAMANState, event);
    expect(store.getState().amanSelectedView).toBe("EAST");

    store.getState().setAMANSelectedView("retired");
    expect(store.getState().amanSelectedView).toBe("ALL");
    expect(JSON.parse(localStorage.getItem("flightstrips.aman.selected-view.v1")!)).toEqual({version: 1, view: "ALL"});
  });

  it("adds only command metadata to the matching typed request and tracks it as pending", () => {
    const commandID = store.getState().sendAMANCommand({type: "aman.accept_teta", callsign: "SAS123"});

    expect(commandID).toEqual(expect.any(String));
    expect(client.send).toHaveBeenCalledWith({
      type: "aman.accept_teta",
      version: 1,
      data: {command_id: commandID, expected_revision: 7, callsign: "SAS123"},
    });
    expect(store.getState().amanPendingCommands[commandID!]).toEqual({
      command_id: commandID,
      type: "aman.accept_teta",
      expected_revision: 7,
      callsign: "SAS123",
    });
    expect(store.getState().amanState?.revision).toBe(7);
  });

  it("keeps an ES-only flight and commands it by callsign without CID state", () => {
    const flight = store.getState().amanState?.flights[0];
    expect(flight).toMatchObject({callsign: "SAS123"});
    expect(flight).not.toHaveProperty("vatsim_cid");

    const commandID = store.getState().sendAMANCommand({type: "aman.accept_teta", callsign: flight!.callsign});
    expect(client.send).toHaveBeenLastCalledWith({
      type: "aman.accept_teta", version: 1,
      data: {command_id: commandID, expected_revision: 7, callsign: "SAS123"},
    });
  });

  it("tracks recompute until a server replacement confirms it", () => {
    const commandID = store.getState().sendAMANCommand({type: "aman.recompute_flight", callsign: "SAS123"})!;

    expect(client.send).toHaveBeenCalledWith({
      type: "aman.recompute_flight", version: 1,
      data: {command_id: commandID, expected_revision: 7, callsign: "SAS123"},
    });
    expect(store.getState().amanPendingCommands[commandID]?.type).toBe("aman.recompute_flight");
    client._emit(EventType.FrontendAMANState, replacement(8));
    expect(store.getState().amanPendingCommands[commandID]).toBeUndefined();
  });

  it("tracks a typed runway change through rejection and server confirmation", () => {
    const rejectedID = store.getState().sendAMANCommand({type: "aman.change_runway", callsign: "SAS123", runway_group_id: "ARRIVAL-04"})!;
    expect(client.send).toHaveBeenCalledWith({
      type: "aman.change_runway", version: 1,
      data: {command_id: rejectedID, expected_revision: 7, callsign: "SAS123", runway_group_id: "ARRIVAL-04"},
    });
    client._emit(EventType.FrontendAMANCommandRejected, {type: "aman.command_rejected", version: 1, data: {command_id: rejectedID, code: "invalid_transition", message: "protected conflict", current_revision: 7, retryable: false}});
    expect(store.getState().amanPendingCommands[rejectedID]).toBeUndefined();
    expect(store.getState().amanCommandRejections[rejectedID].command_type).toBe("aman.change_runway");

    const confirmedID = store.getState().sendAMANCommand({type: "aman.change_runway", callsign: "SAS123", runway_group_id: "ARRIVAL-04"})!;
    expect(store.getState().amanPendingCommands[confirmedID]).toMatchObject({type: "aman.change_runway", runway_group_id: "ARRIVAL-04"});
    client._emit(EventType.FrontendAMANState, replacement(8));
    expect(store.getState().amanPendingCommands[confirmedID]).toBeUndefined();
  });

  it("sends typed manual feeder ETA set and reset commands", () => {
    const setID = store.getState().sendAMANCommand({type: "aman.set_manual_feeder_eta", callsign: "SAS123", feeder_eta: "2026-07-22T12:10:00.000Z"})!;
    const resetID = store.getState().sendAMANCommand({type: "aman.reset_manual_feeder_eta", callsign: "SAS123"})!;

    expect(client.send).toHaveBeenNthCalledWith(1, {
      type: "aman.set_manual_feeder_eta", version: 1,
      data: {command_id: setID, expected_revision: 7, callsign: "SAS123", feeder_eta: "2026-07-22T12:10:00.000Z"},
    });
    expect(client.send).toHaveBeenNthCalledWith(2, {
      type: "aman.reset_manual_feeder_eta", version: 1,
      data: {command_id: resetID, expected_revision: 7, callsign: "SAS123"},
    });
  });

  it.each(["aman.desequence_flight", "aman.expedite_flight"] as const)("sends and confirms %s without client-owned sequence results", (type) => {
    const desequenceID = store.getState().sendAMANCommand({type, callsign: "SAS123"})!;
    expect(client.send).toHaveBeenLastCalledWith({
      type, version: 1,
      data: {command_id: desequenceID, expected_revision: 7, callsign: "SAS123"},
    });

    const confirmed = replacement(8);
    confirmed.data.flights[0].sequence_disposition = "desequenced";
    confirmed.data.flights[0].expedited = type === "aman.expedite_flight";
    client._emit(EventType.FrontendAMANState, confirmed);
    expect(store.getState().amanPendingCommands[desequenceID]).toBeUndefined();
    expect(store.getState().amanState?.flights[0].sequence_disposition).toBe("desequenced");
    expect(store.getState().amanState?.flights[0].expedited).toBe(type === "aman.expedite_flight");

    for (const type of ["aman.resume_flight", "aman.remove_flight"] as const) {
      const commandID = store.getState().sendAMANCommand({type, callsign: "SAS123"})!;
      expect(client.send).toHaveBeenLastCalledWith({
        type, version: 1, data: {command_id: commandID, expected_revision: 8, callsign: "SAS123"},
      });
    }
  });

  it("does not send while disconnected, unauthorized, read-only, non-authoritative, or unready", () => {
    store.getState().setAMANConnectionState("disconnected");
    expect(store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"})).toBeNull();
    store.getState().setAMANConnectionState("connected");
    expect(store.getState().sendAMANCommand({type: "aman.expedite_flight", callsign: "SAS123"})).toBeNull();
    client._emit(EventType.FrontendInitial, initialSnapshot(false));
    // Order commands such as lock go to the server, which checks STAR families.
    expect(store.getState().sendAMANCommand({type: "aman.expedite_flight", callsign: "SAS123"})).toBeNull();
    client._emit(EventType.FrontendInitial, initialSnapshot(true, true));
    expect(store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"})).toBeNull();
    store.setState({readOnly: false, amanState: {...store.getState().amanState!, authoritative: false, effective_mode: "read_only"}});
    expect(store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"})).toBeNull();
    store.setState({amanState: {...replacement(7).data, technical_health: {...replacement(7).data.technical_health, ready: false}}});
    expect(store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"})).toBeNull();
    expect(client.send).not.toHaveBeenCalled();
  });

  it("replaces authority from server snapshots and fails closed across reconnects", () => {
    expect(store.getState().amanFMPAuthority).toBe(true);

    client._emit(EventType.FrontendInitial, initialSnapshot(false));
    expect(store.getState().amanFMPAuthority).toBe(false);

    client._emit(EventType.FrontendInitial, initialSnapshot(true));
    store.getState().setAMANConnectionState("disconnected");
    expect(store.getState().amanFMPAuthority).toBe(false);

    store.getState().setAMANConnectionState("connected");
    expect(store.getState().amanFMPAuthority).toBe(false);
    client._emit(EventType.FrontendInitial, initialSnapshot(true));
    expect(store.getState().amanFMPAuthority).toBe(true);
  });

  it("keeps pending correlation through reconnect and clears it only on a newer replacement", () => {
    const commandID = store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"})!;
    store.getState().setAMANConnectionState("disconnected");
    store.getState().setAMANConnectionState("connected");
    client._emit(EventType.FrontendAMANState, replacement(7));
    expect(store.getState().amanPendingCommands[commandID]).toBeDefined();

    client._emit(EventType.FrontendAMANState, replacement(8));
    expect(store.getState().amanPendingCommands[commandID]).toBeUndefined();
    expect(store.getState().amanState?.revision).toBe(8);
  });

  it("stores the complete active runway set and derives it from legacy selection", () => {
    expect(store.getState().amanState?.active_runway_groups).toEqual(["ARRIVAL-22"]);

    const commandID = store.getState().sendAMANCommand({type: "aman.set_active_runway_groups", runway_group_ids: ["ARRIVAL-22", "ARRIVAL-04"]})!;
    expect(client.send).toHaveBeenLastCalledWith({type: "aman.set_active_runway_groups", version: 1, data: {command_id: commandID, expected_revision: 7, runway_group_ids: ["ARRIVAL-22", "ARRIVAL-04"]}});
    expect(store.getState().amanPendingCommands[commandID]).toMatchObject({runway_group_ids: ["ARRIVAL-22", "ARRIVAL-04"]});
    expect(store.getState().amanState?.active_runway_groups).toEqual(["ARRIVAL-22"]);

    const multiRunway = replacement(8);
    multiRunway.data.runway_groups.push({id: "ARRIVAL-04", selected: false, selection_schedule: []});
    multiRunway.data.active_runway_groups = ["ARRIVAL-04", "ARRIVAL-22"];
    multiRunway.data.header!.active_runway_groups.push({id: "ARRIVAL-04", active_rate_per_hour: null, rate_effective_at: null});
    client._emit(EventType.FrontendAMANState, multiRunway);

    expect(store.getState().amanState?.active_runway_groups).toEqual(["ARRIVAL-22", "ARRIVAL-04"]);
  });

  it("turns a correlated rejection into a durable visible result, including conflicts", () => {
    const commandID = store.getState().sendAMANCommand({type: "aman.lock_flight", callsign: "SAS123"})!;
    client._emit(EventType.FrontendAMANCommandRejected, {
      type: "aman.command_rejected",
      version: 1,
      data: {command_id: commandID, code: "revision_conflict", message: "revision changed", current_revision: 8, retryable: true},
    });

    expect(store.getState().amanPendingCommands[commandID]).toBeUndefined();
    expect(store.getState().amanCommandRejections[commandID]).toMatchObject({code: "revision_conflict", current_revision: 8});

    store.getState().setAMANConnectionState("disconnected");
    store.getState().setAMANConnectionState("connected");
    client._emit(EventType.FrontendAMANState, replacement(8));
    expect(store.getState().amanCommandRejections[commandID]).toMatchObject({code: "revision_conflict"});

    store.getState().dismissAMANCommandRejection(commandID);
    expect(store.getState().amanCommandRejections[commandID]).toBeUndefined();
  });

  it("reports a late move rejection without rolling back a newer sequence", () => {
    const id = store.getState().sendAMANCommand({type: "aman.move_flight", callsign: "SAS123", before_callsign: "SAS456", runway_group_id: "ARRIVAL-22"})!;
    client._emit(EventType.FrontendAMANState, replacement(9));
    client._emit(EventType.FrontendAMANCommandRejected, {
      type: "aman.command_rejected", version: 1,
      data: {command_id: id, code: "revision_conflict", message: "Order changed", current_revision: 8, retryable: true},
    });
    expect(store.getState().amanCommandRejections[id]).toMatchObject({command_type: "aman.move_flight", message: "Order changed"});
    expect(store.getState().amanState?.revision).toBe(9);
  });

  it("retains command type correlation after a newer state clears pending", () => {
    const commandID = store.getState().sendAMANCommand({
      type: "aman.select_runway_group", runway_group_id: "ARRIVAL-22", effective_at: golden.data.generated_at,
    })!;
    client._emit(EventType.FrontendAMANState, replacement(8));
    expect(store.getState().amanPendingCommands[commandID]).toBeUndefined();

    client._emit(EventType.FrontendAMANCommandRejected, {
      type: "aman.command_rejected",
      version: 1,
      data: {command_id: commandID, code: "revision_conflict", message: "revision changed", current_revision: 8, retryable: true},
    });

    expect(store.getState().amanCommandRejections[commandID].command_type).toBe("aman.select_runway_group");
  });
});


describe("EuroScope AMAN selection", () => {
  it("lets local clicks win until a newer EuroScope revision arrives", () => {
    const client = createMockClient();
    const store = createWebSocketStore(client);
    const initial = {...initialSnapshot(true), aircraft_selection: {callsign: "SAS123", revision: 1}};
    client._emit(EventType.FrontendInitial, initial);
    expect(store.getState().amanSelectedCallsign).toBe("SAS123");
    const initialGeneration = store.getState().amanEuroScopeSelectionGeneration;
    store.getState().selectAMANFlight("SAS456");
    client._emit(EventType.FrontendInitial, initial);
    client._emit(EventType.FrontendAircraftSelection, {callsign: "SAS123", revision: 1});
    expect(store.getState().amanSelectedCallsign).toBe("SAS456");
    expect(store.getState().amanEuroScopeSelectionGeneration).toBe(initialGeneration);
    client._emit(EventType.FrontendAircraftSelection, {callsign: "OTHER", revision: 3});
    client._emit(EventType.FrontendAircraftSelection, {callsign: "SAS123", revision: 2});
    expect(store.getState().amanSelectedCallsign).toBe("OTHER");
    expect(store.getState().selectedCallsign).toBeNull();
    client._emit(EventType.FrontendAircraftSelection, {callsign: null, revision: 4});
    expect(store.getState().amanSelectedCallsign).toBeNull();
  });

  it("restores snapshots after a session change and retains selection for delayed flights", () => {
    const client = createMockClient();
    const store = createWebSocketStore(client);
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 1, aircraft_selection: {callsign: "SAS123", revision: 9}});
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 2, aircraft_selection: {callsign: "SAS456", revision: 1}});
    expect(store.getState().amanSelectedCallsign).toBe("SAS456");
    expect(store.getState().amanEuroScopeSelectionRevision).toBe(1);
    client._emit(EventType.FrontendAMANState, replacement(7));
    expect(store.getState().amanSelectedCallsign).toBe("SAS456");
    client._emit(EventType.FrontendInitial, {...initialSnapshot(true), session_id: 3});
    expect(store.getState().amanSelectedCallsign).toBeNull();
    expect(store.getState().amanEuroScopeSelectionRevision).toBe(0);
  });

  it("retains passive selection while invalidated and resets revisions for a fresh snapshot or own instance", () => {
    const client = createMockClient();
    const store = createWebSocketStore(client);
    const board = {session_id: 1, airport: "EKCH", environment: "LIVE", instance_id: "one", membership_id: "a", generation: "1", transport_generation: "1", definition_revision: "v1", subscription_id: "tab"};
    const initial = {...initialSnapshot(true), session_id: 1, board, aircraft_selection: {callsign: "SAS123", revision: 1}};
    client._emit(EventType.FrontendInitial, initial);
    const initialGeneration = store.getState().amanEuroScopeSelectionGeneration;
    client._emit(EventType.FrontendInitial, {...initial, board: {...board, membership_id: "b"}, aircraft_selection: {callsign: "SAS456", revision: 1}});
    expect(store.getState().amanSelectedCallsign).toBe("SAS456");
    expect(store.getState().amanEuroScopeSelectionRevision).toBe(1);
    expect(store.getState().amanEuroScopeSelectionGeneration).toBeGreaterThan(initialGeneration);
    client._invalidate();
    expect(store.getState().amanSelectedCallsign).toBe("SAS456");
    expect(store.getState().readOnly).toBe(true);
    expect(store.getState().amanEuroScopeSelectionRevision).toBe(0);
    const invalidatedGeneration = store.getState().amanEuroScopeSelectionGeneration;
    client._emit(EventType.FrontendInitial, {...initial, board: {...board, membership_id: "b"}});
    expect(store.getState().amanSelectedCallsign).toBe("SAS123");
    expect(store.getState().amanEuroScopeSelectionGeneration).toBeGreaterThan(invalidatedGeneration);
  });

});

describe("AMAN controller sequencing", () => {
  it("sends order commands without FMP authority but keeps FMP-only commands local", () => {
    const client = createMockClient();
    const store = createWebSocketStore(client);
    store.getState().setAMANConnectionState("connected");
    client._emit(EventType.FrontendInitial, initialSnapshot(false));
    client._emit(EventType.FrontendAMANState, replacement(7));

    expect(store.getState().sendAMANCommand({type: "aman.swap_flights", callsign: "SAS1", other_callsign: "SAS2"})).not.toBeNull();
    expect(client.send).toHaveBeenLastCalledWith(expect.objectContaining({type: "aman.swap_flights"}));
    expect(store.getState().sendAMANCommand({type: "aman.expedite_flight", callsign: "SAS1"})).toBeNull();
  });
});
