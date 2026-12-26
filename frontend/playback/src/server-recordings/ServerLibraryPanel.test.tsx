import { act, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"
import type { ServerLibraryApi } from "./use-server-library"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
const access = vi.hoisted(() => ({ value: {} as Record<string, unknown> }))
vi.mock("./use-recording-access", () => ({ useRecordingAccess: () => access.value }))
// The Library dialog's other sections need browser storage and importers; only its Escape handling matters here.
vi.mock("@/components/ImportPanel", () => ({ ImportPanel: () => null }))
vi.mock("@/components/LibraryList", () => ({ LibraryList: () => null }))
vi.mock("@/components/SectorPanel", () => ({ SectorPanel: () => null }))
vi.mock("@/components/StoragePanel", () => ({ StoragePanel: () => null }))
import { LibraryDialog, type LibraryDialogProps } from "@/components/LibraryDialog"
import { ServerLibraryPanel } from "./ServerLibraryPanel"

const start = Date.UTC(2026, 11, 14, 18)
const recording = { id: "a", name: "EKDK_CTR 2026-12-14 18:00 UTC", startedAt: start, endedAt: start + 3600_000, status: "complete" as const, aircraftCount: 12, eventCount: 900 }

function library(over: Partial<ServerLibraryApi> = {}): ServerLibraryApi {
  return {
    scope: "user-a\u0000", owner: null, view: vi.fn(() => true), recordings: [recording], loading: false, openingId: null, deletingId: null, error: null, actionError: null, hasMore: false,
    refresh: vi.fn(async () => {}), uploaded: vi.fn(async () => {}), loadMore: vi.fn(), open: vi.fn(async () => undefined), openLive: vi.fn(async () => undefined), cancel: vi.fn(), remove: vi.fn(async () => true),
    reportStart: vi.fn(),
    ...over,
  }
}

beforeEach(() => {
  access.value = {
    accountKey: "user-a", overview: null, loading: false, busyCid: null, busyAction: null, loadError: null, actionError: null, actionList: null, notice: null,
    refresh: vi.fn(async () => {}), request: vi.fn(), withdraw: vi.fn(), decide: vi.fn(async () => true),
  }
  auth.value = {
    configured: true, loading: false, accountKey: "user-a", name: "Controller", error: null,
    apiUrl: "https://backend.example", getToken: vi.fn(async () => "token"), login: vi.fn(async () => {}), logout: vi.fn(async () => {}),
  }
})

describe("sessions in progress", () => {
  it("marks a session being recorded as live and opens it to follow", async () => {
    const live = { ...recording, id: "b", name: "EKCH_TWR 2026-12-15 13:00 UTC", endedAt: null, status: "recording" as const }
    const onOpen = vi.fn()
    render(<ServerLibraryPanel library={library({ recordings: [live, recording] })} onOpen={onOpen} />)
    expect(screen.getAllByTestId("live-badge")).toHaveLength(1)
    await userEvent.click(screen.getByRole("button", { name: `Follow ${live.name} live` }))
    expect(onOpen).toHaveBeenCalledWith("b")
    expect(screen.getByRole("button", { name: `Replay ${recording.name}` })).toBeInTheDocument()
  })

  it("names an interrupted session for what opening does, not as a replay", () => {
    const interrupted = { ...recording, id: "c", endedAt: null, status: "interrupted" as const }
    render(<ServerLibraryPanel library={library({ recordings: [interrupted] })} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: `Open ${interrupted.name}, interrupted` })).toBeInTheDocument()
    expect(screen.queryByTestId("live-badge")).toBeNull()
  })
})

describe("server library deletion", () => {
  it("asks before deleting, naming the session, and reports the deleted id", async () => {
    const api = library()
    const deleted = vi.fn()
    render(<ServerLibraryPanel library={api} onOpen={vi.fn()} onDeleted={deleted} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    expect(api.remove).not.toHaveBeenCalled()
    const confirm = screen.getByRole("group", { name: `Confirm deleting ${recording.name}` })
    expect(confirm).toHaveTextContent(`Delete ${recording.name}? This can't be undone.`)
    await userEvent.click(screen.getByRole("button", { name: "Delete" }))
    expect(api.remove).toHaveBeenCalledWith("a")
    expect(deleted).toHaveBeenCalledWith("a")
    expect(screen.queryByRole("group")).toBeNull()
  })

  it("keeps the session when the controller changes their mind or deletion fails", async () => {
    const api = library({ remove: vi.fn(async () => false) })
    const deleted = vi.fn()
    render(<ServerLibraryPanel library={api} onOpen={vi.fn()} onDeleted={deleted} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Keep" }))
    expect(api.remove).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Delete" }))
    expect(deleted).not.toHaveBeenCalled()
  })

  it("is a labelled disclosure: focus moves to Keep, Escape cancels back to the trash button", async () => {
    render(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    const trash = screen.getByRole("button", { name: `Delete ${recording.name}` })
    expect(trash).toHaveAttribute("aria-expanded", "false")
    await userEvent.click(trash)
    expect(trash).toHaveAttribute("aria-expanded", "true")
    const confirm = screen.getByRole("group", { name: `Confirm deleting ${recording.name}` })
    expect(trash).toHaveAttribute("aria-controls", confirm.id)
    expect(screen.getByRole("button", { name: "Keep" })).toHaveFocus()
    await userEvent.keyboard("{Escape}")
    expect(screen.queryByRole("group")).toBeNull()
    expect(trash).toHaveFocus()
    expect(trash).toHaveAttribute("aria-expanded", "false")
  })

  it("moves focus to the list heading once the session is deleted", async () => {
    render(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Delete" }))
    expect(screen.getByRole("heading", { name: "FlightStrips sessions" })).toHaveFocus()
  })

  it("blocks opening during a deletion and deleting during an opening", async () => {
    const { rerender } = render(<ServerLibraryPanel library={library({ deletingId: "other" })} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: `Replay ${recording.name}` })).toBeDisabled()
    const opening = { ...recording, id: "b", name: "EKCH_TWR" }
    rerender(<ServerLibraryPanel library={library({ recordings: [recording, opening], openingId: "b" })} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled()
  })

  it("inside the Library dialog, Escape cancels the confirm first and closes the dialog only afterwards", async () => {
    const onOpenChange = vi.fn()
    const props = { open: true, onOpenChange, library: { sessions: [] }, storageRefreshKey: 0, autoPersist: null } as unknown as LibraryDialogProps
    render(<LibraryDialog {...props} serverRecordings={<ServerLibraryPanel library={library()} onOpen={vi.fn()} />} />)
    const trash = screen.getByRole("button", { name: `Delete ${recording.name}` })
    await userEvent.click(trash)
    expect(screen.getByRole("button", { name: "Keep" })).toHaveFocus()
    await userEvent.keyboard("{Escape}")
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(screen.queryByRole("group", { name: `Confirm deleting ${recording.name}` })).toBeNull()
    expect(trash).toHaveFocus()
    await userEvent.keyboard("{Escape}")
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it("keeps the Library dialog open on Escape while a deletion runs", async () => {
    const onOpenChange = vi.fn()
    const props = { open: true, onOpenChange, library: { sessions: [] }, storageRefreshKey: 0, autoPersist: null } as unknown as LibraryDialogProps
    const { rerender } = render(<LibraryDialog {...props} serverRecordings={<ServerLibraryPanel library={library()} onOpen={vi.fn()} />} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    rerender(<LibraryDialog {...props} serverRecordings={<ServerLibraryPanel library={library({ deletingId: "a" })} onOpen={vi.fn()} />} />)
    await userEvent.keyboard("{Escape}")
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(screen.getByRole("group", { name: `Confirm deleting ${recording.name}` })).toBeInTheDocument()
  })

  it.each([
    "Sign-out could not finish. Close this tab to clear the open recording.",
    "VATSIM sign-in did not finish. Try signing in again.",
  ])("does not offer sign-in again for the auth error %j", (message) => {
    auth.value = { ...auth.value, error: message }
    render(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent(message)
    expect(screen.queryByRole("button", { name: "Sign in again" })).toBeNull()
  })

  it("offers sign-in again only when the sign-in expired", () => {
    render(<ServerLibraryPanel library={library({ error: "The recording server could not complete the request. Try again." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Sign in again" })).toBeNull()
  })

  it("offers sign-in again next to a library error", async () => {
    render(<ServerLibraryPanel library={library({ error: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent("Your sign-in has expired")
    await userEvent.click(screen.getByRole("button", { name: "Sign in again" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })

  it("offers sign-in again when an open or delete finds the sign-in expired behind an earlier list error", () => {
    const listError = "The recording server could not complete the request. Try again."
    render(<ServerLibraryPanel library={library({ error: listError, actionError: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent(listError)
    expect(screen.getByRole("alert")).toHaveTextContent("Your sign-in has expired")
    expect(screen.getByRole("button", { name: "Sign in again" })).toBeInTheDocument()
  })
})

describe("another controller's shared sessions", () => {
  it("names the controller, offers no delete or upload, and returns to the reviewer's own sessions", async () => {
    const api = library({ owner: "7654321" })
    const open = vi.fn()
    render(<ServerLibraryPanel library={api} onOpen={open} />)
    expect(screen.getByRole("heading", { name: "Sessions of CID 7654321" })).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: `Delete ${recording.name}` })).toBeNull()
    expect(screen.queryByText(/upload/i)).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: `Replay ${recording.name}` }))
    expect(open).toHaveBeenCalledWith("a")
    await userEvent.click(screen.getByRole("button", { name: "My sessions" }))
    expect(api.view).toHaveBeenCalledWith(null)
    expect(access.value.refresh).toHaveBeenCalled()
  })

  it("focuses the new heading once the view changed, so it is announced", async () => {
    access.value = { ...access.value, overview: { enabled: true, isReviewer: true, incoming: [], outgoing: [{ cid: "7654321", status: "approved", requestedAt: start, decidedAt: start, active: true, expiresAt: null, expired: false }] } }
    const api = library()
    const { rerender } = render(<ServerLibraryPanel library={api} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: "Open sessions of CID 7654321" }))
    expect(api.view).toHaveBeenCalledWith("7654321")
    rerender(<ServerLibraryPanel library={{ ...api, owner: "7654321" }} onOpen={vi.fn()} />)
    expect(screen.getByRole("heading", { name: "Sessions of CID 7654321" })).toHaveFocus()
    await userEvent.click(screen.getByRole("button", { name: "My sessions" }))
    rerender(<ServerLibraryPanel library={api} onOpen={vi.fn()} />)
    expect(screen.getByRole("heading", { name: "FlightStrips sessions" })).toHaveFocus()
  })

  it("cannot leave the controller's own sessions while a delete runs", () => {
    access.value = { ...access.value, overview: { enabled: true, isReviewer: true, incoming: [], outgoing: [{ cid: "7654321", status: "approved", requestedAt: start, decidedAt: start, active: true, expiresAt: null, expired: false }] } }
    render(<ServerLibraryPanel library={library({ deletingId: "a" })} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: "Open sessions of CID 7654321" })).toBeDisabled()
  })

  it("shows when the shared controller has no sessions", () => {
    render(<ServerLibraryPanel library={library({ owner: "7654321", recordings: [] })} onOpen={vi.fn()} />)
    expect(screen.getByText("CID 7654321 has no saved sessions.")).toBeInTheDocument()
  })
})

describe("session sharing in the library", () => {
  it("puts pending requests above the sessions and hides sharing in another controller's view", () => {
    access.value = { ...access.value, overview: { enabled: true, isReviewer: true, incoming: [{ cid: "2222222", status: "pending", requestedAt: start, decidedAt: null, active: true, expiresAt: null, expired: false }], outgoing: [] } }
    const { rerender } = render(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    const requests = screen.getByRole("list", { name: "Access requests" })
    const sessions = screen.getByRole("list", { name: "Server sessions" })
    expect(requests.compareDocumentPosition(sessions) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getByRole("heading", { name: "Other controllers' sessions" })).toBeInTheDocument()
    rerender(<ServerLibraryPanel library={library({ owner: "7654321" })} onOpen={vi.fn()} />)
    expect(screen.queryByRole("list", { name: "Access requests" })).toBeNull()
    expect(screen.queryByRole("heading", { name: "Other controllers' sessions" })).toBeNull()
  })

  it("moves focus to the next request once a decided one is gone, then to the heading", async () => {
    const pending = (cid: string) => ({ cid, status: "pending" as const, requestedAt: start, decidedAt: null, active: true, expiresAt: null, expired: false })
    access.value = { ...access.value, overview: { enabled: true, isReviewer: false, incoming: [pending("2222222"), pending("4444444")], outgoing: [] } }
    const api = library()
    const { rerender } = render(<ServerLibraryPanel library={api} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: "Approve CID 2222222" }))
    expect(access.value.decide).toHaveBeenCalledWith("2222222", "approved", { value: 1, unit: "days" })
    access.value = { ...access.value, overview: { enabled: true, isReviewer: false, incoming: [{ ...pending("2222222"), status: "approved" }, pending("4444444")], outgoing: [] } }
    rerender(<ServerLibraryPanel library={api} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: "Approve CID 4444444" })).toHaveFocus()
    await userEvent.click(screen.getByRole("button", { name: "Decline CID 4444444" }))
    access.value = { ...access.value, overview: { enabled: true, isReviewer: false, incoming: [{ ...pending("2222222"), status: "approved" }], outgoing: [] } }
    rerender(<ServerLibraryPanel library={api} onOpen={vi.fn()} />)
    expect(screen.getByRole("heading", { name: "FlightStrips sessions" })).toHaveFocus()
  })

  it("shows one alert when the library and sharing fail for the same reason", () => {
    access.value = { ...access.value, loadError: "Your sign-in has expired. Sign in again to continue." }
    render(<ServerLibraryPanel library={library({ error: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getAllByRole("alert")).toHaveLength(1)
    expect(screen.getAllByRole("button", { name: "Sign in again" })).toHaveLength(1)
  })

  it("announces the result of a change", () => {
    const { rerender } = render(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    const status = screen.getByRole("status")
    expect(status).toBeEmptyDOMElement()
    access.value = { ...access.value, notice: "Request sent to CID 7654321." }
    act(() => { rerender(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />) })
    expect(status).toHaveTextContent("Request sent to CID 7654321.")
  })

  it("only mentions reviewers when the server supports sharing and lists reviewers", () => {
    const { rerender } = render(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    expect(screen.getByText(/Only you can access these sessions/)).toBeInTheDocument()
    access.value = { ...access.value, overview: { enabled: true, isReviewer: false, incoming: [], outgoing: [] } }
    rerender(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    expect(screen.getByText(/Only you and reviewers you approve/)).toBeInTheDocument()
    access.value = { ...access.value, overview: { enabled: false, isReviewer: false, incoming: [], outgoing: [] } }
    rerender(<ServerLibraryPanel library={library()} onOpen={vi.fn()} />)
    expect(screen.getByText(/Only you can access these sessions/)).toBeInTheDocument()
  })
})
