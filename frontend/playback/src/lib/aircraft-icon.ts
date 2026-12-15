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
const PLANE =
  "M24 2.5C25.6 2.5 26.6 4.6 26.6 8V18L44.5 28.2V31.4L26.6 26.6V37L31.4 40.6V43.4L24 41.2L16.6 43.4V40.6L21.4 37V26.6L3.5 31.4V28.2L21.4 18V8C21.4 4.6 22.4 2.5 24 2.5Z"

/**
 * Renders a north-up airliner silhouette to ImageData for `map.addImage`. Rotation by heading is done by the
 * symbol layer (`icon-rotate`), so one bitmap per colour covers every aircraft.
 * Returns null where canvas is unavailable (unit tests).
 */
export function renderAircraftIcon(fill: string, scale = 2): ImageData | null {
  if (typeof document === "undefined") return null
  const canvas = document.createElement("canvas")
  canvas.width = canvas.height = SIZE * scale
  const ctx = canvas.getContext("2d")
  if (!ctx) return null
  ctx.scale(scale, scale)
  const path = new Path2D(PLANE)
  ctx.lineJoin = "round"
  ctx.lineWidth = 3
  ctx.strokeStyle = AIRCRAFT_OUTLINE
  ctx.stroke(path)
  ctx.fillStyle = fill
  ctx.fill(path)
  return ctx.getImageData(0, 0, SIZE * scale, SIZE * scale)
}
