import { useLayoutEffect, useRef, type ReactNode } from "react"
import { ChartColumnStacked, Crosshair, Maximize, Minus, Plus, Ruler, Rows3, Settings } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { Slider } from "@/components/ui/slider"
import { levelLabel, MAX_SECTOR_LEVEL } from "@/lib/vatglasses"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DisplayMenu, type AirspaceMenu, type HoldsMenu, type ProcedureMenu } from "@/components/DisplayMenu"
import type { MapHandle } from "@/components/MapView"
import { HoldsMenuButton, type HoldsUiProps } from "@/components/HoldsMenuButton"
import { SeparationMenuButton, type SeparationUiProps } from "@/components/SeparationMenuButton"
import type { SettingsSection } from "@/components/SettingsDialog"
import { FinalRunwayMenu, ViewSwitch, type FinalRunwayMenuProps } from "@/components/ViewMenu"
import { PANEL_LABEL_CLASS, useToolbarFit } from "@/hooks/use-toolbar-fit"
import type { ViewerSettings } from "@/lib/settings"
import type { ViewMode } from "@/lib/views"

interface MapControlsProps {
  measuring?: boolean
  onToggleRuler?: () => void
  map: React.RefObject<MapHandle | null>
  settings: ViewerSettings
  onlineSectors?: { message?: string; retry?: () => void }
  onSettings: (patch: Partial<ViewerSettings>) => void
  canFollow: boolean
  following: boolean
  onToggleFollow: () => void
  onFit: () => void
  procedureMenu?: ProcedureMenu
  holdsMenu?: HoldsMenu
  /** The separation scope position's airspace outline; absent while no scope position is chosen. */
  airspaceMenu?: AirspaceMenu
  /** Controlled open state of Layers (the map's right-click menu opens it). */
  layersOpen?: boolean
  onLayersOpenChange?: (open: boolean) => void
  holdsUi?: HoldsUiProps
  separationUi?: SeparationUiProps
  /** What fills the main area. The zoom, fit and follow buttons belong to the map and are hidden in the other views. */
  view?: ViewMode
  /** Absent = no view switch (nothing is open to look at another way). */
  onViewChange?: (view: ViewMode) => void
  /** Runway choice of the final approach view; shown while that view is open. */
  finalRunway?: FinalRunwayMenuProps
  /** The approach on screen has no approach path in the sector package: the runway menu says the glide path angle is assumed. */
  glidePathAssumed?: boolean
  stripBoard?: { visible: boolean; toggle: () => void }
  /** The floating occupancy window; absent = no button (no recording open, or the Statistics view is showing). */
  occupancy?: { open: boolean; toggle: () => void }
  /** Open the Settings dialog, optionally at a section. Absent = no Settings button. */
  onOpenSettings?: (section?: SettingsSection) => void
  /** Sign-in state, last in the row; absent where sign-in is not configured. */
  account?: ReactNode
  /** Height of the toolbar row and the notice under it, for the views they float over: wrapped, the row takes several lines. */
  onToolbarHeight?: (height: number) => void
  /** A sign-in problem, under the row. */
  accountNotice?: ReactNode
}

function Tip({ label, shortcut, side = "left", children }: { label: string; shortcut?: string; side?: "left" | "bottom"; children: ReactNode }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side={side}>
        {label}
        {shortcut && <Kbd className="ml-2">{shortcut}</Kbd>}
      </TooltipContent>
    </Tooltip>
  )
}

/** The column's gap-2 between the row and the notice. */
const NOTICE_GAP = 8

export function MapControls({ map, measuring, onToggleRuler, settings, onSettings, onlineSectors, canFollow, following, onToggleFollow, onFit, procedureMenu, holdsMenu, airspaceMenu, layersOpen, onLayersOpenChange, holdsUi, separationUi, view = "map", onViewChange, finalRunway, glidePathAssumed, stripBoard, occupancy, onOpenSettings, account, accountNotice, onToolbarHeight }: MapControlsProps) {
  const bounds = useRef<HTMLDivElement>(null)
  const row = useRef<HTMLDivElement>(null)
  const notice = useRef<HTMLDivElement>(null)
  const hasNotice = Boolean(accountNotice)
  const labels = useToolbarFit(row, bounds)
  useLayoutEffect(() => {
    const el = row.current
    if (!el || !onToolbarHeight) return
    const report = () => {
      const noticeHeight = notice.current?.offsetHeight ?? 0
      onToolbarHeight(el.offsetHeight + (noticeHeight && noticeHeight + NOTICE_GAP))
    }
    report()
    const observer = new ResizeObserver(report)
    observer.observe(el)
    if (notice.current) observer.observe(notice.current)
    return () => observer.disconnect()
  }, [onToolbarHeight, hasNotice])
  // Hairlines split the groups while any label shows. Icons only, the row may wrap: the groups dissolve so the buttons
  // wrap one by one (two lines on a phone instead of a group per line), and no hairline can start a line.
  const group = "flex items-center gap-1.5 border-l border-line-strong pl-1.5 first:border-l-0 first:pl-0 group-data-[labels=none]/toolbar:contents"
  return (
    // The space the toolbar may take: what the map leaves it, at least half the map. Clicks pass through to the map;
    // only the controls themselves take them.
    <div ref={bounds} className="flex min-w-[min(22rem,50%)] flex-1 justify-end">
    <div className="pointer-events-auto flex max-w-full flex-col items-end gap-2 [--border:var(--line-strong)]" data-tour="map-controls">
      {/*
        Four kinds of control, each with one look: the view switch is a segmented control, panel toggles show a pressed
        state, buttons that open a menu end in a chevron, and the gear opens Settings. Map actions stay as icons below.
      */}
      <div ref={row} className="group/toolbar flex flex-wrap items-center justify-end gap-1.5" role="toolbar" aria-label="Map features" data-labels={labels}>
        {onViewChange && (
          <div className="flex items-center gap-1.5" data-toolbar-group="view">
            <ViewSwitch view={view} onChange={onViewChange} />
            {view === "final" && finalRunway && (
              <FinalRunwayMenu
                {...finalRunway}
                glidePath={glidePathAssumed && onOpenSettings ? { deg: settings.glidePathDeg, onEdit: () => onOpenSettings("final") } : undefined}
              />
            )}
          </div>
        )}
        {(stripBoard || holdsUi || separationUi || occupancy) && (
          <div className={group} data-toolbar-group="panels">
            {stripBoard && (
              <Button variant={stripBoard.visible ? "soft" : "outline"} aria-pressed={stripBoard.visible} onClick={stripBoard.toggle}>
                <Rows3 />
                <span className="sr-only group-data-[labels=all]/toolbar:not-sr-only">Strip board</span>
              </Button>
            )}
            {holdsUi && <HoldsMenuButton ui={holdsUi} />}
            {separationUi && <SeparationMenuButton ui={separationUi} />}
            {occupancy && (
              <Button variant={occupancy.open ? "soft" : "outline"} aria-pressed={occupancy.open} aria-label="Occupancy window" onClick={occupancy.toggle} data-testid="occupancy-button">
                <ChartColumnStacked />
                <span className={PANEL_LABEL_CLASS}>Occupancy</span>
              </Button>
            )}
          </div>
        )}
        <div className={group} data-toolbar-group="display">
          {/* Layers lists what is drawn: the Statistics view draws no traffic, so it leaves Layers out. */}
          {view !== "stats" && (
            <DisplayMenu
              settings={settings}
              onChange={onSettings}
              procedures={procedureMenu}
              holds={holdsMenu}
              airspace={airspaceMenu}
              view={view}
              open={layersOpen}
              onOpenChange={onLayersOpenChange}
            />
          )}
          {onOpenSettings && (
            <Tip label="Settings" side="bottom">
              <Button variant="outline" size="icon" aria-label="Settings" data-settings-trigger onClick={() => onOpenSettings()}>
                <Settings />
              </Button>
            </Tip>
          )}
        </div>
        {account && <div role="group" aria-label="Account" className={group} data-toolbar-group="account">{account}</div>}
      </div>
      {/* The notice decides itself whether there is anything to say; empty, it takes no gap either. */}
      {hasNotice && <div ref={notice} className="empty:hidden">{accountNotice}</div>}
      {view === "map" && settings.onlineSectors && onlineSectors && (
        <div className="w-48 max-w-full rounded-xl border border-line-strong bg-card px-3 py-2 text-xs text-card-foreground">
          <div className="flex items-center justify-between gap-2">
            <span>Online sectors</span>
            <span className="font-mono font-medium">{levelLabel(settings.sectorLevel)}</span>
          </div>
          <Slider
            className="h-7"
            thumbLabel="Sector flight level"
            thumbValueText={levelLabel(settings.sectorLevel)}
            min={0} max={MAX_SECTOR_LEVEL} step={1}
            value={[settings.sectorLevel]}
            onValueChange={([sectorLevel]) => onSettings({ sectorLevel })}
            onWheel={event => {
              if (!event.deltaY || event.ctrlKey) return
              const next = settings.sectorLevel - Math.sign(event.deltaY) * (event.shiftKey ? 1 : 10)
              onSettings({ sectorLevel: Math.max(0, Math.min(MAX_SECTOR_LEVEL, next)) })
            }}
          />
          {onlineSectors.message && <div role="status" className="text-muted-foreground">
            {onlineSectors.message}{" "}
            {onlineSectors.retry && <button className="underline" onClick={onlineSectors.retry}>Retry</button>}
          </div>}
        </div>
      )}
      {view === "map" && (
      <div className="flex flex-col gap-1.5" role="toolbar" aria-label="Map view" aria-orientation="vertical">
      <Tip label="Zoom in">
        <Button variant="outline" size="icon" aria-label="Zoom in" onClick={() => map.current?.zoomIn()}>
          <Plus />
        </Button>
      </Tip>
      <Tip label="Zoom out">
        <Button variant="outline" size="icon" aria-label="Zoom out" onClick={() => map.current?.zoomOut()}>
          <Minus />
        </Button>
      </Tip>
      <Tip label="Fit traffic" shortcut="T">
        <Button variant="outline" size="icon" aria-label="Fit traffic in view" onClick={onFit}>
          <Maximize />
        </Button>
      </Tip>
      <Tip label={following ? "Stop following" : "Follow selected aircraft"} shortcut="F">
        <Button
          variant={following ? "soft" : "outline"}
          size="icon"
          aria-label={following ? "Stop following aircraft" : "Follow selected aircraft"}
          aria-pressed={following}
          disabled={!canFollow}
          onClick={onToggleFollow}
        >
          <Crosshair />
        </Button>
      </Tip>
      {onToggleRuler && (
        <Tip label={measuring ? "Clear distance ruler" : "Measure between two points"}>
          <Button variant={measuring ? "soft" : "outline"} size="icon" aria-label="Distance ruler" aria-pressed={measuring} onClick={onToggleRuler}>
            <Ruler />
          </Button>
        </Tip>
      )}
      </div>
      )}
    </div>
    </div>
  )
}
