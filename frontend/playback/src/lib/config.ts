/**
 * Build-time map configuration. All values come from Vite env vars so that the
 * same static bundle can be pointed at any PMTiles archive without code changes.
 */

import { runtimeConfig } from "@/runtime-config"

export interface MapConfig {
  /** HTTPS URL of a Protomaps PMTiles archive, or null when not configured. */
  pmtilesUrl: string | null
  /** Protomaps basemap flavor (light | dark | white | grayscale | black). */
  flavor: string
  glyphsUrl: string
  spriteUrl: string
  attribution: string
}

// Official Protomaps basemaps-assets, documented at docs.protomaps.com/basemaps/maplibre.
// Served from GitHub Pages with `Access-Control-Allow-Origin: *`. Self-host them and
// override via env if you need the viewer to work fully offline.
export const DEFAULT_GLYPHS_URL =
  "https://protomaps.github.io/basemaps-assets/fonts/{fontstack}/{range}.pbf"
export const DEFAULT_SPRITE_BASE = "https://protomaps.github.io/basemaps-assets/sprites/v4"

export const DEFAULT_ATTRIBUTION =
  '<a href="https://protomaps.com" target="_blank" rel="noreferrer">Protomaps</a> © <a href="https://openstreetmap.org" target="_blank" rel="noreferrer">OpenStreetMap</a>'

export const FLAVORS = ["light", "dark", "white", "grayscale", "black"] as const

/** Normalise a raw env value: trim, drop blanks and an optional `pmtiles://` prefix. */
export function normalisePmtilesUrl(raw: string | undefined | null): string | null {
  const value = (raw ?? "").trim().replace(/^pmtiles:\/\//i, "")
  return value.length > 0 ? value : null
}

export function readMapConfig(
  env: Record<string, string | undefined> = import.meta.env as Record<string, string | undefined>,
): MapConfig {
  const flavorRaw = (env.VITE_MAP_FLAVOR ?? "").trim().toLowerCase()
  const flavor = (FLAVORS as readonly string[]).includes(flavorRaw) ? flavorRaw : "dark"
  return {
    pmtilesUrl: normalisePmtilesUrl(env.VITE_PMTILES_URL),
    flavor,
    glyphsUrl: (env.VITE_MAP_GLYPHS_URL ?? "").trim() || DEFAULT_GLYPHS_URL,
    spriteUrl: (env.VITE_MAP_SPRITE_URL ?? "").trim() || `${DEFAULT_SPRITE_BASE}/${flavor}`,
    attribution: (env.VITE_MAP_ATTRIBUTION ?? "").trim() || DEFAULT_ATTRIBUTION,
  }
}

export const mapConfig: MapConfig = readMapConfig({ ...(import.meta.env as Record<string, string | undefined>), ...(runtimeConfig.pmtilesUrl ? { VITE_PMTILES_URL: runtimeConfig.pmtilesUrl } : {}) })
