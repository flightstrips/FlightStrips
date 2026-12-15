import { useCallback, useEffect, useRef, useState } from "react"
import { useRecordingAuth } from "./auth"
import { deleteRecording, fetchRecordingJson, fetchRecordingResponse, RecordingApiError } from "./api"
import { recordingErrorMessage } from "./errors"
import { decodeRecordingList } from "./decode"
import { parseRecording } from "./parse"
import { LiveRecordingFeed } from "./live"
import type { Session } from "@/core/types"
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

/** The server's order: newest first, then by id. */
function serverOrder(a: ServerRecordingSummary, b: ServerRecordingSummary): number {
  return b.startedAt - a.startedAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
}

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
   * Rows shown but not confirmed by the last read: below a background refresh's page limit, or beside a page boundary a
   * deletion shifted. They stay visible, but "Load older sessions" does not count them, so it never skips a row.
   */
  unverified: ReadonlySet<string>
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
  const listingRun = useRef<{ startedAt: number; offset: number; background: boolean } | null>(null)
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

  const page = useCallback(async (offset: number, background = false) => {
    if (!accountKey) return
    listing.current?.abort()
    const controller = new AbortController()
    listing.current = controller
    listingRun.current = { startedAt: Date.now(), offset, background }
    const started = ++clock.current
    lastListed.current = Date.now()
    const stale = () => controller.signal.aborted || account.current !== accountKey
    // A background refresh is invisible: no busy controls (a focused button would lose focus), no alert if it fails.
    if (!background) setState((old) => ({ ...(old.accountKey === accountKey ? old : empty), accountKey, loading: true, error: null, actionError: null }))
    try {
      const token = await getToken()
      if (stale()) return
      // A background refresh re-reads every row the controller has loaded, not only the newest page: a row further
      // down gets its current status, a row deleted elsewhere leaves, a row imported below the end appears, and the
      // next "Load older sessions" offset counts only rows the server still lists. It reads one row past them too, so
      // "Load older sessions" is offered exactly when older sessions exist.
      const loaded = stateRef.current.accountKey === accountKey ? stateRef.current.recordings?.length ?? 0 : 0
      const target = Math.max(loaded, PAGE)
      const need = target + 1
      const pages = background ? LIBRARY_REFRESH_PAGES : 1
      const listed: ServerRecordingSummary[] = []
      const seen = new Set<string>()
      /** Pairs of rows that should be adjacent on the server but were read from two pages with rows missing between. */
      const gaps: Array<[ServerRecordingSummary, ServerRecordingSummary]> = []
      /** The server ran out of rows inside what was read: everything it lists from `offset` on was read. */
      let exhausted = false
      let at = offset
      for (let index = 0; index < pages; index++) {
        // Later pages overlap the previous one by a row, so each asks only for the rows still missing plus that row.
        const limit = index === 0 ? PAGE : Math.min(PAGE, need - seen.size + 1)
        const rows = decodeRecordingList(await fetchRecordingJson(apiUrl, at ? `?limit=${limit}&offset=${at}` : "", token, controller.signal))
        if (stale()) return
        // Each later page starts at the previous page's last row. If that row is not first, rows above it changed
        // between the reads: a deletion shifts rows up past the boundary, and the rows just after it were never read.
        const previous = listed[listed.length - 1]
        if (index > 0 && previous && rows[0] && rows[0].id !== previous.id && serverOrder(previous, rows[0]) < 0) gaps.push([previous, rows[0]])
        listed.push(...rows)
        for (const recording of rows) seen.add(recording.id)
        if (rows.length < limit) {
          exhausted = true
          break
        }
        if (seen.size >= need) break
        at += rows.length - 1
      }
      /** The page limit stopped a background refresh before it covered every loaded row. */
      const capped = background && !exhausted && seen.size < need
      // A session imported between two page reads shifts a row onto the next page; it is listed once.
      const fresh = new Map(listed.filter((recording) => !deletedSince(recording.id, started)).map((recording) => [recording.id, recording]))
      const read = fresh.size
      // Deletions older than this request no longer need filtering.
      for (const [id, at] of deletedAt.current) if (at < started) deletedAt.current.delete(id)
      setState((old) => {
        const before = old.recordings ?? []
        // Rows a shifted page boundary may have skipped stay as they were until the next refresh reads them, so a
        // deletion elsewhere during the refresh does not hide a neighbour. A row deleted in this tab is still dropped.
        const skipped = gaps.length ? before.filter((recording) => !fresh.has(recording.id) && !deletedSince(recording.id, started)
          && gaps.some(([above, below]) => serverOrder(above, recording) < 0 && serverOrder(recording, below) < 0)) : []
        let recordings = [...fresh.values(), ...skipped].sort(serverOrder)
        // Rows below the pages a background refresh re-read (only past its page limit) are kept as they were.
        const lowest = listed[listed.length - 1]
        const older = capped && lowest && before.length > read
          ? before.filter((recording) => !fresh.has(recording.id) && !skipped.includes(recording) && serverOrder(lowest, recording) < 0)
          : []
        // The row read past the loaded ones only answers whether older sessions exist; the list keeps its length.
        if (background && !exhausted && !capped) recordings = recordings.slice(0, target)
        const unread = [...skipped, ...older].map((recording) => recording.id)
        if (offset) {
          const merged = [...new Map([...before, ...recordings].map((recording) => [recording.id, recording])).values()]
          const unverified = new Set([...old.unverified].filter((id) => !fresh.has(id)))
          for (const id of unread) unverified.add(id)
          // A full server page means more may follow, even if a row was filtered.
          return { ...old, error: null, recordings: merged, unverified, hasMore: !exhausted, loading: false }
        }
        return {
          ...old, error: null, recordings: [...recordings, ...older], unverified: unread.length ? new Set(unread) : none,
          // Past the page limit nothing new is known about older sessions; otherwise the read row past the list tells.
          hasMore: capped ? old.hasMore : !exhausted, loading: false,
        }
      })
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
  const refresh = useCallback(() => page(0), [page])
  const loadMore = useCallback(() => {
    const current = stateRef.current
    // Only rows the server confirmed count: an unconfirmed row may be gone, and counting it would skip the next one.
    if (current.accountKey === accountKey && current.hasMore && !current.loading) {
      void page((current.recordings ?? []).filter((recording) => !current.unverified.has(recording.id)).length)
    }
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
        if (Date.now() - run.startedAt > LIBRARY_STUCK_MS) void page(run.offset, run.background)
        return
      }
      if (current.loading) return
      void page(0, true)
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

  const load = useCallback(async <T,>(id: string, read: (accountKey: string, signal: AbortSignal) => Promise<T | undefined>): Promise<T | undefined> => {
    // An id cannot be opened while it is being deleted.
    if (!accountKey || stateRef.current.deletingId === id) return
    download.current?.abort()
    const controller = new AbortController()
    download.current = controller
    const started = ++clock.current
    setState((old) => ({ ...old, accountKey, openingId: id, actionError: null }))
    try {
      const result = await read(accountKey, controller.signal)
      if (result !== undefined && !controller.signal.aborted && account.current === accountKey && !deletedSince(id, started)) return result
    } catch (error) {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, actionError: recordingErrorMessage(error, "Could not open the server recording. Try again.") }))
    } finally {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, openingId: null }))
    }
  }, [accountKey])

  const readDownload = useCallback(async (id: string, key: string, signal: AbortSignal): Promise<Session | undefined> => {
    const token = await getToken()
    if (signal.aborted || account.current !== key) return
    const response = await fetchRecordingResponse(apiUrl, `/${encodeURIComponent(id)}`, token, signal)
    const data = await response.blob()
    if (signal.aborted || account.current !== key) return
    return parseRecording(data, id, key, signal)
  }, [apiUrl, getToken])
  const open = useCallback((id: string) => load(id, (key, signal) => readDownload(id, key, signal)), [load, readDownload])

  /**
   * A recording still being written: everything saved so far, and a feed that follows it. A backend without live reads
   * answers 404; the recording then opens as a download, without a feed.
   */
  const openLive = useCallback((id: string) => load(id, async (key, signal): Promise<{ session: Session; ended: boolean; feed: LiveRecordingFeed | null } | undefined> => {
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
      const session = await readDownload(id, key, signal)
      return session && { session, ended: true, feed: null }
    }
  }), [load, apiUrl, getToken, readDownload])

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
  return { ...shown, refresh, loadMore, open, openLive, cancel, remove, uploaded }
}

export type ServerLibraryApi = ReturnType<typeof useServerLibrary>
