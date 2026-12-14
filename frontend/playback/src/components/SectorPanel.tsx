import { useRef, useState } from "react"
import { AlertCircle, CheckCircle2, Loader2, MapPinned, Trash2, Upload, X } from "lucide-react"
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
import type { SectorsApi } from "@/hooks/use-sectors"
import { formatCount, formatDateTime } from "@/lib/format"
import type { SectorDiagnostics, SectorSummary } from "@/sector/types"
import { cn } from "@/lib/utils"

export const SECTOR_ACCEPT = ".sct,.sct2,.ese,.rwy,.zip"

interface SectorPanelProps {
  sectors: SectorsApi
  /** Package attached to the open session ("" or undefined = none); marked in the list. Choosing one is done in Configuration. */
  attachedId: string | undefined
}

export function SectorDiagnosticsView({ d }: { d: SectorDiagnostics }) {
  const rows: [string, number][] = [
    ["SIDs", d.sids],
    ["STARs", d.stars],
    ["Diagrams matched", d.diagrams],
    ["Unresolved fixes", d.unresolvedFixes],
    ["Runways", d.runways],
    ...(d.approaches !== undefined ? ([["Approach paths", d.approaches]] as [string, number][]) : []),
    ["Navigation points", d.navPoints],
    ["Malformed lines", d.malformed],
  ]
  return (
    <div className="space-y-2">
      <dl className="grid grid-cols-2 gap-x-3 gap-y-1 text-xs">
        {rows.map(([k, v]) => (
          <div key={k} className="flex justify-between gap-2">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className={cn("tabular font-mono", (k === "Unresolved fixes" || k === "Malformed lines") && v > 0 && "text-warning")}>
              {formatCount(v)}
            </dd>
          </div>
        ))}
      </dl>
      {d.warnings.length > 0 && (
        <div>
          <p className="text-xs font-medium text-muted-foreground">Warnings ({d.warnings.length})</p>
          <ul className="max-h-24 list-disc space-y-0.5 overflow-y-auto pl-4 text-xs break-words">
            {d.warnings.slice(0, 30).map((w, i) => (
              <li key={i}>{w}</li>
            ))}
            {d.warnings.length > 30 && <li>and {d.warnings.length - 30} more</li>}
          </ul>
        </div>
      )}
    </div>
  )
}

export function SectorPanel({ sectors, attachedId }: SectorPanelProps) {
  const { sectors: list, listError, importState, importFiles, cancelImport, dismissImport, remove } = sectors
  const input = useRef<HTMLInputElement>(null)
  const [pendingDelete, setPendingDelete] = useState<SectorSummary | null>(null)
  const [deleting, setDeleting] = useState(false)
  const busy = importState.status === "importing"

  const confirmDelete = async () => {
    if (!pendingDelete) return
    setDeleting(true)
    const id = pendingDelete.id
    // If this package was attached, the session hook repairs the dangling link to "no sector" once the list refreshes.
    await remove(id)
    setDeleting(false)
    setPendingDelete(null)
  }

  const fileInput = (
    <input
      ref={input}
      type="file"
      multiple
      accept={SECTOR_ACCEPT}
      className="sr-only"
      aria-label="Sector files"
      tabIndex={-1}
      onChange={(e) => {
        const files = Array.from(e.target.files ?? [])
        e.target.value = ""
        if (files.length) void importFiles(files)
      }}
    />
  )
  // Once a package is saved the list comes first and import shrinks to one button.
  const compact = !!list && list.length > 0

  return (
    <section aria-label="Sector files" className="space-y-3">
      {/* One input for both layouts, so switching to compact never remounts it mid-pick. */}
      {fileInput}
      {compact ? (
        <div className="flex items-center gap-2">
          <p className="min-w-0 flex-1 text-xs text-muted-foreground">The full package .zip, or .sct + .ese (+ .rwy)</p>
          <Button size="sm" variant="outline" onClick={() => input.current?.click()} disabled={busy}>
            <Upload /> Import sector
          </Button>
        </div>
      ) : (
        <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-line-strong px-4 py-5 text-center">
          <span className="grid size-12 place-items-center rounded-full border bg-muted">
            <MapPinned className="size-5 text-ink-2" aria-hidden="true" />
          </span>
          <div className="space-y-0.5">
            <p className="text-[15px] font-[550]">Import a sector</p>
            <p className="text-xs text-muted-foreground">
              Choose or drop the full sector package .zip, or the .sct, .ese and optional .rwy files together. This adds SID/STAR and
              runway information, and approach paths when the package has them. Read in your browser, never uploaded.
            </p>
          </div>
          <Button size="sm" onClick={() => input.current?.click()} disabled={busy}>
            <Upload /> Choose sector files
          </Button>
        </div>
      )}

      {importState.status === "importing" && (
        <div role="status" className="flex items-center gap-2 rounded-xl border bg-card p-3 text-[13px]">
          <Loader2 className="size-4 animate-spin text-muted-foreground" aria-hidden="true" />
          <span className="min-w-0 flex-1 truncate" title={importState.fileNames.join(", ")}>
            Reading {importState.fileNames.length === 1 ? importState.fileNames[0] : `${importState.fileNames.length} files`}
          </span>
          <Button size="sm" variant="outline" onClick={cancelImport}>
            <X /> Cancel
          </Button>
        </div>
      )}

      {importState.status === "error" && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Sector import failed</AlertTitle>
          <AlertDescription>
            <p className="break-words">
              {importState.message}
              {importState.code && <span className="text-xs opacity-80"> ({importState.code})</span>}
            </p>
            <Button size="xs" variant="outline" className="mt-2" onClick={dismissImport}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {importState.status === "done" && (
        <Alert>
          <CheckCircle2 />
          <AlertTitle>Imported “{importState.pkg.name}”</AlertTitle>
          <AlertDescription>
            <SectorDiagnosticsView d={importState.pkg.diagnostics} />
            <Button size="xs" variant="outline" className="mt-2" onClick={dismissImport}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {listError && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Sector storage problem</AlertTitle>
          <AlertDescription>{listError}</AlertDescription>
        </Alert>
      )}

      <div className="min-w-0 space-y-1.5">
        {list === null ? (
          listError ? (
            <p className="text-xs text-muted-foreground">Saved sectors could not be listed.</p>
          ) : (
          <div className="space-y-2" aria-busy="true" aria-label="Loading saved sectors">
            <Skeleton className="h-14 w-full" />
          </div>
          )
        ) : list.length === 0 ? (
          <p className="text-xs text-muted-foreground">No sector imported yet. Without one, SID/STAR come only from filed routes.</p>
        ) : (
          <>
            <ul className="space-y-1.5" aria-label="Saved sectors">
              {list.map((s) => {
                const checked = s.id === attachedId
                return (
                  <li key={s.id} className="relative">
                    <div className={cn("flex items-start gap-2 rounded-xl border bg-card px-3.5 py-2.5 pr-11", checked && "border-line-strong")}>
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center gap-2">
                          <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium" title={s.name}>
                            {s.name}
                          </span>
                          {checked && <Badge>Attached</Badge>}
                        </span>
                        <span className="tabular block text-xs text-muted-foreground">
                          {s.airac ? `AIRAC ${s.airac} · ` : ""}
                          {formatCount(s.airports.length)} {s.airports.length === 1 ? "airport" : "airports"} · {formatCount(s.procedureCount)}{" "}
                          procedures
                        </span>
                        <span className="block text-xs text-muted-foreground">Imported {formatDateTime(s.importedAt)}</span>
                      </span>
                    </div>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="absolute top-2 right-2 text-muted-foreground hover:text-destructive"
                      aria-label={`Delete sector ${s.name}`}
                      onClick={() => setPendingDelete(s)}
                    >
                      <Trash2 />
                    </Button>
                    <details className="px-3.5 pt-1 pb-0.5">
                      <summary className="cursor-pointer text-xs text-muted-foreground">
                        Diagnostics
                        {(s.diagnostics.unresolvedFixes > 0 || s.diagnostics.warnings.length > 0) &&
                          ` · ${s.diagnostics.unresolvedFixes} unresolved, ${s.diagnostics.warnings.length} warnings`}
                      </summary>
                      <div className="pt-1.5">
                        <SectorDiagnosticsView d={s.diagnostics} />
                        <p className="mt-1 text-xs break-words text-muted-foreground">Files: {s.files.join(", ")}</p>
                      </div>
                    </details>
                  </li>
                )
              })}
            </ul>
          </>
        )}
      </div>

      <AlertDialog open={!!pendingDelete} onOpenChange={(o) => !o && !deleting && setPendingDelete(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete this sector?</AlertDialogTitle>
            <AlertDialogDescription>
              “{pendingDelete?.name}” will be removed from this browser. Sessions using it fall back to filed routes only. You can import
              the files again at any time.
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
              {deleting ? "Deleting…" : "Delete sector"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
