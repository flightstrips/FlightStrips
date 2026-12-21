import { useMemo, type ReactNode } from "react"
import { countAtOrBefore, countInRange, rateAt, rateCurve, UNATTRIBUTED } from "@/stats/movements"
import { binCount, type OccupancyBin, type OccupancyResult, type PositionOccupancy } from "@/stats/occupancy"
import { cn } from "@/lib/utils"
import { TimeChart, clockLabel, niceScale, type ChartHover, type TimeRange } from "./TimeChart"

export const OCCUPANCY_COLORS = { assumedIn: "var(--stat-assumed)", inOnly: "var(--stat-inside)", assumedOut: "var(--stat-outside)" } as const
export const OCCUPANCY_LABELS = { assumedIn: "Assumed, in sector", inOnly: "In sector, not assumed", assumedOut: "Assumed, outside sector" } as const
const CATEGORIES = ["assumedIn", "inOnly", "assumedOut"] as const

const SERIES_COLORS = ["var(--blue)", "var(--orange)", "var(--stat-3)", "var(--stat-4)", "var(--stat-5)", "var(--stat-6)"]
export const TOTAL_COLOR = "var(--ink)"
export function seriesColor(key: string, index: number): string {
  return key === UNATTRIBUTED ? "var(--ink-4)" : SERIES_COLORS[index] ?? "var(--ink-4)"
}

export function Swatch({ color, line, dashed }: { color: string; line?: boolean; dashed?: boolean }) {
  return line ? (
    <span aria-hidden="true" className="inline-block w-4 shrink-0 border-t-2" style={{ borderColor: color, borderTopStyle: dashed ? "dashed" : "solid" }} />
  ) : (
    <span aria-hidden="true" className="inline-block size-2.5 shrink-0 rounded-[3px]" style={{ background: color }} />
  )
}

function TooltipRow({ color, label, value, line, strong }: { color: string; label: string; value: ReactNode; line?: boolean; strong?: boolean }) {
  return (
    <div className={cn("flex items-center gap-2", strong ? "text-foreground" : "text-ink-2")}>
      <Swatch color={color} line={line} />
      <span className="min-w-0 flex-1 truncate">{label}</span>
      <span className={cn("tabular font-mono", strong && "font-[550]")}>{value}</span>
    </div>
  )
}

interface SharedChartProps {
  id: string
  time: number
  hover: ChartHover | null
  onHover: (hover: ChartHover | null) => void
  onSeek: (time: number) => void
  range?: TimeRange | null
  onRangeChange?: (range: TimeRange) => void
  height: number
  compact?: boolean
  /** Visible window; defaults to the whole session. */
  start?: number
  end?: number
}

// --- occupancy ---------------------------------------------------------------------------------------------------

export const occupancyBinIndex = (result: OccupancyResult, time: number) =>
  Math.min(result.binCount - 1, Math.max(0, Math.floor((time - result.start) / result.binSeconds)))

function callsignList(bin: OccupancyBin, limit = 12): string {
  const all = [...bin.assumedIn, ...bin.inOnly, ...bin.assumedOut].sort()
  return all.length > limit ? `${all.slice(0, limit).join(" ")} +${all.length - limit}` : all.join(" ")
}

export function describeOccupancy(bin: OccupancyBin, from: number, to: number): string {
  return `${clockLabel(from)} to ${clockLabel(to)}: ${binCount(bin)} aircraft, ${bin.assumedIn.length} assumed in sector, ${bin.inOnly.length} in sector not assumed, ${bin.assumedOut.length} assumed outside sector`
}

export function OccupancyChart({ result, position, start = result.start, end = result.end, compact, ...shared }: SharedChartProps & { result: OccupancyResult; position: PositionOccupancy }) {
  const { binSeconds } = result
  const { max, step } = niceScale(Math.max(4, position.peak?.count ?? 0), compact ? 3 : 5)
  const binStart = (time: number) => result.start + occupancyBinIndex(result, time) * binSeconds
  const first = occupancyBinIndex(result, start)
  const last = occupancyBinIndex(result, Math.max(start, end - 1))

  return (
    <TimeChart
      {...shared}
      compact={compact}
      label={`Occupancy of ${position.callsign}`}
      start={start}
      end={end}
      yMax={max}
      yStep={step}
      step={binSeconds}
      snap={binStart}
      band={(time) => [binStart(time), binStart(time) + binSeconds]}
      offline={offlineRanges(position, result.start, result.end)}
      tooltip={(time) => {
        const bin = position.bins[occupancyBinIndex(result, time)]
        const from = binStart(time)
        const list = callsignList(bin, compact ? 6 : 12)
        return (
          <>
            <div className="tabular font-mono text-[11px] text-muted-foreground">{clockLabel(from)}–{clockLabel(from + binSeconds)}</div>
            <div className="mb-1 text-[14px] font-[550] text-foreground">{binCount(bin)} aircraft</div>
            {CATEGORIES.map((key) => <TooltipRow key={key} color={OCCUPANCY_COLORS[key]} label={OCCUPANCY_LABELS[key]} value={bin[key].length} />)}
            {list && <div className="mt-1.5 border-t pt-1.5 font-mono text-[11px] leading-relaxed break-words text-ink-2">{list}</div>}
          </>
        )
      }}
      describe={(time) => describeOccupancy(position.bins[occupancyBinIndex(result, time)], binStart(time), binStart(time) + binSeconds)}
    >
      {(s) => (
        <g key={position.callsign}>
          {position.bins.slice(first, last + 1).map((bin, offset) => {
            const index = first + offset
            const from = result.start + index * binSeconds
            const x0 = s.x(Math.max(start, from))
            const binWidth = s.x(Math.min(end, from + binSeconds)) - x0
            const width = Math.max(1, binWidth - Math.min(2, binWidth * 0.15))
            let stacked = 0
            return (
              <g key={index} className="stat-bar" style={{ animationDelay: `${Math.min(420, offset * 3)}ms` }}>
                {CATEGORIES.map((key) => {
                  const value = bin[key].length
                  if (!value) return null
                  const top = s.y(stacked + value)
                  const rect = <rect key={key} x={x0} y={top} width={width} height={Math.max(0, s.y(stacked) - top)} style={{ fill: OCCUPANCY_COLORS[key] }} />
                  stacked += value
                  return rect
                })}
              </g>
            )
          })}
        </g>
      )}
    </TimeChart>
  )
}

/** Inside the session, the time a position was not online (only when its presence was recorded). */
export function offlineRanges(position: PositionOccupancy, start: number, end: number): { from: number; to: number }[] {
  if (!position.online.length) return []
  const out: { from: number; to: number }[] = []
  let cursor = start
  for (const range of position.online) {
    if (range.from > cursor) out.push({ from: cursor, to: Math.min(end, range.from) })
    cursor = Math.max(cursor, range.to)
  }
  if (cursor < end) out.push({ from: cursor, to: end })
  return out.filter((range) => range.to > range.from)
}

export function OccupancyLegend({ className }: { className?: string }) {
  return (
    <ul className={cn("flex flex-wrap items-center gap-x-3.5 gap-y-1 text-xs text-ink-2", className)} aria-label="Legend">
      {CATEGORIES.map((key) => (
        <li key={key} className="flex items-center gap-1.5"><Swatch color={OCCUPANCY_COLORS[key]} />{OCCUPANCY_LABELS[key]}</li>
      ))}
      <li className="flex items-center gap-1.5">
        <span aria-hidden="true" className="inline-block size-2.5 rounded-[3px] border border-line-strong bg-[repeating-linear-gradient(45deg,var(--line-strong)_0_2px,transparent_2px_5px)]" />
        Position offline
      </li>
    </ul>
  )
}

// --- movements -----------------------------------------------------------------------------------------------------

export interface ChartSeries {
  key: string
  label: string
  color: string
  /** Ascending. */
  times: number[]
  hidden?: boolean
  total?: boolean
}

export function SeriesLegend({ series, onToggle, unit, label, className }: { series: readonly ChartSeries[]; onToggle: (key: string) => void; unit: string; label: string; className?: string }) {
  return (
    <div className={cn("flex flex-wrap items-center gap-1", className)} role="group" aria-label={label}>
      {series.map((s) => (
        <button
          key={s.key}
          type="button"
          aria-pressed={!s.hidden}
          title={s.hidden ? `Show ${s.label}` : `Hide ${s.label}`}
          onClick={() => onToggle(s.key)}
          className={cn(
            "inline-flex h-6 items-center gap-1.5 rounded-full px-2 text-xs transition-[opacity,background-color] duration-150 hover:bg-accent",
            s.hidden ? "text-muted-foreground opacity-55 [&>span:first-child]:opacity-40" : "text-ink-2",
          )}
        >
          <Swatch color={s.color} line />
          <span className={cn("font-mono", s.total && "font-sans font-[550] text-foreground", s.hidden && "line-through")}>{s.label}</span>
          <span className="tabular font-mono text-muted-foreground">{s.times.length}</span>
          <span className="sr-only">{unit}</span>
        </button>
      ))}
    </div>
  )
}

function seriesTooltip(series: readonly ChartSeries[], time: number, value: (s: ChartSeries) => string) {
  return (
    <>
      <div className="mb-1 tabular font-mono text-[11px] text-muted-foreground">{clockLabel(time)}</div>
      {series.filter((s) => !s.hidden).map((s) => (
        <TooltipRow key={s.key} color={s.color} label={s.label} value={value(s)} line strong={s.total} />
      ))}
    </>
  )
}

function Markers({ series, x, y, value }: { series: readonly ChartSeries[]; x: number; y: (value: number) => number; value: (s: ChartSeries) => number }) {
  return (
    <g className="pointer-events-none">
      {series.filter((s) => !s.hidden).map((s) => (
        <circle key={s.key} cx={x} cy={y(value(s))} r={3.5} strokeWidth={2} className="stroke-card" style={{ fill: s.color }} />
      ))}
    </g>
  )
}

export function AccumulatedChart({ series, start, end, animationKey, ...shared }: SharedChartProps & { series: readonly ChartSeries[]; start: number; end: number; animationKey: string }) {
  const { max, step } = niceScale(Math.max(4, ...series.filter((s) => !s.hidden).map((s) => s.times.length)))
  const value = (s: ChartSeries, time: number) => countAtOrBefore(s.times, time)
  return (
    <TimeChart
      {...shared}
      label="Accumulated movements"
      start={start}
      end={end}
      yMax={max}
      yStep={step}
      step={60}
      tooltip={(time) => seriesTooltip(series, time, (s) => String(value(s, time)))}
      describe={(time) => `${clockLabel(time)}: ${series.filter((s) => !s.hidden).map((s) => `${s.label} ${value(s, time)}`).join(", ")}`}
    >
      {(sc, hoverTime) => (
        <>
          <g key={animationKey}>
            {series.map((s) => {
              let d = `M${sc.x(start).toFixed(1)},${sc.y(0).toFixed(1)}`
              let n = 0
              for (const t of s.times) {
                if (t > end) break
                n++
                if (t < start) continue
                d += `H${sc.x(t).toFixed(1)}V${sc.y(n).toFixed(1)}`
              }
              d += `H${sc.x(end).toFixed(1)}`
              return (
                <g key={s.key} className="stat-series" opacity={s.hidden ? 0 : 1}>
                  <path d={d} pathLength={1} className="stat-line" fill="none" stroke={s.color} strokeWidth={s.total ? 2 : 1.75} strokeLinejoin="round" />
                </g>
              )
            })}
          </g>
          {hoverTime !== null && <Markers series={series} x={sc.x(hoverTime)} y={sc.y} value={(s) => value(s, hoverTime)} />}
        </>
      )}
    </TimeChart>
  )
}

export function RateChart({ series, start, end, animationKey, range, ...shared }: SharedChartProps & { series: readonly ChartSeries[]; start: number; end: number; animationKey: string }) {
  const sampleStep = Math.max(60, Math.round((end - start) / 600))
  const curves = useMemo(() => series.map((s) => rateCurve(s.times, start, end, sampleStep)), [series, start, end, sampleStep])
  const total = series.find((s) => s.total)
  const average = range && total ? countInRange(total.times, range[0], range[1]) / ((range[1] - range[0]) / 3600) : undefined
  // Hidden series leave the scale to the ones shown; a short range's average can top the smoothed curves.
  const peak = Math.max(4, ...curves.flatMap((curve, index) => (series[index].hidden ? [] : curve)), average !== undefined && !total?.hidden ? average : 0)
  const { max, step } = niceScale(peak)
  return (
    <TimeChart
      {...shared}
      range={range}
      label="Operational rate per hour"
      start={start}
      end={end}
      yMax={max}
      yStep={step}
      step={60}
      tooltip={(time) => seriesTooltip(series, time, (s) => `${rateAt(s.times, time).toFixed(1)} /h`)}
      describe={(time) => `${clockLabel(time)}: ${series.filter((s) => !s.hidden).map((s) => `${s.label} ${rateAt(s.times, time).toFixed(1)} per hour`).join(", ")}`}
    >
      {(sc, hoverTime) => (
        <>
          <g key={animationKey}>
            {series.map((s, index) => {
              const curve = curves[index]
              let d = ""
              curve.forEach((v, i) => { d += `${i ? "L" : "M"}${sc.x(Math.min(end, start + i * sampleStep)).toFixed(1)},${sc.y(v).toFixed(1)}` })
              return (
                <g key={s.key} className="stat-series" opacity={s.hidden ? 0 : 1}>
                  <path d={d} pathLength={1} className="stat-line" fill="none" stroke={s.color} strokeWidth={s.total ? 2.25 : 1.75} strokeLinejoin="round" strokeLinecap="round" />
                </g>
              )
            })}
          </g>
          {average !== undefined && range && !total?.hidden && (
            <g className="stat-fade pointer-events-none">
              <line x1={sc.x(Math.max(start, range[0]))} x2={sc.x(Math.min(end, range[1]))} y1={sc.y(average)} y2={sc.y(average)} stroke={TOTAL_COLOR} strokeWidth={1.5} strokeDasharray="6 4" />
              <text x={sc.x(Math.min(end, range[1])) + 4} y={sc.y(average) - 4} className="fill-foreground">{average.toFixed(1)}</text>
            </g>
          )}
          {hoverTime !== null && <Markers series={series} x={sc.x(hoverTime)} y={sc.y} value={(s) => rateAt(s.times, hoverTime)} />}
        </>
      )}
    </TimeChart>
  )
}
