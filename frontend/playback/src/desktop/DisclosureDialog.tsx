import { useEffect, useId, useState } from "react"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"

/** Exact statements the user must accept before every recording (PRIV-01). Tests assert on these. */
export const DISCLOSURE_POINTS = [
  "RX is the mixed audio TrackAudio plays to you, including radio effects. It is not isolated pilot speech, and one callsign cannot be separated from it.",
  "TX is your selected microphone, saved only while TrackAudio reports your PTT as pressed. Nothing is saved while you are not transmitting.",
  "Everything stays in the recordings folder on this computer. Nothing is uploaded or sent anywhere. Sharing is only by an export you choose.",
  "Recording starts now and keeps running until you press Stop. Check VATSIM's rules and who you must tell before recording a session.",
] as const

/**
 * What is lost when native lets a recording start without the TrackAudio SDK or the voice connection (it does: neither is
 * required). Shown in the Record panel before Start and again in the disclosure dialog. Empty when both are ready.
 */
export function missingSourceWarnings(sources: { sdk: { state: string }; voice: { state: string } } | null | undefined): string[] {
  if (!sources) return []
  const sdk = sources.sdk.state !== "ready"
  const voice = sources.voice.state !== "ready"
  const out: string[] = []
  if (sdk)
    out.push(
      "The TrackAudio SDK is not connected. Your transmissions will NOT be saved (the microphone gate stays closed), and received audio will have no callsign or frequency information.",
    )
  if (voice)
    out.push(
      sdk
        ? "TrackAudio is not connected to voice either."
        : "TrackAudio is not connected to voice. Your transmissions will NOT be saved until it is, and received audio may lack speaker information.",
    )
  return out
}

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  recordingsDir: string | null
  busy: boolean
  /** Called with the checkbox value the user actually ticked (the button is disabled until it is true). */
  onAccept: (disclosureAccepted: boolean) => void
  /** Sources that are not ready although native allows starting; shown above the confirmation. */
  warnings?: readonly string[]
}

/** Explicit consent, asked again for every recording. The Start button stays disabled until the box is ticked. */
export function DisclosureDialog({ open, onOpenChange, recordingsDir, busy, onAccept, warnings = [] }: Props) {
  const [accepted, setAccepted] = useState(false)
  const id = useId()
  useEffect(() => {
    if (!open) setAccepted(false)
  }, [open])
  return (
    <Dialog open={open} onOpenChange={(o) => !busy && onOpenChange(o)}>
      <DialogContent className="sm:max-w-md" data-testid="disclosure-dialog">
        <DialogHeader>
          <DialogTitle>Before you record</DialogTitle>
          <DialogDescription>Read and confirm this for each recording.</DialogDescription>
        </DialogHeader>
        <ul className="list-disc space-y-2 pl-5 text-sm">
          {DISCLOSURE_POINTS.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
        {warnings.length > 0 && (
          <div role="alert" data-testid="disclosure-source-warning" className="space-y-1 rounded-xl bg-warn-soft p-3 text-[13px] text-warning">
            <p className="font-medium">Some sources are not ready</p>
            {warnings.map((w) => (
              <p key={w}>{w}</p>
            ))}
          </div>
        )}
        {recordingsDir && (
          <p className="text-xs text-muted-foreground">
            Saved to <span className="font-mono break-all">{recordingsDir}</span>
          </p>
        )}
        <label htmlFor={id} className="flex items-start gap-2 text-sm">
          <input id={id} type="checkbox" className="mt-0.5 size-4 accent-[var(--blue)]" checked={accepted} onChange={(e) => setAccepted(e.target.checked)} />
          <span>I understand and want to start recording.</span>
        </label>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
            Cancel
          </Button>
          <Button onClick={() => onAccept(accepted)} disabled={!accepted || busy}>
            {busy ? "Starting…" : "Start recording"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
