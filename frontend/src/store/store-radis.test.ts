import {expect, it, vi} from "vitest";
import {createWebSocketStore} from "./store";
import type {WebSocketClient} from "@/api/websocket";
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
