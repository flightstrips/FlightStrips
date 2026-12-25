export type AccessUnit = "hours" | "days"

/** How long an approval lasts. The server accepts only these units. */
export interface AccessDuration {
  value: number
  unit: AccessUnit
}

/** The longest access the server grants is 90 days, in either unit. */
export const MAX_ACCESS: Record<AccessUnit, number> = { hours: 90 * 24, days: 90 }

/** The duration as typed, or null when it is not a whole number the server accepts. */
export function parseAccessDuration(text: string, unit: AccessUnit): AccessDuration | null {
  const trimmed = text.trim()
  if (!/^[0-9]{1,5}$/.test(trimmed)) return null
  const value = Number(trimmed)
  return value >= 1 && value <= MAX_ACCESS[unit] ? { value, unit } : null
}

export function describeAccessDuration({ value, unit }: AccessDuration): string {
  return `${value} ${value === 1 ? unit.slice(0, -1) : unit}`
}
