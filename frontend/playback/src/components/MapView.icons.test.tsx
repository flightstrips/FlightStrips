import { act, render } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { readMapConfig } from "@/lib/config"
import { PlaybackEngine } from "@/lib/playback-engine"
import { TrafficController } from "@/lib/traffic-controller"
import { MapView } from "./MapView"

const fake = vi.hoisted(() => ({
  handlers: new Map<string, () => void>(),
  images: new Set<string>(),
  /** Images missing when traffic was handed to the map. */
  missing: [] as string[],
  drawn: [] as string[],
}))

vi.mock("@/lib/aircraft-tags", () => ({
  AircraftTags: class {
    configure = vi.fn()
    setPoints = vi.fn()
    remove = vi.fn()
    resetLabelPositions = vi.fn()
  },
}))

vi.mock("maplibre-gl", () => {
  const canvas = document.createElement("canvas")
  const surface = document.createElement("div")
  const sources = new Map<string, unknown>()
  const map: Record<string, unknown> = {
    on: (name: string, handler: () => void) => fake.handlers.set(name, handler),
    getCanvas: () => canvas,
    getCanvasContainer: () => surface,
    getLayer: () => true,
    hasImage: (id: string) => fake.images.has(id),
    addImage: (id: string) => fake.images.add(id),
    getSource: (id: string) => sources.get(id),
    addSource: (id: string) => sources.set(id, {
      setData: (data: { features: { properties: { image: string } }[] }) => {
        if (id !== "aircraft") return
        fake.drawn = data.features.map((f) => f.properties.image)
        fake.missing.push(...fake.drawn.filter((image) => !fake.images.has(image)))
      },
    }),
    touchZoomRotate: { disableRotation: vi.fn() },
  }
  return {
    setWorkerUrl: vi.fn(),
    Map: function () {
      return new Proxy(map, { get: (target, key: string) => target[key] ?? (() => undefined) })
    },
  }
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it("gives the map every aircraft image before the traffic that uses it, also after a style reload", () => {
  vi.stubGlobal("Path2D", class {})
  vi.stubGlobal("fetch", () => new Promise(() => {}))
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({ scale: vi.fn(), stroke: vi.fn(), fill: vi.fn(), getImageData: () => ({}) } as never)
  const engine = new PlaybackEngine()
  const controller = new TrafficController(engine)
  const base = { lat: 55, lon: 12, altitude: 5000, speed: 220, heading: 90, trail: [] }
  controller.states = [
    { ...base, trackId: "a", callsign: "A", flightPlan: { aircraft: "B738" }, control: { state: "assumed" } },
    { ...base, trackId: "b", callsign: "B" },
  ] as never
  const props = {
    config: readMapConfig({}), controller, followId: null, labels: "off" as const, loadMedia: false,
    sessionBounds: null, onSelect: vi.fn(), onFollowBroken: vi.fn(), onIssue: vi.fn(),
  }
  const view = render(<MapView {...props} selectedId={null} />)
  act(() => fake.handlers.get("style.load")!())
  expect(fake.drawn).toEqual(["aircraft-assumed:b738", "aircraft"])
  view.rerender(<MapView {...props} selectedId="a" />)
  expect(fake.drawn).toEqual(["aircraft-selected:b738", "aircraft"])
  fake.images.clear()
  act(() => fake.handlers.get("style.load")!())
  expect(fake.drawn).toEqual(["aircraft-selected:b738", "aircraft"])
  expect(fake.missing).toEqual([])
  view.unmount()
  controller.dispose()
  engine.dispose()
})
