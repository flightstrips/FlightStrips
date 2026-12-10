import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Bay, type FrontendStrip } from "@/api/models";
import { useLocalHiddenStrips } from "@/store/localHiddenStrips";
import { HiddenStripsDialog } from "./HiddenStripsDialog";

const state = vi.hoisted(() => ({
  strips: [] as FrontendStrip[],
  selectStrip: vi.fn(),
}));

vi.mock("@/store/store-hooks", () => ({
  useStrips: () => state.strips,
  useAirport: () => "EKCH",
  useMyPosition: () => "121.905",
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));
vi.mock("@/components/strip/Strip.tsx", () => ({
  Strip: ({ strip, ignoreLocalHidden }: { strip: FrontendStrip; ignoreLocalHidden?: boolean }) => (
    <div data-testid="hidden-row" data-ignore-local-hidden={String(!!ignoreLocalHidden)}>{strip.callsign}</div>
  ),
}));

describe("HiddenStripsDialog", () => {
  beforeEach(() => {
    vi.stubGlobal("ResizeObserver", class {
      observe() {}
      disconnect() {}
    });
    state.strips = [
      { callsign: "SAS2", origin: "ESSA", destination: "EKCH", bay: Bay.Final, eldt: "1210" },
      { callsign: "KLM1", origin: "EHAM", destination: "EKCH", bay: Bay.Stand, eldt: "1205" },
      { callsign: "NAX3", origin: "ENGM", destination: "EKCH", bay: Bay.Final, eldt: "1220" },
      { callsign: "DEP1", origin: "EKCH", destination: "ESSA", bay: Bay.Push },
    ] as FrontendStrip[];
    useLocalHiddenStrips.setState({ hidden: ["SAS2", "KLM1", "DEP1"], shown: [] });
  });

  it("lists every locally hidden arrival, sorted like the ARR menu", () => {
    render(<HiddenStripsDialog open onOpenChange={vi.fn()} />);

    expect(screen.getByText("HIDDEN")).toBeInTheDocument();
    const rows = screen.getAllByTestId("hidden-row");
    expect(rows.map((row) => row.textContent)).toEqual(["KLM1", "SAS2"]);
    expect(rows.every((row) => row.dataset.ignoreLocalHidden === "true")).toBe(true);
  });

  it("offers the ARR sort options", () => {
    render(<HiddenStripsDialog open onOpenChange={vi.fn()} />);

    fireEvent.click(screen.getByText("SORT"));
    const dialog = screen.getByRole("dialog");
    for (const label of ["ETA", "CALLSIGN", "ADEP"]) {
      expect(within(dialog).getByText(label)).toBeInTheDocument();
    }
  });

  it("brings back only the picked arrival and closes", () => {
    const onOpenChange = vi.fn();
    render(<HiddenStripsDialog open onOpenChange={onOpenChange} />);

    fireEvent.click(screen.getByText("SAS2"));

    expect(useLocalHiddenStrips.getState().hidden).toEqual(["KLM1", "DEP1"]);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("marks a restored arrival as shown so default planned-view hiding cannot keep it hidden", () => {
    render(<HiddenStripsDialog open onOpenChange={vi.fn()} />);

    fireEvent.click(screen.getByText("SAS2"));

    expect(useLocalHiddenStrips.getState().shown).toContain("SAS2");
  });

  it("keeps the controller's current selection when restoring", () => {
    state.selectStrip.mockClear();
    render(<HiddenStripsDialog open onOpenChange={vi.fn()} />);

    fireEvent.click(screen.getByText("SAS2"));

    expect(state.selectStrip).not.toHaveBeenCalled();
  });

  it.each(["Enter", " "])("restores an arrival from the keyboard (%j)", (key) => {
    render(<HiddenStripsDialog open onOpenChange={vi.fn()} />);

    const row = screen.getByRole("button", { name: "SAS2" });
    expect(row).toHaveAttribute("tabindex", "0");
    fireEvent.keyDown(row, { key });

    expect(useLocalHiddenStrips.getState().hidden).toEqual(["KLM1", "DEP1"]);
  });

  it("brings back an arrival even while a validation is active", () => {
    state.strips = state.strips.map((strip) =>
      strip.callsign === "SAS2"
        ? { ...strip, owner: "121.905", validation_status: { issue_type: "WRONG SQUAWK", message: "", owning_position: "121.905", active: true, activation_key: "k1" } } as FrontendStrip
        : strip,
    );
    const onOpenChange = vi.fn();
    render(<HiddenStripsDialog open onOpenChange={onOpenChange} />);

    fireEvent.click(screen.getByText("SAS2"));

    expect(useLocalHiddenStrips.getState().hidden).toEqual(["KLM1", "DEP1"]);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("renders nothing when closed", () => {
    render(<HiddenStripsDialog open={false} onOpenChange={vi.fn()} />);

    expect(screen.queryByText("HIDDEN")).not.toBeInTheDocument();
  });
});
