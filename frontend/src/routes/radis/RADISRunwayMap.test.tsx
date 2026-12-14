import {fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import {RADISRunwayMap} from "./RADISRunwayMap";
import {runwayLines} from "./runwayLines";

it("draws 09 at the west end and 27 at the east end of one runway", () => {
  const [line, ...rest] = runwayLines(["09", "27"]);
  expect(rest).toHaveLength(0);
  const [west, east] = line.ends;
  expect(west.name).toBe("09");
  expect(east.name).toBe("27");
  expect(west.at.x).toBeLessThan(east.at.x);
  expect(west.at.y).toBeCloseTo(east.at.y);
});

it("separates parallel runways", () => {
  const lines = runwayLines(["04L", "22R", "04R", "22L"]);
  expect(lines.map(line => line.ends.map(end => end.name))).toEqual([["04L", "22R"], ["04R", "22L"]]);
  expect(lines[0].from.x).toBeLessThan(lines[1].from.x);
});

it("picks a runway end and closes with ESC", () => {
  const choose = vi.fn();
  const close = vi.fn();
  render(<RADISRunwayMap runways={["09", "27"]} value="27" disabled={false} choose={choose} close={close}/>);
  expect(screen.getByRole("button", {name: "27"})).toHaveAttribute("aria-pressed", "true");
  fireEvent.click(screen.getByRole("button", {name: "09"}));
  expect(choose).toHaveBeenCalledWith("09");
  fireEvent.click(screen.getByRole("button", {name: "ESC"}));
  expect(close).toHaveBeenCalled();
});

it("only offers configured ends on the EKYT map", () => {
  render(<RADISRunwayMap airport="EKYT" runways={["08L","26R"]} value="" disabled={false} choose={vi.fn()} close={vi.fn()}/>);
  expect(screen.getByRole("button", {name: "08L"})).toBeEnabled();
  expect(screen.queryByRole("button", {name: "08R"})).toBeNull();
});
