/** Focus helpers for non-modal windows and dialogs that should give focus back when they close (WCAG 2.4.3). */

/** The element focused right now, or null when nothing meaningful has focus (the body). */
export function captureFocus(): HTMLElement | null {
  const el = typeof document !== "undefined" ? document.activeElement : null
  return el instanceof HTMLElement && el !== document.body ? el : null
}

function canFocus(el: HTMLElement | null | undefined): el is HTMLElement {
  if (!el || !el.isConnected) return false
  if (el.closest("[inert]")) return false
  if ((el as HTMLButtonElement).disabled) return false
  // Hidden (display: none / unmounted parent sheet) elements have no boxes. jsdom has no layout, so only enforce in browsers.
  return el.getClientRects().length > 0 || typeof navigator === "undefined" || /jsdom/i.test(navigator.userAgent)
}

/** Default landing spot when the opener is gone: the selected sidebar tab. */
export const FALLBACK_FOCUS = "[role=tab][aria-selected=true]"

/**
 * Focus `prev` (the opener) if it can still take focus, otherwise the first focusable match of `fallback`.
 * Returns the element that received focus, if any.
 */
export function restoreFocus(prev: HTMLElement | null | undefined, fallback: string = FALLBACK_FOCUS): HTMLElement | null {
  const target = canFocus(prev)
    ? prev
    : Array.from(document.querySelectorAll<HTMLElement>(fallback)).find((el) => canFocus(el)) ?? null
  target?.focus({ preventScroll: true })
  return target
}
