/**
 * The single integration point between the UI and the sector core (src/sector/**).
 * Components and hooks import sector functions ONLY from here, so tests can
 * `vi.mock("@/lib/sector-api")` and the core can be reconciled in one file.
 */
export { importSectorFiles, SectorImportError } from "@/sector/importer"
export { listSectors, saveSector, loadSector, deleteSector, loadSessionPrefs, saveSessionPrefs } from "@/sector/storage"
export { detectRunwayUse, detectMovements, runwayAt } from "@/sector/runways"
export { assignProcedures } from "@/sector/assign"
export { matchesFilter, facets, emptyFilter } from "@/sector/filter"

export type { SessionPrefs } from "@/sector/types"
export type { Facets, FacetValue } from "@/sector/filter"
