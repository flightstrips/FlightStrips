import { useCallback, useEffect, useRef, useState } from "react"
import type { Session } from "@/core/types"
import { useRecordingAuth } from "./auth"
import { deleteRecording, fetchRecordingJson, fetchRecordingResponse, RecordingApiError } from "./api"
import { recordingErrorMessage } from "./errors"
import { decodeRecordingList } from "./decode"
import { parseRecording } from "./parse"
import { LiveRecordingFeed } from "./live"
import { mergeListing, readListing, type ListingMode } from "./library-merge"
import { reportPlaybackEvent } from "./telemetry"
import type { ServerRecordingSummary } from "./types"

/** While the list is shown it refreshes itself this often, so new and live sessions appear without a click. */
export const LIBRARY_REFRESH_MS = 30_000
/** Window focus refreshes the list at most this often (focus also returns from the strip board frame). */
export const FOCUS_REFRESH_MIN_MS = 5_000
/** A background refresh re-reads at most this many pages of the loaded list; rows below them are kept as they were. */
export const LIBRARY_REFRESH_PAGES = 10
/** A list request still running after this long is presumed stuck; the next background refresh replaces it. */
export const LIBRARY_STUCK_MS = 2 * LIBRARY_REFRESH_MS

const PAGE = 100

interface LibraryState {
  accountKey: string | null
  recordings: ServerRecordingSummary[] | null
  loading: boolean
  openingId: string | null
  deletingId: string | null
  /** The list could not be loaded. */
  error: string | null
  /** Opening or deleting a session failed; the list itself is fine. */
  actionError: string | null
  hasMore: boolean
  /**
   * Rows below a background refresh's page limit: shown but not confirmed. "Load older sessions" continues from the
   * last confirmed row above them, so it confirms or removes them; a click that cannot get past them within its page
   * limit adds the sessions older than the list instead and leaves the rest unconfirmed for the next click.
   */
  unverified: ReadonlySet<string>
}

/** Installs an opened recording while its open is still wanted; the library only reports what was installed. */
export interface OpenViewer<T> {
  isCurrent: () => boolean
  install: (result: T) => void
}

/** A recording still being written: what was saved so far, and the feed that follows it (none once it ended). */
export interface LiveOpen {
  session: Session
  ended: boolean
  feed: LiveRecordingFeed | null
}

const none: ReadonlySet<string> = new Set()
const empty: LibraryState = { accountKey: null, recordings: null, loading: false, openingId: null, deletingId: null, error: null, actionError: null, hasMore: false, unverified: none }

/** Results are bound to an account even during the render before its effect cleanup runs. */
export function useServerLibrary(active: boolean) {
  const auth = useRecordingAuth()
  const [state, setState] = useState<LibraryState>(empty)
  const account = useRef(auth.accountKey)
  account.current = auth.accountKey
  const listing = useRef<AbortController | null>(null)
  /** What the running list request is, so a stuck one can be started again the same way. */
  const listingRun = useRef<{ startedAt: number; mode: ListingMode } | null>(null)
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
  /** When the list was last requested, so focus changes (for example back from the strip board frame) do not flood it. */
  const lastListed = useRef(0)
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

  const page = useCallback(async (mode: ListingMode) => {
    if (!accountKey) return
    listing.current?.abort()
    const controller = new AbortController()
    listing.current = controller
    listingRun.current = { startedAt: Date.now(), mode }
    const started = ++clock.current
    lastListed.current = Date.now()
    const stale = () => controller.signal.aborted || account.current !== accountKey
    const background = mode === "refresh"
    // A background refresh is invisible: no busy controls (a focused button would lose focus), no alert if it fails.
    if (!background) setState((old) => ({ ...(old.accountKey === accountKey ? old : empty), accountKey, loading: true, error: null, actionError: null }))
    try {
      const token = await getToken()
      if (stale()) return
      const current = stateRef.current.accountKey === accountKey ? stateRef.current : empty
      const read = await readListing(mode, current.recordings ?? [], current.unverified, async (limit, after) => {
        const query = new URLSearchParams()
        if (limit !== PAGE) query.set("limit", String(limit))
        if (after) query.set("before", `${after.startedAt},${after.id}`)
        const search = query.toString()
        const rows = decodeRecordingList(await fetchRecordingJson(apiUrl, search ? `?${search}` : "", token, controller.signal))
        return stale() ? null : rows
      }, PAGE, LIBRARY_REFRESH_PAGES)
      if (!read) return
      // Deletions older than this request no longer need filtering.
      for (const [id, at] of deletedAt.current) if (at < started) deletedAt.current.delete(id)
      setState((old) => ({ ...old, ...mergeListing(old.recordings ?? [], old, read, (id) => deletedSince(id, started)), error: null, loading: false }))
    } catch (error) {
      if (background || stale()) return
      setState((old) => ({ ...old, loading: false, error: recordingErrorMessage(error, "Could not load server recordings. Try again.") }))
    } finally {
      if (listing.current === controller) {
        listing.current = null
        listingRun.current = null
      }
    }
  }, [accountKey, apiUrl, getToken])
  const refresh = useCallback(() => page("restart"), [page])
  const loadMore = useCallback(() => {
    const current = stateRef.current
    if (current.accountKey === accountKey && current.hasMore && !current.loading) void page("more")
  }, [accountKey, page])

  useEffect(() => {
    if (active && accountKey) void refresh()
  }, [active, accountKey, refresh])

  useEffect(() => {
    if (!active || !accountKey) return
    const background = () => {
      const current = stateRef.current
      // Never interrupt a page the controller asked for, or a slow background refresh: a list that takes longer than
      // the interval must still arrive. A failing list keeps trying quietly and clears its error once it loads again.
      if (document.visibilityState === "hidden") return
      const run = listingRun.current
      if (listing.current && !listing.current.signal.aborted && run) {
        // A request that never settles (a connection stalled after sleep, a token request that hangs) would otherwise
        // stop every later refresh. Start it again the same way: a page the controller asked for stays visible as busy.
        if (Date.now() - run.startedAt > LIBRARY_STUCK_MS) void page(run.mode)
        return
      }
      if (current.loading) return
      void page("refresh")
    }
    const focused = () => {
      if (Date.now() - lastListed.current >= FOCUS_REFRESH_MIN_MS) background()
    }
    const timer = setInterval(background, LIBRARY_REFRESH_MS)
    window.addEventListener("focus", focused)
    return () => {
      clearInterval(timer)
      window.removeEventListener("focus", focused)
    }
  }, [active, accountKey, page])

  /**
   * Opens one recording: `read` fetches it, `sessionOf` names the session it opened. A `viewer` installs the result
   * only while the open is still wanted, before the open is reported; a result nobody installs is `discard`ed.
   */
  const load = useCallback(async <T,>(
    id: string,
    read: (accountKey: string, token: string, signal: AbortSignal) => Promise<T | undefined>,
    sessionOf: (result: T) => Session,
    viewer?: OpenViewer<T>,
    discard?: (result: T) => void,
  ): Promise<T | undefined> => {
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
    setState((old) => ({ ...old, accountKey, openingId: id, actionError: null }))
    let token: string | undefined
    try {
      token = await getToken()
      if (!isCurrent()) return
      const result = await read(accountKey, token, controller.signal)
      if (result === undefined) return
      if (!isCurrent()) {
        discard?.(result)
        return
      }
      const recording = sessionOf(result).serverRecording
      if (recording && !recording.source && (listedSource === "plugin" || listedSource === "upload")) recording.source = listedSource
      const durationMs = Math.round(performance.now() - startedAt)
      viewer?.install(result)
      void reportPlaybackEvent(apiUrl, token, recording?.source ?? listedSource, { event: "opened", durationMs })
      return result
    } catch (error) {
      if (isCurrent()) {
        if (token) void reportPlaybackEvent(apiUrl, token, listedSource, { event: "open_failed" })
        setState((old) => ({ ...old, actionError: recordingErrorMessage(error, "Could not open the server recording. Try again.") }))
      }
    } finally {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, openingId: null }))
    }
  }, [accountKey, apiUrl, getToken])

  const readDownload = useCallback(async (id: string, key: string, token: string, signal: AbortSignal): Promise<Session | undefined> => {
    const response = await fetchRecordingResponse(apiUrl, `/${encodeURIComponent(id)}`, token, signal)
    const data = await response.blob()
    if (signal.aborted || account.current !== key) return
    return parseRecording(data, id, key, signal)
  }, [apiUrl])
  const open = useCallback((id: string, viewer?: OpenViewer<Session>) =>
    load(id, (key, token, signal) => readDownload(id, key, token, signal), (session) => session, viewer), [load, readDownload])

  /**
   * A recording still being written: everything saved so far, and a feed that follows it. A backend without live reads
   * answers 404; the recording then opens as a download, without a feed.
   */
  const openLive = useCallback((id: string, viewer?: OpenViewer<LiveOpen>) => load(id, async (key, token, signal): Promise<LiveOpen | undefined> => {
    const feed = new LiveRecordingFeed({ apiUrl, id, accountKey: key, getToken })
    try {
      const loaded = await feed.load(signal)
      if (signal.aborted || account.current !== key) {
        feed.stop()
        return
      }
      return { ...loaded, feed }
    } catch (error) {
      feed.stop()
      if (!(error instanceof RecordingApiError) || error.status !== 404) throw error
      const session = await readDownload(id, key, token, signal)
      return session && { session, ended: true, feed: null }
    }
  }, (opened) => opened.session, viewer, (opened) => opened.feed?.stop()), [load, apiUrl, getToken, readDownload])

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
    setState((old) => ({ ...old, accountKey, deletingId: id, actionError: null }))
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
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, deletingId: null, actionError: recordingErrorMessage(error, "Could not delete the session. Try again.") }))
      return false
    }
  }, [accountKey, apiUrl, getToken])

  /** A re-upload of a deleted recording reuses its id, so it may be listed again. */
  const uploaded = useCallback((id: string) => {
    deletedAt.current.delete(id)
    return refresh()
  }, [refresh])

  const { unverified: _unverified, ...shown } = state.accountKey === accountKey ? state : empty
  return { ...shown, refresh, loadMore, open, openLive, reportStart, cancel, remove, uploaded }
}

export type ServerLibraryApi = ReturnType<typeof useServerLibrary>
