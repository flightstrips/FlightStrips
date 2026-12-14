import { useState } from "react"
import { AlertTriangle, Clock, FileQuestion, Link2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { formatDuration } from "@/lib/format"
import type { CapturePlayback } from "./capture-playback"

interface Props {
  playback: CapturePlayback
  onAttach: () => void
  onAlign: () => void
  /** New fine adjustment, ms (replaces the previous one). */
  onAdjustOffset: (manualOffsetMs: number) => void
  attaching?: boolean
}

const NUDGES = [-5, -1, -0.1, 0.1, 1, 5] as const

/** Radar adjustment while playing: nudge buttons and an exact value. */
function OffsetControl({ manualMs, onChange }: { manualMs: number; onChange: (ms: number) => void }) {
  const [text, setText] = useState("")
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button size="xs" variant="outline" aria-label="Adjust radar offset">
          <Clock /> Offset {manualMs === 0 ? "0 s" : `${manualMs > 0 ? "+" : ""}${(manualMs / 1000).toFixed(1)} s`}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-72 space-y-3" align="start">
        <p className="text-xs text-muted-foreground">Positive moves the radar later relative to the audio. Takes effect at once and is saved with the recording.</p>
        <div className="flex flex-wrap gap-1" role="group" aria-label="Nudge the radar offset">
          {NUDGES.map((n) => (
            <Button key={n} size="xs" variant="outline" onClick={() => onChange(Math.round(manualMs + n * 1000))}>
              {n > 0 ? "+" : ""}
              {n} s
            </Button>
          ))}
        </div>
        <div className="flex items-end gap-2">
          <div className="min-w-0 flex-1 space-y-1">
            <Label htmlFor="offset-exact">Exact (seconds)</Label>
            <Input id="offset-exact" inputMode="decimal" className="font-mono" placeholder={String(manualMs / 1000)} value={text} onChange={(e) => setText(e.target.value)} />
          </div>
          <Button
            size="sm"
            disabled={text.trim() === "" || !Number.isFinite(Number(text))}
            onClick={() => {
              onChange(Math.round(Number(text) * 1000))
              setText("")
            }}
          >
            Set
          </Button>
          <Button size="sm" variant="ghost" disabled={manualMs === 0} onClick={() => onChange(0)}>
            Reset
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  )
}

/**
 * Says what the radar side of an open desktop recording is doing, so an empty map is never unexplained: awaiting a log, a log
 * that is not aligned, a log that could not be read, or the alignment in use with its coverage limits.
 */
export function CaptureNotice({ playback, onAttach, onAlign, onAdjustOffset, attaching }: Props) {
  const { radarStatus, coverage } = playback
  // Native refuses to attach a log to a session that has not been recovered (the Library offers Recover).
  const unrecovered = playback.detail.manifest.status === "recoverable"
  return (
    <div className="pointer-events-auto max-w-sm space-y-1.5 rounded-xl border border-line-strong bg-card p-3 text-xs" role="status" data-testid="capture-notice" data-radar={radarStatus}>
      <p className="truncate font-mono text-sm font-medium" title={playback.name}>
        {playback.name}
      </p>
      {radarStatus === "awaiting-log" && (
        <>
          <p className="flex items-start gap-1.5">
            <FileQuestion className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            <span>
              <span className="font-medium">Awaiting radar log.</span> Audio plays on the recording's own clock and no aircraft are shown until a EuroScope log is attached.
            </span>
          </p>
          <Button size="xs" onClick={onAttach} disabled={attaching || unrecovered}>
            <Link2 /> {attaching ? "Attaching…" : "Attach log…"}
          </Button>
          {unrecovered && <p className="text-muted-foreground">This recording was interrupted. Recover it in the Library first, then attach a log.</p>}
        </>
      )}
      {radarStatus === "needs-alignment" && (
        <>
          <p className="flex items-start gap-1.5">
            <Clock className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            <span>
              <span className="font-medium">Radar log attached, not aligned.</span> Confirm the log's date and time zone to see aircraft with the audio. Until then the recording plays on its own clock.
            </span>
          </p>
          <Button size="xs" onClick={onAlign}>
            Align radar…
          </Button>
        </>
      )}
      {radarStatus === "load-failed" && (
        <>
          <p className="flex items-start gap-1.5 text-destructive">
            <AlertTriangle className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            <span>
              <span className="font-medium">The radar log could not be read.</span> {playback.radarError}
            </span>
          </p>
          <Button size="xs" variant="outline" onClick={onAttach} disabled={attaching}>
            Attach another log…
          </Button>
        </>
      )}
      {radarStatus === "aligned" && playback.alignment && (
        <>
          <p className="text-muted-foreground">
            Radar aligned ({playback.alignment.timezone}, {playback.alignment.logDateUtc ?? "date not recorded"}).
            {coverage && coverage.audioBeforeRadarMs > 0 && <> No aircraft for the first {formatDuration(coverage.audioBeforeRadarMs / 1000)}.</>}
            {coverage && coverage.audioAfterRadarMs > 0 && <> No aircraft for the last {formatDuration(coverage.audioAfterRadarMs / 1000)}.</>}
            {coverage && coverage.radarBeforeAudioMs > 0 && <> Radar before the audio starts is silent.</>}
            {coverage && coverage.radarAfterAudioMs > 0 && <> Radar after the audio ends is silent.</>}
          </p>
          <div className="flex flex-wrap gap-1">
            <OffsetControl manualMs={playback.alignment.manualOffsetMs} onChange={onAdjustOffset} />
            <Button size="xs" variant="ghost" onClick={onAlign}>
              Change date or zone…
            </Button>
          </div>
        </>
      )}
      {playback.cacheWarning && <p className="text-warning">{playback.cacheWarning}</p>}
    </div>
  )
}
