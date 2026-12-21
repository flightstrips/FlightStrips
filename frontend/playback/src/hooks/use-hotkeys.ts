import { useEffect, useRef } from "react"

/** True when the keyboard event originates from something that consumes typing or its own arrow/space keys. */
export function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false
  if (target.closest("input, textarea, select, [contenteditable=''], [contenteditable='true']")) return true
  // A non-modal window that opted in (data-global-hotkeys) lets keys through when it is the target itself;
  // anything focused inside it (inputs were handled above, buttons, menus) still blocks.
  if (target.hasAttribute("data-global-hotkeys") && target.getAttribute("role") === "dialog") return false
  // Radix menus/listboxes/dialogs own their keys.
  if (target.closest("[role=listbox], [role=menu], [role=combobox], [role=dialog], [role=alertdialog]")) return true
  return false
}

/** A focused slider uses the arrow keys itself; Space and the other shortcuts still apply. */
function slidersOwnsKey(target: EventTarget | null, key: string): boolean {
  return target instanceof Element && !!target.closest("[role=slider]") && /^(Arrow|Home$|End$|Page)/.test(key)
}

/** Space/Enter on a focused button or link activates it natively; don't also trigger the global shortcut. */
function isActivatable(target: EventTarget | null): boolean {
  return target instanceof Element && !!target.closest("button, a[href], [role=button], [role=tab], [role=switch], [role=checkbox]")
}

export interface HotkeyHandlers {
  togglePlay: () => void
  skip: (seconds: number) => void
  speedStep: (direction: 1 | -1) => void
  toggleFollow: () => void
  fitTraffic: () => void
  focusSearch: () => void
  clearSelection: () => void
  showHelp: () => void
  /** `]` / `[`: jump to the next / previous separation event. */
  stepEvent?: (direction: 1 | -1) => void
  /** `B`: show / hide the sidebar. */
  toggleSidebar?: () => void
  /** `V`: next view (map, final approach, statistics). */
  cycleView?: () => void
}

/** Space, the arrows and Esc are not character keys, so WCAG 2.1.4 does not require them to be switchable. */
const NON_CHARACTER_KEYS = new Set([" ", "ArrowLeft", "ArrowRight", "Escape"])

export interface HotkeyOptions {
  /** Single-character shortcuts (letters, punctuation, symbols). Off = only Space, arrows and Esc respond. */
  characterKeys?: boolean
}

/**
 * Global keyboard shortcuts. Ignored while typing in form fields, while a slider/menu/dialog has focus,
 * and when a modifier (Ctrl/Meta/Alt) is held so browser shortcuts keep working.
 */
export function useHotkeys(handlers: HotkeyHandlers, enabled = true, { characterKeys = true }: HotkeyOptions = {}) {
  const ref = useRef(handlers)
  ref.current = handlers

  useEffect(() => {
    if (!enabled) return
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return
      if (isEditableTarget(e.target) || slidersOwnsKey(e.target, e.key)) return
      if (!characterKeys && !NON_CHARACTER_KEYS.has(e.key)) return
      const h = ref.current
      const step = e.shiftKey ? 60 : 10
      switch (e.key) {
        case " ":
        case "k":
          if (e.key === " " && isActivatable(e.target)) return
          e.preventDefault()
          h.togglePlay()
          break
        case "ArrowLeft":
        case "j":
          e.preventDefault()
          h.skip(-step)
          break
        case "ArrowRight":
        case "l":
          e.preventDefault()
          h.skip(step)
          break
        case "-":
        case "_":
        case ",":
        case "<":
          h.speedStep(-1)
          break
        case "+":
        case "=":
        case ".":
        case ">":
          h.speedStep(1)
          break
        case "f":
        case "F":
          h.toggleFollow()
          break
        case "t":
        case "T":
          h.fitTraffic()
          break
        case "/":
          e.preventDefault()
          h.focusSearch()
          break
        case "Escape":
          h.clearSelection()
          break
        case "?":
          h.showHelp()
          break
        case "]":
          h.stepEvent?.(1)
          break
        case "[":
          h.stepEvent?.(-1)
          break
        case "b":
        case "B":
          h.toggleSidebar?.()
          break
        case "v":
        case "V":
          h.cycleView?.()
          break
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [enabled, characterKeys])
}
