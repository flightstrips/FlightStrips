import {describe, expect, it, vi} from "vitest";
import {createWebSocketStore} from "./store";
import type {WebSocketClient} from "@/api/websocket";
import {stripDraft} from "@/api/strip-board";
import {EventType, type FrontendStrip} from "@/api/models";

it("sends revisioned RADIS actions without local authority and blocks every action on own disconnect", () => {
  const handlers = new Map<EventType, (event: unknown) => void>();
  const client = {on: vi.fn((type, fn) => {handlers.set(type, fn); return () => handlers.delete(type);}), send: vi.fn(() => true), setReadOnly: vi.fn(), isConnected: () => true};
  const store = createWebSocketStore(client as unknown as WebSocketClient);
  store.setState({isInitialized: true, readOnly: false, ownPluginReady: true, airport: "EKBI", boardDefinition: {view: "radis",board_state:{revisioned:true,recovery_seconds:123}, definition_revision: "EKBI-fixture", actions: ["strip.move", "strip.annotate"], capabilities: {cdm: true, stands: true, text_pilot: true, pdc: false, aman: false}}, strips: [{id: 11, version: 7, callsign: "LOCAL1", bay: "PASSIVE_TOP", sequence: 1000}] as FrontendStrip[]});
  const before = store.getState().strips;
  expect(store.getState().annotateStrip("LOCAL1", "notes", "shared")).toBe(true);
  expect(store.getState().moveBoardStrip("LOCAL1", "ACTIVE", null)).toBe(true);
  expect(store.getState().updateBoardStrip("LOCAL1", {altitude: 2300, assigned_squawk: "2401"})).toBe(true);
  expect(client.send.mock.calls[0]).toEqual([{type: "strip.annotate", callsign: "LOCAL1", strip_id: 11, version: 7, definition_revision: "EKBI-fixture", field: "notes", value: "shared", enabled: false}]);
  expect(store.getState().strips).toBe(before);
  handlers.get(EventType.FrontendDisconnect)!({board:{session_id:1},read_only: true});
  client.send.mockClear();
  expect(store.getState().annotateStrip("LOCAL1", "deicing", "", true)).toBe(false);
  expect(store.getState().moveBoardStrip("LOCAL1", "RUNWAY", null)).toBe(false);
  expect(store.getState().updateBoardStrip("LOCAL1", {heading: 100})).toBe(false);
  expect(store.getState().createLocalStrip({callsign:"LOCAL2",origin:"EKBI",destination:"EKBI",aircraft_type:"",route:"",registration:"",requested_altitude:0,runway:"",notes:""})).toBe(false);
  expect(store.getState().findConnectedFlights("")).toBe(false);
  expect(store.getState().admitConnectedFlight({callsign:"FOUND",cid:"1",logon_time:"2026-01-01T00:00:00Z",source_revision:"1",origin:"EKBI",destination:"EKYT",aircraft_type:""})).toBe(false);
  expect(store.getState().removeStripBoardEntry("LOCAL1")).toBe(false);
  expect(store.getState().restoreStripBoardEntry("LOCAL1")).toBe(false);
  expect(client.send).not.toHaveBeenCalled();
  expect(store.getState().strips).toBe(before);
  store.dispose();
});

it("sends the RADIS off-block click and keeps the CDM taxi time with its runway", () => {
  const handlers = new Map<EventType, (event: unknown) => void>();
  const client = {on: vi.fn((type, fn) => {handlers.set(type, fn); return () => handlers.delete(type);}), send: vi.fn(() => true), setReadOnly: vi.fn(), isConnected: () => true};
  const store = createWebSocketStore(client as unknown as WebSocketClient);
  store.setState({isInitialized: true, readOnly: false, ownPluginReady: true, airport: "EKBI", boardDefinition: {view: "radis",board_state:{revisioned:true,recovery_seconds:123}, definition_revision: "EKBI-fixture", actions: ["strip.move", "strip.annotate"], capabilities: {cdm: true, stands: true, text_pilot: true, pdc: false, aman: false}}, strips: [{id: 11, version: 7, callsign: "DLH459", bay: "PASSIVE_TOP", sequence: 1000, runway: "27"}] as FrontendStrip[]});
  expect(store.getState().cdmOffBlock("DLH459", true)).toBe(true);
  expect(store.getState().cdmOffBlock("DLH459", false)).toBe(true);
  expect(client.send.mock.calls).toEqual([
    [{type: "cdm_off_block", callsign: "DLH459", revision: {strip_id: 11, version: 7, definition_revision: "EKBI-fixture"}, off_block: true}],
    [{type: "cdm_off_block", callsign: "DLH459", revision: {strip_id: 11, version: 7, definition_revision: "EKBI-fixture"}, off_block: false}],
  ]);
  handlers.get(EventType.FrontendCdmData)!({type: EventType.FrontendCdmData, callsign: "DLH459", eobt: "1345", tobt: "", tsat: "", ctot: "1410", taxi_minutes: 12, taxi_runway: "27"});
  expect(store.getState().strips[0]).toMatchObject({ctot: "1410", taxi_minutes: 12, taxi_runway: "27"});

  store.setState({ownPluginReady: false});
  expect(store.getState().cdmOffBlock("DLH459", true)).toBe(false);
  store.setState({ownPluginReady: true});
  // Read-only boards cannot mark off-block.
  store.setState({readOnly: true});
  client.send.mockClear();
  expect(store.getState().cdmOffBlock("DLH459", true)).toBe(false);
  expect(client.send).not.toHaveBeenCalled();
  store.dispose();
});

describe("a RADIS edit that was open while the strip changed", () => {
  const opened = {id: 11, version: 7, callsign: "DLH459", bay: "PASSIVE_TOP", sequence: 1000, runway: "27", cleared_altitude: 3000, heading: 0, sid: "", route: "DCT", squawk: "2401", board_state: {annotations: {notes: "", taxi: "", point: ""}}} as unknown as FrontendStrip;
  const definition = {view: "radis", board_state: {revisioned: true, recovery_seconds: 123}, definition_revision: "EKBI-fixture", actions: ["strip.move", "strip.annotate"], capabilities: {cdm: true, stands: true, text_pilot: true, pdc: false, aman: false}};
  const setup = (update: Partial<FrontendStrip>) => {
    const handlers = new Map<EventType, (event: unknown) => void>();
    const client = {on: vi.fn((type, fn) => {handlers.set(type, fn); return () => handlers.delete(type);}), send: vi.fn((_event: unknown) => true), setReadOnly: vi.fn(), isConnected: () => true};
    const store = createWebSocketStore(client as unknown as WebSocketClient);
    store.setState({isInitialized: true, readOnly: false, ownPluginReady: true, airport: "EKBI", boardDefinition: definition as never, strips: [opened]});
    const draft = stripDraft(store.getState().strips[0], store.getState().boardDefinition)!;
    handlers.get(EventType.FrontendStripUpdate)!({...opened, version: 9, ...update});
    return {store, client, draft};
  };
  const edits: [string, Partial<FrontendStrip>, (s: ReturnType<typeof setup>) => boolean][] = [
    ["altitude", {cleared_altitude: 5000}, ({store, draft}) => store.getState().updateBoardStrip("DLH459", {altitude: 4000}, draft)],
    ["heading", {heading: 90}, ({store, draft}) => store.getState().updateBoardStrip("DLH459", {heading: 120}, draft)],
    ["runway", {runway: "09"}, ({store, draft}) => store.getState().updateBoardStrip("DLH459", {runway: "27"}, draft)],
    ["SID after a runway change", {runway: "09"}, ({store, draft}) => store.getState().updateBoardStrip("DLH459", {sid: "ABC1A", heading: 0}, draft)],
    ["point after a heading change", {heading: 90}, ({store, draft}) => store.getState().annotateStrip("DLH459", "point", "N", false, draft)],
    ["notes", {board_state: {annotations: {notes: "PEER", taxi: "", point: ""}} as never}, ({store, draft}) => store.getState().annotateStrip("DLH459", "notes", "MINE", false, draft)],
    ["taxi", {board_state: {annotations: {notes: "", taxi: "A", point: ""}} as never}, ({store, draft}) => store.getState().annotateStrip("DLH459", "taxi", "B", false, draft)],
    ["altitude a peer requested", {board_state: {...opened.board_state!, edit_versions: {altitude: 8}}}, ({store, draft}) => store.getState().updateBoardStrip("DLH459", {altitude: 4000}, draft)],
    ["point after a peer requested a heading", {board_state: {...opened.board_state!, edit_versions: {heading: 8}}}, ({store, draft}) => store.getState().annotateStrip("DLH459", "point", "N", false, draft)],
    ["squawk a peer requested", {board_state: {...opened.board_state!, edit_versions: {assigned_squawk: 8}}}, ({store, draft}) => store.getState().updateBoardStrip("DLH459", {assigned_squawk: "2402"}, draft)],
    ["drag after a peer moved it in its bay", {board_state: {...opened.board_state!, edit_versions: {position: 8}}}, ({store, draft}) => store.getState().moveBoardStrip("DLH459", "ACTIVE", null, draft)],
    ["drag", {bay: "RUNWAY"}, ({store, draft}) => store.getState().moveBoardStrip("DLH459", "ACTIVE", null, draft)],
  ];
  const sentVersion = (client: {send: {mock: {calls: unknown[][]}}}) => {
    const event = client.send.mock.calls.at(-1)![0] as {version?: number; revision?: {version: number}};
    return event.revision?.version ?? event.version;
  };
  it.each(edits)("sends the current revision for %s when only other data changed", (_name, _conflict, edit) => {
    const context = setup({squawk: "7000", sequence: 2000, board_state: {...opened.board_state!, edit_versions: {stand: 8}}});
    expect(edit(context)).toBe(true);
    expect(sentVersion(context.client)).toBe(9);
    context.store.dispose();
  });
  it.each(edits)("keeps the opened revision for %s when the same data changed", (_name, conflict, edit) => {
    const context = setup(conflict);
    expect(edit(context)).toBe(true);
    expect(sentVersion(context.client)).toBe(7);
    context.store.dispose();
  });
  it.each([[0, 7], [3000, 9]])("with %i ft cleared, sends version %i for an altitude after a peer marked CLD", (cleared_altitude, version) => {
    const context = setup({cleared_altitude, board_state: {...opened.board_state!, annotations: {...opened.board_state!.annotations, cld: true}}});
    context.draft.strip = {...context.draft.strip, cleared_altitude};
    context.store.getState().updateBoardStrip("DLH459", {altitude: 4000}, context.draft);
    expect(sentVersion(context.client)).toBe(version);
    context.store.dispose();
  });
  it("keeps the opened revision when the callsign is a different strip or the airport definition changed", () => {
    const reused = setup({id: 12});
    reused.store.getState().updateBoardStrip("DLH459", {altitude: 4000}, reused.draft);
    expect(reused.client.send.mock.calls.at(-1)![0]).toMatchObject({revision: {strip_id: 11, version: 7}});
    reused.store.dispose();
    const redefined = setup({});
    redefined.store.setState({boardDefinition: {...definition, definition_revision: "EKBI-next"} as never});
    redefined.store.getState().updateBoardStrip("DLH459", {altitude: 4000}, redefined.draft);
    expect(redefined.client.send.mock.calls.at(-1)![0]).toMatchObject({revision: {version: 7, definition_revision: "EKBI-fixture"}});
    redefined.store.dispose();
  });
});
