import {fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {FrontendStrip} from "@/api/models";
import {RADISSidRnavDialog} from "./RADISSidRnav";

const state = vi.hoisted(() => ({
  readOnly: false,
  availableSids: [{name: "BILAN1A", runway: "09"}, {name: "VEDAR1A", runway: "09"}, {name: "BILAN1B", runway: "27"}],
  updateBoardStrip: vi.fn(),
}));
vi.mock("@/store/store-hooks", () => ({
  useWebSocketStore: (selector: (value: typeof state) => unknown) => selector(state),
}));

const strip = {callsign: "TEST1", runway: "09", sid: "", aircraft_type: "A320/M-SDE2E3FGHIJ1RWY/LB1", remarks: "PBN/A1B1C1D1O1S1"} as FrontendStrip;

it("lists only the SIDs for the strip's runway", () => {
  render(<RADISSidRnavDialog strip={strip} close={vi.fn()}/>);
  expect(screen.getByRole("button", {name: "BILAN1A"})).toBeInTheDocument();
  expect(screen.getByRole("button", {name: "VEDAR1A"})).toBeInTheDocument();
  expect(screen.queryByRole("button", {name: "BILAN1B"})).toBeNull();
});

it("sends the SID and NON RNAV as one revisioned edit on OK", () => {
  const close = vi.fn();
  const draft = {revision: {strip_id: 1, version: 3, definition_revision: "r"}, strip};
  render(<RADISSidRnavDialog strip={strip} draft={draft} close={close}/>);
  fireEvent.click(screen.getByRole("button", {name: "VEDAR1A"}));
  fireEvent.click(screen.getByRole("button", {name: "NON RNAV"}));
  fireEvent.click(screen.getByRole("button", {name: "OK"}));
  expect(state.updateBoardStrip).toHaveBeenCalledOnce();
  const [callsign, fields, sent] = state.updateBoardStrip.mock.calls[0];
  expect(callsign).toBe("TEST1");
  expect(fields).toMatchObject({sid: "VEDAR1A", heading: 0});
  expect(fields.remarks).not.toContain("PBN/");
  expect(sent).toBe(draft);
  expect(close).toHaveBeenCalledOnce();
});

it("keeps a filed NON RNAV selection on assumed RNAV1 types and cancels with Escape", () => {
  state.updateBoardStrip.mockClear();
  render(<RADISSidRnavDialog strip={{...strip, remarks: ""}} close={vi.fn()}/>);
  const restore = screen.getByRole("button", {name: "REMOVE NON RNAV"});
  expect(restore).toBeEnabled();
  fireEvent.click(restore);
  fireEvent.keyDown(document, {key: "Escape"});
  expect(state.updateBoardStrip).not.toHaveBeenCalled();
});

it("stages ERASE until OK", () => {
  state.updateBoardStrip.mockClear();
  render(<RADISSidRnavDialog strip={{...strip, sid: "BILAN1A"}} close={vi.fn()}/>);
  fireEvent.click(screen.getByRole("button", {name: "ERASE"}));
  expect(state.updateBoardStrip).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", {name: "OK"}));
  expect(state.updateBoardStrip).toHaveBeenCalledWith("TEST1", {sid: "", heading: 0}, undefined);
});
