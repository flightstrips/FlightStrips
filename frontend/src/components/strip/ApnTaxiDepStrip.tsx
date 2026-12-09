import { TextPilotIndicator } from "./TextPilotIndicator";
import { SEMI_BOLD_STROKE } from "./shared";
import { useState } from "react";
import type { StripProps } from "./types";
import {
  useStripCallsignInteraction,
  getFramedStripStyle,
  getCellBorderColor,
  getStripFrameColor,
  SELECTION_COLOR,
  FONT,
  COLOR_UNEXPECTED_YELLOW,
  AircraftTypeLabel,
  getStripOwnership,
  getCellTextColor,
  useStripBg,
  getValidationBlinkStyle,
  getValidationBlockedCursor,
  useNextFrequencyDisplay,
} from "./shared";
import { getStripBg } from "./types";
import { SIBox } from "./SIBox";
import { useStripTransfers, useWebSocketStore } from "@/store/store-hooks";
import { ApronTaxiMapDialog } from "@/components/map-dialogs/ApronTaxiMapDialog";
import { useCTOTColor } from "@/hooks/useCTOTColor";
import { ValidationStatusDialog } from "./ValidationStatusDialog";
import { DepartureAwareFlightPlanDialog } from "./DepartureAwareFlightPlanDialog";
import { DEICE_INDICATION_BG, DEICE_INDICATION_FG, formatStripDeIceIndication } from "@/components/est/deiceIndication";
const TOP_H  = "66.6667%";
const BOT_H  = "33.3333%";
const HALF_H = "50%";

// Flex-grow proportions (flex-basis: 0 so space is shared proportionally)
const F_CALLSIGN = 25;
const F_TYPE     = 25 * (2 / 3);            // ~16.67
const F_STAND    = 25 * (2 / 3);            // ~16.67
const F_HP       = 25 * (2 / 3) * (2 / 3); // ~11.11
const F_RWY      = 25 * (2 / 3);            // ~16.67

export const APN_TAXI_DEP_STRIP_WIDTH = "95%";

/**
 * ApnTaxiDepStrip — APN-TAXI-DEP strip (status="TAXI-DEP").
 *
 * Width: 95% of bay. Cells use flex proportions:
 *   SI 8 | Callsign 25 | Type+Reg 25*(2/3) | Stand 25*(2/3) | HP 25*(2/3)*(2/3) | RWY 25*(2/3)
 *
 * Background: cyan (var(--color-strip-dep-bg)).
 */
export function ApnTaxiDepStrip({
  communicationType,
  callsign,
  bay,
  aircraftType,
  aircraftCategory,
  registration,
  stand,
  holdingPoint,
  runway,
  ctot,
  deicePlatform,
  deicePlatformAcknowledged = false,
  owner,
  nextControllers,
  previousControllers,
  nextDisplay,
  myPosition,
  selectable,
  marked = false,
  unexpectedChangeFields,
  controllerModifiedFields,
  arrival,
  pdcStatus,
}: StripProps) {
  const {
    isSelected,
    isValidationActive,
    handleClick,
    handleContextMenu,
    guardValidationAction,
    validationDialogOpen,
    setValidationDialogOpen,
    validationStatus,
  } = useStripCallsignInteraction({ callsign, selectable, bay, owner, myPosition });
  const stripFrameColor = getStripFrameColor(arrival ?? false);
  const cellBorderColor = getCellBorderColor(marked, stripFrameColor);
  const stripTransfers = useStripTransfers();
  const isTagRequest = !!stripTransfers[callsign]?.isTagRequest;
  const { isUnconcerned } = getStripOwnership(myPosition, owner, nextControllers, previousControllers);
  const { bg, textWhite, callsignStyle } = useStripBg(runway, getStripBg(pdcStatus, arrival, bay), isTagRequest, isUnconcerned, pdcStatus, bay, [owner, ...(nextControllers ?? []), ...(previousControllers ?? [])]);
  const [showTaxiMap, setShowTaxiMap] = useState(false);
  const [fplOpen, setFplOpen] = useState(false);
  const { ctotBg, ctotColor, showCtot } = useCTOTColor(ctot ?? "");
  const acknowledgeUnexpectedChange = useWebSocketStore(s => s.acknowledgeUnexpectedChange);
  const standYellow = unexpectedChangeFields?.includes("stand");
  const runwayYellow = unexpectedChangeFields?.includes("runway");
  const releasePointYellow = unexpectedChangeFields?.includes("release_point");
  const isCoordinationMode = (!!owner && !!myPosition && owner !== myPosition) || !!releasePointYellow;
  const nextFreq = useNextFrequencyDisplay(nextDisplay, nextControllers, myPosition);
  const deiceIndication = formatStripDeIceIndication(deicePlatform, deicePlatformAcknowledged);
  const deiceIndicationActive = !!deiceIndication && !deicePlatformAcknowledged;

  const hpValue = holdingPoint ?? "";
  const hasTwy = hpValue.includes("/");

  return (
    <div
      className="select-none"
      style={{
        height: "4.72dvh",
        width: APN_TAXI_DEP_STRIP_WIDTH,
        ...getFramedStripStyle(marked, stripFrameColor),
      }}
    >
      <div className={`flex ${textWhite ? "text-white" : "text-black"}`} style={{ height: "100%", overflow: "hidden", backgroundColor: bg }}>

        {/* SI / ownership — 8% */}
        <SIBox
          callsign={callsign}
          bay={bay}
          owner={owner}
          nextControllers={nextControllers}
          previousControllers={previousControllers}
          nextDisplay={nextDisplay}
          myPosition={myPosition}
          transferFrom={stripTransfers[callsign]?.from ?? ""}
          transferringTo={stripTransfers[callsign]?.to ?? ""}
          isTagRequest={isTagRequest}
          baseBorderColor={stripFrameColor}
        />

        {/* Callsign — 25%, FONT medium 20, top 2/3 highlighted when selected */}
        <div
          className="flex flex-col overflow-hidden border-r-2 cursor-pointer"
          style={{ flex: `${F_CALLSIGN} 0 0%`, height: "100%", minWidth: 0, borderRightColor: cellBorderColor, cursor: getValidationBlockedCursor(isValidationActive, "pointer", true), ...callsignStyle }}
          onClick={handleClick}
          onContextMenu={handleContextMenu}
        >
          <div className="flex items-center pl-[0.42vw]" style={{ height: TOP_H, backgroundColor: isSelected ? SELECTION_COLOR : undefined, color: isSelected && isTagRequest ? "black" : undefined, ...getValidationBlinkStyle(validationStatus, myPosition, isSelected ? SELECTION_COLOR : undefined, isSelected && isTagRequest ? "black" : callsignStyle.color ?? (textWhite ? "white" : "black"), owner) }}>
            <span className="truncate w-full" style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw" }}>{callsign}</span>
          </div>
          <div className="flex items-center pl-[0.42vw] overflow-hidden" style={{ height: BOT_H }}>
            <span className="truncate w-full" style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "0.57vw" }}>{nextFreq}</span>
          </div>
        </div>

        {/* A/C type / Registration — 25%*(2/3), stacked in top 2/3 */}
        <div
          className="relative flex flex-col items-center justify-center overflow-hidden border-r-2 cursor-pointer hover:brightness-95"
          style={{ flex: `${F_TYPE} 0 0%`, height: "100%", paddingBottom: "1.48dvh", minWidth: 0, borderRightColor: cellBorderColor, cursor: "pointer" }}
          onClick={(e) => { e.stopPropagation(); setFplOpen(true); }}
        >
          <TextPilotIndicator type={communicationType} borderColor={cellBorderColor} />
          <AircraftTypeLabel className="truncate px-[0.21vw] leading-tight w-full text-center" style={{ fontFamily: FONT, fontSize: "0.52vw" }} aircraftType={aircraftType} aircraftCategory={aircraftCategory} />
          <span className="truncate px-[0.21vw] leading-tight w-full text-center" style={{ fontFamily: FONT, fontSize: "0.52vw" }}>
            {registration}
          </span>
        </div>

        {/* Stand — 25%*(2/3), stand name centered in upper area, ctot row anchored to bottom */}
        <div
          className="overflow-hidden border-r-2"
          style={{ flex: `${F_STAND} 0 0%`, height: "100%", minWidth: 0, borderRightColor: cellBorderColor, backgroundColor: standYellow ? COLOR_UNEXPECTED_YELLOW : undefined, cursor: standYellow ? getValidationBlockedCursor(isValidationActive) : undefined, position: "relative" }}
          onClick={standYellow ? (e) => guardValidationAction(e, () => acknowledgeUnexpectedChange(callsign, "stand")) : undefined}
        >
          <div className="flex items-center justify-center" style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: BOT_H, borderBottom: showCtot && !deiceIndication ? `2px solid ${cellBorderColor}` : undefined }}>
            <span style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw", color: standYellow ? "black" : getCellTextColor("stand", controllerModifiedFields) }}>{stand}</span>
          </div>
          <div
            className="flex items-center justify-center overflow-hidden"
            style={{
              position: "absolute",
              bottom: 0,
              left: 0,
              right: 0,
              height: BOT_H,
              backgroundColor: deiceIndication ? (deiceIndicationActive ? DEICE_INDICATION_BG : undefined) : (showCtot ? ctotBg || undefined : undefined),
              color: deiceIndication ? (deiceIndicationActive ? DEICE_INDICATION_FG : "#000000") : (showCtot ? ctotColor : undefined),
            }}
          >
            {deiceIndication
              ? <span className="truncate px-[0.1vw]" style={{ fontFamily: FONT, fontSize: "0.52vw" }}>{deiceIndication}</span>
              : showCtot && <span style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "0.52vw" }}>{ctot}</span>}
          </div>
        </div>

        {/* HP / TWY — 25%*(2/3)*(2/3) */}
        <div
          className="flex flex-col overflow-hidden border-r-2"
          style={{ flex: `${F_HP} 0 0%`, height: "100%", minWidth: 0, borderRightColor: cellBorderColor, cursor: getValidationBlockedCursor(isValidationActive), backgroundColor: releasePointYellow ? COLOR_UNEXPECTED_YELLOW : undefined }}
          onClick={(e) => guardValidationAction(e, () => setShowTaxiMap(true))}
        >
          <div className="flex items-center justify-center" style={{ height: HALF_H }}>
            <span style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "0.754vw", opacity: hasTwy ? 1 : 0.15, color: releasePointYellow ? "black" : getCellTextColor("release_point", controllerModifiedFields) }}>
              {hasTwy ? hpValue : "TWY"}
            </span>
          </div>
          <div className="flex items-center justify-center" style={{ height: HALF_H }}>
            <span style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "0.754vw", opacity: hasTwy || !hpValue ? 0.15 : 1, color: releasePointYellow ? "black" : getCellTextColor("release_point", controllerModifiedFields) }}>
              {hasTwy ? "HP" : hpValue || "HP"}
            </span>
          </div>
        </div>

        {/* Runway — 25%*(2/3) */}
        <div
          className="flex flex-col overflow-hidden border-r-2"
          style={{ flex: `${F_RWY} 0 0%`, height: "100%", minWidth: 0, borderRight: 0, backgroundColor: runwayYellow ? COLOR_UNEXPECTED_YELLOW : undefined, cursor: runwayYellow ? getValidationBlockedCursor(isValidationActive) : undefined }}
          onClick={runwayYellow ? (e) => guardValidationAction(e, () => acknowledgeUnexpectedChange(callsign, "runway")) : undefined}
        >
          <div className="flex" style={{ height: HALF_H }}>
            <div className="flex items-center justify-center" style={{ flex: "2 0 0%", height: "100%" }}>
              <span style={{ fontFamily: FONT, fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw", color: runwayYellow ? "black" : getCellTextColor("runway", controllerModifiedFields) }}>{runway}</span>
            </div>
            <div style={{ flexShrink: 0, width: "2.36dvh", height: "100%", borderLeft: `1px solid ${cellBorderColor}`, borderBottom: `1px solid ${cellBorderColor}` }} />
          </div>
          <div style={{ height: HALF_H }} />
        </div>

      </div>

      <ApronTaxiMapDialog
        open={showTaxiMap}
        onOpenChange={setShowTaxiMap}
        callsign={callsign}
        coordinationMode={isCoordinationMode}
      />
      <DepartureAwareFlightPlanDialog callsign={callsign} open={fplOpen} onOpenChange={setFplOpen} />
      {validationStatus && (
        <ValidationStatusDialog callsign={callsign} status={validationStatus} open={validationDialogOpen} onOpenChange={setValidationDialogOpen} />
      )}
    </div>
  );
}
