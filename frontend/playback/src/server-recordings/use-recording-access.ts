import { useCallback, useEffect, useRef, useState } from "react"
import { useRecordingAuth } from "./auth"
import { RecordingApiError, decideAccess, fetchRecordingJson, requestAccess, withdrawAccess, type AccessDecision } from "./api"
import { decodeAccessOverview } from "./decode"
import { recordingErrorMessage } from "./errors"
import type { AccessOverview } from "./types"

/** Where a change was made, so its result shows next to it. */
export type AccessList = "requests" | "grants" | "outgoing"
export type AccessAction = AccessDecision | "request" | "withdraw"

interface AccessState {
  accountKey: string | null
  overview: AccessOverview | null
  loading: boolean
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

const empty: AccessState = { accountKey: null, overview: null, loading: false, busyCid: null, busyAction: null, loadError: null, actionError: null, actionList: null, notice: null }

/** Reviewer requests and grants for the signed-in controller. Results are bound to the account that asked. */
export function useRecordingAccess(active: boolean) {
  const auth = useRecordingAuth()
  const { accountKey, apiUrl, getToken } = auth
  const [state, setState] = useState<AccessState>(empty)
  const account = useRef(accountKey)
  account.current = accountKey
  const loading = useRef<AbortController | null>(null)
  const action = useRef<AbortController | null>(null)

  useEffect(() => {
    setState({ ...empty, accountKey })
    return () => {
      loading.current?.abort()
      action.current?.abort()
      action.current = null
    }
  }, [accountKey])

  const load = useCallback(async () => {
    if (!accountKey) return
    loading.current?.abort()
    const controller = new AbortController()
    loading.current = controller
    setState((old) => ({ ...(old.accountKey === accountKey ? old : empty), accountKey, loading: true }))
    try {
      const token = await getToken()
      if (controller.signal.aborted || account.current !== accountKey) return
      const overview = decodeAccessOverview(await fetchRecordingJson(apiUrl, "/access", token, controller.signal))
      if (controller.signal.aborted || account.current !== accountKey) return
      setState((old) => ({ ...old, overview, loading: false, loadError: null }))
    } catch (error) {
      if (controller.signal.aborted || account.current !== accountKey) return
      // A server without reviewer access answers 404: there is nothing to show.
      if (error instanceof RecordingApiError && error.status === 404) setState((old) => ({ ...old, overview: null, loading: false, loadError: null }))
      else setState((old) => ({ ...old, loading: false, loadError: recordingErrorMessage(error, "Could not load session sharing. Try again.") }))
    }
  }, [accountKey, apiUrl, getToken])

  /** A refresh the controller asked for starts clean: old results no longer describe what they see. */
  const refresh = useCallback(() => {
    setState((old) => ({ ...old, actionError: null, actionList: null, notice: null }))
    return load()
  }, [load])

  useEffect(() => {
    if (active && accountKey) void load()
  }, [active, accountKey, load])

  const run = useCallback(async (cid: string, kind: AccessAction, list: AccessList, change: (token: string, signal: AbortSignal) => Promise<void>, fallback: string, notice: string): Promise<boolean> => {
    if (!accountKey || action.current) return false
    const controller = new AbortController()
    action.current = controller
    setState((old) => ({ ...old, busyCid: cid, busyAction: kind, actionError: null, actionList: list, notice: null }))
    let changed = false
    try {
      const token = await getToken()
      if (!controller.signal.aborted && account.current === accountKey) {
        await change(token, controller.signal)
        changed = true
      }
    } catch (error) {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, actionError: recordingErrorMessage(error, fallback) }))
    }
    if (controller.signal.aborted || account.current !== accountKey) {
      if (action.current === controller) action.current = null
      return false
    }
    // The server decides the result, including when the change was refused.
    // The row stays busy until that result is shown, so a second click cannot
    // repeat a change that already happened.
    await load()
    if (action.current === controller) action.current = null
    if (!controller.signal.aborted && account.current === accountKey) {
      setState((old) => ({ ...old, busyCid: null, busyAction: null, notice: changed ? notice : null }))
    }
    return changed
  }, [accountKey, getToken, load])

  const request = useCallback((owner: string) => run(owner, "request", "outgoing", (token, signal) => requestAccess(apiUrl, owner, token, signal),
    "Could not send the request. Try again.", `Request sent to CID ${owner}.`), [apiUrl, run])
  const withdraw = useCallback((owner: string) => run(owner, "withdraw", "outgoing", (token, signal) => withdrawAccess(apiUrl, owner, token, signal),
    "Could not remove the request. Try again.", `Removed CID ${owner}.`), [apiUrl, run])
  const decide = useCallback((reviewer: string, status: AccessDecision) => run(reviewer, status, status === "revoked" ? "grants" : "requests",
    (token, signal) => decideAccess(apiUrl, reviewer, status, token, signal), "Could not save your decision. Try again.",
    status === "approved" ? `CID ${reviewer} can now see your sessions.` : status === "declined" ? `Declined CID ${reviewer}.` : `CID ${reviewer} can no longer see your sessions.`), [apiUrl, run])

  const current = state.accountKey === accountKey ? state : { ...empty, accountKey }
  return { ...current, refresh, request, withdraw, decide }
}

export type RecordingAccessApi = ReturnType<typeof useRecordingAccess>
