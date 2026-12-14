/**
 * The single integration point between the UI and the holds core (src/holds/**).
 * Components and hooks import hold functions ONLY from here, so tests can
 * `vi.mock("@/lib/holds-api")` and the core can be reconciled in one file.
 */
export { holdSummaries, holdSnapshotAt, levelGroups } from "@/holds/holds"

export type {
  HoldAircraft,
  HoldColumn,
  HoldDefinition,
  HoldEvent,
  HoldSnapshot,
  HoldSummary,
  ClearedLevelEvent,
} from "@/holds/types"
