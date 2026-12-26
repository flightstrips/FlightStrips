import { useCallback, useEffect, useRef, useState } from "react"
import { useRecordingAuth } from "./auth"
import { RecordingApiError, decideAccess, fetchRecordingJson, requestAccess, withdrawAccess, type AccessDecision } from "./api"
import { describeAccessDuration, type AccessDuration } from "./access-duration"
import { decodeAccessOverview } from "./decode"
import { recordingErrorMessage } from "./errors"
import type { AccessEntry, AccessOverview } from "./types"

/** Requests and grants reload this often, so a new request shows on the main screen without a click. */
export const ACCESS_REFRESH_MS = 60_000
const FOCUS_REFRESH_MIN_MS = 5_000

/** Where a change was made, so its result shows next to it. */
export type AccessList = "requests" | "grants" | "outgoing"
export type AccessAction = AccessDecision | "request" | "withdraw"

interface AccessState {
  accountKey: string | null
  overview: AccessOverview | null
  loading: boolean
  /** The server has answered, even if it has no session sharing. */
  loaded: boolean
  /** The CID and action being changed, until the server's result is reloaded. */
  busyCid: string | null
  busyAction: AccessAction | null
  /** Loading and changing fail separately, so reloading after a refused change keeps its explanation. */
  loadError: string | null
  actionError: string | null
  actionList: AccessList | null
  /** A short confirmation of the last change, for screen readers and sighted users alike. */
  notice: string | null
}

const empty: AccessState = { accountKey: null, overview: null, loading: false, loaded: false, busyCid: null, busyAction: null, loadError: null, actionError: null, actionList: null, notice: null }

/** Reviewer requests and grants for the signed-in controller. Results are bound to the account that asked. */
export function useRecordingAccess(active: boolean) {
  const auth = useRecordingAuth()
  const { accountKey, apiUrl, getToken } = auth
  const [state, setState] = useState<AccessState>(empty)
  const account = useRef(accountKey)
  account.current = accountKey
  const overview = useRef(state.overview)
  overview.current = state.accountKey === accountKey ? state.overview : null
  const loading = useRef<AbortController | null>(null)
  const action = useRef<AbortController | null>(null)
  /** Counts loads that reached a result, and the load in flight, so a change waits for a result shown after it. */
  const settled = useRef(0)
  const inflight = useRef<Promise<void> | null>(null)
  /** The latest load, so a stuck one can be started again the same way. */
  const latest = useRef({ startedAt: 0, background: false })

  useEffect(() => {
    setState({ ...empty, accountKey })
    return () => {
      loading.current?.abort()
      action.current?.abort()
      action.current = null
    }
  }, [accountKey])

  /** In the background, nothing on screen turns busy and a failure keeps what is shown: the controller did not ask. */
  const load = useCallback((background = false): Promise<void> => {
    if (!accountKey) return Promise.resolve()
    loading.current?.abort()
    const controller = new AbortController()
    loading.current = controller
    latest.current = { startedAt: Date.now(), background }
    setState((old) => ({ ...(old.accountKey === accountKey ? old : empty), accountKey, ...(background ? {} : { loading: true }) }))
    const done = (update: (old: AccessState) => AccessState) => {
      settled.current++
      setState(update)
    }
    const run = (async () => {
      try {
        const token = await getToken({ background })
        if (controller.signal.aborted || account.current !== accountKey) return
        const overview = decodeAccessOverview(await fetchRecordingJson(apiUrl, "/access", token, controller.signal))
        if (controller.signal.aborted || account.current !== accountKey) return
        done((old) => ({ ...old, overview, loading: false, loaded: true, loadError: null }))
      } catch (error) {
        if (controller.signal.aborted || account.current !== accountKey) return
        if (background) {
          done((old) => ({ ...old, loading: false }))
          return
        }
        // A server without session sharing answers 404: there is nothing to show.
        if (error instanceof RecordingApiError && error.status === 404) done((old) => ({ ...old, overview: null, loading: false, loaded: true, loadError: null }))
        else done((old) => ({ ...old, loading: false, loadError: recordingErrorMessage(error, "Could not load session sharing. Try again.") }))
      }
    })()
    inflight.current = run
    void run.finally(() => { if (inflight.current === run) inflight.current = null })
    return run
  }, [accountKey, apiUrl, getToken])

  /** A refresh the controller asked for starts clean: old results no longer describe what they see. */
  const refresh = useCallback(() => {
    setState((old) => ({ ...old, actionError: null, actionList: null, notice: null }))
    return load()
  }, [load])

  useEffect(() => {
    if (active && accountKey) void load()
  }, [active, accountKey, load])

  // Keeps the waiting requests on the main screen current. A change in progress reloads by itself, and a load still
  // running is left alone unless it is stuck.
  useEffect(() => {
    if (!active || !accountKey) return
    const poll = () => {
      if (document.visibilityState === "hidden" || action.current) return
      if (!inflight.current) void load(true)
      else if (Date.now() - latest.current.startedAt >= 2 * ACCESS_REFRESH_MS) void load(latest.current.background)
    }
    const onReturn = () => { if (Date.now() - latest.current.startedAt >= FOCUS_REFRESH_MIN_MS) poll() }
    const timer = window.setInterval(poll, ACCESS_REFRESH_MS)
    window.addEventListener("focus", onReturn)
    document.addEventListener("visibilitychange", onReturn)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener("focus", onReturn)
      document.removeEventListener("visibilitychange", onReturn)
    }
  }, [active, accountKey, load])

  /** `change` may return its own confirmation when the server's answer changes what happened. */
  const run = useCallback(async (cid: string, kind: AccessAction, list: AccessList, change: (token: string, signal: AbortSignal) => Promise<string | void>, fallback: string, notice: string): Promise<boolean> => {
    if (!accountKey || action.current) return false
    const controller = new AbortController()
    action.current = controller
    setState((old) => ({ ...old, busyCid: cid, busyAction: kind, actionError: null, actionList: list, notice: null }))
    let changed = false
    let confirmation = notice
    try {
      const token = await getToken()
      if (!controller.signal.aborted && account.current === accountKey) {
        confirmation = (await change(token, controller.signal)) || notice
        changed = true
      }
    } catch (error) {
      // The error keeps the list it belongs to: a Refresh during the change may have cleared it.
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, actionError: recordingErrorMessage(error, fallback), actionList: list }))
    }
    if (controller.signal.aborted || account.current !== accountKey) {
      if (action.current === controller) action.current = null
      return false
    }
    // The server decides the result, including when the change was refused.
    // The row stays busy until that result is shown, so a second click cannot
    // repeat a change that already happened. A Refresh that replaces this
    // reload is waited for too, until a result loaded after the change is shown.
    const before = settled.current
    await load()
    while (settled.current === before && inflight.current && !controller.signal.aborted && account.current === accountKey) await inflight.current
    if (action.current === controller) action.current = null
    if (!controller.signal.aborted && account.current === accountKey) {
      setState((old) => ({ ...old, busyCid: null, busyAction: null, notice: changed ? confirmation : null }))
    }
    return changed
  }, [accountKey, getToken, load])

  const request = useCallback((owner: string) => {
    // The server says whether this call created the pending request. An older
    // server only answers pending, so what the reviewer saw before decides.
    const before = overview.current?.outgoing.find((entry) => entry.cid === owner)?.status
    return run(owner, "request", "outgoing", async (token, signal) => {
      const { status, created } = await requestAccess(apiUrl, owner, token, signal)
      if (status === "approved") return `CID ${owner} already shares their sessions with you.`
      // The owner decided while the request was sent; it was not reopened.
      if (status === "declined") return `CID ${owner} declined your request. Ask again to reopen it.`
      if (status === "revoked") return `CID ${owner} revoked your access. Ask again to reopen your request.`
      if (created ?? (before !== "pending")) return `Request sent to CID ${owner}.`
      return `Request to CID ${owner} is already pending.`
    }, "Could not send the request. Try again.", `Request sent to CID ${owner}.`)
  }, [apiUrl, run])
  const withdraw = useCallback((owner: string) => {
    // The server reports what it removed: the owner may have decided since the
    // reviewer last loaded. Without an answer, what the reviewer saw decides.
    const before = overview.current?.outgoing.find((entry) => entry.cid === owner)?.status
    const removedNotice = (status: AccessEntry["status"] | undefined) => status === "pending" ? `Withdrew request to CID ${owner}.`
      : status === "approved" ? `You no longer have access to CID ${owner}'s sessions.`
      : `Removed CID ${owner}.`
    return run(owner, "withdraw", "outgoing", async (token, signal) => removedNotice((await withdrawAccess(apiUrl, owner, token, signal)) ?? before),
      before === "pending" ? "Could not withdraw the request. Try again." : "Could not remove the entry. Try again.",
      removedNotice(before))
  }, [apiUrl, run])
  const decide = useCallback((reviewer: string, status: AccessDecision, duration: AccessDuration | null = null) => {
    // The request the controller is looking at, so a newer one is never decided unseen.
    const requestedAt = overview.current?.incoming.find((entry) => entry.cid === reviewer)?.requestedAt ?? null
    return run(reviewer, status, status === "revoked" ? "grants" : "requests",
    (token, signal) => decideAccess(apiUrl, reviewer, status, requestedAt, duration, token, signal), "Could not save your decision. Try again.",
    status === "approved" ? `CID ${reviewer} can now see your sessions${duration ? ` for ${describeAccessDuration(duration)}` : ""}.` : status === "declined" ? `Declined CID ${reviewer}.` : `CID ${reviewer} can no longer see your sessions.`)
  }, [apiUrl, run])

  const current = state.accountKey === accountKey ? state : { ...empty, accountKey }
  return { ...current, refresh, request, withdraw, decide }
}

export type RecordingAccessApi = ReturnType<typeof useRecordingAccess>
