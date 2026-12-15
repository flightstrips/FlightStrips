import { useEffect, useId, useMemo, useRef, useState } from "react"
import { ListOrdered, Ruler } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Kbd } from "@/components/ui/kbd"
import { Label } from "@/components/ui/label"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Progress } from "@/components/ui/progress"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import type { ScanState } from "@/hooks/use-separation-scan"
import { formatClock, formatDuration } from "@/lib/format"
import {
  LEVEL_BANDS,
  eventRuleLabel,
  filterEvents,
  isFormationEvent,
  sortEvents,
  type EventSort,
  type LevelBand,
} from "@/lib/separation-format"
import type { SeparationSettings } from "@/lib/settings"
import type { FinalAirportOption, FinalConfig } from "@/separation/finals"
import { cn } from "@/lib/utils"
import type { SepEvent } from "@/separation/types"
import type { AirspacePosition } from "@/sector/types"

export interface SeparationUiProps {
  settings: SeparationSettings
  onSettings: (patch: Partial<SeparationSettings>) => void
  /** Automatic pairs infringing right now. */
  infringements: number
  /** Reduced separation on final: sector present (runways known) and the airports it can apply to (runways + traffic). */
  finalApproach?: { available: boolean; airports: FinalAirportOption[] }
  scan: ScanState
  airspace?: {
    positions?: readonly AirspacePosition[]
    positionId?: string
    onChange: (positionId: string | undefined) => void
    /** Outline the selected position's lateral airspace on the map. */
    showOnMap?: boolean
    onShowOnMapChange?: (on: boolean) => void
    unavailable?: string
  }
  onEventClick: (event: SepEvent) => void
  /** Manual selection. */
  manualCount: number
  windowOpen: boolean
  onOpenWindow: () => void
  onClearSet: () => void
  /** Show the events list (the sidebar Events tab). */
  onShowEvents?: () => void
  /** The event last jumped to, highlighted in the list. */
  activeEventId?: string | null
}

/** Numeric input that commits (clamped) on blur / Enter. */
function NumberField({
  id,
  label,
  value,
  min,
  max,
  step,
  unit,
  onCommit,
}: {
  id: string
  label: string
  value: number
  min: number
  max: number
  step: number
  unit: string
  onCommit: (v: number) => void
}) {
  const [text, setText] = useState(String(value))
  useEffect(() => setText(String(value)), [value])
  const commit = () => {
    const n = Number(text)
    const next = text.trim() === "" || !Number.isFinite(n) ? value : Math.min(max, Math.max(min, n))
    setText(String(next))
    if (next !== value) onCommit(next)
  }
  return (
    <div className="flex items-center justify-between gap-2">
      <Label htmlFor={id} className="text-xs font-normal">
        {label}
      </Label>
      <div className="flex items-center gap-1.5">
        <Input
          id={id}
          type="number"
          inputMode="decimal"
          min={min}
          max={max}
          step={step}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => e.key === "Enter" && commit()}
          className="tabular h-7 w-20 text-right font-mono text-xs"
        />
        <span className="w-6 text-xs text-muted-foreground">{unit}</span>
      </div>
    </div>
  )
}

/** "Reduced final" settings: global parameters and per-airport on/off + runway subset. */
function ReducedFinal({ settings, onSettings, info }: { settings: SeparationSettings; onSettings: (p: Partial<SeparationSettings>) => void; info: NonNullable<SeparationUiProps["finalApproach"]> }) {
  const f = settings.final
  const patch = (p: Partial<FinalConfig>) => onSettings({ final: { ...f, ...p } })
  const setAirport = (icao: string, o: { enabled?: boolean; runways?: string[] }) => {
    const next = { ...f.airports }
    const merged = { ...next[icao], ...o }
    if (merged.enabled !== false) delete merged.enabled
    if (merged.runways === undefined) delete merged.runways
    if (Object.keys(merged).length === 0) delete next[icao]
    else next[icao] = merged
    patch({ airports: next })
  }
  return (
    <fieldset className="space-y-1.5 border-t pt-2" data-testid="sep-final">
      <legend className="sr-only">Reduced separation on final</legend>
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor="sep-final-on">Reduced final</Label>
        <div className="flex items-center gap-2">
          {!info.available && <span className="text-xs text-muted-foreground">Needs sector file</span>}
          <Switch id="sep-final-on" checked={f.enabled} onCheckedChange={(v) => patch({ enabled: v })} />
        </div>
      </div>
      <div className={cn("space-y-1.5", (!f.enabled || !info.available) && "opacity-50")}>
        <NumberField id="sep-final-min" label="Final minimum" value={f.minimumNm} min={0.5} max={5} step={0.5} unit="NM" onCommit={(v) => patch({ minimumNm: v })} />
        <NumberField id="sep-final-within" label="Final within" value={f.withinNm} min={1} max={30} step={1} unit="NM" onCommit={(v) => patch({ withinNm: v })} />
        <NumberField id="sep-final-lateral" label="Final lateral" value={f.lateralNm} min={0.1} max={5} step={0.1} unit="NM" onCommit={(v) => patch({ lateralNm: v })} />
        <NumberField id="sep-final-track" label="Final track" value={f.trackToleranceDeg} min={1} max={90} step={1} unit="°" onCommit={(v) => patch({ trackToleranceDeg: v })} />
        <NumberField id="sep-final-height" label="Final below" value={f.maxHeightFt} min={500} max={10000} step={500} unit="ft AAL" onCommit={(v) => patch({ maxHeightFt: v })} />
        {info.available && f.enabled && (
          <ul className="max-h-40 space-y-1.5 overflow-x-hidden overflow-y-auto pt-1" aria-label="Reduced final airports">
            {info.airports.length === 0 && <li className="text-xs text-muted-foreground">No airports with runways and traffic.</li>}
            {info.airports.map((a) => {
              const o = f.airports[a.airport]
              const on = o?.enabled !== false
              const selected = o?.runways ?? a.runways
              return (
                <li key={a.airport} className="flex items-start justify-between gap-2">
                  <div className="flex shrink-0 items-center gap-2 pt-1">
                    <Switch
                      size="sm"
                      aria-label={`Reduced final ${a.airport}`}
                      checked={on}
                      onCheckedChange={(v) => setAirport(a.airport, { enabled: v })}
                    />
                    <span className="font-mono text-xs">{a.airport}</span>
                  </div>
                  <ToggleGroup
                    type="multiple"
                    size="sm"
                    disabled={!on}
                    aria-label={`Runways ${a.airport}`}
                    value={selected}
                    onValueChange={(v) => setAirport(a.airport, { runways: v.length === a.runways.length ? undefined : v })}
                    className="h-auto min-w-0 flex-1 flex-wrap justify-end gap-1 rounded-none bg-transparent p-0 data-[size=sm]:h-auto"
                  >
                    {a.runways.map((r) => (
                      <ToggleGroupItem key={r} value={r} className="h-6 rounded-full border px-2 font-mono text-xs data-[size=sm]:px-2 data-[size=sm]:text-xs data-[state=on]:border-transparent data-[state=on]:bg-brand-soft data-[state=on]:text-brand-ink data-[state=on]:shadow-none">
                        {r}
                      </ToggleGroupItem>
                    ))}
                  </ToggleGroup>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </fieldset>
  )
}

function eventDescription(e: SepEvent): string {
  return `${e.callsignA} and ${e.callsignB}, ${formatClock(e.start)}, ${formatDuration(e.end - e.start)}, minimum ${e.minDistanceNm.toFixed(1)} NM and ${Math.round(e.verticalFtAtClosest)} ft, ${eventRuleLabel(e)}${isFormationEvent(e) ? ", formation" : ""}${e.assumed ? ", assumed" : ""}`
}

export function EventRow({ e, onClick, active }: { e: SepEvent; onClick: (e: SepEvent) => void; active?: boolean }) {
  const ref = useRef<HTMLButtonElement>(null)
  // Stepping with [ / ] moves the highlight; keep it in view.
  useEffect(() => {
    if (active) ref.current?.scrollIntoView?.({ block: "nearest" })
  }, [active])
  return (
    <li>
      <button
        ref={ref}
        type="button"
        data-testid={`sep-event-${e.id}`}
        aria-label={eventDescription(e)}
        aria-current={active ? "true" : undefined}
        onClick={() => onClick(e)}
        className={cn(
          "tabular flex w-full flex-col gap-0.5 rounded-md px-2 py-1.5 text-left font-mono text-xs leading-tight transition-colors duration-150 hover:bg-accent hover:[--muted-foreground:var(--ink-2)] focus-visible:-outline-offset-2",
          active && "bg-brand-soft hover:bg-brand-soft",
        )}
      >
        <span className="flex items-baseline gap-2">
          <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-foreground">
            {e.callsignA} / {e.callsignB}
          </span>
          <span className="shrink-0 text-muted-foreground">{formatClock(e.start)}</span>
          <span className="w-10 shrink-0 text-right text-muted-foreground">{formatDuration(e.end - e.start)}</span>
        </span>
        <span className="flex items-baseline gap-2 text-muted-foreground">
          <span className="text-destructive">
            {e.minDistanceNm.toFixed(1)} NM / {Math.round(e.verticalFtAtClosest)} ft
          </span>
          <span className="min-w-0 flex-1 truncate">{eventRuleLabel(e)}</span>
          {isFormationEvent(e) && (
            <span className="shrink-0 rounded-full bg-warn-soft px-1.5 font-sans text-xs font-medium text-warning" data-testid="sep-formation-tag">
              Formation
            </span>
          )}
          {e.assumed && (
            <span className="shrink-0 rounded-sm border border-line-strong px-1 font-sans text-xs" title="Assumed inputs (unknown RVSM, wake category or flight level)">
              assumed
            </span>
          )}
        </span>
      </button>
    </li>
  )
}

const SORTS: { value: EventSort; label: string }[] = [
  { value: "time", label: "Time" },
  { value: "duration", label: "Duration" },
  { value: "distance", label: "Distance" },
]

export function SeparationEvents({
  scan,
  onEventClick,
  activeId,
  fill = false,
}: {
  scan: ScanState
  onEventClick: (e: SepEvent) => void
  /** The event last jumped to (highlighted). */
  activeId?: string | null
  /** Grow the list to fill a flex column (sidebar tab) instead of capping its height. */
  fill?: boolean
}) {
  const [sort, setSort] = useState<EventSort>("time")
  const [band, setBand] = useState<LevelBand>("all")
  const [hideFormation, setHideFormation] = useState(false)
  const events = scan.status === "done" ? scan.result.events : null
  const shown = useMemo(() => {
    if (!events) return []
    const list = sortEvents(filterEvents(events, band), sort)
    return hideFormation ? list.filter((e) => !isFormationEvent(e)) : list
  }, [events, sort, band, hideFormation])
  const hasFormation = useMemo(() => !!events?.some(isFormationEvent), [events])

  if (scan.status === "running") return <ScanProgress progress={scan.progress} />
  if (scan.status === "error") return <p className="text-xs text-destructive">Scan failed: {scan.message}</p>
  if (!events) return null
  return (
    <div className={cn("space-y-2", fill && "flex min-h-0 flex-1 flex-col")}>
      <div className="flex items-center justify-between gap-2">
        <span className="tabular text-xs text-muted-foreground" data-testid="sep-event-count">
          {shown.length === events.length ? `${events.length} events` : `${shown.length} of ${events.length} events`}
        </span>
        <Select value={band} onValueChange={(v) => setBand(v as LevelBand)}>
          <SelectTrigger size="sm" aria-label="Level band" className="h-7 w-32 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {LEVEL_BANDS.map((b) => (
              <SelectItem key={b.value} value={b.value}>
                {b.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {hasFormation && (
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="sep-hide-formation" className="text-xs font-normal">
            Hide formation
          </Label>
          <Switch id="sep-hide-formation" checked={hideFormation} onCheckedChange={setHideFormation} />
        </div>
      )}
      <ToggleGroup
        type="single"
        size="sm"
        className="w-full"
        aria-label="Sort events"
        value={sort}
        onValueChange={(v) => v && setSort(v as EventSort)}
      >
        {SORTS.map((s) => (
          <ToggleGroupItem key={s.value} value={s.value} className="flex-1 text-xs">
            {s.label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      {shown.length === 0 ? (
        <p className="text-xs text-muted-foreground">No events.</p>
      ) : (
        <ul
          className={cn("-mx-1 space-y-0.5 overflow-y-auto overscroll-contain", fill ? "min-h-0 flex-1" : "max-h-64")}
          aria-label="Separation events"
        >
          {shown.map((e) => (
            <EventRow key={e.id} e={e} onClick={onEventClick} active={e.id === activeId} />
          ))}
        </ul>
      )}
    </div>
  )
}

function ScanProgress({ progress }: { progress: number }) {
  const pct = Math.round(progress * 100)
  return (
    <div className="space-y-1.5" role="status">
      <p className="tabular text-xs text-muted-foreground">Scanning session {pct} %</p>
      <Progress value={pct} aria-label="Session scan progress" />
    </div>
  )
}

const WHOLE_SESSION = "whole-session"

function SeparationScope({ airspace }: { airspace: NonNullable<SeparationUiProps["airspace"]> }) {
  const id = useId()
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id} className="text-xs">Separation scope</Label>
        <Select
          value={airspace.positionId ?? WHOLE_SESSION}
          onValueChange={(v) => airspace.onChange(v === WHOLE_SESSION ? undefined : v)}
          disabled={!airspace.positions?.length}
        >
          <SelectTrigger id={id} size="sm" className="min-w-0 max-w-[65%] text-xs" aria-describedby={airspace.unavailable ? `${id}-hint` : undefined}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent position="popper" align="end">
            <SelectItem value={WHOLE_SESSION}>Whole session</SelectItem>
            {airspace.positions?.map((p) => <SelectItem key={p.id} value={p.id}>{p.label}</SelectItem>)}
          </SelectContent>
        </Select>
      </div>
      {airspace.positionId && airspace.onShowOnMapChange && (
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor={`${id}-map`} className="text-xs font-normal text-muted-foreground">Outline airspace on map</Label>
          <Switch id={`${id}-map`} size="sm" checked={airspace.showOnMap ?? false} onCheckedChange={airspace.onShowOnMapChange} />
        </div>
      )}
      {airspace.unavailable && <p id={`${id}-hint`} className="text-xs text-muted-foreground">{airspace.unavailable}</p>}
    </div>
  )
}

/** Sidebar "Events" tab: the scanned separation events, with the list filling the tab. */
export function SeparationEventsPanel({ ui }: { ui: SeparationUiProps }) {
  if (!ui.settings.auto) {
    return (
      <div className="flex flex-col items-center gap-2 px-3 py-10 text-center">
        <p className="text-sm font-medium">Automatic separation is off</p>
        <p className="text-xs text-muted-foreground">Turn it on to scan the whole session for infringements.</p>
        <Button size="sm" variant="outline" onClick={() => ui.onSettings({ auto: true })}>
          Turn on
        </Button>
      </div>
    )
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      {ui.airspace && <SeparationScope airspace={ui.airspace} />}
      <SeparationEvents scan={ui.scan} onEventClick={ui.onEventClick} activeId={ui.activeEventId} fill />
      {ui.scan.status === "done" && ui.scan.result.events.length > 0 && (
        <p className="text-xs text-muted-foreground">
          Step through events with <Kbd>[</Kbd> and <Kbd>]</Kbd>.
        </p>
      )}
    </div>
  )
}

/** Map-toolbar feature button: modes and settings, plus a summary that opens the Events tab. The badge counts current automatic infringements. */
export function SeparationMenuButton({ ui }: { ui: SeparationUiProps }) {
  const { settings: s, onSettings } = ui
  const [open, setOpen] = useState(false)
  const badge = s.auto ? ui.infringements : 0
  const eventCount = ui.scan.status === "done" ? ui.scan.result.events.length : null
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          aria-label={badge > 0 ? `Separation, ${badge} ${badge === 1 ? "infringement" : "infringements"}` : "Separation"}
          data-tour="separation"
        >
          <Ruler />
          <span className="hidden sm:inline">Separation</span>
          {badge > 0 && (
            <span aria-hidden="true" data-testid="sep-badge" className="tabular -mr-1 rounded-full bg-danger-soft px-1.5 text-[11.5px] leading-[18px] font-medium text-destructive">
              {badge}
            </span>
          )}
        </Button>
      </PopoverTrigger>
      <PopoverContent side="bottom" align="end" className="max-h-[75dvh] w-96 space-y-3 overflow-x-hidden overflow-y-auto">
        <div className="flex items-center justify-between gap-2">
          <Label htmlFor="sep-auto">Automatic</Label>
          <Switch id="sep-auto" checked={s.auto} onCheckedChange={(v) => onSettings({ auto: v })} />
        </div>
        {ui.airspace && <SeparationScope airspace={ui.airspace} />}
        {s.auto &&
          (ui.scan.status === "running" ? (
            <ScanProgress progress={ui.scan.progress} />
          ) : ui.scan.status === "error" ? (
            <p className="text-xs text-destructive">Scan failed: {ui.scan.message}</p>
          ) : eventCount !== null ? (
            <div className="flex items-center justify-between gap-2">
              <span className="tabular text-xs text-muted-foreground" data-testid="sep-summary">
                {eventCount === 1 ? "1 event" : `${eventCount} events`} in this session
              </span>
              {ui.onShowEvents && (
                <Button
                  size="xs"
                  variant="outline"
                  onClick={() => {
                    setOpen(false)
                    ui.onShowEvents?.()
                  }}
                >
                  <ListOrdered /> Show events
                </Button>
              )}
            </div>
          ) : null)}
        <div className="flex items-center justify-between gap-2">
          <Label id="sep-manual-label">Manual</Label>
          <div className="flex items-center gap-1.5">
            <span className="tabular text-xs text-muted-foreground" aria-live="polite">
              {ui.manualCount} selected
            </span>
            <Button size="xs" variant="outline" aria-describedby="sep-manual-label" onClick={ui.onOpenWindow} disabled={ui.manualCount < 2}>
              {ui.windowOpen ? "Raise" : "Open"}
            </Button>
            <Button size="xs" variant="outline" onClick={ui.onClearSet} disabled={ui.manualCount === 0}>
              Clear
            </Button>
          </div>
        </div>

        <fieldset className="space-y-1.5 border-t pt-2">
          <legend className="sr-only">Separation settings</legend>
          <NumberField id="sep-margin-nm" label="Close margin" value={s.marginNm} min={0} max={10} step={0.5} unit="NM" onCommit={(v) => onSettings({ marginNm: v })} />
          <NumberField id="sep-margin-ft" label="Close margin" value={s.marginFt} min={0} max={2000} step={100} unit="ft" onCommit={(v) => onSettings({ marginFt: v })} />
          <div className="flex items-center justify-between gap-2 pt-1">
            <Label htmlFor="sep-exclude">Exclude aerodrome traffic</Label>
            <Switch id="sep-exclude" checked={s.excludeAerodrome} onCheckedChange={(v) => onSettings({ excludeAerodrome: v })} />
          </div>
          <div className={cn("space-y-1.5", !s.excludeAerodrome && "opacity-50")}>
            <NumberField id="sep-agl" label="Below" value={s.aerodromeAglFt} min={0} max={10000} step={100} unit="ft AGL" onCommit={(v) => onSettings({ aerodromeAglFt: v })} />
            <NumberField id="sep-radius" label="Within" value={s.aerodromeRadiusNm} min={0} max={30} step={1} unit="NM" onCommit={(v) => onSettings({ aerodromeRadiusNm: v })} />
          </div>
        </fieldset>

        {ui.finalApproach && <ReducedFinal settings={s} onSettings={onSettings} info={ui.finalApproach} />}
      </PopoverContent>
    </Popover>
  )
}
