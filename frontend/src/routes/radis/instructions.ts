import type {FrontendStrip} from "@/api/models";
import {hasTaxiMap} from "./taxiMaps";

export type RADISInstruction = "edit" | "taxi" | "flight-plan";

const ACTIVE_BAYS = ["ACTIVE", "ACTIVE_BOTTOM", "RUNWAY"];

// From the paper stamps: a departure is on the ground until its ATD, and an
// arrival is in the air until its ATA. A circuit is airborne between the two.
export function radisOnGround(strip: FrontendStrip, airport: string) {
  const a = strip.board_state?.annotations;
  return strip.origin === airport ? !a?.atd || !!a?.ata : !!a?.ata;
}

// The taxi map pick as written in the HDG box: a routing such as "K/N" as is, a
// runway end as is, and a holding point such as "F" holding short of the active runway.
export function radisTaxiLabel(point: string, activeRunway: string) {
  if (!point || point.includes("/") || /^\d{2}[LCR]?$/.test(point)) return point;
  return activeRunway ? `${point} HS ${activeRunway}` : `${point} HS`;
}

// What the lateral (SID/HDG) boxes open. In the air they edit the clearance in any
// bay; on the ground an active bay opens the taxi map and a passive bay the flight plan.
export function radisInstruction(strip: FrontendStrip, airport: string): RADISInstruction {
  if (!radisOnGround(strip, airport)) return "edit";
  return ACTIVE_BAYS.includes(strip.bay) && hasTaxiMap(airport) ? "taxi" : "flight-plan";
}

// What the vertical (ALT) box opens. An active bay always edits the cleared altitude,
// on the ground or in the air; a passive bay follows the lateral boxes.
export function radisVerticalInstruction(strip: FrontendStrip, airport: string): Exclude<RADISInstruction, "taxi"> {
  if (ACTIVE_BAYS.includes(strip.bay)) return "edit";
  return radisInstruction(strip, airport) === "edit" ? "edit" : "flight-plan";
}
