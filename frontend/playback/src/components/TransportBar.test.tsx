import { act, render, screen, fireEvent } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { useEffect } from "react"
import { describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import { useHotkeys, type HotkeyHandlers } from "@/hooks/use-hotkeys"
import { PlaybackEngine, type EngineClock } from "@/lib/playback-engine"
import { trafficDensity } from "@/lib/traffic-density"
import { TransportBar } from "./TransportBar"

const clock: EngineClock = { now: () => 0, raf: () => 1, caf: () => {} }

function setup(enabled = true) {
  const engine = new PlaybackEngine(clock)
  engine.setRange(1000, 2000)
  render(
    <TooltipProvider>
      <TransportBar engine={engine} enabled={enabled} />
    </TooltipProvider>,
  )
  return engine
}

describe("TransportBar", () => {
  it("play/pause toggles the engine and the accessible name", async () => {
    const user = userEvent.setup()
    const engine = setup()
    await user.click(screen.getByRole("button", { name: "Play" }))
    expect(engine.getSnapshot().playing).toBe(true)
    await user.click(screen.getByRole("button", { name: "Pause" }))
    expect(engine.getSnapshot().playing).toBe(false)
  })

  it("offers Live only for a recording in progress, and follows it from anywhere", async () => {
    const user = userEvent.setup()
    const engine = setup()
    expect(screen.queryByTestId("live-control")).toBeNull()
    act(() => engine.setLive(true))
    const live = screen.getByRole("button", { name: "Go live" })
    // A command, not a toggle: the name stays and the state is its description.
    expect(live).not.toHaveAttribute("aria-pressed")
    expect(live).toHaveAccessibleDescription("Behind live")
    engine.seek(1200)
    await user.click(live)
    expect(engine.time).toBe(2000)
    expect(engine.getSnapshot()).toMatchObject({ playing: true, following: true })
    expect(screen.getByRole("button", { name: "Go live" })).toHaveAccessibleDescription("Following live")
    // The state is announced politely when it changes.
    expect(screen.getByText("Following live")).toHaveAttribute("aria-live", "polite")
    // Pausing leaves live.
    await user.click(screen.getByRole("button", { name: "Pause" }))
    expect(screen.getByRole("button", { name: "Go live" })).toHaveAccessibleDescription("Behind live")
    act(() => engine.setLive(false))
    expect(screen.queryByTestId("live-control")).toBeNull()
  })

  it("shows a live recording whose plugin stopped uploading as paused", () => {
    const engine = new PlaybackEngine(clock)
    engine.setRange(1000, 2000)
    engine.setLive(true)
    render(
      <TooltipProvider>
        <TransportBar engine={engine} enabled livePaused />
      </TooltipProvider>,
    )
    const live = screen.getByRole("button", { name: "Paused, go live" })
    expect(live).toHaveTextContent("Paused")
    expect(live).toHaveAccessibleDescription("Recording paused: no new data from the controller's plugin")
  })

  it("±10 s buttons skip relative to the current time", async () => {
    const user = userEvent.setup()
    const engine = setup()
    engine.seek(1500)
    await user.click(screen.getByRole("button", { name: "Forward 10 seconds" }))
    expect(engine.time).toBe(1510)
    await user.click(screen.getByRole("button", { name: "Back 10 seconds" }))
    await user.click(screen.getByRole("button", { name: "Back 10 seconds" }))
    expect(engine.time).toBe(1490)
  })

  it("offers 1, 5, 25x and the custom speed (100x by default) and applies the choice", async () => {
    const user = userEvent.setup()
    const engine = setup()
    const group = screen.getByRole("radiogroup", { name: "Playback speed" })
    const labels = Array.from(group.querySelectorAll("[role=radio]")).map((b) => b.getAttribute("aria-label"))
    expect(labels).toEqual(["1x speed", "5x speed", "25x speed", "100x speed"])
    await user.click(screen.getByRole("radio", { name: "25x speed" }))
    expect(engine.getSnapshot().speed).toBe(25)
    await user.click(screen.getByRole("radio", { name: "100x speed" }))
    expect(engine.getSnapshot().speed).toBe(100)
  })

  it("right-clicking the custom speed sets a new speed, clamped to 1-1000x", async () => {
    const user = userEvent.setup()
    const engine = new PlaybackEngine(clock)
    engine.setRange(1000, 2000)
    const onCustom = vi.fn()
    const { rerender } = render(
      <TooltipProvider>
        <TransportBar engine={engine} enabled customSpeed={100} onCustomSpeedChange={onCustom} />
      </TooltipProvider>,
    )
    fireEvent.contextMenu(screen.getByTestId("custom-speed"))
    const input = await screen.findByLabelText("Custom speed")
    await user.clear(input)
    await user.type(input, "250{Enter}")
    expect(onCustom).toHaveBeenLastCalledWith(250)
    expect(engine.getSnapshot().speed).toBe(250)
    expect(screen.queryByLabelText("Custom speed")).toBeNull()

    rerender(
      <TooltipProvider>
        <TransportBar engine={engine} enabled customSpeed={250} onCustomSpeedChange={onCustom} />
      </TooltipProvider>,
    )
    expect(screen.getByRole("radio", { name: "250x speed" })).toHaveAttribute("aria-checked", "true")

    fireEvent.contextMenu(screen.getByTestId("custom-speed"))
    const again = await screen.findByLabelText("Custom speed")
    await user.clear(again)
    await user.type(again, "5000{Enter}")
    expect(onCustom).toHaveBeenLastCalledWith(1000)
  })

  it("timeline is a labelled slider; keyboard scrubbing seeks and keeps playing state", async () => {
    const user = userEvent.setup()
    const engine = setup()
    engine.seek(1500)
    engine.play()
    const slider = await screen.findByRole("slider", { name: "Playback position" })
    expect(slider).toHaveAttribute("aria-valuemin", "1000")
    expect(slider).toHaveAttribute("aria-valuemax", "2000")
    slider.focus()
    await user.keyboard("{ArrowRight}")
    expect(engine.time).toBeGreaterThan(1500)
    // scrub ended on commit, and playback that was running resumes
    expect(engine.getSnapshot().scrubbing).toBe(false)
    expect(engine.getSnapshot().playing).toBe(true)
  })

  it("shows session start, end and current wall-clock time as readable text", () => {
    setup()
    expect(screen.getByTestId("session-start")).toHaveTextContent("00:16:40")
    expect(screen.getByTestId("session-end")).toHaveTextContent("00:33:20")
    expect(screen.getByTestId("current-time")).toHaveTextContent("00:16:40")
    for (const id of ["session-start", "session-end", "current-time"]) {
      expect(screen.getByTestId(id).closest("[aria-hidden=true]")).toBeNull()
    }
  })

  it("keeps the thumb and clock on the latest scrub when a throttled tick also arrives", () => {
    vi.useFakeTimers()
    try {
      const engine = setup()
      act(() => engine.seek(1500))
      const slider = screen.getByRole("slider", { name: "Playback position" })
      slider.focus()
      const stepRight = () => {
        fireEvent.keyDown(slider, { key: "ArrowRight" })
        fireEvent.keyUp(slider, { key: "ArrowRight" })
      }

      stepRight()
      act(() => {
        vi.advanceTimersByTime(100)
        stepRight()
      })

      expect(engine.time).toBe(1502)
      expect(slider).toHaveAttribute("aria-valuenow", "1502")
      expect(screen.getByTestId("current-time")).toHaveTextContent("00:25:02")
    } finally {
      vi.useRealTimers()
    }
  })

  it("is disabled without a session, and the play button drops the ink primary style", () => {
    setup(false)
    expect(screen.getByRole("button", { name: "Play" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Play" })).toHaveAttribute("data-variant", "secondary")
    expect(screen.getByRole("slider")).toHaveAttribute("data-disabled")
  })
})

describe("Traffic density strip", () => {
  it("draws the profile and jumps to the busiest window", async () => {
    const user = userEvent.setup()
    const engine = new PlaybackEngine(clock)
    engine.setRange(0, 3600)
    const density = trafficDensity([{ start: 1800, end: 2400 }, { start: 1800, end: 2400 }, { start: 0, end: 60 }], 0, 3600)
    render(
      <TooltipProvider>
        <TransportBar engine={engine} enabled density={density} />
      </TooltipProvider>,
    )
    expect(screen.getByTestId("traffic-density").querySelectorAll("rect").length).toBeGreaterThan(0)
    await user.click(screen.getByRole("button", { name: /Jump to the busiest 10 minutes, 00:30:00, up to 2 aircraft/ }))
    expect(engine.time).toBe(1800)
  })

  it("stays empty (but keeps its height) without a session", () => {
    const engine = new PlaybackEngine(clock)
    engine.setRange(0, 3600)
    render(
      <TooltipProvider>
        <TransportBar engine={engine} enabled={false} density={trafficDensity([{ start: 0, end: 600 }], 0, 3600)} />
      </TooltipProvider>,
    )
    expect(screen.getByTestId("traffic-density").querySelector("rect")).toBeNull()
    expect(screen.queryByTestId("density-peak")).toBeNull()
  })
})

function Harness({ handlers, characterKeys }: { handlers: HotkeyHandlers; characterKeys?: boolean }) {
  useHotkeys(handlers, true, { characterKeys })
  useEffect(() => {}, [])
  return (
    <div>
      <input aria-label="field" />
      <textarea aria-label="area" />
      <button>btn</button>
    </div>
  )
}

const handlers = (): HotkeyHandlers => ({
  togglePlay: vi.fn(),
  skip: vi.fn(),
  speedStep: vi.fn(),
  toggleFollow: vi.fn(),
  fitTraffic: vi.fn(),
  focusSearch: vi.fn(),
  clearSelection: vi.fn(),
  showHelp: vi.fn(),
  stepEvent: vi.fn(),
})

describe("useHotkeys", () => {
  it("maps shortcuts on the document", async () => {
    const h = handlers()
    render(<Harness handlers={h} />)
    fireEvent.keyDown(document.body, { key: " " })
    fireEvent.keyDown(document.body, { key: "ArrowLeft" })
    fireEvent.keyDown(document.body, { key: "ArrowRight", shiftKey: true })
    fireEvent.keyDown(document.body, { key: "+" })
    fireEvent.keyDown(document.body, { key: "-" })
    fireEvent.keyDown(document.body, { key: "f" })
    fireEvent.keyDown(document.body, { key: "t" })
    fireEvent.keyDown(document.body, { key: "/" })
    fireEvent.keyDown(document.body, { key: "Escape" })
    fireEvent.keyDown(document.body, { key: "?" })
    fireEvent.keyDown(document.body, { key: "]" })
    fireEvent.keyDown(document.body, { key: "[" })
    expect(h.stepEvent).toHaveBeenNthCalledWith(1, 1)
    expect(h.stepEvent).toHaveBeenNthCalledWith(2, -1)
    expect(h.togglePlay).toHaveBeenCalledTimes(1)
    expect(h.skip).toHaveBeenNthCalledWith(1, -10)
    expect(h.skip).toHaveBeenNthCalledWith(2, 60)
    expect(h.speedStep).toHaveBeenNthCalledWith(1, 1)
    expect(h.speedStep).toHaveBeenNthCalledWith(2, -1)
    expect(h.toggleFollow).toHaveBeenCalled()
    expect(h.fitTraffic).toHaveBeenCalled()
    expect(h.focusSearch).toHaveBeenCalled()
    expect(h.clearSelection).toHaveBeenCalled()
    expect(h.showHelp).toHaveBeenCalled()
  })

  it("ignores keys typed into inputs and textareas, and modified keys", async () => {
    const user = userEvent.setup()
    const h = handlers()
    render(<Harness handlers={h} />)
    await user.type(screen.getByLabelText("field"), " f t / -+ ")
    await user.type(screen.getByLabelText("area"), "{ArrowLeft}{ArrowRight} f")
    fireEvent.keyDown(document.body, { key: " ", ctrlKey: true })
    fireEvent.keyDown(document.body, { key: "f", metaKey: true })
    for (const fn of Object.values(h)) expect(fn).not.toHaveBeenCalled()
  })

  it("only responds to Space, arrows and Esc when single-key shortcuts are off (WCAG 2.1.4)", () => {
    const h = handlers()
    render(<Harness handlers={h} characterKeys={false} />)
    for (const key of ["k", "j", "l", "f", "t", "/", "?", "+", "-", ",", "."]) fireEvent.keyDown(document.body, { key })
    expect(h.togglePlay).not.toHaveBeenCalled()
    expect(h.skip).not.toHaveBeenCalled()
    expect(h.speedStep).not.toHaveBeenCalled()
    expect(h.toggleFollow).not.toHaveBeenCalled()
    expect(h.fitTraffic).not.toHaveBeenCalled()
    expect(h.focusSearch).not.toHaveBeenCalled()
    expect(h.showHelp).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, { key: " " })
    fireEvent.keyDown(document.body, { key: "ArrowLeft" })
    fireEvent.keyDown(document.body, { key: "Escape" })
    expect(h.togglePlay).toHaveBeenCalledTimes(1)
    expect(h.skip).toHaveBeenCalledWith(-10)
    expect(h.clearSelection).toHaveBeenCalledTimes(1)
  })

  it("handles arrows and +/- from a focused element that does not consume them", () => {
    const h = handlers()
    render(
      <>
        <Harness handlers={h} />
        <div tabIndex={0} data-testid="map" />
      </>,
    )
    const map = screen.getByTestId("map")
    map.focus()
    fireEvent.keyDown(map, { key: "ArrowRight" })
    fireEvent.keyDown(map, { key: "+" })
    expect(h.skip).toHaveBeenCalledWith(10)
    expect(h.speedStep).toHaveBeenCalledWith(1)
  })

  it("does not double-fire Space on a focused button (it activates natively)", () => {
    const h = handlers()
    render(<Harness handlers={h} />)
    screen.getByRole("button", { name: "btn" }).focus()
    fireEvent.keyDown(screen.getByRole("button", { name: "btn" }), { key: " " })
    expect(h.togglePlay).not.toHaveBeenCalled()
  })
})
