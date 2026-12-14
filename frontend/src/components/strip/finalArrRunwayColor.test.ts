import { describe, expect, it } from "vitest";
import { getRwyArrRunwayColor } from "./finalArrRunwayColor";

describe("getRwyArrRunwayColor", () => {
  it("shows a cleared strip red until it is confirmed", () => {
    expect(getRwyArrRunwayColor({ runwayCleared: true, runwayConfirmed: false }))
      .toBe("var(--color-runway-closed)");
  });

  it("shows a confirmed clearance green", () => {
    expect(getRwyArrRunwayColor({ runwayCleared: true, runwayConfirmed: true }))
      .toBe("var(--color-runway-confirmed)");
  });

  it("removes the fill when runway clearance is cleared", () => {
    expect(getRwyArrRunwayColor({ runwayCleared: false, runwayConfirmed: false }))
      .toBeUndefined();
  });
});
