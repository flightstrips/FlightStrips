import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { HoldingPointDialog } from "./HoldingPointDialog";

const state = vi.hoisted(() => ({
  strip: { communication_type: "V", aircraft_type: "A388", aircraft_category: "J", release_point: "" },
  setReleasePoint: vi.fn(),
}));

vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
  useMyPosition: () => undefined,
  useStrip: () => state.strip,
}));

describe("HoldingPointDialog aircraft restrictions", () => {
  it("offers only V1 to an A388 on runway 22L", () => {
    render(<HoldingPointDialog open onOpenChange={vi.fn()} callsign="UAE152" runway="22L" />);

    expect(screen.getByRole("button", { name: "V2" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "I" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "V1" }));

    expect(state.setReleasePoint).toHaveBeenCalledExactlyOnceWith("UAE152", "V1");
  });
});
