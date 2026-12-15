import { useCallback, useEffect, useRef, useState } from "react"
import { loadSessionPrefs, saveSessionPrefs, type SessionPrefs } from "@/lib/sector-api"

export interface SessionPrefsApi {
  prefs: SessionPrefs
  /** false until the stored prefs for this session have been read (changes made before that are merged in, not lost). */
  loaded: boolean
  patch: (p: Partial<SessionPrefs>) => void
}

const EMPTY_PREFS: SessionPrefs = {}

interface Internal {
  id: string | null
  persist: boolean
  prefs: SessionPrefs
  loaded: boolean
  dirty: boolean
}

/**
 * Per-session persisted preferences (attached sector, filter, sort, runway overrides). Storage failures
 * never break the UI: the in-memory value keeps working for the rest of the page life.
 */
export function useSessionPrefs(sessionId: string | null, persist = true): SessionPrefsApi {
  const [state, setState] = useState<Internal>({ id: sessionId, persist, prefs: {}, loaded: !sessionId || !persist, dirty: false })
  const ref = useRef(state)

  useEffect(() => {
    const init: Internal = { id: sessionId, persist, prefs: {}, loaded: !sessionId || !persist, dirty: false }
    ref.current = init
    setState(init)
    if (!sessionId || !persist) return
    let cancelled = false
    const finish = (stored: SessionPrefs | undefined) => {
      if (cancelled) return
      const cur = ref.current
      const merged = { ...(stored ?? {}), ...cur.prefs }
      ref.current = { id: sessionId, persist, prefs: merged, loaded: true, dirty: cur.dirty }
      setState(ref.current)
      if (cur.dirty) void Promise.resolve(saveSessionPrefs(sessionId, merged)).catch(() => {})
    }
    const loadP = Promise.resolve(loadSessionPrefs(sessionId))
    loadP.then(finish, () => finish(undefined))
    return () => {
      cancelled = true
      // Switched away before the stored prefs arrived: edits made meanwhile must not be lost.
      const cur = ref.current
      if (cur.id === sessionId && !cur.loaded && cur.dirty) {
        const patchNow = cur.prefs
        const write = (stored: SessionPrefs | undefined) =>
          void Promise.resolve(saveSessionPrefs(sessionId, { ...(stored ?? {}), ...patchNow })).catch(() => {})
        loadP.then(write, () => write(undefined))
      }
    }
  }, [sessionId, persist])

  const patch = useCallback((p: Partial<SessionPrefs>) => {
    const cur = ref.current
    const next: Internal = { ...cur, prefs: { ...cur.prefs, ...p }, dirty: true }
    ref.current = next
    setState(next)
    if (cur.persist && cur.loaded && cur.id) void Promise.resolve(saveSessionPrefs(cur.id, next.prefs)).catch(() => {})
  }, [])

  // For the render right after the session changed, `state` still belongs to the previous session.
  // Report "not loaded, nothing" until the effect has re-initialised it for this id.
  if (state.id !== sessionId || state.persist !== persist) return { prefs: EMPTY_PREFS, loaded: false, patch }
  return { prefs: state.prefs, loaded: state.loaded, patch }
}
