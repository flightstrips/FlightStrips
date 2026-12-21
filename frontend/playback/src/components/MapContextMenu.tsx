import { useRef } from "react"
import { Layers } from "lucide-react"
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
import { LABEL_OPTIONS, LEADER_OPTIONS, leaderKey, leaderText, parseLeader, TRAIL_OPTIONS, type LabelMode, type ViewerSettings } from "@/lib/settings"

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
  /** Open the Layers menu, which lists everything the map draws. */
  onOpenLayers?: () => void
}

/**
 * Right-click menu on the map: a shortcut to the traffic options of Layers (trail lines, leader lines, the level-off arc
 * and aircraft labels), and putting dragged labels back.
 */
export function MapContextMenu({ point, onClose, settings, onChange, movedLabels = false, onResetLabels, onOpenLayers }: MapContextMenuProps) {
  // Layers opens only once this menu has finished closing, so the menu's own focus return cannot pull focus out of the
  // popover. A safeguard: Radix returns focus to the trigger, which here is a span that cannot take it.
  const openLayers = useRef(false)
  const trail = TRAIL_OPTIONS.find((o) => o.value === settings.trailSeconds)?.label ?? "Off"
  const label = LABEL_OPTIONS.find((o) => o.value === settings.labels)?.label ?? "Off"
  return (
    <DropdownMenu open={!!point} onOpenChange={(open) => !open && onClose()} modal={false}>
      <DropdownMenuTrigger asChild>
        <span aria-hidden="true" className="pointer-events-none absolute size-0" style={{ left: point?.x ?? 0, top: point?.y ?? 0 }} />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        side="bottom"
        sideOffset={2}
        className="w-56"
        aria-label="Map display"
        data-testid="map-context-menu"
        onCloseAutoFocus={(e) => {
          if (!openLayers.current) return
          openLayers.current = false
          e.preventDefault()
          onOpenLayers?.()
        }}
      >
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

        {onOpenLayers && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => (openLayers.current = true)}>
              <Layers /> All layers…
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
