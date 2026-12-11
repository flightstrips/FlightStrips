const EKCH_ELEVATION_FEET = 17;
const EKCH_AIRBORNE_THRESHOLD_AGL = 200;

/** GROUND/AIRBORNE label for controlzone strips. Only EKCH has an elevation, so other airports show GROUND. */
export function getControlzoneStatus(positionAltitude: number | undefined, airport: string): "GROUND" | "AIRBORNE" {
  if (airport !== "EKCH" || positionAltitude == null) {
    return "GROUND";
  }

  return positionAltitude > EKCH_ELEVATION_FEET + EKCH_AIRBORNE_THRESHOLD_AGL ? "AIRBORNE" : "GROUND";
}
