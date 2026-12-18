/**
 * Shared strip sub-components and helpers used across multiple strip variants.
 */

import { useControllers, useMarkArmed, useRunwaySetup, useSelectStrip, useSelectedCallsign, useStripTransfers, useTagRequestArmed, useWebSocketStore } from "@/store/store-hooks";
import { useEffect, useRef, useState } from "react";
import type { CSSProperties, MouseEvent as ReactMouseEvent } from "react";
import { Bay } from "@/api/models";
import type { NextDisplay } from "@/api/models";
import type { PdcStatus } from "@/api/models";
import type { ValidationStatus } from "@/api/models";
import { isValidationActiveForPosition, isValidationBlockingForPosition } from "@/lib/validation-status";
import { getAircraftTypeWithWtc } from "@/lib/utils";
import { useDragState } from "@/components/bays/DragStateContext";

export { isPdcValidationStatus, isValidationActiveForPosition, isValidationBlockingForPosition } from "@/lib/validation-status";

export const SELECTION_COLOR = "var(--color-strip-selection)";
export const STRIP_FRAME_COLOR = "var(--color-strip-frame)";
export const ARRIVAL_STRIP_FRAME_COLOR = "var(--color-cell-border-arr)";
const STRIP_INNER_EDGE_COLOR = "#CCCCCC";
const STRIP_BEVEL_EDGE_COLOR = "#DBDBDB";
const STRIP_EDGE_DARK = "#8E8E8E";
const STRIP_EDGE_MID = "#ABABAB";
const VALIDATION_BLINK_CYCLE_MS = 1000;
const TAG_REQUEST_BLINK_INTERVAL_MS = 1000;
const PDC_CLEARED_CALLSIGN_BLINK_INTERVAL_MS = 500;
const PDC_CLEARED_CALLSIGN_BLINK_DURATION_MS = 7000;

/** Returns the border color for cell dividers within a strip. Pass `marked` when that state is available. */
export function getCellBorderColor(marked: boolean, baseColor = STRIP_FRAME_COLOR): string {
  return marked ? SELECTION_COLOR : baseColor;
}

/** Keeps a flight strip's frame tied to its direction, regardless of which bay renders it. */
export function getStripFrameColor(isArrival: boolean): string {
  return isArrival ? ARRIVAL_STRIP_FRAME_COLOR : STRIP_FRAME_COLOR;
}

/** Selection state and click handler for a strip. */
export function useStripSelection(callsign: string, selectable?: boolean) {
  const selectedCallsign = useSelectedCallsign();
  const selectStrip = useSelectStrip();
  const stripTransfers = useStripTransfers();
  const openStripContextMenu = useWebSocketStore((state) => state.openStripContextMenu);
  const hasActiveHandover = isActiveStripTransfer(stripTransfers[callsign]);
  const { activeId } = useDragState();
  const isClickSelected = !!selectable && !hasActiveHandover && selectedCallsign === callsign;
  const isSelected = isClickSelected || activeId === callsign;
  const handleClick = selectable
    ? (event: ReactMouseEvent<HTMLElement>) => {
      if (hasActiveHandover) {
        event.stopPropagation();
        openStripContextMenu(callsign, { x: event.clientX, y: event.clientY });
        return;
      }
      selectStrip(isClickSelected ? null : callsign);
    }
    : undefined;
  return { isSelected, handleClick };
}

export function isActiveStripTransfer(
  transfer?: { from: string; to: string; isTagRequest: boolean },
): boolean {
  return !!transfer && !transfer.isTagRequest;
}

export function canOpenStripContextMenu(
  bay?: string,
  owner?: string,
  myPosition?: string,
  hasActiveHandover = false,
): boolean {
  return hasActiveHandover || bay === Bay.NotCleared || owner !== myPosition;
}

export function canRequestTagForStrip({
  owner,
  myPosition,
  hasActiveCoordination,
}: {
  owner?: string;
  myPosition?: string;
  hasActiveCoordination: boolean;
}): boolean {
  return !!owner && !!myPosition && owner !== myPosition && !hasActiveCoordination;
}

export function canForceAssumeStrip({
  owner,
  myPosition,
  isClrDel,
}: {
  owner?: string;
  myPosition?: string;
  isClrDel: boolean;
}): boolean {
  // Force-assume is also the recovery path for unowned strips that are stuck
  // behind a validation or stale route state. The backend already supports
  // taking ownership of an unowned strip, so do not hide that action here.
  return !!myPosition && owner !== myPosition && !isClrDel;
}

export function getValidationBlinkStyle(validationStatus: ValidationStatus | undefined, myPosition?: string, fallbackBackground?: string, fallbackForeground?: string, owner?: string): CSSProperties {
  if (!isValidationActiveForPosition(validationStatus, myPosition, owner)) {
    return {};
  }

  return {
    animation: `${fallbackForeground ? "validation-blink-callsign" : "validation-blink"} ${VALIDATION_BLINK_CYCLE_MS}ms step-start infinite`,
    ...(fallbackBackground ? { "--validation-blink-background": fallbackBackground } : {}),
    ...(fallbackForeground ? { "--validation-blink-foreground": fallbackForeground } : {}),
  } as CSSProperties;
}

export function getValidationBlockedCursor(
  isValidationActive: boolean,
  defaultCursor: CSSProperties["cursor"] = "pointer",
  allowDuringValidation = false,
): CSSProperties["cursor"] {
  return isValidationActive && !allowDuringValidation ? undefined : defaultCursor;
}

export function useNextFrequencyDisplay(nextDisplay?: NextDisplay, nextControllers?: string[], myPosition?: string): string {
  const controllers = useControllers();
  const nextPosition = nextControllers?.find((position) => position !== myPosition);
  const nextController = controllers.find((controller) => controller.position === nextPosition);

  if (nextDisplay?.frequency?.trim()) {
    return `:${nextDisplay.frequency}`;
  }

  return nextController?.position ? `:${nextController.position}` : "";
}

export function usePdcClearedCallsignBlink(pdcStatus?: PdcStatus): boolean {
  const [isHighlighted, setIsHighlighted] = useState(pdcStatus === "CLEARED");
  const prevPdcStatus = useRef<PdcStatus | undefined>(pdcStatus);

  useEffect(() => {
    if (pdcStatus === "CLEARED" && prevPdcStatus.current !== "CLEARED") {
      setIsHighlighted(true);
      let highlighted = true;
      const interval = setInterval(() => {
        highlighted = !highlighted;
        setIsHighlighted(highlighted);
      }, PDC_CLEARED_CALLSIGN_BLINK_INTERVAL_MS);
      const timeout = setTimeout(() => {
        clearInterval(interval);
        setIsHighlighted(true);
      }, PDC_CLEARED_CALLSIGN_BLINK_DURATION_MS);

      prevPdcStatus.current = pdcStatus;
      return () => {
        clearInterval(interval);
        clearTimeout(timeout);
      };
    }

    prevPdcStatus.current = pdcStatus;
  }, [pdcStatus]);

  return pdcStatus === "CLEARED" && isHighlighted;
}

export function useStripCallsignInteraction({
  callsign,
  selectable,
  bay,
  owner,
  myPosition,
}: {
  callsign: string;
  selectable?: boolean;
  bay?: string;
  owner?: string;
  myPosition?: string;
}) {
  const selectedCallsign = useSelectedCallsign();
  const selectStrip = useSelectStrip();
  const setMarkArmed = useWebSocketStore((state) => state.setMarkArmed);
  const setLocalMarked = useWebSocketStore((state) => state.setLocalMarked);
  const tagRequestArmed = useTagRequestArmed();
  const markArmed = useMarkArmed();
  const stripTransfers = useStripTransfers();
  const openStripContextMenu = useWebSocketStore((state) => state.openStripContextMenu);
  const requestTag = useWebSocketStore((state) => state.requestTag);
  const serverMarked = useWebSocketStore((state) => state.strips.find((strip) => strip.callsign === callsign)?.marked ?? false);
  const localMarked = useWebSocketStore((state) => state.localMarked[callsign]);
  const marked = localMarked ?? serverMarked;
  const validationStatus = useWebSocketStore((state) => state.strips.find((s) => s.callsign === callsign)?.validation_status);
  const isValidationVisible = isValidationActiveForPosition(validationStatus, myPosition, owner);
  const isValidationActive = isValidationBlockingForPosition(validationStatus, myPosition, owner);

  const [validationDialogOpen, setValidationDialogOpen] = useState(false);

  const { activeId } = useDragState();
  const activeTransfer = stripTransfers[callsign];
  const hasActiveHandover = isActiveStripTransfer(activeTransfer);
  const isClickSelected = !!selectable && !hasActiveHandover && selectedCallsign === callsign;
  const isSelected = isClickSelected || activeId === callsign;
  const openContextMenuOnClick = canOpenStripContextMenu(bay, owner, myPosition, hasActiveHandover);
  const canRequestTag = canRequestTagForStrip({
    owner,
    myPosition,
    hasActiveCoordination: !!stripTransfers[callsign],
  });

  const handleClick = (event: ReactMouseEvent<HTMLElement>) => {
    event.stopPropagation();

    if (markArmed) {
      setLocalMarked(callsign, !marked);
      setMarkArmed(false);
      return;
    }

    if (hasActiveHandover) {
      openStripContextMenu(callsign, { x: event.clientX, y: event.clientY });
      return;
    }

    if (isValidationVisible) {
      setValidationDialogOpen(true);
      return;
    }

    if (tagRequestArmed) {
      if (canRequestTag) {
        requestTag(callsign);
      }
      return;
    }

    if (openContextMenuOnClick) {
      openStripContextMenu(callsign, { x: event.clientX, y: event.clientY });
      return;
    }

    if (!selectable) {
      return;
    }

    selectStrip(isClickSelected ? null : callsign);
  };

  const handleContextMenu = (event: ReactMouseEvent<HTMLElement>) => {
    event.preventDefault();
  };

  const guardValidationAction = (event: ReactMouseEvent<HTMLElement>, action: () => void) => {
    event.stopPropagation();
    if (isValidationActive) {
      setValidationDialogOpen(true);
      return;
    }
    action();
  };

  return {
    isSelected,
    isValidationActive,
    handleClick,
    handleContextMenu,
    guardValidationAction,
    showActivePress: !!selectable && !tagRequestArmed && !markArmed && !openContextMenuOnClick,
    validationDialogOpen,
    setValidationDialogOpen,
    validationStatus,
  };
}

/**
 * Returns a CSS animation style for the callsign cell when a validation is active.
 * Uses a CSS keyframe animation so no interval timers are needed.
 */
export function useValidationBlink(callsign: string): CSSProperties {
  const strip = useWebSocketStore((state) => state.strips.find((s) => s.callsign === callsign));
  const myPosition = useWebSocketStore((state) => state.position);
  return getValidationBlinkStyle(strip?.validation_status, myPosition, undefined, undefined, strip?.owner);
}

/**
 * Outer style for framed strips. The edge is #CECECE then #CCCCCC, followed
 * by a 2px coloured inner frame.
 *
 * Width, height, and borderBottom overrides must be applied by the caller.
 * Pass `marked` when that state is available.
 */
const STRIP_BEVEL_SHADOW = `inset 0 0 0 0.5625px ${STRIP_EDGE_DARK}, inset 0 0 0 1.125px ${STRIP_EDGE_MID}, inset 0 0 0 1.6875px ${STRIP_BEVEL_EDGE_COLOR}, inset 0 0 0 2.6875px ${STRIP_INNER_EDGE_COLOR}, 2px 2px 3px -1px rgba(0,0,0,0.45)`;

export function getFramedStripStyle(marked: boolean, frameColor = STRIP_FRAME_COLOR): CSSProperties {
  // The edge is drawn with inset shadows (no border), so the padding reserves the edge plus the coloured frame.
  return {
    backgroundColor: marked ? SELECTION_COLOR : frameColor,
    boxSizing: "border-box",
    padding: "3.4375px",
    border: 0,
    fontFamily: FONT,
    boxShadow: STRIP_BEVEL_SHADOW,
  };
}

/**
 * Outer edge/shadow style for flat strips. The padding reserves space for
 * the bevelled edge and coloured inner frame so cells cannot paint over it.
 */
export function getFlatStripBorderStyle(contentColor: string, frameColor = STRIP_FRAME_COLOR): CSSProperties {
  return {
    boxSizing: "border-box",
    padding: "3.4375px",
    border: 0,
    fontFamily: FONT,
    backgroundColor: frameColor,
    backgroundImage: `linear-gradient(${contentColor}, ${contentColor})`,
    backgroundOrigin: "content-box",
    backgroundRepeat: "no-repeat",
    boxShadow: STRIP_BEVEL_SHADOW,
  };
}

/**
 * Right-hand edge for an SI cell. This is an internal cell divider, so it is
 * the same 2px coloured line used between all other cells.
 */
export function getSIBoxBorderStyle(marked: boolean, baseColor = STRIP_FRAME_COLOR): CSSProperties {
  const frameColor = getCellBorderColor(marked, baseColor);
  return {
    boxSizing: "border-box",
    borderRight: `2px solid ${frameColor}`,
  };
}

// ── Shared font ───────────────────────────────────────────────────────────────

export const FONT = "var(--font-bay)";
export const SEMI_BOLD_STROKE = "0.5px currentColor";

// ── Shared palette ────────────────────────────────────────────────────────────

/** Outer background of the ATC view pages. */
export const COLOR_PAGE_BG       = "var(--color-bay-page)";
/** Bay header — locked / dark state. */
export const COLOR_HEADER_LOCKED = "#393939";
/** Bay header — active / light state. */
export const COLOR_HEADER_ACTIVE = "#b3b3b3";
/** Standard panel / column background. */
export const COLOR_PANEL_BG      = "var(--color-bay-panel)";
/** Dark panel background (e.g. RWY DEP bay). */
export const COLOR_PANEL_DARK    = "#212121";
/** Default button background (grey). */
export const COLOR_BTN_DEFAULT   = "#646464";
/** Orange accent button background. */
export const COLOR_BTN_ORANGE    = "var(--color-si-unconcerned)";
/** Blue accent button background. */
export const COLOR_BTN_BLUE      = "var(--color-half-mem-aid)";
/** WTC/H and WTC/L aircraft type text color. */
export const COLOR_TYPE_WTC      = "var(--color-type-wtc)";

type AircraftTypeLabelProps = {
  aircraftType: string | null | undefined;
  aircraftCategory: string | null | undefined;
  className?: string;
  style?: CSSProperties;
};

/** Renders an aircraft type with its WTC suffix and the shared WTC color. */
export function AircraftTypeLabel({ aircraftType, aircraftCategory, className, style }: AircraftTypeLabelProps) {
  const isWtcColored = aircraftCategory === "H" || aircraftCategory === "L";

  return (
    <span className={className} style={{ ...style, ...(isWtcColored ? { color: COLOR_TYPE_WTC } : {}) }}>
      {getAircraftTypeWithWtc(aircraftType, aircraftCategory)}
    </span>
  );
}

/** Yellow accent button background. */
export const COLOR_BTN_YELLOW    = "#F3EA1F";
/** Cyan background for departure / push strips (ApnPushStrip, ApnTaxiDepStrip, HalfStrip). */
export const COLOR_DEP_STRIP_BG  = "var(--color-strip-dep-bg)";
/** Yellow background for arrival strips (FinalArrStrip, ApnArrStrip). */
export const COLOR_ARR_YELLOW    = "var(--color-strip-arr-bg)";
/** Yellow background for unexpected/overwritten field cells. */
export const COLOR_UNEXPECTED_YELLOW = "var(--color-field-warning)";
/** Blue text for fields intentionally modified by the controller. */
export const COLOR_CONTROLLER_MODIFIED_BLUE = "var(--color-field-modified)";
/** Blue text/background for fields on manually-created strips (is_manual = true). */
export const COLOR_MANUAL_BLUE = "var(--color-field-manual)";
/** Strip background when the strip is unconcerned (not assumed, concerned, or transferred). */
export const COLOR_UNCONCERNED_BG = "var(--color-strip-unconcerned)";

// ── Ownership helpers ─────────────────────────────────────────────────────────

/**
 * Derives strip ownership state from controller position data.
 * Use this instead of repeating the same four boolean computations in every strip.
 */
export function getStripOwnership(
  myPosition: string | undefined,
  owner: string | undefined,
  nextControllers: string[] | undefined,
  previousControllers: string[] | undefined,
) {
  const isAssumed       = !!myPosition && owner === myPosition;
  const isTransferredAway = !!myPosition && !!previousControllers?.includes(myPosition);
  const isConcerned     = !!myPosition && !!nextControllers?.includes(myPosition);
  const isUnconcerned   = !!myPosition && !isAssumed && !isTransferredAway && !isConcerned;
  return { isAssumed, isTransferredAway, isConcerned, isUnconcerned };
}

// Maps each runway pair label → constituent runway designators.
const RUNWAY_PAIR_MAP: Record<string, string[]> = {
  "04L-22R": ["04L", "22R"],
  "04R-22L": ["04R", "22L"],
  "12-30":   ["12",  "30"],
};

/**
 * Returns true if the given runway belongs to a pair whose status is "CLOSED".
 * Pass `runwayStatus` from `useRunwaySetup().runway_status`.
 */
export function isRunwayClosed(runway: string | undefined, runwayStatus: Record<string, string> | undefined): boolean {
  if (!runway || !runwayStatus) return false;
  for (const [pair, status] of Object.entries(runwayStatus)) {
    if (status === "CLOSED" && RUNWAY_PAIR_MAP[pair]?.includes(runway)) return true;
  }
  return false;
}

/**
 * Resolves the final strip background colour, applying overrides in priority order:
 *   tag-request (pink) → unconcerned (grey) → caller-supplied normal colour.
 */
/** Red used for strips whose assigned runway is CLOSED — matches the CLOSED button in the runway status dialog. */
export const COLOR_CLOSED_RWY = "var(--color-runway-closed)";

export function resolveStripBg(normalBg: string, isTagRequest: boolean, isUnconcerned: boolean, isClosedRunway = false): string {
  if (isTagRequest)   return SELECTION_COLOR;
  if (isClosedRunway) return COLOR_CLOSED_RWY;
  if (isUnconcerned)  return COLOR_UNCONCERNED_BG;
  return normalBg;
}

const APRON_LAYOUTS = new Set(["AA", "AD"]);
const APRON_SECTORS = new Set(["AA", "AD"]);

/**
 * True when the strip's ground route passes through an apron sector (APRON ARR or
 * APRON DEP). Based on the route's sectors, not on who staffs them, so a split
 * staffing where one position also owns an apron sector does not change the result.
 */
export function routeReachesApron(routeSectors: string[] | undefined): boolean {
  return !!routeSectors?.some((sector) => APRON_SECTORS.has(sector));
}

const SPLIT_POSITIONS = [
  // AAAD can stay on screen while split, for example when AD joins AA without SEQ PLN online.
  { layouts: new Set([...APRON_LAYOUTS, "AAAD"]), sectors: ["AA", "AD"] },
  { layouts: new Set(["TWTE"]), sectors: ["TE", "TW"] },
];

/**
 * Returns the sector pair (AA/AD or TE/TW) when this position works one side of it and
 * another controller works the other, otherwise undefined. Split and combined tower
 * share the TWTE layout, so the layout alone cannot tell them apart.
 */
export function useSplitSectors(): string[] | undefined {
  const controllers = useControllers();
  const position = useWebSocketStore((state) => state.position);
  const displayedLayout = useWebSocketStore((state) => state.displayedLayout);
  const sectors = SPLIT_POSITIONS.find(({ layouts }) => layouts.has(displayedLayout))?.sectors;
  if (!position || !sectors) return undefined;
  const owners = sectors.map((sector) =>
    controllers.find((controller) => controller.owned_sectors?.includes(sector))?.position);
  const isSplit = owners.includes(position) && owners.every(Boolean) && new Set(owners).size > 1;
  return isSplit ? sectors : undefined;
}

/**
 * Hook that resolves strip background colour and whether text should be white.
 * On APRON ARR and APRON DEP, strips whose route passes through an apron sector keep
 * their normal colour; strips whose route bypasses the apron (for example west-stand
 * departures to runway 12) turn grey.
 * While TE and TW are split, strips routed through either tower sector keep theirs too.
 * Encapsulates runway-status lookup, closed-runway check, and resolveStripBg — one call per strip.
 *
 * Priority: tag-request (pink) → closed runway (red) → unconcerned (grey) → normalBg.
 * Tag requests alternate between pink and the otherwise applicable colors every second.
 * The callsign style keeps its normal background and contrast during a request.
 */
export function useStripBg(
  runway: string | undefined,
  normalBg: string,
  isTagRequest: boolean,
  isUnconcernedInput: boolean,
  pdcStatus?: PdcStatus,
  bay?: Bay,
  routeSectors?: string[],
): { bg: string; textWhite: boolean; callsignStyle: CSSProperties } {
  const runwaySetup = useRunwaySetup();
  const displayedLayout = useWebSocketStore((state) => state.displayedLayout);
  const splitSectors = useSplitSectors();
  const keepsRouteColour = (APRON_LAYOUTS.has(displayedLayout) && routeReachesApron(routeSectors))
    || !!routeSectors?.some((sector) => splitSectors?.includes(sector));
  const isUnconcerned = isUnconcernedInput && !keepsRouteColour;
  const [blink, setBlink] = useState({ active: isTagRequest, highlighted: true });
  if (blink.active !== isTagRequest) {
    setBlink({ active: isTagRequest, highlighted: true });
  }
  useEffect(() => {
    if (!isTagRequest) return;
    const interval = setInterval(() => {
      setBlink((current) => ({ ...current, highlighted: !current.highlighted }));
    }, TAG_REQUEST_BLINK_INTERVAL_MS);
    return () => clearInterval(interval);
  }, [isTagRequest]);

  const showTagRequest = isTagRequest && (blink.active !== isTagRequest || blink.highlighted);
  const closedRwy = isRunwayClosed(runway, runwaySetup.runway_status);
  const bg = resolveStripBg(normalBg, showTagRequest, isUnconcerned, closedRwy);
  const pdcAllowed = !bay || bay === Bay.NotCleared || bay === Bay.Cleared;
  const normalTextWhite = closedRwy || (pdcAllowed && pdcStatus === "CLEARED" && !isUnconcerned);
  return {
    bg,
    textWhite: !showTagRequest && normalTextWhite,
    callsignStyle: isTagRequest ? {
      backgroundColor: resolveStripBg(normalBg, false, isUnconcerned, closedRwy),
      color: normalTextWhite ? "white" : "black",
    } : {},
  };
}

/** Returns the text color for a cell if the field was controller-modified, otherwise undefined. */
export function getCellTextColor(fieldName: string, controllerModifiedFields?: string[]): string | undefined {
  if (controllerModifiedFields?.includes(fieldName)) return COLOR_CONTROLLER_MODIFIED_BLUE;
  return undefined;
}

// ── SI ownership indicator colours ───────────────────────────────────────────
/** SI box — strip assumed by the current position. */
export const COLOR_SI_ASSUMED     = "var(--color-si-assumed)";
/** SI box — strip not relevant to current position. */
export const COLOR_SI_UNCONCERNED = "var(--color-si-unconcerned)";
/** SI box — strip in the current position's concern list. */
export const COLOR_SI_CONCERNED   = "var(--color-si-concerned)";

// ── Shadow colour ─────────────────────────────────────────────────────────────
/** Drop-shadow colour used on strip outer borders. */
export const COLOR_SHADOW = "var(--color-strip-shadow)";

// ── Shared column layout ──────────────────────────────────────────────────────
/** Standard bay column — full height, panel background, vertical flex. Fixed-width variant. */
export const CLS_COL = "h-full bg-bay-panel flex flex-col";
/** Flex-grow bay column — fills available space. Used in views with equal-width columns. */
export const CLS_COL_FLEX = "flex-1 h-full bg-bay-panel flex flex-col min-w-0";

/** Shadow applied to every bay section header — controls the depth effect.
 *  Change here to update all views at once. */
export const CLS_HEADER_SHADOW = "shadow-[inset_3px_0_4px_rgba(0,0,0,0.4),inset_0_2px_4px_rgba(0,0,0,0.4),0_1px_0_rgba(0,0,0,0.9)] relative z-10";

/** Dark section header bar. */
export const CLS_HEADER = `bg-bay-header h-[3.15dvh] flex items-center px-[0.42vw] shrink-0 ${CLS_HEADER_SHADOW}`;
/** Standard header label text. */
export const CLS_LABEL = "text-[#CECECE] font-bay tracking-[0.06em] [-webkit-text-stroke:0.5px_currentColor] text-[0.9306vw]";

/** Horizontal separator between sections within a column. */
export const CLS_COL_SEP = "border-t-[6px] border-bay-border";

/** Full-width page wrapper for all bay views. */
export const CLS_PAGE_WRAPPER = "bg-bay-border w-screen h-[95.28dvh] flex divide-x-[6px] divide-bay-border border-x-2 border-t-2 border-bay-border";

// ── Scrollbar utility ─────────────────────────────────────────────────────────

/** Webkit scrollbar styling used in every bay scroll container. */
export const CLS_SCROLLBAR =
  "[&::-webkit-scrollbar]:w-2 [&::-webkit-scrollbar-track]:bg-gray-100 [&::-webkit-scrollbar-thumb]:bg-primary";

/** Standard bay scroll area — strips stack top-to-bottom. */
export const CLS_SCROLL_AREA = `w-full bg-bay-panel shadow-[inset_2px_2px_4px_rgba(0,0,0,0.55),inset_-1px_-1px_2px_rgba(255,255,255,0.07)] p-0.5 flex flex-col gap-px overflow-y-auto ${CLS_SCROLLBAR}`;
/** Bottom-aligned bay scroll area; SortableBay/DropIndicatorBay adds bay-scroll-fill only when content fits. */
export const CLS_SCROLL_AREA_BOTTOM = `w-full bg-bay-panel shadow-[inset_2px_2px_4px_rgba(0,0,0,0.55),inset_-1px_-1px_2px_rgba(255,255,255,0.07)] p-0.5 flex flex-col gap-px overflow-y-auto ${CLS_SCROLLBAR}`;
/** Dark bottom-aligned bay scroll area; SortableBay/DropIndicatorBay adds bay-scroll-fill only when content fits. */
export const CLS_SCROLL_AREA_DARK = `w-full bg-bay-dark shadow-[inset_3px_3px_7px_rgba(0,0,0,0.85),inset_-1px_-1px_3px_rgba(255,255,255,0.05)] p-0.5 flex flex-col gap-px overflow-y-auto ${CLS_SCROLLBAR}`;

/** Tab bar shown below bay columns. */
export const CLS_TAB_BAR = "flex shrink-0 border-t-8 border-bay-border";
/** Individual tab button within a tab bar. */
export const CLS_TAB_BTN = "flex-1 bg-bay-header text-white font-bold text-[0.73vw] border border-white hover:bg-[#4a4a4a]";

// ── Callsign button active-press colour ───────────────────────────────────────
/** Tailwind active-state class for the callsign button press highlight. */
export const CLS_CALLSIGN_ACTIVE = "active:bg-[var(--color-strip-callsign)]";

// ── Button class variants ─────────────────────────────────────────────────────

/** Large variant used in the CommandBar toolbar. */
// Bevelled bottom-bar button edge: light top/left, dark bottom/right, fading inward.
export const CLS_CMD_BEVEL = "border-2 border-t-[#CECECE] border-l-[#CECECE] border-b-[#393939] border-r-[#393939] shadow-[inset_2px_2px_2px_-1px_rgba(206,206,206,0.55),inset_-2px_-2px_2px_-1px_rgba(57,57,57,0.55)] font-bay font-normal";
export const CLS_CMDBTN = `bg-bay-btn text-[1.0575vw] h-[var(--command-bar-button-height)] my-[0.65dvh] w-[3.52vw] flex items-center justify-center ${CLS_CMD_BEVEL} outline-none`;
const CLS_HEADER_BTN_BASE = "inline-flex h-[1.89dvh] items-center justify-center whitespace-nowrap border-2 px-[0.625vw] text-[0.62vw] leading-[0.88vw] font-bold";
export const CLS_BTN        = `${CLS_HEADER_BTN_BASE} bg-bay-btn text-white border-white active:bg-[#424242]`;
// Bevelled header button: 2px stroke (light top/left, dark bottom/right) fading into the fill via inset shadows.
// Height is 80% of the visible header area; `width` is a literal class (width = ratio x height) so Tailwind can see it.
const bevelBtn = (width: string, fill: string, height = "h-[calc(2.52dvh-4.08px)]", textSize = "text-[0.62vw] leading-[0.88vw]") =>
  `${CLS_HEADER_BTN_BASE.replace("font-bold", "font-normal").replace("h-[1.89dvh]", `${height} ${width}`).replace("text-[0.62vw] leading-[0.88vw]", textSize).replace("px-[0.625vw]", "px-0")} ${fill} font-bay border-t-[#CECECE] border-l-[#CECECE] border-b-[#393939] border-r-[#393939] shadow-[inset_2px_2px_2px_-1px_rgba(206,206,206,0.55),inset_-2px_-2px_2px_-1px_rgba(57,57,57,0.55)] active:bg-[#424242]`;
export const CLS_BTN_ORANGE = bevelBtn("w-[calc(5.87dvh-9.52px)]", "bg-runway-low-vis text-white");
export const CLS_BTN_BLUE   = bevelBtn("w-[calc(7.55dvh-12.24px)]", "bg-[var(--color-half-mem-aid)] text-white");
const GREY_FILL = "bg-bay-btn text-white";
export const CLS_BTN_NEW     = bevelBtn("w-[calc(5.66dvh-9.18px)]", GREY_FILL);
export const CLS_BTN_LANE    = `${CLS_BTN_NEW} !w-[calc(6.51dvh-10.56px)]`;
export const CLS_BTN_PLANNED = bevelBtn("w-[calc(8.81dvh-14.28px)]", GREY_FILL);
export const CLS_BTN_MISSED  = bevelBtn("w-[calc(10.06dvh-16.32px)]", GREY_FILL);
export const CLS_BTN_ARR     = bevelBtn("w-[calc(5.66dvh-9.18px)]", GREY_FILL);
export const CLS_BTN_ARR_LARGE = bevelBtn("w-[calc(8.49dvh-13.77px)]", GREY_FILL, "h-[calc(3dvh-5.5px)]", "text-[0.9vw] leading-[1.1vw]");
export const CLS_BTN_DI      = bevelBtn("w-[calc(5.66dvh-9.18px)]", GREY_FILL);
export const CLS_BTN_FIND    = bevelBtn("w-[calc(5.66dvh-9.18px)]", GREY_FILL);
export const CLS_BTN_YELLOW = bevelBtn("w-[calc(3.77dvh-6.12px)]", "bg-btn-yellow text-black");
