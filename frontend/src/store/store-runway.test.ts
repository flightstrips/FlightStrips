import { beforeEach, describe, expect, it, vi } from "vitest";
import { ActionType, Bay, EventType, type FrontendStrip, type TacticalStrip } from "@/api/models";
import type { WebSocketClient } from "@/api/websocket";
import { createWebSocketStore, type WebSocketState } from "./store";

describe("runway clearance actions", () => {
  const handlers = new Map<EventType, (event: unknown) => void>();
  const client = {
    send: vi.fn(),
    on: vi.fn((type, handler) => handlers.set(type, handler)),
  };
  const receiveStrip = (strip: FrontendStrip) =>
    handlers.get(EventType.FrontendStripUpdate)!({ ...strip, type: EventType.FrontendStripUpdate });
  const store = createWebSocketStore(client as unknown as WebSocketClient);

  const makeStrip = (callsign: string, bay: Bay, cleared = false, confirmed = false) =>
    ({ callsign, bay, owner: "TWR", sequence: 1, runway: "22L", runway_cleared: cleared, runway_confirmed: confirmed }) as FrontendStrip;

  beforeEach(() => {
    client.send.mockClear();
    store.setState({
      strips: [],
      tacticalStrips: [],
      readOnly: false,
      position: "TWR",
      stripTransfers: {},
    } as Partial<WebSocketState>);
  });

  it.each([true, false])("moves a strip immediately and waits for the server to set confirmed=%s", confirmed => {
    store.setState({
      strips: [makeStrip("FIRST", Bay.Final)],
      tacticalStrips: [{ id: 42, bay: Bay.RwyArr } as TacticalStrip],
    });

    store.getState().move("FIRST", Bay.RwyArr);

    expect(client.send).toHaveBeenCalledWith(expect.objectContaining({ type: ActionType.FrontendMove, callsign: "FIRST" }));
    expect(store.getState().strips[0]).toMatchObject({ bay: Bay.RwyArr, runway_cleared: false, runway_confirmed: false });
    receiveStrip(makeStrip("FIRST", Bay.RwyArr, true, confirmed));
    expect(store.getState().strips[0]).toMatchObject({ runway_cleared: true, runway_confirmed: confirmed });
  });

  it.each([
    [Bay.Final, Bay.RwyArr, true],
    [Bay.TaxiLwr, Bay.Depart, false],
  ] as const)("waits for the server's clearance and placement from %s", (from, to, confirmed) => {
    const strip = makeStrip("FIRST", from);
    store.setState({ strips: [strip] });

    store.getState().runwayClearance("FIRST");

    expect(client.send).toHaveBeenCalledWith({ type: ActionType.FrontendRunwayClearance, callsign: "FIRST" });
    expect(store.getState().strips[0]).toEqual(strip);
    receiveStrip(makeStrip("FIRST", to, true, confirmed));
    expect(store.getState().strips[0]).toMatchObject({ bay: to, runway_cleared: true, runway_confirmed: confirmed });
  });

  it.each([Bay.RwyArr, Bay.Depart])("sends confirmation in %s even with another green strip", bay => {
    store.setState({ strips: [makeStrip("FIRST", bay, true, true), makeStrip("SECOND", bay, true)] });

    store.getState().runwayConfirmation("SECOND");

    expect(client.send).toHaveBeenCalledWith({ type: ActionType.FrontendRunwayConfirmation, callsign: "SECOND" });
    expect(store.getState().strips[1].runway_confirmed).toBe(false);
    receiveStrip(makeStrip("SECOND", bay, true, false));
    expect(store.getState().strips[1].runway_confirmed).toBe(false);
  });

  it("waits for strip updates when resetting and restoring a landing clearance", () => {
    store.setState({ strips: [makeStrip("FIRST", Bay.RwyArr, true, true)] });

    store.getState().resetRunwayClearance("FIRST");
    expect(client.send).toHaveBeenCalledWith({ type: ActionType.FrontendResetRunwayClearance, callsign: "FIRST" });
    expect(store.getState().strips[0].runway_confirmed).toBe(true);
    receiveStrip(makeStrip("FIRST", Bay.RwyArr));

    store.getState().runwayConfirmation("FIRST");
    expect(client.send).toHaveBeenLastCalledWith({ type: ActionType.FrontendRunwayConfirmation, callsign: "FIRST" });
    expect(store.getState().strips[0]).toMatchObject({ runway_cleared: false, runway_confirmed: false });
    receiveStrip(makeStrip("FIRST", Bay.RwyArr, true, true));
    expect(store.getState().strips[0]).toMatchObject({ runway_cleared: true, runway_confirmed: true });
  });

  it("blocks RWY ARR clearance changes for non-owning controllers", () => {
    store.setState({
      position: "APN",
      strips: [makeStrip("FIRST", Bay.RwyArr, true, true)],
    });

    store.getState().resetRunwayClearance("FIRST");
    store.getState().runwayConfirmation("FIRST");

    expect(client.send).not.toHaveBeenCalled();
    expect(store.getState().strips[0]).toMatchObject({ runway_cleared: true, runway_confirmed: true });
  });

  it("blocks moves through bay actions and pickup during a non-tag transfer", () => {
    store.setState({
      strips: [makeStrip("HANDOVER", Bay.Final)],
      stripTransfers: { HANDOVER: { from: "TWR", to: "APP", isTagRequest: false } },
    });

    store.getState().move("HANDOVER", Bay.RwyArr);
    store.getState().moveToControlzone("HANDOVER");
    store.getState().pickupStrip("HANDOVER", Bay.Push);

    expect(client.send).not.toHaveBeenCalled();
    expect(store.getState().strips[0].bay).toBe(Bay.Final);
  });

  it("keeps movement available during a tag request", () => {
    store.setState({
      strips: [makeStrip("TAG", Bay.Final)],
      stripTransfers: { TAG: { from: "TWR", to: "APP", isTagRequest: true } },
    });

    store.getState().move("TAG", Bay.RwyArr);

    expect(client.send).toHaveBeenCalled();
    expect(store.getState().strips[0].bay).toBe(Bay.RwyArr);
  });

});
