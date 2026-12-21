import {fireEvent, render, screen} from "@testing-library/react";
import {expect, it, vi} from "vitest";
import type {AMANState} from "@/api/aman";
import {AMANWakeSpacingDialog} from "./AMANWakeSpacingDialog";

const defaults = [[180, 0, 0, 0], [180, 0, 0, 0], [180, 120, 120, 120], [180, 180, 180, 180]];
const spacing = {categories: "LMHJ", max_seconds: 600, seconds: defaults, defaults};
const state = {airport: "EKCH", generated_at: "2026-12-21T18:00:00Z"} as AMANState;
const props = {state, spacing, pending: {}, rejections: {}, block: null, onClose: vi.fn(), onCommand: vi.fn(() => "cmd")};

it("submits only changed directional pairs and reconciles rejected edits", () => {
  const {rerender} = render(<AMANWakeSpacingDialog {...props} />);
  const pair = screen.getByLabelText("H leading M (seconds)");
  const apply = screen.getByRole("button", {name: "Apply spacing"});
  for (const value of ["", "-1", "1.5", "601"]) {
    fireEvent.change(pair, {target: {value}});
    expect(apply).toBeDisabled();
  }
  fireEvent.change(pair, {target: {value: "0"}});
  fireEvent.change(screen.getByLabelText("M leading H (seconds)"), {target: {value: "150"}});
  fireEvent.click(apply);
  expect(props.onCommand).toHaveBeenCalledWith({type: "aman.set_wake_spacing", changes: [
    {leader: "M", follower: "H", seconds: 150}, {leader: "H", follower: "M", seconds: 0},
  ]});
  rerender(<AMANWakeSpacingDialog {...props} pending={{cmd: {command_id: "cmd", type: "aman.set_wake_spacing", expected_revision: 2}}} />);
  expect(pair).toBeDisabled();
  expect(pair).toHaveValue("120");
  rerender(<AMANWakeSpacingDialog {...props} rejections={{cmd: {command_id: "cmd", code: "revision_conflict", current_revision: 3, retryable: true, message: "Revision changed"}}} />);
  expect(screen.getByText("Revision changed")).toBeVisible();
  expect(pair).toHaveValue("120");
});

it("blocks stale drafts and reloads the other controller’s values", () => {
  const {rerender} = render(<AMANWakeSpacingDialog {...props} />);
  const pair = screen.getByLabelText("H leading M (seconds)");
  fireEvent.change(pair, {target: {value: "140"}});
  const updated = structuredClone(spacing);
  updated.seconds[2][1] = 160;
  rerender(<AMANWakeSpacingDialog {...props} spacing={updated} />);
  expect(screen.getByRole("button", {name: "Apply spacing"})).toBeDisabled();
  fireEvent.click(screen.getByRole("button", {name: "Discard edits"}));
  expect(pair).toHaveValue("160");
});
