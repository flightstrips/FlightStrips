import { fireEvent, render } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { readMapConfig } from "@/lib/config"
import { PlaybackEngine } from "@/lib/playback-engine"
import { TrafficController } from "@/lib/traffic-controller"
import { MapView } from "./MapView"

const handlers = new Map<string, (event: unknown) => void>()
const query = vi.fn()
const surface = document.createElement("div")
const canvas = document.createElement("canvas")
surface.append(canvas)

vi.mock("maplibre-gl", () => ({
  setWorkerUrl: vi.fn(),
  Map: class {
    on = (name: string, handler: (event: unknown) => void) => handlers.set(name, handler)
    once = vi.fn()
    off = vi.fn()
    remove = vi.fn()
    getCanvas = () => canvas
    getCanvasContainer = () => surface
    getRenderWorldCopies = () => false
    project = ([lon, lat]: number[]) => ({ x: lon * 10, y: lat * 10 })
    getLayer = () => true
    isStyleLoaded = () => false
    queryRenderedFeatures = query
    touchZoomRotate = { disableRotation: vi.fn() }
  },
}))

it.each(["start", "end"] as const)("captures the %s handle before map pan without replacing its partner", (key) => {
  const engine = new PlaybackEngine()
  const controller = new TrafficController(engine)
  controller.states = [{ trackId: "first", callsign: "ABC", lat: 55, lon: 18, altitude: 5000, speed: 220, heading: 90, squawk: "1234", trail: [] }]
  const ruler = { start: { lon: 12, lat: 55 }, end: { trackId: "first" } }
  const change = vi.fn()
  const pan = vi.fn()
  const select = vi.fn()
  surface.addEventListener("mousedown", pan)
  surface.addEventListener("touchstart", pan)
  const view = render(<MapView config={readMapConfig({})} controller={controller} ruler={ruler} onRulerChange={change}
    selectedId={null} followId={null} labels="off" loadMedia={false} sessionBounds={null}
    onSelect={select} onFollowBroken={vi.fn()} onIssue={vi.fn()} />)
  const event = {
    originalEvent: new MouseEvent("mousemove"),
    point: { x: 140, y: 560 }, lngLat: { wrap: () => ({ lng: 14, lat: 56 }) },
  }
  fireEvent.mouseDown(canvas, { clientX: 50, clientY: 50 })
  expect(pan).toHaveBeenCalledOnce()
  fireEvent.mouseDown(canvas, { clientX: key === "start" ? 128 : 172, clientY: 550 })
  expect(pan).toHaveBeenCalledOnce()
  expect(canvas.style.cursor).toBe("grabbing")
  handlers.get("mousemove")!(event)
  expect(change).toHaveBeenCalledWith({ ...ruler, [key]: { lon: 14, lat: 56 } })
  query.mockReturnValueOnce([{ properties: { id: "second" } }])
  handlers.get("mouseup")!(event)
  expect(change).toHaveBeenLastCalledWith({ ...ruler, [key]: { trackId: "second" } })
  handlers.get("click")!(event)
  expect(select).not.toHaveBeenCalled()
  fireEvent.touchStart(canvas, { touches: [{ clientX: 120, clientY: 570 }] })
  expect(pan).toHaveBeenCalledOnce()
  handlers.get("touchmove")!(event)
  expect(change).toHaveBeenLastCalledWith({ ...ruler, start: { lon: 14, lat: 56 } })
  handlers.get("touchcancel")!(event)
  view.unmount()
  fireEvent.mouseDown(canvas, { clientX: 120, clientY: 550 })
  expect(pan).toHaveBeenCalledTimes(2)
  surface.removeEventListener("mousedown", pan)
  surface.removeEventListener("touchstart", pan)
  controller.dispose()
  engine.dispose()
})
