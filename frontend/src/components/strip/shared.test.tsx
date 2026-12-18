import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { MouseEvent as ReactMouseEvent } from "react";
import { Bay } from "@/api/models";
import { canForceAssumeStrip, COLOR_CLOSED_RWY, COLOR_UNCONCERNED_BG, getStripFrameColor, getValidationBlockedCursor, SELECTION_COLOR, useNextFrequencyDisplay, useSplitSectors, useStripBg, useStripCallsignInteraction } from "./shared";

const storeState = vi.hoisted(() => ({
  strips: [] as Array<Record<string, unknown>>,
  openStripContextMenu: vi.fn(),
  requestTag: vi.fn(),
  toggleMarked: vi.fn(),
  setLocalMarked: vi.fn(),
  setMarkArmed: vi.fn(),
  markArmed: false,
  localMarked: {} as Record<string, boolean>,
  selectStrip: vi.fn(),
  stripTransfers: {} as Record<string, { from: string; to: string; isTagRequest: boolean }>,
  runwayStatus: {} as Record<string, string>,
  displayedLayout: "",
  position: "",
  controllers: undefined as Array<{ position: string; owned_sectors: string[] }> | undefined,
}));

vi.mock("@/store/store-hooks", () => ({
  useControllers: () => storeState.controllers ?? [
    {
      callsign: "EKCH_A_TWR",
      position: "118.105",
      identifier: "TE",
      section: "TWR",
      owned_sectors: ["TE"],
    },
    {
      callsign: "EKCH_SP_GND",
      position: "121.905",
      identifier: "SQ",
      section: "GND",
      owned_sectors: ["AA", "SQ"],
    },
  ],
  useSelectedCallsign: () => null,
  useSelectStrip: () => storeState.selectStrip,
  useTagRequestArmed: () => false,
  useMarkArmed: () => storeState.markArmed,
  useStripTransfers: () => storeState.stripTransfers,
  useRunwaySetup: () => ({ runway_status: storeState.runwayStatus }),
  useWebSocketStore: (selector: (state: typeof storeState) => unknown) => selector(storeState),
}));

describe("tag request background blinking", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    storeState.runwayStatus = {};
  });
  afterEach(() => vi.useRealTimers());

  it.each([
    { closed: false, unconcerned: false, pdc: undefined, expected: "normal", textWhite: false },
    { closed: false, unconcerned: true, pdc: undefined, expected: COLOR_UNCONCERNED_BG, textWhite: false },
    { closed: true, unconcerned: true, pdc: undefined, expected: COLOR_CLOSED_RWY, textWhite: true },
    { closed: false, unconcerned: false, pdc: "CLEARED" as const, expected: "normal", textWhite: true },
  ])("alternates pink with the regular background: $expected", ({ closed, unconcerned, pdc, expected, textWhite }) => {
    storeState.runwayStatus = closed ? { "04L-22R": "CLOSED" } : {};
    const { result, unmount } = renderHook(() => useStripBg("04L", "normal", true, unconcerned, pdc, Bay.Cleared));
    const callsignStyle = { backgroundColor: expected, color: textWhite ? "white" : "black" };

    expect(result.current).toEqual({ bg: SELECTION_COLOR, textWhite: false, callsignStyle });
    act(() => vi.advanceTimersByTime(999));
    expect(result.current.bg).toBe(SELECTION_COLOR);
    act(() => vi.advanceTimersByTime(1));
    expect(result.current).toEqual({ bg: expected, textWhite, callsignStyle });
    act(() => vi.advanceTimersByTime(1000));
    expect(result.current).toEqual({ bg: SELECTION_COLOR, textWhite: false, callsignStyle });
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });

  it("stops immediately when the request ends and starts the next request pink", () => {
    const { result, rerender } = renderHook(({ active }) => useStripBg(undefined, "normal", active, false), {
      initialProps: { active: true },
    });
    act(() => vi.advanceTimersByTime(1000));
    expect(result.current.bg).toBe("normal");
    rerender({ active: false });
    expect(result.current.bg).toBe("normal");
    expect(result.current.callsignStyle).toEqual({});
    expect(vi.getTimerCount()).toBe(0);
    rerender({ active: true });
    expect(result.current.bg).toBe(SELECTION_COLOR);
    act(() => vi.advanceTimersByTime(1000));
    expect(result.current.bg).toBe("normal");
  });
});

describe("apron layout unconcerned colouring", () => {
  afterEach(() => {
    storeState.displayedLayout = "";
  });

  it.each([
    { layout: "AD", route: ["SQ", "AD", "GW", "TW"], expected: "normal" },
    { layout: "AD", route: ["TE", "GWA", "AA"], expected: "normal" },
    // West stand to runway 12 bypasses the apron, whoever staffs SQ and AA.
    { layout: "AD", route: ["SQ", "GW", "TW"], expected: COLOR_UNCONCERNED_BG },
    { layout: "AD", route: [], expected: COLOR_UNCONCERNED_BG },
    { layout: "AA", route: ["TE", "AA", "GWA", "GE"], expected: "normal" },
    { layout: "AA", route: ["SQ", "GW", "TW"], expected: COLOR_UNCONCERNED_BG },
    { layout: "TWTE", route: ["SQ", "AD", "GW", "TW"], expected: COLOR_UNCONCERNED_BG },
  ])("on $layout with route $route resolves $expected", ({ layout, route, expected }) => {
    storeState.displayedLayout = layout;
    const { result } = renderHook(() => useStripBg(undefined, "normal", false, true, undefined, Bay.Stand, route));
    expect(result.current.bg).toBe(expected);
  });
});

describe("split positions", () => {
  const me = "118.105";
  const other = "119.355";
  const setSectors = (layout: string, mine: string[], theirs: string[]) => {
    storeState.displayedLayout = layout;
    storeState.position = me;
    storeState.controllers = [
      { position: me, owned_sectors: mine },
      { position: other, owned_sectors: theirs },
    ];
  };
  afterEach(() => {
    storeState.displayedLayout = "";
    storeState.position = "";
    storeState.controllers = undefined;
  });

  it.each([
    { name: "TE of a split tower", layout: "TWTE", mine: ["TE", "GWA"], theirs: ["TW"], expected: ["TE", "TW"] },
    { name: "TW of a split tower", layout: "TWTE", mine: ["TW"], theirs: ["TE"], expected: ["TE", "TW"] },
    { name: "AA of a split apron", layout: "AA", mine: ["AA"], theirs: ["SQ", "AD"], expected: ["AA", "AD"] },
    { name: "AD of a split apron", layout: "AD", mine: ["AD"], theirs: ["AA"], expected: ["AA", "AD"] },
    { name: "AA still on the combined board after AD joins", layout: "AAAD", mine: ["AA", "SQ"], theirs: ["AD"], expected: ["AA", "AD"] },
    { name: "combined tower", layout: "TWTE", mine: ["TE", "TW"], theirs: ["GWA"], expected: undefined },
    { name: "combined apron", layout: "AAAD", mine: ["AA", "AD"], theirs: ["SQ"], expected: undefined },
    { name: "a runway setup without a TW sector", layout: "TWTE", mine: ["TE"], theirs: ["GWA"], expected: undefined },
    { name: "a position outside the tower", layout: "TWTE", mine: ["GWA"], theirs: ["TE", "TW"], expected: undefined },
    { name: "another layout", layout: "GEGW", mine: ["TE"], theirs: ["TW"], expected: undefined },
  ])("resolves $name", ({ layout, mine, theirs, expected }) => {
    setSectors(layout, mine, theirs);
    expect(renderHook(() => useSplitSectors()).result.current).toEqual(expected);
  });

  it.each([
    { name: "split, via TW", mine: ["TE"], theirs: ["TW"], route: ["SQ", "AD", "GW", "TW"], expected: "normal" },
    { name: "split, via TE", mine: ["TW"], theirs: ["TE"], route: ["TE", "GWA", "AA"], expected: "normal" },
    { name: "split, bypassing the tower", mine: ["TE"], theirs: ["TW"], route: ["AA", "GE"], expected: COLOR_UNCONCERNED_BG },
    { name: "combined", mine: ["TE", "TW"], theirs: ["GWA"], route: ["SQ", "AD", "GW", "TW"], expected: COLOR_UNCONCERNED_BG },
  ])("colours unconcerned tower strips: $name", ({ mine, theirs, route, expected }) => {
    setSectors("TWTE", mine, theirs);
    const { result } = renderHook(() => useStripBg(undefined, "normal", false, true, undefined, Bay.TwyArr, route));
    expect(result.current.bg).toBe(expected);
  });

  it("keeps the route colour on the combined apron board only while it is split", () => {
    const render = () => renderHook(() => useStripBg(undefined, "normal", false, true, undefined, Bay.Taxi, ["SQ", "AD", "GW", "TW"])).result.current.bg;
    setSectors("AAAD", ["AA", "SQ"], ["AD"]);
    expect(render()).toBe("normal");
    setSectors("AAAD", ["AA", "AD"], ["SQ"]);
    expect(render()).toBe(COLOR_UNCONCERNED_BG);
  });
});

describe("useNextFrequencyDisplay", () => {
  it("prefers the backend-resolved cross-coupled frequency", () => {
    const { result } = renderHook(() =>
      useNextFrequencyDisplay(
        { label: "AA", frequency: "121.630" },
        ["118.105", "121.905"],
        "118.105",
      ),
    );

    expect(result.current).toBe(":121.630");
  });

  it("falls back to the next controller's primary frequency", () => {
    const { result } = renderHook(() =>
      useNextFrequencyDisplay(undefined, ["118.105", "121.905"], "118.105"),
    );

    expect(result.current).toBe(":121.905");
  });
});

describe("getStripFrameColor", () => {
  it("keeps departure and arrival frames tied to the flight direction", () => {
    expect(getStripFrameColor(false)).toBe("var(--color-strip-frame)");
    expect(getStripFrameColor(true)).toBe("var(--color-cell-border-arr)");
  });
});

describe("getValidationBlockedCursor", () => {
  it("shows no cursor for actions blocked by validation", () => {
    expect(getValidationBlockedCursor(true)).toBeUndefined();
  });

  it("keeps the hand cursor for available actions", () => {
    expect(getValidationBlockedCursor(false)).toBe("pointer");
    expect(getValidationBlockedCursor(true, "pointer", true)).toBe("pointer");
  });
});

describe("canForceAssumeStrip", () => {
  it("allows force-assuming an unowned strip", () => {
    expect(canForceAssumeStrip({ owner: undefined, myPosition: "EKCH_A_TWR", isClrDel: false })).toBe(true);
  });

  it("still prevents clearance delivery and the current owner from force-assuming", () => {
    expect(canForceAssumeStrip({ owner: "EKCH_A_TWR", myPosition: "EKCH_A_TWR", isClrDel: false })).toBe(false);
    expect(canForceAssumeStrip({ owner: "EKCH_A_TWR", myPosition: "EKCH_D_TWR", isClrDel: true })).toBe(false);
  });
});

describe("useStripCallsignInteraction", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    storeState.markArmed = false;
    storeState.localMarked = {};
    storeState.stripTransfers = {};
    storeState.strips = [];
  });

  it("marks an unowned, non-selectable strip locally when MRK is armed", () => {
    storeState.markArmed = true;
    storeState.localMarked = {};
    storeState.strips = [{ callsign: "SAS123", marked: false }];
    const { result } = renderHook(() => useStripCallsignInteraction({
      callsign: "SAS123",
      selectable: false,
      owner: "121.905",
      myPosition: "118.105",
    }));

    act(() => result.current.handleClick({
      stopPropagation: vi.fn(),
    } as unknown as ReactMouseEvent<HTMLElement>));

    expect(storeState.setLocalMarked).toHaveBeenCalledWith("SAS123", true);
    expect(storeState.setMarkArmed).toHaveBeenCalledWith(false);
    expect(storeState.toggleMarked).not.toHaveBeenCalled();
  });

  it("opens the context menu instead of selecting a strip during an active handover", () => {
    storeState.stripTransfers = {
      SAS123: { from: "118.105", to: "121.905", isTagRequest: false },
    };
    const { result } = renderHook(() => useStripCallsignInteraction({
      callsign: "SAS123",
      selectable: true,
      bay: "CLEARED",
      owner: "118.105",
      myPosition: "118.105",
    }));
    const stopPropagation = vi.fn();

    act(() => result.current.handleClick({
      stopPropagation,
      clientX: 120,
      clientY: 80,
    } as unknown as ReactMouseEvent<HTMLElement>));

    expect(storeState.openStripContextMenu).toHaveBeenCalledWith("SAS123", { x: 120, y: 80 });
    expect(storeState.selectStrip).not.toHaveBeenCalled();
  });

  it.each([
    { serverMarked: false, localMarked: true, nextMarked: false },
    { serverMarked: true, localMarked: false, nextMarked: true },
  ])("toggles the local override during a handover with MRK armed: $localMarked", ({ serverMarked, localMarked, nextMarked }) => {
    storeState.markArmed = true;
    storeState.strips = [{ callsign: "SAS123", marked: serverMarked }];
    storeState.localMarked = { SAS123: localMarked };
    storeState.stripTransfers = {
      SAS123: { from: "118.105", to: "121.905", isTagRequest: false },
    };
    const { result } = renderHook(() => useStripCallsignInteraction({
      callsign: "SAS123",
      selectable: true,
      bay: "CLEARED",
      owner: "118.105",
      myPosition: "118.105",
    }));

    act(() => result.current.handleClick({
      stopPropagation: vi.fn(),
      clientX: 120,
      clientY: 80,
    } as unknown as ReactMouseEvent<HTMLElement>));

    expect(storeState.setLocalMarked).toHaveBeenCalledWith("SAS123", nextMarked);
    expect(storeState.setMarkArmed).toHaveBeenCalledWith(false);
    expect(storeState.openStripContextMenu).not.toHaveBeenCalled();
    expect(storeState.selectStrip).not.toHaveBeenCalled();
    expect(storeState.toggleMarked).not.toHaveBeenCalled();
  });

  it("opens a non-blocking validation advisory without blocking other guarded actions", () => {
    storeState.strips = [{
      callsign: "SAS123",
      marked: false,
      validation_status: {
        issue_type: "STAND ASSIGNMENT",
        message: "Reserved by an inbound aircraft.",
        owning_position: "118.105",
        active: true,
        activation_key: "key",
      },
    }];

    const { result } = renderHook(() => useStripCallsignInteraction({
      callsign: "SAS123",
      owner: "118.105",
      myPosition: "118.105",
    }));
    const stopPropagation = vi.fn();

    act(() => result.current.handleClick({ stopPropagation } as unknown as ReactMouseEvent<HTMLElement>));

    expect(stopPropagation).toHaveBeenCalledOnce();
    expect(result.current.validationDialogOpen).toBe(true);
    expect(result.current.isValidationActive).toBe(false);

    const action = vi.fn();
    act(() => result.current.guardValidationAction({ stopPropagation: vi.fn() } as unknown as ReactMouseEvent<HTMLElement>, action));
    expect(action).toHaveBeenCalledOnce();
  });
});
