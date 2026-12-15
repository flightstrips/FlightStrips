/** True for IndexedDB / StorageManager quota failures across browsers. */
export function isQuotaError(err: unknown): boolean {
  if (!err || typeof err !== "object") return false
  const e = err as { name?: string; code?: number; message?: string }
  if (e.name === "QuotaExceededError" || e.name === "NS_ERROR_DOM_QUOTA_REACHED") return true
  if (e.code === 22 || e.code === 1014) return true
  return typeof e.message === "string" && /quota/i.test(e.message)
}

export function isAbortError(err: unknown): boolean {
  return (
    !!err &&
    typeof err === "object" &&
    ((err as { name?: string }).name === "AbortError" || (err as { code?: number }).code === 20)
  )
}

export function errorMessage(err: unknown, fallback = "Something went wrong."): string {
  if (err instanceof Error && err.message) return err.message
  if (typeof err === "string" && err) return err
  return fallback
}
