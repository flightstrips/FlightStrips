import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { errorMessage } from "@/lib/errors"
import type { DesktopBridge } from "./bridge"
import { RecorderStore, isRecordingState } from "./recorder-store"
import type { RecorderStatus } from "./types"

export { isRecordingState }

export interface RecorderApi {
  /**
   * Native status and last error. Read it with `useRecorderSelector` / `useRecorderStatus` in the component that shows it;
   * the hook that owns the store (usually `App`) never re-renders for a status event.
   */
  store: RecorderStore
  clearError: () => void
  /** Run a recorder command and show its failure; the status comes back through the event (and the return value). */
  run: (command: (b: DesktopBridge) => Promise<RecorderStatus>) => Promise<RecorderStatus | null>
}

/** Owns the recorder store and its subscription to native. Returns a stable object: it does not change with the status. */
export function useRecorder(bridge: DesktopBridge | null): RecorderApi {
  const [store] = useState(() => new RecorderStore())
  const alive = useRef(true)

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  useEffect(() => {
    if (!bridge) {
      store.reset()
      return
    }
    let cancelled = false
    // Subscribe first so an event that lands while the snapshot is in flight is not lost (the newest value wins).
    const off = bridge.onRecorderStatus((s) => !cancelled && store.setStatus(s))
    bridge.getRecorderStatus().then(
      (s) => !cancelled && store.setStatusIfEmpty(s),
      (err) => !cancelled && store.setError(errorMessage(err, "Could not read the recorder status.")),
    )
    return () => {
      cancelled = true
      off()
    }
  }, [bridge, store])

  const run = useCallback(
    async (command: (b: DesktopBridge) => Promise<RecorderStatus>) => {
      if (!bridge) return null
      try {
        const s = await command(bridge)
        if (alive.current) {
          store.setStatus(s)
          store.setError(null)
        }
        return s
      } catch (err) {
        if (alive.current) store.setError(errorMessage(err, "The recorder reported an error."))
        return null
      }
    },
    [bridge, store],
  )

  const clearError = useCallback(() => store.setError(null), [store])
  return useMemo(() => ({ store, clearError, run }), [store, clearError, run])
}
