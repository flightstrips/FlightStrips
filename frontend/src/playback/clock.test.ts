import { describe, expect, it } from 'vitest';
import { installPlaybackClock, PlaybackClock } from './clock';

describe('historical board clock', () => {
  it('freezes absolute dates and interval-based display updates at the parent playhead, including backward seeks', () => {
    const clock = new PlaybackClock();
    const midnight = Date.UTC(2026, 11, 14);
    clock.setOffset(midnight);
    clock.setTime(86395);
    const nativeDate = Date;
    const restore = installPlaybackClock(clock);
    try {
      expect(Date.now()).toBe(midnight + 86395_000);
      expect(new Date().toISOString()).toBe('2026-12-14T23:59:55.000Z');
      expect(new Date('2018-07-05T00:00:00Z').getUTCFullYear()).toBe(2018);
      let updates = 0;
      const id = setInterval(() => updates++, 1000);
      expect(updates).toBe(0);
      clock.setTime(86405);
      clock.publish();
      expect(new Date().toISOString()).toBe('2026-12-15T00:00:05.000Z');
      expect(updates).toBe(1);
      clock.setTime(86390);
      clock.publish();
      expect(new Date().toISOString()).toBe('2026-12-14T23:59:50.000Z');
      clearInterval(id);
      clock.publish();
      expect(updates).toBe(2);
    } finally { restore(); }
    expect(Date).toBe(nativeDate);
  });
});
