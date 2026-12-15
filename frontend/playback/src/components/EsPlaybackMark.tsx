import { cn } from "@/lib/utils"

/** ESplayback mark: a radar scope (range rings + sweep) with a play glyph at the centre. Own artwork. */
export function EsPlaybackMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden="true" focusable="false" className={cn("size-8 shrink-0", className)}>
      <rect width="32" height="32" rx="9.5" fill="var(--ink)" />
      <circle cx="16" cy="16" r="12.5" fill="none" stroke="var(--on-ink)" strokeOpacity=".55" strokeWidth="1.5" />
      <circle cx="16" cy="16" r="7" fill="none" stroke="var(--on-ink)" strokeOpacity=".25" />
      <path d="M16 16V3.5A12.5 12.5 0 0 1 26.8 9.75Z" fill="var(--on-ink)" fillOpacity=".25" />
      <path d="M16 16V3.5" stroke="var(--on-ink)" strokeWidth="1.5" />
      <path d="M13.5 11.8 21 16l-7.5 4.2Z" fill="var(--on-ink)" />
    </svg>
  )
}

/** "ES" in the data font + "playback" in the UI font. Reads as "ESplayback" to assistive tech. */
export function EsPlaybackWordmark({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-baseline gap-1 text-[14.5px] font-semibold tracking-[-0.01em]", className)} aria-label="FlightStrips playback">
      <span aria-hidden="true" className="font-mono">
        FlightStrips
      </span>
      <span aria-hidden="true">
        playback
      </span>
    </span>
  )
}
