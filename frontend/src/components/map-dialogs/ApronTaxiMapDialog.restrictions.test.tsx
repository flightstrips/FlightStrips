import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApronTaxiMapDialog } from "./ApronTaxiMapDialog";

const state = vi.hoisted(() => ({
  strip: { bay: "TAXI", communication_type: "V", aircraft_type: "A388", aircraft_category: "J", release_point: "" },
  setReleasePoint: vi.fn(),
  move: vi.fn(),
}));

vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state & Record<string, unknown>) => unknown) => selector({
    ...state,
    displayedLayout: "AD",
    airport: "EKCH",
  }),
  useApronOnline: () => true,
  useTwrOnline: () => true,
  useIsTwr: () => false,
  useMyPosition: () => undefined,
  useStrip: () => state.strip,
}));

beforeEach(() => vi.clearAllMocks());

describe("ApronTaxiMapDialog A388 restrictions", () => {
  it("allows V1 but not V2 by chart point", () => {
    render(<ApronTaxiMapDialog open onOpenChange={vi.fn()} callsign="UAE152" />);

    expect(screen.getByRole("button", { name: "V2" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "V1" }));

    expect(state.setReleasePoint).toHaveBeenCalledExactlyOnceWith("UAE152", "V1");
  });

  it("allows V1 but not V2 by manual entry", () => {
    render(<ApronTaxiMapDialog open onOpenChange={vi.fn()} callsign="UAE152" />);
    const input = screen.getByRole("textbox");
    const ok = screen.getByRole("button", { name: "OK" });

    fireEvent.change(input, { target: { value: "V2" } });
    expect(ok).toBeDisabled();
    fireEvent.change(input, { target: { value: "V1" } });
    fireEvent.click(ok);

    expect(state.setReleasePoint).toHaveBeenCalledExactlyOnceWith("UAE152", "V1");
  });
});
