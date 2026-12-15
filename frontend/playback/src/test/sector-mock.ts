/**
 * Test double for `@/lib/sector-api` (the UI's only door into src/sector/**).
 * Usage:  vi.mock("@/lib/sector-api", async () => (await import("@/test/sector-mock")).sectorApiMock)
 * Fixtures here are synthetic: real (licensed) sector files are never used in tests.
 */
import { vi } from "vitest"
import { matchesFilter as realMatchesFilter } from "@/sector/filter"
import type { SectorPackage, SectorSummary, TrackAssignment, TrafficFilter } from "@/sector/types"

export class MockSectorImportError extends Error {
  constructor(
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

export const emptyFilterFn = (): TrafficFilter => ({ departures: [], destinations: [], sids: [], stars: [], sources: [], mode: "hide" })

const NONE = "(none)"
const procName = (a: TrackAssignment | undefined, k: "sid" | "star") => (a?.[k]?.name && a[k]!.source !== "unknown" ? a[k]!.name! : NONE)

/** Delegates to the real (pure) matcher so procedure-id filters behave as in production. */
export const matchesFilterFn = (a: TrackAssignment | undefined, f: TrafficFilter) => realMatchesFilter(a, f)

function tally(values: (string | undefined)[]) {
  const m = new Map<string, number>()
  for (const v of values) m.set(v ?? NONE, (m.get(v ?? NONE) ?? 0) + 1)
  return [...m].map(([value, count]) => ({ value, count })).sort((a, b) => b.count - a.count || a.value.localeCompare(b.value))
}

export const facetsFn = (list: Iterable<TrackAssignment>) => {
  const a = [...list]
  return {
    departures: tally(a.map((x) => x.departure)),
    destinations: tally(a.map((x) => x.destination)),
    sids: tally(a.map((x) => (x.sid ? procName(x, "sid") : undefined))),
    stars: tally(a.map((x) => (x.star ? procName(x, "star") : undefined))),
    sources: tally(a.flatMap((x) => [x.sid?.source, x.star?.source].filter(Boolean))) as { value: "filed" | "inferred" | "unknown"; count: number }[],
  }
}

export const sectorApiMock = {
  importSectorFiles: vi.fn(),
  SectorImportError: MockSectorImportError,
  listSectors: vi.fn(async (): Promise<SectorSummary[]> => []),
  saveSector: vi.fn(async () => {}),
  loadSector: vi.fn(async (): Promise<SectorPackage | undefined> => undefined),
  deleteSector: vi.fn(async () => {}),
  loadSessionPrefs: vi.fn(async () => undefined as unknown),
  saveSessionPrefs: vi.fn(async () => {}),
  detectRunwayUse: vi.fn(() => [] as unknown[]),
  detectMovements: vi.fn((..._args: unknown[]) => ({ movements: [] as unknown[], byTrack: new Map<string, { takeoff?: { time: number }; landing?: { time: number } }>(), elevations: new Map<string, number>() })),
  runwayAt: vi.fn((..._args: unknown[]) => undefined as string | undefined),
  assignProcedures: vi.fn((..._args: unknown[]) => new Map<string, TrackAssignment>()),
  matchesFilter: vi.fn(matchesFilterFn),
  facets: vi.fn(facetsFn),
  emptyFilter: vi.fn(emptyFilterFn),
}

/** Restore every mock to its default implementation (call in beforeEach). */
export function resetSectorApi() {
  sectorApiMock.importSectorFiles.mockReset()
  sectorApiMock.listSectors.mockReset().mockResolvedValue([])
  sectorApiMock.saveSector.mockReset().mockResolvedValue(undefined)
  sectorApiMock.loadSector.mockReset().mockResolvedValue(undefined)
  sectorApiMock.deleteSector.mockReset().mockResolvedValue(undefined)
  sectorApiMock.loadSessionPrefs.mockReset().mockResolvedValue(undefined)
  sectorApiMock.saveSessionPrefs.mockReset().mockResolvedValue(undefined)
  sectorApiMock.detectRunwayUse.mockReset().mockReturnValue([])
  sectorApiMock.detectMovements.mockReset().mockReturnValue({ movements: [], byTrack: new Map(), elevations: new Map() })
  sectorApiMock.runwayAt.mockReset().mockReturnValue(undefined)
  sectorApiMock.assignProcedures.mockReset().mockReturnValue(new Map())
  sectorApiMock.matchesFilter.mockReset().mockImplementation(matchesFilterFn)
  sectorApiMock.facets.mockReset().mockImplementation(facetsFn)
  sectorApiMock.emptyFilter.mockReset().mockImplementation(emptyFilterFn)
}

export function makeSector(over: Partial<SectorPackage> = {}): SectorPackage {
  return {
    id: "sec-1",
    name: "Test Sector",
    importedAt: 2000,
    airac: "2601",
    files: ["test.sct", "test.ese"],
    navPoints: [
      { name: "AAAAA", lat: 55.1, lon: 12.1, kind: "fix" },
      { name: "BBBBB", lat: 55.2, lon: 12.2, kind: "fix" },
    ],
    runways: [
      { airport: "EKXX", designator: "22L", lat: 55, lon: 12, heading: 220, opposite: "04R" },
      { airport: "EKXX", designator: "22R", lat: 55, lon: 12.1, heading: 220, opposite: "04L" },
    ],
    procedures: [
      {
        id: "SID:EKXX:22L:AAAAA1A",
        kind: "SID",
        airport: "EKXX",
        runway: "22L",
        name: "AAAAA1A",
        fixes: ["AAAAA", "BBBBB"],
        path: [
          [12.1, 55.1],
          [12.2, 55.2],
        ],
        unresolvedFixes: [],
      },
      {
        id: "STAR:EKXX:22R:BBBBB2B",
        kind: "STAR",
        airport: "EKXX",
        runway: "22R",
        name: "BBBBB2B",
        fixes: ["BBBBB", "AAAAA"],
        path: [
          [12.2, 55.2],
          [12.1, 55.1],
        ],
        unresolvedFixes: [],
      },
    ],
    activeRunways: [],
    diagnostics: { lines: 10, navPoints: 2, runways: 2, sids: 1, stars: 1, diagrams: 0, unresolvedFixes: 0, malformed: 0, warnings: [] },
    ...over,
  }
}

export function summaryOfSector(p: SectorPackage): SectorSummary {
  const { navPoints: _n, runways: _r, procedures, ...rest } = p
  return { ...rest, procedureCount: procedures.length, airports: [...new Set(procedures.map((x) => x.airport))] }
}
