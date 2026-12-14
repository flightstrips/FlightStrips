import type { SepEvent, SepRule } from "@/separation/types"

const nm = (v: number) => (Number.isInteger(v) ? String(v) : v.toFixed(1))

/** Compact horizontal rule: "3 NM", "5 NM", "Wake H→M 5 NM", "2.5 NM final 22L". */
export function horizontalRuleLabel(e: Pick<SepEvent, "horizontalRule" | "requiredHorizontalNm" | "wake" | "finalRunway">): string {
  if (e.horizontalRule === "final-reduced") return `${nm(e.requiredHorizontalNm)} NM final${e.finalRunway ? ` ${e.finalRunway}` : ""}`
  if (e.horizontalRule === "wake") {
    const w = e.wake ? `${e.wake.leaderCat}→${e.wake.followerCat} ` : ""
    return `Wake ${w}${nm(e.requiredHorizontalNm)} NM`
  }
  return `${nm(e.requiredHorizontalNm)} NM`
}

export function verticalRuleLabel(rule: SepRule, requiredFt: number): string {
  if (rule === "vertical-2000-non-rvsm") return "2000 ft RVSM"
  if (rule === "vertical-2000-above-fl410") return "2000 ft >FL410"
  return `${requiredFt} ft`
}

/** "5 NM / 1000 ft": the two minima that were both broken. */
export function eventRuleLabel(e: SepEvent): string {
  return `${horizontalRuleLabel(e)} / ${verticalRuleLabel(e.verticalRule, e.requiredVerticalFt)}`
}

export type LevelBand = "all" | "low" | "mid" | "rvsm" | "high"

export const LEVEL_BANDS: { value: LevelBand; label: string }[] = [
  { value: "all", label: "All levels" },
  { value: "low", label: "≤FL195" },
  { value: "mid", label: "FL195–FL290" },
  { value: "rvsm", label: "RVSM" },
  { value: "high", label: ">FL410" },
]

/** Band of a level given in hundreds of feet (the event's lower aircraft). */
export function levelBandOf(levelHundreds: number): Exclude<LevelBand, "all"> {
  if (levelHundreds <= 195) return "low"
  if (levelHundreds < 290) return "mid"
  if (levelHundreds <= 410) return "rvsm"
  return "high"
}

/** Event the engine flagged as formation-like (absent on results cached before the flag existed). */
export const isFormationEvent = (e: SepEvent): boolean => e.formation === true

export type EventSort = "time" | "duration" | "distance"

export function filterEvents(events: readonly SepEvent[], band: LevelBand): SepEvent[] {
  return band === "all" ? events.slice() : events.filter((e) => levelBandOf(e.levelAtClosest) === band)
}

export function sortEvents(events: readonly SepEvent[], by: EventSort): SepEvent[] {
  const list = events.slice()
  const dur = (e: SepEvent) => e.end - e.start
  if (by === "time") list.sort((a, b) => a.start - b.start || (a.id < b.id ? -1 : 1))
  else if (by === "duration") list.sort((a, b) => dur(b) - dur(a) || a.start - b.start)
  else list.sort((a, b) => a.minDistanceNm - b.minDistanceNm || a.start - b.start)
  return list
}

/** Seek target for an event: 30 s before the closest approach (never before the event's own start minus margin). */
export const EVENT_LEAD_S = 30
export const eventSeekTime = (e: Pick<SepEvent, "closestAt">, rangeStart: number) => Math.max(rangeStart, e.closestAt - EVENT_LEAD_S)
