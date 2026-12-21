import type { ReactNode } from "react"
import { binCount, type OccupancyBin, type OccupancyResult, type PositionOccupancy } from "@/stats/occupancy"
import { cn } from "@/lib/utils"
import { TimeChart, clockLabel, niceScale, type ChartHover, type TimeRange } from "./TimeChart"

export const OCCUPANCY_COLORS = { assumedIn: "var(--stat-assumed)", inOnly: "var(--stat-inside)", assumedOut: "var(--stat-outside)" } as const
export const OCCUPANCY_LABELS = { assumedIn: "Assumed, in sector", inOnly: "In sector, not assumed", assumedOut: "Assumed, outside sector" } as const
const CATEGORIES = ["assumedIn", "inOnly", "assumedOut"] as const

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

