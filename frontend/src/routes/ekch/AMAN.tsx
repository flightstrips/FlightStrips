import {useCallback, useEffect, useLayoutEffect, useRef, useState} from "react";

import {AMANBoardView} from "@/components/aman/AMANBoard";
import {AMANAircraftBrowser} from "@/components/aman/AMANAircraftBrowser";
import {AMANControls} from "@/components/aman/AMANControls";
import {AMANExcludedFlights} from "@/components/aman/AMANExcludedFlights";
import {AMANInboundDepartures} from "@/components/aman/AMANInboundDepartures";
import {AMANCdmNonCompliance} from "@/components/aman/AMANCdmNonCompliance";
import {AMANCoordinationInbox} from "@/components/aman/AMANCoordinationInbox";
import {AMANCoordinationRequestDialog} from "@/components/aman/AMANCoordinationRequestDialog";
import {AMANFlightDetailDialog} from "@/components/aman/AMANFlightDetailDialog";
import {AMANWakeSpacingDialog} from "@/components/aman/AMANWakeSpacingDialog";
import {AMANRunwayManagement, type RunwayContext} from "@/components/aman/AMANRunwayManagement";
import {AMANQuickGapDialog} from "@/components/aman/AMANQuickGapDialog";
import {AMANInsertBehindDialog} from "@/components/aman/AMANInsertBehindDialog";
import {AMANSendHoldingEATDialog} from "@/components/aman/AMANSendHoldingEATDialog";
import {AMANUnslottedFlights} from "@/components/aman/AMANUnslottedFlights";
import {AMANSwapDialog} from "@/components/aman/AMANSwapDialog";
import {AMANWorkspaceShell} from "@/components/aman/AMANWorkspaceShell";
import {AMANSettingsPanel} from "@/components/aman/AMANSettingsPanel";
import {AMANWarningPanel, type AMANWarningFlightNavigation} from "@/components/aman/AMANWarningPanel";
import {TMTHoldingGraph} from "@/components/aman/TMTHoldingGraph";
import {TMTTrafficPrediction} from "@/components/aman/TMTTrafficPrediction";
import {type AMANState, canInsertAMANFlight, getAMANSwapBlockReason, getAMANMutationBlockReason, holdingEAT, isExcludedAMANFlight, isUnslottedAMANFlight} from "@/api/aman";
import {membershipKey} from "@/api/sessions";
import {markAMANStateReceived, measureAMANStatePaint} from "@/lib/aman-performance";
import {useWebSocketStore} from "@/store/store-hooks";
import {EKCH_STAR_FAMILY_HOLDING, EKCH_TMT_HOLDING_ORDER, holdingsForFamilies} from "@/config/aman";
import {AMANHoldingSequenceList} from "@/components/aman/AMANHoldingSequenceList";
import {operationalMarkerTimestamp, orderAMANFlights, participatesInTimeline, unreliablePredictionCallsigns} from "@/components/aman/presentation";
import {Dialog, DialogContent, DialogTitle} from "@/components/ui/dialog";
import {placeFlightMenu} from "@/components/aman/flightMenuPlacement";
import {cn} from "@/lib/utils";

function holdingEATForMessage(state: AMANState | null, callsign: string | null) {
  if (!state || !callsign) return null;
  const entry = state.holding_information?.find(item => item.callsign === callsign);
  // A clearance takes precedence even when its EAT is unavailable or stale.
  if (entry) return entry;

  const flight = state.flights.find(item => item.callsign === callsign);
  if (!flight?.holding_fix || !flight.approach_release_time || !participatesInTimeline(flight)) return null;
  if (unreliablePredictionCallsigns([flight], state.warnings).has(callsign)) return null;
  return {callsign, holding: flight.holding_fix, eat: flight.approach_release_time, feeder_eat: flight.feeder_eat, source_status: flight.data_status};
}

export default function AMAN() {
  const boardContext = useWebSocketStore(s => s.boardContext);
  const inboundDepartures = useWebSocketStore((value) => value.inboundDepartures);
  const state = useWebSocketStore((value) => value.amanState);
  const presentationStatus = useWebSocketStore((value) => value.amanPresentationStatus);
  const error = useWebSocketStore((value) => value.amanError);
  const connectionState = useWebSocketStore((value) => value.amanConnectionState);
  const awaitingSnapshot = useWebSocketStore((value) => value.amanAwaitingSnapshot);
  const hasFMPAuthority = useWebSocketStore((value) => value.amanFMPAuthority);
  const controllerSequencingFamilies = useWebSocketStore((value) => value.amanForcedFMP?.controller_sequencing_families);
  const warnings = useWebSocketStore((value) => value.amanWarnings);
  const transitionAltitude = useWebSocketStore((value) => value.transitionAltitude);
  const readOnly = useWebSocketStore((value) => value.readOnly);
  const ownPluginReady = useWebSocketStore((value) => value.ownPluginReady);
  const reconciling = useWebSocketStore((value) => value.reconciling);
  const pendingCommands = useWebSocketStore((value) => value.amanPendingCommands);
  const commandRejections = useWebSocketStore((value) => value.amanCommandRejections);
  const sendCommand = useWebSocketStore((value) => value.sendAMANCommand);
  const selectedCallsign = useWebSocketStore(value => value.amanSelectedCallsign);
  const euroScopeSelectionGeneration = useWebSocketStore(value => value.amanEuroScopeSelectionGeneration);
  const setSelectedCallsign = useWebSocketStore(value => value.selectAMANFlight);
  const [dialogCallsign, setDialogCallsign] = useState<string | null>(null);
  const [flightDetail, setFlightDetail] = useState<{action: "none" | "all" | "missed" | "remove"; restoreFocus?: () => void} | null>(null);
  const [flightActionsOpen, setFlightActionsOpen] = useState(false);
  const [sendHoldingEATCallsign, setSendHoldingEATCallsign] = useState<string | null>(null);
  const [flightActionsSelectionGeneration, setFlightActionsSelectionGeneration] = useState(euroScopeSelectionGeneration);
  // Where the flight menu opens: over the clicked callsign, kept on screen once measured.
  const [flightActionsAnchor, setFlightActionsAnchor] = useState<{left: number; top: number} | null>(null);
  const [flightActionsSize, setFlightActionsSize] = useState<{width: number; height: number} | null>(null);
  const openFlightActions = (callsign: string, anchor?: HTMLElement) => {
    const rect = anchor?.getBoundingClientRect();
    setFlightActionsAnchor(rect ? {left: rect.left, top: rect.top} : null);
    setFlightActionsSize(null);
    setFlightActionsSelectionGeneration(euroScopeSelectionGeneration);
    setDialogCallsign(callsign);
    setFlightActionsOpen(true);
  };
  // The menu is re-measured whenever its content changes size, and placed
  // against the current viewport, so it stays on screen while it is open.
  const measureFlightActions = useCallback((node: HTMLDivElement | null) => {
    if (node === null) return;
    const measure = () => setFlightActionsSize({width: node.offsetWidth, height: node.offsetHeight});
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  const [viewport, setViewport] = useState(() => ({width: window.innerWidth, height: window.innerHeight}));
  useEffect(() => {
    const onResize = () => setViewport({width: window.innerWidth, height: window.innerHeight});
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);
  const flightActionsPlacement = flightActionsAnchor === null ? null
    : placeFlightMenu(flightActionsAnchor, flightActionsSize, viewport);
  const [coordinationOpen, setCoordinationOpen] = useState(false);
  const [coordinationCommandID, setCoordinationCommandID] = useState<string | null>(null);
  const [recomputeCommandID, setRecomputeCommandID] = useState<string | null>(null);
  const [missedApproachCommandID, setMissedApproachCommandID] = useState<string | null>(null);
  const [decisionCommandID, setDecisionCommandID] = useState<string | null>(null);
  const [removalCommandID, setRemovalCommandID] = useState<string | null>(null);
  const [controlsOpen, setControlsOpen] = useState(false);
  const [browserOpen, setBrowserOpen] = useState(false);
  const [wakeOpen, setWakeOpen] = useState(false);
  const [runwayContext, setRunwayContext] = useState<RunwayContext | null>(null);
  const [quickGapOpen, setQuickGapOpen] = useState(false);
  const [insertCallsign, setInsertCallsign] = useState<string | null>(null);
  const insertFlight = state?.flights.find(flight => flight.callsign === insertCallsign);
  const [swapOpen, setSwapOpen] = useState(false);
  const [swapCommandID, setSwapCommandID] = useState<string | null>(null);
  const [focusedRunwayGroupID, setFocusedRunwayGroupID] = useState<string | null>(null);
  const [tmtTab, setTmtTab] = useState("holdings");
  const [boardViewState, setBoardViewState] = useState<{view: "holds" | "runway" | "acc"; starFamilies: string[]}>({view: "holds", starFamilies: []});
  const accActive = boardViewState.view === "acc";
  const visibleHoldings = accActive ? holdingsForFamilies(boardViewState.starFamilies) : EKCH_TMT_HOLDING_ORDER;
  const accCompactHoldingCount = accActive && boardViewState.starFamilies.length > 0 && boardViewState.starFamilies.length <= 2 && visibleHoldings.length > 0
    ? visibleHoldings.length
    : undefined;
  const stateAtMount = useRef(state);

  // Menu highlighting is temporary. A newer EuroScope selection takes precedence.
  const highlightedCallsign = flightActionsOpen && flightActionsSelectionGeneration === euroScopeSelectionGeneration
    ? dialogCallsign
    : selectedCallsign;
  const effectiveSelectedCallsign = state?.flights.some((flight) => flight.callsign === highlightedCallsign)
    || state?.holding_information?.some((entry) => entry.callsign === highlightedCallsign)
    ? highlightedCallsign
    : null;
  const dialogFlight = state?.flights.find((flight) => flight.callsign === dialogCallsign) ?? null;
  const holdingInformation = state?.holding_information ?? [];
  const dialogHolding = holdingEATForMessage(state, sendHoldingEATCallsign ?? dialogCallsign);
  const crossing = dialogHolding && holdingEAT(dialogHolding);
  const eatTime = crossing && new Date(crossing.time);
  const holdingEATMessage = dialogHolding && crossing && eatTime && Number.isFinite(eatTime.valueOf())
    ? `${dialogHolding.callsign} EAT ${eatTime.toISOString().slice(11, 16).replace(":", "")}Z AT ${crossing.fix}`
    : null;
  const sendEATBlockReason = holdingEATMessage === null ? "No calculated holding EAT is available."
    : connectionState !== "connected" || awaitingSnapshot || dialogHolding?.source_status !== "fresh" ? "Live holding data is unavailable."
    : !state?.authoritative || state.effective_mode !== "authoritative" ? "The AMAN timeline is not authoritative."
    : !state.technical_health.ready ? "The AMAN timeline is not ready."
    : readOnly || !ownPluginReady || reconciling ? "A writable FlightStrips session with EuroScope connected is required."
    : null;
  const tmtTabs = [
    {id: "holdings", label: "Holdings"},
    {id: "warnings", label: `Warnings (${warnings.items.length})`},
    {id: "settings", label: "Settings"},
    {id: "unslotted", label: `Without slots (${state?.flights.filter(isUnslottedAMANFlight).length ?? 0})`},
    {id: "excluded", label: `Excluded (${state?.flights.filter(isExcludedAMANFlight).length ?? 0})`},
    {id: "ctot", label: `CTOT (${inboundDepartures?.ctot_flights?.length ?? 0})`},
    ...(!hasFMPAuthority ? [{id: "coordination", label: `Coordination (${state?.coordination_requests?.filter(request => request.state === "pending").length ?? 0})`}] : []),
  ];
  const activeTmtTab = accActive || !tmtTabs.some(tab => tab.id === tmtTab) ? "holdings" : tmtTab;
  const mutationBlockReason = getAMANMutationBlockReason({state, connection_state: connectionState, read_only: readOnly, has_fmp_authority: hasFMPAuthority});
  const sequencingFamilies = new Set(controllerSequencingFamilies);
  const canSequence = (flight: typeof dialogFlight | undefined) => accActive && flight?.star_family != null && sequencingFamilies.has(flight.star_family);
  const sequenceBlockFor = (flight: typeof dialogFlight | undefined) => canSequence(flight)
    ? getAMANMutationBlockReason({state, connection_state: connectionState, read_only: readOnly, has_fmp_authority: true})
    : mutationBlockReason;
  function openRunway(tab: RunwayContext["tab"]) {
    setRunwayContext({tab, callsign: dialogFlight?.callsign, runway: dialogFlight?.slot?.runway_group_id ?? dialogFlight?.runway_group_id ?? undefined});
  }
  const sequenceBlockReason = sequenceBlockFor(dialogFlight);
  const managementProps = state && {
    state, pending: pendingCommands, rejections: commandRejections, onCommand: sendCommand,
    block: awaitingSnapshot || reconciling ? "not_ready" as const : mutationBlockReason,
  };
  const swapBlockReason = getAMANSwapBlockReason(dialogFlight, sequenceBlockReason);
  const recomputePending = Object.values(pendingCommands).some(command => command.type === "aman.recompute_flight" && command.callsign === dialogCallsign);
  const recomputeDisabled = mutationBlockReason !== null || dialogFlight === null;
  const recomputeFlight = () => {
    if (recomputeDisabled || recomputePending || dialogCallsign === null) return;
    setRecomputeCommandID(sendCommand({type: "aman.recompute_flight", callsign: dialogCallsign}));
  };

  const openFlightDetails = (callsign: string, restoreFocus?: () => void) => {
    setSelectedCallsign(callsign);
    setDialogCallsign(callsign);
    setRecomputeCommandID(null);
    setMissedApproachCommandID(null);
    setRemovalCommandID(null);
    setFlightDetail({action: "all", restoreFocus});
  };

  const navigateToWarningFlight = (callsign: string, restoreFocus: () => void): AMANWarningFlightNavigation => {
    const flight = state?.flights.find((flight) => flight.callsign === callsign);
    if (!flight) return "unavailable";
    if (unreliablePredictionCallsigns(state?.flights, state?.warnings).has(callsign) || operationalMarkerTimestamp(flight) === null) {
      openFlightDetails(callsign, restoreFocus);
      return "details";
    }
    setSelectedCallsign(callsign);
    return "selected";
  };

  const dialogBoardIdentity = JSON.stringify(boardContext);
  const holdingEATBoardIdentity = boardContext ? membershipKey(boardContext) : null;
  useEffect(() => {
    setDialogCallsign(null);
    setControlsOpen(false);
    setBrowserOpen(false);
    setRunwayContext(null);
    setWakeOpen(false);
    setFlightActionsOpen(false);
    setFlightDetail(null);
    setCoordinationOpen(false);
    setQuickGapOpen(false);
    setSwapOpen(false);
    setInsertCallsign(null);
  }, [dialogBoardIdentity, readOnly, state?.session_id]);

  useEffect(() => {
    const openBrowser = (event: KeyboardEvent) => {
      if (event.key !== "/" || event.defaultPrevented || event.ctrlKey || event.altKey || event.metaKey ||
          event.repeat || document.querySelector('[role="dialog"]') ||
          (event.target instanceof HTMLElement && (event.target.isContentEditable || event.target.closest("input,textarea,select")))) return;
      event.preventDefault();
      setBrowserOpen(true);
    };
    if (state) window.addEventListener("keydown", openBrowser);
    return () => window.removeEventListener("keydown", openBrowser);
  }, [state]);

  useEffect(() => {
    setSendHoldingEATCallsign(null);
  }, [holdingEATBoardIdentity]);

  useLayoutEffect(() => {
    if (stateAtMount.current !== null) markAMANStateReceived(stateAtMount.current.revision);
  }, []);

  useEffect(() => {
    if (state === null) return undefined;
    return measureAMANStatePaint(state.revision);
  }, [state]);

  return (
    <>
      <AMANWorkspaceShell
        accCompactHoldingCount={accCompactHoldingCount}
        maestro={(
          <AMANBoardView
            connectionState={connectionState}
            error={error}
            focusedRunwayGroupID={focusedRunwayGroupID}
            onOpenControls={() => { setDialogCallsign(effectiveSelectedCallsign); setControlsOpen(true); }}
            onOpenFlightActions={openFlightActions}
            onOpenFlightDetails={openFlightDetails}
            onViewStateChange={setBoardViewState}
            presentationStatus={presentationStatus}
            selectedCallsign={effectiveSelectedCallsign}
            state={state}
          />
        )}
        tmt={(
          <div className={accActive ? "aman-tmt-dashboard aman-tmt-dashboard-acc" : "aman-tmt-dashboard"}>
            {!accActive && <div className="aman-tmt-traffic">
              {state?.traffic_prediction !== undefined
                ? <TMTTrafficPrediction flights={state?.flights} prediction={state.traffic_prediction} />
                : <section className="aman-tmt-placeholder" aria-label="TMT traffic prediction unavailable"><b>TMT · TRAFFIC PREDICTION</b><span>Prediction data unavailable</span></section>}
            </div>}
            <div aria-label="TMT views" className={accActive ? "hidden" : "my-2 flex flex-wrap gap-1"} role="tablist">
              {tmtTabs.map((tab, index) => <button
                aria-controls={`tmt-${tab.id}-panel`}
                aria-selected={activeTmtTab === tab.id}
                className={`border border-[#777] px-3 py-1 font-display text-xs font-bold text-[#dcdcdc] focus-visible:outline focus-visible:outline-2 focus-visible:outline-white ${activeTmtTab === tab.id ? "bg-[#555355]" : "bg-[#292929]"}`}
                id={`tmt-${tab.id}-tab`}
                key={tab.id}
                onClick={() => setTmtTab(tab.id)}
                onKeyDown={event => {
                  let next: number;
                  if (event.key === "ArrowRight") next = (index + 1) % tmtTabs.length;
                  else if (event.key === "ArrowLeft") next = (index - 1 + tmtTabs.length) % tmtTabs.length;
                  else if (event.key === "Home") next = 0;
                  else if (event.key === "End") next = tmtTabs.length - 1;
                  else return;
                  event.preventDefault();
                  setTmtTab(tmtTabs[next].id);
                  document.getElementById(`tmt-${tmtTabs[next].id}-tab`)?.focus();
                }}
                role="tab"
                tabIndex={activeTmtTab === tab.id ? 0 : -1}
                type="button"
              >{tab.label}</button>)}
            </div>
            {activeTmtTab === "holdings" && <div aria-label="TMT holding workspaces" aria-labelledby="tmt-holdings-tab" className="aman-tmt-holdings" id="tmt-holdings-panel" role="tabpanel" style={{gridTemplateColumns: `repeat(${accCompactHoldingCount ?? (accActive ? Math.max(3, visibleHoldings.length) : Math.max(1, visibleHoldings.length))}, minmax(0, 1fr))`}} tabIndex={0}>
              {visibleHoldings.map((holding) => {
                const graph = <TMTHoldingGraph compact entries={holdingInformation.filter((entry) => entry.holding === holding)} holding={holding} key={holding} onOpenFlightActions={openFlightActions} />;
                if (!accActive) return graph;
                const sequence = orderAMANFlights((state?.flights ?? []).filter((flight) => {
                  const family = flight.star_family ?? flight.feeder ?? flight.star;
                  return family !== null && EKCH_STAR_FAMILY_HOLDING[family.trim().toUpperCase()] === holding
                    && !isExcludedAMANFlight(flight) && flight.lifecycle_state !== "landed" && flight.lifecycle_state !== "removed";
                }));
                return <div className="flex min-h-0 min-w-0 flex-col gap-1" key={holding}>
                  <div className="min-h-0 flex-1">{graph}</div>
                  <AMANHoldingSequenceList disabled={mutationBlockReason !== null} eats={Object.fromEntries(holdingInformation.map((entry) => [entry.callsign, holdingEAT(entry)?.time ?? null]))} flights={sequence} onCommand={sendCommand} transitionAltitude={transitionAltitude} />
                </div>;
              })}
            </div>}
            {activeTmtTab === "coordination" && <div aria-labelledby="tmt-coordination-tab" className="aman-tmt-notices" id="tmt-coordination-panel" role="tabpanel" tabIndex={0}>
              <AMANCoordinationInbox
              canDecide={getAMANMutationBlockReason({state, connection_state: connectionState, read_only: readOnly, has_fmp_authority: true}) === null}
              deciding={decisionCommandID !== null && pendingCommands[decisionCommandID] !== undefined}
              flights={state?.flights ?? []}
              onDecision={(requestID, decision, reason) => setDecisionCommandID(sendCommand({type: `aman.${decision}_coordination_request`, request_id: requestID, ...(reason ? {reason} : {})}))}
              rejection={decisionCommandID ? commandRejections[decisionCommandID]?.message : null}
              requests={state?.coordination_requests ?? []}
              />
            </div>}
            {activeTmtTab === "settings" && <div aria-labelledby="tmt-settings-tab" className="aman-tmt-notices" id="tmt-settings-panel" role="tabpanel" tabIndex={0}>
              <div className="mb-2 flex flex-wrap gap-2 text-sm text-white">
                <button className="rounded border border-slate-400 bg-slate-700 px-3 py-2" disabled={!state} onClick={() => setBrowserOpen(true)}>Aircraft browser <kbd>/</kbd></button>
                <button className="rounded border border-slate-400 bg-slate-700 px-3 py-2" disabled={!state} onClick={() => setRunwayContext({tab:"GAP"})}>Runway management</button>
                {state?.wake_spacing && <button className="rounded border border-slate-400 bg-slate-700 px-3 py-2" onClick={() => setWakeOpen(true)}>WTC spacing</button>}
              </div>
              <AMANSettingsPanel state={state} connectionState={connectionState} hasFMPAuthority={hasFMPAuthority} readOnly={readOnly} pendingCommands={pendingCommands} commandRejections={commandRejections} onCommand={sendCommand} />
            </div>}
            {activeTmtTab === "unslotted" && <div aria-labelledby="tmt-unslotted-tab" id="tmt-unslotted-panel" role="tabpanel" tabIndex={0}>
              <AMANUnslottedFlights flights={state?.flights ?? []} disabled={mutationBlockReason !== null} onInsert={setInsertCallsign} />
            </div>}
            {activeTmtTab === "excluded" && <div aria-labelledby="tmt-excluded-tab" className="aman-tmt-notices" id="tmt-excluded-panel" role="tabpanel" tabIndex={0}>
              <AMANExcludedFlights flights={state?.flights ?? []} disabled={mutationBlockReason !== null} pendingCommands={pendingCommands} commandRejections={commandRejections} onCommand={sendCommand} />
            </div>}
            <div
              aria-labelledby="tmt-ctot-tab"
              className="aman-tmt-notices grid grid-rows-[minmax(0,2fr)_minmax(0,1fr)] gap-1"
              hidden={activeTmtTab !== "ctot"}
              id="tmt-ctot-panel"
              role="tabpanel"
              tabIndex={0}
            >
              {activeTmtTab === "ctot" && <AMANInboundDepartures snapshot={inboundDepartures ?? null} connected={connectionState === "connected"} />}
              <AMANCdmNonCompliance snapshot={inboundDepartures ?? null} connected={connectionState === "connected"} />
            </div>
            {activeTmtTab === "warnings" && <div aria-labelledby="tmt-warnings-tab" className="aman-tmt-notices" id="tmt-warnings-panel" role="tabpanel" tabIndex={0}>
              <AMANWarningPanel
              connectionState={connectionState}
              current={warnings}
              flights={state?.flights}
              onNavigateToFlight={navigateToWarningFlight}
              presentationStatus={presentationStatus}
              />
            </div>}
          </div>
        )}
      />
      {wakeOpen && managementProps && state?.wake_spacing && <AMANWakeSpacingDialog {...managementProps} spacing={state.wake_spacing} onCommand={intent => sendCommand(intent, state)} onClose={() => setWakeOpen(false)} />}
      {runwayContext && managementProps && <AMANRunwayManagement {...managementProps} context={runwayContext} onClose={() => setRunwayContext(null)} />}
      {browserOpen && managementProps && <AMANAircraftBrowser {...managementProps} board={boardContext ?? undefined}
        initialCallsign={effectiveSelectedCallsign} onClose={() => setBrowserOpen(false)}
        onInformation={callsign => { setDialogCallsign(callsign); setFlightDetail({action: "none"}); }}
        sequenceBlock={flight => awaitingSnapshot || reconciling ? "not_ready" : sequenceBlockFor(flight)}
        allowedFamilies={hasFMPAuthority ? undefined : sequencingFamilies} />}
      <Dialog onOpenChange={setControlsOpen} open={controlsOpen}>
        <DialogContent className="max-h-[90dvh] w-[min(72rem,calc(100vw-2rem))] max-w-none overflow-y-auto border-slate-600 bg-slate-900 p-0 text-slate-100">
          <DialogTitle className="sr-only">AMAN FMP controls</DialogTitle>
          <AMANControls hasFMPAuthority={hasFMPAuthority} onSelectedCallsignChange={(callsign) => { setDialogCallsign(callsign); setSelectedCallsign(callsign); }} selectedCallsign={dialogCallsign} />
        </DialogContent>
      </Dialog>
      <Dialog onOpenChange={setFlightActionsOpen} open={flightActionsOpen}>
        <DialogContent
          className={cn(
            "max-h-[calc(100dvh-1rem)] w-40 max-w-[calc(100vw-1rem)] gap-0 overflow-y-auto rounded-md border-2 border-[#dcdcdc] bg-[#5174b8] p-1 font-display text-[11px] font-bold text-white [&>button]:hidden",
            flightActionsPlacement !== null && "translate-x-0 translate-y-0",
          )}
          data-testid="aman-flight-actions-menu"
          ref={measureFlightActions}
          style={flightActionsPlacement === null ? undefined : {left: flightActionsPlacement.left, top: flightActionsPlacement.top}}
        >
          <DialogTitle className="px-2 py-1 text-center text-xs font-bold text-[#bba8ee]">{dialogCallsign ?? "Unavailable"}</DialogTitle>
          <div className="grid gap-0">
            <button className="flex min-h-6 items-center rounded-md border border-[#dcdcdc] bg-[#a3d5e8] px-3 text-left text-[#10265c] focus-visible:outline focus-visible:outline-2 focus-visible:outline-white" onClick={() => {
              if (dialogCallsign !== null) {
                setFlightActionsOpen(false);
                setFlightDetail({action: "none"});
              }
            }} type="button">Information</button>
            {dialogHolding && <button className="min-h-5 px-3 text-left hover:bg-[#6685c2] disabled:opacity-40" disabled={sendEATBlockReason !== null} onClick={() => {
              setFlightActionsOpen(false);
              setSendHoldingEATCallsign(dialogCallsign);
            }} title={sendEATBlockReason ?? undefined} type="button">Send holding EAT…</button>}
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2] disabled:opacity-50" disabled={recomputeDisabled || recomputePending} onClick={() => {
              recomputeFlight();
              setFlightActionsOpen(false);
            }} type="button">Recompute</button>
            <div className="mx-1 my-0.5 border-t-2 border-white" />
            {[{label: "Alternate Runway", child: false}, {label: "Change Runway", child: true}, {label: "Change ETA-FF", child: false}].map(({label, child}) => (
              <button className="flex min-h-5 items-center justify-between px-3 text-left hover:bg-[#6685c2]" key={label} onClick={() => {
                setFlightActionsOpen(false);
                setControlsOpen(true);
              }} type="button"><span>{label}</span>{child && <span aria-hidden="true">▶</span>}</button>
            ))}
            <div className="mx-1 my-0.5 border-t-2 border-white" />
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2] disabled:opacity-40" disabled={sequenceBlockReason !== null || !canInsertAMANFlight(dialogFlight)} onClick={() => { setFlightActionsOpen(false); setInsertCallsign(dialogCallsign); }} type="button">Insert behind…</button>
            <button aria-describedby={swapBlockReason ? "aman-swap-menu-reason" : undefined} className="min-h-5 px-3 text-left hover:bg-[#6685c2] disabled:opacity-40" disabled={swapBlockReason !== null} onClick={() => {
              setFlightActionsOpen(false);
              setSwapCommandID(null);
              setSwapOpen(true);
            }} type="button">Swap sequence</button>
            {swapBlockReason && <p className="px-3 pb-2 text-[10px] font-normal leading-snug" id="aman-swap-menu-reason" role="status">Swap unavailable: {swapBlockReason}</p>}
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2] disabled:opacity-40" disabled={sequenceBlockReason !== null || dialogFlight === null || dialogFlight.freeze_reason === "tma" || Object.values(pendingCommands).some(command => command.callsign === dialogCallsign && (command.type === "aman.lock_flight" || command.type === "aman.unlock_flight"))} onClick={() => {
              if (dialogFlight) sendCommand({type: dialogFlight.freeze_reason === "manual" ? "aman.unlock_flight" : "aman.lock_flight", callsign: dialogFlight.callsign});
              setFlightActionsOpen(false);
            }} type="button">{dialogFlight?.freeze_reason === "manual" ? "Release manual freeze" : "Apply manual freeze"}</button>
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2]" onClick={() => {
              setFlightActionsOpen(false);
              setCoordinationOpen(true);
            }} type="button">Coordination</button>
            <div className="mx-1 my-0.5 border-t-2 border-white" />
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2] disabled:opacity-40" disabled={mutationBlockReason !== null || dialogFlight === null || !dialogFlight.slot || dialogFlight.sequence_disposition === "desequenced" || !["unstable", "stable", "go_around"].includes(dialogFlight.lifecycle_state) || Object.values(pendingCommands).some(command => command.callsign === dialogCallsign && ["aman.expedite_flight", "aman.desequence_flight", "aman.resume_flight", "aman.remove_flight"].includes(command.type))} onClick={() => {
              if (dialogFlight) sendCommand({type: "aman.expedite_flight", callsign: dialogFlight.callsign});
              setFlightActionsOpen(false);
              setControlsOpen(true);
            }} type="button">Expedite</button>
            {["Missed Approach", "De-Sequence", "Insert Closure", "Insert Gap"].map((label) => (
              <button className="flex min-h-5 items-center justify-between px-3 text-left hover:bg-[#6685c2]" key={label} onClick={() => {
                setFlightActionsOpen(false);
                if (label === "Missed Approach") {
                  setFlightDetail({action: "missed"});
                }
                else if (label === "Insert Closure") openRunway("Closure");
                else if (label === "Insert Gap") setQuickGapOpen(true);
                else setControlsOpen(true);
              }} type="button"><span>{label}</span><span aria-hidden="true">▶</span></button>
            ))}
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2]" onClick={() => { setFlightActionsOpen(false); openRunway("Extra Flight"); }} type="button">Extra Flight</button>
            <div className="mx-1 my-0.5 border-t-2 border-white" />
            <button className="min-h-5 px-3 text-left hover:bg-[#6685c2]" onClick={() => { setFlightActionsOpen(false); setFlightDetail({action: "remove"}); }} type="button">Remove</button>
          </div>
          {mutationBlockReason !== null && <p className="sr-only">Operational changes are currently unavailable: {mutationBlockReason.replaceAll("_", " ")}.</p>}
        </DialogContent>
      </Dialog>
      {insertFlight && state && <AMANInsertBehindDialog key={insertFlight.callsign} flight={insertFlight} state={state} allowedFamilies={hasFMPAuthority ? undefined : sequencingFamilies} disabled={awaitingSnapshot || reconciling || sequenceBlockFor(insertFlight) !== null} pendingCommands={pendingCommands} commandRejections={commandRejections} onCommand={sendCommand} onClose={() => setInsertCallsign(null)} />}
      {quickGapOpen && <AMANQuickGapDialog
        pendingCommands={pendingCommands}
        commandRejections={commandRejections}
        disabled={mutationBlockReason !== null || awaitingSnapshot || reconciling}
        flight={dialogFlight}
        flights={state?.flights ?? []}
        groups={state?.runway_groups ?? []}
        onCommand={(intent) => {
          const id = sendCommand(intent);
          if (id && intent.type === "aman.create_gap") setFocusedRunwayGroupID(intent.runway_group_id);
          return id;
        }}
        onClose={() => setQuickGapOpen(false)}
      />}
      {swapOpen && dialogFlight !== null && <AMANSwapDialog
        key={dialogFlight.callsign}
        busy={Object.values(pendingCommands).some((command) => command.type === "aman.swap_flights" || command.type === "aman.move_flight" || command.type === "aman.rebuild_arrival_sequence")}
        mutationBlockReason={sequenceBlockReason}
        flight={dialogFlight}
        flights={state?.flights.filter(flight => hasFMPAuthority || canSequence(flight)) ?? []}
        onClose={() => setSwapOpen(false)}
        onCommand={(intent) => setSwapCommandID(sendCommand(intent))}
        rejection={swapCommandID ? commandRejections[swapCommandID]?.message ?? null : null}
      />}
      {sendHoldingEATCallsign !== null && <AMANSendHoldingEATDialog
        key={sendHoldingEATCallsign}
        callsign={sendHoldingEATCallsign}
        message={holdingEATMessage}
        blockReason={sendEATBlockReason}
        onClose={() => setSendHoldingEATCallsign(null)}
      />}
      {coordinationOpen && state !== null && dialogCallsign !== null && dialogFlight !== null && <AMANCoordinationRequestDialog
        callsign={dialogFlight.callsign}
        canSubmit={mutationBlockReason === null}
        onClose={() => setCoordinationOpen(false)}
        onSubmit={(submission) => setCoordinationCommandID(sendCommand({type: "aman.submit_coordination_request", callsign: dialogCallsign, ...submission}))}
        rejection={coordinationCommandID ? commandRejections[coordinationCommandID]?.message : null}
        requests={(state.coordination_requests ?? []).filter((request) => request.callsign === dialogCallsign)}
        submitting={coordinationCommandID !== null && pendingCommands[coordinationCommandID] !== undefined}
      />}
      {flightDetail !== null && state !== null && dialogCallsign !== null && (dialogFlight !== null || flightDetail.action === "none") && <AMANFlightDetailDialog board={boardContext ?? undefined} airport={state.airport} callsign={dialogCallsign} estimate={dialogFlight ?? undefined} revision={state.revision} initialAction={flightDetail.action === "missed" ? "missed-approach" : flightDetail.action === "remove" ? "removal" : undefined} onClose={() => setFlightDetail(null)} restoreFocus={flightDetail.restoreFocus} recompute={flightDetail.action === "all" ? {
        disabled: recomputeDisabled,
        pending: recomputePending,
        rejection: recomputeCommandID ? commandRejections[recomputeCommandID]?.message : undefined,
        onRecompute: recomputeFlight,
      } : undefined} missedApproach={flightDetail.action === "none" || dialogFlight === null ? undefined : {
        blockReason: mutationBlockReason,
        confirmation: dialogFlight?.go_around_confirmation,
        confirmed: dialogFlight?.lifecycle_state === "go_around",
        pending: missedApproachCommandID !== null && pendingCommands[missedApproachCommandID] !== undefined,
        rejection: missedApproachCommandID ? commandRejections[missedApproachCommandID] ?? null : null,
        onConfirm: () => {
          const detection = dialogFlight?.go_around_confirmation;
          setMissedApproachCommandID(sendCommand(detection?.status === "pending"
            ? {type: "aman.confirm_go_around", callsign: dialogCallsign, episode_id: detection.episode_id}
            : {type: "aman.report_go_around", callsign: dialogCallsign, detected_at: new Date().toISOString()}));
        },
      }} removal={flightDetail.action === "none" || dialogFlight === null ? undefined : {
        blockReason: mutationBlockReason,
        confirmed: dialogFlight?.lifecycle_state === "removed",
        pending: removalCommandID !== null && pendingCommands[removalCommandID] !== undefined,
        rejection: removalCommandID ? commandRejections[removalCommandID] ?? null : null,
        onConfirm: () => setRemovalCommandID(sendCommand({type: "aman.remove_flight", callsign: dialogCallsign})),
      }} coordination={flightDetail.action === "all" && hasFMPAuthority ? {
        requests: (state.coordination_requests ?? []).filter((request) => request.callsign === dialogCallsign),
        canSubmit: getAMANMutationBlockReason({state, connection_state: connectionState, read_only: readOnly, has_fmp_authority: hasFMPAuthority}) === null,
        submitting: coordinationCommandID !== null && pendingCommands[coordinationCommandID] !== undefined,
        rejection: coordinationCommandID ? commandRejections[coordinationCommandID]?.message : null,
        onSubmit: (submission) => setCoordinationCommandID(sendCommand({type: "aman.submit_coordination_request", callsign: dialogCallsign, ...submission})),
      } : undefined} />}
    </>
  );
}
