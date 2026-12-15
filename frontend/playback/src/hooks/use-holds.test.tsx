import { useState } from "react"
import { render, renderHook, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { TrafficFilterBar } from "@/components/TrafficFilterBar"
import { TooltipProvider } from "@/components/ui/tooltip"
import { holdDataStatus, heldTrackIds, useHolds } from "@/hooks/use-holds"
import { EMPTY_HOLD_FILTER, DEFAULT_SORT, type HoldFilter } from "@/lib/traffic-view"
import { makeSession } from "@/test/fixtures"
import { hAircraft, hSnapshot, holdsApiMock, resetHoldsApi } from "@/test/holds-mock"
import { emptyFilterFn, resetSectorApi } from "@/test/sector-mock"

vi.mock("@/lib/holds-api", async () => (await import("@/test/holds-mock")).holdsApiMock)
vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

beforeEach(() => {
  resetHoldsApi()
  resetSectorApi()
})

const withHolds = (n: number | undefined) => {
  const s = makeSession()
  return { ...s, diagnostics: { ...s.diagnostics, holdMessages: n } }
}

describe("useHolds", () => {
  it("old sessions (no holdMessages) are 'unavailable' and never call the core", () => {
    const s = withHolds(undefined)
    expect(holdDataStatus(s)).toBe("unavailable")
    const { result } = renderHook(() => useHolds(s, 10, undefined))
    expect(result.current.status).toBe("unavailable")
    expect(holdsApiMock.holdSummaries).not.toHaveBeenCalled()
    expect(holdsApiMock.holdSnapshotAt).not.toHaveBeenCalled()
  })

  it("a new session with no hold events is 'none'", () => {
    const s = withHolds(0)
    const { result } = renderHook(() => useHolds(s, 10, undefined))
    expect(result.current.status).toBe("none")
    expect(holdsApiMock.holdSnapshotAt).not.toHaveBeenCalled()
  })

  it("snapshots are memoised per quarter-second bucket and refresh when it changes", () => {
    const s = withHolds(5)
    holdsApiMock.holdSummaries.mockReturnValue([{ fix: "OLPIB", aircraftCount: 1, firstAssigned: 0, lastActivity: 1 }])
    holdsApiMock.holdSnapshotAt.mockReturnValue([hSnapshot("OLPIB", [hAircraft("A1")])])
    const { result, rerender } = renderHook(({ t }) => useHolds(s, t, undefined), { initialProps: { t: 100.01 } })
    expect(result.current.status).toBe("ready")
    expect(holdsApiMock.holdSnapshotAt).toHaveBeenCalledTimes(1)
    rerender({ t: 100.2 })
    expect(holdsApiMock.holdSnapshotAt).toHaveBeenCalledTimes(1)
    rerender({ t: 100.3 })
    expect(holdsApiMock.holdSnapshotAt).toHaveBeenCalledTimes(2)
    expect(holdsApiMock.holdSnapshotAt).toHaveBeenLastCalledWith(s, 100.25, undefined)
    expect([...heldTrackIds(result.current.snapshots)]).toEqual(["t-A1"])
  })

  it("a throwing core degrades to no holds instead of crashing", () => {
    const s = withHolds(5)
    holdsApiMock.holdSummaries.mockImplementation(() => {
      throw new Error("boom")
    })
    const { result } = renderHook(() => useHolds(s, 1, undefined))
    expect(result.current.status).toBe("none")
  })
})

function Harness({ onChange }: { onChange: (f: HoldFilter) => void }) {
  const [hf, setHf] = useState<HoldFilter>(EMPTY_HOLD_FILTER)
  return (
    <TooltipProvider>
      <TrafficFilterBar
        facets={{ departures: [], destinations: [], sids: [], stars: [], sources: [] }}
        filter={emptyFilterFn()}
        onFilterChange={() => {}}
        sort={DEFAULT_SORT}
        onSortChange={() => {}}
        holds={{
          filter: hf,
          onChange: (f) => {
            setHf(f)
            onChange(f)
          },
          fixes: [
            { value: "OLPIB", count: 7 },
            { value: "LAM", count: 2 },
          ],
        }}
      />
    </TooltipProvider>
  )
}

describe("TrafficFilterBar hold filters", () => {
  it("Held traffic only and per-fix selection produce chips and can be cleared", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Harness onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Filter" }))
    await user.click(screen.getByRole("checkbox", { name: "Held traffic only" }))
    expect(onChange).toHaveBeenLastCalledWith({ heldOnly: true, fixes: [] })
    await user.click(screen.getByRole("button", { name: "Hold fix filter" }))
    await user.click(screen.getByRole("checkbox", { name: /OLPIB/ }))
    expect(onChange).toHaveBeenLastCalledWith({ heldOnly: true, fixes: ["OLPIB"] })
    await user.keyboard("{Escape}")
    expect(screen.getByRole("button", { name: "Remove filter Hold OLPIB" })).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Remove filter Held traffic only" }))
    expect(onChange).toHaveBeenLastCalledWith({ heldOnly: false, fixes: ["OLPIB"] })
    await user.click(screen.getByRole("button", { name: "Clear all" }))
    expect(onChange).toHaveBeenLastCalledWith({ heldOnly: false, fixes: [] })
  })
})
