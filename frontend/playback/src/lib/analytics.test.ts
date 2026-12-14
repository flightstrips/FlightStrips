import { afterEach, describe, expect, it, vi } from "vitest"

const sdk = vi.hoisted(() => ({ init: vi.fn(), capture: vi.fn() }))
vi.mock("posthog-js", () => ({ default: sdk }))
vi.mock("@/desktop/runtime", () => ({ isDesktop: () => desktop.value }))
const desktop = vi.hoisted(() => ({ value: false }))

afterEach(() => {
  vi.unstubAllEnvs()
  vi.clearAllMocks()
  vi.resetModules()
  desktop.value = false
  window.history.replaceState({}, "", "/")
})

async function configured() {
  vi.stubEnv("PROD", true)
  vi.stubEnv("VITE_POSTHOG_KEY", "phc_test")
  vi.stubEnv("VITE_POSTHOG_HOST", "https://eu.i.posthog.com")
  return import("./analytics")
}

describe("browser analytics", () => {
  it("waits for the authentication callback to remove the authorization code before analytics starts", async () => {
    const analytics = await configured()
    window.history.replaceState({}, "", "/?code=private-auth-code&state=auth-state")
    analytics.initAnalytics()
    expect(sdk.init).not.toHaveBeenCalled()
    window.history.replaceState({}, "", "/")
    analytics.initAnalytics()
    expect(sdk.init).toHaveBeenCalledOnce()
  })
  it("disables content capture and labels shared-project events", async () => {
    const analytics = await configured()
    analytics.initAnalytics()
    const options = sdk.init.mock.calls[0][1]
    expect(options).toMatchObject({ autocapture: false, capture_exceptions: false, disable_session_recording: true, disable_surveys: true })
    const register = vi.fn()
    options.loaded({ register })
    expect(register).toHaveBeenCalledWith({ app: "esplayback" })
    analytics.captureUsage("recording_import_completed")
    expect(sdk.capture).toHaveBeenCalledWith("recording_import_completed")
  })

  it.each(["desktop", "development", "unconfigured"])("does not initialize or capture in %s", async (mode) => {
    const analytics = await configured()
    if (mode === "desktop") desktop.value = true
    if (mode === "development") vi.stubEnv("PROD", false)
    if (mode === "unconfigured") vi.stubEnv("VITE_POSTHOG_KEY", "")
    analytics.initAnalytics()
    analytics.captureUsage("playback_started")
    expect(sdk.init).not.toHaveBeenCalled()
    expect(sdk.capture).not.toHaveBeenCalled()
  })
})
