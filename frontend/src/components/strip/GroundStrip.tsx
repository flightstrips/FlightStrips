import { SEMI_BOLD_STROKE } from "./shared";
import { getStripBg } from "./types";
import type { StripProps } from "./types";
import { AircraftTypeLabel, useStripCallsignInteraction, getCellBorderColor, getFlatStripBorderStyle, getStripFrameColor, SELECTION_COLOR, getStripOwnership, useStripBg, getValidationBlinkStyle, getValidationBlockedCursor } from "./shared";
import { useStripTransfers } from "@/store/store-hooks";
import { SIBox } from "./SIBox";
import { ValidationStatusDialog } from "./ValidationStatusDialog";

const TOP_H = "66.6667%";
const BOT_H = "33.3333%";

// -----------------------------------------------------------------------------
// GroundStrip — shown after clearance is issued (status="CLROK") — TWY DEP
//
// 48px strip with 2/3 (32px) top row / 1/3 (16px) bottom row vertical layout:
//   [40px SI] | [120px callsign] | [80px actype/reg] | [80px stand] | [80px clearance limit] | [80px RWY] | [27px box]
//
// Background: cyan (var(--color-strip-dep-bg)).
// -----------------------------------------------------------------------------

export function GroundStrip({
  callsign,
  bay,
  pdcStatus,
  aircraftType,
  aircraftCategory,
  stand,
  taxiway,
  holdingPoint,
  runway,
  arrival,
  owner,
  nextControllers,
  previousControllers,
  nextDisplay,
  myPosition,
  selectable,
  marked = false,
}: StripProps) {
  const { isSelected, isValidationActive, handleClick, handleContextMenu, validationDialogOpen, setValidationDialogOpen, validationStatus } = useStripCallsignInteraction({ callsign, selectable, bay, owner, myPosition });
  const stripFrameColor = getStripFrameColor(arrival ?? false);
  const cellBorderColor = getCellBorderColor(marked, stripFrameColor);
  const stripTransfers = useStripTransfers();
  const isTagRequest = !!stripTransfers[callsign]?.isTagRequest;

  const { isUnconcerned } = getStripOwnership(myPosition, owner, nextControllers, previousControllers);
  const { bg, textWhite, callsignStyle } = useStripBg(runway, getStripBg(pdcStatus, arrival, bay), isTagRequest, isUnconcerned, pdcStatus, bay, [owner, ...(nextControllers ?? []), ...(previousControllers ?? [])]);

  return (
    <div
      className={`flex ${textWhite ? "text-white" : "text-black"} select-none`}
      style={{
        height: "4.44dvh",
        width: "25vw",
        backgroundColor: bg,
        ...getFlatStripBorderStyle(bg, stripFrameColor),
      }}
    >
      <SIBox
        callsign={callsign}
        bay={bay}
        owner={owner}
        nextControllers={nextControllers}
        previousControllers={previousControllers}
        nextDisplay={nextDisplay}
        myPosition={myPosition}
        marked={marked}
        transferFrom={stripTransfers[callsign]?.from ?? ""}
        transferringTo={stripTransfers[callsign]?.to ?? ""}
        isTagRequest={isTagRequest}
        baseBorderColor={stripFrameColor}
      />

      {/* Callsign — 120px */}
      <div className="flex-shrink-0 flex flex-col border-r-2 cursor-pointer" style={{ width: "6.25vw", height: "100%", borderRightColor: cellBorderColor, cursor: getValidationBlockedCursor(isValidationActive, "pointer", true), ...callsignStyle }}
        onClick={handleClick}
        onContextMenu={handleContextMenu}
      >
        <div className="flex items-center pl-[0.42vw]" style={{ height: TOP_H, backgroundColor: isSelected ? SELECTION_COLOR : undefined, color: isSelected && isTagRequest ? "black" : undefined, ...getValidationBlinkStyle(validationStatus, myPosition, isSelected ? SELECTION_COLOR : undefined, isSelected && isTagRequest ? "black" : callsignStyle.color ?? (textWhite ? "white" : "black"), owner) }}>
          <span className="truncate w-full" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw" }}>{callsign}</span>
        </div>
        <div style={{ height: BOT_H }} />
      </div>

      {/* A/C type — 80px split (bottom reserved for registration) */}
      <div className="flex-shrink-0 flex flex-col border-r-2" style={{ width: "4.17vw", height: "100%", borderRightColor: cellBorderColor }}>
        <div className="flex items-center justify-center border-b-2" style={{ height: TOP_H, borderBottomColor: cellBorderColor }}>
          <AircraftTypeLabel className="truncate px-[0.21vw]" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "0.63vw" }} aircraftType={aircraftType} aircraftCategory={aircraftCategory} />
        </div>
        <div style={{ height: BOT_H }} />
      </div>

      {/* Stand — 80px */}
      <div className="flex-shrink-0 flex flex-col border-r-2" style={{ width: "4.17vw", height: "100%", borderRightColor: cellBorderColor }}>
        <div className="flex items-center justify-center" style={{ height: TOP_H }}>
          <span className="truncate" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw" }}>{stand}</span>
        </div>
        <div style={{ height: BOT_H }} />
      </div>

      {/* Clearance limit — 80px */}
      <div className="flex-shrink-0 flex flex-col border-r-2" style={{ width: "4.17vw", height: "100%", borderRightColor: cellBorderColor }}>
        <div className="flex items-center justify-center" style={{ height: TOP_H }}>
          <span className="truncate" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw" }}>{taxiway ?? holdingPoint}</span>
        </div>
        <div style={{ height: BOT_H }} />
      </div>

      {/* RWY — 80px */}
      <div className="flex-shrink-0 flex flex-col overflow-hidden" style={{ width: "4.17vw", height: "100%" }}>
        <div className="flex items-center justify-center" style={{ height: TOP_H }}>
          <span className="truncate" style={{ fontWeight: "normal", WebkitTextStroke: SEMI_BOLD_STROKE, fontSize: "1.04vw" }}>{runway}</span>
        </div>
        <div style={{ height: BOT_H }} />
      </div>
      {validationStatus && (
        <ValidationStatusDialog callsign={callsign} status={validationStatus} open={validationDialogOpen} onOpenChange={setValidationDialogOpen} />
      )}
    </div>
  );
}
