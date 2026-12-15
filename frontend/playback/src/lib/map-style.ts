import type { StyleSpecification } from "maplibre-gl"
import { layers as basemapLayers, namedFlavor, type Flavor } from "@protomaps/basemaps"
import type { MapConfig } from "./config"

/** Radar-scope background (matches --scope in index.css). */
export const SCOPE_BG = "#12161a"

const DARK_FLAVORS = new Set(["dark", "black", "grayscale"])

/**
 * Protomaps flavor, re-tinted into a muted slate "radar scope" for the dark flavors: land and water differ by
 * a few lightness steps, roads/buildings sit just above the land, labels are low-contrast grey. Aircraft and
 * overlays stay the brightest things on screen. Light flavors are used as shipped.
 */
export function scopeFlavor(name: string): Flavor {
  const base = namedFlavor(name)
  if (!DARK_FLAVORS.has(name)) return base
  const land = "#171c20"
  const landAlt = "#1a2024"
  const road = "#242b30"
  const roadMajor = "#2c353b"
  const casing = "#14181b"
  const label = "#76828a"
  const halo = "#12161a"
  return {
    ...base,
    background: SCOPE_BG,
    earth: land,
    park_a: landAlt, park_b: landAlt, wood_a: landAlt, wood_b: landAlt, scrub_a: land, scrub_b: land,
    hospital: land, industrial: land, school: land, zoo: land, military: land, pedestrian: land,
    glacier: landAlt, sand: land, beach: land,
    water: "#10151a",
    aerodrome: "#1d252a",
    runway: "#3a464d",
    pier: road,
    buildings: "#1c2226",
    minor_service: road, minor_a: road, minor_b: road, other: road, link: road,
    major: roadMajor, highway: "#323d44",
    minor_service_casing: casing, minor_casing: casing, link_casing: casing,
    major_casing_early: casing, major_casing_late: casing, highway_casing_early: casing, highway_casing_late: casing,
    railway: "#2a3237",
    boundaries: "#4a565d",
    roads_label_minor: label, roads_label_minor_halo: halo,
    roads_label_major: label, roads_label_major_halo: halo,
    ocean_label: "#56626a",
    subplace_label: label, subplace_label_halo: halo,
    city_label: "#8e9aa1", city_label_halo: halo,
    state_label: "#5f6b73", state_label_halo: halo,
    country_label: "#6a767e",
    address_label: label, address_label_halo: halo,
  }
}

export type BasemapMode = "outline" | "detailed"

/** Coastline / lake-shore outline drawn from the earth polygons (outline mode only). */
const OUTLINE_LAYER_ID = "es-outline-coast"
/** Airport ground layout drawn in outline mode (OSM aerodrome area, runway and taxiway centrelines, taxiway names). */
const AIRPORT_LAYER_IDS = ["es-aerodrome", "es-taxiway", "es-runway", "es-taxiway-label"] as const
const OUTLINE_ONLY = new Set<string>([OUTLINE_LAYER_ID, ...AIRPORT_LAYER_IDS])
/** Basemap layers shown in outline mode (besides the outline-only layers). */
const OUTLINE_BASE = new Set(["background", "earth", "water", "boundaries_country", "boundaries"])
/** Place / water name layers, governed by the "place names" switch in both modes. */
const NAME_LAYERS = new Set([
  "places_country",
  "places_region",
  "places_locality",
  "places_subplace",
  "water_label_ocean",
  "water_label_lakes",
  "earth_label_islands",
])
/** Of the name layers, the ones that fit the sparse outline mode. */
const OUTLINE_NAMES = new Set(["places_country", "places_locality", "water_label_ocean"])

/**
 * Visibility of a basemap layer for a mode. Outline mode: land/sea, a coastline line, borders and (optionally) a few
 * names; no roads, shields, buildings, land use or POIs. Detailed mode: the full Protomaps style.
 * Returns undefined for layers that are not part of the basemap (aircraft, procedures, holds...).
 */
export function basemapLayerVisible(id: string, mode: BasemapMode, placeNames: boolean, basemapIds: ReadonlySet<string>): boolean | undefined {
  if (OUTLINE_ONLY.has(id)) return mode === "outline"
  if (!basemapIds.has(id)) return undefined
  if (NAME_LAYERS.has(id)) return placeNames && (mode === "detailed" || OUTLINE_NAMES.has(id))
  return mode === "detailed" || OUTLINE_BASE.has(id)
}

/** Ids of every basemap layer in a style built by `buildStyle` (used to scope visibility changes). */
export function basemapLayerIds(style: StyleSpecification): Set<string> {
  return new Set(style.layers.map((l) => l.id))
}

/**
 * Basemap style. With no PMTiles URL this is deliberately just a flat background: the app never
 * substitutes a stand-in map. Both basemap modes live in one style and are switched with layer visibility, so a
 * mode change never reloads the style (and never drops the app's own layers).
 */
export function buildStyle(config: MapConfig, mode: BasemapMode = "outline", placeNames = true): StyleSpecification {
  const base: StyleSpecification = {
    version: 8,
    glyphs: config.glyphsUrl,
    sprite: config.spriteUrl,
    sources: {},
    layers: [{ id: "background", type: "background", paint: { "background-color": SCOPE_BG } }],
  }
  if (!config.pmtilesUrl) {
    // No basemap configured: draw nothing but a flat background. Never a stand-in map.
    delete (base as { sprite?: string }).sprite
    return base
  }
  base.sources = {
    protomaps: {
      type: "vector",
      url: `pmtiles://${config.pmtilesUrl}`,
      attribution: config.attribution,
    },
  }
  const flavor = scopeFlavor(config.flavor)
  const layers = basemapLayers("protomaps", flavor, { lang: "en" })
  // Coastline outline right above the water fill (EuroScope-style scope geography).
  const waterIdx = layers.findIndex((l) => l.id === "water")
  layers.splice(waterIdx < 0 ? 1 : waterIdx + 1, 0, {
    id: OUTLINE_LAYER_ID,
    type: "line",
    source: "protomaps",
    "source-layer": "earth",
    paint: {
      "line-color": DARK_FLAVORS.has(config.flavor) ? "#46525a" : "#8a959c",
      "line-width": ["interpolate", ["linear"], ["zoom"], 3, 0.6, 8, 1, 12, 1.4],
    },
  })
  // Airport ground layout (OSM data in the same archive): runways bold, taxiways thin, taxiway names close in.
  // Runway/taxiway lines exist in the tiles from z10/z11, so the stock Protomaps minzooms (taxiways from z13) are not used.
  const dark = DARK_FLAVORS.has(config.flavor)
  const isAeroway = (detail: string) => ["all", ["==", ["get", "kind"], "aeroway"], ["==", ["get", "kind_detail"], detail]]
  layers.splice(waterIdx < 0 ? 2 : waterIdx + 2, 0,
    {
      id: "es-aerodrome",
      type: "fill",
      source: "protomaps",
      "source-layer": "landuse",
      filter: ["==", ["get", "kind"], "aerodrome"],
      paint: { "fill-color": dark ? "#1b2226" : "#d3d9dc", "fill-outline-color": dark ? "#2f393f" : "#aab3b9" },
    },
    {
      id: "es-taxiway",
      type: "line",
      source: "protomaps",
      "source-layer": "roads",
      minzoom: 11,
      filter: isAeroway("taxiway") as never,
      layout: { "line-cap": "round", "line-join": "round" },
      paint: {
        "line-color": dark ? "#3e4a51" : "#8a959c",
        "line-width": ["interpolate", ["exponential", 1.6], ["zoom"], 11, 0.4, 13, 1.2, 15, 4, 17, 10],
      },
    },
    {
      id: "es-runway",
      type: "line",
      source: "protomaps",
      "source-layer": "roads",
      minzoom: 8,
      filter: isAeroway("runway") as never,
      layout: { "line-cap": "butt" },
      paint: {
        "line-color": dark ? "#68757d" : "#5a666e",
        "line-width": ["interpolate", ["exponential", 1.6], ["zoom"], 8, 0.8, 11, 2.5, 13, 6, 15, 18, 17, 50],
      },
    },
  )
  const labelFont = (layers.find((l) => l.id === "places_locality")?.layout as { "text-font"?: string[] } | undefined)?.["text-font"] ?? ["Noto Sans Regular"]
  layers.push({
    id: "es-taxiway-label",
    type: "symbol",
    source: "protomaps",
    "source-layer": "roads",
    minzoom: 14,
    filter: ["all", isAeroway("taxiway"), ["has", "name"]] as never,
    layout: { "symbol-placement": "line", "text-field": ["get", "name"], "text-font": labelFont, "text-size": 11, "symbol-spacing": 250 },
    paint: { "text-color": dark ? "#9aa5ac" : "#3c474f", "text-halo-color": dark ? SCOPE_BG : "#e6e9eb", "text-halo-width": 1.2 },
  })
  const ids = basemapLayerIds({ ...base, layers })
  for (const layer of layers) {
    const visible = basemapLayerVisible(layer.id, mode, placeNames, ids)
    if (visible === undefined) continue
    layer.layout = { ...(layer.layout ?? {}), visibility: visible ? "visible" : "none" } as never
  }
  base.layers = layers
  return base
}

