import { Crosshair, Navigation } from "lucide-react"
import { AircraftCard } from "@/components/AircraftCard"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import type { AircraftState, AircraftTrack } from "@/lib/core-types"
import { formatClock } from "@/lib/format"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { HoldColumn } from "@/lib/holds-api"
import type { ProcedureAssignment, SectorPackage, TrackAssignment } from "@/sector/types"
import { trackSpan } from "@/lib/track-index"
import { cn } from "@/lib/utils"

/** Per-aircraft extras computed by the app (kept together so the desktop and mobile cards take one prop). */
export interface AircraftExtras {
  /** Detected takeoff/landing of this track from the sector, if any. */
  movements?: { takeoff?: { time: number }; landing?: { time: number } }
  /** Load aircraft photos and airline logos (external requests). */
  loadMedia: boolean
  /** Set while the aircraft is assigned to a hold. */
  hold?: { fix: string; column: HoldColumn; eat?: string; clearedLevel?: number }
}

interface AircraftDetailsProps {
  track: AircraftTrack
  /** null when the aircraft has no report at the current playback time */
  state: AircraftState | null
  following: boolean
  onToggleFollow: () => void
  onJumpToTrack: () => void
  onClose: () => void
  inSeparation?: boolean
  onToggleSeparation?: () => void
  /** SID/STAR assignment for this aircraft (from the sector, or filed names only without one). */
  assignment?: TrackAssignment
  /** A sector package is attached (changes the wording of the "unknown" explanation). */
  hasSector?: boolean
  /** Attached sector (airport positions for the progress bar). */
  sector?: SectorPackage
  /** Playback time in log-clock seconds (drives the card times and progress). */
  time: number
  extras?: AircraftExtras
  /** Smaller photo for the floating mobile card. */
  compact?: boolean
  className?: string
}

const SOURCE_TEXT = {
  filed: { label: "Filed", help: "Named in the filed route." },
  inferred: { label: "Inferred", help: "Not filed by name: matched from the route, the runway in use and the flight path." },
  unknown: { label: "Unknown", help: "No procedure could be determined." },
} as const

function ProcedureRow({ kind, a, hasSector }: { kind: "SID" | "STAR"; a: ProcedureAssignment | undefined; hasSector: boolean }) {
  const source = a?.source ?? "unknown"
  const t = SOURCE_TEXT[source]
  const reason = a?.reason ?? (a ? t.help : hasSector ? "No assignment for this aircraft." : "No sector attached: only procedures named in the filed route are shown.")
  return (
    <div className="flex min-w-0 items-center gap-2" data-testid={`proc-${kind.toLowerCase()}`}>
      <dt className="w-9 shrink-0 text-xs text-muted-foreground">{kind}</dt>
      <dd className="flex min-w-0 flex-1 items-center gap-2">
        <span className="tabular min-w-0 truncate font-mono text-sm" title={a?.name}>
          {a?.name ?? "—"}
        </span>
        {a?.runway && <span className="shrink-0 font-mono text-xs text-muted-foreground">RWY {a.runway}</span>}
        <Tooltip>
          <TooltipTrigger asChild>
            <Badge variant={source === "unknown" ? "outline" : "secondary"} tabIndex={0} aria-label={`${kind} source ${t.label}. ${reason}`}>
              {t.label}
            </Badge>
          </TooltipTrigger>
          <TooltipContent>{reason}</TooltipContent>
        </Tooltip>
      </dd>
    </div>
  )
}

const HOLD_COLUMN: Record<HoldColumn, string> = { approaching: "Approaching", holding: "Holding", leaving: "Leaving" }

function HoldRow({ hold }: { hold: NonNullable<AircraftExtras["hold"]> }) {
  return (
    <dl className="flex min-w-0 items-center gap-2" aria-label="Hold" data-testid="hold-info">
      <dt className="w-9 shrink-0 text-xs text-muted-foreground">Hold</dt>
      <dd className="flex min-w-0 flex-1 items-center gap-2">
        <span className="tabular truncate font-mono text-sm">{hold.fix}</span>
        <Badge variant="secondary">{HOLD_COLUMN[hold.column]}</Badge>
        {hold.eat && <span className="shrink-0 font-mono text-xs text-muted-foreground">EAT {hold.eat}</span>}
      </dd>
    </dl>
  )
}

export function AircraftDetails({ track, state, following, onToggleFollow, onJumpToTrack, onClose, inSeparation, onToggleSeparation, assignment, hasSector, sector, time, extras, compact, className }: AircraftDetailsProps) {
  const plan = state?.flightPlan ?? track.flightPlan
  const span = trackSpan(track)

  return (
    <section aria-label={`Details for ${track.callsign}`} className={cn("overflow-hidden rounded-2xl border border-line-strong bg-card text-card-foreground", compact && "max-h-[65dvh] overflow-y-auto", className)}>
      <AircraftCard track={track} state={state} time={time} movements={extras?.movements} sector={sector} loadMedia={extras?.loadMedia ?? true} compact={compact} onClose={onClose} inSeparation={inSeparation} onToggleSeparation={onToggleSeparation} />

      <div className="space-y-3 border-t px-3 py-3">
        {!state && (
          <p className="text-xs text-muted-foreground">
            No report at this time. Active {formatClock(span.start)}–{formatClock(span.end)}.
          </p>
        )}

        {(assignment?.sid || assignment?.star) && (
          <dl className="space-y-1" aria-label="Procedures">
            {assignment.sid && <ProcedureRow kind="SID" a={assignment.sid} hasSector={!!hasSector} />}
            {assignment.star && <ProcedureRow kind="STAR" a={assignment.star} hasSector={!!hasSector} />}
          </dl>
        )}

        {extras?.hold && <HoldRow hold={extras.hold} />}

        {plan?.route && (
          <div>
            <p className="text-xs text-muted-foreground">Filed route</p>
            <p className="max-h-16 overflow-y-auto font-mono text-xs break-words">{plan.route}</p>
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          {state ? (
            <Button size="sm" variant={following ? "soft" : "outline"} aria-pressed={following} onClick={onToggleFollow}>
              <Crosshair /> {following ? "Following" : "Follow"}
            </Button>
          ) : (
            <Button size="sm" variant="outline" onClick={onJumpToTrack}>
              <Navigation /> Jump to {formatClock(span.start)}
            </Button>
          )}
          {state && <Badge variant="secondary">{state.trail.length > 1 ? `${state.trail.length} trail points` : "No trail"}</Badge>}
        </div>
      </div>
    </section>
  )
}
