/** Remembered hold-window positions, per fix, in localStorage (failures are non-fatal: positions just do not persist). */
export interface WindowPos {
  x: number
  y: number
}

const KEY = "session-viewer:hold-windows:v1"

function read(): Record<string, WindowPos> {
  try {
    const raw = typeof localStorage !== "undefined" ? localStorage.getItem(KEY) : null
    if (!raw) return {}
    const p = JSON.parse(raw) as Record<string, unknown>
    const out: Record<string, WindowPos> = {}
    for (const [k, v] of Object.entries(p)) {
      const o = v as Partial<WindowPos> | null
      if (o && Number.isFinite(o.x) && Number.isFinite(o.y)) out[k] = { x: o.x as number, y: o.y as number }
    }
    return out
  } catch {
    return {}
  }
}

export function loadHoldPosition(fix: string): WindowPos | undefined {
  return read()[fix]
}

export function saveHoldPosition(fix: string, pos: WindowPos): void {
  try {
    if (typeof localStorage === "undefined") return
    localStorage.setItem(KEY, JSON.stringify({ ...read(), [fix]: { x: Math.round(pos.x), y: Math.round(pos.y) } }))
  } catch {
    /* storage unavailable or full */
  }
}

/** Keeps a window of size w x h inside the viewport (the title bar always stays reachable). */
export function clampToViewport(pos: WindowPos, w: number, h: number, vw: number, vh: number): WindowPos {
  const maxX = Math.max(0, vw - Math.min(w, vw))
  const maxY = Math.max(0, vh - Math.min(h, vh))
  return { x: Math.min(maxX, Math.max(0, pos.x)), y: Math.min(maxY, Math.max(0, pos.y)) }
}
