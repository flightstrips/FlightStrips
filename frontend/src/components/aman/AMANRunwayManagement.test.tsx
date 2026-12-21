import {fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {AMANFlight, AMANState} from "@/api/aman";
import {AMANRunwayManagement, type RunwayContext} from "./AMANRunwayManagement";

const stamp = (min: number) => "2026-07-22T10:" + min + ":00.000Z";
const flight = (callsign: string, minute: number) =>
  ({
    callsign,
    runway_group_id: "22L",
    lifecycle_state: "unstable",
    freeze_reason: "manual",
    slot: {time: stamp(minute), runway_group_id: "22L", revision: 1},
  }) as AMANFlight;
const state = {
  revision: 1,
  generated_at: stamp(10),
  airport: "EKCH",
  flights: [flight("SAS101", 20), flight("KLM123", 25)],
  runway_groups: [
    {
      id: "22L",
      selected: true,
      active_rate_per_hour: 30,
      gaps: [],
      scheduled_rates: [{effective_at: stamp(47), arrivals_per_hour: 23}],
      closures: [{id: "close", start: stamp(35), end: null, reason: "Inspection", created_by: "FMP", created_at: stamp(10)}],
    },
  ],
} as unknown as AMANState;
function setup(context: RunwayContext = {tab: "GAP"}) {
  const props = {state, context, block: null, pending: {}, rejections: {}, onCommand: vi.fn(() => "command"), onClose: vi.fn()};
  return {...render(<AMANRunwayManagement {...props} />), props};
}
function click(name: string) {
  fireEvent.click(screen.getByRole("button", {name}));
}
function fill(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), {target: {value}});
}

it("previews a half-open GAP in UTC and waits for the server schedule", () => {
  const {props, rerender} = setup();
  fill("Start (UTC)", stamp(20).slice(0, 16));
  fill("End (UTC)", stamp(25).slice(0, 16));
  fill("Operational reason", "Spacing");
  expect(screen.getByText("1 in block")).toBeVisible();
  expect(screen.getByText(/Protected · SAS101/)).toBeVisible();
  click("Review GAP");
  expect(props.onCommand).not.toHaveBeenCalled();
  click("Insert GAP");
  expect(props.onCommand).toHaveBeenCalledExactlyOnceWith({
    type: "aman.create_gap",
    runway_group_id: "22L",
    start: stamp(20),
    end: stamp(25),
    label: "Spacing",
  });
  rerender(
    <AMANRunwayManagement
      {...props}
      pending={{command: {type: "aman.create_gap", expected_revision: 1, command_id: "command", runway_group_id: "22L"}}}
    />,
  );
  expect(screen.getByText(/Waiting for the confirmed schedule/)).toBeVisible();
  expect(screen.queryByText("Spacing")).toBeNull();
  rerender(
    <AMANRunwayManagement
      {...props}
      rejections={{
        command: {command_id: "command", message: "Traffic changed", current_revision: 2, code: "revision_conflict", retryable: true},
      }}
    />,
  );
  expect(screen.getByRole("alert")).toHaveTextContent("Traffic changed");
});

it("includes exceptions in adjacent GAPs and protected arrivals beyond the visible rows", () => {
  const {props, rerender} = setup();
  const gap = {id: "old", start: stamp(15), end: stamp(20), label: "Existing", created_by: "FMP", created_at: stamp(10)};
  const flights: AMANFlight[] = [
    {...flight("SAS101", 18), freeze_reason: "none", lifecycle_state: "stable"},
    ...[26, 27, 28, 29, 30].map((minute) => ({...flight("KLM" + minute, minute), freeze_reason: "none" as const})),
    {...flight("OYABC", 31), freeze_reason: "none", slot_protection_reason: "manual_order"},
  ];
  const live = {...state, runway_groups: [{...state.runway_groups[0], gaps: [gap]}], flights};
  rerender(<AMANRunwayManagement {...props} state={live} />);
  fill("Start (UTC)", stamp(20).slice(0, 16));
  fill("End (UTC)", stamp(25).slice(0, 16));
  fill("Operational reason", "Spacing");
  expect(screen.getByText("Merged GAP · 10:15:00 – 10:25:00")).toBeVisible();
  expect(screen.getByText("1 in block")).toBeVisible();
  expect(screen.getByText(/Protected · SAS101, OYABC/)).toBeVisible();
  click("Review GAP");
  const updated = flights.map((item) => (item.callsign === "KLM30" ? {...item, slot_protection_reason: "manual_order"} : item));
  rerender(<AMANRunwayManagement {...props} state={{...live, flights: updated}} />);
  expect(screen.getByText(/Go back and review/)).toBeVisible();
  expect(screen.getByRole("button", {name: "Insert GAP"})).toBeDisabled();
});

it("keeps a delayed rejection on the submitted runway", () => {
  const {props, rerender} = setup({tab: "Closure"});
  const live = {...state, runway_groups: [...state.runway_groups, {id: "22R"}]};
  rerender(<AMANRunwayManagement {...props} state={live} />);
  fill("Operational reason", "Inspection");
  click("Review Closure");
  click("Insert closure");
  expect(props.onCommand).toHaveBeenCalledOnce();
  fill("Runway", "22R");
  const command = {command_id: "command", message: "Closure rejected", current_revision: 2, code: "revision_conflict", retryable: true};
  rerender(<AMANRunwayManagement {...props} state={live} rejections={{command}} />);
  expect(screen.queryByText(command.message)).toBeNull();
  fill("Runway", "22L");
  expect(screen.getByText(command.message)).toBeVisible();
});

it("invalidates review when an aircraft slot moves", () => {
  const {props, rerender} = setup();
  click("Aircraft");
  fill("Aircraft callsign", "SAS101");
  click("Review GAP");
  rerender(<AMANRunwayManagement {...props} state={{...state, flights: [flight("SAS101", 22)]}} />);
  expect(screen.getByText(/Go back and review/)).toBeVisible();
  expect(screen.getByRole("button", {name: "Insert GAP"})).toBeDisabled();
  click("Back");
  click("Review GAP");
  click("Insert GAP");
  expect(props.onCommand).toHaveBeenCalledWith(
    expect.objectContaining({start: "2026-07-22T10:22:00.001Z", end: "2026-07-22T10:27:00.001Z"}),
  );
});

it("sends a slot count instead of committing a client-computed end", () => {
  const {props} = setup();
  click("Slot count");
  fill("Slots", "3");
  fill("Operational reason", "Departures");
  click("Review GAP");
  click("Insert GAP");
  expect(props.onCommand).toHaveBeenCalledExactlyOnceWith({
    type: "aman.create_gap",
    runway_group_id: "22L",
    start: stamp(10),
    slot_count: 3,
    label: "Departures",
  });
});

it.each(["Closure", "Extra Flight"] as const)("keeps the assigned %s anchor across its slot time", (tab) => {
  const {props, rerender} = setup({tab, callsign: "SAS101", runway: "22L"});
  fill("Operational reason", "Spacing");
  click("Review " + tab);
  const later = {...state, generated_at: "2026-07-22T10:20:10.000Z"};
  rerender(<AMANRunwayManagement {...props} state={later} />);
  const submit = screen.getByRole("button", {name: tab === "Closure" ? "Insert closure" : "Reserve slot"});
  expect(submit).toBeEnabled();
  fireEvent.click(submit);
  expect(props.onCommand).toHaveBeenCalledWith(expect.objectContaining({after_callsign: "SAS101", runway_group_id: "22L"}));
  rerender(<AMANRunwayManagement {...props} state={{...later, flights: [state.flights[1]]}} />);
  expect(screen.getByLabelText("After aircraft")).toHaveValue("");
  expect(screen.getByRole("button", {name: "Review " + tab})).toBeDisabled();
});

it("keeps other actions available when an older publisher cannot confirm a repeated future rate", () => {
  const {props, rerender} = setup({tab: "Arrival rate"});
  const legacy = {...state, runway_groups: [{...state.runway_groups[0], scheduled_rates: undefined}]};
  rerender(<AMANRunwayManagement {...props} state={legacy} />);
  fill("Effective from (UTC)", stamp(47).slice(0, 16));
  fill("Arrivals per hour", "23");
  click("Review Arrival rate");
  click("Set rate");
  const command = {
    command_id: "command",
    expected_revision: 1,
    type: "aman.set_rate" as const,
    runway_group_id: "22L",
    effective_at: stamp(47),
    arrivals_per_hour: 23,
  };
  rerender(<AMANRunwayManagement {...props} state={legacy} pending={{command}} />);
  expect(screen.getByText(/Rate unconfirmed/)).toBeVisible();
  fill("Effective from (UTC)", stamp(47).slice(0, 16));
  fill("Arrivals per hour", "23");
  expect(screen.getByRole("button", {name: "Review Arrival rate"})).toBeDisabled();
  fill("Arrivals per hour", "24");
  expect(screen.getByRole("button", {name: "Review Arrival rate"})).toBeEnabled();
  expect(screen.getByRole("button", {name: "Remove Closure Inspection"})).toBeEnabled();
  click("GAP");
  fill("Operational reason", "Spacing");
  click("Review GAP");
  expect(screen.getByRole("button", {name: "Insert GAP"})).toBeEnabled();
  rerender(<AMANRunwayManagement {...props} state={legacy} pending={{command}} block="observer" />);
  expect(screen.getByRole("button", {name: "Insert GAP"})).toBeDisabled();
  rerender(<AMANRunwayManagement {...props} state={legacy} pending={{command}} />);
  props.onCommand.mockReturnValueOnce("gap");
  click("Insert GAP");
  const rejection = {command_id: "command", code: "stale", message: "Rate rejected", current_revision: 1, retryable: true};
  rerender(<AMANRunwayManagement {...props} state={legacy} rejections={{command: rejection}} />);
  expect(screen.getByRole("alert")).toHaveTextContent("Rate rejected");
  expect(screen.queryByText(/Rate unconfirmed/)).toBeNull();
});

it("keeps the normal pending gate for a published empty schedule", () => {
  const {props, rerender} = setup();
  const live = {...state, runway_groups: [{...state.runway_groups[0], scheduled_rates: []}]};
  const command = {type: "aman.set_rate" as const, command_id: "rate", expected_revision: 1, runway_group_id: "22L"};
  rerender(<AMANRunwayManagement {...props} state={live} pending={{rate: command}} />);
  expect(screen.getByRole("button", {name: "Remove Closure Inspection"})).toBeDisabled();
  expect(screen.getByText(/Waiting for the confirmed schedule/)).toBeVisible();
});

it("uses the supplied anchor for closure and extra capacity without inventing a flight", () => {
  const {props} = setup({tab: "Closure", callsign: "SAS101", runway: "22L"});
  fireEvent.click(screen.getByLabelText("No end time"));
  fill("Operational reason", "Inspection");
  click("Review Closure");
  click("Insert closure");
  expect(props.onCommand).toHaveBeenCalledWith({
    type: "aman.create_runway_closure",
    runway_group_id: "22L",
    after_callsign: "SAS101",
    reason: "Inspection",
  });
  click("Extra Flight");
  fill("Operational reason", "Training");
  click("Review Extra Flight");
  click("Reserve slot");
  expect(props.onCommand).toHaveBeenCalledWith({
    type: "aman.create_capacity_reservation",
    runway_group_id: "22L",
    after_callsign: "SAS101",
    reason: "Training",
  });
});

it("requires a reason to remove a closure and responds to revoked authority", () => {
  const {props, rerender} = setup();
  click("Remove Closure Inspection");
  expect(screen.getByRole("button", {name: "Confirm removal"})).toBeDisabled();
  fill("Reason for removal", "Reopened");
  rerender(<AMANRunwayManagement {...props} block="observer" />);
  expect(screen.getByRole("button", {name: "Confirm removal"})).toBeDisabled();
  rerender(<AMANRunwayManagement {...props} />);
  click("Confirm removal");
  expect(props.onCommand).toHaveBeenCalledWith({
    type: "aman.remove_runway_closure",
    runway_group_id: "22L",
    closure_id: "close",
    reason: "Reopened",
  });
});

it("keeps the active tool and clears the old aircraft when switching runways", () => {
  const {props, rerender} = setup();
  rerender(<AMANRunwayManagement {...props} state={{...state, runway_groups: [...state.runway_groups, {id: "22R"}]}} />);
  click("Extra Flight");
  fill("After aircraft", "SAS101");
  fill("Runway", "22R");
  expect(screen.getByLabelText("After aircraft")).toHaveValue("");
  expect(screen.getByRole("button", {name: "Review Extra Flight"})).toBeDisabled();
});

it.each(["holding", "retained_timing"])("invalidates closure review when a slot gains %s protection", (reason) => {
  const {props, rerender} = setup({tab: "Closure"});
  const current: AMANFlight = {...flight("SAS101", 12), freeze_reason: "none", slot_protection_reason: "none"};
  rerender(<AMANRunwayManagement {...props} state={{...state, flights: [current]}} />);
  fill("Operational reason", "Inspection");
  click("Review Closure");
  const protectedFlight = {...current, slot_protection_reason: reason};
  rerender(<AMANRunwayManagement {...props} state={{...state, flights: [protectedFlight]}} />);
  expect(screen.getByText(/Protected · SAS101/)).toBeVisible();
  expect(screen.getByRole("button", {name: "Insert closure"})).toBeDisabled();
});

it("blocks exact repeats of active and scheduled rates while allowing replacements", () => {
  const {props, rerender} = setup({tab: "Arrival rate"});
  const group = {...state.runway_groups[0], rate_effective_at: stamp(10)};
  rerender(<AMANRunwayManagement {...props} state={{...state, runway_groups: [group]}} />);
  const review = screen.getByRole("button", {name: "Review Arrival rate"});
  expect(review).toBeDisabled();
  fill("Arrivals per hour", "29");
  expect(review).toBeEnabled();
  fill("Effective from (UTC)", "2026-07-22T10:00");
  expect(screen.getByText(/current rate took effect/)).toBeVisible();
  expect(review).toBeDisabled();
  fill("Effective from (UTC)", stamp(47).slice(0, 16));
  expect(review).toBeEnabled();
  fill("Arrivals per hour", "23");
  expect(screen.getByText(/already scheduled/)).toBeVisible();
  expect(review).toBeDisabled();
  fill("Arrivals per hour", "24");
  expect(review).toBeEnabled();
  expect(props.onCommand).not.toHaveBeenCalled();
});

it("shows future rates and submits the reviewed UTC effective time", () => {
  const {props} = setup();
  expect(screen.getByText("23 arrivals/h")).toBeVisible();
  click("Arrival rate");
  fill("Effective from (UTC)", stamp(30).slice(0, 16));
  fill("Arrivals per hour", "24");
  click("Review Arrival rate");
  click("Set rate");
  expect(props.onCommand).toHaveBeenCalledExactlyOnceWith({
    type: "aman.set_rate",
    runway_group_id: "22L",
    effective_at: stamp(30),
    arrivals_per_hour: 24,
  });
});
