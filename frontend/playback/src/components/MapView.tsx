import { useEffect, useImperativeHandle, useRef, type Ref } from "react"
import { useSessionFraming } from "./use-session-framing"
import {
  Map as MapLibreMap,
  addProtocol,
  removeProtocol,
  setWorkerUrl,
  type GeoJSONSource,
  type MapLayerMouseEvent,
  type MapTouchEvent,
} from "maplibre-gl"
import "maplibre-gl/dist/maplibre-gl.css"
// MapLibre 6 locates its worker next to its own module via import.meta.url, which a bundler breaks.
// Let Vite build the worker (with its shared imports) and tell MapLibre where it is.
import maplibreWorkerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url"
import { PMTiles, Protocol } from "pmtiles"
import type { AircraftState } from "@/lib/core-types"
import type { TrafficController } from "@/lib/traffic-controller"
import type { MapConfig } from "@/lib/config"
import type { LabelMode, LeaderSettings } from "@/lib/settings"
import { basemapLayerIds, basemapLayerVisible, buildStyle, type BasemapMode } from "@/lib/map-style"
import { ACCENT, AIRCRAFT_FILL, SECTOR_FILL, renderAircraftIcon } from "@/lib/aircraft-icon"
import { AircraftTags } from "@/lib/aircraft-tags"
import { DEFAULT_TRANSITION_ALTITUDE } from "@/lib/level"
import { boundsOfStates, buildLeaderCollection, buildPointCollection, buildTrailCollection, type BoundsTuple } from "@/lib/geo"
import { EMPTY_OVERLAY, PROCEDURE_COLORS, isLightFlavor, type ProcedureOverlay } from "@/lib/procedure-geo"
import type { VisibilityFn } from "@/lib/traffic-view"
import { EMPTY_HOLD_OVERLAY, HOLD_COLORS, buildHeldCollection, type HoldOverlay } from "@/lib/hold-geo"
import { EMPTY_ROUTE_OVERLAY, buildRouteOverlay, routePathAhead, type RoutePoint } from "@/lib/route-geo"
import { buildLevelOffArc } from "@/lib/level-off"
import type { SectorPackage } from "@/sector/types"
import { AIRSPACE_COLORS, EMPTY_AIRSPACE_OVERLAY, type AirspaceOverlay } from "@/lib/airspace-geo"
import { EMPTY_ONLINE_SECTORS, type OnlineSectors } from "@/lib/vatglasses"
import { EMPTY_SEPARATION_OVERLAY, SEP_COLORS, buildSeparationOverlay, buildSeparationRings } from "@/lib/separation-geo"
import type { SeparationLiveStore } from "@/lib/separation-live"
import type { MapCamera } from "@/lib/resume"
import { addEndpoint, resolveEndpoint, rulerGeometry, type DistanceRuler } from "@/lib/distance-ruler"

export type MapIssue =
  | { kind: "pmtiles"; message: string }
  | { kind: "tiles"; message: string }
  | { kind: "glyphs"; message: string }
  | { kind: "webgl"; message: string }

export interface MapHandle {
  /** Fit the visible traffic (falls back to the whole session). Returns false when there is nothing to fit. */
  fitTraffic: () => boolean
  zoomIn: () => void
  zoomOut: () => void
  resetNorth: () => void
  /** Where the map is looking, or null while it has not yet shown the open session (its start position is nobody's view). */
  getCamera: () => MapCamera | null
  /** Whether the user has dragged any aircraft label away from its default position. */
  hasMovedLabels: () => boolean
  /** Puts every dragged aircraft label back at its default position. */
  resetLabelPositions: () => void
  /** Moves dragged label positions to new track ids (a live recording rebuilt its tracks); null drops a position. */
  carryLabelPositions: (carry: (id: string) => string | null) => void
}

/** Flight plan route of the selected aircraft, resolved to positions; drawn from its present position onwards. */
export interface SelectedRoute {
  points: readonly RoutePoint[]
  /** Fix positions for a direct to a fix that is not on the route. */
  sector?: Pick<SectorPackage, "navPoints">
}

interface MapViewProps {
  ruler?: DistanceRuler | null
  onRulerChange?: (ruler: DistanceRuler) => void
  ref?: Ref<MapHandle>
  config: MapConfig
  controller: TrafficController
  selectedId: string | null
  followId: string | null
  labels: LabelMode
  /** Load airline logos in full aircraft tags. */
  loadMedia: boolean
  /** Transition altitude, feet (label level format). */
  transitionAltitude?: number
  /** Leader line ahead of each aircraft (length 0 = off). */
  leader?: LeaderSettings
  /** Arc where the selected aircraft is estimated to reach its cleared level, along its route when it flies it. */
  levelOffArc?: boolean
  /** Right-click on the map (not a Ctrl-click on an aircraft); `x`/`y` are relative to the map container. */
  onContextMenu?: (point: { x: number; y: number }) => void
  /** Basemap mode and place names (switched by layer visibility, no style reload). */
  basemap?: BasemapMode
  placeNames?: boolean
  /** Filter predicate (null = show everything). Hidden aircraft and their trails are not drawn; dimmed ones are drawn faded. */
  visibility?: VisibilityFn | null
  /** Extra label line for the selected aircraft only (e.g. its SID/STAR). */
  selectedExtra?: string
  /** SID/STAR geometry drawn beneath the aircraft layers. */
  procedures?: ProcedureOverlay
  /** The selected aircraft's route ahead: joined to it on its own navigation or a direct, apart from it on a heading. */
  route?: SelectedRoute
  /** Lateral outline of the separation-scope position's airspace, drawn beneath everything else. */
  airspace?: AirspaceOverlay
  onlineSectors?: OnlineSectors
  /** Hold racetracks and fix labels, drawn beneath trails and aircraft. */
  holds?: HoldOverlay
  /** Aircraft currently in a hold (Hold column): drawn with a ring marker. */
  heldIds?: ReadonlySet<string>
  /** Aircraft whose callsign the radio recording reports as transmitting right now (desktop recordings): green ring. */
  talkingIds?: ReadonlySet<string>
  /** Live separation result (lines, labels, red rings); omitted = nothing drawn. */
  separation?: SeparationLiveStore
  /** Manual separation selection: drawn with a distinct ring. */
  separationSet?: readonly string[]
  /** Ctrl/Cmd/Shift-click on an aircraft toggles it in the separation selection. */
  onToggleSeparation?: (id: string) => void
  /** Another view covers the map: traffic and separation updates are held back and pushed once when it shows again. */
  paused?: boolean
  /** Fitted once whenever this reference changes (a session was opened). */
  sessionBounds: BoundsTuple | null
  /** Changes each time a session is opened (not when a live recording grows): the map fits or restores only then. */
  sessionOpen?: number
  /** Where the user left the map in this session: restored instead of fitting `sessionBounds` when that changes. */
  sessionCamera?: MapCamera | null
  /** The map stopped moving (by the user or by the app). */
  onCameraChange?: () => void
  onSelect: (id: string | null) => void
  onFollowBroken: () => void
  onIssue: (issue: MapIssue | null) => void
}

const SRC_POINTS = "aircraft"
const SRC_TRAILS = "trails"
const SRC_LEADERS = "leaders"
const NO_LEADER: LeaderSettings = { unit: "nm", length: 0 }
const SRC_LEVEL_OFF = "level-off-arc"
const SRC_AIRSPACE = "airspace-outline"
const SRC_SECTORS = "online-sectors"
const SRC_PROC_LINES = "procedure-lines"
const SRC_PROC_FIXES = "procedure-fixes"
const SRC_ROUTE_LINES = "route-lines"
const SRC_ROUTE_FIXES = "route-fixes"
const SRC_HOLD_LINES = "hold-lines"
const SRC_HOLD_FIXES = "hold-fixes"
const SRC_HELD = "held-aircraft"
const SRC_TALK = "talking-aircraft"
const SRC_SEP_LINES = "separation-lines"
const SRC_SEP_LABELS = "separation-labels"
const SRC_SEP_RINGS = "separation-rings"
const NO_HELD: ReadonlySet<string> = new Set()
const NO_IDS: readonly string[] = []
const LABEL_FONT = ["Noto Sans Regular"]
const prefersReducedMotion = () =>
  typeof window !== "undefined" && !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches

setWorkerUrl(maplibreWorkerUrl)

let protocol: Protocol | null = null
function ensureProtocol(): Protocol {
  if (!protocol) {
    protocol = new Protocol()
    addProtocol("pmtiles", protocol.tile)
  }
  return protocol
}

if (import.meta.hot) {
  import.meta.hot.dispose(() => {
    if (protocol) removeProtocol("pmtiles")
    protocol = null
  })
}

export function MapView({
  ref,
  config,
  controller,
  selectedId,
  followId,
  labels,
  loadMedia,
  transitionAltitude = DEFAULT_TRANSITION_ALTITUDE,
  leader = NO_LEADER,
  levelOffArc = false,
  basemap = "outline",
  placeNames = true,
  visibility = null,
  selectedExtra,
  procedures = EMPTY_OVERLAY,
  route,
  ruler,
  onRulerChange,
  airspace = EMPTY_AIRSPACE_OVERLAY,
  onlineSectors = EMPTY_ONLINE_SECTORS,
  holds = EMPTY_HOLD_OVERLAY,
  heldIds = NO_HELD,
  talkingIds = NO_HELD,
  separation,
  separationSet = NO_IDS,
  onToggleSeparation,
  paused = false,
  sessionBounds,
  sessionOpen,
  sessionCamera = null,
  onCameraChange,
  onSelect,
  onFollowBroken,
  onIssue,
  onContextMenu,
}: MapViewProps) {
  const container = useRef<HTMLDivElement>(null)
  const mapRef = useRef<MapLibreMap | null>(null)
  const tagsRef = useRef<AircraftTags | null>(null)
  const sectorsRef = useRef(onlineSectors)
  const sectorInfo = useRef<HTMLDivElement>(null)
  const hoveredSector = useRef<number | undefined>(undefined)
  const pointerFocus = useRef(false)
  const readyRef = useRef(false)
  const statesRef = useRef<AircraftState[]>(controller.states)
  const pendingBounds = useRef<BoundsTuple | null>(null)
  /** A view to restore once the map is ready; it and `pendingBounds` are never both set (the later request wins). */
  const pendingCamera = useRef<MapCamera | null>(null)
  const routeShown = useRef(false)
  const rulerRef = useRef({ ruler, onRulerChange })
  rulerRef.current = { ruler, onRulerChange }
  const levelOffShown = useRef(false)
  const latest = useRef({ selectedId, followId, labels, loadMedia, transitionAltitude, leader, levelOffArc, visibility, selectedExtra, procedures, route, airspace, holds, heldIds, talkingIds, separation, separationSet, onToggleSeparation, onSelect, onFollowBroken, onIssue, onContextMenu, onCameraChange, sessionBounds })
  latest.current = { selectedId, followId, labels, loadMedia, transitionAltitude, leader, levelOffArc, visibility, selectedExtra, procedures, route, airspace, holds, heldIds, talkingIds, separation, separationSet, onToggleSeparation, onSelect, onFollowBroken, onIssue, onContextMenu, onCameraChange, sessionBounds }
  const archiveBounds = useRef<BoundsTuple | null>(null)
  const pausedRef = useRef(paused)
  pausedRef.current = paused

  /** Max bounds = archive extent widened to the session's traffic (so no aircraft is ever unreachable). */
  const applyMaxBounds = () => {
    const map = mapRef.current
    const a = archiveBounds.current
    if (!map || !a) return
    const s = latest.current.sessionBounds
    const pad = 2 // degrees of slack around the archive edge
    const b: BoundsTuple = [
      [Math.max(-180, Math.min(a[0][0] - pad, s ? s[0][0] : Infinity)), Math.max(-85, Math.min(a[0][1] - pad, s ? s[0][1] : Infinity))],
      [Math.min(180, Math.max(a[1][0] + pad, s ? s[1][0] : -Infinity)), Math.min(85, Math.max(a[1][1] + pad, s ? s[1][1] : -Infinity))],
    ]
    map.setMaxBounds(b)
  }

  const fit =(bounds: BoundsTuple, animate = true) => {
    const map = mapRef.current
    if (!map || !readyRef.current) {
      pendingBounds.current = bounds
      pendingCamera.current = null
      return
    }
    map.fitBounds(bounds, {
      padding: { top: 60, bottom: 60, left: 60, right: 60 },
      maxZoom: 11,
      duration: animate && !prefersReducedMotion() ? 600 : 0,
    })
  }

  /** Put the map back where the user left it. A jump: it is where they already were, not somewhere to travel to. */
  const restoreCamera = (camera: MapCamera) => {
    const map = mapRef.current
    if (!map || !readyRef.current) {
      pendingCamera.current = camera
      pendingBounds.current = null
      return
    }
    map.jumpTo({ center: camera.center, zoom: camera.zoom, bearing: camera.bearing })
  }

  /** Leader lines depend on zoom too (the tick gaps are a fixed number of pixels), so they also redraw on zoom. */
  const pushLeaders = () => {
    const map = mapRef.current
    if (!map || !readyRef.current) return
    const { selectedId: sel, visibility: vis, leader: ld } = latest.current
    const src = map.getSource(SRC_LEADERS) as GeoJSONSource | undefined
    src?.setData(buildLeaderCollection(statesRef.current, sel, ld, { visibility: vis, zoom: map.getZoom() }) as never)
  }

  const pushRuler = () => {
    const source = mapRef.current?.getSource("distance-ruler") as GeoJSONSource | undefined
    const current = rulerRef.current.ruler
    source?.setData(rulerGeometry(current ?? {}, statesRef.current))
  }

  /** The level-off arc is a fixed size on screen, so it redraws on zoom as well as on every traffic update. */
  const pushLevelOff = () => {
    const map = mapRef.current
    if (!map || !readyRef.current) return
    const { selectedId: sel, levelOffArc: on, route: rt, transitionAltitude: ta } = latest.current
    const selected = on && sel ? statesRef.current.find((a) => a.trackId === sel) : undefined
    const path = selected && rt?.points.length ? routePathAhead(rt.points, selected, rt.sector) : null
    const arc = buildLevelOffArc(selected, { transitionAltitude: ta, zoom: map.getZoom(), path })
    if (arc.features.length === 0 && !levelOffShown.current) return
    levelOffShown.current = arc.features.length > 0
    ;(map.getSource(SRC_LEVEL_OFF) as GeoJSONSource | undefined)?.setData(arc as never)
  }

  const pushData = () => {
    const map = mapRef.current
    if (!map || !readyRef.current || pausedRef.current) return
    const { selectedId: sel, visibility: vis, selectedExtra: extra, transitionAltitude: ta } = latest.current
    const states = statesRef.current
    const opts = { visibility: vis, selectedExtra: extra, transitionAltitude: ta }
    const points = buildPointCollection(states, sel, opts)
    ;(map.getSource(SRC_POINTS) as GeoJSONSource | undefined)?.setData(points as never)
    tagsRef.current?.setPoints(points.features)
    if (rulerRef.current.ruler) pushRuler()
    ;(map.getSource(SRC_TRAILS) as GeoJSONSource | undefined)?.setData(buildTrailCollection(states, sel, opts) as never)
    pushLeaders()
    pushLevelOff()
    // The route starts at the aircraft's present position, so it follows every traffic update while one is selected.
    const { route: rt } = latest.current
    const selected = sel && rt?.points.length ? states.find((a) => a.trackId === sel) : undefined
    const routeOverlay = selected && rt ? buildRouteOverlay(rt.points, selected, rt.sector) : EMPTY_ROUTE_OVERLAY
    if (routeOverlay !== EMPTY_ROUTE_OVERLAY || routeShown.current) {
      routeShown.current = routeOverlay !== EMPTY_ROUTE_OVERLAY
      ;(map.getSource(SRC_ROUTE_LINES) as GeoJSONSource | undefined)?.setData(routeOverlay.lines as never)
      ;(map.getSource(SRC_ROUTE_FIXES) as GeoJSONSource | undefined)?.setData(routeOverlay.fixes as never)
    }
    ;(map.getSource(SRC_HELD) as GeoJSONSource | undefined)?.setData(buildHeldCollection(states, latest.current.heldIds, vis) as never)
    ;(map.getSource(SRC_TALK) as GeoJSONSource | undefined)?.setData(buildHeldCollection(states, latest.current.talkingIds, vis) as never)
    const { followId: follow } = latest.current
    if (follow) {
      const s = states.find((a) => a.trackId === follow)
      if (s) map.jumpTo({ center: [s.lon, s.lat] })
      // The followed aircraft left the traffic (ended, or seeked away): stop following instead of holding a stale id.
      else latest.current.onFollowBroken()
    }
  }

  const sepEmptyRef = useRef(false)
  /** Separation lines / labels / rings from the live store (when it changes, never per animation frame). */
  const pushSeparation = () => {
    const map = mapRef.current
    if (!map || !readyRef.current || pausedRef.current) return
    const { separation: store, separationSet: set, visibility: vis, selectedId: sel } = latest.current
    const live = store?.data
    const visible = vis ? (id: string) => id === sel || vis(id) !== "hide" : undefined
    const overlay = live ? buildSeparationOverlay(live, visible) : EMPTY_SEPARATION_OVERLAY
    // Positions come from the snapshot the store computed from, so rings and lines always agree.
    const positions = new Map<string, [number, number]>()
    if (live && store && (live.infringingIds.size > 0 || set.length > 0)) {
      for (const s of store.lastStates) positions.set(s.trackId, [s.lon, s.lat])
    }
    const rings = buildSeparationRings(live ?? { infringingIds: new Set<string>() }, set, positions, visible)
    // Nothing drawn before and nothing now: skip the setData calls entirely.
    const empty = overlay.lines.features.length === 0 && overlay.labels.features.length === 0 && rings.features.length === 0
    if (empty && sepEmptyRef.current) return
    sepEmptyRef.current = empty
    ;(map.getSource(SRC_SEP_LINES) as GeoJSONSource | undefined)?.setData(overlay.lines as never)
    ;(map.getSource(SRC_SEP_LABELS) as GeoJSONSource | undefined)?.setData(overlay.labels as never)
    ;(map.getSource(SRC_SEP_RINGS) as GeoJSONSource | undefined)?.setData(rings as never)
  }

  const pushProcedures = () => {
    const map = mapRef.current
    if (!map || !readyRef.current) return
    const { procedures: p } = latest.current
    ;(map.getSource(SRC_PROC_LINES) as GeoJSONSource | undefined)?.setData(p.lines as never)
    ;(map.getSource(SRC_PROC_FIXES) as GeoJSONSource | undefined)?.setData(p.fixes as never)
  }

  const pushAirspace = () => {
    const map = mapRef.current
    if (!map || !readyRef.current) return
    ;(map.getSource(SRC_AIRSPACE) as GeoJSONSource | undefined)?.setData(latest.current.airspace as never)
  }

  const highlightSector = (id?: number, text = "") => {
    const map = mapRef.current
    if (map && hoveredSector.current !== id) {
      if (hoveredSector.current !== undefined) map.removeFeatureState({ source: SRC_SECTORS, id: hoveredSector.current }, "hover")
      if (id !== undefined) map.setFeatureState({ source: SRC_SECTORS, id }, { hover: true })
      hoveredSector.current = id
    }
    if (sectorInfo.current && sectorInfo.current.textContent !== text) sectorInfo.current.textContent = text
  }

  const pushHolds = () => {
    const map = mapRef.current
    if (!map || !readyRef.current) return
    const { holds: h } = latest.current
    ;(map.getSource(SRC_HOLD_LINES) as GeoJSONSource | undefined)?.setData(h.lines as never)
    ;(map.getSource(SRC_HOLD_FIXES) as GeoJSONSource | undefined)?.setData(h.fixes as never)
  }

  useImperativeHandle(ref, () => ({
    fitTraffic: () => {
      const { visibility: vis, selectedId: sel } = latest.current
      // Fit only what is drawn: hidden aircraft are excluded, dimmed ones included, the selected one always included.
      const shown = vis ? statesRef.current.filter((a) => a.trackId === sel || vis(a.trackId) !== "hide") : statesRef.current
      const bounds = boundsOfStates(shown) ?? latest.current.sessionBounds
      if (!bounds) return false
      fit(bounds)
      return true
    },
    zoomIn: () => mapRef.current?.zoomIn(),
    zoomOut: () => mapRef.current?.zoomOut(),
    resetNorth: () => mapRef.current?.resetNorthPitch(),
    getCamera: () => {
      const map = mapRef.current
      if (!map || !readyRef.current || pendingBounds.current || pendingCamera.current) return null
      const center = map.getCenter()
      return { center: [center.lng, center.lat], zoom: map.getZoom(), bearing: map.getBearing() }
    },
    hasMovedLabels: () => tagsRef.current?.hasMovedLabels() ?? false,
    resetLabelPositions: () => tagsRef.current?.resetLabelPositions(),
    carryLabelPositions: (carry) => tagsRef.current?.carryLabelPositions(carry),
  }))

  // --- map lifecycle ----------------------------------------------------------
  useEffect(() => {
    if (!container.current) return
    let map: MapLibreMap
    try {
      map = new MapLibreMap({
        container: container.current,
        style: buildStyle(config, basemap, placeNames),
        center: [10, 54],
        zoom: 4,
        attributionControl: { compact: true },
        fadeDuration: 100,
        dragRotate: false,
        pitchWithRotate: false,
        maxPitch: 0,
        // MapLibre's keyboard handler preventDefaults the arrows and +/-, which both pans/zooms and (via the
        // defaultPrevented check) disables the app's shortcuts whenever the canvas has focus. The app owns the keys.
        keyboard: false,
      })
    } catch (err) {
      latest.current.onIssue({
        kind: "webgl",
        message: `The map could not start: ${err instanceof Error ? err.message : String(err)}. WebGL must be available in this browser.`,
      })
      return
    }
    mapRef.current = map
    const tags = new AircraftTags(map)
    tagsRef.current = tags
    tags.configure(latest.current.labels, latest.current.loadMedia)
    // The canvas is a tab stop by default but does nothing with keys (keyboard: false). The wrapping region below is the
    // keyboard target instead; without a tabindex a click on the canvas focuses that region, which then gives focus up.
    map.getCanvas().removeAttribute("tabindex")
    if (import.meta.env.DEV || import.meta.env.VITE_E2E) (window as unknown as { __viewerMap?: MapLibreMap }).__viewerMap = map
    map.touchZoomRotate.disableRotation()

    // Preflight the archive so CORS / Range / wrong-URL problems produce a readable message, not silent blank tiles.
    let cancelled = false
    if (config.pmtilesUrl) {
      const p = new PMTiles(config.pmtilesUrl)
      ensureProtocol().add(p)
      p.getHeader()
        .then((h) => {
          if (cancelled) return
          // Regional extracts end in a hard edge: keep the view inside the archive, widened to the session traffic.
          archiveBounds.current = [[h.minLon, h.minLat], [h.maxLon, h.maxLat]]
          applyMaxBounds()
        })
        .catch((err: unknown) => {
        if (cancelled) return
        latest.current.onIssue({
          kind: "pmtiles",
          message: `Could not read the PMTiles archive at ${config.pmtilesUrl} (${
            err instanceof Error ? err.message : String(err)
          }). Check the URL, and that the host allows CORS and HTTP Range requests (see the README).`,
        })
      })
    }

    let glyphIssueShown = false
    let tileErrors = 0
    map.on("error", (e) => {
      const err = e.error as (Error & { status?: number; url?: string }) | undefined
      const msg = err?.message ?? "Unknown map error"
      const sourceId = (e as { sourceId?: string }).sourceId
      if (/glyph|\.pbf/i.test(msg + (err?.url ?? ""))) {
        if (!glyphIssueShown) {
          glyphIssueShown = true
          latest.current.onIssue({
            kind: "glyphs",
            message: `Map labels could not load their font (${config.glyphsUrl}). Check your connection or set VITE_MAP_GLYPHS_URL.`,
          })
        }
      } else if (sourceId === "protomaps" && ++tileErrors >= 3) {
        latest.current.onIssue({ kind: "tiles", message: `Basemap tiles are failing to load: ${msg}` })
      }
    })

    // Aircraft sources/layers are added on 'style.load' (not 'load'): 'load' waits for every source, so a failing
    // basemap archive would otherwise leave the map without traffic. Idempotent, safe if the style is reloaded.
    const setupAircraft = () => {
      for (const [name, color] of [
        ["aircraft", AIRCRAFT_FILL],
        ...Object.entries(SECTOR_FILL).map(([state, fill]) => [`aircraft-${state}`, fill] as const),
        ["aircraft-selected", ACCENT],
      ] as const) {
        const img = renderAircraftIcon(color)
        if (img && !map.hasImage(name)) map.addImage(name, img, { pixelRatio: 2 })
      }
      const empty = { type: "FeatureCollection", features: [] } as const
      if (!map.getSource(SRC_AIRSPACE)) map.addSource(SRC_AIRSPACE, { type: "geojson", data: latest.current.airspace as never })
      if (!map.getSource(SRC_PROC_LINES)) map.addSource(SRC_PROC_LINES, { type: "geojson", data: latest.current.procedures.lines as never })
      if (!map.getSource(SRC_PROC_FIXES)) map.addSource(SRC_PROC_FIXES, { type: "geojson", data: latest.current.procedures.fixes as never })
      if (!map.getSource(SRC_HOLD_LINES)) map.addSource(SRC_HOLD_LINES, { type: "geojson", data: latest.current.holds.lines as never })
      if (!map.getSource(SRC_HOLD_FIXES)) map.addSource(SRC_HOLD_FIXES, { type: "geojson", data: latest.current.holds.fixes as never })
      if (!map.getSource(SRC_HELD)) map.addSource(SRC_HELD, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_TALK)) map.addSource(SRC_TALK, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_SEP_LINES)) map.addSource(SRC_SEP_LINES, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_SEP_LABELS)) map.addSource(SRC_SEP_LABELS, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_SEP_RINGS)) map.addSource(SRC_SEP_RINGS, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_ROUTE_LINES)) map.addSource(SRC_ROUTE_LINES, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_ROUTE_FIXES)) map.addSource(SRC_ROUTE_FIXES, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_TRAILS)) map.addSource(SRC_TRAILS, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_LEADERS)) map.addSource(SRC_LEADERS, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_LEVEL_OFF)) map.addSource(SRC_LEVEL_OFF, { type: "geojson", data: empty as never })
      if (!map.getSource(SRC_POINTS)) map.addSource(SRC_POINTS, { type: "geojson", data: empty as never })

      if (!map.getSource(SRC_SECTORS)) map.addSource(SRC_SECTORS, { type: "geojson", data: sectorsRef.current })
      if (!map.getLayer(SRC_SECTORS)) map.addLayer({
        id: SRC_SECTORS, type: "fill", source: SRC_SECTORS,
        paint: {
          "fill-color": ["get", "color"],
          "fill-opacity": ["case", ["boolean", ["feature-state", "hover"], false], 0.3, 0.12],
        },
      })
      if (!map.getLayer("sector-boundaries")) map.addLayer({
        id: "sector-boundaries", type: "line", source: SRC_SECTORS,
        paint: { "line-color": ["get", "color"], "line-opacity": 0.72, "line-width": 1.2 },
      })
      if (!map.getLayer("sector-labels")) map.addLayer({
        id: "sector-labels", type: "symbol", source: SRC_SECTORS,
        filter: ["==", ["get", "showLabel"], true],
        layout: { "text-field": ["get", "label"], "text-font": LABEL_FONT, "text-size": 12, "text-padding": 8 },
        paint: {
          "text-color": isLightFlavor(config.flavor) ? "#25364a" : "#d2dfeb",
          "text-halo-color": PROCEDURE_COLORS[isLightFlavor(config.flavor) ? "light" : "dark"].halo,
          "text-halo-width": 1.5,
        },
      })

      if (!map.getLayer("airspace-outline")) map.addLayer({
        id: "airspace-outline",
        type: "line",
        source: SRC_AIRSPACE,
        layout: { "line-cap": "round", "line-join": "round" },
        paint: {
          "line-color": AIRSPACE_COLORS[isLightFlavor(config.flavor) ? "light" : "dark"].line,
          "line-width": ["interpolate", ["linear"], ["zoom"], 5, 1.5, 10, 2.5],
          "line-opacity": 0.85,
        },
      })

      // Procedures are drawn first (beneath trails and aircraft). SID solid / warm, STAR dashed / cool.
      const pal =PROCEDURE_COLORS[isLightFlavor(config.flavor) ? "light" : "dark"]
      for (const kind of ["SID", "STAR"] as const) {
        const id = `procedure-${kind.toLowerCase()}-lines`
        if (!map.getLayer(id)) {
          map.addLayer({
            id,
            type: "line",
            source: SRC_PROC_LINES,
            filter: ["==", ["get", "kind"], kind],
            layout: { "line-cap": "round", "line-join": "round" },
            paint: {
              "line-color": pal[kind],
              "line-width": ["case", ["==", ["get", "sel"], 1], 3, 1.5],
              "line-opacity": ["case", ["==", ["get", "sel"], 1], 0.95, 0.65],
              ...(kind === "STAR" ? { "line-dasharray": [3, 2] } : {}),
            },
          })
        }
      }
      if (!map.getLayer("procedure-fix-dots")) map.addLayer({
        id: "procedure-fix-dots",
        type: "circle",
        source: SRC_PROC_FIXES,
        paint: {
          "circle-radius": 2.5,
          "circle-color": ["match", ["get", "kind"], "SID", pal.SID, pal.STAR],
          "circle-stroke-color": pal.halo,
          "circle-stroke-width": 1,
        },
      })
      if (!map.getLayer("procedure-fix-labels")) map.addLayer({
        id: "procedure-fix-labels",
        type: "symbol",
        source: SRC_PROC_FIXES,
        layout: {
          "text-field": ["get", "name"],
          "text-font": LABEL_FONT,
          "text-size": 10,
          "text-anchor": "top",
          "text-offset": [0, 0.5],
          "text-optional": true,
          "text-allow-overlap": false,
        },
        paint: {
          "text-color": ["match", ["get", "kind"], "SID", pal.SID, pal.STAR],
          "text-halo-color": pal.halo,
          "text-halo-width": 1.3,
        },
      })

      // Hold racetracks sit beneath trails and aircraft.
      const hpal = HOLD_COLORS[isLightFlavor(config.flavor) ? "light" : "dark"]
      if (!map.getLayer("hold-lines")) map.addLayer({
        id: "hold-lines",
        type: "line",
        source: SRC_HOLD_LINES,
        layout: { "line-cap": "round", "line-join": "round" },
        paint: { "line-color": hpal.line, "line-width": 1.5, "line-opacity": 0.8, "line-dasharray": [1, 1.5] },
      })
      if (!map.getLayer("hold-fix-labels")) map.addLayer({
        id: "hold-fix-labels",
        type: "symbol",
        source: SRC_HOLD_FIXES,
        layout: {
          "text-field": ["get", "name"],
          "text-font": LABEL_FONT,
          "text-size": 11,
          "text-anchor": "bottom",
          "text-offset": [0, -0.4],
          "text-optional": true,
          "text-allow-overlap": false,
        },
        paint: { "text-color": hpal.line, "text-halo-color": hpal.halo, "text-halo-width": 1.3 },
      })

      // Separation lines and labels sit beneath trails and aircraft; ok / close / infringement colours.
      const spal = SEP_COLORS[isLightFlavor(config.flavor) ? "light" : "dark"]
      if (!map.getSource("distance-ruler")) {
        map.addSource("distance-ruler", { type: "geojson", data: empty as never })
        map.addLayer({
          id: "ruler-line", type: "line", source: "distance-ruler",
          paint: { "line-color": spal.set, "line-width": 2, "line-dasharray": [4, 2] },
        })
        map.addLayer({
          id: "ruler-endpoints", type: "circle", source: "distance-ruler",
          paint: { "circle-radius": 8, "circle-opacity": 0, "circle-stroke-width": 2, "circle-stroke-color": spal.set },
        })
        map.addLayer({
          id: "ruler-distance", type: "symbol", source: "distance-ruler", filter: ["has", "label"],
          layout: {
            "symbol-placement": "line-center", "text-rotation-alignment": "viewport",
            "text-field": ["get", "label"], "text-font": LABEL_FONT, "text-size": 12,
            "text-allow-overlap": true, "text-ignore-placement": true,
          },
          paint: { "text-color": spal.set, "text-halo-color": spal.halo, "text-halo-width": 2 },
        })
      }
      const statusColor = ["match", ["get", "status"], "infringement", spal.infringement, "close", spal.close, spal.ok] as never
      if (!map.getLayer("separation-lines")) map.addLayer({
        id: "separation-lines",
        type: "line",
        source: SRC_SEP_LINES,
        layout: { "line-cap": "round" },
        paint: {
          "line-color": statusColor,
          "line-width": ["case", ["==", ["get", "manual"], 1], 2, 1.5],
          "line-opacity": 0.9,
        },
      })
      if (!map.getLayer("separation-labels")) map.addLayer({
        id: "separation-labels",
        type: "symbol",
        source: SRC_SEP_LABELS,
        layout: {
          "text-field": ["get", "label"],
          "text-font": LABEL_FONT,
          "text-size": 10,
          "text-allow-overlap": true,
          "text-ignore-placement": true,
        },
        paint: { "text-color": statusColor, "text-halo-color": spal.halo, "text-halo-width": 1.4 },
      })

      // The selected aircraft's route ahead, in the selection colour like its trail: the leg being flown is the
      // strongest line, the plan beyond it lighter. Beneath trails and aircraft.
      routeShown.current = false
      if (!map.getLayer("route-lines")) map.addLayer({
        id: "route-lines",
        type: "line",
        source: SRC_ROUTE_LINES,
        layout: { "line-cap": "round", "line-join": "round" },
        paint: {
          "line-color": ACCENT,
          "line-width": ["case", ["==", ["get", "kind"], "leg"], 2, 1.5],
          "line-opacity": ["case", ["==", ["get", "kind"], "leg"], 0.95, 0.6],
        },
      })
      if (!map.getLayer("route-fix-dots")) map.addLayer({
        id: "route-fix-dots",
        type: "circle",
        source: SRC_ROUTE_FIXES,
        paint: {
          "circle-radius": ["case", ["==", ["get", "next"], 1], 3.5, 2.5],
          "circle-color": ACCENT,
          "circle-stroke-color": "#0b0e10",
          "circle-stroke-width": 1,
        },
      })
      if (!map.getLayer("route-fix-labels")) map.addLayer({
        id: "route-fix-labels",
        type: "symbol",
        source: SRC_ROUTE_FIXES,
        layout: {
          "text-field": ["get", "name"],
          "text-font": LABEL_FONT,
          "text-size": ["case", ["==", ["get", "next"], 1], 12, 10],
          "text-anchor": "top",
          "text-offset": [0, 0.5],
          "text-optional": true,
          "text-allow-overlap": false,
          "symbol-sort-key": ["case", ["==", ["get", "next"], 1], 0, 1],
        },
        paint: { "text-color": ACCENT, "text-halo-color": "#0b0e10", "text-halo-width": 1.3 },
      })

      if (!map.getLayer("trails")) map.addLayer({
        id: "trails",
        type: "line",
        source: SRC_TRAILS,
        layout: { "line-cap": "round", "line-join": "round" },
        paint: {
          "line-color": ["case", ["==", ["get", "selected"], 1], ACCENT, "#8a959c"],
          "line-opacity": ["case", ["==", ["get", "selected"], 1], 0.95, ["==", ["get", "dim"], 1], 0.1, 0.55],
          "line-width": ["case", ["==", ["get", "selected"], 1], 2, 1],
        },
      })
      // Leader lines: same colours as trails, slightly brighter, so the predicted track reads as part of the target.
      if (!map.getLayer("leaders")) map.addLayer({
        id: "leaders",
        type: "line",
        source: SRC_LEADERS,
        // Butt caps keep the gaps between NM / minute ticks exactly LEADER_GAP_PX wide.
        layout: { "line-cap": "butt" },
        paint: {
          "line-color": ["case", ["==", ["get", "selected"], 1], ACCENT, "#b4bec4"],
          "line-opacity": ["case", ["==", ["get", "selected"], 1], 0.95, ["==", ["get", "dim"], 1], 0.12, 0.8],
          "line-width": ["case", ["==", ["get", "selected"], 1], 1.6, 1],
        },
      })
      // Level-off arc: in the selection colour, a touch heavier than the route so it reads as a mark on it.
      levelOffShown.current = false
      if (!map.getLayer("level-off-arc")) map.addLayer({
        id: "level-off-arc",
        type: "line",
        source: SRC_LEVEL_OFF,
        layout: { "line-cap": "round", "line-join": "round" },
        paint: { "line-color": ACCENT, "line-width": 2.5, "line-opacity": 0.95 },
      })
      if (!map.getLayer("held-ring")) map.addLayer({
        id: "held-ring",
        type: "circle",
        source: SRC_HELD,
        paint: {
          "circle-radius": 13,
          "circle-color": "rgba(0,0,0,0)",
          "circle-stroke-color": hpal.ring,
          "circle-stroke-width": 1.2,
          "circle-stroke-opacity": 0.65,
        },
      })
      if (!map.getLayer("talking-ring")) map.addLayer({
        id: "talking-ring",
        type: "circle",
        source: SRC_TALK,
        paint: {
          "circle-radius": 17,
          "circle-color": "rgba(0,0,0,0)",
          "circle-stroke-color": ACCENT,
          "circle-stroke-width": 2,
          "circle-stroke-opacity": 0.95,
        },
      })
      if (!map.getLayer("separation-set-ring")) map.addLayer({
        id: "separation-set-ring",
        type: "circle",
        source: SRC_SEP_RINGS,
        filter: ["==", ["get", "kind"], "set"],
        paint: {
          "circle-radius": 22,
          "circle-color": "rgba(0,0,0,0)",
          "circle-stroke-color": spal.set,
          "circle-stroke-width": 1.5,
          "circle-stroke-opacity": 0.95,
        },
      })
      if (!map.getLayer("separation-infringement-ring")) map.addLayer({
        id: "separation-infringement-ring",
        type: "circle",
        source: SRC_SEP_RINGS,
        filter: ["==", ["get", "kind"], "infringement"],
        paint: {
          "circle-radius": 16,
          "circle-color": "rgba(0,0,0,0)",
          "circle-stroke-color": spal.infringement,
          "circle-stroke-width": 2.5,
          "circle-stroke-opacity": 0.95,
        },
      })
      if (!map.getLayer("aircraft-ring")) map.addLayer({
        id: "aircraft-ring",
        type: "circle",
        source: SRC_POINTS,
        filter: ["==", ["get", "selected"], 1],
        paint: {
          "circle-radius": 18,
          "circle-color": "rgba(0,0,0,0)",
          "circle-stroke-color": ACCENT,
          "circle-stroke-width": 1.5,
          "circle-stroke-opacity": 0.9,
        },
      })
      if (!map.getLayer("aircraft-icons")) map.addLayer({
        id: "aircraft-icons",
        type: "symbol",
        source: SRC_POINTS,
        layout: {
          // The position symbol takes the flight sector colour; without sector states it stays the neutral silhouette.
          "icon-image": [
            "case",
            ["==", ["get", "selected"], 1], "aircraft-selected",
            ["!=", ["get", "state"], ""], ["concat", "aircraft-", ["get", "state"]],
            "aircraft",
          ],
          "icon-size": ["interpolate", ["linear"], ["zoom"], 3, 0.32, 8, 0.45, 12, 0.6],
          "icon-rotate": ["get", "heading"],
          "icon-rotation-alignment": "map",
          "icon-allow-overlap": true,
          "icon-ignore-placement": true,
          // Our own traffic is drawn above the rest where symbols overlap.
          "symbol-sort-key": ["case", ["==", ["get", "selected"], 1], 3, ["in", ["get", "state"], ["literal", ["assumed", "concerned"]]], 2, 1],
        },
        paint: { "icon-opacity": ["case", ["==", ["get", "dim"], 1], 0.25, 1] },
      })
      const firstSetup = !readyRef.current
      readyRef.current = true
      // Every style.load (not only the first) re-creates the sources empty, so data is pushed each time.
      if (firstSetup) statesRef.current = controller.states
      pushData()
      pushSeparation()
      pushProcedures()
      pushAirspace()
      pushHolds()
      if (firstSetup) {
        const camera = pendingCamera.current
        const pending = pendingBounds.current ?? latest.current.sessionBounds
        pendingCamera.current = null
        pendingBounds.current = null
        if (camera) restoreCamera(camera)
        else if (pending) fit(pending, false)
      }
    }
    map.on("style.load", setupAircraft)

    // Pointer handlers are registered once and tolerate the layers not existing yet.
    const present = (...ids: string[]) => ids.filter((id) => !!map.getLayer(id))
    type RulerEvent = MapLayerMouseEvent | MapTouchEvent
    const aircraftAt = (e: RulerEvent): string | undefined => {
      const target = e.type === "touchend" ? null : e.originalEvent?.target
      const tag = target instanceof Element ? target.closest<HTMLElement>("[data-aircraft-tag]") : null
      if (tag) return tag.dataset.aircraftTag
      const layers = present("aircraft-icons")
      if (!layers.length) return undefined
      const { x, y } = e.point
      const feats = map.queryRenderedFeatures(
        [
          [x - 10, y - 10],
          [x + 10, y + 10],
        ],
        { layers },
      )
      return feats[0]?.properties?.id as string | undefined
    }
    const endpointAt = (event: RulerEvent, id: string | undefined) => {
      if (id) return { trackId: id }
      const layers = present("procedure-fix-dots", "procedure-fix-labels", "route-fix-dots", "route-fix-labels", "hold-fix-labels")
      const fix = layers.length ? map.queryRenderedFeatures(event.point, { layers })[0] : undefined
      const { lng, lat } = event.lngLat.wrap()
      return fix ? { lon: fix.properties.lon, lat: fix.properties.lat, name: fix.properties.name } : { lon: lng, lat }
    }
    const surface = map.getCanvasContainer()
    const handleAt = (x: number, y: number, radius = 16) => {
      const { ruler, onRulerChange } = rulerRef.current
      if (!ruler?.start || !onRulerChange) return
      let nearest: keyof DistanceRuler | undefined
      for (const key of ["start", "end"] as const) {
        const point = resolveEndpoint(ruler[key], statesRef.current)
        if (!point) continue
        const lon = map.getRenderWorldCopies() ? point.lon + 360 * Math.round((map.getCenter().lng - point.lon) / 360) : point.lon
        const pixel = map.project([lon, point.lat])
        const distance = Math.hypot(pixel.x - x, pixel.y - y)
        if (distance <= radius) {
          nearest = key
          radius = distance
        }
      }
      return nearest
    }
    let drag: { key: keyof DistanceRuler; x: number; y: number; moving: boolean } | undefined
    let suppressClick = false
    const startDrag = (event: MouseEvent | TouchEvent) => {
      suppressClick = false
      if (!rulerRef.current.ruler?.start || event.ctrlKey || event.metaKey || event.shiftKey) return
      if ("touches" in event ? event.touches.length !== 1 : event.button !== 0) return
      const pointer = "touches" in event ? event.touches[0] : event
      const bounds = surface.getBoundingClientRect()
      const x = (pointer.clientX - bounds.left) * (surface.clientWidth / bounds.width || 1)
      const y = (pointer.clientY - bounds.top) * (surface.clientHeight / bounds.height || 1)
      const key = handleAt(x, y, "touches" in event ? 24 : 16)
      if (!key) return
      // The ruler handle takes the press, even where it lies under an aircraft label.
      tags.cancelDrag()
      event.stopPropagation()
      event.preventDefault()
      drag = { key, x, y, moving: false }
      map.getCanvas().style.cursor = "grabbing"
    }
    const moveDrag = (event: RulerEvent) => {
      const { ruler, onRulerChange } = rulerRef.current
      if (!drag || !ruler || !onRulerChange) return
      if (!drag.moving && Math.hypot(event.point.x - drag.x, event.point.y - drag.y) < 3) return
      drag.moving = true
      suppressClick = true
      const { lng, lat } = event.lngLat.wrap()
      onRulerChange({ ...ruler, [drag.key]: { lon: lng, lat } })
    }
    const clearDrag = () => {
      if (!drag) return
      drag = undefined
      map.getCanvas().style.cursor = ""
    }
    const finishDrag = (event: RulerEvent) => {
      const { ruler, onRulerChange } = rulerRef.current
      if (drag?.moving && ruler && onRulerChange) {
        onRulerChange({ ...ruler, [drag.key]: endpointAt(event, aircraftAt(event)) })
      }
      clearDrag()
    }
    surface.addEventListener("mousedown", startDrag, true)
    surface.addEventListener("touchstart", startDrag, { capture: true, passive: false })
    map.on("touchmove", moveDrag)
    map.on("mouseup", finishDrag)
    map.on("touchend", finishDrag)
    map.on("touchcancel", clearDrag)
    window.addEventListener("mouseup", clearDrag)
    window.addEventListener("blur", clearDrag)
    map.on("click", (e: MapLayerMouseEvent) => {
      // Letting go of a dragged label is not a click on it.
      if (tags.consumeDragClick() || suppressClick) return
      const id = aircraftAt(e)
      const oe = e.originalEvent as MouseEvent | undefined
      const modifier = !!oe && (oe.ctrlKey || oe.metaKey || oe.shiftKey)
      if (modifier && latest.current.onToggleSeparation) {
        // Modifier-click toggles over an aircraft; on empty map it does nothing (never deselects).
        if (id) latest.current.onToggleSeparation(id)
        return
      }
      const { ruler, onRulerChange } = rulerRef.current
      if (ruler && onRulerChange && !ruler.end) {
        onRulerChange(addEndpoint(ruler, endpointAt(e, id)))
        return
      }
      latest.current.onSelect(id ?? null)
    })
    // macOS: Ctrl-click fires contextmenu instead of click.
    map.on("contextmenu", (e: MapLayerMouseEvent) => {
      const oe = e.originalEvent as MouseEvent | undefined
      if (oe?.ctrlKey && latest.current.onToggleSeparation) {
        const id = aircraftAt(e)
        if (id) {
          oe.preventDefault()
          latest.current.onToggleSeparation(id)
          return
        }
      }
      if (!latest.current.onContextMenu) return
      oe?.preventDefault()
      latest.current.onContextMenu({ x: e.point.x, y: e.point.y })
    })
    map.on("zoom", () => {
      if (latest.current.leader.length > 0) pushLeaders()
      if (latest.current.levelOffArc) pushLevelOff()
    })
    map.on("moveend", () => latest.current.onCameraChange?.())
    map.on("mousemove", (e) => {
      if (drag) return moveDrag(e)
      // A label is being dragged: no hover effects under it, and the drag cursor even where the label lags the pointer.
      if (tags.isDragging()) {
        map.getCanvas().style.cursor = "grabbing"
        return
      }
      if (handleAt(e.point.x, e.point.y)) {
        map.getCanvas().style.cursor = "grab"
        return
      }
      const layers = present("aircraft-icons")
      if (!layers.length) return
      const f = map.queryRenderedFeatures(
        [
          [e.point.x - 8, e.point.y - 8],
          [e.point.x + 8, e.point.y + 8],
        ],
        { layers },
      )
      const current = rulerRef.current.ruler
      map.getCanvas().style.cursor = f.length ? "pointer" : current && !current.end ? "crosshair" : ""
      if (sectorsRef.current.features.length && map.getLayer(SRC_SECTORS)) {
        const sector = !f.length && map.queryRenderedFeatures(e.point, { layers: [SRC_SECTORS] })[0]
        if (sector && typeof sector.id === "number") highlightSector(sector.id, `${sector.properties.label} · ${sector.properties.detail}`)
        else highlightSector()
      }
    })
    map.on("mouseout", () => highlightSector())
    map.on("movestart", () => highlightSector())
    map.on("dragstart", (e) => {
      if (latest.current.followId && (e as { originalEvent?: unknown }).originalEvent) {
        latest.current.onFollowBroken()
      }
    })

    const off = controller.subscribe((states) => {
      statesRef.current = states
      pushData()
    })

    return () => {
      cancelled = true
      surface.removeEventListener("mousedown", startDrag, true)
      surface.removeEventListener("touchstart", startDrag, true)
      window.removeEventListener("mouseup", clearDrag)
      window.removeEventListener("blur", clearDrag)
      off()
      tags.remove()
      tagsRef.current = null
      readyRef.current = false
      mapRef.current = null
      map.remove()
    }
    // The map is created once per config; everything else flows through refs.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [config, controller])

  // --- reactive props ---------------------------------------------------------
  useEffect(() => {
    if (readyRef.current) pushRuler()
  }, [ruler])

  useEffect(() => {
    if (paused) return
    // Shown again: draw what changed while it was covered.
    pushData()
    pushSeparation()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [paused])

  useEffect(() => {
    pushData()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId, visibility, selectedExtra, heldIds, talkingIds, transitionAltitude, leader, levelOffArc, route])

  // Separation data arrives after the traffic snapshot it was computed from (the store listens to the same controller).
  useEffect(() => {
    if (!separation) return
    const off = separation.subscribe(() => pushSeparation())
    pushSeparation()
    return off
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [separation])

  useEffect(() => {
    pushSeparation()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [separationSet, visibility, selectedId])

  useEffect(() => {
    pushHolds()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [holds])

  useEffect(() => {
    pushProcedures()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [procedures])

  useEffect(() => {
    pushAirspace()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [airspace])

  useEffect(() => {
    sectorsRef.current = onlineSectors
    highlightSector()
    const map = mapRef.current
    if (map && readyRef.current) (map.getSource(SRC_SECTORS) as GeoJSONSource | undefined)?.setData(onlineSectors)
  }, [onlineSectors])

  useEffect(() => {
    tagsRef.current?.configure(labels, loadMedia)
  }, [labels, loadMedia])

  // Moved labels belong to the session they were moved in: track ids of another session mean other aircraft. Keyed like
  // the session framing below, so a growing live recording keeps them.
  const openedSession = sessionOpen ?? sessionBounds
  useEffect(() => {
    tagsRef.current?.resetLabelPositions()
  }, [openedSession])

  useEffect(() => {
    if (!followId) return
    const map = mapRef.current
    const s = statesRef.current.find((a) => a.trackId === followId)
    if (map && readyRef.current && s) {
      // Zoom once, on follow start. A jump: the per-update recentring (jumpTo) would cancel an animated ease anyway.
      map.jumpTo({ center: [s.lon, s.lat], zoom: Math.max(map.getZoom(), 9) })
    }
  }, [followId])

  // A session was opened: back to where the user left its map, or the whole session when it has not been looked at before.
  useSessionFraming(sessionOpen ?? sessionBounds, sessionBounds, sessionCamera, {
    applyMaxBounds,
    fit: (bounds) => fit(bounds, false),
    restore: restoreCamera,
  })

  // Basemap mode / place names: toggle basemap layer visibility in place (the style is never reloaded).
  useEffect(() => {
    const map = mapRef.current
    if (!map) return
    const apply = () => {
      const style = map.getStyle()
      if (!style) return
      const ids = basemapLayerIds(buildStyle(config, basemap, placeNames))
      for (const layer of style.layers) {
        const v = basemapLayerVisible(layer.id, basemap, placeNames, ids)
        if (v !== undefined) map.setLayoutProperty(layer.id, "visibility", v ? "visible" : "none")
      }
    }
    if (map.isStyleLoaded()) apply()
    else map.once("style.load", apply)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [basemap, placeNames])

  // MapLibre's (unlayered) CSS sets `.maplibregl-map { position: relative }`, which beats Tailwind's layered
  // `absolute`, so the map element itself must only be sized, and a wrapper does the positioning.
  return (
    <div
      role="region"
      aria-label="Traffic map"
      aria-describedby="map-keyboard-hint"
      tabIndex={0}
      onPointerDown={() => {
        pointerFocus.current = true
        setTimeout(() => (pointerFocus.current = false), 0)
      }}
      onFocus={(e) => {
        // Mouse users keep the arrows for seeking: only keyboard focus makes the map the arrow-key target.
        if (pointerFocus.current && e.target === e.currentTarget) e.currentTarget.blur()
      }}
      onKeyDown={(e) => {
        const map = mapRef.current
        if (!map || e.target !== e.currentTarget || e.ctrlKey || e.metaKey || e.altKey) return
        const step = e.shiftKey ? PAN_STEP_PX * 3 : PAN_STEP_PX
        const pan = MAP_PAN_KEYS[e.key]
        if (pan) map.panBy([pan[0] * step, pan[1] * step])
        else if (e.key === "+" || e.key === "=") map.zoomIn()
        else if (e.key === "-" || e.key === "_") map.zoomOut()
        else return
        // Also keeps the global shortcuts (seek / speed) from acting on the same key.
        e.preventDefault()
      }}
      className="absolute inset-0 outline-none after:pointer-events-none after:absolute after:inset-0 after:z-10 focus-visible:after:ring-2 focus-visible:after:ring-ring focus-visible:after:ring-inset"
    >
      <p id="map-keyboard-hint" className="sr-only">
        Arrow keys pan the map, plus and minus zoom. Every aircraft on the map is listed in the Traffic tab.
      </p>
      <div ref={container} className="h-full w-full" data-testid="map-container" />
      <div ref={sectorInfo} className="pointer-events-none absolute bottom-3 left-3 max-w-[85%] rounded-lg border border-line-strong bg-card px-3 py-2 font-mono text-xs text-card-foreground empty:hidden" />
    </div>
  )
}

const PAN_STEP_PX = 100
const MAP_PAN_KEYS: Record<string, [number, number]> = {
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
}
