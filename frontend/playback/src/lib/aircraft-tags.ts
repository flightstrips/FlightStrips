import type { Map as MapLibreMap } from "maplibre-gl"
import { airlineLogoUrl, loadAirlines, type AirlineTable } from "./aircraft-data"
import { airlinePrefix } from "./aircraft-info"
import type { PointFeature } from "./geo"
import type { LabelMode } from "./settings"

type TagMap = Pick<
  MapLibreMap,
  "getCanvasContainer" | "getCenter" | "getRenderWorldCopies" | "getZoom" | "project" | "on" | "off" | "triggerRepaint"
>

const FULL_TAG_ZOOM = 8
const TAG_OFFSET_X = 17
const TAG_OFFSET_Y = 8
/** The extended label stands off the position symbol, joined to it by a leader line (see `.aircraft-tag[data-extended]`). */
const EXTENDED_OFFSET_X = 46
const EXTENDED_OFFSET_Y = 22
/** Radius of the selection ring the leader starts from, and the extended label's box padding (index.css). */
const SELECTION_RING_PX = 19
const EXTENDED_PAD_X = 6
const EXTENDED_PAD_Y = 3
const COLLISION_PADDING = 3

/** One label item: a span holding a single text node, so updates never rebuild the DOM. */
interface Field {
  element: HTMLSpanElement
  text: Text
}

/**
 * Label layout after the TopSky track label. Standard (unselected; at any zoom for aircraft we have assumed):
 *   CALLSIGN
 *   AFL trend CFL GS            CFL only when it differs from the level
 *   AHDG ASP ARC                only the assigned ones; no line when nothing is assigned
 * Extended (selected), on a backing box joined to the symbol by a leader line, every field present with its name
 * standing in for an unset value:
 *   tracking controller         both ends while a transfer is in progress
 *   CALLSIGN ATYP WTC SSR
 *   AFL trend GS RFL ADES
 *   CFL AHDG ASP ARC
 */
interface Tag {
  element: HTMLDivElement
  tracking: Field
  header: HTMLDivElement
  callsign: Field
  type: Field
  telemetry: HTMLDivElement
  level: Field
  trend: Field
  cfl: Field
  speed: Field
  rfl: Field
  ades: Field
  assigned: HTMLDivElement
  /** Cleared level in the extended label, where it leads the assigned line. */
  cflx: Field
  ahdg: Field
  asp: Field
  arc: Field
  details: HTMLDivElement
  extra: Text
  logo?: HTMLImageElement
}

const TREND_TEXT = { "": "", up: "\u2191", down: "\u2193" } as const

interface TagBox {
  left: number
  top: number
  right: number
  bottom: number
}

function createField(name: string): Field {
  const element = document.createElement("span")
  element.className = `aircraft-tag__${name}`
  const text = document.createTextNode("")
  element.append(text)
  return { element, text }
}

function createRow(name: string, ...children: (Node | Field)[]): HTMLDivElement {
  const row = document.createElement("div")
  row.className = `aircraft-tag__${name}`
  row.append(...children.map((child) => ("element" in child ? child.element : child)))
  return row
}

function createTag(id: string): Tag {
  const element = document.createElement("div")
  element.className = "aircraft-tag"
  element.dataset.aircraftTag = id
  const tracking = createField("tracking")
  const callsign = createField("callsign")
  const type = createField("type")
  const level = createField("level")
  const trend = createField("trend")
  const cfl = createField("cfl")
  const speed = createField("speed")
  const rfl = createField("rfl")
  const ades = createField("ades")
  const cflx = createField("cflx")
  const ahdg = createField("ahdg")
  const asp = createField("asp")
  const arc = createField("arc")
  const extra = document.createTextNode("")
  const header = createRow("header", callsign, type)
  const telemetry = createRow("telemetry", level, trend, cfl, speed, rfl, ades)
  const assigned = createRow("assigned", cflx, ahdg, asp, arc)
  const details = createRow("details", extra)
  element.append(tracking.element, header, telemetry, assigned, details)
  return { element, tracking, header, callsign, type, telemetry, level, trend, cfl, speed, rfl, ades, assigned, cflx, ahdg, asp, arc, details, extra }
}

function updateText(node: Text, value: string) {
  if (node.data !== value) node.data = value
}

function setAttribute(element: HTMLElement, name: string, value: string) {
  if (value) {
    if (element.getAttribute(name) !== value) element.setAttribute(name, value)
  } else if (element.hasAttribute(name)) element.removeAttribute(name)
}

/** Shows `value`; when empty the field is hidden, or shows its `placeholder` name (marked unset) if one is given. */
function setField(field: Field, value: string, placeholder = "") {
  updateText(field.text, value || placeholder)
  field.element.toggleAttribute("hidden", !value && !placeholder)
  field.element.toggleAttribute("data-unset", !value && !!placeholder)
}

function overlaps(a: TagBox, b: TagBox): boolean {
  return a.left < b.right + COLLISION_PADDING && a.right + COLLISION_PADDING > b.left
    && a.top < b.bottom + COLLISION_PADDING && a.bottom + COLLISION_PADDING > b.top
}

/** Persistent, browser-rendered text above the map canvas. Aircraft tags are keyed by track id. */
export class AircraftTags {
  private readonly layer = document.createElement("div")
  private readonly tags = new Map<string, Tag>()
  private readonly failedLogos = new Set<string>()
  private points: readonly PointFeature[] = []
  private mode: LabelMode = "off"
  private loadMedia = false
  private airlinesRequested = false
  private airlines?: AirlineTable
  private dirty = true
  private removed = false

  constructor(private readonly map: TagMap) {
    this.layer.className = "aircraft-tags"
    // The accessible traffic list already exposes the same data and selection actions.
    this.layer.setAttribute("aria-hidden", "true")
    // Leader line of the extended label: from the selection ring to the label box, at the height of the symbol.
    this.layer.style.setProperty("--tag-leader-length", `${EXTENDED_OFFSET_X - EXTENDED_PAD_X - SELECTION_RING_PX}px`)
    this.layer.style.setProperty("--tag-leader-top", `${EXTENDED_OFFSET_Y + EXTENDED_PAD_Y}px`)
    map.getCanvasContainer().append(this.layer)
    map.on("render", this.draw)
    map.on("move", this.invalidate)
    map.on("resize", this.invalidate)
    document.fonts?.addEventListener("loadingdone", this.invalidate)
  }

  configure(mode: LabelMode, loadMedia: boolean) {
    if (this.mode === mode && this.loadMedia === loadMedia) return
    this.mode = mode
    this.loadMedia = loadMedia
    if (!loadMedia || mode !== "full") {
      for (const tag of this.tags.values()) this.setLogo(tag, undefined)
    }
    this.invalidate()
  }

  setPoints(points: readonly PointFeature[]) {
    this.points = points
    const active = new Set(points.map((point) => point.properties.id))
    for (const [id, tag] of this.tags) {
      if (!active.has(id)) {
        tag.element.remove()
        this.tags.delete(id)
      }
    }
    this.invalidate()
  }

  remove() {
    this.removed = true
    this.map.off("render", this.draw)
    this.map.off("move", this.invalidate)
    this.map.off("resize", this.invalidate)
    document.fonts?.removeEventListener("loadingdone", this.invalidate)
    this.layer.remove()
    this.tags.clear()
  }

  private invalidate = () => {
    if (this.removed) return
    this.dirty = true
    this.map.triggerRepaint()
  }

  private draw = () => {
    if (!this.dirty) return
    this.dirty = false
    this.layer.hidden = this.mode === "off"
    if (this.layer.hidden || !this.points.length) return

    const { clientWidth: width, clientHeight: height } = this.layer
    const fullMode = this.mode === "full"
    const full = fullMode && this.map.getZoom() >= FULL_TAG_ZOOM
    const showLogos = full && this.loadMedia
    const center = this.map.getCenter().lng
    const worldCopies = this.map.getRenderWorldCopies()
    const candidates: { tag: Tag; left: number; top: number; priority: number }[] = []

    for (const { properties, geometry } of this.points) {
      const { id, callsign, level, speed, extra, selected, dim } = properties
      // The selected aircraft gets the extended label and aircraft we have assumed the standard one, both at any zoom;
      // the rest show more than the callsign only when zoomed in.
      const extended = fullMode && !!selected
      const assumed = properties.state === "assumed"
      const detail = full || extended || (fullMode && assumed)
      const [lon, lat] = geometry.coordinates
      const lng = worldCopies ? lon + 360 * Math.round((center - lon) / 360) : lon
      const point = this.map.project([lng, lat])
      const left = Math.round(point.x) + (extended ? EXTENDED_OFFSET_X : TAG_OFFSET_X)
      const top = Math.round(point.y) - (extended ? EXTENDED_OFFSET_Y : TAG_OFFSET_Y)
      let tag = this.tags.get(id)
      if (point.x < -TAG_OFFSET_X || left >= width || point.y < -TAG_OFFSET_Y || top >= height) {
        tag?.element.removeAttribute("data-visible")
        continue
      }
      if (!tag) {
        tag = createTag(id)
        this.tags.set(id, tag)
        this.layer.append(tag.element)
      }

      updateText(tag.callsign.text, callsign)
      updateText(tag.extra, extra)
      tag.details.toggleAttribute("hidden", !extra)
      tag.telemetry.toggleAttribute("hidden", !detail)
      setField(tag.tracking, extended || (fullMode && properties.transfer) ? properties.tracking : "")
      setField(tag.type, extended ? properties.type : "")
      if (detail) {
        setField(tag.level, level)
        setField(tag.trend, TREND_TEXT[properties.trend])
        // As in TopSky, the standard label leaves out a cleared level the aircraft is already at.
        setField(tag.cfl, !extended && properties.cfl !== level ? properties.cfl : "")
        setField(tag.cflx, extended ? properties.cfl : "", extended ? "CFL" : "")
        setField(tag.speed, speed)
        setField(tag.rfl, extended ? properties.rfl : "")
        setField(tag.ades, extended ? properties.ades : "")
        setField(tag.ahdg, properties.ahdg, extended ? "AHDG" : "")
        setField(tag.asp, properties.asp, extended ? "ASP" : "")
        setField(tag.arc, properties.arc, extended ? "ARC" : "")
      }
      tag.assigned.toggleAttribute("hidden", !detail || !(extended || properties.ahdg || properties.asp || properties.arc))
      setAttribute(tag.element, "data-state", properties.state)
      setAttribute(tag.element, "data-transfer", properties.transfer)
      tag.element.toggleAttribute("data-extended", extended)
      tag.element.toggleAttribute("data-selected", !!selected)
      tag.element.toggleAttribute("data-dimmed", !!dim)
      const prefix = showLogos && this.airlines ? airlinePrefix(callsign) : undefined
      const iata = prefix ? this.airlines?.[prefix]?.[0] : undefined
      this.setLogo(tag, iata ? airlineLogoUrl(iata) : undefined)
      // Where labels collide, the selected aircraft wins, then the ones we have assumed.
      candidates.push({ tag, left, top, priority: selected ? 3 : dim ? 0 : assumed ? 2 : 1 })
    }

    if (showLogos && candidates.length && !this.airlinesRequested) {
      this.airlinesRequested = true
      loadAirlines().then((airlines) => {
        this.airlines = airlines
        this.invalidate()
      }, () => {
        // A missing airline table leaves the full text tag available.
      })
    }

    // Read all dimensions before writing positions. Stable ordering within each priority
    // keeps overlapping tags from swapping when a report changes.
    const boxes = candidates
      .sort((a, b) => b.priority - a.priority)
      .map(({ tag, left, top }) => ({
        element: tag.element,
        left,
        top,
        right: left + tag.element.offsetWidth,
        bottom: top + tag.element.offsetHeight,
      }))
    const placed: TagBox[] = []
    for (const { element, ...box } of boxes) {
      const visible = box.right > 0 && box.bottom > 0 && !placed.some((other) => overlaps(box, other))
      element.toggleAttribute("data-visible", visible)
      if (!visible) continue
      placed.push(box)
      const left = `${box.left}px`
      const top = `${box.top}px`
      if (element.style.left !== left) element.style.left = left
      if (element.style.top !== top) element.style.top = top
    }
  }

  private setLogo(tag: Tag, url: string | undefined) {
    const src = url && !this.failedLogos.has(url) ? url : undefined
    if (tag.logo?.getAttribute("src") === src) return
    // Replace the image only when the airline or media preference changes, never on a position update.
    tag.logo?.removeAttribute("src")
    tag.logo?.remove()
    tag.logo = undefined
    if (!src) return

    const logo = document.createElement("img")
    logo.className = "aircraft-tag__logo"
    logo.alt = ""
    logo.draggable = false
    logo.referrerPolicy = "no-referrer"
    logo.fetchPriority = "low"
    logo.onload = () => logo.setAttribute("data-loaded", "")
    logo.onerror = () => {
      if (tag.logo !== logo) return
      this.failedLogos.add(src)
      this.invalidate()
    }
    tag.logo = logo
    logo.src = src
    tag.header.append(logo)
  }
}
