import { Fragment } from "react"
import { ChartColumn, Map as MapIcon, PlaneLanding, type LucideIcon } from "lucide-react"
import { MenuChevron } from "@/components/MenuChevron"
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
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { VIEW_LABEL_CLASS } from "@/hooks/use-toolbar-fit"
import type { ApproachAirportOption } from "@/lib/final-approach"
import { VIEW_LABEL, VIEW_ORDER, VIEW_SHORT_LABEL, type ViewMode } from "@/lib/views"

const VIEW_ICON: Record<ViewMode, LucideIcon> = { map: MapIcon, final: PlaneLanding, stats: ChartColumn }

interface ViewSwitchProps {
  view: ViewMode
  onChange: (view: ViewMode) => void
}

/**
 * First control of the toolbar: what fills the main area, as a segmented control so it never reads like a menu.
 * The map is the default; the other views are occasional. Labels give way to icons on a narrow map.
 */
export function ViewSwitch({ view, onChange }: ViewSwitchProps) {
  return (
    <ToggleGroup
      type="single"
      aria-label="View"
      value={view}
      onValueChange={(v) => v && onChange(v as ViewMode)}
      className="border border-line-strong bg-card"
      data-testid="view-switch"
    >
      {VIEW_ORDER.map((id) => {
        const Icon = VIEW_ICON[id]
        return (
          <ToggleGroupItem key={id} value={id} aria-label={VIEW_LABEL[id]} aria-keyshortcuts="V" className="px-0">
            {/* The tooltip hangs off an inner span: as the item's trigger it would replace the item's on/off state. */}
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="flex h-full items-center gap-1 px-2.5 group-data-[labels=all]/toolbar:px-3 group-data-[labels=view]/toolbar:px-3">
                  <Icon />
                  <span className={VIEW_LABEL_CLASS}>{VIEW_SHORT_LABEL[id]}</span>
                </span>
              </TooltipTrigger>
              <TooltipContent side="bottom">
                {VIEW_LABEL[id]} <Kbd className="ml-2">V</Kbd>
              </TooltipContent>
            </Tooltip>
          </ToggleGroupItem>
        )
      })}
    </ToggleGroup>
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

/** Which runway the final approach view shows. Sits next to the view switch while that view is open. */
export function FinalRunwayMenu({ airports, current, inUse, following, onChange, glidePath }: FinalRunwayMenuProps) {
  if (airports.length === 0) return null
  const value = following || !current ? IN_USE : key(current)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" aria-label={current ? `Runway: ${current.airport} ${current.label}` : "Runway"} data-testid="final-runway-menu">
          <span className="font-mono">{current ? `${current.airport} ${current.label}` : "Runway"}</span>
          <MenuChevron />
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
