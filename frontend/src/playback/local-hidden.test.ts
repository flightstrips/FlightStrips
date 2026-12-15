import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Bay } from "@/api/models";

const strips = vi.hoisted(() => new Map<string, { bay: string }>());
vi.mock("@/store/store-hooks", () => ({ useStrip: (callsign: string) => strips.get(callsign) }));

import { useDefaultHidePlannedDepartures, useIsLocallyHidden, useLocalHiddenStrips } from "./local-hidden";

describe("historical board hidden strips", () => {
  beforeEach(() => {
    strips.clear();
    strips.set("PLANNED", { bay: Bay.NotCleared });
    strips.set("CLEARED", { bay: Bay.Cleared });
    useLocalHiddenStrips.setState({ defaultHidePlannedViews: 0 });
  });

  it("renders planned departures as half strips while a default-hide view is mounted", () => {
    expect(renderHook(() => useIsLocallyHidden("PLANNED")).result.current).toBe(false);
    const view = renderHook(() => useDefaultHidePlannedDepartures());
    expect(renderHook(() => useIsLocallyHidden("PLANNED")).result.current).toBe(true);
    expect(renderHook(() => useIsLocallyHidden("CLEARED")).result.current).toBe(false);
    view.unmount();
    expect(renderHook(() => useIsLocallyHidden("PLANNED")).result.current).toBe(false);
  });

  it("ignores explicit hide and show, which are per-controller preferences", () => {
    useLocalHiddenStrips.getState().setHidden("CLEARED", true);
    expect(useLocalHiddenStrips.getState().hidden).toEqual([]);
    expect(renderHook(() => useIsLocallyHidden("CLEARED")).result.current).toBe(false);
  });
});
