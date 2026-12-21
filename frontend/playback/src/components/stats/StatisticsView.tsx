import { useCallback, useMemo, useState, type ReactNode } from "react"
import { ChartColumn, ChevronLeft, ChevronRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { useThrottledTime } from "@/hooks/use-engine"
import type { CoverageState } from "@/hooks/use-online-sectors"
import type { OccupancyState } from "@/hooks/use-statistics"
import type { Session } from "@/lib/core-types"
import { formatDuration } from "@/lib/format"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { cn } from "@/lib/utils"
import { binCount, defaultPosition, sortedPositions, type OccupancyResult, type PositionOccupancy } from "@/stats/occupancy"
import { AnimatedNumber } from "./AnimatedNumber"
import { PositionSelect } from "./PositionSelect"
import { OccupancyChart, OccupancyLegend, occupancyBinIndex } from "./charts"
import { clockLabel, type ChartHover, type TimeRange } from "./TimeChart"

/** What the statistics view remembers while the recording stays open. */
export interface StatsPrefs {
  /** Undefined = the default position (the recording's own). */
  position?: string
  range: TimeRange | null
}

export const DEFAULT_STATS_PREFS: StatsPrefs = { range: null }

const COVERAGE_FAILED = "VATGlasses sectors could not be loaded; only assumed aircraft are counted."

/** Rows per page offered for the positions table; the first is the default. */
export const POSITIONS_PAGE_SIZES = [5, 10, 25] as const

export interface StatisticsViewProps {
  engine: PlaybackEngine
  session: Session
  occupancy: OccupancyState
  coverage: CoverageState
  prefs: StatsPrefs
  onPrefs: (patch: Partial<StatsPrefs>) => void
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

export function StatisticsView({ engine, session, occupancy, coverage, prefs, onPrefs }: StatisticsViewProps) {
  const time = useThrottledTime(engine, 250)
  const [hover, setHover] = useState<ChartHover | null>(null)
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState<number>(POSITIONS_PAGE_SIZES[0])
  const seek = useCallback((t: number) => engine.seek(t), [engine])
  const setRange = useCallback((range: TimeRange | null) => onPrefs({ range }), [onPrefs])
  const recorders = session.recorderCallsigns
  const { result } = occupancy
  const position = resolvePosition(result, prefs.position, recorders)
  const positions = useMemo(() => (result ? sortedPositions(result, recorders) : []), [result, recorders])
  // A shorter list (another recording) keeps the page in range.
  const pageCount = Math.max(1, Math.ceil(positions.length / pageSize))
  const currentPage = Math.min(page, pageCount - 1)
  const pageStart = currentPage * pageSize
  const range = prefs.range

  // --- summary ---
  const nowBin = result && position && time >= result.start && time <= result.end ? position.bins[occupancyBinIndex(result, time)] : undefined
  const peakAt = result && position?.peak ? result.start + position.peak.bin * result.binSeconds : undefined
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

  return (
    <div className="absolute inset-0 overflow-y-auto bg-background" data-testid="statistics-view">
      <div className="mx-auto flex max-w-[1500px] flex-col gap-3.5 px-4 pt-[6.5rem] pb-6 sm:px-5 sm:pt-14 lg:pr-5">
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
              <p className="col-span-2 mt-1 border-b pb-1.5 text-xs text-muted-foreground">{range ? <>Selected range · <span className="tabular font-mono">{clockLabel(range[0])}–{clockLabel(range[1])}</span></> : "Whole recording"}</p>
              {range ? (
                <>
                  <Stat label="Peak occupancy" value={rangeOcc?.peak ? <AnimatedNumber value={rangeOcc.peak.count} /> : "–"} sub={rangeOcc?.peak ? `at ${clockLabel(rangeOcc.peak.at)}` : undefined} />
                  <Stat label="Aircraft assumed" value={rangeOcc ? <AnimatedNumber value={rangeOcc.assumed} /> : "–"} />
                  <Stat label="Duration" value={formatDuration(range[1] - range[0])} />
                </>
              ) : (
                <>
                  <Stat label="Peak occupancy" value={position?.peak ? <AnimatedNumber value={position.peak.count} /> : "–"} sub={peakAt !== undefined ? `at ${clockLabel(peakAt)}` : undefined} />
                  <Stat label="Aircraft assumed" value={position ? <AnimatedNumber value={position.handled} /> : "–"} sub="assumed at least once" />
                </>
              )}
            </div>
          </Card>
        </div>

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
