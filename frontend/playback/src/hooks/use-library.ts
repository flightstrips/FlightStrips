import { useCallback, useEffect, useRef, useState } from "react"
import { deleteSession, listSessions, loadSession, saveSession } from "@/core/storage"
import type { Session, SessionSummary } from "@/lib/core-types"
import { isCaptureCacheId } from "@/desktop/cache-id"
import { errorMessage, isQuotaError } from "@/lib/errors"

export type SaveState =
  | { status: "none" }
  | { status: "saving" }
  | { status: "saved" }
  | { status: "failed"; quota: boolean; message: string }

export interface LibraryApi {
  /** null until the first listing resolves. */
  sessions: SessionSummary[] | null
  listError: string | null
  /** id currently being opened from the library, if any */
  openingId: string | null
  openError: string | null
  refresh: () => Promise<void>
  open: (id: string) => Promise<Session | undefined>
  remove: (id: string) => Promise<boolean>
  save: (session: Session) => Promise<SaveState>
  clearOpenError: () => void
}

/** IndexedDB-backed saved session library. All operations surface failures as state rather than throwing. */
export function useLibrary(onChanged?: () => void): LibraryApi {
  const [sessions, setSessions] = useState<SessionSummary[] | null>(null)
  const [listError, setListError] = useState<string | null>(null)
  const [openingId, setOpeningId] = useState<string | null>(null)
  const [openError, setOpenError] = useState<string | null>(null)
  const mounted = useRef(true)
  const changed = useRef(onChanged)
  changed.current = onChanged

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const refresh = useCallback(async () => {
    try {
      const list = await listSessions()
      if (!mounted.current) return
      // Parsed radar logs cached for desktop recordings live in the same store but are not browser imports.
      setSessions([...list].filter((s) => !isCaptureCacheId(s.id)).sort((a, b) => b.importedAt - a.importedAt))
      setListError(null)
    } catch (err) {
      if (!mounted.current) return
      setSessions((prev) => prev ?? [])
      setListError(errorMessage(err, "Could not read the saved session library."))
    }
  }, [])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const open = useCallback(async (id: string) => {
    setOpeningId(id)
    setOpenError(null)
    try {
      const session = await loadSession(id)
      if (!session) {
        setOpenError("That saved session no longer exists. It may have been deleted in another tab.")
        void refresh()
      }
      return session
    } catch (err) {
      setOpenError(errorMessage(err, "Could not open the saved session."))
      return undefined
    } finally {
      if (mounted.current) setOpeningId(null)
    }
  }, [refresh])

  const remove = useCallback(async (id: string) => {
    try {
      await deleteSession(id)
      await refresh()
      changed.current?.()
      return true
    } catch (err) {
      setListError(errorMessage(err, "Could not delete the saved session."))
      return false
    }
  }, [refresh])

  const save = useCallback(async (session: Session): Promise<SaveState> => {
    try {
      await saveSession(session)
      await refresh()
      changed.current?.()
      return { status: "saved" }
    } catch (err) {
      const quota = isQuotaError(err)
      return {
        status: "failed",
        quota,
        message: quota
          ? "The browser's storage quota for this site is full."
          : errorMessage(err, "The session could not be written to browser storage."),
      }
    }
  }, [refresh])

  const clearOpenError = useCallback(() => setOpenError(null), [])

  return { sessions, listError, openingId, openError, refresh, open, remove, save, clearOpenError }
}
