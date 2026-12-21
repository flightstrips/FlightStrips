import { useState } from "react"
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest"
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import type { AircraftTrack, Session } from "@/lib/core-types"
import type { CoverageState } from "@/hooks/use-online-sectors"
import type { OccupancyState } from "@/hooks/use-statistics"
import { PlaybackEngine } from "@/lib/playback-engine"
import type { Coverage } from "@/lib/vatglasses"
import type { AirportMovement } from "@/stats/movements"
import { computeOccupancy } from "@/stats/occupancy"
import { DEFAULT_STATS_PREFS, StatisticsView, type StatsPrefs } from "./StatisticsView"
import { OccupancyWindow } from "./OccupancyWindow"
import { niceScale } from "./TimeChart"

const WIDTH = 800
const PLOT_LEFT = 36
const PLOT_WIDTH = WIDTH - PLOT_LEFT - 12
let widthSpy: ReturnType<typeof vi.spyOn>
beforeAll(() => {
  widthSpy = vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(WIDTH)
})
afterAll(() => widthSpy.mockRestore())

const ring: [number, number][] = [[10, 55], [13, 55], [13, 56], [10, 56], [10, 55]]
const coverage: Coverage = {
  volumes: [{ name: "Box", owners: ["ek/main"], min: 0, max: 245, runways: [], ring, area: 3 }],
  staffing: [{ callsign: "EKDK_CTR", frequencyKHz: 123450, from: 0, to: 900, positions: ["ek/main"] }],
  defaults: new Map(),
  incomplete: false,
}

function track(id: string, lon: number, from = 0, to = 1200): AircraftTrack {
  const points = []
  for (let time = from; time <= to; time += 10) points.push({ time, lat: 55.5, lon, altitude: 20000, speed: 300, heading: 90, source: "standard" as const })
  return { id, callsign: id, points }
}

const session = {
  id: "s1", name: "Test", importedAt: 0, startTime: 0, endTime: 1200, aircraftCount: 3, reportCount: 0,
  diagnostics: { totalMessages: 0, positionReports: 0, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
  tracks: [track("SAS1", 11), track("DLH2", 12, 0, 500), track("KLM3", 15)],
  trackingEvents: [
    { time: 0, callsign: "SAS1", type: "assume" as const, by: "EKDK_CTR" },
    { time: 0, callsign: "KLM3", type: "assume" as const, by: "EKDK_CTR" },
    { time: 0, callsign: "DLH2", type: "assume" as const, by: "EKCH_W_APP" },
  ],
  recorderCallsigns: ["EKDK_CTR"],
  controllerPresence: [{ callsign: "EKDK_CTR", frequencyKHz: 123450, from: 0, to: 900 }],
} satisfies Session

const result = computeOccupancy({ session, coverage })
const occupancy: OccupancyState = { result, waitingForSectors: false }
const coverageState: CoverageState = { presence: session.controllerPresence, coverage, settled: true, retry: () => {} }
const movements: AirportMovement[] = [
  { trackId: "A", callsign: "A", airport: "EKCH", runway: "22L", kind: "arrival", time: 300, positions: ["EKCH_W_APP"] },
  { trackId: "B", callsign: "B", airport: "EKCH", runway: "22L", kind: "arrival", time: 600, positions: ["EKCH_E_APP"] },
  { trackId: "C", callsign: "C", airport: "EKCH", runway: "22R", kind: "arrival", time: 700, positions: ["EKCH_W_APP"] },
  { trackId: "D", callsign: "D", airport: "EKCH", runway: "22R", kind: "departure", time: 800, positions: [] },
]

function makeEngine() {
  const engine = new PlaybackEngine()
  engine.setRange(0, 1200, 240)
  return engine
}

function View({ engine, movementList = movements, onOpenLibrary = () => {} }: { engine: PlaybackEngine; movementList?: AirportMovement[] | null; onOpenLibrary?: () => void }) {
  const [prefs, setPrefs] = useState<StatsPrefs>(DEFAULT_STATS_PREFS)
  return (
    <StatisticsView
      engine={engine}
      session={session}
      occupancy={occupancy}
      coverage={coverageState}
      movements={movementList ?? undefined}
      sectorLoading={false}
      prefs={prefs}
      onPrefs={(patch) => setPrefs((p) => ({ ...p, ...patch }))}
      onOpenLibrary={onOpenLibrary}
    />
  )
}

/** clientX of a session time on a full-width chart (the svg sits at x = 0 in jsdom). */
const xOf = (time: number) => PLOT_LEFT + (time / 1200) * PLOT_WIDTH

describe("statistics view", () => {
  it("shows occupancy for the recording's own position with a tooltip under the cursor", () => {
    render(<View engine={makeEngine()} />)
    expect(screen.getByRole("heading", { name: /Occupancy · EKDK_CTR/ })).toBeInTheDocument()
    const plot = screen.getByTestId("occupancy-plot")
    fireEvent.pointerMove(plot, { clientX: xOf(130) })
    const tooltip = screen.getByRole("tooltip")
    expect(tooltip).toHaveTextContent("00:02–00:04")
    expect(tooltip).toHaveTextContent("3 aircraft")
    expect(tooltip).toHaveTextContent("DLH2 KLM3 SAS1")
    fireEvent.pointerLeave(plot)
    expect(screen.queryByRole("tooltip")).toBeNull()
  })

  it("moves playback on click and selects a range on drag", () => {
    const engine = makeEngine()
    render(<View engine={engine} />)
    const plot = screen.getByTestId("occupancy-plot")
    fireEvent.pointerDown(plot, { clientX: xOf(600), button: 0 })
    fireEvent.pointerUp(plot, { clientX: xOf(600), button: 0 })
    expect(engine.time).toBeCloseTo(600, 0)

    fireEvent.pointerDown(plot, { clientX: xOf(300), button: 0 })
    fireEvent.pointerMove(plot, { clientX: xOf(500) })
    fireEvent.pointerMove(plot, { clientX: xOf(900) })
    fireEvent.pointerUp(plot, { clientX: xOf(900), button: 0 })
    expect(engine.time).toBeCloseTo(600, 0)
    expect(screen.getAllByText("00:05–00:15").length).toBeGreaterThan(0)
    // The rate chart draws the range average as a labelled line.
    const label = within(screen.getByRole("group", { name: /^Operational rate per hour/ })).getByText("12.0")
    // The axis grows to fit the average: the line sits at its value, not clamped to the top of the plot (y = 14).
    const averageLine = label.previousElementSibling!
    expect(Number(averageLine.getAttribute("y1"))).toBeGreaterThan(14)
    fireEvent.click(screen.getByRole("button", { name: "Clear range" }))
    expect(screen.queryByRole("button", { name: "Clear range" })).toBeNull()
  })

  it("inspects with the keyboard and announces the values", () => {
    const engine = makeEngine()
    render(<View engine={engine} />)
    const chart = screen.getByRole("group", { name: /Occupancy of EKDK_CTR/ })
    chart.focus()
    fireEvent.keyDown(chart, { key: "ArrowRight" })
    expect(within(chart).getByRole("tooltip")).toHaveTextContent("00:06–00:08")
    expect(chart.querySelector("[aria-live]")).toHaveTextContent("00:06 to 00:08: 3 aircraft, 1 assumed in sector, 1 in sector not assumed, 1 assumed outside sector")
    fireEvent.keyDown(chart, { key: "Enter" })
    expect(engine.time).toBe(360)
    fireEvent.keyDown(chart, { key: "Escape" })
    expect(within(chart).queryByRole("tooltip")).toBeNull()
  })

  it("sums up the selected range and still shows the occupancy at the end of the recording", () => {
    const engine = makeEngine()
    render(<View engine={engine} />)
    const plot = screen.getByTestId("occupancy-plot")
    fireEvent.pointerDown(plot, { clientX: xOf(300), button: 0 })
    fireEvent.pointerMove(plot, { clientX: xOf(900) })
    fireEvent.pointerUp(plot, { clientX: xOf(900), button: 0 })
    const summary = screen.getByRole("heading", { name: "Summary" }).closest("section")!
    expect(summary).toHaveTextContent("Selected range · 00:05–00:15")
    expect(summary).toHaveTextContent(/Peak occupancy\s*3\s*at 00:04/)
    expect(summary).toHaveTextContent(/Aircraft assumed\s*2/)
    expect(summary).toHaveTextContent(/Duration\s*10:00/)
    act(() => engine.seek(1200))
    expect(summary).not.toHaveTextContent(/Occupancy\s*–/)
  })

  it("shows the loading, error and empty states", () => {
    const props = { engine: makeEngine(), session, coverage: coverageState, movements: movements, sectorLoading: false, prefs: DEFAULT_STATS_PREFS, onPrefs: () => {}, onOpenLibrary: () => {} }
    const { rerender } = render(<StatisticsView {...props} occupancy={{ waitingForSectors: true }} />)
    expect(screen.getByRole("status")).toHaveTextContent("Loading VATGlasses sectors…")
    rerender(<StatisticsView {...props} occupancy={{ waitingForSectors: false, progress: 0.42 }} />)
    expect(screen.getByRole("status")).toHaveTextContent("Calculating occupancy… 42%")
    rerender(<StatisticsView {...props} occupancy={{ waitingForSectors: false, error: "Out of memory" }} />)
    expect(screen.getByText("Occupancy could not be calculated")).toBeInTheDocument()
    expect(screen.getByText("Out of memory")).toBeInTheDocument()
    const empty = computeOccupancy({ session: { ...session, trackingEvents: [], recorderCallsigns: [], controllerPresence: [] } })
    rerender(<StatisticsView {...props} occupancy={{ waitingForSectors: false, result: empty }} />)
    expect(screen.getByText("No controller positions in this recording")).toBeInTheDocument()
  })

  it("warns about missing ownership and sectors and offers a retry", async () => {
    const user = userEvent.setup()
    const retry = vi.fn()
    const noOwnership = computeOccupancy({ session: { ...session, trackingEvents: [] }, coverage })
    const failed: CoverageState = { presence: session.controllerPresence, coverage: undefined, settled: true, retry }
    const props = { engine: makeEngine(), session, movements, sectorLoading: false, prefs: DEFAULT_STATS_PREFS, onPrefs: () => {}, onOpenLibrary: () => {} }
    const { rerender } = render(<StatisticsView {...props} coverage={coverageState} occupancy={{ waitingForSectors: false, result: noOwnership }} />)
    expect(screen.getByText(/no ownership data/)).toBeInTheDocument()

    const withoutSectors = computeOccupancy({ session })
    rerender(<StatisticsView {...props} coverage={failed} occupancy={{ waitingForSectors: false, result: withoutSectors }} />)
    await user.click(screen.getByRole("button", { name: "Retry" }))
    expect(retry).toHaveBeenCalledTimes(1)
    expect(screen.getByText(/VATGlasses sectors could not be loaded/)).toBeInTheDocument()

    rerender(<StatisticsView {...props} coverage={{ ...coverageState, coverage: { ...coverage, incomplete: true }, retry }} occupancy={occupancy} />)
    expect(screen.getByText(/Some VATGlasses regions failed to load/)).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Retry" }))
    expect(retry).toHaveBeenCalledTimes(2)
  })

  it("splits movements and hides series from the legend", async () => {
    const user = userEvent.setup()
    render(<View engine={makeEngine()} />)
    const legend = screen.getByRole("group", { name: "Rate series" })
    expect(within(legend).getAllByRole("button").map((b) => b.textContent)).toEqual(["EKCH_W_APP2arrivals", "EKCH_E_APP1arrivals", "Total3arrivals"])
    const west = within(legend).getByRole("button", { name: /EKCH_W_APP/ })
    await user.click(west)
    expect(west).toHaveAttribute("aria-pressed", "false")

    const rate = screen.getByTestId("rate-plot")
    fireEvent.pointerMove(rate, { clientX: xOf(600) })
    const tooltip = within(screen.getByRole("group", { name: /Operational rate/ })).getByRole("tooltip")
    expect(tooltip).not.toHaveTextContent("EKCH_W_APP")
    expect(tooltip).toHaveTextContent(/Total.*\/h/)

    await user.click(screen.getByRole("radio", { name: "Runway" }))
    expect(within(screen.getByRole("group", { name: "Rate series" })).getAllByRole("button").map((b) => b.textContent)).toEqual(["22L2arrivals", "22R1arrivals", "Total3arrivals"])
    await user.click(screen.getByRole("radio", { name: "Both" }))
    expect(screen.getByRole("heading", { name: "Operational rate per hour · movements" })).toBeInTheDocument()
    expect(within(screen.getByRole("group", { name: "Rate series" })).getByRole("button", { name: /Total/ })).toHaveTextContent("Total4")
  })

  it("always splits the accumulated chart into arrivals and departures", async () => {
    const user = userEvent.setup()
    render(<View engine={makeEngine()} />)
    expect(screen.getByRole("heading", { name: "Accumulated movements" })).toBeInTheDocument()
    const legend = screen.getByRole("group", { name: "Accumulated series" })
    expect(within(legend).getAllByRole("button").map((b) => b.textContent)).toEqual(["Arrivals3movements", "Departures1movements", "Total4movements"])
    fireEvent.pointerMove(screen.getByTestId("accumulated-plot"), { clientX: xOf(900) })
    const tooltip = within(screen.getByRole("group", { name: /^Accumulated movements/ })).getByRole("tooltip")
    expect(tooltip).toHaveTextContent(/Arrivals\s*3/)
    expect(tooltip).toHaveTextContent(/Departures\s*1/)
    expect(tooltip).not.toHaveTextContent("EKCH_W_APP")

    // The rate filters leave it alone, and its hidden series survive a new split.
    await user.click(within(legend).getByRole("button", { name: /Departures/ }))
    await user.click(screen.getByRole("radio", { name: "Runway" }))
    await user.click(screen.getByRole("radio", { name: "Departures" }))
    const after = screen.getByRole("group", { name: "Accumulated series" })
    expect(within(after).getAllByRole("button").map((b) => b.textContent)).toEqual(["Arrivals3movements", "Departures1movements", "Total4movements"])
    expect(within(after).getByRole("button", { name: /Departures/ })).toHaveAttribute("aria-pressed", "false")
    expect(screen.getByRole("heading", { name: "Operational rate per hour · departures" })).toBeInTheDocument()
  })

  it("shows only the airport's approach sectors in the rate split", () => {
    const linked: AirportMovement[] = [
      { trackId: "A", callsign: "A", airport: "EKCH", runway: "22L", kind: "arrival", time: 500, positions: ["EKDK_B_CTR", "EKCH_W_APP", "EKCH_P_APP", "EKCH_TWR"] },
      { trackId: "B", callsign: "B", airport: "EKCH", runway: "22L", kind: "arrival", time: 700, positions: [] },
    ]
    render(<View engine={makeEngine()} movementList={linked} />)

    fireEvent.pointerMove(screen.getByTestId("rate-plot"), { clientX: xOf(600) })
    const rate = within(screen.getByRole("group", { name: /Operational rate/ })).getByRole("tooltip")
    expect(rate).toHaveTextContent("EKCH_W_APP")
    expect(rate).toHaveTextContent("EKCH_P_APP")
    expect(rate).toHaveTextContent("Total")
    for (const hidden of ["EKDK_B_CTR", "EKCH_TWR", "Unattributed"]) expect(rate).not.toHaveTextContent(hidden)
  })

  it("colours the approach sectors apart even when busier centre sectors are left out", () => {
    const centres = ["A", "B", "C", "D", "E", "F"].map((s) => `EKDK_${s}_CTR`)
    const list: AirportMovement[] = [
      ...centres.flatMap((c, i) => Array.from({ length: 3 }, (_, n) => ({ trackId: `${c}${n}`, callsign: `${c}${n}`, airport: "EKCH", runway: "22L", kind: "arrival" as const, time: 100 + i * 10 + n, positions: [c] }))),
      { trackId: "W", callsign: "W", airport: "EKCH", runway: "22L", kind: "arrival", time: 500, positions: ["EKCH_W_APP"] },
      { trackId: "O", callsign: "O", airport: "EKCH", runway: "22L", kind: "arrival", time: 600, positions: ["EKCH_O_APP"] },
    ]
    render(<View engine={makeEngine()} movementList={list} />)
    const legend = screen.getByRole("group", { name: "Rate series" })
    const colour = (name: RegExp) => (within(legend).getByRole("button", { name }).firstElementChild as HTMLElement).style.borderColor
    expect(within(legend).getAllByRole("button").map((b) => b.textContent?.replace(/\d+arrivals$/, ""))).toEqual(["EKCH_O_APP", "EKCH_W_APP", "Total"])
    expect(colour(/EKCH_O_APP/)).not.toBe(colour(/EKCH_W_APP/))
  })

  it("pages the positions table, 5 rows by default and 10 or 25 on request", async () => {
    const user = userEvent.setup()
    const many = { ...session, controllerPresence: Array.from({ length: 30 }, (_, i) => ({ callsign: `EKDK_${String(i).padStart(2, "0")}_CTR`, frequencyKHz: 123450, from: 0, to: 900 })) }
    const manyResult = computeOccupancy({ session: many, coverage })
    render(
      <StatisticsView engine={makeEngine()} session={many} occupancy={{ result: manyResult, waitingForSectors: false }} coverage={coverageState}
        movements={movements} sectorLoading={false} prefs={DEFAULT_STATS_PREFS} onPrefs={() => {}} onOpenLibrary={() => {}} />,
    )
    const total = manyResult.positions.size
    expect(total).toBeGreaterThan(25)
    const table = screen.getByRole("table")
    const rows = () => within(table).getAllByRole("row").length - 1
    expect(rows()).toBe(5)
    const pages = screen.getByRole("navigation", { name: "Positions pages" })
    expect(pages).toHaveTextContent(`1–5 of ${total}`)
    expect(within(pages).getByRole("button", { name: "Previous page" })).toBeDisabled()
    await user.click(within(pages).getByRole("button", { name: "Next page" }))
    expect(pages).toHaveTextContent(`6–10 of ${total}`)

    // A new page size starts again at the first page.
    await user.click(within(pages).getByRole("radio", { name: "25" }))
    expect(rows()).toBe(25)
    expect(pages).toHaveTextContent(`1–25 of ${total}`)
    await user.click(within(pages).getByRole("button", { name: "Next page" }))
    expect(rows()).toBe(total - 25)
    expect(pages).toHaveTextContent(`26–${total} of ${total}`)
    expect(within(pages).getByRole("button", { name: "Next page" })).toBeDisabled()
    await user.click(within(pages).getByRole("radio", { name: "10" }))
    expect(rows()).toBe(10)
  })

  it("groups the position picker by FIR and switches the chart", async () => {
    const user = userEvent.setup()
    render(<View engine={makeEngine()} />)
    const picker = screen.getByRole("combobox", { name: "Position" })
    expect(picker).toHaveTextContent("EKDK_CTR")
    expect(picker).toHaveTextContent("you")
    await user.click(picker)
    expect(screen.getByRole("group", { name: "EKDK" })).toBeInTheDocument()
    await user.click(screen.getByRole("option", { name: "EKCH_W_APP" }))
    expect(screen.getByRole("heading", { name: /Occupancy · EKCH_W_APP/ })).toBeInTheDocument()
  })

  it("takes focus on mount only for a focus token, on the picker or on the view while the picker waits", () => {
    const props = { engine: makeEngine(), session, coverage: coverageState, movements, sectorLoading: false, prefs: DEFAULT_STATS_PREFS, onPrefs: () => {}, onOpenLibrary: () => {} }
    const { unmount } = render(<StatisticsView {...props} occupancy={occupancy} focusToken={1} />)
    expect(screen.getByRole("combobox", { name: "Position" })).toHaveFocus()
    unmount()
    const calculating = render(<StatisticsView {...props} occupancy={{ waitingForSectors: false, progress: 0.5 }} focusToken={1} />)
    expect(screen.getByTestId("statistics-view")).toHaveFocus()
    calculating.unmount()
    render(<StatisticsView {...props} occupancy={occupancy} />)
    expect(document.body).toHaveFocus()
  })

  it("lists positions with their totals and switches the chart from a row", async () => {
    const user = userEvent.setup()
    render(<View engine={makeEngine()} />)
    const table = screen.getByRole("table")
    const own = within(table).getByRole("row", { name: /EKDK_CTR/ })
    expect(own).toHaveTextContent("you")
    expect(own).toHaveTextContent("00:00–00:15 (15 min)")
    expect(within(own).getAllByRole("cell").map((c) => c.textContent)).toEqual(["00:00–00:15 (15 min)", "2", "3", "0", "16:00"])
    // Movements column: EKCH arrivals each position worked.
    expect(within(within(table).getByRole("row", { name: /EKCH_W_APP/ })).getAllByRole("cell")[3]).toHaveTextContent("2")
    const west = within(table).getByRole("button", { name: "EKCH_W_APP" })
    await user.click(west)
    expect(west).toHaveAttribute("aria-pressed", "true")
    expect(screen.getByRole("heading", { name: /Occupancy · EKCH_W_APP/ })).toBeInTheDocument()
  })

  it("asks for a sector file when there are no runway movements to count", async () => {
    const user = userEvent.setup()
    const onOpenLibrary = vi.fn()
    render(<View engine={makeEngine()} movementList={null} onOpenLibrary={onOpenLibrary} />)
    expect(screen.getByText("No sector attached")).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Open library" }))
    expect(onOpenLibrary).toHaveBeenCalled()
  })
})

describe("occupancy window", () => {
  it("shows the count at playback time and follows the playhead", async () => {
    const engine = makeEngine()
    const onOpen = vi.fn()
    render(<OccupancyWindow engine={engine} session={session} occupancy={occupancy} position={undefined} onPositionChange={() => {}} onClose={() => {}} onOpenStatistics={onOpen} />)
    const dialog = screen.getByRole("dialog", { name: "Occupancy" })
    expect(within(dialog).getByLabelText("Aircraft now")).toHaveTextContent("3")
    expect(dialog).toHaveTextContent("1 assumed in sector")
    act(() => engine.seek(700))
    await waitFor(() => expect(within(dialog).getByLabelText("Aircraft now")).toHaveTextContent("2"))
    expect(dialog).toHaveTextContent("1 assumed in sector")
    fireEvent.click(within(dialog).getByRole("button", { name: "Open in Statistics view" }))
    expect(onOpen).toHaveBeenCalled()
  })

  it("closes on Escape from inside, and drags from the header to a remembered position", async () => {
    localStorage.clear()
    const user = userEvent.setup()
    const onClose = vi.fn()
    render(<OccupancyWindow engine={makeEngine()} session={session} occupancy={occupancy} position={undefined} onPositionChange={() => {}} onClose={onClose} onOpenStatistics={() => {}} />)
    const dialog = screen.getByRole("dialog", { name: "Occupancy" })
    const header = within(dialog).getByRole("heading", { name: "Occupancy" }).parentElement!
    const left = parseFloat(dialog.style.left)
    const top = parseFloat(dialog.style.top)
    fireEvent.pointerDown(header, { clientX: left + 20, clientY: top + 10, pointerId: 1 })
    fireEvent.pointerMove(header, { clientX: left - 80, clientY: top + 60, pointerId: 1 })
    fireEvent.pointerUp(header, { pointerId: 1 })
    expect(dialog.style.left).toBe(`${left - 100}px`)
    expect(dialog.style.top).toBe(`${top + 50}px`)
    expect(JSON.parse(localStorage.getItem("session-viewer:hold-windows:v1")!).occupancy).toEqual({ x: left - 100, y: top + 50 })

    within(dialog).getByRole("button", { name: "Open in Statistics view" }).focus()
    await user.keyboard("{Escape}")
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it("moves focus into the window only for a new focus token", () => {
    const props = { engine: makeEngine(), session, occupancy, position: undefined, onPositionChange: () => {}, onClose: () => {}, onOpenStatistics: () => {} }
    const { unmount } = render(<OccupancyWindow {...props} focusToken={1} />)
    expect(screen.getByRole("dialog", { name: "Occupancy" })).toHaveFocus()
    unmount()
    render(<OccupancyWindow {...props} focusToken={0} />)
    expect(screen.getByRole("dialog", { name: "Occupancy" })).not.toHaveFocus()
  })
})

describe("occupancy window position picker", () => {
  it("selects another position without starting a window drag", async () => {
    const user = userEvent.setup()
    const onPositionChange = vi.fn()
    const capture = vi.spyOn(Element.prototype, "setPointerCapture")
    render(<OccupancyWindow engine={makeEngine()} session={session} occupancy={occupancy} position={undefined} onPositionChange={onPositionChange} onClose={() => {}} onOpenStatistics={() => {}} />)
    const picker = screen.getByRole("combobox", { name: "Occupancy position" })
    expect(picker).toHaveTextContent("EKDK_CTR")
    expect(picker).toHaveTextContent("you")
    await user.click(picker)
    expect(screen.getByRole("group", { name: "EKDK" })).toBeInTheDocument()
    await user.click(screen.getByRole("option", { name: "EKCH_W_APP" }))
    expect(onPositionChange).toHaveBeenCalledWith("EKCH_W_APP")
    expect(capture).not.toHaveBeenCalled()
    capture.mockRestore()
  })
})

describe("axis scale", () => {
  it("rounds the maximum up to a whole step", () => {
    expect(niceScale(22)).toEqual({ max: 25, step: 5 })
    expect(niceScale(3)).toEqual({ max: 3, step: 1 })
    expect(niceScale(0)).toEqual({ max: 5, step: 1 })
    expect(niceScale(123)).toEqual({ max: 150, step: 50 })
  })
})
