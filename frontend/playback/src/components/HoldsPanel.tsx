import { AlertTriangle, Info, Plane } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import type { HoldsModel } from "@/hooks/use-holds"
import { formatCount } from "@/lib/format"
import { cn } from "@/lib/utils"

interface Props {
  holds: HoldsModel
  openFixes: readonly string[]
  onOpen: (fix: string) => void
}

/** Hold fixes of the open session with assigned / currently active counts; clicking one opens its hold window. */
export function HoldsPanel({ holds, openFixes, onOpen }: Props) {
  if (holds.status === "no-session") {
    return <p className="px-1 py-6 text-center text-sm text-muted-foreground">Open a session to see its holds.</p>
  }
  if (holds.status === "unavailable") {
    return (
      <Alert>
        <AlertTriangle />
        <AlertTitle>Re-import this recording to see holds</AlertTitle>
        <AlertDescription>
          <p>This session was imported before hold data was extracted. Import the original .txt again to get hold windows.</p>
        </AlertDescription>
      </Alert>
    )
  }
  if (holds.status === "none") {
    return (
      <div className="flex flex-col items-center gap-2 px-3 py-8 text-center">
        <Plane className="size-5 text-muted-foreground" aria-hidden="true" />
        <p className="text-sm font-medium">No holds in this recording</p>
        <p className="text-xs text-muted-foreground">No aircraft were assigned a hold (TopSky /HOLD/ messages) in this session.</p>
      </div>
    )
  }
  const bySnapshot = new Map(holds.snapshots.map((s) => [s.fix, s]))
  const rows = [...holds.summaries].sort((a, b) => a.fix.localeCompare(b.fix, undefined, { numeric: true }))
  return (
    <div className="space-y-2">
      <p className="text-xs text-muted-foreground" id="holds-help">
        Open a hold to see approaching, holding and leaving aircraft by level. Windows follow playback time.
      </p>
      <ul className="space-y-1" aria-label="Holds">
        {rows.map((r) => {
          const snap = bySnapshot.get(r.fix)
          const now = snap?.aircraft.length ?? 0
          const held = snap?.aircraft.filter((a) => a.column === "holding").length ?? 0
          const open = openFixes.includes(r.fix)
          return (
            <li key={r.fix}>
              <button
                type="button"
                onClick={() => onOpen(r.fix)}
                aria-label={`Open ${r.fix} holding window: ${r.aircraftCount} assigned, ${now} active now`}
                aria-pressed={open}
                className={cn(
                  "flex w-full items-center gap-2 rounded-lg border px-3 py-2 text-left transition-colors duration-150 hover:bg-accent",
                  open && "border-transparent bg-brand-soft hover:bg-brand-soft",
                )}
              >
                <span className="min-w-0 flex-1 truncate font-mono text-sm font-medium">{r.fix}</span>
                <span className="tabular text-xs text-muted-foreground">{formatCount(r.aircraftCount)} assigned</span>
                <span
                  className={cn(
                    "tabular min-w-16 shrink-0 text-right text-xs",
                    now > 0 ? "font-medium text-foreground" : "text-muted-foreground",
                  )}
                >
                  {now > 0 ? `${now} now${held > 0 ? ` · ${held} held` : ""}` : "none now"}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
      {holds.definitions.length === 0 && (
        <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
          <Info className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
          Attach a sector with hold definitions (Library) to get level bands in the windows and racetracks on the map.
        </p>
      )}
    </div>
  )
}
