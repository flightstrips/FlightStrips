/**
 * Level display rule (single source of truth for every place a level is shown).
 *
 * At or above the transition altitude (pressure altitude >= TA; true altitude when the pressure altitude is
 * unknown) the level is a flight level from the pressure altitude: "FL360". Below it the level is the true
 * altitude (a QNH altitude, close enough for replay): "4000 ft".
 *
 * Compact form (map labels, hundreds of feet): "360" for a flight level, "A40" for an altitude, "A05" for 500 ft.
 */

export const DEFAULT_TRANSITION_ALTITUDE = 5000
export const MIN_TRANSITION_ALTITUDE = 1000
export const MAX_TRANSITION_ALTITUDE = 18000

export interface LevelState {
  /** True altitude, feet. */
  altitude: number
  /** Pressure altitude, feet; undefined when unknown. */
  pressureAltitude?: number
}

export interface LevelSettings {
  transitionAltitude: number
}

export function clampTransitionAltitude(v: number): number {
  if (!Number.isFinite(v)) return DEFAULT_TRANSITION_ALTITUDE
  return Math.min(MAX_TRANSITION_ALTITUDE, Math.max(MIN_TRANSITION_ALTITUDE, Math.round(v)))
}

export type Level = { kind: "fl"; hundreds: number } | { kind: "alt"; feet: number } | { kind: "unknown" }

/** Classifies a state against the transition altitude. FL is rounded to the nearest 100 ft. */
export function classifyLevel(state: LevelState, settings: LevelSettings): Level {
  if (!state) return { kind: "unknown" }
  const pressure = state.pressureAltitude !== undefined && Number.isFinite(state.pressureAltitude) ? state.pressureAltitude : undefined
  const reference = pressure ?? (Number.isFinite(state.altitude) ? state.altitude : undefined)
  if (reference === undefined) return { kind: "unknown" }
  if (reference >= settings.transitionAltitude) return { kind: "fl", hundreds: Math.max(0, Math.round(reference / 100)) }
  return { kind: "alt", feet: Math.round(Number.isFinite(state.altitude) ? state.altitude : reference) }
}

const pad = (n: number, w: number) => String(Math.max(0, n)).padStart(w, "0")

/** "FL360" at/above the transition altitude, "4,000 ft" below it, "—" when unknown. */
export function formatLevel(state: LevelState, settings: LevelSettings): string {
  const l = classifyLevel(state, settings)
  if (l.kind === "fl") return `FL${pad(l.hundreds, 3)}`
  if (l.kind === "alt") return `${l.feet.toLocaleString("en-US")} ft`
  return "—"
}

/** Compact label form: "360" (flight level), "A40" (altitude, hundreds of feet), "---" when unknown. */
export function formatLevelShort(state: LevelState, settings: LevelSettings): string {
  const l = classifyLevel(state, settings)
  if (l.kind === "fl") return pad(l.hundreds, 3)
  if (l.kind === "alt") return `A${pad(Math.round(l.feet / 100), 2)}`
  return "---"
}
