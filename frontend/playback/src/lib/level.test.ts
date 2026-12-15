import { describe, expect, it } from "vitest"
import { clampTransitionAltitude, formatLevel, formatLevelShort } from "./level"

const TA = { transitionAltitude: 5000 }

describe("formatLevel", () => {
  it("shows a flight level from pressure altitude at and above the transition altitude", () => {
    expect(formatLevel({ altitude: 36326, pressureAltitude: 35998 }, TA)).toBe("FL360")
    expect(formatLevel({ altitude: 4980, pressureAltitude: 5000 }, TA)).toBe("FL050")
    expect(formatLevelShort({ altitude: 36326, pressureAltitude: 35998 }, TA)).toBe("360")
  })
  it("shows true altitude below the transition altitude", () => {
    expect(formatLevel({ altitude: 4012, pressureAltitude: 3890 }, TA)).toBe("4,012 ft")
    expect(formatLevelShort({ altitude: 4012, pressureAltitude: 3890 }, TA)).toBe("A40")
    expect(formatLevelShort({ altitude: 480 }, TA)).toBe("A05")
  })
  it("decides on pressure altitude, not true altitude, at the boundary", () => {
    // true altitude is above TA, pressure altitude below it -> still an altitude
    expect(formatLevel({ altitude: 5100, pressureAltitude: 4950 }, TA)).toBe("5,100 ft")
    // true altitude below, pressure altitude above -> flight level
    expect(formatLevel({ altitude: 4950, pressureAltitude: 5020 }, TA)).toBe("FL050")
  })
  it("falls back to true altitude when pressure altitude is unknown", () => {
    expect(formatLevel({ altitude: 12040 }, TA)).toBe("FL120")
    expect(formatLevel({ altitude: 3000 }, TA)).toBe("3,000 ft")
  })
  it("follows a custom transition altitude and handles non-finite input", () => {
    expect(formatLevel({ altitude: 6900, pressureAltitude: 7000 }, { transitionAltitude: 7000 })).toBe("FL070")
    expect(formatLevel({ altitude: 6900, pressureAltitude: 6990 }, { transitionAltitude: 7000 })).toBe("6,900 ft")
    expect(formatLevel({ altitude: NaN }, TA)).toBe("—")
    expect(formatLevelShort({ altitude: NaN }, TA)).toBe("---")
    expect(formatLevel({ altitude: NaN, pressureAltitude: 3000 }, TA)).toBe("3,000 ft")
    expect(formatLevelShort({ altitude: NaN, pressureAltitude: 3000 }, TA)).toBe("A30")
    expect(formatLevel({ altitude: NaN, pressureAltitude: 9000 }, TA)).toBe("FL090")
  })
  it("clamps the setting", () => {
    expect(clampTransitionAltitude(500)).toBe(1000)
    expect(clampTransitionAltitude(25000)).toBe(18000)
    expect(clampTransitionAltitude(NaN)).toBe(5000)
    expect(clampTransitionAltitude(4500.4)).toBe(4500)
  })
})
