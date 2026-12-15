import { render, screen } from "@testing-library/react";
import { useEffect } from "react";
import { describe, expect, it, vi } from "vitest";

vi.mock("@/routes/AppRouter", () => ({ default: () => null }));
import { BoardBoundary } from "./PlaybackBoard";

function Board({ fail, onMount }: { fail: boolean; onMount: () => void }) {
  useEffect(onMount, [onMount]);
  if (fail) throw new Error("layout crashed");
  return <p>recorded strips</p>;
}

describe("historical board error boundary", () => {
  it("retries with a new store but never remounts a healthy board", () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const onMount = vi.fn();
    const first = {}, second = {}, third = {};
    const view = render(<BoardBoundary store={first}><Board fail onMount={onMount} /></BoardBoundary>);
    expect(screen.getByRole("alert")).toHaveTextContent("cannot be displayed");

    // Same store: the error stays.
    view.rerender(<BoardBoundary store={first}><Board fail={false} onMount={onMount} /></BoardBoundary>);
    expect(screen.getByRole("alert")).toBeInTheDocument();

    // A seek replaced the store: the board renders again.
    view.rerender(<BoardBoundary store={second}><Board fail={false} onMount={onMount} /></BoardBoundary>);
    expect(screen.getByText("recorded strips")).toBeInTheDocument();
    expect(onMount).toHaveBeenCalledTimes(1);

    // A later snapshot replaces the store again without remounting the board.
    view.rerender(<BoardBoundary store={third}><Board fail={false} onMount={onMount} /></BoardBoundary>);
    expect(onMount).toHaveBeenCalledTimes(1);
  });
});
