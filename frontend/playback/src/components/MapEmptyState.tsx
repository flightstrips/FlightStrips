import { AlertCircle, ChevronRight, Loader2 } from "lucide-react"
import { EsPlaybackMark } from "@/components/EsPlaybackMark"
import { ImportPanel } from "@/components/ImportPanel"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { ImporterApi } from "@/hooks/use-importer"
import type { LibraryApi } from "@/hooks/use-library"
import { formatClock, formatCount, formatDateTime, formatDuration } from "@/lib/format"
import { ServerLibraryEntry } from "@/server-recordings/ServerLibraryPanel"

const RECENT = 5

interface MapEmptyStateProps {
  library: LibraryApi
  importer: ImporterApi
  onOpenSaved: (id: string) => void
  /** Full library (all recordings, sectors, storage). */
  onOpenLibrary: () => void
  /** "View my server sessions": the controller's own sessions, not a reviewed controller's. */
  onOpenServerLibrary?: () => void
  pickerRequested?: boolean
  onPickerHandled?: () => void
}

/** The one thing on the map while no session is open: recent recordings and import. */
export function MapEmptyState({ library, importer, onOpenSaved, onOpenLibrary, onOpenServerLibrary, pickerRequested, onPickerHandled }: MapEmptyStateProps) {
  const sessions = library.sessions
  const recent = sessions?.slice(0, RECENT) ?? []
  const hasSaved = recent.length > 0
  return (
    <section
      aria-labelledby="empty-title"
      data-testid="map-empty-state"
      className="pointer-events-auto flex max-h-[calc(100%-1rem)] w-[min(26rem,100%)] flex-col overflow-hidden rounded-2xl border border-line-strong bg-card text-card-foreground"
    >
      <div className="flex h-[58px] shrink-0 items-center gap-3 border-b px-[18px]">
        <EsPlaybackMark />
        <h2 id="empty-title" className="text-[15px] font-[550] tracking-[-0.01em]">
          No session open
        </h2>
      </div>
      <div className="min-h-0 space-y-4 overflow-y-auto p-[18px]">
        {library.openError && (
          <Alert variant="destructive">
            <AlertCircle />
            <AlertTitle>Could not open session</AlertTitle>
            <AlertDescription>
              <p>{library.openError}</p>
              <Button size="xs" variant="outline" className="mt-2" onClick={library.clearOpenError}>
                Dismiss
              </Button>
            </AlertDescription>
          </Alert>
        )}
        {sessions === null ? (
          <div className="space-y-2" aria-busy="true" aria-label="Loading saved sessions">
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
          </div>
        ) : (
          hasSaved && (
            <div className="space-y-1.5">
              <h3 className="text-[12.5px] font-[450] text-muted-foreground">Recent recordings</h3>
              <ul className="space-y-1" aria-label="Recent recordings">
                {recent.map((s) => (
                  <li key={s.id}>
                    <button
                      type="button"
                      onClick={() => onOpenSaved(s.id)}
                      disabled={library.openingId !== null}
                      aria-label={`Open ${s.name}`}
                      className="flex w-full items-center gap-2 rounded-xl border bg-card px-3.5 py-2.5 text-left transition-colors duration-150 hover:bg-accent disabled:text-ink-off"
                    >
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-[13.5px] font-medium">{s.name}</span>
                        <span className="tabular block truncate text-xs text-muted-foreground">
                          {formatClock(s.startTime)}–{formatClock(s.endTime)} · {formatDuration(s.endTime - s.startTime)} ·{" "}
                          {formatCount(s.aircraftCount)} aircraft · {formatDateTime(s.importedAt)}
                        </span>
                      </span>
                      {library.openingId === s.id ? (
                        <Loader2 className="size-4 animate-spin text-muted-foreground" aria-label="Opening" />
                      ) : (
                        <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
                      )}
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )
        )}
        <ImportPanel importer={importer} pickerRequested={pickerRequested} onPickerHandled={onPickerHandled} compact={hasSaved} />
        <ServerLibraryEntry onOpenLibrary={onOpenServerLibrary ?? onOpenLibrary} />
        <div className="flex items-center justify-between gap-2 border-t pt-3">
          <p className="text-xs text-muted-foreground">
            {sessions && sessions.length > RECENT ? `${sessions.length} recordings saved.` : "Sector files and storage live in the library."}
          </p>
          <Button size="sm" variant="ghost" onClick={onOpenLibrary}>
            Open library
          </Button>
        </div>
      </div>
    </section>
  )
}
