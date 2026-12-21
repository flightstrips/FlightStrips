import { useEffect, useRef, type RefObject } from "react"
import { captureFocus, restoreFocus } from "@/lib/focus"

/**
 * Non-modal window focus return (WCAG 2.4.3): remembers what had focus before focus entered the window and, when the
 * window unmounts while it holds focus, gives focus back there, or to `fallback` when that element is gone (e.g. the
 * popover item that opened it has closed). Focus is never taken back if the user already moved it elsewhere.
 */
export function useFocusReturn(rootRef: RefObject<HTMLElement | null>, fallback: string) {
  // Captured during the first render, before the window's own mount effect moves focus into it.
  const opener = useRef<HTMLElement | null>(null)
  if (opener.current === null) opener.current = captureFocus()
  const fallbackRef = useRef(fallback)
  fallbackRef.current = fallback

  useEffect(() => {
    const root = rootRef.current
    if (!root) return
    let inside = root.contains(document.activeElement)
    const onFocusIn = (e: FocusEvent) => {
      const target = e.target as Node | null
      if (target && root.contains(target)) {
        const from = e.relatedTarget
        if (!inside && from instanceof HTMLElement && !root.contains(from)) opener.current = from
        inside = true
      } else {
        inside = false
      }
    }
    document.addEventListener("focusin", onFocusIn)
    return () => {
      document.removeEventListener("focusin", onFocusIn)
      if (!inside) return
      const prev = opener.current
      // After React has removed the window: only step in when focus fell back to the body.
      window.setTimeout(() => {
        const active = document.activeElement
        if (!active || active === document.body) restoreFocus(prev, fallbackRef.current)
      }, 0)
    }
  }, [rootRef])
}

/**
 * Modal dialog focus return for a dialog opened without a Dialog.Trigger: Radix would give focus to the trigger, and
 * with none it lands on the page. Spread the result on DialogContent: focus goes back to the element that had it when
 * the dialog opened, or to `fallback` when that has gone since (a menu item, or a button in a dialog that closed).
 */
export function useDialogFocusReturn(fallback: string) {
  const opener = useRef<HTMLElement | null>(null)
  return {
    // Fires before Radix moves focus into the dialog, so the opener still has it.
    onOpenAutoFocus: () => {
      opener.current = captureFocus()
    },
    onCloseAutoFocus: (e: Event) => {
      const prev = opener.current
      opener.current = null
      if (restoreFocus(prev, fallback)) e.preventDefault()
    },
  }
}
