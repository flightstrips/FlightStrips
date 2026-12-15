import type { Session } from "@/lib/core-types"
import { flightPlanAt } from "@/core/playback"
import type { RecordingEvent } from "./types"

export const MAX_UPLOAD_EVENTS = 500_000
export const MAX_UPLOAD_BYTES = 64 * 1024 * 1024

/** A stable private resource ID makes an interrupted upload safe to retry even after reopening the page. */
export async function radarUploadId(json: string, account: string): Promise<string> {
  const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(`FlightStrips radar upload v1\0${account}\0${json}`)))
  // RFC 9562 UUIDv8: the first 128 hash bits with the custom-version and variant bits set.
  hash[6] = (hash[6] & 15) | 128
  hash[8] = (hash[8] & 63) | 128
  const hex = [...hash.slice(0, 16)].map((byte) => byte.toString(16).padStart(2, "0")).join("")
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

// The server drops reports outside these bounds (backend recordings model.go).
// Skipping them here keeps a track's plan on the first report the server keeps.
const plausible = (p: { lat: number; lon: number; altitude: number; speed: number; heading: number }) =>
  [p.lat, p.lon, p.altitude, p.speed, p.heading].every(Number.isFinite) &&
  Math.abs(p.lat) <= 90 && Math.abs(p.lon) <= 180 && p.altitude >= -2000 && p.altitude <= 100_000 &&
  p.speed >= 0 && p.speed <= 2500 && p.heading >= 0 && p.heading <= 360

export interface RecordingUpload {
  version: 1
  name: string
  startedAt: number
  endedAt: number
  events: RecordingEvent[]
}

/** EuroScope logs have a clock, but no reliable date. The controller explicitly supplies the first UTC day. */
export function recordingUpload(session: Session, utcDate: string): RecordingUpload {
  const midnight = Date.parse(`${utcDate}T00:00:00Z`)
  if (!/^\d{4}-\d{2}-\d{2}$/.test(utcDate) || !Number.isFinite(midnight) || new Date(midnight).toISOString().slice(0, 10) !== utcDate) throw new Error("Choose the UTC date of the first day in this recording.")
  if (midnight < Date.UTC(2000, 0, 1)) throw new Error("The recording date must be in 2000 or later.")
  const at = (time: number) => Math.round(midnight + time * 1000)
  const startedAt = at(session.startTime)
  const endedAt = at(session.endTime)
  if (!Number.isFinite(startedAt) || !Number.isFinite(endedAt) || endedAt < startedAt || endedAt - startedAt > 48 * 3600_000) throw new Error("Uploaded sessions can cover at most 48 hours.")
  if (endedAt > Date.now() + 300_000) throw new Error("The recording ends in the future. Check its UTC date.")
  const count = session.tracks.reduce((total, track) => total + track.points.length + (track.endTime === undefined ? 0 : 1), 0)
  if (count > MAX_UPLOAD_EVENTS) throw new Error("This recording exceeds the upload limit of 500,000 radar events. You can still open it locally.")
  const events: RecordingEvent[] = []
  // Emit each connection's final report before its disconnect, then any later
  // connection. Track storage order need not match connection creation order.
  const connections = [...session.tracks].sort((a, b) => (a.points[0]?.time ?? Infinity) - (b.points[0]?.time ?? Infinity))
  for (const track of connections) {
    // Playback keeps a connection's plan until a different one arrives, so the
    // plan goes with the first report and again only when it changes.
    // Repeating it on every report made busy logs several times larger.
    let sentPlan: string | undefined
    for (const point of track.points) {
      if (!plausible(point)) continue
      const observedPlan = flightPlanAt(track, point.time)
      const normalized = observedPlan ? Object.fromEntries(["aircraft", "departure", "destination", "route", "remarks", "cruiseAltitude"]
        .filter((key) => observedPlan[key as keyof typeof observedPlan] !== undefined)
        .map((key) => [key, observedPlan[key as keyof typeof observedPlan]])) : undefined
      const planKey = normalized ? JSON.stringify(normalized) : undefined
      const plan = planKey !== undefined && planKey !== sentPlan ? normalized : undefined
      if (plan) sentPlan = planKey
      events.push({ time: at(point.time), type: "position", callsign: track.callsign, data: {
        lat: point.lat, lon: point.lon, altitude: point.altitude, speed: point.speed, heading: point.heading,
        ...(point.pressureAltitude === undefined ? {} : { pressureAltitude: point.pressureAltitude }),
        ...(point.squawk === undefined ? {} : { squawk: point.squawk }),
        ...(plan ? { flightPlan: plan } : {}),
      } })
    }
    if (track.endTime !== undefined) events.push({ time: at(track.endTime), type: "disconnect", callsign: track.callsign, data: {} })
  }
  if (!events.some((event) => event.type === "position")) throw new Error("This file contains no radar reports to upload.")
  events.sort((a, b) => a.time - b.time)
  const name = Array.from(session.name.replace(/\p{Cc}/gu, "").trim()).slice(0, 160).join("") || "Uploaded radar session"
  return { version: 1, name, startedAt, endedAt, events }
}
