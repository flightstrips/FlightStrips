import { afterEach, beforeEach, expect, it, vi } from "vitest"
import data from "@/data/aircraft-icons.json"
import { ACCENT, aircraftIconFor, aircraftImage, IMAGE_FILL, provideAircraftImage, recolourSvg, type IconMap } from "./aircraft-icon"

const files = import.meta.glob<string>("../assets/aircraft/*.svg", { query: "?raw", import: "default", eager: true })

it("matches filed types to their own icon, a related one or none", () => {
  expect(aircraftIconFor("A320")).toBe("a320")
  expect(aircraftIconFor(" b738 ")).toBe("b738")
  expect(aircraftIconFor("A21N")).toBe("a321")
  expect(aircraftIconFor("AT76")).toBe("at7x")
  expect(aircraftIconFor("P28A")).toBe("p28x")
  expect(aircraftIconFor("EC35")).toBe("ec45")
  expect(aircraftIconFor("PA32")).toBe("p28x")
  expect(aircraftIconFor("C700")).toBe("c700")
  for (const unknown of [undefined, "", "ZZZZ", "constructor"]) expect(aircraftIconFor(unknown)).toBe("")
})

it("names the image by selection, sector state and type, always one the map can be given", () => {
  expect(aircraftImage("B738", "", false)).toBe("aircraft:b738")
  expect(aircraftImage("B738", "assumed", false)).toBe("aircraft-assumed:b738")
  expect(aircraftImage("B738", "assumed", true)).toBe("aircraft-selected:b738")
  expect(aircraftImage(undefined, "concerned", false)).toBe("aircraft-concerned")
  for (const state of ["", "unconcerned", "concerned", "assumed", "transferred"] as const)
    expect(IMAGE_FILL).toHaveProperty(aircraftImage("ZZZZ", state, false))
})

it("has a recolourable file for every icon and an icon for every alias", () => {
  expect(Object.keys(files)).toHaveLength(Object.keys(data.icons).length)
  for (const icon of Object.keys(data.icons)) {
    const svg = recolourSvg(files[`../assets/aircraft/${icon}.svg`], ACCENT)
    expect(svg, icon).toContain(`"${ACCENT}"`)
    expect(svg, icon).not.toMatch(/"(white|black)"/)
  }
  for (const target of Object.values(data.aliases)) expect(data.icons).toHaveProperty(target)
})

it("draws larger types larger, within the readable range", () => {
  const longest = (icon: keyof typeof data.icons) => Math.max(...data.icons[icon])
  expect(longest("c172")).toBeLessThan(longest("a320"))
  expect(longest("a320")).toBeLessThan(longest("b77w"))
  for (const size of Object.values(data.icons)) {
    expect(Math.max(...size)).toBeGreaterThanOrEqual(38)
    expect(Math.max(...size)).toBeLessThanOrEqual(66)
  }
})

class FakeMap implements IconMap {
  images = new Map<string, ImageData>()
  hasImage = (id: string) => this.images.has(id)
  addImage = vi.fn((id: string, image: ImageData) => void this.images.set(id, image))
  updateImage = vi.fn((id: string, image: ImageData) => void this.images.set(id, image))
  triggerRepaint = vi.fn()
}
const flush = () => new Promise((resolve) => setTimeout(resolve))
const loaded = {} as ImageData

beforeEach(() => {
  vi.stubGlobal("Path2D", class {})
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    scale: vi.fn(), stroke: vi.fn(), fill: vi.fn(), drawImage: vi.fn(),
    getImageData: (_x: number, _y: number, width: number, height: number) => ({ width, height }),
  } as never)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it("shows the silhouette at once in the icon's size, then the icon in the requested colour", async () => {
  const map = new FakeMap()
  const renderIcon = vi.fn(async () => loaded)
  provideAircraftImage(map, "aircraft-assumed:b738", () => true, renderIcon)
  const side = Math.max(...data.icons.b738) * 2
  expect(map.images.get("aircraft-assumed:b738")).toEqual({ width: side, height: side })
  expect(renderIcon).toHaveBeenCalledWith("b738", IMAGE_FILL["aircraft-assumed"])
  await flush()
  expect(map.images.get("aircraft-assumed:b738")).toBe(loaded)
  expect(map.triggerRepaint).toHaveBeenCalledOnce()
})

it("keeps the silhouette when the icon fails, and leaves a removed map alone", async () => {
  vi.spyOn(console, "warn").mockImplementation(() => {})
  const map = new FakeMap()
  provideAircraftImage(map, "aircraft:b738", () => true, () => Promise.reject(new Error("offline")))
  provideAircraftImage(map, "aircraft:a320", () => false, async () => loaded)
  await flush()
  expect(map.images.size).toBe(2)
  expect(map.updateImage).not.toHaveBeenCalled()
})

it("downloads an icon once for all its colours, and again after a failure", async () => {
  vi.spyOn(console, "warn").mockImplementation(() => {})
  vi.stubGlobal("Image", class { src = ""; decode = async () => {} })
  URL.createObjectURL = vi.fn(() => "blob:x")
  URL.revokeObjectURL = vi.fn()
  const fetched = vi.fn().mockResolvedValueOnce({ ok: false, status: 500 }).mockResolvedValue({ ok: true, text: async () => '<svg fill="white"/>' })
  vi.stubGlobal("fetch", fetched)
  const map = new FakeMap()
  for (const [i, id] of ["aircraft:e190", "aircraft-assumed:e190", "aircraft-selected:e190"].entries()) {
    provideAircraftImage(map, id, () => true)
    await flush()
    expect(map.updateImage).toHaveBeenCalledTimes(i)
  }
  expect(fetched).toHaveBeenCalledTimes(2)
  expect(URL.revokeObjectURL).toHaveBeenCalledTimes(2)
})

it("supplies the untyped silhouette and ignores images that are not aircraft", () => {
  const map = new FakeMap()
  const renderIcon = vi.fn(async () => loaded)
  provideAircraftImage(map, "aircraft-selected", () => true, renderIcon)
  provideAircraftImage(map, "townspot", () => true, renderIcon)
  expect([...map.images.keys()]).toEqual(["aircraft-selected"])
  expect(renderIcon).not.toHaveBeenCalled()
})
