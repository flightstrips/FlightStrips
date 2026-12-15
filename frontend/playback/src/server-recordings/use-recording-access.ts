import { useCallback, useEffect, useRef, useState } from "react"
import { useRecordingAuth } from "./auth"
import { RecordingApiError, decideAccess, fetchRecordingJson, requestAccess, withdrawAccess, type AccessDecision } from "./api"
import { decodeAccessOverview } from "./decode"
import { recordingErrorMessage } from "./errors"
import type { AccessOverview } from "./types"

interface AccessState {
  accountKey: string | null
  overview: AccessOverview | null
  loading: boolean
  /** The CID whose request is being changed. */
  busyCid: string | null
  /** Loading and changing fail separately, so reloading after a refused change keeps its explanation. */
  loadError: string | null
  actionError: string | null
}

const empty: AccessState = { accountKey: null, overview: null, loading: false, busyCid: null, loadError: null, actionError: null }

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
    }
  }, [accountKey])

  const refresh = useCallback(async () => {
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
      if (error instanceof RecordingApiError && error.status === 404) setState((old) => ({ ...old, overview: null, loading: false }))
      else setState((old) => ({ ...old, loading: false, loadError: recordingErrorMessage(error, "Could not load session sharing. Try again.") }))
    }
  }, [accountKey, apiUrl, getToken])

  useEffect(() => {
    if (active && accountKey) void refresh()
  }, [active, accountKey, refresh])

  const run = useCallback(async (cid: string, change: (token: string, signal: AbortSignal) => Promise<void>, fallback: string): Promise<boolean> => {
    if (!accountKey || action.current) return false
    const controller = new AbortController()
    action.current = controller
    setState((old) => ({ ...old, busyCid: cid, actionError: null }))
    try {
      const token = await getToken()
      if (controller.signal.aborted || account.current !== accountKey) return false
      await change(token, controller.signal)
      return true
    } catch (error) {
      if (!controller.signal.aborted && account.current === accountKey) setState((old) => ({ ...old, actionError: recordingErrorMessage(error, fallback) }))
      return false
    } finally {
      if (action.current === controller) action.current = null
      if (!controller.signal.aborted && account.current === accountKey) {
        setState((old) => ({ ...old, busyCid: null }))
        // The server decides the result, including when the change was refused.
        void refresh()
      }
    }
  }, [accountKey, getToken, refresh])

  const request = useCallback((owner: string) => run(owner, (token, signal) => requestAccess(apiUrl, owner, token, signal), "Could not send the request. Try again."), [apiUrl, run])
  const withdraw = useCallback((owner: string) => run(owner, (token, signal) => withdrawAccess(apiUrl, owner, token, signal), "Could not remove the request. Try again."), [apiUrl, run])
  const decide = useCallback((reviewer: string, status: AccessDecision) => run(reviewer, (token, signal) => decideAccess(apiUrl, reviewer, status, token, signal), "Could not save your decision. Try again."), [apiUrl, run])

  const { loadError, actionError, ...current } = state.accountKey === accountKey ? state : { ...empty, accountKey }
  return { ...current, error: actionError ?? loadError, refresh, request, withdraw, decide }
}

export type RecordingAccessApi = ReturnType<typeof useRecordingAccess>
