import type { Map as MapLibreMap } from "maplibre-gl"
import { airlineLogoUrl, loadAirlines, type AirlineTable } from "./aircraft-data"
import { airlinePrefix } from "./aircraft-info"
import type { PointFeature } from "./geo"
import type { LabelMode } from "./settings"

type TagMap = Pick<
  MapLibreMap,
  "dragPan" | "getCanvasContainer" | "getCenter" | "getRenderWorldCopies" | "getZoom" | "project" | "on" | "off" | "triggerRepaint"
>

const FULL_TAG_ZOOM = 8
const TAG_OFFSET_X = 17
const TAG_OFFSET_Y = 8
/** The extended label stands off the position symbol, joined to it by a leader line (see `.aircraft-tag__leader`). */
const EXTENDED_OFFSET_X = 46
const EXTENDED_OFFSET_Y = 22
/** Radius of the selection ring the leader starts from, and the extended label's box padding (index.css). */
const SELECTION_RING_PX = 19
/** Distance from the centre of an unselected symbol at which the leader of a moved label starts. */
const SYMBOL_RADIUS_PX = 10
/** Shorter leaders are left out: the label then sits against its symbol. */
const MIN_LEADER_PX = 4
const EXTENDED_PAD_X = 6
const EXTENDED_PAD_Y = 3
const COLLISION_PADDING = 3
/** A label starts to move once the pointer has travelled this far; less is a click. MapLibre's click tolerance. */
const DRAG_THRESHOLD_PX = 3
/** A moved label can sit this far off its symbol, so it is kept while its symbol is just off the map. */
const MOVED_CULL_PX = 400

/** Where a label sits relative to its symbol, in screen pixels: the position of the label text's top-left corner. */
export interface TagOffset {
  x: number
  y: number
}

const STANDARD_OFFSET: TagOffset = Object.freeze({ x: TAG_OFFSET_X, y: -TAG_OFFSET_Y })
const EXTENDED_OFFSET: TagOffset = Object.freeze({ x: EXTENDED_OFFSET_X, y: -EXTENDED_OFFSET_Y })

export interface TagBox {
  left: number
  top: number
  right: number
  bottom: number
}

/** A leader line in screen pixels: from `x`/`y`, `length` long, at `angle` radians clockwise from east. */
export interface LeaderSegment {
  x: number
  y: number
  length: number
  angle: number
}

/**
 * The leader from a symbol at `x`/`y` to the nearest point of a label box. It starts `radius` from the symbol, so it
 * leaves the symbol (or its selection ring) clear. Undefined when the box comes too close for a visible line.
 */
export function leaderSegment(x: number, y: number, box: TagBox, radius: number): LeaderSegment | undefined {
  const dx = Math.min(Math.max(x, box.left), box.right) - x
  const dy = Math.min(Math.max(y, box.top), box.bottom) - y
  const distance = Math.hypot(dx, dy)
  if (distance < radius + MIN_LEADER_PX) return undefined
  return { x: x + (dx / distance) * radius, y: y + (dy / distance) * radius, length: distance - radius, angle: Math.atan2(dy, dx) }
}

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
  /** Line from the symbol to a label that stands off it (index.css `.aircraft-tag__leader`). */
  leader: HTMLDivElement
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
  const leader = document.createElement("div")
  leader.className = "aircraft-tag__leader"
  leader.hidden = true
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
  element.append(leader, tracking.element, header, telemetry, assigned, details)
  return { element, leader, tracking, header, callsign, type, telemetry, level, trend, cfl, speed, rfl, ades, assigned, cflx, ahdg, asp, arc, details, extra }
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

/** To a tenth of a pixel or degree: finer than a screen shows. */
const round = (value: number) => Math.round(value * 10) / 10

function setStyle(element: HTMLElement, name: "left" | "top" | "width" | "transform", value: string) {
  if (element.style[name] !== value) element.style[name] = value
}

function overlaps(a: TagBox, b: TagBox): boolean {
  return a.left < b.right + COLLISION_PADDING && a.right + COLLISION_PADDING > b.left
    && a.top < b.bottom + COLLISION_PADDING && a.bottom + COLLISION_PADDING > b.top
}

/** Persistent, browser-rendered text above the map canvas. Aircraft tags are keyed by track id. */
export class AircraftTags {
  private readonly layer = document.createElement("div")
  private readonly tags = new Map<string, Tag>()
  /** Labels the user has moved, by track id. Kept while the aircraft is out of view, so it comes back where it was left. */
  private readonly offsets = new Map<string, TagOffset>()
  /** Offset each label was last drawn at, by track id: where a drag starts from. */
  private readonly drawn = new Map<string, TagOffset>()
  private drag?: {
    id: string
    pointerId: number
    x: number
    y: number
    from: TagOffset
    /** Whether the label had been moved before this drag, so an abandoned drag can put it back. */
    wasMoved: boolean
    moving: boolean
    panEnabled: boolean
  }
  /** A label drag ended since the last press: the click that follows it is not a selection. */
  private dragClick = false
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
    this.layer.addEventListener("pointerdown", this.startDrag)
    // Every new press on the map starts afresh. A touch release has no click straight away (the browser may still
    // synthesise one later), so the flag is kept until the next press rather than cleared on a timer.
    map.getCanvasContainer().addEventListener("pointerdown", this.onPress, true)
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
        if (this.drag?.id === id) {
          // The release that would have ended this drag may still click: it must not select or deselect either.
          this.dragClick = this.drag.moving
          this.endDrag()
        }
        tag.element.remove()
        this.tags.delete(id)
        this.drawn.delete(id)
      }
    }
    this.invalidate()
  }

  /** Whether any label has been moved off its default position. */
  hasMovedLabels(): boolean {
    return this.offsets.size > 0
  }

  /**
   * Moves the labels' positions to new track ids when a live recording rebuilds its tracks (`carryTrackIds`). A track
   * that keeps its id keeps its position; an aircraft that is gone loses it.
   */
  carryLabelPositions(carry: (id: string) => string | null) {
    if (this.drag && carry(this.drag.id) !== this.drag.id) {
      // As when the aircraft leaves mid-drag: the release that would have ended it must not select or deselect.
      this.dragClick = this.drag.moving
      this.endDrag()
    }
    if (!this.offsets.size) return
    const entries = [...this.offsets].map(([id, offset]) => ({ id, to: carry(id), offset }))
    this.offsets.clear()
    // Unchanged ids first: where a renumbered track lands on an id that already had a position, the existing one stays.
    for (const { to, offset } of entries.filter(({ id, to }) => to === id)) this.offsets.set(to!, offset)
    for (const { to, offset } of entries) if (to && !this.offsets.has(to)) this.offsets.set(to, offset)
    this.invalidate()
  }

  /** Puts every moved label back at its default position. */
  resetLabelPositions() {
    this.endDrag()
    if (!this.offsets.size) return
    this.offsets.clear()
    this.invalidate()
  }

  /**
   * True once for the click that ends a label drag. The map's click handler checks it, so letting go of a label never
   * changes the selection.
   */
  consumeDragClick(): boolean {
    const dragged = this.dragClick
    this.dragClick = false
    return dragged
  }

  /** Whether a label is being dragged right now (past the click tolerance). */
  isDragging(): boolean {
    return !!this.drag?.moving
  }

  /** Abandons a label press or drag, for a gesture that takes the press instead (a distance ruler handle). */
  cancelDrag = () => this.endDrag()

  remove() {
    this.removed = true
    this.endDrag()
    this.layer.removeEventListener("pointerdown", this.startDrag)
    this.map.getCanvasContainer().removeEventListener("pointerdown", this.onPress, true)
    this.map.off("render", this.draw)
    this.map.off("move", this.invalidate)
    this.map.off("resize", this.invalidate)
    document.fonts?.removeEventListener("loadingdone", this.invalidate)
    this.layer.remove()
    this.tags.clear()
    this.offsets.clear()
    this.drawn.clear()
  }

  /** Any press on the map. A second finger during a drag is a pinch: the label goes back to where the drag began. */
  private onPress = (event: PointerEvent) => {
    this.dragClick = false
    const drag = this.drag
    if (!drag || event.pointerId === drag.pointerId) return
    if (drag.wasMoved) this.offsets.set(drag.id, drag.from)
    else this.offsets.delete(drag.id)
    this.endDrag()
  }

  /**
   * A press on a label may start a drag. The press still reaches the map, so a click selects as before, but the map
   * does not pan while it is held. Modifier clicks are separation toggles and never drag.
   */
  private startDrag = (event: PointerEvent) => {
    if (this.drag || !event.isPrimary || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey) return
    const element = event.target instanceof Element ? event.target.closest<HTMLElement>("[data-aircraft-tag]") : null
    const id = element?.dataset.aircraftTag
    const moved = id ? this.offsets.get(id) : undefined
    const from = moved ?? (id ? this.drawn.get(id) : undefined)
    if (!id || !from || !element.hasAttribute("data-visible")) return
    const panEnabled = this.map.dragPan.isEnabled()
    if (panEnabled) this.map.dragPan.disable()
    this.drag = { id, pointerId: event.pointerId, x: event.clientX, y: event.clientY, from, wasMoved: !!moved, moving: false, panEnabled }
    window.addEventListener("pointermove", this.moveDrag)
    window.addEventListener("pointerup", this.finishDrag)
    window.addEventListener("pointercancel", this.cancelDrag)
    window.addEventListener("blur", this.cancelDrag)
  }

  private moveDrag = (event: PointerEvent) => {
    const drag = this.drag
    if (!drag || event.pointerId !== drag.pointerId) return
    const dx = event.clientX - drag.x
    const dy = event.clientY - drag.y
    if (!drag.moving && Math.hypot(dx, dy) < DRAG_THRESHOLD_PX) return
    if (!drag.moving) {
      drag.moving = true
      this.tags.get(drag.id)?.element.setAttribute("data-dragging", "")
    }
    // The layer may be drawn scaled (a CSS transform on the page): move by layer pixels, not page pixels.
    const bounds = this.layer.getBoundingClientRect()
    const scaleX = bounds.width ? this.layer.clientWidth / bounds.width : 1
    const scaleY = bounds.height ? this.layer.clientHeight / bounds.height : 1
    this.offsets.set(drag.id, { x: Math.round(drag.from.x + dx * scaleX), y: Math.round(drag.from.y + dy * scaleY) })
    this.invalidate()
  }

  private finishDrag = (event: PointerEvent) => {
    if (!this.drag || event.pointerId !== this.drag.pointerId) return
    // The click that follows this release must not select or deselect.
    this.dragClick = this.drag.moving
    this.endDrag()
  }

  private endDrag() {
    const drag = this.drag
    if (!drag) return
    this.drag = undefined
    window.removeEventListener("pointermove", this.moveDrag)
    window.removeEventListener("pointerup", this.finishDrag)
    window.removeEventListener("pointercancel", this.cancelDrag)
    window.removeEventListener("blur", this.cancelDrag)
    if (drag.panEnabled) this.map.dragPan.enable()
    this.tags.get(drag.id)?.element.removeAttribute("data-dragging")
    // The dragged label no longer wins collisions: lay the labels out again, even while nothing else changes (paused).
    this.invalidate()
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
    const candidates: { tag: Tag; x: number; y: number; left: number; top: number; extended: boolean; moved: boolean; priority: number }[] = []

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
      const x = Math.round(point.x)
      const y = Math.round(point.y)
      // A moved label keeps its offset from the symbol, whichever label (standard or extended) it is showing.
      const moved = this.offsets.get(id)
      const offset = moved ?? (extended ? EXTENDED_OFFSET : STANDARD_OFFSET)
      const left = x + offset.x
      const top = y + offset.y
      let tag = this.tags.get(id)
      const outside = moved
        ? left >= width || top >= height || left < -MOVED_CULL_PX || top < -MOVED_CULL_PX
        : point.x < -TAG_OFFSET_X || left >= width || point.y < -TAG_OFFSET_Y || top >= height
      if (outside) {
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
      this.drawn.set(id, offset)
      // Where labels collide, the label being dragged wins, then the selected aircraft, then the ones we have assumed.
      const priority = this.drag?.id === id ? 4 : selected ? 3 : dim ? 0 : assumed ? 2 : 1
      candidates.push({ tag, x, y, left, top, extended, moved: !!moved, priority })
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
      .map(({ tag, left, top, ...rest }) => {
        const width = tag.element.offsetWidth
        const height = tag.element.offsetHeight
        return { ...rest, tag, width, height, box: { left, top, right: left + width, bottom: top + height } }
      })
    const placed: TagBox[] = []
    for (const { tag, box, ...rest } of boxes) {
      const { element } = tag
      const visible = box.right > 0 && box.bottom > 0 && !placed.some((other) => overlaps(box, other))
      element.toggleAttribute("data-visible", visible)
      if (!visible) continue
      placed.push(box)
      setStyle(element, "left", `${box.left}px`)
      setStyle(element, "top", `${box.top}px`)
      this.drawLeader(tag, box, rest)
    }
  }

  /**
   * Joins a label that stands off its symbol to it: always the extended label, and a standard label once moved. The line
   * runs from the symbol towards the nearest point of the label's box, in whatever direction the label sits.
   */
  private drawLeader(
    tag: Tag,
    box: TagBox,
    { x, y, width, height, extended, moved }: { x: number; y: number; width: number; height: number; extended: boolean; moved: boolean },
  ) {
    // The extended label's box is padded around its text (index.css), so it starts up and to the left of `box`.
    const left = box.left - (extended ? EXTENDED_PAD_X : 0)
    const top = box.top - (extended ? EXTENDED_PAD_Y : 0)
    const segment = extended || moved
      ? leaderSegment(x, y, { left, top, right: left + width, bottom: top + height }, extended ? SELECTION_RING_PX : SYMBOL_RADIUS_PX)
      : undefined
    tag.leader.toggleAttribute("hidden", !segment)
    if (!segment) return
    // The leader is a child of the label: place it relative to the label's border box. Values are rounded so the
    // style text reads back as written and an unchanged leader is not written again on every frame.
    const degrees = round((segment.angle * 180) / Math.PI)
    setStyle(tag.leader, "left", `${round(segment.x - left)}px`)
    setStyle(tag.leader, "top", `${round(segment.y - top)}px`)
    setStyle(tag.leader, "width", `${round(segment.length)}px`)
    setStyle(tag.leader, "transform", degrees ? `rotate(${degrees}deg)` : "")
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
