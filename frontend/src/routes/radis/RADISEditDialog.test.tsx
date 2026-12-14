import {useState} from "react";
import {fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import {RADISEditDialog} from "./RADISEditDialog";
import type {RADISEdit} from "./RADISStrip";
import {RADIS_POINTS} from "./radisPoints";

const state = vi.hoisted(() => ({readOnly: false, boardDefinition: null, availableSids: [], transitionAltitude: 3000, airport: "EKBI"}));
vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));

function Editor({value, submit}: {value: string; submit: (value?: string) => void}) {
  const [menu, setMenu] = useState<RADISEdit | null>({callsign: "TEST1", field: "route_heading", title: "Route / heading", value});
  return <RADISEditDialog menu={menu} setMenu={setMenu} submit={submit}/>;
}

it("starts with an empty text field instead of the current routing", () => {
  render(<Editor value="KOK" submit={vi.fn()}/>);
  expect((screen.getByRole("textbox", {name: "Route / heading"}) as HTMLInputElement).value).toBe("");
});

it("fills the text field from the keypad and writes it with OK", () => {
  const submit = vi.fn();
  render(<Editor value="KOK" submit={submit}/>);
  for (const key of ["2", "7", "0"]) fireEvent.click(screen.getByRole("button", {name: key}));
  expect((screen.getByRole("textbox", {name: "Route / heading"}) as HTMLInputElement).value).toBe("270");
  expect(submit).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", {name: "OK"}));
  expect(submit).toHaveBeenCalledWith("270");
});

it.each(["VA", "CA", "250", "080", "170", "350"])("writes preset %s straight away", key => {
  const submit = vi.fn();
  render(<Editor value="KOK" submit={submit}/>);
  fireEvent.click(screen.getByRole("button", {name: key}));
  expect(submit).toHaveBeenCalledWith(/^\d+$/.test(key) ? String(Number(key)) : key);
});

it("ERASE only clears the text field and keeps the menu open", () => {
  const submit = vi.fn();
  render(<Editor value="KOK" submit={submit}/>);
  fireEvent.click(screen.getByRole("button", {name: "9"}));
  fireEvent.click(screen.getByRole("button", {name: "ERASE"}));
  expect((screen.getByRole("textbox", {name: "Route / heading"}) as HTMLInputElement).value).toBe("");
  expect(submit).not.toHaveBeenCalled();
});

it.each(["ESC", "OK"])("%s with nothing written closes without a change", action => {
  const submit = vi.fn();
  render(<Editor value="KOK" submit={submit}/>);
  fireEvent.click(screen.getByRole("button", {name: action}));
  expect(submit).not.toHaveBeenCalled();
  expect(screen.queryByRole("textbox", {name: "Route / heading"})).toBeNull();
});

it("opens the POINT map from the heading menu and writes the picked point", () => {
  const submit = vi.fn();
  const point = vi.fn();
  function PointEditor() {
    const [menu, setMenu] = useState<RADISEdit | null>({callsign: "TEST1", field: "route_heading", title: "Route / heading", value: ""});
    return <RADISEditDialog menu={menu} setMenu={setMenu} submit={submit} point={point} points={RADIS_POINTS.EKBI}/>;
  }
  render(<PointEditor/>);
  fireEvent.click(screen.getByRole("button", {name: "POINT"}));
  fireEvent.click(screen.getByRole("button", {name: "ESC"}));
  expect(screen.getByRole("textbox", {name: "Route / heading"})).toBeTruthy();
  fireEvent.click(screen.getByRole("button", {name: "POINT"}));
  fireEvent.click(screen.getByRole("button", {name: "GELBA"}));
  expect(point).toHaveBeenCalledWith("GELBA");
  expect(submit).not.toHaveBeenCalled();
});
it("disables POINT at an airport without points", () => {
  render(<RADISEditDialog menu={{callsign: "TEST1", field: "route_heading", title: "Route / heading", value: ""}} setMenu={() => {}} submit={() => {}} point={() => {}} points={[]}/>);
  expect((screen.getByRole("button", {name: "POINT"}) as HTMLButtonElement).disabled).toBe(true);
});
it("greys out EKYT's locked points TOSVO and KUDEV", () => {
  const point = vi.fn();
  render(<RADISEditDialog menu={{callsign: "TEST1", field: "route_heading", title: "Route / heading", value: ""}} setMenu={() => {}} submit={() => {}} point={point} points={RADIS_POINTS.EKYT}/>);
  fireEvent.click(screen.getByRole("button", {name: "POINT"}));
  for (const name of ["TOSVO", "KUDEV"]) expect((screen.getByRole("button", {name}) as HTMLButtonElement).disabled).toBe(true);
  fireEvent.click(screen.getByRole("button", {name: "TOSVO"}));
  fireEvent.click(screen.getByRole("button", {name: "GIPUG"}));
  expect(point).toHaveBeenCalledTimes(1);
  expect(point).toHaveBeenCalledWith("GIPUG");
});

it("opens an arrival's POINT menu straight on the map, and ESC closes it", () => {
  const point = vi.fn();
  const setMenu = vi.fn();
  render(<RADISEditDialog menu={{callsign: "TEST1", field: "point", title: "Point", value: ""}} setMenu={setMenu} submit={vi.fn()} point={point} points={RADIS_POINTS.EKBI}/>);
  expect(screen.getByRole("textbox", {name: "Custom point"})).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", {name: "GELBA"}));
  expect(point).toHaveBeenCalledWith("GELBA");
  fireEvent.click(screen.getByRole("button", {name: "ESC"}));
  expect(setMenu).toHaveBeenCalledWith(null);
});

it.each(["EKBI", "EKYT"])("writes a custom point typed into the %s POINT map with OK", airport => {
  const point = vi.fn();
  render(<RADISEditDialog menu={{callsign: "TEST1", field: "point", title: "Point", value: ""}} setMenu={vi.fn()} submit={vi.fn()} point={point} points={RADIS_POINTS[airport]}/>);
  const ok = screen.getByRole("button", {name: "OK"}) as HTMLButtonElement;
  expect(ok.disabled).toBe(true);
  fireEvent.change(screen.getByRole("textbox", {name: "Custom point"}), {target: {value: " vejle "}});
  fireEvent.click(ok);
  expect(point).toHaveBeenCalledWith("VEJLE");
});

it.each([
  ["EKBI", ["ILS-Z", "ILS-Y", "RNP", "LOC"], "ILS-Z"],
  ["EKYT", ["ILS", "RNP", "LOC"], "ILS"],
])("offers %s's approach types with the default marked, and writes the pick", (airport, approaches, fallback) => {
  state.airport = airport;
  const submit = vi.fn();
  render(<RADISEditDialog menu={{callsign: "TEST1", field: "approach", title: "STAR", value: ""}} setMenu={vi.fn()} submit={submit}/>);
  const buttons = screen.getAllByRole("button").filter(b => !["ESC", "Close"].includes(b.textContent ?? ""));
  expect(buttons.map(b => b.textContent)).toEqual(approaches);
  expect(screen.getByRole("button", {name: fallback})).toHaveAttribute("aria-pressed", "true");
  fireEvent.click(screen.getByRole("button", {name: "RNP"}));
  expect(submit).toHaveBeenCalledWith("RNP");
  state.airport = "EKBI";
});

it("keeps a custom point to letters and digits, eight at most", () => {
  render(<RADISEditDialog menu={{callsign: "TEST1", field: "point", title: "Point", value: ""}} setMenu={vi.fn()} submit={vi.fn()} point={vi.fn()} points={RADIS_POINTS.EKBI}/>);
  const input = screen.getByRole("textbox", {name: "Custom point"}) as HTMLInputElement;
  fireEvent.change(input, {target: {value: "ab-c d/1"}});
  expect(input.value).toBe("ABCD1");
  expect(input.maxLength).toBe(8);
});

it.each(["0001", "12X", "361"])("rejects malformed heading %s without editing the route", value => {
  const submit = vi.fn();
  render(<Editor value="KOK" submit={submit}/>);
  fireEvent.change(screen.getByRole("textbox"), {target: {value}});
  fireEvent.click(screen.getByRole("button", {name: "OK"}));
  expect(submit).not.toHaveBeenCalled();
});
