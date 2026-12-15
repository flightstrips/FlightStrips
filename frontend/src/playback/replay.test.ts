import { afterEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { isAMANStateEvent } from '@/api/aman';
import { Bay, EventType } from '@/api/models';
import { WebSocketClient } from '@/api/websocket';
import { BoardReplay, type RecordingActivity } from './replay';
import { PassiveEventSource } from './passive-source';
import { activity, load, snapshot, strip, tactical } from './fixtures';

const replays: BoardReplay[] = [];
// Generated and verified by the Go archival producer, including sanitization.
const archived = JSON.parse(readFileSync(resolve(process.cwd(), '../backend/internal/recordings/testdata/playback-events.json'), 'utf8')) as Record<string, RecordingActivity>;
const fromWire = (name: string, time: number): RecordingActivity => ({...structuredClone(archived[name]), time,
  data: {...structuredClone(archived[name].data), sessionId: 1}});
function replay() { const instance = new BoardReplay(); replays.push(instance); return instance; }
afterEach(() => { for (const instance of replays.splice(0)) instance.clear(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe('recorded board replay', () => {
  it('accepts production AMAN states with controller attribution and retains them across snapshot resets', () => {
    const state = archived.aman.data.state;
    expect(isAMANStateEvent(state)).toBe(true);
    expect(JSON.stringify(state)).toContain('1234567');
    const board = replay();
    const captured = activity(140, 'board_snapshot', snapshot());
    captured.data.aman = state;
    captured.data.amanCoordination = {type: 'aman.coordination_state', version: 1, revision: 3, requests: []};
    const empty = activity(160, 'board_snapshot', snapshot());
    empty.data.aman = null;
    empty.data.amanCoordination = null;
    board.load(load([activity(100, 'board_snapshot', snapshot()), fromWire('aman', 101),
      activity(120, 'board_snapshot', snapshot()), captured, empty, activity(180, 'board_snapshot', snapshot())]));
    for (const time of [110, 125, 145, 110]) {
      board.seek('recording-a', time);
      const current = board.getSnapshot().store!.getState();
      expect(current.amanPresentationStatus).toBe('ready');
      expect(current.amanState?.revision).toBe(7);
      expect(current.amanState?.runway_groups[0].gaps?.[0].created_by).toBe('1234567');
      expect(current.amanState?.runway_groups[0].capacity_reservations?.[0].created_by).toBe('1234567');
      expect(current.amanState?.flights[0].eta_review?.actor).toBe('1234567');
      if (time === 145) expect(current.amanState?.coordination_revision).toBe(3);
    }
    board.seek('recording-a', 185);
    expect(board.getSnapshot().store!.getState().amanState).toBeNull();
    board.seek('recording-a', 100);
    expect(board.getSnapshot().store!.getState().amanState).toBeNull();
  });

  it('replays a production inbound CTOT publication between snapshots', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot()), fromWire('inbound', 110)]));
    expect(board.getSnapshot().store!.getState().inboundDepartures).toBeNull();
    board.seek('recording-a', 115);
    expect(board.getSnapshot().store!.getState().inboundDepartures?.ctot_flights?.[0]).toMatchObject({callsign: 'SAS123', ctot: '1030', status: 'pending'});
    board.seek('recording-a', 105);
    expect(board.getSnapshot().store!.getState().inboundDepartures).toBeNull();
  });

  it('restores recorded weather across legacy snapshot boundaries, backward seeks and airport changes', () => {
    const board = replay();
    const weather = {metar: 'EKCH 141200Z 22010KT 9999 SCT030 05/02 Q1013', arr_atis_code: 'A', dep_atis_code: 'B'};
    board.load(load([
      activity(100, 'board_snapshot', snapshot()),
      activity(101, 'atis_update', weather),
      activity(120, 'board_snapshot', snapshot()),
      activity(100, 'board_snapshot', snapshot({session_id: 2, airport: 'ESSA'}), 2),
    ]));
    board.seek('recording-a', 110);
    expect(board.getSnapshot().store!.getState()).toMatchObject({metar: weather.metar, arrAtisCode: 'A', depAtisCode: 'B'});
    board.seek('recording-a', 125);
    expect(board.getSnapshot().store!.getState().metar).toBe(weather.metar);
    board.seek('recording-a', 100);
    expect(board.getSnapshot().store!.getState().metar).toBe('');
    board.seek('recording-a', 125);
    expect(board.getSnapshot().store!.getState().metar).toBe(weather.metar);
    board.selectAirport(2);
    expect(board.getSnapshot().store!.getState().metar).toBe('');
    board.selectAirport(1);
    expect(board.getSnapshot().store!.getState().metar).toBe(weather.metar);
  });

  it('uses weather captured with each new snapshot and respects an explicit empty replacement', () => {
    const board = replay();
    const weather = {metar: 'EKCH 141200Z 22010KT 9999 SCT030 05/02 Q1013', arr_atis_code: 'A', dep_atis_code: 'B'};
    const datedSnapshot = (time: number, atis: unknown) => {
      const event = activity(time, 'board_snapshot', snapshot());
      event.data.atis = atis;
      return event;
    };
    board.load(load([datedSnapshot(100, weather), activity(101, 'atis_update', {...weather, arr_atis_code: 'C'}),
      datedSnapshot(120, {...weather, arr_atis_code: 'D'}), datedSnapshot(140, null), activity(160, 'board_snapshot', snapshot())]));
    expect(board.getSnapshot().store!.getState().arrAtisCode).toBe('A');
    board.seek('recording-a', 125);
    expect(board.getSnapshot().store!.getState().arrAtisCode).toBe('D');
    board.seek('recording-a', 110);
    expect(board.getSnapshot().store!.getState().arrAtisCode).toBe('C');
    board.seek('recording-a', 145);
    expect(board.getSnapshot().store!.getState().metar).toBe('');
    board.seek('recording-a', 165);
    expect(board.getSnapshot().store!.getState().metar).toBe('');
  });

  it('seeks forward and backward without keeping future strips, preserving equal-time source order', () => {
    const board = replay();
    board.load(load([
      activity(120, 'board_snapshot', snapshot({strips: [strip({stand: 'B20'})]})),
      activity(110, 'marked', {callsign: 'SAS123', marked: true}),
      activity(100, 'board_snapshot', snapshot()),
      activity(110, 'marked', {callsign: 'SAS123', marked: false}),
      activity(112, 'strip_update', {...strip({callsign: 'FUTURE1'}), type: EventType.FrontendStripUpdate}),
      activity(114, 'bay', {callsign: 'SAS123', bay: Bay.Push, sequence: 400}),
    ]));
    expect(board.getSnapshot().store?.getState().strips[0].stand).toBe('A18');
    board.seek('recording-a', 115);
    const futureStore = board.getSnapshot().store!;
    expect(futureStore.getState().strips).toHaveLength(2);
    expect(futureStore.getState().strips[0]).toMatchObject({marked: false, bay: Bay.Push});
    board.seek('recording-a', 105);
    expect(board.getSnapshot().store).not.toBe(futureStore);
    expect(futureStore.getState().strips).toEqual([]);
    expect(board.getSnapshot().store?.getState().strips).toHaveLength(1);
    expect(board.getSnapshot().store?.getState().strips[0].bay).toBe(Bay.NotCleared);
    board.seek('recording-a', 125);
    expect(board.getSnapshot().store?.getState().strips[0].stand).toBe('B20');
    expect(board.getSnapshot().store?.getState().strips).toHaveLength(1);
    board.seek('recording-a', 111);
    expect(board.getSnapshot().store?.getState().strips[0].stand).toBe('A18');
  });

  it('uses the real bay, ownership, clearance, tactical, runway, CDM and disconnect handlers', () => {
    const board = replay();
    board.load(load([
      activity(100, 'board_snapshot', snapshot()),
      activity(101, 'bulk_bay', {bay: Bay.Cleared, strips: [{callsign: 'SAS123', sequence: 350}]}),
      activity(102, 'owners_update', {callsign: 'SAS123', owner: '121.900', next_owners: ['118.580'], previous_owners: ['118.100']}),
      activity(103, 'cleared_altitude', {callsign: 'SAS123', altitude: 7000}),
      activity(104, 'assigned_squawk', {callsign: 'SAS123', squawk: '2345'}),
      fromWire('heading', 105),
      activity(106, 'pdc_state_change', {callsign: 'SAS123', state: 'CLEARED'}),
      activity(107, 'tactical_strip_created', {strip: tactical()}),
      activity(108, 'tactical_strip_moved', {id: 4, bay: Bay.RwyArr, sequence: 400}),
      activity(109, 'run_way_configuration', {runway_setup: {departure: ['04R'], arrival: ['04L']}}),
      activity(110, 'cdm_data_batch', {updates: [{callsign: 'SAS123', eobt: '1200', tobt: '1202', tsat: '1207', ctot: '1210', startup_given: true}]}),
      activity(112, 'tactical_strip_updated', {strip: tactical({label: '04L', marked: true})}),
      activity(114, 'tactical_strip_deleted', {id: 4}),
      activity(116, 'aircraft_disconnect', {callsign: 'SAS123'}),
      activity(118, 'disconnect', {read_only: false}),
    ]));
    board.seek('recording-a', 111);
    const state = board.getSnapshot().store!.getState();
    expect(state.strips[0]).toMatchObject({bay: Bay.Cleared, sequence: 350, owner: '121.900',
      next_controllers: ['118.580'], previous_controllers: ['118.100'], cleared_altitude: 7000,
      assigned_squawk: '2345', heading: 220, pdc_state: 'CLEARED', tobt: '1202', tsat: '1207', ctot: '1210', startup_given: true});
    expect(state.runwaySetup).toEqual({departure: ['04R'], arrival: ['04L']});
    expect(state.tacticalStrips[0]).toMatchObject({id: 4, bay: Bay.RwyArr, sequence: 400});
    board.seek('recording-a', 113);
    expect(board.getSnapshot().store!.getState().tacticalStrips[0]).toMatchObject({label: '04L', marked: true});
    board.seek('recording-a', 115);
    expect(board.getSnapshot().store!.getState().tacticalStrips).toEqual([]);
    board.seek('recording-a', 117);
    expect(board.getSnapshot().store!.getState().strips).toEqual([]);
    board.seek('recording-a', 119);
    expect(board.getSnapshot().status).toBe('disconnected');
    expect(board.getSnapshot().store!.getState().readOnly).toBe(true);
    board.seek('recording-a', 111);
    expect(board.getSnapshot().store!.getState().strips).toHaveLength(1);
  });

  it('isolates airports and rejects mismatched nested session and airport payloads', () => {
    const board = replay();
    board.load(load([
      activity(100, 'board_snapshot', snapshot()),
      activity(100, 'board_snapshot', snapshot({session_id: 2, airport: 'ESSA', strips: [strip({origin: 'ESSA', stand: '51'})]}), 2),
      activity(110, 'stand', {callsign: 'SAS123', stand: 'A20'}),
      activity(110, 'stand', {callsign: 'SAS123', stand: '52'}, 2),
      activity(111, 'stand', {callsign: 'SAS123', stand: 'BAD', session_id: 1}, 2),
      activity(112, 'stand', {callsign: 'SAS123', stand: 'BAD', airport: 'EKCH'}, 2),
      activity(113, 'stand', {callsign: 'SAS123', stand: 'BAD'}, 3),
    ]));
    board.seek('recording-a', 115);
    const first = board.getSnapshot().store!;
    expect(first.getState().strips[0].stand).toBe('A20');
    board.selectAirport(2);
    expect(first.getState().strips).toEqual([]);
    expect(board.getSnapshot().store!.getState()).toMatchObject({airport: 'ESSA', amanSessionID: 2});
    expect(board.getSnapshot().store!.getState().strips[0].stand).toBe('52');
    board.seek('recording-a', 105);
    expect(board.getSnapshot().store!.getState().strips[0].stand).toBe('51');
    board.selectAirport(1);
    expect(board.getSnapshot().store!.getState().strips[0].stand).toBe('A18');
  });

  it('blocks commands and optimistic state changes without creating any live connection', () => {
    const websocket = vi.fn(() => { throw new Error('No live sockets in replay'); });
    vi.stubGlobal('WebSocket', websocket);
    const connect = vi.spyOn(WebSocketClient.prototype, 'connect');
    const send = vi.spyOn(WebSocketClient.prototype, 'send');
    const board = replay();
    const initial = snapshot();
    board.load(load([activity(100, 'board_snapshot', initial), activity(101, 'aman.fmp_authority', {has_fmp_authority: true})]));
    const state = board.getSnapshot().store!.getState();
    expect(state).toMatchObject({readOnly: true, observer: true, ownPluginReady: false, amanFMPAuthority: false, localIp: ''});
    expect(state.boardDefinition).toEqual(initial.definition);
    state.move('SAS123', Bay.Push);
    state.setStartReq('SAS123', true);
    state.selectStrip('SAS123');
    state.setLocalMarked('SAS123', true);
    state.vacsClient.start();
    board.seek('recording-a', 102);
    expect(board.getSnapshot().store!.getState().strips[0]).toEqual(state.strips[0]);
    expect(board.getSnapshot().store!.getState().selectedCallsign).toBeNull();
    expect(board.getSnapshot().store!.getState().localMarked).toEqual({});
    expect(new PassiveEventSource().send()).toBe(false);
    expect(websocket).not.toHaveBeenCalled();
    expect(connect).not.toHaveBeenCalled();
    expect(send).not.toHaveBeenCalled();
    expect(initial.read_only).toBe(false);
  });

  it('clears private data from the event stream and any retained store references', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot({messages: [{id: 7, sender: 'PRIVATE', text: 'private', recipients: [], is_broadcast: false}]}))]));
    const old = board.getSnapshot().store!;
    board.clear();
    expect(board.getSnapshot()).toMatchObject({sessionId: null, airports: [], selectedAirport: null, store: null, status: 'empty'});
    expect(old.getState()).toMatchObject({strips: [], messages: [], tacticalStrips: [], airport: '', callsign: '', boardDefinition: null, runwaySetup: {departure: [], arrival: []}});
    expect(board.seek('recording-a', 105)).toBe(false);
    board.load(load([], {sessionId: 'recording-b'}));
    expect(board.getSnapshot().status).toBe('missing');
    expect(board.getSnapshot().store).toBeNull();
  });

  it('shows missing history before a snapshot and for legacy, absent or invalid definitions', () => {
    const board = replay();
    board.load(load([
      {time: 100, type: 'activity', data: {type: 'session_snapshot', session: {id: 1, airport: 'EKCH'}, strips: [strip()]}},
      activity(105, 'board_snapshot', snapshot()),
      activity(115, 'board_snapshot', snapshot({definition: undefined})),
      activity(125, 'board_snapshot', snapshot()),
    ]));
    expect(board.getSnapshot().status).toBe('missing');
    expect(board.getSnapshot().message).toContain('Legacy');
    board.seek('recording-a', 110);
    expect(board.getSnapshot().status).toBe('ready');
    board.seek('recording-a', 120);
    expect(board.getSnapshot().status).toBe('missing');
    expect(board.getSnapshot().store).toBeNull();
    board.seek('recording-a', 130);
    expect(board.getSnapshot().status).toBe('ready');
    board.seek('recording-a', 102);
    expect(board.getSnapshot().store).toBeNull();
  });

  it('rejects stale recording ids, nonfinite and out-of-range times while allowing backward seeks', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot())]));
    expect(board.seek('old-recording', 120)).toBe(false);
    for (const time of [99, 201, NaN, Infinity]) expect(board.seek('recording-a', time)).toBe(false);
    expect(board.getSnapshot().time).toBe(100);
    expect(board.seek('recording-a', 150)).toBe(true);
    expect(board.seek('recording-a', 101)).toBe(true);
  });
});
