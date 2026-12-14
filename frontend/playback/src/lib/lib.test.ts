import { describe, expect, it } from "vitest"
import type { AircraftState, Session } from "./core-types"
import { readMapConfig, normalisePmtilesUrl, DEFAULT_GLYPHS_URL } from "./config"
import { isAbortError, isQuotaError } from "./errors"
import { formatAltitude, formatBytes, formatClock, formatDuration, formatHeading } from "./format"
import { boundsOfSession, boundsOfStates, buildPointCollection, buildTrailCollection } from "./geo"
import { DEFAULT_SETTINGS, loadSettings, saveSettings } from "./settings"
import { buildTrackIndex, searchTracks } from "./track-index"
import { buildStyle } from "./map-style"
import { validateStyleMin } from "@maplibre/maplibre-gl-style-spec"

const state = (over: Partial<AircraftState> = {}): AircraftState => ({
  trackId: "t1",
  callsign: "SAS123",
  lat: 55.6,
  lon: 12.6,
  altitude: 35000,
  speed: 450,
  heading: 90,
  trail: [
    [55.5, 12.4],
    [55.6, 12.6],
  ],
  ...over,
})

describe("format", () => {
  it("formats log clock and wraps after midnight", () => {
    expect(formatClock(64909)).toBe("18:01:49")
    expect(formatClock(86405)).toBe("00:00:05")
    expect(formatClock(NaN)).toBe("--:--:--")
  })
  it("formats durations, altitude, heading and bytes", () => {
    expect(formatDuration(3725)).toBe("1:02:05")
    expect(formatDuration(65)).toBe("1:05")
    expect(formatAltitude(35000)).toBe("FL350")
    expect(formatAltitude(2400)).toBe("2,400 ft")
    expect(formatHeading(0)).toBe("360°")
    expect(formatHeading(7)).toBe("007°")
    expect(formatBytes(234688733)).toBe("224 MB")
  })
})

describe("map config", () => {
  it("treats unset or blank VITE_PMTILES_URL as unconfigured (no fallback map)", () => {
    expect(readMapConfig({}).pmtilesUrl).toBeNull()
    expect(readMapConfig({ VITE_PMTILES_URL: "   " }).pmtilesUrl).toBeNull()
  })
  it("normalises the URL and flavor", () => {
    expect(normalisePmtilesUrl("pmtiles://https://x.test/a.pmtiles")).toBe("https://x.test/a.pmtiles")
    const c = readMapConfig({ VITE_PMTILES_URL: "https://x.test/a.pmtiles", VITE_MAP_FLAVOR: "Black" })
    expect(c.flavor).toBe("black")
    expect(c.spriteUrl.endsWith("/black")).toBe(true)
    expect(c.glyphsUrl).toBe(DEFAULT_GLYPHS_URL)
    expect(readMapConfig({ VITE_MAP_FLAVOR: "neon" }).flavor).toBe("dark")
  })
  it("builds a basemap-free style when unconfigured and a protomaps style when configured", () => {
    const none = buildStyle(readMapConfig({}))
    expect(Object.keys(none.sources)).toHaveLength(0)
    expect(none.layers.map((l) => l.id)).toEqual(["background"])
    const some = buildStyle(readMapConfig({ VITE_PMTILES_URL: "https://x.test/a.pmtiles" }))
    expect(some.sources.protomaps).toMatchObject({ type: "vector", url: "pmtiles://https://x.test/a.pmtiles" })
    expect(some.layers.length).toBeGreaterThan(20)
  })
  it("outline mode shows only land/sea, coastline, borders and a few names; detailed shows everything", () => {
    const cfg = readMapConfig({ VITE_PMTILES_URL: "https://x.test/a.pmtiles" })
    const visible = (mode: "outline" | "detailed", names: boolean) =>
      buildStyle(cfg, mode, names)
        .layers.filter((l) => (l.layout as { visibility?: string } | undefined)?.visibility !== "none")
        .map((l) => l.id)
    const outline = visible("outline", true)
    expect(outline).toEqual(expect.arrayContaining(["earth", "water", "es-outline-coast", "es-aerodrome", "es-runway", "es-taxiway", "es-taxiway-label", "boundaries_country", "places_country", "places_locality"]))
    expect(outline.some((id) => id.startsWith("roads"))).toBe(false)
    expect(outline).not.toContain("buildings")
    expect(outline).not.toContain("pois")
    expect(visible("outline", false).some((id) => id.startsWith("places"))).toBe(false)
    const detailed = visible("detailed", true)
    expect(detailed).toContain("roads_shields")
    expect(detailed).not.toContain("es-outline-coast")
    expect(detailed).not.toContain("es-runway")
    expect(visible("detailed", false).some((id) => id.startsWith("places"))).toBe(false)
  })
  it("produces a valid MapLibre style in both modes", () => {
    const cfg = readMapConfig({ VITE_PMTILES_URL: "https://x.test/a.pmtiles" })
    for (const mode of ["outline", "detailed"] as const) {
      const errors = validateStyleMin(buildStyle(cfg, mode, true) as never).map((e) => e.message)
      expect(errors).toEqual([])
    }
  })
})

describe("errors", () => {
  it("detects quota and abort errors", () => {
    expect(isQuotaError(new DOMException("full", "QuotaExceededError"))).toBe(true)
    expect(isQuotaError({ message: "The quota has been exceeded" })).toBe(true)
    expect(isQuotaError(new Error("nope"))).toBe(false)
    expect(isAbortError(new DOMException("x", "AbortError"))).toBe(true)
  })
})

describe("geo", () => {
  it("builds [lon,lat] point features with heading, labels and selection flag", () => {
    const fc = buildPointCollection([state(), state({ trackId: "t2", callsign: "DLH1" })], "t2")
    expect(fc.features).toHaveLength(2)
    expect(fc.features[0].geometry.coordinates).toEqual([12.6, 55.6])
    expect(fc.features[0].properties).toMatchObject({ heading: 90, callsign: "SAS123", level: "350", speed: "450", selected: 0 })
    expect(fc.features[1].properties.selected).toBe(1)
  })
  it("flips the core's [lat,lon] trail into [lon,lat] lines and skips empty trails", () => {
    const fc = buildTrailCollection([state(), state({ trackId: "t3", trail: [] })], null)
    expect(fc.features).toHaveLength(1)
    expect(fc.features[0].geometry.coordinates).toEqual([
      [12.4, 55.5],
      [12.6, 55.6],
    ])
  })
  it("drops non-finite positions and computes bounds", () => {
    expect(buildPointCollection([state({ lat: NaN })], null).features).toHaveLength(0)
    expect(boundsOfStates([state(), state({ lat: 50, lon: 10 })])).toEqual([
      [10, 50],
      [12.6, 55.6],
    ])
    expect(boundsOfStates([])).toBeNull()
  })
  it("computes session bounds across tracks", () => {
    const pt = (lat: number, lon: number) => ({ time: 0, lat, lon, altitude: 0, speed: 0, heading: 0, source: "standard" as const })
    const session = { tracks: [{ id: "a", callsign: "A", points: [pt(1, 2), pt(3, 4)] }, { id: "b", callsign: "B", points: [pt(-1, 0)] }] } as unknown as Session
    expect(boundsOfSession(session)).toEqual([
      [0, -1],
      [4, 3],
    ])
  })
})

describe("track search", () => {
  const mk = (id: string, callsign: string, t0: number, t1: number) => ({
    id,
    callsign,
    points: [
      { time: t0, lat: 0, lon: 0, altitude: 0, speed: 0, heading: 0, source: "standard" as const },
      { time: t1, lat: 0, lon: 0, altitude: 0, speed: 0, heading: 0, source: "standard" as const },
    ],
  })
  const session = { tracks: [mk("1", "SAS123", 10, 20), mk("2", "DLH9SAS", 5, 50), mk("3", "KLM1", 0, 5)] } as unknown as Session
  const index = buildTrackIndex(session)

  it("ranks prefix matches above substring matches, case/space insensitive", () => {
    const { results, total } = searchTracks(index, " sas ")
    expect(total).toBe(2)
    expect(results.map((r) => r.callsign)).toEqual(["SAS123", "DLH9SAS"])
  })
  it("returns nothing for an empty query and exposes time spans", () => {
    expect(searchTracks(index, "").total).toBe(0)
    expect(index.entries.find((e) => e.id === "2")).toMatchObject({ start: 5, end: 50 })
  })
})

describe("settings persistence", () => {
  it("round-trips and rejects invalid stored values", () => {
    const mem = new Map<string, string>()
    const store = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => void mem.set(k, v) }
    const settings = { interpolate: true, trailSeconds: 300, leader: { unit: "min", length: 2 }, labels: "callsign", levelOffArc: false, showHolds: false, showAirspace: false, onlineSectors: true, sectorLevel: 245, loadMedia: false, basemap: "detailed", placeNames: false, transitionAltitude: 6000, glidePathDeg: 3.5, separation: DEFAULT_SETTINGS.separation, customSpeed: 40, characterShortcuts: false } as const
    saveSettings(settings, store)
    expect(loadSettings(store)).toEqual(settings)
    mem.set([...mem.keys()][0], JSON.stringify({ interpolate: "yes", trailSeconds: 7, labels: "x", onlineSectors: "yes", sectorLevel: 999 }))
    expect(loadSettings(store)).toEqual(DEFAULT_SETTINGS)
    expect(loadSettings(undefined)).toEqual(DEFAULT_SETTINGS)
  })
})

describe("playback speeds", () => {
  it("steps through 1, 5, 25x and the custom speed in ascending order", async () => {
    const { stepSpeed, clampCustomSpeed } = await import("./settings")
    expect(stepSpeed(1, 1, 100)).toBe(5)
    expect(stepSpeed(25, 1, 100)).toBe(100)
    expect(stepSpeed(100, 1, 100)).toBe(100)
    expect(stepSpeed(1, -1, 100)).toBe(1)
    expect(stepSpeed(25, -1, 10)).toBe(10) // a custom speed below 25 slots in between
    expect(stepSpeed(40, -1, 100)).toBe(25) // from a speed not in the list
    expect(clampCustomSpeed(0)).toBe(1)
    expect(clampCustomSpeed(12.6)).toBe(13)
    expect(clampCustomSpeed(99999)).toBe(1000)
    expect(clampCustomSpeed(NaN)).toBeNull()
  })
})

describe("transition altitude setting", () => {
  const mem = new Map<string, string>()
  const store = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => void mem.set(k, v) }
  it("defaults to 5000 ft, persists, and clamps stored values to 1000-18000", () => {
    expect(DEFAULT_SETTINGS.transitionAltitude).toBe(5000)
    saveSettings({ ...DEFAULT_SETTINGS, transitionAltitude: 7000 }, store)
    expect(loadSettings(store).transitionAltitude).toBe(7000)
    saveSettings({ ...DEFAULT_SETTINGS, transitionAltitude: 99999 }, store)
    expect(loadSettings(store).transitionAltitude).toBe(18000)
    saveSettings({ ...DEFAULT_SETTINGS, transitionAltitude: 10 }, store)
    expect(loadSettings(store).transitionAltitude).toBe(1000)
    mem.set([...mem.keys()][0], JSON.stringify({ transitionAltitude: "high" }))
    expect(loadSettings(store).transitionAltitude).toBe(5000)
  })
})

describe("separation settings", () => {
  const mem = new Map<string, string>()
  const store = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => void mem.set(k, v) }
  it("defaults: automatic on, 1 NM / 500 ft margins, aerodrome exclusion on (2000 ft AGL, 8 NM)", () => {
    expect(DEFAULT_SETTINGS.separation).toEqual({
      auto: true,
      marginNm: 1,
      marginFt: 500,
      excludeAerodrome: true,
      aerodromeAglFt: 2000,
      aerodromeRadiusNm: 8,
      final: { enabled: true, minimumNm: 2.5, withinNm: 10, lateralNm: 1, trackToleranceDeg: 20, maxHeightFt: 4000, airports: {} },
    })
  })
  it("persists and sanitises stored values", () => {
    saveSettings({ ...DEFAULT_SETTINGS, separation: { ...DEFAULT_SETTINGS.separation, auto: false, aerodromeRadiusNm: 5 } }, store)
    expect(loadSettings(store).separation).toMatchObject({ auto: false, aerodromeRadiusNm: 5, excludeAerodrome: true })
    mem.set([...mem.keys()][0], JSON.stringify({ separation: { auto: "no", marginNm: -3, aerodromeAglFt: 1e9, excludeAerodrome: false } }))
    expect(loadSettings(store).separation).toEqual({ ...DEFAULT_SETTINGS.separation, marginNm: 0, aerodromeAglFt: 10000, excludeAerodrome: false })
  })
  it("sanitises the reduced final settings (clamped numbers, per-airport entries)", () => {
    saveSettings(DEFAULT_SETTINGS, store)
    mem.set([...mem.keys()][0], JSON.stringify({ separation: { final: { enabled: false, minimumNm: 99, withinNm: "x", lateralNm: 0, trackToleranceDeg: 200, maxHeightFt: 1,
      airports: { EKCH: { enabled: false, runways: ["22L", 5, "bad"] }, ekxx: { enabled: false }, EKBI: { runways: ["09"] }, EKAA: {}, EKAB: null } } } }))
    expect(loadSettings(store).separation.final).toEqual({
      enabled: false,
      minimumNm: 5,
      withinNm: 10,
      lateralNm: 0.1,
      trackToleranceDeg: 90,
      maxHeightFt: 500,
      airports: { EKCH: { enabled: false, runways: ["22L"] }, EKBI: { runways: ["09"] } },
    })
  })
})
