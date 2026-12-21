import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { Session } from "@/lib/core-types"
import type { AirspaceOverlay } from "@/lib/airspace-geo"
import type { OnlineSectors } from "@/lib/vatglasses"
import { makeSession } from "@/test/fixtures"
import { makeSector, resetSectorApi, sectorApiMock, summaryOfSector } from "@/test/sector-mock"
import { WELCOME_KEY } from "@/lib/welcome"

const mapProps = vi.hoisted(() => ({
  airspace: undefined as AirspaceOverlay | undefined,
  onlineSectors: undefined as OnlineSectors | undefined,
  onContextMenu: undefined as ((point: { x: number; y: number }) => void) | undefined,
}))
vi.mock("@/components/LazyMap", () => ({
  LazyMap: (props: { airspace?: AirspaceOverlay; onlineSectors?: OnlineSectors; onContextMenu?: (point: { x: number; y: number }) => void }) => {
    mapProps.airspace = props.airspace
    mapProps.onlineSectors = props.onlineSectors
    mapProps.onContextMenu = props.onContextMenu
    return <div data-testid="map" />
  },
}))
vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

const store = vi.hoisted(() => ({ sessions: new Map<string, unknown>() }))
vi.mock("@/core/storage", () => ({
  listSessions: vi.fn(async () => [...store.sessions.values()].map((s) => ({ ...(s as object), tracks: undefined }))),
  saveSession: vi.fn(async (s: Session) => void store.sessions.set(s.id, s)),
  loadSession: vi.fn(async (id: string) => store.sessions.get(id)),
  deleteSession: vi.fn(async (id: string) => void store.sessions.delete(id)),
}))
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

import App from "./App"
import { TooltipProvider } from "@/components/ui/tooltip"

// These tests render the whole App; under parallel load on a busy machine they come close to the 5 s default (App.* did so on
// main as well). A longer limit only stops that flakiness: nothing they assert changes.
vi.setConfig({ testTimeout: 30_000 })

const sector = () => makeSector({
  airspace: {
    positions: [{ id: "XX", label: "EKXX_CTR" }],
    stations: [],
    volumes: [
      { floorFt: 0, ceilingFt: 24500, owners: ["XX"], boundary: { kind: "polygon", vertices: [[10, 55], [11, 55], [11, 56], [10, 56]] } },
      { floorFt: 24500, ceilingFt: 66000, owners: ["XX"], boundary: { kind: "polygon", vertices: [[10, 55], [11, 55], [11, 56], [10, 56]] } },
    ],
  },
})

describe("airspace outline", () => {
  afterEach(() => vi.unstubAllGlobals())
  beforeEach(() => {
    store.sessions.clear()
    mapProps.airspace = undefined
    resetSectorApi()
    localStorage.clear()
    localStorage.setItem(WELCOME_KEY, "1") // not a first visit
    window.matchMedia = ((q: string) => ({ matches: true, media: q, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia
  })

  it("shows online sectors without a sector package, follows seeks and filters only the overlay by level", async () => {
    const request = vi.fn(async () => Response.json({
      positions: { lower: { pre: ["EKDK"], type: "CTR" } },
      airspace: [{ id: "South", owner: ["lower"], sectors: [{ max: 180, points: [["550000", "0120000"], ["560000", "0120000"], ["560000", "0130000"]] }] }],
    }))
    vi.stubGlobal("fetch", request)
    const session = makeSession({ controllerPresence: [{ callsign: "EKDK_CTR", frequencyKHz: 123450, from: 1000, to: 1010 }] })
    store.sessions.set(session.id, session)
    render(<TooltipProvider><App /></TooltipProvider>)
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    const toggle = async () => {
      await user.click(screen.getByRole("button", { name: "Layers" }))
      await user.click(screen.getByRole("switch", { name: "Online sectors" }))
      await user.keyboard("{Escape}")
    }
    expect(request).not.toHaveBeenCalled()
    await toggle()
    const slider = await screen.findByRole("slider", { name: "Sector flight level" })
    await waitFor(() => expect(mapProps.onlineSectors?.features).toHaveLength(1))
    fireEvent.wheel(slider, { deltaY: -10 })
    expect(slider).toHaveAttribute("aria-valuetext", "FL190")
    expect(mapProps.onlineSectors?.features).toHaveLength(0)
    fireEvent.wheel(slider, { deltaY: 10 })
    expect(mapProps.onlineSectors?.features).toHaveLength(1)
    await user.keyboard("{ArrowRight}")
    await waitFor(() => expect(mapProps.onlineSectors?.features).toHaveLength(0))
    await user.keyboard("{ArrowLeft}")
    await waitFor(() => expect(mapProps.onlineSectors?.features).toHaveLength(1))
    expect(request).toHaveBeenCalledTimes(1)
    await toggle()
    expect(mapProps.onlineSectors?.features).toHaveLength(0)
    expect(slider).not.toBeInTheDocument()
  })

  it("outlines the scope position's airspace on the map and hides it from Layers, also reached from the right-click menu", async () => {
    const pkg = sector()
    sectorApiMock.listSectors.mockResolvedValue([summaryOfSector(pkg)])
    sectorApiMock.loadSector.mockResolvedValue(pkg)
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: pkg.id, separationScope: { sectorId: pkg.id, positionId: "XX" } })
    const session: Session = { ...makeSession(), controllerPresence: [] }
    store.sessions.set(session.id, session)
    render(<TooltipProvider><App /></TooltipProvider>)
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    // The two stacked volumes read as one closed square.
    await waitFor(() => expect(mapProps.airspace?.features).toHaveLength(1))
    expect(mapProps.airspace?.features[0].geometry.coordinates).toHaveLength(5)

    // The outline is a map layer: Layers lists it, the separation scope no longer does.
    await user.click(screen.getByRole("tab", { name: "Events" }))
    expect(screen.queryByRole("switch", { name: /airspace/i })).toBeNull()
    await user.click(screen.getByRole("button", { name: "Layers" }))
    const toggle = screen.getByRole("switch", { name: /^Scope airspace/ })
    expect(toggle).toBeChecked()
    await user.click(toggle)
    await waitFor(() => expect(mapProps.airspace?.features).toHaveLength(0))
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByTestId("layers-menu")).toBeNull())

    // The map's right-click menu opens the same Layers popover.
    act(() => mapProps.onContextMenu?.({ x: 10, y: 10 }))
    await user.click(await screen.findByRole("menuitem", { name: "All layers…" }))
    const layers = await screen.findByTestId("layers-menu")
    expect(within(layers).getByRole("switch", { name: /^Scope airspace/ })).not.toBeChecked()
    await waitFor(() => expect(layers).toContainElement(document.activeElement as HTMLElement))
  })
})
