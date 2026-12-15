import { render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, describe, expect, it, vi } from "vitest"
import { StoragePanel } from "./StoragePanel"

vi.mock("sonner", () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn() } }))
import { toast } from "sonner"

function stubStorage(storage: Partial<StorageManager> | undefined) {
  Object.defineProperty(navigator, "storage", { value: storage, configurable: true })
}

describe("StoragePanel", () => {
  afterEach(() => {
    stubStorage(undefined)
    vi.clearAllMocks()
  })

  it("shows usage and best-effort status, then requests persistence and reflects the grant", async () => {
    let persisted = false
    const persist = vi.fn(async () => (persisted = true))
    stubStorage({
      persisted: async () => persisted,
      persist,
      estimate: async () => ({ usage: 50 * 1024 * 1024, quota: 1024 * 1024 * 1024 }),
    })
    render(<StoragePanel />)
    expect(await screen.findByText(/50\.0 MB used of about 1\.0 GB/)).toBeInTheDocument()
    expect(screen.getByTestId("persist-status")).toHaveTextContent(/Best-effort/)

    await userEvent.click(screen.getByRole("button", { name: "Request persistent storage" }))
    expect(persist).toHaveBeenCalled()
    await waitFor(() => expect(screen.getByTestId("persist-status")).toHaveTextContent(/Persistent/))
    expect(toast.success).toHaveBeenCalled()
    expect(screen.queryByRole("button", { name: "Request persistent storage" })).toBeNull()
  })

  it("tells the user when the browser declines", async () => {
    stubStorage({ persisted: async () => false, persist: async () => false, estimate: async () => ({ usage: 1, quota: 100 }) })
    render(<StoragePanel />)
    await userEvent.click(await screen.findByRole("button", { name: "Request persistent storage" }))
    await waitFor(() => expect(toast.warning).toHaveBeenCalled())
    expect(screen.getByTestId("persist-status")).toHaveTextContent(/Best-effort/)
  })

  it("degrades honestly when the StorageManager API is missing (shown only on request)", async () => {
    stubStorage(undefined)
    const { unmount } = render(<StoragePanel />)
    await waitFor(() => expect(screen.queryByRole("region", { name: "Browser storage" })).toBeNull())
    unmount()
    render(<StoragePanel always />)
    expect(await screen.findByText(/does not report storage status/)).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Request persistent storage" })).toBeNull()
  })

  it("stays hidden while storage is persistent with room, or when nothing is saved yet", async () => {
    const estimate = vi.fn(async () => ({ usage: 10, quota: 100 }))
    stubStorage({ persisted: async () => true, estimate })
    const { unmount } = render(<StoragePanel />)
    await waitFor(() => expect(estimate).toHaveBeenCalled())
    expect(screen.queryByRole("region", { name: "Browser storage" })).toBeNull()
    unmount()

    stubStorage({ persisted: async () => false, estimate })
    const second = render(<StoragePanel hasSavedData={false} />)
    await waitFor(() => expect(estimate).toHaveBeenCalledTimes(2))
    expect(screen.queryByRole("region", { name: "Browser storage" })).toBeNull()
    second.unmount()
  })

  it("shows when storage is nearly full, even if persistent", async () => {
    stubStorage({ persisted: async () => true, estimate: async () => ({ usage: 90, quota: 100 }) })
    render(<StoragePanel />)
    expect(await screen.findByRole("region", { name: "Browser storage" })).toBeInTheDocument()
  })
})
