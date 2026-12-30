import data from "@/data/aircraft-icons.json"

/** Colours shared by the map layers and CSS accent (see --primary in index.css). */
export const ACCENT = "#22d07a"
export const AIRCRAFT_FILL = "#d5dade"
export const AIRCRAFT_OUTLINE = "#0b0e10"
/** Position symbol per flight sector state (same values as the --sector-* label colours in index.css). */
export const SECTOR_FILL = {
  unconcerned: "#98a3aa",
  concerned: "#a8e89f",
  assumed: "#ffffff",
  transferred: "#8ecbfa",
} as const

const SIZE = 48
const PIXEL_RATIO = 2
const PLANE =
  "M24 2.5C25.6 2.5 26.6 4.6 26.6 8V18L44.5 28.2V31.4L26.6 26.6V37L31.4 40.6V43.4L24 41.2L16.6 43.4V40.6L21.4 37V26.6L3.5 31.4V28.2L21.4 18V8C21.4 4.6 22.4 2.5 24 2.5Z"

const ICONS = data.icons as unknown as Record<string, [width: number, height: number]>
const ALIASES = data.aliases as Record<string, string>
// Separate hashed files, fetched for the types in view only.
const URLS = import.meta.glob<string>("../assets/aircraft/*.svg", { query: "?url&no-inline", import: "default", eager: true })

/** Fill per map image name; a typed icon adds `:<icon>` to the name. */
export const IMAGE_FILL: Readonly<Record<string, string>> = {
  aircraft: AIRCRAFT_FILL,
  ...Object.fromEntries(Object.entries(SECTOR_FILL).map(([state, fill]) => [`aircraft-${state}`, fill])),
  "aircraft-selected": ACCENT,
}

/** VATSIM Radar icon for a filed ICAO type, or "" for the neutral silhouette (no plan, unknown type). */
export function aircraftIconFor(type: string | undefined): string {
  const code = type?.trim().toUpperCase()
  if (!code) return ""
  if (Object.hasOwn(ALIASES, code)) return ALIASES[code]
  const own = code.toLowerCase()
  if (Object.hasOwn(ICONS, own)) return own
  return code.startsWith("P28") ? "p28x" : ""
}

/** Map image for an aircraft: its type's icon, in the selection colour or that of its sector state ("" = neutral). */
export function aircraftImage(type: string | undefined, state: "" | keyof typeof SECTOR_FILL, selected: boolean): string {
  const icon = aircraftIconFor(type)
  const base = selected ? "aircraft-selected" : state ? `aircraft-${state}` : "aircraft"
  return icon ? `${base}:${icon}` : base
}

function render(side: number, draw: (ctx: CanvasRenderingContext2D) => void): ImageData | null {
  if (typeof document === "undefined") return null
  const canvas = document.createElement("canvas")
  canvas.width = canvas.height = side * PIXEL_RATIO
  const ctx = canvas.getContext("2d")
  if (!ctx) return null
  ctx.scale(PIXEL_RATIO, PIXEL_RATIO)
  draw(ctx)
  return ctx.getImageData(0, 0, canvas.width, canvas.height)
}

/**
 * Renders the neutral north-up airliner silhouette, filling a square of the given side. Rotation by heading is done by the
 * symbol layer (`icon-rotate`), so one bitmap per colour covers every heading.
 * Returns null where canvas is unavailable (unit tests).
 */
export function renderSilhouette(fill: string, side = SIZE): ImageData | null {
  return render(side, (ctx) => {
    ctx.scale(side / SIZE, side / SIZE)
    const path = new Path2D(PLANE)
    ctx.lineJoin = "round"
    ctx.lineWidth = 3
    ctx.strokeStyle = AIRCRAFT_OUTLINE
    ctx.stroke(path)
    ctx.fillStyle = fill
    ctx.fill(path)
  })
}

/** The icons are drawn in white with black details. */
export const recolourSvg = (svg: string, fill: string): string =>
  svg.replaceAll('"white"', `"${fill}"`).replaceAll('"black"', `"${AIRCRAFT_OUTLINE}"`)

/** Downloaded icons, shared by their colours. A failed download is dropped so another colour tries again. */
const svgs = new Map<string, Promise<string>>()

function loadSvg(icon: string): Promise<string> {
  let svg = svgs.get(icon)
  if (!svg) {
    svg = fetch(URLS[`../assets/aircraft/${icon}.svg`]).then((response) => {
      if (!response.ok) throw new Error(`HTTP ${response.status}`)
      return response.text()
    })
    svgs.set(icon, svg)
    svg.catch(() => svgs.delete(icon))
  }
  return svg
}

async function renderTypeIcon(icon: string, fill: string): Promise<ImageData | null> {
  const url = URL.createObjectURL(new Blob([recolourSvg(await loadSvg(icon), fill)], { type: "image/svg+xml" }))
  try {
    const image = new Image()
    image.src = url
    await image.decode()
    const [width, height] = ICONS[icon]
    const side = Math.max(width, height)
    return render(side, (ctx) => ctx.drawImage(image, (side - width) / 2, (side - height) / 2, width, height))
  } finally {
    URL.revokeObjectURL(url)
  }
}

/** The part of the MapLibre map used here. */
export interface IconMap {
  hasImage(id: string): boolean
  addImage(id: string, image: ImageData, options: { pixelRatio: number }): unknown
  updateImage(id: string, image: ImageData): unknown
  triggerRepaint(): void
}

/**
 * Adds an aircraft image to the map unless it has it. The silhouette goes in at once, so a slow or failed download never
 * hides an aircraft (or holds up the others); the type's icon replaces it when it has loaded.
 */
export function provideAircraftImage(map: IconMap, id: string, isLive: () => boolean, renderIcon = renderTypeIcon): void {
  const [base, icon] = id.split(":")
  if (!Object.hasOwn(IMAGE_FILL, base) || map.hasImage(id)) return
  const fill = IMAGE_FILL[base]
  const typed = icon !== undefined && Object.hasOwn(ICONS, icon)
  const placeholder = typed ? renderSilhouette(fill, Math.max(...ICONS[icon])) : renderSilhouette(fill)
  if (!placeholder) return
  map.addImage(id, placeholder, { pixelRatio: PIXEL_RATIO })
  if (!typed) return
  renderIcon(icon, fill)
    .then((image) => {
      if (!image || !isLive() || !map.hasImage(id)) return
      map.updateImage(id, image)
      // updateImage does not draw a frame itself, so an idle map (playback paused) would keep the silhouette.
      map.triggerRepaint()
    })
    .catch((error: unknown) => console.warn(`Could not load the ${icon} aircraft icon`, error))
}
