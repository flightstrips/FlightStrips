import {describe, expect, it} from "vitest";
import {clearedSidOrPoint, firstRouteWaypoint} from "./clearance";

describe("firstRouteWaypoint", () => {
  it("skips speed/level groups, keywords and the origin", () => {
    expect(firstRouteWaypoint("N0120VFR DCT EKBI DCT VEJLE DCT KOR", "EKBI")).toBe("VEJLE");
    expect(firstRouteWaypoint("N0450F350 SID ALSIE/N0450F360 T503 RAMAR", "EKBI")).toBe("ALSIE");
    expect(firstRouteWaypoint("M082F390 DCT BILLU", "EKBI")).toBe("BILLU");
  });

  it("returns empty for an empty route", () => {
    expect(firstRouteWaypoint("  ")).toBe("");
  });
});

describe("clearedSidOrPoint", () => {
  const strip = {sid: "", route: "DCT VEJLE DCT KOR", origin: "EKBI"};

  it("shows nothing until the clearance is marked", () => {
    expect(clearedSidOrPoint({...strip, sid: "ALS1B"}, false)).toBe("");
  });

  it("shows the SID once cleared, or the first waypoint without one", () => {
    expect(clearedSidOrPoint({...strip, sid: "ALS1B"}, true)).toBe("ALS1B");
    expect(clearedSidOrPoint(strip, true)).toBe("VEJLE");
  });
});
