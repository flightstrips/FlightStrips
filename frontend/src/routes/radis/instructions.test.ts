import {describe, expect, it} from "vitest";
import type {FrontendStrip} from "@/api/models";
import {radisInstruction, radisOnGround, radisTaxiLabel, radisVerticalInstruction} from "./instructions";

const strip = (origin: string, destination: string, bay: string, atd = "", ata: string | null = null) =>
  ({origin, destination, bay, board_state: {annotations: {atd, ata}}}) as unknown as FrontendStrip;

describe("radisOnGround", () => {
  it("keeps a departure on the ground until its ATD", () => {
    expect(radisOnGround(strip("EKBI", "EKCH", "ACTIVE"), "EKBI")).toBe(true);
    expect(radisOnGround(strip("EKBI", "EKCH", "ACTIVE", "1200"), "EKBI")).toBe(false);
  });
  it("keeps an arrival in the air until its ATA", () => {
    expect(radisOnGround(strip("EKCH", "EKBI", "ACTIVE"), "EKBI")).toBe(false);
    expect(radisOnGround(strip("EKCH", "EKBI", "ACTIVE", "", "2026-12-10T12:00:00Z"), "EKBI")).toBe(true);
  });
  it("lands a circuit again on its ATA", () => {
    expect(radisOnGround(strip("EKBI", "EKBI", "ACTIVE", "1200"), "EKBI")).toBe(false);
    expect(radisOnGround(strip("EKBI", "EKBI", "ACTIVE", "1200", "2026-12-10T12:10:00Z"), "EKBI")).toBe(true);
  });
});

describe("radisTaxiLabel", () => {
  it.each([
    ["K/N", "27", "K/N"],
    ["F", "27", "F HS 27"],
    ["A", "09", "A HS 09"],
    ["27", "27", "27"],
    ["", "27", ""],
  ])("writes %s with active runway %s as %s", (point, runway, expected) => {
    expect(radisTaxiLabel(point, runway)).toBe(expected);
  });
});

describe("radisInstruction", () => {
  it.each([
    ["ACTIVE", "taxi"], ["ACTIVE_BOTTOM", "taxi"], ["RUNWAY", "taxi"], ["PASSIVE_TOP", "flight-plan"], ["PASSIVE_BOTTOM", "flight-plan"],
  ])("opens %s ground traffic with %s", (bay, expected) => {
    expect(radisInstruction(strip("EKBI", "EKCH", bay), "EKBI")).toBe(expected);
  });
  it.each(["ACTIVE", "PASSIVE_TOP"])("edits the clearance of airborne traffic in %s", bay => {
    expect(radisInstruction(strip("EKCH", "EKBI", bay), "EKBI")).toBe("edit");
  });
  it("opens the flight plan where the airport has no taxi map", () => {
    expect(radisInstruction(strip("EKRN", "EKCH", "ACTIVE"), "EKRN")).toBe("flight-plan");
  });
});

describe("radisVerticalInstruction", () => {
  it.each(["ACTIVE", "ACTIVE_BOTTOM", "RUNWAY"])("edits the altitude of ground traffic in %s", bay => {
    expect(radisVerticalInstruction(strip("EKBI", "EKCH", bay), "EKBI")).toBe("edit");
    expect(radisVerticalInstruction(strip("EKCH", "EKBI", bay, "", "2026-12-10T12:00:00Z"), "EKBI")).toBe("edit");
  });
  it.each(["ACTIVE", "ACTIVE_BOTTOM", "RUNWAY"])("edits the altitude of airborne traffic in %s", bay => {
    expect(radisVerticalInstruction(strip("EKBI", "EKCH", bay, "1200"), "EKBI")).toBe("edit");
    expect(radisVerticalInstruction(strip("EKCH", "EKBI", bay), "EKBI")).toBe("edit");
  });
  it("edits the altitude in an active bay where the airport has no taxi map", () => {
    expect(radisVerticalInstruction(strip("EKRN", "EKCH", "ACTIVE"), "EKRN")).toBe("edit");
  });
  it.each(["PASSIVE_TOP", "PASSIVE_BOTTOM"])("opens the flight plan of ground traffic in %s", bay => {
    expect(radisVerticalInstruction(strip("EKBI", "EKCH", bay), "EKBI")).toBe("flight-plan");
  });
  it.each(["PASSIVE_TOP", "PASSIVE_BOTTOM"])("edits the altitude of airborne traffic in %s", bay => {
    expect(radisVerticalInstruction(strip("EKCH", "EKBI", bay), "EKBI")).toBe("edit");
  });
});
