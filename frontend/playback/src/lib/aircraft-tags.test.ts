import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { loadAirlines } from "./aircraft-data"
import { AircraftTags, leaderSegment } from "./aircraft-tags"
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
  let panEnabled = true
  const dragPan = {
    isEnabled: () => panEnabled,
    disable: vi.fn(() => (panEnabled = false)),
    enable: vi.fn(() => (panEnabled = true)),
  }
  const map = {
    dragPan,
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
    tags, layer, container, dragPan, render: () => events.get("render")?.(),
    setPanEnabled: (value: boolean) => (panEnabled = value),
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

  it("joins the extended label to its selection ring as before", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([{ ...report, lon: 14 }], "a").features)
    view.render()
    // Symbol at 200,100; padded box from 240,75: a level line from the ring (19 px out) to the box, at the symbol height.
    const leader = view.tag("a").querySelector<HTMLElement>(".aircraft-tag__leader")!
    expect(leader).not.toHaveAttribute("hidden")
    expect([leader.style.left, leader.style.top, leader.style.width, leader.style.transform]).toEqual(["-21px", "25px", "21px", ""])

    view.tags.setPoints(buildPointCollection([{ ...report, lon: 14 }], null).features)
    view.render()
    expect(leader).toHaveAttribute("hidden")
    view.tags.remove()
  })
})

/** A pointer event as the browser sends it (jsdom has no PointerEvent constructor everywhere). */
function pointer(type: string, x: number, y: number, init: MouseEventInit & { pointerId?: number } = {}) {
  const event = new MouseEvent(type, { bubbles: true, clientX: x, clientY: y, button: 0, ...init })
  const pointerId = init.pointerId ?? 1
  Object.defineProperties(event, { pointerId: { value: pointerId }, isPrimary: { value: pointerId === 1 } })
  return event
}

describe("leader segment", () => {
  const box = { left: 100, top: 100, right: 160, bottom: 130 }
  it("runs from the ring to the nearest point of the box, in any direction", () => {
    // Left of the box, level with it.
    expect(leaderSegment(50, 110, box, 10)).toEqual({ x: 60, y: 110, length: 40, angle: 0 })
    // Right of it: the line points west.
    expect(leaderSegment(200, 120, box, 10)).toEqual({ x: 190, y: 120, length: 30, angle: Math.PI })
    // Below it: north. Above it: south.
    expect(leaderSegment(130, 180, box, 10)).toMatchObject({ x: 130, y: 170, length: 40, angle: -Math.PI / 2 })
    expect(leaderSegment(130, 50, box, 10)).toMatchObject({ x: 130, y: 60, length: 40, angle: Math.PI / 2 })
    // Diagonal: towards the corner.
    const corner = leaderSegment(70, 60, box, 10)!
    expect(corner.angle).toBeCloseTo(Math.atan2(40, 30))
    expect(corner.length).toBeCloseTo(40)
  })

  it("leaves the line out when the box is against the symbol", () => {
    expect(leaderSegment(130, 115, box, 10)).toBeUndefined()
    expect(leaderSegment(87, 110, box, 10)).toBeUndefined()
    expect(leaderSegment(86, 110, box, 10)).toBeDefined()
  })
})

describe("moving aircraft labels", () => {
  const at = (lon: number, lat = 55) => ({ ...report, lon, lat })
  const style = (element: HTMLElement) => [element.style.left, element.style.top]

  function drag(view: ReturnType<typeof setup>, from: [number, number], to: [number, number]) {
    view.tag("a").querySelector(".aircraft-tag__callsign")!.dispatchEvent(pointer("pointerdown", ...from))
    window.dispatchEvent(pointer("pointermove", ...to))
    view.render()
    window.dispatchEvent(pointer("pointerup", ...to))
  }

  it("keeps a dragged label at its offset from the aircraft as it moves and zooms", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14)], "a").features)
    view.render()
    const tag = view.tag("a")
    expect(style(tag)).toEqual(["246px", "78px"])

    tag.querySelector(".aircraft-tag__callsign")!.dispatchEvent(pointer("pointerdown", 250, 85))
    // The map must not pan under a held label.
    expect(view.dragPan.disable).toHaveBeenCalledOnce()
    window.dispatchEvent(pointer("pointermove", 100, 85))
    view.render()
    expect(tag).toHaveAttribute("data-dragging")
    expect(style(tag)).toEqual(["96px", "78px"])
    window.dispatchEvent(pointer("pointerup", 100, 85))
    expect(view.dragPan.enable).toHaveBeenCalledOnce()
    expect(tag).not.toHaveAttribute("data-dragging")
    expect(view.tags.hasMovedLabels()).toBe(true)
    // The click that ends the drag is not a selection; the next one is.
    expect(view.tags.consumeDragClick()).toBe(true)
    expect(view.tags.consumeDragClick()).toBe(false)

    // Now left of the symbol (200,100): the leader points west from the ring to the right edge of the box (padded, 90..160).
    const leader = tag.querySelector<HTMLElement>(".aircraft-tag__leader")!
    expect([leader.style.left, leader.style.top, leader.style.width, leader.style.transform])
      .toEqual(["91px", "25px", "21px", "rotate(180deg)"])

    // The aircraft moves: the label stays to its left.
    view.tags.setPoints(buildPointCollection([at(15, 55.5)], "a").features)
    view.render()
    expect(style(tag)).toEqual(["146px", "103px"])
    view.zoomTo(10)
    view.render()
    expect(style(tag)).toEqual(["146px", "103px"])

    // Deselected, the standard label keeps the offset and its own leader to the symbol.
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    expect(tag).not.toHaveAttribute("data-extended")
    expect(style(tag)).toEqual(["96px", "78px"])
    expect(leader).not.toHaveAttribute("hidden")
    expect([leader.style.left, leader.style.top, leader.style.width]).toEqual(["94px", "22px", "24px"])
    view.tags.remove()
  })

  it("keeps a moved label while its aircraft is just off the map", () => {
    const view = setup()
    view.tags.configure("callsign", false)
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    drag(view, [220, 95], [70, 95])
    expect(style(view.tag("a"))).toEqual(["67px", "92px"])
    // Symbol at x=510, past the 500 px wide map: its label, moved 150 px left, is still on it.
    view.tags.setPoints(buildPointCollection([at(20.2)], null).features)
    view.render()
    expect(view.tag("a")).toHaveAttribute("data-visible")
    expect(style(view.tag("a"))).toEqual(["377px", "92px"])
    view.tags.remove()
  })

  it("selects on a plain click and never drags on a modifier click", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    const tag = view.tag("a")
    // Less than the click tolerance: a click, not a move.
    drag(view, [220, 95], [222, 96])
    expect(view.tags.hasMovedLabels()).toBe(false)
    expect(view.tags.consumeDragClick()).toBe(false)
    expect(view.dragPan.enable).toHaveBeenCalledOnce()
    expect(style(tag)).toEqual(["217px", "92px"])

    // Ctrl/Shift-click toggles separation: the map keeps its own handling.
    tag.dispatchEvent(pointer("pointerdown", 220, 95, { shiftKey: true }))
    window.dispatchEvent(pointer("pointermove", 100, 95))
    view.render()
    expect(view.dragPan.disable).toHaveBeenCalledOnce()
    expect(style(tag)).toEqual(["217px", "92px"])
    expect(view.tags.hasMovedLabels()).toBe(false)
    view.tags.remove()
  })

  it("puts moved labels back where they started", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    drag(view, [220, 95], [170, 20])
    const tag = view.tag("a")
    expect(style(tag)).toEqual(["167px", "17px"])
    // Above the symbol: the leader points north.
    expect(tag.querySelector<HTMLElement>(".aircraft-tag__leader")!.style.transform).toBe("rotate(-90deg)")

    // Out of view and back: still moved.
    view.tags.setPoints([])
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    expect(style(view.tag("a"))).toEqual(["167px", "17px"])

    view.tags.resetLabelPositions()
    view.render()
    expect(view.tags.hasMovedLabels()).toBe(false)
    expect(style(view.tag("a"))).toEqual(["217px", "92px"])
    expect(view.tag("a").querySelector(".aircraft-tag__leader")).toHaveAttribute("hidden")
    view.tags.remove()
  })

  it("keeps the drag click until the next press, and ends a drag that is cancelled or loses its aircraft", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()

    // A touch drag: the browser may synthesise its click later, so the flag outlives the release until a new press.
    drag(view, [220, 95], [180, 95])
    view.container.dispatchEvent(pointer("pointerdown", 10, 10))
    expect(view.tags.consumeDragClick()).toBe(false)
    drag(view, [180, 95], [150, 95])
    expect(view.tags.consumeDragClick()).toBe(true)

    // Cancelled by the browser mid-drag: the map pans again and the drag stops following the pointer.
    view.tag("a").dispatchEvent(pointer("pointerdown", 150, 95))
    window.dispatchEvent(pointer("pointermove", 120, 95))
    expect(view.tags.isDragging()).toBe(true)
    window.dispatchEvent(new Event("pointercancel"))
    expect(view.tags.isDragging()).toBe(false)
    expect(view.dragPan.enable).toHaveBeenCalledTimes(3)
    window.dispatchEvent(pointer("pointermove", 20, 95))
    view.render()
    expect(style(view.tag("a"))).toEqual(["117px", "92px"])

    // Another gesture (the distance ruler) takes the press.
    view.tag("a").dispatchEvent(pointer("pointerdown", 120, 95))
    view.tags.cancelDrag()
    expect(view.dragPan.enable).toHaveBeenCalledTimes(4)
    window.dispatchEvent(pointer("pointermove", 20, 95))
    expect(view.tags.isDragging()).toBe(false)

    // The aircraft leaves the picture mid-drag.
    view.tag("a").dispatchEvent(pointer("pointerdown", 120, 95))
    window.dispatchEvent(pointer("pointermove", 100, 95))
    view.tags.setPoints([])
    expect(view.tags.isDragging()).toBe(false)
    expect(view.dragPan.enable).toHaveBeenCalledTimes(5)
    view.tags.remove()
  })

  it("leaves map panning off after a drag when something else had turned it off", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    view.setPanEnabled(false)
    drag(view, [220, 95], [180, 95])
    expect(view.tags.hasMovedLabels()).toBe(true)
    expect(view.dragPan.disable).not.toHaveBeenCalled()
    expect(view.dragPan.enable).not.toHaveBeenCalled()
    view.tags.remove()
  })

  it("puts the label back when a second finger turns the drag into a pinch, and ignores the click when its aircraft leaves", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14)], null).features)
    view.render()
    view.tag("a").dispatchEvent(pointer("pointerdown", 220, 95))
    window.dispatchEvent(pointer("pointermove", 180, 95))
    view.render()
    expect(style(view.tag("a"))).toEqual(["177px", "92px"])
    view.container.dispatchEvent(pointer("pointerdown", 300, 300, { pointerId: 2 }))
    view.render()
    expect(view.tags.isDragging()).toBe(false)
    expect(view.tags.hasMovedLabels()).toBe(false)
    expect(style(view.tag("a"))).toEqual(["217px", "92px"])

    // A second finger before the label has moved at all: nothing to put back, and that finger on a label starts nothing.
    view.tag("a").dispatchEvent(pointer("pointerdown", 220, 95))
    view.tag("a").dispatchEvent(pointer("pointerdown", 230, 95, { pointerId: 2 }))
    window.dispatchEvent(pointer("pointermove", 100, 95, { pointerId: 2 }))
    view.render()
    expect(view.tags.isDragging()).toBe(false)
    expect(view.tags.hasMovedLabels()).toBe(false)
    expect(style(view.tag("a"))).toEqual(["217px", "92px"])

    // An already moved label goes back to its moved place, not the default.
    drag(view, [220, 95], [180, 95])
    view.tag("a").dispatchEvent(pointer("pointerdown", 180, 95))
    window.dispatchEvent(pointer("pointermove", 100, 95))
    view.container.dispatchEvent(pointer("pointerdown", 300, 300, { pointerId: 2 }))
    view.render()
    expect(style(view.tag("a"))).toEqual(["177px", "92px"])

    // The aircraft leaves mid-drag: the release's click is not a selection.
    view.tag("a").dispatchEvent(pointer("pointerdown", 180, 95))
    window.dispatchEvent(pointer("pointermove", 150, 95))
    view.tags.setPoints([])
    expect(view.tags.consumeDragClick()).toBe(true)
    view.tags.remove()
  })

  it("lays the labels out again when a drag ends, so the selected label comes back while paused", () => {
    const view = setup()
    view.tags.configure("full", false)
    view.tags.setPoints(buildPointCollection([at(14), { ...at(16), trackId: "b", callsign: "SAS123" }], "b").features)
    view.render()
    expect(view.tag("b")).toHaveAttribute("data-visible")
    // Drag a's label onto b's extended label (346,78): while held, the dragged label wins.
    view.tag("a").dispatchEvent(pointer("pointerdown", 220, 95))
    window.dispatchEvent(pointer("pointermove", 350, 90))
    view.render()
    expect(view.tag("a")).toHaveAttribute("data-visible")
    expect(view.tag("b")).not.toHaveAttribute("data-visible")
    // Released with nothing else changing: the selected label wins again on the next frame.
    window.dispatchEvent(pointer("pointerup", 350, 90))
    view.render()
    expect(view.tag("b")).toHaveAttribute("data-visible")
    expect(view.tag("a")).not.toHaveAttribute("data-visible")
    view.tags.remove()
  })

  it("carries moved labels to new track ids when a live recording renumbers its tracks", () => {
    const view = setup()
    view.tags.configure("callsign", false)
    const b = { ...at(16, 56), trackId: "b", callsign: "SAS123" }
    view.tags.setPoints(buildPointCollection([at(14), b], null).features)
    view.render()
    drag(view, [220, 95], [180, 95])
    view.tag("b").dispatchEvent(pointer("pointerdown", 320, 145))
    window.dispatchEvent(pointer("pointermove", 320, 185))
    window.dispatchEvent(pointer("pointerup", 320, 185))

    // "a" becomes "a2"; "b" keeps its id and its place.
    view.tags.carryLabelPositions((id) => (id === "a" ? "a2" : id))
    view.tags.setPoints(buildPointCollection([{ ...at(14), trackId: "a2" }, b], null).features)
    view.render()
    expect(style(view.tag("a2"))).toEqual(["177px", "92px"])
    expect(style(view.tag("b"))).toEqual(["317px", "182px"])

    // Two ids landing on one track: the one that kept its id keeps its position, and a2's is gone with its id.
    view.tags.carryLabelPositions((id) => (id === "a2" ? "b" : id))
    view.render()
    expect(style(view.tag("b"))).toEqual(["317px", "182px"])
    expect(style(view.tag("a2"))).toEqual(["217px", "92px"])
    expect(view.tags.hasMovedLabels()).toBe(true)

    // Gone from the session: the position goes too.
    view.tags.carryLabelPositions(() => null)
    expect(view.tags.hasMovedLabels()).toBe(false)

    // Renumbered while being dragged: the drag ends and its release is not a selection.
    view.render()
    view.tag("b").dispatchEvent(pointer("pointerdown", 320, 145))
    window.dispatchEvent(pointer("pointermove", 360, 185))
    view.tags.carryLabelPositions((id) => (id === "b" ? "b2" : id))
    expect(view.tags.isDragging()).toBe(false)
    expect(view.tags.consumeDragClick()).toBe(true)
    view.tags.remove()
  })
})