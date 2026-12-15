import * as React from "react"
import { render, screen, within, fireEvent, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { HoldWindow } from "@/components/HoldWindow"
import { HoldWindowsLayer } from "@/components/HoldWindowsLayer"
import { HoldsPanel } from "@/components/HoldsPanel"
import { useHoldWindows } from "@/hooks/use-hold-windows"
import type { HoldsModel } from "@/hooks/use-holds"
import { hAircraft, hDef, hSnapshot, resetHoldsApi } from "@/test/holds-mock"

vi.mock("@/lib/holds-api", async () => (await import("@/test/holds-mock")).holdsApiMock)

beforeEach(() => {
  resetHoldsApi()
  localStorage.clear()
})

function renderWindow(snapshot = hSnapshot("OLPIB", []), over: Partial<React.ComponentProps<typeof HoldWindow>> = {}) {
  const props = {
    fix: "OLPIB",
    snapshot,
    selectedId: null,
    onSelect: vi.fn(),
    onClose: vi.fn(),
    onRaise: vi.fn(),
    zIndex: 1,
    initialPos: { x: 10, y: 10 },
    ...over,
  }
  render(<HoldWindow {...props} />)
  return props
}

describe("HoldWindow", () => {
  it("returns focus to the opener when it closes with focus inside (WCAG 2.4.3)", async () => {
    function Harness() {
      const [open, setOpen] = React.useState(false)
      return (
        <>
          <button onClick={() => setOpen(true)}>Open OLPIB</button>
          {open && (
            <HoldWindow fix="OLPIB" snapshot={hSnapshot("OLPIB", [])} selectedId={null} onSelect={vi.fn()} onClose={() => setOpen(false)} onRaise={vi.fn()} zIndex={1} initialPos={{ x: 10, y: 10 }} />
          )}
        </>
      )
    }
    const user = userEvent.setup()
    render(<Harness />)
    await user.click(screen.getByRole("button", { name: "Open OLPIB" }))
    expect(screen.getByRole("dialog", { name: "OLPIB holding" })).toHaveFocus()
    await user.keyboard("{Escape}")
    expect(screen.queryByRole("dialog")).toBeNull()
    await waitFor(() => expect(screen.getByRole("button", { name: "Open OLPIB" })).toHaveFocus())
  })

  it("falls back to the Holds toolbar button when the opener is gone", async () => {
    function Harness() {
      const [open, setOpen] = React.useState(true)
      const [opener, setOpener] = React.useState(true)
      return (
        <>
          <button aria-label="Holds, 2 aircraft active">H</button>
          {opener && <button onClick={() => setOpener(false)}>Popover item</button>}
          {open && (
            <HoldWindow fix="OLPIB" snapshot={hSnapshot("OLPIB", [])} selectedId={null} onSelect={vi.fn()} onClose={() => setOpen(false)} onRaise={vi.fn()} zIndex={1} initialPos={{ x: 10, y: 10 }} />
          )}
        </>
      )
    }
    const user = userEvent.setup()
    render(<Harness />)
    screen.getByRole("button", { name: "Popover item" }).focus()
    await user.click(screen.getByRole("button", { name: "Popover item" }))
    screen.getByRole("dialog", { name: "OLPIB holding" }).focus()
    await user.click(screen.getByRole("button", { name: "Close OLPIB holding" }))
    await waitFor(() => expect(screen.getByRole("button", { name: "Holds, 2 aircraft active" })).toHaveFocus())
  })

  it("is a non-modal labelled dialog with the three columns", () => {
    renderWindow()
    const dlg = screen.getByRole("dialog", { name: "OLPIB holding" })
    expect(dlg).toHaveAttribute("aria-modal", "false")
    for (const c of ["Approaching Hold", "Hold", "Leave Hold"]) expect(within(dlg).getByRole("group", { name: c })).toBeInTheDocument()
    expect(within(dlg).getAllByText("Leave Hold").length).toBeGreaterThan(0)
  })

  it("fits the level scale to the definition band and aircraft, with a one-level margin, every 10 FL", () => {
    const snap = hSnapshot("OLPIB", [hAircraft("SAS1", { altitude: 9000 })], [hDef("OLPIB", 3500, 14000)])
    renderWindow(snap)
    // band 035..140 -> floor/ceil to 030..140, plus a margin level each side -> 020..150
    expect(screen.getByTestId("level-020")).toBeInTheDocument()
    expect(screen.getByTestId("level-150")).toBeInTheDocument()
    expect(screen.queryByTestId("level-010")).toBeNull()
    expect(screen.queryByTestId("level-160")).toBeNull()
    expect(screen.getByTestId("level-090")).toBeInTheDocument()
    expect(screen.queryByTestId("level-095")).toBeNull()
    expect(screen.getByTestId("hold-band-shade")).toBeInTheDocument()
    expect(screen.getByText("3500–14000")).toBeInTheDocument()
  })

  it("shows the pattern in place of a level band when the definition has none", () => {
    const snap = hSnapshot("OLPIB", [hAircraft("SAS1", { altitude: 9000 })], [{ id: "OLPIB", fix: "OLPIB", turn: "L", inboundCourse: 93, legMin: 1.5 }])
    renderWindow(snap)
    expect(screen.queryByTestId("hold-band-shade")).toBeNull()
    expect(screen.getByText("093° L 1.5 min")).toBeInTheDocument()
    expect(screen.queryByText(/Hold levels/)).toBeNull()
    // The scale follows the aircraft alone.
    expect(screen.getByTestId("level-090")).toBeInTheDocument()
  })

  it("widens the scale for aircraft outside the definition band", () => {
    const snap = hSnapshot("OLPIB", [hAircraft("SAS1", { altitude: 18000 })], [hDef("OLPIB", 3500, 14000)])
    renderWindow(snap)
    expect(screen.getByTestId("level-190")).toBeInTheDocument()
  })

  it("draws a blocked band from current to cleared level, with entry text at the current level", () => {
    const a = hAircraft("EZY12", { altitude: 11000, clearedLevel: 8000, vertical: "descend", eat: "1927" })
    renderWindow(hSnapshot("OLPIB", [a]))
    const band = screen.getByTestId("hold-band-EZY12")
    expect(band).not.toHaveAttribute("data-conflict")
    // band spans levels 110..080 = 4 rows of 18px, minus a 2px inset
    expect(band.style.height).toBe(`${4 * 18 - 2}px`)
    expect(screen.getByTestId("hold-slot-EZY12")).toHaveAttribute("data-level", "110")
    const entry = screen.getByTestId("hold-entry-EZY12")
    expect(entry).toHaveTextContent("EZY12")
    expect(entry).toHaveTextContent("080")
    expect(entry).toHaveTextContent("↓")
    expect(entry).toHaveTextContent("1927")
  })

  it("shows a climbing aircraft with an up arrow and a level aircraft as a single line (no band)", () => {
    renderWindow(
      hSnapshot("OLPIB", [
        hAircraft("UP1", { altitude: 7000, clearedLevel: 9000, vertical: "climb", column: "leaving" }),
        hAircraft("HUN22", { altitude: 9000 }),
      ]),
    )
    expect(screen.getByTestId("hold-entry-UP1")).toHaveTextContent("↑")
    expect(screen.queryByTestId("hold-band-HUN22")).toBeNull()
    expect(screen.getByTestId("hold-entry-HUN22")).toHaveTextContent("090")
    expect(within(screen.getByTestId("hold-col-leaving")).getByTestId("hold-entry-UP1")).toBeInTheDocument()
    expect(within(screen.getByTestId("hold-col-holding")).getByTestId("hold-entry-HUN22")).toBeInTheDocument()
  })

  it("flags conflicting aircraft with the warning style and an accessible description", () => {
    const a = hAircraft("AAA1", { altitude: 10000, clearedLevel: 8000, vertical: "descend", conflict: true })
    const b = hAircraft("BBB2", { altitude: 9000, clearedLevel: 7000, vertical: "descend", conflict: true })
    const c = hAircraft("CCC3", { altitude: 12000 })
    renderWindow(hSnapshot("OLPIB", [a, b, c]))
    expect(screen.getByTestId("hold-band-AAA1")).toHaveAttribute("data-conflict", "true")
    expect(screen.getByTestId("hold-band-AAA1").className).toMatch(/warning/)
    expect(screen.getByTestId("hold-entry-BBB2")).toHaveAttribute("data-conflict", "true")
    expect(screen.getByRole("button", { name: /AAA1.*conflict/ })).toBeInTheDocument()
    expect(screen.getByTestId("hold-entry-CCC3")).not.toHaveAttribute("data-conflict")
    expect(screen.getByText(/2 with overlapping blocked levels/)).toBeInTheDocument()
  })

  it("stacks aircraft sharing a level in separate sub-rows so entries never overlap", () => {
    const list = [
      hAircraft("AAA1", { altitude: 9000 }),
      hAircraft("BBB2", { altitude: 9100 }),
      hAircraft("CCC3", { altitude: 8900 }),
      hAircraft("DDD4", { altitude: 12000 }),
    ]
    renderWindow(hSnapshot("OLPIB", list))
    const tops = ["AAA1", "BBB2", "CCC3"].map((cs) => {
      const slot = screen.getByTestId(`hold-slot-${cs}`)
      expect(slot).toHaveAttribute("data-level", "090")
      return parseInt(slot.style.top, 10)
    })
    expect(new Set(tops).size).toBe(3)
    expect(Math.max(...tops) - Math.min(...tops)).toBe(2 * 18)
    // the level row grew to hold the stack: 3 entries tall
    expect(screen.getByTestId("level-090").style.height).toBe("54px")
    expect(screen.getByTestId("level-120").style.height).toBe("18px")
  })

  it("shows approach-cleared aircraft as APP instead of a level", () => {
    const a = hAircraft("APP1", { altitude: 6000, approachCleared: true, clearedLevel: undefined, vertical: "descend" })
    renderWindow(hSnapshot("OLPIB", [a]))
    const entry = screen.getByTestId("hold-entry-APP1")
    expect(entry).toHaveTextContent("APP")
    expect(entry).toHaveAccessibleName(/approach cleared/)
  })

  it("clicking an entry selects that aircraft; the selected entry is highlighted", async () => {
    const user = userEvent.setup()
    const props = renderWindow(hSnapshot("OLPIB", [hAircraft("AAA1"), hAircraft("BBB2", { altitude: 12000 })]), { selectedId: "t-BBB2" })
    await user.click(screen.getByTestId("hold-entry-AAA1"))
    expect(props.onSelect).toHaveBeenCalledWith("t-AAA1")
    expect(screen.getByTestId("hold-entry-BBB2")).toHaveAttribute("aria-pressed", "true")
    expect(screen.getByTestId("hold-entry-AAA1")).toHaveAttribute("aria-pressed", "false")
  })

  it("says so when nothing is in the hold", () => {
    renderWindow(hSnapshot("OLPIB", []))
    expect(screen.getByText("No aircraft in this hold at this time.")).toBeInTheDocument()
  })

  it("Escape closes the focused window", async () => {
    const user = userEvent.setup()
    const props = renderWindow(hSnapshot("OLPIB", [hAircraft("AAA1")]))
    await user.click(screen.getByTestId("hold-entry-AAA1"))
    await user.keyboard("{Escape}")
    expect(props.onClose).toHaveBeenCalledTimes(1)
  })

  it("the close button closes it", async () => {
    const user = userEvent.setup()
    const props = renderWindow()
    await user.click(screen.getByRole("button", { name: "Close OLPIB holding" }))
    expect(props.onClose).toHaveBeenCalled()
  })

  it("dragging the title bar moves the window, keeps it in the viewport and remembers the position", () => {
    renderWindow()
    const dlg = screen.getByRole("dialog")
    const bar = screen.getByRole("heading", { name: "OLPIB holding" }).parentElement!
    fireEvent.pointerDown(bar, { clientX: 20, clientY: 20, pointerId: 1 })
    fireEvent.pointerMove(bar, { clientX: 120, clientY: 90, pointerId: 1 })
    expect(dlg.style.left).toBe("110px")
    expect(dlg.style.top).toBe("80px")
    fireEvent.pointerMove(bar, { clientX: -500, clientY: -500, pointerId: 1 })
    expect(dlg.style.left).toBe("0px")
    expect(dlg.style.top).toBe("0px")
    fireEvent.pointerMove(bar, { clientX: 130, clientY: 60, pointerId: 1 })
    fireEvent.pointerUp(bar, { pointerId: 1 })
    expect(JSON.parse(localStorage.getItem("session-viewer:hold-windows:v1")!)).toEqual({ OLPIB: { x: 120, y: 50 } })
  })
})

function LayerHarness() {
  const windows = useHoldWindows()
  return (
    <>
      <button onClick={() => windows.open("OLPIB")}>open A</button>
      <button onClick={() => windows.open("LAM")}>open B</button>
      <HoldWindowsLayer
        windows={windows}
        snapshots={[hSnapshot("OLPIB", [hAircraft("AAA1")]), hSnapshot("LAM", [hAircraft("BBB2")])]}
        definitions={[]}
        selectedId={null}
        onSelect={vi.fn()}
      />
    </>
  )
}

describe("HoldWindowsLayer", () => {
  it("opens several windows, raises the focused one, and Escape closes only the focused window", async () => {
    const user = userEvent.setup()
    render(<LayerHarness />)
    await user.click(screen.getByText("open A"))
    await user.click(screen.getByText("open B"))
    const a = screen.getByRole("dialog", { name: "OLPIB holding" })
    const b = screen.getByRole("dialog", { name: "LAM holding" })
    expect(Number(b.style.zIndex)).toBeGreaterThan(Number(a.style.zIndex))
    await user.click(within(a).getByTestId("hold-entry-AAA1"))
    expect(Number(a.style.zIndex)).toBeGreaterThan(Number(b.style.zIndex))
    await user.keyboard("{Escape}")
    expect(screen.queryByRole("dialog", { name: "OLPIB holding" })).toBeNull()
    expect(screen.getByRole("dialog", { name: "LAM holding" })).toBeInTheDocument()
  })

  it("restores a remembered position and survives unavailable storage", async () => {
    localStorage.setItem("session-viewer:hold-windows:v1", JSON.stringify({ OLPIB: { x: 55, y: 66 } }))
    const user = userEvent.setup()
    const { unmount } = render(<LayerHarness />)
    await user.click(screen.getByText("open A"))
    const dlg = screen.getByRole("dialog", { name: "OLPIB holding" })
    expect(dlg.style.left).toBe("55px")
    expect(dlg.style.top).toBe("66px")
    unmount()
    const spy = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied")
    })
    render(<LayerHarness />)
    await user.click(screen.getByText("open A"))
    expect(screen.getByRole("dialog", { name: "OLPIB holding" })).toBeInTheDocument()
    spy.mockRestore()
  })
})

const model = (over: Partial<HoldsModel>): HoldsModel => ({ status: "ready", summaries: [], snapshots: [], definitions: [], ...over })

describe("HoldsPanel", () => {
  it("tells the user to re-import an old recording", () => {
    render(<HoldsPanel holds={model({ status: "unavailable" })} openFixes={[]} onOpen={vi.fn()} />)
    expect(screen.getByText("Re-import this recording to see holds")).toBeInTheDocument()
  })

  it("says when the recording has no holds", () => {
    render(<HoldsPanel holds={model({ status: "none" })} openFixes={[]} onOpen={vi.fn()} />)
    expect(screen.getByText("No holds in this recording")).toBeInTheDocument()
  })

  it("lists fixes with assigned and active counts; clicking opens the window", async () => {
    const user = userEvent.setup()
    const onOpen = vi.fn()
    render(
      <HoldsPanel
        holds={model({
          summaries: [
            { fix: "OLPIB", aircraftCount: 7, firstAssigned: 0, lastActivity: 10 },
            { fix: "LAM", aircraftCount: 2, firstAssigned: 0, lastActivity: 10 },
          ],
          snapshots: [hSnapshot("OLPIB", [hAircraft("A1"), hAircraft("A2", { column: "approaching" })])],
        })}
        openFixes={[]}
        onOpen={onOpen}
      />,
    )
    const row = screen.getByRole("button", { name: /Open OLPIB holding window: 7 assigned, 2 active now/ })
    expect(row).toHaveTextContent("7 assigned")
    expect(row).toHaveTextContent("2 now · 1 held")
    expect(screen.getByRole("button", { name: /LAM.*2 assigned, 0 active/ })).toHaveTextContent("none now")
    await user.click(row)
    expect(onOpen).toHaveBeenCalledWith("OLPIB")
    expect(screen.getByText(/Attach a sector with hold definitions/)).toBeInTheDocument()
  })
})
