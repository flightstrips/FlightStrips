const DAY = 86400

const pad = (n: number, w = 2) => String(Math.trunc(n)).padStart(w, "0")

/** Log clock seconds -> HH:MM:SS (wraps at 24h so sessions crossing midnight still read as a clock). */
export function formatClock(seconds: number): string {
  if (!Number.isFinite(seconds)) return "--:--:--"
  const s = ((Math.floor(seconds) % DAY) + DAY) % DAY
  return `${pad(s / 3600)}:${pad((s % 3600) / 60)}:${pad(s % 60)}`
}

/** Duration seconds -> H:MM:SS (or M:SS under an hour). */
export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds)) return "--:--"
  const s = Math.max(0, Math.floor(seconds))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${m}:${pad(sec)}`
}

/** Altitude in feet -> "FL350" at/above 6000 ft, otherwise "2,400 ft". */
export function formatAltitude(feet: number | undefined): string {
  if (feet === undefined || !Number.isFinite(feet)) return "—"
  if (feet >= 6000) return `FL${pad(Math.round(feet / 100), 3)}`
  return `${Math.round(feet).toLocaleString("en-US")} ft`
}

/** Compact altitude for map labels: hundreds of feet, 3 digits. */
export function formatAltitudeShort(feet: number | undefined): string {
  if (feet === undefined || !Number.isFinite(feet)) return "---"
  return pad(Math.max(0, Math.round(feet / 100)), 3)
}

export function formatSpeed(knots: number | undefined): string {
  if (knots === undefined || !Number.isFinite(knots)) return "—"
  return `${Math.round(knots)} kt`
}

export function formatHeading(deg: number | undefined): string {
  if (deg === undefined || !Number.isFinite(deg)) return "—"
  const h = ((Math.round(deg) % 360) + 360) % 360
  return `${pad(h === 0 ? 360 : h, 3)}°`
}

export function formatBytes(bytes: number | undefined): string {
  if (bytes === undefined || !Number.isFinite(bytes)) return "—"
  const units = ["B", "KB", "MB", "GB", "TB"]
  let v = bytes
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}

export function formatCount(n: number): string {
  return n.toLocaleString("en-US")
}

export function formatDateTime(ms: number): string {
  try {
    return new Date(ms).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })
  } catch {
    return String(ms)
  }
}
