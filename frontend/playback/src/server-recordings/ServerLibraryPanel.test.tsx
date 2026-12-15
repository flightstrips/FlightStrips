import { render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import type { RecordingAuth } from "./auth"
import type { ServerLibraryApi } from "./use-server-library"

const auth = vi.hoisted(() => ({ value: {} as RecordingAuth }))
vi.mock("./auth", () => ({ useRecordingAuth: () => auth.value }))
import { ServerLibraryPanel } from "./ServerLibraryPanel"

const start = Date.UTC(2026, 11, 14, 18)
const recording = { id: "a", name: "EKDK_CTR 2026-12-14 18:00 UTC", startedAt: start, endedAt: start + 3600_000, status: "complete" as const, aircraftCount: 12, eventCount: 900 }

function library(over: Partial<ServerLibraryApi> = {}): ServerLibraryApi {
  return {
    accountKey: "user-a", recordings: [recording], loading: false, openingId: null, deletingId: null, error: null, hasMore: false,
    refresh: vi.fn(async () => {}), loadMore: vi.fn(), open: vi.fn(async () => undefined), cancel: vi.fn(), remove: vi.fn(async () => true),
    ...over,
  }
}

beforeEach(() => {
  auth.value = {
    configured: true, loading: false, accountKey: "user-a", name: "Controller", error: null,
    apiUrl: "https://backend.example", getToken: vi.fn(async () => "token"), login: vi.fn(async () => {}), logout: vi.fn(async () => {}),
  }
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

  it("offers sign-in again next to a library error", async () => {
    render(<ServerLibraryPanel library={library({ error: "Your sign-in has expired. Sign in again to continue." })} onOpen={vi.fn()} />)
    expect(screen.getByRole("alert")).toHaveTextContent("Your sign-in has expired")
    await userEvent.click(screen.getByRole("button", { name: "Sign in again" }))
    expect(auth.value.login).toHaveBeenCalledOnce()
  })
})
