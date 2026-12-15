import type { AircraftTrack, FlightPlan, Session, TrackPoint } from "@/core/types"
import type { AccessEntry, AccessOverview, RecordingEvent, ServerRecordingSummary } from "./types"

const DAY_MS = 86_400_000
const GAP_SECONDS = 30

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

function finite(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value)
}

function timestamp(value: unknown): value is number {
  return finite(value) && value >= 0 && value <= 8_640_000_000_000_000
}

export function decodeRecordingList(value: unknown): ServerRecordingSummary[] {
  if (!object(value) || !Array.isArray(value.recordings)) throw new Error("The server returned an unreadable recording list.")
  return value.recordings.map((item: unknown) => {
    if (!object(item) || typeof item.id !== "string" || !item.id || typeof item.name !== "string"
      || !timestamp(item.startedAt) || (item.endedAt !== null && (!timestamp(item.endedAt) || item.endedAt < item.startedAt))
      || !["recording", "complete", "interrupted"].includes(String(item.status))
      || !Number.isSafeInteger(item.aircraftCount) || (item.aircraftCount as number) < 0
      || !Number.isSafeInteger(item.eventCount) || (item.eventCount as number) < 0) {
      throw new Error("The server returned an unreadable recording list.")
    }
    return item as unknown as ServerRecordingSummary
  }).sort((a, b) => b.startedAt - a.startedAt)
}

const CID = /^[1-9][0-9]{0,9}$/
const ACCESS_STATUSES = ["pending", "approved", "declined", "revoked"]

function accessEntries(value: unknown): AccessEntry[] {
  if (!Array.isArray(value)) throw new Error("The server returned unreadable access details.")
  return value.map((item: unknown) => {
    if (!object(item) || typeof item.cid !== "string" || !CID.test(item.cid) || typeof item.status !== "string" || !ACCESS_STATUSES.includes(item.status)
      || !timestamp(item.requestedAt) || (item.decidedAt !== null && !timestamp(item.decidedAt)) || typeof item.active !== "boolean") {
      throw new Error("The server returned unreadable access details.")
    }
    return { cid: item.cid, status: item.status as AccessEntry["status"], requestedAt: item.requestedAt, decidedAt: item.decidedAt as number | null, active: item.active }
  })
}

export function decodeAccessOverview(value: unknown): AccessOverview {
  if (!object(value) || typeof value.isReviewer !== "boolean") throw new Error("The server returned unreadable access details.")
  // Only pre-release builds of the feature omit the flag; treat them as enabled.
  const enabled = value.enabled === undefined ? true : value.enabled
  if (typeof enabled !== "boolean") throw new Error("The server returned unreadable access details.")
  return { enabled, isReviewer: value.isReviewer, incoming: accessEntries(value.incoming), outgoing: accessEntries(value.outgoing) }
}

/** The owner a list says it belongs to, or null when the server did not say. */
export function listOwner(value: unknown): string | null {
  return object(value) && typeof value.owner === "string" ? value.owner : null
}

export function isCid(value: string): boolean {
  return CID.test(value)
}

const PLAN_FIELDS = ["aircraft", "aircraftRaw", "departure", "destination", "route", "remarks", "rules", "cruiseSpeed", "cruiseAltitude", "alternate", "departureTime", "enrouteTime"] as const

function flightPlan(value: unknown): FlightPlan | undefined {
  if (!object(value)) return undefined
  const plan: FlightPlan = {}
  for (const key of PLAN_FIELDS) {
    if (typeof value[key] === "string") plan[key] = value[key].slice(0, 16_384)
  }
  if (finite(value.cruiseAltitude)) plan.cruiseAltitude = String(value.cruiseAltitude)
  return Object.keys(plan).length ? plan : undefined
}

function position(data: Record<string, unknown>, time: number): TrackPoint | null {
  if (!finite(data.lat) || Math.abs(data.lat) > 90 || !finite(data.lon) || Math.abs(data.lon) > 180
    || !finite(data.altitude) || data.altitude < -2000 || data.altitude > 100_000
    || !finite(data.speed) || data.speed < 0 || data.speed > 2500
    || !finite(data.heading) || data.heading < 0 || data.heading > 360) return null
  const point: TrackPoint = {
    time, lat: data.lat, lon: data.lon, altitude: data.altitude,
    speed: data.speed, heading: data.heading % 360, source: "standard",
  }
  if (finite(data.pressureAltitude) && data.pressureAltitude >= -2000 && data.pressureAltitude <= 100_000) point.pressureAltitude = data.pressureAltitude
  if (typeof data.squawk === "string" && /^[0-7]{4}$/.test(data.squawk)) point.squawk = data.squawk
  return point
}

/** Convert timestamped SDK observations to the same UTC log clock used by local recordings. */
export function decodeRecording(value: unknown, expectedId: string, accountKey: string): Session {
  if (!object(value) || value.version !== 1 || value.id !== expectedId || typeof value.name !== "string"
    || !timestamp(value.startedAt) || (value.endedAt !== null && (!timestamp(value.endedAt) || value.endedAt < value.startedAt))
    || !Array.isArray(value.events)) throw new Error("The server returned an unreadable recording.")

  const midnight = Math.floor(value.startedAt / DAY_MS) * DAY_MS
  const toClock = (time: number) => (time - midnight) / 1000
  const startTime = toClock(value.startedAt)
  let endTime = value.endedAt === null ? startTime : toClock(value.endedAt as number)
  let malformed = 0
  let reportCount = 0
  let gapBreaks = 0
  let pressureKnown = 0
  const events: RecordingEvent[] = []
  for (const event of value.events) {
    if (!object(event) || !timestamp(event.time) || event.time < value.startedAt
      || (value.endedAt !== null && event.time > (value.endedAt as number))
      || !["position", "disconnect", "activity"].includes(String(event.type)) || !object(event.data)) {
      malformed++
      continue
    }
    events.push(event as unknown as RecordingEvent)
  }
  // Upload retries and independently recorded activity can arrive out of clock order. Stable sorting preserves ties.
  events.sort((a, b) => a.time - b.time)
  const tracks: AircraftTrack[] = []
  const active = new Map<string, AircraftTrack>()
  const activityEvents: NonNullable<Session["activityEvents"]> = []
  const stripEvents: NonNullable<Session["stripEvents"]> = []

  for (const event of events) {
    const time = toClock(event.time)
    endTime = Math.max(endTime, time)
    const callsign = typeof event.callsign === "string" && /^[A-Z0-9_-]{1,32}$/i.test(event.callsign) ? event.callsign.toUpperCase() : undefined
    if (event.type === "activity") {
      if (typeof event.data.type !== "string" || typeof event.data.description !== "string") {
        malformed++
        continue
      }
      activityEvents.push({ time, callsign, type: event.data.type, description: event.data.description })
      stripEvents.push({ time, type: "activity", callsign, data: { ...event.data, recordedAt: event.time } })
      continue
    }
    if (!callsign) {
      malformed++
      continue
    }
    if (event.type === "disconnect") {
      const track = active.get(callsign)
      if (track) track.endTime = time
      active.delete(callsign)
      continue
    }
    const point = position(event.data, time)
    if (!point) {
      malformed++
      continue
    }
    let track = active.get(callsign)
    if (!track) {
      track = { id: `${callsign}#${tracks.length}`, callsign, points: [] }
      active.set(callsign, track)
      tracks.push(track)
    }
    const previous = track.points.at(-1)
    if (previous && time - previous.time > GAP_SECONDS) {
      point.breakBefore = true
      gapBreaks++
    }
    // At a shared timestamp the most recently recorded observation wins, as with message-log imports.
    if (previous?.time === time) {
      if (previous.breakBefore) point.breakBefore = true
      track.points[track.points.length - 1] = point
      if (previous.pressureAltitude !== undefined) pressureKnown--
    } else {
      track.points.push(point)
      reportCount++
    }
    if (point.pressureAltitude !== undefined) pressureKnown++
    const plan = flightPlan(event.data.flightPlan)
    if (plan && JSON.stringify(plan) !== JSON.stringify(track.flightPlan)) {
      const message = track.flightPlan ? "AM" : "FP"
      track.flightPlan = plan
      ;(track.flightPlans ??= []).push({ ...plan, time, message })
    }
  }
  const warnings: string[] = []
  if (malformed) warnings.push(`${malformed} invalid recording events were skipped.`)
  if (!reportCount) warnings.push("No radar position reports have been saved in this session.")
  const source = value.source === "plugin" || value.source === "upload" ? value.source : undefined
  return {
    id: `server:${accountKey}:${expectedId}`, name: value.name, importedAt: Date.now(), startTime, endTime,
    aircraftCount: tracks.length, reportCount, tracks, activityEvents, stripEvents,
    serverRecording: { id: expectedId, accountKey, ...(source ? { source } : {}) },
    recorderCallsigns: typeof value.controllerCallsign === "string" ? [value.controllerCallsign] : [],
    diagnostics: {
      totalMessages: value.events.length, positionReports: reportCount, fastReports: 0, malformed, unsupported: 0,
      warnings, pointCount: reportCount, gapBreaks,
      pressureAltitude: { known: pressureKnown, unknown: reportCount - pressureKnown },
    },
  }
}
