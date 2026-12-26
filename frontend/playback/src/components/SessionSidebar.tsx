import type { ReactNode, Ref } from "react"
import { AlertTriangle, ChevronsUpDown, Info, Keyboard, PanelLeftClose, Plane } from "lucide-react"
import { EsPlaybackMark, EsPlaybackWordmark } from "@/components/EsPlaybackMark"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Kbd } from "@/components/ui/kbd"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { ProceduresPanelModel } from "@/hooks/use-procedure-display"
import { ProceduresPanel } from "@/components/ProceduresPanel"
import { SectorPicker } from "@/components/SectorPicker"
import { SeparationEventsPanel, type SeparationUiProps } from "@/components/SeparationMenuButton"
import { TrafficPanel, type TrafficViewProps } from "@/components/TrafficPanel"
import type { SectorsApi } from "@/hooks/use-sectors"
import type { RunwayOverride, RunwayUsePeriod, SectorPackage, TrackAssignment } from "@/sector/types"
import type { SaveState } from "@/hooks/use-library"
import type { AircraftState, SessionSummary } from "@/lib/core-types"
import { formatClock, formatCount, formatDuration } from "@/lib/format"
import { ActivityPanel } from "@/server-recordings/ActivityPanel"
import type { TrackIndex } from "@/lib/track-index"

/** Review tasks only; files (recordings, sectors, storage) live in the Library dialog. */
export type SidebarTab = "traffic" | "events" | "activity" | "config"

/** Everything the Configuration tab and the aircraft details need from the sector layer. */
export interface SectorUiProps {
  sectors: SectorsApi
  /** Attached package id ("" / undefined = none). */
  attachedId: string | undefined
  onAttach: (id: string) => void
  /** The attached package is being read from storage. */
  sectorLoading?: boolean
  sector: SectorPackage | undefined
  periods: RunwayUsePeriod[]
  assignments: ReadonlyMap<string, TrackAssignment>
  overrides: RunwayOverride[]
  onOverride: (airport: string, departure: boolean, runway: string) => void
  onResetOverride: (airport: string, departure: boolean) => void
  procedures?: ProceduresPanelModel
}

export interface SessionSidebarProps {
  session: SessionSummary | null
  saveState: SaveState
  onRetrySave: () => void
  onShowInfo: () => void
  onShowShortcuts: () => void
  /** The session switcher: opens the Library dialog (recordings, import, sectors, storage). */
  onOpenLibrary: () => void
  /** Ways to the server sessions, for a signed-in controller. */
  serverSessions?: ReactNode
  /** Hide the sidebar (desktop); absent where the sidebar cannot collapse (the mobile sheet). */
  onCollapse?: () => void

  tab: SidebarTab
  onTabChange: (tab: SidebarTab) => void

  // traffic
  index: TrackIndex
  states: AircraftState[]
  time: number
  selectedId: string | null
  query: string
  onQueryChange: (q: string) => void
  onSelect: (id: string, jumpTo?: number) => void
  onToggleSeparation?: (id: string) => void
  separationIds?: readonly string[]
  searchRef?: Ref<HTMLInputElement>
  trafficView?: TrafficViewProps
  sectorUi: SectorUiProps
  /** Separation events list (Events tab); absent without a session. */
  separationUi?: SeparationUiProps
  onSeekActivity?: (time: number) => void
}

export function SessionSidebar(p: SessionSidebarProps) {
  const s = p.session
  const scan = p.separationUi?.settings.auto ? p.separationUi.scan : undefined
  const eventCount = scan?.status === "done" ? scan.result.events.length : null
  return (
    <div className="flex h-full min-h-0 flex-col bg-sidebar text-sidebar-foreground [--accent:var(--hover)]">
      <header className="space-y-2.5 border-b px-3 pt-3.5 pb-2.5">
        <div className="flex items-center gap-1">
          <EsPlaybackMark />
          <h1 className="ml-1.5 flex-1">
            <EsPlaybackWordmark />
          </h1>
          <Button variant="ghost" size="icon-sm" aria-label="Keyboard shortcuts" title="Keyboard shortcuts" onClick={p.onShowShortcuts}>
            <Keyboard />
          </Button>
          {p.onCollapse && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button variant="ghost" size="icon-sm" aria-label="Hide sidebar" onClick={p.onCollapse}>
                  <PanelLeftClose />
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                Hide sidebar <Kbd className="ml-2">B</Kbd>
              </TooltipContent>
            </Tooltip>
          )}
        </div>
        <div className="flex items-center gap-1">
          {/* Session switcher: the name is the way to every other recording, import, sectors and storage. */}
          <button
            type="button"
            onClick={p.onOpenLibrary}
            data-tour="library"
            aria-haspopup="dialog"
            aria-label={s ? `Library, current recording ${s.name}` : "Library, no recording open"}
            className="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-1.5 text-left transition-colors duration-150 hover:bg-accent hover:[--muted-foreground:var(--ink-2)]"
          >
            <span className="min-w-0 flex-1">
              {s ? (
                <>
                  <span className="block truncate text-[13.5px] font-medium text-foreground" title={s.name}>
                    {s.name}
                  </span>
                  <span className="tabular block truncate text-xs text-muted-foreground">
                    {formatClock(s.startTime)}–{formatClock(s.endTime)} · {formatDuration(s.endTime - s.startTime)} ·{" "}
                    {formatCount(s.aircraftCount)} aircraft
                  </span>
                </>
              ) : (
                <>
                  <span className="block text-[13.5px] font-medium text-foreground">No recording open</span>
                  <span className="block text-xs text-muted-foreground">Open the library</span>
                </>
              )}
            </span>
            <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          </button>
          {s && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button variant="ghost" size="icon-sm" aria-label="Session details and import diagnostics" onClick={p.onShowInfo}>
                  <Info />
                </Button>
              </TooltipTrigger>
              <TooltipContent>Session details</TooltipContent>
            </Tooltip>
          )}
        </div>
        {p.serverSessions}
      </header>

      {p.saveState.status === "failed" && (
        <div className="border-b p-2">
          <Alert variant="destructive">
            <AlertTriangle />
            <AlertTitle>{p.saveState.quota ? "Not saved: storage is full" : "Not saved to the library"}</AlertTitle>
            <AlertDescription>
              <p>
                {p.saveState.message} The session stays open, but it will be gone after you close or reload this page.
                {p.saveState.quota && " Delete saved sessions you no longer need, then retry."}
              </p>
              <Button size="xs" variant="outline" className="mt-2" onClick={p.onRetrySave}>
                Retry saving
              </Button>
            </AlertDescription>
          </Alert>
        </div>
      )}

      <Tabs value={p.tab} onValueChange={(v) => p.onTabChange(v as SidebarTab)} className="min-h-0 flex-1 gap-0" data-tour="sidebar">
        <div className="shrink-0 overflow-x-auto px-3 pt-3">
          <TabsList aria-label="Session views" className={`w-full ${s?.activityEvents ? "grid h-auto grid-cols-2 rounded-xl [&_[data-slot=tabs-trigger]]:h-8 sm:flex sm:h-9 sm:rounded-full sm:[&_[data-slot=tabs-trigger]]:h-full [&_[data-slot=tabs-trigger]]:px-2 [&_[data-slot=tabs-trigger]]:text-xs" : "min-w-max"}`}>
            <TabsTrigger value="traffic" className="flex-1">
              Traffic
            </TabsTrigger>
            <TabsTrigger value="events" className="flex-1 gap-1">
              Events
              {eventCount !== null && eventCount > 0 && (
                <span className="tabular rounded-full bg-danger-soft px-1.5 text-[11.5px] leading-4 font-medium text-destructive">{eventCount}</span>
              )}
            </TabsTrigger>
            <TabsTrigger value="config" className="flex-1">
              Configuration
            </TabsTrigger>
            {s?.activityEvents && <TabsTrigger value="activity" className="flex-1">Activity</TabsTrigger>}
          </TabsList>
        </div>

        <TabsContent value="traffic" className="flex min-h-0 flex-1 flex-col gap-2 p-3">
          {s ? (
            <TrafficPanel
              index={p.index}
              states={p.states}
              time={p.time}
              selectedId={p.selectedId}
              query={p.query}
              onQueryChange={p.onQueryChange}
              onSelect={p.onSelect}
              onToggleSeparation={p.onToggleSeparation}
              separationIds={p.separationIds}
              searchRef={p.searchRef}
              view={p.trafficView}
            />
          ) : (
            <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-line-strong px-3 py-10 text-center">
              <span className="grid size-12 place-items-center rounded-full border bg-card">
                <Plane className="size-5 text-ink-2" aria-hidden="true" />
              </span>
              <p className="text-[15px] font-[550] text-foreground">No session open</p>
              <p className="text-xs text-muted-foreground">Open a recording to see its traffic here.</p>
              <Button size="sm" variant="outline" onClick={p.onOpenLibrary}>
                Open library
              </Button>
            </div>
          )}
        </TabsContent>

        <TabsContent value="events" className="flex min-h-0 flex-1 flex-col gap-2 p-3">
          {s && p.separationUi ? (
            <SeparationEventsPanel ui={p.separationUi} />
          ) : (
            <p className="px-1 py-6 text-center text-sm text-muted-foreground">Open a session to see its separation events.</p>
          )}
        </TabsContent>

        {s?.activityEvents && p.onSeekActivity && (
          <TabsContent value="activity" className="flex min-h-0 flex-1 flex-col gap-2 p-3">
            <ActivityPanel key={s.id} events={s.activityEvents} time={p.time} onSeek={p.onSeekActivity} />
          </TabsContent>
        )}

        <TabsContent value="config" className="min-h-0 flex-1 space-y-4 overflow-y-auto p-3">
          {!s ? (
            <p className="px-1 py-6 text-center text-sm text-muted-foreground">Open a session to configure runways and procedures.</p>
          ) : (
            <>
              <SectorPicker
                sectors={p.sectorUi.sectors.sectors}
                attachedId={p.sectorUi.attachedId}
                onAttach={p.sectorUi.onAttach}
                loading={p.sectorUi.sectorLoading}
                onImport={p.onOpenLibrary}
              />
              {p.sectorUi.sector ? (
                <ProceduresPanel
                  model={p.sectorUi.procedures}
                  runways={{
                    sector: p.sectorUi.sector,
                    periods: p.sectorUi.periods,
                    overrides: p.sectorUi.overrides,
                    time: p.time,
                    onOverride: p.sectorUi.onOverride,
                    onReset: p.sectorUi.onResetOverride,
                  }}
                />
              ) : (
                p.sectorUi.sectors.sectors &&
                p.sectorUi.sectors.sectors.length > 0 &&
                !p.sectorUi.sectorLoading && (
                  <p className="px-1 py-4 text-center text-sm text-muted-foreground">Choose a sector above to configure runways, SIDs and STARs.</p>
                )
              )}
            </>
          )}
        </TabsContent>
      </Tabs>

    </div>
  )
}
