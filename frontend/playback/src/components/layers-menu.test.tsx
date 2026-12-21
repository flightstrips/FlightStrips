import { render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { DisplayMenu } from "@/components/DisplayMenu"
import { HoldsMenuButton } from "@/components/HoldsMenuButton"
import { DEFAULT_SETTINGS, type ViewerSettings } from "@/lib/settings"
import type { HoldsModel } from "@/hooks/use-holds"

const settings: ViewerSettings = { ...DEFAULT_SETTINGS, trailSeconds: 120, labels: "full", leader: { unit: "nm", length: 0 } }

async function open(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: "Layers" }))
  return screen.getByTestId("layers-menu")
}

describe("Layers menu", () => {
  it("lists the traffic options and changes them", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<DisplayMenu settings={settings} onChange={onChange} />)
    const menu = await open(user)
    const traffic = within(menu).getByRole("region", { name: "Traffic" })

    expect(within(traffic).getByRole("combobox", { name: "Trail lines" })).toHaveTextContent("2 min")
    expect(within(traffic).getByRole("combobox", { name: "Leader lines" })).toHaveTextContent("Off")
    await user.click(within(traffic).getByRole("radio", { name: "Callsign" }))
    expect(onChange).toHaveBeenLastCalledWith({ labels: "callsign" })
    await user.click(within(traffic).getByRole("switch", { name: "Level-off arc" }))
    expect(onChange).toHaveBeenLastCalledWith({ levelOffArc: false })

    await user.click(within(traffic).getByRole("combobox", { name: "Trail lines" }))
    await user.click(screen.getByRole("option", { name: "10 min" }))
    expect(onChange).toHaveBeenLastCalledWith({ trailSeconds: 600 })

    await user.click(within(traffic).getByRole("combobox", { name: "Leader lines" }))
    await user.click(screen.getByRole("option", { name: "2 min" }))
    expect(onChange).toHaveBeenLastCalledWith({ leader: { unit: "min", length: 2 } })
  })

  it("offers holds, procedures and the scope airspace only when the session can draw them", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const holds = { enabled: true, onEnabledChange: vi.fn() }
    const procedures = { enabled: false, onEnabledChange: vi.fn() }
    const airspace = { enabled: true, onEnabledChange: vi.fn(), label: "EKCH_APP" }
    const { rerender } = render(<DisplayMenu settings={settings} onChange={onChange} />)
    let overlays = within(await open(user)).getByRole("region", { name: "Overlays" })
    expect(within(overlays).getAllByRole("switch").map((s) => s.getAttribute("id"))).toEqual(["online-sectors"])

    rerender(<DisplayMenu settings={settings} onChange={onChange} holds={holds} procedures={procedures} airspace={airspace} />)
    overlays = within(screen.getByTestId("layers-menu")).getByRole("region", { name: "Overlays" })
    await user.click(within(overlays).getByRole("switch", { name: "Holds" }))
    expect(holds.onEnabledChange).toHaveBeenCalledWith(false)
    await user.click(within(overlays).getByRole("switch", { name: "Procedures" }))
    expect(procedures.onEnabledChange).toHaveBeenCalledWith(true)
    const scope = within(overlays).getByRole("switch", { name: /Scope airspace/ })
    expect(scope).toHaveAccessibleName("Scope airspace EKCH_APP")
    await user.click(scope)
    expect(airspace.onEnabledChange).toHaveBeenCalledWith(false)
    await user.click(within(overlays).getByRole("switch", { name: "Online sectors" }))
    expect(onChange).toHaveBeenLastCalledWith({ onlineSectors: true })
  })

  it("changes the base map", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<DisplayMenu settings={settings} onChange={onChange} />)
    const base = within(await open(user)).getByRole("region", { name: "Base map" })
    await user.click(within(base).getByRole("radio", { name: "Detailed" }))
    expect(onChange).toHaveBeenLastCalledWith({ basemap: "detailed" })
    await user.click(within(base).getByRole("switch", { name: "Place names" }))
    expect(onChange).toHaveBeenLastCalledWith({ placeNames: false })
  })

  it("keeps only the trail lines in the final approach view", async () => {
    const user = userEvent.setup()
    render(<DisplayMenu settings={settings} onChange={() => {}} holds={{ enabled: true, onEnabledChange: () => {} }} view="final" />)
    const menu = await open(user)
    expect(within(menu).getByRole("combobox", { name: "Trail lines" })).toBeInTheDocument()
    expect(within(menu).queryByRole("combobox", { name: "Leader lines" })).toBeNull()
    expect(within(menu).queryByRole("region", { name: "Overlays" })).toBeNull()
    expect(within(menu).queryByRole("region", { name: "Base map" })).toBeNull()
  })

  it("can be opened from outside", () => {
    const { rerender } = render(<DisplayMenu settings={settings} onChange={() => {}} open={false} onOpenChange={() => {}} />)
    expect(screen.queryByTestId("layers-menu")).toBeNull()
    rerender(<DisplayMenu settings={settings} onChange={() => {}} open onOpenChange={() => {}} />)
    expect(screen.getByTestId("layers-menu")).toBeInTheDocument()
  })
})

describe("Holds menu", () => {
  it("lists the hold fixes without a map layer switch", async () => {
    const user = userEvent.setup()
    const holds = { status: "ready", definitions: [], snapshots: [], summaries: [] } as unknown as HoldsModel
    render(<HoldsMenuButton ui={{ holds, openFixes: [], onOpen: () => {} }} />)
    await user.click(screen.getByRole("button", { name: "Holds" }))
    expect(screen.queryByRole("switch")).toBeNull()
  })
})
