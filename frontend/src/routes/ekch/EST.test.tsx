import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Bay, CommunicationType, type FrontendStrip, type ValidationStatus } from "@/api/models";
import type { EstView } from "@/components/est/metadata";
import type { WebSocketState } from "@/store/store";
import EST from "./EST";

const state = vi.hoisted(() => ({
  controllers: [{ callsign: "EKDK_B_CTR", position: "119.555", owned_sectors: [] }],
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
  markArmed: false,
  transfers: {} as Record<string, { from: string; to: string; isTagRequest: boolean }>,
}));

// Hooks must return stable values, as EST derives memoised state from them.
const stable = vi.hoisted(() => ({ list: [], noop: () => {} }));

vi.mock("@/store/store-hooks.ts", () => ({
  useWebSocketStore: (selector: (value: WebSocketState) => unknown) => selector(state as unknown as WebSocketState),
  useAirport: () => "EKCH",
  useMarkArmed: () => state.markArmed,
  useMyPosition: () => "121.905",
  useSelectStrip: () => stable.noop,
  useSelectedCallsign: () => null,
  useSatEnabled: () => false,
  useStandAssignments: () => stable.list,
  useStandBlocks: () => stable.list,
  useOccupyStand: () => stable.noop,
  useVacateStand: () => stable.noop,
  useStripTransfers: () => state.transfers,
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
  default: ({ stand, strip, actionActive, onClick }: {
    stand: { label: string };
    strip?: FrontendStrip;
    actionActive: boolean;
    onClick: (stand: string, strip: FrontendStrip | undefined, element: HTMLButtonElement) => void;
  }) => strip
    ? <button type="button" data-highlighted={actionActive} onClick={(event) => onClick(stand.label, strip, event.currentTarget)}>stand {stand.label}</button>
    : null,
}));

vi.mock("@/components/est/EstStandMenu", () => ({
  default: (props: { onClose: () => void; onStartTransfer: () => void; onPush: () => void; onTaxi: () => void }) => <>
    <button type="button" onClick={props.onStartTransfer}>START REQ+TRF</button>
    <button type="button" onClick={props.onPush}>PUSH</button>
    <button type="button" onClick={props.onTaxi}>TAXI</button>
    <button type="button" onClick={props.onClose}>CLOSE MENU</button>
  </>,
}));

interface MapProps { open: boolean; callsign: string; onOpenChange: (open: boolean) => void; onStripMoved?: () => void; }
function MapButtons({ onOpenChange, onStripMoved }: Pick<MapProps, "onOpenChange" | "onStripMoved">) {
  return <>
    <button type="button" onClick={() => onOpenChange(false)}>CANCEL MAP</button>
    <button type="button" onClick={() => { onOpenChange(false); onStripMoved?.(); }}>INSTRUCTION SENT</button>
  </>;
}
vi.mock("@/components/map-dialogs/PushbackMapDialog", () => ({
  PushbackMapDialog: ({ open, callsign, onOpenChange, onStripMoved }: MapProps) => open ? <div>pushback map {callsign}<MapButtons onOpenChange={onOpenChange} onStripMoved={onStripMoved} /></div> : null,
}));
vi.mock("@/components/map-dialogs/ApronTaxiMapDialog", () => ({
  ApronTaxiMapDialog: ({ open, callsign, onOpenChange, onStripMoved }: MapProps) => open ? <div>apron taxi map {callsign}<MapButtons onOpenChange={onOpenChange} onStripMoved={onStripMoved} /></div> : null,
}));
vi.mock("@/components/est/EstViewButtons", () => ({
  default: ({ view, onViewChange }: { view: EstView; onViewChange: (view: EstView) => void }) =>
    <button type="button" onClick={() => onViewChange(view)}>CHANGE VIEW</button>,
}));
vi.mock("@/components/est/EstDeIceDialog", () => ({ default: () => null }));
vi.mock("@/components/est/EstStandStatusDialog", () => ({ default: () => null }));
vi.mock("@/components/FlightPlanDialog", () => ({
  default: ({ open, callsign }: { open: boolean; callsign: string }) => open ? <div>dcl menu {callsign}</div> : null,
}));
vi.mock("@/components/strip/ValidationStatusDialog", () => ({
  ValidationStatusDialog: ({ callsign, status, onOpenChange, onOpenFlightPlan }: {
    callsign: string;
    status: ValidationStatus;
    onOpenChange: (open: boolean) => void;
    onOpenFlightPlan: () => void;
  }) => <div>
    validation {callsign} {status.message}
    <button type="button" onClick={() => { onOpenFlightPlan(); onOpenChange(false); }}>OPEN DCL MENU</button>
    <button type="button" onClick={() => onOpenChange(false)}>ESC</button>
  </div>,
}));
vi.mock("@/components/StripListPopup.tsx", () => ({ StripListPopup: () => null }));

const STAND = "A7";

function departure(communication: CommunicationType): Partial<FrontendStrip> {
  return { callsign: "SAS123", stand: STAND, origin: "EKCH", bay: Bay.Cleared, owner: "", next_controllers: ["121.630"], previous_controllers: [], communication_type: communication };
}

function click(name: string) {
  return act(async () => { fireEvent.click(screen.getByRole("button", { name })); });
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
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
  state.markArmed = false;
  state.transfers = {};
});

describe("EST PDC validations", () => {
  function withValidation(overrides: Partial<ValidationStatus> = {}): Partial<FrontendStrip>[] {
    return [{
      ...departure(CommunicationType.Voice),
      bay: Bay.NotCleared,
      owner: "119.905",
      validation_status: { issue_type: "PDC INVALID", message: "Wrong SID", owning_position: "119.905", active: true, activation_key: "a", ...overrides },
    }];
  }

  it.each(["PDC INVALID", "CUSTOM PDC"])("opens the validation instead of the stand menu for %s owned by another position", async (issueType) => {
    state.strips = withValidation({ issue_type: issueType });
    await openMenu();
    expect(screen.getByText(/validation SAS123 Wrong SID/)).toBeDefined();
    expect(screen.queryByRole("button", { name: "PUSH" })).toBeNull();
  });

  it.each([
    ["another validation type", { issue_type: "DUPLICATE SQUAWK" }],
    ["an acknowledged PDC validation", { active: false }],
  ])("keeps the stand menu for %s", async (_name, overrides) => {
    state.strips = withValidation(overrides);
    await openMenu();
    expect(screen.queryByText(/validation SAS123/)).toBeNull();
    expect(screen.getByRole("button", { name: "PUSH" })).toBeDefined();
  });

  it("keeps marking ahead of the validation", async () => {
    state.markArmed = true;
    state.strips = withValidation();
    await openMenu();
    expect(state.toggleMarked).toHaveBeenCalledWith("SAS123", true);
    expect(screen.queryByText(/validation SAS123/)).toBeNull();
  });

  it("keeps an active transfer ahead of the validation", async () => {
    state.transfers = { SAS123: { from: "121.905", to: "121.630", isTagRequest: false } };
    state.strips = withValidation();
    await openMenu();
    expect(screen.queryByText(/validation SAS123/)).toBeNull();
  });

  it("closes an open stand menu when a validation arrives", async () => {
    state.strips = withValidation({ active: false });
    const { rerender } = render(<EST />);
    await click(`stand ${STAND}`);
    expect(screen.getByRole("button", { name: "PUSH" })).toBeDefined();
    state.strips = withValidation({ activation_key: "b" });
    rerender(<EST />);
    expect(screen.queryByRole("button", { name: "PUSH" })).toBeNull();
    await click(`stand ${STAND}`);
    expect(screen.getByText(/validation SAS123/)).toBeDefined();
  });

  it("keeps the DCL menu open when a correction clears the validation", async () => {
    state.strips = withValidation();
    const { rerender } = render(<EST />);
    await click(`stand ${STAND}`);
    await click("OPEN DCL MENU");
    state.strips = [{ ...state.strips[0], validation_status: undefined }];
    rerender(<EST />);
    expect(screen.getByText("dcl menu SAS123")).toBeDefined();
  });

  it("closes when resolved elsewhere and does not reopen for a later validation", async () => {
    state.strips = withValidation();
    const { rerender } = render(<EST />);
    await click(`stand ${STAND}`);
    state.strips = withValidation({ active: false });
    rerender(<EST />);
    expect(screen.queryByText(/validation SAS123/)).toBeNull();
    state.strips = withValidation({ activation_key: "b" });
    rerender(<EST />);
    expect(screen.queryByText(/validation SAS123/)).toBeNull();
    await click(`stand ${STAND}`);
    expect(screen.getByText(/validation SAS123/)).toBeDefined();
  });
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

  it("offers a next station without an SI preset as the selected frequency", async () => {
    state.strips = [departure(CommunicationType.Text)];
    state.prepareStartRequestTransfer.mockResolvedValue("119.555");
    await openMenu();

    await click("START REQ+TRF");

    expect(state.openTextPilotMenu).toHaveBeenCalledWith(expect.objectContaining({
      initialSelected: ["freq:119.555"],
      extraStation: { name: "Copenhagen Control", frequency: "119.555" },
      startRequestTransfer: true,
    }));
  });

  it.each(["CLOSE MENU", `stand ${STAND}`, "CHANGE VIEW"])("does not open the SI message after %s supersedes the request", async (action) => {
    state.strips = [departure(CommunicationType.Text)];
    const request = deferred<string | null>();
    state.prepareStartRequestTransfer.mockReturnValue(request.promise);
    await openMenu();

    await click("START REQ+TRF");
    await click(action);
    await act(async () => request.resolve("121.630"));

    expect(state.openTextPilotMenu).not.toHaveBeenCalled();
  });

  it("does not open the SI message after the board is unmounted", async () => {
    state.strips = [departure(CommunicationType.Text)];
    const request = deferred<string | null>();
    state.prepareStartRequestTransfer.mockReturnValue(request.promise);
    const { unmount } = render(<EST />);
    await click(`stand ${STAND}`);
    await click("START REQ+TRF");
    unmount();
    await act(async () => request.resolve("121.630"));

    expect(state.openTextPilotMenu).not.toHaveBeenCalled();
  });

  it.each([
    ["PUSH", "CHANGE VIEW"], ["PUSH", `stand ${STAND}`], ["TAXI", "CHANGE VIEW"], ["TAXI", `stand ${STAND}`],
  ])("opens no %s map after %s supersedes the request", async (button, action) => {
    state.strips = [departure(CommunicationType.Text)];
    const request = deferred<boolean>();
    state.assumeStripAndWait.mockReturnValue(request.promise);
    await openMenu();

    await click(button);
    await click(action);
    await act(async () => request.resolve(true));

    expect(screen.queryByText(/map SAS123/)).not.toBeInTheDocument();
  });

  it("opens only the map of the newest stand action", async () => {
    state.strips = [departure(CommunicationType.Text)];
    const push = deferred<boolean>();
    state.assumeStripAndWait.mockReturnValueOnce(push.promise);
    await openMenu();

    await click("PUSH");
    await click(`stand ${STAND}`);
    await click("TAXI");
    await act(async () => push.resolve(true));

    expect(screen.getByText("apron taxi map SAS123")).toBeInTheDocument();
    expect(screen.queryByText("pushback map SAS123")).not.toBeInTheDocument();
  });

  it.each(["PUSH", "TAXI"])("highlights the stand on %s only once the instruction is sent", async (button) => {
    state.strips = [departure(CommunicationType.Text)];
    await openMenu();
    const stand = screen.getByRole("button", { name: `stand ${STAND}` });

    await click(button);
    expect(stand).toHaveAttribute("data-highlighted", "false");
    await click("CANCEL MAP");
    expect(stand).toHaveAttribute("data-highlighted", "false");

    await click(`stand ${STAND}`);
    await click(button);
    await click("INSTRUCTION SENT");
    expect(stand).toHaveAttribute("data-highlighted", "true");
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
  it("keeps a newer menu open when an older start request transfer completes", async () => {
    state.strips = [departure(CommunicationType.Voice)];
    const request = deferred<boolean>();
    state.startRequestAndTransfer.mockReturnValueOnce(request.promise);
    await openMenu();

    await click("START REQ+TRF");
    await click("CLOSE MENU");
    await click(`stand ${STAND}`);
    await act(async () => request.resolve(true));

    expect(screen.getByRole("button", { name: "PUSH" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: `stand ${STAND}` })).toHaveAttribute("data-highlighted", "true");
  });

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
