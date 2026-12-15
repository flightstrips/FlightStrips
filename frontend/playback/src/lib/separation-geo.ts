import type { FC } from "@/lib/geo"
import type { LiveSeparation, LivePair } from "@/lib/separation-live"

export interface SepLineFeature {
  type: "Feature"
  properties: { key: string; status: string; manual: number }
  geometry: { type: "LineString"; coordinates: [number, number][] }
}
export interface SepLabelFeature {
  type: "Feature"
  properties: { key: string; status: string; label: string }
  geometry: { type: "Point"; coordinates: [number, number] }
}
export interface SepRingFeature {
  type: "Feature"
  properties: { id: string; kind: "infringement" | "set" }
  geometry: { type: "Point"; coordinates: [number, number] }
}

export interface SeparationOverlay {
  lines: FC<SepLineFeature>
  labels: FC<SepLabelFeature>
}

const fc = <T,>(features: T[]): FC<T> => ({ type: "FeatureCollection", features }) as FC<T>

export const EMPTY_SEPARATION_OVERLAY: SeparationOverlay = { lines: fc([]), labels: fc([]) }

/** Status colours (match the destructive / warning / primary tokens; map layers cannot read CSS variables). */
export const SEP_COLORS = {
  dark: { ok: "#22d07a", close: "#f5b82e", infringement: "#ff6f61", set: "#5eb8ff", halo: "#0b0e10" },
  light: { ok: "#0b7a43", close: "#8a5a00", infringement: "#bf2a1c", set: "#0b66b8", halo: "#ffffff" },
} as const

/** "3.2 NM / 600 ft" (vertical rounded to 100 ft). */
export function pairLabel(distanceNm: number, verticalFt: number): string {
  return `${distanceNm.toFixed(1)} NM / ${Math.round(verticalFt / 100) * 100} ft`
}

function labelOf(p: LivePair): string {
  const base = pairLabel(p.result.distanceNm, p.result.verticalFt)
  return p.formation ? `FORM ${base}` : base
}

/** Formation-like pairs use the amber "close" colour instead of infringement red. */
const lineStatus = (p: LivePair) => (p.formation && p.result.status === "infringement" ? "close" : p.result.status)

/** Lines, midpoint labels and rings for the map. `isVisible` drops automatic pairs with a hidden end (manual pairs always show). */
export function buildSeparationOverlay(live: LiveSeparation, isVisible?: (id: string) => boolean): SeparationOverlay {
  const lines: SepLineFeature[] = []
  const labels: SepLabelFeature[] = []
  for (const p of live.pairs) {
    if (p.source === "auto" && isVisible && !(isVisible(p.a) && isVisible(p.b))) continue
    lines.push({
      type: "Feature",
      properties: { key: p.key, status: lineStatus(p), manual: p.source === "manual" ? 1 : 0 },
      geometry: { type: "LineString", coordinates: [p.from, p.to] },
    })
    labels.push({
      type: "Feature",
      properties: { key: p.key, status: lineStatus(p), label: labelOf(p) },
      geometry: { type: "Point", coordinates: [p.lon, p.lat] },
    })
  }
  return { lines: fc(lines), labels: fc(labels) }
}

/** Ring markers: red for aircraft in an infringing pair, a distinct ring for the manual selection. Needs positions. */
export function buildSeparationRings(
  live: Pick<LiveSeparation, "infringingIds">,
  setIds: readonly string[],
  positions: ReadonlyMap<string, [number, number]>,
  isVisible?: (id: string) => boolean,
): FC<SepRingFeature> {
  const features: SepRingFeature[] = []
  for (const id of live.infringingIds) {
    const at = positions.get(id)
    if (!at || (isVisible && !isVisible(id))) continue
    features.push({ type: "Feature", properties: { id, kind: "infringement" }, geometry: { type: "Point", coordinates: at } })
  }
  for (const id of setIds) {
    const at = positions.get(id)
    if (at) features.push({ type: "Feature", properties: { id, kind: "set" }, geometry: { type: "Point", coordinates: at } })
  }
  return fc(features)
}
