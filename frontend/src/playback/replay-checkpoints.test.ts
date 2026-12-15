import { afterEach, describe, expect, it, vi } from 'vitest';
import { Bay } from '@/api/models';
import { BoardReplay, CHECKPOINT_INTERVAL, MAX_CHECKPOINTS_PER_SEGMENT, type RecordingActivity } from './replay';
import { PassiveEventSource } from './passive-source';
import { activity, load, snapshot, strip, tactical } from './fixtures';

const replays: BoardReplay[] = [];
function replay() { const instance = new BoardReplay(); replays.push(instance); return instance; }
afterEach(() => { for (const instance of replays.splice(0)) instance.clear(); vi.restoreAllMocks(); });

const bays = [Bay.NotCleared, Bay.Cleared, Bay.Push, Bay.Taxi, Bay.Depart];
const callsigns = Array.from({length: 120}, (_, i) => `SAS${100 + i}`);
const boardSnapshot = (sessionId = 1, airport = 'EKCH') => snapshot({session_id: sessionId, airport,
  strips: callsigns.map((callsign, i) => strip({callsign, sequence: 100 + i, bay: bays[i % bays.length]}))});

/** Board data only: the store's actions and its VACS client are not state. */
function boardData(board: BoardReplay): Record<string, unknown> {
  const state = board.getSnapshot().store?.getState() ?? {};
  return Object.fromEntries(Object.entries(state).filter(([key, value]) => typeof value !== 'function' && key !== 'vacsClient'));
}

/** Varied changes after one snapshot, several sharing a timestamp. */
function mixedEvents(count: number, sessionId = 1): RecordingActivity[] {
  const events: RecordingActivity[] = [];
  for (let i = 0; i < count; i++) {
    const time = 100 + Math.floor(i / 3) * 0.5;
    const callsign = callsigns[(i * 7) % callsigns.length];
    switch (i % 6) {
      case 0: events.push(activity(time, 'bay', {callsign, bay: bays[i % bays.length], sequence: 1000 + i}, sessionId)); break;
      case 1: events.push(activity(time, 'cleared_altitude', {callsign, altitude: 1000 * (i % 30)}, sessionId)); break;
      case 2: events.push(activity(time, 'squawk', {callsign, squawk: String(1000 + (i % 6000)).padStart(4, '0')}, sessionId)); break;
      case 3: events.push(activity(time, 'strip_update', {strip: strip({callsign, sequence: 2000 + i, bay: bays[(i + 1) % bays.length], cleared_altitude: i})}, sessionId)); break;
      case 4: events.push(activity(time, 'tactical_strip_created', {strip: tactical({id: i, session_id: sessionId, sequence: i})}, sessionId)); break;
      default: events.push(activity(time, 'tactical_strip_deleted', {id: i - 1, session_id: sessionId}, sessionId)); break;
    }
  }
  return events;
}

describe('checkpointed backward seeks', () => {
  it('rebuild exactly the state of a full replay, including tied timestamps and airport switches', () => {
    const events = [activity(100, 'board_snapshot', boardSnapshot()), ...mixedEvents(2400),
      activity(100, 'board_snapshot', boardSnapshot(2, 'ESSA'), 2), ...mixedEvents(600, 2)];
    const recording = load(events, {startTime: 100, endTime: 520});
    const board = replay();
    board.load(recording);
    board.selectLayout('GEGW');
    // Scrub forward to build checkpoints, then seek around them in both directions.
    const times = [500, 499.5, 250, 250.5, 101, 400, 100, 333, 499, 120.5, 450, 300, 480];
    for (const time of times) {
      board.seek('recording-a', time);
      const full = replay();
      full.load(recording);
      full.selectLayout('GEGW');
      full.seek('recording-a', time);
      expect(board.getSnapshot().status).toBe('ready');
      expect(boardData(board)).toEqual(boardData(full));
      full.clear();
    }
    board.selectAirport(2);
    board.seek('recording-a', 150);
    board.seek('recording-a', 120);
    const full = replay();
    full.load(recording);
    full.selectAirport(2);
    full.seek('recording-a', 120);
    expect(boardData(board)).toEqual(boardData(full));
  });

  it('keeps a bounded, evenly spaced set of checkpoints', () => {
    const count = CHECKPOINT_INTERVAL * MAX_CHECKPOINTS_PER_SEGMENT * 3;
    const events = [activity(100, 'board_snapshot', boardSnapshot()),
      ...Array.from({length: count}, (_, i) => activity(100 + i * 0.01, 'bay', {callsign: callsigns[i % 120], bay: bays[i % 5], sequence: i}))];
    const board = replay();
    board.load(load(events, {startTime: 100, endTime: 100 + count * 0.01}));
    board.seek('recording-a', 100 + count * 0.01);
    const segments = (board as unknown as {segments: Map<string, {interval: number; checkpoints: {index: number}[]}>}).segments;
    const [segment] = segments.values();
    expect(segment.checkpoints.length).toBeLessThanOrEqual(MAX_CHECKPOINTS_PER_SEGMENT);
    expect(segment.checkpoints.length).toBeGreaterThan(MAX_CHECKPOINTS_PER_SEGMENT / 2);
    expect(segment.checkpoints.every(checkpoint => checkpoint.index % segment.interval === 0)).toBe(true);
  });

  it('makes a short backward seek near the end of a long single-snapshot session cheap', () => {
    // 120 strips and 20,000 bay changes after one snapshot.
    const count = 20_000;
    const events = [activity(100, 'board_snapshot', boardSnapshot()),
      ...Array.from({length: count}, (_, i) => activity(100 + i * 0.5, 'bay', {callsign: callsigns[i % 120], bay: bays[i % 5], sequence: i}))];
    const end = 100 + count * 0.5;
    const recording = load(events, {startTime: 100, endTime: end});
    const board = replay();
    board.load(recording);
    let started = performance.now();
    board.seek('recording-a', end);
    const forward = performance.now() - started;
    const emit = vi.spyOn(PassiveEventSource.prototype, 'emit');
    started = performance.now();
    board.seek('recording-a', end - 1);
    const backward = performance.now() - started;
    const emitted = emit.mock.calls.length;
    emit.mockRestore();
    const full = replay();
    full.load(recording);
    started = performance.now();
    full.seek('recording-a', end - 1);
    const rebuild = performance.now() - started;
    console.info(`full replay ${forward.toFixed(0)} ms; 1 s backward seek ${backward.toFixed(1)} ms (${emitted} events); uncached rebuild ${rebuild.toFixed(0)} ms`);
    // The snapshot, its auxiliaries and at most one checkpoint interval of
    // changes (the interval has doubled to keep 32 checkpoints over 20,000).
    const [segment] = (board as unknown as {segments: Map<string, {interval: number}>}).segments.values();
    expect(segment.interval).toBeLessThanOrEqual(count / (MAX_CHECKPOINTS_PER_SEGMENT / 2));
    expect(emitted).toBeLessThanOrEqual(segment.interval + 4);
    expect(backward).toBeLessThan(rebuild / 3);
    expect(boardData(board)).toEqual(boardData(full));
  });
});
