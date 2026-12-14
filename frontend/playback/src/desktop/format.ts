import { formatDuration } from "@/lib/format"

export function formatBytes(bytes: number | null): string {
  if (bytes === null || !Number.isFinite(bytes)) return "unknown"
  const units = ["B", "KB", "MB", "GB", "TB"]
  let v = Math.max(0, bytes)
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`
}

/** Elapsed capture time, always H:MM:SS so the width does not jump. */
export function formatElapsed(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(s / 3600)
  return `${h}:${formatDuration(s % 3600).padStart(5, "0")}`
}

/** UTC start time for lists: "2026-12-03 16:30Z". */
export function formatStartedUtc(iso: string): string {
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return iso
  return `${new Date(t).toISOString().slice(0, 16).replace("T", " ")}Z`
}
