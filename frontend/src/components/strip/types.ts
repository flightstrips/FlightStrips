import { Bay } from "@/api/models";
import type { PdcStatus } from "@/api/models";
import type { NextDisplay } from "@/api/models";

export type StripStatus = "CLR" | "CLROK" | "HALF" | "PUSH" | "ARR" | "CLX-HALF" | "TAXI-DEP" | "TWY-DEP" | "FINAL-ARR" | "CONTROLZONE";

export type HalfStripVariant =
  | "APN-PUSH"    // Pushback bays
  | "APN-ARR"     // Arrival taxi bays
  | "LOCKED-DEP"  // DEP-LOCKED bays (read-only)
  | "LOCKED-ARR"  // ARR-LOCKED bays (read-only)
  | "MESSAGES"    // MESSAGES bay
  | "MEM-AID"     // Memory aid strip
  | "LAND-START"  // Land/start clearance
  | "CROSSING";   // Runway crossing

export interface StripProps {
  halfStripVariant?: HalfStripVariant;
  /** Rendered as a half strip because this controller used LCL MINI. */
  localHidden?: boolean;
  bay?: Bay;
  callsign: string;
  communicationType?: import("@/api/models").CommunicationType;
  delegateCallsignClick?: boolean;
  onStripMoved?: () => void;
  pdcStatus?: PdcStatus;
  destination?: string;
  origin?: string;
  stand?: string;
  unexpectedChangeFields?: string[];
  controllerModifiedFields?: string[];
  eobt?: string;
  tobt?: string;
  tobtSetBy?: string;
  tsat?: string;
  /** Startup was given by a START REQ transfer. */
  startupGiven?: boolean;
  ctot?: string;
  phase?: string;
  deicePlatform?: string;
  deicePlatformAcknowledged?: boolean;
  aircraftType?: string;
  aircraftCategory?: string;
  squawk?: string;
  assignedSquawk?: string;
  sid?: string;
  runway?: string;
  clearedAltitude?: number;
  requestedAltitude?: number;
  taxiway?: string;
  holdingPoint?: string;
  clearances?: boolean;
  frequency?: string;
  heading?: number;
  arrival?: boolean;
  owner?: string;
  nextControllers?: string[];
  previousControllers?: string[];
  /** Sectors of the computed ground route, e.g. ["SQ", "AD", "GW", "TW"]. */
  routeSectors?: string[];
  nextDisplay?: NextDisplay;
  myPosition?: string;
  selectable?: boolean;
  marked?: boolean;
  runwayCleared?: boolean;
  runwayConfirmed?: boolean;
  registration?: string;
  fullWidth?: boolean;
  /** SEQ PLN STARTUP requires a valid TSAT before its SI can transfer. */
  startupSiTransfer?: boolean;
  clearanceFromPlannedBay?: boolean;
  /** Keep CLR DEL's cleared strips blue after ownership passes to SEQ PLN. */
  ignoreOwnershipBackground?: boolean;
  /** Use the CLR DEL gray styling for SEQ PLN TWY DEP strips. */
  grayTwyDepAppearance?: boolean;
  isManual?: boolean;
  validationStatus?: import("@/api/models").ValidationStatus;
  ecfmp_restrictions?: import("@/api/models").EcfmpRestriction[];
  requested_altitude?: number;
  /** Current position altitude in feet, used for the controlzone GROUND/AIRBORNE status. */
  positionAltitude?: number;
}

export const TWY_DEP_STRIP_WIDTH = "95%";

export function getStripBg(pdcStatus?: PdcStatus, isArrival?: boolean, bay?: Bay): string {
  const pdcAllowed = !bay || bay === Bay.NotCleared || bay === Bay.Cleared;
  if (pdcAllowed) {
    if (pdcStatus === "CLEARED")   return "var(--color-pdc-cleared)";
  }
  return isArrival ? "var(--color-strip-arr-bg)" : "var(--color-strip-dep-bg)";
}
