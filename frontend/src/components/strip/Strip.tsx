import type { AnyStrip, PdcStatus } from "@/api/models";
import { Bay, isFlight } from "@/api/models";
import { ApnArrStrip } from "./ApnArrStrip";
import { ApnPushStrip } from "./ApnPushStrip";
import { ApnTaxiDepStrip } from "./ApnTaxiDepStrip";
import { ClxClearedStrip } from "./ClxClearedStrip";
import { DelStrip } from "./DelStrip";
import { FinalArrStrip } from "./FinalArrStrip";
import { HalfStrip } from "./HalfStrip";
import { LocalMiniStrip } from "./LocalMiniStrip";
import { TwyDepStrip } from "./TwyDepStrip";
import { ClxHalfStrip } from "./ClxHalfStrip";
import { TacticalMemaidStrip } from "./TacticalMemaidStrip";
import { TacticalCrossingStrip } from "./TacticalCrossingStrip";
import { TacticalRwyStrip } from "./TacticalRwyStrip";
import { TacticalDeiceLaneStrip } from "./TacticalDeiceLaneStrip";
import { isDeiceHeaderTacticalStrip } from "@/lib/deiceLane";
import { ControlzoneStrip } from "./ControlzoneStrip";
import type { HalfStripVariant, StripProps, StripStatus } from "./types";
import { normalizeCdmTime } from "@/lib/cdmTime";
import { useAirport, useWebSocketStore } from "@/store/store-hooks";
import { useIsLocallyHidden } from "@/store/localHiddenStrips";

export type { StripStatus };
export type { StripProps };
export type { HalfStripVariant };

interface StripRenderProps {
  strip: AnyStrip;
  status?: StripStatus;
  halfStripVariant?: HalfStripVariant;
  myPosition?: string;
  selectable?: boolean;
  delegateCallsignClick?: boolean;
  onStripMoved?: () => void;
  width?: number | string;
  fullWidth?: boolean;
  startupSiTransfer?: boolean;
  clearanceFromPlannedBay?: boolean;
  ignoreOwnershipBackground?: boolean;
  grayTwyDepAppearance?: boolean;
  /** Render the strip even if this controller used LCL HIDE / LCL MINI on it (e.g. in list popups). */
  ignoreLocalHidden?: boolean;
}

// Maps each strip status to the internal width used by the corresponding flight strip component.
// Used so tactical strips (memaid, crossing, etc.) match the width of flight strips in the same bay.
const STATUS_DEFAULT_WIDTH: Partial<Record<StripStatus, string>> = {
  "ARR":      "95%",   // ApnArrStrip
  "FINAL-ARR":"95%",   // FinalArrStrip
  "PUSH":     "95%",   // ApnPushStrip (non-fullWidth)
  "TWY-DEP":  "95%",   // TwyDepStrip
  "TAXI-DEP": "95%",   // ApnTaxiDepStrip
  "CLR":      "95%",   // DelStrip (non-fullWidth)
  "CLX-HALF": "95%",   // ClxHalfStrip (non-fullWidth)
  "CLROK":    "95%",// ClxClearedStrip (non-fullWidth)
};

export function Strip({ strip, status, halfStripVariant, myPosition, selectable, delegateCallsignClick, onStripMoved, width, fullWidth, startupSiTransfer, clearanceFromPlannedBay, ignoreOwnershipBackground, grayTwyDepAppearance, ignoreLocalHidden = false }: StripRenderProps) {
  const airport = useAirport();
  const locallyHidden = useIsLocallyHidden(isFlight(strip) ? strip.callsign : "");
  const localHidden = locallyHidden && !ignoreLocalHidden;
  const localMarked = useWebSocketStore((state) => isFlight(strip) ? state.localMarked[strip.callsign] : undefined);

  if (!isFlight(strip)) {
    const effectiveWidth = width ?? (status ? STATUS_DEFAULT_WIDTH[status] : undefined);
    if (isDeiceHeaderTacticalStrip(strip)) {
      return <TacticalDeiceLaneStrip strip={strip} width={width ?? "100%"} />;
    }
    switch (strip.type) {
      case "MEMAID":
        return <TacticalMemaidStrip strip={strip} width={effectiveWidth} />;
      case "CROSSING":
        return <TacticalCrossingStrip strip={strip} width={effectiveWidth} />;
      case "START":
      case "LAND":
        return <TacticalRwyStrip strip={strip} width={effectiveWidth} />;
      default:
        return null;
    }
  }

  if (status === "CONTROLZONE" && !localHidden) {
    return <ControlzoneStrip strip={strip} selectable={selectable} />;
  }

  const props: StripProps = {
    callsign: strip.callsign,
    communicationType: strip.communication_type,
    bay: strip.bay as Bay,
    pdcStatus: strip.pdc_state ?? ("NONE" as PdcStatus),
    destination: strip.destination,
    origin: strip.origin,
    stand: strip.stand,
    eobt: normalizeCdmTime(strip.eobt),
    tobt: normalizeCdmTime(strip.tobt),
    tobtSetBy: strip.tobt_set_by,
    tsat: normalizeCdmTime(strip.tsat),
    startupGiven: strip.startup_given,
    ctot: normalizeCdmTime(strip.ctot),
    phase: strip.phase,
    deicePlatform: strip.deice_platform,
    deicePlatformAcknowledged: strip.deice_platform_acknowledged,
    aircraftType: strip.aircraft_type,
    aircraftCategory: strip.aircraft_category,
    squawk: strip.squawk,
    assignedSquawk: strip.assigned_squawk,
    sid: strip.sid,
    runway: strip.runway,
    clearedAltitude: strip.cleared_altitude,
    requestedAltitude: strip.requested_altitude,
    heading: strip.heading,
    holdingPoint: strip.release_point,
    taxiway: strip.release_point,
    owner: strip.owner,
    nextControllers: strip.next_controllers,
    previousControllers: strip.previous_controllers,
    routeSectors: strip.route_sectors,
    nextDisplay: strip.next_display,
    halfStripVariant,
    myPosition,
    selectable: strip.bay === Bay.NotCleared ? false : selectable,
    delegateCallsignClick,
    onStripMoved,
    marked: localMarked ?? strip.marked,
    runwayCleared: strip.runway_cleared,
    runwayConfirmed: strip.runway_confirmed,
    registration: strip.registration,
    fullWidth,
    startupSiTransfer,
    clearanceFromPlannedBay,
    ignoreOwnershipBackground,
    grayTwyDepAppearance,
    unexpectedChangeFields: strip.unexpected_change_fields,
    controllerModifiedFields: strip.controller_modified_fields,
    isManual: strip.is_manual,
    validationStatus: strip.validation_status,
    ecfmp_restrictions: strip.ecfmp_restrictions,
    requested_altitude: strip.requested_altitude,
    positionAltitude: strip.position_altitude,
    arrival: strip.destination === airport && strip.origin !== airport,
  };

  if (localHidden && props.arrival) {
    return null;
  }

  // HALF and CLX-HALF are already compact, so LCL MINI leaves them as they are.
  if (localHidden && status !== "HALF" && status !== "CLX-HALF") {
    return <LocalMiniStrip {...props} status={status} />;
  }

  switch (status) {
    case "CLR":
      return <DelStrip {...props} />;
    case "CLROK":
      return <ClxClearedStrip {...props} />;
    case "HALF":
      return <HalfStrip {...props} clearanceFromPlannedBay={clearanceFromPlannedBay} />;
    case "PUSH":
      return <ApnPushStrip {...props} />;
    case "ARR":
      return <ApnArrStrip {...props} />;
    case "FINAL-ARR":
      return <FinalArrStrip {...props} />;
    case "CLX-HALF":
      return <ClxHalfStrip {...props} />;
    case "TAXI-DEP":
      return <ApnTaxiDepStrip {...props} />;
    case "TWY-DEP":
      return <TwyDepStrip {...props} />;
    default:
      return null;
  }
}
