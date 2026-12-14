import { useEffect, useState } from "react"
import { desktopAvailable, getBridge, type DesktopBridge } from "./bridge"

/**
 * The bridge once it is loaded, or null. In the browser this is always null and nothing native is ever requested: the
 * effect is skipped entirely, so the Tauri module is never imported.
 */
export function useDesktopBridge(): DesktopBridge | null {
  const available = desktopAvailable()
  const [bridge, setBridge] = useState<DesktopBridge | null>(null)
  useEffect(() => {
    if (!available) return
    let cancelled = false
    getBridge().then(
      (b) => !cancelled && setBridge(b),
      () => undefined, // the Record UI simply does not appear if the native bridge cannot load
    )
    return () => {
      cancelled = true
    }
  }, [available])
  return available ? bridge : null
}
