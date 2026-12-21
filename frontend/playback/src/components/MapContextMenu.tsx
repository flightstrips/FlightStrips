import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { LEADER_OPTIONS, TRAIL_OPTIONS, type LabelMode, type LeaderSettings, type ViewerSettings } from "@/lib/settings"

const LABEL_OPTIONS: { value: LabelMode; label: string }[] = [
  { value: "off", label: "Off" },
  { value: "callsign", label: "Callsign" },
  { value: "full", label: "Full" },
]

const leaderText = (l: LeaderSettings) => (l.length === 0 ? "Off" : l.unit === "nm" ? `${l.length} NM` : `${l.length} min`)
const leaderKey = (l: LeaderSettings) => (l.length === 0 ? "off" : `${l.unit}:${l.length}`)
const parseLeader = (key: string, current: LeaderSettings): LeaderSettings => {
  if (key === "off") return { unit: current.unit, length: 0 }
  const [unit, n] = key.split(":")
  return { unit: unit === "min" ? "min" : "nm", length: Number(n) }
}

function Current({ children }: { children: string }) {
  return <span className="tabular ml-auto pl-4 text-xs text-muted-foreground">{children}</span>
}

interface MapContextMenuProps {
  /** Where the map was right-clicked, relative to the map container; null = closed. */
  point: { x: number; y: number } | null
  onClose: () => void
  settings: ViewerSettings
  onChange: (patch: Partial<ViewerSettings>) => void
  /** Whether any aircraft label has been dragged away from its default position. */
  movedLabels?: boolean
  /** Puts every dragged aircraft label back at its default position; omitted = no reset item. */
  onResetLabels?: () => void
}

/** Right-click menu on the map: trail lines, leader lines, the level-off arc, aircraft labels and where they sit. */
export function MapContextMenu({ point, onClose, settings, onChange, movedLabels = false, onResetLabels }: MapContextMenuProps) {
  const trail = TRAIL_OPTIONS.find((o) => o.value === settings.trailSeconds)?.label ?? "Off"
  const label = LABEL_OPTIONS.find((o) => o.value === settings.labels)?.label ?? "Off"
  return (
    <DropdownMenu open={!!point} onOpenChange={(open) => !open && onClose()} modal={false}>
      <DropdownMenuTrigger asChild>
        <span aria-hidden="true" className="pointer-events-none absolute size-0" style={{ left: point?.x ?? 0, top: point?.y ?? 0 }} />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" side="bottom" sideOffset={2} className="w-56" aria-label="Map display" data-testid="map-context-menu">
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            Trail lines <Current>{trail}</Current>
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent>
            <DropdownMenuRadioGroup value={String(settings.trailSeconds)} onValueChange={(v) => onChange({ trailSeconds: Number(v) })}>
              {TRAIL_OPTIONS.map((o) => (
                <DropdownMenuRadioItem key={o.value} value={String(o.value)}>
                  {o.label}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuSubContent>
        </DropdownMenuSub>

        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            Leader lines <Current>{leaderText(settings.leader)}</Current>
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent>
            <DropdownMenuRadioGroup value={leaderKey(settings.leader)} onValueChange={(v) => onChange({ leader: parseLeader(v, settings.leader) })}>
              <DropdownMenuRadioItem value="off">Off</DropdownMenuRadioItem>
              <DropdownMenuSeparator />
              <DropdownMenuLabel className="text-xs text-muted-foreground">Distance</DropdownMenuLabel>
              {LEADER_OPTIONS.nm.map((n) => (
                <DropdownMenuRadioItem key={`nm${n}`} value={`nm:${n}`}>
                  {n} NM
                </DropdownMenuRadioItem>
              ))}
              <DropdownMenuSeparator />
              <DropdownMenuLabel className="text-xs text-muted-foreground">Time at ground speed</DropdownMenuLabel>
              {LEADER_OPTIONS.min.map((n) => (
                <DropdownMenuRadioItem key={`min${n}`} value={`min:${n}`}>
                  {n} min
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuSubContent>
        </DropdownMenuSub>

        <DropdownMenuCheckboxItem checked={settings.levelOffArc} onCheckedChange={(on) => onChange({ levelOffArc: on === true })}>
          Level-off arc
        </DropdownMenuCheckboxItem>

        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            Aircraft labels <Current>{label}</Current>
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent>
            <DropdownMenuRadioGroup value={settings.labels} onValueChange={(v) => onChange({ labels: v as LabelMode })}>
              {LABEL_OPTIONS.map((o) => (
                <DropdownMenuRadioItem key={o.value} value={o.value}>
                  {o.label}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuSubContent>
        </DropdownMenuSub>

        {onResetLabels && (
          <DropdownMenuItem disabled={!movedLabels} onSelect={onResetLabels}>
            Reset label positions
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
