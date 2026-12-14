import { useState } from "react"
import { AlertCircle, FolderOpen, Loader2, Mic, Radio, Trash2 } from "lucide-react"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { formatDuration } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { CapturePlayback } from "./capture-playback"
import { formatBytes, formatStartedUtc } from "./format"
import type { SessionEntry } from "./types"
import type { CaptureLibraryApi } from "./use-capture-library"

interface Props {
  library: CaptureLibraryApi
  /** Capture session id that is open for playback, if any. */
  activeSessionId: string | null
  /** Called with the prepared playback; the app opens it. */
  onOpen: (playback: CapturePlayback) => void
  onDeleted?: (sessionId: string) => void
  onOpenFolder?: () => void
}

const STATUS_LABEL: Partial<Record<SessionEntry["status"], string>> = {
  recording: "Recording now",
  recoverable: "Recoverable",
  partial: "Partial",
  failed: "Failed",
}

function radarLabel(e: SessionEntry): string {
  if (e.radarState === "awaiting-log") return "Awaiting log"
  return e.aligned ? "Radar aligned" : "Radar not aligned"
}

/**
 * Desktop capture sessions in the Library (LIB-01/02). The browser's imported `.txt` recordings stay in their own list
 * below, unchanged; both open into the same viewer.
 */
export function CaptureLibrary({ library, activeSessionId, onOpen, onDeleted, onOpenFolder }: Props) {
  const { entries, error, busy, progress } = library
  const [pendingDelete, setPendingDelete] = useState<SessionEntry | null>(null)
  const working = busy !== null

  const open = async (id: string) => {
    const p = await library.open(id)
    if (p) onOpen(p)
  }
  const attach = async (id: string) => {
    const p = await library.attachLog(id)
    if (p) onOpen(p)
  }
  const importPackage = async () => {
    const p = await library.importPackage()
    if (p) onOpen(p)
  }
  const confirmDelete = async () => {
    if (!pendingDelete) return
    const id = pendingDelete.sessionId
    const ok = await library.remove(id)
    setPendingDelete(null)
    if (ok) onDeleted?.(id)
  }

  return (
    <section aria-label="Desktop recordings" className="space-y-2" data-testid="capture-library">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-[12.5px] font-[450] text-muted-foreground">Recorded on this computer</h3>
        <div className="flex gap-1">
          <Button size="xs" variant="outline" disabled={working} onClick={() => void importPackage()}>
            Import package…
          </Button>
          {onOpenFolder && (
            <Button size="xs" variant="ghost" onClick={onOpenFolder}>
              <FolderOpen /> Folder
            </Button>
          )}
        </div>
      </div>

      {error && (
        <Alert variant="destructive" role="alert">
          <AlertCircle />
          <AlertTitle>Desktop library problem</AlertTitle>
          <AlertDescription>
            <p>{error}</p>
            <Button size="xs" variant="outline" className="mt-2" onClick={library.clearError}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {busy && progress !== null && (
        <div className="space-y-1" role="status">
          <p className="text-xs text-muted-foreground">Reading the radar log… {Math.round(progress * 100)}%</p>
          <Progress value={Math.round(progress * 100)} aria-label="Radar log progress" />
        </div>
      )}

      {entries === null ? (
        <p className="text-xs text-muted-foreground" role="status">
          Loading recordings…
        </p>
      ) : entries.length === 0 ? (
        <p className="rounded-xl border border-dashed border-line-strong px-3 py-3 text-xs text-muted-foreground">
          No recordings yet. Use <span className="font-medium text-foreground">Record</span> to capture a session, or import an .esplayback package.
        </p>
      ) : (
        <ul className="space-y-1.5">
          {entries.map((e) => {
            const active = e.sessionId === activeSessionId
            const mine = busy?.sessionId === e.sessionId
            const name = `${e.controller || "Recording"} · ${formatStartedUtc(e.startedAtUtc)}`
            const status = STATUS_LABEL[e.status]
            const locked = e.status === "recording"
            // Native rejects attach_radar_log, set_radar_alignment and export_session on a crashed session until it is recovered.
            const unrecovered = e.status === "recoverable"
            const hintId = `recover-hint-${e.sessionId}`
            return (
              <li key={e.sessionId} className="overflow-hidden rounded-xl border bg-card" data-testid="capture-item">
                <button
                  type="button"
                  onClick={() => void open(e.sessionId)}
                  disabled={working || locked || e.status === "failed"}
                  aria-current={active ? "true" : undefined}
                  aria-label={`Open ${name}`}
                  className={cn(
                    "w-full px-3.5 py-2.5 text-left transition-colors duration-150 hover:bg-accent disabled:text-ink-off",
                  )}
                >
                  <span className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate font-mono text-sm font-medium">{name}</span>
                    {mine && busy?.action === "open" && <Loader2 className="size-3.5 animate-spin text-muted-foreground" aria-label="Opening" />}
                    {active && !(mine && busy?.action === "open") && <Badge>Open</Badge>}
                  </span>
                  <span className="tabular mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground">
                    <span>{formatDuration(e.durationMs / 1000)}</span>
                    <span>·</span>
                    <span>{formatBytes(e.sizeBytes)}</span>
                    <span>·</span>
                    <span className="inline-flex items-center gap-1">
                      <Radio className="size-3" aria-hidden="true" />
                      {e.hasRx ? "RX" : "no RX"}
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <Mic className="size-3" aria-hidden="true" />
                      {e.hasTx ? "TX" : "no TX"}
                    </span>
                    <span>·</span>
                    <span>{radarLabel(e)}</span>
                    {e.gapCount > 0 && (
                      <>
                        <span>·</span>
                        <span className="text-warning">
                          {e.gapCount} gap{e.gapCount === 1 ? "" : "s"}
                        </span>
                      </>
                    )}
                    {e.imported && <Badge variant="secondary">Imported</Badge>}
                    {status && (
                      <Badge variant={e.status === "recoverable" || e.status === "partial" ? "warn" : e.status === "failed" ? "destructive" : "secondary"}>
                        {status}
                      </Badge>
                    )}
                  </span>
                </button>
                <div className="flex flex-wrap items-center gap-1 border-t px-2 py-1">
                  {e.status === "recoverable" && (
                    <Button size="xs" variant="outline" disabled={working} onClick={() => void library.recover(e.sessionId)}>
                      {mine && busy?.action === "recover" ? "Recovering…" : "Recover"}
                    </Button>
                  )}
                  {!locked && (
                    <Button size="xs" variant="ghost" disabled={working || unrecovered} aria-describedby={unrecovered ? hintId : undefined} onClick={() => void attach(e.sessionId)}>
                      {mine && busy?.action === "attach" ? "Attaching…" : e.radarState === "attached" ? "Replace log…" : "Attach log…"}
                    </Button>
                  )}
                  <Button size="xs" variant="ghost" disabled={working || locked || unrecovered || e.status === "failed"} aria-describedby={unrecovered ? hintId : undefined} onClick={() => void library.exportPackage(e.sessionId)}>
                    {mine && busy?.action === "export" ? "Exporting…" : "Export…"}
                  </Button>
                  <Button size="icon-xs" variant="ghost" className="ml-auto text-muted-foreground hover:text-destructive" aria-label={`Delete ${name}`} disabled={working || locked} onClick={() => setPendingDelete(e)}>
                    <Trash2 />
                  </Button>
                </div>
                {unrecovered && (
                  <p id={hintId} className="border-t px-3 py-1 text-xs text-muted-foreground">
                    This recording was interrupted. Recover it first; attaching a log and exporting are available afterwards.
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}

      <AlertDialog open={!!pendingDelete} onOpenChange={(o) => !o && !working && setPendingDelete(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this recording?</AlertDialogTitle>
            <AlertDialogDescription>
              The audio, the transmission list and the radar snapshot of this recording are removed from this computer. Your original EuroScope log is not touched. This cannot be undone.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={working}>Keep it</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={working}
              onClick={(ev) => {
                ev.preventDefault()
                void confirmDelete()
              }}
            >
              {working ? "Deleting…" : "Delete recording"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
