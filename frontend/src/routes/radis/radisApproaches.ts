// The approach types offered in each airport's flight-plan STAR box, default
// first. Keep in step with radisApproaches in the backend's RADIS workflow.
export const RADIS_APPROACHES: Record<string, string[]> = {
  EKBI: ["ILS-Z", "ILS-Y", "RNP", "LOC"],
  EKYT: ["ILS", "RNP", "LOC"],
};

/** The approach the STAR box shows: the strip's pick, or the airport's default. */
export function radisApproach(airport: string, picked?: string): string {
  return picked || RADIS_APPROACHES[airport.toUpperCase()]?.[0] || "";
}
