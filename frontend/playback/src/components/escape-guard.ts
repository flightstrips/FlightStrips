import { createContext, useContext, useEffect, useRef, type RefObject } from "react"

/** Returns true when it consumed Escape, so the surrounding dialog stays open. */
export type EscapeHandler = () => boolean

/**
 * Radix dialogs close on Escape from a capture-phase document listener, before any React key handler inside the dialog
 * runs, so stopPropagation there cannot keep the dialog open. Content claims Escape through this slot instead; the dialog
 * consults it from onEscapeKeyDown.
 */
export const EscapeGuardContext = createContext<RefObject<EscapeHandler | null> | null>(null)

export function useEscapeGuard(handler: EscapeHandler) {
  const guard = useContext(EscapeGuardContext)
  const latest = useRef(handler)
  latest.current = handler
  useEffect(() => {
    if (!guard) return
    const claim: EscapeHandler = () => latest.current()
    guard.current = claim
    return () => { if (guard.current === claim) guard.current = null }
  }, [guard])
}
