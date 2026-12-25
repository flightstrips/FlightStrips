import { act, render, screen } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

const sdk = vi.hoisted(() => ({
  options: {} as Record<string, unknown>,
  isAuthenticated: true, isLoading: false, user: { sub: "vatsim|123", name: "Controller" }, error: undefined as Error | undefined,
  loginWithRedirect: vi.fn(async () => {}), logout: vi.fn(async () => {}), getAccessTokenSilently: vi.fn(async () => "test-token"),
}))
vi.mock("@auth0/auth0-react", () => ({
  Auth0Provider: ({ children, ...options }: { children: React.ReactNode }) => { sdk.options = options; return children },
  useAuth0: () => sdk,
}))
const desktop = vi.hoisted(() => ({ available: false }))
vi.mock("@/desktop/bridge", () => ({ desktopAvailable: () => desktop.available }))

beforeEach(() => {
  vi.stubEnv("VITE_FLIGHTSTRIPS_API_URL", "https://backend.example/")
  vi.stubEnv("VITE_FLIGHTSTRIPS_AUTH_DOMAIN", "auth.flightstrips.dk")
  vi.stubEnv("VITE_FLIGHTSTRIPS_AUTH_CLIENT_ID", "public-client")
  vi.stubEnv("VITE_FLIGHTSTRIPS_AUTH_AUDIENCE", "backend")
  vi.stubEnv("VITE_FLIGHTSTRIPS_AUTH_CONNECTION", "vatsim")
  sdk.options = {}
  sdk.error = undefined
  desktop.available = false
  sdk.loginWithRedirect.mockReset().mockResolvedValue(undefined)
  sdk.logout.mockReset().mockResolvedValue(undefined)
  vi.resetModules()
})
afterEach(() => vi.unstubAllEnvs())

async function setup() {
  const { RecordingAuthProvider, useRecordingAuth } = await import("./auth")
  function Consumer() {
    const auth = useRecordingAuth()
    return <><span>{auth.accountKey ?? "signed out"}</span><button onClick={() => void auth.logout()}>Logout</button><button onClick={() => void auth.login()}>Login</button>{auth.signingOut && <p>signing out</p>}{auth.error && <p role="alert">{auth.error}</p>}</>
  }
  return render(<RecordingAuthProvider><Consumer /></RecordingAuthProvider>)
}

describe("VATSIM recording sign-in", () => {
  it("reuses the deployment's VATSIM identity settings and keeps the SDK token cache in memory", async () => {
    await setup()
    expect(sdk.options).toMatchObject({
      domain: "auth.flightstrips.dk", clientId: "public-client", cacheLocation: "memory",
      authorizationParams: { audience: "backend", connection: "vatsim", scope: "openid profile", redirect_uri: window.location.origin + window.location.pathname },
    })
    expect(screen.getByText("vatsim|123")).toBeInTheDocument()
  })

  it("revokes the visible account immediately when sign-out starts, even if the provider is still waiting", async () => {
    sdk.logout.mockImplementation(() => new Promise(() => {}))
    await setup()
    act(() => screen.getByRole("button", { name: "Logout" }).click())
    expect(screen.getByText("signed out")).toBeInTheDocument()
    expect(sdk.logout).toHaveBeenCalledWith({ logoutParams: { returnTo: window.location.origin + window.location.pathname } })
  })

  it("keeps a failed sign-out apart from a failed sign-in, so it can be tried again", async () => {
    sdk.logout.mockRejectedValue(new Error("offline"))
    await setup()
    await act(async () => screen.getByRole("button", { name: "Logout" }).click())
    expect(screen.getByRole("alert")).toHaveTextContent("Sign-out could not finish")
    expect(screen.getByText("signing out")).toBeInTheDocument()
  })

  it("offers sign-out again when the page is still here, as after staying to keep an unsaved recording", async () => {
    vi.useFakeTimers()
    try {
      await setup()
      await act(async () => screen.getByRole("button", { name: "Logout" }).click())
      expect(screen.queryByRole("alert")).toBeNull()
      act(() => { vi.advanceTimersByTime(5_000) })
      expect(screen.getByRole("alert")).toHaveTextContent("Sign-out is taking longer than expected. If this page stays open")
      await act(async () => screen.getByRole("button", { name: "Logout" }).click())
      expect(sdk.logout).toHaveBeenCalledTimes(2)
      expect(screen.queryByRole("alert")).toBeNull()
      act(() => { vi.advanceTimersByTime(5_000) })
      expect(screen.getByRole("alert")).toBeInTheDocument()
      expect(screen.getByText("signing out")).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })

  it("retries sign-in, not sign-out, when a sign-in fails after an unfinished sign-out", async () => {
    vi.useFakeTimers()
    try {
      sdk.loginWithRedirect.mockRejectedValue(new Error("offline"))
      await setup()
      await act(async () => screen.getByRole("button", { name: "Logout" }).click())
      await act(async () => screen.getByRole("button", { name: "Login" }).click())
      expect(screen.queryByText("signing out")).toBeNull()
      expect(screen.getByText("signed out")).toBeInTheDocument()
      act(() => { vi.advanceTimersByTime(5_000) })
      expect(screen.getByRole("alert")).toHaveTextContent("VATSIM sign-in could not start")
    } finally {
      vi.useRealTimers()
    }
  })

  it("drops a failed sign-in from the address, so a reload does not repeat it", async () => {
    window.history.replaceState({}, "", "/?error=access_denied&state=abc")
    sdk.error = new Error("access_denied")
    await setup()
    expect(screen.getByRole("alert")).toHaveTextContent("VATSIM sign-in did not finish")
    expect(window.location.search).toBe("")
  })

  it("has no sign-in in the desktop edition", async () => {
    desktop.available = true
    await setup()
    expect(sdk.options).toEqual({})
    expect(screen.getByText("signed out")).toBeInTheDocument()
  })

  it("reports a failed login without letting an unhandled rejection escape the button", async () => {
    sdk.loginWithRedirect.mockRejectedValue(new Error("offline"))
    await setup()
    await act(async () => screen.getByRole("button", { name: "Login" }).click())
    expect(screen.getByRole("alert")).toHaveTextContent("VATSIM sign-in could not start")
  })

  it("turns an ended Auth0 session into a sign-in-expired error", async () => {
    sdk.getAccessTokenSilently.mockRejectedValueOnce(Object.assign(new Error("Login required"), { error: "login_required" }))
    const { RecordingAuthProvider, useRecordingAuth } = await import("./auth")
    const { SignInExpiredError } = await import("./errors")
    let getToken!: () => Promise<string>
    function Consumer() { getToken = useRecordingAuth().getToken; return null }
    render(<RecordingAuthProvider><Consumer /></RecordingAuthProvider>)
    await expect(getToken()).rejects.toBeInstanceOf(SignInExpiredError)
    sdk.getAccessTokenSilently.mockRejectedValueOnce(new Error("Timeout"))
    await expect(getToken()).rejects.toThrow("Timeout")
  })

  it("never asks Auth0 for a new token in the background", async () => {
    const { RecordingAuthProvider, useRecordingAuth } = await import("./auth")
    const { SignInExpiredError } = await import("./errors")
    let getToken!: (options?: { background?: boolean }) => Promise<string>
    function Consumer() { getToken = useRecordingAuth().getToken; return null }
    render(<RecordingAuthProvider><Consumer /></RecordingAuthProvider>)
    await expect(getToken({ background: true })).resolves.toBe("test-token")
    expect(sdk.getAccessTokenSilently).toHaveBeenLastCalledWith({ cacheMode: "cache-only" })
    // With no token held, the SDK answers nothing.
    sdk.getAccessTokenSilently.mockResolvedValueOnce(undefined as unknown as string)
    await expect(getToken({ background: true })).rejects.toBeInstanceOf(SignInExpiredError)
    await getToken()
    expect(sdk.getAccessTokenSilently).toHaveBeenLastCalledWith(undefined)
  })

  it("keeps the existing app independent of authentication when the server is unconfigured", async () => {
    vi.stubEnv("VITE_FLIGHTSTRIPS_API_URL", "")
    await setup()
    expect(sdk.options).toEqual({})
    expect(screen.getByText("signed out")).toBeInTheDocument()
  })
})
