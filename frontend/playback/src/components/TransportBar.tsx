import { memo, useCallback, useEffect, useId, useMemo, useRef, useState } from "react"
import { Pause, Play, RotateCcw, RotateCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Slider } from "@/components/ui/slider"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { Kbd } from "@/components/ui/kbd"
import { cn } from "@/lib/utils"
import { captureMsToEngine } from "@/audio/clock-map"
import { ActiveTransmissions, AudioControls, TransmissionLanes, type TransportAudioInput } from "@/audio/TransportAudio"
import { useEngineState, useThrottledTime } from "@/hooks/use-engine"
import { formatClock, formatDuration } from "@/lib/format"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { clampCustomSpeed, DEFAULT_CUSTOM_SPEED, MAX_CUSTOM_SPEED, MIN_CUSTOM_SPEED, SPEEDS, speedOptions } from "@/lib/settings"
import { Popover, PopoverAnchor, PopoverContent } from "@/components/ui/popover"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import type { TrafficDensity } from "@/lib/traffic-density"

export interface TimelineMarker {
  id: string
  time: number
  label: string
}

interface TransportBarProps {
  engine: PlaybackEngine
  /** Separation events etc.: small red ticks under the timeline; clicking one jumps there. */
  markers?: readonly TimelineMarker[]
  onMarkerClick?: (marker: TimelineMarker) => void
  /** Clicking a tick that stands for several events (all of them, earliest first). Falls back to onMarkerClick. */
  onClusterClick?: (markers: TimelineMarker[]) => void
  /** Aircraft-count profile drawn as a thin strip above the timeline. */
  density?: TrafficDensity | null
  /** false while no session is loaded: controls are present but disabled. */
  enabled: boolean
  /** Recordings with audio: RX/TX controls, transmission lanes, active callsigns. Absent = the bar is exactly as before. */
  audio?: TransportAudioInput
  /** Speed of the last speed button; right-click it (or pick "Custom…" on phones) to change it. */
  customSpeed?: number
  onCustomSpeedChange?: (speed: number) => void
  /** A live recording whose plugin stopped uploading without ending it: it may resume. */
  livePaused?: boolean
}

/** Small form for the custom speed. Applies on Enter or "Set"; out-of-range values are clamped. */
function CustomSpeedForm({ initial, onSet }: { initial: number; onSet: (speed: number) => void }) {
  const [text, setText] = useState(String(initial))
  const value = clampCustomSpeed(text.trim() === "" ? NaN : Number(text))
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (value !== null) onSet(value)
      }}
    >
      <Label htmlFor="custom-speed">Custom speed</Label>
      <div className="flex items-center gap-2">
        <Input
          id="custom-speed"
          type="number"
          inputMode="numeric"
          // No min/max: out-of-range values are clamped instead of blocking the form.
          autoFocus
          value={text}
          onChange={(e) => setText(e.target.value)}
          className="tabular h-8 w-24 text-right font-mono"
        />
        <span className="text-sm text-muted-foreground">×</span>
        <Button type="submit" size="sm" variant="secondary" className="ml-auto" disabled={value === null}>
          Set
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        {MIN_CUSTOM_SPEED}–{MAX_CUSTOM_SPEED}×
      </p>
    </form>
  )
}

function IconButton({
  label,
  shortcut,
  children,
  ...props
}: { label: string; shortcut?: string } & React.ComponentProps<typeof Button>) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={label} {...props}>
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>
        {label}
        {shortcut && <Kbd className="ml-2">{shortcut}</Kbd>}
      </TooltipContent>
    </Tooltip>
  )
}

const THUMB_PX = 12
/** Ticks closer than this (px) collapse into one. */
const CLUSTER_PX = 4

export interface MarkerCluster {
  /** Earliest marker of the cluster. */
  first: TimelineMarker
  count: number
  /** Every marker of the cluster, earliest first. */
  members: TimelineMarker[]
  /** 0..1 position of the first marker. */
  fraction: number
}

/** Groups markers whose ticks would overlap (within `minPx` of the cluster's first tick). Width 0 = no clustering. */
export function clusterMarkers(markers: readonly TimelineMarker[], start: number, duration: number, widthPx: number, minPx = CLUSTER_PX): MarkerCluster[] {
  const sorted = markers.slice().sort((a, b) => a.time - b.time)
  const out: MarkerCluster[] = []
  let lastPx = -Infinity
  for (const m of sorted) {
    const fraction = Math.min(1, Math.max(0, (m.time - start) / duration))
    const px = fraction * widthPx
    const last = out[out.length - 1]
    if (last && widthPx > 0 && px - lastPx <= minPx) {
      last.count++
      last.members.push(m)
    } else {
      out.push({ first: m, count: 1, members: [m], fraction })
      lastPx = px
    }
  }
  return out
}

/** Left offset that lines a 0..1 fraction up with the slider thumb's centre. */
const thumbLeft = (f: number) => `calc(${f * 100}% + ${(0.5 - f) * THUMB_PX}px)`

function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    setWidth(el.clientWidth)
    if (typeof ResizeObserver === "undefined") return
    const ro = new ResizeObserver(() => setWidth(el.clientWidth))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return [ref, width] as const
}

const CLUSTER_PREVIEW = 6

/** Memoised: re-renders only when the markers or the session range change, never with the 100 ms clock. */
const MarkerStrip = memo(function MarkerStrip({
  markers,
  start,
  duration,
  onMarkerClick,
  onClusterClick,
}: {
  markers: readonly TimelineMarker[]
  start: number
  duration: number
  onMarkerClick?: (marker: TimelineMarker) => void
  onClusterClick?: (markers: TimelineMarker[]) => void
}) {
  const [ref, width] = useWidth<HTMLDivElement>()
  const clusters = useMemo(() => clusterMarkers(markers, start, duration, Math.max(0, width - THUMB_PX)), [markers, start, duration, width])
  // Not exposed to assistive tech and not focusable: the Events tab in the sidebar is the keyboard path.
  return (
    <div ref={ref} className="pointer-events-none absolute inset-0" aria-hidden="true" data-testid="timeline-markers">
      <div className="relative h-full">
        {clusters.map(({ first: m, count, members, fraction: f }) => (
          <Tooltip key={m.id}>
            <TooltipTrigger asChild>
              <button
                type="button"
                tabIndex={-1}
                data-testid="timeline-marker"
                data-count={count}
                onClick={() => (count > 1 && onClusterClick ? onClusterClick(members) : onMarkerClick?.(m))}
                // A 12 px wide, full-height hit area around a thin visible tick.
                className="group pointer-events-auto absolute top-0 flex h-full w-3 -translate-x-1/2 cursor-pointer justify-center"
                style={{ left: thumbLeft(f) }}
              >
                <span className={`h-full bg-destructive opacity-85 group-hover:opacity-100 ${count > 1 ? "w-[5px]" : "w-[3px]"}`} />
              </button>
            </TooltipTrigger>
            <TooltipContent side="top" className="flex-col items-start gap-0.5 font-mono">
              {members.slice(0, CLUSTER_PREVIEW).map((x) => (
                <span key={x.id}>{x.label}</span>
              ))}
              {count > CLUSTER_PREVIEW && <span>+{count - CLUSTER_PREVIEW} more</span>}
              {count > 1 && onClusterClick && <span className="font-sans opacity-80">Click to list them</span>}
            </TooltipContent>
          </Tooltip>
        ))}
      </div>
    </div>
  )
})

/** Thin aircraft-count profile above the timeline, with the busiest window outlined. Clicking seeks there. */
const DensityStrip = memo(function DensityStrip({ density, onSeek }: { density: TrafficDensity | null | undefined; onSeek: (time: number) => void }) {
  const [ref, width] = useWidth<HTMLDivElement>()
  const d = density && density.max > 0 ? density : null
  const span = d ? d.bins.length * d.binSeconds : 0
  const peak = d?.peak
  return (
    <div className="absolute inset-0" data-testid="traffic-density">
      <div
        ref={ref}
        className="relative h-full"
        style={{ marginLeft: THUMB_PX / 2, marginRight: THUMB_PX / 2 }}
        onClick={(e) => {
          if (!d || width <= 0) return
          const rect = e.currentTarget.getBoundingClientRect()
          onSeek(d.start + Math.min(1, Math.max(0, (e.clientX - rect.left) / width)) * span)
        }}
      >
        {d && (
          <svg
            className="absolute inset-0 size-full cursor-pointer text-muted-foreground"
            viewBox={`0 0 ${d.bins.length} ${d.max}`}
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            {d.bins.map((v, i) => (v > 0 ? <rect key={i} x={i} y={d.max - v} width={1.02} height={v} fill="currentColor" opacity={0.45} /> : null))}
          </svg>
        )}
        {d && peak && (
          <Tooltip>
            <TooltipTrigger asChild>
              <button
                type="button"
                aria-label={`Jump to the busiest 10 minutes, ${formatClock(peak.from)}, up to ${peak.count} aircraft`}
                data-testid="density-peak"
                onClick={(e) => {
                  e.stopPropagation()
                  onSeek(peak.from)
                }}
                className="absolute inset-y-0 cursor-pointer border-x border-t border-foreground/70 hover:bg-foreground/10"
                style={{ left: `${((peak.from - d.start) / span) * 100}%`, width: `${((peak.to - peak.from) / span) * 100}%` }}
              />
            </TooltipTrigger>
            <TooltipContent side="top">
              Busiest 10 min {formatClock(peak.from)}–{formatClock(peak.to)}, up to {peak.count} aircraft
            </TooltipContent>
          </Tooltip>
        )}
      </div>
    </div>
  )
})

export function TransportBar({
  engine,
  enabled,
  markers,
  onMarkerClick,
  onClusterClick,
  density,
  audio,
  customSpeed = DEFAULT_CUSTOM_SPEED,
  onCustomSpeedChange,
  livePaused = false,
}: TransportBarProps) {
  const [customOpen, setCustomOpen] = useState(false)
  const setCustom = (speed: number) => {
    onCustomSpeedChange?.(speed)
    engine.setSpeed(speed)
    setCustomOpen(false)
  }
  const state = useEngineState(engine)
  const [filter, setFilter] = useState("")
  // Derived from the mapping and the engine only (not from the whole audio object, which changes with the aircraft list), so
  // the memoised lanes below get the same function until the mapping itself changes.
  const mapping = audio?.mapping
  const seekLeadMs = audio?.seekLeadMs ?? 0
  const onSeekCapture = useCallback(
    (ms: number) => mapping && engine.seek(captureMsToEngine(ms - (engine.getSnapshot().playing ? seekLeadMs : 0), mapping)),
    [engine, mapping, seekLeadMs],
  )
  const following = state.live && state.following
  const audioProps = useMemo(() => (audio ? { ...audio, filter, onFilterChange: setFilter, onSeekCapture, following } : null), [audio, filter, onSeekCapture, following])
  const shown = useThrottledTime(engine, 100, { immediateScrub: true })
  const disabled = !enabled || state.end <= state.start
  const endScrub = () => engine.endScrub()
  const duration = state.end - state.start
  const seekTo = useCallback((t: number) => engine.seek(t), [engine])
  const liveStatusId = useId()
  const liveStatus = livePaused ? "Recording paused: no new data from the controller's plugin" : following ? "Following live" : "Behind live"

  return (
    <div
      role="group"
      aria-label="Playback controls"
      data-tour="transport"
      className="flex shrink-0 flex-col gap-1.5 border-t bg-background px-3 py-2 sm:flex-row sm:items-center sm:gap-3"
    >
      {/* Timeline: on small screens it sits above the buttons, on wide screens it is the stretchy middle. */}
      <div className="order-1 flex min-w-0 flex-1 flex-col sm:order-2">
        {/* Overview row above the slider: traffic density with the problem moments (event ticks) on top. Always rendered,
            empty without a session, so the transport never changes height. */}
        <div className="relative h-5 pl-[5rem]" data-testid="timeline-overview">
          <div className="relative h-full border-b">
            <DensityStrip density={disabled ? null : density} onSeek={seekTo} />
            {markers && markers.length > 0 && duration > 0 && (
              <MarkerStrip markers={markers} start={state.start} duration={duration} onMarkerClick={onMarkerClick} onClusterClick={onClusterClick} />
            )}
          </div>
        </div>
        {/* Radio lanes: RX and TX transmissions, overlaps and capture gaps (recordings with audio only). */}
        {audioProps && !disabled && (
          <div className="pl-[5rem]" data-testid="timeline-lanes">
            <TransmissionLanes
              index={audioProps.index}
              mapping={audioProps.mapping}
              start={state.start}
              end={state.end}
              filter={audioProps.filter}
              onSeekCapture={audioProps.onSeekCapture}
            />
          </div>
        )}
        <div className="flex min-w-0 items-center gap-2">
          <span
            className="tabular w-[4.5rem] shrink-0 text-right font-mono text-xs text-foreground"
            data-testid="current-time"
            title="Current time"
          >
            <span className="sr-only">Current time </span>
            {enabled ? formatClock(shown) : "--:--:--"}
          </span>
          <Slider
            className="min-w-0 flex-1 py-2"
            min={state.start}
            max={Math.max(state.end, state.start + 1)}
            step={1}
            value={[Math.floor(Math.min(Math.max(shown, state.start), state.end))]}
            disabled={disabled}
            onValueChange={([v]) => engine.scrub(v)}
            onValueCommit={endScrub}
            // Radix does not always emit a commit for keyboard steps; never leave the clock detached.
            onKeyUp={endScrub}
            onBlur={endScrub}
            thumbLabel="Playback position"
            thumbValueText={`${formatClock(shown)}, ${formatDuration(shown - state.start)} into the session`}
          />
        </div>
        {/* Session wall-clock start and end under the ends of the track; elapsed/total in the middle when there is room. */}
        <div className="tabular flex items-center justify-between gap-2 pl-[5rem] font-mono text-xs text-muted-foreground">
          <span data-testid="session-start">
            <span className="sr-only">Session start </span>
            {enabled ? formatClock(state.start) : "--:--:--"}
          </span>
          <span className="hidden sm:inline" data-testid="elapsed">
            <span className="sr-only">Elapsed </span>
            {enabled ? `${formatDuration(shown - state.start)} / ${formatDuration(duration)}` : "0:00 / 0:00"}
          </span>
          <span data-testid="session-end">
            <span className="sr-only">Session end </span>
            {enabled ? formatClock(state.end) : "--:--:--"}
          </span>
        </div>
        {audioProps && enabled && (
          <div className="mt-1 flex flex-wrap items-center justify-between gap-x-4 gap-y-1 pl-[5rem]">
            <ActiveTransmissions engine={engine} audio={audioProps} />
            <AudioControls audio={audioProps} />
          </div>
        )}
      </div>

      <div className="order-2 flex items-center justify-between gap-2 sm:order-1 sm:justify-start">
        <div className="flex items-center gap-1">
          <IconButton label="Back 10 seconds" shortcut="←" disabled={disabled} onClick={() => engine.skip(-10)}>
            <RotateCcw />
          </IconButton>
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                size="icon-lg"
                // The one ink pill of the screen. While playing it turns the scope's green: playback is live.
                variant={disabled ? "secondary" : "default"}
                className={cn(state.playing && !disabled && "bg-live text-live-foreground")}
                aria-label={state.playing ? "Pause" : "Play"}
                aria-pressed={state.playing}
                disabled={disabled}
                onClick={() => engine.toggle()}
              >
                {state.playing ? <Pause className="fill-current" /> : <Play className="fill-current" />}
              </Button>
            </TooltipTrigger>
            <TooltipContent>
              {state.playing ? "Pause" : "Play"}
              <Kbd className="ml-2">Space</Kbd>
            </TooltipContent>
          </Tooltip>
          <IconButton label="Forward 10 seconds" shortcut="→" disabled={disabled} onClick={() => engine.skip(10)}>
            <RotateCw />
          </IconButton>
          {state.live && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  size="sm"
                  variant={following && !livePaused ? "default" : "outline"}
                  className={cn("ml-1 h-7 gap-1.5 rounded-full px-2.5 text-xs font-semibold tracking-wide uppercase", following && !livePaused && "bg-live text-live-foreground hover:bg-live/90")}
                  // The name starts with the visible text, so voice control finds it by what it shows.
                  aria-label={livePaused ? "Paused, go live" : "Go live"}
                  aria-describedby={liveStatusId}
                  data-testid="live-control"
                  data-following={following}
                  disabled={disabled}
                  onClick={() => engine.goLive()}
                >
                  <span className={cn("size-1.5 rounded-full bg-current", following && !livePaused && "motion-safe:animate-pulse")} aria-hidden="true" />
                  {livePaused ? "Paused" : "Live"}
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                {livePaused ? "The controller's plugin has not uploaded for two minutes. Updates resume if it reconnects." : following ? "Following the session as it is recorded" : "Jump to the newest data and follow it"}
              </TooltipContent>
            </Tooltip>
          )}
          {state.live && (
            <span id={liveStatusId} className="sr-only" aria-live="polite">{liveStatus}</span>
          )}
        </div>

        {/* Speeds: segmented control on wider screens, compact select on phones. The last speed is the custom one. */}
        <Popover open={customOpen} onOpenChange={setCustomOpen}>
          <PopoverAnchor asChild>
            <div className="flex items-center">
              <ToggleGroup
                type="single"
                size="sm"
                aria-label="Playback speed"
                className="hidden sm:flex"
                value={String(state.speed)}
                onValueChange={(v) => v && engine.setSpeed(Number(v))}
                disabled={disabled}
              >
                {SPEEDS.map((s) => (
                  <ToggleGroupItem key={s} value={String(s)} aria-label={`${s}x speed`} className="tabular min-w-9">
                    {s}×
                  </ToggleGroupItem>
                ))}
                <Tooltip>
                  <TooltipTrigger asChild>
                    <ToggleGroupItem
                      value={String(customSpeed)}
                      aria-label={`${customSpeed}x speed`}
                      aria-description="Right-click to set a custom speed"
                      data-testid="custom-speed"
                      className="tabular min-w-9"
                      onContextMenu={(e) => {
                        e.preventDefault()
                        if (!disabled) setCustomOpen(true)
                      }}
                    >
                      {customSpeed}×
                    </ToggleGroupItem>
                  </TooltipTrigger>
                  <TooltipContent>Right-click to set a custom speed</TooltipContent>
                </Tooltip>
              </ToggleGroup>
              <div className="sm:hidden">
                <Select
                  value={String(state.speed)}
                  onValueChange={(v) => (v === "custom" ? setCustomOpen(true) : engine.setSpeed(Number(v)))}
                  disabled={disabled}
                >
                  <SelectTrigger size="sm" aria-label="Playback speed" className="w-[5rem] rounded-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {[...new Set(speedOptions(customSpeed))].map((s) => (
                      <SelectItem key={s} value={String(s)}>
                        {s}×
                      </SelectItem>
                    ))}
                    <SelectItem value="custom">Custom…</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </PopoverAnchor>
          <PopoverContent side="top" align="end" className="w-64">
            <CustomSpeedForm initial={customSpeed} onSet={setCustom} />
          </PopoverContent>
        </Popover>
      </div>
    </div>
  )
}
