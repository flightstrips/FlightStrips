import type { AudioTimeline, ChunkRecord, Transmission } from "@/audio/types"

/** One stretch of sound, as the server lists it. Times are epoch milliseconds. */
interface Clip {
  id: string
  stream: "received" | "transmitted"
  startedAt: number
  durationMs: number
}

interface Call {
  direction: "received" | "transmitted"
  callsign?: string
  frequencies: number[]
  startedAt: number
  endedAt: number
  endReason: string
}

export interface RecordedAudio {
  clips: Clip[]
  transmissions: Call[]
}

function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

const time = (value: unknown): value is number => typeof value === "number" && Number.isSafeInteger(value) && value > 0
const side = (value: unknown) => value === "received" || value === "transmitted"

/** Entries that cannot be read are left out: the rest is still worth hearing. */
export function decodeAudio(value: unknown): RecordedAudio {
  if (!object(value) || !Array.isArray(value.clips) || !Array.isArray(value.transmissions)) throw new Error("The server returned unreadable radio audio.")
  return {
    clips: value.clips.filter((clip: unknown): clip is Clip => object(clip) && side(clip.stream) && time(clip.startedAt) && time(clip.durationMs)
      && clip.id === `${String(clip.stream)}-${clip.startedAt}`),
    transmissions: value.transmissions.filter((call: unknown): call is Call => object(call) && side(call.direction) && time(call.startedAt) && time(call.endedAt)
      && call.endedAt >= call.startedAt && Array.isArray(call.frequencies) && call.frequencies.every(time) && typeof call.endReason === "string"
      && (call.callsign === undefined || typeof call.callsign === "string")),
  }
}

/**
 * The audio on the player's own timeline, which starts when the session did. `sessionId` tells one open of a session
 * from the next, and `controller` is who made the calls that were transmitted. Audio from just before the session, which
 * the server accepts because clocks differ, has no place on it.
 */
export function timelineOfRecording(audio: RecordedAudio, sessionId: string, startedAt: number, controller: string | null, readMedia: AudioTimeline["readMedia"]): AudioTimeline {
  const stream = (name: Clip["stream"]) => name === "received" ? "rx" as const : "tx" as const
  const chunks = audio.clips.map((clip): ChunkRecord => ({
    stream: stream(clip.stream), path: clip.id, startMs: clip.startedAt - startedAt, durationMs: clip.durationMs,
    sampleRate: 48_000, channels: 1, frames: clip.durationMs * 48,
  })).filter((chunk) => chunk.startMs + chunk.durationMs > 0)
  const transmissions = audio.transmissions.map((call, index): Transmission => {
    const released = call.endReason === "released"
    return {
      id: `${stream(call.direction)}-${index}`, direction: call.direction === "received" ? "RX" : "TX",
      callsign: call.direction === "received" ? call.callsign || null : controller,
      frequenciesHz: call.frequencies, startMs: Math.max(0, call.startedAt - startedAt), endMs: call.endedAt - startedAt,
      source: "trackaudio-sdk", audioTrack: stream(call.direction), attribution: call.direction === "received" ? "mixed" : "ptt-gated-microphone",
      endReason: released ? "observed-end" : "disconnect", timingQuality: released ? "event-arrival" : "uncertain", uncertain: !released,
    }
  }).filter((call) => call.endMs! > 0)
  // Audio covers the whole session, whose end still moves while it is recorded: silence after the last call is silence.
  return { sessionId, durationMs: Infinity, chunks, transmissions, gaps: [], mediaBaseUrl: "", readMedia }
}
