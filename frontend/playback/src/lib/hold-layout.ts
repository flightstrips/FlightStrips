import { DEFAULT_TRANSITION_ALTITUDE, formatLevelShort, type LevelSettings } from "@/lib/level"
import type { HoldAircraft, HoldColumn, HoldDefinition } from "@/lib/holds-api"

/** Pixel height of one aircraft entry; a level row grows by this much per stacked entry. */
export const ENTRY_H = 18
/** Levels are drawn every 10 flight levels (1,000 ft). */
export const LEVEL_STEP = 10

export const HOLD_COLUMNS: { key: HoldColumn; label: string }[] = [
  { key: "approaching", label: "Approaching Hold" },
  { key: "holding", label: "Hold" },
  { key: "leaving", label: "Leave Hold" },
]

const pad2 = (n: number) => String(Math.max(0, Math.round(n))).padStart(2, "0")
const pad3 = (n: number) => String(Math.max(0, Math.round(n))).padStart(3, "0")

/** Feet -> flight level number rounded to the nearest 1,000 ft (a multiple of 10). */
export const levelOf = (feet: number): number => Math.round(feet / 1000) * LEVEL_STEP
/** Flight level (hundreds of feet) as the 3-digit label used on the scale and in entries. */
export const flLabel = (level: number, settings?: LevelSettings): string => (settings && level * 100 < settings.transitionAltitude ? `A${pad2(level)}` : pad3(level))
/** Feet -> 3-digit hundreds-of-feet label ("11000" -> "110"); with settings, below the transition altitude "A40" like own levels. */
export const feetLabel = (feet: number, settings?: LevelSettings): string =>
  settings && feet < settings.transitionAltitude ? `A${pad2(feet / 100)}` : pad3(feet / 100)

/** Scale range in flight levels (multiples of 10), fitted to the definition band(s) and aircraft with a one-level margin. */
export function scaleRange(defs: readonly HoldDefinition[], aircraft: readonly HoldAircraft[]): { bottom: number; top: number } {
  const fls: number[] = []
  for (const d of defs) {
    if (d.minAlt !== undefined) fls.push(d.minAlt / 100)
    if (d.maxAlt !== undefined) fls.push(d.maxAlt / 100)
  }
  for (const a of aircraft) fls.push(a.blockLow / 100, a.blockHigh / 100, a.altitude / 100)
  if (fls.length === 0) return { bottom: 50, top: 150 }
  const bottom = Math.max(0, Math.floor(Math.min(...fls) / LEVEL_STEP) * LEVEL_STEP - LEVEL_STEP)
  const top = Math.ceil(Math.max(...fls) / LEVEL_STEP) * LEVEL_STEP + LEVEL_STEP
  return { bottom, top: Math.max(top, bottom + 2 * LEVEL_STEP) }
}

export interface EntryText {
  callsign: string
  /** Cleared level label ("110"), "APP" for an approach clearance, or the aircraft's own level when none is cleared. */
  level: string
  arrow: "↓" | "↑" | ""
  eat?: string
}

/** Level text for an aircraft's own level: "360" at/above the transition altitude, "A40" below (see lib/level). */
export function ownLevelLabel(a: HoldAircraft, settings: LevelSettings): string {
  // `altitude` is already pressure altitude when known, else true altitude, so it serves as the reference level.
  return formatLevelShort({ altitude: a.trueAltitude ?? a.altitude, pressureAltitude: a.altitude }, settings)
}

export function entryText(a: HoldAircraft, settings: LevelSettings = { transitionAltitude: DEFAULT_TRANSITION_ALTITUDE }): EntryText {
  return {
    callsign: a.callsign,
    level: a.approachCleared ? "APP" : a.clearedLevel !== undefined ? feetLabel(a.clearedLevel, settings) : ownLevelLabel(a, settings),
    arrow: a.vertical === "descend" ? "↓" : a.vertical === "climb" ? "↑" : "",
    eat: a.eat,
  }
}

export interface LaidOutEntry {
  aircraft: HoldAircraft
  /** Row (level) the entry sits on. */
  level: number
  /** Position within the stack of aircraft sharing this level in the same column, and the stack size. */
  stack: number
  stackSize: number
  /** Blocked band as row levels (high >= low). Equal when the aircraft is level / has no clearance. */
  bandLow: number
  bandHigh: number
}

export interface HoldLayout {
  /** Levels top to bottom. */
  levels: number[]
  rowTop: ReadonlyMap<number, number>
  rowHeight: ReadonlyMap<number, number>
  height: number
  columns: Record<HoldColumn, LaidOutEntry[]>
  /** Pixel y for an altitude in feet (continuous within rows, clamped to the scale). */
  yAtFeet: (feet: number) => number
  /** Pixel y of the top / bottom edge of a level row. */
  topOf: (level: number) => number
  bottomOf: (level: number) => number
  bottom: number
  top: number
}

type Grouper = (aircraft: HoldAircraft[], roundTo?: number) => { level: number; aircraft: HoldAircraft[] }[]

/**
 * Lays the three columns out on a level scale. Aircraft sharing a level in a column are stacked (each level row is
 * as tall as its deepest stack), so entries never overlap each other.
 */
export function layoutHold(
  defs: readonly HoldDefinition[],
  aircraft: readonly HoldAircraft[],
  groupByLevel: Grouper,
): HoldLayout {
  const { bottom, top } = scaleRange(defs, aircraft)
  const levels: number[] = []
  for (let l = top; l >= bottom; l -= LEVEL_STEP) levels.push(l)
  const clampLevel = (l: number) => Math.min(top, Math.max(bottom, l))

  const columns: Record<HoldColumn, LaidOutEntry[]> = { approaching: [], holding: [], leaving: [] }
  const depth = new Map<number, number>()
  for (const col of HOLD_COLUMNS) {
    const inCol = aircraft.filter((a) => a.column === col.key)
    for (const g of groupByLevel([...inCol], 1000)) {
      const members = [...g.aircraft].sort((x, y) => x.callsign.localeCompare(y.callsign, undefined, { numeric: true }))
      if (members.length === 0) continue
      const level = clampLevel(levelOf(members[0].altitude))
      members.forEach((a, i) => {
        columns[col.key].push({
          aircraft: a,
          level,
          stack: i,
          stackSize: members.length,
          bandLow: clampLevel(levelOf(a.blockLow)),
          bandHigh: clampLevel(levelOf(a.blockHigh)),
        })
      })
      depth.set(level, Math.max(depth.get(level) ?? 1, members.length))
    }
  }

  const rowTop = new Map<number, number>()
  const rowHeight = new Map<number, number>()
  let y = 0
  for (const l of levels) {
    const h = ENTRY_H * (depth.get(l) ?? 1)
    rowTop.set(l, y)
    rowHeight.set(l, h)
    y += h
  }
  const topOf = (l: number) => rowTop.get(clampLevel(l)) ?? 0
  const bottomOf = (l: number) => topOf(l) + (rowHeight.get(clampLevel(l)) ?? ENTRY_H)
  const yAtFeet = (feet: number) => {
    const fl = feet / 100
    const r = clampLevel(Math.round(fl / LEVEL_STEP) * LEVEL_STEP)
    const frac = Math.min(1, Math.max(0, (r + LEVEL_STEP / 2 - fl) / LEVEL_STEP))
    return topOf(r) + frac * (rowHeight.get(r) ?? ENTRY_H)
  }
  return { levels, rowTop, rowHeight, height: y, columns, yAtFeet, topOf, bottomOf, bottom, top }
}

/** "3500–14000" for one definition (open-ended when no maximum is published); undefined when it has no level band. */
export const bandText = (d: Pick<HoldDefinition, "minAlt" | "maxAlt">): string | undefined =>
  d.minAlt === undefined ? undefined : d.maxAlt !== undefined ? `${d.minAlt}–${d.maxAlt}` : `${d.minAlt}+`

/** "093° L 1.5 min" for a definition that gives the pattern instead of a level band. */
export const patternText = (d: Pick<HoldDefinition, "inboundCourse" | "turn" | "legMin">): string =>
  `${pad3(d.inboundCourse)}° ${d.turn}${d.legMin !== undefined ? ` ${d.legMin} min` : ""}`
