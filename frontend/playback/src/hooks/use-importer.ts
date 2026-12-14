import { useCallback, useEffect, useRef, useState } from "react"
import { captureUsage } from "@/lib/analytics"
import { importRecording } from "@/core/importer"
import type { Session } from "@/lib/core-types"
import { errorMessage, isAbortError } from "@/lib/errors"
import { throttle } from "@/lib/throttle"

export type ImportState =
  | { status: "idle" }
  | { status: "importing"; fileName: string; size: number; progress: number; cancelling: boolean }
  | { status: "error"; fileName: string; message: string }
  | { status: "cancelled"; fileName: string }

export const IMPORT_IDLE: ImportState = { status: "idle" }

/** Accepts progress as a 0..1 fraction or a 0..100 percentage. */
export function normaliseProgress(p: number): number {
  if (!Number.isFinite(p)) return 0
  const f = p > 1 ? p / 100 : p
  return Math.min(1, Math.max(0, f))
}

export interface ImporterApi {
  state: ImportState
  /** Returns false (and does nothing) when an import is already running. */
  start: (file: File) => boolean
  cancel: () => void
  dismiss: () => void
}

export function useImporter(onImported: (session: Session, file: File) => void): ImporterApi {
  const [state, setState] = useState<ImportState>(IMPORT_IDLE)
  const controller = useRef<AbortController | null>(null)
  const cb = useRef(onImported)
  cb.current = onImported
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      controller.current?.abort()
    }
  }, [])

  const start = useCallback((file: File): boolean => {
    if (controller.current) return false // one import at a time
    const ac = new AbortController()
    controller.current = ac
    setState({ status: "importing", fileName: file.name, size: file.size, progress: 0, cancelling: false })

    const report = throttle((p: number) => {
      if (!mounted.current || ac.signal.aborted || controller.current !== ac) return
      setState((s) => (s.status === "importing" ? { ...s, progress: normaliseProgress(p) } : s))
    }, 100)

    importRecording(file, (p) => report(p), ac.signal)
      .then((session) => {
        report.cancel()
        // cancel() releases this import immediately; a late result must neither open nor touch newer state.
        if (ac.signal.aborted || controller.current !== ac) return
        if (mounted.current) setState(IMPORT_IDLE)
        cb.current(session, file)
        captureUsage("recording_import_completed")
      })
      .catch((err) => {
        report.cancel()
        if (!mounted.current || controller.current !== ac) return
        if (ac.signal.aborted || isAbortError(err)) setState({ status: "cancelled", fileName: file.name })
        else {
          setState({ status: "error", fileName: file.name, message: errorMessage(err, "The file could not be read.") })
          captureUsage("recording_import_failed")
        }
      })
      .finally(() => {
        if (controller.current === ac) controller.current = null
      })
    captureUsage("recording_import_started")
    return true
  }, [])

  const cancel = useCallback(() => {
    const ac = controller.current
    if (!ac) return
    // Release the slot right away so a new file can be picked immediately; the aborted run is ignored.
    ac.abort()
    controller.current = null
    setState((s) => (s.status === "importing" ? { status: "cancelled", fileName: s.fileName } : s))
    captureUsage("recording_import_cancelled")
  }, [])

  const dismiss = useCallback(() => setState(IMPORT_IDLE), [])

  return { state, start, cancel, dismiss }
}
