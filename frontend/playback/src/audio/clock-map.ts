/**
 * Radar clock <-> capture clock mapping (PRD section 8, contract section 7). Pure and wall-clock free: nothing here reads
 * `Date.now()`, so the same inputs always give the same playback.
 *
 *   captureMs = firstLogTimeCaptureOffsetMs + (engineSeconds - firstLogTimeSeconds) * 1000
 *
 * Engine seconds are the UNWRAPPED log clock (seconds since 00:00:00 of the first message's day, +86400 per midnight
 * rollover), so a rollover needs no special handling in the mapping: it is already linear. It matters only when the log's
 * calendar date has to be proposed (see `proposeLogDate`).
 */
import type { RadarAlignment } from "@/desktop/types"

export interface ClockMapping {
  /** Unwrapped log-clock seconds of the anchor. */
  anchorSeconds: number
  /** Capture-timeline position of the anchor, ms (may be negative). */
  anchorCaptureMs: number
}

/** A session without a radar alignment: the engine runs on capture time directly. */
export const CAPTURE_TIME_MAPPING: ClockMapping = { anchorSeconds: 0, anchorCaptureMs: 0 }

export function mappingOf(alignment: Pick<RadarAlignment, "firstLogTimeSeconds" | "firstLogTimeCaptureOffsetMs">): ClockMapping {
  return { anchorSeconds: alignment.firstLogTimeSeconds, anchorCaptureMs: alignment.firstLogTimeCaptureOffsetMs }
}

export function engineToCaptureMs(engineSeconds: number, m: ClockMapping): number {
  return m.anchorCaptureMs + (engineSeconds - m.anchorSeconds) * 1000
}

export function captureMsToEngine(captureMs: number, m: ClockMapping): number {
  return m.anchorSeconds + (captureMs - m.anchorCaptureMs) / 1000
}

export function sameMapping(a: ClockMapping, b: ClockMapping): boolean {
  return a.anchorSeconds === b.anchorSeconds && a.anchorCaptureMs === b.anchorCaptureMs
}

// --- timezones --------------------------------------------------------------------------------

/** "UTC" -> 0, "UTC+01:00" -> 60, "UTC-05:30" -> -330. Anything else -> null. */
export function parseTimezone(tz: string): number | null {
  if (tz === "UTC") return 0
  const m = /^UTC([+-])(\d{2}):(\d{2})$/.exec(tz)
  if (!m) return null
  const hours = Number(m[2])
  const minutes = Number(m[3])
  if (hours > 14 || minutes > 59) return null
  const total = hours * 60 + minutes
  return m[1] === "-" ? -total : total
}

/** Inverse of `parseTimezone`. 0 -> "UTC". */
export function formatTimezone(offsetMinutes: number): string {
  if (offsetMinutes === 0) return "UTC"
  const sign = offsetMinutes < 0 ? "-" : "+"
  const abs = Math.abs(offsetMinutes)
  return `UTC${sign}${String(Math.floor(abs / 60)).padStart(2, "0")}:${String(abs % 60).padStart(2, "0")}`
}

/**
 * The log clock zone for "the Windows local zone" at a given instant, as the contract's offset string. DST is resolved at
 * that instant, so a log recorded in summer time is labelled "UTC+02:00", not the winter offset.
 */
export function localTimezoneAt(instantMs: number): string {
  return formatTimezone(-new Date(instantMs).getTimezoneOffset())
}

const DAY_MS = 86_400_000

/** "2026-12-03" -> UTC midnight of that day in ms, or null when malformed. */
export function parseLogDate(date: string): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!m) return null
  const t = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  if (Number.isNaN(t)) return null
  // Reject 2026-02-31 style dates that Date.UTC silently rolls over.
  return new Date(t).toISOString().slice(0, 10) === date ? t : null
}

export function formatLogDate(utcMidnightMs: number): string {
  return new Date(utcMidnightMs).toISOString().slice(0, 10)
}

// --- alignment ---------------------------------------------------------------------------------

export interface AlignmentInput {
  /** `Session.startTime` of the parsed log (unwrapped seconds of day). */
  firstLogTimeSeconds: number
  /** Manifest `startedAtUtc` (capture time 0). */
  startedAtUtc: string
  /** Confirmed calendar date of the first header, YYYY-MM-DD (in the log clock's zone). */
  logDate: string
  /** Confirmed log clock zone: "UTC" or "UTC+01:00". */
  timezone: string
  /** Fine adjustment, ms. Positive = the log instant happened LATER on the capture timeline (audio is heard earlier relative to radar). */
  manualOffsetMs?: number
}

/** UTC instant (ms) of the first log header. Null when the date, zone or start time cannot be read. */
export function firstLogInstantUtcMs(i: Pick<AlignmentInput, "firstLogTimeSeconds" | "logDate" | "timezone">): number | null {
  const day = parseLogDate(i.logDate)
  const tz = parseTimezone(i.timezone)
  if (day === null || tz === null || !Number.isFinite(i.firstLogTimeSeconds)) return null
  return day + i.firstLogTimeSeconds * 1000 - tz * 60_000
}

/**
 * Build the alignment to persist from what the user confirmed. `firstLogTimeCaptureOffsetMs` is where the first log header
 * falls on the capture timeline: negative when the log began before the recording did, positive when it began after.
 * Returns null when the inputs are not usable (bad date/zone/start time).
 */
export function buildAlignment(i: AlignmentInput): RadarAlignment | null {
  const started = Date.parse(i.startedAtUtc)
  const logUtc = firstLogInstantUtcMs(i)
  if (Number.isNaN(started) || logUtc === null) return null
  const manual = Math.round(i.manualOffsetMs ?? 0)
  return {
    firstLogTimeSeconds: i.firstLogTimeSeconds,
    firstLogTimeCaptureOffsetMs: Math.round(logUtc - started) + manual,
    alignmentSource: "user-confirmed",
    timezone: i.timezone,
    logDateUtc: i.logDate,
    manualOffsetMs: manual,
  }
}

/**
 * Propose the calendar date of the first log header: of the days around the recording start, the one that puts the first
 * header closest to `startedAtUtc`. This is what resolves a midnight boundary (log opened 23:58, recording started
 * 00:05 the next UTC day). It is a proposal only; the user confirms it. File modification time is never used.
 */
export function proposeLogDate(i: { firstLogTimeSeconds: number; startedAtUtc: string; timezone: string }): string | null {
  const started = Date.parse(i.startedAtUtc)
  const tz = parseTimezone(i.timezone)
  if (Number.isNaN(started) || tz === null) return null
  // Calendar day (in the log zone) that contains the recording start.
  const localStart = started + tz * 60_000
  const startDay = Math.floor(localStart / DAY_MS) * DAY_MS
  let best: number | null = null
  let bestDelta = Infinity
  for (const day of [startDay - DAY_MS, startDay, startDay + DAY_MS]) {
    const instant = day + i.firstLogTimeSeconds * 1000 - tz * 60_000
    const delta = Math.abs(instant - started)
    if (delta < bestDelta) {
      bestDelta = delta
      best = day
    }
  }
  return best === null ? null : formatLogDate(best)
}

/** Same alignment with the user's fine adjustment replaced (not added to the previous one). */
export function withManualOffset(a: RadarAlignment, manualOffsetMs: number): RadarAlignment {
  const manual = Math.round(manualOffsetMs)
  return { ...a, firstLogTimeCaptureOffsetMs: a.firstLogTimeCaptureOffsetMs - a.manualOffsetMs + manual, manualOffsetMs: manual }
}

// --- coverage ----------------------------------------------------------------------------------

export type RadarCoverage =
  | "full" //                  the recording lies inside the radar log
  | "starts-before-radar" //   audio begins before the first log header
  | "ends-after-radar" //      audio continues after the log ends
  | "surrounds-radar" //       audio starts before and ends after the log
  | "radar-ended-before-audio" // the log ended before the recording began: no overlap, alignment is probably wrong
  | "radar-starts-after-audio" //  the log begins after the recording ended: no overlap, alignment is probably wrong

export interface CoverageReport {
  coverage: RadarCoverage
  /** Overlap between the audio and the radar log in capture ms; 0 when none. */
  overlapMs: number
  /** Audio before the log starts, ms (>= 0). */
  audioBeforeRadarMs: number
  /** Audio after the log ends, ms (>= 0). */
  audioAfterRadarMs: number
  /** Radar before the audio starts / after the audio ends (log without audio), ms. */
  radarBeforeAudioMs: number
  radarAfterAudioMs: number
}

/** How the recording [0, durationMs] sits against the radar log [startTime, endTime] under `m`. */
export function coverageOf(m: ClockMapping, radar: { startTime: number; endTime: number }, durationMs: number): CoverageReport {
  const radarStart = engineToCaptureMs(radar.startTime, m)
  const radarEnd = engineToCaptureMs(radar.endTime, m)
  const overlapMs = Math.max(0, Math.min(durationMs, radarEnd) - Math.max(0, radarStart))
  const audioBefore = Math.max(0, radarStart)
  const audioAfter = Math.max(0, durationMs - radarEnd)
  const radarBefore = Math.max(0, -radarStart)
  const radarAfter = Math.max(0, radarEnd - durationMs)
  let coverage: RadarCoverage
  if (overlapMs === 0) coverage = radarEnd <= 0 ? "radar-ended-before-audio" : "radar-starts-after-audio"
  else if (audioBefore > 0 && audioAfter > 0) coverage = "surrounds-radar"
  else if (audioBefore > 0) coverage = "starts-before-radar"
  else if (audioAfter > 0) coverage = "ends-after-radar"
  else coverage = "full"
  return { coverage, overlapMs, audioBeforeRadarMs: audioBefore, audioAfterRadarMs: audioAfter, radarBeforeAudioMs: radarBefore, radarAfterAudioMs: radarAfter }
}

export interface EngineRange {
  start: number
  end: number
}

/**
 * The timeline the playback engine should run on. With a radar log it is the union of the log range and the recording
 * (mapped to log-clock seconds), so audio before/after the radar coverage stays reachable (no aircraft are shown there),
 * and radar before/after the audio is silent. Without a log (or without an alignment) it is capture time:
 * [0, durationMs / 1000].
 */
export function engineRangeFor(m: ClockMapping | null, radar: { startTime: number; endTime: number } | null, durationMs: number): EngineRange {
  if (!m || !radar) return { start: 0, end: Math.max(0, durationMs) / 1000 }
  const audioStart = captureMsToEngine(0, m)
  const audioEnd = captureMsToEngine(durationMs, m)
  return { start: Math.min(radar.startTime, audioStart), end: Math.max(radar.endTime, audioEnd) }
}
