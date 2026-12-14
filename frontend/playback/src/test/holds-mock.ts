/**
 * Test double for `@/lib/holds-api` (the UI's only door into src/holds/**).
 * Usage:  vi.mock("@/lib/holds-api", async () => (await import("@/test/holds-mock")).holdsApiMock)
 * Data here is synthetic.
 */
import { vi } from "vitest"
import type { HoldAircraft, HoldDefinition, HoldSnapshot, HoldSummary } from "@/holds/types"

/** Same contract as the core: group by altitude rounded to `roundTo` feet, highest first. */
export function levelGroupsFn(aircraft: readonly HoldAircraft[], roundTo = 1000) {
  const groups = new Map<number, HoldAircraft[]>()
  for (const a of aircraft) {
    const level = Math.round(a.altitude / roundTo) * roundTo
    groups.set(level, [...(groups.get(level) ?? []), a])
  }
  return [...groups.entries()].sort((a, b) => b[0] - a[0]).map(([level, list]) => ({ level, aircraft: list }))
}

export const holdsApiMock = {
  holdSummaries: vi.fn((): HoldSummary[] => []),
  holdSnapshotAt: vi.fn((): HoldSnapshot[] => []),
  levelGroups: vi.fn(levelGroupsFn),
}

export function resetHoldsApi() {
  holdsApiMock.holdSummaries.mockReset().mockReturnValue([])
  holdsApiMock.holdSnapshotAt.mockReset().mockReturnValue([])
  holdsApiMock.levelGroups.mockReset().mockImplementation(levelGroupsFn)
}

export function hAircraft(callsign: string, over: Partial<HoldAircraft> = {}): HoldAircraft {
  const altitude = over.altitude ?? 9000
  const cleared = over.clearedLevel
  return {
    trackId: `t-${callsign}`,
    callsign,
    column: "holding",
    altitude,
    clearedLevel: cleared,
    approachCleared: false,
    vertical: "level",
    blockLow: Math.min(altitude, cleared ?? altitude),
    blockHigh: Math.max(altitude, cleared ?? altitude),
    conflict: false,
    assignedAt: 0,
    ...over,
  }
}

export function hDef(fix: string, minAlt: number, maxAlt?: number): HoldDefinition {
  return { id: `${fix}:${minAlt}`, fix, region: "XX", turn: "R", inboundCourse: 90, minAlt, maxAlt }
}

export function hSnapshot(fix: string, aircraft: HoldAircraft[], definitions: HoldDefinition[] = []): HoldSnapshot {
  return { fix, definitions, aircraft }
}
