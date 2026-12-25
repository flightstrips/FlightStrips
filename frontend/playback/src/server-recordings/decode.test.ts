import { describe, expect, it } from "vitest"
import { getAircraftAtTime } from "@/core/playback"
import { buildPointCollection } from "@/lib/geo"
import { RecordingDecoder, decodeAccessOverview, decodeRecording, decodeRecordingList } from "./decode"

const start = Date.UTC(2026, 11, 14, 23, 59, 50)
const point = (time: number, extra: Record<string, unknown> = {}) => ({
  time, type: "position", callsign: "SAS123", data: { lat: 55.6, lon: 12.6, altitude: 10000, speed: 250, heading: 350, ...extra },
})
const recording = (events: unknown[]) => ({ version: 1, id: "recording-1", name: "EKDK_CTR", startedAt: start, endedAt: start + 120_000, events })

describe("FlightStrips recording conversion", () => {
  it("keeps live and reopened tags in sync across heading, direct, cancellation and seeking", () => {
    const update = (seconds: number, clearedAltitude: number, assignedHeading: number, directTo = "") => ({
      time: start + seconds * 1000, type: "activity", callsign: "SAS123",
      data: { type: "controller_data", description: "SAS123 controller_data", clearedAltitude, assignedHeading, directTo },
    })
    const initial = [update(0, 24000, 270), point(start)]
    const changes = [update(2, 18000, 0, "TUDLO"), update(4, 1, 360), update(6, 0, 0), point(start + 8000)]
    const decoder = new RecordingDecoder(recording([]), "recording-1", "mentor")
    decoder.append(initial)
    const first = decoder.session(true)
    decoder.append([changes[0]])
    expect(getAircraftAtTime(decoder.session(true), first.startTime + 2, false, 0)[0].control)
      .toEqual({ clearedLevel: 18000, direct: "TUDLO" })
    decoder.append(changes.slice(1))
    const tag = (session: typeof first, seconds: number) =>
      buildPointCollection(getAircraftAtTime(session, session.startTime + seconds, false, 0), null).features[0].properties
    expect(tag(first, 0)).toMatchObject({ cfl: "240", ahdg: "H270" })
    expect(first.assignments).toHaveLength(1)
    const reopened = decodeRecording(recording([...initial, ...changes]), "recording-1", "mentor")
    for (const session of [decoder.session(true), reopened]) {
      expect(tag(session, 6)).toMatchObject({ cfl: "", ahdg: "" })
      expect(tag(session, 2)).toMatchObject({ cfl: "180", ahdg: "TUDLO" })
      expect(tag(session, 4)).toMatchObject({ cfl: "CA", ahdg: "H360" })
      expect(tag(session, 1)).toMatchObject({ cfl: "240", ahdg: "H270" })
    }
  })

  it("emits only effective changes per aircraft and restores repeats separated by a late update", () => {
    const snapshot = (seconds: number, callsign = "SAS123", assignedHeading = 90, directTo = "", clearedAltitude = 12000) => ({
      time: start + seconds * 1000, type: "activity", callsign,
      data: { type: "controller_data", description: "assignment", clearedAltitude, assignedHeading, directTo },
    })
    const disconnect = { time: start + 6000, type: "disconnect", callsign: "SAS123", data: {} }
    const decoder = new RecordingDecoder(recording([]), "recording-1", "mentor")
    decoder.append([snapshot(0), snapshot(1, "SAS456"), snapshot(3), snapshot(4, "SAS123", 0, "TUDLO"),
      snapshot(5, "SAS123", 0, "TUDLO"), disconnect, disconnect])
    const first = decoder.session(true)
    expect(first.clearedLevels?.map(e => [e.callsign, e.raw])).toEqual([["SAS123", 12000], ["SAS456", 12000], ["SAS123", 0]])
    expect(first.assignments?.map(e => [e.kind, e.fix ?? e.value])).toEqual([
      ["heading", 90], ["heading", 90], ["direct", "TUDLO"], ["direct", null],
    ])

    decoder.append([snapshot(2, "SAS123", 0, "TUDLO", 15000)])
    const updated = decoder.session(true)
    expect(updated.clearedLevels?.map(e => e.raw)).toEqual([12000, 12000, 15000, 12000, 0])
    expect(updated.assignments?.map(e => e.fix ?? e.value)).toEqual([90, 90, "TUDLO", 90, "TUDLO", null])
    expect(first.assignments).toHaveLength(4)
    decoder.append([snapshot(3, "SAS123", 0, "TUDLO")])
    expect(decoder.session(true).assignments?.map(e => e.time - first.startTime)).toEqual([0, 1, 2, 3, 3, 6])
  })

  it("preserves source order for assignments tied with a disconnect across live pages and radar rebuilds", () => {
    const time = start + 1000
    const disconnect = { time, type: "disconnect", callsign: "SAS123", data: {} }
    const update = { time, type: "activity", callsign: "SAS123",
      data: { type: "controller_data", description: "SAS123 controller_data", clearedAltitude: 12000, assignedHeading: 90 } }
    for (const [first, second] of [[update, disconnect], [disconnect, update]]) {
      const decoder = new RecordingDecoder(recording([]), "recording-1", "mentor")
      decoder.append([first])
      decoder.append([second, point(time + 1000)])
      decoder.append([point(start)])
      const session = decoder.session(true)
      expect(getAircraftAtTime(session, session.startTime + 2, false, 0)[0].control)
        .toEqual(second === update ? { clearedLevel: 12000, heading: 90 } : undefined)
    }
  })

  it("recovers legacy CFL without treating radar heading as assigned or leaking it across reconnects", () => {
    const session = decodeRecording(recording([
      point(start), { time: start, type: "activity", callsign: "SAS123",
        data: { type: "controller_data", description: "SAS123 controller_data", clearedAltitude: 12000 } },
      { time: start + 1000, type: "disconnect", callsign: "SAS123", data: {} }, point(start + 2000),
    ]), "recording-1", "mentor")
    expect(getAircraftAtTime(session, session.startTime, false, 0)[0].control).toEqual({ clearedLevel: 12000 })
    expect(getAircraftAtTime(session, session.startTime + 2, false, 0)[0].control).toBeUndefined()
  })

  it("replays out-of-order uploads across midnight and keeps flight plan revisions at their recorded times", () => {
    const result = decodeRecording(recording([
      point(start + 20_000, { flightPlan: { aircraft: "A320", destination: "EKCH", route: "DCT NEW" }, pressureAltitude: 10100 }),
      point(start, { flightPlan: { aircraft: "A320", destination: "EKCH", route: "DCT OLD" }, pressureAltitude: 10050 }),
      { time: start + 10_000, type: "activity", callsign: "SAS123", data: { type: "bay", description: "Moved to taxi" } },
    ]), "recording-1", "vatsim|123")
    expect(result.startTime).toBe(86_390)
    expect(result.endTime).toBe(86_510)
    expect(result.tracks[0].points.map((p) => p.time)).toEqual([86_390, 86_410])
    expect(result.activityEvents).toEqual([{ time: 86_400, type: "bay", callsign: "SAS123", description: "Moved to taxi" }])
    expect(getAircraftAtTime(result, 86_395, false, 0)[0].flightPlan?.route).toBe("DCT OLD")
    expect(getAircraftAtTime(result, 86_410, false, 0)[0].flightPlan?.route).toBe("DCT NEW")
    expect(result.diagnostics.pressureAltitude).toEqual({ known: 2, unknown: 0 })
  })

  it("ends disconnected tracks, creates new connections, and never interpolates across missing batches", () => {
    const result = decodeRecording(recording([
      point(start),
      { time: start + 5000, type: "disconnect", callsign: "SAS123", data: {} },
      point(start + 10_000), point(start + 50_000),
    ]), "recording-1", "a")
    expect(result.tracks).toHaveLength(2)
    expect(result.tracks[0].endTime).toBe(86_395)
    expect(result.tracks[1].points[1].breakBefore).toBe(true)
    expect(getAircraftAtTime(result, 86_397, true, 30)).toHaveLength(0)
    expect(getAircraftAtTime(result, 86_435, true, 30)).toHaveLength(0)
    expect(getAircraftAtTime(result, 86_440, true, 30)).toHaveLength(1)
  })

  it("skips invalid positions and unknown events, and merges equal-time reports without inventing motion", () => {
    const result = decodeRecording(recording([
      point(start, { lat: 100 }), point(start, { speed: undefined }),
      point(start, { squawk: "7700", pressureAltitude: 10100 }), point(start, { heading: 360 }),
      { time: start - 1000, type: "activity", data: { type: "bay", description: "Before recording" } },
      { time: start, type: "future", data: {} },
      { time: start, type: "activity", data: { description: "No type" } },
    ]), "recording-1", "a")
    expect(result.reportCount).toBe(1)
    expect(result.tracks[0].points).toHaveLength(1)
    expect(result.tracks[0].points[0].heading).toBe(0)
    expect(result.diagnostics.pressureAltitude).toEqual({ known: 0, unknown: 1 })
    expect(result.diagnostics.malformed).toBe(5)
    expect(result.diagnostics.warnings).toContain("5 invalid recording events were skipped.")
  })

  it("uses separate playback identities for different accounts and rejects the wrong download", () => {
    const data = recording([point(start)])
    expect(decodeRecording(data, "recording-1", "a").id).not.toBe(decodeRecording(data, "recording-1", "b").id)
    expect(() => decodeRecording(data, "another-id", "a")).toThrow("unreadable recording")
    expect(() => decodeRecording({ ...data, version: 2 }, "recording-1", "a")).toThrow("unreadable recording")
  })

  it("accepts a recording still in progress and an activity-only recording", () => {
    const result = decodeRecording({ ...recording([
      { time: start + 30_000, type: "activity", data: { type: "runway", description: "Arrival runway changed to 22L" } },
    ]), endedAt: null }, "recording-1", "a")
    expect(result.endTime).toBe(86_420)
    expect(result.tracks).toEqual([])
    expect(result.activityEvents).toHaveLength(1)
    expect(result.diagnostics.warnings).toContain("No radar position reports have been saved in this session.")
  })

  it("validates list counts and timestamps before presenting sessions", () => {
    const item = { id: "a", name: "Session", startedAt: start, endedAt: null, status: "recording", aircraftCount: 2, eventCount: 10 }
    expect(decodeRecordingList({ recordings: [item, { ...item, id: "b", startedAt: start + 1000 }] }).map((r) => r.id)).toEqual(["b", "a"])
    expect(() => decodeRecordingList({ recordings: [{ ...item, aircraftCount: -1 }] })).toThrow("unreadable recording list")
    expect(() => decodeRecordingList({ recordings: [{ ...item, endedAt: start - 1 }] })).toThrow("unreadable recording list")
    expect(() => decodeRecordingList({})).toThrow("unreadable recording list")
  })
})

describe("access overview", () => {
  const entry = { cid: "2222222", status: "approved", requestedAt: start, decidedAt: start, active: true }
  const overview = (status: unknown) => ({ incoming: [{ ...entry, status }], outgoing: [] })

  it("reads a status given as a string", () => {
    expect(decodeAccessOverview(overview("approved")).incoming[0].status).toBe("approved")
  })

  it("ignores the reviewer flags kept for older players", () => {
    const flagged = { ...overview("approved"), enabled: false, isReviewer: false }
    expect(decodeAccessOverview(flagged)).toEqual({ incoming: [{ cid: "2222222", status: "approved", requestedAt: start, decidedAt: start, expiresAt: null, expired: false }], outgoing: [] })
  })

  it("reads when access ends, and accepts a server from before time limits", () => {
    const limited = { ...overview("revoked"), incoming: [{ ...entry, status: "revoked", expiresAt: start + 1, expired: true }] }
    expect(decodeAccessOverview(limited).incoming[0]).toMatchObject({ expiresAt: start + 1, expired: true })
    expect(decodeAccessOverview(overview("approved")).incoming[0]).toMatchObject({ expiresAt: null, expired: false })
    for (const bad of [{ expiresAt: "soon" }, { expired: "yes" }]) {
      expect(() => decodeAccessOverview({ ...overview("approved"), incoming: [{ ...entry, ...bad }] })).toThrow("The server returned unreadable access details.")
    }
  })

  it.each([[["approved"]], [{ toString: (): string => "approved" }], ["granted"], [null]])("rejects the status %j", (status) => {
    expect(() => decodeAccessOverview(overview(status))).toThrow("The server returned unreadable access details.")
  })
})
