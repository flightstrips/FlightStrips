import type { NavPoint, Procedure, SectorPackage, TrackAssignment } from "@/sector/types"
import type { FC } from "@/lib/geo"

export interface ProcLineProps {
  id: string
  kind: "SID" | "STAR"
  name: string
  /** 1 for the selected aircraft's own procedure(s). */
  sel: 0 | 1
}
export interface ProcLineFeature {
  type: "Feature"
  properties: ProcLineProps
  geometry: { type: "LineString"; coordinates: [number, number][] }
}
export interface ProcFixFeature {
  type: "Feature"
  properties: { name: string; kind: "SID" | "STAR"; sel: 0 | 1; lon: number; lat: number }
  geometry: { type: "Point"; coordinates: [number, number] }
}
export interface ProcedureOverlay {
  lines: FC<ProcLineFeature>
  fixes: FC<ProcFixFeature>
}

/** All-procedures view chosen in the Display menu. `runway: null` = every runway of the airport. */
export interface ProcedureView {
  airport: string
  runway: string | null
}

export const EMPTY_OVERLAY: ProcedureOverlay = {
  lines: { type: "FeatureCollection", features: [] },
  fixes: { type: "FeatureCollection", features: [] },
}

/** Dark/light aware colours for the two procedure kinds (SID warm, STAR cool; STAR is also dashed). */
export const PROCEDURE_COLORS = {
  dark: { SID: "#e0a53a", STAR: "#4ec9c0", halo: "#0b0e10" },
  light: { SID: "#b45309", STAR: "#0f766e", halo: "#ffffff" },
} as const
export const isLightFlavor = (flavor: string) => flavor === "light" || flavor === "white"

const indexCache = new WeakMap<SectorPackage, Map<string, NavPoint[]>>()
function navIndex(sector: Pick<SectorPackage, "navPoints">): Map<string, NavPoint[]> {
  const key = sector as SectorPackage
  let m = indexCache.get(key)
  if (!m) {
    m = new Map()
    for (const p of sector.navPoints) {
      const k = p.name.toUpperCase()
      const list = m.get(k)
      if (list) list.push(p)
      else m.set(k, [p])
    }
    indexCache.set(key, m)
  }
  return m
}

const keyOf = (lon: number, lat: number) => `${lon.toFixed(5)},${lat.toFixed(5)}`

/** The procedure ids named by one aircraft's assignment (SID and/or STAR). */
export function assignedProcedureIds(a: TrackAssignment | undefined): string[] {
  const ids: string[] = []
  if (a?.sid?.procedureId) ids.push(a.sid.procedureId)
  if (a?.star?.procedureId) ids.push(a.star.procedureId)
  return ids
}

/** Procedures to draw: the selected aircraft's own, plus (optionally) every procedure of one airport/runway. */
export function selectProcedures(
  sector: Pick<SectorPackage, "procedures"> | undefined,
  selectedAssignment: TrackAssignment | undefined,
  view: ProcedureView | null,
): { procedure: Procedure; sel: boolean }[] {
  if (!sector) return []
  const own = new Set(assignedProcedureIds(selectedAssignment))
  const out: { procedure: Procedure; sel: boolean }[] = []
  for (const p of sector.procedures) {
    const sel = own.has(p.id)
    const inView = !!view && p.airport === view.airport && (view.runway === null || p.runway === view.runway)
    if (sel || inView) out.push({ procedure: p, sel })
  }
  return out
}

/** Procedures to draw from an explicit list (already restricted to enabled kinds and checked ids) plus the selected aircraft's own. */
export function selectShownProcedures(
  sector: Pick<SectorPackage, "procedures"> | undefined,
  selectedAssignment: TrackAssignment | undefined,
  shown: readonly Procedure[],
): { procedure: Procedure; sel: boolean }[] {
  if (!sector) return []
  const own = new Set(assignedProcedureIds(selectedAssignment))
  const ids = new Set(shown.map((p) => p.id))
  return sector.procedures.filter((p) => own.has(p.id) || ids.has(p.id)).map((procedure) => ({ procedure, sel: own.has(procedure.id) }))
}

/** GeoJSON for the chosen procedures: the diagram when the sector has one, else the resolved fix-to-fix path. */
export function buildProcedureOverlay(
  sector: Pick<SectorPackage, "navPoints"> | undefined,
  chosen: readonly { procedure: Procedure; sel: boolean }[],
): ProcedureOverlay {
  if (!sector || chosen.length === 0) return EMPTY_OVERLAY
  const idx = navIndex(sector)
  const lines: ProcLineFeature[] = []
  const fixes: ProcFixFeature[] = []
  const seenFix = new Set<string>()
  for (const { procedure: p, sel } of chosen) {
    const props: ProcLineProps = { id: p.id, kind: p.kind, name: p.name, sel: sel ? 1 : 0 }
    const segs = p.diagram && p.diagram.length > 0 ? p.diagram : p.path.length >= 2 ? [p.path] : []
    for (const seg of segs) {
      if (seg.length >= 2) lines.push({ type: "Feature", properties: props, geometry: { type: "LineString", coordinates: seg } })
    }
    // Fix labels: only for fixes whose position lies on the resolved path, so a duplicated fix name elsewhere is never drawn.
    const onPath = new Set(p.path.map(([lon, lat]) => keyOf(lon, lat)))
    for (const name of p.fixes) {
      const hit = idx.get(name.toUpperCase())?.find((n) => onPath.has(keyOf(n.lon, n.lat)))
      if (!hit) continue
      const k = `${p.kind}|${name}|${keyOf(hit.lon, hit.lat)}`
      if (seenFix.has(k)) continue
      seenFix.add(k)
      fixes.push({ type: "Feature", properties: { name, kind: p.kind, sel: sel ? 1 : 0, lon: hit.lon, lat: hit.lat }, geometry: { type: "Point", coordinates: [hit.lon, hit.lat] } })
    }
  }
  return { lines: { type: "FeatureCollection", features: lines }, fixes: { type: "FeatureCollection", features: fixes } }
}

/** Second label line for the selected aircraft, e.g. "SID LANGO2C RWY 22R · STAR (none)". */
export function procedureSummary(a: TrackAssignment | undefined): string | undefined {
  if (!a) return undefined
  const part = (label: string, p: TrackAssignment["sid"]) => (p?.name ? `${label} ${p.name}${p.runway ? ` ${p.runway}` : ""}` : undefined)
  const parts = [part("SID", a.sid), part("STAR", a.star)].filter(Boolean)
  return parts.length ? parts.join("  ") : undefined
}
