import { memo, useId, useMemo, useState } from "react"
import { AlertTriangle, ListMusic, Volume2, VolumeX } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Slider } from "@/components/ui/slider"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useThrottledTime } from "@/hooks/use-engine"
import { formatDuration } from "@/lib/format"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { captureMsToEngine, engineToCaptureMs, type ClockMapping } from "./clock-map"
import type { SchedulerStatus } from "./scheduler"
import { TransmissionIndex, formatFrequency, intervalNear, matchesQuery, type Interval } from "./transmission-index"
import type { AudioGains, StreamId, Transmission } from "./types"

/** What the app supplies; the transport bar adds the filter and the seek. */
export interface TransportAudioInput {
  index: TransmissionIndex
  mapping: ClockMapping
  gains: AudioGains
  onGainsChange: (g: AudioGains) => void
  status: SchedulerStatus
  hasRx: boolean
  hasTx: boolean
  /** How long before a transmission to start when it is selected while playing, so audio that must be fetched first is not cut off. */
  seekLeadMs?: number
  /** Track id of the aircraft with this callsign if it is on the radar now. */
  findAircraft?: (callsign: string) => string | undefined
  onSelectAircraft?: (trackId: string) => void
}

export interface TransportAudioProps extends TransportAudioInput {
  /** Callsign/frequency filter text. Affects the list and the lane highlighting only, never the audio. */
  filter: string
  onFilterChange: (filter: string) => void
  /** The playhead waits at the newest data of a live session: nothing is wrong, or to be done, when no audio plays there. */
  following?: boolean
  /** Jump the radar clock to a capture time (the start of an interval). */
  onSeekCapture: (captureMs: number) => void
}

const RX_FILL = "var(--blue)"
const TX_FILL = "var(--orange)"

/** Describe one transmission for people and screen readers. RX is always called mixed audio. */
export function describeTransmission(t: Transmission): string {
  const who = t.callsign ?? "unknown callsign"
  const freq = t.frequenciesHz.length ? ` ${t.frequenciesHz.map(formatFrequency).join(", ")}` : ""
  const kind = t.direction === "RX" ? "RX (mixed audio)" : "TX (your microphone)"
  return `${kind} ${who}${freq}`
}

// --- controls ---------------------------------------------------------------------------------

function StreamControl({ stream, label, title, gain, onChange, disabled }: { stream: StreamId; label: string; title: string; gain: AudioGains["rx"]; onChange: (g: AudioGains["rx"]) => void; disabled: boolean }) {
  const Icon = gain.muted || gain.volume === 0 ? VolumeX : Volume2
  return (
    <div className="flex items-center gap-1" data-testid={`audio-${stream}`}>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button
            variant={gain.muted ? "secondary" : "ghost"}
            size="sm"
            aria-label={`${gain.muted ? "Unmute" : "Mute"} ${label}`}
            aria-pressed={gain.muted}
            disabled={disabled}
            onClick={() => onChange({ ...gain, muted: !gain.muted })}
            className="tabular gap-1 px-2"
          >
            <Icon aria-hidden="true" />
            <span aria-hidden="true">{label}</span>
          </Button>
        </TooltipTrigger>
        <TooltipContent>{title}</TooltipContent>
      </Tooltip>
      <Slider
        className="hidden w-16 sm:flex"
        min={0}
        max={100}
        step={5}
        value={[Math.round(gain.volume * 100)]}
        disabled={disabled}
        onValueChange={([v]) => onChange({ ...gain, volume: v / 100 })}
        thumbLabel={`${label} volume`}
        thumbValueText={`${Math.round(gain.volume * 100)} percent`}
      />
    </div>
  )
}

/** Independent RX and TX mute and volume, plus the one-line reason when audio is not playing. */
export function AudioControls({ audio }: { audio: TransportAudioProps }) {
  const { gains, onGainsChange, status } = audio
  const note =
    status.reason === "speed"
      ? "Audio is muted above 2×. Transmission markers stay on."
      : status.reason === "blocked"
        ? audio.following ? null : "Audio is blocked. Press Play again."
        : status.reason === "stalled"
          ? audio.following ? null : "Audio paused: the radar clock stopped."
          : status.buffering
            ? "Loading audio…"
            : status.pitchShifted
              ? "2× audio is pitch shifted and unverified."
              : null
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1" role="group" aria-label="Radio audio">
      {audio.hasRx && (
        <StreamControl stream="rx" label="RX" title="RX: the mixed audio TrackAudio played, not one speaker" gain={gains.rx} onChange={(g) => onGainsChange({ ...gains, rx: g })} disabled={false} />
      )}
      {audio.hasTx && (
        <StreamControl stream="tx" label="TX" title="TX: your microphone, saved only while PTT was pressed" gain={gains.tx} onChange={(g) => onGainsChange({ ...gains, tx: g })} disabled={false} />
      )}
      <TransmissionListButton audio={audio} />
      {note && (
        <span className="flex items-center gap-1 text-xs text-muted-foreground" role="status" data-testid="audio-note">
          {(status.reason === "blocked" || status.pitchShifted) && <AlertTriangle className="size-3 text-warning" aria-hidden="true" />}
          {note}
        </span>
      )}
      {status.loadErrors > 0 && (
        <span className="text-xs text-destructive" role="status">
          {status.loadErrors} part{status.loadErrors === 1 ? "" : "s"} of the audio could not be read
        </span>
      )}
    </div>
  )
}

// --- lanes -------------------------------------------------------------------------------------

const MAX_ROWS = 3
const ROW_PX = 5
const THUMB_PX = 12

interface LanesProps {
  index: TransmissionIndex
  mapping: ClockMapping
  start: number
  end: number
  filter: string
  onSeekCapture: (captureMs: number) => void
}

/**
 * RX (teal) and TX (violet) lanes under the timeline. Overlapping intervals take separate rows and an outline marks where they
 * overlap; uncertain intervals are dashed; capture gaps are red hatching (silence is simply empty). Memoised: it re-renders
 * only when the data or range change, never with the clock.
 */
export const TransmissionLanes = memo(function TransmissionLanes({ index, mapping, start, end, filter, onSeekCapture }: LanesProps) {
  const pid = useId().replace(/:/g, "")
  const span = end - start
  const geometry = useMemo(() => {
    if (!(span > 0)) return null
    const x = (ms: number) => ((captureMsToEngine(ms, mapping) - start) / span) * 1000
    const rows = (d: "RX" | "TX") => {
      const lane = index.lane(d)
      return { ...lane, rows: Math.min(MAX_ROWS, Math.max(lane.rows, 0)) }
    }
    const rx = rows("RX")
    const tx = rows("TX")
    const rxH = rx.rows * ROW_PX
    const txH = tx.rows * ROW_PX
    const gapH = index.gaps.length > 0 ? 4 : 0
    const height = rxH + txH + gapH + (rx.rows && tx.rows ? 1 : 0)
    const clip = (a: number, b: number) => {
      const x0 = Math.max(0, Math.min(1000, a))
      const x1 = Math.max(0, Math.min(1000, b))
      return x1 < 0 || x0 > 1000 ? null : { x: x0, w: Math.max(2, x1 - x0) }
    }
    return { x, rx, tx, rxH, txH, gapH, height, clip }
  }, [index, mapping, start, span])

  if (!geometry || (index.isEmpty && index.gaps.length === 0)) return null
  const { x, rx, tx, rxH, txH, gapH, height, clip } = geometry
  const q = filter.trim()
  const item = (i: (typeof rx.items)[number], y0: number, fill: string) => {
    const c = clip(x(i.startMs), x(i.endMs))
    if (!c) return null
    const dim = q !== "" && !matchesQuery(i.t, q)
    return (
      <rect
        key={i.t.id}
        x={c.x}
        y={y0 + Math.min(i.row, MAX_ROWS - 1) * ROW_PX}
        width={c.w}
        height={ROW_PX - 1}
        fill={fill}
        fillOpacity={i.t.uncertain ? 0.35 : dim ? 0.15 : 0.9}
        stroke={i.t.uncertain ? fill : undefined}
        strokeDasharray={i.t.uncertain ? "3 2" : undefined}
        strokeWidth={i.t.uncertain ? 1 : 0}
        vectorEffect="non-scaling-stroke"
        data-testid="lane-interval"
        data-direction={i.t.direction}
        data-uncertain={i.t.uncertain ? "true" : undefined}
      />
    )
  }
  return (
    <div className="relative" style={{ height: Math.max(1, height), marginLeft: THUMB_PX / 2, marginRight: THUMB_PX / 2 }} data-testid="transmission-lanes">
      <svg
        className="absolute inset-0 size-full cursor-pointer"
        viewBox={`0 0 1000 ${Math.max(1, height)}`}
        preserveAspectRatio="none"
        aria-hidden="true"
        onClick={(e) => {
          const rect = e.currentTarget.getBoundingClientRect()
          if (rect.width <= 0) return
          const f = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
          const captureMs = engineToCaptureMs(start + f * span, mapping)
          const hit = intervalNear(index, captureMs, (6 / rect.width) * span * 1000)
          if (hit) onSeekCapture(hit.startMs)
        }}
      >
        <defs>
          <pattern id={`gap-${pid}`} width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <rect width="3" height="6" fill="var(--destructive)" />
          </pattern>
        </defs>
        {rx.items.map((i) => item(i, 0, RX_FILL))}
        {tx.items.map((i) => item(i, rxH + (rx.rows && tx.rows ? 1 : 0), TX_FILL))}
        {index.gaps.map((g, n) => {
          const c = clip(x(g.startMs), x(g.endMs))
          return c ? <rect key={`gap-${n}`} x={c.x} y={rxH + txH + (rx.rows && tx.rows ? 1 : 0)} width={c.w} height={gapH} fill={`url(#gap-${pid})`} data-testid="lane-gap" /> : null
        })}
        {index.overlaps().map((o, n) => {
          const c = clip(x(o.startMs), x(o.endMs))
          return c ? <rect key={`ov-${n}`} x={c.x} y={0} width={c.w} height={Math.max(1, height - gapH)} fill="none" stroke="var(--foreground)" strokeWidth={1} vectorEffect="non-scaling-stroke" data-testid="lane-overlap" /> : null
        })}
      </svg>
    </div>
  )
})

// --- active at the playhead --------------------------------------------------------------------

/** Who is transmitting at the playhead. Re-renders at 4 Hz, not per frame. RX is always labelled as mixed audio. */
export function ActiveTransmissions({ engine, audio }: { engine: PlaybackEngine; audio: TransportAudioInput }) {
  const time = useThrottledTime(engine, 250)
  const ms = engineToCaptureMs(time, audio.mapping)
  const { index, findAircraft, onSelectAircraft } = audio
  const inside = ms >= 0 && ms <= index.durationMs
  const active = inside ? index.activeAt(ms) : { rx: [], tx: [], overlap: false }
  const gap = inside ? index.gapAt(ms) : undefined
  const chip = (t: Transmission) => {
    const trackId = t.direction === "RX" && t.callsign ? findAircraft?.(t.callsign) : undefined
    const body = (
      <>
        {t.callsign ?? "?"}
        {t.frequenciesHz.length > 0 && <span className="text-muted-foreground"> {formatFrequency(t.frequenciesHz[0])}</span>}
        {t.uncertain && <span className="text-warning" title="Timing or identity is uncertain"> ?</span>}
      </>
    )
    return (
      <li key={t.id}>
        {trackId ? (
          <button
            type="button"
            data-on-radar="true"
            aria-label={`${t.callsign}, on the radar. Select the aircraft.`}
            onClick={() => onSelectAircraft?.(trackId)}
            className="rounded-sm border border-line-strong px-1 font-mono transition-colors hover:bg-accent"
          >
            {body}
          </button>
        ) : (
          <span className="px-1 font-mono">{body}</span>
        )}
      </li>
    )
  }
  const parts = [
    ...(audio.hasRx
      ? [
          <span key="rx" className="flex items-center gap-1" data-testid="active-rx">
            <span className="flex items-center gap-1 font-medium">
              <span aria-hidden="true" className="size-2 shrink-0 rounded-[2px]" style={{ background: RX_FILL }} />
              RX (mixed)
            </span>
            {active.rx.length ? <ul className="flex flex-wrap gap-1">{active.rx.map(chip)}</ul> : <span className="text-muted-foreground">none</span>}
          </span>,
        ]
      : []),
    ...(audio.hasTx
      ? [
          <span key="tx" className="flex items-center gap-1" data-testid="active-tx">
            <span className="flex items-center gap-1 font-medium">
              <span aria-hidden="true" className="size-2 shrink-0 rounded-[2px]" style={{ background: TX_FILL }} />
              TX
            </span>
            {active.tx.length ? <ul className="flex flex-wrap gap-1">{active.tx.map(chip)}</ul> : <span className="text-muted-foreground">none</span>}
          </span>,
        ]
      : []),
  ]
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-0.5 text-xs" data-testid="active-transmissions" aria-label="Transmissions at the playhead" role="group">
      {parts}
      {active.overlap && <Badge variant="outline">Overlap</Badge>}
      {gap && (
        <Badge variant="destructive" data-testid="gap-indicator">
          Capture gap: {gap.gap.reason}
        </Badge>
      )}
      {!inside && <span className="text-muted-foreground">Outside the recording: no audio</span>}
    </div>
  )
}

// --- accessible list ---------------------------------------------------------------------------

const LIST_LIMIT = 400

function TransmissionListButton({ audio }: { audio: TransportAudioProps }) {
  const [open, setOpen] = useState(false)
  const { filter, onFilterChange: setFilter } = audio
  const items = audio.index.items
  const shown = useMemo(() => (filter.trim() ? items.filter((i) => matchesQuery(i.t, filter)) : items), [items, filter])
  const id = useId()
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" className="gap-1 px-2" aria-label={`Transmissions, ${items.length} in this recording`} data-testid="transmissions-button">
          <ListMusic aria-hidden="true" />
          <span aria-hidden="true">{items.length}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-[26rem] max-w-[calc(100vw-1rem)] space-y-2 p-3" align="start" side="top" data-testid="transmission-list">
        <label htmlFor={id} className="sr-only">
          Filter transmissions by callsign or frequency
        </label>
        <Input id={id} value={filter} onChange={(e) => setFilter(e.target.value)} placeholder="Filter by callsign or frequency" className="h-8 rounded-full" />
        <p className="text-xs text-muted-foreground">
          Filters only the list and the markers, never the audio. RX is the mixed TrackAudio output: the callsign is who TrackAudio reported, not the only voice you hear.
        </p>
        <TransmissionList audio={audio} items={shown.slice(0, LIST_LIMIT)} />
        {shown.length > LIST_LIMIT && <p className="text-xs text-muted-foreground">Showing the first {LIST_LIMIT} of {shown.length}. Filter to narrow the list.</p>}
        {shown.length === 0 && <p className="text-xs text-muted-foreground">{items.length === 0 ? "No transmissions were recorded." : "No transmission matches."}</p>}
      </PopoverContent>
    </Popover>
  )
}

function TransmissionList({ audio, items }: { audio: TransportAudioProps; items: readonly Interval[] }) {
  const seek = audio.onSeekCapture
  return (
    <ul role="list" aria-label="Transmissions" className="max-h-64 space-y-0.5 overflow-y-auto">
      {items.map((i) => (
        <li key={i.t.id}>
          <button
            type="button"
            onClick={() => seek?.(i.startMs)}
            className="flex w-full items-baseline gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:bg-accent focus-visible:-outline-offset-2"
            aria-label={`${formatDuration(i.startMs / 1000)}, ${describeTransmission(i.t)}${i.t.uncertain ? ", uncertain" : ""}. Jump to start.`}
          >
            <span className="tabular w-12 shrink-0 font-mono text-muted-foreground">{formatDuration(i.startMs / 1000)}</span>
            <span className="flex w-10 shrink-0 items-center gap-1 self-center font-medium">
              <span aria-hidden="true" className="size-2 shrink-0 rounded-[2px]" style={{ background: (i.t.direction === "RX" ? RX_FILL : TX_FILL) }} />
              {i.t.direction === "RX" ? "RX" : "TX"}
            </span>
            <span className="min-w-0 flex-1 truncate font-mono">
              {i.t.callsign ?? "?"}
              {i.t.frequenciesHz.length > 0 && <span className="text-muted-foreground"> {i.t.frequenciesHz.map(formatFrequency).join(", ")}</span>}
            </span>
            <span className="tabular shrink-0 text-muted-foreground">{((i.endMs - i.startMs) / 1000).toFixed(1)} s</span>
            {i.t.uncertain && (
              <Badge variant="warn">
                uncertain
              </Badge>
            )}
          </button>
        </li>
      ))}
    </ul>
  )
}
