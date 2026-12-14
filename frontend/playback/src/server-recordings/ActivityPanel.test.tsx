import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { ActivityPanel } from "./ActivityPanel"

it("reveals the playhead's row even when it is on the current page below the visible list", () => {
  const events = Array.from({ length: 150 }, (_, time) => ({ time, type: "bay", callsign: "SAS123", description: `Change ${time}` }))
  const scroll = vi.spyOn(Element.prototype, "scrollIntoView")
  const seek = vi.fn()
  const { rerender } = render(<ActivityPanel events={events} time={80} onSeek={seek} />)
  fireEvent.click(screen.getByRole("button", { name: "At playhead" }))
  expect(scroll).toHaveBeenLastCalledWith({ block: "nearest" })
  expect(scroll.mock.instances.at(-1)).toContainElement(screen.getByRole("button", { name: "Jump to 00:01:20: SAS123 Change 80" }))
  rerender(<ActivityPanel events={events} time={120} onSeek={seek} />)
  fireEvent.click(screen.getByRole("button", { name: "At playhead" }))
  fireEvent.click(screen.getByRole("button", { name: "Jump to 00:02:00: SAS123 Change 120" }))
  expect(seek).toHaveBeenCalledWith(120)
  scroll.mockRestore()
})
