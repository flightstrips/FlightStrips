/** Id of the saved session that was open last, so the next visit reopens it. Storage can throw; failures are ignored. */
export const LAST_SESSION_KEY = "session-viewer:last-session:v1"

export function loadLastSessionId(): string | null {
  try {
    return localStorage.getItem(LAST_SESSION_KEY)
  } catch {
    return null
  }
}

export function saveLastSessionId(id: string | null): void {
  try {
    if (id) localStorage.setItem(LAST_SESSION_KEY, id)
    else localStorage.removeItem(LAST_SESSION_KEY)
  } catch {
    // Ignore: the app then simply starts on the Library.
  }
}
