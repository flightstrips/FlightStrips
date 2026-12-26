import { memo, useEffect, useId, useMemo, useRef, useState, type MouseEvent } from "react"
import { Button } from "@/components/ui/button"
import { useTrafficStates } from "@/hooks/use-engine"
import type { AircraftTrack } from "@/lib/core-types"
import {
  FAP_LATERAL_NM,
  FAP_RANGE_NM,
  FAP_RUNWAY_STUB_NM,
  GLIDE_SECTOR_FRACTION,
  approachGaps,
  approachTraffic,
  compassPoint,
  glideAltitudeFt,
  glideGroundNm,
  glideSectorAltitudeFt,
  localizerHalfWidthNm,
  profileCeilingFt,
  projectToFinal,
  recentPoints,
  type ApproachAircraft,
  type ApproachGap,
  type ApproachGeometry,
  type ApproachTrafficOptions,
} from "@/lib/final-approach"
import type { PlaybackEngine } from "@/lib/playback-engine"
import { horizontalRuleLabel, verticalRuleLabel } from "@/lib/separation-format"
import type { TrafficController } from "@/lib/traffic-controller"
import type { VisibilityFn } from "@/lib/traffic-view"
import { cn } from "@/lib/utils"
import type { FinalResolver } from "@/separation/finals"
import { parseWake } from "@/separation/rules"
import type { SepStatus, SepWarningMargins } from "@/separation/types"

interface FinalApproachViewProps {
  /** Height of the toolbar that floats over the view; it may wrap to more lines than the view leaves room for. */
  toolbarHeight?: number
  controller: TrafficController
  engine: PlaybackEngine
  tracks: ReadonlyMap<string, AircraftTrack>
  geometry: ApproachGeometry
  /** Trail length, seconds (0 = off): the same setting as the map's trails. */
  trailSeconds: number
  selectedId: string | null
  /** Manual separation selection: ringed like on the map. */
  separationSet?: readonly string[]
  visibility?: VisibilityFn | null
  landing?: ApproachTrafficOptions["landing"]
  /** The separation tool's reduced-final lookup and warning margins, so the spacing here agrees with its events. */
  finalOf?: FinalResolver
  margins?: SepWarningMargins
  onSelect: (id: string | null) => void
  onToggleSeparation?: (id: string) => void
  /** Applied to the plot inside the view (which always covers the whole area), e.g. to keep it clear of a floating panel. */
  className?: string
}

interface Size {
  w: number
  h: number
}

/** Pixel layout of the two panels. x is shared: an aircraft sits at the same x in the profile and in the plan. */
interface Layout {
  x: (dtgNm: number) => number
  yAlt: (feet: number) => number
  yXtk: (nm: number) => number
  left: number
  right: number
  profTop: number
  profBottom: number
  gapY: number
  planTop: number
  planBottom: number
  floorFt: number
  ceilingFt: number
  pxPerNm: number
  /** Which way traffic flies on screen: -1 = towards the left (runway on the left), 1 = towards the right. */
  ahead: -1 | 1
}

/** The top clears the toolbar that floats over the view, usually one row, two on narrow screens. */
const PAD = { left: 52, right: 20, top: 56, topNarrow: 100, bottom: 14 }
const NARROW_PX = 640
/** Around a toolbar that takes more rows than that: the map's edge above it and a gap below. */
const TOOLBAR_MARGIN = 20
const AXIS_H = 20
const GAP_H = 28
/** Height the two panels keep in a short view; a tall toolbar may take from it, down to the second value, before the plan is cut off. */
const MIN_PANELS_H = 180
const MIN_PANELS_H_TALL_TOOLBAR = 100

function layoutFor({ w, h }: Size, g: ApproachGeometry, toolbarHeight: number): Layout {
  const left = PAD.left
  const right = Math.max(left + 120, w - PAD.right)
  const usualTop = w < NARROW_PX ? PAD.topNarrow : PAD.top
  const top = Math.max(usualTop, toolbarHeight + TOOLBAR_MARGIN)
  const usable = Math.max(MIN_PANELS_H_TALL_TOOLBAR, MIN_PANELS_H - (top - usualTop), h - top - PAD.bottom - AXIS_H - GAP_H)
  const profH = Math.round(usable * 0.64)
  const profTop = top
  const profBottom = profTop + profH
  const gapY = profBottom + AXIS_H + GAP_H / 2
  const planTop = profBottom + AXIS_H + GAP_H
  const planBottom = planTop + (usable - profH)
  const ceilingFt = profileCeilingFt(g)
  // The runway sits a little above the bottom edge, so a low aircraft over the threshold is still inside the panel.
  const floorFt = g.groundFt - (ceilingFt - g.groundFt) * 0.04
  const pxPerNm = (right - left) / (FAP_RANGE_NM + FAP_RUNWAY_STUB_NM)
  const planMid = (planTop + planBottom) / 2
  const ahead = g.direction === "L" ? -1 : 1
  return {
    // The package says which way the approach runs in EuroScope's window; the plan stays a turned map, never a mirror image:
    // flying to the left, the pilot's right is up; flying to the right, it is down.
    x: (d) => (ahead < 0 ? left + (d + FAP_RUNWAY_STUB_NM) * pxPerNm : right - (d + FAP_RUNWAY_STUB_NM) * pxPerNm),
    yAlt: (ft) => profBottom - ((ft - floorFt) / (ceilingFt - floorFt)) * profH,
    yXtk: (nm) => planMid + ahead * (nm / FAP_LATERAL_NM) * ((planBottom - planTop) / 2),
    ahead,
    left,
    right,
    profTop,
    profBottom,
    gapY,
    planTop,
    planBottom,
    floorFt,
    ceilingFt,
    pxPerNm,
  }
}

const r1 = (n: number) => Math.round(n * 10) / 10

/** Grid, glide path sector, localizer sector, runway and axis labels: redrawn only when the runway or the size changes. */
const Backdrop = memo(function Backdrop({ g, l, clipProfile }: { g: ApproachGeometry; l: Layout; clipProfile: string }) {
  const miles = Array.from({ length: FAP_RANGE_NM + 1 }, (_, i) => i)
  const everyMile = l.pxPerNm >= 30
  const levels: number[] = []
  for (let ft = Math.ceil(l.floorFt / 1000) * 1000; ft <= l.ceilingFt; ft += 1000) levels.push(ft)
  const origin = glideGroundNm(g)
  const glideSector = [
    [l.x(origin), l.yAlt(g.groundFt)],
    [l.x(FAP_RANGE_NM), l.yAlt(glideSectorAltitudeFt(g, FAP_RANGE_NM, g.glideDeg * (1 - GLIDE_SECTOR_FRACTION)))],
    [l.x(FAP_RANGE_NM), l.yAlt(glideSectorAltitudeFt(g, FAP_RANGE_NM, g.glideDeg * (1 + GLIDE_SECTOR_FRACTION)))],
  ]
  const nearNm = -FAP_RUNWAY_STUB_NM
  const nearHalf = localizerHalfWidthNm(g, nearNm)
  const farHalf = localizerHalfWidthNm(g, FAP_RANGE_NM)
  const locSector = [
    [l.x(nearNm), l.yXtk(nearHalf)],
    [l.x(FAP_RANGE_NM), l.yXtk(farHalf)],
    [l.x(FAP_RANGE_NM), l.yXtk(-farHalf)],
    [l.x(nearNm), l.yXtk(-nearHalf)],
  ]
  const points = (p: number[][]) => p.map(([x, y]) => `${r1(x)},${r1(y)}`).join(" ")
  // The runway from its threshold as far as the panel reaches. Without the runway in the .sct, a stub from the end point.
  const threshold = l.x(g.thresholdNm ?? 0)
  const runwayEnd = l.x(Math.max(g.farEndNm ?? -FAP_RUNWAY_STUB_NM, -FAP_RUNWAY_STUB_NM))
  // Runway side and far side of the panels, whichever way the approach runs.
  const nearX = l.ahead < 0 ? l.left : l.right
  const farX = l.ahead < 0 ? l.right : l.left
  const nearAnchor = l.ahead < 0 ? "start" : "end"
  const farAnchor = l.ahead < 0 ? "end" : "start"
  return (
    <g aria-hidden="true">
      {miles.map((d) => (
        <g key={d} className={d % 5 === 0 ? "stroke-border" : "stroke-border/45"} shapeRendering="crispEdges">
          <line x1={l.x(d)} x2={l.x(d)} y1={l.profTop} y2={l.profBottom} />
          <line x1={l.x(d)} x2={l.x(d)} y1={l.planTop} y2={l.planBottom} />
        </g>
      ))}
      {levels.map((ft) => (
        <line key={ft} className="stroke-border/45" shapeRendering="crispEdges" x1={l.left} x2={l.right} y1={l.yAlt(ft)} y2={l.yAlt(ft)} />
      ))}
      {[-1, 1].map((nm) => (
        <line key={nm} className="stroke-border/45" shapeRendering="crispEdges" x1={l.left} x2={l.right} y1={l.yXtk(nm)} y2={l.yXtk(nm)} />
      ))}

      <polygon points={points(glideSector)} className="fill-[var(--fap-glide)] opacity-40" clipPath={`url(#${clipProfile})`} />
      <line className="stroke-foreground/60" clipPath={`url(#${clipProfile})`} x1={l.x(origin)} y1={l.yAlt(g.groundFt)} x2={l.x(FAP_RANGE_NM)} y2={l.yAlt(glideAltitudeFt(g, FAP_RANGE_NM))} />
      <polygon points={points(locSector)} className="fill-[var(--fap-loc)] opacity-40" />
      <line className="stroke-foreground/60" x1={l.left} y1={l.yXtk(0)} x2={l.right} y2={l.yXtk(0)} />
      {g.parallels
        .filter((p) => Math.abs(p.offsetNm) < FAP_LATERAL_NM)
        .map((p) => (
          <g key={p.runway}>
            <line className="stroke-muted-foreground/70" strokeDasharray="6 5" x1={l.left} y1={l.yXtk(p.offsetNm)} x2={l.right} y2={l.yXtk(p.offsetNm)} />
            <text className="fap-halo fill-muted-foreground text-[10px]" textAnchor={farAnchor} x={farX + l.ahead * 5} y={l.yXtk(p.offsetNm) + (l.yXtk(p.offsetNm) < l.yXtk(0) ? -5 : 13)}>
              {p.runway}
            </text>
          </g>
        ))}

      {/* Ground and runway: the tick in the plan is the threshold. */}
      <line className="stroke-border" shapeRendering="crispEdges" x1={l.left} x2={l.right} y1={l.yAlt(g.groundFt)} y2={l.yAlt(g.groundFt)} />
      <line className="stroke-foreground/80" strokeWidth={4} x1={runwayEnd} x2={threshold} y1={l.yAlt(g.groundFt)} y2={l.yAlt(g.groundFt)} />
      <line className="stroke-foreground/80" strokeWidth={5} x1={runwayEnd} x2={threshold} y1={l.yXtk(0)} y2={l.yXtk(0)} />
      <line className="stroke-foreground/80" x1={threshold} x2={threshold} y1={l.yXtk(0) - 7} y2={l.yXtk(0) + 7} />

      <rect className="fill-none stroke-input" shapeRendering="crispEdges" x={l.left} y={l.profTop} width={l.right - l.left} height={l.profBottom - l.profTop} />
      <rect className="fill-none stroke-input" shapeRendering="crispEdges" x={l.left} y={l.planTop} width={l.right - l.left} height={l.planBottom - l.planTop} />

      {levels.map((ft) => (
        <text key={ft} className="fill-muted-foreground text-[10px]" textAnchor="end" x={l.left - 7} y={l.yAlt(ft) + 3.5}>
          {ft}
        </text>
      ))}
      <text className="fill-muted-foreground text-[10px]" textAnchor="end" x={l.left - 7} y={l.profTop - 6}>
        ft
      </text>
      {miles
        .filter((d) => everyMile || d % 5 === 0)
        .map((d) => (
          <text key={d} className={cn("text-[10px]", d % 5 === 0 ? "fill-foreground" : "fill-muted-foreground")} textAnchor="middle" x={l.x(d)} y={l.profBottom + 14}>
            {d === FAP_RANGE_NM ? `${d} NM` : d}
          </text>
        ))}
      {[-1, 1].map((nm) => (
        <text key={nm} className="fill-muted-foreground text-[10px]" textAnchor="end" x={l.left - 7} y={l.yXtk(nm) + 3.5}>
          1 NM
        </text>
      ))}
      {/* Which way is which in the plan: the compass side of the centreline, as on a north-up map turned to the runway. */}
      <text className="fap-halo fill-muted-foreground text-[10px]" textAnchor={nearAnchor} x={nearX - l.ahead * 6} y={l.planTop + 13}>
        {compassPoint(g.courseTrue - l.ahead * 90)}
      </text>
      <text className="fap-halo fill-muted-foreground text-[10px]" textAnchor={nearAnchor} x={nearX - l.ahead * 6} y={l.planBottom - 6}>
        {compassPoint(g.courseTrue + l.ahead * 90)}
      </text>

      {/* Over the runway, above the glide path: the one corner of the profile no approach passes through. */}
      <text className="fap-halo text-xs" textAnchor={nearAnchor} x={nearX - l.ahead * 8} y={l.profTop + 17}>
        <tspan className="fill-foreground font-semibold">
          {g.airport} {g.name}
        </tspan>
        <tspan className="fill-muted-foreground" dx={10}>
          GP {g.glideDeg.toFixed(g.glideDeg * 10 === Math.round(g.glideDeg * 10) ? 1 : 2)}°{g.source === "thresholds" ? " assumed" : ""}
        </tspan>
        {!g.elevationKnown && (
          <tspan className="fill-warning" dx={10}>
            Elevation unknown: 0 ft used
          </tspan>
        )}
      </text>
    </g>
  )
})

const STATUS_CLASS: Record<SepStatus, { text: string; line: string }> = {
  ok: { text: "fill-foreground", line: "stroke-muted-foreground" },
  close: { text: "fill-warning", line: "stroke-warning" },
  infringement: { text: "fill-destructive", line: "stroke-destructive" },
}
const STATUS_WORD: Record<SepStatus, string> = { ok: "", close: "Close. ", infringement: "Infringement. " }

function requiredText(gap: ApproachGap): string {
  const r = gap.result
  return `${horizontalRuleLabel({ horizontalRule: r.horizontalRule, requiredHorizontalNm: r.requiredHorizontalNm, wake: r.wake, finalRunway: r.finalRunway })} / ${verticalRuleLabel(r.verticalRule, r.requiredVerticalFt)}`
}

/** Dimension line between two successive aircraft in the sequence, with the distance between them. */
function GapMark({ gap, l }: { gap: ApproachGap; l: Layout }) {
  const xa = l.x(gap.leader.dtg)
  const xb = l.x(gap.follower.dtg)
  const x1 = Math.min(xa, xb)
  const x2 = Math.max(xa, xb)
  const c = STATUS_CLASS[gap.result.status]
  const label = `${gap.distanceNm.toFixed(1)}${x2 - x1 >= 64 ? " NM" : ""}`
  // The line stops either side of the number.
  const textWidth = Math.min(x2 - x1, label.length * CHAR_PX + 8)
  return (
    <g data-testid={`fap-gap-${gap.follower.state.trackId}`} data-status={gap.result.status}>
      <title>
        {`${gap.leader.state.callsign} – ${gap.follower.state.callsign}: ${gap.distanceNm.toFixed(1)} NM / ${Math.round(gap.result.verticalFt)} ft. ${STATUS_WORD[gap.result.status]}Required ${requiredText(gap)}`}
      </title>
      <path className={cn("fill-none", c.line)} d={`M${r1(x1)},${l.gapY - 5}V${l.gapY + 5}M${r1(x1)},${l.gapY}H${r1(x2)}M${r1(x2)},${l.gapY - 5}V${l.gapY + 5}`} />
      <rect className="fill-scope" x={(x1 + x2) / 2 - textWidth / 2} y={l.gapY - 7} width={textWidth} height={14} />
      <text className={cn("text-[11px] font-semibold", c.text)} textAnchor="middle" x={(x1 + x2) / 2} y={l.gapY + 4}>
        {label}
      </text>
    </g>
  )
}

const DIAMOND = "M0,-5.5L5.5,0L0,5.5L-5.5,0Z"
const MAX_LIFT_PX = 90
/** Advance of one character of the 11 px data font, for label boxes. */
const CHAR_PX = 6.7

const speedLine = (a: ApproachAircraft) => `${a.dtg.toFixed(1)} NM ${Math.round(a.state.speed)} kt`

interface LabelPlace {
  /** Which side of the aircraft the label is on: -1 = left, 1 = right. Ahead of it, unless there is no room at the runway edge. */
  side: -1 | 1
  /** Pixels the label is raised to clear a neighbour's label. */
  lift: number
}

/**
 * Where each profile label goes. Labels sit above and ahead of the aircraft, over the empty side of the glide path. Two
 * aircraft level at the same altitude would print over each other, so a label that would overlap one already placed is raised
 * (and joined to its aircraft by a short line). Nearest the threshold first: those keep the plain position.
 */
function placeLabels(traffic: readonly ApproachAircraft[], l: Layout): Map<string, LabelPlace> {
  const placed: { x1: number; x2: number; y1: number; y2: number }[] = []
  const out = new Map<string, LabelPlace>()
  for (const a of traffic) {
    const s = a.state
    const x = l.x(a.dtg)
    const y = l.yAlt(s.altitude)
    const first = s.callsign.length + (a.sequenced ? 2 : a.otherRunway ? a.otherRunway.length + 1 : 0)
    const second = a.sequenced ? speedLine(a).length + (s.control?.speed !== undefined ? ` S${s.control.speed}`.length : 0) : 0
    const w = Math.max(first, second) * CHAR_PX
    const h = a.sequenced ? 27 : 14
    const room = l.ahead < 0 ? x - 9 - w >= l.left + 2 : x + 9 + w <= l.right - 2
    const side = (room ? l.ahead : -l.ahead) as -1 | 1
    const x1 = side > 0 ? x + 9 : x - 9 - w
    const boxAt = (lift: number) => ({ x1, x2: x1 + w, y1: y - 5 - lift - h, y2: y - 5 - lift })
    const clashes = (lift: number) => {
      const b = boxAt(lift)
      return placed.some((p) => b.x1 < p.x2 + 4 && b.x2 > p.x1 - 4 && b.y1 < p.y2 + 2 && b.y2 > p.y1 - 2)
    }
    let lift = 0
    while (lift <= MAX_LIFT_PX && clashes(lift)) lift += 15
    // No clear spot within reach: leave it where it belongs rather than far from its aircraft.
    if (lift > MAX_LIFT_PX) lift = 0
    placed.push(boxAt(lift))
    out.set(s.trackId, { side, lift })
  }
  return out
}

interface AircraftMarkProps {
  a: ApproachAircraft
  l: Layout
  label: LabelPlace
  trail: { x: number; yAlt: number; yXtk: number }[]
  selected: boolean
  inSet: boolean
  clip: { profile: string; plan: string }
  onPick: (e: MouseEvent, id: string) => void
}

function AircraftMark({ a, l, label, trail, selected, inSet, clip, onPick }: AircraftMarkProps) {
  const s = a.state
  const x = l.x(a.dtg)
  const yP = l.yAlt(s.altitude)
  const yL = l.yXtk(a.xtk)
  const tone = selected ? "primary" : a.sequenced ? "foreground" : "muted-foreground"
  const fill = selected ? "fill-primary" : a.sequenced ? "fill-foreground" : "fill-scope"
  const stroke = selected ? "stroke-primary" : a.sequenced ? "stroke-scope" : "stroke-muted-foreground"
  const text = tone === "primary" ? "fill-primary" : tone === "foreground" ? "fill-foreground" : "fill-muted-foreground"
  const anchor = label.side > 0 ? "start" : "end"
  const lx = x + label.side * 9
  const ly = yP - 8 - label.lift
  // In the plan the callsign is centred over the aircraft, kept inside the panel at either end.
  const planAnchor = x > l.right - 30 ? "end" : x < l.left + 30 ? "start" : "middle"
  const wake = parseWake(s.flightPlan?.aircraftRaw)
  const assigned = s.control?.speed
  const profileTrail = trail.length > 1 ? trail.map((p) => `${r1(p.x)},${r1(p.yAlt)}`).join(" ") : null
  const planTrail = trail.length > 1 ? trail.map((p) => `${r1(p.x)},${r1(p.yXtk)}`).join(" ") : null
  const trailClass = cn("fill-none", selected ? "stroke-primary" : "stroke-muted-foreground/70")
  const symbol = (y: number) => (
    <g transform={`translate(${r1(x)},${r1(y)})`}>
      {inSet && <circle r={10} className="fill-none stroke-[var(--fap-set)]" strokeWidth={1.5} />}
      {selected && <circle r={inSet ? 13 : 10} className="fill-none stroke-primary" strokeWidth={1.5} />}
      <path d={DIAMOND} className={cn(fill, stroke)} />
      <circle r={13} className="fill-transparent" />
    </g>
  )
  return (
    <g
      className={cn("cursor-pointer", a.dim && "opacity-40")}
      data-testid={`fap-aircraft-${s.trackId}`}
      data-sequenced={a.sequenced}
      data-selected={selected || undefined}
      onClick={(e) => onPick(e, s.trackId)}
    >
      {selected && <line className="stroke-primary/45" strokeDasharray="2 4" x1={x} x2={x} y1={l.profTop} y2={l.planBottom} />}
      {profileTrail && <polyline points={profileTrail} className={trailClass} clipPath={`url(#${clip.profile})`} />}
      {planTrail && <polyline points={planTrail} className={trailClass} clipPath={`url(#${clip.plan})`} />}
      {symbol(yP)}
      {symbol(yL)}
      {label.lift > 0 && <line className="stroke-muted-foreground/70" x1={x} y1={yP - 7} x2={lx} y2={ly + 3} />}
      <text className={cn("fap-halo text-[11px]", text)} textAnchor={anchor} x={lx} y={ly - (a.sequenced ? 13 : 0)}>
        <tspan className="font-semibold">{s.callsign}</tspan>
        {a.sequenced && wake && <tspan className="fill-muted-foreground"> {wake}</tspan>}
        {a.otherRunway && <tspan className="fill-muted-foreground"> {a.otherRunway}</tspan>}
      </text>
      {a.sequenced && (
        <text className={cn("fap-halo text-[11px]", text)} textAnchor={anchor} x={lx} y={ly}>
          {speedLine(a)}
          {assigned !== undefined && <tspan className="fill-muted-foreground"> S{assigned}</tspan>}
        </text>
      )}
      <text className={cn("fap-halo text-[10px]", text)} textAnchor={planAnchor} x={planAnchor === "middle" ? x : planAnchor === "end" ? x + 6 : x - 6} y={yL - 10}>
        {s.callsign}
      </text>
    </g>
  )
}

/**
 * Final approach of one runway end, seen from the side (glide path, altitude against distance to the threshold) and from
 * above (localizer, offset from the centreline against the same distance). The threshold is on the left; traffic flies
 * right to left. Aircraft inbound on the centreline form the sequence: each shows its distance to the threshold and
 * ground speed, and the strip between the panels shows the distance to the aircraft ahead.
 */
export function FinalApproachView({
  controller,
  engine,
  tracks,
  geometry: g,
  trailSeconds,
  selectedId,
  separationSet,
  visibility = null,
  landing,
  finalOf,
  margins,
  onSelect,
  onToggleSeparation,
  className,
  toolbarHeight = 0,
}: FinalApproachViewProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState<Size>({ w: 960, h: 560 })
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const { width, height } = el.getBoundingClientRect()
      // jsdom (and a display:none parent) report 0: keep the previous size rather than collapsing the plot.
      if (width > 0 && height > 0) setSize((cur) => (cur.w === width && cur.h === height ? cur : { w: width, h: height }))
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // Same cadence as the map: the controller computes at most 20 times a second and backs off on heavy sessions.
  const states = useTrafficStates(controller, 60)
  const l = useMemo(() => layoutFor(size, g, toolbarHeight), [size, g, toolbarHeight])
  const traffic = useMemo(() => approachTraffic(states, g, { ceilingFt: l.ceilingFt, visibility, landing }), [states, g, l.ceilingFt, visibility, landing])
  const gaps = useMemo(() => approachGaps(traffic, finalOf, margins), [traffic, finalOf, margins])
  const gapByFollower = useMemo(() => new Map(gaps.map((x) => [x.follower.state.trackId, x])), [gaps])
  const labels = useMemo(() => placeLabels(traffic, l), [traffic, l])
  const trails = useMemo(() => {
    const time = engine.time
    return new Map(
      traffic.map((a) => {
        const pts = recentPoints(tracks.get(a.state.trackId), time, trailSeconds).map((p) => {
          const { dtg, xtk } = projectToFinal(g, p.lat, p.lon)
          return { x: l.x(dtg), yAlt: l.yAlt(p.altitude), yXtk: l.yXtk(xtk) }
        })
        // The snapshot's position ends the trail: between reports it is ahead of the last one when positions are interpolated.
        if (pts.length) pts.push({ x: l.x(a.dtg), yAlt: l.yAlt(a.state.altitude), yXtk: l.yXtk(a.xtk) })
        return [a.state.trackId, pts] as const
      }),
    )
  }, [traffic, tracks, engine, trailSeconds, g, l])

  const uid = useId().replace(/[^a-zA-Z0-9]/g, "")
  const clip = { profile: `fap-profile-${uid}`, plan: `fap-plan-${uid}` }
  const onPick = (e: MouseEvent, id: string) => {
    e.stopPropagation()
    if ((e.ctrlKey || e.metaKey || e.shiftKey) && onToggleSeparation) onToggleSeparation(id)
    else onSelect(id)
  }
  const set = separationSet ?? []
  const sequenced = traffic.filter((a) => a.sequenced)
  const title = `Final approach ${g.airport} ${g.name}`

  return (
    <div className="absolute inset-0 bg-scope" role="region" aria-label={title} data-testid="final-approach-view">
      <div ref={ref} className={cn("absolute inset-y-0 right-0 left-0 overflow-hidden", className)}>
      <svg
        width={size.w}
        height={size.h}
        className="scope-notation block font-mono select-none"
        aria-hidden="true"
        onClick={(e) => {
          // Like the map: a plain click on nothing deselects, a modifier-click on nothing does nothing.
          if (!e.ctrlKey && !e.metaKey && !e.shiftKey) onSelect(null)
        }}
      >
        <defs>
          <clipPath id={clip.profile}>
            <rect x={l.left} y={l.profTop} width={l.right - l.left} height={l.profBottom - l.profTop} />
          </clipPath>
          <clipPath id={clip.plan}>
            <rect x={l.left} y={l.planTop} width={l.right - l.left} height={l.planBottom - l.planTop} />
          </clipPath>
        </defs>
        <Backdrop g={g} l={l} clipProfile={clip.profile} />
        {gaps.map((gap) => (
          <GapMark key={gap.follower.state.trackId} gap={gap} l={l} />
        ))}
        {/* Farthest first, so the aircraft nearest the threshold (and the selected one, last) draw on top. */}
        {[...traffic]
          .sort((a, b) => Number(a.state.trackId === selectedId) - Number(b.state.trackId === selectedId) || b.dtg - a.dtg)
          .map((a) => (
            <AircraftMark
              key={a.state.trackId}
              a={a}
              l={l}
              label={labels.get(a.state.trackId) ?? { side: l.ahead, lift: 0 }}
              trail={trails.get(a.state.trackId) ?? []}
              selected={a.state.trackId === selectedId}
              inSet={set.includes(a.state.trackId)}
              clip={clip}
              onPick={onPick}
            />
          ))}
        {traffic.length === 0 && (
          <text className="fill-muted-foreground text-xs" textAnchor="middle" x={(l.left + l.right) / 2} y={(l.profTop + l.profBottom) / 2}>
            No traffic within {FAP_RANGE_NM} NM
          </text>
        )}
      </svg>
      </div>

      {/* The same picture as text. Aircraft are selected from the Traffic tab, as with the map. */}
      <table className="sr-only">
        <caption>
          {title}: {sequenced.length} in the sequence, nearest the threshold first
        </caption>
        <thead>
          <tr>
            <th scope="col">Callsign</th>
            <th scope="col">To threshold</th>
            <th scope="col">Ground speed</th>
            <th scope="col">Altitude</th>
            <th scope="col">Behind the aircraft ahead</th>
          </tr>
        </thead>
        <tbody>
          {sequenced.map((a) => {
            const gap = gapByFollower.get(a.state.trackId)
            return (
              <tr key={a.state.trackId}>
                <th scope="row">{a.state.callsign}</th>
                <td>{a.dtg.toFixed(1)} NM</td>
                <td>{Math.round(a.state.speed)} kt</td>
                <td>{Math.round(a.state.altitude / 100) * 100} ft</td>
                <td>{gap ? `${gap.distanceNm.toFixed(1)} NM. ${STATUS_WORD[gap.result.status]}Required ${requiredText(gap)}` : "First"}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

interface FinalApproachEmptyProps {
  /** Why nothing can be drawn. */
  reason: "loading" | "no-sector" | "no-runway"
  onOpenLibrary: () => void
}

/** Shown in place of the view when there is no runway to draw: the thresholds come from sector files. */
export function FinalApproachEmpty({ reason, onOpenLibrary }: FinalApproachEmptyProps) {
  return (
    <div className="absolute inset-0 grid place-items-center bg-scope p-6" data-testid="final-approach-empty">
      {reason === "loading" ? (
        <p className="text-sm text-muted-foreground" role="status">
          Loading sector…
        </p>
      ) : (
        <div className="max-w-sm space-y-2 text-center">
          <p className="text-sm font-medium">{reason === "no-sector" ? "No sector attached" : "No runway to show"}</p>
          <p className="text-xs text-muted-foreground">
            {reason === "no-sector"
              ? "The final approach view is drawn from the approach paths and runway thresholds of a sector package. Add the package in the library, then attach it in the Configuration tab."
              : "The attached sector has no runway at an airport with traffic in this recording."}
          </p>
          {reason === "no-sector" && (
            <Button size="sm" variant="outline" onClick={onOpenLibrary}>
              Open library
            </Button>
          )}
        </div>
      )}
    </div>
  )
}
