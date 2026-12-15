import { describe, expect, it, vi } from 'vitest';
import { attachPlaybackBridge } from './bridge';
import type { BoardReplay } from './replay';

describe('isolated historical board bridge', () => {
  it('accepts only its same-origin parent and validates load and time messages', () => {
    const target = new EventTarget();
    const parent = {postMessage: vi.fn()};
    const host = Object.assign(target, {parent, location: {origin: 'https://playback.flightstrips.dk'}}) as unknown as Window;
    const replay = {load: vi.fn(), seek: vi.fn(), clear: vi.fn()} as unknown as BoardReplay;
    const frames: (() => void)[] = [];
    const off = attachPlaybackBridge(replay, host, callback => { frames.push(callback); return () => frames.splice(frames.indexOf(callback), 1); });
    const frame = () => { for (const callback of frames.splice(0)) callback(); };
    expect(parent.postMessage).toHaveBeenCalledWith({type: 'flightstrips-playback/ready'}, host.location.origin);
    const send = (data: unknown, origin = host.location.origin, source: unknown = parent) => {
      const event = new MessageEvent('message', {data, origin});
      Object.defineProperty(event, 'source', {value: source});
      target.dispatchEvent(event);
    };
    const load = {type: 'flightstrips-playback/load', sessionId: 'private-recording', startTime: 100, endTime: 200, events: []};
    send(load, 'https://another.example');
    send(load, host.location.origin, {});
    send({...load, startTime: NaN});
    send({...load, endTime: 99});
    expect(replay.load).not.toHaveBeenCalled();
    send(load);
    expect(replay.load).toHaveBeenCalledExactlyOnceWith(load);
    // A burst of scrub positions seeks once, to the latest, on the next frame.
    for (const time of [190, 170, 150]) send({type: 'flightstrips-playback/time', sessionId: 'private-recording', time});
    expect(replay.seek).not.toHaveBeenCalled();
    expect(frames).toHaveLength(1);
    frame();
    expect(replay.seek).toHaveBeenCalledExactlyOnceWith('private-recording', 150);
    // Clearing or loading discards a time that has not been applied yet.
    send({type: 'flightstrips-playback/time', sessionId: 'private-recording', time: 160});
    send({type: 'flightstrips-playback/clear'});
    expect(frames).toHaveLength(0);
    expect(replay.seek).toHaveBeenCalledOnce();
    expect(replay.clear).toHaveBeenCalledOnce();
    off();
    send(load);
    expect(replay.load).toHaveBeenCalledOnce();
    expect(replay.clear).toHaveBeenCalledTimes(2);
  });

  it('validates appends of a recording in progress', () => {
    const target = new EventTarget();
    const parent = {postMessage: vi.fn()};
    const host = Object.assign(target, {parent, location: {origin: 'https://playback.flightstrips.dk'}}) as unknown as Window;
    const replay = {load: vi.fn(), seek: vi.fn(), clear: vi.fn(), append: vi.fn()} as unknown as BoardReplay;
    const off = attachPlaybackBridge(replay, host, () => () => {});
    const send = (data: unknown, origin = host.location.origin) => {
      const event = new MessageEvent('message', {data, origin});
      Object.defineProperty(event, 'source', {value: parent});
      target.dispatchEvent(event);
    };
    const update = {type: 'flightstrips-playback/append', sessionId: 'private-recording', endTime: 210, events: []};
    send(update, 'https://another.example');
    send({...update, endTime: Infinity});
    send({...update, events: {}});
    send({...update, sessionId: ''});
    expect(replay.append).not.toHaveBeenCalled();
    send(update);
    expect(replay.append).toHaveBeenCalledExactlyOnceWith(update);
    off();
  });

  it('keeps applying times when the scheduler runs its callback synchronously', () => {
    const target = new EventTarget();
    const parent = {postMessage: vi.fn()};
    const host = Object.assign(target, {parent, location: {origin: 'https://playback.flightstrips.dk'}}) as unknown as Window;
    const replay = {load: vi.fn(), seek: vi.fn(), clear: vi.fn()} as unknown as BoardReplay;
    const cancel = vi.fn();
    const off = attachPlaybackBridge(replay, host, callback => { callback(); return cancel; });
    const send = (data: unknown) => {
      const event = new MessageEvent('message', {data, origin: host.location.origin});
      Object.defineProperty(event, 'source', {value: parent});
      target.dispatchEvent(event);
    };
    for (const time of [190, 170, 150]) send({type: 'flightstrips-playback/time', sessionId: 'private-recording', time});
    expect(vi.mocked(replay.seek).mock.calls.map(([, time]) => time)).toEqual([190, 170, 150]);
    send({type: 'flightstrips-playback/clear'});
    off();
    // The stale cancel functions of flushes that already ran are never called.
    expect(cancel).not.toHaveBeenCalled();
  });

  it('has no external message channel when opened as a standalone page', () => {
    const host = {addEventListener: vi.fn(), postMessage: vi.fn()} as unknown as Window;
    Object.assign(host, {parent: host});
    attachPlaybackBridge({} as BoardReplay, host)();
    expect(host.addEventListener).not.toHaveBeenCalled();
    expect(host.postMessage).not.toHaveBeenCalled();
  });
});
