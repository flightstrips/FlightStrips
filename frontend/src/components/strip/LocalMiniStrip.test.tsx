import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Bay } from "@/api/models";
import { LocalMiniStrip } from "./LocalMiniStrip";
import type { StripStatus } from "./types";

const state = vi.hoisted(() => ({
  strips: [] as { callsign: string }[],
  localMarked: {} as Record<string, boolean>,
  openStripContextMenu: vi.fn(),
  selectStrip: vi.fn(),
  acknowledgeUnexpectedChange: vi.fn(),
  transitionAltitude: 5000,
  position: "121.630",
  displayedLayout: "",
}));

const cdm = vi.hoisted(() => ({ tobtBg: "", tsatBg: "" }));
vi.mock("@/hooks/useCDMColors", () => ({ useCDMColors: () => cdm }));

vi.mock("@/store/store-hooks", () => ({
  useControllers: () => [
    { callsign: "EKCH_A_GND", position: "121.730", identifier: "AD", owned_sectors: ["AD"] },
    { callsign: "EKCH_AA_GND", position: "121.630", identifier: "AA", owned_sectors: ["AA"] },
  ],
  useSelectedCallsign: () => null,
  useSelectStrip: () => state.selectStrip,
  useTagRequestArmed: () => false,
  useMarkArmed: () => false,
  useStripTransfers: () => ({}),
  useTransitionAltitude: () => state.transitionAltitude,
  useAirport: () => "EKCH",
  useMetar: () => "EKCH 160950Z 24008KT CAVOK 18/10 Q1013",
  useRunwaySetup: () => ({ runway_status: {} }),
  useWebSocketStore: (selector: (store: typeof state) => unknown) => selector(state),
}));


function renderMini(status: StripStatus, extra: Record<string, unknown> = {}) {
  render(
    <LocalMiniStrip
      status={status}
      callsign="SAS123"
      bay={Bay.Push}
      destination="ESSA"
      stand="A12"
      runway="22R"
      aircraftType="A320"
      tsat="1205"
      eobt="1150"
      tobt="1155"
      {...extra}
    />,
  );
  return screen.getByTestId("local-mini-strip");
}

describe("LocalMiniStrip", () => {
  it.each([
    ["CLR", "80%", false],
    ["CLROK", "88.44%", true],
    ["PUSH", "95%", true],
    ["TAXI-DEP", "95%", true],
    ["TWY-DEP", "95%", true],
  ] as const)("keeps the full %s strip width (%s) at half height", (status, width, hasSi) => {
    const strip = renderMini(status);

    expect(strip.style.width).toBe(width);
    expect(strip.style.height).toBe("2.36dvh");
    expect(screen.queryByTestId("local-mini-owner") !== null).toBe(hasSi);
  });

  it("uses the full bay width when the full strip would", () => {
    expect(renderMini("PUSH", { fullWidth: true }).style.width).toBe("100%");
  });

  it("shows the primary values of the bay's columns", () => {
    renderMini("PUSH");

    expect(screen.getByText("SAS123")).toBeInTheDocument();
    expect(screen.getByText("A12")).toBeInTheDocument();
    expect(screen.getByText("1205")).toBeInTheDocument();
    expect(screen.getByText("22R")).toBeInTheDocument();
  });

  it("shows the owner's name in a plain SI area instead of the ownership colours", () => {
    renderMini("PUSH", { owner: "121.730", myPosition: "118.100" });

    const owner = screen.getByTestId("local-mini-owner");
    expect(owner).toHaveTextContent("AD");
    expect(owner.style.background).toBe("");
    expect(owner.style.backgroundColor).toBe("");
  });

  it.each([
    { name: "keeps the colour of a strip through the apron", routeSectors: ["SQ", "AD", "GW"], isGrey: false },
    { name: "greys a strip bypassing the apron", routeSectors: ["SQ", "GW", "TW"], isGrey: true },
  ])("on a split apron, $name", ({ routeSectors, isGrey }) => {
    state.displayedLayout = "AA";
    const strip = renderMini("PUSH", { owner: "121.730", myPosition: "121.630", routeSectors });
    state.displayedLayout = "";

    const background = (strip.firstElementChild as HTMLElement).style.backgroundColor;
    expect(background === "var(--color-strip-unconcerned)").toBe(isGrey);
  });

  it("leaves the SI area empty when nobody owns the strip", () => {
    renderMini("PUSH");

    expect(screen.getByTestId("local-mini-owner").textContent).toBe("");
  });

  it("keeps the cleared-PDC callsign highlight on clearance strips", () => {
    renderMini("CLROK", { pdcStatus: "CLEARED" });

    expect(screen.getByText("SAS123").parentElement!.style.backgroundColor).toBe("var(--color-pdc-cleared)");
  });

  it.each([
    ["CLR", "1155", "tobtBg"],
    ["CLROK", "1155", "tobtBg"],
    ["PUSH", "1205", "tsatBg"],
  ] as const)("keeps the CDM colour on the %s time cell", (status, time, key) => {
    cdm.tobtBg = "";
    cdm.tsatBg = "";
    cdm[key] = "rgb(255, 0, 0)";
    renderMini(status);

    expect(screen.getByText(time).parentElement!.style.backgroundColor).toBe("rgb(255, 0, 0)");
    cdm[key] = "";
  });

  it("shows QNH and GROUND/AIRBORNE on controlzone strips", () => {
    renderMini("CONTROLZONE", { positionAltitude: 500 });

    expect(screen.getByText("1013")).toBeInTheDocument();
    expect(screen.getByText("AIRBORNE")).toBeInTheDocument();
  });

  it("selects the departure from the strip body", () => {
    state.selectStrip.mockClear();
    state.openStripContextMenu.mockClear();
    renderMini("PUSH", { owner: "121.730", myPosition: "121.730", selectable: true });

    fireEvent.click(screen.getByText("22R"));

    expect(state.selectStrip).toHaveBeenCalledWith("SAS123");
    expect(state.openStripContextMenu).not.toHaveBeenCalled();
  });

  it.each([
    [false, false, "var(--color-strip-dep-bg)", "black"],
    [true, false, "var(--color-runway-closed)", "white"],
    [true, true, "var(--color-runway-confirmed)", "black"],
  ] as const)("colours the TWY-DEP runway cell in DEPART (cleared %s, confirmed %s)", (runwayCleared, runwayConfirmed, colour, text) => {
    renderMini("TWY-DEP", { bay: Bay.Depart, runwayCleared, runwayConfirmed });

    const cell = screen.getByText("22R").parentElement!;
    expect(cell.style.backgroundColor).toBe(colour);
    expect(cell.style.color).toBe(text);
  });

  it("opens the context menu from the callsign so it can be unminimised", () => {
    state.openStripContextMenu.mockClear();
    renderMini("PUSH", { owner: "121.730", myPosition: "121.730" });

    fireEvent.click(screen.getByText("SAS123"));

    expect(state.openStripContextMenu).toHaveBeenCalledWith("SAS123", expect.anything());
  });
});
