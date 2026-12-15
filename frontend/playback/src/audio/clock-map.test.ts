import { describe, expect, it, vi } from "vitest"
import {
  CAPTURE_TIME_MAPPING,
  buildAlignment,
  captureMsToEngine,
  coverageOf,
  engineRangeFor,
  engineToCaptureMs,
  formatTimezone,
  localTimezoneAt,
  mappingOf,
  parseLogDate,
  parseTimezone,
  proposeLogDate,
  withManualOffset,
} from "./clock-map"

const hms = (h: number, m = 0, s = 0) => h * 3600 + m * 60 + s

describe("mapping math", () => {
  it("implements captureMs = offset + (engineSeconds - firstLogTimeSeconds) * 1000", () => {
    const m = mappingOf({ firstLogTimeSeconds: 64909, firstLogTimeCaptureOffsetMs: -30_000 })
    expect(engineToCaptureMs(64909, m)).toBe(-30_000)
    expect(engineToCaptureMs(64909 + 90, m)).toBe(60_000)
    expect(captureMsToEngine(60_000, m)).toBe(64999)
  })

  it("round-trips and is the identity for a session without a radar alignment", () => {
    expect(engineToCaptureMs(123.5, CAPTURE_TIME_MAPPING)).toBe(123_500)
    const m = mappingOf({ firstLogTimeSeconds: 100, firstLogTimeCaptureOffsetMs: 2500 })
    for (const s of [0, 99.999, 100, 5000.25]) expect(captureMsToEngine(engineToCaptureMs(s, m), m)).toBeCloseTo(s, 9)
  })

  it("never reads the wall clock", () => {
    const m = mappingOf({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 0 })
    vi.useFakeTimers()
    try {
      vi.setSystemTime(new Date("2020-01-01T00:00:00Z"))
      const a = engineToCaptureMs(1500, m)
      vi.setSystemTime(new Date("2031-06-01T12:34:56Z")) // the Windows clock was stepped
      expect(engineToCaptureMs(1500, m)).toBe(a)
    } finally {
      vi.useRealTimers()
    }
  })
})

describe("timezones and dates", () => {
  it("parses and formats the contract's zone strings", () => {
    expect(parseTimezone("UTC")).toBe(0)
    expect(parseTimezone("UTC+01:00")).toBe(60)
    expect(parseTimezone("UTC-05:30")).toBe(-330)
    expect(parseTimezone("Europe/Copenhagen")).toBeNull()
    expect(parseTimezone("UTC+25:00")).toBeNull()
    expect(formatTimezone(0)).toBe("UTC")
    expect(formatTimezone(120)).toBe("UTC+02:00")
    expect(formatTimezone(-330)).toBe("UTC-05:30")
    expect(localTimezoneAt(Date.UTC(2026, 11, 3))).toMatch(/^UTC([+-]\d{2}:\d{2})?$/)
  })

  it("rejects impossible dates", () => {
    expect(parseLogDate("2026-12-03")).toBe(Date.UTC(2026, 11, 3))
    expect(parseLogDate("2026-02-31")).toBeNull()
    expect(parseLogDate("03/12/2026")).toBeNull()
  })
})

describe("buildAlignment (UTC vs local log clock)", () => {
  const base = { startedAtUtc: "2026-12-03T16:30:00Z", logDate: "2026-12-03" }

  it("UTC log clock: the offset is the log header's UTC instant minus the recording start", () => {
    // First header 16:29:00 UTC, recording started 16:30:00 UTC -> the log began 60 s before capture 0.
    const a = buildAlignment({ ...base, firstLogTimeSeconds: hms(16, 29), timezone: "UTC" })!
    expect(a.firstLogTimeCaptureOffsetMs).toBe(-60_000)
    expect(a).toMatchObject({ alignmentSource: "user-confirmed", timezone: "UTC", logDateUtc: "2026-12-03", manualOffsetMs: 0 })
  })

  it("local log clock (UTC+01:00): the same wall time on the header is an hour earlier in UTC", () => {
    // Header reads 17:31:00 on a UTC+1 clock = 16:31:00 UTC -> 60 s after capture 0.
    const a = buildAlignment({ ...base, firstLogTimeSeconds: hms(17, 31), timezone: "UTC+01:00" })!
    expect(a.firstLogTimeCaptureOffsetMs).toBe(60_000)
  })

  it("choosing the wrong zone is off by exactly the zone difference (why the user must confirm it)", () => {
    const utc = buildAlignment({ ...base, firstLogTimeSeconds: hms(17, 31), timezone: "UTC" })!
    const cet = buildAlignment({ ...base, firstLogTimeSeconds: hms(17, 31), timezone: "UTC+01:00" })!
    expect(utc.firstLogTimeCaptureOffsetMs - cet.firstLogTimeCaptureOffsetMs).toBe(3_600_000)
  })

  it("returns null for an unusable date, zone or start", () => {
    expect(buildAlignment({ ...base, firstLogTimeSeconds: 0, timezone: "CET" })).toBeNull()
    expect(buildAlignment({ ...base, logDate: "nope", firstLogTimeSeconds: 0, timezone: "UTC" })).toBeNull()
    expect(buildAlignment({ ...base, startedAtUtc: "yesterday", firstLogTimeSeconds: 0, timezone: "UTC" })).toBeNull()
    expect(buildAlignment({ ...base, firstLogTimeSeconds: Number.NaN, timezone: "UTC" })).toBeNull()
  })
})

describe("midnight rollover", () => {
  // Log first header 23:50:00 UTC on 3 Dec; recording started 23:55:00 UTC. Unwrapped log seconds keep counting past
  // 86400, so 00:00:05 on 4 Dec is 86405.
  const a = buildAlignment({ startedAtUtc: "2026-12-03T23:55:00Z", logDate: "2026-12-03", firstLogTimeSeconds: hms(23, 50), timezone: "UTC" })!
  const m = mappingOf(a)

  it("maps unwrapped seconds across midnight linearly", () => {
    expect(a.firstLogTimeCaptureOffsetMs).toBe(-300_000)
    // 23:55:00 (capture 0) and 00:00:05 next day (86405) are 305 s apart.
    expect(engineToCaptureMs(hms(23, 55), m)).toBe(0)
    expect(engineToCaptureMs(86405, m)).toBe(305_000)
  })

  it("proposes the previous calendar day when the recording started just after midnight", () => {
    // Log opened 23:58:00, recording started 00:05:00 UTC the next day: the closest day for the header is the day before.
    expect(proposeLogDate({ firstLogTimeSeconds: hms(23, 58), startedAtUtc: "2026-12-04T00:05:00Z", timezone: "UTC" })).toBe("2026-12-03")
  })

  it("proposes the next calendar day when the log header is early morning and the recording started before midnight", () => {
    expect(proposeLogDate({ firstLogTimeSeconds: hms(0, 2), startedAtUtc: "2026-12-03T23:59:00Z", timezone: "UTC" })).toBe("2026-12-04")
  })

  it("resolves the day in the LOG zone, not UTC", () => {
    // Recording starts 23:30 UTC on 3 Dec = 00:30 on 4 Dec in UTC+1; a header of 00:10 UTC+1 belongs to 4 Dec local.
    expect(proposeLogDate({ firstLogTimeSeconds: hms(0, 10), startedAtUtc: "2026-12-03T23:30:00Z", timezone: "UTC+01:00" })).toBe("2026-12-04")
  })

  it("the proposed date feeds an alignment that is within a day of the recording", () => {
    const date = proposeLogDate({ firstLogTimeSeconds: hms(23, 58), startedAtUtc: "2026-12-04T00:05:00Z", timezone: "UTC" })!
    const al = buildAlignment({ startedAtUtc: "2026-12-04T00:05:00Z", logDate: date, firstLogTimeSeconds: hms(23, 58), timezone: "UTC" })!
    expect(al.firstLogTimeCaptureOffsetMs).toBe(-7 * 60_000)
  })
})

describe("manual offset correction", () => {
  const a = buildAlignment({ startedAtUtc: "2026-12-03T16:30:00Z", logDate: "2026-12-03", firstLogTimeSeconds: hms(16, 30), timezone: "UTC", manualOffsetMs: 0 })!

  it("includes the manual offset in the stored offset and in the mapping", () => {
    const b = buildAlignment({ startedAtUtc: "2026-12-03T16:30:00Z", logDate: "2026-12-03", firstLogTimeSeconds: hms(16, 30), timezone: "UTC", manualOffsetMs: 2500 })!
    expect(b).toMatchObject({ firstLogTimeCaptureOffsetMs: 2500, manualOffsetMs: 2500 })
    expect(engineToCaptureMs(hms(16, 30), mappingOf(b))).toBe(2500)
  })

  it("withManualOffset REPLACES the previous adjustment (does not stack)", () => {
    const b = withManualOffset(a, 3000)
    const c = withManualOffset(b, -1000)
    expect(b.firstLogTimeCaptureOffsetMs).toBe(3000)
    expect(c).toMatchObject({ firstLogTimeCaptureOffsetMs: -1000, manualOffsetMs: -1000 })
    expect(withManualOffset(c, 0).firstLogTimeCaptureOffsetMs).toBe(a.firstLogTimeCaptureOffsetMs)
  })

  it("a stepped Windows clock is corrected by the offset alone", () => {
    // Windows clock jumped +4 s during the recording: radar events appear 4 s late relative to audio. A -4000 ms offset fixes it.
    const fixed = withManualOffset(a, -4000)
    expect(engineToCaptureMs(hms(16, 30, 10), mappingOf(fixed))).toBe(10_000 - 4000)
  })
})

describe("coverage and engine range", () => {
  const radar = { startTime: hms(18), endTime: hms(19) } // one hour of radar, 18:00-19:00
  const hour = 3_600_000

  it("recording inside the radar log -> full coverage, engine runs on the log range", () => {
    const m = mappingOf({ firstLogTimeSeconds: hms(18), firstLogTimeCaptureOffsetMs: -600_000 }) // log began 10 min before capture 0
    const c = coverageOf(m, radar, 1_800_000)
    expect(c.coverage).toBe("full")
    expect(c.overlapMs).toBe(1_800_000)
    expect(engineRangeFor(m, radar, 1_800_000)).toEqual({ start: hms(18), end: hms(19) })
  })

  it("recording starts BEFORE the radar log: audio before it is reachable, no aircraft there", () => {
    const m = mappingOf({ firstLogTimeSeconds: hms(18), firstLogTimeCaptureOffsetMs: 600_000 }) // log begins 10 min into the recording
    const c = coverageOf(m, radar, 1_800_000)
    expect(c.coverage).toBe("starts-before-radar")
    expect(c.audioBeforeRadarMs).toBe(600_000)
    expect(engineRangeFor(m, radar, 1_800_000).start).toBe(hms(18) - 600)
  })

  it("recording continues AFTER the radar log ended", () => {
    const m = mappingOf({ firstLogTimeSeconds: hms(18), firstLogTimeCaptureOffsetMs: 0 })
    const c = coverageOf(m, radar, hour + 900_000)
    expect(c.coverage).toBe("ends-after-radar")
    expect(c.audioAfterRadarMs).toBe(900_000)
    expect(engineRangeFor(m, radar, hour + 900_000).end).toBe(hms(19) + 900)
  })

  it("recording surrounds the radar log", () => {
    const m = mappingOf({ firstLogTimeSeconds: hms(18), firstLogTimeCaptureOffsetMs: 300_000 })
    expect(coverageOf(m, radar, hour + 900_000).coverage).toBe("surrounds-radar")
  })

  it("starts after the radar log ENDED, and radar that begins after the recording: no overlap is reported", () => {
    const after = mappingOf({ firstLogTimeSeconds: hms(18), firstLogTimeCaptureOffsetMs: -2 * hour })
    expect(coverageOf(after, radar, 600_000).coverage).toBe("radar-ended-before-audio")
    const before = mappingOf({ firstLogTimeSeconds: hms(18), firstLogTimeCaptureOffsetMs: 3 * hour })
    expect(coverageOf(before, radar, 600_000).coverage).toBe("radar-starts-after-audio")
  })

  it("missing log or alignment: capture time [0, duration]", () => {
    expect(engineRangeFor(null, null, 90_000)).toEqual({ start: 0, end: 90 })
    expect(engineRangeFor(null, radar, 90_000)).toEqual({ start: 0, end: 90 }) // log attached but not aligned
    expect(engineRangeFor(CAPTURE_TIME_MAPPING, null, 0)).toEqual({ start: 0, end: 0 })
  })
})
