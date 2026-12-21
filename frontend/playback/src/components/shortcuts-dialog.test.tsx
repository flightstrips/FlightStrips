import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { SHORTCUTS, ShortcutsDialog } from "@/components/ShortcutsDialog"

describe("Keyboard shortcuts dialog", () => {
  it("lists every shortcut while single-key shortcuts are on, and links to the keyboard settings", async () => {
    const user = userEvent.setup()
    const onOpenSettings = vi.fn()
    render(<ShortcutsDialog open onOpenChange={() => {}} characterKeys onOpenSettings={onOpenSettings} />)
    for (const s of SHORTCUTS) expect(screen.getByText(s.label)).toBeInTheDocument()
    expect(screen.getByText(/can be turned off in Settings/)).toBeInTheDocument()
    // The switch moved to Settings.
    expect(screen.queryByRole("switch")).toBeNull()
    await user.click(screen.getByRole("button", { name: "Keyboard settings" }))
    expect(onOpenSettings).toHaveBeenCalled()
  })

  it("leaves out the single-key shortcuts when they are off", () => {
    render(<ShortcutsDialog open onOpenChange={() => {}} characterKeys={false} onOpenSettings={() => {}} />)
    expect(screen.getByText("Play / pause")).toBeInTheDocument()
    expect(screen.getByText("Back / forward 10 s")).toBeInTheDocument()
    for (const s of SHORTCUTS.filter((x) => x.character)) expect(screen.queryByText(s.label)).toBeNull()
    expect(screen.getByText("Single-key shortcuts are off.")).toBeInTheDocument()
  })

  it("has no Settings link without a handler", () => {
    render(<ShortcutsDialog open onOpenChange={() => {}} />)
    expect(screen.queryByRole("button", { name: "Keyboard settings" })).toBeNull()
  })
})
