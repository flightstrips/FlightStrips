import { useCallback, useEffect, useRef, useState } from "react"
import { SquareArrowOutUpRight, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { useFocusReturn } from "@/hooks/use-focus-return"
import { useThrottledTime } from "@/hooks/use-engine"
import type { OccupancyState } from "@/hooks/use-statistics"
import type { Session } from "@/lib/core-types"
import { clampToViewport, loadHoldPosition, saveHoldPosition, type WindowPos } from "@/lib/hold-positions"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { binCount } from "@/stats/occupancy"
import { AnimatedNumber } from "./AnimatedNumber"
import { OCCUPANCY_COLORS, OccupancyChart, Swatch, occupancyBinIndex } from "./charts"
import { PositionSelect } from "./PositionSelect"
import { resolvePosition } from "./StatisticsView"
import type { ChartHover } from "./TimeChart"

export const OCCUPANCY_WINDOW_WIDTH = 480
const POSITION_KEY = "occupancy"
/** The chart shows this much either side of the playback time. */
const HALF_SPAN_SECONDS = 90 * 60

/** Top right over the map, clear of the sidebar; floating windows stack there like the hold windows. */
function defaultPos(): WindowPos {
  const vw = typeof window === "undefined" ? 1280 : window.innerWidth
  return { x: Math.max(8, vw - OCCUPANCY_WINDOW_WIDTH - 72), y: 120 }
}

export interface OccupancyWindowProps {
  engine: PlaybackEngine
  session: Session
  occupancy: OccupancyState
  position: string | undefined
  onPositionChange: (callsign: string) => void
  onClose: () => void
  onOpenStatistics: () => void
  /** Bumped when opened from the toolbar: focus moves into the window (0 leaves focus alone). */
  focusToken?: number
}

/** TopSky-style occupancy window over the map: the count now and three hours around the playback time. */
export function OccupancyWindow({ engine, session, occupancy, position: chosen, onPositionChange, onClose, onOpenStatistics, focusToken = 0 }: OccupancyWindowProps) {
  const rootRef = useRef<HTMLDivElement>(null)
  useFocusReturn(rootRef, 'button[aria-label^="Occupancy"]')
  const [pos, setPos] = useState<WindowPos>(() => loadHoldPosition(POSITION_KEY) ?? defaultPos())
  const drag = useRef<{ dx: number; dy: number } | null>(null)
  const posRef = useRef(pos)
  posRef.current = pos
  const time = useThrottledTime(engine, 250)
  const [hover, setHover] = useState<ChartHover | null>(null)
  const seek = useCallback((t: number) => engine.seek(t), [engine])

  const clamp = useCallback((p: WindowPos): WindowPos => {
    const el = rootRef.current
    return clampToViewport(p, el?.offsetWidth || OCCUPANCY_WINDOW_WIDTH, 40, window.innerWidth, window.innerHeight)
  }, [])
  useEffect(() => {
    setPos((p) => clamp(p))
    const onResize = () => setPos((p) => clamp(p))
    window.addEventListener("resize", onResize)
    return () => window.removeEventListener("resize", onResize)
  }, [clamp])
  useEffect(() => {
    if (focusToken > 0) rootRef.current?.focus({ preventScroll: true })
  }, [focusToken])

  const { result } = occupancy
  const recorders = session.recorderCallsigns
  const position = resolvePosition(result, chosen, recorders)
  const nowBin = result && position && time >= result.start && time < result.end ? position.bins[occupancyBinIndex(result, time)] : undefined

  // The window moves a whole bar at a time, so the bars stay put while the playhead runs across them.
  let windowStart = session.startTime
  let windowEnd = session.endTime
  if (result) {
    const span = Math.min(2 * HALF_SPAN_SECONDS, result.end - result.start)
    const snapped = result.start + Math.floor((time - HALF_SPAN_SECONDS - result.start) / result.binSeconds) * result.binSeconds
    windowStart = Math.min(Math.max(result.start, snapped), result.end - span)
    windowEnd = windowStart + span
  }

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    // React bubbles events from portals (the position list) through the header: only drag from the header itself.
    if (!e.currentTarget.contains(e.target as Node) || (e.target as HTMLElement).closest("button, [role=combobox]")) return
    drag.current = { dx: e.clientX - posRef.current.x, dy: e.clientY - posRef.current.y }
    e.currentTarget.setPointerCapture?.(e.pointerId)
    e.preventDefault()
  }
  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (d) setPos(clamp({ x: e.clientX - d.dx, y: e.clientY - d.dy }))
  }
  const endDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return
    drag.current = null
    e.currentTarget.releasePointerCapture?.(e.pointerId)
    saveHoldPosition(POSITION_KEY, posRef.current)
  }

  return (
    <div
      ref={rootRef}
      role="dialog"
      aria-modal="false"
      aria-label="Occupancy"
      tabIndex={-1}
      data-global-hotkeys="true"
      data-testid="occupancy-window"
      onKeyDown={(e) => {
        // Escape from the position list (a portal) closes only the list.
        if (e.key === "Escape" && e.currentTarget.contains(e.target as Node) && !(e.target as Element).closest("[role=listbox]")) {
          e.stopPropagation()
          onClose()
        }
      }}
      style={{ left: pos.x, top: pos.y, width: `min(${OCCUPANCY_WINDOW_WIDTH}px, calc(100vw - 8px))` }}
      className="stat-fade pointer-events-auto fixed z-30 flex flex-col rounded-2xl border border-line-strong bg-card text-card-foreground"
    >
      <div
        className="flex cursor-grab touch-none items-center gap-2 border-b py-1.5 pr-2 pl-3.5 select-none active:cursor-grabbing"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
      >
        <h2 className="min-w-0 flex-1 truncate text-[13px] font-[550]">Occupancy</h2>
        <PositionSelect result={result} value={position?.callsign} recorders={recorders} onChange={onPositionChange} label="Occupancy position" className="min-w-36" />
        <Button variant="ghost" size="icon-xs" aria-label="Open in Statistics view" title="Open in Statistics view" onClick={onOpenStatistics}>
          <SquareArrowOutUpRight />
        </Button>
        <Button variant="ghost" size="icon-xs" aria-label="Close Occupancy" onClick={onClose}>
          <X />
        </Button>
      </div>
      {!result || !position ? (
        <div className="flex flex-col items-center gap-2 px-4 py-8 text-center" role="status">
          {result ? (
            <p className="text-xs text-muted-foreground">No controller positions in this recording.</p>
          ) : (
            <>
              <p className="text-xs text-muted-foreground">{occupancy.error ?? (occupancy.waitingForSectors ? "Loading VATGlasses sectors…" : "Calculating occupancy…")}</p>
              {!occupancy.error && <Progress value={occupancy.waitingForSectors ? 0 : Math.round((occupancy.progress ?? 0) * 100)} className="w-40" aria-label="Occupancy calculation" />}
            </>
          )}
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-baseline gap-x-4 gap-y-1 px-3.5 pt-2.5 pb-1 text-xs text-ink-2">
            <span className="tabular font-mono text-[22px] font-[550] text-foreground" role="group" aria-label="Aircraft now">{nowBin ? <AnimatedNumber value={binCount(nowBin)} /> : "–"}</span>
            {nowBin && (
              <>
                <span className="flex items-center gap-1.5"><Swatch color={OCCUPANCY_COLORS.assumedIn} />{nowBin.assumedIn.length} assumed in sector</span>
                <span className="flex items-center gap-1.5"><Swatch color={OCCUPANCY_COLORS.inOnly} />{nowBin.inOnly.length} not assumed</span>
                <span className="flex items-center gap-1.5"><Swatch color={OCCUPANCY_COLORS.assumedOut} />{nowBin.assumedOut.length} outside</span>
              </>
            )}
          </div>
          <div className="px-2 pb-2.5">
            <OccupancyChart
              id="occupancy-window"
              result={result}
              position={position}
              start={windowStart}
              end={windowEnd}
              time={time}
              hover={hover}
              onHover={setHover}
              onSeek={seek}
              height={160}
              compact
            />
          </div>
        </>
      )}
    </div>
  )
}
