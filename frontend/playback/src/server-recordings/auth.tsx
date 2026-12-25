import { createContext, useCallback, useContext, useEffect, useRef, useState, type PropsWithChildren } from "react"
import { Auth0Provider, useAuth0 } from "@auth0/auth0-react"
import { desktopAvailable } from "@/desktop/bridge"
import { initAnalytics } from "@/lib/analytics"
import { runtimeConfig } from "@/runtime-config"
import { isSignInExpired, SignInExpiredError } from "./errors"

export interface RecordingAuth {
  configured: boolean
  loading: boolean
  /** Sign-out has started and the page has not left yet; stays true when it failed, so it can be tried again. */
  signingOut?: boolean
  accountKey: string | null
  name: string | null
  error: string | null
  apiUrl: string
  login: () => Promise<void>
  logout: () => Promise<void>
  /**
   * In the background only a token already held is used. Asking Auth0 for a new one signs the controller out when its
   * session has ended, which closes the server recording on screen; that may only follow something they did.
   */
  getToken: (options?: { background?: boolean }) => Promise<string>
}

const unavailable: RecordingAuth = {
  configured: false, loading: false, accountKey: null, name: null, error: null, apiUrl: "",
  login: async () => {}, logout: async () => {},
  getToken: async () => { throw new Error("Server recordings are not configured.") },
}
const RecordingAuthContext = createContext<RecordingAuth>(unavailable)

export function useRecordingAuth(): RecordingAuth {
  return useContext(RecordingAuthContext)
}

const config = {
  apiUrl: (runtimeConfig.apiUrl || import.meta.env.VITE_FLIGHTSTRIPS_API_URL || "").trim().replace(/\/+$/, ""),
  domain: (runtimeConfig.authDomain || import.meta.env.VITE_FLIGHTSTRIPS_AUTH_DOMAIN || "").trim(),
  clientId: (runtimeConfig.clientId || import.meta.env.VITE_FLIGHTSTRIPS_AUTH_CLIENT_ID || "").trim(),
  audience: (runtimeConfig.audience || import.meta.env.VITE_FLIGHTSTRIPS_AUTH_AUDIENCE || "").trim(),
  connection: (runtimeConfig.connection || import.meta.env.VITE_FLIGHTSTRIPS_AUTH_CONNECTION || "").trim(),
}

/** Leaving for the sign-out page normally takes less than this, unless the controller chose to stay. */
export const SIGN_OUT_LEAVE_MS = 5_000

function AuthenticatedRecordings({ children }: PropsWithChildren) {
  const { isLoading, isAuthenticated, user, error, loginWithRedirect, logout, getAccessTokenSilently } = useAuth0()
  const [signingOut, setSigningOut] = useState(false)
  // Once sign-out was asked for, this page shows no account again, whatever is tried next.
  const [accountHidden, setAccountHidden] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const leaving = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(leaving.current), [])
  const login = useCallback(async () => {
    window.clearTimeout(leaving.current)
    setSigningOut(false)
    setActionError(null)
    try { await loginWithRedirect() } catch { setActionError("VATSIM sign-in could not start. Try signing in again.") }
  }, [loginWithRedirect])
  const signOut = useCallback(async () => {
    window.clearTimeout(leaving.current)
    setSigningOut(true)
    setAccountHidden(true)
    setActionError(null)
    try {
      await logout({ logoutParams: { returnTo: window.location.origin + window.location.pathname } })
      // Still here after that: the sign-out page is slow, or the browser asked about an unsaved recording and the controller stayed.
      leaving.current = window.setTimeout(() => setActionError("Sign-out is taking longer than expected. If this page stays open, save the recording if you need it, then sign out again."), SIGN_OUT_LEAVE_MS)
    } catch { setActionError("Sign-out could not finish. Close this tab to clear the open recording.") }
  }, [logout])
  // Auth0 cleans the address only after a successful sign-in; left there, a reload would fail the same way again.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    if (error && params.has("state") && (params.has("error") || params.has("code"))) {
      window.history.replaceState({}, document.title, window.location.pathname)
    }
  }, [error])
  const getToken = useCallback(async ({ background = false }: { background?: boolean } = {}) => {
    let token: string | undefined
    try { token = await getAccessTokenSilently(background ? { cacheMode: "cache-only" } : undefined) }
    catch (reason) { throw isSignInExpired(reason) ? new SignInExpiredError() : reason }
    if (!token) throw new SignInExpiredError()
    return token
  }, [getAccessTokenSilently])
  const signedIn = isAuthenticated && !accountHidden
  return (
    <RecordingAuthContext.Provider value={{
      configured: true, loading: isLoading, signingOut, accountKey: signedIn ? user?.sub ?? null : null,
      name: signedIn ? user?.name ?? "VATSIM account" : null,
      error: actionError ?? (error ? "VATSIM sign-in did not finish. Try signing in again." : null),
      apiUrl: config.apiUrl, login, logout: signOut, getToken,
    }}>
      {children}
    </RecordingAuthContext.Provider>
  )
}

/** Local imports need no account. The native recorder keeps its existing local-only workflow. */
export function RecordingAuthProvider({ children }: PropsWithChildren) {
  if (desktopAvailable() || !config.apiUrl || !config.domain || !config.clientId || !config.audience || !config.connection) return children
  return (
    <Auth0Provider
      domain={config.domain}
      clientId={config.clientId}
      authorizationParams={{
        redirect_uri: window.location.origin + window.location.pathname,
        scope: "openid profile", audience: config.audience, connection: config.connection,
      }}
      cacheLocation="memory"
      onRedirectCallback={() => {
        window.history.replaceState({}, document.title, window.location.pathname)
        initAnalytics()
      }}
    >
      <AuthenticatedRecordings>{children}</AuthenticatedRecordings>
    </Auth0Provider>
  )
}
