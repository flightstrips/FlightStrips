import { act, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { MapControls } from "@/components/MapControls"
import type { ReactNode } from "react"
import { ViewSwitch } from "@/components/ViewMenu"
import { TooltipProvider } from "@/components/ui/tooltip"
import type { HoldsModel } from "@/hooks/use-holds"
import { DEFAULT_SEPARATION, DEFAULT_SETTINGS } from "@/lib/settings"
import type { ViewMode } from "@/lib/views"

const holds = { status: "ready", definitions: [], snapshots: [], summaries: [] } as unknown as HoldsModel

function renderToolbar(over: { view?: ViewMode; stripsVisible?: boolean; onViewChange?: (v: ViewMode) => void; toggleStrips?: () => void; account?: ReactNode } = {}) {
  return render(
    <TooltipProvider>
      <MapControls
        map={{ current: null }}
        settings={DEFAULT_SETTINGS}
        onSettings={() => {}}
        canFollow={false}
        following={false}
        onToggleFollow={() => {}}
        onFit={() => {}}
        view={over.view ?? "map"}
        onViewChange={over.onViewChange ?? (() => {})}
        stripBoard={{ visible: over.stripsVisible ?? false, toggle: over.toggleStrips ?? (() => {}) }}
        holdsUi={{ holds, openFixes: [], onOpen: () => {} }}
        separationUi={{
          settings: DEFAULT_SEPARATION,
          onSettings: () => {},
          infringements: 0,
          scan: { status: "idle" },
          onEventClick: () => {},
          manualCount: 0,
          windowOpen: false,
          onOpenWindow: () => {},
          onClearSet: () => {},
        }}
        onOpenSettings={() => {}}
        account={over.account}
      />
    </TooltipProvider>,
  )
}

const hasChevron = (el: HTMLElement) => el.querySelector("[data-menu-chevron]") !== null

describe("map toolbar", () => {
  afterEach(() => vi.restoreAllMocks())

  it("marks the buttons that open a menu with a chevron and nothing else", () => {
    renderToolbar()
    const toolbar = screen.getByRole("toolbar", { name: "Map features" })
    for (const name of [/^Holds/, /^Separation/, "Layers"]) {
      const button = within(toolbar).getByRole("button", { name })
      expect(button).toHaveAttribute("aria-haspopup")
      expect(hasChevron(button)).toBe(true)
    }
    // A panel toggle shows a pressed state instead; the gear opens a dialog; the views are a segmented control.
    const strips = within(toolbar).getByRole("button", { name: "Strip board" })
    expect(strips).toHaveAttribute("aria-pressed", "false")
    expect(hasChevron(strips)).toBe(false)
    expect(hasChevron(within(toolbar).getByRole("button", { name: "Settings" }))).toBe(false)
    for (const radio of within(toolbar).getAllByRole("radio")) expect(hasChevron(radio)).toBe(false)
  })

  it.each(["map", "final", "stats"] as const)("ends with the account in the %s view, and has no such group without one", (view) => {
    const { unmount } = renderToolbar({ view, account: <button>Account</button> })
    const groups = within(screen.getByRole("toolbar", { name: "Map features" })).getAllByRole("group")
    expect(within(groups.at(-1)!).getByRole("button", { name: "Account" })).toBeInTheDocument()
    unmount()
    renderToolbar({ view })
    expect(screen.queryByRole("group", { name: "Account" })).toBeNull()
  })

  it("tells the views how tall the toolbar is", () => {
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(112)
    const onToolbarHeight = vi.fn()
    render(<TooltipProvider><MapControls map={{ current: null }} settings={DEFAULT_SETTINGS} onSettings={() => {}} canFollow={false} following={false} onToggleFollow={() => {}} onFit={() => {}} onToolbarHeight={onToolbarHeight} /></TooltipProvider>)
    expect(onToolbarHeight).toHaveBeenLastCalledWith(112)
  })

  it("counts the notice under the toolbar while there is one", () => {
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (this: HTMLElement) {
      return this.getAttribute("role") === "toolbar" ? 40 : this.textContent === "Problem" ? 60 : 0
    })
    const onToolbarHeight = vi.fn()
    const toolbar = (accountNotice?: ReactNode) => <TooltipProvider><MapControls map={{ current: null }} settings={DEFAULT_SETTINGS} onSettings={() => {}} canFollow={false} following={false} onToggleFollow={() => {}} onFit={() => {}} onToolbarHeight={onToolbarHeight} accountNotice={accountNotice} /></TooltipProvider>
    const Nothing = () => null
    const { rerender } = render(toolbar(<Nothing />))
    expect(onToolbarHeight).toHaveBeenLastCalledWith(40)
    rerender(toolbar())
    rerender(toolbar(<p>Problem</p>))
    expect(onToolbarHeight).toHaveBeenLastCalledWith(108)
    rerender(toolbar())
    expect(onToolbarHeight).toHaveBeenLastCalledWith(40)
  })

  it("shows the strip board as pressed while it is open", async () => {
    const user = userEvent.setup()
    const toggle = vi.fn()
    renderToolbar({ stripsVisible: true, toggleStrips: toggle })
    const strips = screen.getByRole("button", { name: "Strip board" })
    expect(strips).toHaveAttribute("aria-pressed", "true")
    await user.click(strips)
    expect(toggle).toHaveBeenCalledTimes(1)
  })

  it("switches views from the segmented control and adds the runway menu next to it in the final view", async () => {
    const user = userEvent.setup()
    const onViewChange = vi.fn()
    const { rerender } = renderToolbar({ onViewChange })
    const views = screen.getByRole("radiogroup", { name: "View" })
    expect(within(views).getByRole("radio", { name: "Map" })).toBeChecked()
    // The selected look comes from data-state, which a tooltip trigger on the item itself would overwrite.
    expect(within(views).getByRole("radio", { name: "Map" })).toHaveAttribute("data-state", "on")
    expect(within(views).getByRole("radio", { name: "Final approach" })).toHaveAttribute("data-state", "off")
    await user.click(within(views).getByRole("radio", { name: "Final approach" }))
    expect(onViewChange).toHaveBeenCalledWith("final")
    rerender(
      <TooltipProvider>
        <MapControls
          map={{ current: null }}
          settings={DEFAULT_SETTINGS}
          onSettings={() => {}}
          canFollow={false}
          following={false}
          onToggleFollow={() => {}}
          onFit={() => {}}
          view="final"
          onViewChange={onViewChange}
          finalRunway={{ airports: [{ airport: "EKXX", options: [{ id: "rwy:18", label: "18", runway: "18" }], arrivals: 1 }], current: { airport: "EKXX", id: "rwy:18", label: "18" }, inUse: undefined, following: true, onChange: () => {} }}
        />
      </TooltipProvider>,
    )
    expect(screen.getByRole("radio", { name: "Final approach" })).toBeChecked()
    const runway = screen.getByRole("button", { name: "Runway: EKXX 18" })
    expect(hasChevron(runway)).toBe(true)
    // The runway belongs to the view, so it sits in the view's group.
    expect(runway.closest("[data-toolbar-group]")).toHaveAttribute("data-toolbar-group", "view")
  })

  it("drops labels, panel buttons first, only as far as the row needs to stay on one line", () => {
    // jsdom has no layout: the display group "wraps" (sits lower) while the row shows the labels in `wrapsAt`.
    let wrapsAt: string[] = []
    vi.spyOn(HTMLElement.prototype, "offsetTop", "get").mockImplementation(function (this: HTMLElement) {
      return this.dataset.toolbarGroup === "display" && wrapsAt.includes(this.parentElement?.dataset.labels ?? "") ? 40 : 0
    })
    const toolbar = () => screen.getByRole("toolbar", { name: "Map features" })
    let view = renderToolbar()
    expect(toolbar()).toHaveAttribute("data-labels", "all")
    view.unmount()
    wrapsAt = ["all"]
    view = renderToolbar()
    expect(toolbar()).toHaveAttribute("data-labels", "view")
    view.unmount()
    wrapsAt = ["all", "view"]
    renderToolbar()
    expect(toolbar()).toHaveAttribute("data-labels", "none")
  })

  it("drops labels when the toolbar gets too narrow and brings them back when there is room again", () => {
    let wrapsAt: string[] = []
    vi.spyOn(HTMLElement.prototype, "offsetTop", "get").mockImplementation(function (this: HTMLElement) {
      return this.dataset.toolbarGroup === "display" && wrapsAt.includes(this.parentElement?.dataset.labels ?? "") ? 40 : 0
    })
    const callbacks: ResizeObserverCallback[] = []
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(cb: ResizeObserverCallback) {
          callbacks.push(cb)
        }
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    const resize = () => act(() => callbacks.forEach((cb) => cb([], {} as ResizeObserver)))
    renderToolbar()
    const toolbar = screen.getByRole("toolbar", { name: "Map features" })
    expect(toolbar).toHaveAttribute("data-labels", "all")
    wrapsAt = ["all"]
    resize()
    expect(toolbar).toHaveAttribute("data-labels", "view")
    wrapsAt = ["all", "view"]
    resize()
    expect(toolbar).toHaveAttribute("data-labels", "none")
    wrapsAt = []
    resize()
    expect(toolbar).toHaveAttribute("data-labels", "all")
    vi.unstubAllGlobals()
  })

  it("keeps every button's name and count when the labels are hidden", () => {
    renderToolbar()
    const toolbar = screen.getByRole("toolbar", { name: "Map features" })
    // Strip board has no aria-label: its text is only visually hidden, never removed.
    const stripsLabel = within(toolbar).getByText("Strip board")
    expect(stripsLabel).toHaveClass("sr-only")
    expect(stripsLabel).not.toHaveClass("hidden")
    for (const name of [/^Holds/, /^Separation/, "Layers"]) expect(within(toolbar).getByRole("button", { name })).toHaveAttribute("aria-label")
  })

  it("starts with the display group, without a hairline, when there is no recording", () => {
    render(
      <TooltipProvider>
        <MapControls map={{ current: null }} settings={DEFAULT_SETTINGS} onSettings={() => {}} canFollow={false} following={false} onToggleFollow={() => {}} onFit={() => {}} onOpenSettings={() => {}} />
      </TooltipProvider>,
    )
    const toolbar = screen.getByRole("toolbar", { name: "Map features" })
    expect(screen.queryByRole("radiogroup", { name: "View" })).toBeNull()
    expect(toolbar.children).toHaveLength(1)
    expect(toolbar.firstElementChild).toHaveAttribute("data-toolbar-group", "display")
  })

  it("works the view switch from the keyboard like a radio group", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<TooltipProvider><ViewSwitch view="map" onChange={onChange} /></TooltipProvider>)
    await user.tab()
    expect(screen.getByRole("radio", { name: "Map" })).toHaveFocus()
    expect(screen.getByRole("radio", { name: "Map" })).toHaveAttribute("aria-keyshortcuts", "V")
    // Space on the view on screen keeps it.
    await user.keyboard(" ")
    expect(onChange).not.toHaveBeenCalled()
    await user.keyboard("{ArrowRight}")
    expect(screen.getByRole("radio", { name: "Final approach" })).toHaveFocus()
    await user.keyboard(" ")
    expect(onChange).toHaveBeenCalledWith("final")
  })

  it("gives the separation button its own icon instead of the distance ruler's", () => {
    renderToolbar()
    const sepIcon = screen.getByRole("button", { name: "Separation" }).querySelector("svg")
    // Lucide names each icon in its class list.
    expect(sepIcon?.getAttribute("class")).toMatch(/unfold-horizontal/)
    expect(sepIcon?.getAttribute("class")).not.toMatch(/lucide-ruler/)
  })
})
