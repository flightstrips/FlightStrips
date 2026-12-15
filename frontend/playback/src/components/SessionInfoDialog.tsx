import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
import type { SessionSummary } from "@/lib/core-types"
import { formatClock, formatCount, formatDateTime, formatDuration } from "@/lib/format"

interface SessionInfoDialogProps {
  session: SessionSummary | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function SessionInfoDialog({ session, open, onOpenChange }: SessionInfoDialogProps) {
  if (!session) return null
  const d = session.diagnostics
  const rows: [string, string][] = [
    ["Log clock", `${formatClock(session.startTime)} – ${formatClock(session.endTime)} (${formatDuration(session.endTime - session.startTime)})`],
    [session.serverRecording ? "Opened" : "Imported", formatDateTime(session.importedAt)],
    ["Aircraft", formatCount(session.aircraftCount)],
    ["Position reports", formatCount(session.reportCount)],
    ["Messages read", formatCount(d.totalMessages)],
    ["Standard reports", formatCount(d.positionReports)],
    ["Fast reports", formatCount(d.fastReports)],
    [session.serverRecording ? "Invalid events" : "Malformed lines", formatCount(d.malformed)],
    ["Unsupported messages", formatCount(d.unsupported)],
    [
      "Flight levels",
      d.pressureAltitude === undefined
        ? "Re-import for flight levels"
        : `${formatCount(d.pressureAltitude.known)} of ${formatCount(d.pressureAltitude.known + d.pressureAltitude.unknown)} points`,
    ],
    [
      "Sector states",
      d.trackingMessages === undefined
        ? session.serverRecording ? "Not available in this recording" : "Re-import for sector states"
        : `${formatCount(d.trackingMessages)} tracking, ${formatCount(d.assignmentMessages ?? 0)} assignment messages`,
    ],
  ]
  if (session.activityEvents) rows.push(["FlightStrips changes", formatCount(session.activityEvents.length)])
  // A reviewer opened another controller's session: say whose it is.
  if (session.serverRecording?.ownerCid) rows.unshift(["Recorded by", `CID ${session.serverRecording.ownerCid}`])
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="truncate pr-6">{session.name}</DialogTitle>
          <DialogDescription>How this recording was read.</DialogDescription>
        </DialogHeader>
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
          {rows.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="tabular text-right font-mono text-xs leading-5">{v}</dd>
            </div>
          ))}
        </dl>
        <div>
          <h3 className="mb-1.5 text-[13.5px] font-medium">Warnings ({d.warnings.length})</h3>
          {d.warnings.length === 0 ? (
            <p className="text-xs text-muted-foreground">No warnings.</p>
          ) : (
            <ScrollArea className="h-32 rounded-xl border bg-muted">
              <ul className="space-y-1 p-3 text-xs">
                {d.warnings.map((w, i) => (
                  <li key={i} className="break-words">
                    {w}
                  </li>
                ))}
              </ul>
            </ScrollArea>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
