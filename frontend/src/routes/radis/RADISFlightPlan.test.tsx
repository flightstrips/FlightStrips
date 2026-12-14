import {fireEvent, render, screen, within} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {FrontendStrip} from "@/api/models";
import {RADISFlightPlan} from "./RADISFlightPlan";

const state = vi.hoisted(() => ({
  readOnly: false, airport: "EKBI",
  boardContext: null,
  boardDefinition: null,
  transitionAltitude: 5000,
  annotateStrip: vi.fn(),
}));
vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));

it.each([
  [5350, 5000, "5350"],
  [3050, 3000, "3050"],
  [7000, 5000, "FL070"],
  [5000, 5000, "5000"],
  [3000, 5000, "3000"],
  [0, 5000, ""],
])("preserves a %ift clearance with a %ift transition altitude", (feet, transition, display) => {
  state.transitionAltitude = transition;
  const strip = {id: 1, callsign: "TEST1", origin: "EKBI", destination: "EHAM", cleared_altitude: feet, requested_altitude: 0, has_fp: true} as FrontendStrip;
  const edit = vi.fn();
  render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={edit}/>);
  const label = screen.getByText("ALT", {selector: ".radis-fpl-clearance span"}).parentElement!;
  const altitude = within(label).getByRole("button");
  expect(altitude.textContent).toBe(display);
  fireEvent.click(altitude);
  expect(edit).toHaveBeenCalledWith(strip, "altitude", "ALT", String(feet));
});

it("opens as the ATC clearance window with ESC and CLD", () => {
  const strip = {id: 1, callsign: "TEST1", origin: "EKBI", destination: "EHAM", cleared_altitude: 0, requested_altitude: 0, has_fp: true} as FrontendStrip;
  const close = vi.fn();
  render(<RADISFlightPlan strip={strip} mode="clearance" onClose={close} edit={vi.fn()}/>);
  expect(screen.getByText("FLIGHT PLAN")).toBeInTheDocument();
  expect(screen.queryByText("ARRIVAL")).toBeNull();
  expect(screen.queryByRole("button", {name: "OK"})).toBeNull();
  state.annotateStrip.mockReturnValue(true);
  fireEvent.click(screen.getByRole("button", {name: "CLD"}));
  expect(state.annotateStrip).toHaveBeenCalledWith("TEST1", "cld", "", true);
  expect(close).toHaveBeenCalledOnce();
});

it("opens an arrival as the plain flight plan with only OK, even when asked for the clearance window", () => {
  const strip = {id: 3, callsign: "TEST3", origin: "EHAM", destination: "EKBI", cleared_altitude: 0, requested_altitude: 0, has_fp: true} as FrontendStrip;
  render(<RADISFlightPlan strip={strip} mode="clearance" onClose={vi.fn()} edit={vi.fn()}/>);
  expect(screen.getByText("ARRIVAL")).toBeInTheDocument();
  expect(screen.getByRole("button", {name: "OK"})).toBeInTheDocument();
  expect(screen.queryByRole("button", {name: "CLD"})).toBeNull();
  expect(screen.queryByText("SERVICES")).toBeNull();
});

it("shows the approach type in the STAR box, the airport default until one is picked, and opens its menu", () => {
  const edit = vi.fn();
  const strip = {id: 4, callsign: "TEST4", origin: "EHAM", destination: "EKBI", star: "GIMRU1B", cleared_altitude: 0, requested_altitude: 0, has_fp: true, board_state: {annotations: {}}} as unknown as FrontendStrip;
  const {unmount} = render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={edit}/>);
  const star = within(screen.getByText("STAR").parentElement!).getByRole("button");
  expect(star.textContent).toBe("ILS-Z");
  fireEvent.click(star);
  expect(edit).toHaveBeenCalledWith(strip, "approach", "STAR", "");
  unmount();
  render(<RADISFlightPlan strip={{...strip, board_state: {annotations: {approach: "RNP"}}} as unknown as FrontendStrip} onClose={vi.fn()} edit={edit}/>);
  expect(within(screen.getByText("STAR").parentElement!).getByRole("button").textContent).toBe("RNP");
});

it("keeps the filed STAR on a departure plan", () => {
  const strip = {callsign: "TEST5", origin: "EKBI", destination: "EHAM", star: "GIMRU1B", has_fp: true} as FrontendStrip;
  render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={vi.fn()}/>);
  const star = within(screen.getByText("STAR").parentElement!).getByRole("button");
  expect(star).toHaveTextContent("GIMRU1B");
  expect(star).toBeDisabled();
});
