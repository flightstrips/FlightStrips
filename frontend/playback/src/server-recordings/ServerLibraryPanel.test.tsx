import { useState } from "react"
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"
import type { ServerLibraryApi } from "./use-server-library"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
const access = vi.hoisted(() => ({ value: {} as Record<string, unknown> }))
import { ServerLibraryEntry, ServerLibraryPanel, ServerSessionButtons, WaitingRequestsButton, type ServerSection } from "./ServerLibraryPanel"
import { ServerSessionsDialog } from "./ServerSessionsDialog"
import type { RecordingAccessApi } from "./use-recording-access"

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

/** The panel as the dialog shows it: a shared controller's list belongs to the "shared" part. */
function Panel({ section, onSectionChange = vi.fn(), ...props }: { library: ServerLibraryApi; section?: ServerSection; onSectionChange?: (section: ServerSection) => void; onOpen?: (id: string) => void; onDeleted?: (id: string) => void }) {
  return <ServerLibraryPanel access={access.value as unknown as RecordingAccessApi} section={section ?? (props.library.owner ? "shared" : "mine")} onSectionChange={onSectionChange} onOpen={vi.fn()} {...props} />
}

function dialog(library: ServerLibraryApi, onSectionChange: (section: ServerSection | null) => void) {
  return <ServerSessionsDialog section="mine" onSectionChange={onSectionChange} library={library} access={access.value as unknown as RecordingAccessApi} onOpen={vi.fn()} />
}

beforeEach(() => {
  access.value = {
    accountKey: "user-a", overview: null, loading: false, loaded: false, busyCid: null, busyAction: null, loadError: null, actionError: null, actionList: null, notice: null,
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
    render(<Panel library={library({ recordings: [live, recording] })} onOpen={onOpen} />)
    expect(screen.getAllByTestId("live-badge")).toHaveLength(1)
    await userEvent.click(screen.getByRole("button", { name: `Follow ${live.name} live` }))
    expect(onOpen).toHaveBeenCalledWith("b")
    expect(screen.getByRole("button", { name: `Replay ${recording.name}` })).toBeInTheDocument()
  })

  it("names an interrupted session for what opening does, not as a replay", () => {
    const interrupted = { ...recording, id: "c", endedAt: null, status: "interrupted" as const }
    render(<Panel library={library({ recordings: [interrupted] })} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: `Open ${interrupted.name}, interrupted` })).toBeInTheDocument()
    expect(screen.queryByTestId("live-badge")).toBeNull()
  })
})

describe("server library deletion", () => {
  it("asks before deleting, naming the session, and reports the deleted id", async () => {
    const api = library()
    const deleted = vi.fn()
    render(<Panel library={api} onOpen={vi.fn()} onDeleted={deleted} />)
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
    render(<Panel library={api} onOpen={vi.fn()} onDeleted={deleted} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Keep" }))
    expect(api.remove).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Delete" }))
    expect(deleted).not.toHaveBeenCalled()
  })

  it("is a labelled disclosure: focus moves to Keep, Escape cancels back to the trash button", async () => {
    render(<Panel library={library()} onOpen={vi.fn()} />)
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
    render(<Panel library={library()} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Delete" }))
    expect(screen.getByRole("heading", { name: "My sessions" })).toHaveFocus()
  })

  it("blocks opening during a deletion and deleting during an opening", async () => {
    const { rerender } = render(<Panel library={library({ deletingId: "other" })} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: `Replay ${recording.name}` })).toBeDisabled()
    const opening = { ...recording, id: "b", name: "EKCH_TWR" }
    rerender(<Panel library={library({ recordings: [recording, opening], openingId: "b" })} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled()
  })

  it("inside the dialog, Escape cancels the confirm first and closes the dialog only afterwards", async () => {
    const onOpenChange = vi.fn()
    render(dialog(library(), onOpenChange))
    const trash = screen.getByRole("button", { name: `Delete ${recording.name}` })
    await userEvent.click(trash)
    expect(screen.getByRole("button", { name: "Keep" })).toHaveFocus()
    await userEvent.keyboard("{Escape}")
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(screen.queryByRole("group", { name: `Confirm deleting ${recording.name}` })).toBeNull()
    expect(trash).toHaveFocus()
    await userEvent.keyboard("{Escape}")
    expect(onOpenChange).toHaveBeenCalledWith(null)
  })

  it("keeps the dialog open on Escape while a deletion runs", async () => {
    const onOpenChange = vi.fn()
    const { rerender } = render(dialog(library(), onOpenChange))
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    rerender(dialog(library({ deletingId: "a" }), onOpenChange))
    await userEvent.keyboard("{Escape}")
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(screen.getByRole("group", { name: `Confirm deleting ${recording.name}` })).toBeInTheDocument()
  })

  it.each([
    "Sign-out could not finish. Close this tab to clear the open recording.",
    "VATSIM sign-in did not finish. Try signing in again.",
  ])("does not offer sign-in again for the auth error %j", (message) => {
    auth.value = { ...auth.value, error: message }
    render(<Panel library={library()} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent(message)
    expect(screen.queryByRole("button", { name: "Sign in again" })).toBeNull()
  })

  it("offers sign-in again only when the sign-in expired", () => {
    render(<Panel library={library({ error: "The recording server could not complete the request. Try again." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Sign in again" })).toBeNull()
  })

  it("offers sign-in again next to a library error", async () => {
    render(<Panel library={library({ error: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent("Your sign-in has expired")
    await userEvent.click(screen.getByRole("button", { name: "Sign in again" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })

  it("offers sign-in again when an open or delete finds the sign-in expired behind an earlier list error", () => {
    const listError = "The recording server could not complete the request. Try again."
    render(<Panel library={library({ error: listError, actionError: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent(listError)
    expect(screen.getByRole("alert")).toHaveTextContent("Your sign-in has expired")
    expect(screen.getByRole("button", { name: "Sign in again" })).toBeInTheDocument()
  })
})

describe("another controller's shared sessions", () => {
  it("names the controller, offers no delete or upload, and returns to the reviewer's own sessions", async () => {
    const api = library({ owner: "7654321" })
    const open = vi.fn()
    render(<Panel library={api} onOpen={open} />)
    expect(screen.getByRole("heading", { name: "Sessions of CID 7654321" })).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: `Delete ${recording.name}` })).toBeNull()
    expect(screen.queryByText(/upload/i)).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: `Replay ${recording.name}` }))
    expect(open).toHaveBeenCalledWith("a")
    await userEvent.click(screen.getByRole("button", { name: "All controllers" }))
    expect(api.view).toHaveBeenCalledWith(null)
    expect(access.value.refresh).toHaveBeenCalled()
  })

  it("focuses the new heading once the view changed, so it is announced", async () => {
    access.value = { ...access.value, overview: { incoming: [], outgoing: [{ cid: "7654321", status: "approved", requestedAt: start, decidedAt: start, expiresAt: null, expired: false }] } }
    const api = library()
    const { rerender } = render(<Panel section="shared" library={api} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: "Open sessions of CID 7654321" }))
    expect(api.view).toHaveBeenCalledWith("7654321")
    rerender(<Panel library={{ ...api, owner: "7654321" }} onOpen={vi.fn()} />)
    expect(screen.getByRole("heading", { name: "Sessions of CID 7654321" })).toHaveFocus()
    await userEvent.click(screen.getByRole("button", { name: "All controllers" }))
    rerender(<Panel section="shared" library={api} onOpen={vi.fn()} />)
    expect(screen.getByRole("heading", { name: "Other controllers' sessions" })).toHaveFocus()
  })

  it("cannot leave the controller's own sessions while a delete runs", async () => {
    const onSectionChange = vi.fn()
    render(<Panel library={library({ deletingId: "a" })} onSectionChange={onSectionChange} />)
    expect(screen.getByRole("tab", { name: "Other controllers" })).toBeDisabled()
    expect(screen.getByRole("tab", { name: "Sharing" })).toBeDisabled()
    await userEvent.click(screen.getByRole("tab", { name: "Sharing" }))
    expect(onSectionChange).not.toHaveBeenCalled()
  })

  it("cannot open a shared controller while a delete started earlier still runs", () => {
    access.value = { ...access.value, overview: { incoming: [], outgoing: [{ cid: "7654321", status: "approved", requestedAt: start, decidedAt: start, expiresAt: start, expired: false }] } }
    render(<Panel section="shared" library={library({ deletingId: "a" })} />)
    expect(screen.getByRole("button", { name: "Open sessions of CID 7654321" })).toBeDisabled()
  })

  it("stops opening a session when the controller goes to another part", async () => {
    const api = library({ openingId: "a" })
    render(<Panel library={api} />)
    await userEvent.click(screen.getByRole("tab", { name: "Other controllers" }))
    expect(api.cancel).toHaveBeenCalled()
  })

  it("ends an open delete confirmation when the search changes, and keeps the search field after a delete", async () => {
    let finish!: (removed: boolean) => void
    const api = library({ remove: vi.fn(() => new Promise<boolean>((done) => { finish = done })) })
    const { rerender } = render(<Panel library={api} />)
    const search = screen.getByRole("searchbox", { name: "Search by name" })
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.type(search, "x")
    await userEvent.clear(search)
    expect(screen.queryByRole("group", { name: `Confirm deleting ${recording.name}` })).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: `Delete ${recording.name}` }))
    await userEvent.click(screen.getByRole("button", { name: "Delete" }))
    rerender(<Panel library={{ ...api, deletingId: "a" }} />)
    await userEvent.type(search, "e")
    await act(async () => finish(true))
    expect(search).toHaveFocus()
    // Clearing takes its own button away.
    await userEvent.click(screen.getByRole("button", { name: "Clear" }))
    expect(search).toHaveValue("")
    expect(search).toHaveFocus()
  })

  it("gives focus back to what opened the dialog", async () => {
    function Page() {
      const [section, setSection] = useState<ServerSection | null>(null)
      return <><button onClick={() => setSection("mine")}>Open</button><ServerSessionsDialog section={section} onSectionChange={setSection} library={library()} access={access.value as unknown as RecordingAccessApi} onOpen={vi.fn()} /></>
    }
    render(<Page />)
    await userEvent.click(screen.getByRole("button", { name: "Open" }))
    await screen.findByRole("dialog", { name: "Server sessions" })
    await userEvent.keyboard("{Escape}")
    await waitFor(() => expect(screen.getByRole("button", { name: "Open" })).toHaveFocus())
  })

  it("leaves the shared controller before showing the controller's own sessions", async () => {
    const onSectionChange = vi.fn()
    const api = library({ owner: "7654321" })
    render(<Panel library={api} onSectionChange={onSectionChange} />)
    await userEvent.click(screen.getByRole("tab", { name: "My sessions" }))
    expect(api.view).toHaveBeenCalledWith(null)
    expect(onSectionChange).toHaveBeenCalledWith("mine")
  })

  it("shows when the shared controller has no sessions", () => {
    render(<Panel library={library({ owner: "7654321", recordings: [] })} onOpen={vi.fn()} />)
    expect(screen.getByText("CID 7654321 has no saved sessions.")).toBeInTheDocument()
  })
})

describe("session sharing in the library", () => {
  it("keeps the controller's sessions, others' sessions and sharing apart", () => {
    access.value = { ...access.value, overview: { incoming: [{ cid: "2222222", status: "pending", requestedAt: start, decidedAt: null, expiresAt: null, expired: false }], outgoing: [] } }
    const shown = () => ({
      sessions: screen.queryByRole("list", { name: "Server sessions" }) !== null,
      form: screen.queryByRole("button", { name: "Request access" }) !== null,
      requests: screen.queryByRole("list", { name: "Access requests" }) !== null,
    })
    const { rerender } = render(<Panel section="mine" library={library()} />)
    expect(shown()).toEqual({ sessions: true, form: false, requests: false })
    expect(screen.getByRole("tab", { name: "Sharing 1 waiting" })).toBeInTheDocument()
    rerender(<Panel section="shared" library={library()} />)
    expect(shown()).toEqual({ sessions: false, form: true, requests: false })
    rerender(<Panel section="sharing" library={library()} />)
    expect(shown()).toEqual({ sessions: false, form: false, requests: true })
  })

  it("moves focus to the next request once a decided one is gone, then to the heading", async () => {
    const pending = (cid: string) => ({ cid, status: "pending" as const, requestedAt: start, decidedAt: null, expiresAt: null, expired: false })
    access.value = { ...access.value, overview: { incoming: [pending("2222222"), pending("4444444")], outgoing: [] } }
    const api = library()
    const { rerender } = render(<Panel section="sharing" library={api} onOpen={vi.fn()} />)
    await userEvent.click(screen.getByRole("button", { name: "Approve CID 2222222" }))
    expect(access.value.decide).toHaveBeenCalledWith("2222222", "approved", { value: 1, unit: "days" })
    access.value = { ...access.value, overview: { incoming: [{ ...pending("2222222"), status: "approved" }, pending("4444444")], outgoing: [] } }
    rerender(<Panel section="sharing" library={api} onOpen={vi.fn()} />)
    expect(screen.getByRole("button", { name: "Approve CID 4444444" })).toHaveFocus()
    await userEvent.click(screen.getByRole("button", { name: "Decline CID 4444444" }))
    access.value = { ...access.value, overview: { incoming: [{ ...pending("2222222"), status: "approved" }], outgoing: [] } }
    rerender(<Panel section="sharing" library={api} onOpen={vi.fn()} />)
    expect(screen.getByRole("heading", { name: "Who can see my sessions" })).toHaveFocus()
  })

  it("shows only the sharing error where no session list is on screen", () => {
    access.value = { ...access.value, overview: { incoming: [], outgoing: [] }, loadError: "Your sign-in has expired. Sign in again to continue." }
    render(<Panel section="shared" library={library({ owner: null, error: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getAllByRole("alert")).toHaveLength(1)
    expect(screen.getAllByRole("button", { name: "Sign in again" })).toHaveLength(1)
  })

  it("announces the result of a change", () => {
    access.value = { ...access.value, overview: { incoming: [], outgoing: [] } }
    const { rerender } = render(<Panel section="sharing" library={library()} onOpen={vi.fn()} />)
    const status = screen.getByRole("status")
    expect(status).toBeEmptyDOMElement()
    access.value = { ...access.value, notice: "Request sent to CID 7654321." }
    act(() => { rerender(<Panel section="sharing" library={library()} onOpen={vi.fn()} />) })
    expect(status).toHaveTextContent("Request sent to CID 7654321.")
  })

  it("says who can access the sessions", () => {
    render(<Panel library={library()} onOpen={vi.fn()} />)
    expect(screen.getByText("Only you and controllers you approve can access these sessions.")).toBeInTheDocument()
  })
})

describe("finding a session", () => {
  const other = { ...recording, id: "b", name: "EKCH_TWR", startedAt: start + 3 * 86_400_000, endedAt: start + 3 * 86_400_000 + 7 * 3600_000 }
  const names = () => screen.queryAllByRole("button", { name: /^Replay / }).map((button) => button.getAttribute("aria-label"))

  it("narrows by name, ignoring case, and clears", async () => {
    render(<Panel library={library({ recordings: [recording, other] })} />)
    await userEvent.type(screen.getByRole("searchbox", { name: "Search by name" }), "ekch")
    expect(names()).toEqual(["Replay EKCH_TWR"])
    expect(screen.getByRole("status")).toHaveTextContent("1 of 2 loaded sessions match.")
    await userEvent.click(screen.getByRole("button", { name: "Clear" }))
    expect(names()).toHaveLength(2)
  })

  it("narrows by UTC date, including a session that runs past midnight", () => {
    render(<Panel library={library({ recordings: [recording, other] })} />)
    const date = screen.getByLabelText("UTC date")
    fireEvent.change(date, { target: { value: "2026-12-14" } })
    expect(names()).toEqual([`Replay ${recording.name}`])
    // 18:00 on the 17th plus seven hours ends on the 18th.
    fireEvent.change(date, { target: { value: "2026-12-18" } })
    expect(names()).toEqual(["Replay EKCH_TWR"])
    fireEvent.change(date, { target: { value: "2026-12-16" } })
    expect(names()).toEqual([])
  })

  it("says that older sessions are not searched until loaded", async () => {
    render(<Panel library={library({ hasMore: true })} />)
    await userEvent.type(screen.getByRole("searchbox", { name: "Search by name" }), "nothing")
    expect(screen.getByRole("status")).toHaveTextContent("0 of 1 loaded sessions match. Load older sessions to search further back.")
    expect(screen.getByRole("button", { name: "Load older sessions" })).toBeEnabled()
  })
})

describe("ways in from the main screen", () => {
  it.each(["sidebar", "toolbar"] as const)("opens the controller's sessions and the request form in one step from the %s", async (placement) => {
    const onOpenServer = vi.fn()
    render(<ServerSessionButtons placement={placement} onOpenServer={onOpenServer} />)
    await userEvent.click(screen.getByRole("button", { name: "My sessions" }))
    await userEvent.click(screen.getByRole("button", { name: "Other controllers" }))
    expect(onOpenServer.mock.calls).toEqual([["mine"], ["shared"]])
  })

  it("shows waiting requests only while there are any", async () => {
    const onOpenServer = vi.fn()
    const button = () => <WaitingRequestsButton access={access.value as unknown as RecordingAccessApi} onOpenServer={onOpenServer} />
    const { container, rerender } = render(button())
    expect(container).toBeEmptyDOMElement()
    const request = (cid: string, status: string) => ({ cid, status, requestedAt: start, decidedAt: null, expiresAt: null, expired: false })
    access.value = { ...access.value, overview: { incoming: [request("2222222", "pending"), request("4444444", "approved")], outgoing: [] } }
    rerender(button())
    await userEvent.click(screen.getByRole("button", { name: "1 access request waiting for your answer" }))
    expect(onOpenServer).toHaveBeenCalledWith("sharing")
  })

  it("tells a signed-out visitor what signing in gives, and signs in", async () => {
    auth.value = { ...auth.value, accountKey: null, name: null }
    render(<><ServerLibraryEntry onOpenServer={vi.fn()} /><ServerSessionButtons placement="sidebar" onOpenServer={vi.fn()} /></>)
    expect(screen.getByText(/Sign in to replay the radar traffic/)).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "My sessions" })).toBeNull()
    await userEvent.click(screen.getByRole("button", { name: "Sign in with VATSIM" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })
})
