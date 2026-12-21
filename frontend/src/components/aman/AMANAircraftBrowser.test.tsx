import {fireEvent, render, screen, within} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {AMANFlight, AMANState} from "@/api/aman";
import {AMANAircraftBrowser} from "./AMANAircraftBrowser";

const {getToken, fetchDetail} = vi.hoisted(() => ({
  getToken: vi.fn().mockResolvedValue("token"),
  fetchDetail: vi.fn().mockRejectedValue(new Error("No detail available")),
}));
vi.mock("@auth0/auth0-react", () => ({useAuth0: () => ({getAccessTokenSilently: getToken})}));
vi.mock("@/api/aman-detail", () => ({fetchAMANFlightDetail: fetchDetail}));

const light = {
  callsign: "OYABC",
  lifecycle_state: "airborne",
  aircraft_type: "C172",
  wake_category: "L",
  data_status: "fresh",
  assigned_star: "TUDLO4C",
  star_family: "TUDLO",
  holding_fix: "LUGAS",
  feeder_fix: "KOR",
} as AMANFlight;
const excluded = {...light, callsign: "SAS215", sequence_disposition: "desequenced" as const};
const state = {airport: "EKCH", generated_at: "2026-07-22T10:10:00Z", flights: [light, excluded]} as AMANState;
function setup() {
  const props = {
    state,
    board: undefined,
    initialCallsign: "OYABC",
    pending: {},
    rejections: {},
    block: null,
    onClose: vi.fn(),
    sequenceBlock: () => null,
    onInformation: vi.fn(),
    onCommand: vi.fn(() => "test"),
  };
  return {...render(<AMANAircraftBrowser {...props} />), props};
}

it("discards old route data when a refresh fails", async () => {
  fetchDetail.mockResolvedValueOnce({flight: {holding_fix: "ROSBI"}});
  const {props, rerender} = setup();
  expect(await screen.findByText("ROSBI")).toBeVisible();
  rerender(<AMANAircraftBrowser {...props} state={{...state, revision: 2}} />);
  expect(await screen.findByText(/Flight detail unavailable/)).toBeVisible();
  expect(screen.queryByText("ROSBI")).toBeNull();
  expect(screen.getByText("LUGAS")).toBeVisible();
});

it("keeps a delayed rejection with the original aircraft across selection changes", () => {
  const {props, rerender} = setup();
  fireEvent.click(screen.getByText("SAS215"));
  fireEvent.click(screen.getByText("Add back to sequence"));
  fireEvent.click(screen.getByText("OYABC"));
  const test = {command_id: "test", code: "stale", message: "Resume rejected", current_revision: 2, retryable: true};
  rerender(<AMANAircraftBrowser {...props} rejections={{test}} />);
  expect(screen.queryByText(test.message)).toBeNull();
  fireEvent.click(screen.getByText("SAS215"));
  expect(screen.getByText(test.message)).toBeVisible();
});

it("tracks a light aircraft insertion after closing the dialog and changing aircraft", () => {
  const {props, rerender} = setup();
  const anchor = {...light, callsign: "SAS123", slot: {runway_group_id: "22L", time: "2026-07-22T10:20:00Z", sequence: 1}};
  const live = {...state, runway_groups: [{id: "22L", selected: true}], flights: [light, excluded, anchor]} as AMANState;
  rerender(<AMANAircraftBrowser {...props} state={live} />);
  fireEvent.click(screen.getByText("Insert behind…"));
  fireEvent.change(screen.getByLabelText("Behind aircraft"), {target: {value: "SAS123"}});
  fireEvent.click(screen.getByText("Insert behind SAS123"));
  expect(props.onCommand).toHaveBeenCalledWith({type: "aman.insert_flight_after", callsign: "OYABC", after_callsign: "SAS123"});
  fireEvent.click(within(screen.getByRole("dialog", {name: "Insert behind · OYABC"})).getByText("Close", {selector: "button"}));
  fireEvent.click(screen.getByText("SAS215"));
  const test = {command_id: "test", code: "stale", message: "Insertion rejected", current_revision: 2, retryable: true};
  rerender(<AMANAircraftBrowser {...props} state={live} rejections={{test}} />);
  expect(screen.queryByText(test.message)).toBeNull();
  fireEvent.click(screen.getByText("OYABC"));
  expect(screen.getByText(test.message)).toBeVisible();
});

it("inspects and edits a light aircraft even without a slot or the detail service", async () => {
  const {props} = setup();
  expect(await screen.findByText(/Flight detail unavailable/)).toBeVisible();
  for (const text of ["TUDLO4C", "TUDLO", "LUGAS", "KOR"]) expect(screen.getByText(text)).toBeVisible();
  expect(screen.getByText("Insert behind…")).toBeEnabled();
  fireEvent.click(screen.getByText("Edit ETA-FF…"));
  fireEvent.change(screen.getByLabelText("KOR ETA (UTC)"), {target: {value: "2026-07-22T10:41"}});
  fireEvent.click(screen.getByText("Set feeder ETA"));
  expect(props.onCommand).toHaveBeenCalledWith({
    type: "aman.set_manual_feeder_eta",
    callsign: "OYABC",
    feeder_eta: "2026-07-22T10:41:00.000Z",
  });
});

it("searches excluded flights, tracks resume and never substitutes another target", () => {
  const {props, rerender} = setup();
  const search = screen.getByRole("searchbox");
  fireEvent.change(search, {target: {value: "sas"}});
  fireEvent.keyDown(search, {key: "Enter"});
  fireEvent.click(screen.getByText("Add back to sequence"));
  expect(props.onCommand).toHaveBeenCalledWith({type: "aman.resume_flight", callsign: "SAS215"});
  rerender(
    <AMANAircraftBrowser
      {...props}
      pending={{test: {type: "aman.resume_flight", callsign: "SAS215", command_id: "test", expected_revision: 1}}}
    />,
  );
  expect(screen.getByText("Add back to sequence")).toBeDisabled();
  rerender(<AMANAircraftBrowser {...props} state={{...state, flights: [light]}} />);
  expect(screen.getByText(/Aircraft unavailable/)).toBeVisible();
  expect(screen.queryByText("Insert behind…")).toBeNull();
});

it("keeps inspection available without authority and shows no invented procedure", () => {
  const {props, rerender} = setup();
  rerender(
    <AMANAircraftBrowser
      {...props}
      block="observer"
      sequenceBlock={() => "observer"}
      state={{...state, flights: [{...light, assigned_star: undefined, star: "TUDLO"}]}}
    />,
  );
  expect(screen.getByText("Insert behind…")).toBeDisabled();
  expect(screen.getByText("Edit ETA-FF…")).toBeDisabled();
  expect(screen.getAllByText("TUDLO")).toHaveLength(1);
  fireEvent.click(screen.getByText("Diagnostics"));
  expect(screen.getByText("Operational TETA")).toBeVisible();
});
