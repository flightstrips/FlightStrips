import {cleanup, fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {FrontendStrip} from "@/api/models";
import {DndContext} from "@dnd-kit/core";
import {SortableContext} from "@dnd-kit/sortable";
import {RADISStrip, RADISStripPreview} from "./RADISStrip";

const state = vi.hoisted(() => ({
  readOnly: false, airport: "EKBI", selectedCallsign: null, metar: "", transitionAltitude: 5000,
  boardDefinition: {capabilities: {cdm: true}}, annotateStrip: vi.fn(), cdmOffBlock: vi.fn(), selectStrip: vi.fn(), removeStripBoardEntry: vi.fn(), runwaySetup: {departure: [], arrival: []},
}));
vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));

function departure(overrides: Partial<FrontendStrip> = {}, cld = false): FrontendStrip {
  return {
    callsign: "SAS123", origin: "EKBI", destination: "EKCH", route: "N0450F240 DCT VEJLE DCT KOR", sid: "",
    star: "", requested_altitude: 24000, cleared_altitude: 5000, has_fp: true, flight_rules: "I",
    board_state: {annotations: {notes: "", deicing: false, rea: null, ata: null, atd: "", endurance_pob: "", qnh: "", rnav: "", vfr: false, cld}, removed_at: null, removal_reason: "", local: false},
    ...overrides,
  } as FrontendStrip;
}

const sidPoint = () => screen.getByRole("button", {name: "SID/POINT SAS123", hidden: true}).textContent?.replace("SID/POINT", "");

it("leaves the SID unwritten until CLD is pressed, but always shows the RFL", () => {
  render(<RADISStripPreview strip={departure({sid: "ALS1B"})}/>);
  expect(sidPoint()).toBe("");
  expect(screen.getByText("RFL")).toBeInTheDocument();
});

it.each([false, true])("shows a departure point only with clearance (%s)", cleared => {
  const strip = departure({sid: "ALS1B"}, cleared);
  strip.board_state!.annotations.point = "GELBA";
  render(<RADISStripPreview strip={strip}/>);
  expect(sidPoint()).toBe(cleared ? "GELBA" : "");
});

it("writes the SID once cleared", () => {
  render(<RADISStripPreview strip={departure({sid: "ALS1B"}, true)}/>);
  expect(sidPoint()).toBe("ALS1B");
  expect(screen.getByText("RFL")).toBeInTheDocument();
  expect(screen.getByText("F240")).toBeInTheDocument();
});

it("writes the first filed waypoint when no SID is filed", () => {
  render(<RADISStripPreview strip={departure({}, true)}/>);
  expect(sidPoint()).toBe("VEJLE");
});

it("writes the point recorded at CLD, not the SID or the amended route", () => {
  const strip = departure({sid: "ALS1B", route: "N0120F060 DCT BAKIT"}, true);
  strip.board_state!.annotations.cleared_point = "UPZIW";
  render(<RADISStripPreview strip={strip}/>);
  expect(sidPoint()).toBe("UPZIW");
});

it("lets a picked departure point replace the point recorded at CLD", () => {
  const strip = departure({route: "DCT UPZIW"}, true);
  strip.board_state!.annotations.cleared_point = "UPZIW";
  strip.board_state!.annotations.point = "GIPUG";
  render(<RADISStripPreview strip={strip}/>);
  expect(sidPoint()).toBe("GIPUG");
});


it("shrinks END/POB so endurance and persons on board both fit", () => {
  state.readOnly = true; // read-only shows END/POB without the reveal click
  const endPob = (value: string) => {
    const {unmount} = render(<RADISStripPreview strip={departure({board_state: {...departure().board_state!, annotations: {...departure().board_state!.annotations, endurance_pob: value}}})}/>);
    const strong = screen.getByRole("button", {name: "END/POB SAS123", hidden: true}).querySelector("strong")!;
    const result = {text: strong.textContent, size: strong.style.fontSize};
    unmount();
    return result;
  };
  expect(endPob("0430/144")).toEqual({text: "0430/144", size: "0.588em"});
  expect(endPob("/1")).toEqual({text: "/1", size: ""});
  state.readOnly = false;
});

it("hides END/POB until clicked, then opens manual input on the next click", () => {
  const edit = vi.fn();
  const strip = departure({id: 77, board_state: {...departure().board_state!, annotations: {...departure().board_state!.annotations, endurance_pob: "0430/144"}}});
  render(<RADISStripPreview strip={strip}/>);
  const cell = () => screen.getByRole("button", {name: "END/POB SAS123", hidden: true});
  expect(cell().querySelector("strong")!.textContent).toBe("");
  cleanup();
  render(<DndContext><SortableContext items={[strip.callsign]}><RADISStrip strip={strip} edit={edit} open={vi.fn()} taxi={vi.fn()}/></SortableContext></DndContext>);
  expect(cell().querySelector("strong")!.textContent).toBe("");
  fireEvent.click(cell());
  expect(cell().querySelector("strong")!.textContent).toBe("0430/144");
  expect(edit).not.toHaveBeenCalled();
  fireEvent.click(cell());
  expect(edit).toHaveBeenCalledWith("endurance_pob", "Endurance / persons on board", "0430/144");
});

it("requests a server runway check and displays the shared result", () => {
  const edit = vi.fn();
  const live = (strip: FrontendStrip) => render(<DndContext><SortableContext items={[strip.callsign]}><RADISStrip strip={strip} edit={edit} open={vi.fn()} taxi={vi.fn()}/></SortableContext></DndContext>);
  const rwy = () => screen.getByRole("button", {name: "RWY SAS123"});
  state.annotateStrip.mockClear();
  live(departure({bay: "RUNWAY", runway: "27"}));
  fireEvent.click(rwy());
  expect(state.annotateStrip).toHaveBeenLastCalledWith("SAS123", "runway_mark");
  cleanup();
  live(departure({bay: "RUNWAY", runway: "27"}));
  fireEvent.click(rwy());
  expect(state.annotateStrip).toHaveBeenLastCalledWith("SAS123", "runway_mark");
  expect(edit).not.toHaveBeenCalled();
  cleanup();

  // The stored mark colours the box, but only while the strip is in RUNWAY.
  const marked = (bay: string, mark: "RED" | "GREEN" = "RED") => departure({bay, board_state: {...departure().board_state!, annotations: {...departure().board_state!.annotations, runway_mark: mark}}});
  live(marked("RUNWAY", "GREEN"));
  expect(rwy().parentElement).toHaveClass("radis-runway-mark-green");
  cleanup();
  live(marked("RUNWAY"));
  expect(rwy().parentElement).toHaveClass("radis-runway-mark-red");
  cleanup();
  live(marked("ACTIVE"));
  expect(rwy().parentElement).not.toHaveClass("radis-runway-mark-red");
  // Outside RUNWAY, RWY still edits the runway.
  fireEvent.click(rwy());
  expect(edit).toHaveBeenCalledWith("runway", "Runway", undefined);
});

it("turns a departure's EOBT into AOBT on click, and AOBT back to EOBT", () => {
  const edit = vi.fn();
  const live = (strip: FrontendStrip) => render(<DndContext><SortableContext items={[strip.callsign]}><RADISStrip strip={strip} edit={edit} open={vi.fn()} taxi={vi.fn()}/></SortableContext></DndContext>);
  state.cdmOffBlock.mockClear();
  live(departure({eobt: "1200"}));
  const eobt = screen.getByRole("button", {name: "EOBT SAS123"});
  expect(eobt).toHaveTextContent("1200");
  fireEvent.click(eobt);
  expect(state.cdmOffBlock).toHaveBeenLastCalledWith("SAS123", true);
  expect(edit).not.toHaveBeenCalled();
  cleanup();

  live(departure({eobt: "1200", aobt: "1207"}));
  const aobt = screen.getByRole("button", {name: "AOBT SAS123"});
  expect(aobt).toHaveTextContent("1207");
  fireEvent.click(aobt);
  expect(state.cdmOffBlock).toHaveBeenLastCalledWith("SAS123", false);
  cleanup();

  // Arrivals show EOBT read-only; it is edited in the flight plan window.
  live(departure({origin: "EKCH", destination: "EKBI", eobt: "1100"}));
  const arrival = screen.getByRole("button", {name: "EOBT SAS123"});
  expect(arrival).toHaveTextContent("1100");
  expect(arrival).toBeDisabled();
  fireEvent.click(arrival);
  expect(edit).not.toHaveBeenCalled();
  expect(state.cdmOffBlock).toHaveBeenCalledTimes(2);
});

it("writes a departure's CTOT in the top margin above the stand", () => {
  const live = (strip: FrontendStrip) => render(<DndContext><SortableContext items={[strip.callsign]}><RADISStrip strip={strip} edit={vi.fn()} open={vi.fn()} taxi={vi.fn()}/></SortableContext></DndContext>);
  live(departure({ctot: "1245"}));
  const ctot = screen.getByLabelText("CTOT SAS123");
  expect(ctot).toHaveTextContent("CTOT1245");
  expect(ctot.querySelector("strong")).toHaveTextContent("1245");
  expect(ctot.closest(".radis-direction")).toHaveClass("radis-has-ctot");
  expect(ctot.className).toMatch(/radis-ctot-(pending|window|late)/);
  cleanup();

  live(departure({ctot: ""}));
  expect(screen.queryByLabelText("CTOT SAS123")).toBeNull();
  cleanup();

  // Arrivals never show a CTOT.
  live(departure({origin: "EKCH", destination: "EKBI", ctot: "1245"}));
  expect(screen.queryByLabelText("CTOT SAS123")).toBeNull();
});

it("gives an arrival the flight plan and the POINT map instead of the clearance window and SID menu", () => {
  const edit = vi.fn();
  const open = vi.fn();
  const live = (strip: FrontendStrip) => render(<DndContext><SortableContext items={[strip.callsign]}><RADISStrip strip={strip} edit={edit} open={open} taxi={vi.fn()}/></SortableContext></DndContext>);
  // Airborne: an arrival before its ATA, a departure after its ATD.
  live(departure({origin: "EHAM", destination: "EKBI", bay: "PASSIVE_TOP"}));
  fireEvent.click(screen.getByRole("button", {name: "Arrival flight plan SAS123"}));
  expect(open).toHaveBeenLastCalledWith("view");
  fireEvent.click(screen.getByRole("button", {name: "SID/POINT SAS123"}));
  expect(edit).toHaveBeenLastCalledWith("point", "Point", "");
  cleanup();
  live(departure({sid: "ALS1B", bay: "PASSIVE_TOP", board_state: {...departure().board_state!, annotations: {...departure().board_state!.annotations, atd: "1200"}}}));
  fireEvent.click(screen.getByRole("button", {name: "ATC clearance SAS123"}));
  expect(open).toHaveBeenLastCalledWith("clearance");
  fireEvent.click(screen.getByRole("button", {name: "SID/POINT SAS123"}));
  expect(edit).toHaveBeenLastCalledWith("sid", "SID", "ALS1B");
});

it.each([
  ["arrival", {origin: "EHAM", destination: "EKBI"}, false],
  ["departure without an RFL", {requested_altitude: 0}, false],
  ["departure with an RFL", {}, true],
  ["local flight", {destination: "EKBI", requested_altitude: 0}, false],
] as const)("writes the cleared altitude on the bottom row of a strip: %s", (_, overrides, rfl) => {
  render(<RADISStripPreview strip={departure({cleared_altitude: 3000, ...overrides})}/>);
  expect(screen.getByText("A030")).toHaveClass("radis-cleared-altitude");
  expect(screen.queryByText("RFL") !== null).toBe(rfl);
});

it("keeps manual squawk entry on the strip itself", () => {
  state.readOnly = false;
  const edit = vi.fn();
  const strip = departure({assigned_squawk: "1234"});
  render(<DndContext><SortableContext items={[strip.callsign]}><RADISStrip strip={strip} edit={edit} open={vi.fn()} taxi={vi.fn()}/></SortableContext></DndContext>);
  fireEvent.click(screen.getByRole("button", {name: "Squawk SAS123", hidden: true}));
  expect(edit).toHaveBeenCalledWith("assigned_squawk", "Squawk", "1234");
});
