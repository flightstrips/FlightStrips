import {describe, expect, it} from "vitest";
import {ctotPhase, offBlockDue, stripTaxiMinutes} from "./ctot";

const at = (hhmm: string) => new Date(`2026-12-11T${hhmm.slice(0, 2)}:${hhmm.slice(2)}:30Z`);

describe("ctotPhase", () => {
  it("is pending until CTOT-5, open from -5 to +12, late from +13", () => {
    expect(ctotPhase("1410", at("1404"))).toBe("pending");
    expect(ctotPhase("1410", at("1405"))).toBe("window");
    expect(ctotPhase("1410", at("1410"))).toBe("window");
    expect(ctotPhase("1410", at("1422"))).toBe("window");
    expect(ctotPhase("1410", at("1423"))).toBe("late");
  });

  it("works across midnight", () => {
    expect(ctotPhase("0005", at("2358"))).toBe("pending");
    expect(ctotPhase("0002", at("2359"))).toBe("window");
    expect(ctotPhase("2355", at("0008"))).toBe("late");
  });

  it("ignores values that are not a time", () => {
    expect(ctotPhase("", at("1200"))).toBeNull();
    expect(ctotPhase("12:30", at("1230"))).toBe("window");
    expect(ctotPhase("abc", at("1200"))).toBeNull();
  });
});

describe("offBlockDue", () => {
  it("is due from CTOT minus taxi time onwards", () => {
    expect(offBlockDue("1410", 12, at("1357"))).toBe(false);
    expect(offBlockDue("1410", 12, at("1358"))).toBe(true);
    expect(offBlockDue("1410", 12, at("1430"))).toBe(true);
  });

  it("works across midnight", () => {
    expect(offBlockDue("0005", 10, at("2354"))).toBe(false);
    expect(offBlockDue("0005", 10, at("2355"))).toBe(true);
    expect(offBlockDue("0005", 10, at("0003"))).toBe(true);
  });

  it("needs a CTOT and a taxi time", () => {
    expect(offBlockDue("", 10, at("1200"))).toBe(false);
    expect(offBlockDue("1210", undefined, at("1205"))).toBe(false);
    expect(offBlockDue("1210", 0, at("1205"))).toBe(false);
  });
});

describe("stripTaxiMinutes", () => {
  it("uses the taxi time only for the runway it was calculated for", () => {
    expect(stripTaxiMinutes({taxi_minutes: 12, taxi_runway: "27", runway: "27"})).toBe(12);
    expect(stripTaxiMinutes({taxi_minutes: 12, taxi_runway: "27", runway: "09"})).toBeUndefined();
    expect(stripTaxiMinutes({taxi_minutes: 8, taxi_runway: "", runway: "09"})).toBe(8);
    expect(stripTaxiMinutes({taxi_minutes: 8, taxi_runway: "27", runway: ""})).toBe(8);
  });
});

it("adds the configured de-ice allowance only to a current taxi time", () => {
  const taxi = {taxi_minutes: 8, taxi_runway: "09", runway: "09"};
  expect(stripTaxiMinutes(taxi, 5)).toBe(13);
  expect(stripTaxiMinutes(taxi, 0)).toBe(8);
  expect(stripTaxiMinutes({...taxi, runway: "27"}, 5)).toBeUndefined();
});
