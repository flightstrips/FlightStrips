/**
 * Single seam between the UI and the concurrently-built core. Everything in the UI
 * imports core *types* from here, so a rename in core only needs fixing in one place.
 */
export type {
  AircraftState,
  AircraftTrack,
  FlightPlan,
  Session,
  SessionSummary,
  TrackPoint,
} from "@/core/types"
