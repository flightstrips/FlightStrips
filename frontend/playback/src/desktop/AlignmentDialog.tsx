import { useMemo, useState } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { buildAlignment, coverageOf, localTimezoneAt, mappingOf, parseTimezone, proposeLogDate } from "@/audio/clock-map"
import { formatClock, formatDuration } from "@/lib/format"
import type { CapturePlayback } from "./capture-playback"
import type { RadarAlignment } from "./types"

type Zone = "utc" | "local" | "custom"

interface Props {
  playback: CapturePlayback | null
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Persist the confirmed alignment (native) and apply it. */
  onConfirm: (alignment: RadarAlignment) => Promise<void> | void
}

const COVERAGE_TEXT = {
  full: "The recording lies inside the radar log.",
  "starts-before-radar": "The recording starts before the radar log: there are no aircraft for the first part.",
  "ends-after-radar": "The recording continues after the radar log ends: there are no aircraft at the end.",
  "surrounds-radar": "The recording starts before and ends after the radar log: aircraft are shown only in the middle.",
  "radar-ended-before-audio": "The radar log ended before the recording started. The date or time zone is probably wrong.",
  "radar-starts-after-audio": "The radar log starts after the recording ended. The date or time zone is probably wrong.",
} as const

interface FormState {
  zone: Zone
  /** The "other offset" text. */
  custom: string
  /** What the user typed or what is stored. Only used once `dateEdited`; before that the date is the proposal. */
  dateText: string
  dateEdited: boolean
  manualSec: string
}

/**
 * The form as it is when the dialog opens: from the stored alignment when there is one (a re-alignment keeps the date the
 * user confirmed, even when it differs from what would be proposed), otherwise a blank form whose date is proposed.
 * This is the ONE place the form is initialised.
 */
export function initialAlignmentForm(a: RadarAlignment | null, localZone: string): FormState {
  if (!a) return { zone: "utc", custom: "UTC+01:00", dateText: "", dateEdited: false, manualSec: "0" }
  return {
    zone: a.timezone === "UTC" ? "utc" : a.timezone === localZone ? "local" : "custom",
    custom: a.timezone,
    dateText: a.logDateUtc ?? "",
    // A stored date is a confirmed one and stays; an alignment without a date falls back to the proposal.
    dateEdited: a.logDateUtc !== null,
    manualSec: String(a.manualOffsetMs / 1000),
  }
}

/** EuroScope headers carry a clock but no date or zone: the user confirms both, then the offset is calculated (RAD-02). */
export function AlignmentDialog({ playback, open, onOpenChange, onConfirm }: Props) {
  const radar = playback?.radar ?? null
  const startedAtUtc = playback?.detail.manifest.startedAtUtc ?? ""
  const startedMs = Date.parse(startedAtUtc)
  const localZone = useMemo(() => (Number.isNaN(startedMs) ? "UTC" : localTimezoneAt(startedMs)), [startedMs])

  const [form, setForm] = useState<FormState>(() => initialAlignmentForm(playback?.alignment ?? null, localZone))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const patch = (p: Partial<FormState>) => setForm((f) => ({ ...f, ...p }))

  // Re-initialise from the stored alignment each time the dialog opens (and for another recording), in the same render, so
  // nothing else can write the form afterwards (a second effect that proposed a date used to overwrite the stored one).
  const openFor = open && playback ? playback.sessionId : null
  const [initFor, setInitFor] = useState<string | null>(openFor)
  if (openFor !== initFor) {
    setInitFor(openFor)
    if (openFor) {
      setForm(initialAlignmentForm(playback?.alignment ?? null, localZone))
      setError(null)
    }
  }

  const { zone, custom, dateEdited, manualSec } = form
  const timezone = zone === "utc" ? "UTC" : zone === "local" ? localZone : custom.trim()
  // The proposal follows the zone until the user types a date (or a stored one is in use); it is derived, never copied.
  const proposed = useMemo(
    () => (radar ? proposeLogDate({ firstLogTimeSeconds: radar.startTime, startedAtUtc, timezone }) : null),
    [radar, startedAtUtc, timezone],
  )
  const date = dateEdited ? form.dateText : (proposed ?? "")

  const manualMs = Math.round(Number(manualSec) * 1000)
  const manualOk = manualSec.trim() !== "" && Number.isFinite(manualMs)
  const candidate = useMemo(
    () => (radar && manualOk ? buildAlignment({ firstLogTimeSeconds: radar.startTime, startedAtUtc, logDate: date, timezone, manualOffsetMs: manualMs }) : null),
    [radar, startedAtUtc, date, timezone, manualMs, manualOk],
  )
  const coverage = candidate && radar && playback ? coverageOf(mappingOf(candidate), radar, playback.detail.manifest.durationMs) : null
  const zoneProblem = zone === "custom" && parseTimezone(custom.trim()) === null

  const confirm = async () => {
    if (!candidate) return
    setSaving(true)
    setError(null)
    try {
      await onConfirm(candidate)
      onOpenChange(false)
    } catch (err) {
      setError(err instanceof Error ? err.message : "The alignment could not be saved.")
    } finally {
      setSaving(false)
    }
  }

  const where = candidate
    ? candidate.firstLogTimeCaptureOffsetMs < 0
      ? `${formatDuration(-candidate.firstLogTimeCaptureOffsetMs / 1000)} before the recording started`
      : `${formatDuration(candidate.firstLogTimeCaptureOffsetMs / 1000)} into the recording`
    : null

  return (
    <Dialog open={open} onOpenChange={(o) => !saving && onOpenChange(o)}>
      <DialogContent className="sm:max-w-md" data-testid="alignment-dialog">
        <DialogHeader>
          <DialogTitle>Align the radar log</DialogTitle>
          <DialogDescription>
            EuroScope logs have a clock but no date or time zone. Confirm both so the radar and the radio audio line up. The log's file date is not used.
          </DialogDescription>
        </DialogHeader>

        {radar && (
          <div className="space-y-3">
            <p className="text-sm">
              First log entry <span className="tabular font-mono">{formatClock(radar.startTime)}</span>, recording started{" "}
              <span className="tabular font-mono">{startedAtUtc.replace("T", " ").replace(/\.\d+/, "")}</span>.
            </p>

            <div className="space-y-1.5">
              <Label htmlFor="al-zone">Time zone of the log clock</Label>
              <Select value={zone} onValueChange={(v) => patch({ zone: v as Zone })}>
                <SelectTrigger id="al-zone" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="utc">UTC</SelectItem>
                  <SelectItem value="local">This computer's local time ({localZone})</SelectItem>
                  <SelectItem value="custom">Other offset…</SelectItem>
                </SelectContent>
              </Select>
              {zone === "custom" && (
                <>
                  <Input aria-label="UTC offset" value={custom} onChange={(e) => patch({ custom: e.target.value })} className="font-mono" placeholder="UTC+01:00" aria-invalid={zoneProblem} />
                  {zoneProblem && <p className="text-xs text-destructive">Use the form UTC+01:00 or UTC-05:30.</p>}
                </>
              )}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="al-date">Date of the first log entry</Label>
              <Input
                id="al-date"
                type="date"
                value={date}
                onChange={(e) => patch({ dateText: e.target.value, dateEdited: true })}
              />
              <p className="text-xs text-muted-foreground">Proposed as the day that puts the log closest to the recording start, so a log that crosses midnight is handled. Check it.</p>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="al-offset">Fine adjustment (seconds)</Label>
              <Input id="al-offset" inputMode="decimal" value={manualSec} onChange={(e) => patch({ manualSec: e.target.value })} className="font-mono" aria-invalid={!manualOk} />
              <p className="text-xs text-muted-foreground">Positive moves the radar later relative to the audio. You can also change this while playing.</p>
            </div>

            <div className="rounded-xl border bg-muted p-3 text-[13px]" role="status" data-testid="alignment-preview">
              {candidate && where ? (
                <>
                  <p>
                    The log starts <span className="font-medium">{where}</span>.
                  </p>
                  {coverage && <p className={coverage.coverage.startsWith("radar-") ? "text-warning" : "text-muted-foreground"}>{COVERAGE_TEXT[coverage.coverage]}</p>}
                </>
              ) : (
                <p className="text-muted-foreground">Enter a valid date, zone and adjustment.</p>
              )}
            </div>
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
            Later
          </Button>
          <Button onClick={() => void confirm()} disabled={!candidate || saving || zoneProblem}>
            {saving ? "Saving…" : "Confirm alignment"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
