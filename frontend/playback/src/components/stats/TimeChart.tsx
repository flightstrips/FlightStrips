import { useCallback, useId, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type ReactNode } from "react"
import { formatTime } from "@/core/playback"
import { cn } from "@/lib/utils"

/** Pixel scales of a chart's plot area. */
export interface ChartScale {
  x: (time: number) => number
  y: (value: number) => number
  left: number
  right: number
  top: number
  bottom: number
}

/** The moment being inspected, shared by the charts of a view so their cursors move together. */
export interface ChartHover {
  time: number
  /** Chart the pointer or keyboard is on: only that chart shows the tooltip. */
  source: string
  /** Moved with the keyboard: the value is announced. */
  keyboard?: boolean
}

export type TimeRange = readonly [number, number]

/** A rounded axis maximum and tick step for values up to `max`, aiming at about `ticks` intervals. */
export function niceScale(max: number, ticks = 5): { max: number; step: number } {
  if (!(max > 0)) return { max: ticks, step: 1 }
  const raw = max / ticks
  const power = 10 ** Math.floor(Math.log10(raw))
  const step = Math.max(1, Math.round([1, 2, 5, 10].map((f) => f * power).find((s) => s >= raw) ?? 10 * power))
  return { max: Math.ceil(max / step) * step, step }
}

export const clockLabel = (seconds: number) => formatTime(seconds).slice(0, 5)

const TICK_MINUTES = [5, 10, 15, 30, 60, 120, 180, 360, 720]

function useElementWidth<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T>(null)
  const [width, setWidth] = useState(0)
  useLayoutEffect(() => {
    const element = ref.current
    if (!element) return
    if (typeof ResizeObserver === "undefined") {
      setWidth(element.clientWidth || 800)
      return
    }
    const observer = new ResizeObserver(([entry]) => setWidth(Math.round(entry.contentRect.width)))
    observer.observe(element)
    setWidth(element.clientWidth || 0)
    return () => observer.disconnect()
  }, [])
  return [ref, width]
}

export interface TimeChartProps {
  /** Unique within the view; names the hover source. */
  id: string
  /** Accessible name. */
  label: string
  start: number
  end: number
  height: number
  yMax: number
  yStep: number
  /** Playback time, drawn as the playhead. */
  time: number
  hover: ChartHover | null
  onHover: (hover: ChartHover | null) => void
  /** Click: move playback to that time. */
  onSeek: (time: number) => void
  /** Drag: select a range (absent = dragging does nothing). */
  range?: TimeRange | null
  onRangeChange?: (range: TimeRange) => void
  /** Keyboard step, seconds (Shift: ten steps). */
  step: number
  /** Snaps the inspected time, e.g. to the start of a bar. */
  snap?: (time: number) => number
  /** Time span highlighted under the cursor instead of a line (a bar's width). */
  band?: (time: number) => TimeRange
  /** Shaded as not staffed. */
  offline?: readonly { from: number; to: number }[]
  tooltip: (time: number) => ReactNode
  /** Plain text of the tooltip, announced while moving with the keyboard. */
  describe: (time: number) => string
  /** Series, drawn between the grid and the cursor. `hoverTime` is set while this chart's cursor is shown. */
  children: (scale: ChartScale, hoverTime: number | null) => ReactNode
  compact?: boolean
  className?: string
}

/**
 * Time-axis chart frame: grid, axes, playhead, offline shading and the interaction every statistics chart shares.
 * Hover (or arrow keys) inspects a moment, a click seeks there, a drag selects a range. Width follows the container.
 */
export function TimeChart({
  id, label, start, end, height, yMax, yStep, time, hover, onHover, onSeek, range, onRangeChange, step, snap, band, offline, tooltip, describe, children, compact, className,
}: TimeChartProps) {
  const [containerRef, width] = useElementWidth<HTMLDivElement>()
  const svgRef = useRef<SVGSVGElement>(null)
  const hatch = useId().replace(/:/g, "")
  const drag = useRef<{ x: number; time: number; moved: boolean } | null>(null)
  const [draft, setDraft] = useState<TimeRange | null>(null)

  const pad = compact ? { left: 28, right: 8, top: 10, bottom: 22 } : { left: 36, right: 12, top: 14, bottom: 24 }
  const span = Math.max(1, end - start)
  const plotWidth = Math.max(1, width - pad.left - pad.right)
  const x = useCallback((t: number) => pad.left + ((t - start) / span) * plotWidth, [pad.left, start, span, plotWidth])
  const y = useCallback((v: number) => height - pad.bottom - (Math.min(v, yMax) / yMax) * (height - pad.top - pad.bottom), [height, pad.bottom, pad.top, yMax])
  const scale: ChartScale = { x, y, left: pad.left, right: width - pad.right, top: pad.top, bottom: height - pad.bottom }

  const clamp = useCallback((t: number) => Math.min(end, Math.max(start, t)), [start, end])
  const inspect = useCallback((t: number) => clamp(snap ? snap(t) : t), [clamp, snap])

  const timeAt = (clientX: number) => {
    const rect = svgRef.current?.getBoundingClientRect()
    if (!rect) return start
    return clamp(start + ((clientX - rect.left - pad.left) / plotWidth) * span)
  }

  const onPointerDown = (e: PointerEvent<SVGRectElement>) => {
    if (e.button !== 0) return
    drag.current = { x: e.clientX, time: timeAt(e.clientX), moved: false }
    e.currentTarget.setPointerCapture?.(e.pointerId)
  }
  const onPointerMove = (e: PointerEvent<SVGRectElement>) => {
    const t = timeAt(e.clientX)
    const d = drag.current
    if (d && onRangeChange && (d.moved || Math.abs(e.clientX - d.x) > 4)) {
      d.moved = true
      setDraft([Math.min(d.time, t), Math.max(d.time, t)])
    }
    onHover({ time: inspect(t), source: id })
  }
  const onPointerUp = (e: PointerEvent<SVGRectElement>) => {
    const d = drag.current
    drag.current = null
    e.currentTarget.releasePointerCapture?.(e.pointerId)
    if (!d) return
    const t = timeAt(e.clientX)
    setDraft(null)
    if (d.moved && onRangeChange) {
      const from = Math.min(d.time, t)
      const to = Math.max(d.time, t)
      if (to - from >= 60) onRangeChange([from, to])
    } else onSeek(t)
  }
  const onPointerLeave = () => {
    if (!drag.current && hover?.source === id) onHover(null)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const current = hover?.source === id ? hover.time : inspect(time)
    let next: number | undefined
    if (e.key === "ArrowLeft") next = current - step * (e.shiftKey ? 10 : 1)
    else if (e.key === "ArrowRight") next = current + step * (e.shiftKey ? 10 : 1)
    else if (e.key === "Home") next = start
    else if (e.key === "End") next = end
    else if ((e.key === "Enter" || e.key === " ") && hover?.source === id) {
      e.preventDefault()
      onSeek(hover.time)
      return
    } else if (e.key === "Escape" && hover?.source === id) {
      e.preventDefault()
      e.stopPropagation()
      onHover(null)
      return
    }
    if (next === undefined) return
    e.preventDefault()
    onHover({ time: inspect(next), source: id, keyboard: true })
  }

  const xTicks: { t: number; major: boolean }[] = []
  if (width > 0) {
    const minGap = compact ? 52 : 64
    const minutes = TICK_MINUTES.find((m) => (m * 60 * plotWidth) / span >= minGap) ?? 1440
    const every = minutes * 60
    for (let t = Math.ceil(start / every) * every; t <= end; t += every) xTicks.push({ t, major: t % 3600 === 0 || minutes >= 60 })
  }
  const yTicks: number[] = []
  for (let v = 0; v <= yMax + 1e-9; v += yStep) yTicks.push(v)

  const mine = hover?.source === id
  const cursor = hover && hover.time >= start && hover.time <= end ? hover.time : null
  const shownRange = draft ?? range ?? null
  const tooltipX = mine && cursor !== null ? x(cursor) : 0
  const flip = tooltipX > width * 0.62

  return (
    <div
      ref={containerRef}
      className={cn("relative w-full rounded-lg outline-offset-2 select-none", className)}
      tabIndex={0}
      role="group"
      aria-roledescription="chart"
      aria-label={`${label}. Arrow keys inspect, Enter moves playback there.`}
      onKeyDown={onKeyDown}
      onBlur={() => { if (hover?.source === id) onHover(null) }}
      style={{ height }}
    >
      {width > 0 && (
        <svg ref={svgRef} width={width} height={height} className="block overflow-visible font-mono text-[10.5px] tabular-nums" aria-hidden="true">
          <defs>
            <pattern id={hatch} width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="6" className="stroke-line-strong" strokeWidth="2" />
            </pattern>
          </defs>
          {offline?.map((o) => {
            const a = Math.max(start, o.from)
            const b = Math.min(end, o.to)
            return b > a ? <rect key={`${o.from}-${o.to}`} x={x(a)} y={scale.top} width={x(b) - x(a)} height={scale.bottom - scale.top} fill={`url(#${hatch})`} /> : null
          })}
          {shownRange && (
            <rect
              className={cn("fill-brand-soft", !draft && "stat-fade")}
              opacity={0.75}
              x={x(Math.max(start, shownRange[0]))}
              y={scale.top}
              width={Math.max(0, x(Math.min(end, shownRange[1])) - x(Math.max(start, shownRange[0])))}
              height={scale.bottom - scale.top}
            />
          )}
          {yTicks.map((v) => (
            <g key={v}>
              <line x1={scale.left} x2={scale.right} y1={y(v)} y2={y(v)} className="stroke-border" shapeRendering="crispEdges" />
              <text x={scale.left - 6} y={y(v) + 3.5} textAnchor="end" className="fill-muted-foreground">{v}</text>
            </g>
          ))}
          {xTicks.map(({ t, major }) => (
            <g key={t}>
              <line x1={x(t)} x2={x(t)} y1={scale.bottom} y2={scale.bottom + (major ? 5 : 3)} className="stroke-line-strong" shapeRendering="crispEdges" />
              <text x={x(t)} y={scale.bottom + 15} textAnchor="middle" className={major ? "fill-ink-2" : "fill-muted-foreground"}>{clockLabel(t)}</text>
            </g>
          ))}
          {children(scale, cursor)}
          {cursor !== null && band && (() => {
            const [a, b] = band(cursor)
            return <rect className="pointer-events-none fill-foreground" opacity={0.08} x={x(Math.max(start, a))} y={scale.top} width={Math.max(1, x(Math.min(end, b)) - x(Math.max(start, a)))} height={scale.bottom - scale.top} />
          })()}
          {cursor !== null && !band && (
            <line className="pointer-events-none stroke-ink-3" strokeDasharray="3 3" x1={x(cursor)} x2={x(cursor)} y1={scale.top} y2={scale.bottom} />
          )}
          {time >= start && time <= end && (
            <g className="stat-playhead pointer-events-none" style={{ transform: `translateX(${x(time)}px)` }}>
              <line x1={0} x2={0} y1={scale.top - 4} y2={scale.bottom} className="stroke-live" strokeWidth={1.5} />
              {!compact && <text x={4} y={scale.top + 4} className="fill-live">{clockLabel(time)}</text>}
            </g>
          )}
          <rect
            data-testid={`${id}-plot`}
            x={scale.left}
            y={0}
            width={Math.max(0, scale.right - scale.left)}
            height={height}
            fill="transparent"
            // Vertical swipes still scroll the page; horizontal drags select a range.
            style={{ touchAction: "pan-y" }}
            className={onRangeChange ? "cursor-crosshair" : "cursor-pointer"}
            onPointerDown={onPointerDown}
            onPointerMove={onPointerMove}
            onPointerUp={onPointerUp}
            onPointerCancel={() => { drag.current = null; setDraft(null) }}
            onPointerLeave={onPointerLeave}
          />
        </svg>
      )}
      {mine && cursor !== null && (
        <div
          role="tooltip"
          className="stat-tooltip stat-fade pointer-events-none absolute top-1 z-10 min-w-36 max-w-64 rounded-xl border border-line-strong bg-popover px-3 py-2 text-xs text-popover-foreground"
          style={{ left: tooltipX, transform: flip ? "translateX(calc(-100% - 12px))" : "translateX(12px)" }}
        >
          {tooltip(cursor)}
        </div>
      )}
      <div className="sr-only" aria-live="polite">{mine && hover?.keyboard && cursor !== null ? describe(cursor) : ""}</div>
    </div>
  )
}
