import { fireEvent, render } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Bay, type FrontendController, type ValidationStatus } from "@/api/models";
import { SortableStrip } from "@/components/bays/SortableBay";
import { SIBox } from "./SIBox";

const state = vi.hoisted(() => ({
  pendingAssumptions: {} as Record<string, boolean>,
  strips: [] as { callsign: string; communication_type: string; validation_status?: ValidationStatus }[],
  controllers: [] as FrontendController[],
  textPilotReadbacks: {} as Record<string, boolean>, layout: "", displayedLayout: "", callsign: "EKCH_GND",
}));
const openTextPilotMenu = vi.hoisted(() => vi.fn());
const assumeStrip = vi.hoisted(() => vi.fn());
const transferStrip = vi.hoisted(() => vi.fn());
const startRequestAndTransfer = vi.hoisted(() => vi.fn().mockResolvedValue(true));
const openStripContextMenu = vi.hoisted(() => vi.fn());
const acceptTagRequest = vi.hoisted(() => vi.fn());

vi.mock("@/store/store-hooks", () => ({
  useControllers: () => state.controllers,
  useWebSocketStore: (selector: (state: Record<string, unknown>) => unknown) => selector({
    ...state,
    openTextPilotMenu,
    transferStrip,
    startRequestAndTransfer,
    assumeStrip,
    openStripContextMenu,
    acceptTagRequest,
  }),
}));

describe("tag request SI identifier", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    state.strips = [];
    state.layout = "";
    state.displayedLayout = "";
    state.textPilotReadbacks = {};
    state.controllers = [
      { position: "121.730", identifier: "AD" },
      { position: "118.105", identifier: "TE" },
    ] as FrontendController[];
  });

  it.each(["121.905", "118.105", "121.730"])("shows the requester instead of the route target to position %s", myPosition => {
    const { container } = render(
      <SIBox
        callsign="SAS123"
        bay={Bay.Cleared}
        owner="121.905"
        myPosition={myPosition}
        nextControllers={["121.730"]}
        nextDisplay={{ label: "AD", frequency: "121.730" }}
        transferFrom="121.905"
        transferringTo="118.105"
        isTagRequest
      />,
    );

    expect(container.firstElementChild).toHaveTextContent("TE");
    if (myPosition === "121.905") {
      fireEvent.click(container.firstElementChild!);
      expect(acceptTagRequest).toHaveBeenCalledWith("SAS123");
      expect(transferStrip).not.toHaveBeenCalled();
    }
  });

  it.each([Bay.Depart, Bay.Airborne, Bay.Stand, Bay.Taxi])("shows the requester in %s even when the ordinary label is hidden", bay => {
    const { container } = render(
      <SIBox callsign="SAS123" bay={bay} hideLabel transferFrom="121.905" transferringTo="118.105"
        nextDisplay={{ label: "AD", frequency: "121.730" }} isTagRequest />,
    );
    expect(container.firstElementChild).toHaveTextContent("TE");
  });

  it("falls back to the requester's position if the controller is unavailable", () => {
    state.controllers = [];
    const { container } = render(<SIBox callsign="SAS123" transferFrom="121.905" transferringTo="118.105" isTagRequest />);
    expect(container.firstElementChild).toHaveTextContent("118.105");
  });

  it("restores the normal route label when the request ends", () => {
    const props = {
      callsign: "SAS123", bay: Bay.Cleared, owner: "121.905", myPosition: "121.905",
      nextControllers: ["121.730"], nextDisplay: { label: "AD", frequency: "121.730" },
    };
    const { container, rerender } = render(<SIBox {...props} transferFrom="121.905" transferringTo="118.105" isTagRequest />);
    expect(container.firstElementChild).toHaveTextContent("TE");
    rerender(<SIBox {...props} />);
    expect(container.firstElementChild).toHaveTextContent("AD");
  });
});

describe("startup SI transfer", () => {
  beforeEach(() => {
    state.pendingAssumptions = {};
    state.strips = []; state.controllers = []; state.layout = ""; state.textPilotReadbacks = {};
    openTextPilotMenu.mockClear(); assumeStrip.mockClear();
    transferStrip.mockClear();
    startRequestAndTransfer.mockClear();
    openStripContextMenu.mockClear();
  });

  it("lets the SI click assume a locked unowned strip in a sortable bay", () => {
    state.strips = [{
      callsign: "SAS123",
      communication_type: "TEXT",
      validation_status: {
        issue_type: "TSAT START REQUEST", message: "Outside the TSAT window",
        active: true, activation_key: "key", owning_position: "118.105",
      },
    }];
    const onValidationClick = vi.fn();
    const { container } = render(
      <SortableStrip callsign="SAS123" validationBlocked onValidationClick={onValidationClick}>
        <SIBox callsign="SAS123" bay={Bay.Cleared} myPosition="118.105" nextControllers={["118.105"]} />
      </SortableStrip>,
    );

    fireEvent.click(container.querySelector("[data-assume-unowned]")!);
    expect(assumeStrip).toHaveBeenCalledExactlyOnceWith("SAS123");
    expect(onValidationClick).not.toHaveBeenCalled();
    expect(openTextPilotMenu).not.toHaveBeenCalled();
  });

  it("ignores an assume click while the store awaits confirmation", () => {
    state.pendingAssumptions.SAS123 = true;
    const { container } = render(<SIBox callsign="SAS123" bay="TAXI" owner="121.730"
      myPosition="121.630" transferFrom="121.730" transferringTo="121.630" />);
    fireEvent.click(container.firstElementChild!);
    expect(assumeStrip).not.toHaveBeenCalled();
  });

  it("uses the reduced font size for the SI indicator", () => {
    const { container } = render(<SIBox callsign="SAS123" />);

    expect((container.firstElementChild as HTMLElement).style.fontSize).toBe("0.98vw");
  });

  it("sends a startup request with the transfer for backend TSAT validation", () => {
    const { container } = render(
      <SIBox
        callsign="SAS123"
        bay="CLEARED"
        owner="121.905"
        nextControllers={["121.730"]}
        myPosition="121.905"
        startRequestTransfer
      />,
    );
    const si = container.firstElementChild!;
    fireEvent.click(si);
    expect(startRequestAndTransfer).toHaveBeenCalledWith("SAS123");
    expect(transferStrip).not.toHaveBeenCalled();
  });

  it("keeps ordinary SI transfers on the normal action", () => {
    const { container } = render(
      <SIBox callsign="SAS123" bay="CLEARED" owner="121.905" nextControllers={["121.730"]} myPosition="121.905" />,
    );

    fireEvent.click(container.firstElementChild!);
    expect(transferStrip).toHaveBeenCalledWith("SAS123", "121.730");
    expect(startRequestAndTransfer).not.toHaveBeenCalled();
  });

  it("opens the callsign menu to recall a transfer initiated by this controller", () => {
    const { container } = render(
      <SIBox
        callsign="SAS123"
        bay="CLEARED"
        owner="121.905"
        myPosition="121.905"
        transferFrom="121.905"
        transferringTo="121.730"
      />,
    );

    fireEvent.click(container.firstElementChild!, { clientX: 120, clientY: 80 });

    expect(openStripContextMenu).toHaveBeenCalledWith("SAS123", { x: 120, y: 80 });
    expect(transferStrip).not.toHaveBeenCalled();
  });

  it("accepts an incoming transfer when the receiving controller clicks the SI field", () => {
    const { container } = render(
      <SIBox
        callsign="SAS123"
        bay="CLEARED"
        owner="121.905"
        myPosition="121.730"
        transferFrom="121.905"
        transferringTo="121.730"
      />,
    );

    fireEvent.click(container.firstElementChild!);

    expect(assumeStrip).toHaveBeenCalledWith("SAS123");
    expect(openStripContextMenu).not.toHaveBeenCalled();
    expect(transferStrip).not.toHaveBeenCalled();
  });
});

describe("text-pilot SI entry points", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    state.strips = [{ callsign: "SAS123", communication_type: "T" }];
    state.controllers = []; state.layout = ""; state.textPilotReadbacks = {};
  });
  it.each(["121.905", "121.730", ""])("opens the text menu with owner=%s without an immediate transfer", owner => {
    const { container } = render(<SIBox callsign="SAS123" owner={owner} myPosition="121.905" nextControllers={["121.730"]} />);
    fireEvent.click(container.firstElementChild!);
    expect(openTextPilotMenu).toHaveBeenCalledWith(expect.objectContaining({ variant: "si" }));
    expect(transferStrip).not.toHaveBeenCalled(); expect(assumeStrip).not.toHaveBeenCalled();
  });
  it("accepts an incoming text-pilot handover without opening either menu", () => {
    const { container } = render(<SIBox callsign="SAS123" owner="121.730" myPosition="121.905" transferFrom="121.730" transferringTo="121.905" />);
    fireEvent.click(container.firstElementChild!);
    expect(assumeStrip).toHaveBeenCalledWith("SAS123");
    expect(openStripContextMenu).not.toHaveBeenCalled();
    expect(openTextPilotMenu).not.toHaveBeenCalled();
  });
  it("opens the callsign menu for an outgoing text-pilot handover", () => {
    const { container } = render(<SIBox callsign="SAS123" owner="121.905" myPosition="121.905" transferFrom="121.905" transferringTo="121.730" />);
    fireEvent.click(container.firstElementChild!);
    expect(openStripContextMenu).toHaveBeenCalledWith("SAS123", { x: 0, y: 0 });
    expect(openTextPilotMenu).not.toHaveBeenCalled();
    expect(transferStrip).not.toHaveBeenCalled();
  });
  it("preselects readback only on the first SEQ/PLN submission", () => {
    state.layout = "SEQPLN";
    const props = { callsign: "SAS123", owner: "121.905", myPosition: "121.905", nextControllers: ["121.730"] };
    const { container, rerender } = render(<SIBox {...props} />);
    fireEvent.click(container.firstElementChild!);
    expect(openTextPilotMenu).toHaveBeenLastCalledWith(expect.objectContaining({ initialSelected: ["readback"], readbackKey: "EKCH_GND:SAS123" }));
    state.textPilotReadbacks["EKCH_GND:SAS123"] = true;
    rerender(<SIBox {...props} />); fireEvent.click(container.firstElementChild!);
    expect(openTextPilotMenu).toHaveBeenLastCalledWith(expect.objectContaining({ initialSelected: ["freq:121.730"] }));
  });
  it.each([undefined, { label: "F", frequency: "120.205" }])("selects a next controller without an SI preset (display %j)", nextDisplay => {
    state.controllers = [{ callsign: "EKDK_B_CTR", position: "119.555", owned_sectors: [] }] as unknown as FrontendController[];
    const { container } = render(<SIBox callsign="SAS123" owner="121.905" myPosition="121.905" nextControllers={["119.555"]} nextDisplay={nextDisplay} />);
    fireEvent.click(container.firstElementChild!);
    expect(openTextPilotMenu).toHaveBeenCalledWith(expect.objectContaining({
      initialSelected: ["freq:119.555"], extraStation: { name: "Copenhagen Control", frequency: "119.555" },
    }));
  });
  it("does not select a next controller without an SI preset that is offline", () => {
    state.controllers = [];
    const { container } = render(<SIBox callsign="SAS123" owner="121.905" myPosition="121.905" nextControllers={["119.555"]} />);
    fireEvent.click(container.firstElementChild!);
    expect(openTextPilotMenu).toHaveBeenCalledWith(expect.objectContaining({ initialSelected: [], extraStation: undefined }));
  });
  it("preselects readback and covered apron in delivery's cleared bay", () => {
    state.layout = "CLX";
    state.controllers = [{ callsign: "EKCH_TWR", position: "118.105", owned_sectors: ["SEQ"] }] as FrontendController[];
    const { container } = render(<SIBox callsign="SAS123" bay="CLEARED" owner="121.905" myPosition="121.905" />);
    fireEvent.click(container.firstElementChild!);
    expect(openTextPilotMenu).toHaveBeenCalledWith(expect.objectContaining({ initialSelected: ["readback", "freq:121.905"] }));
  });
});
