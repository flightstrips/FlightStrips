// Standard arrival taxi routing at EKCH, offered as the default clearance until the pilot types
// what ATC actually said. It reuses only the strip's K3 stand group (22L via C); it does not follow
// the strip's other default exits (K2, A_04L, the G stands), so the preliminary route can start on a
// different taxiway than the exit shown on the arrival strip.
import { K3_EXIT_STANDS } from '@/components/strip/defaultExitTaxiway';

/** Default arrival clearance for a landing runway and stand, or null when there is none. */
export function defaultArrivalClearance(runway: string | null | undefined, stand: string | null | undefined): string | null {
  const rwy = (runway ?? '').trim().toUpperCase().replace(/^RWY/, '');
  const st = (stand ?? '').trim().toUpperCase();
  if (rwy === '22L') return K3_EXIT_STANDS.has(st) ? 'B.C' : 'B.30';
  if (rwy === '04L') return 'A.30';
  return null;
}
