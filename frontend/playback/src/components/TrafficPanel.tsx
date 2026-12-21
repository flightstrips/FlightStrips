import { memo, useCallback, useMemo, useRef, type Ref } from "react"
import { Search, UnfoldHorizontal, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { Input } from "@/components/ui/input"
import { Kbd } from "@/components/ui/kbd"
import type { AircraftState } from "@/lib/core-types"
import { TrafficFilterBar, type HoldFilterControls } from "@/components/TrafficFilterBar"
import { formatClock, formatCount } from "@/lib/format"
import { formatLevel, type LevelSettings } from "@/lib/level"
import { useLevelSettings } from "@/hooks/use-level-settings"
import type { Facets } from "@/lib/sector-api"
import { applyVisibility, sortStates, type SortSpec, type VisibilityFn } from "@/lib/traffic-view"
import type { TrackAssignment, TrafficFilter } from "@/sector/types"
import { searchTracks, type TrackEntry, type TrackIndex } from "@/lib/track-index"
import { cn } from "@/lib/utils"

const ROW_LIMIT = 250

/** Filter/sort state for the traffic list (owned by App, persisted per session). */
export interface TrafficViewProps {
  assignments: ReadonlyMap<string, TrackAssignment>
  facets: Facets
  filter: TrafficFilter
  onFilterChange: (f: TrafficFilter) => void
  sort: SortSpec
  onSortChange: (s: SortSpec) => void
  /** null = no active filter. */
  visibility: VisibilityFn | null
  selectedAssignment?: TrackAssignment
  /** Hold filter controls; absent when the session has no hold data. */
  holds?: HoldFilterControls
}

interface TrafficPanelProps {
  index: TrackIndex
  states: AircraftState[]
  time: number
  selectedId: string | null
  query: string
  onQueryChange: (q: string) => void
  onSelect: (id: string, jumpTo?: number) => void
  /** Ctrl/Cmd/Shift-click on a row toggles the aircraft in the separation selection. */
  onToggleSeparation?: (id: string) => void
  /** Aircraft in the separation selection (marked in the list). */
  separationIds?: readonly string[]
  searchRef?: Ref<HTMLInputElement>
  view?: TrafficViewProps
}

interface RowProps {
  id: string
  callsign: string
  detail: string
  right?: string
  active: boolean
  selected: boolean
  dim?: boolean
  inSeparation?: boolean
  onSelect: (id: string) => void
  onToggleSeparation?: (id: string) => void
}

const Row = memo(function Row({ id, callsign, detail, right, active, selected, dim, inSeparation, onSelect, onToggleSeparation }: RowProps) {
  return (
    <li className="group/row relative">
      <button
        type="button"
        onClick={(e) => (onToggleSeparation && (e.ctrlKey || e.metaKey || e.shiftKey) ? onToggleSeparation(id) : onSelect(id))}
        aria-pressed={selected}
        data-separation={inSeparation ? "true" : undefined}
        className={cn(
          "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors duration-150 hover:bg-accent hover:text-foreground hover:[--muted-foreground:var(--ink-2)] focus-visible:-outline-offset-2",
          onToggleSeparation && "pr-9",
          // Secondary text steps up to ink-2 on a hovered or selected row: ink-3 falls under 4.5:1 there.
          selected && "bg-chip text-foreground [--muted-foreground:var(--ink-2)] hover:bg-chip",
          inSeparation && "ring-1 ring-brand/70 ring-inset",
        )}
      >
        <span
          aria-hidden="true"
          className={cn("size-1.5 shrink-0 rounded-full", selected ? "bg-live" : active ? "bg-foreground/60" : "bg-muted-foreground/30")}
        />
        <span className={cn("w-24 shrink-0 truncate font-mono text-sm", dim ? "text-muted-foreground italic" : "font-medium")}>{callsign}</span>
        {dim && (
          <span className="shrink-0 rounded-sm border border-line-strong px-1 text-[11.5px] leading-4 text-muted-foreground">
            <span aria-hidden="true">no match</span>
            <span className="sr-only">Does not match the active filter.</span>
          </span>
        )}
        {inSeparation && <span className="sr-only">In the separation selection.</span>}
        <span className="tabular min-w-0 flex-1 truncate text-xs text-muted-foreground">{detail}</span>
        {right && <span className="tabular shrink-0 font-mono text-xs text-muted-foreground">{right}</span>}
      </button>
      {/* Visible path to what Ctrl/Shift-click does: shown on hover/focus, and always while the aircraft is in the set. */}
      {onToggleSeparation && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={inSeparation ? `Remove ${callsign} from the separation selection` : `Add ${callsign} to the separation selection`}
              aria-pressed={!!inSeparation}
              onClick={() => onToggleSeparation(id)}
              className={cn(
                "absolute top-1/2 right-1 -translate-y-1/2 text-muted-foreground opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100",
                inSeparation && "text-brand opacity-100",
              )}
            >
              <UnfoldHorizontal />
            </Button>
          </TooltipTrigger>
          <TooltipContent side="left">
            {inSeparation ? "Remove from separation" : "Add to separation"}
            <Kbd className="ml-2">Ctrl+click</Kbd>
          </TooltipContent>
        </Tooltip>
      )}
    </li>
  )
})

function rowDetail(s: AircraftState, a: TrackAssignment | undefined, levels: LevelSettings): string {
  const base = `${formatLevel(s, levels)}  ${Math.round(s.speed)} kt`
  const route = a?.departure || a?.destination ? `${a.departure ?? "?"}→${a.destination ?? "?"}` : ""
  return route ? `${route}  ${base}` : base
}

export function TrafficPanel({ index, states, time, selectedId, query, onQueryChange, onSelect, onToggleSeparation, separationIds, searchRef, view }: TrafficPanelProps) {
  const sepSet = useMemo(() => new Set(separationIds ?? []), [separationIds])
  const latestToggle = useRef(onToggleSeparation)
  latestToggle.current = onToggleSeparation
  const toggleSep = useCallback((id: string) => latestToggle.current?.(id), [])
  const hasToggle = !!onToggleSeparation
  const levels = useLevelSettings()
  const trimmed = query.trim()
  const search = useMemo(() => (trimmed ? searchTracks(index, trimmed, ROW_LIMIT) : null), [index, trimmed])
  const searchSummary = search ? `${formatCount(search.total)} ${search.total === 1 ? "match" : "matches"} in this session` : ""
  const activeIds = useMemo(() => new Set(states.map((s) => s.trackId)), [states])
  const rows = useMemo(() => {
    const ordered = view ? sortStates(states, view.assignments, view.sort, index) : sortStates(states, new Map(), { key: "callsign", dir: "asc" })
    return applyVisibility(ordered, view?.visibility ?? null)
  }, [states, view, index])
  const stateById = useMemo(() => new Map(states.map((s) => [s.trackId, s])), [states])

  // Row callbacks must be referentially stable so memoised rows do not re-render on every 250 ms state tick.
  const entryById = useMemo(() => new Map(index.entries.map((e) => [e.id, e])), [index])
  const latest = useRef({ onSelect, activeIds, entryById })
  latest.current = { onSelect, activeIds, entryById }
  const pick = useCallback((id: string) => {
    const { onSelect: select, activeIds: live, entryById: entries } = latest.current
    const entry = entries.get(id)
    select(id, !live.has(id) && entry ? entry.start : undefined)
  }, [])
  const chooseEntry = (e: TrackEntry) => pick(e.id)

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="relative">
        <Search className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
        <Input
          ref={searchRef}
          type="search"
          value={query}
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              if (query) onQueryChange("")
              else e.currentTarget.blur()
              e.stopPropagation()
            } else if (e.key === "Enter" && search?.results[0]) {
              chooseEntry(search.results[0])
            }
          }}
          placeholder="Search callsign"
          aria-label="Search callsign"
          autoComplete="off"
          spellCheck={false}
          className="rounded-full pr-14 pl-8"
        />
        {query ? (
          <Button
            variant="ghost"
            size="icon-xs"
            className="absolute top-1/2 right-1.5 -translate-y-1/2"
            aria-label="Clear search"
            onClick={() => onQueryChange("")}
          >
            <X />
          </Button>
        ) : (
          <Kbd className="absolute top-1/2 right-2.5 -translate-y-1/2">/</Kbd>
        )}
      </div>

      {view && (
        <TrafficFilterBar
          facets={view.facets}
          filter={view.filter}
          onFilterChange={view.onFilterChange}
          sort={view.sort}
          onSortChange={view.onSortChange}
          selectedAssignment={view.selectedAssignment}
          holds={view.holds}
        />
      )}

      {/* Not a live region: the clock and count change several times a second during playback. Only the search result
          count, which changes when the user types, is announced. */}
      <p className="tabular px-0.5 text-xs text-muted-foreground">
        {search
          ? searchSummary
          : rows.length === states.length
            ? `${formatCount(states.length)} aircraft at ${formatClock(time)}`
            : `${formatCount(rows.length)} of ${formatCount(states.length)} aircraft at ${formatClock(time)}`}
      </p>
      <p className="sr-only" aria-live="polite" aria-atomic="true">
        {searchSummary}
      </p>

      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain" tabIndex={-1}>
        {search ? (
          search.results.length === 0 ? (
            <p className="px-2 py-6 text-center text-sm text-muted-foreground">No callsign matches “{trimmed}”.</p>
          ) : (
            <ul>
              {search.results.map((e) => {
                const live = stateById.get(e.id)
                return (
                  <Row
                    key={e.id}
                    id={e.id}
                    callsign={e.callsign}
                    detail={live ? `${formatLevel(live, levels)} now` : `${formatClock(e.start)}–${formatClock(e.end)}`}
                    active={!!live}
                    selected={e.id === selectedId}
                    inSeparation={sepSet.has(e.id)}
                    onSelect={pick}
                    onToggleSeparation={hasToggle ? toggleSep : undefined}
                  />
                )
              })}
              {search.total > search.results.length && (
                <li className="px-2 py-2 text-xs text-muted-foreground">
                  Showing {search.results.length} of {formatCount(search.total)}. Keep typing to narrow.
                </li>
              )}
            </ul>
          )
        ) : rows.length === 0 ? (
          <p className="px-2 py-6 text-center text-sm text-muted-foreground">
            {states.length > 0
              ? "No aircraft match the active filters at this time. Remove a filter or switch to Dim."
              : "No aircraft reporting at this time. Press play, drag the timeline, or search for a callsign to jump to one."}
          </p>
        ) : (
          <ul>
            {rows.slice(0, ROW_LIMIT).map(({ state: s, dim }) => (
              <Row
                key={s.trackId}
                id={s.trackId}
                callsign={s.callsign}
                detail={rowDetail(s, view?.assignments.get(s.trackId), levels)}
                active
                dim={dim}
                selected={s.trackId === selectedId}
                inSeparation={sepSet.has(s.trackId)}
                onSelect={pick}
                onToggleSeparation={hasToggle ? toggleSep : undefined}
              />
            ))}
            {rows.length > ROW_LIMIT && (
              <li className="px-2 py-2 text-xs text-muted-foreground">
                Showing {ROW_LIMIT} of {formatCount(rows.length)}. Search to find a specific callsign.
              </li>
            )}
          </ul>
        )}
      </div>
    </div>
  )
}
