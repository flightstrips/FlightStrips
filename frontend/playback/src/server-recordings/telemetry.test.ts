/// <reference types="vitest/jsdom" />
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { reportPlaybackEvent } from "./telemetry"

const api = "https://api.flightstrips.dk"
const originalUrl = window.location.href

beforeEach(() => {
  jsdom.reconfigure({ url: "https://playback.flightstrips.dk" })
  vi.stubEnv("PROD", true)
})

afterEach(() => {
  jsdom.reconfigure({ url: originalUrl })
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

describe("playback telemetry transport", () => {
  it("posts only the metric fields to the configured backend", async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal("fetch", fetch)
    await reportPlaybackEvent(api, "test-token", "upload", { event: "opened", durationMs: 1200 })
    expect(fetch).toHaveBeenCalledExactlyOnceWith(`${api}/api/recordings/telemetry`, {
      method: "POST",
      headers: { Authorization: "Bearer test-token", "Content-Type": "application/json" },
      cache: "no-store",
      credentials: "omit",
      redirect: "error",
      keepalive: true,
      body: JSON.stringify({ event: "opened", durationMs: 1200, source: "upload" }),
    })
  })

  it.each(["development", "other origin"])("skips authorization and delivery in %s", async (mode) => {
    if (mode === "development") vi.stubEnv("PROD", false)
    else jsdom.reconfigure({ url: "https://esplayback.flightstrips.dk" })
    const authorize = vi.fn(async () => "test-token")
    const fetch = vi.fn()
    vi.stubGlobal("fetch", fetch)
    await reportPlaybackEvent(api, authorize, undefined, { event: "started" })
    expect(authorize).not.toHaveBeenCalled()
    expect(fetch).not.toHaveBeenCalled()
  })

  it("uses the unknown source and absorbs a failed delivery", async () => {
    const fetch = vi.fn().mockRejectedValue(new Error("network unavailable"))
    vi.stubGlobal("fetch", fetch)
    await expect(reportPlaybackEvent(api, "test-token", "unexpected", { event: "open_failed" })).resolves.toBeUndefined()
    expect(fetch).toHaveBeenCalledExactlyOnceWith(`${api}/api/recordings/telemetry`, expect.objectContaining({
      body: JSON.stringify({ event: "open_failed", source: "unknown" }),
    }))
  })
})
