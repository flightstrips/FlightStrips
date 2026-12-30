import { cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { useState } from "react"
import { describe, expect, it, vi } from "vitest"
import { SettingsDialog, type FinalApproachInfo, type SettingsSection } from "@/components/SettingsDialog"
import { DEFAULT_SEPARATION, DEFAULT_SETTINGS, type SeparationSettings, type ViewerSettings } from "@/lib/settings"

function setup({ section = "playback", finalApproach, glidePathAssumed, settings = DEFAULT_SETTINGS }: { section?: SettingsSection; finalApproach?: FinalApproachInfo; glidePathAssumed?: boolean; settings?: ViewerSettings } = {}) {
  const onChange = vi.fn<(patch: Partial<ViewerSettings>) => void>()
  const onSeparationChange = vi.fn<(patch: Partial<SeparationSettings>) => void>()
  const onShowShortcuts = vi.fn()
  function Harness() {
    const [current, setCurrent] = useState<SettingsSection>(section)
    return (
      <SettingsDialog
        open
        onOpenChange={() => {}}
        section={current}
        onSectionChange={setCurrent}
        settings={settings}
        onChange={onChange}
        onSeparationChange={onSeparationChange}
        finalApproach={finalApproach}
        glidePathAssumed={glidePathAssumed}
        onShowShortcuts={onShowShortcuts}
      />
    )
  }
  render(<Harness />)
  return { onChange, onSeparationChange, onShowShortcuts, user: userEvent.setup() }
}

const within_ = (group: HTMLElement, name: string) => Array.from(group.querySelectorAll("button")).find((b) => b.textContent === name)!

describe("Settings dialog", () => {
  it("lists every section and switches between them", async () => {
    const { user } = setup()
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument()
    const tabs = screen.getAllByRole("tab").map((t) => t.textContent)
    expect(tabs).toEqual(["Playback", "Separation", "Final approach", "Privacy & data", "Keyboard", "Credits"])
    expect(screen.getByRole("tab", { name: "Playback" })).toHaveAttribute("aria-selected", "true")
    await user.click(screen.getByRole("tab", { name: "Keyboard" }))
    expect(screen.getByRole("switch", { name: "Single-key shortcuts" })).toBeInTheDocument()
  })

  it("credits: names the source and licence of the aircraft icons and says they were changed", async () => {
    const { user } = setup()
    await user.click(screen.getByRole("tab", { name: "Credits" }))
    expect(screen.getByRole("link", { name: "VATSIM Radar" })).toHaveAttribute("href", "https://github.com/VATSIM-Radar/vatsim-radar")
    expect(screen.getByRole("link", { name: "CC BY-NC 4.0" })).toHaveAttribute("href", "https://creativecommons.org/licenses/by-nc/4.0/")
    expect(screen.getByText(/recoloured and resized/)).toBeInTheDocument()
  })

  it("playback: position source and transition altitude", async () => {
    const { user, onChange } = setup()
    await user.click(screen.getByRole("radio", { name: "Interpolated" }))
    expect(onChange).toHaveBeenCalledWith({ interpolate: true })
    const ta = screen.getByLabelText("Transition altitude")
    expect(ta).toHaveValue(DEFAULT_SETTINGS.transitionAltitude)
    await user.clear(ta)
    await user.type(ta, "6000{Enter}")
    expect(onChange).toHaveBeenCalledWith({ transitionAltitude: 6000 })
  })

  it("separation: close margins, aerodrome exclusion and its limits", async () => {
    const { user, onSeparationChange } = setup({ section: "separation" })
    const nm = screen.getByLabelText("Close margin in NM")
    const ft = screen.getByLabelText("Close margin in ft")
    expect(nm).toHaveValue(DEFAULT_SEPARATION.marginNm)
    expect(ft).toHaveValue(DEFAULT_SEPARATION.marginFt)
    await user.clear(ft)
    await user.type(ft, "700{Enter}")
    expect(onSeparationChange).toHaveBeenCalledWith({ marginFt: 700 })
    expect(screen.getByRole("switch", { name: "Exclude aerodrome traffic" })).toBeChecked()
    await user.click(screen.getByRole("switch", { name: "Exclude aerodrome traffic" }))
    expect(onSeparationChange).toHaveBeenCalledWith({ excludeAerodrome: false })
    const radius = screen.getByLabelText("Within")
    expect(radius).toHaveValue(8)
    await user.clear(radius)
    await user.type(radius, "5{Enter}")
    expect(onSeparationChange).toHaveBeenCalledWith({ aerodromeRadiusNm: 5 })
    expect(screen.getByLabelText("Below")).toHaveValue(2000)
  })

  it("separation: reduced final needs a sector file, otherwise parameters and per-airport choices", async () => {
    setup({ section: "separation", finalApproach: { available: false, airports: [] } })
    expect(screen.getByText("Needs sector file")).toBeInTheDocument()
    cleanup()

    const { user, onSeparationChange } = setup({ section: "separation", finalApproach: { available: true, airports: [{ airport: "EKXX", runways: ["04L", "04R", "22L", "22R"] }] } })
    expect(screen.queryByText("Needs sector file")).toBeNull()
    expect(screen.getByRole("switch", { name: "Reduced final" })).toBeChecked()
    expect(screen.getByLabelText("Final minimum")).toHaveValue(2.5)
    expect(screen.getByLabelText("Final within")).toHaveValue(10)
    expect(screen.getByLabelText("Final lateral")).toHaveValue(1)
    expect(screen.getByLabelText("Final track")).toHaveValue(20)
    expect(screen.getByLabelText("Final below")).toHaveValue(4000)
    await user.click(screen.getByRole("switch", { name: "Reduced final" }))
    expect(onSeparationChange).toHaveBeenLastCalledWith({ final: { ...DEFAULT_SEPARATION.final, enabled: false } })
    const within = screen.getByLabelText("Final within")
    await user.clear(within)
    await user.type(within, "8{Enter}")
    expect(onSeparationChange).toHaveBeenLastCalledWith({ final: { ...DEFAULT_SEPARATION.final, withinNm: 8 } })
    await user.click(screen.getByRole("switch", { name: "Reduced final EKXX" }))
    expect(onSeparationChange).toHaveBeenLastCalledWith({ final: { ...DEFAULT_SEPARATION.final, airports: { EKXX: { enabled: false } } } })
    // All runways are selected by default; deselecting one stores the subset.
    const group = screen.getByLabelText("Runways EKXX")
    expect(within_(group, "22L")).toHaveAttribute("aria-pressed", "true")
    await user.click(within_(group, "22R"))
    expect(onSeparationChange).toHaveBeenLastCalledWith({ final: { ...DEFAULT_SEPARATION.final, airports: { EKXX: { runways: ["04L", "04R", "22L"] } } } })
  })

  it("separation: without a recording the per-airport list is left out", () => {
    setup({ section: "separation" })
    expect(screen.getByRole("switch", { name: "Reduced final" })).toBeInTheDocument()
    expect(screen.queryByText("Needs sector file")).toBeNull()
    expect(screen.queryByRole("list", { name: "Reduced final airports" })).toBeNull()
  })

  it("final approach: glide path angle, and says when the view uses it", async () => {
    const { user, onChange } = setup({ section: "final", glidePathAssumed: true })
    const angle = screen.getByLabelText("Glide path angle")
    expect(angle).toHaveValue(DEFAULT_SETTINGS.glidePathDeg)
    await user.clear(angle)
    await user.type(angle, "3.5{Enter}")
    expect(onChange).toHaveBeenCalledWith({ glidePathDeg: 3.5 })
    expect(screen.getByText(/uses this angle now/)).toBeInTheDocument()
  })

  it("privacy: aircraft photos and airline logos", async () => {
    const { user, onChange } = setup({ section: "privacy" })
    const media = screen.getByRole("switch", { name: "Load aircraft photos and airline logos" })
    expect(media).toBeChecked()
    await user.click(media)
    expect(onChange).toHaveBeenCalledWith({ loadMedia: false })
  })

  it("keyboard: single-key shortcuts and the shortcuts list", async () => {
    const { user, onChange, onShowShortcuts } = setup({ section: "keyboard" })
    await user.click(screen.getByRole("switch", { name: "Single-key shortcuts" }))
    expect(onChange).toHaveBeenCalledWith({ characterShortcuts: false })
    await user.click(screen.getByRole("button", { name: "Keyboard shortcuts" }))
    expect(onShowShortcuts).toHaveBeenCalled()
  })

  it("returns focus to its opener, or to the toolbar's Settings button when the opener has gone", async () => {
    const user = userEvent.setup()
    function Harness() {
      const [open, setOpen] = useState(false)
      const [menu, setMenu] = useState(true)
      return (
        <>
          <button data-settings-trigger>Settings</button>
          <button onClick={() => setOpen(true)}>Opener</button>
          {menu && (
            <button
              onClick={() => {
                setMenu(false)
                setOpen(true)
              }}
            >
              Menu item
            </button>
          )}
          <SettingsDialog
            open={open}
            onOpenChange={setOpen}
            section="playback"
            onSectionChange={() => {}}
            settings={DEFAULT_SETTINGS}
            onChange={() => {}}
            onSeparationChange={() => {}}
          />
        </>
      )
    }
    render(<Harness />)
    // Opened from a button that is still there: focus goes back to it.
    await user.click(screen.getByRole("button", { name: "Opener" }))
    await screen.findByRole("dialog")
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    // Radix gives focus back after the dialog has unmounted, on a timer.
    await waitFor(() => expect(screen.getByRole("button", { name: "Opener" })).toHaveFocus())
    // Opened from a menu item that has gone since: focus goes to the toolbar's Settings button, not the page.
    await user.click(screen.getByRole("button", { name: "Menu item" }))
    await screen.findByRole("dialog")
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(screen.getByRole("button", { name: "Settings" })).toHaveFocus()
  })
})
