import { fireEvent, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { FinalApproachEmpty, FinalApproachView } from "@/components/FinalApproachView"
import { MapControls } from "@/components/MapControls"
import { FinalRunwayMenu, ViewSwitch } from "@/components/ViewMenu"
import { TooltipProvider } from "@/components/ui/tooltip"
import type { AircraftState, AircraftTrack } from "@/lib/core-types"
import { geometryFromApproach, geometryFromThresholds, glideAltitudeFt } from "@/lib/final-approach"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { DEFAULT_SETTINGS } from "@/lib/settings"
import type { TrafficController } from "@/lib/traffic-controller"
import { nextView } from "@/lib/views"
import type { RunwayEnd } from "@/sector/types"
import { point } from "@/test/fixtures"

// Synthetic airport (never real sector data): runway 18/36 on a meridian, landing 18 = flying south.
const LAT = 55
const LON = 10
const pos = (north: number, east = 0) => ({ lat: LAT + north / 60, lon: LON + east / (60 * Math.cos((LAT * Math.PI) / 180)) })
const RUNWAYS: RunwayEnd[] = [
  { airport: "EKXX", designator: "18", opposite: "36", heading: 180, ...pos(0) },
  { airport: "EKXX", designator: "36", opposite: "18", heading: 360, ...pos(-1.5) },
]
const g = geometryFromThresholds(RUNWAYS, "EKXX", "18", 3, 20)!

function ac(callsign: string, dtg: number, over: Partial<AircraftState> = {}): AircraftState {
  const altitude = Math.round(glideAltitudeFt(g, dtg))
  return { trackId: callsign, callsign, ...pos(dtg), altitude, pressureAltitude: altitude, speed: 150, heading: 180, trail: [], ...over }
}

function setup(states: AircraftState[], props: Partial<Parameters<typeof FinalApproachView>[0]> = {}) {
  const controller = { states, subscribe: () => () => {} } as unknown as TrafficController
  const engine = { time: 100 } as PlaybackEngine
  const tracks = new Map<string, AircraftTrack>(states.map((s) => [s.trackId, { id: s.trackId, callsign: s.callsign, points: [point(80, s.lat + 0.02, s.lon), point(95, s.lat + 0.005, s.lon)] }]))
  const onSelect = vi.fn()
  const onToggleSeparation = vi.fn()
  render(
    <FinalApproachView
      controller={controller}
      engine={engine}
      tracks={tracks}
      geometry={g}
      trailSeconds={120}
      selectedId={null}
      onSelect={onSelect}
      onToggleSeparation={onToggleSeparation}
      {...props}
    />,
  )
  return { onSelect, onToggleSeparation }
}

describe("FinalApproachView", () => {
  it("draws the sequence with distance to the threshold, speed and the spacing to the aircraft ahead", () => {
    setup([ac("SAS1", 3, { flightPlan: { aircraftRaw: "A320/M-SDE2/LB1" }, control: { speed: 160 } }), ac("NOZ2", 5), ac("DLH3", 9.5, { speed: 181.4 })])
    const view = screen.getByRole("region", { name: "Final approach EKXX 18" })
    expect(within(view).getByTestId("fap-aircraft-SAS1")).toHaveTextContent("SAS1 M3.0 NM 150 kt S160")
    expect(within(view).getByTestId("fap-aircraft-DLH3")).toHaveTextContent("9.5 NM 181 kt")
    // 2 NM behind is inside 3 NM / 1000 ft on a 3 degree path; 4.5 NM behind is clear.
    const tight = within(view).getByTestId("fap-gap-NOZ2")
    expect(tight).toHaveAttribute("data-status", "infringement")
    expect(tight).toHaveTextContent("SAS1 – NOZ2: 2.0 NM / 700 ft. Infringement. Required 3 NM / 1000 ft")
    expect(within(view).getByTestId("fap-gap-DLH3")).toHaveAttribute("data-status", "ok")
    // Trails come from the recorded reports, in both panels.
    expect(within(view).getByTestId("fap-aircraft-NOZ2").querySelectorAll("polyline")).toHaveLength(2)
  })

  it("has the same picture as a table for screen readers", () => {
    setup([ac("SAS1", 3), ac("NOZ2", 5), ac("BASE", 6, { ...pos(6, 1.5), heading: 270 })])
    const table = screen.getByRole("table", { name: /Final approach EKXX 18: 2 in the sequence/ })
    const rows = within(table).getAllByRole("row").slice(1)
    expect(rows.map((r) => r.textContent)).toEqual(["SAS13.0 NM150 kt1000 ftFirst", "NOZ25.0 NM150 kt1700 ft2.0 NM. Infringement. Required 3 NM / 1000 ft"])
    // Not inbound on the centreline: drawn, but not part of the sequence.
    expect(screen.getByTestId("fap-aircraft-BASE")).toHaveAttribute("data-sequenced", "false")
  })

  it("selects on click, toggles the separation selection on a modifier-click, and deselects on the background", () => {
    const { onSelect, onToggleSeparation } = setup([ac("SAS1", 3), ac("NOZ2", 5)], { selectedId: "NOZ2" })
    expect(screen.getByTestId("fap-aircraft-NOZ2")).toHaveAttribute("data-selected", "true")
    fireEvent.click(screen.getByTestId("fap-aircraft-SAS1"))
    expect(onSelect).toHaveBeenLastCalledWith("SAS1")
    fireEvent.click(screen.getByTestId("fap-aircraft-SAS1"), { ctrlKey: true })
    expect(onToggleSeparation).toHaveBeenCalledWith("SAS1")
    expect(onSelect).toHaveBeenCalledTimes(1)
    const svg = screen.getByTestId("final-approach-view").querySelector("svg")!
    fireEvent.click(svg, { shiftKey: true })
    expect(onSelect).toHaveBeenCalledTimes(1)
    fireEvent.click(svg)
    expect(onSelect).toHaveBeenLastCalledWith(null)
  })

  it("says so when nothing is on final, and marks an assumed glide path and an unknown elevation", () => {
    setup([], { geometry: geometryFromThresholds(RUNWAYS, "EKXX", "36", 3.5)! })
    expect(screen.getByText("No traffic within 15 NM")).toBeInTheDocument()
    expect(screen.getByText("GP 3.5° assumed")).toBeInTheDocument()
    expect(screen.getByText("Elevation unknown: 0 ft used")).toBeInTheDocument()
  })

  it("keeps the whole plan inside a short view under a toolbar that takes several rows", () => {
    const rect = vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({ width: 1000, height: 290 } as DOMRect)
    try {
      setup([], { toolbarHeight: 100 })
      const panels = [...screen.getByTestId("final-approach-view").querySelectorAll("clipPath rect")]
      const ends = panels.map((r) => Number(r.getAttribute("y")) + Number(r.getAttribute("height")))
      expect(Math.min(...panels.map((r) => Number(r.getAttribute("y"))))).toBeGreaterThanOrEqual(120)
      expect(Math.max(...ends)).toBeLessThanOrEqual(290)
    } finally { rect.mockRestore() }
  })

  it("draws a package approach path under its own name and angle, running the way the package says", () => {
    const path = { airport: "EKXX", name: "ILS 18", runway: "18", ...pos(-0.2), courseTrue: 180, endAltFt: 20, angleDeg: 3.45 }
    const x = (id: string) => parseFloat(screen.getByTestId(`fap-aircraft-${id}`).querySelector("g[transform]")!.getAttribute("transform")!.slice("translate(".length))
    const states = [ac("NEAR", 2), ac("FAR", 9)]

    const { unmount } = render(
      <FinalApproachView controller={{ states, subscribe: () => () => {} } as unknown as TrafficController} engine={{ time: 0 } as PlaybackEngine} tracks={new Map()} geometry={geometryFromApproach({ ...path, direction: "L" }, RUNWAYS)} trailSeconds={0} selectedId={null} onSelect={() => {}} />,
    )
    expect(screen.getByRole("region", { name: "Final approach EKXX ILS 18" })).toBeInTheDocument()
    expect(screen.getByText("GP 3.45°")).toBeInTheDocument()
    // Distances are to the approach's end point, 0.2 NM down the runway from the threshold.
    expect(screen.getByTestId("fap-aircraft-NEAR")).toHaveTextContent("2.2 NM 150 kt")
    // Direction L: traffic flies to the left, so the nearer aircraft is further left.
    expect(x("NEAR")).toBeLessThan(x("FAR"))
    unmount()

    render(
      <FinalApproachView controller={{ states, subscribe: () => () => {} } as unknown as TrafficController} engine={{ time: 0 } as PlaybackEngine} tracks={new Map()} geometry={geometryFromApproach({ ...path, direction: "R" }, RUNWAYS)} trailSeconds={0} selectedId={null} onSelect={() => {}} />,
    )
    expect(x("NEAR")).toBeGreaterThan(x("FAR"))
    expect(screen.getByTestId("fap-gap-FAR")).toHaveTextContent("7.0 NM")
  })

  it("explains what is missing without a sector and leads to the library", async () => {
    const onOpenLibrary = vi.fn()
    const { rerender } = render(<FinalApproachEmpty reason="no-sector" onOpenLibrary={onOpenLibrary} />)
    await userEvent.setup().click(screen.getByRole("button", { name: "Open library" }))
    expect(onOpenLibrary).toHaveBeenCalled()
    rerender(<FinalApproachEmpty reason="no-runway" onOpenLibrary={onOpenLibrary} />)
    expect(screen.getByText("No runway to show")).toBeInTheDocument()
    expect(screen.queryByRole("button")).toBeNull()
  })
})

describe("view and runway menus", () => {
  it("switches the view with a segmented control, not a menu", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<TooltipProvider><ViewSwitch view="map" onChange={onChange} /></TooltipProvider>)
    expect(screen.getByRole("radiogroup", { name: "View" })).toBeInTheDocument()
    expect(screen.getByRole("radio", { name: "Map" })).toBeChecked()
    expect(screen.getByRole("radio", { name: "Final approach" })).not.toBeChecked()
    expect(screen.getByRole("radio", { name: "Statistics" })).not.toBeChecked()
    expect(screen.getByRole("radio", { name: "Final approach" })).toHaveTextContent(/^Final$/)
    expect(screen.getByRole("radio", { name: "Statistics" })).toHaveTextContent(/^Stats$/)
    expect(screen.queryByRole("button", { expanded: false })).toBeNull()
    // Clicking the view on screen keeps it: a segmented control always has one view chosen.
    await user.click(screen.getByRole("radio", { name: "Map" }))
    expect(onChange).not.toHaveBeenCalled()
    await user.click(screen.getByRole("radio", { name: "Final approach" }))
    expect(onChange).toHaveBeenCalledWith("final")
    expect(nextView("map")).toBe("final")
    expect(nextView("final")).toBe("stats")
    expect(nextView("stats")).toBe("map")
  })

  it("picks a runway or goes back to the runway in use", async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const airports = [
      { airport: "EKXX", options: [{ id: "app:ILS 18", label: "ILS 18", runway: "18" }, { id: "rwy:36", label: "36", runway: "36" }], arrivals: 12 },
      { airport: "EKYY", options: [{ id: "rwy:04", label: "04", runway: "04" }, { id: "rwy:22", label: "22", runway: "22" }], arrivals: 3 },
    ]
    const inUse = { airport: "EKXX", label: "ILS 18" }
    const { rerender } = render(<FinalRunwayMenu airports={airports} current={{ airport: "EKXX", id: "app:ILS 18", label: "ILS 18" }} inUse={inUse} following onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Runway: EKXX ILS 18" }))
    expect(screen.getByRole("menuitemradio", { name: /In use/ })).toBeChecked()
    expect(screen.getByRole("menuitemradio", { name: /In use/ })).toHaveTextContent("EKXX ILS 18")
    await user.click(screen.getByRole("menuitemradio", { name: "22" }))
    expect(onChange).toHaveBeenLastCalledWith({ airport: "EKYY", id: "rwy:22" })
    await user.click(screen.getByRole("button", { name: "Runway: EKXX ILS 18" }))
    await user.click(screen.getByRole("menuitemradio", { name: "ILS 18" }))
    expect(onChange).toHaveBeenLastCalledWith({ airport: "EKXX", id: "app:ILS 18" })

    rerender(<FinalRunwayMenu airports={airports} current={{ airport: "EKYY", id: "rwy:22", label: "22" }} inUse={inUse} following={false} onChange={onChange} />)
    await user.click(screen.getByRole("button", { name: "Runway: EKYY 22" }))
    expect(screen.getByRole("menuitemradio", { name: "22" })).toBeChecked()
    await user.click(screen.getByRole("menuitemradio", { name: /In use/ }))
    expect(onChange).toHaveBeenLastCalledWith(null)
  })

  it("keeps the map's own buttons and overlays out of the final approach view", async () => {
    const user = userEvent.setup()
    const onOpenSettings = vi.fn()
    const controls = (view: "map" | "final", glidePathAssumed = true) => (
      <TooltipProvider>
        <MapControls
          map={{ current: null }}
          settings={DEFAULT_SETTINGS}
          onSettings={() => {}}
          canFollow={false}
          following={false}
          onToggleFollow={() => {}}
          onFit={() => {}}
          view={view}
          onViewChange={() => {}}
          finalRunway={{ airports: [{ airport: "EKXX", options: [{ id: "rwy:18", label: "18", runway: "18" }], arrivals: 1 }], current: { airport: "EKXX", id: "rwy:18", label: "18" }, inUse: undefined, following: true, onChange: () => {} }}
          glidePathAssumed={glidePathAssumed}
          onOpenSettings={onOpenSettings}
        />
      </TooltipProvider>
    )
    const { rerender } = render(controls("map"))
    expect(screen.getByRole("button", { name: "Zoom in" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Layers" })).toBeInTheDocument()
    expect(screen.queryByTestId("final-runway-menu")).toBeNull()
    await user.click(screen.getByRole("button", { name: "Settings" }))
    expect(onOpenSettings).toHaveBeenLastCalledWith()

    rerender(controls("final"))
    expect(screen.queryByRole("button", { name: "Zoom in" })).toBeNull()
    // Layers keeps the traffic trails; the map's overlays and base map stay in the Map view.
    await user.click(screen.getByRole("button", { name: "Layers" }))
    expect(screen.getByRole("combobox", { name: "Trail lines" })).toBeInTheDocument()
    expect(screen.queryByText("Place names")).toBeNull()
    await user.keyboard("{Escape}")
    expect(screen.getByRole("button", { name: "Settings" })).toBeInTheDocument()
    // The runway menu says the glide path is assumed and opens its setting.
    await user.click(screen.getByRole("button", { name: "Runway: EKXX 18" }))
    await user.click(screen.getByRole("menuitem", { name: /Glide path 3\.0° \(assumed\)/ }))
    expect(onOpenSettings).toHaveBeenLastCalledWith("final")
    // With an approach path from the package there is no angle to mention.
    rerender(controls("final", false))
    await user.click(screen.getByRole("button", { name: "Runway: EKXX 18" }))
    expect(screen.queryByRole("menuitem", { name: /Glide path/ })).toBeNull()
  })
})
