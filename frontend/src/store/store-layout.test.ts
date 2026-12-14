import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toast } from "sonner";

import { ActionType, Bay, CommunicationType, EventType, type FrontendInitialEvent, type FrontendStrip, type TacticalStrip } from "@/api/models";
import type { WebSocketClient } from "@/api/websocket";
import { createWebSocketStore } from "./store";
import { getEstDepartureTransferTarget, isEstDepartureTransferActive, isEstDepartureTransferred } from "@/components/est/transferState";

function createMockClient() {
  const handlers = new Map<string, Array<(data: unknown) => void>>();

  return {
    on: vi.fn((eventType: string, handler: (data: unknown) => void) => {
      handlers.set(eventType, [...(handlers.get(eventType) ?? []), handler]);
    }),
    send: vi.fn(),
    reconnect: vi.fn(),
    setReadOnly: vi.fn(),
    _emit: (eventType: string, data: unknown) => {
      handlers.get(eventType)?.forEach((handler) => handler(data));
    },
  } as unknown as WebSocketClient & {
    _emit: (eventType: string, data: unknown) => void;
  };
}

function initialEvent(layout: string): FrontendInitialEvent {
  return {
    type: EventType.FrontendInitial,
    controllers: [],
    strips: [],
    tactical_strips: [],
    me: { callsign: "EKCH_SP_GND", position: "EKCH_SP_GND", identifier: "SQ", section: "GND", owned_sectors: [] },
    airport: "EKCH",
    layout,
    reset_layout: layout,
    callsign: "EKCH_SP_GND",
    runway_setup: { departure: [], arrival: [] },
    coordinations: [],
    messages: [],
    available_sids: [],
    initial_cfl_by_runway: {},
    transition_altitude: 5000,
    read_only: false,
    position_available: true,
    stand_assignment_enabled: false,
    stand_assignments: [],
    stand_blocks: [],
  };
}

function foreignStrip(): FrontendStrip {
  return {
    callsign: "SAS123",
    origin: "EKCH",
    destination: "ENGM",
    alternate: "",
    route: "",
    remarks: "",
    runway: "22R",
    squawk: "1000",
    assigned_squawk: "1000",
    sid: "",
    star: "",
    cleared_altitude: 0,
    requested_altitude: 0,
    heading: 0,
    aircraft_type: "A320",
    aircraft_category: "",
    stand: "A18",
    capabilities: "",
    communication_type: CommunicationType.Unknown,
    eobt: "",
    tobt: "",
    tsat: "",
    ctot: "",
    eldt: "",
    bay: Bay.Stand,
    release_point: "",
    version: 1,
    sequence: 0,
    next_controllers: ["EKCH_AD_GND"],
    previous_controllers: [],
    owner: "EKCH_AA_GND",
    pdc_state: "NONE",
    start_req: false,
    marked: false,
    runway_cleared: false,
    runway_confirmed: false,
    registration: "",
  };
}

describe("session master metadata", () => {
  it("loads the snapshot, follows changes and clears on disconnect or a legacy snapshot", () => {
    const client = createMockClient();
    const store = createWebSocketStore(client);
    client._emit(EventType.FrontendInitial, { ...initialEvent("SEQPLN"), master_callsign: "EKCH_A_TWR" });
    expect(store.getState().masterCallsign).toBe("EKCH_A_TWR");
    client._emit(EventType.FrontendMasterInfo, { master_callsign: "EKDK_FMP" });
    expect(store.getState().masterCallsign).toBe("EKDK_FMP");
    client._emit(EventType.FrontendMasterInfo, { master_callsign: "" });
    expect(store.getState().masterCallsign).toBe("");
    client._emit(EventType.FrontendMasterInfo, { master_callsign: "EKDK_FMP" });
    client._emit(EventType.FrontendInitial, initialEvent("SEQPLN"));
    expect(store.getState().masterCallsign).toBe("");
    client._emit(EventType.FrontendMasterInfo, { master_callsign: "EKDK_FMP" });
    client._emit(EventType.FrontendDisconnect, { reason: "ES disconnected" });
    expect(store.getState().masterCallsign).toBe("");
  });

  describe("EST transfer display lifecycle", () => {
    it("stays hidden across acceptance and reconnect but not rejection or cancellation", () => {
      const client = createMockClient();
      const store = createWebSocketStore(client);
      const position = "EKCH_SP_GND";
      const strip = { ...foreignStrip(), owner: position, bay: Bay.Cleared, start_req: true, tobt: "1420", tsat: "1425" };
      store.setState({ position, strips: [strip] });
      const hidden = () => {
        const state = store.getState();
        const current = state.strips[0];
        return isEstDepartureTransferActive(state.stripTransfers[current.callsign], position, getEstDepartureTransferTarget(current, position))
          || isEstDepartureTransferred(current, position);
      };
      const transfer = { callsign: strip.callsign, from: position, to: "EKCH_AD_GND" };

      expect(hidden()).toBe(false);
      client._emit(EventType.FrontendCoordinationTransferBroadcast, transfer);
      expect(hidden()).toBe(true);
      client._emit(EventType.FrontendCoordinationRejectBroadcast, { callsign: strip.callsign, position: "EKCH_AD_GND" });
      expect(hidden()).toBe(false);
      client._emit(EventType.FrontendCoordinationTransferBroadcast, transfer);
      client._emit(EventType.FrontendCoordinationRejectBroadcast, { callsign: strip.callsign, position });
      expect(hidden()).toBe(false);
      client._emit(EventType.FrontendCoordinationTransferBroadcast, transfer);
      client._emit(EventType.FrontendCoordinationAssumeBroadcast, { callsign: strip.callsign, position: "EKCH_AD_GND" });
      expect(hidden()).toBe(true);
      expect(store.getState().strips[0]).toMatchObject({ owner: "EKCH_AD_GND", previous_controllers: [position], tobt: "1420", tsat: "1425", start_req: true });
      client._emit(EventType.FrontendOwnersUpdate, {
        callsign: strip.callsign, owner: "EKCH_AD_GND", next_owners: ["EKCH_TWR"], previous_owners: [position],
      });
      expect(hidden()).toBe(true);

      client._emit(EventType.FrontendInitial, {
        ...initialEvent("AD"),
        me: { ...initialEvent("AD").me, position },
        strips: [store.getState().strips[0]],
      });
      expect(hidden()).toBe(true);
    });

    it("does not treat a tag request or an unrelated assumption as a completed transfer", () => {
      const client = createMockClient();
      const store = createWebSocketStore(client);
      store.setState({ strips: [foreignStrip()] });
      client._emit(EventType.FrontendCoordinationTagRequestBroadcast, { callsign: "SAS123", from: "EKCH_AA_GND", to: "EKCH_AD_GND" });
      client._emit(EventType.FrontendCoordinationAssumeBroadcast, { callsign: "SAS123", position: "EKCH_AD_GND" });
      expect(store.getState().strips[0].owner).toBe("EKCH_AA_GND");
      expect(store.getState().strips[0].previous_controllers).toEqual([]);
      client._emit(EventType.FrontendCoordinationTransferBroadcast, { callsign: "SAS123", from: "EKCH_AA_GND", to: "EKCH_AD_GND" });
      client._emit(EventType.FrontendCoordinationAssumeBroadcast, { callsign: "SAS123", position: "EKCH_TWR" });
      expect(store.getState().strips[0].owner).toBe("EKCH_AA_GND");
      expect(store.getState().strips[0].previous_controllers).toEqual([]);
    });

    it("handles a snapshot with null previous owners when the transfer is accepted", () => {
      const client = createMockClient();
      const store = createWebSocketStore(client);
      client._emit(EventType.FrontendInitial, {
        ...initialEvent("AD"),
        strips: [{ ...foreignStrip(), previous_controllers: null }],
      });
      client._emit(EventType.FrontendCoordinationTransferBroadcast, { callsign: "SAS123", from: "EKCH_AA_GND", to: "EKCH_AD_GND" });
      client._emit(EventType.FrontendCoordinationAssumeBroadcast, { callsign: "SAS123", position: "EKCH_AD_GND" });
      expect(store.getState().strips[0].previous_controllers).toEqual(["EKCH_AA_GND"]);
    });
  });
});

describe("manual companion layout behavior", () => {
  let client: ReturnType<typeof createMockClient>;
  let store: ReturnType<typeof createWebSocketStore>;

  beforeEach(() => {
    client = createMockClient();
    store = createWebSocketStore(client);
  });
  afterEach(() => { store.dispose(); vi.useRealTimers(); vi.restoreAllMocks(); });

  it.each(["none", "transfer", "tag request"])("reconciles retained selection with a snapshot containing %s", kind => {
    const board = {session_id: 1, airport: "EKCH", environment: "LIVE", instance_id: "own", membership_id: "member", transport_generation: "1", generation: "1", definition_revision: "revision", subscription_id: "old"};
    const snapshot = {...initialEvent("AD"), session_id: 1, board, strips: [foreignStrip()]};
    client._emit(EventType.FrontendInitial, snapshot);
    store.getState().selectStrip("SAS123");
    client._emit(EventType.FrontendDisconnect, {board, read_only: true});
    expect(store.getState().selectedCallsign).toBe("SAS123");
    const coordinations = kind === "none" ? [] : [{callsign: "SAS123", from: "EKCH_AA_GND", to: "EKCH_AD_GND", is_tag_request: kind === "tag request"}];
    client._emit(EventType.FrontendInitial, {...snapshot, board: {...board, subscription_id: "new"}, coordinations});
    expect(store.getState().selectedCallsign).toBe(kind === "transfer" ? null : "SAS123");
    expect(client.send).not.toHaveBeenCalled();
  });

  it("preserves a manual working view and surviving selection while accepting authoritative replacement data", () => {
    const board = {session_id: 1, airport: "EKCH", environment: "LIVE", instance_id: "own", membership_id: "member", transport_generation: "1", generation: "1", definition_revision: "revision", subscription_id: "old"};
    const snapshot = {...initialEvent("AD"), session_id: 1, board, strips: [foreignStrip()]};
    client._emit(EventType.FrontendInitial, snapshot);
    store.getState().setDisplayedLayout("TWTE");
    store.setState({selectedCallsign: "SAS123", validationDialogCallsign: "SAS123"});
    client._emit(EventType.FrontendDisconnect, {board, read_only: true});
    expect(store.getState()).toMatchObject({readOnly: true, displayedLayout: "TWTE", selectedCallsign: "SAS123"});
    client._emit(EventType.FrontendInitial, {...snapshot, board: {...board, generation: "2", subscription_id: "new"}, strips: [{...foreignStrip(), owner: "NEW_OWNER"}]});
    expect(store.getState()).toMatchObject({readOnly: false, displayedLayout: "TWTE", selectedCallsign: "SAS123", validationDialogCallsign: "SAS123"});
    expect(store.getState().strips[0].owner).toBe("NEW_OWNER");
    expect(client.send).not.toHaveBeenCalled();
    client._emit(EventType.FrontendInitial, {...snapshot, strips: []});
    expect(store.getState().selectedCallsign).toBeNull();
    store.setState({selectedCallsign: "SAS123"});
    client._emit(EventType.FrontendInitial, {...snapshot, board: {...board, instance_id: "different-plugin"}});
    expect(store.getState().selectedCallsign).toBeNull();
  });

  it("automatically opens the SEQ PLN scope from the server recommendation", () => {
    client._emit(EventType.FrontendInitial, initialEvent("SEQPLN"));

    expect(store.getState().displayedLayout).toBe("SEQPLN");
    expect(store.getState().followRecommendedLayout).toBe(true);
  });

  it("keeps raw EST as a manual-only layout", () => {
    client._emit(EventType.FrontendInitial, initialEvent("EST"));

    expect(store.getState().displayedLayout).toBe("");
    expect(store.getState().followRecommendedLayout).toBe(true);
  });

  it("follows a live SEQ PLN server recommendation", () => {
    client._emit(EventType.FrontendInitial, initialEvent("AD"));
    client._emit(EventType.FrontendLayoutUpdate, {
      type: EventType.FrontendLayoutUpdate,
      layout: "SEQPLN",
    });

    expect(store.getState().displayedLayout).toBe("SEQPLN");
    expect(store.getState().followRecommendedLayout).toBe(true);
  });

  it("resets a manually selected scope to the frequency-based recommendation", () => {
    client._emit(EventType.FrontendInitial, {
      ...initialEvent("TWTE"),
      reset_layout: "SEQPLN",
    });
    store.getState().setDisplayedLayout("TWTE");

    store.getState().resetLayout();

    expect(store.getState().displayedLayout).toBe("SEQPLN");
    expect(store.getState().followRecommendedLayout).toBe(false);
  });

  it("uses the latest frequency-based recommendation on reset without switching immediately", () => {
    client._emit(EventType.FrontendInitial, initialEvent("AAAD"));
    store.getState().setDisplayedLayout("TWTE");
    client._emit(EventType.FrontendLayoutUpdate, {
      type: EventType.FrontendLayoutUpdate,
      layout: "AAAD",
      reset_layout: "SEQPLN",
    });

    expect(store.getState().displayedLayout).toBe("TWTE");
    store.getState().resetLayout();
    expect(store.getState().displayedLayout).toBe("SEQPLN");
  });

  it("keeps a manually opened EST board after reconnecting", () => {
    client._emit(EventType.FrontendInitial, initialEvent("AD"));
    store.getState().setDisplayedLayout("EST");
    client._emit(EventType.FrontendLayoutUpdate, {
      type: EventType.FrontendLayoutUpdate,
      layout: "AAAD",
    });
    client._emit(EventType.FrontendInitial, initialEvent("AD"));

    expect(store.getState().displayedLayout).toBe("EST");
    expect(store.getState().followRecommendedLayout).toBe(false);
  });

  it("automatically opens AMAN from the server recommendation", () => {
    client._emit(EventType.FrontendInitial, initialEvent("AMAN"));
    expect(store.getState().displayedLayout).toBe("AMAN");
    expect(store.getState().followRecommendedLayout).toBe(true);
  });

  it("follows a live AMAN server recommendation", () => {
    client._emit(EventType.FrontendInitial, initialEvent("AD"));
    client._emit(EventType.FrontendLayoutUpdate, {type: EventType.FrontendLayoutUpdate, layout: "AMAN"});

    expect(store.getState().displayedLayout).toBe("AMAN");
    expect(store.getState().followRecommendedLayout).toBe(true);
  });

  it("keeps a manually opened AMAN board after reconnecting", () => {
    client._emit(EventType.FrontendInitial, initialEvent("AD"));
    store.getState().setDisplayedLayout("AMAN");
    client._emit(EventType.FrontendLayoutUpdate, {type: EventType.FrontendLayoutUpdate, layout: "AAAD"});
    client._emit(EventType.FrontendInitial, initialEvent("AD"));

    expect(store.getState().displayedLayout).toBe("AMAN");
    expect(store.getState().followRecommendedLayout).toBe(false);
  });

  it("sends SI selection without creating coordination or changing the strip locally", () => {
    const strip = { ...foreignStrip(), owner: "EKCH_SP_GND" };
    store.setState({ position: "EKCH_SP_GND", strips: [strip] });

    store.getState().selectNextController("SAS123", "GW");

    expect(client.send).toHaveBeenCalledTimes(1);
    expect(client.send).toHaveBeenCalledWith({
      type: ActionType.FrontendNextControllerSelect,
      callsign: "SAS123",
      sector: "GW",
    });
    expect(store.getState().strips[0]).toEqual(strip);
    expect(store.getState().stripTransfers).toEqual({});
  });

  it("sends a combined startup request and transfer for an owned SEQ PLN strip", async () => {
    store.setState({
      displayedLayout: "SEQPLN",
      position: "EKCH_SP_GND",
      strips: [{ ...foreignStrip(), owner: "EKCH_SP_GND", bay: Bay.Cleared }],
    });

    await expect(store.getState().startRequestAndTransfer("SAS123")).resolves.toBe(true);
    expect(client.send).toHaveBeenCalledWith({
      type: ActionType.FrontendCoordinationTransferRequest,
      callsign: "SAS123",
      to: "EKCH_AD_GND",
      start_req_transfer: true,
    });
  });

  it("waits for the force-assume route before sending EST ready and transfer", async () => {
    store.setState({
      displayedLayout: "EST",
      position: "EKCH_SP_GND",
      strips: [foreignStrip()],
    });

    const transfer = store.getState().startRequestAndTransfer("SAS123");

    expect(client.send).toHaveBeenNthCalledWith(1, {
      type: ActionType.FrontendCoordinationForceAssumeRequest,
      callsign: "SAS123",
      request_id: "SAS123-1",
    });
    client._emit(EventType.FrontendCoordinationForceAssumeResult, {
      type: EventType.FrontendCoordinationForceAssumeResult,
      callsign: "SAS123",
      request_id: "SAS123-1",
      owner: "EKCH_SP_GND",
      next_owners: ["EKCH_AD_GND"],
    });

    await expect(transfer).resolves.toBe(true);
    expect(client.send).toHaveBeenNthCalledWith(2, {
      type: ActionType.FrontendCoordinationTransferRequest,
      callsign: "SAS123",
      to: "EKCH_AD_GND",
      start_req_transfer: true,
    });
  });

  it("prepares an EST text-pilot transfer without sending it and applies the confirmed owner", async () => {
    store.setState({
      displayedLayout: "EST",
      position: "EKCH_B_GND",
      strips: [foreignStrip()],
    });

    const target = store.getState().prepareStartRequestTransfer("SAS123");
    client._emit(EventType.FrontendCoordinationForceAssumeResult, {
      type: EventType.FrontendCoordinationForceAssumeResult,
      callsign: "SAS123",
      request_id: "SAS123-1",
      owner: "EKCH_B_GND",
      next_owners: ["EKCH_C_GND"],
    });

    await expect(target).resolves.toBe("EKCH_C_GND");
    expect(client.send).toHaveBeenCalledTimes(1);
    expect(store.getState().strips[0].owner).toBe("EKCH_B_GND");
    expect(store.getState().strips[0].next_controllers).toEqual(["EKCH_C_GND"]);
  });

  it("assumes a foreign strip and waits for the backend before resolving", async () => {
    store.setState({ displayedLayout: "EST", position: "EKCH_B_GND", strips: [foreignStrip()] });

    const assumed = store.getState().assumeStripAndWait("SAS123");
    expect(client.send).toHaveBeenCalledWith({
      type: ActionType.FrontendCoordinationForceAssumeRequest,
      callsign: "SAS123",
      request_id: "SAS123-1",
    });
    client._emit(EventType.FrontendCoordinationForceAssumeResult, {
      type: EventType.FrontendCoordinationForceAssumeResult,
      callsign: "SAS123",
      request_id: "SAS123-1",
      owner: "EKCH_B_GND",
      next_owners: ["EKCH_C_GND"],
    });

    await expect(assumed).resolves.toBe(true);
    await expect(store.getState().assumeStripAndWait("SAS123")).resolves.toBe(true);
    expect(client.send).toHaveBeenCalledTimes(1);
  });

  it("only rejects the matching pending force-assume transfer", async () => {
    const secondStrip = { ...foreignStrip(), callsign: "SAS456" };
    store.setState({
      displayedLayout: "EST",
      position: "EKCH_SP_GND",
      strips: [foreignStrip(), secondStrip],
    });

    const firstTransfer = store.getState().startRequestAndTransfer("SAS123");
    const secondTransfer = store.getState().startRequestAndTransfer("SAS456");

    client._emit(EventType.FrontendActionRejected, {
      type: EventType.FrontendActionRejected,
      action: ActionType.FrontendCoordinationForceAssumeRequest,
      reason: "not allowed",
      request_id: "SAS123-1",
    });
    await expect(firstTransfer).resolves.toBe(false);
    expect(client.reconnect).not.toHaveBeenCalled();

    client._emit(EventType.FrontendCoordinationForceAssumeResult, {
      type: EventType.FrontendCoordinationForceAssumeResult,
      callsign: "SAS456",
      request_id: "SAS456-2",
      owner: "EKCH_SP_GND",
      next_owners: ["EKCH_AD_GND"],
    });

    await expect(secondTransfer).resolves.toBe(true);
    expect(client.send).toHaveBeenLastCalledWith({
      type: ActionType.FrontendCoordinationTransferRequest,
      callsign: "SAS456",
      to: "EKCH_AD_GND",
      start_req_transfer: true,
    });
  });

  it.each([
    [ActionType.FrontendUpdateStripData, "non-owner cannot modify strip fields"],
    [ActionType.FrontendMove, "pushback timing validation"],
    [ActionType.FrontendReleasePoint, "strip is owned by another controller"],
  ])("reconciles %s without resetting the board", (action, reason) => {
    client._emit(EventType.FrontendInitial, initialEvent("AD"));
    const serverStrip = { ...foreignStrip(), route: "DCT LANGO", bay: Bay.Cleared };
    store.setState({ strips: [{ ...serverStrip, route: "STALE", bay: Bay.Push }],
      displayedLayout: "GND", followRecommendedLayout: false, selectedCallsign: "SAS123",
      validationDialogCallsign: "SAS123", contextMenu: { callsign: "SAS123", x: 1, y: 2 } });
    client._emit(EventType.FrontendActionRejected, {
      type: EventType.FrontendActionRejected,
      action, reason,
    });

    expect(client.reconnect).not.toHaveBeenCalled();
    expect(store.getState().reconciling).toBe(true);
    expect(client.send).toHaveBeenCalledExactlyOnceWith({ type: ActionType.FrontendActionReconciliation, request_id: "refresh-1" });
    store.getState().move("SAS123", Bay.Taxi);
    expect(client.send).toHaveBeenCalledTimes(1);
    client._emit(EventType.FrontendActionReconciliation, {
      ...initialEvent("AD"), type: EventType.FrontendActionReconciliation, request_id: "refresh-1",
      strips: [serverStrip], coordinations: [{ callsign: "SAS123", from: "EKCH_AA_GND", to: "EKCH_AD_GND", is_tag_request: false }],
    });
    expect(store.getState()).toMatchObject({ reconciling: false, readOnly: false,
      displayedLayout: "GND", followRecommendedLayout: false, selectedCallsign: "SAS123",
      validationDialogCallsign: "SAS123", contextMenu: { callsign: "SAS123", x: 1, y: 2 },
      stripTransfers: { SAS123: { from: "EKCH_AA_GND", to: "EKCH_AD_GND" } } });
    expect(store.getState().strips).toEqual([serverStrip]);
    expect(client.send).toHaveBeenCalledTimes(1); // Never replay a rejected command.
    expect(client.setReadOnly).toHaveBeenLastCalledWith(false);
  });

  it("coalesces rejections and keeps writes fenced if refresh fails", () => {
    vi.useFakeTimers();
    client._emit(EventType.FrontendActionRejected, { action: "move", reason: "rejected" });
    client._emit(EventType.FrontendActionRejected, { action: "update_strip_data", reason: "rejected" });
    expect(client.send).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(5_000);
    expect(store.getState().reconciling).toBe(true);
    store.getState().setStartReq("SAS123", true);
    expect(client.send).toHaveBeenCalledTimes(1);
    // A late response to this same request can still recover the state.
    client._emit(EventType.FrontendActionReconciliation, { ...initialEvent("AD"), request_id: "refresh-1" });
    expect(store.getState().reconciling).toBe(false);
    expect(client.reconnect).not.toHaveBeenCalled();
  });

  it("clears refresh and assumption timers on a legacy disconnect", () => {
    vi.useFakeTimers();
    const errors = vi.spyOn(toast, "error");
    store.setState({ strips: [foreignStrip()] });
    store.getState().assumeStrip("SAS123");
    client._emit(EventType.FrontendActionRejected, { action: "move", reason: "rejected" });
    expect(store.getState().reconciling).toBe(true);
    client._emit(EventType.FrontendDisconnect, { read_only: false });
    errors.mockClear();
    vi.mocked(client.send).mockClear();
    vi.advanceTimersByTime(5_000);
    expect(errors).not.toHaveBeenCalled();
    expect(client.send).not.toHaveBeenCalled();
    expect(store.getState().pendingAssumptions).toEqual({});
    // An old in-flight flag must not suppress recovery for the new board.
    client._emit(EventType.FrontendActionRejected, { action: "move", reason: "new rejection" });
    expect(client.send).toHaveBeenCalledExactlyOnceWith({ type: ActionType.FrontendActionReconciliation, request_id: "refresh-2" });
  });

  it("does not loop on a rejected refresh or accept an unrelated response", () => {
    const errors = vi.spyOn(toast, "error");
    client._emit(EventType.FrontendActionRejected, { action: "move", reason: "rejected" });
    client._emit(EventType.FrontendActionReconciliation, { ...initialEvent("AD"), request_id: "old-request" });
    expect(store.getState().reconciling).toBe(true);
    client._emit(EventType.FrontendActionRejected, { action: ActionType.FrontendActionReconciliation, reason: "unavailable" });
    expect(client.send).toHaveBeenCalledTimes(1);
    expect(store.getState().reconciling).toBe(true);
    expect(errors.mock.calls.at(-1)?.[1]).toMatchObject({ dismissible: false, duration: Infinity });
    const retry = errors.mock.calls.at(-1)?.[1]?.action;
    if (!retry || typeof retry !== "object" || !("onClick" in retry)) throw new Error("Missing refresh retry action");
    retry.onClick({} as React.MouseEvent<HTMLButtonElement>);
    expect(client.send).toHaveBeenLastCalledWith({ type: ActionType.FrontendActionReconciliation, request_id: "refresh-2" });
    client._emit(EventType.FrontendActionReconciliation, { ...initialEvent("AD"), request_id: "refresh-1" });
    client._emit(EventType.FrontendActionRejected, { action: ActionType.FrontendActionReconciliation, request_id: "refresh-1", reason: "old failure" });
    expect(store.getState().reconciling).toBe(true);
    client._emit(EventType.FrontendActionReconciliation, { ...initialEvent("AD"), request_id: "refresh-2" });
    expect(store.getState().reconciling).toBe(false);
    expect(client.reconnect).not.toHaveBeenCalled();
  });

  it.each([true, false])("replays tactical creates once whether included in the snapshot: %s", (included) => {
    const created: TacticalStrip = {
      id: 1, session_id: 42, type: "CROSSING", bay: Bay.Depart, label: "CREATED", aircraft: "",
      produced_by: "TWR", owner: "118.580", marked: false, sequence: 1, timer_start: null,
      confirmed: false, confirmed_by: "", created_at: "2026-11-16T20:00:00Z",
    };
    const snapshot = { ...created, label: "SNAPSHOT", confirmed: true };
    const unrelated = { ...created, id: 2 };
    client._emit(EventType.FrontendActionRejected, { action: "move", reason: "rejected" });
    client._emit(EventType.FrontendActionReconciliation, {
      ...initialEvent("AD"), request_id: "refresh-1", tactical_strips: included ? [snapshot, unrelated] : [unrelated],
    });
    client._emit(EventType.FrontendTacticalStripCreated, { strip: created });
    client._emit(EventType.FrontendTacticalStripCreated, { strip: created });
    expect(store.getState().tacticalStrips).toHaveLength(2);
    expect(store.getState().tacticalStrips.find(strip => strip.id === created.id)).toEqual(included ? snapshot : created);
    const updated = { ...created, label: "UPDATED", confirmed: true };
    client._emit(EventType.FrontendTacticalStripUpdated, { strip: updated });
    expect(store.getState().tacticalStrips.filter(strip => strip.id === created.id)).toEqual([updated]);
    client._emit(EventType.FrontendTacticalStripDeleted, { id: created.id });
    expect(store.getState().tacticalStrips).toEqual([unrelated]);
  });

  it.each(["PDC INVALID", "TSAT START REQUEST"])("assumes a locked unowned strip with %s", (issueType) => {
    const position = "118.580";
    store.setState({
      position,
      strips: [{
        ...foreignStrip(), owner: "",
        validation_status: {
          issue_type: issueType, message: "Review warning",
          active: true, activation_key: "key", owning_position: "121.730",
        },
      }],
    });
    store.getState().assumeStrip("SAS123");
    expect(client.send).toHaveBeenCalledExactlyOnceWith({ type: ActionType.FrontendCoordinationAssumeRequest, callsign: "SAS123" });

    client._emit(EventType.FrontendOwnersUpdate, {
      callsign: "SAS123", owner: position, next_owners: [], previous_owners: [],
    });
    store.getState().generateSquawk("SAS123");
    expect(store.getState().validationDialogCallsign).toBe("SAS123");
    expect(client.send).toHaveBeenCalledTimes(1);
  });

  it("allows the current owner to accept an incoming ES coordination", () => {
    const position = "118.580";
    store.setState({ position, strips: [{ ...foreignStrip(), owner: position }],
      stripTransfers: { SAS123: { from: "119.805", to: position, isTagRequest: false } } });
    store.getState().assumeStrip("SAS123");
    store.getState().assumeStrip("SAS123");
    expect(client.send).toHaveBeenCalledExactlyOnceWith({ type: ActionType.FrontendCoordinationAssumeRequest, callsign: "SAS123" });
  });

  it.each([EventType.FrontendStripUpdate, EventType.FrontendOwnersUpdate])(
    "keeps same-owner acceptance pending after unrelated %s", (event) => {
      vi.useFakeTimers();
      const position = "118.580";
      const strip = { ...foreignStrip(), owner: position };
      store.setState({ position, strips: [strip],
        stripTransfers: { SAS123: { from: "119.805", to: position, isTagRequest: false } } });
      store.getState().assumeStrip("SAS123");
      client._emit(event, { ...strip, owner: position, next_owners: strip.next_controllers, previous_owners: [] });
      expect(store.getState().pendingAssumptions.SAS123).toBe(true);
      store.getState().assumeStrip("SAS123");
      expect(client.send).toHaveBeenCalledTimes(1);
      vi.advanceTimersByTime(5_000);
      expect(client.send).toHaveBeenLastCalledWith({ type: ActionType.FrontendActionReconciliation, request_id: "refresh-1" });
    },
  );

  it.each([EventType.FrontendStripUpdate, EventType.FrontendOwnersUpdate])(
    "clears pending assumption when %s confirms an ownership change", (event) => {
      vi.useFakeTimers();
      const position = "118.580";
      const strip = foreignStrip();
      store.setState({ position, strips: [strip] });
      store.getState().assumeStrip("SAS123");
      client._emit(event, { ...strip, owner: position, next_owners: [], previous_owners: [] });
      expect(store.getState().pendingAssumptions.SAS123).toBeUndefined();
      vi.advanceTimersByTime(5_000);
      expect(client.send).toHaveBeenCalledTimes(1);
    },
  );

  it("clears a same-owner pending acceptance when its coordination completes", () => {
    vi.useFakeTimers();
    const position = "118.580";
    store.setState({ position, strips: [{ ...foreignStrip(), owner: position }],
      stripTransfers: { SAS123: { from: "119.805", to: position, isTagRequest: false } } });
    store.getState().assumeStrip("SAS123");
    client._emit(EventType.FrontendCoordinationAssumeBroadcast, { callsign: "SAS123", position });
    expect(store.getState().pendingAssumptions.SAS123).toBeUndefined();
    vi.advanceTimersByTime(5_000);
    expect(client.send).toHaveBeenCalledTimes(1);
  });

  it("sends one assumption until confirmed and leaves newer transfers alone", () => {
    vi.useFakeTimers();
    store.setState({ position: "EKCH_SP_GND", strips: [foreignStrip()] });
    for (let i = 0; i < 9; i++) store.getState().assumeStrip("SAS123");
    expect(client.send).toHaveBeenCalledExactlyOnceWith({ type: ActionType.FrontendCoordinationAssumeRequest, callsign: "SAS123" });
    expect(store.getState().pendingAssumptions.SAS123).toBe(true);
    client._emit(EventType.FrontendCoordinationTransferBroadcast, { callsign: "SAS123", from: "EKCH_AA_GND", to: "EKCH_SP_GND" });
    client._emit(EventType.FrontendCoordinationAssumeBroadcast, { callsign: "SAS123", position: "EKCH_SP_GND" });
    client._emit(EventType.FrontendCoordinationTransferBroadcast, { callsign: "SAS123", from: "EKCH_SP_GND", to: "EKCH_AD_GND" });
    store.getState().assumeStrip("SAS123");
    expect(store.getState().pendingAssumptions.SAS123).toBeUndefined();
    vi.advanceTimersByTime(5_000);
    expect(client.send).toHaveBeenCalledTimes(1);
    expect(store.getState().stripTransfers.SAS123.to).toBe("EKCH_AD_GND");
  });

  it("refreshes an unconfirmed assumption without resending it", () => {
    vi.useFakeTimers();
    store.setState({ strips: [foreignStrip()] });
    store.getState().assumeStrip("SAS123");
    vi.advanceTimersByTime(5_000);
    expect(client.send).toHaveBeenLastCalledWith({ type: ActionType.FrontendActionReconciliation, request_id: "refresh-1" });
    expect(client.send).toHaveBeenCalledTimes(2);
    client._emit(EventType.FrontendActionReconciliation, { ...initialEvent("AD"), request_id: "refresh-1", strips: [foreignStrip()] });
    expect(store.getState().pendingAssumptions).toEqual({});
  });

  it.each(["B/C", "K2"])("coordinates release point %s on an arrival owned by another controller", (releasePoint) => {
    const strip = { ...foreignStrip(), origin: "ENGM", destination: "EKCH", bay: Bay.TwyArr, release_point: "K1" };
    store.setState({ position: "EKCH_SP_GND", strips: [strip] });

    store.getState().setReleasePoint(strip.callsign, releasePoint);

    expect(client.send).toHaveBeenCalledExactlyOnceWith({
      type: ActionType.FrontendReleasePoint,
      callsign: strip.callsign,
      release_point: releasePoint,
    });
    client._emit(EventType.FrontendReleasePoint, { callsign: strip.callsign, release_point: releasePoint });
    expect(store.getState().strips[0]).toMatchObject({ owner: strip.owner, release_point: releasePoint });
  });

  it("sends a release point reversal before the server echoes the first change", () => {
    const strip = { ...foreignStrip(), bay: Bay.TwyArr, release_point: "K1" };
    store.setState({ position: "EKCH_SP_GND", strips: [strip] });

    store.getState().setReleasePoint(strip.callsign, "K2");
    store.getState().setReleasePoint(strip.callsign, "K1");
    store.getState().setReleasePoint(strip.callsign, "K1");

    expect(client.send).toHaveBeenCalledTimes(2);
    expect(client.send).toHaveBeenNthCalledWith(2, {
      type: ActionType.FrontendReleasePoint,
      callsign: strip.callsign,
      release_point: "K1",
    });
    client._emit(EventType.FrontendReleasePoint, { callsign: strip.callsign, release_point: "K2" });
    store.getState().setReleasePoint(strip.callsign, "K1");
    expect(client.send).toHaveBeenCalledTimes(2);
    client._emit(EventType.FrontendReleasePoint, { callsign: strip.callsign, release_point: "K1" });
    expect(store.getState().strips[0].release_point).toBe("K1");
  });

  it("skips unchanged edits and keeps owner-only field changes blocked after handoff", () => {
    const strip = { ...foreignStrip(), owner: "EKCH_SP_GND", route: "DCT LANGO", eobt: "1450" };
    store.setState({ position: "EKCH_SP_GND", strips: [strip] });
    store.getState().updateStrip("SAS123", { route: strip.route, eobt: " 1450 " });
    store.getState().assignRunway("SAS123", strip.runway);
    expect(client.send).not.toHaveBeenCalled();
    client._emit(EventType.FrontendOwnersUpdate, { callsign: "SAS123", owner: "EKCH_AD_GND", next_owners: [], previous_owners: [] });
    store.getState().updateStrip("SAS123", { route: "OTHER", heading: 180 });
    store.getState().assignRunway("SAS123", "04L");
    store.getState().setReleasePoint("SAS123", "J4");
    expect(client.send).not.toHaveBeenCalled();
    expect(store.getState().strips[0].route).toBe(strip.route);
    expect(store.getState().strips[0].runway).toBe(strip.runway);
  });
});
