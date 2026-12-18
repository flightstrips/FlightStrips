import {fireEvent, render, screen} from "@testing-library/react";
import {beforeEach, expect, it, vi} from "vitest";
import {RADISEditDialog} from "./RADISEditDialog";

const state = vi.hoisted(() => ({readOnly: false, boardDefinition: null, availableSids: [], transitionAltitude: 3000, airport: "EKBI"}));
vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));

const TITLE = "Cleared altitude (feet)";
const submit = vi.fn();
const setMenu = vi.fn();
const dialog = (value: string) => <RADISEditDialog menu={{callsign: "TEST1", field: "altitude", title: TITLE, value}} setMenu={setMenu} submit={submit}/>;
const open = (value = "0") => render(dialog(value));
const field = () => screen.getByRole("textbox", {name: TITLE}) as HTMLInputElement;
// The sheet's own buttons, without the close button every dialog carries.
const buttons = () => Array.from(document.querySelectorAll<HTMLButtonElement>(".radis-altitude-panel button"));
const click = (name: string) => fireEvent.click(screen.getByRole("button", {name}));

beforeEach(() => {
  vi.clearAllMocks();
  Object.assign(state, {readOnly: false, airport: "EKBI"});
});

it("offers each airport's levels with its own highest MSA, also after switching", () => {
  const names = () => buttons().map(b => b.textContent);
  const levels = (msa: string) => ["FL120", "FL100", "FL80", "FL70", "FL60", "FL50", "3000", msa, "2000", "ERASE", "OK"];
  const {rerender} = open();
  expect(names()).toEqual(levels("2300"));
  state.airport = "EKYT";
  rerender(dialog("0"));
  expect(names()).toEqual(levels("2200"));
});

it.each([["EKBI", "FL60", "6000"], ["EKBI", "2300", "2300"], ["EKYT", "2200", "2200"]])("at %s, %s writes %s straight away", (airport, label, feet) => {
  state.airport = airport;
  open();
  click(label);
  expect(submit).toHaveBeenCalledExactlyOnceWith(feet);
});

it("marks only the current cleared altitude", () => {
  open("5000");
  expect(screen.getAllByRole("button", {pressed: true}).map(b => b.textContent)).toEqual(["FL50"]);
  expect(field().placeholder).toBe("");
});

it("shows a current altitude without a button in the text field and keeps it on OK", () => {
  open("3400");
  expect(screen.queryByRole("button", {pressed: true})).toBeNull();
  expect(field().placeholder).toBe("3400");
  click("OK");
  expect(submit).not.toHaveBeenCalled();
  expect(setMenu).toHaveBeenCalledWith(null);
});

it("writes a typed altitude with OK", () => {
  open("5000");
  fireEvent.change(field(), {target: {value: "4000"}});
  expect(submit).not.toHaveBeenCalled();
  click("OK");
  expect(submit).toHaveBeenCalledExactlyOnceWith("4000");
});

it.each([["5050", /whole flight level/], ["60001", /Enter 0–60000 ft/]])("refuses %s and explains why", (typed, message) => {
  open();
  fireEvent.change(field(), {target: {value: typed}});
  click("OK");
  expect(submit).not.toHaveBeenCalled();
  expect(setMenu).not.toHaveBeenCalled();
  expect(screen.getByRole("alert").textContent).toMatch(message);
  fireEvent.change(field(), {target: {value: "4000"}});
  expect(screen.queryByRole("alert")).toBeNull();
});

it("ERASE removes the cleared altitude", () => {
  open("5000");
  click("ERASE");
  expect(submit).toHaveBeenCalledExactlyOnceWith("0");
});

it("Escape closes without a change", () => {
  open("5000");
  fireEvent.keyDown(field(), {key: "Escape"});
  expect(setMenu).toHaveBeenCalledWith(null);
  expect(submit).not.toHaveBeenCalled();
});

it("cannot change the altitude while read-only", () => {
  state.readOnly = true;
  open("5000");
  for (const button of buttons()) expect(button.disabled).toBe(true);
  expect(field().disabled).toBe(true);
});
