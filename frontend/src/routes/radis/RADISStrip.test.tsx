import {cleanup, fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {FrontendStrip} from "@/api/models";
import {DndContext} from "@dnd-kit/core";
import {SortableContext} from "@dnd-kit/sortable";
import {RADISStrip, RADISStripPreview} from "./RADISStrip";

const state = vi.hoisted(() => ({
  readOnly: false, airport: "EKBI", selectedCallsign: null, metar: "", transitionAltitude: 5000,
  annotateStrip: vi.fn(), cdmOffBlock: vi.fn(), selectStrip: vi.fn(), removeStripBoardEntry: vi.fn(), runwaySetup: {departure: [], arrival: []},
}));
vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));

function departure(overrides: Partial<FrontendStrip> = {}): FrontendStrip {
  return {
    callsign: "SAS123", origin: "EKBI", destination: "EKCH", route: "N0450F240 DCT VEJLE DCT KOR", sid: "",
    star: "", requested_altitude: 24000, cleared_altitude: 5000, has_fp: true, flight_rules: "I",
    board_state: {annotations: {notes: "", deicing: false, rea: null, ata: null, atd: "", endurance_pob: "", qnh: "", rnav: "", vfr: false}, removed_at: null, removal_reason: "", local: false},
    ...overrides,
  } as FrontendStrip;
}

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

