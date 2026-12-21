import {fireEvent, render, screen} from "@testing-library/react";
import {describe, expect, it, vi} from "vitest";

import type {AMANFlight} from "@/api/aman";
import {AMANQuickGapDialog} from "./AMANQuickGapDialog";

const flight = {
  callsign: "SAS123",
  runway_group_id: "ARRIVAL-22",
  slot: {runway_group_id: "ARRIVAL-22", sequence: 1, time: "2026-07-22T12:10:00.000Z"},
} as AMANFlight;

const defaults = {
  pendingCommands: {}, commandRejections: {}, disabled: false, flight, flights: [flight],
  groups: [{id: "ARRIVAL-22", active_rate_per_hour: 40}, {id: "ARRIVAL-04"}], onClose: vi.fn(),
};

describe("quick GAP dialog", () => {
  it("ignores historical slots and disables submission when the anchor leaves the sequence", () => {
    const onCommand = vi.fn();
    const historical = {...flight, callsign: "OLD", sequence_disposition: "desequenced" as const};
    const expedited = {...historical, callsign: "FAST", expedited: true};
    const props = {...defaults, flights: [flight, historical, expedited], onCommand};
    const {rerender} = render(<AMANQuickGapDialog {...props} />);
    fireEvent.click(screen.getByRole("button", {name: "One slot"}));
    expect(screen.getByText("Moves later · SAS123")).toBeVisible();
    const inactive = {...historical, callsign: flight.callsign};
    rerender(<AMANQuickGapDialog {...props} flight={inactive} flights={[inactive]} />);
    expect(screen.getByText(/Select an aircraft with a current runway slot/)).toBeVisible();
    const submit = screen.getByRole("button", {name: "Insert gap"});
    expect(submit).toBeDisabled();
    fireEvent.click(submit);
    fireEvent.click(screen.getByRole("button", {name: "after"}));
    expect(submit).toBeDisabled();
    expect(onCommand).not.toHaveBeenCalled();
  });

  it("distinguishes empty spacing from one slot at the selected aircraft on its own runway", () => {
    const onCommand = vi.fn(() => "my-gap");
    const next = {...flight, callsign: "NEXT", slot: {...flight.slot!, sequence: 2, time: "2026-07-22T12:11:30.000Z"}};
    const other = {...flight, callsign: "OTHER", slot: {...flight.slot!, runway_group_id: "ARRIVAL-04"}};
    render(<AMANQuickGapDialog {...defaults} flights={[other, next, flight]} onCommand={onCommand} />);
    fireEvent.change(screen.getByLabelText("GAP minutes"), {target: {value: "1"}});
    expect(screen.getByText(/No landing in this interval/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name: "04"}));
    fireEvent.click(screen.getByRole("button", {name: "One slot"}));
    expect(screen.getByText("Moves later · SAS123")).toBeVisible();
    expect(screen.getByText(/12:10:00–12:11:30 UTC/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));
    expect(onCommand).toHaveBeenCalledWith({
      type: "aman.create_gap", runway_group_id: "ARRIVAL-22",
      start: flight.slot!.time, slot_count: 1, label: "1 slot at SAS123",
    });
  });

  it("shows the millisecond boundaries that exclude the anchor and include the next landing", () => {
    const next = {...flight, callsign: "NEXT", slot: {...flight.slot!, sequence: 2, time: "2026-07-22T12:11:00.000Z"}};
    const props = {...defaults, flights: [flight, next], onCommand: vi.fn(() => "mine")};
    const {rerender} = render(<AMANQuickGapDialog {...props} />);
    fireEvent.change(screen.getByLabelText("GAP minutes"), {target: {value: "1"}});
    expect(screen.getByText(/12:10:00\.001–12:11:00\.001 UTC/)).toBeVisible();
    expect(screen.getByText("Moves later · NEXT")).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));
    const gap = {
      id: "mine", start: "2026-07-22T12:10:00.001Z", end: "2026-07-22T12:11:00.001Z",
      created_by: "FMP", created_at: flight.slot!.time, label: "1 min after SAS123",
    };
    rerender(<AMANQuickGapDialog {...props} groups={[{...defaults.groups[0], gaps: [gap]}]} />);
    expect(screen.getByText("Gap confirmed · 12:10:00.001–12:11:00.001 UTC")).toBeVisible();
  });

  it("previews the complete merged interval and includes traffic in the adjoining gap", () => {
    const gap = {id: "existing", start: "2026-07-22T12:11:30.000Z", end: "2026-07-22T12:13:00.000Z", created_by: "FMP", created_at: flight.slot!.time, label: "Existing"};
    const next = {...flight, callsign: "NEXT", slot: {...flight.slot!, sequence: 2, time: gap.start}};
    render(<AMANQuickGapDialog {...defaults} flights={[flight, next]} groups={[{...defaults.groups[0], gaps: [gap]}]} onCommand={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", {name: "One slot"}));
    expect(screen.getByText(/12:10:00–12:13:00 UTC/)).toBeVisible();
    expect(screen.getByText("Moves later · SAS123, NEXT")).toBeVisible();
    expect(screen.getByText(/reopen the whole combined interval/)).toBeVisible();
  });

  it("keeps a pending request separate from unrelated updates and shows its rejection for retry", () => {
    const onCommand = vi.fn(() => "mine");
    const props = {...defaults, onCommand};
    const pending = {command_id: "mine", type: "aman.create_gap" as const, expected_revision: 10};
    const denial = {command_id: "mine", message: "Revision changed", code: "revision_conflict", retryable: true, current_revision: 11};
    const {rerender} = render(<AMANQuickGapDialog {...props} />);
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));
    rerender(<AMANQuickGapDialog {...props} pendingCommands={{mine: pending}} />);
    expect(screen.getByText(/Waiting for AMAN/)).toBeVisible();
    expect(screen.queryByRole("button", {name: "Insert gap"})).toBeNull();
    const gap = {id: "other", start: flight.slot!.time, end: "2026-07-22T12:15:00.001Z", created_by: "FMP", created_at: flight.slot!.time, label: "Other"};
    rerender(<AMANQuickGapDialog {...props} groups={[{...defaults.groups[0], gaps: [gap]}]} />);
    expect(screen.getByText(/Gap not confirmed/)).toBeVisible();
    rerender(<AMANQuickGapDialog {...props} commandRejections={{mine: denial}} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Revision changed");
    expect(screen.getByRole("button", {name: "Insert gap"})).toBeEnabled();
    expect(onCommand).toHaveBeenCalledTimes(1);
  });

  it("allows cancellation without sending and prevents invalid or unauthorized submissions", () => {
    const onCommand = vi.fn();
    const props = {...defaults, onCommand, onClose: vi.fn()};
    const {rerender} = render(<AMANQuickGapDialog {...props} disabled />);
    const submit = screen.getByRole("button", {name: "Insert gap"});
    expect(submit).toBeDisabled();
    rerender(<AMANQuickGapDialog {...props} />);
    fireEvent.change(screen.getByLabelText("GAP minutes"), {target: {value: "1e25"}});
    expect(submit).toBeDisabled();
    rerender(<AMANQuickGapDialog {...props} groups={[{id: "ARRIVAL-22"}]} />);
    fireEvent.click(screen.getByRole("button", {name: "One slot"}));
    expect(submit).toBeDisabled();
    fireEvent.click(screen.getByRole("button", {name: "Cancel"}));
    expect(props.onClose).toHaveBeenCalledOnce();
    expect(onCommand).not.toHaveBeenCalled();
  });

  it("starts after the selected slot without reserving the aircraft's own opportunity", () => {
    const onCommand = vi.fn();
    render(<AMANQuickGapDialog {...defaults} onCommand={onCommand} />);
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));
    const intent = onCommand.mock.calls[0][0];
    expect(Date.parse(intent.start)).toBeGreaterThan(Date.parse(flight.slot!.time));
    expect(Date.parse(intent.end) - Date.parse(intent.start)).toBe(5 * 60_000);
  });

  it("preserves the operator's input when a live AMAN replacement arrives", () => {
    const onCommand = vi.fn();
    const props = {...defaults, onCommand};
    const {rerender} = render(<AMANQuickGapDialog {...props} />);
    fireEvent.click(screen.getByRole("button", {name: "before"}));
    fireEvent.change(screen.getByLabelText("GAP minutes"), {target: {value: "7"}});
    fireEvent.click(screen.getByRole("button", {name: "04"}));
    rerender(<AMANQuickGapDialog {...props} flight={{...flight, slot: {...flight.slot!, time: "2026-07-22T12:12:00.000Z"}}} groups={props.groups.map(group => ({...group}))} />);
    expect(screen.getByLabelText("GAP minutes")).toHaveValue(7);
    expect(screen.getByRole("button", {name: "before"})).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", {name: "04"})).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));
    expect(onCommand).toHaveBeenCalledWith(expect.objectContaining({runway_group_id: "ARRIVAL-04", start: "2026-07-22T12:05:00.000Z", end: "2026-07-22T12:12:00.000Z"}));
  });

  it("creates a design-style minute interval before or after the selected tag", () => {
    const onCommand = vi.fn();
    render(<AMANQuickGapDialog {...defaults} onCommand={onCommand} />);

    expect(screen.getByRole("button", {name: "after"})).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", {name: "before"}));
    fireEvent.change(screen.getByLabelText("GAP minutes"), {target: {value: "7"}});
    fireEvent.click(screen.getByRole("button", {name: "04"}));
    fireEvent.click(screen.getByRole("button", {name: "Insert gap"}));

    expect(onCommand).toHaveBeenCalledWith({
      type: "aman.create_gap",
      runway_group_id: "ARRIVAL-04",
      start: "2026-07-22T12:03:00.000Z",
      end: "2026-07-22T12:10:00.000Z",
      label: "7 min before SAS123",
    });
  });
});
