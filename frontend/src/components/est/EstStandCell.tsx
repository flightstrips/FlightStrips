import type { CSSProperties } from "react";

import { Bay, type FrontendStrip } from "@/api/models";
import { SELECTION_COLOR } from "@/components/strip/shared";
import { cn, getSimpleAircraftType } from "@/lib/utils";
import { isPdcValidationActive } from "@/lib/validation-status";
import { CDM_GREEN, CDM_RED, CTOT_BLUE, computeCDMColors, computeCTOTColors, isTsatWithinStartRequestWindow } from "@/lib/cdmColors";

import {
  EST_CELL_HEIGHT,
  EST_CELL_WIDTH,
  formatTimeLabel,
  type EstCanvasStand,
} from "@/components/est/metadata";

const STAND_ROW_TOP = 0;
const STAND_ROW_HEIGHT = 27.5;
const CALLSIGN_ROW_TOP = 27.5;
const CALLSIGN_ROW_HEIGHT = 21;
const DETAILS_ROW_TOP = 50.5;
const DETAILS_ROW_HEIGHT = 20;
const READY_ROW_TOP = 72;
const TOBT_ROW_TOP = 88;
const TSAT_ROW_TOP = 105;
const CTOT_ROW_TOP = 121;
const ROW_HEIGHT = 15;
const LABEL_FONT_SIZE = 18;
const DETAILS_FONT_SIZE = 14;
const CONTENT_FONT_SIZE = 12;
const TIME_FONT_SIZE = 13.5;
const CALLSIGN_FONT_SIZE = 17;
const CONTENT_FONT = "var(--font-bay)";

const NON_DEPARTURE_STAND_BAYS = new Set<string>([
  Bay.Push,
  Bay.Stand,
  Bay.Final,
  Bay.RwyArr,
  Bay.TwyArr,
  Bay.ArrHidden,
]);

interface EstStandCellProps {
  stand: { label: string; column?: number; row?: number } | EstCanvasStand;
  strip?: FrontendStrip;
  plannedArrival?: string;
  selected: boolean;
  blocked: boolean;
  blockReason?: string;
  actionActive: boolean;
  blinking: boolean;
  startReqActive: boolean;
  departureTransferActive?: boolean;
  departureTransferred?: boolean;
  ctotImproved: boolean;
  nowMs: number;
  containerStyle?: CSSProperties;
  onClick: (stand: string, strip: FrontendStrip | undefined, element: HTMLButtonElement) => void;
}

export default function EstStandCell({
  stand,
  strip,
  plannedArrival,
  blocked,
  blockReason: _blockReason,
  actionActive,
  blinking,
  startReqActive,
  departureTransferActive = false,
  departureTransferred = false,
  ctotImproved,
  nowMs,
  containerStyle,
  onClick,
}: EstStandCellProps) {
  // A live strip is stronger evidence than a possibly stale manual occupancy
  // marker. The backend reconciles that marker, but the board must remain
  // usable while websocket updates are in flight or after a missed update.
  const effectivelyBlocked = blocked && !strip;
  const defaultBlocked = blocked && !strip;
  const gridStyle =
    "column" in stand && "row" in stand && stand.column !== undefined && stand.row !== undefined
      ? { gridColumn: stand.column, gridRow: stand.row }
      : undefined;

  // Departures parked by default can sit in bays other than NOT_CLEARED (e.g. DEP_HIDDEN/UNKNOWN);
  // anything on a stand that isn't arriving or already moving counts as a departure.
  const isDeparture = !!strip && !NON_DEPARTURE_STAND_BAYS.has(strip.bay);
  const isClearedDeparture = isDeparture && strip.bay === Bay.Cleared;
  const hideDepartureCdm = departureTransferActive || departureTransferred;
  const isReady = isDeparture && !!strip?.start_req && !hideDepartureCdm;
  const startupGiven = !!strip?.startup_given;
  const isPushing = strip?.bay === Bay.Push;
  const isArrival = strip?.bay === Bay.Stand;
  const hasPdcValidation = isPdcValidationActive(strip?.validation_status);

  let backgroundClass = "bg-[#D9D9D9]";
  let textClass = "text-[#333333]";

  if (departureTransferActive) {
    backgroundClass = "bg-[#131376]";
    textClass = "text-white";
  } else if (effectivelyBlocked) {
    backgroundClass = "bg-[#959595]";
    textClass = "text-black";
  } else if (isPushing) {
    backgroundClass = "bg-[#DD6A12]";
    textClass = "text-white";
  } else if (startReqActive || actionActive) {
    backgroundClass = "bg-[#131376]";
    textClass = "text-white";
  } else if (isClearedDeparture) {
    backgroundClass = "bg-[#73BCF8]";
    textClass = "text-black";
  } else if (isArrival) {
    backgroundClass = "bg-[#FFF28E]";
    textClass = "text-black";
  } else if (isDeparture) {
    backgroundClass = "bg-[#959595]";
    textClass = "text-black";
  }

  const { tobtBg: tobtBarColor, tsatBg: tsatBarColor } = strip && isDeparture
    ? computeCDMColors(strip.tsat, strip.tobt, nowMs, strip.bay as Bay, strip.phase, startupGiven)
    : { tobtBg: "", tsatBg: "" };
  const ctotColors = strip ? computeCTOTColors(strip.ctot, nowMs) : null;

  const showTobt = isDeparture && !hideDepartureCdm && !!strip && strip.tobt !== "";
  const showTsat = isDeparture && !hideDepartureCdm && !!strip && strip.tsat !== "";
  const showCtot = isClearedDeparture && !!strip?.ctot.trim() && (ctotImproved || !!ctotColors?.showCtot);
  const showReady = isReady;
  const showReleasePoint = isPushing && !!strip?.release_point.trim();
  const ctotBarColor = ctotImproved ? CTOT_BLUE : ctotColors?.ctotBg;
  const ctotTextColor = ctotImproved ? "#FFFFFF" : ctotColors?.ctotColor;

  const ctotLabel =
    showCtot && strip?.ctot
      ? ctotImproved
        ? `NEW: ${formatTimeLabel(strip.ctot).replace(":", "")}`
        : `CTOT: ${formatTimeLabel(strip.ctot).replace(":", "")}`
      : "";

  const showMark = isClearedDeparture && !departureTransferActive && !!strip?.marked;
  const showCtotText = ctotLabel !== "";
  const boxShadows: string[] = ["inset 2px 2px 2px rgba(0, 0, 0, 0.25)"];
  if (showReady) {
    // START REQ+TRF gives startup and freezes the TSAT, so the window no longer applies.
    const tsatWithinWindow = startupGiven || isTsatWithinStartRequestWindow(strip?.tsat ?? "", nowMs);
    boxShadows.push(`inset 0 0 0 2px ${tsatWithinWindow ? CDM_GREEN : CDM_RED}`);
  }
  if (showMark) {
    boxShadows.push(`0 0 0 4px ${SELECTION_COLOR}`);
  }
  const buttonStyle: CSSProperties = {
    width: "width" in stand && stand.width ? stand.width : EST_CELL_WIDTH,
    height: EST_CELL_HEIGHT,
    boxShadow: boxShadows.length > 0 ? boxShadows.join(", ") : undefined,
  };

  return (
    <div style={containerStyle ?? gridStyle} className="relative">
          <button
            type="button"
            onClick={(event) => onClick(stand.label, strip, event.currentTarget)}
            className={cn(
              "relative overflow-hidden rounded-xl focus-visible:outline focus-visible:outline-2 focus-visible:outline-white",
              backgroundClass,
              textClass,
              hasPdcValidation ? "est-pdc-validation-blink" : blinking && "animate-pulse",
            )}
            style={buttonStyle}
          >
            {/* Indicator bars (rendered behind text via DOM order) */}
            {showTobt && tobtBarColor && (
              <div
                className="absolute left-0 right-0"
                data-testid="est-tobt-background"
                style={{ top: TOBT_ROW_TOP, height: ROW_HEIGHT, backgroundColor: tobtBarColor }}
              />
            )}
            {showTsat && tsatBarColor && (
              <div
                className="absolute left-0 right-0"
                data-testid="est-tsat-background"
                style={{ top: TSAT_ROW_TOP, height: ROW_HEIGHT, backgroundColor: tsatBarColor }}
              />
            )}
            {showCtot && (
              <div
                className="absolute left-0 right-0"
                data-testid="est-ctot-background"
                style={{ top: CTOT_ROW_TOP, height: ROW_HEIGHT, backgroundColor: ctotBarColor }}
              />
            )}
            {showReady && (
              <div
                className="absolute left-0 right-0"
                data-testid="est-ready-background"
                style={{ top: READY_ROW_TOP, height: ROW_HEIGHT, backgroundColor: CDM_GREEN }}
              />
            )}
            {/* Stand label */}
            <div
              className={cn(
                "absolute left-0 right-0 flex items-center justify-center text-center",
                defaultBlocked ? "font-normal text-[#333333]" : "font-bold",
              )}
              style={{
                top: STAND_ROW_TOP,
                height: STAND_ROW_HEIGHT,
                fontFamily: "Roboto, sans-serif",
                fontSize: LABEL_FONT_SIZE,
              }}
            >
              {"displayLabel" in stand && stand.displayLabel ? stand.displayLabel : stand.label}
            </div>

            {/* Callsign */}
            {(strip || plannedArrival) && (
               <div
                 className="absolute left-0 right-0 flex items-center justify-center overflow-hidden px-0.5 text-center"
                 style={{
                  top: CALLSIGN_ROW_TOP,
                  height: CALLSIGN_ROW_HEIGHT,
                  fontFamily: CONTENT_FONT,
                  fontSize: CALLSIGN_FONT_SIZE,
                  backgroundColor: showMark ? SELECTION_COLOR : undefined,
                  color: showMark ? "#000000" : undefined,
                }}
              >
                <span className="block truncate">{strip?.callsign ?? plannedArrival}</span>
              </div>
            )}

            {showReleasePoint && (
              <div
                className="absolute left-0 right-0 flex items-center justify-center"
                style={{ top: READY_ROW_TOP, height: ROW_HEIGHT, fontFamily: CONTENT_FONT, fontSize: DETAILS_FONT_SIZE }}
              >
                {strip!.release_point}
              </div>
            )}

            {strip && (
              <div
                className="absolute left-0 right-0 flex items-center justify-between overflow-hidden px-1"
                style={{
                  top: DETAILS_ROW_TOP,
                  height: DETAILS_ROW_HEIGHT,
                  fontFamily: CONTENT_FONT,
                  fontSize: DETAILS_FONT_SIZE,
                }}
              >
                <span className="truncate text-left">{getSimpleAircraftType(strip.aircraft_type)}</span>
                {!isArrival && <span className="truncate text-right">{strip.runway}</span>}
              </div>
            )}

            {showReady && (
              <div
                className="absolute left-0 right-0 flex items-center justify-center"
                style={{ top: READY_ROW_TOP, height: ROW_HEIGHT, fontFamily: CONTENT_FONT, fontSize: CONTENT_FONT_SIZE, color: "#000000" }}
              >
                READY
              </div>
            )}

            {/* TOBT row */}
             {showTobt && (
                <div
                  className="absolute left-0 right-0 flex items-center justify-center gap-1"
                  style={{ top: TOBT_ROW_TOP, height: ROW_HEIGHT, fontFamily: CONTENT_FONT, fontSize: TIME_FONT_SIZE, color: tobtBarColor === CDM_GREEN ? "#000000" : undefined }}
                >
                  <span>TOBT:</span>
                  <span>
                    {formatTimeLabel(strip!.tobt).replace(":", "")}
                  </span>
                </div>
             )}

            {/* TSAT row */}
            {showTsat && (
               <div
                 className="absolute left-0 right-0 flex items-center justify-center"
                 style={{ top: TSAT_ROW_TOP, height: ROW_HEIGHT, fontFamily: CONTENT_FONT, fontSize: TIME_FONT_SIZE, color: tsatBarColor === CDM_GREEN ? "#000000" : undefined }}
               >
                 {`TSAT: ${formatTimeLabel(strip!.tsat).replace(":", "")}`}
               </div>
            )}

            {/* CTOT text */}
            {showCtotText && (
              <div
                className="absolute left-0 right-0 flex items-center justify-center"
                style={{ top: CTOT_ROW_TOP, height: ROW_HEIGHT, fontFamily: CONTENT_FONT, fontSize: TIME_FONT_SIZE, color: ctotTextColor }}
              >
                {ctotLabel}
              </div>
            )}
          </button>
    </div>
  );
}
