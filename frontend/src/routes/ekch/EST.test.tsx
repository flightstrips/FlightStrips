import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Bay, CommunicationType, type FrontendStrip } from "@/api/models";
import type { WebSocketState } from "@/store/store";
import EST from "./EST";

const state = vi.hoisted(() => ({
  strips: [] as Partial<FrontendStrip>[],
  move: vi.fn(),
  pickupStrip: vi.fn(),
  cdmDeicePlatformUpdate: vi.fn(),
  startRequestAndTransfer: vi.fn(async () => true),
  prepareStartRequestTransfer: vi.fn(async () => "121.630" as string | null),
  assumeStripAndWait: vi.fn(async () => true),
  openTextPilotMenu: vi.fn(),
  setStartReq: vi.fn(),
  toggleMarked: vi.fn(),
  updateStrip: vi.fn(),
  standArrivalRestrictions: [],
}));

// Hooks must return stable values, as EST derives memoised state from them.
const stable = vi.hoisted(() => ({ list: [], transfers: {}, noop: () => {} }));

vi.mock("@/store/store-hooks.ts", () => ({
  useWebSocketStore: (selector: (value: WebSocketState) => unknown) => selector(state as unknown as WebSocketState),
  useAirport: () => "EKCH",
  useMarkArmed: () => false,
  useMyPosition: () => "121.905",
  useSelectStrip: () => stable.noop,
  useSelectedCallsign: () => null,
  useSatEnabled: () => false,
  useStandAssignments: () => stable.list,
  useStandBlocks: () => stable.list,
  useOccupyStand: () => stable.noop,
  useVacateStand: () => stable.noop,
  useStripTransfers: () => stable.transfers,
}));

vi.mock("@/components/est/standDisplay", () => ({
  deriveEstStandDisplay: (strips: FrontendStrip[]) => ({
    stripsByStand: new Map(strips.map((strip) => [strip.stand, strip])),
    plannedArrivalsByStand: new Map(),
  }),
}));

vi.mock("@/components/est/standBlocking", () => ({
  deriveEstStandBlocking: () => ({ blocked: {}, reasons: {} }),
}));

vi.mock("@/components/est/EstStandCell", () => ({
  default: ({ stand, strip, onClick }: {
    stand: { label: string };
    strip?: FrontendStrip;
    onClick: (stand: string, strip: FrontendStrip | undefined, element: HTMLButtonElement) => void;
  }) => strip
    ? <button type="button" onClick={(event) => onClick(stand.label, strip, event.currentTarget)}>stand {stand.label}</button>
    : null,
}));

vi.mock("@/components/est/EstStandMenu", () => ({
  default: (props: { onStartTransfer: () => void; onPush: () => void; onTaxi: () => void }) => <>
    <button type="button" onClick={props.onStartTransfer}>START REQ+TRF</button>
    <button type="button" onClick={props.onPush}>PUSH</button>
    <button type="button" onClick={props.onTaxi}>TAXI</button>
  </>,
}));

vi.mock("@/components/map-dialogs/PushbackMapDialog", () => ({
  PushbackMapDialog: ({ open, callsign }: { open: boolean; callsign: string }) => open ? <div>pushback map {callsign}</div> : null,
}));
vi.mock("@/components/map-dialogs/ApronTaxiMapDialog", () => ({
  ApronTaxiMapDialog: ({ open, callsign }: { open: boolean; callsign: string }) => open ? <div>apron taxi map {callsign}</div> : null,
}));
vi.mock("@/components/est/EstViewButtons", () => ({ default: () => null }));
vi.mock("@/components/est/EstDeIceDialog", () => ({ default: () => null }));
vi.mock("@/components/est/EstStandStatusDialog", () => ({ default: () => null }));
vi.mock("@/components/FlightPlanDialog", () => ({ default: () => null }));
vi.mock("@/components/StripListPopup.tsx", () => ({ StripListPopup: () => null }));

const STAND = "A7";

function departure(communication: CommunicationType): Partial<FrontendStrip> {
  return { callsign: "SAS123", stand: STAND, origin: "EKCH", bay: Bay.Cleared, owner: "", next_controllers: ["121.630"], previous_controllers: [], communication_type: communication };
}

async function openMenu() {
  render(<EST />);
  fireEvent.click(screen.getByRole("button", { name: `stand ${STAND}` }));
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  state.prepareStartRequestTransfer.mockResolvedValue("121.630");
  state.assumeStripAndWait.mockResolvedValue(true);
});

describe("EST stand menu for text pilots", () => {
  it("opens the SI message with the next station selected instead of transferring directly", async () => {
    state.strips = [departure(CommunicationType.Text)];
    await openMenu();

    await act(async () => fireEvent.click(screen.getByRole("button", { name: "START REQ+TRF" })));

    expect(state.prepareStartRequestTransfer).toHaveBeenCalledWith("SAS123");
    expect(state.startRequestAndTransfer).not.toHaveBeenCalled();
    expect(state.openTextPilotMenu).toHaveBeenCalledWith(expect.objectContaining({
      callsign: "SAS123",
      variant: "si",
      initialSelected: ["freq:121.630"],
      startRequestTransfer: true,
    }));
  });

  it("does not open the SI message when the transfer cannot be prepared", async () => {
    state.strips = [departure(CommunicationType.Text)];
    state.prepareStartRequestTransfer.mockResolvedValue(null);
    await openMenu();

    await act(async () => fireEvent.click(screen.getByRole("button", { name: "START REQ+TRF" })));

    expect(state.openTextPilotMenu).not.toHaveBeenCalled();
  });

  it("assumes without moving and opens the pushback map on PUSH", async () => {
    state.strips = [departure(CommunicationType.Text)];
    await openMenu();

    await act(async () => fireEvent.click(screen.getByRole("button", { name: "PUSH" })));

    expect(state.assumeStripAndWait).toHaveBeenCalledWith("SAS123");
    expect(state.pickupStrip).not.toHaveBeenCalled();
    expect(screen.getByText("pushback map SAS123")).toBeInTheDocument();
  });

  it("assumes without moving and opens the apron taxi map on TAXI", async () => {
    state.strips = [departure(CommunicationType.Text)];
    await openMenu();

    await act(async () => fireEvent.click(screen.getByRole("button", { name: "TAXI" })));

    expect(state.assumeStripAndWait).toHaveBeenCalledWith("SAS123");
    expect(state.pickupStrip).not.toHaveBeenCalled();
    expect(screen.getByText("apron taxi map SAS123")).toBeInTheDocument();
  });

  it("opens no map when the strip could not be assumed", async () => {
    state.strips = [departure(CommunicationType.Text)];
    state.assumeStripAndWait.mockResolvedValue(false);
    await openMenu();

    await act(async () => fireEvent.click(screen.getByRole("button", { name: "TAXI" })));

    expect(screen.queryByText("apron taxi map SAS123")).not.toBeInTheDocument();
  });
});

describe("EST stand menu for voice pilots", () => {
  it("keeps the direct start request transfer and bay moves", async () => {
    state.strips = [departure(CommunicationType.Voice)];
    await openMenu();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "START REQ+TRF" })));
    expect(state.startRequestAndTransfer).toHaveBeenCalledWith("SAS123");
    expect(state.openTextPilotMenu).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: `stand ${STAND}` }));
    fireEvent.click(screen.getByRole("button", { name: "TAXI" }));
    expect(state.pickupStrip).toHaveBeenCalledWith("SAS123", Bay.Taxi);
    expect(screen.queryByText("apron taxi map SAS123")).not.toBeInTheDocument();
  });
});
