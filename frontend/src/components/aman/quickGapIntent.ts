import type {AMANCommandIntent, AMANFlight} from "@/api/aman";

export type GapPlacement = "before" | "after";

export function quickGapIntent(flight: AMANFlight, runwayGroupID: string, placement: GapPlacement, minutes: number): AMANCommandIntent | null {
  const anchor = Date.parse(flight.slot?.time ?? "");
  if (!Number.isFinite(anchor) || !Number.isInteger(minutes) || minutes < 1 || !runwayGroupID) return null;
  const duration = minutes * 60_000;
  // GAPs reserve [start, end). Keep the selected aircraft outside an "after"
  // GAP using the next representable wire timestamp, while retaining its duration.
  const start = placement === "before" ? anchor - duration : anchor + 1;
  const end = start + duration;
  if (!Number.isFinite(new Date(start).valueOf()) || !Number.isFinite(new Date(end).valueOf())) return null;
  return {
    type: "aman.create_gap",
    runway_group_id: runwayGroupID,
    start: new Date(start).toISOString(),
    end: new Date(end).toISOString(),
    label: `${minutes} min ${placement} ${flight.callsign}`,
  };
}
