/**
 * Runtime detection for the desktop shell. The browser build never imports `@tauri-apps/*` eagerly: everything that talks
 * to native code goes through `getBridge()` (see bridge.ts), which loads the Tauri implementation with a dynamic import
 * only when this returns true.
 */
export function isDesktop(): boolean {
  return typeof window !== "undefined" && (window as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__ !== undefined
}
