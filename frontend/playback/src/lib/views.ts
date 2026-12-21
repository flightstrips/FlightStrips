/** What fills the main area: the map, or one of the special-purpose views that replace it. */
export type ViewMode = "map" | "final" | "stats"

export const VIEW_ORDER: readonly ViewMode[] = ["map", "final", "stats"]

export const VIEW_LABEL: Record<ViewMode, string> = { map: "Map", final: "Final approach", stats: "Statistics" }

/** What the view switch shows on a wide map; VIEW_LABEL stays its accessible name and tooltip. */
export const VIEW_SHORT_LABEL: Record<ViewMode, string> = { map: "Map", final: "Final", stats: "Stats" }

/** The view after `view` in menu order, wrapping (the `V` shortcut). */
export function nextView(view: ViewMode): ViewMode {
  return VIEW_ORDER[(VIEW_ORDER.indexOf(view) + 1) % VIEW_ORDER.length]
}
