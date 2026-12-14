/** Glide path angle setting of the final approach view (kept apart from the view's geometry so settings stay light). */
export const DEFAULT_GLIDE_DEG = 3
export const MIN_GLIDE_DEG = 2
export const MAX_GLIDE_DEG = 7

/** A usable angle in MIN..MAX rounded to 0.1 degrees; anything else gives the default. */
export function clampGlideDeg(v: unknown): number {
  if (typeof v !== "number" || !Number.isFinite(v)) return DEFAULT_GLIDE_DEG
  return Math.min(MAX_GLIDE_DEG, Math.max(MIN_GLIDE_DEG, Math.round(v * 10) / 10))
}
