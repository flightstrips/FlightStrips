import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { loadAirlines } from "./aircraft-data"
import { AircraftTags } from "./aircraft-tags"
import type { AircraftState } from "./core-types"
import { buildPointCollection } from "./geo"

vi.mock("./aircraft-data", async (importOriginal) => ({
  ...await importOriginal<typeof import("./aircraft-data")>(),
  loadAirlines: vi.fn().mockResolvedValue({ DLH: ["LH", "Lufthansa", "LUFTHANSA"] }),
}))

const report: AircraftState = {
  trackId: "a", callsign: "DLH123", lat: 55, lon: 12, heading: 90, altitude: 10000, speed: 250, trail: [],
}

beforeEach(() => {
  // jsdom has no layout engine. Give the tags a footprint for collision tests.
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(70)
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(30)
})
afterEach(() => vi.restoreAllMocks())

function setup() {
  const container = document.createElement("div")
  const events = new Map<string, () => void>()
  let zoom = 9
  const map = {
    getCanvasContainer: () => container,
    getCenter: () => ({ lng: 12 }),
    getRenderWorldCopies: () => true,
    getZoom: () => zoom,
    project: ([lon, lat]: [number, number]) => ({ x: 100 + (lon - 12) * 50, y: 100 + (lat - 55) * 50 }),
    on: (event: string, draw: () => void) => events.set(event, draw),
    off: (event: string) => events.delete(event),
    triggerRepaint: vi.fn(),
  } as unknown as ConstructorParameters<typeof AircraftTags>[0]
  const tags = new AircraftTags(map)
  const layer = container.firstElementChild as HTMLElement
  Object.defineProperties(layer, { clientWidth: { value: 500 }, clientHeight: { value: 400 } })
  return {
    tags, layer, render: () => events.get("render")?.(),
    tag: (id: string) => layer.querySelector<HTMLElement>(`[data-aircraft-tag="${id}"]`)!,
    zoomTo: (value: number) => {
      zoom = value
      events.get("move")?.()
    },
  }
}

describe("aircraft map tags", () => {
  it("keeps the same tag and text nodes when telemetry or position changes", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([report], null).features)
    view.render()
    const tag = view.tag("a")
    const [callsign, level, speed] = ["callsign", "level", "speed"].map((name) => tag.querySelector(`.aircraft-tag__${name}`)!.firstChild)
    expect([callsign?.textContent, level?.textContent, speed?.textContent]).toEqual(["DLH123", "100", "250"])

    view.tags.setPoints(buildPointCollection([{ ...report, lon: 13, altitude: 11800, speed: 275 }], null).features)
    view.render()
    expect(view.tag("a")).toBe(tag)
    expect(tag.querySelector(".aircraft-tag__callsign")!.firstChild).toBe(callsign)
    expect(tag.querySelector(".aircraft-tag__level")!.firstChild).toBe(level)
    expect(tag.querySelector(".aircraft-tag__speed")!.firstChild).toBe(speed)
    expect([level?.textContent, speed?.textContent]).toEqual(["118", "275"])
    expect(tag.style.left).toBe("167px")
    expect(tag).toHaveAttribute("data-visible")

    view.tags.setPoints([])
    expect(view.layer.children).toHaveLength(0)
    view.tags.remove()
  })

  it("declutters overlapping tags and gives the selected aircraft priority", () => {
    const view = setup()
    view.tags.configure("callsign", false)
    view.tags.setPoints(buildPointCollection(
      [report, { ...report, callsign: "SAS123", trackId: "b" }], "b", { selectedExtra: "SID LANGO2C 22R" },
    ).features)
    view.render()
    expect(view.tag("a")).not.toHaveAttribute("data-visible")
    expect(view.tag("b")).toHaveAttribute("data-visible")
    expect(view.tag("b")).toHaveTextContent("SID LANGO2C 22R")
    expect(view.tag("b").querySelector(".aircraft-tag__telemetry")).toHaveAttribute("hidden")
    view.tags.configure("off", false)
    view.render()
    expect(view.layer.hidden).toBe(true)
    view.tags.remove()
  })

  it("colours the label by sector state and shows only what is assigned", () => {
    const view = setup()
    view.tags.configure("full", false)
    const plain = view.tags
    plain.setPoints(buildPointCollection([report], null).features)
    view.render()
    // No sector states in the recording: nothing is recoloured and no assigned line appears.
    expect(view.tag("a")).not.toHaveAttribute("data-state")
    expect(view.tag("a").querySelector(".aircraft-tag__assigned")).toHaveAttribute("hidden")

    const assumed: AircraftState = {
      ...report, verticalSpeed: 1800,
      control: { state: "assumed", owner: "EKDK_CTR", transfer: "out", peer: "ESMM_2_CTR", heading: 270, speed: 250, clearedLevel: 24000 },
    }
    view.tags.setPoints(buildPointCollection([assumed], null).features)
    view.render()
    const tag = view.tag("a")
    expect(tag).toHaveAttribute("data-state", "assumed")
    expect(tag).toHaveAttribute("data-transfer", "out")
    expect(tag).not.toHaveAttribute("data-extended")
    const visible = (row: string) => Array.from(tag.querySelectorAll(`.aircraft-tag__${row} span:not([hidden])`), (span) => span.textContent)
    expect(visible("telemetry")).toEqual(["100", "↑", "240", "250"])
    expect(visible("assigned")).toEqual(["H270", "S250"])
    expect(tag.querySelector(".aircraft-tag__tracking")).not.toHaveAttribute("hidden")
    expect(tag.querySelector(".aircraft-tag__tracking")).toHaveTextContent("EKDK_CTR > ESMM_2_CTR")

    // A cleared level the aircraft is already at is left out of the standard label.
    view.tags.setPoints(buildPointCollection([{ ...assumed, control: { state: "assumed", clearedLevel: 10000 } }], null).features)
    view.render()
    expect(visible("telemetry")).toEqual(["100", "↑", "250"])
    expect(tag.querySelector(".aircraft-tag__assigned")).toHaveAttribute("hidden")
    expect(tag.querySelector(".aircraft-tag__tracking")).toHaveAttribute("hidden")
    expect(tag).not.toHaveAttribute("data-transfer")
    view.tags.remove()
  })

  it("gives the selected aircraft the extended label with unset fields named", () => {
    const view = setup()
    view.zoomTo(6)
    view.tags.configure("full", false)
    const state: AircraftState = {
      ...report, squawk: "5153",
      flightPlan: { aircraft: "A35K", aircraftRaw: "A35K/H-SDE2E3FGHIRWXY/LB1", destination: "CYVR", cruiseAltitude: "34000" },
      control: { state: "concerned", owner: "EKDK_D_CTR", transfer: "in", peer: "EKDK_D_CTR", direct: "RASVI" },
    }
    view.tags.setPoints(buildPointCollection([state], "a").features)
    view.render()
    const tag = view.tag("a")
    expect(tag).toHaveAttribute("data-extended")
    expect(tag).toHaveAttribute("data-transfer", "in")
    const fields = (row: string) => Array.from(tag.querySelectorAll(`.aircraft-tag__${row} span:not([hidden])`), (span) => span.textContent)
    expect(tag.querySelector(".aircraft-tag__tracking")).toHaveTextContent("EKDK_D_CTR > us")
    expect(fields("header")).toEqual(["DLH123", "A35K H 5153"])
    expect(fields("telemetry")).toEqual(["100", "250", "340", "CYVR"])
    expect(fields("assigned")).toEqual(["CFL", "RASVI", "ASP", "ARC"])
    // The extended label stands off the symbol (projected at x=100) to leave room for its leader line.
    expect(tag.style.left).toBe("146px")
    expect(Array.from(tag.querySelectorAll("[data-unset]"), (span) => span.textContent)).toEqual(["CFL", "ASP", "ARC"])

    // Deselected at this zoom it falls back to the callsign only.
    view.tags.setPoints(buildPointCollection([state], null).features)
    view.render()
    expect(tag).not.toHaveAttribute("data-extended")
    expect(tag.style.left).toBe("117px")
    expect(tag.querySelector(".aircraft-tag__telemetry")).toHaveAttribute("hidden")
    expect(tag.querySelector(".aircraft-tag__assigned")).toHaveAttribute("hidden")
    expect(tag.querySelector(".aircraft-tag__type")).toHaveAttribute("hidden")
    view.tags.remove()
  })

  it("shows the full label of aircraft we have assumed at any zoom and lets it win a collision", () => {
    const view = setup()
    view.zoomTo(5)
    view.tags.configure("full", false)
    const ours: AircraftState = { ...report, trackId: "b", callsign: "SAS123", control: { state: "assumed", owner: "EKDK_CTR", direct: "TUDLO", clearedLevel: 29000 } }
    const theirs: AircraftState = { ...report, control: { state: "unconcerned", owner: "EDWW_CTR", heading: 90 } }
    view.tags.setPoints(buildPointCollection([theirs, ours], null).features)
    view.render()
    const lines = (id: string) => Array.from(view.tag(id).querySelectorAll("div:not([hidden]) > span:not([hidden])"), (span) => span.textContent)
    expect(lines("b")).toEqual(["SAS123", "100", "290", "250", "TUDLO"])
    expect(lines("a")).toEqual(["DLH123"])
    // Same position: the assumed aircraft keeps its label, the other one is decluttered away.
    expect(view.tag("b")).toHaveAttribute("data-visible")
    expect(view.tag("a")).not.toHaveAttribute("data-visible")

    // "Callsign" labels stay callsign-only.
    view.tags.configure("callsign", false)
    view.render()
    expect(lines("b")).toEqual(["SAS123"])
    view.tags.remove()
  })

  it("loads logos only for full tags with media enabled and hides failed logos", async () => {
    const view = setup()
    view.zoomTo(7)
    view.tags.configure("full", true)
    view.tags.setPoints(buildPointCollection([report], null).features)
    view.render()
    expect(loadAirlines).not.toHaveBeenCalled()
    expect(view.tag("a").querySelector(".aircraft-tag__telemetry")).toHaveAttribute("hidden")

    view.zoomTo(9)
    view.render()
    await Promise.resolve()
    view.render()
    const logo = view.tag("a").querySelector("img")!
    expect(logo.src).toBe("https://images.kiwi.com/airlines/64x64/LH.png")
    view.tags.setPoints(buildPointCollection([{ ...report, speed: 265 }], null).features)
    view.render()
    expect(view.tag("a").querySelector("img")).toBe(logo)
    view.tags.configure("full", false)
    view.render()
    expect(view.tag("a").querySelector("img")).toBeNull()
    view.tags.configure("full", true)
    view.render()
    view.tag("a").querySelector("img")!.dispatchEvent(new Event("error"))
    view.render()
    expect(view.tag("a").querySelector("img")).toBeNull()
    expect(view.tag("a")).toHaveTextContent("DLH123")
    view.tags.remove()
  })
})
