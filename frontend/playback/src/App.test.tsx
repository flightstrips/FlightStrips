import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { Session, SessionSummary } from "@/lib/core-types"
import type { RecordingAuth } from "@/server-recordings/auth"
import { makeSession, summaryOf } from "@/test/fixtures"

// The real map needs WebGL; everything around it is exercised for real.
vi.mock("@/components/LazyMap", () => ({ LazyMap: () => <div data-testid="map" /> }))
vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)
const recordingAuth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("@/server-recordings/auth", () => ({ useRecordingAuth: () => recordingAuth.value }))
const reportPlaybackEvent = vi.hoisted(() => vi.fn())
vi.mock("@/server-recordings/telemetry", () => ({ reportPlaybackEvent }))

const store = vi.hoisted(() => ({
  sessions: new Map<string, unknown>(),
  saveError: null as unknown,
}))

vi.mock("@/core/storage", () => ({
  listSessions: vi.fn(async () => [...store.sessions.values()].map((s) => ({ ...(s as object), tracks: undefined }))),
  saveSession: vi.fn(async (s: Session) => {
    if (store.saveError) throw store.saveError
    store.sessions.set(s.id, s)
  }),
  loadSession: vi.fn(async (id: string) => store.sessions.get(id)),
  deleteSession: vi.fn(async (id: string) => void store.sessions.delete(id)),
}))

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn(), dismiss: vi.fn() }))
vi.mock("sonner", () => ({ toast }))

const importRecording = vi.hoisted(() => vi.fn())
vi.mock("@/core/importer", () => ({ importRecording }))

import { WELCOME_KEY } from "@/lib/welcome"
import { LAST_SESSION_KEY } from "@/lib/last-session"
import { SIDEBAR_COLLAPSED_KEY } from "@/lib/layout-prefs"
import { loadResume } from "@/lib/resume"
import App from "./App"
import { SETTLE_READS } from "@/server-recordings/live"
import { AUDIO_POLL_MS } from "@/server-recordings/use-recording-audio"
import { TooltipProvider } from "@/components/ui/tooltip"

// These tests render the whole App; under parallel load on a busy machine they come close to the 5 s default (App.* did so on
// main as well). A longer limit only stops that flakiness: nothing they assert changes.
vi.setConfig({ testTimeout: 30_000 })

const renderApp = () =>
  render(
    <TooltipProvider>
      <App />
    </TooltipProvider>,
  )

const file = () => new File(["x"], "vtc_test.txt", { type: "text/plain" })

/** The session name in the sidebar header opens the Library dialog. */
async function openLibrary(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: /^Library,/ }))
  return await screen.findByRole("dialog", { name: "Library" })
}

/** The sidebar opens the controller's server sessions in one step, with or without a recording open. */
async function openMySessions(user: ReturnType<typeof userEvent.setup>) {
  await user.click(within(await screen.findByRole("group", { name: "Server sessions" })).getByRole("button", { name: "My sessions" }))
  return await screen.findByRole("dialog", { name: "Server sessions" })
}

async function chooseFile(user: ReturnType<typeof userEvent.setup>) {
  await user.upload(screen.getByLabelText("Session recording file"), file())
}

interface TestEngine {
  time: number
  seek: (t: number) => void
  setSpeed: (speed: number) => void
  getSnapshot: () => { speed: number; playing: boolean }
}
/** The engine of the App rendered last (the diagnostic hook App installs outside production builds). */
const engine = () => (window as unknown as { __viewer: { engine: TestEngine } }).__viewer.engine
/** The timeline of `makeSession()`. */
const RANGE = { start: 1000, end: 2050 }

describe("App", () => {
  beforeEach(() => {
    store.sessions.clear()
    recordingAuth.value = { configured: false, loading: false, accountKey: null, name: null, error: null, apiUrl: "", login: vi.fn(), logout: vi.fn(), getToken: vi.fn() }
    store.saveError = null
    importRecording.mockReset()
    reportPlaybackEvent.mockClear()
    Object.values(toast).forEach((f) => f.mockReset())
    localStorage.clear()
    localStorage.setItem(WELCOME_KEY, "1") // not a first visit
    window.matchMedia = ((q: string) => ({
      matches: true, // desktop layout
      media: q,
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia
  })

  it("shows honest empty states and the no-basemap notice when VITE_PMTILES_URL is unset", async () => {
    renderApp()
    const empty = await screen.findByTestId("map-empty-state")
    await waitFor(() => expect(within(empty).queryByLabelText("Loading saved sessions")).toBeNull())
    expect(within(empty).queryByRole("list", { name: "Recent recordings" })).toBeNull()
    expect(screen.getAllByText("No session open").length).toBeGreaterThan(0)
    // The sidebar holds review tasks only.
    expect(screen.getAllByRole("tab").map((t) => t.textContent)).toEqual(["Traffic", "Events", "Configuration"])
    expect(screen.getByText("No basemap configured")).toBeInTheDocument()
    expect(screen.getByText(/Processed locally\. Nothing is uploaded/)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Play" })).toBeDisabled()
  })

  it("replays a private server recording and its activity, then clears it on sign-out without caching it", async () => {
    const user = userEvent.setup()
    recordingAuth.value = { ...recordingAuth.value, configured: true, accountKey: "vatsim|123", name: "Controller", apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token") }
    const startedAt = Date.UTC(2026, 11, 14, 18)
    const summary = { id: "server-1", name: "Server EKDK_CTR", startedAt, endedAt: startedAt + 60_000, status: "complete", aircraftCount: 1, eventCount: 2, source: "plugin" }
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => new Response(JSON.stringify(String(url).endsWith("/server-1") ? {
      version: 1, id: summary.id, name: summary.name, startedAt, endedAt: summary.endedAt,
      events: [
        { time: startedAt, type: "position", callsign: "SAS123", data: { lat: 55.6, lon: 12.6, altitude: 10000, speed: 250, heading: 350 } },
        { time: startedAt + 20_000, type: "activity", callsign: "SAS123", data: { type: "bay", description: "Moved to taxi" } },
      ],
    } : { recordings: [summary] }), { headers: { "Content-Type": "application/json" } }))
    try {
      const { rerender } = renderApp()
      await openMySessions(user)
      await user.click(await screen.findByRole("button", { name: "Replay Server EKDK_CTR" }))
      expect(await screen.findByRole("button", { name: "Library, current recording Server EKDK_CTR" })).toBeInTheDocument()
      expect(reportPlaybackEvent).toHaveBeenCalledExactlyOnceWith("https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) })
      await user.click(screen.getByRole("button", { name: "Play" }))
      await user.click(screen.getByRole("button", { name: "Pause" }))
      await user.click(screen.getByRole("button", { name: "Play" }))
      await user.click(screen.getByRole("button", { name: "Pause" }))
      expect(reportPlaybackEvent).toHaveBeenCalledTimes(2)
      expect(reportPlaybackEvent).toHaveBeenLastCalledWith("https://backend.example", expect.any(Function), "plugin", { event: "started" })
      expect(store.sessions.size).toBe(0)
      await user.click(screen.getByRole("tab", { name: "Activity" }))
      await user.click(await screen.findByRole("button", { name: "Jump to 18:00:20: SAS123 Moved to taxi" }))
      expect(engine().time).toBe(64_820)
      recordingAuth.value = { ...recordingAuth.value, accountKey: null, name: null }
      rerender(<TooltipProvider><App /></TooltipProvider>)
      expect(await screen.findByTestId("map-empty-state")).toBeInTheDocument()
      expect(screen.queryByRole("tab", { name: "Activity" })).toBeNull()
      expect(store.sessions.size).toBe(0)
      expect(screen.getByRole("button", { name: "Play" })).toBeDisabled()
    } finally { fetch.mockRestore() }
  })

  it("brings a waiting request and the controller's sessions one step away, with the sidebar shown or hidden", async () => {
    const user = userEvent.setup()
    recordingAuth.value = { ...recordingAuth.value, configured: true, accountKey: "vatsim|123", name: "Controller", apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token") }
    const request = { cid: "2222222", status: "pending", requestedAt: Date.UTC(2026, 11, 14, 18), decidedAt: null, expiresAt: null, expired: false }
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => new Response(JSON.stringify(String(url).endsWith("/access") ? { incoming: [request], outgoing: [] } : { recordings: [] })))
    try {
      renderApp()
      await user.click(await screen.findByRole("button", { name: "1 access request waiting for your answer" }))
      const dialog = await screen.findByRole("dialog", { name: "Server sessions" })
      expect(within(dialog).getByRole("tab", { name: "Sharing 1 waiting" })).toHaveAttribute("aria-selected", "true")
      expect(within(dialog).getByRole("button", { name: "Approve CID 2222222" })).toBeInTheDocument()
      await user.keyboard("{Escape}")
      await waitFor(() => expect(screen.queryByRole("dialog", { name: "Server sessions" })).toBeNull())
      const toolbar = () => within(screen.getByRole("group", { name: "Account" }))
      expect(toolbar().queryByRole("button", { name: "My sessions" })).toBeNull()
      await user.keyboard("b")
      await user.click(toolbar().getByRole("button", { name: "Other controllers" }))
      expect(await screen.findByRole("button", { name: "Request access" })).toBeInTheDocument()
    } finally { fetch.mockRestore() }
  })

  it("shows a failed sign-in once: in the start panel, or under the toolbar while a session is open", async () => {
    recordingAuth.value = { ...recordingAuth.value, configured: true, error: "VATSIM sign-in did not finish." }
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    expect(within(await screen.findByTestId("map-empty-state")).getByRole("alert")).toHaveTextContent("did not finish")
    expect(screen.getAllByRole("alert")).toHaveLength(1)
    await chooseFile(userEvent.setup())
    await waitFor(() => expect(screen.queryByTestId("map-empty-state")).toBeNull())
    expect(screen.getByRole("alert")).toHaveTextContent("did not finish")
    expect(within(screen.getByRole("group", { name: "Account" })).getByRole("button", { name: "Sign in with VATSIM" })).toBeInTheDocument()
  })

  it("follows a session still being recorded, keeps a controller's own position, and settles when it ends", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
    recordingAuth.value = { ...recordingAuth.value, configured: true, accountKey: "vatsim|123", name: "Controller", apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token") }
    const startedAt = Date.UTC(2026, 11, 14, 18)
    const summary = { id: "live-1", name: "Live EKCH_TWR", startedAt, endedAt: null, status: "recording", aircraftCount: 1, eventCount: 1 }
    const report = (at: number) => ({ time: startedAt + at, type: "position", callsign: "SAS123", data: { lat: 55.6, lon: 12.6, altitude: 3000, speed: 200, heading: 220 } })
    const pages = [
      { events: [report(0), report(5000)], capturedThrough: startedAt + 10_000 },
      { events: [report(15_000)], capturedThrough: startedAt + 20_000 },
      { events: [report(25_000)], capturedThrough: startedAt + 30_000 },
      { events: [], capturedThrough: startedAt + 32_000, endedAt: startedAt + 32_000, status: "complete" },
    ]
    let served = 0
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
      if (String(url).endsWith("/audio")) return new Response(null, { status: 404 })
      if (!String(url).includes("/live")) return new Response(JSON.stringify({ recordings: [summary] }), { headers: { "Content-Type": "application/json" } })
      const page = pages[Math.min(served++, pages.length - 1)]
      return new Response(JSON.stringify({ version: 1, id: summary.id, name: summary.name, startedAt, endedAt: null, controllerCallsign: "EKCH_TWR",
        source: "plugin", status: "recording", cursor: `c${served}`, more: false, ...page }), { headers: { "Content-Type": "application/json" } })
    })
    try {
      renderApp()
      await openMySessions(user)
      expect(await screen.findByTestId("live-badge")).toBeInTheDocument()
      await user.click(screen.getByRole("button", { name: "Follow Live EKCH_TWR live" }))
      expect(await screen.findByRole("button", { name: "Library, current recording Live EKCH_TWR" })).toBeInTheDocument()
      const clock = 18 * 3600
      // Opens at the newest data, playing.
      expect(engine().time).toBe(clock + 10)
      expect(engine().getSnapshot().playing).toBe(true)
      expect(fetch.mock.calls.some(([url]) => String(url) === "https://backend.example/api/recordings/live-1/live")).toBe(true)
      await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
      expect(fetch.mock.calls.some(([url]) => String(url) === "https://backend.example/api/recordings/live-1/live?cursor=c1")).toBe(true)
      expect(await screen.findByTestId("session-end")).toHaveTextContent("18:00:20")
      // Followed: the playhead moved on with the new data.
      expect(engine().time).toBeGreaterThan(clock + 10)
      // A controller looking back stays there while the session grows.
      await user.click(screen.getByRole("button", { name: "Pause" }))
      act(() => engine().seek(clock + 3))
      await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
      await waitFor(() => expect(screen.getByTestId("session-end")).toHaveTextContent("18:00:30"))
      expect(engine().time).toBe(clock + 3)
      expect(screen.getByRole("button", { name: "Go live" })).toBeInTheDocument()
      // One open is reported once, even though every live update handed over a new session while it played.
      const reported = (event: string) => reportPlaybackEvent.mock.calls.filter((call) => (call[3] as { event: string }).event === event)
      expect(reported("opened")).toEqual([["https://backend.example", "test-token", "plugin", { event: "opened", durationMs: expect.any(Number) }]])
      expect(reported("started")).toHaveLength(1)
      expect(reported("started")[0][2]).toBe("plugin")
      await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
      // The end is shown at once; the session settles (late activity) for a few more reads before it is complete.
      await waitFor(() => expect(screen.getByTestId("session-end")).toHaveTextContent("18:00:32"))
      expect(toast.info).not.toHaveBeenCalledWith("The controller ended this session. It is complete now.")
      for (let read = 0; read < SETTLE_READS; read++) await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
      await waitFor(() => expect(toast.info).toHaveBeenCalledWith("The controller ended this session. It is complete now."))
      expect(screen.queryByTestId("live-control")).toBeNull()
      expect(screen.getByTestId("session-end")).toHaveTextContent("18:00:32")
      // Switching to normal replay at the end is not a new open or a new start.
      expect(reported("opened")).toHaveLength(1)
      expect(reported("started")).toHaveLength(1)
      const polls = fetch.mock.calls.length
      await act(async () => { await vi.advanceTimersByTimeAsync(60_000) })
      expect(fetch.mock.calls.filter(([url]) => String(url).includes("/live-1/live"))).toHaveLength(4 + SETTLE_READS)
      expect(fetch.mock.calls.length - polls).toBeLessThanOrEqual(2)
    } finally {
      fetch.mockRestore()
      vi.useRealTimers()
    }
  })

  it("offers the radio audio of the controller's own session, and only then", async () => {
    const user = userEvent.setup()
    recordingAuth.value = { ...recordingAuth.value, configured: true, accountKey: "vatsim|123", name: "Controller", apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token") }
    const startedAt = Date.UTC(2026, 11, 14, 18)
    const summary = (id: string) => ({ id, name: `Session ${id}`, startedAt, endedAt: startedAt + 60_000, status: "complete", aircraftCount: 1, eventCount: 1 })
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => {
      const id = ["heard", "silent"].find((name) => String(url).includes(`/${name}`))
      const body = String(url).endsWith("/audio") ? {
        version: 1,
        clips: id === "heard" ? [{ id: `received-${startedAt + 2000}`, stream: "received", startedAt: startedAt + 2000, durationMs: 9000 }] : [],
        transmissions: id === "heard" ? [{ direction: "received", callsign: "SAS123", frequencies: [118_105_000], startedAt: startedAt + 2000, endedAt: startedAt + 9000, endReason: "released" }] : [],
      } : id ? {
        version: 1, ...summary(id), source: "plugin",
        events: [{ time: startedAt, type: "position", callsign: "SAS123", data: { lat: 55.6, lon: 12.6, altitude: 10000, speed: 250, heading: 350 } }],
      } : { recordings: [summary("heard"), summary("silent")] }
      return new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json" } })
    })
    try {
      renderApp()
      await openMySessions(user)
      await user.click(await screen.findByRole("button", { name: "Replay Session heard" }))
      expect(await screen.findByRole("group", { name: "Radio audio" })).toBeInTheDocument()
      expect(screen.getByRole("button", { name: "Transmissions, 1 in this recording" })).toBeInTheDocument()
      expect(screen.getByRole("button", { name: "Mute RX" })).toBeInTheDocument()
      expect(screen.queryByRole("button", { name: "Mute TX" })).toBeNull()
      // Opening it loads no sound: that waits until it is played.
      expect(fetch.mock.calls.some(([url]) => String(url).includes("/audio/"))).toBe(false)

      await openMySessions(user)
      await user.click(await screen.findByRole("button", { name: "Replay Session silent" }))
      await waitFor(() => expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/silent/audio", expect.anything()))
      await waitFor(() => expect(screen.queryByRole("group", { name: "Radio audio" })).toBeNull())
    } finally { fetch.mockRestore() }
  })

  it("offers the radio audio of a live session as it arrives", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
    recordingAuth.value = { ...recordingAuth.value, configured: true, accountKey: "vatsim|123", name: "Controller", apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token") }
    const startedAt = Date.UTC(2026, 11, 14, 18)
    const summary = { id: "a1", name: "Live EKCH_TWR", startedAt, endedAt: null, status: "recording", aircraftCount: 1, eventCount: 1 }
    let clips: unknown[] = []
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url) => new Response(JSON.stringify(
      String(url).endsWith("/audio") ? { version: 1, clips, transmissions: [] }
        : String(url).includes("/a1/live") ? { version: 1, ...summary, source: "plugin", cursor: "c1", more: false, capturedThrough: startedAt + 30_000, controllerCallsign: "EKCH_TWR",
          events: String(url).includes("cursor") ? [] : [{ time: startedAt, type: "position", callsign: "SAS123", data: { lat: 55.6, lon: 12.6, altitude: 3000, speed: 200, heading: 220 } }] }
          : { recordings: [summary] }), { headers: { "Content-Type": "application/json" } }))
    try {
      renderApp()
      await openMySessions(user)
      await user.click(await screen.findByRole("button", { name: "Follow Live EKCH_TWR live" }))
      await waitFor(() => expect(fetch.mock.calls.some(([url]) => String(url).endsWith("/a1/audio"))).toBe(true))
      expect(screen.queryByRole("group", { name: "Radio audio" })).toBeNull()
      clips = [{ id: `received-${startedAt + 2000}`, stream: "received", startedAt: startedAt + 2000, durationMs: 9000 }]
      await act(async () => { await vi.advanceTimersByTimeAsync(AUDIO_POLL_MS) })
      expect(await screen.findByRole("group", { name: "Radio audio" })).toBeInTheDocument()
      // The newest data holds no audio yet, which is not worth a warning.
      expect(screen.queryByText(/Outside the recording|radar clock stopped/)).toBeNull()
    } finally {
      fetch.mockRestore()
      vi.useRealTimers()
    }
  })

  it("closes an open server recording when the controller deletes it", async () => {
    const user = userEvent.setup()
    recordingAuth.value = { ...recordingAuth.value, configured: true, accountKey: "vatsim|123", name: "Controller", apiUrl: "https://backend.example", getToken: vi.fn(async () => "test-token") }
    const startedAt = Date.UTC(2026, 11, 14, 18)
    const summary = { id: "server-1", name: "Server EKDK_CTR", startedAt, endedAt: startedAt + 60_000, status: "complete", aircraftCount: 1, eventCount: 1 }
    const fetch = vi.spyOn(globalThis, "fetch").mockImplementation(async (url, init) => {
      if (init?.method === "DELETE") return new Response(null, { status: 204 })
      return new Response(JSON.stringify(String(url).endsWith("/server-1") ? {
        version: 1, id: summary.id, name: summary.name, startedAt, endedAt: summary.endedAt,
        events: [{ time: startedAt, type: "position", callsign: "SAS123", data: { lat: 55.6, lon: 12.6, altitude: 10000, speed: 250, heading: 350 } }],
      } : { recordings: [summary] }), { headers: { "Content-Type": "application/json" } })
    })
    try {
      renderApp()
      await openMySessions(user)
      await user.click(await screen.findByRole("button", { name: "Replay Server EKDK_CTR" }))
      expect(await screen.findByRole("button", { name: "Library, current recording Server EKDK_CTR" })).toBeInTheDocument()
      await openMySessions(user)
      await user.click(await screen.findByRole("button", { name: "Delete Server EKDK_CTR" }))
      await user.click(screen.getByRole("button", { name: "Delete" }))
      expect(fetch).toHaveBeenCalledWith("https://backend.example/api/recordings/server-1", expect.objectContaining({ method: "DELETE" }))
      // The sessions dialog stays open over the app, so look behind it too.
      await waitFor(() => expect(screen.queryByRole("button", { name: "Library, current recording Server EKDK_CTR", hidden: true })).toBeNull())
      expect(screen.getByRole("button", { name: "Play", hidden: true })).toBeDisabled()
      expect(screen.queryByRole("button", { name: "Replay Server EKDK_CTR", hidden: true })).toBeNull()
    } finally { fetch.mockRestore() }
  })

  it("keeps the ruler available without a recording and restores the start panel on Escape", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByTestId("map-empty-state")
    const ruler = screen.getByRole("button", { name: "Distance ruler" })
    await user.click(ruler)
    expect(ruler).toHaveAttribute("aria-pressed", "true")
    expect(screen.queryByTestId("map-empty-state")).toBeNull()
    await user.keyboard("{Escape}")
    expect(await screen.findByTestId("map-empty-state")).toBeInTheDocument()
  })

  it("explains a failed sign-in once, also while the ruler replaces the start panel", async () => {
    const user = userEvent.setup()
    recordingAuth.value = { ...recordingAuth.value, configured: true, error: "VATSIM sign-in did not finish." }
    renderApp()
    await screen.findByTestId("map-empty-state")
    expect(screen.getAllByText("VATSIM sign-in did not finish.")).toHaveLength(1)
    await user.click(screen.getByRole("button", { name: "Distance ruler" }))
    expect(screen.queryByTestId("map-empty-state")).toBeNull()
    expect(screen.getAllByText("VATSIM sign-in did not finish.")).toHaveLength(1)
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument()
  })

  it("imports with progress, can cancel, and reports failure", async () => {
    const user = userEvent.setup()
    // 1) cancellable import
    importRecording.mockImplementationOnce(
      (_f: File, onProgress: (p: number) => void, signal: AbortSignal) =>
        new Promise((_res, rej) => {
          onProgress(0.4)
          signal.addEventListener("abort", () => rej(new DOMException("aborted", "AbortError")))
        }),
    )
    renderApp()
    await chooseFile(user)
    const bar = await screen.findByRole("progressbar", { name: "Import progress" })
    await waitFor(() => expect(bar).toHaveAttribute("aria-valuenow", "40"))
    await user.click(screen.getByRole("button", { name: /Cancel/ }))
    expect(await screen.findByText("Import cancelled")).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Dismiss" }))

    // 2) failure
    importRecording.mockRejectedValueOnce(new Error("No message headers were found."))
    await chooseFile(user)
    expect(await screen.findByText("Import failed")).toBeInTheDocument()
    expect(screen.getByText(/No message headers were found/)).toBeInTheDocument()
  })

  it("rejects obviously wrong file types without calling the importer", async () => {
    const user = userEvent.setup({ applyAccept: false })
    renderApp()
    await user.upload(screen.getByLabelText("Session recording file"), new File(["x"], "photo.png", { type: "image/png" }))
    expect(await screen.findByText("Unsupported file")).toBeInTheDocument()
    expect(importRecording).not.toHaveBeenCalled()
  })

  it("opens an imported session, auto-saves it, and lists traffic", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    expect(await screen.findByRole("button", { name: "Pause" }).catch(() => null)).toBeNull() // paused after open
    await waitFor(() => expect(store.sessions.has("sess-1")).toBe(true))
    expect(await screen.findByText(/2 aircraft at/)).toBeInTheDocument() // c starts later
    // The playback clock/count changes several times a second: it must not be (inside) a live region.
    expect(screen.getByText(/2 aircraft at/).closest("[aria-live]")).toBeNull()
    expect(screen.getByRole("button", { name: "Play" })).toBeEnabled()

    // callsign search jumps to an aircraft that is not yet active, and shows its flight plan details
    await user.type(screen.getByLabelText("Search callsign"), "klm")
    expect(document.querySelector("[aria-live=polite][aria-atomic=true]")?.textContent).toMatch(/1 match in this session/)
    await user.click(await screen.findByRole("button", { name: /^KLM1X/ }))
    const details = await screen.findByRole("region", { name: "Details for KLM1X" })
    expect(within(details).getByRole("button", { name: /Follow/ })).toBeInTheDocument()
  })

  it("shows flight plan on a selected aircraft", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: /^SAS123/ }))
    const details = await screen.findByRole("region", { name: "Details for SAS123" })
    expect(within(details).getByTestId("aircraft-type")).toHaveTextContent("A320")
    expect(within(details).getByTestId("dep-icao")).toHaveTextContent("EKCH")
    expect(within(details).getByTestId("arr-icao")).toHaveTextContent("ESSA")
    expect(within(details).getByText("DCT")).toBeInTheDocument()
  })

  it("floats the selected aircraft over the map, never in the sidebar, whether or not the sidebar is shown", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: /^SAS123/ }))
    const card = await screen.findByRole("region", { name: "Details for SAS123" })
    expect(screen.getByRole("main")).toContainElement(card)
    expect(screen.getByRole("complementary")).not.toContainElement(card)

    await user.click(screen.getByRole("button", { name: "Hide sidebar" }))
    expect(screen.queryByRole("complementary")).toBeNull()
    expect(within(screen.getByRole("main")).getByRole("region", { name: "Details for SAS123" })).toBeInTheDocument()
    expect(localStorage.getItem(SIDEBAR_COLLAPSED_KEY)).toBe("1")

    fireEvent.keyDown(document.body, { key: "b" })
    expect(await screen.findByRole("complementary")).toBeInTheDocument()
    expect(within(screen.getByRole("main")).getByRole("region", { name: "Details for SAS123" })).toBeInTheDocument()
    expect(localStorage.getItem(SIDEBAR_COLLAPSED_KEY)).toBeNull()
  })

  it("starts with the sidebar hidden when that was the last choice; B and the map button bring it back", async () => {
    const user = userEvent.setup()
    localStorage.setItem(SIDEBAR_COLLAPSED_KEY, "1")
    renderApp()
    await screen.findByTestId("map-empty-state")
    expect(screen.queryByRole("complementary")).toBeNull()
    await user.click(screen.getByRole("button", { name: "Show sidebar" }))
    expect(screen.getByRole("complementary")).toBeInTheDocument()
  })

  it("splits the map toolbar into labelled features and icon map actions", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    const features = await screen.findByRole("toolbar", { name: "Map features" })
    expect(within(features).getByRole("button", { name: /^Separation/ })).toHaveTextContent("Separation")
    expect(within(features).getByRole("button", { name: "Layers" })).toHaveTextContent("Layers")
    const view = screen.getByRole("toolbar", { name: "Map view" })
    expect(within(view).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual([
      "Zoom in",
      "Zoom out",
      "Fit traffic in view",
      "Follow selected aircraft",
      "Distance ruler",
    ])
    const ruler = within(view).getByRole("button", { name: "Distance ruler" })
    await user.click(ruler)
    expect(ruler).toHaveAttribute("aria-pressed", "true")
    expect(screen.getByText("Select two points, fixes or aircraft")).toBeInTheDocument()
    await user.keyboard("{Escape}")
    expect(ruler).toHaveAttribute("aria-pressed", "false")
  })

  it("opens Settings from the toolbar, at the separation section from the Separation menu and at the keyboard section from the shortcuts", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    const features = await screen.findByRole("toolbar", { name: "Map features" })
    await user.click(within(features).getByRole("button", { name: /^Separation/ }))
    await user.click(screen.getByRole("button", { name: "Separation settings" }))
    const dialog = await screen.findByRole("dialog", { name: "Settings" })
    expect(within(dialog).getByRole("tab", { name: "Separation" })).toHaveAttribute("aria-selected", "true")
    expect(within(dialog).getByRole("switch", { name: "Exclude aerodrome traffic" })).toBeInTheDocument()
    // A change is saved with the other viewer settings.
    await user.click(within(dialog).getByRole("switch", { name: "Exclude aerodrome traffic" }))
    await waitFor(() => expect(JSON.parse(localStorage.getItem("session-viewer:settings:v1") ?? "{}").separation?.excludeAerodrome).toBe(false))
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Settings" })).toBeNull())
    expect(within(features).getByRole("button", { name: "Settings" })).toHaveFocus()

    await user.keyboard("?")
    await user.click(await screen.findByRole("button", { name: "Keyboard settings" }))
    const again = await screen.findByRole("dialog", { name: "Settings" })
    expect(within(again).getByRole("tab", { name: "Keyboard" })).toHaveAttribute("aria-selected", "true")
    expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).toBeNull()

    // And back to the list: its opener went with Settings, so closing it returns focus to the toolbar's Settings button.
    await user.click(within(again).getByRole("button", { name: "Keyboard shortcuts" }))
    expect(await screen.findByRole("dialog", { name: "Keyboard shortcuts" })).toBeInTheDocument()
    expect(screen.queryByRole("dialog", { name: "Settings" })).toBeNull()
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).toBeNull())
    expect(within(features).getByRole("button", { name: "Settings" })).toHaveFocus()
  })

  it("leaves focus on the page after the shortcuts list opened by key closes, so Space still plays", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await screen.findByRole("toolbar", { name: "Map features" })
    ;(document.activeElement as HTMLElement | null)?.blur()
    await user.keyboard("?")
    expect(await screen.findByRole("dialog", { name: "Keyboard shortcuts" })).toBeInTheDocument()
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).toBeNull())
    // Give Radix's focus return (on a timer) its turn before checking where focus went.
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.getByRole("button", { name: "Settings" })).not.toHaveFocus()
    await user.keyboard(" ")
    expect(await screen.findByRole("button", { name: "Pause" })).toBeInTheDocument()
    expect(screen.queryByRole("dialog", { name: "Settings" })).toBeNull()
  })

  it("Ctrl-click adds aircraft to the separation selection without changing the card; Esc in the window clears it", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: /^SAS123/ }))
    await screen.findByRole("region", { name: "Details for SAS123" })
    await user.keyboard("{Control>}")
    await user.click(screen.getByRole("button", { name: /^DLH9AB/ }))
    await user.keyboard("{/Control}")
    const win = await screen.findByRole("dialog", { name: "Separation" })
    expect(within(win).getByRole("button", { name: "Remove SAS123" })).toBeInTheDocument()
    expect(within(win).getByRole("button", { name: "Remove DLH9AB" })).toBeInTheDocument()
    expect(screen.getByRole("region", { name: "Details for SAS123" })).toBeInTheDocument()
    expect(document.querySelectorAll('[data-separation="true"]')).toHaveLength(2)
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Separation" })).toBeNull())
    expect(document.querySelectorAll('[data-separation="true"]')).toHaveLength(0)
  })

  it("Esc clears the separation set first, then the single selection; the card button adds and removes", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: /^SAS123/ }))
    const card = await screen.findByRole("region", { name: "Details for SAS123" })
    await user.click(within(card).getByRole("button", { name: "Add to separation" }))
    expect(document.querySelectorAll('[data-separation="true"]')).toHaveLength(1)
    expect(within(card).getByRole("button", { name: "Remove from separation" })).toBeInTheDocument()
    await user.click(within(card).getByRole("button", { name: "Remove from separation" }))
    expect(document.querySelectorAll('[data-separation="true"]')).toHaveLength(0)
    await user.click(within(card).getByRole("button", { name: "Add to separation" }))
    await user.keyboard("{Escape}")
    expect(document.querySelectorAll('[data-separation="true"]')).toHaveLength(0)
    expect(screen.getByRole("region", { name: "Details for SAS123" })).toBeInTheDocument()
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("region", { name: "Details for SAS123" })).toBeNull())
  })

  it("keeps the session open and explains a storage quota failure, with retry", async () => {
    const user = userEvent.setup()
    store.saveError = new DOMException("full", "QuotaExceededError")
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    expect(await screen.findByText("Not saved: storage is full")).toBeInTheDocument()
    expect(screen.getByText(/stays open/)).toBeInTheDocument()
    // Signing in would leave the page and lose it, so the browser asks first.
    const leaves = () => window.dispatchEvent(new Event("beforeunload", { cancelable: true }))
    expect(leaves()).toBe(false)
    store.saveError = null
    await user.click(screen.getByRole("button", { name: "Retry saving" }))
    await waitFor(() => expect(store.sessions.has("sess-1")).toBe(true))
    await waitFor(() => expect(screen.queryByText("Not saved: storage is full")).toBeNull())
    expect(leaves()).toBe(true)
  })

  it("opens a saved session from the library and deletes only after confirmation", async () => {
    const user = userEvent.setup()
    const saved = makeSession({ id: "old", name: "earlier_log" })
    store.sessions.set("old", saved)
    renderApp()
    const open = await screen.findByRole("button", { name: "Open earlier_log" })
    await user.click(open)
    expect(await screen.findByText(/aircraft at/)).toBeInTheDocument()

    await openLibrary(user)
    await user.click(screen.getByRole("button", { name: "Delete earlier_log" }))
    const dialog = await screen.findByRole("alertdialog")
    await user.click(within(dialog).getByRole("button", { name: "Keep it" }))
    expect(store.sessions.has("old")).toBe(true)

    await user.click(screen.getByRole("button", { name: "Delete earlier_log" }))
    await user.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Delete session" }))
    await waitFor(() => expect(store.sessions.has("old")).toBe(false))
    expect(await within(screen.getByRole("dialog", { name: "Library" })).findByText("No saved sessions yet")).toBeInTheDocument()
  })

  it("surfaces a session that vanished from storage", async () => {
    const user = userEvent.setup()
    const saved: SessionSummary = summaryOf(makeSession({ id: "ghost", name: "ghost_log" }))
    store.sessions.set("ghost", saved)
    renderApp()
    const open = await screen.findByRole("button", { name: "Open ghost_log" })
    store.sessions.delete("ghost") // deleted in another tab between list and open
    await user.click(open)
    expect(await screen.findByText(/no longer exists/)).toBeInTheDocument()
  })

  it("space toggles playback; typing in search does not", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await screen.findByText(/aircraft at/)
    await user.click(document.body)
    await user.keyboard(" ")
    expect(await screen.findByRole("button", { name: "Pause" })).toBeInTheDocument()
    await user.keyboard(" ")
    expect(await screen.findByRole("button", { name: "Play" })).toBeInTheDocument()

    await user.click(screen.getByLabelText("Search callsign"))
    await user.keyboard("  ")
    expect(screen.getByRole("button", { name: "Play" })).toBeInTheDocument() // still paused
  })

  describe("drag and drop", () => {
    const dropEvent = (files: File[]) => ({ dataTransfer: { files, types: ["Files"], dropEffect: "none" } })

    it("always prevents the browser default and imports a dropped .txt from anywhere", async () => {
      importRecording.mockResolvedValueOnce(makeSession())
      renderApp()
      const over = new Event("dragover", { bubbles: true, cancelable: true })
      document.body.dispatchEvent(over)
      expect(over.defaultPrevented).toBe(true)

      fireEvent.dragEnter(document.body, dropEvent([]))
      expect(await screen.findByTestId("drop-overlay")).toBeInTheDocument()
      fireEvent.drop(document.body, dropEvent([file()]))
      await waitFor(() => expect(importRecording).toHaveBeenCalledTimes(1))
      await waitFor(() => expect(store.sessions.has("sess-1")).toBe(true))
      expect(screen.queryByTestId("drop-overlay")).toBeNull()
    })

    it("rejects a dropped non-text file without importing, and still cancels navigation", async () => {
      renderApp()
      const drop = new Event("drop", { bubbles: true, cancelable: true }) as Event & { dataTransfer?: unknown }
      drop.dataTransfer = { files: [new File(["x"], "photo.png", { type: "image/png" })], types: ["Files"] }
      document.body.dispatchEvent(drop)
      expect(drop.defaultPrevented).toBe(true)
      expect(importRecording).not.toHaveBeenCalled()
      expect(toast.error).toHaveBeenCalled()
    })
  })

  it("lets a new file be picked right after Cancel", async () => {
    const user = userEvent.setup()
    importRecording.mockImplementationOnce(
      (_f: File, _p: unknown, signal: AbortSignal) =>
        new Promise((_res, rej) => signal.addEventListener("abort", () => rej(new DOMException("aborted", "AbortError")))),
    )
    importRecording.mockResolvedValueOnce(makeSession())
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: /Cancel/ }))
    await chooseFile(user)
    await waitFor(() => expect(importRecording).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(store.sessions.has("sess-1")).toBe(true))
  })

  it("does not yank the user away when an import finishes after they opened another session", async () => {
    const user = userEvent.setup()
    store.sessions.set("old", makeSession({ id: "old", name: "earlier_log" }))
    let finish!: (s: Session) => void
    importRecording.mockImplementationOnce(() => new Promise((res) => (finish = res)))
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: "Open earlier_log" }))
    await screen.findByTitle("earlier_log")
    finish(makeSession({ id: "new", name: "imported_log" }))
    await waitFor(() => expect(store.sessions.has("new")).toBe(true))
    await waitFor(() => expect(toast.success).toHaveBeenCalled())
    const [message, opts] = toast.success.mock.calls.at(-1)!
    expect(message).toMatch(/imported_log/)
    expect(screen.getByTitle("earlier_log")).toBeInTheDocument()
    expect(screen.queryByTitle("imported_log")).toBeNull()
    ;(opts as { action: { onClick: () => void } }).action.onClick()
    expect(await screen.findByTitle("imported_log")).toBeInTheDocument()
  })

  it("says an import is not saved when it is opened after its save failed in the background", async () => {
    const user = userEvent.setup()
    store.sessions.set("old", makeSession({ id: "old", name: "earlier_log" }))
    let finish!: (s: Session) => void
    importRecording.mockImplementationOnce(() => new Promise((res) => (finish = res)))
    renderApp()
    await chooseFile(user)
    await user.click(await screen.findByRole("button", { name: "Open earlier_log" }))
    await screen.findByTitle("earlier_log")
    store.saveError = new DOMException("full", "QuotaExceededError")
    finish(makeSession({ id: "new", name: "imported_log" }))
    await waitFor(() => expect(toast.error).toHaveBeenCalled())
    const [, opts] = toast.error.mock.calls.at(-1)!
    act(() => (opts as { action: { onClick: () => void } }).action.onClick())
    expect(await screen.findByText("Not saved: storage is full")).toBeInTheDocument()
    expect(window.dispatchEvent(new Event("beforeunload", { cancelable: true }))).toBe(false)
  })

  it("reopens the session that was open last time, and forgets it once deleted", async () => {
    const user = userEvent.setup()
    store.sessions.set("older", makeSession({ id: "older", name: "older_log" }))
    store.sessions.set("last", makeSession({ id: "last", name: "last_log" }))
    localStorage.setItem(LAST_SESSION_KEY, "last")
    const first = renderApp()
    expect(await screen.findByTitle("last_log")).toBeInTheDocument()
    expect(screen.queryByTestId("map-empty-state")).toBeNull()
    await openLibrary(user)
    await user.click(screen.getByRole("button", { name: "Delete last_log" }))
    await user.click(await screen.findByRole("button", { name: "Delete session" }))
    await waitFor(() => expect(localStorage.getItem(LAST_SESSION_KEY)).toBeNull())
    first.unmount()

    renderApp()
    expect(await screen.findByRole("button", { name: "Open older_log" })).toBeInTheDocument()
    expect(screen.getByTestId("map-empty-state")).toBeInTheDocument()
  })

  it("continues at the playhead and speed where the session was left, after a reload", async () => {
    store.sessions.set("last", makeSession({ id: "last", name: "last_log" }))
    localStorage.setItem(LAST_SESSION_KEY, "last")
    const first = renderApp()
    await screen.findByTitle("last_log")
    expect(engine().time).toBe(1000) // a session that was never left opens at its first report
    act(() => {
      engine().seek(1500)
      engine().setSpeed(25)
    })
    // A refresh leaves no time for anything asynchronous: the position is written while the page goes away.
    window.dispatchEvent(new Event("pagehide"))
    expect(loadResume("last", RANGE)).toEqual({ time: 1500 })
    first.unmount()

    renderApp()
    await screen.findByTitle("last_log")
    expect(engine().time).toBe(1500)
    expect(engine().getSnapshot()).toMatchObject({ speed: 25, playing: false })
    expect(screen.getByTestId("current-time")).toHaveTextContent("00:25:00")
    expect(screen.getByRole("radio", { name: "25x speed" })).toHaveAttribute("aria-checked", "true")
  })

  it("opens each saved session where it was left, and forgets the position of a deleted one", async () => {
    const user = userEvent.setup()
    store.sessions.set("one", makeSession({ id: "one", name: "one_log" }))
    store.sessions.set("two", makeSession({ id: "two", name: "two_log" }))
    localStorage.setItem(LAST_SESSION_KEY, "one")
    renderApp()
    await screen.findByTitle("one_log")
    act(() => engine().seek(1700))

    // Opening another session writes where this one was left; the other opens at its own start.
    await openLibrary(user)
    await user.click(screen.getByRole("button", { name: "Open two_log" }))
    await screen.findByTitle("two_log")
    expect(loadResume("one", RANGE)).toEqual({ time: 1700 })
    expect(engine().time).toBe(1000)
    act(() => engine().seek(1200))

    await openLibrary(user)
    await user.click(screen.getByRole("button", { name: "Open one_log" }))
    await screen.findByTitle("one_log")
    expect(engine().time).toBe(1700)
    expect(loadResume("two", RANGE)).toEqual({ time: 1200 })

    await openLibrary(user)
    await user.click(screen.getByRole("button", { name: "Delete one_log" }))
    await user.click(await screen.findByRole("button", { name: "Delete session" }))
    await waitFor(() => expect(loadResume("one", RANGE)).toBeNull())
    // The deleted session is still on screen, but it can no longer be opened: nothing is written back for it.
    act(() => engine().seek(1800))
    window.dispatchEvent(new Event("pagehide"))
    expect(loadResume("one", RANGE)).toBeNull()
    expect(loadResume("two", RANGE)).toEqual({ time: 1200 })
  })

  it("remembers a newly imported session as the one to reopen", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValue(makeSession({ id: "fresh", name: "fresh_log" }))
    renderApp()
    await chooseFile(user)
    await waitFor(() => expect(localStorage.getItem(LAST_SESSION_KEY)).toBe("fresh"))
  })

  it("the empty-state panel on the map opens the recording file picker, and lists recent recordings", async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, "click")
    try {
      const user = userEvent.setup()
      renderApp()
      const empty = await screen.findByTestId("map-empty-state")
      click.mockClear()
      await user.click(within(empty).getByRole("button", { name: /Choose file/ }))
      await waitFor(() => expect(click.mock.contexts.some((el) => (el as HTMLInputElement).type === "file")).toBe(true))
    } finally {
      click.mockRestore()
    }
  })

  it("switches to the final approach view and back, keeping the map mounted underneath", async () => {
    const user = userEvent.setup()
    importRecording.mockResolvedValue(makeSession())
    renderApp()
    // Nothing to look at another way until a recording is open.
    expect(screen.queryByTestId("view-switch")).toBeNull()
    await user.keyboard("v")
    expect(screen.queryByTestId("final-approach-empty")).toBeNull()

    await chooseFile(user)
    expect(await screen.findByRole("radio", { name: "Map" })).toBeChecked()
    await user.click(screen.getByRole("radio", { name: "Final approach" }))
    // No sector is attached in this test: the view says what it needs instead of drawing a runway it does not know.
    expect(await screen.findByTestId("final-approach-empty")).toHaveTextContent("No sector attached")
    expect(screen.getByTestId("map")).toBeInTheDocument()
    expect(screen.getByTestId("map-layer")).toHaveClass("invisible")
    expect(screen.queryByRole("button", { name: "Zoom in" })).toBeNull()
    await user.click(screen.getByRole("button", { name: "Open library" }))
    expect(await screen.findByRole("dialog", { name: "Library" })).toBeInTheDocument()
    await user.keyboard("{Escape}")
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Library" })).toBeNull())

    // V cycles on to the statistics, then back to the map.
    await user.click(document.body)
    await user.keyboard("v")
    expect(await screen.findByTestId("statistics-view")).toBeInTheDocument()
    expect(screen.getByRole("radio", { name: "Statistics" })).toBeChecked()
    expect(screen.queryByTestId("final-approach-empty")).toBeNull()
    // The occupancy window button belongs to the map and final approach views, and the statistics draw nothing to layer.
    expect(screen.queryByTestId("occupancy-button")).toBeNull()
    expect(screen.queryByRole("button", { name: "Layers" })).toBeNull()
    expect(screen.getByTestId("map-layer")).toHaveClass("invisible")
    await user.click(document.body)
    await user.keyboard("v")
    await waitFor(() => expect(screen.queryByTestId("statistics-view")).toBeNull())
    expect(screen.getByRole("radio", { name: "Map" })).toBeChecked()
    expect(screen.getByTestId("map-layer")).not.toHaveClass("invisible")
    expect(screen.getByTestId("occupancy-button")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Zoom in" })).toBeInTheDocument()

    // The occupancy window opens the statistics view and hands focus to its position picker, or to the view
    // while the picker waits for the result; never to another control further down.
    await user.click(screen.getByTestId("occupancy-button"))
    await user.click(within(screen.getByRole("dialog", { name: "Occupancy" })).getByRole("button", { name: "Open in Statistics view" }))
    const stats = await screen.findByTestId("statistics-view")
    const picker = within(stats).getByRole("combobox", { name: "Position" })
    // This recording has no controller positions, so the picker stays disabled and the view takes focus.
    expect(picker).toBeDisabled()
    await waitFor(() => expect(stats).toHaveFocus())
    expect(screen.queryByRole("dialog", { name: "Occupancy" })).toBeNull()
  })

  it("asks for persistent storage once, after the first successful save", async () => {
    const user = userEvent.setup()
    const persist = vi.fn(async () => true)
    Object.defineProperty(navigator, "storage", {
      configurable: true,
      value: { persist, persisted: async () => false, estimate: async () => ({ usage: 1, quota: 100 }) },
    })
    try {
      importRecording.mockResolvedValue(makeSession())
      renderApp()
      await chooseFile(user)
      await waitFor(() => expect(persist).toHaveBeenCalledTimes(1))
      await openLibrary(user)
      await chooseFile(user)
      await waitFor(() => expect(importRecording).toHaveBeenCalledTimes(2))
      expect(persist).toHaveBeenCalledTimes(1)
    } finally {
      Object.defineProperty(navigator, "storage", { configurable: true, value: undefined })
    }
  })
})
