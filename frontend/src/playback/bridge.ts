import { BoardReplay, record, type PlaybackLoad } from './replay';

/** Accept only the same-origin parent that owns this iframe. */
export function attachPlaybackBridge(replay: BoardReplay, host: Window = window): () => void {
  if (host.parent === host) return () => {};
  const receive = (message: MessageEvent<unknown>) => {
    if (message.origin !== host.location.origin || message.source !== host.parent || !record(message.data)) return;
    const data = message.data;
    switch (data.type) {
      case 'flightstrips-playback/load':
        if (typeof data.sessionId !== 'string' || !data.sessionId || !Array.isArray(data.events)
          || typeof data.startTime !== 'number' || !Number.isFinite(data.startTime)
          || typeof data.endTime !== 'number' || !Number.isFinite(data.endTime) || data.endTime < data.startTime) return;
        replay.load(data as unknown as PlaybackLoad);
        break;
      case 'flightstrips-playback/time':
        if (typeof data.sessionId === 'string' && typeof data.time === 'number') replay.seek(data.sessionId, data.time);
        break;
      case 'flightstrips-playback/clear':
        replay.clear();
        break;
    }
  };
  host.addEventListener('message', receive);
  host.parent.postMessage({type: 'flightstrips-playback/ready'}, host.location.origin);
  return () => {
    host.removeEventListener('message', receive);
    replay.clear();
  };
}
