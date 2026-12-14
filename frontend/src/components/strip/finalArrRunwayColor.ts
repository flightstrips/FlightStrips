interface RwyArrRunwayColorOptions {
  runwayCleared: boolean;
  runwayConfirmed: boolean;
}

export function getRwyArrRunwayColor({
  runwayCleared,
  runwayConfirmed,
}: RwyArrRunwayColorOptions): string | undefined {
  if (!runwayCleared) return undefined;
  return runwayConfirmed ? "var(--color-runway-confirmed)" : "var(--color-runway-closed)";
}
