import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { deleteSession as deleteCachedSession } from "@/core/storage"
import { errorMessage, isAbortError } from "@/lib/errors"
import type { DesktopBridge } from "./bridge"
import { captureCacheId, prepareCapturePlayback, type CapturePlayback, type RadarDeps } from "./capture-playback"
import type { SessionEntry } from "./types"

export interface CaptureLibraryApi {
  /** null until the first listing resolves. */
  entries: SessionEntry[] | null
  error: string | null
  /** The session an operation is running for, and which one. */
  busy: { sessionId: string; action: "open" | "recover" | "export" | "attach" | "delete" } | null
  /** Radar download/parse progress (0..1) while opening or attaching, else null. */
  progress: number | null
  refresh: () => Promise<void>
  open: (sessionId: string) => Promise<CapturePlayback | null>
  recover: (sessionId: string) => Promise<void>
  exportPackage: (sessionId: string) => Promise<void>
  importPackage: () => Promise<CapturePlayback | null>
  /** Native file dialog + stable snapshot; on success the session is opened so the log can be aligned. */
  attachLog: (sessionId: string) => Promise<CapturePlayback | null>
  remove: (sessionId: string) => Promise<boolean>
  clearError: () => void
}

/** Best-effort removal of the cached parsed radar log. Failure is harmless: the cache is rebuilt from the recording. */
async function dropRadarCache(sessionId: string) {
  try {
    await deleteCachedSession(captureCacheId(sessionId))
  } catch {
    /* nothing cached, or storage unavailable */
  }
}

/**
 * Desktop capture sessions: the listing, kept fresh by `library://changed`, and every library action. Native owns the data;
 * this hook only coordinates it with the cached radar in IndexedDB (deleting or replacing a log also drops the cache).
 */
export function useCaptureLibrary(bridge: DesktopBridge | null, radarDeps?: RadarDeps): CaptureLibraryApi {
  const [entries, setEntries] = useState<SessionEntry[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState<CaptureLibraryApi["busy"]>(null)
  const [progress, setProgress] = useState<number | null>(null)
  const alive = useRef(true)
  const opening = useRef(0)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const refresh = useCallback(async () => {
    if (!bridge) return
    try {
      const list = await bridge.listSessions()
      if (!alive.current) return
      setEntries(list)
      setError(null)
    } catch (err) {
      if (!alive.current) return
      setEntries((prev) => prev ?? [])
      setError(errorMessage(err, "Could not read the desktop recordings."))
    }
  }, [bridge])

  useEffect(() => {
    if (!bridge) {
      setEntries(null)
      return
    }
    void refresh()
    return bridge.onLibraryChanged(() => void refresh())
  }, [bridge, refresh])

  const guard = useCallback(
    async <T,>(sessionId: string, action: NonNullable<CaptureLibraryApi["busy"]>["action"], fallback: string, body: () => Promise<T>): Promise<T | null> => {
      setBusy({ sessionId, action })
      try {
        const r = await body()
        if (alive.current) setError(null)
        return r
      } catch (err) {
        if (alive.current && !isAbortError(err)) setError(errorMessage(err, fallback))
        return null
      } finally {
        if (alive.current) {
          setBusy(null)
          setProgress(null)
        }
      }
    },
    [],
  )

  const open = useCallback(
    async (sessionId: string): Promise<CapturePlayback | null> => {
      if (!bridge) return null
      const mine = ++opening.current
      const playback = await guard(sessionId, "open", "The recording could not be opened.", () =>
        prepareCapturePlayback(bridge, sessionId, { deps: radarDeps, onProgress: (p) => alive.current && mine === opening.current && setProgress(p) }),
      )
      // A newer open request supersedes this one.
      return mine === opening.current ? playback : null
    },
    [bridge, guard, radarDeps],
  )

  const recover = useCallback(
    async (sessionId: string) => {
      if (!bridge) return
      const entry = await guard(sessionId, "recover", "The recording could not be recovered.", () => bridge.recoverSession(sessionId))
      if (entry) toast.success("Recording recovered. It is kept as a partial recording.")
      await refresh()
    },
    [bridge, guard, refresh],
  )

  const exportPackage = useCallback(
    async (sessionId: string) => {
      if (!bridge) return
      const r = await guard(sessionId, "export", "The recording could not be exported.", () => bridge.exportSession(sessionId))
      if (r) toast.success(`Exported ${r.fileName}`)
    },
    [bridge, guard],
  )

  const importPackage = useCallback(async (): Promise<CapturePlayback | null> => {
    if (!bridge) return null
    const entry = await guard("", "open", "The package could not be imported.", () => bridge.importPackage())
    if (!entry) return null // cancelled, or failed (the error is shown)
    await dropRadarCache(entry.sessionId) // an older cached log under this id must not be reused
    await refresh()
    toast.success("Package imported")
    return await open(entry.sessionId)
  }, [bridge, guard, refresh, open])

  const attachLog = useCallback(
    async (sessionId: string): Promise<CapturePlayback | null> => {
      if (!bridge) return null
      const entry = await guard(sessionId, "attach", "The log could not be attached.", () => bridge.attachRadarLog(sessionId))
      if (!entry) return null
      await dropRadarCache(sessionId) // the log changed: the parsed copy is stale
      await refresh()
      return await open(sessionId)
    },
    [bridge, guard, refresh, open],
  )

  const remove = useCallback(
    async (sessionId: string): Promise<boolean> => {
      if (!bridge) return false
      // Native first: if it refuses (for example the session is being recorded) nothing else is touched.
      const ok = await guard(sessionId, "delete", "The recording could not be deleted.", async () => {
        await bridge.deleteSession(sessionId)
        return true
      })
      if (!ok) return false
      await dropRadarCache(sessionId)
      await refresh()
      return true
    },
    [bridge, guard, refresh],
  )

  return { entries, error, busy, progress, refresh, open, recover, exportPackage, importPackage, attachLog, remove, clearError: useCallback(() => setError(null), []) }
}
