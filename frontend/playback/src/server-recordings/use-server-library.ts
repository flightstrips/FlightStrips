import { useCallback, useEffect, useRef, useState } from "react"
import type { Session } from "@/core/types"
import { useRecordingAuth } from "./auth"
import { deleteRecording, fetchRecordingJson, fetchRecordingResponse } from "./api"
import { recordingErrorMessage } from "./errors"
import { decodeRecordingList } from "./decode"
import { parseRecording } from "./parse"
import { reportPlaybackEvent } from "./telemetry"
import type { ServerRecordingSummary } from "./types"

interface LibraryState {
  accountKey: string | null
  recordings: ServerRecordingSummary[] | null
  loading: boolean
  openingId: string | null
  deletingId: string | null
  error: string | null
  hasMore: boolean
}

const empty: LibraryState = { accountKey: null, recordings: null, loading: false, openingId: null, deletingId: null, error: null, hasMore: false }

/** Results are bound to an account even during the render before its effect cleanup runs. */
export function useServerLibrary(active: boolean) {
  const auth = useRecordingAuth()
  const [state, setState] = useState<LibraryState>(empty)
  const account = useRef(auth.accountKey)
  account.current = auth.accountKey
  const listing = useRef<AbortController | null>(null)
  const download = useRef<AbortController | null>(null)
  const deletion = useRef<AbortController | null>(null)
  const { accountKey, apiUrl, getToken } = auth
  const stateRef = useRef(state)
  stateRef.current = state
  // Requests and completed deletions share one counter. A list or download
  // that started before a deletion completed must not bring that id back; a
  // list started afterwards is the server's word, so a re-upload from another
  // tab, a cancelled upload or another device shows up again.
  const clock = useRef(0)
  const deletedAt = useRef(new Map<string, number>())
  const deletedSince = (id: string, started: number) => (deletedAt.current.get(id) ?? -1) > started

  useEffect(() => {
    deletedAt.current = new Map()
    setState({ ...empty, accountKey })
    return () => {
      listing.current?.abort()
      download.current?.abort()
      deletion.current?.abort()
    }
  }, [accountKey])

  const page = useCallback(async (offset: number) => {
    if (!accountKey) return
    listing.current?.abort()
    const controller = new AbortController()
    listing.current = controller
    const started = ++clock.current
    setState((old) => ({ ...(old.accountKey === accountKey ? old : empty), accountKey, loading: true, error: null }))
    try {
      const token = await getToken()
      if (controller.signal.aborted || account.current !== accountKey) return
      const listed = decodeRecordingList(await fetchRecordingJson(apiUrl, offset ? `?limit=100&offset=${offset}` : "", token, controller.signal))
      if (controller.signal.aborted || account.current !== accountKey) return
      const recordings = listed.filter((recording) => !deletedSince(recording.id, started))
      // Deletions older than this request no longer need filtering.
      for (const [id, at] of deletedAt.current) if (at < started) deletedAt.current.delete(id)
      setState((old) => ({
        ...old, recordings: offset ? [...new Map([...(old.recordings ?? []), ...recordings].map((recording) => [recording.id, recording])).values()] : recordings,
        // A full server page means more may follow, even if a row was filtered.
        hasMore: listed.length === 100, loading: false,
      }))
    } catch (error) {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, loading: false, error: recordingErrorMessage(error, "Could not load server recordings. Try again.") }))
    }
  }, [accountKey, apiUrl, getToken])
  const refresh = useCallback(() => page(0), [page])
  const loadMore = useCallback(() => {
    const current = stateRef.current
    if (current.accountKey === accountKey && current.hasMore && !current.loading) void page(current.recordings?.length ?? 0)
  }, [accountKey, page])

  useEffect(() => {
    if (active && accountKey) void refresh()
  }, [active, accountKey, refresh])

  const open = useCallback(async (id: string, viewer?: { isCurrent: () => boolean; install: (session: Session) => void }) => {
    // An id cannot be opened while it is being deleted.
    if (!accountKey || stateRef.current.deletingId === id) return
    download.current?.abort()
    const controller = new AbortController()
    download.current = controller
    const started = ++clock.current
    const startedAt = performance.now()
    const listedSource = stateRef.current.recordings?.find((recording) => recording.id === id)?.source
    const isCurrent = () => !controller.signal.aborted && account.current === accountKey
      && !deletedSince(id, started) && (viewer?.isCurrent() ?? true)
    setState((old) => ({ ...old, accountKey, openingId: id, error: null }))
    let token: string | undefined
    try {
      token = await getToken()
      if (!isCurrent()) return
      const response = await fetchRecordingResponse(apiUrl, `/${encodeURIComponent(id)}`, token, controller.signal)
      const data = await response.blob()
      if (!isCurrent()) return
      const session = await parseRecording(data, id, accountKey, controller.signal)
      if (isCurrent()) {
        const recording = session.serverRecording
        if (recording && !recording.source && (listedSource === "plugin" || listedSource === "upload")) {
          recording.source = listedSource
        }
        const durationMs = Math.round(performance.now() - startedAt)
        viewer?.install(session)
        void reportPlaybackEvent(apiUrl, token, recording?.source, { event: "opened", durationMs })
        return session
      }
    } catch (error) {
      if (isCurrent()) {
        if (token) void reportPlaybackEvent(apiUrl, token, listedSource, { event: "open_failed" })
        setState((old) => ({ ...old, error: recordingErrorMessage(error, "Could not open the server recording. Try again.") }))
      }
    } finally {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, openingId: null }))
    }
  }, [accountKey, apiUrl, getToken])

  const reportStart = useCallback((recording: NonNullable<Session["serverRecording"]>) => {
    if (!accountKey || recording.accountKey !== accountKey) return
    void reportPlaybackEvent(apiUrl, async () => {
      const token = await getToken()
      return account.current === accountKey ? token : null
    }, recording.source, { event: "started" })
  }, [accountKey, apiUrl, getToken])

  const cancel = useCallback(() => {
    download.current?.abort()
    setState((old) => ({ ...old, openingId: null }))
  }, [])

  /** Resolves true once the recording is gone from the account, including when it already was. */
  const remove = useCallback(async (id: string): Promise<boolean> => {
    if (!accountKey || stateRef.current.deletingId) return false
    const controller = new AbortController()
    deletion.current = controller
    setState((old) => ({ ...old, accountKey, deletingId: id, error: null }))
    try {
      const token = await getToken()
      if (controller.signal.aborted || account.current !== accountKey) return false
      await deleteRecording(apiUrl, id, token, controller.signal)
      if (controller.signal.aborted || account.current !== accountKey) return false
      deletedAt.current.set(id, ++clock.current)
      if (stateRef.current.openingId === id) download.current?.abort()
      setState((old) => ({
        ...old, deletingId: null, openingId: old.openingId === id ? null : old.openingId,
        recordings: old.recordings?.filter((recording) => recording.id !== id) ?? null,
      }))
      return true
    } catch (error) {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, deletingId: null, error: recordingErrorMessage(error, "Could not delete the session. Try again.") }))
      return false
    }
  }, [accountKey, apiUrl, getToken])

  /** A re-upload of a deleted recording reuses its id, so it may be listed again. */
  const uploaded = useCallback((id: string) => {
    deletedAt.current.delete(id)
    return refresh()
  }, [refresh])

  return { ...(state.accountKey === accountKey ? state : empty), refresh, loadMore, open, reportStart, cancel, remove, uploaded }
}

export type ServerLibraryApi = ReturnType<typeof useServerLibrary>
