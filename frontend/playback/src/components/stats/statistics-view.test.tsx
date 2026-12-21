import { useState } from "react"
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest"
import { act, fireEvent, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import type { AircraftTrack, Session } from "@/lib/core-types"
import type { CoverageState } from "@/hooks/use-online-sectors"
import type { OccupancyState } from "@/hooks/use-statistics"
import { PlaybackEngine } from "@/lib/playback-engine"
import type { Coverage } from "@/lib/vatglasses"
import { computeOccupancy } from "@/stats/occupancy"
import { DEFAULT_STATS_PREFS, StatisticsView, type StatsPrefs } from "./StatisticsView"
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

function makeEngine() {
  const engine = new PlaybackEngine()
  engine.setRange(0, 1200, 240)
  return engine
}

function View({ engine }: { engine: PlaybackEngine }) {
  const [prefs, setPrefs] = useState<StatsPrefs>(DEFAULT_STATS_PREFS)
  return (
    <StatisticsView
      engine={engine}
      session={session}
      occupancy={occupancy}
      coverage={coverageState}
      prefs={prefs}
      onPrefs={(patch) => setPrefs((p) => ({ ...p, ...patch }))}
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
    const props = { engine: makeEngine(), session, coverage: coverageState, prefs: DEFAULT_STATS_PREFS, onPrefs: () => {} }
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
    const props = { engine: makeEngine(), session, prefs: DEFAULT_STATS_PREFS, onPrefs: () => {} }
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

  it("pages the positions table, 5 rows by default and 10 or 25 on request", async () => {
    const user = userEvent.setup()
    const many = { ...session, controllerPresence: Array.from({ length: 30 }, (_, i) => ({ callsign: `EKDK_${String(i).padStart(2, "0")}_CTR`, frequencyKHz: 123450, from: 0, to: 900 })) }
    const manyResult = computeOccupancy({ session: many, coverage })
    render(
      <StatisticsView engine={makeEngine()} session={many} occupancy={{ result: manyResult, waitingForSectors: false }} coverage={coverageState}
        prefs={DEFAULT_STATS_PREFS} onPrefs={() => {}} />,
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

  it("lists positions with their totals and switches the chart from a row", async () => {
    const user = userEvent.setup()
    render(<View engine={makeEngine()} />)
    const table = screen.getByRole("table")
    const own = within(table).getByRole("row", { name: /EKDK_CTR/ })
    expect(own).toHaveTextContent("you")
    expect(own).toHaveTextContent("00:00–00:15 (15 min)")
    expect(within(own).getAllByRole("cell").map((c) => c.textContent)).toEqual(["00:00–00:15 (15 min)", "2", "3", "16:00"])
    const west = within(table).getByRole("button", { name: "EKCH_W_APP" })
    await user.click(west)
    expect(west).toHaveAttribute("aria-pressed", "true")
    expect(screen.getByRole("heading", { name: /Occupancy · EKCH_W_APP/ })).toBeInTheDocument()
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
