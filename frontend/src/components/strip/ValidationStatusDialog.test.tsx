import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { FrontendStrip, ValidationStatus } from "@/api/models";
import type { WebSocketState } from "@/store/store";
import { ValidationStatusDialog } from "./ValidationStatusDialog";

const status: ValidationStatus = {
  issue_type: "PDC INVALID",
  message: "Wrong SID",
  owning_position: "119.905",
  active: true,
  activation_key: "a",
  custom_action: { label: "OPEN DCL MENU", action_kind: "open_dcl_menu" },
};

const state = vi.hoisted(() => ({ strips: [] as Partial<FrontendStrip>[] }));

vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: WebSocketState) => unknown) => selector(state as unknown as WebSocketState),
  useStrip: (callsign: string) => state.strips.find((strip) => strip.callsign === callsign),
  useMyPosition: () => "121.905",
  useIsClrDel: () => false,
}));
vi.mock("@/components/FlightPlanDialog", () => ({
  default: ({ open, callsign }: { open: boolean; callsign: string }) => open ? <div>dcl menu {callsign}</div> : null,
}));
vi.mock("@/components/map-dialogs/HoldingPointDialog", () => ({ HoldingPointDialog: () => null }));
vi.mock("@/components/strip/ArrStandDialog", () => ({ ArrStandDialog: () => null }));

beforeEach(() => {
  state.strips = [{ callsign: "SAS123", owner: "119.905", validation_status: status }];
});

describe("OPEN DCL MENU", () => {
  const openDclMenu = () => fireEvent.click(screen.getByRole("button", { name: "OPEN DCL MENU" }));

  it("hands the DCL menu to a parent that owns it", () => {
    const onOpenFlightPlan = vi.fn();
    const onOpenChange = vi.fn();
    render(<ValidationStatusDialog callsign="SAS123" status={status} open onOpenChange={onOpenChange} onOpenFlightPlan={onOpenFlightPlan} />);
    openDclMenu();
    expect(onOpenFlightPlan).toHaveBeenCalledOnce();
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(screen.queryByText("dcl menu SAS123")).toBeNull();
  });

  it("opens its own DCL menu otherwise", () => {
    render(<ValidationStatusDialog callsign="SAS123" status={status} open onOpenChange={() => {}} />);
    openDclMenu();
    expect(screen.getByText("dcl menu SAS123")).toBeDefined();
  });
});
