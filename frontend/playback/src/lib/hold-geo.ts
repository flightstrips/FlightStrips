import type { AircraftState } from "@/lib/core-types"
import type { FC } from "@/lib/geo"
import type { HoldDefinition } from "@/lib/holds-api"
import type { VisibilityFn } from "@/lib/traffic-view"

export interface HoldLineFeature {
  type: "Feature"
  properties: { id: string; fix: string }
  geometry: { type: "LineString"; coordinates: [number, number][] }
}
export interface HoldFixFeature {
  type: "Feature"
  properties: { fix: string; name: string; lon: number; lat: number }
  geometry: { type: "Point"; coordinates: [number, number] }
}
export interface HoldOverlay {
  lines: FC<HoldLineFeature>
  fixes: FC<HoldFixFeature>
}
export interface HeldFeature {
  type: "Feature"
  properties: { id: string }
  geometry: { type: "Point"; coordinates: [number, number] }
}

export const EMPTY_HOLD_OVERLAY: HoldOverlay = {
  lines: { type: "FeatureCollection", features: [] },
  fixes: { type: "FeatureCollection", features: [] },
}

/** Muted violet: distinct from the SID (amber) and STAR (teal) colours, readable on dark and light basemaps. */
export const HOLD_COLORS = {
  dark: { line: "#b9a6e8", ring: "#b9a6e8", halo: "#0b0e10" },
  light: { line: "#6d28d9", ring: "#6d28d9", halo: "#ffffff" },
} as const

/** Racetrack lines from the sector hold diagrams plus one labelled point per fix (once, with its fix name). */
export function buildHoldOverlay(defs: readonly HoldDefinition[] | undefined): HoldOverlay {
  if (!defs || defs.length === 0) return EMPTY_HOLD_OVERLAY
  const lines: HoldLineFeature[] = []
  const fixes: HoldFixFeature[] = []
  const labelled = new Set<string>()
  for (const d of defs) {
    for (const seg of d.diagram ?? []) {
      if (seg.length >= 2) lines.push({ type: "Feature", properties: { id: d.id, fix: d.fix }, geometry: { type: "LineString", coordinates: seg } })
    }
    if (labelled.has(d.fix)) continue
    const at: [number, number] | undefined =
      d.lat !== undefined && d.lon !== undefined ? [d.lon, d.lat] : d.diagram?.find((s) => s.length > 0)?.[0]
    if (!at) continue
    labelled.add(d.fix)
    fixes.push({ type: "Feature", properties: { fix: d.fix, name: d.fix, lon: at[0], lat: at[1] }, geometry: { type: "Point", coordinates: at } })
  }
  return { lines: { type: "FeatureCollection", features: lines }, fixes: { type: "FeatureCollection", features: fixes } }
}

/** Ring markers under aircraft that are currently in a hold's Hold column (filtered-out aircraft get none). */
export function buildHeldCollection(
  states: readonly AircraftState[],
  held: ReadonlySet<string> | undefined,
  visibility: VisibilityFn | null | undefined,
): FC<HeldFeature> {
  const features: HeldFeature[] = []
  if (held && held.size > 0) {
    for (const s of states) {
      if (!held.has(s.trackId)) continue
      if (visibility && visibility(s.trackId) === "hide") continue
      features.push({ type: "Feature", properties: { id: s.trackId }, geometry: { type: "Point", coordinates: [s.lon, s.lat] } })
    }
  }
  return { type: "FeatureCollection", features }
}
