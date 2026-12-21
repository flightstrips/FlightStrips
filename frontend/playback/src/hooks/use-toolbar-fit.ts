import { useLayoutEffect, useState, type RefObject } from "react"

/** Which toolbar labels are shown: all, only the view switch's and Layers', or none (icons only). */
export type ToolbarLabels = "all" | "view" | "none"

const STAGES: readonly ToolbarLabels[] = ["all", "view", "none"]

/** Labels of the panel buttons (Strip board keeps its name for screen readers with `sr-only` instead). */
export const PANEL_LABEL_CLASS = "hidden group-data-[labels=all]/toolbar:inline"
/** Labels of the view switch and Layers: the last to give way. */
export const VIEW_LABEL_CLASS = "hidden group-data-[labels=all]/toolbar:inline group-data-[labels=view]/toolbar:inline"

/** True when no group of the row sits below the first line (a pixel of height difference does not count as wrapping). */
function fitsOneLine(row: HTMLElement) {
  const groups = Array.from(row.children) as HTMLElement[]
  const first = groups[0]
  if (!first) return true
  const nextLine = first.offsetTop + Math.max(first.offsetHeight, 1)
  return groups.every((g) => g.offsetTop < nextLine)
}

/**
 * Drops toolbar labels, panel buttons first, as soon as the row would wrap, and brings them back when there is room
 * again. Measured rather than set by breakpoints, so the runway menu, badges and a docked strip board are all counted.
 * The row carries `group/toolbar` and `data-labels`; labels use PANEL_LABEL_CLASS and VIEW_LABEL_CLASS. `bounds` is the space the
 * row may take.
 */
export function useToolbarFit(rowRef: RefObject<HTMLElement | null>, boundsRef: RefObject<HTMLElement | null>): ToolbarLabels {
  const [labels, setLabels] = useState<ToolbarLabels>("all")
  useLayoutEffect(() => {
    const row = rowRef.current
    if (!row) return
    const measure = () => {
      // Every label showing and the row fits: nothing to try. Skipping the trial here also spares the browser the
      // (harmless) "ResizeObserver loop" notice that trying stages inside the callback raises when the row is resized.
      if (row.dataset.labels === "all" && fitsOneLine(row)) return
      // Try each stage on the element itself: layout is read synchronously, and only the result goes through React.
      let pick: ToolbarLabels = "none"
      for (const stage of STAGES) {
        row.dataset.labels = stage
        if (fitsOneLine(row)) {
          pick = stage
          break
        }
      }
      row.dataset.labels = pick
      setLabels(pick)
    }
    measure()
    if (typeof ResizeObserver === "undefined") return
    // The row resizes when its content changes (runway menu, badges) or when it starts or stops wrapping.
    const observer = new ResizeObserver(measure)
    observer.observe(row)
    if (boundsRef.current) observer.observe(boundsRef.current)
    return () => observer.disconnect()
  }, [rowRef, boundsRef])
  return labels
}
