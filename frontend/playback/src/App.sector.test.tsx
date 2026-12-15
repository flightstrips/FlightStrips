import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { classifyDrop } from "@/hooks/use-file-drop"
import type { Session } from "@/lib/core-types"
import { makeSession } from "@/test/fixtures"
import { makeSector, resetSectorApi, sectorApiMock, summaryOfSector } from "@/test/sector-mock"

vi.mock("@/components/LazyMap", () => ({ LazyMap: () => <div data-testid="map" /> }))
vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)

const store = vi.hoisted(() => ({ sessions: new Map<string, unknown>() }))
vi.mock("@/core/storage", () => ({
  listSessions: vi.fn(async () => [...store.sessions.values()].map((s) => ({ ...(s as object), tracks: undefined }))),
  saveSession: vi.fn(async (s: Session) => void store.sessions.set(s.id, s)),
  loadSession: vi.fn(async (id: string) => store.sessions.get(id)),
  deleteSession: vi.fn(async (id: string) => void store.sessions.delete(id)),
}))
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() }))
vi.mock("sonner", () => ({ toast }))
const importRecording = vi.hoisted(() => vi.fn())
vi.mock("@/core/importer", () => ({ importRecording }))

import { WELCOME_KEY } from "@/lib/welcome"
import App from "./App"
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
const drop = (files: File[]) => fireEvent.drop(document.body, { dataTransfer: { files, types: ["Files"], dropEffect: "none" } })
const f = (name: string) => new File(["x"], name)

const scopeSector = () => makeSector({
  airspace: {
    positions: [{ id: "XX", label: "EKXX_CTR" }, { id: "UN", label: "EKDK_UN_CTR" }],
    stations: [{ positionId: "UN", callsign: "EKDK_UN_CTR", frequencyKHz: 136555, patterns: [{ prefix: "EKDK", suffix: "CTR" }] }],
    volumes: [{ floorFt: 0, ceilingFt: 66000, owners: ["XX", "UN"], boundary: { kind: "circle", lat: 55, lon: 10, radiusNm: 12 } }],
  },
})
const recordedSession = (): Session => ({
  ...makeSession(),
  recorderCallsigns: ["EKDK_CTR"],
  controllerPresence: [{ callsign: "EKDK_CTR", frequencyKHz: 136555, from: 100, to: 200 }],
})

describe("classifyDrop", () => {
  it("routes sector files, recordings and everything else", () => {
    const r = classifyDrop([f("a.SCT"), f("b.ese"), f("c.rwy"), f("d.zip"), f("rec.txt"), f("img.png")])
    expect(r.sector.map((x) => x.name)).toEqual(["a.SCT", "b.ese", "c.rwy", "d.zip"])
    expect(r.recording?.name).toBe("rec.txt")
    expect(r.other.map((x) => x.name)).toEqual(["img.png"])
  })

  it("does not treat names that merely contain a dot-like character as sector files, and keeps extra recordings", () => {
    // The Ground Radar plugin's settings file is a .txt, but it is sector data (approach paths), never a recording.
    expect(classifyDrop([f("GRpluginSettings.txt"), f("grpluginsettingslocal.txt"), f("a.sct"), f("a.ese")]).sector).toHaveLength(4)
    expect(classifyDrop([f("GRpluginStands.txt")]).recording?.name).toBe("GRpluginStands.txt")
    const r = classifyDrop([f("xsct"), f("notes_ese"), f("a.txt"), f("b.log")])
    expect(r.sector).toEqual([])
    expect(r.recording?.name).toBe("a.txt")
    expect(r.extraRecordings.map((x) => x.name)).toEqual(["b.log"])
    expect(r.other.map((x) => x.name)).toEqual(["xsct", "notes_ese"])
  })
})

describe("App sector integration", () => {
  it("a drop with sector files and a recording imports only the sector files and says so", async () => {
    sectorApiMock.importSectorFiles.mockResolvedValue(makeSector())
    renderApp()
    drop([f("a.sct"), f("rec.txt")])
    await waitFor(() => expect(sectorApiMock.importSectorFiles).toHaveBeenCalledTimes(1))
    expect(sectorApiMock.importSectorFiles.mock.calls[0][0].map((x: File) => x.name)).toEqual(["a.sct"])
    expect(importRecording).not.toHaveBeenCalled()
    expect(toast.info).toHaveBeenCalledWith(expect.stringContaining("rec.txt"))
  })

  beforeEach(() => {
    store.sessions.clear()
    importRecording.mockReset()
    Object.values(toast).forEach((m) => m.mockReset())
    resetSectorApi()
    localStorage.clear()
    localStorage.setItem(WELCOME_KEY, "1") // not a first visit
    window.matchMedia = ((q: string) => ({ matches: true, media: q, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia
  })

  it("dropping sector files imports them as a sector (not a recording), shows diagnostics and saves", async () => {
    const pkg = makeSector({ name: "Dropped Sector", diagnostics: { ...makeSector().diagnostics, unresolvedFixes: 3, warnings: ["Fix XYZ not found"] } })
    sectorApiMock.importSectorFiles.mockResolvedValue(pkg)
    renderApp()
    const files = [f("a.sct"), f("a.ese"), f("a.rwy")]
    drop(files)
    await waitFor(() => expect(sectorApiMock.importSectorFiles).toHaveBeenCalledTimes(1))
    expect(sectorApiMock.importSectorFiles.mock.calls[0][0]).toEqual(files)
    expect(importRecording).not.toHaveBeenCalled()
    await waitFor(() => expect(sectorApiMock.saveSector).toHaveBeenCalledWith(pkg))
    expect(await screen.findByText("Imported “Dropped Sector”")).toBeInTheDocument()
    expect(screen.getByText("Fix XYZ not found")).toBeInTheDocument()
    // The privacy note sits where sector files are chosen.
    expect(screen.getByText(/never uploaded/)).toBeInTheDocument()
  })

  it("dropping a .txt still imports a recording and never touches the sector importer", async () => {
    importRecording.mockResolvedValue(makeSession())
    renderApp()
    drop([f("rec.txt")])
    await waitFor(() => expect(importRecording).toHaveBeenCalledTimes(1))
    expect(sectorApiMock.importSectorFiles).not.toHaveBeenCalled()
  })

  it("an unsupported drop shows an error and imports nothing", () => {
    renderApp()
    drop([f("photo.png")])
    expect(toast.error).toHaveBeenCalled()
    expect(sectorApiMock.importSectorFiles).not.toHaveBeenCalled()
    expect(importRecording).not.toHaveBeenCalled()
  })

  it("shows a sector import failure with its message", async () => {
    sectorApiMock.importSectorFiles.mockRejectedValue(new (await import("@/test/sector-mock")).MockSectorImportError("no-sct", "No .sct file found"))
    renderApp()
    drop([f("a.ese")])
    expect(await screen.findByText("Sector import failed")).toBeInTheDocument()
    expect(screen.getByText(/No \.sct file found/)).toBeInTheDocument()
    expect(sectorApiMock.saveSector).not.toHaveBeenCalled()
  })

  it("attaches the most recent saved sector to an opened session and lists packages", async () => {
    const pkg = makeSector({ id: "sec-9", name: "Saved Sector" })
    sectorApiMock.listSectors.mockResolvedValue([summaryOfSector(pkg)])
    sectorApiMock.loadSector.mockResolvedValue(pkg)
    const session = makeSession()
    store.sessions.set(session.id, session)
    renderApp()
    fireEvent.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    await waitFor(() => expect(sectorApiMock.loadSector).toHaveBeenCalledWith("sec-9"))
    await waitFor(() => expect(sectorApiMock.saveSessionPrefs).toHaveBeenCalledWith(session.id, expect.objectContaining({ sectorId: "sec-9" })))
    expect(sectorApiMock.assignProcedures).toHaveBeenCalled()
  })

  it("uses the saved separation scope in Events and persists a switch back to the whole session", async () => {
    const pkg = scopeSector()
    sectorApiMock.listSectors.mockResolvedValue([summaryOfSector(pkg)])
    sectorApiMock.loadSector.mockResolvedValue(pkg)
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: pkg.id, separationScope: { sectorId: pkg.id, positionId: "XX" } })
    const session = recordedSession()
    store.sessions.set(session.id, session)
    renderApp()
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    await user.click(screen.getByRole("tab", { name: "Events" }))
    const scope = screen.getByRole("combobox", { name: "Separation scope" })
    await waitFor(() => expect(scope).toHaveTextContent("EKXX_CTR"))
    await user.click(scope)
    await user.click(screen.getByRole("option", { name: "Whole session" }))
    expect(scope).toHaveTextContent("Whole session")
    expect(sectorApiMock.saveSessionPrefs).toHaveBeenLastCalledWith(session.id, { sectorId: pkg.id, separationScope: null })
  })

  it("defaults to the recorded position and keeps an explicit Whole session choice after reopening", async () => {
    const pkg = scopeSector()
    sectorApiMock.listSectors.mockResolvedValue([summaryOfSector(pkg)])
    sectorApiMock.loadSector.mockResolvedValue(pkg)
    const session = recordedSession()
    store.sessions.set(session.id, session)
    const view = renderApp()
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    await user.click(screen.getByRole("tab", { name: "Events" }))
    const scope = screen.getByRole("combobox", { name: "Separation scope" })
    await waitFor(() => expect(scope).toHaveTextContent("EKDK_UN_CTR"))
    await user.click(scope)
    await user.click(screen.getByRole("option", { name: "Whole session" }))
    expect(scope).toHaveTextContent("Whole session")
    expect(sectorApiMock.saveSessionPrefs).toHaveBeenLastCalledWith(session.id, { sectorId: pkg.id, separationScope: null })
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: pkg.id, separationScope: null })
    view.unmount()
    renderApp()
    await user.click(await screen.findByRole("tab", { name: "Events" }))
    await waitFor(() => expect(sectorApiMock.loadSector).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Separation scope" })).toBeEnabled())
    expect(screen.getByRole("combobox", { name: "Separation scope" })).toHaveTextContent("Whole session")
  })

  it("keeps Whole session for an older recording without a saved login", async () => {
    const pkg = scopeSector()
    sectorApiMock.listSectors.mockResolvedValue([summaryOfSector(pkg)])
    sectorApiMock.loadSector.mockResolvedValue(pkg)
    const session = recordedSession()
    delete session.recorderCallsigns
    store.sessions.set(session.id, session)
    renderApp()
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    await user.click(screen.getByRole("tab", { name: "Events" }))
    await waitFor(() => expect(sectorApiMock.loadSector).toHaveBeenCalledWith(pkg.id))
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Separation scope" })).toBeEnabled())
    expect(screen.getByRole("combobox", { name: "Separation scope" })).toHaveTextContent("Whole session")
  })

  it("preserves a legacy explicit Whole session preference after the recording is reimported", async () => {
    const pkg = scopeSector()
    sectorApiMock.listSectors.mockResolvedValue([summaryOfSector(pkg)])
    sectorApiMock.loadSector.mockResolvedValue(pkg)
    sectorApiMock.loadSessionPrefs.mockResolvedValue({ sectorId: pkg.id, separationScope: undefined })
    const session = recordedSession()
    store.sessions.set(session.id, session)
    renderApp()
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: `Open ${session.name}` }))
    await user.click(screen.getByRole("tab", { name: "Events" }))
    await waitFor(() => expect(sectorApiMock.loadSector).toHaveBeenCalledWith(pkg.id))
    await waitFor(() => expect(screen.getByRole("combobox", { name: "Separation scope" })).toBeEnabled())
    expect(screen.getByRole("combobox", { name: "Separation scope" })).toHaveTextContent("Whole session")
  })
})
