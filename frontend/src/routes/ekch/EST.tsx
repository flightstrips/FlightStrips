import { useEffect, useMemo, useReducer, useRef, useState } from "react";

import { Bay, type FrontendStrip } from "@/api/models";
import FlightPlanDialog from "@/components/FlightPlanDialog";
import { ValidationStatusDialog } from "@/components/strip/ValidationStatusDialog";
import { isPdcValidationActive } from "@/lib/validation-status";
import EstDeIceDialog from "@/components/est/EstDeIceDialog";
import EstStandCell from "@/components/est/EstStandCell";
import EstStandMenu, { type EstMenuAnchor } from "@/components/est/EstStandMenu";
import EstStandStatusDialog from "@/components/est/EstStandStatusDialog";
import EstViewButtons from "@/components/est/EstViewButtons";
import { ApronTaxiMapDialog } from "@/components/map-dialogs/ApronTaxiMapDialog";
import { PushbackMapDialog } from "@/components/map-dialogs/PushbackMapDialog";
import { extraTextStation, isTextPilot } from "@/lib/text-pilot";
import { StripListPopup } from "@/components/StripListPopup.tsx";
import { plannedDepartureSortModes } from "@/lib/stripSortModes";
import { isActiveStripTransfer } from "@/components/strip/shared";
import { getEstDepartureTransferTarget, isEstDepartureTransferActive, isEstDepartureTransferred } from "@/components/est/transferState";
import { deriveEstStandBlocking } from "@/components/est/standBlocking";
import { deriveEstStandDisplay } from "@/components/est/standDisplay";
import {
  EST_BOARD_HEIGHT,
  EST_BOARD_WIDTH,
  getEstBackgroundBoxesForView,
  getEstStandsForView,
  parseTimestampMs,
  type EstView,
} from "@/components/est/metadata";
import { useAirport, useMarkArmed, useMyPosition, useSelectStrip, useSelectedCallsign, useWebSocketStore, useSatEnabled, useStandAssignments, useStandBlocks, useOccupyStand, useVacateStand, useStripTransfers } from "@/store/store-hooks.ts";

const PAGE_BG = "bg-bay-est";
const COLOR_LABEL_DEFAULT = "#202020";

type ActionOverride = {
  callsign: string;
  blinking: boolean;
};

type StandDialogTarget = {
  callsign: string;
  stand: string;
};

type ActionOverrideMap = Record<string, ActionOverride>;

type ActionOverrideAction =
  | { type: "set"; stand: string; override: ActionOverride }
  | { type: "prune"; occupancy: Record<string, string> };

interface CtotState {
  previous: Record<string, string>;
  flags: Record<string, boolean>;
}

function ctotReducer(state: CtotState, strips: FrontendStrip[]): CtotState {
  const nextPrevious: Record<string, string> = {};
  const nextFlags: Record<string, boolean> = {};

  for (const strip of strips) {
    const previousCtot = state.previous[strip.callsign] ?? "";
    const previousFlag = state.flags[strip.callsign] ?? false;

    nextPrevious[strip.callsign] = strip.ctot;

    if (!strip.ctot) {
      nextFlags[strip.callsign] = false;
      continue;
    }

    if (previousCtot && strip.ctot !== previousCtot) {
      const currentMs = parseTimestampMs(strip.ctot);
      const previousMs = parseTimestampMs(previousCtot);
      nextFlags[strip.callsign] =
        currentMs !== null && previousMs !== null ? currentMs < previousMs : false;
      continue;
    }

    nextFlags[strip.callsign] = previousFlag;
  }

  return {
    previous: nextPrevious,
    flags: nextFlags,
  };
}

function actionOverrideReducer(state: ActionOverrideMap, action: ActionOverrideAction): ActionOverrideMap {
  if (action.type === "set") {
    return {
      ...state,
      [action.stand]: action.override,
    };
  }

  const next = { ...state };

  for (const [stand, override] of Object.entries(state)) {
    if (action.occupancy[stand] !== override.callsign) {
      delete next[stand];
    }
  }

  return next;
}

function toMenuAnchor(element: HTMLButtonElement): EstMenuAnchor {
  const rect = element.getBoundingClientRect();

  return {
    top: rect.top,
    left: rect.left,
    right: rect.right,
    bottom: rect.bottom,
  };
}

export default function EST() {
  const strips = useWebSocketStore((state) => state.strips);
  const move = useWebSocketStore((state) => state.move);
  const pickupStrip = useWebSocketStore((state) => state.pickupStrip);
  const cdmDeicePlatformUpdate = useWebSocketStore((state) => state.cdmDeicePlatformUpdate);
  const startRequestAndTransfer = useWebSocketStore((state) => state.startRequestAndTransfer);
  const prepareStartRequestTransfer = useWebSocketStore((state) => state.prepareStartRequestTransfer);
  const assumeStripAndWait = useWebSocketStore((state) => state.assumeStripAndWait);
  const controllers = useWebSocketStore((state) => state.controllers);
  const openTextPilotMenu = useWebSocketStore((state) => state.openTextPilotMenu);
  const setStartReq = useWebSocketStore((state) => state.setStartReq);
  const toggleMarked = useWebSocketStore((state) => state.toggleMarked);
  const updateStrip = useWebSocketStore((state) => state.updateStrip);
  const airport = useAirport();
  const myPosition = useMyPosition();
  const markArmed = useMarkArmed();
  const selectedCallsign = useSelectedCallsign();
  const selectStrip = useSelectStrip();
  const satEnabled = useSatEnabled();
  const standBlocks = useStandBlocks();
  const standAssignments = useStandAssignments();
  const standArrivalRestrictions = useWebSocketStore((state) => state.standArrivalRestrictions);
  const occupyStand = useOccupyStand();
  const vacateStand = useVacateStand();
  const stripTransfers = useStripTransfers();

  const [menuState, setMenuState] = useState<{ stand: string; anchor: EstMenuAnchor } | null>(null);
  const [statusStand, setStatusStand] = useState<string | null>(null);
  const [statusAnchor, setStatusAnchor] = useState<EstMenuAnchor | null>(null);
  const [plannedDepStand, setPlannedDepStand] = useState<string | null>(null);
  const departureStrips = useMemo(
    () => strips.filter((strip) => strip.origin === airport),
    [strips, airport],
  );
  const [deIceOpen, setDeIceOpen] = useState(false);
  const [pushbackTarget, setPushbackTarget] = useState<StandDialogTarget | null>(null);
  const [apronTaxiTarget, setApronTaxiTarget] = useState<StandDialogTarget | null>(null);
  const [flightPlanCallsign, setFlightPlanCallsign] = useState<string | null>(null);
  const [validationCallsign, setValidationCallsign] = useState<string | null>(null);
  const [blockedStands, setBlockedStands] = useState<Record<string, true>>({});
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [boardScale, setBoardScale] = useState(1);
  const [boardView, setBoardView] = useState<EstView>("MAIN");
  const [ctotState, updateCtotState] = useReducer(ctotReducer, {
    previous: {},
    flags: {},
  });
  const [actionOverrides, updateActionOverrides] = useReducer(actionOverrideReducer, {});
  const [startTransferPending, setStartTransferPending] = useState(false);
  const boardFrameRef = useRef<HTMLDivElement>(null);
  // Identifies the latest stand action, so a request resolving after it was dismissed opens nothing.
  const standActionRef = useRef(0);

  useEffect(() => () => {
    standActionRef.current += 1;
  }, []);

  useEffect(() => {
    const intervalId = window.setInterval(() => setNowMs(Date.now()), 30_000);
    return () => window.clearInterval(intervalId);
  }, []);

  useEffect(() => {
    const element = boardFrameRef.current;

    if (!element) {
      return undefined;
    }

    const updateScale = () => {
      const { width, height } = element.getBoundingClientRect();
      if (!width || !height) {
        return;
      }

      setBoardScale(Math.min(width / EST_BOARD_WIDTH, height / EST_BOARD_HEIGHT));
    };

    updateScale();

    const observer = new ResizeObserver(updateScale);
    observer.observe(element);
    window.addEventListener("resize", updateScale);

    return () => {
      observer.disconnect();
      window.removeEventListener("resize", updateScale);
    };
  }, []);

  useEffect(() => {
    updateCtotState(strips);
  }, [strips]);

  const standDisplay = useMemo(
    () => deriveEstStandDisplay(strips, standAssignments, satEnabled),
    [satEnabled, standAssignments, strips],
  );
  const stripByStand = standDisplay.stripsByStand;

  const standOccupancy = useMemo(
    () => Object.fromEntries([...stripByStand.entries()].map(([stand, strip]) => [stand, strip.callsign])),
    [stripByStand],
  );

  const satStandBlocking = useMemo(
    () => deriveEstStandBlocking(standAssignments, standBlocks, standArrivalRestrictions),
    [standAssignments, standBlocks, standArrivalRestrictions],
  );
  const defaultStandBlocking = useMemo(
    () => deriveEstStandBlocking([], [], standArrivalRestrictions),
    [standArrivalRestrictions],
  );
  const blockedStandsDerived = satEnabled
    ? satStandBlocking.blocked
    : { ...blockedStands, ...defaultStandBlocking.blocked };
  const standBlockReasons = satEnabled ? satStandBlocking.reasons : defaultStandBlocking.reasons;

  useEffect(() => {
    updateActionOverrides({ type: "prune", occupancy: standOccupancy });
  }, [standOccupancy]);

  const menuStrip = menuState ? stripByStand.get(menuState.stand) : undefined;
  const statusStrip = statusStand ? stripByStand.get(statusStand) : undefined;
  const validationStatus = validationCallsign
    ? strips.find((strip) => strip.callsign === validationCallsign)?.validation_status
    : undefined;
  const activePdcValidation = isPdcValidationActive(validationStatus) ? validationStatus : undefined;
  // Forget a resolved validation, so a later one does not reopen the window by itself.
  if (validationCallsign && !activePdcValidation) {
    setValidationCallsign(null);
  }
  // The validation blocks the menu's actions, so close it and let the flashing stand be clicked.
  if (menuState && isPdcValidationActive(menuStrip?.validation_status)) {
    setMenuState(null);
    setDeIceOpen(false);
  }
  const visibleStands = useMemo(() => getEstStandsForView(boardView), [boardView]);

  function beginStandAction() {
    standActionRef.current += 1;
    const action = standActionRef.current;
    return () => standActionRef.current === action;
  }

  function dismissStandAction() {
    standActionRef.current += 1;
  }

  function closeMenu() {
    dismissStandAction();
    setMenuState(null);
    setDeIceOpen(false);
  }

  function closeAllOverlays() {
    dismissStandAction();
    setMenuState(null);
    setStatusStand(null);
    setStatusAnchor(null);
    setDeIceOpen(false);
    setPushbackTarget(null);
    setApronTaxiTarget(null);
    setFlightPlanCallsign(null);
    setValidationCallsign(null);
  }

  function handleBoardViewChange(nextView: EstView) {
    closeAllOverlays();
    setBoardView(nextView);
  }

  function setActionState(stand: string, strip: Pick<FrontendStrip, "callsign">, blinking = false) {
    updateActionOverrides({
      type: "set",
      stand,
      override: {
        callsign: strip.callsign,
        blinking,
      },
    });
  }

  function clearBlockedStand(stand: string) {
    if (satEnabled) {
      const block = standBlocks.find((candidate) =>
        candidate.stand === stand &&
        candidate.block_type === "MANUAL" &&
        candidate.created_by?.toUpperCase() === myPosition.toUpperCase() &&
        candidate.id !== undefined &&
        candidate.version !== undefined
      );
      if (block?.id !== undefined && block.version !== undefined) vacateStand(stand, block.id, block.version);
    } else {
      setBlockedStands((current) => {
        const next = { ...current };
        delete next[stand];
        return next;
      });
    }
  }

  function handleStandClick(stand: string, strip: FrontendStrip | undefined, element: HTMLButtonElement) {
    dismissStandAction();

    if (!strip) {
      setStatusStand(stand);
      setStatusAnchor(toMenuAnchor(element));
      setMenuState(null);
      return;
    }

    if (markArmed) {
      toggleMarked(strip.callsign, !strip.marked);
      setMenuState(null);
      setStatusStand(null);
      setStatusAnchor(null);
      setDeIceOpen(false);
      return;
    }

    if (isActiveStripTransfer(stripTransfers[strip.callsign])) {
      setMenuState(null);
      return;
    }

    if (isPdcValidationActive(strip.validation_status)) {
      closeAllOverlays();
      setValidationCallsign(strip.callsign);
      return;
    }

    if (selectedCallsign !== strip.callsign) {
      selectStrip(strip.callsign);
    }

    setMenuState({ stand, anchor: toMenuAnchor(element) });
    setStatusStand(null);
    setStatusAnchor(null);
    setDeIceOpen(false);
  }

  async function handleStartTransfer() {
    if (!menuStrip || !menuState) {
      return;
    }

    const { stand } = menuState;
    const strip = menuStrip;
    const isCurrent = beginStandAction();
    setStartTransferPending(true);
    try {
      if (isTextPilot(strip)) {
        // The SI message is the last contact with a text pilot, so the transfer is sent with it.
        const target = await prepareStartRequestTransfer(strip.callsign);
        if (!target || !isCurrent()) {
          return;
        }
        closeMenu();
        openTextPilotMenu({
          callsign: strip.callsign,
          variant: "si",
          initialSelected: [`freq:${target}`],
          extraStation: extraTextStation(target, controllers),
          startRequestTransfer: true,
          onSubmitted: () => setActionState(stand, strip),
        });
        return;
      }
      if (await startRequestAndTransfer(strip.callsign)) {
        setActionState(stand, strip);
        // The transfer is sent either way, but a newer menu must stay open.
        if (isCurrent()) {
          closeMenu();
        }
      }
    } finally {
      setStartTransferPending(false);
    }
  }

  function handleStartRequest() {
    if (!menuStrip || !menuState) {
      return;
    }

    setStartReq(menuStrip.callsign, !menuStrip.start_req);
    closeMenu();
  }

  // Text pilots are moved by the message's actions once it is sent, so the strip is only assumed here
  // and the stand is highlighted by the map once the instruction is submitted.
  async function assumeTextPilot(strip: FrontendStrip, stand: string, openMap: (target: StandDialogTarget) => void) {
    closeMenu();
    const isCurrent = beginStandAction();
    if (!(await assumeStripAndWait(strip.callsign)) || !isCurrent()) {
      return;
    }
    openMap({ callsign: strip.callsign, stand });
  }

  function handlePush() {
    if (!menuStrip || !menuState) {
      return;
    }
    if (isActiveStripTransfer(stripTransfers[menuStrip.callsign])) {
      closeMenu();
      return;
    }
    if (isTextPilot(menuStrip)) {
      void assumeTextPilot(menuStrip, menuState.stand, setPushbackTarget);
      return;
    }

    setActionState(menuState.stand, menuStrip);
    pickupStrip(menuStrip.callsign, Bay.Push);
    setPushbackTarget({ callsign: menuStrip.callsign, stand: menuState.stand });
    closeMenu();
  }

  function handleTaxi() {
    if (!menuStrip || !menuState) {
      return;
    }
    if (isActiveStripTransfer(stripTransfers[menuStrip.callsign])) {
      closeMenu();
      return;
    }
    if (isTextPilot(menuStrip)) {
      void assumeTextPilot(menuStrip, menuState.stand, setApronTaxiTarget);
      return;
    }

    setActionState(menuState.stand, menuStrip);
    pickupStrip(menuStrip.callsign, Bay.Taxi);
    closeMenu();
  }

  function handleToggleMarked() {
    if (!menuStrip) {
      return;
    }

    toggleMarked(menuStrip.callsign, !menuStrip.marked);
    closeMenu();
  }

  function handleOpenFlightPlan() {
    if (!menuStrip) {
      return;
    }

    setFlightPlanCallsign(menuStrip.callsign);
  }

  function handleStandOccupied() {
    if (!statusStand) {
      return;
    }

    if (satEnabled) {
      occupyStand(statusStand);
    } else {
      setBlockedStands((current) => ({ ...current, [statusStand]: true }));
    }
    setStatusStand(null);
  }

  function handleStandVacant() {
    if (!statusStand) {
      return;
    }

    if (statusStrip) {
      move(statusStrip.callsign, Bay.Hidden, false, true);
    }

    if (satEnabled) {
      const block = standBlocks.find((candidate) =>
        candidate.stand === statusStand &&
        candidate.block_type === "MANUAL" &&
        candidate.created_by?.toUpperCase() === myPosition.toUpperCase() &&
        candidate.id !== undefined &&
        candidate.version !== undefined
      );
      if (block?.id !== undefined && block.version !== undefined) vacateStand(statusStand, block.id, block.version);
    } else {
      clearBlockedStand(statusStand);
    }
    setStatusStand(null);
    closeMenu();
  }

  function handleCleared() {
    if (!statusStand || statusStrip?.bay !== Bay.NotCleared) {
      return;
    }

    move(statusStrip.callsign, Bay.Cleared, true);
    setStatusStand(null);
  }

  function handleClearFpl() {
    if (!statusStand || !statusStrip) {
      return;
    }

    move(statusStrip.callsign, Bay.Hidden, false, true);
    setStatusStand(null);
    closeMenu();
  }

  function handlePlannedDeparture() {
    if (!statusStand) {
      return;
    }

    if (!statusStrip) {
      setPlannedDepStand(statusStand);
      setStatusStand(null);
      setStatusAnchor(null);
      return;
    }

    if (statusStrip.bay !== Bay.Cleared) {
      return;
    }

    move(statusStrip.callsign, Bay.NotCleared);
    setStatusStand(null);
  }

  function handleSelectDeIcePlatform(platform: string) {
    if (!menuStrip) {
      return;
    }

    cdmDeicePlatformUpdate(menuStrip.callsign, platform);
  }

  function handleEraseDeIcePlatform() {
    if (!menuStrip) {
      return;
    }

    cdmDeicePlatformUpdate(menuStrip.callsign, "");
  }

  return (
    <div className={`h-[95.28dvh] w-full overflow-hidden ${PAGE_BG} px-2 py-1`}>
      <div ref={boardFrameRef} className="relative h-full w-full overflow-hidden">
        <div
          className="absolute left-1/2 top-1/2"
          style={{
            width: EST_BOARD_WIDTH * boardScale,
            height: EST_BOARD_HEIGHT * boardScale,
            transform: "translate(-50%, -50%)",
          }}
        >
          <div
            className="relative origin-top-left"
            style={{
              width: EST_BOARD_WIDTH,
              height: EST_BOARD_HEIGHT,
              transform: `scale(${boardScale})`,
            }}
          >
            {getEstBackgroundBoxesForView(boardView).map((box) => (
              <div
                key={`${box.x}-${box.y}-${box.width}-${box.height}`}
                className="absolute flex items-center justify-center font-bold"
                style={{
                  left: box.x,
                  top: box.y,
                  width: box.width,
                  height: box.height,
                  borderRadius: box.radius ?? 0,
                  backgroundColor: box.fill,
                  color: box.labelColor ?? COLOR_LABEL_DEFAULT,
                  fontSize: box.label ? 32 : undefined,
                }}
                >
                  {box.label}
                </div>
              ))}

            <EstViewButtons view={boardView} onViewChange={handleBoardViewChange} />

            {visibleStands.map((stand) => {
              const strip = stripByStand.get(stand.label);
              const actionOverride = strip ? actionOverrides[stand.label] : undefined;
              const actionActive = !!actionOverride && !!strip && actionOverride.callsign === strip.callsign;
              const startReqActive = !!strip?.start_req;

              return (
                <EstStandCell
                  key={stand.label}
                  stand={stand}
                  strip={strip}
                  plannedArrival={standDisplay.plannedArrivalsByStand.get(stand.label)}
                  selected={!!strip && selectedCallsign === strip.callsign}
                  blocked={!!blockedStandsDerived[stand.label]}
                  blockReason={standBlockReasons[stand.label]}
                  actionActive={actionActive}
                  blinking={actionActive ? actionOverride.blinking : false}
                  startReqActive={startReqActive}
                  departureTransferActive={isEstDepartureTransferActive(
                    strip ? stripTransfers[strip.callsign] : undefined,
                    myPosition,
                    getEstDepartureTransferTarget(strip, myPosition),
                  )}
                  departureTransferred={isEstDepartureTransferred(strip, myPosition)}
                  ctotImproved={strip ? !!ctotState.flags[strip.callsign] : false}
                  nowMs={nowMs}
                  containerStyle={{
                    position: "absolute",
                    left: stand.left,
                    top: stand.top,
                  }}
                  onClick={handleStandClick}
                />
              );
            })}
          </div>
        </div>
      </div>

      {menuState && menuStrip && (
        <EstStandMenu
          open
          anchor={menuState.anchor}
          strip={menuStrip}
          departureTransferred={menuStrip.origin === airport && isEstDepartureTransferred(menuStrip, myPosition)}
          onClose={closeMenu}
          onStartTransfer={handleStartTransfer}
          startTransferDisabled={startTransferPending}
          onStartRequest={handleStartRequest}
          onPush={handlePush}
          onTaxi={handleTaxi}
          onOpenDeIce={() => setDeIceOpen(true)}
          onOpenFlightPlan={handleOpenFlightPlan}
          onToggleMarked={handleToggleMarked}
          onOpenStandStatus={() => {
            setStatusStand(menuState.stand);
            setStatusAnchor(menuState.anchor);
          }}
        />
      )}

      {statusStand && (
        <EstStandStatusDialog
          key={statusStand}
          open
          stand={statusStand}
          anchor={statusAnchor}
          strip={statusStrip}
          blocked={!statusStrip && !!blockedStandsDerived[statusStand]}
          onClose={() => {
            setStatusStand(null);
            setStatusAnchor(null);
          }}
          onOccupied={handleStandOccupied}
          onVacant={handleStandVacant}
          onCleared={handleCleared}
          onClearFpl={handleClearFpl}
          onPlannedDeparture={handlePlannedDeparture}
        />
      )}

      {plannedDepStand && (
        <StripListPopup
          title="PLANNED DEP"
          rowHalfStripVariant="LOCKED-DEP"
          allowClearanceFromPlannedDepartures
          strips={departureStrips}
          sortModes={plannedDepartureSortModes}
          onRowClick={(strip) => {
            updateStrip(strip.callsign, { stand: plannedDepStand });
            setPlannedDepStand(null);
          }}
          onDismiss={() => setPlannedDepStand(null)}
          myPosition={myPosition}
        />
      )}

      <EstDeIceDialog
        open={deIceOpen}
        strip={menuStrip}
        selectedPlatform={menuStrip?.deice_platform}
        onOpenChange={(next) => {
          if (next) {
            setDeIceOpen(true);
            return;
          }

          setDeIceOpen(false);
        }}
        onSelectPlatform={handleSelectDeIcePlatform}
        onErase={handleEraseDeIcePlatform}
      />

      <PushbackMapDialog
        open={!!pushbackTarget}
        onOpenChange={(open) => {
          if (!open) {
            setPushbackTarget(null);
          }
        }}
        onStripMoved={() => {
          if (pushbackTarget) {
            setActionState(pushbackTarget.stand, pushbackTarget);
          }
        }}
        callsign={pushbackTarget?.callsign ?? ""}
        initialReleasePoint={strips.find((strip) => strip.callsign === pushbackTarget?.callsign)?.release_point}
      />

      <ApronTaxiMapDialog
        open={!!apronTaxiTarget}
        onOpenChange={(open) => {
          if (!open) {
            setApronTaxiTarget(null);
          }
        }}
        onStripMoved={() => {
          if (apronTaxiTarget) {
            setActionState(apronTaxiTarget.stand, apronTaxiTarget);
          }
        }}
        callsign={apronTaxiTarget?.callsign ?? ""}
      />

      {validationCallsign && activePdcValidation && (
        <ValidationStatusDialog
          callsign={validationCallsign}
          status={activePdcValidation}
          open
          onOpenChange={(open) => {
            if (!open) {
              setValidationCallsign(null);
            }
          }}
          onOpenFlightPlan={() => setFlightPlanCallsign(validationCallsign)}
        />
      )}

      {flightPlanCallsign && (
        <FlightPlanDialog
          callsign={flightPlanCallsign}
          open={!!flightPlanCallsign}
          onOpenChange={(open) => {
            if (!open) {
              setFlightPlanCallsign(null);
            }
          }}
        />
      )}
    </div>
  );
}
