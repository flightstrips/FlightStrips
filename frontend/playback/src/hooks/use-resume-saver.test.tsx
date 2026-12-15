import { renderHook } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { PlaybackEngine } from "@/lib/playback-engine"
import { RESUME_KEY, loadResume, loadResumeSpeed, type MapCamera } from "@/lib/resume"
import { RESUME_SAVE_DELAY_MS, useResumeSaver, type ResumeTarget } from "./use-resume-saver"

const range = { start: 1000, end: 2000 }
const camera: MapCamera = { center: [12, 55], zoom: 7, bearing: 0 }

function setup(target: ResumeTarget = { sessionId: "a", camera }) {
  const engine = new PlaybackEngine()
  engine.setRange(range.start, range.end)
  const current = { target }
  const hook = renderHook(() => useResumeSaver(engine, () => current.target))
  return { engine, current, ...hook }
}

const setVisibility = (state: DocumentVisibilityState) => {
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state })
  document.dispatchEvent(new Event("visibilitychange"))
}

describe("useResumeSaver", () => {
  beforeEach(() => {
    localStorage.clear()
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(document, "visibilityState") // back to jsdom's own getter on Document.prototype
  })

  it("writes nothing while nothing changes", () => {
    setup()
    vi.advanceTimersByTime(RESUME_SAVE_DELAY_MS * 3)
    window.dispatchEvent(new Event("pagehide"))
    expect(localStorage.getItem(RESUME_KEY)).toBeNull()
  })

  it("writes a change once the delay has passed, not before", () => {
    const { engine } = setup()
    engine.seek(1500)
    vi.advanceTimersByTime(RESUME_SAVE_DELAY_MS - 1)
    expect(localStorage.getItem(RESUME_KEY)).toBeNull()
    vi.advanceTimersByTime(1)
    expect(loadResume("a", range)).toEqual({ time: 1500, camera })
  })

  it("folds a run of changes (a playing clock) into one write per delay", () => {
    const { engine } = setup()
    const setItem = vi.spyOn(Storage.prototype, "setItem")
    try {
      for (let t = 1001; t <= 1100; t++) engine.seek(t)
      vi.advanceTimersByTime(RESUME_SAVE_DELAY_MS)
      expect(setItem).toHaveBeenCalledTimes(1)
      expect(loadResume("a", range)?.time).toBe(1100)
      // The next change starts a new delay.
      engine.seek(1200)
      vi.advanceTimersByTime(RESUME_SAVE_DELAY_MS)
      expect(setItem).toHaveBeenCalledTimes(2)
    } finally {
      setItem.mockRestore()
    }
  })

  it("writes at once when the page is left, and when the tab is hidden", () => {
    const { engine } = setup()
    engine.seek(1300)
    window.dispatchEvent(new Event("pagehide"))
    expect(loadResume("a", range)?.time).toBe(1300)

    engine.seek(1400)
    setVisibility("visible") // coming back writes nothing
    expect(loadResume("a", range)?.time).toBe(1300)
    setVisibility("hidden")
    expect(loadResume("a", range)?.time).toBe(1400)
  })

  it("saves the speed and a map move, which the engine's clock does not report", () => {
    const { engine, current, result } = setup({ sessionId: "a", camera: null })
    engine.setSpeed(25)
    result.current.flush()
    expect(loadResumeSpeed()).toBe(25)
    expect(loadResume("a", range)).toEqual({ time: 1000 })

    current.target = { sessionId: "a", camera }
    result.current.touch()
    vi.advanceTimersByTime(RESUME_SAVE_DELAY_MS)
    expect(loadResume("a", range)).toEqual({ time: 1000, camera })
  })

  it("saves only the speed for a session that cannot be opened again", () => {
    const { engine, result } = setup({ sessionId: null, camera })
    engine.seek(1500)
    engine.setSpeed(5)
    result.current.flush()
    expect(loadResumeSpeed()).toBe(5)
    expect(JSON.parse(localStorage.getItem(RESUME_KEY)!)).toEqual({ speed: 5, sessions: {} })
  })

  it("writes what is pending when it unmounts, and stops listening", () => {
    const { engine, unmount } = setup()
    engine.seek(1600)
    unmount()
    expect(loadResume("a", range)?.time).toBe(1600)
    engine.seek(1700)
    vi.advanceTimersByTime(RESUME_SAVE_DELAY_MS * 2)
    window.dispatchEvent(new Event("pagehide"))
    expect(loadResume("a", range)?.time).toBe(1600)
  })
})
