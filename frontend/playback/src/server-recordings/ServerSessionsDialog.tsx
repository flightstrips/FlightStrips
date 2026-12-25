import { useRef } from "react"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { EscapeGuardContext, type EscapeHandler } from "@/components/escape-guard"
import { useDialogFocusReturn } from "@/hooks/use-focus-return"
import { useRecordingAuth } from "./auth"
import { ServerLibraryPanel, type ServerSection } from "./ServerLibraryPanel"
import type { RecordingAccessApi } from "./use-recording-access"
import type { ServerLibraryApi } from "./use-server-library"

export interface ServerSessionsDialogProps {
  /** The part on screen; null while the dialog is closed. */
  section: ServerSection | null
  onSectionChange: (section: ServerSection | null) => void
  library: ServerLibraryApi
  access: RecordingAccessApi
  onOpen: (id: string) => void
  onDeleted?: (id: string) => void
}

/** Sessions stored on the server, apart from the Library's files in this browser. */
export function ServerSessionsDialog({ section, onSectionChange, ...panel }: ServerSessionsDialogProps) {
  const auth = useRecordingAuth()
  const escapeGuard = useRef<EscapeHandler | null>(null)
  // Keeps the last part on screen while the dialog fades out.
  const last = useRef<ServerSection>("mine")
  if (section) last.current = section
  // Often opened from something that is gone by then: a menu item, or a button in the sheet or the Library.
  const focusReturn = useDialogFocusReturn(section !== null, "[data-account-trigger]")
  return (
    <Dialog open={section !== null} onOpenChange={(open) => { if (!open) onSectionChange(null) }}>
      <DialogContent
        {...focusReturn}
        className="flex h-[min(44rem,calc(100dvh-2rem))] flex-col gap-0 p-0 sm:max-w-xl" data-testid="server-sessions-dialog"
        onEscapeKeyDown={(event) => { if (escapeGuard.current?.()) event.preventDefault() }}
      >
        <EscapeGuardContext.Provider value={escapeGuard}>
          <DialogHeader className="border-b px-5 py-4">
            <DialogTitle>Server sessions</DialogTitle>
            <DialogDescription>{auth.accountKey ? `Signed in as ${auth.name}.` : "Sessions saved to your VATSIM account."}</DialogDescription>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-y-auto p-5">
            <ServerLibraryPanel section={section ?? last.current} onSectionChange={onSectionChange} {...panel} />
          </div>
        </EscapeGuardContext.Provider>
      </DialogContent>
    </Dialog>
  )
}
