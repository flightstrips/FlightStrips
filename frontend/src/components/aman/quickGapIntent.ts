import type {AMANCommandIntent, AMANFlight} from "@/api/aman";

export type GapPlacement = "before" | "after";
export type GapIntent = Extract<AMANCommandIntent, {type: "aman.create_gap"}>;

export function quickGapIntent(flight: AMANFlight, runwayGroupID: string, placement: GapPlacement | "slot", minutes: number): GapIntent | null {
  const anchor = Date.parse(flight.slot?.time ?? "");
  if (!Number.isFinite(anchor) || !runwayGroupID) return null;
  if (placement === "slot") {
    return {
      type: "aman.create_gap",
      runway_group_id: runwayGroupID,
      start: new Date(anchor).toISOString(),
      slot_count: 1,
      label: `1 slot at ${flight.callsign}`,
    };
  }
  if (!Number.isInteger(minutes) || minutes < 1) return null;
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
