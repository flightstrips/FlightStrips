import { render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Bay, type FrontendStrip } from "@/api/models";
import { DepartureAwareFlightPlanDialog } from "./DepartureAwareFlightPlanDialog";

const state = vi.hoisted(() => ({
  strip: undefined as FrontendStrip | undefined,
  isClrDel: false,
  hasStartupBay: true,
}));

vi.mock("@/store/store-hooks", () => ({
  useAirport: () => "EKCH",
  useStrip: () => state.strip,
  useIsClrDel: () => state.isClrDel,
  useHasStartupBay: () => state.hasStartupBay,
}));

vi.mock("@/components/FlightPlanDialog", () => ({
  default: ({ mode, pdcAction, assumeOnClear }: { mode: string; pdcAction: string; assumeOnClear?: boolean }) => (
    <div data-testid="flight-plan-dialog" data-mode={mode} data-pdc-action={pdcAction} data-assume-on-clear={String(!!assumeOnClear)} />
  ),
}));

describe("DepartureAwareFlightPlanDialog", () => {
  beforeEach(() => {
    state.isClrDel = false;
    state.hasStartupBay = true;
    state.strip = {
      callsign: "TEST123",
      origin: "EKCH",
      destination: "EKRK",
      bay: Bay.Stand,
      pdc_state: "NONE",
    } as FrontendStrip;
  });

  it("allows clearance from a planned departure bay when requested", () => {
    render(
      <DepartureAwareFlightPlanDialog
        callsign="TEST123"
        open
        onOpenChange={vi.fn()}
        allowClearanceFromPlannedBay
      />,
    );

    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-mode", "clearance");
    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-pdc-action", "manual");
  });

  it.each([
    ["another scope keeps the clearance in its own STARTUP bay", false, true, "true"],
    ["CLR DEL hands the clearance over as before", true, true, "false"],
    ["a scope without a STARTUP bay uses the configured handover", false, false, "false"],
  ] as const)("%s", (_name, isClrDel, hasStartupBay, assumeOnClear) => {
    state.isClrDel = isClrDel;
    state.hasStartupBay = hasStartupBay;
    state.strip = { ...state.strip!, bay: Bay.NotCleared };

    render(<DepartureAwareFlightPlanDialog callsign="TEST123" open onOpenChange={vi.fn()} />);

    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-mode", "clearance");
    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-assume-on-clear", assumeOnClear);
  });

  it("keeps already-cleared planned departures in view mode", () => {
    state.strip = { ...state.strip!, bay: Bay.Cleared, pdc_state: "CLEARED" };

    render(
      <DepartureAwareFlightPlanDialog
        callsign="TEST123"
        open
        onOpenChange={vi.fn()}
        allowClearanceFromPlannedBay
      />,
    );

    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-mode", "view");
    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-pdc-action", "default");
    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-assume-on-clear", "false");
  });

  it("does not allow clearance for planned arrivals", () => {
    state.strip = { ...state.strip!, origin: "EKRK", destination: "EKCH" };

    render(
      <DepartureAwareFlightPlanDialog
        callsign="TEST123"
        open
        onOpenChange={vi.fn()}
        allowClearanceFromPlannedBay
      />,
    );

    expect(screen.getByTestId("flight-plan-dialog")).toHaveAttribute("data-mode", "view");
  });
});
