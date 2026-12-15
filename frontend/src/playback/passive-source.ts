import type { EventType } from '@/api/models';
import type { WebSocketClient } from '@/api/websocket';

/** Handler registration only. No WebSocketClient, connection, token or retry. */
export class PassiveEventSource {
  private handlers = new Map<EventType, Set<(data: never) => void>>();
  on: WebSocketClient['on'] = (type, handler) => {
    const handlers = this.handlers.get(type) ?? new Set();
    handlers.add(handler);
    this.handlers.set(type, handlers);
    return () => { handlers.delete(handler); };
  };
  emit(type: EventType, data: unknown): void {
    for (const handler of this.handlers.get(type) ?? []) handler(data as never);
  }
  send = (): false => false;
  setReadOnly = (): void => {};
  isConnected = (): false => false;
  hasBoardSelection = (): true => true;
  onInvalidated = (): (() => void) => () => {};
  clear(): void { this.handlers.clear(); }
}
