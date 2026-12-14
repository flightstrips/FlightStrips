import { render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { makeSession } from "@/test/fixtures"
import { detail, manifest, SESSION_ID } from "@/test/capture-fixtures"
import { CaptureLibrary } from "./CaptureLibrary"
import { FakeBridge } from "./fake-bridge"
import { captureCacheId, type CapturePlayback, type RadarDeps } from "./capture-playback"
import { useCaptureLibrary } from "./use-capture-library"

// userEvent and dialogs: close to the 5 s default under parallel load. A longer limit changes no assertion.
vi.setConfig({ testTimeout: 30_000 })

const storage = vi.hoisted(() => ({ deleted: [] as string[] }))
vi.mock("@/core/storage", () => ({
  listSessions: vi.fn(async () => []),
  saveSession: vi.fn(async () => {}),
  loadSession: vi.fn(async () => undefined),
  deleteSession: vi.fn(async (id: string) => void storage.deleted.push(id)),
}))
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

const deps = (): RadarDeps => ({
  loadCached: vi.fn(async () => undefined),
  saveCached: vi.fn(async () => {}),
  fetchFile: vi.fn(async () => new File(["x"], "euroscope.txt")),
  importFile: vi.fn(async () => makeSession({ id: "parsed", startTime: 1000, endTime: 1100 })),
})

function Harness({ bridge, radar, onOpen }: { bridge: FakeBridge; radar: RadarDeps; onOpen: (p: CapturePlayback) => void }) {
  const library = useCaptureLibrary(bridge, radar)
  return <CaptureLibrary library={library} activeSessionId={null} onOpen={onOpen} onDeleted={() => {}} />
}

const OTHER = "11111111-1111-4111-8111-111111111111"

beforeEach(() => {
  storage.deleted.length = 0
})

describe("CaptureLibrary", () => {
  it("lists recordings with availability, status and gap information", async () => {
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest() }))
    bridge.sessions.set(OTHER, detail({ manifest: manifest({ sessionId: OTHER, status: "recoverable", startedAtUtc: "2026-12-02T10:00:00Z", radar: { state: "attached", path: "radar/euroscope.txt", alignment: null }, diagnostics: { events: "diagnostics/events.jsonl", gapCount: 2, recovered: false, notes: [] } }) }))
    render(<Harness bridge={bridge} radar={deps()} onOpen={() => {}} />)
    const items = await screen.findAllByTestId("capture-item")
    expect(items).toHaveLength(2)
    const complete = items.find((i) => i.textContent?.includes("Awaiting log"))!
    expect(complete).toHaveTextContent("RX")
    expect(complete).toHaveTextContent("TX")
    const recoverable = items.find((i) => i.textContent?.includes("Recoverable"))!
    expect(recoverable).toHaveTextContent("Radar not aligned")
    expect(recoverable).toHaveTextContent("2 gaps")
    expect(within(recoverable).getByRole("button", { name: "Recover" })).toBeInTheDocument()
  })

  it("recovers a recoverable recording through native", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest({ status: "recoverable" }) }))
    render(<Harness bridge={bridge} radar={deps()} onOpen={() => {}} />)
    await user.click(await screen.findByRole("button", { name: "Recover" }))
    await waitFor(() => expect(bridge.called("recoverSession")).toHaveLength(1))
    expect(await screen.findByText("Partial")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Recover" })).toBeNull()
  })

  it("delete needs confirmation; cancelling touches nothing", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail())
    render(<Harness bridge={bridge} radar={deps()} onOpen={() => {}} />)
    await user.click(await screen.findByRole("button", { name: /^Delete EKCH_APP/ }))
    await user.click(await screen.findByRole("button", { name: "Keep it" }))
    expect(bridge.called("deleteSession")).toHaveLength(0)
    expect(storage.deleted).toEqual([])
  })

  it("delete removes the native data and then the cached radar", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail())
    render(<Harness bridge={bridge} radar={deps()} onOpen={() => {}} />)
    await user.click(await screen.findByRole("button", { name: /^Delete EKCH_APP/ }))
    await user.click(await screen.findByRole("button", { name: "Delete recording" }))
    await waitFor(() => expect(bridge.called("deleteSession")).toHaveLength(1))
    await waitFor(() => expect(storage.deleted).toEqual([captureCacheId(SESSION_ID)]))
    await waitFor(() => expect(screen.queryByTestId("capture-item")).toBeNull())
  })

  it("keeps the cached radar and shows the error when native refuses the delete", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail())
    bridge.failNext("deleteSession", "invalid-state", "This recording is in use.")
    render(<Harness bridge={bridge} radar={deps()} onOpen={() => {}} />)
    await user.click(await screen.findByRole("button", { name: /^Delete EKCH_APP/ }))
    await user.click(await screen.findByRole("button", { name: "Delete recording" }))
    expect(await screen.findByText("This recording is in use.")).toBeInTheDocument()
    expect(storage.deleted).toEqual([])
    expect(screen.getByTestId("capture-item")).toBeInTheDocument()
  })

  it("attaching a log drops the stale cached radar, then opens the session for alignment", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail())
    bridge.nextAttach = { text: "new log" }
    const onOpen = vi.fn()
    const radar = deps()
    render(<Harness bridge={bridge} radar={radar} onOpen={onOpen} />)
    await user.click(await screen.findByRole("button", { name: "Attach log…" }))
    await waitFor(() => expect(onOpen).toHaveBeenCalledTimes(1))
    const playback = onOpen.mock.calls[0][0] as CapturePlayback
    expect(playback.radarStatus).toBe("needs-alignment")
    expect(storage.deleted).toEqual([captureCacheId(SESSION_ID)])
    expect(radar.fetchFile).toHaveBeenCalledWith(expect.stringContaining("radar/euroscope.txt"), expect.anything())
  })

  it("a cancelled attach dialog changes nothing", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail())
    const onOpen = vi.fn()
    render(<Harness bridge={bridge} radar={deps()} onOpen={onOpen} />)
    await user.click(await screen.findByRole("button", { name: "Attach log…" }))
    await waitFor(() => expect(bridge.called("attachRadarLog")).toHaveLength(1))
    expect(onOpen).not.toHaveBeenCalled()
    expect(storage.deleted).toEqual([])
  })

  it("exports through native and imports a package, dropping any older cache under that id", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail())
    bridge.importPackage = async () => {
      bridge.calls.push({ name: "importPackage", args: [] })
      bridge.sessions.set(OTHER, detail({ manifest: manifest({ sessionId: OTHER }) }))
      return (await bridge.listSessions()).find((e) => e.sessionId === OTHER)!
    }
    const onOpen = vi.fn()
    render(<Harness bridge={bridge} radar={deps()} onOpen={onOpen} />)
    await user.click(await screen.findByRole("button", { name: "Export…" }))
    await waitFor(() => expect(bridge.called("exportSession")).toHaveLength(1))
    await user.click(screen.getByRole("button", { name: "Import package…" }))
    await waitFor(() => expect(onOpen).toHaveBeenCalledTimes(1))
    expect((onOpen.mock.calls[0][0] as CapturePlayback).sessionId).toBe(OTHER)
    expect(storage.deleted).toEqual([captureCacheId(OTHER)])
  })

  it("disables Attach log and Export for a crashed recording until it is recovered, and says why", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.sessions.set(SESSION_ID, detail({ manifest: manifest({ status: "recoverable" }) }))
    render(<Harness bridge={bridge} radar={deps()} onOpen={() => {}} />)
    const item = await screen.findByTestId("capture-item")
    const attach = within(item).getByRole("button", { name: "Attach log…" })
    const exp = within(item).getByRole("button", { name: "Export…" })
    expect(attach).toBeDisabled()
    expect(exp).toBeDisabled()
    expect(item).toHaveTextContent(/Recover it first/)
    expect(attach).toHaveAccessibleDescription(/Recover it first/)
    expect(within(item).getByRole("button", { name: "Recover" })).toBeEnabled()
    expect(within(item).getByRole("button", { name: /^Delete/ })).toBeEnabled()
    await user.click(attach)
    await user.click(exp)
    expect(bridge.called("attachRadarLog")).toHaveLength(0)
    expect(bridge.called("exportSession")).toHaveLength(0)

    // Recovered: both work again and the explanation is gone.
    await user.click(within(item).getByRole("button", { name: "Recover" }))
    await waitFor(() => expect(screen.getByRole("button", { name: "Attach log…" })).toBeEnabled())
    expect(screen.getByRole("button", { name: "Export…" })).toBeEnabled()
    expect(screen.queryByText(/Recover it first/)).toBeNull()
  })

  it("lists nothing and shows the empty hint when there are no recordings", async () => {
    render(<Harness bridge={new FakeBridge()} radar={deps()} onOpen={() => {}} />)
    expect(await screen.findByText(/No recordings yet/)).toBeInTheDocument()
  })
})
