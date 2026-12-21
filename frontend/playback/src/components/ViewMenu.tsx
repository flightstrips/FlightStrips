import { Fragment } from "react"
import { ChartColumn, ChevronDown, Map as MapIcon, PlaneLanding, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Kbd } from "@/components/ui/kbd"
import type { ApproachAirportOption } from "@/lib/final-approach"
import { VIEW_LABEL, VIEW_ORDER, type ViewMode } from "@/lib/views"

const VIEW_ICON: Record<ViewMode, LucideIcon> = { map: MapIcon, final: PlaneLanding, stats: ChartColumn }

interface ViewMenuProps {
  view: ViewMode
  onChange: (view: ViewMode) => void
}

/** First button of the toolbar: what fills the main area. The map is the default; the other views are occasional. */
export function ViewMenu({ view, onChange }: ViewMenuProps) {
  const Icon = VIEW_ICON[view]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" aria-label={`View: ${VIEW_LABEL[view]}`} data-testid="view-menu">
          <Icon />
          <span className="hidden sm:inline">{VIEW_LABEL[view]}</span>
          <ChevronDown className="text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-48">
        <DropdownMenuLabel className="flex items-center justify-between gap-4">
          View <Kbd>V</Kbd>
        </DropdownMenuLabel>
        <DropdownMenuRadioGroup value={view} onValueChange={(v) => onChange(v as ViewMode)}>
          {VIEW_ORDER.map((id) => {
            const ItemIcon = VIEW_ICON[id]
            return (
              <DropdownMenuRadioItem key={id} value={id}>
                <ItemIcon /> {VIEW_LABEL[id]}
              </DropdownMenuRadioItem>
            )
          })}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** One entry of the runway menu: `id` is the entry's id within its airport (see ApproachOption). */
export interface RunwayChoice {
  airport: string
  id: string
}

export interface FinalRunwayMenuProps {
  /** Airports that can be shown, busiest first, each with its approaches and remaining runway ends. */
  airports: readonly ApproachAirportOption[]
  /** The approach on screen. */
  current: (RunwayChoice & { label: string }) | undefined
  /** The approach of the arrival runway in use at the playback time, which the view follows until one is picked. */
  inUse: { airport: string; label: string } | undefined
  /** True while following `inUse`. */
  following: boolean
  /** null = follow the runway in use. */
  onChange: (choice: RunwayChoice | null) => void
  /** The approach on screen is drawn at an assumed glide path angle; the item opens its setting. */
  glidePath?: { deg: number; onEdit: () => void }
}

const IN_USE = "in-use"
const key = (c: RunwayChoice) => `${c.airport}/${c.id}`

/** Which runway the final approach view shows. Sits next to the view button while that view is open. */
export function FinalRunwayMenu({ airports, current, inUse, following, onChange, glidePath }: FinalRunwayMenuProps) {
  if (airports.length === 0) return null
  const value = following || !current ? IN_USE : key(current)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" aria-label={current ? `Runway: ${current.airport} ${current.label}` : "Runway"} data-testid="final-runway-menu">
          <span className="font-mono">{current ? `${current.airport} ${current.label}` : "Runway"}</span>
          <ChevronDown className="text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto min-w-48">
        <DropdownMenuRadioGroup
          value={value}
          onValueChange={(v) => {
            if (v === IN_USE) return onChange(null)
            const at = v.indexOf("/")
            onChange({ airport: v.slice(0, at), id: v.slice(at + 1) })
          }}
        >
          <DropdownMenuRadioItem value={IN_USE}>
            In use
            {inUse && <span className="font-mono text-muted-foreground">{`${inUse.airport} ${inUse.label}`}</span>}
          </DropdownMenuRadioItem>
          {airports.map((a) => (
            <Fragment key={a.airport}>
              <DropdownMenuSeparator />
              <DropdownMenuLabel className="font-mono">{a.airport}</DropdownMenuLabel>
              {a.options.map((o) => (
                <DropdownMenuRadioItem key={o.id} value={key({ airport: a.airport, id: o.id })} className="font-mono">
                  {o.label}
                </DropdownMenuRadioItem>
              ))}
            </Fragment>
          ))}
        </DropdownMenuRadioGroup>
        {glidePath && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={glidePath.onEdit} className="flex-col items-start gap-0.5">
              <span>
                Glide path <span className="tabular font-mono">{glidePath.deg.toFixed(1)}°</span> (assumed)…
              </span>
              <span className="text-xs text-muted-foreground">The sector package has no approach path for this runway.</span>
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
