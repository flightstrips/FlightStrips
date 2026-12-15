import { Circle } from "lucide-react"
import { cn } from "@/lib/utils"
import { formatElapsed } from "./format"
import { selectActiveStatus, useRecorderSelector, type RecorderStore } from "./recorder-store"

interface Props {
  store: RecorderStore
  onClick: () => void
}

/**
 * Always on screen while a capture is running or being finalised, whatever the window is showing (PRIV-01). Desktop only:
 * the app never renders it in the browser.
 */
export function RecordingIndicator({ store, onClick }: Props) {
  // null outside a capture: status events in completed/failed (5 Hz) then change nothing here.
  const status = useRecorderSelector(store, selectActiveStatus)
  if (!status) return null
  const degraded = status.state === "degraded"
  const finalizing = status.state === "finalizing"
  const label = finalizing ? "Finishing recording" : degraded ? "Recording with gaps" : "Recording"
  return (
    <button
      type="button"
      data-testid="recording-indicator"
      onClick={onClick}
      aria-label={`${label}, ${formatElapsed(status.elapsedMs)}. Open the Record panel.`}
      className={cn(
        "fixed top-2 left-1/2 z-[60] flex h-7 -translate-x-1/2 items-center gap-2 rounded-full border bg-card px-3 text-xs font-medium",
        degraded ? "border-warning text-warning" : "border-destructive text-destructive",
      )}
    >
      <Circle className={cn("size-2.5 fill-current", !finalizing && "motion-safe:animate-pulse")} aria-hidden="true" />
      <span>{label}</span>
      <span className="tabular font-mono" aria-hidden="true">
        {formatElapsed(status.elapsedMs)}
      </span>
      {status.gapCount > 0 && <span className="text-muted-foreground">{status.gapCount} gap{status.gapCount === 1 ? "" : "s"}</span>}
    </button>
  )
}
