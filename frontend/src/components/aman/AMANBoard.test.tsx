import {readFileSync} from "node:fs";
import {resolve} from "node:path";
import {fireEvent, render, screen} from "@testing-library/react";
import {beforeEach, describe, expect, it, vi} from "vitest";

import {replaceAMANState, type AMANState, type AMANStateEvent} from "@/api/aman";
import {AMANBoardView, type AMANBoardViewProps} from "./AMANBoard";

const boardStore = vi.hoisted(() => ({
  amanCommandRejections: {},
  dismissAMANCommandRejection: vi.fn(),
  amanForcedFMP: {controller_sequencing_families: [] as string[]},
  amanFMPAuthority: true,
  amanPendingCommands: {},
  amanSelectedView: "ALL",
  callsign: "",
  controllers: [] as {callsign: string; observer?: boolean}[],
  position: "",
  readOnly: false,
  sendAMANCommand: vi.fn(),
  setAMANSelectedView: vi.fn(),
  transitionAltitude: 5000,
}));

vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (state: typeof boardStore) => unknown) => selector(boardStore),
}));

const golden = JSON.parse(readFileSync(
  resolve(process.cwd(), "../backend/pkg/events/frontend/testdata/aman-state-v1.json"),
  "utf8",
)) as AMANStateEvent;

function state(): AMANState {
  const value = structuredClone(golden.data);
  value.timeline_configuration = {version: "mapping-v1", mappings: [
    {id: 1, left: "TESPI", right: "TUDLO"},
    {id: 2, left: "MONAK", right: "TIDVU"},
    {id: 3, left: "ERNOV", right: null},
  ]};
  return value;
}

function renderBoard(value: AMANState | null, overrides: Partial<AMANBoardViewProps> = {}) {
  const onSelectFlight = vi.fn();
  render(
    <AMANBoardView
      connectionState="connected"
      error={null}
      onSelectFlight={onSelectFlight}
      presentationStatus={value ? "ready" : "empty"}
      selectedCallsign={null}
      state={value}
      {...overrides}
    />,
  );
  return onSelectFlight;
}

describe("timeline move preview", () => {
  const props: AMANBoardViewProps = {state: null, connectionState: "connected", error: null, presentationStatus: "ready", selectedCallsign: null};
  function pair() {
    const data = state();
    const first = data.flights[0];
    data.flights.push({...first, callsign: "SAS456", order: 4, slot: {...first.slot!, sequence: 4}});
    return data;
  }
  const earlier = () => fireEvent.keyDown(screen.getByRole("button", {name: /^Select SAS456;/}), {key: "ArrowDown", altKey: true});
  beforeEach(() => {
    boardStore.sendAMANCommand.mockReset().mockReturnValue("move-1");
    boardStore.amanCommandRejections = {};
    boardStore.amanPendingCommands = {};
  });

  it("allows repeated moves and undo back to the original order without sending", () => {
    const data = pair();
    const first = data.flights[0];
    data.flights.push({...first, callsign: "SAS789", order: 5, slot: {...first.slot!, sequence: 5}});
    render(<AMANBoardView {...props} state={data} />);
    earlier();
    const order = () => Array.from(document.querySelectorAll("[data-draft-aircraft]"), row => row.textContent);
    const click = (name: string) => fireEvent.click(screen.getByRole("button", {name}));
    click("Move SAS789 earlier");
    click("Move SAS789 earlier");
    expect(order()).toEqual(["SAS789", "SAS456", "SAS123"]);
    click("Undo");
    expect(order()).toEqual(["SAS456", "SAS789", "SAS123"]);
    click("Undo");
    click("Undo");
    expect(order()).toEqual(["SAS123", "SAS456", "SAS789"]);
    expect(screen.getByText("Undo")).toBeDisabled();
    expect(screen.getByText("Publish")).toBeDisabled();
    click("Move SAS123 later");
    click("Move SAS123 earlier");
    expect(screen.getByText("Publish")).toBeDisabled();
    click("Cancel");
    expect(boardStore.sendAMANCommand).not.toHaveBeenCalled();
  });

  it("invalidates the entire draft if a later target becomes protected", () => {
    const data = pair();
    const first = data.flights[0];
    data.flights.push({...first, callsign: "SAS789", order: 5, slot: {...first.slot!, sequence: 5}});
    const {rerender} = render(<AMANBoardView {...props} state={data} />);
    earlier();
    fireEvent.click(screen.getByRole("button", {name: "Move SAS789 earlier"}));
    expect(screen.getByText("Publish")).toBeEnabled();
    const next = structuredClone(data);
    next.flights[2].freeze_reason = "manual";
    rerender(<AMANBoardView {...props} state={next} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Sequence or access changed");
    expect(screen.queryByText("Publish")).toBeNull();
    expect(boardStore.sendAMANCommand).not.toHaveBeenCalled();
  });

  it("warns that a dependency failure can leave a move committed", () => {
    const data = pair();
    const {rerender} = render(<AMANBoardView {...props} state={data} />);
    earlier();
    fireEvent.click(screen.getByText("Publish"));
    boardStore.amanCommandRejections = {"move-1": {code: "dependency_unavailable", message: "AMAN command could not be completed"}};
    rerender(<AMANBoardView {...props} state={data} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Refresh the timeline and check the order");
    expect(screen.getByRole("alert")).not.toHaveTextContent("rejected");
    boardStore.amanCommandRejections = {};
  });

  it("reports a rejection even if the controller closed the pending preview", () => {
    const data = pair();
    const {rerender} = render(<AMANBoardView {...props} state={data} />);
    earlier();
    fireEvent.click(screen.getByText("Publish"));
    boardStore.amanPendingCommands = {"move-1": {type: "aman.move_flight"}};
    rerender(<AMANBoardView {...props} state={data} />);
    fireEvent.click(screen.getByText("Close", {selector: "button"}));
    boardStore.amanPendingCommands = {};
    boardStore.amanCommandRejections = {"move-1": {command_id: "move-1", command_type: "aman.move_flight", message: "Invalid spacing"}};
    rerender(<AMANBoardView {...props} state={data} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Invalid spacing");
    fireEvent.click(screen.getByText("Dismiss"));
    expect(boardStore.dismissAMANCommandRejection).toHaveBeenCalledWith("move-1");
    boardStore.amanCommandRejections = {};
  });

  it("checks ACC authority for both ends of a nonadjacent drag and invalidates on revocation", () => {
    const data = pair();
    const first = data.flights[0];
    data.flights.push({...first, callsign: "SAS789", star_family: "TUDLO", order: 5, slot: {...first.slot!, sequence: 5}});
    boardStore.amanFMPAuthority = false;
    boardStore.amanForcedFMP.controller_sequencing_families = ["TESPI", "TUDLO"];
    try {
      const {rerender} = render(<AMANBoardView {...props} state={data} />);
      const source = () => screen.getByRole("button", {name: /^Select SAS123;/});
      expect(source()).not.toHaveAttribute("draggable", "true");
      fireEvent.click(screen.getByRole("button", {name: "ACC"}));
      expect(source()).toHaveAttribute("draggable", "true");
      const dataTransfer = {setData: vi.fn(), getData: () => "SAS123"};
      fireEvent.dragStart(source(), {dataTransfer});
      fireEvent.drop(screen.getByRole("button", {name: /^Select SAS789;/}), {dataTransfer});
      expect(screen.getByRole("dialog")).toHaveTextContent("SAS123 after SAS789");
      expect(screen.getByRole("dialog")).toHaveTextContent("SAS456");
      boardStore.amanForcedFMP.controller_sequencing_families = ["TESPI"];
      rerender(<AMANBoardView {...props} state={data} />);
      expect(screen.queryByText("Publish")).toBeNull();
      expect(boardStore.sendAMANCommand).not.toHaveBeenCalled();
    } finally {
      boardStore.amanFMPAuthority = true;
      boardStore.amanForcedFMP.controller_sequencing_families = [];
    }
  });

  it("keeps a move through timing updates and shows the correlated rejection", () => {
    const data = pair();
    const {rerender} = render(<AMANBoardView {...props} state={data} />);
    earlier();
    expect(screen.getByRole("dialog")).toHaveTextContent("SAS456 before SAS123");
    const next = {...data, revision: 8};
    rerender(<AMANBoardView {...props} state={next} />);
    expect(boardStore.sendAMANCommand).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Publish"));
    expect(boardStore.sendAMANCommand).toHaveBeenCalledWith({type: "aman.move_flight", callsign: "SAS456", before_callsign: "SAS123", runway_group_id: "ARRIVAL-22"}, next);
    boardStore.amanPendingCommands = {"move-1": {type: "aman.move_flight"}};
    rerender(<AMANBoardView {...props} state={next} />);
    expect(screen.getByText("Publishing move…")).toBeVisible();
    expect(screen.queryByText("Publish")).toBeNull();
    boardStore.amanPendingCommands = {};
    boardStore.amanCommandRejections = {"move-1": {message: "Protected slot"}};
    rerender(<AMANBoardView {...props} state={next} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Protected slot");
    boardStore.amanCommandRejections = {};
  });

  it.each(["order", "removed", "freeze", "connection", "runway", "session"])("invalidates the preview after a change to %s", change => {
    const data = pair();
    const {rerender} = render(<AMANBoardView {...props} state={data} />);
    earlier();
    expect(screen.getByText("Publish")).toBeEnabled();
    const next = structuredClone(data);
    if (change === "order") next.flights[0].slot!.sequence = 5;
    if (change === "removed") next.flights.shift();
    if (change === "freeze") next.flights[1].freeze_reason = "manual";
    if (change === "runway") next.flights[1].runway_group_id = "ARRIVAL-04";
    if (change === "session") next.session_id = 2;
    rerender(<AMANBoardView {...props} state={next} connectionState={change === "connection" ? "disconnected" : "connected"} />);
    expect(screen.queryByText("Publish")).toBeNull();
    rerender(<AMANBoardView {...props} state={data} />);
    expect(screen.queryByText("Publish")).toBeNull();
    expect(boardStore.sendAMANCommand).not.toHaveBeenCalled();
  });
});

describe("complete AMAN timeline and strips", () => {
  beforeEach(() => {
    localStorage.clear();
    boardStore.sendAMANCommand.mockClear();
    boardStore.callsign = "";
    boardStore.position = "";
    boardStore.controllers = [];
  });

  it("renders null and invalid replacement state explicitly without stale partial data", () => {
    const {rerender} = render(
      <AMANBoardView connectionState="disconnected" error={null} onSelectFlight={() => undefined} presentationStatus="empty" selectedCallsign={null} state={null} />,
    );
    expect(screen.getByText("AMAN timeline unavailable")).toBeInTheDocument();
    expect(screen.getByText(/Waiting for a complete AMAN state replacement/)).toBeInTheDocument();

    rerender(<AMANBoardView connectionState="connected" error="invalid_aman_state" onSelectFlight={() => undefined} presentationStatus="degraded" selectedCallsign={null} state={null} />);
    expect(screen.getByText(/State rejected: invalid_aman_state/)).toBeInTheDocument();
    expect(screen.queryByText("SAS123")).not.toBeInTheDocument();
  });

  it("measures the timeline when its first state arrives after mounting", () => {
    const clientHeight = vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockImplementation(function (this: HTMLElement) {
      return this.querySelector("#aman-timeline-grid") === null ? 0 : 600;
    });
    const {rerender} = render(
      <AMANBoardView connectionState="connected" error={null} onSelectFlight={() => undefined} presentationStatus="empty" selectedCallsign={null} state={null} />,
    );

    rerender(<AMANBoardView connectionState="connected" error={null} onSelectFlight={() => undefined} presentationStatus="ready" selectedCallsign={null} state={state()} />);

    expect(screen.getByTestId("aman-timeline-grid")).toHaveStyle({height: "600px"});
    clientHeight.mockRestore();
  });

  it.each(["FMP", "RWY", "ACC"])("keeps retained slots visible unless a prediction is explicitly unreliable in the %s timeline", (view) => {
    const data = state();
    const healthy = {
      ...structuredClone(data.flights[0]), callsign: "SAS456", order: 4, gain_loss_seconds: 0,
      slot: {...data.flights[0].slot!, sequence: 4},
    };
    const unslotted = {
      ...structuredClone(data.flights[0]), callsign: "SAS789", lifecycle_state: "airborne" as const,
      order: null, slot: null, gain_loss_seconds: null,
    };
    const protectedTMA = {
      ...structuredClone(data.flights[0]), callsign: "SAS246", order: 5, freeze_reason: "tma" as const,
      frozen_at: data.generated_at, data_status: "disconnected" as const,
      slot: {...data.flights[0].slot!, sequence: 5, time: "2026-07-22T10:21:00.000Z"},
      raw_teta: null, operational_teta: null, gain_loss_seconds: null,
    };
    const retained = {
      ...protectedTMA, callsign: "SAS357", order: 6, freeze_reason: "none" as const, frozen_at: null,
      slot: {...protectedTMA.slot, sequence: 6, time: "2026-07-22T10:23:00.000Z"},
    };
    data.flights.push(healthy, unslotted, protectedTMA, retained);
    data.warnings = [{
      id: 'warning:"traffic_prediction"/"prediction"/"prediction_unreliable"/-/"SAS123"/-',
      source: "traffic_prediction", component: "prediction", severity: "warning", code: "prediction_unreliable",
      callsign: "SAS123", message: "SAS123 arrival estimate remains unstable.",
    }];
    data.flights[0].gain_loss_seconds = null;
    data.flights[0].raw_teta = null;
    data.flights[0].operational_teta = null;
    const result = replaceAMANState(null, {...golden, data});
    expect(result.accepted).toBe(true);
    const props: AMANBoardViewProps = {
      accView: "TESPI", connectionState: "connected", error: result.error,
      presentationStatus: result.status, selectedCallsign: null, state: result.state,
    };
    const {rerender} = render(<AMANBoardView {...props} />);
    if (view !== "FMP") fireEvent.click(screen.getByRole("button", {name: view}));

    expect(screen.queryByText("AMAN timeline unavailable")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", {name: /Select SAS123/})).not.toBeInTheDocument();
    const marker = screen.getByRole("button", {name: /Select SAS456;.*current delay =00/}).closest<HTMLElement>('[role="listitem"]');
    expect(marker).toHaveAttribute("data-marker-time", healthy.slot!.time);
    expect(marker?.style.top).toMatch(/\+ 0px\)$/);
    const estimate = screen.getByRole("button", {name: /Select SAS789/});
    expect(estimate.closest('[role="listitem"]')).toHaveAttribute("data-marker-time", unslotted.operational_teta);
    expect(estimate).not.toHaveTextContent("Unavailable");
    const protectedTarget = screen.getByRole("button", {name: /Select SAS246.*TMA entry protection/});
    expect(protectedTarget.closest('[role="listitem"]')).toHaveAttribute("data-marker-time", protectedTMA.slot.time);
    expect(protectedTarget).not.toHaveTextContent("Unavailable");
    const retainedTarget = screen.getByRole("button", {name: /Select SAS357/});
    expect(retainedTarget.closest('[role="listitem"]')).toHaveAttribute("data-marker-time", retained.slot.time);
    expect(retainedTarget).not.toHaveTextContent("Unavailable");
    expect(retainedTarget).not.toHaveAccessibleName(/current delay/);

    const recovered = {...result.state!, warnings: []};
    rerender(<AMANBoardView {...props} state={recovered} />);
    const recoveredTarget = screen.getByRole("button", {name: /Select SAS123/});
    expect(recoveredTarget.closest('[role="listitem"]')).toHaveAttribute("data-marker-time", recovered.flights[0].slot!.time);
    expect(recoveredTarget).not.toHaveTextContent("Unavailable");
    screen.getByRole("button", {name: /Select SAS123/}).focus();
    const unreliable = {...recovered, flights: recovered.flights.map((flight) => flight.callsign === "SAS123"
      ? {...flight, prediction_reason: "prediction_unreliable"}
      : flight)};
    rerender(<AMANBoardView {...props} state={unreliable} />);
    expect(screen.queryByRole("button", {name: /Select SAS123/})).not.toBeInTheDocument();
    expect(screen.getByRole("region", {name: "AMAN timeline"})).toHaveFocus();
  });

  it("renders the normal golden state with backend values and explicit unavailable contract fields", () => {
    renderBoard(state());
    const marker = screen.getByRole("button", {name: /Select SAS123; Stable; current delay G02/});

    expect(screen.getByText("EKCH")).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "22"})).toBeInTheDocument();
    expect(marker).toHaveTextContent("SAS123");
    expect(marker).toHaveTextContent("G02");
    expect(marker).not.toHaveTextContent("Prediction");
    expect(screen.getByTestId("operational-marker-SAS123")).toHaveAttribute("data-marker-time", "2026-07-22T10:18:00.000Z");
  });

  it.each(["FMP", "RWY", "ACC"])("releases the displayed slot after expedite in the %s view and restores it on resume", (view) => {
    const current = state();
    const source = current.flights[0];
    const follower = {
      ...structuredClone(source), callsign: "FOLLOWER", order: 2,
      slot: {...source.slot!, sequence: 2, time: "2026-07-22T10:21:00.000Z"},
    };
    current.flights = [source, follower];
    const props: AMANBoardViewProps = {
      connectionState: "connected", error: null, onSelectFlight: vi.fn(),
      presentationStatus: "ready", selectedCallsign: source.callsign, state: current,
    };
    const {rerender} = render(<AMANBoardView {...props} />);
    if (view !== "FMP") fireEvent.click(screen.getByRole("button", {name: view}));
    expect(screen.getByRole("button", {name: /Select SAS123/})).toBeInTheDocument();

    const confirmed = structuredClone(current);
    confirmed.revision++;
    confirmed.flights[0].sequence_disposition = "desequenced";
    confirmed.flights[0].expedited = true;
    // The backend retains the former slot as history and promotes the follower into it.
    confirmed.flights[1].order = 1;
    confirmed.flights[1].slot = structuredClone(source.slot);
    rerender(<AMANBoardView {...props} state={confirmed} />);
    expect(screen.queryByRole("button", {name: /Select SAS123/})).not.toBeInTheDocument();
    expect(screen.getByRole("button", {name: /Select FOLLOWER/}).closest('[role="listitem"]'))
      .toHaveAttribute("data-marker-time", source.slot!.time);
    expect(confirmed.flights[0].slot).toEqual(source.slot);

    const resumed = structuredClone(confirmed);
    resumed.revision++;
    resumed.flights[0].sequence_disposition = "active";
    resumed.flights[0].expedited = false;
    resumed.flights[0].slot!.time = "2026-07-22T10:21:00.000Z";
    rerender(<AMANBoardView {...props} state={resumed} />);
    expect(screen.getByRole("button", {name: /Select SAS123/}).closest('[role="listitem"]'))
      .toHaveAttribute("data-marker-time", resumed.flights[0].slot!.time);
  });

  it("does not invent operational lane mappings when configuration is unavailable", () => {
    const unconfigured = state();
    delete unconfigured.timeline_configuration;

    renderBoard(unconfigured);

    expect(screen.getByRole("region", {name: "AMAN timeline configuration unavailable"})).toBeInTheDocument();
    expect(screen.getByText(/Waiting for a versioned terminal-layout projection/)).toBeInTheDocument();
    expect(screen.queryByTestId(/^fmp-timeline-/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", {name: /Select SAS123/})).not.toBeInTheDocument();
  });

  it("keeps frozen operational markers fixed without adding a raw-TETA timeline marker", () => {
    const frozen = state();
    frozen.flights[0].freeze_reason = "superstable";
    frozen.flights[0].raw_teta = "2026-07-22T10:40:00.000Z";
    frozen.flights[0].slot!.time = "2026-07-22T10:18:00.000Z";
    renderBoard(frozen);

    expect(screen.getByTestId("operational-marker-SAS123")).toHaveAttribute("data-marker-time", "2026-07-22T10:18:00.000Z");
    expect(screen.queryByTestId("raw-marker-SAS123")).not.toBeInTheDocument();
    expect(screen.getByRole("button", {name: /Superstable/})).toBeInTheDocument();
  });

  it("golden-renders degraded, stale, go-around, manual freeze, queue, and discrepancy facts", () => {
    const degraded = state();
    const flight = degraded.flights[0];
    degraded.technical_health.status = "degraded";
    degraded.technical_health.ready = false;
    degraded.technical_health.blocked_reasons = ["predictor stale"];
    flight.data_status = "stale";
    flight.lifecycle_state = "go_around";
    flight.freeze_reason = "manual";
    flight.confidence = null;
    flight.provenance = null;
    flight.route_fact = null;
    flight.queue_offers = [{
      callsign: flight.callsign,
      runway_group_id: "ARRIVAL-22",
      candidate_slot: {...flight.slot!, time: "2026-07-22T10:16:00.000Z"},
      queue_position: 1,
      expires_at: "2026-07-22T10:05:00.000Z",
      airport_revision: 7,
      reason: "earlier_available",
    }];
    flight.eta_review = {
      status: "pending",
      created_at: "2026-07-22T10:00:00.000Z",
      deadline_at: "2026-07-22T10:05:00.000Z",
      resolved_at: null,
      actor: null,
      note: null,
      initial_baseline_teta: "2026-07-22T10:22:00.000Z",
      calculated_operational_teta: "2026-07-22T10:19:00.000Z",
      selected_teta: "2026-07-22T10:22:00.000Z",
      manual_teta: null,
    };

    renderBoard(degraded, {presentationStatus: "degraded", connectionState: "disconnected"});
    expect(screen.getAllByText("degraded").length).toBeGreaterThan(0);
    expect(screen.getByText("predictor stale")).toBeInTheDocument();
    expect(screen.getByRole("button", {name: /Select SAS123; go around; current delay G02/})).toBeInTheDocument();
    expect(screen.getByTestId("operational-marker-SAS123")).toHaveTextContent("G02");
  });

  it("does not show guidance from a non-authoritative AMAN state", () => {
    const readOnly = state();
    readOnly.authoritative = false;
    readOnly.effective_mode = "read_only";

    renderBoard(readOnly);

    expect(screen.getByTestId("operational-marker-SAS123")).toHaveTextContent("Unavailable");
    expect(screen.getByTestId("operational-marker-SAS123")).not.toHaveTextContent("G01");
  });

  it("supports compact timeline marker hit testing from the designed scrolling layout", () => {
    const onSelectFlight = vi.fn();
    const onOpenFlightActions = vi.fn();
    renderBoard(state(), {onSelectFlight, onOpenFlightActions});
    const marker = screen.getByRole("button", {name: /Select SAS123/});
    fireEvent.click(marker);

    expect(onSelectFlight).toHaveBeenNthCalledWith(1, "SAS123");
    // The clicked target is passed on so the flight menu can open over it.
    expect(onOpenFlightActions).toHaveBeenNthCalledWith(1, "SAS123", marker);
    expect(screen.getByTestId("aman-timeline-grid")).toHaveClass("min-w-full");
    expect(screen.getAllByTestId(/^fmp-timeline-/)).toHaveLength(3);
  });

  it("activates a focused compact target through the keyboard click contract", () => {
    const onSelectFlight = vi.fn();
    const onOpenFlightActions = vi.fn();
    renderBoard(state(), {onSelectFlight, onOpenFlightActions});
    const target = screen.getByRole("button", {name: /Select SAS123/});

    target.focus();
    fireEvent.click(target, {detail: 0});

    expect(target).toHaveFocus();
    expect(onSelectFlight).toHaveBeenCalledWith("SAS123");
    expect(onOpenFlightActions).toHaveBeenCalledWith("SAS123", target);
  });

  it.each([[9000, "FL90"], [5000, "5000"], [1, "ILS"], [2, "VIS"]])("renders clearance %i as %s in FMP, RWY, and ACC targets", (altitude, label) => {
    const current = state();
    current.flights.find(flight => flight.callsign === "SAS123")!.cleared_altitude = altitude;
    renderBoard(current);

    const checkTarget = () => {
      const target = screen.getByRole("button", {name: /Select SAS123/});
      expect(target.querySelector('[data-field="cfl"]')).toHaveTextContent(label);
      expect(target).toHaveAccessibleName(new RegExp(`cleared altitude ${label}`));
    };
    checkTarget();
    for (const view of ["RWY", "ACC"]) {
      fireEvent.click(screen.getByRole("button", {name: view}));
      checkTarget();
    }
  });

  it("renders GAP intervals and audited manual exceptions in every timeline view", () => {
    const current = state();
    current.runway_groups[0].gaps = [{id: "gap-1", start: "2026-07-22T10:12:00.000Z", end: "2026-07-22T10:18:00.000Z", label: "approach stop", created_at: "2026-07-22T10:01:00.000Z", created_by: "fmp-1"}];
    current.flights[0].runway_gap_exception = {gap_id: "gap-1", runway_group_id: "ARRIVAL-22", opportunity: "2026-07-22T10:18:00.000Z", command_id: "place-1"};
    renderBoard(current);
    const gap = screen.getAllByRole("button", {name: /GAP ARRIVAL-22: approach stop/})[0];
    fireEvent.click(gap);
    expect(screen.getByRole("dialog", {name: "Remove GAP"})).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", {name: "YES"}));
    expect(boardStore.sendAMANCommand).toHaveBeenCalledWith({type: "aman.remove_gap", runway_group_id: "ARRIVAL-22", gap_id: "gap-1"});
    expect(screen.getByText("GAP EXCEPTION")).toHaveAttribute("title", "Audited manual placement inside GAP gap-1");
    fireEvent.click(screen.getByRole("button", {name: "RWY"}));
    expect(screen.getAllByRole("button", {name: /GAP ARRIVAL-22/}).length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", {name: "ACC"}));
    expect(screen.getAllByRole("button", {name: /GAP ARRIVAL-22/}).length).toBeGreaterThan(0);
  });

  it("renders the selected flight runway GAP in the FMP view", () => {
    const current = state();
    current.runway_groups.unshift({id: "ARRIVAL-04", gaps: []});
    current.runway_groups[1].gaps = [{id: "gap-selected", start: "2026-07-22T10:12:00.000Z", end: "2026-07-22T10:18:00.000Z", label: "selected runway gap", created_at: "2026-07-22T10:01:00.000Z", created_by: "fmp-1"}];

    renderBoard(current, {selectedCallsign: "SAS123"});

    expect(screen.getAllByRole("button", {name: /GAP ARRIVAL-22: selected runway gap/})).toHaveLength(3);
  });

  it("renders a newly focused GAP runway even when the selected flight uses another runway", () => {
    const current = state();
    current.runway_groups.push({
      id: "ARRIVAL-04",
      gaps: [{id: "gap-new", start: "2026-07-22T10:12:00.000Z", end: "2026-07-22T10:18:00.000Z", label: "new gap", created_at: "2026-07-22T10:01:00.000Z", created_by: "fmp-1"}],
    });

    renderBoard(current, {focusedRunwayGroupID: "ARRIVAL-04", selectedCallsign: "SAS123"});

    expect(screen.getAllByRole("button", {name: /GAP ARRIVAL-04: new gap/})).toHaveLength(3);
  });

  it("applies local feeder and runway fields and labels their preferences dialog", () => {
    localStorage.setItem("flightstrips.aman.target-fields.v1", JSON.stringify({version: 1, feeder: ["feeder-fix-eta"], runway: ["runway", "aircraft-type", "wtc"]}));
    const current = state();
    current.flights[0].feeder_fix_eta = "2026-07-22T10:12:00.000Z";
    current.flights[0].aircraft_type = "B38M";
    current.flights[0].wake_category = "M";
    renderBoard(current);

    expect(screen.getByRole("button", {name: /Select SAS123/})).toHaveTextContent("10:12SAS123G02ARRIVAL-22B38MM");
    fireEvent.click(screen.getAllByRole("button", {name: "Open target information preferences"})[0]);
    expect(screen.getByRole("dialog", {name: "Target Information"})).toBeInTheDocument();
  });

  it("omits configured ATYP and WTC cells when the publisher has no value", () => {
    localStorage.setItem("flightstrips.aman.target-fields.v1", JSON.stringify({version: 1, feeder: [], runway: ["aircraft-type", "wtc"]}));
    renderBoard(state());

    const target = screen.getByRole("button", {name: /Select SAS123/});
    expect(target.querySelector('[data-field="aircraft-type"]')).not.toBeInTheDocument();
    expect(target.querySelector('[data-field="wtc"]')).not.toBeInTheDocument();
    expect(target).not.toHaveTextContent("—");
  });

  it("omits the FMP and DETAIL accessory buttons from the toolbar", () => {
    renderBoard(state(), {selectedCallsign: "SAS123", onOpenControls: vi.fn(), onOpenFlightDetails: vi.fn()});

    expect(screen.queryByRole("button", {name: "FMP"})).not.toBeInTheDocument();
    expect(screen.queryByRole("button", {name: "DETAIL"})).not.toBeInTheDocument();
  });

  it("stacks near-simultaneous flight strips in their assigned ruler column", () => {
    const overlapping = state();
    const original = overlapping.flights[0];
    overlapping.flights.push({
      ...structuredClone(original),
      callsign: "SAS124",
      order: 4,
      operational_teta: "2026-07-22T10:18:30.000Z",
      raw_teta: "2026-07-22T10:18:30.000Z",
      slot: {...original.slot!, sequence: 4, time: "2026-07-22T10:18:30.000Z"},
    });

    renderBoard(overlapping);
    expect(screen.getByTestId("operational-marker-SAS123")).toHaveClass("-translate-x-full");
    expect(screen.getByTestId("operational-marker-SAS124")).toHaveClass("-translate-x-full");
  });

  it("keeps the FMP overview complete while runway selection remains local", () => {
    const multiRunwayState = state();
    multiRunwayState.runway_groups.push({id: "ARRIVAL-04"});
    multiRunwayState.flights.push({
      ...structuredClone(multiRunwayState.flights[0]),
      callsign: "SKY404",
      runway_group_id: "ARRIVAL-04",
      holding_fix: "TIDVU",
      order: 2,
    });

    renderBoard(multiRunwayState);
    expect(screen.getByRole("button", {name: /Select SAS123/})).toBeInTheDocument();
    expect(screen.getByRole("button", {name: /Select SKY404/})).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", {name: "22"}));
    fireEvent.click(screen.getByRole("checkbox", {name: /ARRIVAL-04/}));
    fireEvent.click(screen.getByRole("button", {name: "Cancel"}));
    expect(screen.getByRole("button", {name: /Select SKY404/})).toBeInTheDocument();
    expect(screen.getByRole("button", {name: /Select SAS123/})).toBeInTheDocument();
  });

  it("selects the server-declared active runway by default", () => {
    const configured = state();
    configured.runway_groups.unshift({id: "ARRIVAL-04", selected: false});
    configured.active_runway_groups = ["ARRIVAL-22"];

    renderBoard(configured);
    fireEvent.click(screen.getByRole("button", {name: "22"}));

    expect(screen.getByText("22", {selector: "span"})).toHaveClass("text-[#f3d02e]");
    expect(screen.getByText("04")).not.toHaveClass("text-[#f3d02e]");
  });

  it("switches to active runway timelines with the local horizon scale", () => {
    renderBoard(state());

    expect(screen.queryByText("10:00–11:30 UTC · 90 min")).not.toBeInTheDocument();
    expect(screen.getByTestId("aman-timeline-grid")).toHaveStyle({height: "960px"});
    expect(screen.getByTestId("aman-timeline-footer")).toHaveClass("absolute", "bottom-0");
    const scrollRail = screen.getByRole("scrollbar", {name: "Timeline scroll position"});
    expect(scrollRail).toHaveAttribute("tabindex", "0");
    expect(scrollRail).toHaveAttribute("aria-valuenow", "0");
    expect(scrollRail).toHaveAttribute("aria-valuemin", "-55");
    expect(scrollRail).toHaveAttribute("aria-valuemax", "55");
    // Down at now compresses; up expands back before scrolling later.
    fireEvent.keyDown(scrollRail, {key: "ArrowDown"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "-1");
    fireEvent.keyDown(scrollRail, {key: "ArrowUp"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "0");
    fireEvent.keyDown(scrollRail, {key: "ArrowUp"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "1");
    fireEvent.keyDown(scrollRail, {key: "Home"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "55");
    fireEvent.keyDown(scrollRail, {key: "End"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "0");
    fireEvent.keyDown(scrollRail, {key: "PageDown"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "-5");
    expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 40 minutes ahead, 40-minute horizon");
    fireEvent.keyDown(scrollRail, {key: "End"});
    expect(scrollRail).toHaveAttribute("aria-valuenow", "0");
    fireEvent.click(screen.getByRole("button", {name: "RWY"}));
    expect(screen.getByTestId("rwy-lane-ARRIVAL-22")).toBeInTheDocument();
    expect(screen.getByTestId("aman-timeline-grid")).toHaveClass("min-w-full");
  });

  it("scrolls with a left-drag and compresses by pushing the thumb past the bottom", () => {
    // 912px section -> 908px rail -> 900px inner height. The default 35-minute
    // thumb is 350px with 550px of scroll travel above it.
    const clientHeight = vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(912);
    try {
      renderBoard(state());
      const scrollRail = screen.getByRole("scrollbar", {name: "Timeline scroll position"});
      const thumb = screen.getByTestId("aman-timeline-scroll-thumb");
      const px = (value: string) => Number.parseFloat(value);
      vi.spyOn(scrollRail, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 13, 908));
      scrollRail.setPointerCapture = vi.fn();
      scrollRail.releasePointerCapture = vi.fn();
      scrollRail.hasPointerCapture = vi.fn(() => true);

      expect(px(thumb.style.height)).toBeCloseTo(350);
      expect(px(thumb.style.top)).toBeCloseTo(554);

      // Left-drag the thumb up 200px: scroll 20 minutes later without rescaling.
      fireEvent.pointerDown(scrollRail, {button: 0, pointerId: 1, clientY: 604});
      fireEvent.pointerMove(scrollRail, {pointerId: 1, clientY: 404});
      expect(scrollRail).toHaveAttribute("aria-valuetext", "20 to 55 minutes ahead, 35-minute horizon");
      expect(px(thumb.style.top)).toBeCloseTo(354);

      // Continue the same drag down past the bottom: the thumb squashes to
      // half its height and the timeline compresses to 70 minutes at now.
      fireEvent.pointerMove(scrollRail, {pointerId: 1, clientY: 779});
      expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 70 minutes ahead, 70-minute horizon");
      expect(px(thumb.style.height)).toBeCloseTo(175);
      expect(px(thumb.style.top)).toBeCloseTo(729);

      // Moving back up in the same drag expands, then scrolls again.
      fireEvent.pointerMove(scrollRail, {pointerId: 1, clientY: 404});
      fireEvent.pointerUp(scrollRail, {pointerId: 1});
      expect(scrollRail).toHaveAttribute("aria-valuetext", "20 to 55 minutes ahead, 35-minute horizon");

      // Right-drag down 100px compresses directly, returning to now.
      fireEvent.pointerDown(scrollRail, {button: 2, pointerId: 2, clientY: 500});
      fireEvent.pointerMove(scrollRail, {pointerId: 2, clientY: 600});
      fireEvent.pointerUp(scrollRail, {pointerId: 2});
      expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 45 minutes ahead, 45-minute horizon");
      expect(fireEvent.contextMenu(scrollRail)).toBe(false);
    } finally {
      clientHeight.mockRestore();
    }
  });

  it("scrolls with the wheel and compresses only after pausing at the current time", () => {
    let nowMs = 1_000_000;
    const now = vi.spyOn(Date, "now").mockImplementation(() => nowMs);
    try {
      renderBoard(state());
      const scrollRail = screen.getByRole("scrollbar", {name: "Timeline scroll position"});
      const timeline = screen.getByTestId("aman-timeline-grid");
      const wheel = (deltaY: number, afterMs: number) => {
        nowMs += afterMs;
        fireEvent.wheel(timeline, {deltaY});
      };

      wheel(-100, 1_000);
      wheel(-100, 50);
      expect(scrollRail).toHaveAttribute("aria-valuetext", "4 to 39 minutes ahead, 35-minute horizon");

      // A continuous scroll back stops at now instead of running into compression.
      wheel(100, 1_000);
      wheel(100, 50);
      wheel(100, 50);
      wheel(100, 50);
      expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 35 minutes ahead, 35-minute horizon");

      // After a pause, wheeling down again compresses: more minutes in view.
      wheel(100, 400);
      expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 37 minutes ahead, 37-minute horizon");
      wheel(100, 50);
      expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 39 minutes ahead, 39-minute horizon");

      // Wheel up expands back first, then scrolls later.
      wheel(-100, 50);
      wheel(-100, 50);
      expect(scrollRail).toHaveAttribute("aria-valuetext", "0 to 35 minutes ahead, 35-minute horizon");
      wheel(-100, 50);
      expect(scrollRail).toHaveAttribute("aria-valuetext", "2 to 37 minutes ahead, 35-minute horizon");
    } finally {
      now.mockRestore();
    }
  });

  it("renders the backend-configured FMP paired timelines without inferring an unused family", () => {
    const configured = state();
    configured.timeline_configuration = {version: "mapping-v1", mappings: [
      {id: 1, left: "TESPI", right: "TUDLO"},
      {id: 2, left: "MONAK", right: "TIDVU"},
      {id: 3, left: "ERNOV", right: null},
    ]};

    renderBoard(configured);

    expect(screen.getAllByTestId(/^fmp-timeline-/)).toHaveLength(3);
    expect(screen.getByRole("region", {name: "Timeline 1: TESPI left, TUDLO right"})).toBeInTheDocument();
    expect(screen.getByLabelText("Unused right side")).toBeInTheDocument();
    expect(screen.getByLabelText(/SAS123 at/)).toHaveAttribute("data-family", "TESPI");
  });

  it("shows only the explicit STAR family on runway markers", () => {
    const identities = state();
    identities.flights[0].star = "LEGACY-STAR";
    identities.flights[0].star_family = "TESPI";
    renderBoard(identities);

    expect(screen.getByTestId("operational-marker-SAS123")).not.toHaveTextContent("TESPI");
    fireEvent.click(screen.getByRole("button", {name: "RWY"}));
    expect(screen.getByTestId("operational-marker-SAS123")).toHaveTextContent("TESPI");
    expect(screen.getByTestId("operational-marker-SAS123")).not.toHaveTextContent("LEGACY-STAR");
  });

  it("dims aircraft outside the locally selected STAR in FMP and RWY views", () => {
    const configured = state();
    configured.timeline_configuration = {version: "mapping-v1", mappings: [{id: 1, left: "TESPI", right: "TUDLO"}]};
    configured.flights[0].star_family = "TESPI";
    configured.flights.push({
      ...structuredClone(configured.flights[0]),
      callsign: "TUDLO2",
      feeder: "TUDLO",
      star: "TUDLO",
      star_family: "TUDLO",
      order: 2,
      slot: {...configured.flights[0].slot!, sequence: 2, time: "2026-07-22T10:20:00.000Z"},
    });

    renderBoard(configured);
    fireEvent.click(screen.getByRole("button", {name: "MAESTRO"}));
    fireEvent.click(screen.getByRole("menuitemcheckbox", {name: "TUDLO"}));
    fireEvent.keyDown(screen.getByRole("menu", {name: "MAESTRO"}), {key: "Escape"});

    expect(screen.getByRole("button", {name: /Select SAS123/})).toHaveAttribute("data-dimmed", "true");
    expect(screen.getByRole("button", {name: /Select SAS123/})).toHaveClass("text-[#747474]");
    expect(screen.getByRole("button", {name: /Select TUDLO2/})).not.toHaveAttribute("data-dimmed");

    fireEvent.click(screen.getByRole("button", {name: "RWY"}));
    expect(screen.getByRole("button", {name: /Select SAS123/})).toHaveAttribute("data-dimmed", "true");
    expect(screen.getByRole("button", {name: /Select TUDLO2/})).not.toHaveAttribute("data-dimmed");

    fireEvent.click(screen.getByRole("button", {name: "MAESTRO"}));
    fireEvent.click(screen.getByRole("menuitemcheckbox", {name: "TESPI"}));
    fireEvent.keyDown(screen.getByRole("menu", {name: "MAESTRO"}), {key: "Escape"});
    expect(screen.getByRole("button", {name: /Select SAS123/})).not.toHaveAttribute("data-dimmed");
    expect(screen.getByRole("button", {name: /Select TUDLO2/})).not.toHaveAttribute("data-dimmed");

    fireEvent.click(screen.getByRole("button", {name: "MAESTRO"}));
    fireEvent.click(screen.getByRole("menuitemcheckbox", {name: "TUDLO"}));
    fireEvent.click(screen.getByRole("menuitemcheckbox", {name: "TESPI"}));
    fireEvent.keyDown(screen.getByRole("menu", {name: "MAESTRO"}), {key: "Escape"});
    expect(screen.getByRole("button", {name: /Select SAS123/})).not.toHaveAttribute("data-dimmed");
  });

  it("selects ACC holding defaults from the controller callsign rather than its frequency", () => {
    boardStore.callsign = "EKDK_B_CTR";
    boardStore.position = "119.555";
    boardStore.controllers = ["EKDK_D_CTR", "EKDK_E_CTR", "EKDK_I_CTR"].map((callsign) => ({callsign}));
    const onViewStateChange = vi.fn();
    renderBoard(state(), {onViewStateChange});

    fireEvent.click(screen.getByRole("button", {name: "ACC"}));
    expect(onViewStateChange).toHaveBeenLastCalledWith({view: "acc", starFamilies: ["MONAK"]});
    fireEvent.click(screen.getByRole("button", {name: "MAESTRO"}));
    expect(screen.getByRole("menuitemcheckbox", {name: "MONAK"})).toHaveAttribute("aria-checked", "true");
    expect(screen.getByRole("menuitemcheckbox", {name: "TESPI"})).toHaveAttribute("aria-checked", "false");
  });

  it("emphasizes one ACC family without filtering traffic and exposes a local ALL override", () => {
    const configured = state();
    configured.timeline_configuration = {version: "mapping-v1", mappings: [
      {id: 1, left: "TESPI", right: "TUDLO"},
    ]};
    configured.flights.push({
      ...structuredClone(configured.flights[0]),
      callsign: "TUDLO2",
      star_family: "TUDLO",
      order: 2,
      slot: {...configured.flights[0].slot!, sequence: 2, time: "2026-07-22T10:20:00.000Z"},
    });
    const onACCViewChange = vi.fn();
    renderBoard(configured, {accView: "TESPI", onACCViewChange});

    fireEvent.click(screen.getByRole("button", {name: "ACC"}));
    expect(screen.getByRole("button", {name: /Select SAS123.*emphasized STAR family/})).toHaveAttribute("data-emphasis", "primary");
    const subdued = screen.getByRole("button", {name: /Select TUDLO2.*other STAR family/});
    expect(subdued).toHaveAttribute("data-emphasis", "subdued");
    expect(subdued).toHaveClass("text-[#686868]");
    expect(screen.getByRole("button", {name: /Select SAS123.*emphasized STAR family/})).toHaveClass("text-[#96d796]");
    expect(screen.queryByText("★ TESPI")).not.toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(2);

    fireEvent.change(screen.getByRole("combobox", {name: "ACC STAR family emphasis"}), {target: {value: "ALL"}});
    expect(onACCViewChange).toHaveBeenCalledWith("ALL");
  });

});
