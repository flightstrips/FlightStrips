import { act, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import type { Session } from "@/lib/core-types"
import { makeSession } from "@/test/fixtures"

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
vi.mock("@/core/importer", () => ({ importRecording: vi.fn() }))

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

const intro = () => screen.queryByRole("dialog", { name: "Welcome to ESplayback" })
const tourStep = (title: string) => screen.queryByRole("dialog", { name: title })
const tabSelected = (name: string) => screen.getByRole("tab", { name }).getAttribute("aria-selected") === "true"

describe("welcome splash and tour", () => {
  beforeEach(() => {
    store.sessions.clear()
    localStorage.clear()
    window.matchMedia = ((q: string) => ({
      matches: true,
      media: q,
      addEventListener: () => {},
      removeEventListener: () => {},
    })) as unknown as typeof window.matchMedia
  })
  afterEach(() => vi.restoreAllMocks())

  it("shows on a first visit and records that it was shown", async () => {
    renderApp()
    expect(await screen.findByRole("dialog", { name: "Welcome to ESplayback" })).toBeInTheDocument()
    expect(localStorage.getItem(WELCOME_KEY)).toBe("1")
  })

  it("moves focus to the selected sidebar tab, not the page body, when skipped on first load", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.click(screen.getByRole("button", { name: "Skip" }))
    await waitFor(() => expect(intro()).toBeNull())
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("tab", { name: "Traffic" })))
  })

  it("is not shown when the flag is already set", async () => {
    localStorage.setItem(WELCOME_KEY, "1")
    renderApp()
    await screen.findByTestId("map-empty-state")
    expect(intro()).toBeNull()
  })

  it("is not shown when the browser already has saved sessions", async () => {
    store.sessions.set("sess-1", makeSession())
    renderApp()
    await screen.findByText("vtc_test")
    expect(intro()).toBeNull()
    expect(localStorage.getItem(WELCOME_KEY)).toBeNull()
  })

  it("still shows once when storage throws, and does not come back after skip", async () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new DOMException("blocked", "SecurityError")
    })
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("blocked", "SecurityError")
    })
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.click(screen.getByRole("button", { name: "Skip" }))
    await waitFor(() => expect(intro()).toBeNull())
    await act(async () => {
      await new Promise((r) => setTimeout(r, 50))
    })
    expect(intro()).toBeNull()
  })

  it("Open a recording triggers the file picker of the panel on the map", async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, "click")
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.click(screen.getByRole("button", { name: "Open a recording" }))
    await waitFor(() => expect(intro()).toBeNull())
    expect(screen.getByTestId("map-empty-state")).toBeInTheDocument()
    expect(screen.queryByRole("dialog", { name: "Library" })).toBeNull()
    await waitFor(() => expect(click.mock.contexts.some((el) => (el as HTMLInputElement).type === "file")).toBe(true))
  })

  it("tour steps through the sidebar tabs, goes back, and restores the user's tab at the end", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    // The user is on Traffic by default; make it something else to prove restoration
    await user.click(screen.getByRole("button", { name: "Skip" }))
    await user.click(screen.getByRole("tab", { name: "Events" }))
    await user.click(screen.getByRole("button", { name: "Keyboard shortcuts" }))
    await user.click(screen.getByRole("button", { name: "Welcome tour" }))
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.click(screen.getByRole("button", { name: "Show me around" }))

    expect(await screen.findByRole("dialog", { name: "Library" })).toBeInTheDocument()
    expect(screen.getByText("1 of 6")).toBeInTheDocument()
    // The Library step points at the session switcher in the header; it is not a tab.
    expect(tabSelected("Events")).toBe(true)
    expect(screen.getByRole("button", { name: "Back" })).toBeDisabled()

    await user.click(screen.getByRole("button", { name: "Next" }))
    expect(tourStep("Configuration")).toBeInTheDocument()
    expect(screen.getByText("2 of 6")).toBeInTheDocument()
    expect(tabSelected("Configuration")).toBe(true)

    await user.click(screen.getByRole("button", { name: "Next" }))
    expect(tourStep("Traffic")).toBeInTheDocument()
    expect(tabSelected("Traffic")).toBe(true)

    await user.click(screen.getByRole("button", { name: "Back" }))
    expect(tourStep("Configuration")).toBeInTheDocument()

    await user.keyboard("{ArrowRight}{ArrowRight}")
    expect(tourStep("Map tools")).toBeInTheDocument()
    await user.keyboard("{ArrowRight}")
    expect(tourStep("Separation")).toBeInTheDocument()
    await user.keyboard("{ArrowRight}")
    expect(tourStep("Playback")).toBeInTheDocument()
    expect(screen.getByText("6 of 6")).toBeInTheDocument()

    await user.click(screen.getByRole("button", { name: "Done" }))
    expect(screen.queryByTestId("tour-overlay")).toBeNull()
    expect(tabSelected("Events")).toBe(true) // restored
  })

  it("Esc skips the tour, restores the tab, and global shortcuts are paused while it is open", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.click(screen.getByRole("button", { name: "Show me around" }))
    await screen.findByRole("dialog", { name: "Library" })
    await user.keyboard("?")
    expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).toBeNull()
    await user.keyboard("{Escape}")
    expect(screen.queryByTestId("tour-overlay")).toBeNull()
    expect(tabSelected("Traffic")).toBe(true)
  })

  it("Esc closes the splash", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.keyboard("{Escape}")
    await waitFor(() => expect(intro()).toBeNull())
  })

  it("keeps focus inside the tour callout on Tab", async () => {
    const user = userEvent.setup()
    renderApp()
    await screen.findByRole("dialog", { name: "Welcome to ESplayback" })
    await user.click(screen.getByRole("button", { name: "Show me around" }))
    const callout = await screen.findByTestId("tour-callout")
    for (let i = 0; i < 6; i++) {
      await user.tab()
      expect(callout.contains(document.activeElement)).toBe(true)
    }
  })
})
