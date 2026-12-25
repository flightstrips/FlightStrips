import { useRef, type ReactNode } from "react"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { ImportPanel } from "@/components/ImportPanel"
import { LibraryList } from "@/components/LibraryList"
import { SectorPanel } from "@/components/SectorPanel"
import { StoragePanel } from "@/components/StoragePanel"
import { EscapeGuardContext, type EscapeHandler } from "@/components/escape-guard"
import type { ImporterApi } from "@/hooks/use-importer"
import type { LibraryApi } from "@/hooks/use-library"
import type { SectorsApi } from "@/hooks/use-sectors"

export interface LibraryDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  library: LibraryApi
  importer: ImporterApi
  sectors: SectorsApi
  /** Package attached to the open session (marked in the sector list). */
  attachedSectorId: string | undefined
  activeSavedId: string | null
  onOpenSaved: (id: string) => void
  onDeletedSaved: (id: string) => void
  storageRefreshKey: number
  autoPersist: boolean | null
  /** Open the recording file picker as soon as the dialog content is mounted. */
  pickerRequested?: boolean
  onPickerHandled?: () => void
  /** Desktop edition only: recordings captured on this computer, listed under the browser's saved sessions. */
  desktopRecordings?: ReactNode
  /** Browser edition: the way to the sessions stored on the server. */
  serverRecordings?: ReactNode
}

/**
 * Everything about files: saved recordings, import, sector packages and storage. Opened from the session switcher in the
 * sidebar header, so the sidebar itself only holds review tasks (Traffic, Events, Configuration).
 */
export function LibraryDialog(p: LibraryDialogProps) {
  const hasSaved = !!p.library.sessions && p.library.sessions.length > 0
  const escapeGuard = useRef<EscapeHandler | null>(null)
  return (
    <Dialog open={p.open} onOpenChange={p.onOpenChange}>
      <DialogContent
        className="flex max-h-[min(44rem,calc(100dvh-2rem))] flex-col gap-0 p-0 sm:max-w-lg" data-testid="library-dialog"
        onEscapeKeyDown={(event) => { if (escapeGuard.current?.()) event.preventDefault() }}
      >
        <EscapeGuardContext.Provider value={escapeGuard}>
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>Library</DialogTitle>
          <DialogDescription>Open recordings and manage your sector files.</DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1 space-y-7 overflow-y-auto p-5">
          {p.serverRecordings}
          <section aria-labelledby="lib-recordings" className="space-y-3">
            <h2 id="lib-recordings" className="text-[13.5px] font-medium text-foreground">
              {p.desktopRecordings ? "Saved on this device" : "Saved in this browser"}
            </h2>
            <ImportPanel importer={p.importer} pickerRequested={p.pickerRequested} onPickerHandled={p.onPickerHandled} compact={hasSaved} />
            <LibraryList library={p.library} activeId={p.activeSavedId} onOpen={p.onOpenSaved} onDeleted={p.onDeletedSaved} />
            {p.desktopRecordings}
          </section>
          <section aria-labelledby="lib-sector" className="space-y-3">
            <h2 id="lib-sector" className="text-[13.5px] font-medium text-foreground">
              Sector files
            </h2>
            <SectorPanel sectors={p.sectors} attachedId={p.attachedSectorId} />
          </section>
          <StoragePanel refreshKey={p.storageRefreshKey} autoResult={p.autoPersist} hasSavedData={hasSaved} />
        </div>
        </EscapeGuardContext.Provider>
      </DialogContent>
    </Dialog>
  )
}
