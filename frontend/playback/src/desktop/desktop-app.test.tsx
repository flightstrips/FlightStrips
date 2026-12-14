import { Profiler } from "react"
import { act, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { Session } from "@/lib/core-types"
import { TooltipProvider } from "@/components/ui/tooltip"
import { alignment, detail, manifest, SESSION_ID } from "@/test/capture-fixtures"
import { makeSession } from "@/test/fixtures"

// The real map needs WebGL; everything around it is exercised for real.
vi.mock("@/components/LazyMap", () => ({ LazyMap: () => <div data-testid="map" /> }))
vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

const store = vi.hoisted(() => ({ sessions: new Map<string, unknown>() }))
vi.mock("@/core/storage", () => ({
  listSessions: vi.fn(async () => [...store.sessions.values()].map((s) => ({ ...(s as object), tracks: undefined }))),
  saveSession: vi.fn(async (s: Session) => void store.sessions.set(s.id, s)),
  loadSession: vi.fn(async (id: string) => store.sessions.get(id)),
  deleteSession: vi.fn(async (id: string) => void store.sessions.delete(id)),
}))

// No AudioContext in jsdom: the real scheduler runs against the deterministic fake backend.
vi.mock("@/audio/web-audio-backend", async () => {
  const { FakeBackend, FakeWorld } = await import("@/test/audio-fakes")
  return { WebAudioBackend: class extends FakeBackend { constructor() { super(new FakeWorld()) } } }
})

// Proves the browser never loads the Tauri implementation: importing this module flips the flag.
const tauriLoaded = vi.hoisted(() => ({ value: false }))
vi.mock("@/desktop/tauri-bridge", () => {
  tauriLoaded.value = true
  return { createTauriBridge: () => Promise.reject(new Error("must not be loaded in these tests")) }
})

import { WELCOME_KEY } from "@/lib/welcome"
import App from "@/App"
import { setBridgeForTests } from "./bridge"
import { FakeBridge, idleStatus } from "./fake-bridge"

// The whole App is rendered here; under parallel load this runs close to the 5 s default. A longer limit changes no assertion.
vi.setConfig({ testTimeout: 30_000 })

const renderApp = () =>
  render(
    <TooltipProvider>
      <App />
    </TooltipProvider>,
  )

async function openLibrary(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole("button", { name: /^Library,/ }))
  return await screen.findByRole("dialog", { name: "Library" })
}

beforeEach(() => {
  store.sessions.clear()
  tauriLoaded.value = false
  localStorage.clear()
  localStorage.setItem(WELCOME_KEY, "1")
  window.matchMedia = ((q: string) => ({ matches: true, media: q, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia
})

afterEach(() => {
  setBridgeForTests(null)
  delete (window as unknown as Record<string, unknown>).__TAURI_INTERNALS__
})

describe("browser edition", () => {
  it("renders no capture UI, no recording status and makes no native calls", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByTestId("map-empty-state")
    expect(screen.queryByTestId("record-button")).toBeNull()
    expect(screen.queryByRole("button", { name: /^Record$/ })).toBeNull()
    expect(screen.queryByTestId("recording-indicator")).toBeNull()
    expect(screen.queryByTestId("quit-dialog")).toBeNull()
    expect(screen.queryByTestId("timeline-lanes")).toBeNull()
    const library = await openLibrary(user)
    expect(within(library).queryByTestId("capture-library")).toBeNull()
    expect(within(library).queryByText(/Recorded on this computer/)).toBeNull()
    // The Tauri implementation module was never requested.
    expect(tauriLoaded.value).toBe(false)
  })
})

describe("desktop edition (against the in-memory fake bridge)", () => {
  it("shows Record, lists desktop recordings, and opens one with no log on capture time with the audio UI", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest() }))
    setBridgeForTests(bridge)
    renderApp()

    expect(await screen.findByTestId("start-record")).toBeInTheDocument()
    const library = await openLibrary(user)
    const item = await within(library).findByTestId("capture-item")
    expect(item).toHaveTextContent(/Awaiting log/)
    await user.click(within(item).getByRole("button", { name: /^Open EKCH_APP/ }))

    // The session opens on capture time [0, duration] and says the log is awaiting attachment.
    const notice = await screen.findByTestId("capture-notice")
    expect(notice).toHaveAttribute("data-radar", "awaiting-log")
    expect(notice).toHaveTextContent(/awaiting/i)
    const viewer = (window as unknown as { __viewer: { engine: { getSnapshot: () => { start: number; end: number } } } }).__viewer
    expect(viewer.engine.getSnapshot()).toMatchObject({ start: 0, end: 180 })
    expect(await screen.findByTestId("timeline-lanes")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /Transmissions/ })).toBeInTheDocument()
    // The recording's parsed-radar cache id never appears in the browser's own list.
    expect(store.sessions.size).toBe(0)
  })

  it("lists desktop recordings only in the desktop section and removes them natively and from the radar cache on delete", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest() }))
    store.sessions.set(`capture:${SESSION_ID}`, { id: `capture:${SESSION_ID}`, name: "cache", importedAt: 1, startTime: 0, endTime: 1, aircraftCount: 0 })
    setBridgeForTests(bridge)
    renderApp()
    const library = await openLibrary(user)
    // The cached radar is not a browser import: the browser list stays empty.
    expect(await within(library).findByText("No saved sessions yet")).toBeInTheDocument()
    await user.click(await within(library).findByRole("button", { name: /^Delete EKCH_APP/ }))
    await user.click(await screen.findByRole("button", { name: "Delete recording" }))
    await waitFor(() => expect(bridge.called("deleteSession")).toHaveLength(1))
    await waitFor(() => expect(store.sessions.has(`capture:${SESSION_ID}`)).toBe(false))
  })

  it("does not re-render the app for recorder status events while nothing is being recorded", async () => {
    const bridge = new FakeBridge()
    // Native keeps emitting at 5 Hz in completed and failed until the next preflight.
    bridge.setStatus(idleStatus({ state: "completed" }))
    setBridgeForTests(bridge)
    let commits = 0
    render(
      <Profiler id="app" onRender={() => void commits++}>
        <TooltipProvider>
          <App />
        </TooltipProvider>
      </Profiler>,
    )
    await screen.findByTestId("desktop-start")
    await waitFor(() => expect(bridge.called("listSessions").length).toBeGreaterThan(0))
    await act(async () => {
      await new Promise((r) => setTimeout(r, 150)) // let the initial loads settle
    })
    const settled = commits
    expect(settled).toBeGreaterThan(0) // the profiler is really counting
    act(() => {
      for (let i = 0; i < 50; i++) bridge.setStatus({ elapsedMs: i * 200 })
    })
    expect(commits).toBe(settled) // 50 events: not one commit anywhere in the tree
  })

  it("a fine offset change moves the engine range with the audio, keeps playing in place, and is saved once natively", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    // The log starts 20 s into the recording: the audio spans engine 980..1160 and the radar 1000..1100.
    const a = alignment({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 20_000 })
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: a } }) }))
    store.sessions.set(`capture:${SESSION_ID}`, makeSession({ id: `capture:${SESSION_ID}`, startTime: 1000, endTime: 1100 }))
    setBridgeForTests(bridge)
    renderApp()
    const library = await openLibrary(user)
    await user.click(await within(library).findByRole("button", { name: /^Open EKCH_APP/ }))
    const notice = await screen.findByTestId("capture-notice")
    await waitFor(() => expect(notice).toHaveAttribute("data-radar", "aligned"))
    const engine = (window as unknown as { __viewer: { engine: { getSnapshot: () => { start: number; end: number }; time: number } } }).__viewer.engine
    expect(engine.getSnapshot()).toMatchObject({ start: 980, end: 1160 })
    const at = engine.time

    // Radar +5 s later against the audio: the audio now spans 975..1155 on the radar clock. Its first 5 s must stay reachable.
    await user.click(within(notice).getByRole("button", { name: "Adjust radar offset" }))
    await user.click(await screen.findByRole("button", { name: "+5 s" }))
    expect(engine.getSnapshot()).toMatchObject({ start: 975, end: 1155 }) // the radar log ends at 1100, the audio at 1155
    await waitFor(() => expect(bridge.called("setRadarAlignment")).toHaveLength(1), { timeout: 3000 })
    expect(bridge.called("setRadarAlignment")[0].args[1]).toMatchObject({ manualOffsetMs: 5000, firstLogTimeCaptureOffsetMs: 25_000 })
    expect(engine.time).toBe(at) // the playhead did not move
  })

  it("opens a desktop recording where it was left, on the timeline it was left on", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    const a = alignment({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 20_000 })
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: a } }) }))
    store.sessions.set(`capture:${SESSION_ID}`, makeSession({ id: `capture:${SESSION_ID}`, startTime: 1000, endTime: 1100 }))
    setBridgeForTests(bridge)
    type Engine = { getSnapshot: () => { start: number; end: number }; time: number; seek: (t: number) => void }
    const engine = () => (window as unknown as { __viewer: { engine: Engine } }).__viewer.engine
    const open = async () => {
      const library = await openLibrary(user)
      await user.click(await within(library).findByRole("button", { name: /^Open EKCH_APP/ }))
      await waitFor(async () => expect(await screen.findByTestId("capture-notice")).toHaveAttribute("data-radar", "aligned"))
    }

    const first = renderApp()
    await open()
    expect(engine().getSnapshot()).toMatchObject({ start: 980, end: 1160 })
    expect(engine().time).toBe(1000) // never left: the first report
    act(() => engine().seek(1050))
    window.dispatchEvent(new Event("pagehide"))
    first.unmount()

    const second = renderApp()
    await open()
    expect(engine().time).toBe(1050)
    window.dispatchEvent(new Event("pagehide"))
    second.unmount()

    // The log now lies 5 s later against the audio: another timeline (975..1155), so the old position does not apply.
    const moved = alignment({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 25_000 })
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: moved } }) }))
    renderApp()
    await open()
    expect(engine().getSnapshot()).toMatchObject({ start: 975, end: 1155 })
    expect(engine().time).toBe(1000)
  })

  it("keeps recording usable when native reports a crashed session, and points to the Library to recover it", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest({ status: "recoverable" }) }))
    bridge.setStatus(idleStatus({ state: "recoverable" }))
    setBridgeForTests(bridge)
    renderApp()
    await user.click(await screen.findByTestId("start-record"))
    const panel = await screen.findByTestId("record-panel")
    expect(await within(panel).findByTestId("record-steps")).toBeInTheDocument()
    const notice = await within(panel).findByTestId("recoverable-notice")
    await user.click(within(notice).getByRole("button", { name: "Open Library" }))
    const library = await screen.findByRole("dialog", { name: "Library" })
    expect(within(library).getByRole("button", { name: "Recover" })).toBeEnabled()
    expect(within(library).getByRole("button", { name: "Attach log…" })).toBeDisabled()
  })

  it("starts on Record or Play back instead of the browser panel, and walks Play back to an opened recording", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest() }))
    localStorage.clear() // a first launch: the browser welcome must not appear in the desktop shell
    setBridgeForTests(bridge)
    renderApp()
    const start = await screen.findByTestId("desktop-start")
    expect(screen.queryByTestId("map-empty-state")).toBeNull()
    expect(screen.queryByTestId("welcome-dialog")).toBeNull()
    expect(screen.queryByTestId("record-button")).toBeNull() // Record lives on the start screen until a session is open

    await user.click(within(start).getByTestId("start-playback"))
    expect(start).toHaveAttribute("data-mode", "playback")
    expect(within(start).getByRole("list", { name: "Steps" })).toHaveTextContent(/Choose a recording.*Line up radar and audio.*Play/)
    expect(within(start).getByRole("button", { name: /Import package/ })).toBeInTheDocument()
    await user.click(await within(start).findByRole("button", { name: /^Open EKCH_APP/ }))

    expect(await screen.findByTestId("capture-notice")).toHaveAttribute("data-radar", "awaiting-log")
    expect(screen.queryByTestId("desktop-start")).toBeNull()
    expect(screen.getByTestId("record-button")).toBeInTheDocument()
  })

  it("Record on the start screen opens the guided recorder, and Back returns from Play back", async () => {
    const user = userEvent.setup()
    setBridgeForTests(new FakeBridge())
    renderApp()
    const start = await screen.findByTestId("desktop-start")
    await user.click(within(start).getByTestId("start-playback"))
    await user.click(within(start).getByRole("button", { name: "Back" }))
    expect(start).toHaveAttribute("data-mode", "choose")
    await user.click(within(start).getByTestId("start-record"))
    const panel = await screen.findByTestId("record-panel")
    expect(within(within(panel).getByTestId("record-steps")).getByRole("button", { name: /TrackAudio/ })).toHaveAttribute("aria-current", "step")
  })
})
