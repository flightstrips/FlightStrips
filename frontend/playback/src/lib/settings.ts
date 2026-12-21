import { DEFAULT_TRANSITION_ALTITUDE, clampTransitionAltitude } from "./level"
import { MAX_SECTOR_LEVEL } from "./vatglasses"
import { DEFAULT_GLIDE_DEG, clampGlideDeg } from "./glide-path"
import { DEFAULT_FINAL, type FinalAirportConfig, type FinalConfig } from "../separation/finals"

export type LabelMode = "off" | "callsign" | "full"

export interface SeparationSettings {
  /** Automatic mode: live infringement lines/badge and the background session scan. */
  auto: boolean
  /** "Close" warning margin above the horizontal minimum, NM. */
  marginNm: number
  /** "Close" warning margin above the vertical minimum, feet. */
  marginFt: number
  /** Ignore pairs where either aircraft is aerodrome traffic (below `aerodromeAglFt` AGL and within `aerodromeRadiusNm`). */
  excludeAerodrome: boolean
  aerodromeAglFt: number
  aerodromeRadiusNm: number
  /**
   * Reduced separation on final approach. Global parameters; per-airport overrides (on/off, runway subset) are keyed by ICAO
   * and persist across sessions (they are viewer preferences, not session-specific).
   */
  final: FinalConfig
}

export const DEFAULT_SEPARATION: SeparationSettings = {
  auto: true,
  marginNm: 1,
  marginFt: 500,
  excludeAerodrome: true,
  aerodromeAglFt: 2000,
  aerodromeRadiusNm: 8,
  final: DEFAULT_FINAL,
}

const num = (v: unknown, min: number, max: number, fallback: number) =>
  typeof v === "number" && Number.isFinite(v) ? Math.min(max, Math.max(min, v)) : fallback

export function sanitizeFinal(p: Partial<FinalConfig> | undefined | null): FinalConfig {
  const d = DEFAULT_FINAL
  const airports: Record<string, FinalAirportConfig> = {}
  const raw = p?.airports
  if (raw && typeof raw === "object") {
    for (const [icao, o] of Object.entries(raw)) {
      if (!/^[A-Z0-9]{3,4}$/.test(icao) || !o || typeof o !== "object") continue
      const entry: FinalAirportConfig = {}
      if (o.enabled === false) entry.enabled = false
      if (Array.isArray(o.runways)) entry.runways = o.runways.filter((r): r is string => typeof r === "string" && /^[0-9]{2}[LRC]?$/.test(r))
      if (entry.enabled === false || entry.runways) airports[icao] = entry
    }
  }
  return {
    enabled: typeof p?.enabled === "boolean" ? p.enabled : d.enabled,
    minimumNm: num(p?.minimumNm, 0.5, 5, d.minimumNm),
    withinNm: num(p?.withinNm, 1, 30, d.withinNm),
    lateralNm: num(p?.lateralNm, 0.1, 5, d.lateralNm),
    trackToleranceDeg: num(p?.trackToleranceDeg, 1, 90, d.trackToleranceDeg),
    maxHeightFt: num(p?.maxHeightFt, 500, 10000, d.maxHeightFt),
    airports,
  }
}

export function sanitizeSeparation(p: Partial<SeparationSettings> | undefined | null): SeparationSettings {
  const d = DEFAULT_SEPARATION
  return {
    auto: typeof p?.auto === "boolean" ? p.auto : d.auto,
    marginNm: num(p?.marginNm, 0, 10, d.marginNm),
    marginFt: num(p?.marginFt, 0, 2000, d.marginFt),
    excludeAerodrome: typeof p?.excludeAerodrome === "boolean" ? p.excludeAerodrome : d.excludeAerodrome,
    aerodromeAglFt: num(p?.aerodromeAglFt, 0, 10000, d.aerodromeAglFt),
    aerodromeRadiusNm: num(p?.aerodromeRadiusNm, 0, 30, d.aerodromeRadiusNm),
    final: sanitizeFinal(p?.final),
  }
}

/** Fixed playback speeds; the last button is the user's custom speed (default 100x, set by right-clicking it). */
export const SPEEDS = [1, 5, 25] as const
export const DEFAULT_CUSTOM_SPEED = 100
export const MIN_CUSTOM_SPEED = 1
export const MAX_CUSTOM_SPEED = 1000

/** Whole number in MIN_CUSTOM_SPEED..MAX_CUSTOM_SPEED, or null when `v` is not a usable speed. */
export function clampCustomSpeed(v: unknown): number | null {
  if (typeof v !== "number" || !Number.isFinite(v)) return null
  return Math.min(MAX_CUSTOM_SPEED, Math.max(MIN_CUSTOM_SPEED, Math.round(v)))
}

/** The speed buttons in order: the fixed speeds, then the custom one. */
export function speedOptions(customSpeed: number): number[] {
  return [...SPEEDS, customSpeed]
}

/** Next speed up (dir 1) or down (dir -1) from `current`, over the fixed and custom speeds in ascending order. */
export function stepSpeed(current: number, dir: 1 | -1, customSpeed: number): number {
  const all = [...new Set(speedOptions(customSpeed))].sort((a, b) => a - b)
  if (dir > 0) return all.find((s) => s > current) ?? all[all.length - 1]
  return [...all].reverse().find((s) => s < current) ?? all[0]
}

export interface ViewerSettings {
  /** false = recorded positions (default), true = interpolate between reports. */
  interpolate: boolean
  /** Trail length in seconds; 0 = off. */
  trailSeconds: number
  /** Leader line ahead of each aircraft along its track: a fixed distance (NM) or the distance flown in a time (minutes). */
  leader: LeaderSettings
  labels: LabelMode
  /** Arc on the selected aircraft's path where it is estimated to reach its cleared level. */
  levelOffArc: boolean
  /** Draw hold racetracks and held-aircraft rings (only has an effect when the attached sector defines holds). */
  showHolds: boolean
  /** Outline the lateral airspace of the separation-scope position on the map. */
  showAirspace: boolean
  onlineSectors: boolean
  sectorLevel: number
  /** Fetch aircraft photos (Planespotters) and airline logos (Kiwi). Off = no external requests at all. */
  loadMedia: boolean
  /** Basemap: "outline" (coastlines, borders, optional names) or "detailed" (full Protomaps style). */
  basemap: "outline" | "detailed"
  /** Country / city / sea names on the basemap. */
  placeNames: boolean
  /** Transition altitude, feet (1000-18000): levels at/above it are shown as flight levels, below as altitudes. */
  transitionAltitude: number
  /** Glide path angle the final approach view draws for runways without an approach path in the sector package, degrees (2-7). */
  glidePathDeg: number
  /** Separation tool (automatic mode, warning margins, aerodrome exclusion). */
  separation: SeparationSettings
  /** Speed of the last playback-speed button (right-click it to change). */
  customSpeed: number
  /** Single-character keyboard shortcuts (K, J, L, F, T, /, ?, - and +). Space, arrows and Esc always work. WCAG 2.1.4. */
  characterShortcuts: boolean
}

export const DEFAULT_SETTINGS: ViewerSettings = {
  interpolate: false,
  trailSeconds: 120,
  leader: { unit: "nm", length: 0 },
  labels: "full",
  levelOffArc: true,
  showHolds: true,
  showAirspace: true,
  onlineSectors: false,
  sectorLevel: 180,
  loadMedia: true,
  basemap: "outline",
  placeNames: true,
  transitionAltitude: DEFAULT_TRANSITION_ALTITUDE,
  glidePathDeg: DEFAULT_GLIDE_DEG,
  separation: DEFAULT_SEPARATION,
  customSpeed: DEFAULT_CUSTOM_SPEED,
  characterShortcuts: true,
}

export const TRAIL_OPTIONS = [
  { value: 0, label: "Off" },
  { value: 60, label: "1 min" },
  { value: 120, label: "2 min" },
  { value: 300, label: "5 min" },
  { value: 600, label: "10 min" },
  { value: 1800, label: "30 min" },
] as const

export type LeaderUnit = "nm" | "min"

export interface LeaderSettings {
  unit: LeaderUnit
  /** NM or minutes depending on `unit`; 0 = off. */
  length: number
}

/** Selectable leader lengths per unit (0 = off is offered separately). */
export const LEADER_OPTIONS: Record<LeaderUnit, readonly number[]> = {
  nm: [1, 2, 3, 5, 10, 20],
  min: [0.5, 1, 2, 3, 5],
}

/** The leader and label choices as both map menus (Layers and the right-click menu) word them. */
export const LABEL_OPTIONS: { value: LabelMode; label: string }[] = [
  { value: "off", label: "Off" },
  { value: "callsign", label: "Callsign" },
  { value: "full", label: "Full" },
]

export const leaderText = (l: LeaderSettings) => (l.length === 0 ? "Off" : l.unit === "nm" ? `${l.length} NM` : `${l.length} min`)
export const leaderKey = (l: LeaderSettings) => (l.length === 0 ? "off" : `${l.unit}:${l.length}`)
export const parseLeader = (key: string, current: LeaderSettings): LeaderSettings => {
  if (key === "off") return { unit: current.unit, length: 0 }
  const [unit, n] = key.split(":")
  return { unit: unit === "min" ? "min" : "nm", length: Number(n) }
}

export function sanitizeLeader(p: Partial<LeaderSettings> | undefined | null): LeaderSettings {
  const unit: LeaderUnit = p?.unit === "min" ? "min" : "nm"
  const length = typeof p?.length === "number" && (p.length === 0 || LEADER_OPTIONS[unit].includes(p.length)) ? p.length : 0
  return { unit, length }
}

const KEY = "session-viewer:settings:v1"

function safeLocal(): Storage | undefined {
  try {
    return typeof localStorage !== "undefined" ? localStorage : undefined
  } catch {
    return undefined
  }
}

export function loadSettings(storage: Pick<Storage, "getItem"> | undefined = safeLocal()): ViewerSettings {
  try {
    const raw = storage?.getItem(KEY)
    if (!raw) return DEFAULT_SETTINGS
    const p = JSON.parse(raw) as Partial<ViewerSettings>
    return {
      interpolate: typeof p.interpolate === "boolean" ? p.interpolate : DEFAULT_SETTINGS.interpolate,
      trailSeconds:
        typeof p.trailSeconds === "number" && TRAIL_OPTIONS.some((o) => o.value === p.trailSeconds)
          ? p.trailSeconds
          : DEFAULT_SETTINGS.trailSeconds,
      leader: sanitizeLeader(p.leader),
      customSpeed: clampCustomSpeed(p.customSpeed) ?? DEFAULT_CUSTOM_SPEED,
      labels:
        p.labels === "off" || p.labels === "callsign" || p.labels === "full" ? p.labels : DEFAULT_SETTINGS.labels,
      levelOffArc: typeof p.levelOffArc === "boolean" ? p.levelOffArc : DEFAULT_SETTINGS.levelOffArc,
      showHolds: typeof p.showHolds === "boolean" ? p.showHolds : DEFAULT_SETTINGS.showHolds,
      showAirspace: typeof p.showAirspace === "boolean" ? p.showAirspace : DEFAULT_SETTINGS.showAirspace,
      onlineSectors: p.onlineSectors === true,
      sectorLevel: typeof p.sectorLevel === "number" && Number.isInteger(p.sectorLevel) && p.sectorLevel >= 0 && p.sectorLevel <= MAX_SECTOR_LEVEL
        ? p.sectorLevel : DEFAULT_SETTINGS.sectorLevel,
      loadMedia: typeof p.loadMedia === "boolean" ? p.loadMedia : DEFAULT_SETTINGS.loadMedia,
      basemap: p.basemap === "outline" || p.basemap === "detailed" ? p.basemap : DEFAULT_SETTINGS.basemap,
      placeNames: typeof p.placeNames === "boolean" ? p.placeNames : DEFAULT_SETTINGS.placeNames,
      transitionAltitude:
        typeof p.transitionAltitude === "number" && Number.isFinite(p.transitionAltitude)
          ? clampTransitionAltitude(p.transitionAltitude)
          : DEFAULT_SETTINGS.transitionAltitude,
      glidePathDeg: clampGlideDeg(p.glidePathDeg),
      separation: sanitizeSeparation(p.separation),
      characterShortcuts: typeof p.characterShortcuts === "boolean" ? p.characterShortcuts : DEFAULT_SETTINGS.characterShortcuts,
    }
  } catch {
    return DEFAULT_SETTINGS
  }
}

export function saveSettings(s: ViewerSettings, storage: Pick<Storage, "setItem"> | undefined = safeLocal()) {
  try {
    storage?.setItem(KEY, JSON.stringify(s))
  } catch {
    /* storage unavailable: settings simply don't persist */
  }
}
