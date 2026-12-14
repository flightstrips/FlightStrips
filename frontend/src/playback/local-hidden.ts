import { create } from 'zustand';

// Dedicated build alias: no storage access and no per-controller hide/mini
// preferences or default planned-strip hiding in a historical board.
export const useLocalHiddenStrips = create(() => ({
  hidden: [] as string[], shown: [] as string[], defaultHidePlannedViews: 0,
  setHidden: () => {}, unhide: () => {}, registerDefaultHidePlanned: () => () => {},
}));
export function useDefaultHidePlannedDepartures(_enabled = true): void {}
export function useIsLocallyHidden(_callsign: string): false { return false; }
export function useLocallyHiddenArrivals(): never[] { return []; }
