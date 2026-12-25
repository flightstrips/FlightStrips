import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode, type CSSProperties } from "react"
import { ChartColumn, ChevronLeft, ChevronRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { useThrottledTime } from "@/hooks/use-engine"
import type { CoverageState } from "@/hooks/use-online-sectors"
import type { OccupancyState } from "@/hooks/use-statistics"
import type { Session } from "@/lib/core-types"
import { formatDuration } from "@/lib/format"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { cn } from "@/lib/utils"
import { countInRange, isApproachSector, movementAirports, rateAt, splitMovements, type AirportMovement, type MovementKind, type MovementSplit } from "@/stats/movements"
import { binCount, defaultPosition, sortedPositions, type OccupancyResult, type PositionOccupancy } from "@/stats/occupancy"
import { AnimatedNumber } from "./AnimatedNumber"
import { PositionSelect } from "./PositionSelect"
import { AccumulatedChart, OccupancyChart, OccupancyLegend, RateChart, SeriesLegend, TOTAL_COLOR, occupancyBinIndex, seriesColor, type ChartSeries } from "./charts"
import { clockLabel, type ChartHover, type TimeRange } from "./TimeChart"

/** What the statistics view remembers while the recording stays open. */
export interface StatsPrefs {
  /** Undefined = the default position (the recording's own). */
  position?: string
  /** Undefined = the busiest airport. */
  airport?: string
  movements: "arrival" | "departure" | "both"
  split: MovementSplit
  range: TimeRange | null
  /** Series keys hidden in the rate chart. */
  hidden: string[]
  /** Series keys hidden in the accumulated chart (arrivals, departures, total). */
  hiddenAccumulated: string[]
}

export const DEFAULT_STATS_PREFS: StatsPrefs = { movements: "arrival", split: "position", range: null, hidden: [], hiddenAccumulated: [] }

const COVERAGE_FAILED = "VATGlasses sectors could not be loaded; only assumed aircraft are counted."

/** Rows per page offered for the positions table; the first is the default. */
export const POSITIONS_PAGE_SIZES = [5, 10, 25] as const

const KINDS: Record<StatsPrefs["movements"], MovementKind[]> = { arrival: ["arrival"], departure: ["departure"], both: ["arrival", "departure"] }
const KIND_NOUN: Record<StatsPrefs["movements"], string> = { arrival: "arrivals", departure: "departures", both: "movements" }

export interface StatisticsViewProps {
  /** Height of the toolbar that floats over the view; it may wrap to more lines than the view leaves room for. */
  toolbarHeight?: number
  engine: PlaybackEngine
  session: Session
  occupancy: OccupancyState
  coverage: CoverageState
  /** Undefined without a sector file. */
  movements: AirportMovement[] | undefined
  sectorLoading: boolean
  prefs: StatsPrefs
  onPrefs: (patch: Partial<StatsPrefs>) => void
  onOpenLibrary: () => void
  /** Above 0 when opened from the occupancy window: focus moves to the position picker, or the view while it waits. */
  focusToken?: number
}

/** The position shown: the chosen one while it exists, else the default. */
export function resolvePosition(result: OccupancyResult | undefined, chosen: string | undefined, recorders: readonly string[] | undefined): PositionOccupancy | undefined {
  if (!result) return undefined
  return (chosen && result.positions.get(chosen)) || result.positions.get(defaultPosition(result, recorders) ?? "")
}

function Card({ title, actions, children, className }: { title: ReactNode; actions?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cn("min-w-0 rounded-2xl border bg-card p-4 text-card-foreground", className)}>
      <div className="mb-2.5 flex flex-wrap items-start gap-x-3 gap-y-1.5">
        <div className="min-w-0 flex-1">
          <h2 className="text-[14px] font-[550]">{title}</h2>
        </div>
        {actions}
      </div>
      {children}
    </section>
  )
}

function Stat({ label, value, sub }: { label: string; value: ReactNode; sub?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="tabular font-mono text-xl font-[550]">{value}</span>
      {sub && <span className="truncate text-[11.5px] text-muted-foreground">{sub}</span>}
    </div>
  )
}

function Empty({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-start gap-2 rounded-2xl border border-dashed border-line-strong p-5">
      <p className="text-[13.5px] font-[550]">{title}</p>
      {children && <p className="max-w-prose text-[12.5px] text-ink-2">{children}</p>}
      {action}
    </div>
  )
}

const hoursMinutes = (seconds: number) => {
  const minutes = Math.round(seconds / 60)
  return minutes >= 60 ? `${Math.floor(minutes / 60)} h ${minutes % 60} min` : `${minutes} min`
}

/** Busiest hour of a list of times (two pointers over the ascending list). */
function busiestHour(times: readonly number[]): { count: number; from: number } | undefined {
  let best: { count: number; from: number } | undefined
  let j = 0
  for (let i = 0; i < times.length; i++) {
    while (times[i] - times[j] >= 3600) j++
    const count = i - j + 1
    if (!best || count > best.count) best = { count, from: times[j] }
  }
  return best
}

/** A labelled filter that never wraps inside itself. */
function FilterGroup({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="flex shrink-0 items-center gap-2 whitespace-nowrap">
      <span className="text-xs text-muted-foreground" id={id}>{label}</span>
      {children}
    </div>
  )
}

function rangeOccupancy(result: OccupancyResult, position: PositionOccupancy, range: TimeRange) {
  let peak: { count: number; at: number } | undefined
  const assumed = new Set<string>()
  const first = occupancyBinIndex(result, range[0])
  const last = occupancyBinIndex(result, Math.max(range[0], range[1] - 1))
  for (let i = first; i <= last; i++) {
    const bin = position.bins[i]
    const count = binCount(bin)
    if (!peak || count > peak.count) peak = { count, at: result.start + i * result.binSeconds }
    for (const c of bin.assumedIn) assumed.add(c)
    for (const c of bin.assumedOut) assumed.add(c)
  }
  return { peak, assumed: assumed.size }
}

export function StatisticsView({ engine, session, occupancy, coverage, movements, sectorLoading, prefs, onPrefs, onOpenLibrary, focusToken = 0, toolbarHeight = 0 }: StatisticsViewProps) {
  const time = useThrottledTime(engine, 250)
  const rootRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (focusToken <= 0) return
    const root = rootRef.current
    const picker = root?.querySelector<HTMLButtonElement>('[role="combobox"][aria-label="Position"]')
    ;(picker && !picker.disabled ? picker : root)?.focus({ preventScroll: true })
  }, [focusToken])
  const [hover, setHover] = useState<ChartHover | null>(null)
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState<number>(POSITIONS_PAGE_SIZES[0])
  const seek = useCallback((t: number) => engine.seek(t), [engine])
  const setRange = useCallback((range: TimeRange | null) => onPrefs({ range }), [onPrefs])
  const start = session.startTime
  const end = Math.max(session.endTime, start + 60)
  const recorders = session.recorderCallsigns
  const { result } = occupancy
  const position = resolvePosition(result, prefs.position, recorders)
  const positions = useMemo(() => (result ? sortedPositions(result, recorders) : []), [result, recorders])
  // A shorter list (another recording) keeps the page in range.
  const pageCount = Math.max(1, Math.ceil(positions.length / pageSize))
  const currentPage = Math.min(page, pageCount - 1)
  const pageStart = currentPage * pageSize
  const range = prefs.range

  // --- movements ---
  const airports = useMemo(() => (movements ? movementAirports(movements) : []), [movements])
  const airport = airports.find((a) => a.airport === prefs.airport)?.airport ?? airports[0]?.airport
  const kinds = KINDS[prefs.movements]
  const noun = KIND_NOUN[prefs.movements]
  const split = useMemo(() => (movements && airport ? splitMovements(movements, airport, kinds, prefs.split) : undefined), [movements, airport, kinds, prefs.split])
  const hidden = useMemo(() => new Set(prefs.hidden), [prefs.hidden])
  const series: ChartSeries[] = useMemo(() => {
    if (!split) return []
    // The rate compares the airport's TMA sectors; centres and towers are left out. Colours follow the series shown.
    const shown = prefs.split === "position" && airport ? split.series.filter((s) => isApproachSector(s.key, airport)) : split.series
    const groups = shown.map((s, index) => ({ key: s.key, label: s.label, color: seriesColor(s.key, index), times: s.times, hidden: hidden.has(s.key) }))
    return [...groups, { key: "__total", label: "Total", color: TOTAL_COLOR, times: split.total, total: true, hidden: hidden.has("__total") }]
  }, [split, hidden, prefs.split, airport])
  // Accumulated: always arrivals and departures of the airport, whatever the rate shows.
  const hiddenAccumulated = useMemo(() => new Set(prefs.hiddenAccumulated), [prefs.hiddenAccumulated])
  const accumulated: ChartSeries[] = useMemo(() => {
    const own = (movements ?? []).filter((m) => m.airport === airport)
    const times = (kind?: MovementKind) => own.filter((m) => !kind || m.kind === kind).map((m) => m.time)
    return [
      { key: "arrival", label: "Arrivals", color: seriesColor("arrival", 0), times: times("arrival"), hidden: hiddenAccumulated.has("arrival") },
      { key: "departure", label: "Departures", color: seriesColor("departure", 1), times: times("departure"), hidden: hiddenAccumulated.has("departure") },
      { key: "__total", label: "Total", color: TOTAL_COLOR, times: times(), total: true, hidden: hiddenAccumulated.has("__total") },
    ]
  }, [movements, airport, hiddenAccumulated])
  const toggleAccumulated = (key: string) =>
    onPrefs({ hiddenAccumulated: hiddenAccumulated.has(key) ? prefs.hiddenAccumulated.filter((k) => k !== key) : [...prefs.hiddenAccumulated, key] })
  const toggleSeries = (key: string) => onPrefs({ hidden: hidden.has(key) ? prefs.hidden.filter((k) => k !== key) : [...prefs.hidden, key] })
  const animationKey = `${airport}|${prefs.movements}|${prefs.split}`
  const total = split?.total ?? []
  const movementsByPosition = useMemo(() => {
    const counts = new Map<string, number>()
    for (const m of movements ?? []) if (m.airport === airport && kinds.includes(m.kind)) for (const p of m.positions) counts.set(p, (counts.get(p) ?? 0) + 1)
    return counts
  }, [movements, airport, kinds])

  // --- summary ---
  const nowBin = result && position && time >= result.start && time <= result.end ? position.bins[occupancyBinIndex(result, time)] : undefined
  const peakAt = result && position?.peak ? result.start + position.peak.bin * result.binSeconds : undefined
  const busiest = busiestHour(total)
  const inRange = range ? countInRange(total, range[0], range[1]) : 0
  const rangeHours = range ? (range[1] - range[0]) / 3600 : 0
  const rangeOcc = result && position && range ? rangeOccupancy(result, position, range) : undefined

  const shared = { time, hover, onHover: setHover, onSeek: seek, range, onRangeChange: setRange }

  const occupancyNotes: string[] = []
  if (result && position) {
    if (!result.ownership) occupancyNotes.push("This recording has no ownership data, so only aircraft inside the sectors are counted.")
    if (!position.airspace) {
      occupancyNotes.push(
        session.controllerPresence === undefined ? "Reimport the log to match controller positions with VATGlasses sectors; only assumed aircraft are counted."
          : coverage.settled && !coverage.coverage ? COVERAGE_FAILED
          : `No VATGlasses sectors match ${position.callsign}; only aircraft it assumed are counted.`,
      )
    }
  }

  let occupancyBody: ReactNode
  if (occupancy.error && !result) occupancyBody = <Empty title="Occupancy could not be calculated">{occupancy.error}</Empty>
  else if (!result) {
    const progress = Math.round((occupancy.progress ?? 0) * 100)
    occupancyBody = (
      <div className="flex h-[240px] flex-col items-center justify-center gap-2" role="status">
        <p className="text-[12.5px] text-muted-foreground">{occupancy.waitingForSectors ? "Loading VATGlasses sectors…" : `Calculating occupancy… ${progress}%`}</p>
        <Progress value={occupancy.waitingForSectors ? 0 : progress} className="w-48" aria-label="Occupancy calculation" />
      </div>
    )
  } else if (!position) occupancyBody = <Empty title="No controller positions in this recording">Occupancy needs ownership data or controller positions. Reimport the log if it was imported with an older version.</Empty>
  else occupancyBody = (
    <>
      <OccupancyChart {...shared} id="occupancy" result={result} position={position} height={240} />
      {occupancyNotes.map((note) => (
        <p key={note} className="mt-2 text-xs text-warning">
          {note}
          {note === COVERAGE_FAILED && <> <button type="button" className="underline" onClick={coverage.retry}>Retry</button></>}
        </p>
      ))}
      {coverage.settled && coverage.coverage?.incomplete && (
        <p className="mt-2 text-xs text-warning">Some VATGlasses regions failed to load. <button type="button" className="underline" onClick={coverage.retry}>Retry</button></p>
      )}
    </>
  )

  let movementBody: ReactNode
  if (!movements) {
    movementBody = sectorLoading ? <p className="text-[12.5px] text-muted-foreground" role="status">Loading sector…</p> : (
      <Empty title="No sector attached" action={<Button size="sm" variant="outline" onClick={onOpenLibrary}>Open library</Button>}>
        Movements are detected from the runways in a sector package. Add the package in the library, then attach it in the Configuration tab.
      </Empty>
    )
  } else if (!airport) movementBody = <Empty title="No runway movements detected">No takeoffs or landings were found on the runways of the attached sector.</Empty>
  else movementBody = (
    <div className="grid gap-3.5 xl:grid-cols-2">
      <Card title="Accumulated movements">
        <AccumulatedChart {...shared} id="accumulated" series={accumulated} start={start} end={end} height={230} animationKey={airport ?? ""} />
        <SeriesLegend series={accumulated} onToggle={toggleAccumulated} unit="movements" label="Accumulated series" className="mt-2" />
      </Card>
      <Card title={`Operational rate per hour · ${noun}`}>
        <RateChart {...shared} id="rate" series={series} start={start} end={end} height={230} animationKey={animationKey} />
        <SeriesLegend series={series} onToggle={toggleSeries} unit={noun} label="Rate series" className="mt-2" />
      </Card>
    </div>
  )

  return (
    <div ref={rootRef} className="absolute inset-0 overflow-y-auto bg-background outline-none" data-testid="statistics-view" tabIndex={-1}>
      <div className="mx-auto flex max-w-[1500px] flex-col gap-3.5 px-4 pt-[max(6.5rem,var(--toolbar-clear))] pb-6 sm:px-5 sm:pt-[max(3.5rem,var(--toolbar-clear))] lg:pr-5" style={{ "--toolbar-clear": `${toolbarHeight + 20}px` } as CSSProperties}>
        <div className="flex flex-wrap items-center gap-2.5">
          <h1 className="flex items-center gap-2 text-[15px] font-[550]"><ChartColumn className="size-4 text-muted-foreground" aria-hidden="true" />Statistics</h1>
          <span className="h-5 w-px bg-border" aria-hidden="true" />
          <PositionSelect result={result} value={position?.callsign} recorders={recorders} onChange={(value) => onPrefs({ position: value })} label="Position" className="min-w-40" />
          {range && (
            <span className="stat-fade flex items-center gap-2 text-[12.5px] text-muted-foreground">
              Range <span className="tabular font-mono text-foreground">{clockLabel(range[0])}–{clockLabel(range[1])}</span>
              <Button size="xs" variant="outline" onClick={() => setRange(null)}>Clear range</Button>
            </span>
          )}
        </div>

        <div className="flex flex-wrap gap-3.5">
          <Card
            className="flex-[999_1_620px]"
            title={position ? <>Occupancy · <span className="font-mono">{position.callsign}</span></> : "Occupancy"}
            actions={<OccupancyLegend />}
          >
            {occupancyBody}
          </Card>
          <Card className="flex-[1_1_300px]" title="Summary">
            <div className="grid grid-cols-2 gap-x-4 gap-y-3.5">
              <p className="col-span-2 border-b pb-1.5 text-xs text-muted-foreground">At playback time · <span className="tabular font-mono text-live">{clockLabel(time)}</span></p>
              <Stat label="Occupancy" value={nowBin ? <AnimatedNumber value={binCount(nowBin)} /> : "–"} sub={nowBin ? `${nowBin.assumedIn.length} assumed in sector` : undefined} />
              <Stat label={`${noun[0].toUpperCase()}${noun.slice(1)} last 60 min`} value={airport ? <AnimatedNumber value={countInRange(total, time - 3600, time)} /> : "–"} sub={airport ? <>rate now <AnimatedNumber value={rateAt(total, time)} decimals={1} /> / h</> : undefined} />
              <p className="col-span-2 mt-1 border-b pb-1.5 text-xs text-muted-foreground">{range ? <>Selected range · <span className="tabular font-mono">{clockLabel(range[0])}–{clockLabel(range[1])}</span></> : "Whole recording"}</p>
              {range ? (
                <>
                  <Stat key="peak" label="Peak occupancy" value={rangeOcc?.peak ? <AnimatedNumber value={rangeOcc.peak.count} /> : "–"} sub={rangeOcc?.peak ? `at ${clockLabel(rangeOcc.peak.at)}` : undefined} />
                  <Stat key="assumed" label="Aircraft assumed" value={rangeOcc ? <AnimatedNumber value={rangeOcc.assumed} /> : "–"} />
                  <Stat key="movements" label={airport ? `${airport} ${noun}` : "Movements"} value={airport ? <AnimatedNumber value={inRange} /> : "–"} sub={airport ? `${(inRange / rangeHours).toFixed(1)} per hour` : undefined} />
                  <Stat key="duration" label="Duration" value={formatDuration(range[1] - range[0])} />
                </>
              ) : (
                <>
                  <Stat key="peak" label="Peak occupancy" value={position?.peak ? <AnimatedNumber value={position.peak.count} /> : "–"} sub={peakAt !== undefined ? `at ${clockLabel(peakAt)}` : undefined} />
                  <Stat key="busiest" label="Busiest hour" value={busiest ? <><AnimatedNumber value={busiest.count} /> <span className="text-sm font-[450] text-muted-foreground">{noun.slice(0, 3)}</span></> : "–"} sub={busiest ? `${clockLabel(busiest.from)}–${clockLabel(busiest.from + 3600)}` : undefined} />
                  <Stat key="assumed" label="Aircraft assumed" value={position ? <AnimatedNumber value={position.handled} /> : "–"} sub="assumed at least once" />
                  <Stat key="movements" label={airport ? `${airport} ${noun}` : "Movements"} value={airport ? <AnimatedNumber value={total.length} /> : "–"} sub={split?.series.length ? split.series.slice(0, 3).map((s) => `${s.times.length} ${s.label}`).join(" · ") : undefined} />
                </>
              )}
            </div>
          </Card>
        </div>

        <div className="mt-1">
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <div className="flex items-center gap-2.5">
              <h2 className="text-[15px] font-[550] whitespace-nowrap">Airport movements</h2>
              {airports.length > 0 && (
                <Select value={airport ?? ""} onValueChange={(value) => onPrefs({ airport: value, hidden: [] })}>
                  <SelectTrigger size="sm" className="min-w-28 font-mono" aria-label="Airport"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {airports.map((a) => (
                      <SelectItem key={a.airport} value={a.airport} className="font-mono">
                        {a.airport}<span className="font-sans text-xs text-muted-foreground">{a.arrivals} arr · {a.departures} dep</span>
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            </div>
            {airport && <div className="ml-auto flex flex-wrap items-center gap-x-4 gap-y-2">
              <FilterGroup id="stats-movements-label" label="Show">
                <ToggleGroup type="single" size="sm" aria-labelledby="stats-movements-label" value={prefs.movements} onValueChange={(value) => value && onPrefs({ movements: value as StatsPrefs["movements"] })}>
                  <ToggleGroupItem value="arrival">Arrivals</ToggleGroupItem>
                  <ToggleGroupItem value="departure">Departures</ToggleGroupItem>
                  <ToggleGroupItem value="both">Both</ToggleGroupItem>
                </ToggleGroup>
              </FilterGroup>
              <FilterGroup id="stats-split-label" label="Split by">
                <ToggleGroup type="single" size="sm" aria-labelledby="stats-split-label" value={prefs.split} onValueChange={(value) => value && onPrefs({ split: value as MovementSplit, hidden: [] })}>
                  <ToggleGroupItem value="none">None</ToggleGroupItem>
                  <ToggleGroupItem value="position">Position</ToggleGroupItem>
                  <ToggleGroupItem value="runway">Runway</ToggleGroupItem>
                </ToggleGroup>
              </FilterGroup>
            </div>}
          </div>
        </div>
        {movementBody}

        {result && positions.length > 0 && (
          <Card title="Positions in this recording">
            <div className="overflow-x-auto">
              <table className="w-full min-w-[640px] border-separate border-spacing-0 text-[12.5px]">
                <thead className="text-muted-foreground">
                  <tr>
                    <th scope="col" className="border-b border-line-strong px-3 py-2 text-left font-[450]">Position</th>
                    <th scope="col" className="border-b border-line-strong px-3 py-2 text-left font-[450]">Online</th>
                    <th scope="col" className="border-b border-line-strong px-3 py-2 text-right font-[450]">Aircraft assumed</th>
                    <th scope="col" className="border-b border-line-strong px-3 py-2 text-right font-[450]">Peak occupancy</th>
                    <th scope="col" className="border-b border-line-strong px-3 py-2 text-right font-[450]">{airport ? `${airport} ${noun}` : "Movements"}</th>
                    <th scope="col" className="border-b border-line-strong px-3 py-2 text-right font-[450]">Avg time assumed</th>
                  </tr>
                </thead>
                <tbody>
                  {positions.slice(pageStart, pageStart + pageSize).map((p) => {
                    const selected = p.callsign === position?.callsign
                    const online = p.online.reduce((sum, r) => sum + (r.to - r.from), 0)
                    return (
                      <tr key={p.callsign} className={cn("transition-colors duration-150 [&>td]:border-b [&>th]:border-b [&:last-child>*]:border-b-0", selected ? "bg-brand-soft/60" : "hover:bg-accent")}>
                        <th scope="row" className="px-3 py-1.5 text-left font-[450]">
                          <button type="button" aria-pressed={selected} onClick={() => onPrefs({ position: p.callsign })} className="font-mono text-foreground hover:underline">
                            {p.callsign}
                          </button>
                          {recorders?.includes(p.callsign) && <span className="ml-2 text-[11.5px] text-brand-ink">you</span>}
                        </th>
                        <td className="tabular px-3 py-1.5 font-mono text-ink-2">{p.online.length ? `${clockLabel(p.online[0].from)}–${clockLabel(p.online.at(-1)!.to)} (${hoursMinutes(online)})` : "–"}</td>
                        <td className="tabular px-3 py-1.5 text-right font-mono">{p.handled}</td>
                        <td className="tabular px-3 py-1.5 text-right font-mono">{p.peak?.count ?? 0}</td>
                        <td className="tabular px-3 py-1.5 text-right font-mono">{airport ? movementsByPosition.get(p.callsign) ?? 0 : "–"}</td>
                        <td className="tabular px-3 py-1.5 text-right font-mono">{p.handled ? formatDuration(p.assumedSeconds / p.handled) : "–"}</td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
            {positions.length > POSITIONS_PAGE_SIZES[0] && (
              <nav className="mt-2.5 flex items-center justify-end gap-2 text-xs text-muted-foreground" aria-label="Positions pages">
                <span id="stats-rows-label">Rows</span>
                <ToggleGroup type="single" size="sm" aria-labelledby="stats-rows-label" value={String(pageSize)} onValueChange={(value) => { if (value) { setPageSize(Number(value)); setPage(0) } }}>
                  {POSITIONS_PAGE_SIZES.map((size) => <ToggleGroupItem key={size} value={String(size)}>{size}</ToggleGroupItem>)}
                </ToggleGroup>
                <span className="ml-2 tabular font-mono" aria-live="polite">{pageStart + 1}–{Math.min(positions.length, pageStart + pageSize)} of {positions.length}</span>
                <Button size="icon-xs" variant="outline" aria-label="Previous page" disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}><ChevronLeft /></Button>
                <Button size="icon-xs" variant="outline" aria-label="Next page" disabled={currentPage >= pageCount - 1} onClick={() => setPage(currentPage + 1)}><ChevronRight /></Button>
              </nav>
            )}
          </Card>
        )}
      </div>
    </div>
  )
}
