import { render } from "@testing-library/react"
import { createRef } from "react"
import { expect, it, vi } from "vitest"
import { readMapConfig } from "@/lib/config"
import { PlaybackEngine } from "@/lib/playback-engine"
import { TrafficController } from "@/lib/traffic-controller"
import { MapView, type MapHandle } from "./MapView"

const handlers = new Map<string, (event: unknown) => void>()
const surface = document.createElement("div")
const canvas = document.createElement("canvas")
surface.append(canvas)

const tags = vi.hoisted(() => ({
  consumeDragClick: vi.fn(() => false),
  hasMovedLabels: vi.fn(() => false),
  resetLabelPositions: vi.fn(),
}))

vi.mock("@/lib/aircraft-tags", () => ({
  AircraftTags: class {
    configure = vi.fn()
    setPoints = vi.fn()
    remove = vi.fn()
    consumeDragClick = tags.consumeDragClick
    hasMovedLabels = tags.hasMovedLabels
    resetLabelPositions = tags.resetLabelPositions
  },
}))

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
    getLayer = () => true
    isStyleLoaded = () => false
    queryRenderedFeatures = () => []
    touchZoomRotate = { disableRotation: vi.fn() }
  },
}))

it("ignores the click that ends a label drag, selects on a plain label click and resets moved labels per session", () => {
  const engine = new PlaybackEngine()
  const controller = new TrafficController(engine)
  const select = vi.fn()
  const ref = createRef<MapHandle>()
  const props = {
    config: readMapConfig({}), controller, selectedId: null, followId: null, labels: "full" as const, loadMedia: false,
    sessionBounds: null, onSelect: select, onFollowBroken: vi.fn(), onIssue: vi.fn(),
  }
  const view = render(<MapView ref={ref} {...props} sessionOpen={1} />)
  tags.resetLabelPositions.mockClear()

  const label = document.createElement("div")
  label.dataset.aircraftTag = "first"
  const click = { type: "click", originalEvent: { target: label }, point: { x: 10, y: 10 } }
  tags.consumeDragClick.mockReturnValueOnce(true)
  handlers.get("click")!(click)
  expect(select).not.toHaveBeenCalled()
  handlers.get("click")!(click)
  expect(select).toHaveBeenCalledWith("first")

  tags.hasMovedLabels.mockReturnValueOnce(true)
  expect(ref.current!.hasMovedLabels()).toBe(true)
  ref.current!.resetLabelPositions()
  expect(tags.resetLabelPositions).toHaveBeenCalledOnce()

  // A growing live recording keeps moved labels; opening another session clears them.
  view.rerender(<MapView ref={ref} {...props} sessionOpen={1} sessionBounds={[[10, 50], [12, 52]]} />)
  expect(tags.resetLabelPositions).toHaveBeenCalledOnce()
  view.rerender(<MapView ref={ref} {...props} sessionOpen={2} sessionBounds={[[10, 50], [12, 52]]} />)
  expect(tags.resetLabelPositions).toHaveBeenCalledTimes(2)

  view.unmount()
  controller.dispose()
  engine.dispose()
})
