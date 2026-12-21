import {useSyncExternalStore} from "react";
import {act, fireEvent, render, screen} from "@testing-library/react";
import {beforeEach, describe, expect, it, vi} from "vitest";

import type {WebSocketState} from "@/store/store";
import type {AMANFlight, AMANHoldingEntry, AMANState} from "@/api/aman";
import type {PrivateMessageSubmissionResult} from "@/api/models";
import type {BoardContext} from "@/api/sessions";
import type {AMANWarningPanelProps} from "@/components/aman/AMANWarningPanel";
import AMAN from "./AMAN";

const {boardSpy, controlsSpy, detailSpy, holdingSpy, tmtSpy, storeListeners, storeState} = vi.hoisted(() => ({
  storeListeners: new Set<() => void>(),
  boardSpy: vi.fn(),
  controlsSpy: vi.fn(),
  detailSpy: vi.fn(),
  holdingSpy: vi.fn(),
  tmtSpy: vi.fn(),
  storeState: {
    amanSelectedCallsign: null as string | null,
    amanEuroScopeSelectionGeneration: 0,
    selectAMANFlight: vi.fn(),
    amanState: null as AMANState | null,
    amanPresentationStatus: "empty",
    amanError: null,
    amanConnectionState: "connected",
    amanAwaitingSnapshot: false,
    amanFMPAuthority: false,
    amanWarnings: {items: [], snapshot: "available"},
    controllers: [{callsign: "EKCH_APP"}, {callsign: "EKCH_A__TWR"}],
    boardContext: null as BoardContext | null,
    ownPluginReady: true,
    readOnly: false,
    reconciling: false,
    amanPendingCommands: {},
    amanCommandRejections: {},
    sendAMANCommand: vi.fn(() => "command-1"),
    submitPrivateMessage: vi.fn<WebSocketState["submitPrivateMessage"]>(),
  },
}));

vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (state: WebSocketState) => unknown) => useSyncExternalStore(
    (listener) => { storeListeners.add(listener); return () => { storeListeners.delete(listener); }; },
    () => selector(storeState as unknown as WebSocketState),
  ),
}));

vi.mock("@/components/aman/AMANBoard", () => ({
  AMANBoardView: (props: {state: AMANState | null; selectedCallsign: string | null; onOpenControls?: () => void; onOpenFlightActions?: (callsign: string) => void; onOpenFlightDetails?: (callsign: string) => void; onViewStateChange?: (viewState: {view: "holds" | "runway" | "acc"; starFamilies: string[]}) => void}) => {
    boardSpy(props);
    return <><button onClick={props.onOpenControls} type="button">AMAN board</button><button onClick={() => props.onViewStateChange?.({view: "acc", starFamilies: ["TESPI"]})} type="button">Mock ACC with one STAR</button><button onClick={() => props.onViewStateChange?.({view: "acc", starFamilies: ["TESPI", "TUDLO"]})} type="button">Mock ACC with two STARs</button><button onClick={() => props.onViewStateChange?.({view: "acc", starFamilies: ["TESPI", "TUDLO", "MONAK"]})} type="button">Mock ACC with three STARs</button><button onClick={() => props.onOpenFlightActions?.("SAS123")} type="button">Open actions</button><button onClick={() => props.onOpenFlightDetails?.("SAS123")} type="button">Open target</button></>;
  },
}));

vi.mock("@/components/aman/AMANFlightDetailDialog", () => ({
  AMANFlightDetailDialog: (props: {airport: string; callsign: string; onClose: () => void; missedApproach?: {onConfirm: () => void}; removal?: {onConfirm: () => void}}) => {
    detailSpy(props);
    return <><button onClick={props.onClose} type="button">Close mocked detail</button><button onClick={props.missedApproach?.onConfirm} type="button">Confirm mocked missed approach</button><button onClick={props.removal?.onConfirm} type="button">Confirm mocked removal</button></>;
  },
}));

vi.mock("@/components/aman/AMANControls", () => ({
  AMANControls: (props: {hasFMPAuthority: boolean}) => {
    controlsSpy(props);
    return <div>AMAN controls</div>;
  },
}));

vi.mock("@/components/aman/AMANWarningPanel", () => ({
  AMANWarningPanel: ({onNavigateToFlight}: Pick<AMANWarningPanelProps, "onNavigateToFlight">) => <div>
    AMAN warnings
    <button onClick={() => onNavigateToFlight?.("SAS123", vi.fn())} type="button">Warning primary</button>
    <button onClick={() => onNavigateToFlight?.("SAS456", vi.fn())} type="button">Warning related</button>
    <button onClick={(event) => { if (onNavigateToFlight?.("missing", vi.fn()) === "unavailable") event.currentTarget.focus(); }} type="button">Warning missing</button>
  </div>,
}));

vi.mock("@/components/aman/TMTTrafficPrediction", () => ({
  TMTTrafficPrediction: (props: {prediction: unknown}) => {
    tmtSpy(props);
    return <div>TMT traffic</div>;
  },
}));

vi.mock("@/components/aman/TMTHoldingGraph", () => ({
  TMTHoldingGraph: (props: {compact?: boolean; entries: AMANHoldingEntry[]; holding?: string; onOpenFlightActions?: (callsign: string) => void}) => {
    holdingSpy(props);
    return <div>TMT holding{props.entries.map(entry => <button key={entry.callsign} onClick={() => props.onOpenFlightActions?.(entry.callsign)} type="button">Holding {entry.callsign}</button>)}</div>;
  },
}));

vi.mock("@/lib/aman-performance", () => ({
  markAMANStateReceived: vi.fn(),
  measureAMANStatePaint: vi.fn(() => () => undefined),
}));

describe("AMAN route authorization", () => {
  const authoritativeState = (flights: unknown[]) => ({
    airport: "EKCH", revision: 1, generated_at: "2026-07-22T20:44:00.000Z", flights,
    authoritative: true, effective_mode: "authoritative", technical_health: {ready: true},
  } as unknown as AMANState);
  const holdingEntry: AMANHoldingEntry = {
    callsign: "SAS456", holding: "OLPIB", feeder_eat: {fix: "NEKSO", time: "2026-07-22T23:59:30Z"}, eat: "2026-07-22T23:56:10Z",
    cleared_altitude: null, source_status: "fresh", observed_at: "2026-07-22T23:55:00Z",
  };
  const plannedFlight = {
    callsign: "SAS123", lifecycle_state: "stable", data_status: "fresh", holding_fix: "ROSBI",
    holding_fix_eta: "2026-07-22T21:00:00Z", approach_release_time: "2026-07-22T21:07:30Z",
    approach_release_forecast_time: "2026-07-22T21:04:00Z",
  };

  beforeEach(() => {
    storeState.amanSelectedCallsign = null;
    storeState.amanEuroScopeSelectionGeneration = 0;
    storeState.selectAMANFlight.mockImplementation((callsign: string | null) => {
      storeState.amanSelectedCallsign = callsign;
      storeListeners.forEach(listener => listener());
    });
    controlsSpy.mockClear();
    boardSpy.mockClear();
    holdingSpy.mockClear();
    tmtSpy.mockClear();
    detailSpy.mockClear();
    storeState.sendAMANCommand.mockClear();
    storeState.submitPrivateMessage.mockReset().mockResolvedValue({queued: true});
    storeState.boardContext = null;
    storeState.amanState = null;
    storeState.amanFMPAuthority = false;
    storeState.amanConnectionState = "connected";
    storeState.amanAwaitingSnapshot = false;
    storeState.ownPluginReady = true;
    storeState.readOnly = false;
  });

  it.each([true, false])("gates insertion on surveillance independently of prediction status (fresh=%s)", (fresh) => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = {...authoritativeState([{callsign: "SAS123", lifecycle_state: "airborne", data_status: fresh ? "stale" : "fresh", surveillance_fresh: fresh, star_selection_required: true}]), runway_groups: [], active_runway_groups: []};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    const button = screen.getByRole("button", {name: "Insert behind…"});
    if (fresh) {
      expect(button).toBeEnabled();
      fireEvent.click(button);
      expect(screen.getByRole("dialog", {name: "Insert behind · SAS123"})).toBeInTheDocument();
    } else {
      expect(button).toBeDisabled();
    }
  });

  it.each(["none", "superstable"])("opens the STAR swap from the aircraft menu for a %s flight and sends the selected pair", (freeze_reason) => {
    storeState.amanFMPAuthority = true;
    const first = {callsign: "SAS123", star_family: "TESPI", runway_group_id: "ARRIVAL-22", freeze_reason, lifecycle_state: "stable", slot: {sequence: 1, time: "2026-07-22T12:10:00Z"}};
    storeState.amanState = authoritativeState([first, {...first, callsign: "SAS456", slot: {sequence: 2, time: "2026-07-22T12:12:00Z"}}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    fireEvent.click(screen.getByRole("button", {name: "Swap sequence"}));
    expect(screen.getByRole("dialog", {name: "Swap sequence · SAS123"})).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Swap with"), {target: {value: "SAS456"}});
    fireEvent.click(screen.getByRole("button", {name: "Swap aircraft"}));
    expect(storeState.sendAMANCommand).toHaveBeenCalledExactlyOnceWith({type: "aman.swap_flights", callsign: "SAS123", other_callsign: "SAS456"});
  });

  it.each([
    {overrides: {freeze_reason: "manual"}, reason: "A manual freeze protects this aircraft. Release the manual freeze in FMP controls to swap it."},
    {overrides: {freeze_reason: "tma"}, reason: "A TMA freeze protects this aircraft from sequence changes."},
    {overrides: {lifecycle_state: "airborne"}, reason: "This aircraft is airborne but has not entered an eligible sequencing state yet."},
    {overrides: {slot: null}, reason: "This aircraft has no assigned sequence slot."},
    {overrides: {expedited: true}, reason: "This aircraft is expedited and outside the sequence. Resume sequencing to swap it."},
    {overrides: {sequence_disposition: "desequenced"}, reason: "This aircraft is de-sequenced. Resume sequencing to swap it."},
  ] satisfies {overrides: Partial<AMANFlight>; reason: string}[])("shows the swap restriction in the aircraft menu: $reason", ({overrides, reason}) => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = authoritativeState([{
      callsign: "SAS123", star_family: "MONAK", runway_group_id: "ARRIVAL-22L", freeze_reason: "none",
      lifecycle_state: "stable", slot: {sequence: 1, time: "2026-07-22T12:10:00Z"}, ...overrides,
    }]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    const swap = screen.getByRole("button", {name: "Swap sequence"});
    expect(swap).toBeDisabled();
    expect(swap).toHaveAccessibleDescription(`Swap unavailable: ${reason}`);
    expect(screen.getByText(`Swap unavailable: ${reason}`)).toBeVisible();
    fireEvent.click(swap);
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
  });

  it("explains session restrictions and updates when authority is restored", () => {
    storeState.amanState = authoritativeState([{
      callsign: "SAS123", star_family: "MONAK", runway_group_id: "ARRIVAL-22L", freeze_reason: "none",
      lifecycle_state: "stable", slot: {sequence: 1, time: "2026-07-22T12:10:00Z"},
    }]);
    const {rerender} = render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    expect(screen.getByRole("button", {name: "Swap sequence"})).toHaveAccessibleDescription("Swap unavailable: FMP authority is required to change the sequence.");
    storeState.amanFMPAuthority = true;
    rerender(<AMAN />);
    expect(screen.getByRole("button", {name: "Swap sequence"})).toBeEnabled();
    expect(screen.queryByText(/Swap unavailable:/)).not.toBeInTheDocument();
  });

  it("keeps FMP controls unauthorized without a server-backed capability", () => {
    render(<AMAN />);

    expect(screen.getByRole("main", {name: "Arrival management workspace"})).toBeInTheDocument();
    expect(screen.getByRole("region", {name: "MAESTRO sequence workspace"})).toContainElement(screen.getByText("AMAN board"));
    expect(screen.getByText("AMAN board")).toBeInTheDocument();
    expect(screen.queryByText("AMAN controls")).not.toBeInTheDocument();
    expect(screen.queryByText("AMAN warnings")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("tab", {name: "Warnings (0)"}));
    expect(screen.getByText("AMAN warnings")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", {name: "AMAN board"}));
    expect(screen.getByText("AMAN controls")).toBeInTheDocument();
    expect(controlsSpy).toHaveBeenCalledWith(expect.objectContaining({hasFMPAuthority: false}));
  });

  it("enables FMP controls from the server-backed session capability", () => {
    storeState.amanFMPAuthority = true;
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: "AMAN board"}));
    expect(controlsSpy).toHaveBeenCalledWith(expect.objectContaining({hasFMPAuthority: true}));
  });

  it("mounts TMT through the focused authoritative read-model seam", () => {
    const trafficPrediction = {status: "ready"};
    const holdingInformation = [
      {callsign: "holding-1", holding: "OLPIB"},
      {callsign: "holding-2", holding: "NEWIX"},
    ];
    storeState.amanState = {...authoritativeState([]), traffic_prediction: trafficPrediction, holding_information: holdingInformation} as unknown as AMANState;
    render(<AMAN />);

    expect(screen.getByText("TMT traffic")).toBeInTheDocument();
    expect(screen.getAllByText("TMT holding")).toHaveLength(5);
    expect(tmtSpy).toHaveBeenCalledWith({prediction: trafficPrediction, flights: expect.any(Array)});
    expect(holdingSpy).toHaveBeenCalledWith(expect.objectContaining({compact: true, entries: [holdingInformation[0]], holding: "OLPIB", onOpenFlightActions: expect.any(Function)}));
    expect(holdingSpy.mock.calls.map(([props]) => props.holding)).toEqual(["TIDVU", "OLPIB", "LUGAS", "ROSBI", "ERNOV"]);
    expect(holdingSpy).not.toHaveBeenCalledWith(expect.objectContaining({holding: "NEWIX"}));
    expect(holdingSpy.mock.calls.flatMap(([props]) => props.entries)).toEqual([holdingInformation[0]]);
  });

  it.each([
    {button: "Mock ACC with one STAR", columnCount: 1, compact: true, holdingCount: "1"},
    {button: "Mock ACC with two STARs", columnCount: 2, compact: true, holdingCount: "2"},
    {button: "Mock ACC with three STARs", columnCount: 3, compact: false, holdingCount: undefined},
  ])("positions ACC holding graphics and sequences for $button", ({button, columnCount, compact, holdingCount}) => {
    storeState.amanState = {...authoritativeState([]), holding_information: []} as unknown as AMANState;
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: button}));

    const shell = document.querySelector<HTMLElement>(".aman-workspace-shell");
    if (compact) {
      expect(shell).toHaveClass("aman-workspace-shell-acc-compact");
      expect(shell).toHaveStyle({"--aman-acc-holding-count": holdingCount});
    } else {
      expect(shell).not.toHaveClass("aman-workspace-shell-acc-compact");
      expect(shell?.style.getPropertyValue("--aman-acc-holding-count")).toBe("");
    }
    const holdings = screen.getByLabelText("TMT holding workspaces");
    expect(holdings).toHaveStyle({gridTemplateColumns: `repeat(${columnCount}, minmax(0, 1fr))`});
    expect(holdings.children).toHaveLength(columnCount);
  });

  it.each([true, false])("opens the holding menu and information for the exact callsign with or without a sequence flight (sequenced=%s)", (sequenced) => {
    storeState.amanState = {
      ...authoritativeState([{callsign: "SAS123"}, ...(sequenced ? [{callsign: "SAS456"}] : [])]),
      holding_information: [{callsign: "SAS456", holding: "OLPIB", eat: null, cleared_altitude: null, source_status: "fresh", observed_at: "2026-07-22T20:44:00.000Z"}],
    };
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    expect(screen.getByRole("dialog", {name: "SAS456"})).toBeInTheDocument();
    expect(detailSpy).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", {name: "Information"}));
    expect(detailSpy).toHaveBeenLastCalledWith(expect.objectContaining({airport: "EKCH", callsign: "SAS456"}));
    expect(detailSpy.mock.lastCall?.[0].missedApproach).toBeUndefined();
    expect(detailSpy.mock.lastCall?.[0].removal).toBeUndefined();
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", {name: "Close mocked detail"}));
    expect(screen.queryByRole("button", {name: "Close mocked detail"})).not.toBeInTheDocument();
  });

  it.each([
    {callsign: "EKDK_CTR", suggested: false},
    {callsign: "EKCH_A__TWR", suggested: true},
  ])("queues the latest holding EAT in UTC for $callsign and keeps delivery unconfirmed", async ({callsign, suggested}) => {
    let reportQueueResult!: (result: PrivateMessageSubmissionResult) => void;
    storeState.submitPrivateMessage.mockReturnValueOnce(new Promise(resolve => { reportQueueResult = resolve; }));
    storeState.amanState = {...authoritativeState([]), holding_information: [holdingEntry]};
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS456 EAT 2359Z AT NEKSO");
    const recipient = screen.getByLabelText<HTMLInputElement>("Controller callsign");
    const suggestions = Array.from(recipient.list?.options ?? [], option => option.value);
    expect(suggestions.includes(callsign)).toBe(suggested);
    const send = screen.getByRole("button", {name: "Send message"});
    fireEvent.change(recipient, {target: {value: "EKCH_APP EKDK_CTR"}});
    expect(send).toBeDisabled();

    act(() => {
      storeState.amanState = {...storeState.amanState!, holding_information: [{...holdingEntry, feeder_eat: {fix: "KUBIS", time: "2026-07-23T00:04:30Z"}}]};
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS456 EAT 0004Z AT KUBIS");
    fireEvent.change(recipient, {target: {value: ` ${callsign.toLowerCase()} `}});
    expect(storeState.submitPrivateMessage).not.toHaveBeenCalled();
    fireEvent.click(send);
    expect(storeState.submitPrivateMessage).toHaveBeenCalledExactlyOnceWith(callsign, "SAS456 EAT 0004Z AT KUBIS");
    expect(screen.getByRole("button", {name: "Waiting for EuroScope…"})).toBeDisabled();
    expect(screen.getByRole("dialog", {name: "Send holding EAT · SAS456"})).toBeVisible();
    reportQueueResult({queued: true});
    expect(await screen.findByText("Queued for EuroScope. Delivery is unconfirmed.")).toBeVisible();
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS456 EAT 0004Z AT KUBIS");
    expect(screen.queryByRole("button", {name: "Send message"})).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", {name: "Done"}));
    expect(screen.queryByRole("dialog", {name: "Send holding EAT · SAS456"})).not.toBeInTheDocument();
  });

  it("uses the holding fix for legacy EAT messages without a reference fix", () => {
    storeState.amanState = {...authoritativeState([]), holding_information: [{...holdingEntry, feeder_eat: undefined}]};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS456 EAT 2356Z AT OLPIB");
  });

  it("updates a planned feeder EAT draft when the holding clearance arrives", () => {
    const flight = {...plannedFlight, feeder_eat: {fix: "TNO", time: "2026-07-22T21:10:45Z"}};
    storeState.amanState = authoritativeState([flight]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS123 EAT 2110Z AT TNO");
    act(() => {
      storeState.amanState = {...authoritativeState([flight]), holding_information: [{...holdingEntry, callsign: flight.callsign}]};
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS123 EAT 2359Z AT NEKSO");
  });

  it("sends the latest planned EAT from the timeline before a holding clearance", async () => {
    storeState.amanState = {...authoritativeState([plannedFlight]), holding_information: [holdingEntry]};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS123 EAT 2107Z AT ROSBI");
    fireEvent.change(screen.getByLabelText("Controller callsign"), {target: {value: "EKDK_CTR"}});

    act(() => {
      storeState.amanAwaitingSnapshot = true;
      storeState.readOnly = true;
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByRole("button", {name: "Send message"})).toBeDisabled();
    act(() => {
      storeState.amanAwaitingSnapshot = false;
      storeState.readOnly = false;
      storeState.amanState = authoritativeState([{...plannedFlight, holding_fix: "ERNOV", approach_release_time: "2026-07-22T21:12:00Z"}]);
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS123 EAT 2112Z AT ERNOV");
    fireEvent.click(screen.getByRole("button", {name: "Send message"}));
    expect(await screen.findByText("Queued for EuroScope. Delivery is unconfirmed.")).toBeVisible();
    expect(storeState.submitPrivateMessage).toHaveBeenCalledExactlyOnceWith("EKDK_CTR", "SAS123 EAT 2112Z AT ERNOV");
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
  });

  it.each([
    {feeder_eat: null},
    {approach_release_time: null},
    {holding_fix: null},
    {data_status: "stale"},
    {sequence_disposition: "desequenced"},
    {lifecycle_state: "removed"},
    {prediction_reason: "prediction_unreliable"},
  ])("blocks an open draft when the planned EAT becomes unavailable (%o)", overrides => {
    storeState.amanState = authoritativeState([plannedFlight]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    fireEvent.change(screen.getByLabelText("Controller callsign"), {target: {value: "EKCH_APP"}});
    const send = screen.getByRole("button", {name: "Send message"});
    expect(send).toBeEnabled();
    act(() => {
      storeState.amanState = authoritativeState([{...plannedFlight, ...overrides}]);
      storeListeners.forEach(listener => listener());
    });
    expect(send).toBeDisabled();
    fireEvent.click(send);
    expect(storeState.submitPrivateMessage).not.toHaveBeenCalled();
  });

  it.each([{feeder_eat: null}, {feeder_eat: undefined, eat: null}, {source_status: "stale" as const}])("disables sending when the holding EAT is unavailable (%o)", overrides => {
    storeState.amanState = {...authoritativeState([{...plannedFlight, callsign: holdingEntry.callsign}]), holding_information: [{...holdingEntry, ...overrides}]};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    expect(screen.getByRole("button", {name: "Send holding EAT…"})).toBeDisabled();
  });

  it("blocks a fresh EAT when AMAN reports degraded technical health", () => {
    const state = authoritativeState([]);
    storeState.amanState = {...state, technical_health: {...state.technical_health, ready: false}, holding_information: [holdingEntry]};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    expect(screen.getByRole("button", {name: "Send holding EAT…"})).toBeDisabled();
  });

  it("keeps the draft after a failed EuroScope submission", async () => {
    storeState.amanState = {...authoritativeState([]), holding_information: [holdingEntry]};
    storeState.submitPrivateMessage.mockResolvedValueOnce({queued: false, error: "EuroScope command input is busy"});
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    const recipient = screen.getByLabelText("Controller callsign");
    fireEvent.change(recipient, {target: {value: "EKCH_APP"}});
    const send = screen.getByRole("button", {name: "Send message"});
    fireEvent.click(send);
    expect(await screen.findByRole("alert")).toHaveTextContent("EuroScope command input is busy");
    expect(recipient).toHaveValue("EKCH_APP");
    expect(screen.getByLabelText("Message preview")).toHaveTextContent("SAS456 EAT 2359Z AT NEKSO");
    expect(storeState.submitPrivateMessage).toHaveBeenCalledTimes(1);
  });

  it("keeps the draft and unknown delivery warning when the same board resubscribes", async () => {
    const board: BoardContext = {
      session_id: 1, airport: "EKCH", environment: "LIVE", instance_id: "own", membership_id: "member",
      transport_generation: "1", generation: "2", definition_revision: "revision", subscription_id: "original",
    };
    storeState.boardContext = board;
    storeState.amanState = {...authoritativeState([]), holding_information: [holdingEntry]};
    let reportQueueResult!: (result: PrivateMessageSubmissionResult) => void;
    storeState.submitPrivateMessage.mockReturnValueOnce(new Promise(resolve => { reportQueueResult = resolve; }));
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: "Holding SAS456"}));
    fireEvent.click(screen.getByRole("button", {name: "Send holding EAT…"}));
    fireEvent.change(screen.getByLabelText("Controller callsign"), {target: {value: "EKCH_APP"}});
    fireEvent.click(screen.getByRole("button", {name: "Send message"}));

    await act(async () => {
      storeState.amanConnectionState = "disconnected";
      storeState.ownPluginReady = false;
      storeState.readOnly = true;
      storeState.amanAwaitingSnapshot = true;
      reportQueueResult({queued: false, error: "Connection changed. Check EuroScope before sending again."});
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByRole("button", {name: "Send message"})).toBeDisabled();

    act(() => {
      storeState.boardContext = {...board, subscription_id: "replacement"};
      storeState.amanConnectionState = "connected";
      storeState.ownPluginReady = true;
      storeState.readOnly = false;
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByRole("button", {name: "Send message"})).toBeDisabled();
    expect(screen.getByLabelText("Controller callsign")).toHaveValue("EKCH_APP");
    expect(screen.getByRole("alert")).toHaveTextContent("Check EuroScope before sending again");

    act(() => {
      storeState.amanAwaitingSnapshot = false;
      storeListeners.forEach(listener => listener());
    });
    expect(screen.getByRole("button", {name: "Send message"})).toBeEnabled();
    expect(screen.getByRole("alert")).toHaveTextContent("Check EuroScope before sending again");
    expect(storeState.submitPrivateMessage).toHaveBeenCalledTimes(1);

    act(() => {
      storeState.boardContext = {...board, membership_id: "different-member", subscription_id: "new-board"};
      storeListeners.forEach(listener => listener());
    });
    expect(screen.queryByRole("dialog", {name: "Send holding EAT · SAS456"})).not.toBeInTheDocument();
  });

  it("opens and closes the existing detail view for the activated target", () => {
    storeState.amanState = authoritativeState([{callsign: "SAS123", lifecycle_state: "stable", go_around_confirmation: null, basic_estimate: true, prediction_reason: "Provider unavailable"}]);
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: "Open target"}));
    expect(detailSpy).toHaveBeenCalledWith(expect.objectContaining({airport: "EKCH", callsign: "SAS123", estimate: expect.objectContaining({basic_estimate: true, prediction_reason: "Provider unavailable"})}));
    fireEvent.click(screen.getByRole("button", {name: "Close mocked detail"}));
    expect(screen.queryByRole("button", {name: "Close mocked detail"})).not.toBeInTheDocument();
  });

  it("maps manual and detected confirmations to the existing authoritative go-around commands", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = authoritativeState([{callsign: "SAS123", lifecycle_state: "stable", go_around_confirmation: null}]);
    const manual = render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open target"}));
    fireEvent.click(screen.getByRole("button", {name: "Confirm mocked missed approach"}));
    expect(storeState.sendAMANCommand).toHaveBeenLastCalledWith(expect.objectContaining({type: "aman.report_go_around", callsign: "SAS123", detected_at: expect.any(String)}));

    manual.unmount();
    storeState.amanState = authoritativeState([{callsign: "SAS123", lifecycle_state: "stable", go_around_confirmation: {status: "pending", episode_id: "episode-1"}}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open target"}));
    fireEvent.click(screen.getByRole("button", {name: "Confirm mocked missed approach"}));
    expect(storeState.sendAMANCommand).toHaveBeenLastCalledWith({type: "aman.confirm_go_around", callsign: "SAS123", episode_id: "episode-1"});
  });

  it("maps confirmed removal to exactly one typed backend command", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = authoritativeState([{callsign: "SAS123", lifecycle_state: "stable", go_around_confirmation: null}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open target"}));

    fireEvent.click(screen.getByRole("button", {name: "Confirm mocked removal"}));

    expect(storeState.sendAMANCommand).toHaveBeenCalledOnce();
    expect(storeState.sendAMANCommand).toHaveBeenCalledWith({type: "aman.remove_flight", callsign: "SAS123"});
  });

  it("expedites the selected flight from its action menu", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = authoritativeState([{callsign: "SAS123", lifecycle_state: "stable", slot: {time: "2026-07-22T20:50:00.000Z"}}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    fireEvent.click(screen.getByRole("button", {name: "Expedite"}));
    expect(storeState.sendAMANCommand).toHaveBeenCalledExactlyOnceWith({type: "aman.expedite_flight", callsign: "SAS123"});
  });

  it.each([["Insert Closure","Closure"],["Extra Flight","Extra Flight"]])("carries the target to %s without sending a command", (menu,tab) => {
    storeState.amanState = {
      ...authoritativeState([{callsign:"SAS123", lifecycle_state:"stable", runway_group_id:"ARRIVAL-22L",
        slot:{revision:1,time:"2026-07-22T20:43:50.000Z",runway_group_id:"ARRIVAL-22L"}}]),
      runway_groups:[{id:"ARRIVAL-04L"},{id:"ARRIVAL-22L"}],
    };
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button",{name:"Open actions"}));
    fireEvent.click(screen.getByRole("button",{name:menu}));
    expect(screen.getByRole("dialog",{name:"Runway management"})).toBeVisible();
    expect(screen.getByRole("button",{name:tab,pressed:true})).toBeVisible();
    expect(screen.getByLabelText("Runway")).toHaveValue("ARRIVAL-22L");
    expect(screen.getByLabelText("After aircraft")).toHaveValue("SAS123");
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
  });

  it("opens the compact GAP workflow from the target action menu", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = {
      ...authoritativeState([{callsign: "SAS123", lifecycle_state: "stable", runway_group_id: "ARRIVAL-22", slot: {time: "2026-07-22T20:50:00.000Z"}}]),
      runway_groups: [{id: "ARRIVAL-22"}],
    } as AMANState;
    render(<AMAN />);

    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    fireEvent.click(screen.getByRole("button", {name: "Insert Gap"}));
    expect(screen.getByRole("dialog", {name: "Insert GAP SAS123"})).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));

    expect(storeState.sendAMANCommand).toHaveBeenCalledWith({
      type: "aman.create_gap",
      runway_group_id: "ARRIVAL-22",
      start: "2026-07-22T20:50:00.001Z",
      end: "2026-07-22T20:55:00.001Z",
      label: "5 min after SAS123",
    });
  });

  it("selects primary and related warning flights by authoritative identity without a command", () => {
    const flight = {callsign: "SAS123", lifecycle_state: "stable", gain_loss_seconds: 0, slot: {time: "2026-07-22T20:50:00.000Z"}};
    storeState.amanState = authoritativeState([flight, {...flight, callsign: "SAS456", gain_loss_seconds: null}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("tab", {name: "Warnings (0)"}));

    fireEvent.click(screen.getByRole("button", {name: "Warning primary"}));
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS123"}));
    fireEvent.click(screen.getByRole("button", {name: "Warning related"}));
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS456"}));
    expect(detailSpy).not.toHaveBeenCalled();
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
  });

  it("opens details from a warning for a slotted flight with an explicitly unreliable prediction", () => {
    const flight = {callsign: "SAS123", lifecycle_state: "stable", gain_loss_seconds: null, slot: {time: "2026-07-22T20:50:00.000Z"}};
    storeState.amanState = {...authoritativeState([flight]), warnings: [{
      id: 'warning:"traffic_prediction"/"prediction"/"prediction_unreliable"/-/"SAS123"/-',
      source: "traffic_prediction", component: "prediction", severity: "warning", code: "prediction_unreliable",
      callsign: "SAS123", message: "SAS123 arrival estimate remains unstable.",
    }]};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("tab", {name: "Warnings (0)"}));

    fireEvent.click(screen.getByRole("button", {name: "Warning primary"}));

    expect(detailSpy).toHaveBeenLastCalledWith(expect.objectContaining({callsign: "SAS123", estimate: flight}));
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
  });

  it("leaves selection and focus stable when a warning references an absent flight", () => {
    storeState.amanSelectedCallsign = "SAS123";
    storeState.amanState = authoritativeState([{callsign: "SAS123"}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("tab", {name: "Warnings (0)"}));
    const missing = screen.getByRole("button", {name: "Warning missing"});
    missing.focus();
    fireEvent.click(missing);

    expect(missing).toHaveFocus();
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS123"}));
  });

  it("opens settings as a tab and sends the FMP writeback command", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = {...authoritativeState([]), holding_eat_writeback_available: true, holding_eat_writeback_enabled: true};
    render(<AMAN />);
    fireEvent.click(screen.getByRole("tab", {name: "Settings"}));
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Settings");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("checkbox", {name: "Write holding EAT to EuroScope"}));
    expect(storeState.sendAMANCommand).toHaveBeenCalledWith({type: "aman.set_holding_eat_writeback", enabled: false});
  });

  it("switches TMT tabs with keyboard navigation and returns to holdings", () => {
    render(<AMAN />);
    const holdings = screen.getByRole("tab", {name: "Holdings"});
    expect(holdings).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(holdings, {key: "ArrowRight"});
    const warnings = screen.getByRole("tab", {name: "Warnings (0)"});
    expect(warnings).toHaveFocus();
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Warnings (0)");
    fireEvent.keyDown(warnings, {key: "ArrowRight"});
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Settings");
    fireEvent.keyDown(screen.getByRole("tab", {name: "Settings"}), {key: "ArrowRight"});
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Without slots (0)");
    fireEvent.keyDown(screen.getByRole("tab", {name: "Without slots (0)"}), {key: "ArrowRight"});
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Excluded (0)");
    fireEvent.keyDown(screen.getByRole("tab", {name: "Excluded (0)"}), {key: "ArrowRight"});
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("CTOT (0)");
    fireEvent.keyDown(screen.getByRole("tab", {name: "CTOT (0)"}), {key: "ArrowRight"});
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Coordination (0)");
    fireEvent.keyDown(screen.getByRole("tab", {name: "Coordination (0)"}), {key: "Home"});
    expect(holdings).toHaveFocus();
    expect(screen.getByRole("tabpanel")).toHaveAccessibleName("Holdings");
    expect(screen.queryByText("AMAN warnings")).not.toBeInTheDocument();
  });

  it("moves the board selection without retargeting an open flight menu or command", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = authoritativeState([{callsign: "SAS123"}, {callsign: "SAS456"}]);
    const {rerender} = render(<AMAN />);
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: null}));
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    storeState.amanSelectedCallsign = "SAS456";
    storeState.amanEuroScopeSelectionGeneration++;
    rerender(<AMAN />);
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS456"}));
    expect(screen.getByRole("dialog", {name: "SAS123"})).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", {name: "Recompute"}));
    expect(storeState.sendAMANCommand).toHaveBeenCalledWith({type: "aman.recompute_flight", callsign: "SAS123"});
});

  it("opens the flight menu over the clicked callsign and keeps it above the bottom of the screen", () => {
    storeState.amanState = authoritativeState([{callsign: "SAS123"}]);
    const width = vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(160);
    const height = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(330);
    try {
      render(<AMAN />);
      const open = (left: number, top: number) => {
        const callsign = document.createElement("button");
        callsign.getBoundingClientRect = () => new DOMRect(left, top, 80, 28);
        act(() => boardSpy.mock.lastCall![0].onOpenFlightActions("SAS123", callsign));
        return screen.getByTestId("aman-flight-actions-menu");
      };

      const menu = open(300, 120);
      expect(screen.getByRole("dialog", {name: "SAS123"})).toBe(menu);
      expect(menu).toHaveStyle({left: "300px", top: "120px"});
      expect(menu).toHaveClass("max-h-[calc(100dvh-1rem)]", "overflow-y-auto");

      // A callsign near the bottom pushes the 330px menu up to stay on screen.
      act(() => fireEvent.keyDown(menu, {key: "Escape"}));
      expect(open(300, window.innerHeight - 40)).toHaveStyle({top: `${window.innerHeight - 330 - 8}px`});
    } finally {
      width.mockRestore();
      height.mockRestore();
    }
  });

  it("keeps an open flight menu on screen when the window or the menu changes size", () => {
    storeState.amanState = authoritativeState([{callsign: "SAS123"}]);
    const initialHeight = window.innerHeight;
    let menuHeight = 200;
    const observers: {callback: ResizeObserverCallback; disconnected: boolean}[] = [];
    vi.stubGlobal("ResizeObserver", class {
      entry: {callback: ResizeObserverCallback; disconnected: boolean};
      constructor(callback: ResizeObserverCallback) {
        this.entry = {callback, disconnected: false};
        observers.push(this.entry);
      }
      observe() {}
      unobserve() {}
      disconnect() { this.entry.disconnected = true; }
    });
    const width = vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(160);
    const height = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(() => menuHeight);
    try {
      render(<AMAN />);
      const callsign = document.createElement("button");
      callsign.getBoundingClientRect = () => new DOMRect(300, 400, 80, 28);
      act(() => boardSpy.mock.lastCall![0].onOpenFlightActions("SAS123", callsign));
      const menu = screen.getByTestId("aman-flight-actions-menu");
      expect(menu).toHaveStyle({top: "400px"});

      // Shrinking the window pushes the open menu up.
      act(() => {
        window.innerHeight = 500;
        window.dispatchEvent(new Event("resize"));
      });
      expect(menu).toHaveStyle({top: `${500 - 200 - 8}px`});

      // The menu growing while open is re-measured and placed again.
      menuHeight = 300;
      act(() => observers.at(-1)!.callback([], {} as ResizeObserver));
      expect(menu).toHaveStyle({top: `${500 - 300 - 8}px`});

      act(() => fireEvent.keyDown(menu, {key: "Escape"}));
      expect(observers.at(-1)!.disconnected).toBe(true);
    } finally {
      window.innerHeight = initialHeight;
      width.mockRestore();
      height.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it("removes the callsign highlight when the flight menu is dismissed", () => {
    storeState.amanFMPAuthority = true;
    storeState.amanState = authoritativeState([{callsign: "SAS123"}]);
    render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS123"}));
    expect(storeState.amanSelectedCallsign).toBeNull();

    fireEvent.keyDown(screen.getByRole("dialog", {name: "SAS123"}), {key: "Escape"});
    expect(screen.queryByRole("dialog", {name: "SAS123"})).not.toBeInTheDocument();
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: null}));
  });

  it.each(["before", "during"])("preserves a EuroScope selection made %s the flight menu interaction", (when) => {
    storeState.amanState = authoritativeState([{callsign: "SAS123"}]);
    const selectInEuroScope = () => {
      storeState.amanSelectedCallsign = "SAS123";
      storeState.amanEuroScopeSelectionGeneration++;
    };
    if (when === "before") selectInEuroScope();
    const {rerender} = render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    if (when === "during") {
      selectInEuroScope();
      rerender(<AMAN />);
    }

    fireEvent.keyDown(screen.getByRole("dialog", {name: "SAS123"}), {key: "Escape"});

    expect(screen.queryByRole("dialog", {name: "SAS123"})).not.toBeInTheDocument();
    expect(storeState.amanSelectedCallsign).toBe("SAS123");
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS123"}));
  });

  it("uses the replacement membership's selection while the original flight menu remains open", () => {
    storeState.amanState = authoritativeState([{callsign: "SAS123"}, {callsign: "SAS456"}]);
    storeState.amanSelectedCallsign = "SAS123";
    storeState.amanEuroScopeSelectionGeneration = 1;
    const {rerender} = render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));

    storeState.amanSelectedCallsign = "SAS456";
    storeState.amanEuroScopeSelectionGeneration++;
    rerender(<AMAN />);

    expect(screen.getByRole("dialog", {name: "SAS123"})).toBeInTheDocument();
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS456"}));
    fireEvent.keyDown(screen.getByRole("dialog", {name: "SAS123"}), {key: "Escape"});
    expect(storeState.amanSelectedCallsign).toBe("SAS456");
  });

  it("keeps details bound to their original flight while the board follows EuroScope", () => {
    storeState.amanState = authoritativeState([{callsign: "SAS123"}, {callsign: "SAS456"}]);
    const {rerender} = render(<AMAN />);
    fireEvent.click(screen.getByRole("button", {name: "Open target"}));
    storeState.amanSelectedCallsign = "SAS456";
    rerender(<AMAN />);
    expect(detailSpy).toHaveBeenLastCalledWith(expect.objectContaining({callsign: "SAS123"}));
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS456"}));
  });

  it("clears unmatched highlighting, matches delayed flights, and disables an absent dialog flight", () => {
    storeState.amanSelectedCallsign = "SAS456";
    storeState.amanState = authoritativeState([{callsign: "SAS123"}]);
    const {rerender} = render(<AMAN />);
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: null}));
    storeState.amanState = authoritativeState([{callsign: "SAS123"}, {callsign: "SAS456"}]);
    rerender(<AMAN />);
    expect(boardSpy).toHaveBeenLastCalledWith(expect.objectContaining({selectedCallsign: "SAS456"}));
    fireEvent.click(screen.getByRole("button", {name: "Open actions"}));
    storeState.amanState = authoritativeState([{callsign: "SAS456"}]);
    rerender(<AMAN />);
    expect(screen.getByRole("button", {name: "Recompute"})).toBeDisabled();
    expect(storeState.sendAMANCommand).not.toHaveBeenCalled();
  });

});
