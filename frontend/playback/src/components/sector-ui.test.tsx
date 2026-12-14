import { useState } from "react"
import { cleanup, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { AirportRunways } from "@/components/RunwaysPanel"
import { TrafficFilterBar } from "@/components/TrafficFilterBar"
import { TooltipProvider } from "@/components/ui/tooltip"
import type { Facets } from "@/lib/sector-api"
import { DEFAULT_SORT, type SortSpec } from "@/lib/traffic-view"
import { isEditableTarget } from "@/hooks/use-hotkeys"
import type { RunwayOverride, TrafficFilter } from "@/sector/types"
import { emptyFilterFn, makeSector, resetSectorApi, sectorApiMock } from "@/test/sector-mock"

vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

const facets: Facets = {
  departures: [
    { value: "EKCH", count: 5 },
    { value: "EDDF", count: 2 },
  ],
  destinations: [{ value: "ESSA", count: 4 }],
  sids: [
    { value: "LANGO2C", count: 3 },
    { value: "(none)", count: 4 },
  ],
  stars: [{ value: "ODN1A", count: 2 }],
  sources: [
    { value: "filed", count: 3 },
    { value: "unknown", count: 4 },
  ],
}

function Harness({ onChange }: { onChange?: (f: TrafficFilter) => void }) {
  const [filter, setFilter] = useState<TrafficFilter>(emptyFilterFn())
  const [sort, setSort] = useState<SortSpec>(DEFAULT_SORT)
  return (
    <TooltipProvider>
      <TrafficFilterBar
        facets={facets}
        filter={filter}
        onFilterChange={(f) => {
          setFilter(f)
          onChange?.(f)
        }}
        sort={sort}
        onSortChange={setSort}
      />
      <output data-testid="sort">{`${sort.key}:${sort.dir}`}</output>
    </TooltipProvider>
  )
}

beforeEach(() => resetSectorApi())

describe("TrafficFilterBar", () => {
  it("offers only values present, with counts; ticking one adds a labelled chip that can be removed", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Harness onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Filter" }))
    await user.click(screen.getByRole("button", { name: "Departure filter" }))
    const ekch = screen.getByRole("checkbox", { name: /EKCH/ })
    expect(within(ekch.closest("label")!).getByText("5")).toBeInTheDocument()
    expect(screen.queryByRole("checkbox", { name: /ESSA/ })).toBeNull() // arrivals are a different facet
    await user.click(ekch)
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ departures: ["EKCH"], mode: "hide" }))

    const chips = screen.getByRole("list", { name: "Active filters" })
    expect(within(chips).getByText("EKCH")).toBeInTheDocument()
    await user.keyboard("{Escape}")
    await user.click(screen.getByRole("button", { name: "Remove filter Departure EKCH" }))
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ departures: [] }))
    expect(screen.queryByRole("list", { name: "Active filters" })).toBeNull()
  })

  it("Clear all removes every chip but keeps the Hide/Dim mode; Dim is selectable", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Harness onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Filter" }))
    await user.click(screen.getByRole("button", { name: "Arrival filter" }))
    await user.click(screen.getByRole("checkbox", { name: /ESSA/ }))
    await user.keyboard("{Escape}")
    await user.click(screen.getByRole("radio", { name: "Dim" }))
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ destinations: ["ESSA"], mode: "dim" }))
    await user.click(screen.getByRole("button", { name: "Clear all" }))
    expect(onChange).toHaveBeenLastCalledWith({ departures: [], destinations: [], sids: [], stars: [], sources: [], mode: "dim" })
  })

  it("quick actions set a single departure or arrival filter", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Harness onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Filter" }))
    await user.click(screen.getByRole("button", { name: "Departures from EKCH" }))
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ departures: ["EKCH"], destinations: [] }))
    await user.click(screen.getByRole("button", { name: "Arrivals to ESSA" }))
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ departures: [], destinations: ["ESSA"] }))
  })

  it("source facet shows readable names and the (none) SID value is selectable", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Harness onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Filter" }))
    await user.click(screen.getByRole("button", { name: "Source filter" }))
    expect(screen.getByRole("checkbox", { name: /Filed/ })).toBeInTheDocument()
    expect(screen.getByRole("checkbox", { name: /Unknown/ })).toBeInTheDocument()
    await user.keyboard("{Escape}")
    await user.click(screen.getByRole("button", { name: "SID filter" }))
    await user.click(screen.getByRole("checkbox", { name: /\(none\)/ }))
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ sids: ["(none)"] }))
  })

  it("is keyboard operable and its controls are excluded from global hotkeys", async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await user.click(screen.getByRole("button", { name: "Filter" }))
    await user.click(screen.getByRole("button", { name: "Departure filter" }))
    const box = screen.getByRole("checkbox", { name: /EKCH/ })
    box.focus()
    await user.keyboard(" ")
    expect(box).toBeChecked()
    expect(isEditableTarget(box)).toBe(true) // Space/arrows here must not toggle playback
  })

  it("sort key and direction change", async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await user.click(screen.getByRole("button", { name: /Sort ascending/ }))
    expect(screen.getByTestId("sort")).toHaveTextContent("callsign:desc")
    await user.click(screen.getByRole("combobox", { name: "Sort aircraft by" }))
    await user.click(screen.getByRole("option", { name: /Altitude/ }))
    expect(screen.getByTestId("sort")).toHaveTextContent("altitude:desc")
  })
})

describe("AirportRunways", () => {
  // EKXX has detected departures on 22L and arrivals on 22R.
  const sector = makeSector()
  const periods = [
    { airport: "EKXX", runway: "22L", departure: true, from: 1000, to: 2000, source: "detected" as const, movements: 4 },
    { airport: "EKXX", runway: "22R", departure: false, from: 1000, to: 2000, source: "detected" as const, movements: 2 },
  ]

  const renderPanel = (overrides: RunwayOverride[] = []) => {
    const onOverride = vi.fn()
    const onReset = vi.fn()
    render(
      <TooltipProvider>
        <AirportRunways airport="EKXX" choices={["22L", "22R"]} c={{ sector, periods, overrides, time: 1500, onOverride, onReset }} />
      </TooltipProvider>,
    )
    return { onOverride, onReset }
  }

  it("shows the runway in use, source badge and timeline", () => {
    sectorApiMock.runwayAt.mockImplementation(((_p: unknown, ap: string, dep: boolean) => (ap === "EKXX" && dep ? "22L" : undefined)) as never)
    renderPanel()
    expect(screen.getByRole("combobox", { name: "Departure runway for EKXX" })).toHaveTextContent("22L")
    expect(screen.getByText("Detected")).toBeInTheDocument()
    expect(screen.getByText(/4 movements/)).toBeInTheDocument()
    expect(sectorApiMock.runwayAt).toHaveBeenCalledWith(periods, "EKXX", true, 1500, [], sector.activeRunways)
  })

  it("override choices are the airport's active runways", async () => {
    const user = userEvent.setup()
    sectorApiMock.runwayAt.mockReturnValue("22L")
    renderPanel()
    await user.click(screen.getByRole("combobox", { name: "Departure runway for EKXX" }))
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["22L", "22R"])
  })

  it("choosing a runway reports a manual override; an existing override shows Manual and can be reset", async () => {
    const user = userEvent.setup()
    sectorApiMock.runwayAt.mockReturnValue("22L")
    const first = renderPanel()
    await user.click(screen.getByRole("combobox", { name: "Departure runway for EKXX" }))
    await user.click(screen.getByRole("option", { name: "22R" }))
    expect(first.onOverride).toHaveBeenCalledWith("EKXX", true, "22R")
    cleanup()

    const second = renderPanel([{ airport: "EKXX", departure: true, runway: "22R" }])
    expect(screen.getAllByText("Manual").length).toBeGreaterThan(0)
    await user.click(screen.getByRole("button", { name: "Reset departure runway for EKXX to detected" }))
    expect(second.onReset).toHaveBeenCalledWith("EKXX", true)
  })
})
