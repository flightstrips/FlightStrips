import { useCallback, useEffect, useMemo, useRef } from "react"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { saveResume, type MapCamera } from "@/lib/resume"

/** Longest a change waits before it is written. Leaving the page, hiding the tab or switching session writes at once. */
export const RESUME_SAVE_DELAY_MS = 2000

export interface ResumeTarget {
  /** The session to save under, or null when the open session cannot be opened again (then only the speed is saved). */
  sessionId: string | null
  /** null while the map is not showing this session; the camera saved earlier is then kept. */
  camera: MapCamera | null
}

export interface ResumeSaver {
  /** Something worth remembering changed outside the engine (the map moved). */
  touch: () => void
  /** Write pending changes now. */
  flush: () => void
}

/**
 * Remembers where the user is (see lib/resume.ts). The playhead moves every frame, so nothing is written per change: a
 * change only marks the state dirty, and it is written at most every RESUME_SAVE_DELAY_MS. That timer is the safety net
 * for a crash; a refresh, a closed tab and a hidden tab write synchronously, so what comes back is exact.
 */
export function useResumeSaver(engine: PlaybackEngine, target: () => ResumeTarget): ResumeSaver {
  const targetRef = useRef(target)
  targetRef.current = target
  const dirty = useRef(false)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)

  const flush = useCallback(() => {
    if (timer.current !== null) clearTimeout(timer.current)
    timer.current = null
    if (!dirty.current) return
    dirty.current = false
    const { sessionId, camera } = targetRef.current()
    const { speed, start, end } = engine.getSnapshot()
    saveResume({ speed, session: sessionId ? { id: sessionId, time: engine.time, range: { start, end }, camera } : null })
  }, [engine])

  const touch = useCallback(() => {
    dirty.current = true
    timer.current ??= setTimeout(flush, RESUME_SAVE_DELAY_MS)
  }, [flush])

  useEffect(() => {
    const offTick = engine.onTick(touch)
    const offState = engine.subscribe(touch)
    const onVisibility = () => {
      if (document.visibilityState === "hidden") flush()
    }
    // pagehide is the last event a refresh or a closed tab reliably delivers; phones often only report "hidden".
    window.addEventListener("pagehide", flush)
    document.addEventListener("visibilitychange", onVisibility)
    return () => {
      offTick()
      offState()
      window.removeEventListener("pagehide", flush)
      document.removeEventListener("visibilitychange", onVisibility)
      flush()
    }
  }, [engine, touch, flush])

  return useMemo(() => ({ touch, flush }), [touch, flush])
}
