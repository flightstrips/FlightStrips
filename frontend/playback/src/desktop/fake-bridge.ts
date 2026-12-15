import { DesktopError, type DesktopBridge } from "./bridge"
import type {
  Environment,
  ExportResult,
  LibraryChangedPayload,
  MicDevice,
  PickedLog,
  PreflightConfig,
  ProcessCandidate,
  QuitRequestedPayload,
  RadarAlignment,
  RecorderSources,
  RecorderStatus,
  SessionDetail,
  SessionEntry,
  SourceStatus,
} from "./types"

const src = (state: SourceStatus["state"], detail: string | null = null): SourceStatus => ({ state, detail })

export function idleSources(): RecorderSources {
  return {
    process: src("waiting", "TrackAudio was not found. Start TrackAudio, then press Retry."),
    sdk: src("waiting"),
    voice: src("waiting"),
    rx: src("waiting"),
    mic: src("unselected", "Choose the microphone you use for TrackAudio."),
    radarLog: src("unselected"),
    disk: src("ready"),
  }
}

export function idleStatus(patch: Partial<RecorderStatus> = {}): RecorderStatus {
  return {
    state: "idle",
    sessionId: null,
    startedAtUtc: null,
    elapsedMs: 0,
    controllerCallsign: null,
    sources: idleSources(),
    canStart: false,
    cannotStartReasons: [],
    pttActive: null,
    txGateOpen: false,
    txFrequenciesHz: null,
    activeRx: [],
    micLevel: null,
    rxLevel: null,
    disk: { freeBytes: 200 * 1024 ** 3, reserveBytes: 2 * 1024 ** 3, estimatedBytesPerHour: 400 * 1024 ** 2, low: false },
    gapCount: 0,
    lastError: null,
    ...patch,
  }
}

export function readyStatus(patch: Partial<RecorderStatus> = {}): RecorderStatus {
  return idleStatus({
    state: "preflight",
    controllerCallsign: "EKCH_APP",
    sources: {
      process: src("ready"),
      sdk: src("ready"),
      voice: src("ready"),
      rx: src("ready"),
      mic: src("ready"),
      radarLog: src("unselected"),
      disk: src("ready"),
    },
    canStart: true,
    ...patch,
  })
}

/**
 * In-memory DesktopBridge for tests: implements the contract's commands over plain objects, records every call, and lets a
 * test drive the native side (`setStatus`, `emitQuitRequested`, `failNext`). It does NOT reproduce native behaviour; it only
 * proves the frontend honours the contract.
 */
export class FakeBridge implements DesktopBridge {
  environment: Environment = {
    platform: "windows",
    osBuild: 26100,
    captureSupported: true,
    unsupportedReason: null,
    appVersion: "0.0.0-test",
    recordingsDir: "C:\\Users\\test\\AppData\\Roaming\\ESplayback\\recordings",
  }
  candidates: ProcessCandidate[] = [{ pid: 4242, startTimeMs: 1000, exePath: "C:\\Program Files\\TrackAudio\\TrackAudio.exe", name: "TrackAudio.exe", childPids: [4243] }]
  microphones: MicDevice[] = [
    { id: "mic-default", name: "Headset microphone", isDefault: true },
    { id: "mic-usb", name: "USB condenser", isDefault: false },
  ]
  status: RecorderStatus = idleStatus()
  /** Sources every preflight reports instead of "ready" (for example an SDK that is not connected, which native allows). */
  sourceOverrides: Partial<RecorderSources> = {}
  sessions = new Map<string, SessionDetail>()
  /** Radar snapshot bytes served by `radarFetch` (session id -> text). */
  radarText = new Map<string, string>()
  pickedLog: PickedLog | null = null
  nextPickedLog: PickedLog | null = null
  nextAttach: { text: string } | null = null
  calls: { name: string; args: unknown[] }[] = []
  private failures = new Map<string, DesktopError>()
  private statusListeners = new Set<(s: RecorderStatus) => void>()
  private libraryListeners = new Set<(p: LibraryChangedPayload) => void>()
  private quitListeners = new Set<(p: QuitRequestedPayload) => void>()

  // --- test controls ---------------------------------------------------------------------
  failNext(command: string, code: string, message: string) {
    this.failures.set(command, new DesktopError(code, message))
  }
  setStatus(patch: Partial<RecorderStatus> | RecorderStatus) {
    this.status = { ...this.status, ...patch }
    this.statusListeners.forEach((l) => l(this.status))
  }
  emitQuitRequested(recording: boolean) {
    this.quitListeners.forEach((l) => l({ recording }))
  }
  emitLibraryChanged(sessionId: string | null) {
    this.libraryListeners.forEach((l) => l({ sessionId }))
  }
  addSession(detail: SessionDetail) {
    this.sessions.set(detail.manifest.sessionId, detail)
    this.emitLibraryChanged(detail.manifest.sessionId)
  }
  called(name: string) {
    return this.calls.filter((c) => c.name === name)
  }

  private async run<T>(name: string, args: unknown[], body: () => T | Promise<T>): Promise<T> {
    this.calls.push({ name, args })
    const failure = this.failures.get(name)
    if (failure) {
      this.failures.delete(name)
      throw failure
    }
    return await body()
  }

  private entry(d: SessionDetail): SessionEntry {
    const m = d.manifest
    return {
      sessionId: m.sessionId,
      status: m.status,
      controller: m.controller,
      startedAtUtc: m.startedAtUtc,
      durationMs: m.durationMs,
      hasRx: !!m.audio.rx,
      hasTx: !!m.audio.tx,
      radarState: m.radar.state,
      aligned: !!m.radar.alignment,
      gapCount: m.diagnostics.gapCount,
      sizeBytes: 1024,
      imported: false,
    }
  }
  private must(id: string): SessionDetail {
    const d = this.sessions.get(id)
    if (!d) throw new DesktopError("not-found", `Session ${id} does not exist.`)
    return d
  }

  // --- DesktopBridge ---------------------------------------------------------------------
  getEnvironment = () => this.run("getEnvironment", [], () => this.environment)
  discoverTrackAudio = () => this.run("discoverTrackAudio", [], () => this.candidates)
  listMicrophones = () => this.run("listMicrophones", [], () => this.microphones)
  startMicTest = (deviceId: string) => this.run("startMicTest", [deviceId], () => {
    if (this.status.state === "recording" || this.status.state === "degraded") throw new DesktopError("invalid-state", "A mic test cannot run while recording.")
    this.setStatus({ micLevel: 0.4 })
  })
  stopMicTest = () => this.run("stopMicTest", [], () => this.setStatus({ micLevel: null }))
  pickRadarLog = () => this.run("pickRadarLog", [], () => {
    this.pickedLog = this.nextPickedLog
    return this.pickedLog
  })
  clearPickedRadarLog = () => this.run("clearPickedRadarLog", [], () => {
    this.pickedLog = null
  })

  startPreflight = (config: PreflightConfig) => this.run("startPreflight", [config], () => {
    // Native accepts start_preflight from everything except an active session (deviation 2); `recoverable` is idle.
    if (!["recording", "degraded", "finalizing"].includes(this.status.state)) {
      const ready = readyStatus({ controllerCallsign: config.controllerCallsign || null, canStart: !!config.micDeviceId && !!config.controllerCallsign })
      this.setStatus({ ...ready, sources: { ...ready.sources, ...this.sourceOverrides } })
    }
    return this.status
  })
  cancelPreflight = () => this.run("cancelPreflight", [], () => {
    if (this.status.state === "preflight") this.setStatus(idleStatus())
    return this.status
  })
  startRecording = (disclosureAccepted: boolean) => this.run("startRecording", [disclosureAccepted], () => {
    // Native: start_recording({ disclosureAccepted: false }) -> invalid-argument (IPC_CONTRACT deviation 6).
    if (!disclosureAccepted) throw new DesktopError("invalid-argument", "The recording disclosure must be accepted.")
    if (this.status.state === "recording") return this.status
    if (this.status.state !== "preflight" || !this.status.canStart) throw new DesktopError("invalid-state", "Recording cannot start yet.")
    this.setStatus({ state: "recording", sessionId: "00000000-0000-4000-8000-000000000001", startedAtUtc: "2026-12-03T16:30:00Z", elapsedMs: 0 })
    return this.status
  })
  stopRecording = () => this.run("stopRecording", [], () => {
    if (this.status.state === "recording" || this.status.state === "degraded") this.setStatus({ state: "completed" })
    return this.status
  })
  getRecorderStatus = () => this.run("getRecorderStatus", [], () => this.status)

  listSessions = () => this.run("listSessions", [], () => [...this.sessions.values()].map((d) => this.entry(d)).sort((a, b) => b.startedAtUtc.localeCompare(a.startedAtUtc)))
  getSession = (id: string) => this.run("getSession", [id], () => this.must(id))
  recoverSession = (id: string) => this.run("recoverSession", [id], () => {
    const d = this.must(id)
    d.manifest = { ...d.manifest, status: "partial", diagnostics: { ...d.manifest.diagnostics, recovered: true } }
    this.emitLibraryChanged(id)
    return this.entry(d)
  })
  deleteSession = (id: string) => this.run("deleteSession", [id], () => {
    this.must(id)
    this.sessions.delete(id)
    this.radarText.delete(id)
    this.emitLibraryChanged(id)
  })
  attachRadarLog = (id: string) => this.run("attachRadarLog", [id], () => {
    const d = this.must(id)
    if (!this.nextAttach) return null
    this.radarText.set(id, this.nextAttach.text)
    d.manifest = { ...d.manifest, radar: { state: "attached", path: "radar/euroscope.txt", alignment: null } }
    this.nextAttach = null
    this.emitLibraryChanged(id)
    return this.entry(d)
  })
  setRadarAlignment = (id: string, alignment: RadarAlignment | null) => this.run("setRadarAlignment", [id, alignment], () => {
    const d = this.must(id)
    d.manifest = { ...d.manifest, radar: { ...d.manifest.radar, alignment } }
    this.emitLibraryChanged(id)
    return this.entry(d)
  })
  exportSession = (id: string) => this.run<ExportResult | null>("exportSession", [id], () => {
    this.must(id)
    return { fileName: `${id}.esplayback`, sizeBytes: 1024 }
  })
  importPackage = () => this.run<SessionEntry | null>("importPackage", [], () => null)
  openRecordingsDir = () => this.run("openRecordingsDir", [], () => undefined)
  confirmQuit = (stopRecording: boolean) => this.run("confirmQuit", [stopRecording], () => undefined)

  onRecorderStatus = (cb: (s: RecorderStatus) => void) => {
    this.statusListeners.add(cb)
    return () => void this.statusListeners.delete(cb)
  }
  onLibraryChanged = (cb: (p: LibraryChangedPayload) => void) => {
    this.libraryListeners.add(cb)
    return () => void this.libraryListeners.delete(cb)
  }
  onQuitRequested = (cb: (p: QuitRequestedPayload) => void) => {
    this.quitListeners.add(cb)
    return () => void this.quitListeners.delete(cb)
  }
}
