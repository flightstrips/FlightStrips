import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Bay, type ClxValidationFault, type EcfmpRestriction } from "@/api/models";
import FlightPlanDialog from "./FlightPlanDialog";

const state = vi.hoisted(() => ({
  position: "121.630", readOnly: false, reconciling: false,
  strip: {
    owner: "121.630",
    callsign: "SAS123", aircraft_type: "B738/M", aircraft_category: "M", destination: "ENGM",
    eobt: "1450", tobt: "1505", tsat: "1500", ttot: "1515", ctot: "", status: "",
    bay: "NOT_CLEARED", runway: "22R", sid: "LANGO2C", heading: 0, remarks: "", route: "",
    assigned_squawk: "1000", release_point: "J4", pdc_state: "NONE", deice_platform: "",
    requested_altitude: 34000,
    phase: "",
    clx_validation: { faults: [] as ClxValidationFault[] },
    ecfmp_restrictions: [] as EcfmpRestriction[],
  },
  cdmReady: vi.fn(),
  clxUpdateTobt: vi.fn(),
  updateStrip: vi.fn(),
  issuePdcClearance: vi.fn(),
  move: vi.fn(),
}));

vi.mock("@/store/store-hooks", () => ({
  useStrip: () => state.strip,
  useInitialCflByRunway: () => ({}),
  useTransitionAltitude: () => 5000,
  useAvailableSids: () => [],
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));
vi.mock("@/components/strip/ArrStandDialog", () => ({ ArrStandDialog: () => null }));
vi.mock("@/components/strip/AltSelectDialog", () => ({ AltSelectDialog: () => null }));
vi.mock("@/components/strip/HdgSelectDialog", () => ({
  HdgSelectDialog: ({ open, onSelect }: { open: boolean; onSelect: (heading: number | undefined) => void }) =>
    open ? <button type="button" onClick={() => onSelect(180)}>Select heading</button> : null,
}));
vi.mock("@/components/strip/SidRnavDialog", () => ({
  SidRnavDialog: ({ open, onSelectSid }: { open: boolean; onSelectSid: (sid: string) => void }) =>
    open ? <button type="button" onClick={() => onSelectSid("LANGO2C")}>Select SID</button> : null,
}));
vi.mock("@/components/strip/RunwayDialog", () => ({ RunwayDialog: () => null }));
vi.mock("@/components/MandatoryRouteDialog", () => ({
  MandatoryRouteDialog: ({ open, onConfirm }: { open: boolean; onConfirm: () => void }) =>
    open ? <button type="button" onClick={onConfirm}>Send mandatory route</button> : null,
}));
vi.mock("@/components/ManualPdcBypassDialog", () => ({ ManualPdcBypassDialog: () => null }));
vi.mock("@/components/est/EstDeIceDialog", () => ({ default: () => null }));

beforeEach(() => {
  vi.clearAllMocks();
  state.strip.status = "";
  state.strip.bay = Bay.NotCleared;
  state.strip.sid = "LANGO2C";
  state.strip.heading = 0;
  state.strip.phase = "";
  state.strip.clx_validation.faults = [];
  state.strip.ecfmp_restrictions = [];
  state.strip.pdc_state = "NONE";
  state.strip.owner = state.position;
  state.strip.route = "DCT LANGO";
  state.strip.destination = "ENGM";
  state.readOnly = false;
  state.reconciling = false;
});

describe("route submissions", () => {
  it("does not submit an unchanged route on blur, including an incoming route change", () => {
    const { rerender } = render(<FlightPlanDialog callsign="SAS123" open />);
    const route = screen.getByRole("textbox", { name: "ROUTE" });
    fireEvent.focus(route);
    state.strip.route = "DCT SORGA";
    rerender(<FlightPlanDialog callsign="SAS123" open />);
    fireEvent.blur(route);
    expect(state.updateStrip).not.toHaveBeenCalled();
    expect(route).toHaveValue("DCT SORGA");
  });

  it("submits an edited route once across Enter and blur", () => {
    render(<FlightPlanDialog callsign="SAS123" open />);
    const route = screen.getByRole("textbox", { name: "ROUTE" });
    fireEvent.focus(route);
    fireEvent.change(route, { target: { value: "DCT SORGA" } });
    fireEvent.keyDown(route, { key: "Enter" });
    fireEvent.blur(route);
    expect(state.updateStrip).toHaveBeenCalledExactlyOnceWith("SAS123", { route: "DCT SORGA" });
  });

  it("disables another position's route and skips an edit if ownership changes during focus", () => {
    const { rerender } = render(<FlightPlanDialog callsign="SAS123" open />);
    const route = screen.getByRole("textbox", { name: "ROUTE" });
    fireEvent.focus(route);
    fireEvent.change(route, { target: { value: "DCT SORGA" } });
    state.strip.owner = "121.730";
    rerender(<FlightPlanDialog callsign="SAS123" open />);
    expect(route).toBeDisabled();
    fireEvent.blur(route);
    expect(state.updateStrip).not.toHaveBeenCalled();
  });
});

describe("clearance SID, heading, and REA controls", () => {
  it("clears the SID when a heading is selected", () => {
    render(<FlightPlanDialog callsign="SAS123" open />);
    fireEvent.click(screen.getByRole("button", { name: "HDG" }));
    fireEvent.click(screen.getByRole("button", { name: "Select heading" }));

    expect(state.updateStrip).toHaveBeenCalledWith("SAS123", { heading: 180, sid: "" });
  });

  it("clears the heading when a SID is selected", () => {
    state.strip.sid = "";
    state.strip.heading = 180;
    render(<FlightPlanDialog callsign="SAS123" open />);
    fireEvent.click(screen.getByRole("button", { name: "SID" }));
    fireEvent.click(screen.getByRole("button", { name: "Select SID" }));

    expect(state.updateStrip).toHaveBeenCalledWith("SAS123", { sid: "LANGO2C", heading: 0 });
  });

  it("allows REA to be clicked again after it has been recorded", () => {
    const { rerender } = render(<FlightPlanDialog callsign="SAS123" open />);
    fireEvent.click(screen.getByRole("button", { name: "REA" }));
    state.strip.status = "REA";
    rerender(<FlightPlanDialog callsign="SAS123" open />);
    fireEvent.click(screen.getByRole("button", { name: "REA" }));

    expect(state.cdmReady).toHaveBeenNthCalledWith(1, "SAS123", true);
    expect(state.cdmReady).toHaveBeenNthCalledWith(2, "SAS123", true);
  });
});

describe("flight-plan TSAT and REA controls", () => {
  it.each([Bay.Taxi, Bay.TaxiLwr, Bay.DeIce, Bay.Depart, Bay.Airborne, Bay.Final, Bay.RwyArr, Bay.TwyArr, Bay.Stand, Bay.Controlzone])(
    "removes TOBT colors and warnings when moving into %s even before validation refreshes",
    (bay) => {
      state.strip.bay = Bay.Cleared;
      state.strip.phase = "I";
      state.strip.clx_validation.faults = [{
        code: "eobt_tobt_past", message: "TOBT and EOBT are in the past",
        nitos_remark: "TOBT and EOBT are in the past", fields: ["eobt", "tobt"],
      }];
      const { rerender } = render(<FlightPlanDialog callsign="SAS123" open />);
      expect(screen.getByDisplayValue("1505").style.backgroundColor).toBe("rgb(220, 38, 38)");
      expect(screen.getByDisplayValue(/TOBT and EOBT are in the past/)).toBeInTheDocument();

      state.strip.bay = bay;
      rerender(<FlightPlanDialog callsign="SAS123" open />);
      expect(screen.getByDisplayValue("1505").style.backgroundColor).toBe("");
      expect(screen.getByDisplayValue("1450").style.backgroundColor).toBe("");
      expect(screen.queryByDisplayValue(/TOBT and EOBT are in the past/)).not.toBeInTheDocument();
    },
  );

  it("makes TSAT read-only with the same disabled styling as TTOT", () => {
    render(<FlightPlanDialog callsign="SAS123" open />);
    const tsat = screen.getByRole("textbox", { name: "TSAT" });
    const ttot = screen.getByRole("textbox", { name: "TTOT" });
    expect(tsat).toBeDisabled();
    expect(tsat).toHaveValue("1500");
    expect(tsat.className).toBe(ttot.className);
    fireEvent.click(tsat);
    expect(state.clxUpdateTobt).not.toHaveBeenCalled();
    expect(state.cdmReady).not.toHaveBeenCalled();
  });

  it("uses a white REA clickspot and renders the persisted REA status instead of a release point", () => {
    const { rerender } = render(<FlightPlanDialog callsign="SAS123" open />);
    const rea = screen.getByRole("button", { name: "REA" });
    expect(rea).toHaveTextContent("");
    expect(rea.style.backgroundColor).toBe("rgb(252, 252, 252)");
    fireEvent.click(rea);
    expect(state.cdmReady).toHaveBeenCalledExactlyOnceWith("SAS123", true);
    expect(state.clxUpdateTobt).not.toHaveBeenCalled();
    state.strip.status = "REA";
    rerender(<FlightPlanDialog callsign="SAS123" open />);
    expect(screen.getByRole("button", { name: "REA" })).toHaveTextContent("REA");
  });
});

describe("ATCC Malmo approval warning", () => {
  it.each(["ESMS", "ESMT", "ESTA", "ESMK"])("highlights %s and adds the coordination remark", (destination) => {
    state.strip.destination = destination;
    render(<FlightPlanDialog callsign="SAS123" open />);

    expect(screen.getByDisplayValue(destination).style.backgroundColor).toBe("rgb(255, 215, 0)");
    const remarks = screen.getByLabelText("INTERNAL remarks") as HTMLTextAreaElement;
    expect(remarks.value).toContain("This destination requires approval from ATCC Malmo.");
    expect(remarks.style.backgroundColor).toBe("rgb(255, 215, 0)");
  });

  it("does not warn for other destinations", () => {
    render(<FlightPlanDialog callsign="SAS123" open />);

    expect(screen.getByDisplayValue("ENGM").style.backgroundColor).toBe("");
    const remarks = screen.getByLabelText("INTERNAL remarks") as HTMLTextAreaElement;
    expect(remarks.value).not.toContain("ATCC Malmo");
    expect(remarks.style.backgroundColor).toBe("");
  });
});

describe("mandatory route with a pending PDC", () => {
  it.each([true, false])("sends the ownership choice with the PDC (assumeOnClear %s)", (assumeOnClear) => {
    state.strip.pdc_state = "REQUESTED";
    state.strip.ecfmp_restrictions = [{ type: "mandatory_route", routes: ["LANGO DCT"] } as EcfmpRestriction];
    render(<FlightPlanDialog callsign="SAS123" open pdcAction="manual" assumeOnClear={assumeOnClear} />);
    fireEvent.click(screen.getByRole("button", { name: "CLD" }));
    fireEvent.click(screen.getByText("Send mandatory route"));

    expect(state.issuePdcClearance).toHaveBeenCalledExactlyOnceWith("SAS123", null, assumeOnClear);
    expect(state.move).not.toHaveBeenCalled();
  });
});
