import { useCallback, useEffect, useRef, useState } from "react"
import type { Session } from "@/core/types"
import { useRecordingAuth } from "./auth"
import { RecordingApiError, deleteRecording, fetchRecordingJson, fetchRecordingResponse } from "./api"
import { recordingErrorMessage } from "./errors"
import { decodeRecordingList, listOwner } from "./decode"
import { parseRecording } from "./parse"
import { reportPlaybackEvent } from "./telemetry"
import type { ServerRecordingSummary } from "./types"

interface LibraryState {
  /** The signed-in account and the controller whose sessions are listed. */
  scope: string | null
  recordings: ServerRecordingSummary[] | null
  loading: boolean
  openingId: string | null
  deletingId: string | null
  error: string | null
  hasMore: boolean
}

const empty: LibraryState = { scope: null, recordings: null, loading: false, openingId: null, deletingId: null, error: null, hasMore: false }

/**
 * Results are bound to an account, and to the controller whose sessions are
 * listed, even during the render before its effect cleanup runs. An owner
 * other than the signed-in controller is a read-only view for a reviewer.
 */
export function useServerLibrary(active: boolean) {
  const auth = useRecordingAuth()
  const [state, setState] = useState<LibraryState>(empty)
  const [viewed, setViewed] = useState<{ accountKey: string | null; owner: string | null }>({ accountKey: null, owner: null })
  // Another account never inherits the previous account's view, and signing
  // in again starts with the controller's own sessions.
  const owner = viewed.accountKey === auth.accountKey ? viewed.owner : null
  useEffect(() => {
    setViewed({ accountKey: auth.accountKey, owner: null })
  }, [auth.accountKey])
  const accountScope = auth.accountKey ? `${auth.accountKey}\u0000${owner ?? ""}` : null
  const account = useRef(accountScope)
  account.current = accountScope
  // Playback telemetry follows the signed-in account, whichever list is viewed.
  const signedIn = useRef(auth.accountKey)
  signedIn.current = auth.accountKey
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

  const scope = accountScope
  const ownerQuery = owner ? `owner=${encodeURIComponent(owner)}` : ""
  useEffect(() => {
    deletedAt.current = new Map()
    setState({ ...empty, scope })
    return () => {
      listing.current?.abort()
      download.current?.abort()
      deletion.current?.abort()
    }
  }, [scope])

  const page = useCallback(async (offset: number) => {
    if (!scope) return
    listing.current?.abort()
    const controller = new AbortController()
    listing.current = controller
    const started = ++clock.current
    setState((old) => ({ ...(old.scope === scope ? old : empty), scope, loading: true, error: null }))
    try {
      const token = await getToken()
      if (controller.signal.aborted || account.current !== scope) return
      const query = [offset ? `limit=100&offset=${offset}` : "", ownerQuery].filter(Boolean).join("&")
      const raw = await fetchRecordingJson(apiUrl, query ? `?${query}` : "", token, controller.signal)
      if (controller.signal.aborted || account.current !== scope) return
      // A server that ignored ?owner= answers with the reviewer's own list.
      // Without the owner confirmed, those sessions would be shown as CID X's.
      if (owner && listOwner(raw) !== owner) {
        setState((old) => ({ ...old, recordings: null, hasMore: false, loading: false,
          error: `The recording server did not confirm these are CID ${owner}'s sessions, so they are not shown. The server may need updating; try again later.` }))
        return
      }
      const listed = decodeRecordingList(raw)
      const recordings = listed.filter((recording) => !deletedSince(recording.id, started))
      // Deletions older than this request no longer need filtering.
      for (const [id, at] of deletedAt.current) if (at < started) deletedAt.current.delete(id)
      setState((old) => ({
        ...old, recordings: offset ? [...new Map([...(old.recordings ?? []), ...recordings].map((recording) => [recording.id, recording])).values()] : recordings,
        // A full server page means more may follow, even if a row was filtered.
        hasMore: listed.length === 100, loading: false,
      }))
    } catch (error) {
      if (controller.signal.aborted || account.current !== scope) return
      // Access ended: what was listed is no longer theirs to see.
      if (owner && error instanceof RecordingApiError && error.status === 403) {
        setState((old) => ({ ...old, recordings: null, hasMore: false, loading: false, error: `CID ${owner} no longer shares their sessions with you.` }))
      } else {
        setState((old) => ({ ...old, loading: false, error: recordingErrorMessage(error, "Could not load server recordings. Try again.") }))
      }
    }
  }, [scope, owner, ownerQuery, apiUrl, getToken])
  const refresh = useCallback(() => page(0), [page])
  const loadMore = useCallback(() => {
    const current = stateRef.current
    if (current.scope === scope && current.hasMore && !current.loading) void page(current.recordings?.length ?? 0)
  }, [scope, page])

  useEffect(() => {
    if (active && scope) void refresh()
  }, [active, scope, refresh])

  const open = useCallback(async (id: string, viewer?: { isCurrent: () => boolean; install: (session: Session) => void }) => {
    // An id cannot be opened while it is being deleted.
    if (!scope || !accountKey || stateRef.current.deletingId === id) return
    download.current?.abort()
    const controller = new AbortController()
    download.current = controller
    const started = ++clock.current
    const startedAt = performance.now()
    // The source comes from the list being viewed, including another controller's.
    const listedSource = stateRef.current.scope === scope ? stateRef.current.recordings?.find((recording) => recording.id === id)?.source : undefined
    const isCurrent = () => !controller.signal.aborted && account.current === scope
      && !deletedSince(id, started) && (viewer?.isCurrent() ?? true)
    setState((old) => ({ ...old, scope, openingId: id, error: null }))
    let token: string | undefined
    try {
      token = await getToken()
      if (!isCurrent()) return
      const response = await fetchRecordingResponse(apiUrl, `/${encodeURIComponent(id)}${ownerQuery ? `?${ownerQuery}` : ""}`, token, controller.signal)
      const data = await response.blob()
      if (!isCurrent()) return
      const parsed = await parseRecording(data, id, accountKey, controller.signal)
      if (!isCurrent()) return
      const listed = listedSource === "plugin" || listedSource === "upload" ? listedSource : undefined
      const recording = parsed.serverRecording && (parsed.serverRecording.source || !listed)
        ? parsed.serverRecording
        : parsed.serverRecording && { ...parsed.serverRecording, source: listed }
      // Another controller's session says whose it is wherever its name shows.
      const session: Session = owner && recording
        ? { ...parsed, name: `${parsed.name} · CID ${owner}`, serverRecording: { ...recording, ownerCid: owner } }
        : { ...parsed, ...(recording ? { serverRecording: recording } : {}) }
      const durationMs = Math.round(performance.now() - startedAt)
      viewer?.install(session)
      void reportPlaybackEvent(apiUrl, token, session.serverRecording?.source, { event: "opened", durationMs })
      return session
    } catch (error) {
      if (isCurrent()) {
        if (token) void reportPlaybackEvent(apiUrl, token, listedSource, { event: "open_failed" })
        const message = owner && error instanceof RecordingApiError && error.status === 404
          ? `This session is no longer shared with you, or CID ${owner} deleted it. Refresh the list.`
          : recordingErrorMessage(error, "Could not open the server recording. Try again.")
        setState((old) => ({ ...old, error: message }))
      }
    } finally {
      if (!controller.signal.aborted && account.current === scope) setState((old) => ({ ...old, openingId: null }))
    }
  }, [scope, accountKey, owner, ownerQuery, apiUrl, getToken])

  const reportStart = useCallback((recording: NonNullable<Session["serverRecording"]>) => {
    if (!accountKey || recording.accountKey !== accountKey) return
    void reportPlaybackEvent(apiUrl, async () => {
      const token = await getToken()
      return signedIn.current === accountKey ? token : null
    }, recording.source, { event: "started" })
  }, [accountKey, apiUrl, getToken])

  const cancel = useCallback(() => {
    download.current?.abort()
    setState((old) => ({ ...old, openingId: null }))
  }, [])

  /** Resolves true once the recording is gone from the account, including when it already was. */
  const remove = useCallback(async (id: string): Promise<boolean> => {
    // Only the owner deletes; a reviewer's view is read-only.
    if (!scope || owner || stateRef.current.deletingId) return false
    const controller = new AbortController()
    deletion.current = controller
    setState((old) => ({ ...old, scope, deletingId: id, error: null }))
    try {
      const token = await getToken()
      if (controller.signal.aborted || account.current !== scope) return false
      await deleteRecording(apiUrl, id, token, controller.signal)
      if (controller.signal.aborted || account.current !== scope) return false
      deletedAt.current.set(id, ++clock.current)
      if (stateRef.current.openingId === id) download.current?.abort()
      setState((old) => ({
        ...old, deletingId: null, openingId: old.openingId === id ? null : old.openingId,
        recordings: old.recordings?.filter((recording) => recording.id !== id) ?? null,
      }))
      return true
    } catch (error) {
      if (!controller.signal.aborted && account.current === scope) setState((old) => ({ ...old, deletingId: null, error: recordingErrorMessage(error, "Could not delete the session. Try again.") }))
      return false
    }
  }, [scope, owner, apiUrl, getToken])

  /** A re-upload of a deleted recording reuses its id, so it may be listed again. */
  const uploaded = useCallback((id: string) => {
    deletedAt.current.delete(id)
    return refresh()
  }, [refresh])

  /** Lists another controller's sessions read-only, or the signed-in controller's own with null. */
  const view = useCallback((next: string | null) => {
    // A delete in progress belongs to this view: finish it first.
    if (stateRef.current.deletingId) return false
    setViewed({ accountKey, owner: next })
    return true
  }, [accountKey])

  return { ...(state.scope === scope ? state : empty), owner, view, refresh, loadMore, open, reportStart, cancel, remove, uploaded }
}

export type ServerLibraryApi = ReturnType<typeof useServerLibrary>
