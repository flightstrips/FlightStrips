import { BoardReplay, record, type PlaybackAppend, type PlaybackLoad } from './replay';

type Schedule = (callback: () => void) => () => void;
function nextFrame(host: Window): Schedule {
  return callback => {
    if (typeof host.requestAnimationFrame === 'function') {
      const frame = host.requestAnimationFrame(() => callback());
      return () => host.cancelAnimationFrame(frame);
    }
    const timer = setTimeout(callback, 16);
    return () => clearTimeout(timer);
  };
}

/** Accept only the same-origin parent that owns this iframe. Time messages are
 * coalesced to the latest one per frame, so scrubbing never queues rebuilds. */
export function attachPlaybackBridge(replay: BoardReplay, host: Window = window, schedule: Schedule = nextFrame(host)): () => void {
  if (host.parent === host) return () => {};
  let pending: {sessionId: string; time: number} | null = null;
  // A scheduler may run the callback before returning its cancel function, so
  // the flag, not the cancel function, says whether a flush is outstanding.
  let scheduled = false;
  let cancel: (() => void) | null = null;
  const drop = () => {
    if (scheduled) cancel?.();
    scheduled = false;
    cancel = null;
    pending = null;
  };
  const flush = () => {
    scheduled = false;
    cancel = null;
    const latest = pending;
    pending = null;
    if (latest) replay.seek(latest.sessionId, latest.time);
  };
  const receive = (message: MessageEvent<unknown>) => {
    if (message.origin !== host.location.origin || message.source !== host.parent || !record(message.data)) return;
    const data = message.data;
    switch (data.type) {
      case 'flightstrips-playback/load':
        if (typeof data.sessionId !== 'string' || !data.sessionId || !Array.isArray(data.events)
          || typeof data.startTime !== 'number' || !Number.isFinite(data.startTime)
          || typeof data.endTime !== 'number' || !Number.isFinite(data.endTime) || data.endTime < data.startTime) return;
        drop();
        replay.load(data as unknown as PlaybackLoad);
        break;
      case 'flightstrips-playback/append':
        if (typeof data.sessionId !== 'string' || !data.sessionId || !Array.isArray(data.events)
          || typeof data.endTime !== 'number' || !Number.isFinite(data.endTime)) return;
        replay.append(data as unknown as PlaybackAppend);
        break;
      case 'flightstrips-playback/time':
        if (typeof data.sessionId === 'string' && typeof data.time === 'number') {
          pending = {sessionId: data.sessionId, time: data.time};
          if (!scheduled) {
            scheduled = true;
            const cancelFlush = schedule(flush);
            if (scheduled) cancel = cancelFlush;
          }
        }
        break;
      case 'flightstrips-playback/clear':
        drop();
        replay.clear();
        break;
    }
  };
  host.addEventListener('message', receive);
  host.parent.postMessage({type: 'flightstrips-playback/ready'}, host.location.origin);
  return () => {
    drop();
    host.removeEventListener('message', receive);
    replay.clear();
  };
}
