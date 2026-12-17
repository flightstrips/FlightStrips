import {fireEvent, render, screen, within} from "@testing-library/react";
import {afterEach, expect, it, vi} from "vitest";
import type {FrontendStrip} from "@/api/models";
import {RADISFlightPlan} from "./RADISFlightPlan";

const state = vi.hoisted(() => ({
  readOnly: false, airport: "EKBI",
  boardContext: null,
  boardDefinition: null,
  transitionAltitude: 5000,
  annotateStrip: vi.fn(),
  generateSquawk: vi.fn(),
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

afterEach(() => {
  state.readOnly = false;
});

const ssrButton = () => within(screen.getByText("SSR").parentElement!).getByRole("button");

it("requests a generated squawk from the SSR field instead of opening the keypad, dimmed until the backend assigns one", () => {
  state.readOnly = false;
  state.generateSquawk.mockReset().mockReturnValue(true);
  const edit = vi.fn();
  const strip = {id: 6, callsign: "TEST6", origin: "EKBI", destination: "EHAM", assigned_squawk: "1234", has_fp: true} as FrontendStrip;
  const {rerender} = render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={edit}/>);
  expect(ssrButton()).toHaveTextContent("1234");
  fireEvent.click(ssrButton());
  expect(state.generateSquawk).toHaveBeenCalledExactlyOnceWith("TEST6");
  expect(edit).not.toHaveBeenCalled();
  expect(ssrButton()).toBeDisabled();
  expect(ssrButton()).toHaveClass("radis-fpl-pending");
  fireEvent.click(ssrButton());
  expect(state.generateSquawk).toHaveBeenCalledOnce();
  rerender(<RADISFlightPlan strip={{...strip, assigned_squawk: "4321"}} onClose={vi.fn()} edit={edit}/>);
  expect(ssrButton()).toHaveTextContent("4321");
  expect(ssrButton()).toBeEnabled();
  expect(ssrButton()).not.toHaveClass("radis-fpl-pending");
});

it("stays clickable when the squawk request is not sent", () => {
  state.readOnly = false;
  state.generateSquawk.mockReset().mockReturnValue(false);
  const strip = {id: 7, callsign: "TEST7", origin: "EKBI", destination: "EHAM", assigned_squawk: "", has_fp: true} as FrontendStrip;
  render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={vi.fn()}/>);
  fireEvent.click(ssrButton());
  expect(state.generateSquawk).toHaveBeenCalledExactlyOnceWith("TEST7");
  expect(ssrButton()).toBeEnabled();
  expect(ssrButton()).not.toHaveClass("radis-fpl-pending");
});

it("shows another strip's SSR field as clickable while a request is outstanding", () => {
  state.readOnly = false;
  state.generateSquawk.mockReset().mockReturnValue(true);
  const strip = {id: 8, callsign: "TEST8", origin: "EKBI", destination: "EHAM", assigned_squawk: "1234", has_fp: true} as FrontendStrip;
  const {rerender} = render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={vi.fn()}/>);
  fireEvent.click(ssrButton());
  expect(ssrButton()).toBeDisabled();
  rerender(<RADISFlightPlan strip={{...strip, id: 9, callsign: "TEST9"}} onClose={vi.fn()} edit={vi.fn()}/>);
  expect(ssrButton()).toBeEnabled();
  // Back on the first strip with its squawk unchanged, the request is still outstanding.
  rerender(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={vi.fn()}/>);
  expect(ssrButton()).toBeDisabled();
});

it.each([
  ["a read-only viewer", true, true],
  ["a strip without a flight plan", false, false],
])("does not let %s request a squawk", (_, readOnly, hasFp) => {
  state.readOnly = readOnly;
  state.generateSquawk.mockReset().mockReturnValue(true);
  const edit = vi.fn();
  const strip = {id: 10, callsign: "TEST10", origin: "EKBI", destination: "EHAM", assigned_squawk: "1234", has_fp: hasFp} as FrontendStrip;
  render(<RADISFlightPlan strip={strip} onClose={vi.fn()} edit={edit}/>);
  expect(ssrButton()).toBeDisabled();
  fireEvent.click(ssrButton());
  expect(state.generateSquawk).not.toHaveBeenCalled();
  expect(edit).not.toHaveBeenCalled();
});
