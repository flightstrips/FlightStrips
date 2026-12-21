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
 * Opened with nothing focused (a shortcut key), focus stays on the page, so Space still plays instead of pressing a
 * button the dialog moved focus to.
 */
export function useDialogFocusReturn(open: boolean, fallback: string) {
  const opener = useRef<HTMLElement | null>(null)
  const wasOpen = useRef(false)
  // Captured while rendering the opening update, before React commits it: a button in a dialog that closes in the same
  // update (Settings → Keyboard shortcuts) is still in the page and still focused then.
  if (open && !wasOpen.current) opener.current = captureFocus()
  wasOpen.current = open
  return {
    onCloseAutoFocus: (e: Event) => {
      const prev = opener.current
      opener.current = null
      if (!prev) return
      if (restoreFocus(prev, fallback)) e.preventDefault()
    },
  }
}
