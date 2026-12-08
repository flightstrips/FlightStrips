import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Bay } from "@/api/models";
import { ClxHalfStrip } from "./ClxHalfStrip";
import { HALF_STRIP_VARIANT_BG, LIGHT_GRAY_STRIP_FRAME } from "./halfStripFrame";
import { STRIP_FRAME_COLOR } from "./shared";

vi.mock("./shared", async importOriginal => {
  const actual = await importOriginal<typeof import("./shared")>();
  return {
    ...actual,
    useStripBg: (_runway: string | undefined, normalBg: string) => ({ bg: normalBg, textWhite: false }),
  };
});

vi.mock("./DepartureAwareFlightPlanDialog", () => ({
  DepartureAwareFlightPlanDialog: ({ callsign, open }: { callsign: string; open: boolean }) =>
    open ? <div data-testid="clearance-dialog">{callsign}</div> : null,
}));

describe("CLR DEL mini strip clearance", () => {
  it("opens the clearance dialog for a planned departure", () => {
    render(<ClxHalfStrip callsign="SAS123" bay={Bay.NotCleared} />);

    fireEvent.click(screen.getByTestId("clx-half-strip"));

    expect(screen.getByTestId("clearance-dialog")).toHaveTextContent("SAS123");
  });

  it.each([
    ["an arrival", Bay.NotCleared, true],
    ["a cleared departure", Bay.Cleared, false],
  ] as const)("does not offer clearance for %s", (_name, bay, arrival) => {
    render(<ClxHalfStrip callsign="SAS123" bay={bay} arrival={arrival} />);

    fireEvent.click(screen.getByTestId("clx-half-strip"));

    expect(screen.queryByTestId("clearance-dialog")).not.toBeInTheDocument();
  });
});

describe("CLR DEL half-strip background", () => {
  it.each([Bay.Push, Bay.Taxi])("uses gray in bay %s", bay => {
    const { container } = render(<ClxHalfStrip callsign="SAS123" bay={bay} />);

    const strip = container.firstElementChild?.firstElementChild as HTMLElement;
    // Check the assigned theme token; computed styles resolve CSS variables.
    expect(strip.style.backgroundColor).toBe(HALF_STRIP_VARIANT_BG["APN-PUSH"]);
    expect(container.firstElementChild).toHaveStyle({
      backgroundColor: LIGHT_GRAY_STRIP_FRAME,
    });
    expect(container.firstElementChild?.firstElementChild?.firstElementChild).toHaveStyle({
      borderRight: `2px solid ${LIGHT_GRAY_STRIP_FRAME}`,
    });
  });

  it("keeps the normal departure background in other bays", () => {
    const { container } = render(<ClxHalfStrip callsign="SAS123" bay={Bay.Cleared} />);

    const strip = container.firstElementChild?.firstElementChild as HTMLElement;
    expect(strip.style.backgroundColor).toBe("var(--color-strip-dep-bg)");
    const frame = container.firstElementChild as HTMLElement;
    expect(frame.style.backgroundColor).toBe(STRIP_FRAME_COLOR);
  });
});
