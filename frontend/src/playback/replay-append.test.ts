import { afterEach, describe, expect, it, vi } from 'vitest';
import { Bay } from '@/api/models';
import { BoardReplay, type PlaybackAppend, type RecordingActivity } from './replay';
import { activity, load, snapshot, strip } from './fixtures';

const replays: BoardReplay[] = [];
function replay() { const instance = new BoardReplay(); replays.push(instance); return instance; }
afterEach(() => { for (const instance of replays.splice(0)) instance.clear(); vi.restoreAllMocks(); });

const append = (events: RecordingActivity[], endTime: number): PlaybackAppend =>
  ({type: 'flightstrips-playback/append', sessionId: 'recording-a', endTime, events});
const bay = (board: BoardReplay) => board.getSnapshot().store?.getState().strips.find(item => item.callsign === 'SAS123')?.bay;
const fullReplay = (events: RecordingActivity[], endTime: number, time: number) => {
  const board = replay();
  board.load(load(events, {endTime}));
  board.seek('recording-a', time);
  return bay(board);
};

describe('recordings in progress', () => {
  it('starts without a snapshot and shows the board once the first one arrives', () => {
    const board = replay();
    board.load(load([], {endTime: 100}));
    expect(board.getSnapshot().status).toBe('missing');
    board.append(append([activity(100, 'board_snapshot', snapshot())], 105));
    board.seek('recording-a', 105);
    expect(board.getSnapshot().status).toBe('ready');
    expect(board.getSnapshot().airports).toEqual([{sessionId: 1, airport: 'EKCH'}]);
    expect(bay(board)).toBe(Bay.NotCleared);
  });

  it('extends the timeline and applies new changes without rebuilding the board', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot()), activity(110, 'bay', {callsign: 'SAS123', bay: Bay.Cleared})], {endTime: 120}));
    board.seek('recording-a', 120);
    const store = board.getSnapshot().store;
    expect(board.seek('recording-a', 130)).toBe(false);
    board.append(append([activity(125, 'bay', {callsign: 'SAS123', bay: Bay.Push})], 130));
    expect(board.seek('recording-a', 130)).toBe(true);
    expect(bay(board)).toBe(Bay.Push);
    expect(board.getSnapshot().store).toBe(store);
  });

  it('applies changes at or before the current time as soon as they arrive', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot())], {endTime: 120}));
    board.seek('recording-a', 120);
    board.append(append([activity(120, 'bay', {callsign: 'SAS123', bay: Bay.Taxi})], 120));
    expect(bay(board)).toBe(Bay.Taxi);
  });

  it('places activity that arrives late at its recorded time, matching a full replay', () => {
    const events = [activity(100, 'board_snapshot', snapshot({strips: [strip({bay: Bay.NotCleared})]})),
      activity(110, 'bay', {callsign: 'SAS123', bay: Bay.Cleared}),
      activity(130, 'bay', {callsign: 'SAS123', bay: Bay.Taxi})];
    const late = activity(120, 'bay', {callsign: 'SAS123', bay: Bay.Push});
    const board = replay();
    board.load(load([events[0], events[1], events[2]], {endTime: 140}));
    board.seek('recording-a', 140);
    expect(bay(board)).toBe(Bay.Taxi);
    // Arrives after the board already passed 120: it is rebuilt, and seeking back shows it.
    board.append(append([late], 140));
    expect(bay(board)).toBe(fullReplay([...events, late], 140, 140));
    board.seek('recording-a', 125);
    expect(bay(board)).toBe(Bay.Push);
    expect(bay(board)).toBe(fullReplay([...events, late], 140, 125));
  });

  it('puts a late snapshot before changes at the same instant and ignores other sessions', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot()), activity(120, 'bay', {callsign: 'SAS123', bay: Bay.Push})], {endTime: 130}));
    board.seek('recording-a', 130);
    board.append(append([activity(120, 'board_snapshot', snapshot({strips: [strip({bay: Bay.Cleared})]}))], 130));
    expect(bay(board)).toBe(Bay.Push);
    board.append({...append([activity(125, 'bay', {callsign: 'SAS123', bay: Bay.Taxi})], 130), sessionId: 'recording-b'});
    expect(bay(board)).toBe(Bay.Push);
  });
  it('keeps snapshots recorded at the same instant in arrival order, matching a full replay', () => {
    const first = activity(120, 'board_snapshot', snapshot({strips: [strip({bay: Bay.Cleared})]}));
    const second = activity(120, 'board_snapshot', snapshot({strips: [strip({bay: Bay.Push})]}));
    const change = activity(120, 'bay', {callsign: 'SAS123', bay: Bay.Taxi});
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot())], {endTime: 130}));
    board.seek('recording-a', 130);
    board.append(append([first], 130));
    board.append(append([second], 130));
    expect(bay(board)).toBe(Bay.Push);
    expect(bay(board)).toBe(fullReplay([activity(100, 'board_snapshot', snapshot()), first, second], 130, 130));
    // A change at the same instant still applies after both.
    board.append(append([change], 130));
    expect(bay(board)).toBe(Bay.Taxi);
    expect(bay(board)).toBe(fullReplay([activity(100, 'board_snapshot', snapshot()), first, second, change], 130, 130));
  });
  it('rebuilds the board once the calendar date first arrives with an append', () => {
    const board = replay();
    board.load(load([activity(100, 'board_snapshot', snapshot())], {endTime: 120}));
    board.seek('recording-a', 120);
    const before = board.getSnapshot();
    expect(before.hasCalendarDate).toBe(false);
    const dated = activity(115, 'bay', {callsign: 'SAS123', bay: Bay.Push});
    dated.data.recordedAt = Date.UTC(2026, 11, 15, 12, 0, 0);
    board.append(append([dated], 120));
    expect(board.getSnapshot().hasCalendarDate).toBe(true);
    // Built again from the snapshot with the date known, not patched.
    expect(board.getSnapshot().store).not.toBe(before.store);
    expect(bay(board)).toBe(Bay.Push);
  });
});
