export type CtotPhase = "pending" | "window" | "late";

/**
 * Where "now" stands against a CTOT (UTC HHMM), in whole minutes and across
 * midnight: before CTOT-5 it is pending, from CTOT-5 to CTOT+12 the slot is
 * open, and from CTOT+13 it is late.
 */
export function ctotPhase(ctot: string, now: Date): CtotPhase | null {
  const match = /^(\d{2}):?(\d{2})$/.exec(ctot.trim());
  if (!match) return null;
  const slot = Number(match[1]) * 60 + Number(match[2]);
  const current = now.getUTCHours() * 60 + now.getUTCMinutes();
  // Signed minutes from the CTOT, folded into [-720, 720) for midnight.
  const diff = ((current - slot + 720) % 1440 + 1440) % 1440 - 720;
  if (diff < -5) return "pending";
  if (diff <= 12) return "window";
  return "late";
}

/**
 * True from CTOT minus the taxi time onwards (until 12 h on, for midnight):
 * the moment to go off-block to make the CTOT.
 */
export function offBlockDue(ctot: string, taxiMinutes: number | undefined, now: Date): boolean {
  const match = /^(\d{2}):?(\d{2})$/.exec(ctot.trim());
  if (!match || !taxiMinutes || taxiMinutes <= 0) return false;
  const due = Number(match[1]) * 60 + Number(match[2]) - taxiMinutes;
  const current = now.getUTCHours() * 60 + now.getUTCMinutes();
  const since = ((current - due) % 1440 + 1440) % 1440;
  return since < 720;
}

/**
 * The CDM taxi time, unless it was calculated for another runway than the
 * strip's (the runway changed and CDM has not recalculated yet).
 */
export function stripTaxiMinutes(strip: {taxi_minutes?: number; taxi_runway?: string; runway?: string}, deiceMinutes = 0): number | undefined {
  const calculated = strip.taxi_runway?.trim().toUpperCase();
  const runway = strip.runway?.trim().toUpperCase();
  if (calculated && runway && calculated !== runway) return undefined;
  return strip.taxi_minutes ? strip.taxi_minutes + deiceMinutes : undefined;
}
