import { useState } from "react"
import { AlertCircle, Database, Loader2, Trash2 } from "lucide-react"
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
import { Skeleton } from "@/components/ui/skeleton"
import type { LibraryApi } from "@/hooks/use-library"
import type { SessionSummary } from "@/lib/core-types"
import { formatClock, formatCount, formatDateTime, formatDuration } from "@/lib/format"
import { cn } from "@/lib/utils"

interface LibraryListProps {
  library: LibraryApi
  activeId: string | null
  onOpen: (id: string) => void
  onDeleted?: (id: string) => void
}

export function LibraryList({ library, activeId, onOpen, onDeleted }: LibraryListProps) {
  const { sessions, listError, openingId, openError, remove, clearOpenError } = library
  const [pendingDelete, setPendingDelete] = useState<SessionSummary | null>(null)
  const [deleting, setDeleting] = useState(false)

  const confirmDelete = async () => {
    if (!pendingDelete) return
    setDeleting(true)
    const id = pendingDelete.id
    const ok = await remove(id)
    setDeleting(false)
    setPendingDelete(null)
    if (ok) onDeleted?.(id)
  }

  return (
    <section aria-label="Saved sessions" className="space-y-2">
      <h3 className="text-[12.5px] font-[450] text-muted-foreground">Saved in this browser</h3>

      {listError && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Library problem</AlertTitle>
          <AlertDescription>{listError}</AlertDescription>
        </Alert>
      )}
      {openError && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Could not open session</AlertTitle>
          <AlertDescription>
            <p>{openError}</p>
            <Button size="xs" variant="outline" className="mt-2" onClick={clearOpenError}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {sessions === null ? (
        <div className="space-y-2" aria-busy="true" aria-label="Loading saved sessions">
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
        </div>
      ) : sessions.length === 0 ? (
        <div className="flex flex-col items-center gap-1.5 rounded-xl border border-dashed border-line-strong px-4 py-6 text-center">
          <span className="grid size-12 place-items-center rounded-full border bg-muted">
            <Database className="size-5 text-ink-2" aria-hidden="true" />
          </span>
          <p className="text-[15px] font-[550]">No saved sessions yet</p>
          <p className="text-xs text-muted-foreground">
            Imported recordings are calculated and saved here automatically, so you can reopen them without the original file.
          </p>
        </div>
      ) : (
        <ul className="space-y-1.5">
          {sessions.map((s) => {
            const active = s.id === activeId
            const opening = openingId === s.id
            return (
              <li key={s.id} className="group relative">
                <button
                  type="button"
                  onClick={() => onOpen(s.id)}
                  disabled={openingId !== null}
                  aria-current={active ? "true" : undefined}
                  aria-label={`Open ${s.name}`}
                  className={cn(
                    "w-full rounded-xl border bg-card px-3.5 py-2.5 pr-11 text-left transition-colors duration-150 hover:bg-accent disabled:text-ink-off",
                    active && "border-line-strong",
                  )}
                >
                  <span className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium" title={s.name}>
                      {s.name}
                    </span>
                    {opening && <Loader2 className="size-3.5 animate-spin text-muted-foreground" aria-label="Opening" />}
                    {active && !opening && <Badge>Open</Badge>}
                  </span>
                  <span className="tabular mt-0.5 block text-xs text-muted-foreground">
                    {formatClock(s.startTime)}–{formatClock(s.endTime)} · {formatDuration(s.endTime - s.startTime)} ·{" "}
                    {formatCount(s.aircraftCount)} aircraft
                  </span>
                  <span className="mt-0.5 block text-xs text-muted-foreground">
                    Imported {formatDateTime(s.importedAt)}
                  </span>
                </button>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  className="absolute top-2 right-2 text-muted-foreground hover:text-destructive"
                  aria-label={`Delete ${s.name}`}
                  onClick={() => setPendingDelete(s)}
                >
                  <Trash2 />
                </Button>
              </li>
            )
          })}
        </ul>
      )}

      <AlertDialog open={!!pendingDelete} onOpenChange={(o) => !o && !deleting && setPendingDelete(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this saved session?</AlertDialogTitle>
            <AlertDialogDescription>
              “{pendingDelete?.name}” will be removed from this browser. You can import the original file again, but the
              calculated session cannot be recovered from here.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>Keep it</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={deleting}
              onClick={(e) => {
                e.preventDefault()
                void confirmDelete()
              }}
            >
              {deleting ? "Deleting…" : "Delete session"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
