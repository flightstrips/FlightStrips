/** Desktop sidebar hidden (full-width map). Remembered per browser; storage failures fall back to shown. */
export const SIDEBAR_COLLAPSED_KEY = "session-viewer:sidebar-collapsed:v1"

export function loadSidebarCollapsed(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === "1"
  } catch {
    return false
  }
}

export function saveSidebarCollapsed(collapsed: boolean): void {
  try {
    if (collapsed) localStorage.setItem(SIDEBAR_COLLAPSED_KEY, "1")
    else localStorage.removeItem(SIDEBAR_COLLAPSED_KEY)
  } catch {
    // Ignore: the choice then lasts for this page load only.
  }
}
