import { useMemo, useState } from "react"
import { ExternalLink, Plane, UnfoldHorizontal, X } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useAircraftPhoto, useAirline, useAirport, type AirportView } from "@/hooks/use-aircraft-media"
import {
  computeProgress,
  detectTrackMovements,
  flightId,
  formatHm,
  formatSpan,
  nearestDay,
  parseHhmm,
  registrationOf,
  type Progress,
  type TrackMovementTimes,
} from "@/lib/aircraft-info"
import { airlineLogoUrl, shortAirportName } from "@/lib/aircraft-data"
import type { AircraftState, AircraftTrack } from "@/lib/core-types"
import { formatHeading, formatSpeed } from "@/lib/format"
import { formatLevel } from "@/lib/level"
import { useLevelSettings } from "@/hooks/use-level-settings"
import type { SectorPackage } from "@/sector/types"
import { cn } from "@/lib/utils"

export interface AircraftCardProps {
  track: AircraftTrack
  /** null when the aircraft has no report at the current playback time */
  state: AircraftState | null
  /** Playback time (log clock seconds). */
  time: number
  /** Detected takeoff/landing from the attached sector (preferred over the track heuristic). */
  movements?: { takeoff?: { time: number }; landing?: { time: number } }
  sector?: SectorPackage
  /** "Load aircraft photos and airline logos" setting. Off = no external requests. */
  loadMedia: boolean
  compact?: boolean
  onClose: () => void
  /** Separation selection: shown as an Add / Remove button (touch and no-keyboard access). */
  inSeparation?: boolean
  onToggleSeparation?: () => void
}

const DASH = "—"

function nm(v: number | undefined): string {
  return v === undefined ? DASH : `${Math.round(v).toLocaleString("en-US")} NM`
}

function eetSeconds(v: string | undefined): number | undefined {
  const m = /^(\d{2})(\d{2})$/.exec(v ?? "")
  return m ? Number(m[1]) * 3600 + Number(m[2]) * 60 : undefined
}

function Initials({ text }: { text: string }) {
  return (
    <span className="font-mono text-sm font-[550] text-muted-foreground" aria-hidden="true">
      {text}
    </span>
  )
}

function AirlineLogo({ iata, name, initials, enabled }: { iata?: string; name?: string; initials: string; enabled: boolean }) {
  const [failed, setFailed] = useState<string | null>(null)
  const show = enabled && iata && failed !== iata
  return (
    <div className="flex size-10 shrink-0 items-center justify-center overflow-hidden rounded-[9px] border bg-muted" data-testid="airline-logo">
      {show ? (
        <img
          src={airlineLogoUrl(iata)}
          alt={`${name ?? iata} logo`}
          width={40}
          height={40}
          referrerPolicy="no-referrer"
          className="size-full object-contain"
          onError={() => setFailed(iata)}
        />
      ) : (
        <Initials text={initials} />
      )}
    </div>
  )
}

function PhotoStrip({ registration, type, enabled, compact }: { registration?: string; type?: string; enabled: boolean; compact?: boolean }) {
  const photo = useAircraftPhoto(registration, enabled)
  const [broken, setBroken] = useState<string | null>(null)
  const height = compact ? "h-24" : "h-40"
  if (photo.status === "idle") return null
  if (photo.status === "loading") return <Skeleton className={cn("w-full rounded-none", height)} aria-label="Loading aircraft photo" role="img" />
  if (photo.status === "none" || broken === photo.photo.src) {
    return (
      <div className="flex h-14 items-center justify-center gap-2 bg-muted text-muted-foreground" data-testid="photo-placeholder">
        <Plane className="size-5" aria-hidden="true" />
        <span className="font-mono text-sm">{type ?? registration}</span>
      </div>
    )
  }
  const { photo: p } = photo
  return (
    <figure className={cn("relative w-full overflow-hidden bg-muted", height)}>
      <img
        src={p.src}
        alt={`${p.registration}${type ? `, ${type}` : ""}`}
        referrerPolicy="no-referrer"
        className="size-full object-cover"
        onError={() => setBroken(p.src)}
      />
      <figcaption className="absolute inset-x-0 bottom-0 flex items-center justify-between gap-2 bg-black/70 px-2 py-1 text-xs text-white">
        <span className="truncate">© {p.photographer}</span>
        <a
          href={p.link}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex shrink-0 items-center gap-1 rounded-sm underline underline-offset-2 hover:text-white focus-visible:outline-white"
          aria-label={`Photo by ${p.photographer} on Planespotters (opens in a new tab)`}
        >
          Planespotters <ExternalLink className="size-3" aria-hidden="true" />
        </a>
      </figcaption>
    </figure>
  )
}

function AirportTile({ code, airport, label }: { code?: string; airport: AirportView; label: string }) {
  return (
    <div className="flex min-w-0 flex-1 flex-col items-center gap-1 rounded-xl bg-muted px-2 py-2.5 text-center" role="group" aria-label={`${label} ${code ?? "unknown"}`}>
      <span className="tabular font-mono text-2xl leading-none font-[550]" data-testid={`${label.toLowerCase()}-icao`}>
        {code ?? DASH}
      </span>
      <span className="line-clamp-2 min-h-[2lh] text-xs leading-tight text-muted-foreground">{airport.name ? shortAirportName(airport.name) : ""}</span>
    </div>
  )
}

function TimeRow({ label, value }: { label: string; value: string | undefined }) {
  return (
    <div className="flex items-baseline justify-between gap-2 border-t px-2.5 py-1">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="tabular font-mono text-sm">{value ?? DASH}</dd>
    </div>
  )
}

function ProgressBar({ p }: { p: Progress }) {
  if (p.fraction === undefined) return null
  const pct = Math.round(p.fraction * 100)
  const left = p.phase === "ground" ? nm(0) : p.sinceTakeoff !== undefined ? `${nm(p.flownNm)}, ${formatSpan(p.sinceTakeoff)} ago` : nm(p.flownNm)
  const right =
    p.phase === "landed"
      ? `Landed ${formatSpan(p.sinceLanding ?? 0)} ago`
      : p.untilArrival !== undefined
        ? `${nm(p.remainingNm)}, in ${formatSpan(p.untilArrival)}`
        : nm(p.remainingNm)
  return (
    <div className="px-1" data-testid="flight-progress">
      <div
        role="progressbar"
        aria-label="Flight progress"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
        aria-valuetext={`${left} flown, ${right} to go`}
        className="relative my-2 h-1.5 rounded-full bg-chip"
      >
        <div className="h-full rounded-full bg-live" style={{ width: `${pct}%` }} />
        <Plane
          className="absolute top-1/2 size-4 -translate-x-1/2 -translate-y-1/2 rotate-45 fill-live text-live"
          style={{ left: `${pct}%` }}
          aria-hidden="true"
        />
      </div>
      <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span className="tabular font-mono">{left}</span>
        <span className="tabular font-mono text-right">{right}</span>
      </div>
    </div>
  )
}

function Metric({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="tabular truncate font-mono text-sm" title={value}>
        {value}
      </dd>
    </div>
  )
}

export function AircraftCard({ track, state, time, movements, sector, loadMedia, compact, onClose, inSeparation, onToggleSeparation }: AircraftCardProps) {
  const levelSettings = useLevelSettings()
  const plan = state?.flightPlan ?? track.flightPlan
  const airline = useAirline(track.callsign)
  const dep = useAirport(plan?.departure, sector)
  const arr = useAirport(plan?.destination, sector)
  const registration = registrationOf(plan, track.callsign)
  const fid = flightId(track.callsign, airline?.iata)

  const trackMoves = useMemo<TrackMovementTimes>(() => detectTrackMovements(track.points), [track.points])
  const takeoff = movements?.takeoff?.time ?? trackMoves.takeoff
  const landing = movements?.landing?.time ?? trackMoves.landing

  const filedDepSec = parseHhmm(plan?.departureTime)
  const filedDeparture = filedDepSec === undefined ? undefined : nearestDay(filedDepSec, takeoff ?? time)
  const progress = computeProgress({
    dep: dep.lat !== undefined && dep.lon !== undefined ? { lat: dep.lat, lon: dep.lon } : undefined,
    arr: arr.lat !== undefined && arr.lon !== undefined ? { lat: arr.lat, lon: arr.lon } : undefined,
    pos: state ? { lat: state.lat, lon: state.lon } : undefined,
    groundSpeed: state?.speed,
    now: time,
    takeoff,
    landing,
    filedDeparture,
    filedEnroute: eetSeconds(plan?.enrouteTime),
  })
  const hm = (s: number | undefined) => (s === undefined ? undefined : formatHm(s))
  const arrivalActual = progress.actualArrival !== undefined
  const initials = (airline?.name ?? track.callsign).replace(/[^A-Za-z]/g, "").slice(0, 2).toUpperCase() || "—"

  return (
    <div data-testid="aircraft-card">
      <header className="flex items-start gap-2.5 p-3 pb-2">
        <AirlineLogo iata={airline?.iata || undefined} name={airline?.name} initials={initials} enabled={loadMedia} />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
            <h2 className="tabular font-mono text-xl leading-none font-[550]">{track.callsign}</h2>
            {fid && (
              <Badge variant="outline" className="font-mono" title="Flight id" data-testid="flight-id">
                {fid}
              </Badge>
            )}
            {plan?.aircraft && (
              <Badge variant="outline" className="font-mono" title="Aircraft type" data-testid="aircraft-type">
                {plan.aircraft}
              </Badge>
            )}
          </div>
          <p className="mt-1 truncate text-sm text-muted-foreground" data-testid="airline-name">
            {airline?.name || (plan ? DASH : "No flight plan filed")}
            {airline?.telephony ? ` · ${airline.telephony}` : ""}
          </p>
        </div>
        <Button variant="ghost" size="icon-sm" aria-label="Deselect aircraft" onClick={onClose}>
          <X />
        </Button>
      </header>

      <PhotoStrip registration={registration} type={plan?.aircraft} enabled={loadMedia} compact={compact} />

      <div className="space-y-2 p-3">
        <div className="relative flex gap-2">
          <AirportTile code={plan?.departure} airport={dep} label="DEP" />
          <span
            className="absolute top-1/2 left-1/2 z-10 grid size-8 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full border bg-card text-ink-2"
            aria-hidden="true"
          >
            <Plane className="size-4 rotate-45 fill-current" />
          </span>
          <AirportTile code={plan?.destination} airport={arr} label="ARR" />
        </div>

        <div className="grid grid-cols-2 gap-2">
          <dl className="overflow-hidden rounded-lg border [&>div:first-child]:border-t-0" aria-label="Departure times (UTC)">
            <TimeRow label="Filed" value={hm(filedDeparture)} />
            <TimeRow label="Actual" value={hm(progress.actualDeparture)} />
          </dl>
          <dl className="overflow-hidden rounded-lg border [&>div:first-child]:border-t-0" aria-label="Arrival times (UTC)">
            <TimeRow label="Filed" value={hm(progress.filedArrival)} />
            <TimeRow label={arrivalActual ? "Actual" : "Estimated"} value={hm(arrivalActual ? progress.actualArrival : progress.estimatedArrival)} />
          </dl>
        </div>
        <p className="-mt-1 text-center font-mono text-xs text-muted-foreground">UTC</p>

        <ProgressBar p={progress} />

        {state ? (
          <dl className="grid grid-cols-4 gap-x-3 border-t pt-2">
            <Metric label="Level" value={formatLevel(state, levelSettings)} />
            <Metric label="Speed" value={formatSpeed(state.speed)} />
            <Metric label="Heading" value={formatHeading(state.heading)} />
            <Metric label="Squawk" value={state.squawk ?? DASH} />
          </dl>
        ) : null}
        {onToggleSeparation && (
          <Button size="sm" variant="outline" className="w-full" onClick={onToggleSeparation} data-testid="card-separation-toggle">
            <UnfoldHorizontal /> {inSeparation ? "Remove from separation" : "Add to separation"}
          </Button>
        )}
      </div>
    </div>
  )
}
