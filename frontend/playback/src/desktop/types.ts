/**
 * Types mirroring docs/desktop/IPC_CONTRACT.md section 4. The native layer (src-tauri) implements the other half of this
 * file; if either side changes, change the contract in the same commit.
 *
 * All `*Ms` values are milliseconds on the session's monotonic capture timeline (0 = recording start) unless named `Utc`.
 */

export type CommandErrorCode =
  | "unsupported-os"
  | "not-found"
  | "busy"
  | "invalid-state"
  | "invalid-argument"
  | "process-unverified"
  | "device-unavailable"
  | "io"
  | "disk-full"
  | "package-invalid"
  | "package-unsupported"
  | "internal"

export interface CommandError {
  code: CommandErrorCode | (string & {})
  message: string
}

export interface Environment {
  platform: "windows" | "other"
  osBuild: number | null
  /** Windows build >= 20348. */
  captureSupported: boolean
  unsupportedReason: string | null
  appVersion: string
  /** Display only. */
  recordingsDir: string
}

export interface ProcessCandidate {
  pid: number
  /** Process creation time; identity = pid + startTime + exePath. */
  startTimeMs: number
  exePath: string
  name: string
  childPids: number[]
}

export interface MicDevice {
  id: string
  name: string
  isDefault: boolean
}

export interface PickedLog {
  fileName: string
  sizeBytes: number
  modifiedUtc: string | null
  changing: boolean
}

export interface PreflightConfig {
  /** null = auto-select when exactly one candidate. */
  process: { pid: number; startTimeMs: number } | null
  /** Must be explicit before recording can start. */
  micDeviceId: string | null
  /** User-confirmed; may be "" during preflight. */
  controllerCallsign: string
  /** null = ws://127.0.0.1:49080/ws */
  sdkUrl: string | null
}

export type RecorderState =
  | "idle"
  | "preflight"
  | "recording"
  | "degraded"
  | "finalizing"
  | "completed"
  | "failed"
  | "recoverable"

export type SourceState = "ready" | "waiting" | "lost" | "error" | "unselected" | "unsupported"

export interface SourceStatus {
  state: SourceState
  /** Human remediation text. */
  detail: string | null
}

export interface RecorderSources {
  process: SourceStatus
  sdk: SourceStatus
  voice: SourceStatus
  rx: SourceStatus
  mic: SourceStatus
  radarLog: SourceStatus
  disk: SourceStatus
}

export interface RecorderStatus {
  state: RecorderState
  sessionId: string | null
  startedAtUtc: string | null
  elapsedMs: number
  controllerCallsign: string | null
  sources: RecorderSources
  canStart: boolean
  cannotStartReasons: string[]
  /** null = unknown (SDK lost); the TX gate is closed. */
  pttActive: boolean | null
  /** True only while PCM is being persisted. */
  txGateOpen: boolean
  /** Latest known selected TX frequencies; null = unknown. */
  txFrequenciesHz: number[] | null
  activeRx: { callsign: string; frequencyHz: number | null }[]
  /** 0..1 peak; only during a mic test or while the gate is open. */
  micLevel: number | null
  rxLevel: number | null
  disk: { freeBytes: number | null; reserveBytes: number; estimatedBytesPerHour: number; low: boolean }
  gapCount: number
  lastError: string | null
}

export type SessionStatus = "recording" | "complete" | "partial" | "recoverable" | "failed"
export type RadarState = "attached" | "awaiting-log"

export interface RadarAlignment {
  /** Unwrapped log clock seconds of the first header (`Session.startTime`). */
  firstLogTimeSeconds: number
  /** Capture-timeline position of that instant (may be negative). */
  firstLogTimeCaptureOffsetMs: number
  alignmentSource: "user-confirmed" | "estimated"
  /** Confirmed LOG clock zone: "UTC" or "UTC+01:00" style offset. */
  timezone: string
  /** Confirmed calendar date of the first header, YYYY-MM-DD. */
  logDateUtc: string | null
  /** User fine adjustment already included in `firstLogTimeCaptureOffsetMs`. */
  manualOffsetMs: number
}

export interface AudioStreamInfo {
  kind: "mixed-process-render" | "ptt-gated-microphone"
  format: "pcm_s16le"
  sampleRate: number
  channels: number
}

export interface Manifest {
  schemaVersion: 1
  sessionId: string
  controller: string | null
  startedAtUtc: string
  durationMs: number
  status: SessionStatus
  appVersion: string
  radar: { state: RadarState; path: string | null; alignment: RadarAlignment | null }
  audio: {
    chunkIndex: "audio/chunks.jsonl"
    transmissions: "audio/transmissions.jsonl"
    rx: AudioStreamInfo | null
    tx: AudioStreamInfo | null
  }
  diagnostics: { events: "diagnostics/events.jsonl"; gapCount: number; recovered: boolean; notes: string[] }
}

export interface SessionEntry {
  sessionId: string
  status: SessionStatus
  controller: string | null
  startedAtUtc: string
  durationMs: number
  hasRx: boolean
  hasTx: boolean
  radarState: RadarState
  aligned: boolean
  gapCount: number
  sizeBytes: number
  /** Came from an .esplayback package. */
  imported: boolean
}

export interface ChunkRecord {
  stream: "rx" | "tx"
  /** Relative, e.g. "audio/rx/000001.wav". */
  path: string
  startMs: number
  durationMs: number
  sampleRate: number
  channels: number
  frames: number
  discontinuityBefore?: boolean
}

export interface Transmission {
  /** "rx-0001" / "tx-0001". */
  id: string
  direction: "RX" | "TX"
  /** RX: as reported by the SDK. TX: confirmed controller callsign. */
  callsign: string | null
  /** Empty when unknown. */
  frequenciesHz: number[]
  startMs: number
  /** null only while still open in a live status. */
  endMs: number | null
  source: "trackaudio-sdk"
  audioTrack: "rx" | "tx"
  attribution: "mixed" | "ptt-gated-microphone"
  endReason: "observed-end" | "disconnect" | "timeout" | "stop" | "recovery" | "duplicate-start"
  timingQuality: "event-arrival" | "uncertain"
  uncertain: boolean
  activeTransmitters?: string[]
}

export interface Gap {
  stream: "rx" | "tx" | "sdk"
  startMs: number
  endMs: number | null
  /** "source-lost" | "queue-overflow" | "device-error" | "sdk-disconnect" | "process-exit" | "recovery" | ... */
  reason: string
}

export interface SessionDetail {
  manifest: Manifest
  chunks: ChunkRecord[]
  transmissions: Transmission[]
  gaps: Gap[]
  /** Ends with "/<sessionId>/"; media is `mediaBaseUrl + relativePath`. */
  mediaBaseUrl: string
}

export interface ExportResult {
  fileName: string
  sizeBytes: number
}

export interface LibraryChangedPayload {
  sessionId: string | null
}

export interface QuitRequestedPayload {
  recording: boolean
}
