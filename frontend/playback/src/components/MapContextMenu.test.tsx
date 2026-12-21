import { render, screen, waitFor } from "@testing-library/react"
import { useState } from "react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { DisplayMenu } from "@/components/DisplayMenu"
import { DEFAULT_SETTINGS } from "@/lib/settings"
import { MapContextMenu } from "./MapContextMenu"

/** Open a submenu and choose an item with the keyboard (Radix submenus open on pointer move, which jsdom does not model). */
async function pick(user: ReturnType<typeof userEvent.setup>, sub: RegExp, item: string) {
  ;(await screen.findByRole("menuitem", { name: sub })).focus()
  await user.keyboard("{ArrowRight}")
  ;(await screen.findByRole("menuitemradio", { name: item })).focus()
  await user.keyboard("{Enter}")
}

const settings = { ...DEFAULT_SETTINGS, trailSeconds: 120, labels: "callsign" as const, leader: { unit: "nm" as const, length: 0 } }

describe("map right-click menu", () => {
  it("shows the current trail, leader and label settings and changes them", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<MapContextMenu point={{ x: 100, y: 80 }} onClose={() => {}} settings={settings} onChange={onChange} />)

    const menu = await screen.findByTestId("map-context-menu")
    expect(menu).toHaveTextContent("Trail lines 2 min")
    expect(menu).toHaveTextContent("Leader lines Off")
    expect(menu).toHaveTextContent("Aircraft labels Callsign")

    await pick(user, /Leader lines/, "2 min")
    expect(onChange).toHaveBeenCalledWith({ leader: { unit: "min", length: 2 } })
  })

  it("picks a distance leader, a trail length and a label mode", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const { rerender } = render(<MapContextMenu point={{ x: 0, y: 0 }} onClose={() => {}} settings={settings} onChange={onChange} />)
    await pick(user, /Leader lines/, "5 NM")
    expect(onChange).toHaveBeenLastCalledWith({ leader: { unit: "nm", length: 5 } })

    rerender(<MapContextMenu point={{ x: 1, y: 1 }} onClose={() => {}} settings={settings} onChange={onChange} />)
    await pick(user, /Trail lines/, "10 min")
    expect(onChange).toHaveBeenLastCalledWith({ trailSeconds: 600 })

    await pick(user, /Aircraft labels/, "Full")
    expect(onChange).toHaveBeenLastCalledWith({ labels: "full" })
  })

  it("turns the level-off arc off and on", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const { rerender } = render(<MapContextMenu point={{ x: 0, y: 0 }} onClose={() => {}} settings={settings} onChange={onChange} />)
    const item = await screen.findByRole("menuitemcheckbox", { name: "Level-off arc" })
    expect(item).toHaveAttribute("aria-checked", "true")
    await user.click(item)
    expect(onChange).toHaveBeenLastCalledWith({ levelOffArc: false })

    rerender(<MapContextMenu point={{ x: 1, y: 1 }} onClose={() => {}} settings={{ ...settings, levelOffArc: false }} onChange={onChange} />)
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Level-off arc" }))
    expect(onChange).toHaveBeenLastCalledWith({ levelOffArc: true })
  })

  it("resets moved labels, and offers it only once a label has been moved", async () => {
    const user = userEvent.setup()
    const reset = vi.fn()
    const { rerender } = render(<MapContextMenu point={{ x: 0, y: 0 }} onClose={() => {}} settings={settings} onChange={() => {}} onResetLabels={reset} />)
    expect(await screen.findByRole("menuitem", { name: "Reset label positions" })).toHaveAttribute("aria-disabled", "true")

    rerender(<MapContextMenu point={{ x: 1, y: 1 }} onClose={() => {}} settings={settings} onChange={() => {}} movedLabels onResetLabels={reset} />)
    await user.click(await screen.findByRole("menuitem", { name: "Reset label positions" }))
    expect(reset).toHaveBeenCalledOnce()
  })

  it("is closed without a point", () => {
    render(<MapContextMenu point={null} onClose={() => {}} settings={settings} onChange={() => {}} />)
    expect(screen.queryByTestId("map-context-menu")).toBeNull()
  })

  it("opens Layers once the menu has closed", async () => {
    const user = userEvent.setup()
    const onOpenLayers = vi.fn()
    // Like App: closing clears the point and remounts the menu under a new key.
    function Harness() {
      const [point, setPoint] = useState<{ x: number; y: number } | null>({ x: 10, y: 10 })
      return (
        <MapContextMenu
          key={point ? `${point.x},${point.y}` : "closed"}
          point={point}
          onClose={() => setPoint(null)}
          settings={settings}
          onChange={() => {}}
          onOpenLayers={onOpenLayers}
        />
      )
    }
    render(<Harness />)
    await user.click(await screen.findByRole("menuitem", { name: "All layers…" }))
    await waitFor(() => expect(screen.queryByTestId("map-context-menu")).toBeNull())
    expect(onOpenLayers).toHaveBeenCalledTimes(1)
  })

  it("opens the Layers popover from the menu with focus inside it, and Esc gives focus back to the Layers button", async () => {
    const user = userEvent.setup()
    // Wired as in App: the menu remounts under a new key on close and opens the controlled Layers popover.
    function Harness() {
      const [point, setPoint] = useState<{ x: number; y: number } | null>(null)
      const [layersOpen, setLayersOpen] = useState(false)
      return (
        <>
          <button onClick={() => setPoint({ x: 10, y: 10 })}>Open map menu</button>
          <MapContextMenu
            key={point ? `${point.x},${point.y}` : "closed"}
            point={point}
            onClose={() => setPoint(null)}
            settings={settings}
            onChange={() => {}}
            onOpenLayers={() => setLayersOpen(true)}
          />
          <DisplayMenu settings={settings} onChange={() => {}} open={layersOpen} onOpenChange={setLayersOpen} />
        </>
      )
    }
    render(<Harness />)
    for (const via of ["mouse", "keyboard"] as const) {
      await user.click(screen.getByRole("button", { name: "Open map menu" }))
      const item = await screen.findByRole("menuitem", { name: "All layers…" })
      if (via === "mouse") await user.click(item)
      else {
        item.focus()
        await user.keyboard("{Enter}")
      }
      const layers = await screen.findByTestId("layers-menu")
      await waitFor(() => expect(layers).toContainElement(document.activeElement as HTMLElement))
      expect(screen.queryByTestId("map-context-menu")).toBeNull()
      await user.keyboard("{Escape}")
      await waitFor(() => expect(screen.queryByTestId("layers-menu")).toBeNull())
      expect(screen.getByRole("button", { name: "Layers" })).toHaveFocus()
    }
  })

  it("leaves out the Layers item without a handler", async () => {
    render(<MapContextMenu point={{ x: 0, y: 0 }} onClose={() => {}} settings={settings} onChange={() => {}} />)
    await screen.findByTestId("map-context-menu")
    expect(screen.queryByRole("menuitem", { name: "All layers…" })).toBeNull()
  })
})
