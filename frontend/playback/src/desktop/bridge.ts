import { isDesktop } from "./runtime"
import type {
  CommandError,
  Environment,
  ExportResult,
  LibraryChangedPayload,
  MicDevice,
  PickedLog,
  PreflightConfig,
  ProcessCandidate,
  QuitRequestedPayload,
  RadarAlignment,
  RecorderStatus,
  SessionDetail,
  SessionEntry,
} from "./types"

/**
 * The only door from the UI to native code. One method per command in docs/desktop/IPC_CONTRACT.md section 2, one
 * subscription per event in section 3. UI code depends on this interface, never on `@tauri-apps/*`, so tests run against
 * the in-memory fake (fake-bridge.ts) and the web build never loads the Tauri implementation.
 */
export interface DesktopBridge {
  getEnvironment(): Promise<Environment>
  discoverTrackAudio(): Promise<ProcessCandidate[]>
  listMicrophones(): Promise<MicDevice[]>
  startMicTest(deviceId: string): Promise<void>
  stopMicTest(): Promise<void>
  /** null = the user cancelled the native dialog. */
  pickRadarLog(): Promise<PickedLog | null>
  clearPickedRadarLog(): Promise<void>

  startPreflight(config: PreflightConfig): Promise<RecorderStatus>
  cancelPreflight(): Promise<RecorderStatus>
  /**
   * `disclosureAccepted` is the state of the consent checkbox the user ticked for THIS recording; native rejects `false`
   * with `invalid-argument`. It is never defaulted on the user's behalf.
   */
  startRecording(disclosureAccepted: boolean): Promise<RecorderStatus>
  stopRecording(): Promise<RecorderStatus>
  getRecorderStatus(): Promise<RecorderStatus>

  listSessions(): Promise<SessionEntry[]>
  getSession(sessionId: string): Promise<SessionDetail>
  recoverSession(sessionId: string): Promise<SessionEntry>
  deleteSession(sessionId: string): Promise<void>
  /** null = cancelled. Rejects with `invalid-state` when the chosen file is still changing. */
  attachRadarLog(sessionId: string): Promise<SessionEntry | null>
  setRadarAlignment(sessionId: string, alignment: RadarAlignment | null): Promise<SessionEntry>
  /** null = cancelled. */
  exportSession(sessionId: string): Promise<ExportResult | null>
  /** null = cancelled. */
  importPackage(): Promise<SessionEntry | null>
  openRecordingsDir(): Promise<void>
  confirmQuit(stopRecording: boolean): Promise<void>

  /** Each subscription returns its unsubscribe function. Safe to call it before the listener is registered. */
  onRecorderStatus(cb: (status: RecorderStatus) => void): () => void
  onLibraryChanged(cb: (payload: LibraryChangedPayload) => void): () => void
  onQuitRequested(cb: (payload: QuitRequestedPayload) => void): () => void
}

/** Rejection type of every bridge call. Mirrors the contract's `CommandError` and survives `instanceof Error` checks. */
export class DesktopError extends Error {
  readonly code: string
  constructor(code: string, message: string) {
    super(message)
    this.name = "DesktopError"
    this.code = code
  }
}

/** Normalise whatever Tauri rejected with (a `CommandError` object, a string, an Error) into a `DesktopError`. */
export function toDesktopError(err: unknown): DesktopError {
  if (err instanceof DesktopError) return err
  if (typeof err === "string") return new DesktopError("internal", err)
  if (err && typeof err === "object") {
    const e = err as Partial<CommandError> & { message?: unknown }
    const message = typeof e.message === "string" && e.message ? e.message : "The desktop app reported an error."
    return new DesktopError(typeof e.code === "string" ? e.code : "internal", message)
  }
  return new DesktopError("internal", "The desktop app reported an error.")
}

let override: DesktopBridge | null = null
let loading: Promise<DesktopBridge> | null = null

/** Tests: install (or clear with null) a bridge. `isDesktop()` is bypassed while one is installed. */
export function setBridgeForTests(bridge: DesktopBridge | null) {
  override = bridge
  loading = null
}

/** True when native capabilities exist: running inside the desktop shell (or a test installed a bridge). */
export function desktopAvailable(): boolean {
  return override !== null || isDesktop()
}

/**
 * The bridge for this runtime. In the browser this rejects without touching native code or the Tauri module. The Tauri
 * implementation is a dynamic import so the web bundle's entry chunk never contains `@tauri-apps/*`.
 */
export function getBridge(): Promise<DesktopBridge> {
  if (override) return Promise.resolve(override)
  if (!isDesktop()) return Promise.reject(new DesktopError("unsupported-os", "Desktop features are only available in the ESplayback Desktop app."))
  loading ??= import("./tauri-bridge").then((m) => m.createTauriBridge())
  loading.catch(() => {
    loading = null
  })
  return loading
}
