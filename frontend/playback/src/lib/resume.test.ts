import { beforeEach, describe, expect, it } from "vitest"
import { MAX_RESUME_SESSIONS, RESUME_KEY, loadResume, loadResumeSpeed, removeResume, saveResume, type MapCamera } from "./resume"

const range = { start: 1000, end: 2050 }
const camera: MapCamera = { center: [12.6, 55.6], zoom: 8.5, bearing: 0 }

describe("resume", () => {
  beforeEach(() => localStorage.clear())

  it("returns nothing for a session that was never saved", () => {
    expect(loadResume("a", range)).toBeNull()
    expect(loadResumeSpeed()).toBeNull()
  })

  it("round-trips the playhead, the map view and the speed", () => {
    saveResume({ speed: 25, session: { id: "a", time: 1500.25, range, camera } })
    expect(loadResume("a", range)).toEqual({ time: 1500.25, camera })
    expect(loadResumeSpeed()).toBe(25)
  })

  it("keeps each session's position apart", () => {
    saveResume({ speed: 1, session: { id: "a", time: 1100, range, camera } })
    saveResume({ speed: 1, session: { id: "b", time: 1900, range, camera: { ...camera, zoom: 4 } } })
    expect(loadResume("a", range)?.time).toBe(1100)
    expect(loadResume("b", range)).toEqual({ time: 1900, camera: { ...camera, zoom: 4 } })
  })

  it("keeps the stored map view when the map has none to report", () => {
    saveResume({ speed: 1, session: { id: "a", time: 1100, range, camera } })
    saveResume({ speed: 1, session: { id: "a", time: 1200, range, camera: null } })
    expect(loadResume("a", range)).toEqual({ time: 1200, camera })
  })

  it("writes only the speed when no session is open", () => {
    saveResume({ speed: 1, session: { id: "a", time: 1100, range, camera } })
    saveResume({ speed: 5, session: null })
    expect(loadResumeSpeed()).toBe(5)
    expect(loadResume("a", range)?.time).toBe(1100)
  })

  it("does not apply a position saved on another timeline, nor carry its map view over", () => {
    saveResume({ speed: 1, session: { id: "capture:x", time: 30, range: { start: 0, end: 600 }, camera } })
    const aligned = { start: 64000, end: 65200 }
    expect(loadResume("capture:x", aligned)).toBeNull()
    // The same id on a new timeline starts a fresh record: the old camera described other content.
    saveResume({ speed: 1, session: { id: "capture:x", time: 64100, range: aligned, camera: null } })
    expect(loadResume("capture:x", aligned)).toEqual({ time: 64100 })
  })

  it("forgets a removed session and leaves the others", () => {
    saveResume({ speed: 1, session: { id: "a", time: 1100, range, camera } })
    saveResume({ speed: 1, session: { id: "b", time: 1200, range, camera } })
    removeResume("a")
    expect(loadResume("a", range)).toBeNull()
    expect(loadResume("b", range)?.time).toBe(1200)
    removeResume("missing") // not an error
  })

  it("remembers a bounded number of sessions, dropping the ones saved longest ago", () => {
    for (let i = 0; i < MAX_RESUME_SESSIONS + 5; i++) {
      saveResume({ speed: 1, session: { id: `s${i}`, time: 1000 + i, range, camera: null } }, localStorage, 1000 + i)
    }
    // Saving an old one again makes it recent.
    saveResume({ speed: 1, session: { id: "s5", time: 1234, range, camera: null } }, localStorage, 9999)
    const stored = Object.keys((JSON.parse(localStorage.getItem(RESUME_KEY)!) as { sessions: object }).sessions)
    expect(stored).toHaveLength(MAX_RESUME_SESSIONS)
    expect(loadResume("s0", range)).toBeNull()
    expect(loadResume("s4", range)).toBeNull()
    expect(loadResume("s5", range)?.time).toBe(1234)
    expect(loadResume(`s${MAX_RESUME_SESSIONS + 4}`, range)).not.toBeNull()
  })

  it("ignores unusable stored values instead of trusting them", () => {
    localStorage.setItem(RESUME_KEY, "{not json")
    expect(loadResume("a", range)).toBeNull()
    expect(loadResumeSpeed()).toBeNull()

    localStorage.setItem(
      RESUME_KEY,
      JSON.stringify({
        speed: 0,
        sessions: {
          noTime: { range: [1000, 2050] },
          noRange: { time: 1100 },
          badCamera: { time: 1100, range: [1000, 2050], camera: { center: [500, 55], zoom: 8, bearing: 0 } },
          badZoom: { time: 1100, range: [1000, 2050], camera: { center: [12, 55], zoom: "8" } },
          noBearing: { time: 1100, range: [1000, 2050], camera: { center: [12, 55], zoom: 8 } },
        },
      }),
    )
    expect(loadResumeSpeed()).toBeNull()
    expect(loadResume("noTime", range)).toBeNull()
    expect(loadResume("noRange", range)).toBeNull()
    expect(loadResume("badCamera", range)).toEqual({ time: 1100 })
    expect(loadResume("badZoom", range)).toEqual({ time: 1100 })
    expect(loadResume("noBearing", range)).toEqual({ time: 1100, camera: { center: [12, 55], zoom: 8, bearing: 0 } })
    // An id that is a property of every object is not a saved session.
    expect(loadResume("toString", range)).toBeNull()
  })

  it("never throws when storage is unavailable", () => {
    const broken = {
      getItem: () => {
        throw new Error("blocked")
      },
      setItem: () => {
        throw new Error("blocked")
      },
    }
    expect(loadResume("a", range, broken)).toBeNull()
    expect(loadResumeSpeed(broken)).toBeNull()
    expect(() => saveResume({ speed: 1, session: { id: "a", time: 1100, range, camera } }, broken)).not.toThrow()
    expect(() => removeResume("a", broken)).not.toThrow()
    expect(() => saveResume({ speed: 1, session: null }, undefined)).not.toThrow()
  })
})
