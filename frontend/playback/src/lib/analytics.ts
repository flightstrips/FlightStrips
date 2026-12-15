import posthog from "posthog-js"
import { isDesktop } from "@/desktop/runtime"

let enabled = false

/** Browser usage only: recordings, DOM content and errors must remain local. */
export function initAnalytics() {
  const key = import.meta.env.VITE_POSTHOG_KEY
  const host = import.meta.env.VITE_POSTHOG_HOST
  if (enabled || isDesktop() || !import.meta.env.PROD || !key || !host) return
  // The authentication SDK consumes these parameters first. Its callback starts analytics with a clean URL.
  const query = new URLSearchParams(window.location.search)
  if (query.has("code") || query.has("state") || query.has("error")) return

  posthog.init(key, {
    api_host: host,
    autocapture: false,
    capture_pageview: true,
    capture_pageleave: true,
    capture_exceptions: false,
    disable_session_recording: true,
    disable_surveys: true,
    person_profiles: "identified_only",
    loaded: (client) => client.register({ app: "esplayback" }),
  })
  enabled = true
}

export function captureUsage(event: "recording_import_started" | "recording_import_completed" | "recording_import_failed" | "recording_import_cancelled" | "playback_started") {
  if (enabled) posthog.capture(event)
}
