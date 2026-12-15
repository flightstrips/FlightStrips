import type { ChunkRecord, Gap, Manifest, RadarAlignment, SessionDetail, Transmission } from "@/desktop/types"

export const SESSION_ID = "550e8400-e29b-41d4-a716-446655440000"

export function manifest(over: Partial<Manifest> & { radar?: Partial<Manifest["radar"]> } = {}): Manifest {
  const { radar, ...rest } = over
  return {
    schemaVersion: 1,
    sessionId: SESSION_ID,
    controller: "EKCH_APP",
    startedAtUtc: "2026-12-03T16:30:00Z",
    durationMs: 180_000,
    status: "complete",
    appVersion: "1.5.0",
    radar: { state: "awaiting-log", path: null, alignment: null, ...radar },
    audio: {
      chunkIndex: "audio/chunks.jsonl",
      transmissions: "audio/transmissions.jsonl",
      rx: { kind: "mixed-process-render", format: "pcm_s16le", sampleRate: 48000, channels: 2 },
      tx: { kind: "ptt-gated-microphone", format: "pcm_s16le", sampleRate: 48000, channels: 1 },
    },
    diagnostics: { events: "diagnostics/events.jsonl", gapCount: 0, recovered: false, notes: [] },
    ...rest,
  }
}

export function rxChunk(i: number, len = 60_000): ChunkRecord {
  return { stream: "rx", path: `audio/rx/${String(i + 1).padStart(6, "0")}.wav`, startMs: i * len, durationMs: len, sampleRate: 48000, channels: 2, frames: (len / 1000) * 48000 }
}

export function rxTransmission(n: number, startMs: number, endMs: number | null, over: Partial<Transmission> = {}): Transmission {
  return {
    id: `rx-${String(n).padStart(4, "0")}`,
    direction: "RX",
    callsign: "SAS123",
    frequenciesHz: [119_800_000],
    startMs,
    endMs,
    source: "trackaudio-sdk",
    audioTrack: "rx",
    attribution: "mixed",
    endReason: "observed-end",
    timingQuality: "event-arrival",
    uncertain: false,
    ...over,
  }
}

export function txTransmission(n: number, startMs: number, endMs: number | null, over: Partial<Transmission> = {}): Transmission {
  return rxTransmission(n, startMs, endMs, {
    id: `tx-${String(n).padStart(4, "0")}`,
    direction: "TX",
    audioTrack: "tx",
    attribution: "ptt-gated-microphone",
    callsign: "EKCH_APP",
    ...over,
  })
}

export function detail(over: Partial<SessionDetail> & { manifest?: Manifest } = {}): SessionDetail {
  return {
    manifest: manifest(),
    chunks: [rxChunk(0), rxChunk(1), rxChunk(2)],
    transmissions: [rxTransmission(1, 12_500, 16_320), txTransmission(1, 20_000, 22_000), rxTransmission(2, 21_000, 24_000, { callsign: "DLH9AB", uncertain: true, endReason: "disconnect", timingQuality: "uncertain" })],
    gaps: [{ stream: "rx", startMs: 100_000, endMs: 103_000, reason: "source-lost" } satisfies Gap],
    mediaBaseUrl: `http://esmedia.localhost/${SESSION_ID}/`,
    ...over,
  }
}

export function alignment(over: Partial<RadarAlignment> = {}): RadarAlignment {
  return { firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: -10_000, alignmentSource: "user-confirmed", timezone: "UTC", logDateUtc: "2026-12-03", manualOffsetMs: 0, ...over }
}
