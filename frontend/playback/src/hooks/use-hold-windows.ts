import { useCallback, useMemo, useState } from "react"

export interface HoldWindowsApi {
  /** Open hold fixes, back to front (the last one is on top). */
  order: string[]
  open: (fix: string) => void
  close: (fix: string) => void
  raise: (fix: string) => void
  closeAll: () => void
}

/** Open hold windows and their stacking order. Opening an already-open window just raises it. */
export function useHoldWindows(): HoldWindowsApi {
  const [order, setOrder] = useState<string[]>([])
  const raise = useCallback((fix: string) => setOrder((o) => (o[o.length - 1] === fix || !o.includes(fix) ? o : [...o.filter((f) => f !== fix), fix])), [])
  const open = useCallback((fix: string) => setOrder((o) => (o[o.length - 1] === fix ? o : [...o.filter((f) => f !== fix), fix])), [])
  const close = useCallback((fix: string) => setOrder((o) => (o.includes(fix) ? o.filter((f) => f !== fix) : o)), [])
  const closeAll = useCallback(() => setOrder((o) => (o.length ? [] : o)), [])
  return useMemo(() => ({ order, open, close, raise, closeAll }), [order, open, close, raise, closeAll])
}
