import { useMemo, type CSSProperties, type MouseEvent as ReactMouseEvent, type ReactNode } from "react";
import { TextPilotIndicator } from "./TextPilotIndicator";
import { ValidationStatusDialog } from "./ValidationStatusDialog";
import { getStripBg } from "./types";
import type { StripProps, StripStatus } from "./types";
import {
  AircraftTypeLabel,
  COLOR_MANUAL_BLUE,
  COLOR_UNEXPECTED_YELLOW,
  FONT,
  SELECTION_COLOR,
  SEMI_BOLD_STROKE,
  getCellBorderColor,
  getCellTextColor,
  getFlatStripBorderStyle,
  getFramedStripStyle,
  getSIBoxBorderStyle,
  getStripFrameColor,
  getStripOwnership,
  getValidationBlinkStyle,
  usePdcClearedCallsignBlink,
  useStripBg,
  useStripCallsignInteraction,
} from "./shared";
import { CLX_CLEARED_STRIP_WIDTH } from "./ClxClearedStrip";
import { APN_TAXI_DEP_STRIP_WIDTH } from "./ApnTaxiDepStrip";
import { TWY_DEP_STRIP_WIDTH } from "./types";
import { HALF_STRIP_VARIANT_BG, LIGHT_GRAY_STRIP_FRAME } from "./halfStripFrame";
import { TAXI_MAP_POINTS } from "@/config/ekch";
import { formatAltitude } from "@/lib/utils";
import { useAirport, useControllers, useMarkArmed, useMetar, useStripTransfers, useTransitionAltitude, useWebSocketStore } from "@/store/store-hooks";
import { useCDMColors } from "@/hooks/useCDMColors";
import { decodeMetar } from "@/lib/metarDecode";
import { getControlzoneStatus } from "@/lib/controlzoneStatus";
import { Bay } from "@/api/models";

/** Half the height of a full strip (4.72dvh), the same as a HalfStrip. */
const MINI_H = "2.36dvh";
const CALLSIGN_FONT = "0.83vw";
const CELL_FONT = "0.63vw";
/**
 * The bay font draws its capitals below the middle of its line box, so centred text
 * looks low. Lift it so the glyphs sit in the middle of the cell (measured at 1080p).
 */
const INK_CENTER: CSSProperties = { lineHeight: 1, transform: "translateY(-0.03em)" };
const INK_CENTER_SMALL: CSSProperties = { lineHeight: 1, transform: "translateY(-0.08em)" };

type Cell = {
  key: string;
  flex: number;
  content: ReactNode;
  /** Highlight as an unexpected change. */
  yellow?: boolean;
  /** Background from the full strip's cell (e.g. CDM colours). */
  bg?: string;
  align?: "center" | "between";
  color?: string;
};

type MiniLayout = {
  width: string;
  /** Flat strips (TWY DEP, controlzone) use a flat border; the rest use the framed bevel. */
  flat: boolean;
  /** SI area flex, or undefined when the full strip has no SI box. */
  si?: number;
  callsignFlex: number;
  cells: Cell[];
};

function labelled(label: string, value?: string) {
  return (
    <>
      <span className="shrink-0" style={INK_CENTER_SMALL}>{label}</span>
      <span className="truncate" style={INK_CENTER_SMALL}>{value}</span>
    </>
  );
}

/**
 * LocalMiniStrip: compact one-row version of a full strip, shown after LCL MINI.
 *
 * Keeps the full strip's width, frame, colours and column proportions for its
 * status, so it lines up with full strips in the same bay at half the height.
 * Each column shows only its primary value.
 */
export function LocalMiniStrip(props: StripProps & { status?: StripStatus }) {
  const {
    status,
    communicationType,
    callsign,
    bay,
    pdcStatus,
    destination,
    stand,
    eobt,
    tobt,
    tsat,
    phase,
    positionAltitude,
    aircraftType,
    aircraftCategory,
    holdingPoint,
    runway,
    clearedAltitude,
    sid,
    runwayCleared = false,
    runwayConfirmed = false,
    owner,
    nextControllers,
    previousControllers,
    routeSectors,
    myPosition,
    selectable,
    marked = false,
    fullWidth = false,
    unexpectedChangeFields,
    controllerModifiedFields,
    isManual = false,
    arrival,
    ignoreOwnershipBackground,
    grayTwyDepAppearance = false,
    squawk,
    assignedSquawk,
  } = props;

  const { isSelected, handleClick, validationStatus, validationDialogOpen, setValidationDialogOpen } = useStripCallsignInteraction({ callsign, selectable, bay, owner, myPosition });
  const openStripContextMenu = useWebSocketStore((s) => s.openStripContextMenu);
  const acknowledgeUnexpectedChange = useWebSocketStore((s) => s.acknowledgeUnexpectedChange);
  const markArmed = useMarkArmed();
  const stripTransfers = useStripTransfers();
  const transitionAltitude = useTransitionAltitude();
  const isTagRequest = !!stripTransfers[callsign]?.isTagRequest;
  const controllers = useControllers();
  const ownerName = owner ? controllers.find((c) => c.position === owner)?.identifier || owner : "";

  const isTwyDep = status === "TWY-DEP";
  const isControlzone = status === "CONTROLZONE";
  const isClearance = status === "CLR" || status === "CLROK";
  const stripFrameColor = isTwyDep && grayTwyDepAppearance ? LIGHT_GRAY_STRIP_FRAME : getStripFrameColor(arrival ?? false);
  const cellBorderColor = getCellBorderColor(marked, stripFrameColor);
  const { isUnconcerned } = getStripOwnership(myPosition, owner, nextControllers, previousControllers);
  // Clearance strips keep their normal colour once the PDC is cleared, like DelStrip and ClxClearedStrip.
  const bgPdcStatus = isClearance && (pdcStatus === "CLEARED" || pdcStatus === "REQUESTED_WITH_FAULTS") ? "NONE" : pdcStatus;
  const normalBg = isTwyDep && grayTwyDepAppearance ? HALF_STRIP_VARIANT_BG["APN-PUSH"] : getStripBg(bgPdcStatus, arrival, bay);
  const useOwnershipBg = status !== "CLR" && !isControlzone && !ignoreOwnershipBackground;
  const { bg, textWhite, callsignStyle } = useStripBg(runway, normalBg, isTagRequest, isUnconcerned && useOwnershipBg, bgPdcStatus, bay, routeSectors);
  const manualBlue = isManual && !(isTagRequest ? callsignStyle.color === "white" : textWhite) ? COLOR_MANUAL_BLUE : undefined;
  // Cleared PDCs highlight the callsign on clearance strips, as on DelStrip and ClxClearedStrip.
  const showClearedCallsignHighlight = usePdcClearedCallsignBlink(isClearance ? pdcStatus : undefined);
  const callsignBg = showClearedCallsignHighlight ? "var(--color-pdc-cleared)" : isSelected ? SELECTION_COLOR : callsignStyle.backgroundColor;
  const callsignColor = isControlzone
    ? COLOR_MANUAL_BLUE
    : showClearedCallsignHighlight ? "white"
    : isSelected && isTagRequest ? "black" : manualBlue ?? callsignStyle.color ?? (textWhite ? "white" : "black");
  const { tobtBg, tsatBg } = useCDMColors({ bay: bay ?? Bay.Unknown, tsat: tsat ?? "", tobt: tobt ?? "", phase });
  const airport = useAirport();
  const metar = useMetar();
  const qnh = useMemo(() => decodeMetar(metar).qnh, [metar]);

  const standYellow = !!unexpectedChangeFields?.includes("stand");
  const standCell: Cell = {
    key: "stand",
    flex: 0,
    content: stand,
    yellow: standYellow,
    color: getCellTextColor("stand", controllerModifiedFields),
  };
  const typeContent = <AircraftTypeLabel aircraftType={aircraftType} aircraftCategory={aircraftCategory} />;

  // Same RWY cell colours as TwyDepStrip in the DEPART bay: awaiting clearance, cleared (unconfirmed), confirmed.
  let twyDepRunwayColor: string | undefined;
  let twyDepRunwayTextColor: string | undefined;
  if (bay === Bay.Depart) {
    if (!runwayCleared) {
      twyDepRunwayColor = arrival ? undefined : "var(--color-strip-dep-bg)";
      twyDepRunwayTextColor = arrival ? undefined : "black";
    } else if (runwayConfirmed) {
      twyDepRunwayColor = "var(--color-runway-confirmed)";
      twyDepRunwayTextColor = "black";
    } else {
      twyDepRunwayColor = "var(--color-runway-closed)";
      twyDepRunwayTextColor = "white";
    }
  }

  const layout = getLayout();

  function getLayout(): MiniLayout {
    switch (status) {
      case "CLR":
        // DelStrip: Callsign 2 | Dest/Stand 1 | EOBT 1.5 | TOBT/TSAT 1.5
        return {
          width: "80%",
          flat: false,
          callsignFlex: 2,
          cells: [
            { key: "dest", flex: 1, content: destination, color: manualBlue },
            { key: "eobt", flex: 1.5, content: labelled("EOBT", eobt), align: "between" },
            { key: "tobt", flex: 1.5, content: labelled("TOBT", tobt), align: "between", bg: tobtBg || undefined },
          ],
        };
      case "CLROK":
        // ClxClearedStrip: SI | Callsign 26.67 | Dest/Stand 13.33 | EOBT 20 | TOBT/TSAT 20
        return {
          width: CLX_CLEARED_STRIP_WIDTH,
          flat: false,
          si: 8.44 * 0.9,
          callsignFlex: 40 * (2 / 3),
          cells: [
            { key: "dest", flex: 40 / 3, content: destination, color: manualBlue },
            { key: "eobt", flex: 20, content: labelled("EOBT", eobt), align: "between" },
            { key: "tobt", flex: 20, content: labelled("TOBT", tobt), align: "between", bg: tobtBg || undefined },
          ],
        };
      case "TAXI-DEP":
        // ApnTaxiDepStrip: SI | Callsign 25 | Type 16.67 | Stand 16.67 | HP 11.11 | RWY 16.67
        return {
          width: APN_TAXI_DEP_STRIP_WIDTH,
          flat: false,
          si: 8 * 0.9,
          callsignFlex: 25,
          cells: [
            { key: "type", flex: 25 * (2 / 3), content: typeContent },
            { ...standCell, flex: 25 * (2 / 3) },
            { key: "hp", flex: 25 * (4 / 9), content: holdingPoint },
            { key: "rwy", flex: 25 * (2 / 3), content: runway },
          ],
        };
      case "TWY-DEP": {
        // TwyDepStrip: SI 36 | Callsign 120 | Type 60 | Stand 60 | TWY 53 | RWY/HP 53 | FL 53 | SID 80
        const hpLabels = new Set(TAXI_MAP_POINTS.filter((p) => p.type === "hp").map((p) => p.label));
        const isHp = holdingPoint ? hpLabels.has(holdingPoint) : false;
        return {
          width: TWY_DEP_STRIP_WIDTH,
          flat: true,
          si: 40 * 0.9,
          callsignFlex: 120,
          cells: [
            { key: "type", flex: 60, content: typeContent },
            { ...standCell, flex: 60 },
            { key: "twy", flex: 53, content: isHp ? "" : holdingPoint },
            { key: "rwy", flex: 53, content: isHp ? `${runway ?? ""} ${holdingPoint}`.trim() : runway, bg: twyDepRunwayColor, color: twyDepRunwayTextColor },
            { key: "fl", flex: 53, content: clearedAltitude ? formatAltitude(clearedAltitude, transitionAltitude) : "" },
            { key: "sid", flex: 80, content: sid || destination },
          ],
        };
      }
      case "CONTROLZONE":
        // ControlzoneStrip: SI 30.6 | Callsign 120 | Squawk 80 | QNH 52 | Status 60 | Blank 76
        return {
          width: "95%",
          flat: true,
          si: 34 * 0.9,
          callsignFlex: 120,
          cells: [
            { key: "squawk", flex: 80, content: assignedSquawk?.trim() || squawk?.trim() || "7000" },
            { key: "qnh", flex: 52, content: labelled("QNH", qnh != null ? String(qnh) : "XXXX"), align: "between" },
            { key: "status", flex: 60, content: getControlzoneStatus(positionAltitude, airport) },
            { key: "blank", flex: 76, content: "" },
          ],
        };
      case "PUSH":
      default:
        // ApnPushStrip: SI | Callsign 25 | Type 16.67 | Stand 16.67 | TSAT 16.67 | RWY 11.11
        return {
          width: "95%",
          flat: false,
          si: 8 * 0.9,
          callsignFlex: 25,
          cells: [
            { key: "type", flex: 25 * (2 / 3), content: typeContent },
            { ...standCell, flex: 25 * (2 / 3), content: holdingPoint || stand },
            { key: "tsat", flex: 25 * (2 / 3), content: labelled("TSAT", tsat), align: "between", bg: tsatBg || undefined },
            { key: "rwy", flex: 25 * (4 / 9), content: runway },
          ],
        };
    }
  }

  // The callsign is the way back to UNMINI, so it opens the context menu even on owned strips.
  const handleCallsignClick = (event: ReactMouseEvent<HTMLElement>) => {
    if (markArmed) {
      handleClick(event);
      return;
    }
    event.stopPropagation();
    openStripContextMenu(callsign, { x: event.clientX, y: event.clientY });
  };

  const outerStyle: CSSProperties = {
    height: MINI_H,
    width: fullWidth ? "100%" : layout.width,
    ...(layout.flat
      ? { backgroundColor: bg, ...getFlatStripBorderStyle(bg, stripFrameColor) }
      : getFramedStripStyle(marked, stripFrameColor)),
  };

  return (
    <>
    <div
      className={`select-none${selectable ? " cursor-pointer" : ""}`}
      data-testid="local-mini-strip"
      style={outerStyle}
      // The strip body selects like a full strip; the callsign keeps opening the context menu for UNMINI.
      onClick={handleClick}
    >
      <div
        className={`flex ${isControlzone ? "text-black" : textWhite ? "text-white" : "text-black"}`}
        style={{ height: "100%", overflow: "hidden", backgroundColor: bg, fontFamily: FONT }}
      >
        {/* SI area: no ownership colours in mini mode, just the strip colour and the owner's name. */}
        {layout.si !== undefined && (
          <div
            data-testid="local-mini-owner"
            className="flex items-center justify-center overflow-hidden"
            style={{ flex: `${layout.si} 0 0%`, minWidth: 0, fontSize: CELL_FONT, ...getSIBoxBorderStyle(marked, stripFrameColor) }}
          >
            <span className="truncate" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, ...INK_CENTER_SMALL }}>{ownerName}</span>
          </div>
        )}

        <div
          className="relative flex items-center overflow-hidden border-r-2 cursor-pointer pl-[0.42vw]"
          style={{
            flex: `${layout.callsignFlex} 0 0%`,
            minWidth: 0,
            borderRightColor: cellBorderColor,
            ...callsignStyle,
            backgroundColor: callsignBg,
            color: callsignColor,
            ...(isControlzone ? {} : getValidationBlinkStyle(validationStatus, myPosition, callsignBg, callsignColor, owner)),
          }}
          onClick={handleCallsignClick}
          onContextMenu={(e) => e.preventDefault()}
        >
          <TextPilotIndicator type={communicationType} borderColor={cellBorderColor} />
          <span className="truncate w-full" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: CALLSIGN_FONT, ...INK_CENTER }}>
            {callsign}
          </span>
        </div>

        {layout.cells.map((cell, index) => {
          const last = index === layout.cells.length - 1;
          return (
            <div
              key={cell.key}
              className={`flex items-center overflow-hidden px-[0.21vw] ${cell.align === "between" ? "justify-between gap-[0.21vw]" : "justify-center"} ${last ? "" : "border-r-2"}`}
              style={{
                flex: `${cell.flex} 0 0%`,
                minWidth: 0,
                fontSize: CELL_FONT,
                borderRightColor: cellBorderColor,
                backgroundColor: cell.yellow ? COLOR_UNEXPECTED_YELLOW : cell.bg,
                color: cell.yellow ? "black" : cell.color,
                cursor: cell.yellow ? "pointer" : undefined,
              }}
              onClick={cell.yellow ? (e) => { e.stopPropagation(); acknowledgeUnexpectedChange(callsign, cell.key); } : undefined}
            >
              {cell.align === "between" ? cell.content : <span className="truncate" style={INK_CENTER_SMALL}>{cell.content}</span>}
            </div>
          );
        })}
      </div>
    </div>
    {validationStatus && (
      <ValidationStatusDialog callsign={callsign} status={validationStatus} open={validationDialogOpen} onOpenChange={setValidationDialogOpen} />
    )}
    </>
  );
}
