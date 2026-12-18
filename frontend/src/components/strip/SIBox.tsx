import { extraTextStation, isTextPilot, stationController, TEXT_STATIONS } from "@/lib/text-pilot";
import { airborneHandoverLabel } from "@/lib/airborneHandover";
import { isValidationBlocking } from "@/lib/validation-status";
import { Bay } from "@/api/models";
import React from "react";
import { useControllers, useWebSocketStore } from "@/store/store-hooks";
import { getSIBoxBorderStyle, FONT, COLOR_BTN_ORANGE, COLOR_SI_ASSUMED, COLOR_SI_UNCONCERNED, COLOR_SI_CONCERNED, getStripOwnership, useSplitSectors } from "./shared";

/** Text colour for the next-controller identifier label. */
const COLOR_SI_LABEL = "#8F8F8F";

const F_SI = 8 * 0.9;

/** SI / ownership indicator. Purple = unassumed, white = assumed, orange = transferred away.
 *  On a split position (AA/AD or TE/TW), strips this position has no dealings with show the
 *  owner's identifier on the strip colour; orange is kept for strips this position handed off. */
export function SIBox({
  callsign,
  bay,
  owner,
  nextControllers,
  previousControllers,
  nextDisplay,
  myPosition,
  marked,
  flexGrow = F_SI,
  transferFrom,
  transferringTo,
  isTagRequest,
  baseBorderColor,
  startRequestTransfer = false,
  hideLabel = false,
}: {
  callsign: string;
  bay?: string;
  owner?: string;
  nextControllers?: string[];
  previousControllers?: string[];
  nextDisplay?: import("@/api/models").NextDisplay;
  myPosition?: string;
  /** Pass true when the strip is in the marked state (not yet wired). */
  marked?: boolean;
  /** flex-grow value (defaults to 8). Override when the strip layout requires a different proportion. */
  flexGrow?: number;
  /** Position string of the controller that initiated the active coordination. */
  transferFrom?: string;
  /** Position string of the controller being transferred to. Empty string or undefined means no transfer. */
  transferringTo?: string;
  /** True when the active coordination is a tag request (REQ) rather than a normal transfer. */
  isTagRequest?: boolean;
  /** Base cell border color (defaults to the shared teal). Pass a custom color for strips with different border styling. */
  baseBorderColor?: string;
  /** Use the combined startup request and transfer action. */
  startRequestTransfer?: boolean;
  /** Hide the normal next-controller letter; pending tag requests still show their requester. */
  hideLabel?: boolean;
}) {
  const controllers = useControllers();
  const isSplitPosition = !!useSplitSectors();
  const strip = useWebSocketStore(s => s.strips.find(s => s.callsign === callsign));
  const openTextPilotMenu = useWebSocketStore(s => s.openTextPilotMenu);
  const readbacks = useWebSocketStore(s => s.textPilotReadbacks);
  const layout = useWebSocketStore(s => s.displayedLayout || s.layout);
  const ownCallsign = useWebSocketStore(s => s.callsign);
  const transferStrip = useWebSocketStore(s => s.transferStrip);
  const startRequestAndTransfer = useWebSocketStore(s => s.startRequestAndTransfer);
  const assumeStrip = useWebSocketStore(s => s.assumeStrip);
  const assumePending = useWebSocketStore(s => !!s.pendingAssumptions?.[callsign]);
  const openStripContextMenu = useWebSocketStore(s => s.openStripContextMenu);
  const acceptTagRequest = useWebSocketStore(s => s.acceptTagRequest);

  const { isAssumed, isTransferredAway, isConcerned, isUnconcerned } = getStripOwnership(myPosition, owner, nextControllers, previousControllers);

  const initiatedByMe = !!myPosition && !!transferFrom && transferFrom === myPosition;
  const targetedToMe = !!myPosition && !!transferringTo && transferringTo === myPosition;
  const isSendingTransfer = initiatedByMe && !isTagRequest;
  const isReceivingTransfer = targetedToMe && !isTagRequest;
  const hasActiveHandover = !!transferFrom && !isTagRequest;
  const isUnownedAndNext = !owner && isConcerned;
  const isStand = bay === "STAND";
  const canAssumeLockedStrip = !isStand && !owner && (isUnownedAndNext || isReceivingTransfer) &&
    isValidationBlocking(strip?.validation_status);

  // Tag request states
  const isTagRequestOwner = initiatedByMe && !!transferringTo && isTagRequest;
  const isTagRequestRequester = targetedToMe && !isAssumed && isTagRequest;

  const nextPosition = nextControllers?.find(pos => pos !== myPosition);
  const showTagRequester = !!isTagRequest && !!transferringTo;

  let nextLabel = "";
  let labelTarget: string | undefined;
  if (showTagRequester) {
    const requester = controllers.find(c => c.position === transferringTo);
    nextLabel = requester?.identifier || transferringTo;
  } else if (isStand) {
    nextLabel = "";
  } else if (isSendingTransfer) {
    const targetController = controllers.find(c => c.position === transferringTo);
    nextLabel = nextDisplay?.label || (targetController ? targetController.identifier : "");
    labelTarget = transferringTo;
  } else if (isAssumed && !isTagRequestOwner) {
    const nextController = controllers.find(c => c.position === nextPosition);
    nextLabel = nextDisplay?.label || (nextController ? nextController.identifier : "");
    labelTarget = nextPosition;
  }

  if (labelTarget && (bay === Bay.Depart || bay === Bay.Airborne)) {
    nextLabel = airborneHandoverLabel(nextDisplay?.frequency || labelTarget) ?? nextLabel;
  }

  const handleClick = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (assumePending) return;
    if (canAssumeLockedStrip) {
      assumeStrip(callsign);
      return;
    }
    if (hasActiveHandover && !isStand) {
      if (isSendingTransfer) {
        openStripContextMenu(callsign, { x: e.clientX, y: e.clientY });
      } else if (isReceivingTransfer) {
        assumeStrip(callsign);
      }
      return;
    }
    if (isTextPilot(strip) && !isReceivingTransfer && !isTagRequestOwner && !isTagRequestRequester) {
      const initialSelected: string[] = [];
      const readbackKey = `${ownCallsign}:${callsign}`;
      const seq = /SEQ|PLN/.test(layout);
      const del = layout === "CLX" || /CLR|DEL/.test(layout);
      const displayFreq = nextDisplay?.frequency || nextPosition;
      const isPreset = TEXT_STATIONS.some(s => s.frequency === displayFreq);
      // Without a preset, contact the next controller directly: the displayed frequency can be one they
      // merely cover, which is not a position a strip can be transferred to.
      const nextFreq = isPreset ? displayFreq : nextPosition && stationController(nextPosition, controllers) ? nextPosition : undefined;
      const extraStation = isAssumed && nextFreq ? extraTextStation(nextFreq, controllers) : undefined;
      if (seq && !readbacks[readbackKey]) initialSelected.push("readback");
      else {
        if (del && bay === Bay.Cleared) initialSelected.push("readback");
        if (isAssumed && nextFreq) initialSelected.push(`freq:${nextFreq}`);
        if (del && bay === Bay.Cleared && stationController("121.905", controllers)) {
          initialSelected.splice(initialSelected.findIndex(id => id.startsWith("freq:")) < 0 ? initialSelected.length : initialSelected.findIndex(id => id.startsWith("freq:")), 1);
          initialSelected.push("freq:121.905");
        }
      }
      openTextPilotMenu({ callsign, variant: "si", initialSelected, extraStation, readbackKey: seq ? readbackKey : undefined, startRequestTransfer: startRequestTransfer });
      return;
    }
    if (isStand) return;
    if (isTagRequestOwner) {
      acceptTagRequest(callsign);
    } else if (isReceivingTransfer || isUnownedAndNext) {
      assumeStrip(callsign);
    } else if (isAssumed && nextPosition) {
      if (startRequestTransfer) {
        void startRequestAndTransfer(callsign);
      } else {
        transferStrip(callsign, nextPosition);
      }
    }
  };

  const isClickable = isTextPilot(strip) || !isStand && (isTagRequestOwner || isReceivingTransfer || isUnownedAndNext || isSendingTransfer || (!hasActiveHandover && isAssumed && !!nextPosition));

  let background: string;
  if (isStand) {
    background = COLOR_BTN_ORANGE;
  } else if (isTagRequestOwner) {
    // Owner side of a tag request: white+orange gradient (sending-away appearance)
    background = `linear-gradient(to right, ${COLOR_SI_ASSUMED} 50%, ${COLOR_BTN_ORANGE} 50%)`;
  } else if (isTagRequestRequester) {
    // Unassumed tag requests keep the normal concerned appearance rather than the split transfer layout.
    background = COLOR_SI_CONCERNED;
  } else if (isSendingTransfer) {
    background = `linear-gradient(to right, ${COLOR_SI_ASSUMED} 50%, ${COLOR_BTN_ORANGE} 50%)`;
  } else if (isReceivingTransfer) {
    background = `linear-gradient(to right, ${COLOR_SI_CONCERNED} 50%, ${COLOR_SI_ASSUMED} 50%)`;
  } else if (isAssumed) {
    background = COLOR_SI_ASSUMED;
  } else if (isTransferredAway) {
    background = COLOR_BTN_ORANGE;
  } else if (isConcerned) {
    background = COLOR_SI_CONCERNED;
  } else {
    background = COLOR_SI_UNCONCERNED;
  }

  // Purely visual: click handling above does not depend on this.
  const showOwner = isSplitPosition && isUnconcerned && !initiatedByMe && !targetedToMe;
  const ownerController = owner ? controllers.find(c => c.position === owner) : undefined;
  // Approach and centre own no local sector, so they have no identifier of their own.
  const airborneOwnerLabel = /_(APP|DEP|CTR)$/i.test(ownerController?.callsign ?? "") ? airborneHandoverLabel(owner) : undefined;
  const ownerLabel = ownerController?.identifier || airborneOwnerLabel || owner || "";
  const normalLabel = hideLabel && !showTagRequester ? null : nextLabel;

  return (
    <div
      aria-busy={assumePending}
      data-assume-unowned={canAssumeLockedStrip || undefined}
      className="flex items-center justify-center font-normal [-webkit-text-stroke:0.5px_currentColor]"
      style={{
        flex: `${flexGrow} 0 0%`,
        height: "100%",
        background: showOwner ? "transparent" : background,
        minWidth: 0,
        overflow: "hidden",
        ...getSIBoxBorderStyle(!!marked, baseBorderColor),
        fontFamily: FONT,
        fontSize: "0.98vw",
        // On the strip colour, follow the strip's own text colour to stay readable.
        color: showOwner ? "inherit" : COLOR_SI_LABEL,
        cursor: assumePending ? "wait" : isClickable ? "pointer" : "default",
      }}
      onClick={isClickable ? handleClick : undefined}
    >
      {showOwner ? ownerLabel : normalLabel}
    </div>
  );
}
