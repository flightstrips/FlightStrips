/** Time in the recording's unwrapped UTC log clock, never the computer clock. */
export class PlaybackClock {
  private time = 0;
  private epochOffset: number | null = null;
  private listeners = new Set<() => void>();

  get now(): number { return this.time * 1000 + (this.epochOffset ?? 0); }
  get hasCalendarDate(): boolean { return this.epochOffset !== null; }
  get offset(): number | null { return this.epochOffset; }
  setOffset(offset: number | null): void { this.epochOffset = offset; }
  setTime(time: number): void { this.time = time; }
  publish(): void { for (const listener of this.listeners) listener(); }
  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };
  clear(): void { this.time = 0; this.epochOffset = null; this.publish(); }
}

export const playbackClock = new PlaybackClock();

/**
 * Installed only in the dedicated iframe, before loading the actual board.
 * Existing Date-based CDM colors, ordering, clocks and tactical timers then use
 * recorded time. Their display-polling intervals run once per parent clock
 * update, including seeks, and never tick while playback is paused. Native
 * animation/performance clocks and one-shot React scheduling are untouched.
 */
export function installPlaybackClock(clock: PlaybackClock): () => void {
  const NativeDate = globalThis.Date;
  const nativeSetInterval = globalThis.setInterval;
  const nativeClearInterval = globalThis.clearInterval;
  const intervals = new Map<number, () => void>();
  let nextInterval = -1;

  globalThis.Date = new Proxy(NativeDate, {
    construct: (target, args, newTarget) => Reflect.construct(target, args.length ? args : [clock.now], newTarget),
    apply: () => new NativeDate(clock.now).toString(),
    get: (target, key, receiver) => key === 'now' ? () => clock.now : Reflect.get(target, key, receiver),
  });
  globalThis.setInterval = ((handler: TimerHandler, _delay?: number, ...args: unknown[]) => {
    const id = nextInterval--;
    // String handlers are deliberately unsupported; playback executes no code
    // supplied by a recording.
    if (typeof handler === 'function') intervals.set(id, () => handler(...args));
    return id;
  }) as typeof globalThis.setInterval;
  globalThis.clearInterval = ((id: number) => {
    if (!intervals.delete(Number(id))) nativeClearInterval(id);
  }) as typeof globalThis.clearInterval;
  const unsubscribe = clock.subscribe(() => {
    for (const [id, callback] of [...intervals]) if (intervals.has(id)) callback();
  });
  return () => {
    unsubscribe();
    intervals.clear();
    globalThis.Date = NativeDate;
    globalThis.setInterval = nativeSetInterval;
    globalThis.clearInterval = nativeClearInterval;
  };
}
