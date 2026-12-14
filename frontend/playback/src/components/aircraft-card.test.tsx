import { render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { AircraftDetails } from "@/components/AircraftDetails"
import { TooltipProvider } from "@/components/ui/tooltip"
import type { AircraftState, AircraftTrack, TrackPoint } from "@/lib/core-types"
import { clearPhotoCache } from "@/lib/photo"

const pt = (time: number, lat: number, lon: number, speed: number, altitude: number): TrackPoint => ({
  time, lat, lon, speed, altitude, heading: 90, source: "standard",
})
// 12:54:00 UTC = 46440 s. Departure from EKCH, now 13:30 at about a third of the way to EDDF.
const track: AircraftTrack = {
  id: "t1",
  callsign: "DLH5AC",
  points: [pt(46000, 55.618, 12.656, 0, 17), pt(46300, 55.618, 12.656, 8, 17), pt(46440, 55.6, 12.7, 90, 30), pt(46520, 55.5, 12.5, 160, 900), pt(46620, 55, 12, 220, 3500), pt(48000, 52, 10, 400, 36000)],
  flightPlan: { aircraft: "A321", departure: "EKCH", destination: "EDDF", departureTime: "1240", enrouteTime: "0130", remarks: "REG/DAIZD", route: "DCT" },
}
const state: AircraftState = { trackId: "t1", callsign: "DLH5AC", lat: 52.5, lon: 10.4, altitude: 36000, speed: 400, heading: 215, squawk: "1234", trail: [], flightPlan: track.flightPlan }

const photoBody = { photos: [{ thumbnail_large: { src: "https://t.plnspttrs.net/a.jpg" }, photographer: "Jane Doe", link: "https://www.planespotters.net/photo/9/d-aizd" }] }

let fetchMock: ReturnType<typeof vi.fn>
beforeEach(() => {
  clearPhotoCache()
  fetchMock = vi.fn(async (url: RequestInfo | URL) => (String(url).endsWith("/DAIZD") ? new Response("", { status: 404 }) : new Response(JSON.stringify(photoBody), { status: 200 })))
  vi.stubGlobal("fetch", fetchMock)
})
afterEach(() => vi.unstubAllGlobals())

function renderCard(over: Partial<React.ComponentProps<typeof AircraftDetails>> = {}) {
  const props = { track, state, following: false, onToggleFollow: () => {}, onJumpToTrack: () => {}, onClose: () => {}, time: 48000 - 600, extras: { loadMedia: true }, ...over }
  return render(
    <TooltipProvider>
      <AircraftDetails {...props} />
    </TooltipProvider>,
  )
}

describe("aircraft card", () => {
  it.each(["SID", "STAR"] as const)("shows only the relevant %s procedure, including unknown assignments", (kind) => {
    const key = kind === "SID" ? "sid" : "star"
    const other = kind === "SID" ? "star" : "sid"
    renderCard({
      hasSector: true,
      assignment: { trackId: track.id, [key]: { kind, airport: "EKCH", source: "unknown" } },
      extras: { loadMedia: false },
    })
    expect(screen.getByTestId(`proc-${key}`)).toHaveTextContent("Unknown")
    expect(screen.queryByTestId(`proc-${other}`)).not.toBeInTheDocument()
  })

  it("omits the procedures section when neither procedure applies", () => {
    renderCard({ assignment: { trackId: track.id }, extras: { loadMedia: false } })
    expect(screen.queryByLabelText("Procedures")).not.toBeInTheDocument()
  })

  it("shows header, flight id, type, airline, route tiles and names", async () => {
    renderCard()
    expect(screen.getByRole("heading", { name: "DLH5AC" })).toBeInTheDocument()
    expect(await screen.findByTestId("flight-id")).toHaveTextContent("LH5AC")
    expect(screen.getByTestId("aircraft-type")).toHaveTextContent("A321")
    expect(screen.getByTestId("airline-name")).toHaveTextContent("Lufthansa")
    expect(screen.getByTestId("dep-icao")).toHaveTextContent("EKCH")
    expect(screen.getByTestId("arr-icao")).toHaveTextContent("EDDF")
    expect(await screen.findByText("Copenhagen Kastrup")).toBeInTheDocument()
    expect(await screen.findByText(/Frankfurt/)).toBeInTheDocument()
  })

  it("loads the photo with credit link and the airline logo with alt text", async () => {
    renderCard()
    const img = await screen.findByRole("img", { name: "D-AIZD, A321" })
    expect(img).toHaveAttribute("src", "https://t.plnspttrs.net/a.jpg")
    const credit = screen.getByRole("link", { name: /Jane Doe on Planespotters/ })
    expect(credit).toHaveAttribute("href", "https://www.planespotters.net/photo/9/d-aizd")
    expect(screen.getByText(/© Jane Doe/)).toBeInTheDocument()
    const logo = await screen.findByRole("img", { name: "Lufthansa logo" })
    expect(logo).toHaveAttribute("src", "https://images.kiwi.com/airlines/64x64/LH.png")
  })

  it("makes no external request and shows initials when the setting is off", async () => {
    renderCard({ extras: { loadMedia: false } })
    expect(await screen.findByTestId("flight-id")).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(screen.queryByRole("img", { name: /logo/ })).toBeNull()
    expect(within(screen.getByTestId("airline-logo")).getByText("LU")).toBeInTheDocument()
  })

  it("shows a placeholder when there is no photo", async () => {
    fetchMock.mockImplementation(async () => new Response(JSON.stringify({ photos: [] }), { status: 200 }))
    renderCard()
    expect(await screen.findByTestId("photo-placeholder")).toHaveTextContent("A321")
  })

  it("aborts the photo request when the aircraft changes", async () => {
    let signal: AbortSignal | undefined
    fetchMock.mockImplementation((_u: RequestInfo | URL, init?: RequestInit) => {
      signal ??= init?.signal ?? undefined
      return new Promise<Response>(() => {})
    })
    const view = renderCard()
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    const other: AircraftTrack = { ...track, id: "t2", callsign: "SAS1", flightPlan: { aircraft: "A320", remarks: "REG/OYKAA" } }
    view.rerender(
      <TooltipProvider>
        <AircraftDetails track={other} state={null} following={false} onToggleFollow={() => {}} onJumpToTrack={() => {}} onClose={() => {}} time={48000} extras={{ loadMedia: true }} />
      </TooltipProvider>,
    )
    expect(signal?.aborted).toBe(true)
  })

  it("shows filed and actual times, ETA and progress (UTC)", async () => {
    renderCard()
    const dep = screen.getByLabelText(/Departure times/)
    expect(within(dep).getByText("12:40")).toBeInTheDocument() // filed
    expect(within(dep).getByText("12:54")).toBeInTheDocument() // actual takeoff
    const arr = screen.getByLabelText(/Arrival times/)
    expect(within(arr).getByText("14:10")).toBeInTheDocument() // 12:40 + 01:30
    expect(within(arr).getByText("Estimated")).toBeInTheDocument()
    const bar = await screen.findByRole("progressbar", { name: "Flight progress" })
    expect(Number(bar.getAttribute("aria-valuenow"))).toBeGreaterThan(40)
    expect(screen.getByTestId("flight-progress")).toHaveTextContent(/NM, 00:\d\d ago/)
    expect(screen.getByTestId("flight-progress")).toHaveTextContent(/NM, in 00:\d\d/)
  })

  it("shows the actual arrival once the landing has happened", async () => {
    renderCard({ time: 48000, extras: { loadMedia: false, movements: { takeoff: { time: 46440 }, landing: { time: 47400 } } } })
    const arr = screen.getByLabelText(/Arrival times/)
    expect(within(arr).getByText("Actual")).toBeInTheDocument()
    expect(within(arr).getByText("13:10")).toBeInTheDocument()
    expect(await screen.findByTestId("flight-progress")).toHaveTextContent(/Landed 00:10 ago/)
  })

  it("keeps metrics, the filed route and hold info", () => {
    renderCard({ extras: { loadMedia: false, hold: { fix: "LANGO", column: "holding", eat: "1315" } } })
    expect(screen.getByText("FL360")).toBeInTheDocument()
    expect(screen.getByText("400 kt")).toBeInTheDocument()
    expect(screen.getByText("1234")).toBeInTheDocument()
    expect(screen.getByText("DCT")).toBeInTheDocument()
    expect(screen.getByTestId("hold-info")).toHaveTextContent(/LANGO.*Holding.*EAT 1315/)
  })

  it("explains a missing report", () => {
    renderCard({ state: null, extras: { loadMedia: false } })
    expect(screen.getByText(/No report at this time/)).toBeInTheDocument()
  })
})
