import { useId, useMemo, useState } from "react"
import { ArrowDownAZ, ArrowUpAZ, ChevronDown, Filter, X } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import type { FacetValue, Facets } from "@/lib/sector-api"
import { SORT_KEYS, clearCriteria, filterChips, isFilterActive, isHoldFilterActive, procedureIdLabel, type FilterGroup, type HoldFilter, type SortSpec } from "@/lib/traffic-view"
import type { TrafficFilter, TrafficSortKey, TrackAssignment } from "@/sector/types"
import { formatCount } from "@/lib/format"
import { cn } from "@/lib/utils"

export interface TrafficFilterBarProps {
  facets: Facets
  filter: TrafficFilter
  onFilterChange: (f: TrafficFilter) => void
  sort: SortSpec
  onSortChange: (s: SortSpec) => void
  /** Selected aircraft's assignment: offers quick actions for its own airports. */
  selectedAssignment?: TrackAssignment
  /** Hold filtering (UI-side). Absent when the session has no hold data. */
  holds?: HoldFilterControls
  className?: string
}

export interface HoldFilterControls {
  filter: HoldFilter
  onChange: (f: HoldFilter) => void
  /** Hold fixes of the session with their assigned aircraft counts. */
  fixes: FacetValue[]
}

const SOURCE_LABELS: Record<string, string> = { filed: "Filed", inferred: "Inferred", unknown: "Unknown" }
/** The sector core adds a "(none)" entry for aircraft without a departure/destination (no flight plan). */
const NONE_VALUE = "(none)"
const displayValue = (group: FilterGroup | "holds", v: string) => {
  if (group === "sources") return SOURCE_LABELS[v] ?? v
  if (group === "sidIds" || group === "starIds") return procedureIdLabel(v)
  if (v === NONE_VALUE && (group === "departures" || group === "destinations")) return "No flight plan"
  return v
}

function FacetSelect({
  group,
  label,
  options,
  selected,
  onChange,
}: {
  group: FilterGroup | "holds"
  label: string
  options: FacetValue[]
  selected: string[]
  onChange: (next: string[]) => void
}) {
  const [q, setQ] = useState("")
  const id = useId()
  const shown = useMemo(() => {
    const t = q.trim().toLowerCase()
    return t ? options.filter((o) => displayValue(group, o.value).toLowerCase().includes(t)) : options
  }, [options, q, group])
  const toggle = (v: string) => onChange(selected.includes(v) ? selected.filter((x) => x !== v) : [...selected, v])
  // Selected values stay listed even if the current session no longer has them, so they can be unticked.
  const missing = selected.filter((v) => !options.some((o) => o.value === v))
  const rows = [...shown, ...missing.map((value) => ({ value, count: 0 }))]

  return (
    <Popover onOpenChange={(o) => !o && setQ("")}>
      <PopoverTrigger asChild>
        <Button
          variant={selected.length ? "soft" : "outline"}
          size="sm"
          disabled={options.length === 0 && selected.length === 0}
          aria-label={`${label} filter${selected.length ? `, ${selected.length} selected` : ""}`}
        >
          {label}
          {selected.length > 0 && <span className="tabular rounded-full bg-card px-1.5 text-[11.5px] leading-4">{selected.length}</span>}
          <ChevronDown className="opacity-60" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-60 space-y-2 p-2" aria-label={`${label} values`}>
        {options.length > 8 && (
          <Input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={`Find ${label.toLowerCase()}`}
            aria-label={`Find ${label.toLowerCase()} value`}
            autoComplete="off"
            spellCheck={false}
            className="h-8 rounded-full"
          />
        )}
        <ul role="group" aria-labelledby={`${id}-h`} className="max-h-56 space-y-0.5 overflow-y-auto">
          <li id={`${id}-h`} className="sr-only">
            {label} values
          </li>
          {rows.length === 0 && <li className="px-1 py-2 text-xs text-muted-foreground">No matching values.</li>}
          {rows.map((o) => (
            <li key={o.value}>
              <label className="flex min-h-8 cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-[13px] hover:bg-accent">
                <input
                  type="checkbox"
                  className="size-3.5 accent-[var(--blue)]"
                  checked={selected.includes(o.value)}
                  onChange={() => toggle(o.value)}
                />
                <span className="min-w-0 flex-1 truncate font-mono text-xs">{displayValue(group, o.value)}</span>
                <span className="tabular text-xs text-muted-foreground">{formatCount(o.count)}</span>
              </label>
            </li>
          ))}
        </ul>
        {selected.length > 0 && (
          <Button size="xs" variant="ghost" className="w-full" onClick={() => onChange([])}>
            Clear {label.toLowerCase()}
          </Button>
        )}
      </PopoverContent>
    </Popover>
  )
}

const top = (list: FacetValue[]) =>
  list.reduce<FacetValue | undefined>((m, o) => (o.value === NONE_VALUE || (m && o.count <= m.count) ? m : o), undefined)

export function TrafficFilterBar({ facets, filter, onFilterChange, sort, onSortChange, selectedAssignment, holds, className }: TrafficFilterBarProps) {
  const [open, setOpen] = useState(false)
  const panelId = useId()
  const chips = filterChips(filter)
  const holdActive = !!holds && isHoldFilterActive(holds.filter)
  const active = isFilterActive(filter) || holdActive
  const holdChipCount = holds ? holds.filter.fixes.length + (holds.filter.heldOnly ? 1 : 0) : 0
  const set = (group: FilterGroup, next: string[]) => onFilterChange({ ...filter, [group]: next } as TrafficFilter)

  // Quick actions: the busiest departure/arrival airport in the session, plus the selected aircraft's own.
  const quick = useMemo(() => {
    const out: { key: string; label: string; apply: (f: TrafficFilter) => TrafficFilter }[] = []
    const add = (kind: "dep" | "arr", icao: string | undefined) => {
      if (!icao || icao === NONE_VALUE || out.some((q) => q.key === `${kind}:${icao}`)) return
      out.push({
        key: `${kind}:${icao}`,
        label: kind === "dep" ? `Departures from ${icao}` : `Arrivals to ${icao}`,
        apply: (f) => ({ ...clearCriteria(f), departures: kind === "dep" ? [icao] : [], destinations: kind === "arr" ? [icao] : [] }),
      })
    }
    add("dep", selectedAssignment?.departure)
    add("arr", selectedAssignment?.destination)
    add("dep", top(facets.departures)?.value)
    add("arr", top(facets.destinations)?.value)
    return out.slice(0, 4)
  }, [facets, selectedAssignment])

  return (
    <div className={cn("space-y-1.5", className)}>
      <div className="flex items-center gap-1.5">
        <Button
          size="sm"
          variant={active ? "soft" : "outline"}
          aria-expanded={open}
          aria-controls={panelId}
          onClick={() => setOpen((o) => !o)}
        >
          <Filter /> Filter
          {active && <span className="tabular rounded-full bg-card px-1.5 text-[11.5px] leading-4">{chips.length + holdChipCount}</span>}
        </Button>
        <Select value={sort.key} onValueChange={(v) => onSortChange({ ...sort, key: v as TrafficSortKey })}>
          <SelectTrigger size="sm" className="min-w-0 flex-1 rounded-full" aria-label="Sort aircraft by">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {SORT_KEYS.map((k) => (
              <SelectItem key={k.key} value={k.key}>
                Sort: {k.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Button
          size="icon-sm"
          variant="outline"
          aria-label={sort.dir === "asc" ? "Sort ascending (click for descending)" : "Sort descending (click for ascending)"}
          onClick={() => onSortChange({ ...sort, dir: sort.dir === "asc" ? "desc" : "asc" })}
        >
          {sort.dir === "asc" ? <ArrowDownAZ /> : <ArrowUpAZ />}
        </Button>
      </div>

      {open && (
        <div id={panelId} className="space-y-2 rounded-xl border bg-card p-2.5">
          <div className="flex flex-wrap gap-1.5" role="group" aria-label="Filter by">
            <FacetSelect group="departures" label="Departure" options={facets.departures} selected={filter.departures} onChange={(n) => set("departures", n)} />
            <FacetSelect group="destinations" label="Arrival" options={facets.destinations} selected={filter.destinations} onChange={(n) => set("destinations", n)} />
            <FacetSelect group="sids" label="SID" options={facets.sids} selected={filter.sids} onChange={(n) => set("sids", n)} />
            <FacetSelect group="stars" label="STAR" options={facets.stars} selected={filter.stars} onChange={(n) => set("stars", n)} />
            <FacetSelect group="sources" label="Source" options={facets.sources} selected={filter.sources} onChange={(n) => set("sources", n as TrafficFilter["sources"])} />
          </div>
          {holds && (
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="Hold filters">
              <label className="flex h-7 cursor-pointer items-center gap-1.5 rounded-full border px-3 text-[12.5px] font-medium">
                <input
                  type="checkbox"
                  className="size-3.5 accent-[var(--blue)]"
                  checked={holds.filter.heldOnly}
                  onChange={(e) => holds.onChange({ ...holds.filter, heldOnly: e.target.checked })}
                />
                Held traffic only
              </label>
              <FacetSelect
                group="holds"
                label="Hold fix"
                options={holds.fixes}
                selected={holds.filter.fixes}
                onChange={(n) => holds.onChange({ ...holds.filter, fixes: n })}
              />
            </div>
          )}
          {quick.length > 0 && (
            <div className="flex flex-wrap gap-1.5" role="group" aria-label="Quick filters">
              {quick.map((q) => (
                <Button key={q.key} size="xs" variant="outline" onClick={() => onFilterChange(q.apply(filter))}>
                  {q.label}
                </Button>
              ))}
            </div>
          )}
          <div className="flex items-center gap-2">
            <span id={`${panelId}-mode`} className="text-xs text-muted-foreground">
              Others
            </span>
            <ToggleGroup
              type="single"
              size="sm"
              aria-labelledby={`${panelId}-mode`}
              value={filter.mode}
              onValueChange={(v) => v && onFilterChange({ ...filter, mode: v as TrafficFilter["mode"] })}
            >
              <ToggleGroupItem value="hide">Hide</ToggleGroupItem>
              <ToggleGroupItem value="dim">Dim</ToggleGroupItem>
            </ToggleGroup>
          </div>
        </div>
      )}

      {active && (
        <ul className="flex flex-wrap items-center gap-1" aria-label="Active filters">
          {chips.map((c) => (
            <li key={`${c.group}:${c.value}`}>
              <Badge className="h-6 gap-1 pr-1 pl-2.5">
                {c.group === "sidIds" || c.group === "starIds" ? (
                  <span className="font-mono">{`${c.groupLabel} ${displayValue(c.group, c.value)}`}</span>
                ) : (
                  <span>
                    {c.groupLabel}: <span className="font-mono">{displayValue(c.group, c.value)}</span>
                  </span>
                )}
                <button
                  type="button"
                  aria-label={`Remove filter ${c.groupLabel} ${displayValue(c.group, c.value)}`}
                  className="grid size-4 place-items-center rounded-full hover:bg-card"
                  onClick={() => set(c.group, ((filter[c.group] ?? []) as string[]).filter((v) => v !== c.value))}
                >
                  <X className="size-3" />
                </button>
              </Badge>
            </li>
          ))}
          {holds?.filter.heldOnly && (
            <li>
              <Badge className="h-6 gap-1 pr-1 pl-2.5">
                <span>Held traffic only</span>
                <button
                  type="button"
                  aria-label="Remove filter Held traffic only"
                  className="grid size-4 place-items-center rounded-full hover:bg-card"
                  onClick={() => holds.onChange({ ...holds.filter, heldOnly: false })}
                >
                  <X className="size-3" />
                </button>
              </Badge>
            </li>
          )}
          {holds?.filter.fixes.map((fx) => (
            <li key={`hold:${fx}`}>
              <Badge className="h-6 gap-1 pr-1 pl-2.5">
                <span>
                  Hold: <span className="font-mono">{fx}</span>
                </span>
                <button
                  type="button"
                  aria-label={`Remove filter Hold ${fx}`}
                  className="grid size-4 place-items-center rounded-full hover:bg-card"
                  onClick={() => holds.onChange({ ...holds.filter, fixes: holds.filter.fixes.filter((v) => v !== fx) })}
                >
                  <X className="size-3" />
                </button>
              </Badge>
            </li>
          ))}
          <li>
            <Button
              size="xs"
              variant="ghost"
              onClick={() => {
                onFilterChange(clearCriteria(filter))
                if (holds && holdActive) holds.onChange({ heldOnly: false, fixes: [] })
              }}
            >
              Clear all
            </Button>
          </li>
        </ul>
      )}
    </div>
  )
}
