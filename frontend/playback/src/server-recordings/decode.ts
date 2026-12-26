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

function aircraftCallsign(value: unknown): string | undefined {
  return typeof value === "string" && /^[A-Z0-9_-]{1,32}$/i.test(value) ? value.toUpperCase() : undefined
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
      || !timestamp(item.requestedAt) || (item.decidedAt !== null && !timestamp(item.decidedAt)) || typeof item.active !== "boolean"
      || (item.expiresAt !== undefined && item.expiresAt !== null && !timestamp(item.expiresAt)) || (item.expired !== undefined && typeof item.expired !== "boolean")) {
      throw new Error("The server returned unreadable access details.")
    }
    return {
      cid: item.cid, status: item.status as AccessEntry["status"], requestedAt: item.requestedAt, decidedAt: item.decidedAt as number | null, active: item.active,
      // A server from before time limits sends neither.
      expiresAt: (item.expiresAt as number | null | undefined) ?? null, expired: item.expired === true,
    }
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

/** Another controller's session says whose it is wherever its name shows. */
export function sharedSession(session: Session, owner: string | null): Session {
  if (!owner || !session.serverRecording) return session
  return { ...session, name: `${session.name} · CID ${owner}`, serverRecording: { ...session.serverRecording, ownerCid: owner } }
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

interface RecordingHeader {
  name: string
  startedAt: number
  endedAt: number | null
  controllerCallsign?: unknown
  source?: unknown
}

/** Version, identity, name and start/end of a download or live page. */
export function validRecordingHeader(value: unknown, expectedId: string): value is Record<string, unknown> & RecordingHeader {
  return object(value) && value.version === 1 && value.id === expectedId && typeof value.name === "string"
    && timestamp(value.startedAt) && (value.endedAt === null || (timestamp(value.endedAt) && value.endedAt >= value.startedAt))
}

/** Numbers each decoder, so a recording opened again is a new open even with the same id. */
let opens = 0

/**
 * Converts timestamped SDK observations to the same UTC log clock used by local recordings. Events can be added in
 * parts, as a recording in progress arrives: each `session()` is a new snapshot, and tracks changed after it are copied
 * rather than modified, so a session already handed out never changes under its reader.
 *
 * Radar events are kept as they arrive. A part that brings a radar event older than one already applied (an upload
 * retry, a late batch) rebuilds the tracks from all of them in time order, exactly as one complete download would: a
 * report from before a disconnect joins that connection, and a late disconnect splits the track it belongs to.
 */
export class RecordingDecoder {
  private readonly midnight: number
  private readonly startedAt: number
  private endedAt: number | null
  private readonly name: string
  private readonly recorder: string[]
  /** How the recording reached the server; absent from older backends. */
  private readonly source: "plugin" | "upload" | undefined
  readonly startTime: number
  private endTime: number
  private readonly importedAt = Date.now()
  /** Invalid envelopes and activity: counted once, when they arrive. */
  private malformed = 0
  /** Invalid radar reports: counted again by a rebuild, which applies every radar event anew. */
  private radarMalformed = 0
  private reportCount = 0
  private gapBreaks = 0
  private pressureKnown = 0
  private totalMessages = 0
  private tracks: AircraftTrack[] = []
  /** Index in `tracks` of each callsign's open connection. */
  private active = new Map<string, number>()
  /**
   * Connections started per callsign. Track ids number a callsign's connections (`SAS123#0`, `SAS123#1`), so a late
   * report of one aircraft never renumbers another's.
   */
  private connections = new Map<string, number>()
  private controlSnapshots: { time: number; callsign: string; level?: number; lateral?: number | string | null }[] = []
  private activityEvents: NonNullable<Session["activityEvents"]> = []
  private stripEvents: NonNullable<Session["stripEvents"]> = []
  private published = new WeakSet<AircraftTrack>()
  /** Every radar event so far, in arrival order (storage order on the server). */
  private radar: RecordingEvent[] = []
  /** Newest radar event time applied (epoch milliseconds). */
  private radarThrough = -Infinity
  private readonly expectedId: string
  private readonly accountKey: string
  private readonly open = ++opens

  constructor(header: RecordingHeader, expectedId: string, accountKey: string) {
    this.expectedId = expectedId
    this.accountKey = accountKey
    this.name = header.name
    this.startedAt = header.startedAt
    this.endedAt = header.endedAt
    this.recorder = typeof header.controllerCallsign === "string" ? [header.controllerCallsign] : []
    this.source = header.source === "plugin" || header.source === "upload" ? header.source : undefined
    this.midnight = Math.floor(header.startedAt / DAY_MS) * DAY_MS
    this.startTime = this.toClock(header.startedAt)
    this.endTime = header.endedAt === null ? this.startTime : this.toClock(header.endedAt)
  }

  /** End of the timeline so far, on the log clock. */
  get end(): number {
    return this.endTime
  }

  private toClock(time: number): number {
    return (time - this.midnight) / 1000
  }

  /** The recording ended, or the server holds it completely up to `capturedThrough` (epoch milliseconds). */
  extend(endedAt: number | null, capturedThrough?: number) {
    if (endedAt !== null && this.endedAt === null && endedAt >= this.startedAt) this.endedAt = endedAt
    const end = this.endedAt ?? capturedThrough
    if (end !== undefined && end >= this.startedAt) this.endTime = Math.max(this.endTime, this.toClock(end))
  }

  append(raw: readonly unknown[]) {
    const events: RecordingEvent[] = []
    for (const event of raw) {
      this.totalMessages++
      if (!object(event) || !timestamp(event.time) || event.time < this.startedAt
        || (this.endedAt !== null && event.time > this.endedAt)
        || !["position", "disconnect", "activity"].includes(String(event.type)) || !object(event.data)) {
        this.malformed++
        continue
      }
      events.push(event as unknown as RecordingEvent)
    }
    // Upload retries and independently recorded activity can arrive out of clock order. Stable sorting preserves ties.
    events.sort((a, b) => a.time - b.time)
    const radar = events.filter((event) => event.type !== "activity")
    const late = radar.length > 0 && radar[0].time < this.radarThrough
    for (const event of events) {
      // Keep cancellations in source order with same-millisecond assignments. A radar
      // rebuild replays disconnects but must not insert the cancellations a second time.
      if (event.type === "disconnect") {
        const callsign = aircraftCallsign(event.callsign)
        if (callsign) this.controllerData(this.toClock(event.time), callsign, { clearedAltitude: 0, assignedHeading: 0 })
      }
      if (event.type === "activity") this.apply(event)
      else if (!late) this.apply(event)
    }
    for (const event of radar) this.radar.push(event)
    if (radar.length) this.radarThrough = Math.max(this.radarThrough, radar[radar.length - 1].time)
    if (late) this.rebuild()
  }

  /** Builds the tracks again from every radar event in time order, as one complete download would. */
  private rebuild() {
    this.tracks = []
    this.active = new Map()
    this.connections = new Map()
    this.reportCount = 0
    this.gapBreaks = 0
    this.pressureKnown = 0
    this.radarMalformed = 0
    // Stable: events at the same time keep their storage order, as in the download.
    for (const event of this.radar.slice().sort((a, b) => a.time - b.time)) this.apply(event)
  }

  /** The track at `index`, copied first if a published session holds it. */
  private writable(index: number): AircraftTrack {
    const track = this.tracks[index]
    if (!this.published.has(track)) return track
    const copy: AircraftTrack = { ...track, points: track.points.slice() }
    if (track.flightPlans) copy.flightPlans = track.flightPlans.slice()
    this.tracks[index] = copy
    return copy
  }

  private controllerData(time: number, callsign: string, data: Record<string, unknown>) {
    const raw = data.clearedAltitude
    const level = finite(raw) && Number.isInteger(raw) && raw >= 0 && raw <= 100000 ? raw : undefined
    // Older plugins only captured CFL. New snapshots include zero even when no heading is set.
    const heading = data.assignedHeading
    let lateral: number | string | null | undefined
    if (finite(heading) && Number.isInteger(heading) && heading >= 0 && heading <= 360) {
      const fix = typeof data.directTo === "string" && /^[A-Z0-9_-]{1,32}$/.test(data.directTo) ? data.directTo : null
      lateral = heading || fix
    }
    insertByTime(this.controlSnapshots, { time, callsign, level, lateral })
  }

  // Keep repeated snapshots until publication. A late live page can turn a repeat into a change.
  private controlChanges() {
    const assignments: NonNullable<Session["assignments"]> = []
    const clearedLevels: NonNullable<Session["clearedLevels"]> = []
    const levels = new Map<string, number>()
    const laterals = new Map<string, number | string>()
    const by = this.recorder[0] ?? ""
    for (const { time, callsign, level, lateral } of this.controlSnapshots) {
      if (level !== undefined && level !== (levels.get(callsign) ?? 0)) {
        levels.set(callsign, level)
        clearedLevels.push({ time, callsign, by, raw: level, altitude: level > 99 ? level : null, approach: level > 0 && level <= 99 })
      }
      const previous = laterals.get(callsign) ?? null
      if (lateral === undefined || lateral === previous) continue
      // Heading and direct replace each other. A cancellation clears whichever was active.
      if (typeof (lateral ?? previous) === "string") {
        assignments.push({ time, callsign, by, kind: "direct", value: null, fix: typeof lateral === "string" ? lateral : undefined })
      } else {
        assignments.push({ time, callsign, by, kind: "heading", value: typeof lateral === "number" ? lateral : null })
      }
      if (lateral === null) laterals.delete(callsign)
      else laterals.set(callsign, lateral)
    }
    return { assignments, clearedLevels }
  }

  private apply(event: RecordingEvent) {
    const time = this.toClock(event.time)
    this.endTime = Math.max(this.endTime, time)
    const callsign = aircraftCallsign(event.callsign)
    if (event.type === "activity") {
      if (typeof event.data.type !== "string" || typeof event.data.description !== "string") {
        this.malformed++
        return
      }
      if (callsign && event.data.type === "controller_data") this.controllerData(time, callsign, event.data)
      insertByTime(this.activityEvents, { time, callsign, type: event.data.type, description: event.data.description })
      insertByTime(this.stripEvents, { time, type: "activity", callsign, data: { ...event.data, recordedAt: event.time } })
      return
    }
    if (!callsign) {
      this.radarMalformed++
      return
    }
    if (event.type === "disconnect") {
      const index = this.active.get(callsign)
      if (index !== undefined) this.writable(index).endTime = time
      this.active.delete(callsign)
      return
    }
    const point = position(event.data, time)
    if (!point) {
      this.radarMalformed++
      return
    }
    let index = this.active.get(callsign)
    if (index === undefined) {
      index = this.tracks.length
      const connection = this.connections.get(callsign) ?? 0
      this.connections.set(callsign, connection + 1)
      this.tracks.push({ id: `${callsign}#${connection}`, callsign, points: [] })
      this.active.set(callsign, index)
    }
    const track = this.writable(index)
    const previous = track.points.at(-1)
    if (previous && time - previous.time > GAP_SECONDS) {
      point.breakBefore = true
      this.gapBreaks++
    }
    // At a shared timestamp the most recently recorded observation wins, as with message-log imports.
    if (previous?.time === time) {
      if (previous.breakBefore) point.breakBefore = true
      track.points[track.points.length - 1] = point
      if (previous.pressureAltitude !== undefined) this.pressureKnown--
    } else {
      track.points.push(point)
      this.reportCount++
    }
    if (point.pressureAltitude !== undefined) this.pressureKnown++
    const plan = flightPlan(event.data.flightPlan)
    if (plan && JSON.stringify(plan) !== JSON.stringify(track.flightPlan)) {
      const message = track.flightPlan ? "AM" : "FP"
      track.flightPlan = plan
      ;(track.flightPlans ??= []).push({ ...plan, time, message })
    }
  }

  session(live = false): Session {
    for (const track of this.tracks) this.published.add(track)
    const warnings: string[] = []
    const malformed = this.malformed + this.radarMalformed
    if (malformed) warnings.push(`${malformed} invalid recording events were skipped.`)
    if (!this.reportCount) warnings.push("No radar position reports have been saved in this session.")
    return {
      id: `server:${this.accountKey}:${this.expectedId}`, name: this.name, importedAt: this.importedAt,
      startTime: this.startTime, endTime: this.endTime,
      aircraftCount: this.tracks.length, reportCount: this.reportCount, tracks: this.tracks.slice(),
      trackingEvents: [], ...this.controlChanges(),
      activityEvents: this.activityEvents.slice(), stripEvents: this.stripEvents.slice(),
      serverRecording: {
        id: this.expectedId, accountKey: this.accountKey,
        ...(live ? { live: true, open: this.open } : {}),
        ...(this.source ? { source: this.source } : {}),
      },
      recorderCallsigns: this.recorder.slice(),
      diagnostics: {
        totalMessages: this.totalMessages, positionReports: this.reportCount, fastReports: 0, malformed, unsupported: 0,
        warnings, pointCount: this.reportCount, gapBreaks: this.gapBreaks,
        pressureAltitude: { known: this.pressureKnown, unknown: this.reportCount - this.pressureKnown },
      },
    }
  }
}

/** Appends in time order; an earlier item goes after any of the same time, so ties keep arrival order. */
function insertByTime<T extends { time: number }>(items: T[], item: T) {
  if (!items.length || items[items.length - 1].time <= item.time) {
    items.push(item)
    return
  }
  let low = 0
  let high = items.length
  while (low < high) {
    const middle = (low + high) >> 1
    if (items[middle].time <= item.time) low = middle + 1
    else high = middle
  }
  items.splice(low, 0, item)
}

/** Convert a complete download. */
export function decodeRecording(value: unknown, expectedId: string, accountKey: string): Session {
  if (!validRecordingHeader(value, expectedId) || !Array.isArray(value.events)) throw new Error("The server returned an unreadable recording.")
  const decoder = new RecordingDecoder(value, expectedId, accountKey)
  decoder.append(value.events)
  return decoder.session()
}
