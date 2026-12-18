import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { CommunicationType } from "@/api/models";
import { TaxiMapDialog } from "./TaxiMapDialog";

const state = vi.hoisted(() => ({
  strip: { communication_type: "V", aircraft_type: "A35K", aircraft_category: "H", origin: "EKCH", release_point: "F2" },
  openTextPilotMenu: vi.fn(),
  setReleasePoint: vi.fn(),
  acknowledgeUnexpectedChange: vi.fn(),
  move: vi.fn(),
}));

vi.mock("@/store/store-hooks", () => ({
  controllerOwnsTowerSectors: () => false,
  useWebSocketStore: (selector: (value: typeof state & Record<string, unknown>) => unknown) => selector({
    ...state,
    displayedLayout: "",
    layout: "",
    airport: "EKCH",
    controllers: [],
  }),
  useRunwaySetup: () => ({ departure: ["22R"], arrival: [] }),
  useApronOnline: () => false,
  useTwrOnline: () => false,
  useIsTwr: () => true,
  useMyPosition: () => undefined,
  useStrip: () => state.strip,
}));

vi.mock("./MapDialogShell", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./MapDialogShell")>();
  return {
    ...actual,
    MapDialogShell: ({ open, points, onSelect, isPointDisabled, children }: {
      open: boolean;
      points: Array<{ label: string | ((context: never) => string); left: string; top: string; type?: "hp" | "cl" }>;
      onSelect: (label: string, point: { type?: "hp" | "cl" }) => void;
      isPointDisabled: (label: string, point: { type?: "hp" | "cl" }) => boolean;
      children: React.ReactNode;
    }) => open && <>
      {points
        .flatMap((point) => point.label === "A1" || point.label === "V1" || point.label === "V2" ? [{ point, label: point.label }] : [])
        .map(({ point, label }) => <button
          key={label}
          disabled={isPointDisabled(label, point)}
          onClick={() => onSelect(label, point)}
        >
          {label} chart point
        </button>)}
      {children}
    </>,
  };
});

beforeEach(() => {
  vi.clearAllMocks();
  state.strip.communication_type = CommunicationType.Voice;
  state.strip.aircraft_type = "A35K";
  state.strip.aircraft_category = "H";
});

describe("TaxiMapDialog free-text holding points", () => {
  it("blocks manual entry of a holding point when its chart point is restricted", () => {
    state.strip.aircraft_type = "A388";
    state.strip.aircraft_category = "J";
    render(<TaxiMapDialog open onOpenChange={vi.fn()} callsign="SAS123" />);

    expect(screen.getByRole("button", { name: "A1 chart point" })).toBeDisabled();
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "A1" } });
    const okButton = screen.getByRole("button", { name: "OK" });
    expect(okButton).toBeDisabled();
    fireEvent.click(okButton);

    expect(state.setReleasePoint).not.toHaveBeenCalled();
  });

  it("allows V1 but not V2 for an A388 by chart point and manual entry", () => {
    state.strip.aircraft_type = "A388";
    state.strip.aircraft_category = "J";
    render(<TaxiMapDialog open onOpenChange={vi.fn()} callsign="SAS123" />);

    expect(screen.getByRole("button", { name: "V2 chart point" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "V1 chart point" }));
    expect(state.setReleasePoint).toHaveBeenCalledWith("SAS123", "V1");
    state.setReleasePoint.mockClear();

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "V2" } });
    expect(screen.getByRole("button", { name: "OK" })).toBeDisabled();
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "V1" } });
    fireEvent.click(screen.getByRole("button", { name: "OK" }));
    expect(state.setReleasePoint).toHaveBeenCalledWith("SAS123", "V1");
  });

  it("allows manual entry of an unrestricted holding point", () => {
    render(<TaxiMapDialog open onOpenChange={vi.fn()} callsign="SAS123" />);

    fireEvent.change(screen.getByRole("textbox"), { target: { value: "F1" } });
    const okButton = screen.getByRole("button", { name: "OK" });
    expect(okButton).toBeEnabled();
    fireEvent.click(okButton);

    expect(state.setReleasePoint).toHaveBeenCalledWith("SAS123", "F1");
  });

  it("forwards a selection that reverses an unconfirmed change", () => {
    render(<TaxiMapDialog open onOpenChange={vi.fn()} callsign="SAS123" />);
    const input = screen.getByRole("textbox");
    const ok = screen.getByRole("button", { name: "OK" });

    fireEvent.change(input, { target: { value: "F1" } });
    fireEvent.click(ok);
    fireEvent.change(input, { target: { value: "F2" } });
    fireEvent.click(ok);

    expect(state.setReleasePoint.mock.calls).toEqual([["SAS123", "F1"], ["SAS123", "F2"]]);
  });
});
