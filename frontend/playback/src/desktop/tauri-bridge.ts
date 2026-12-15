/**
 * Tauri implementation of DesktopBridge. Loaded ONLY through the dynamic import in bridge.ts, so `@tauri-apps/*` is a
 * separate chunk that the web build never fetches.
 */
import type { UnlistenFn } from "@tauri-apps/api/event"
import { toDesktopError, type DesktopBridge } from "./bridge"
import type { LibraryChangedPayload, QuitRequestedPayload, RecorderStatus } from "./types"

export async function createTauriBridge(): Promise<DesktopBridge> {
  const [{ invoke }, { listen }] = await Promise.all([import("@tauri-apps/api/core"), import("@tauri-apps/api/event")])

  // Argument names are camelCase in JSON; Tauri maps them to the snake_case Rust parameters.
  const call = async <T>(command: string, args?: Record<string, unknown>): Promise<T> => {
    try {
      return await invoke<T>(command, args)
    } catch (err) {
      throw toDesktopError(err)
    }
  }

  const subscribe = <T>(event: string, cb: (payload: T) => void): (() => void) => {
    let off: UnlistenFn | null = null
    let cancelled = false
    void listen<T>(event, (e) => cb(e.payload)).then(
      (fn) => {
        if (cancelled) fn()
        else off = fn
      },
      () => {
        /* the event bus is unavailable: the panel falls back to polling get_recorder_status on user action */
      },
    )
    return () => {
      cancelled = true
      off?.()
      off = null
    }
  }

  return {
    getEnvironment: () => call("get_environment"),
    discoverTrackAudio: () => call("discover_trackaudio"),
    listMicrophones: () => call("list_microphones"),
    startMicTest: (deviceId) => call("start_mic_test", { deviceId }),
    stopMicTest: () => call("stop_mic_test"),
    pickRadarLog: () => call("pick_radar_log"),
    clearPickedRadarLog: () => call("clear_picked_radar_log"),

    startPreflight: (config) => call("start_preflight", { config }),
    cancelPreflight: () => call("cancel_preflight"),
    startRecording: (disclosureAccepted) => call("start_recording", { disclosureAccepted }),
    stopRecording: () => call("stop_recording"),
    getRecorderStatus: () => call("get_recorder_status"),

    listSessions: () => call("list_sessions"),
    getSession: (sessionId) => call("get_session", { sessionId }),
    recoverSession: (sessionId) => call("recover_session", { sessionId }),
    deleteSession: (sessionId) => call("delete_session", { sessionId }),
    attachRadarLog: (sessionId) => call("attach_radar_log", { sessionId }),
    setRadarAlignment: (sessionId, alignment) => call("set_radar_alignment", { sessionId, alignment }),
    exportSession: (sessionId) => call("export_session", { sessionId }),
    importPackage: () => call("import_package"),
    openRecordingsDir: () => call("open_recordings_dir"),
    confirmQuit: (stopRecording) => call("confirm_quit", { stopRecording }),

    onRecorderStatus: (cb) => subscribe<RecorderStatus>("recorder://status", cb),
    onLibraryChanged: (cb) => subscribe<LibraryChangedPayload>("library://changed", cb),
    onQuitRequested: (cb) => subscribe<QuitRequestedPayload>("app://quit-requested", cb),
  }
}
