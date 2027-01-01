import type { ChunkRecord, Gap, SessionDetail, Transmission } from "@/desktop/types"

export type { ChunkRecord, Gap, Transmission }

export type StreamId = "rx" | "tx"

/** Everything the audio side needs to know about one capture session. */
export interface AudioTimeline {
  sessionId: string
  /** Capture length, ms (monotonic capture timeline). Infinity when audio may belong to any later moment too. */
  durationMs: number
  chunks: readonly ChunkRecord[]
  transmissions: readonly Transmission[]
  gaps: readonly Gap[]
  /** Ends with "/<sessionId>/". Media URL = mediaBaseUrl + chunk.path. */
  mediaBaseUrl: string
  /** Reads a chunk by its path instead, for media behind a sign-in. */
  readMedia?: (path: string, signal: AbortSignal) => Promise<ArrayBuffer>
}

/** A chunk that will read no better next time: it is gone, or this browser cannot decode it. */
export class UnreadableChunkError extends Error {}

export function timelineOf(detail: SessionDetail): AudioTimeline {
  return {
    sessionId: detail.manifest.sessionId,
    durationMs: detail.manifest.durationMs,
    chunks: detail.chunks,
    transmissions: detail.transmissions,
    gaps: detail.gaps,
    mediaBaseUrl: detail.mediaBaseUrl,
  }
}

/** Per-stream user controls (persisted in `audio-settings.ts`). */
export interface StreamGain {
  muted: boolean
  /** 0..1 */
  volume: number
}

export interface AudioGains {
  rx: StreamGain
  tx: StreamGain
}

export const DEFAULT_GAINS: AudioGains = {
  rx: { muted: false, volume: 1 },
  tx: { muted: false, volume: 1 },
}

/** Highest engine speed at which audio is played; above it audio is muted and only the indicators run. */
export const MAX_AUDIBLE_SPEED = 2
/** Highest speed at which the audio is pitch-correct and verified. Speeds above 1 are labelled "unverified". */
export const VERIFIED_SPEED = 1
