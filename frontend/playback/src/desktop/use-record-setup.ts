import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { errorMessage } from "@/lib/errors"
import type { DesktopBridge } from "./bridge"
import type { Environment, MicDevice, PickedLog, PreflightConfig, ProcessCandidate } from "./types"
import { selectState, useRecorderSelector } from "./recorder-store"
import type { RecorderApi } from "./use-recorder"

export const processKey = (c: Pick<ProcessCandidate, "pid" | "startTimeMs">) => `${c.pid}:${c.startTimeMs}`

/** Delay before a changed selection is sent to native (typing a callsign must not send every keystroke). */
export const PREFLIGHT_DEBOUNCE_MS = 350

export interface RecordSetup {
  env: Environment | null
  candidates: ProcessCandidate[] | null
  mics: MicDevice[] | null
  /** Selected TrackAudio process ("pid:startTimeMs"), "" = let native auto-select when exactly one exists. */
  selectedProcess: string
  setSelectedProcess: (key: string) => void
  /** Microphone, "" until the user chooses one: it is never picked for them. */
  micId: string
  setMicId: (id: string) => void
  callsign: string
  setCallsign: (c: string) => void
  pickedLog: PickedLog | null
  pickLog: () => Promise<void>
  clearLog: () => Promise<void>
  testing: boolean
  toggleMicTest: () => Promise<void>
  /** The selection changed and has not reached native yet; Start must wait. */
  syncing: boolean
  error: string | null
  /** Re-run discovery and preflight (Retry). */
  refresh: () => Promise<void>
  /** After a finished/failed capture: prepare the next one (native accepts start_preflight from those states). */
  prepareAgain: () => Promise<void>
}

/**
 * Selections for the Record panel and their synchronisation with native preflight. Preflight is idempotent and opens nothing
 * persistent; it is re-sent whenever a selection changes. Closing the panel (or leaving preflight) cancels it and stops any
 * mic test.
 */
export function useRecordSetup(bridge: DesktopBridge | null, recorder: RecorderApi, open: boolean): RecordSetup {
  const [env, setEnv] = useState<Environment | null>(null)
  const [candidates, setCandidates] = useState<ProcessCandidate[] | null>(null)
  const [mics, setMics] = useState<MicDevice[] | null>(null)
  const [selectedProcess, setSelectedProcess] = useState("")
  const [micId, setMicId] = useState("")
  const [callsign, setCallsign] = useState("")
  const [pickedLog, setPickedLog] = useState<PickedLog | null>(null)
  const [testing, setTesting] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // Only the state: a status event that leaves it unchanged (5 Hz) does not re-render the panel through this hook.
  const state = useRecorderSelector(recorder.store, selectState)
  const run = recorder.run
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // `recoverable` is native's idle while a crashed session exists (IPC_CONTRACT deviation 5): it accepts start_preflight and
  // behaves exactly like idle, so it must never block the setup form.
  const canPrepare =
    open && !!bridge && !!env?.captureSupported && (state === undefined || state === "idle" || state === "recoverable" || state === "preflight")

  const discover = useCallback(async () => {
    if (!bridge) return
    try {
      const [e, c, m] = await Promise.all([bridge.getEnvironment(), bridge.discoverTrackAudio().catch(() => []), bridge.listMicrophones().catch(() => [])])
      if (!alive.current) return
      setEnv(e)
      setCandidates(c)
      setMics(m)
      // A selection that vanished (TrackAudio restarted, mic unplugged) is cleared, never silently replaced.
      setSelectedProcess((k) => (k && !c.some((x) => processKey(x) === k) ? "" : k))
      setMicId((id) => (id && !m.some((x) => x.id === id) ? "" : id))
      setError(null)
    } catch (err) {
      if (alive.current) setError(errorMessage(err, "Could not read the desktop environment."))
    }
  }, [bridge])

  // Discover whenever the panel opens.
  useEffect(() => {
    if (open) void discover()
  }, [open, discover])

  const config = useMemo<PreflightConfig>(() => {
    const picked = candidates?.find((c) => processKey(c) === selectedProcess)
    return {
      process: picked ? { pid: picked.pid, startTimeMs: picked.startTimeMs } : null,
      micDeviceId: micId || null,
      controllerCallsign: callsign.trim().toUpperCase(),
      sdkUrl: null,
    }
  }, [candidates, selectedProcess, micId, callsign])

  // Send the preflight whenever the selections change (debounced), while the panel is open and nothing is being recorded.
  const sent = useRef<string>("")
  useEffect(() => {
    if (!canPrepare || !bridge) return
    const key = JSON.stringify(config)
    if (state === "preflight" && sent.current === key) {
      setSyncing(false)
      return
    }
    setSyncing(true)
    const t = setTimeout(
      () => {
        sent.current = key
        void run((b) => b.startPreflight(config)).finally(() => alive.current && setSyncing(false))
      },
      state === "preflight" ? PREFLIGHT_DEBOUNCE_MS : 0,
    )
    return () => clearTimeout(t)
  }, [canPrepare, bridge, config, state, run])

  // Closing the panel ends preflight and any mic test.
  useEffect(() => {
    if (open || !bridge) return
    sent.current = ""
    setSyncing(false)
    setTesting((was) => {
      if (was) void bridge.stopMicTest().catch(() => undefined)
      return false
    })
    if (recorder.store.getSnapshot().status?.state === "preflight") void run((b) => b.cancelPreflight())
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, bridge])

  // A recording started (or the recorder left preflight): the mic test is over.
  useEffect(() => {
    if (testing && (state === "recording" || state === "degraded" || state === "finalizing")) setTesting(false)
  }, [testing, state])

  const toggleMicTest = useCallback(async () => {
    if (!bridge || !micId) return
    try {
      if (testing) {
        await bridge.stopMicTest()
        setTesting(false)
      } else {
        await bridge.startMicTest(micId)
        setTesting(true)
      }
      setError(null)
    } catch (err) {
      setTesting(false)
      setError(errorMessage(err, "The microphone test failed."))
    }
  }, [bridge, micId, testing])

  // Changing the microphone ends a running test (it belongs to the previous device).
  useEffect(() => {
    if (!testing || !bridge) return
    return () => {
      void bridge.stopMicTest().catch(() => undefined)
    }
  }, [micId, testing, bridge])

  const pickLog = useCallback(async () => {
    if (!bridge) return
    try {
      const picked = await bridge.pickRadarLog()
      if (picked && alive.current) setPickedLog(picked)
      setError(null)
    } catch (err) {
      setError(errorMessage(err, "The log could not be selected."))
    }
  }, [bridge])

  const clearLog = useCallback(async () => {
    if (!bridge) return
    try {
      await bridge.clearPickedRadarLog()
      setPickedLog(null)
    } catch (err) {
      setError(errorMessage(err, "The log selection could not be cleared."))
    }
  }, [bridge])

  const refresh = useCallback(async () => {
    sent.current = ""
    await discover()
  }, [discover])

  const prepareAgain = useCallback(async () => {
    sent.current = JSON.stringify(config)
    await run((b) => b.startPreflight(config))
  }, [config, run])

  return {
    env,
    candidates,
    mics,
    selectedProcess,
    setSelectedProcess,
    micId,
    setMicId,
    callsign,
    setCallsign,
    pickedLog,
    pickLog,
    clearLog,
    testing,
    toggleMicTest,
    syncing,
    error,
    refresh,
    prepareAgain,
  }
}
