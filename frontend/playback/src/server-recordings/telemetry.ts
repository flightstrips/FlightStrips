type PlaybackEvent = { event: "opened"; durationMs: number } | { event: "open_failed" | "started" }

/** Best-effort telemetry for the production browser, using the existing recording API auth. */
export async function reportPlaybackEvent(
  apiUrl: string,
  authorize: string | (() => Promise<string | null>),
  source: unknown,
  event: PlaybackEvent,
): Promise<void> {
  if (!import.meta.env.PROD || window.location.origin !== "https://playback.flightstrips.dk") return
  try {
    const token = typeof authorize === "string" ? authorize : await authorize()
    if (!token) return
    await fetch(`${apiUrl}/api/recordings/telemetry`, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
      cache: "no-store",
      credentials: "omit",
      redirect: "error",
      keepalive: true,
      body: JSON.stringify({
        event: event.event,
        durationMs: event.event === "opened" ? event.durationMs : undefined,
        source: source === "plugin" || source === "upload" ? source : "unknown",
      }),
    })
  } catch {
    // The viewer works even when auth or the metrics endpoint is unavailable.
  }
}
