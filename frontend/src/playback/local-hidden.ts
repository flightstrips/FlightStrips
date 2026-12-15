import { create } from 'zustand';
import { useEffect } from 'react';
import { Bay } from '@/api/models';
import { useStrip } from '@/store/store-hooks';

// Dedicated build alias for the historical board. Per-controller hide/mini
// preferences do not exist in a recording, so explicit hide and show are no-ops
// and nothing touches storage. Views that render planned departures as half
// strips by default (for example GEGW and TWTE) still do so, as on the live board.
interface PlaybackHiddenStripsState {
  hidden: string[];
  shown: string[];
  defaultHidePlannedViews: number;
  setHidden: (callsign: string, hide: boolean) => void;
  unhide: (callsigns: string[]) => void;
  registerDefaultHidePlanned: () => () => void;
}

export const useLocalHiddenStrips = create<PlaybackHiddenStripsState>((set) => ({
  hidden: [], shown: [], defaultHidePlannedViews: 0,
  setHidden: () => {}, unhide: () => {},
  registerDefaultHidePlanned: () => {
    set((s) => ({ defaultHidePlannedViews: s.defaultHidePlannedViews + 1 }));
    return () => set((s) => ({ defaultHidePlannedViews: Math.max(0, s.defaultHidePlannedViews - 1) }));
  },
}));

export function useDefaultHidePlannedDepartures(enabled = true): void {
  const register = useLocalHiddenStrips((s) => s.registerDefaultHidePlanned);
  useEffect(() => enabled ? register() : undefined, [enabled, register]);
}

export function useIsLocallyHidden(callsign: string): boolean {
  const bay = useStrip(callsign)?.bay;
  const defaultHide = useLocalHiddenStrips((s) => s.defaultHidePlannedViews > 0);
  return defaultHide && bay === Bay.NotCleared;
}

export function useLocallyHiddenArrivals(): never[] { return []; }
