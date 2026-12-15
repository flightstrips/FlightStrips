import { RotateCcw } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { RunwayOverride, RunwayUsePeriod, SectorPackage } from "@/sector/types"
import { formatClock } from "@/lib/format"
import { runwayAt } from "@/lib/sector-api"

const SOURCE_LABEL = { detected: "Detected", "rwy-file": ".rwy", manual: "Manual" } as const
const NONE = "__none"

/** Where the runway in use at `time` comes from, for the badge. */
export function runwaySource(
  sector: SectorPackage,
  periods: RunwayUsePeriod[],
  overrides: RunwayOverride[],
  airport: string,
  departure: boolean,
  time: number,
  runway: string | undefined,
): "detected" | "rwy-file" | "manual" | undefined {
  if (overrides.some((o) => o.airport === airport && o.departure === departure)) return "manual"
  if (!runway) return undefined
  const mine = periods.filter((p) => p.airport === airport && p.departure === departure && p.runway === runway)
  const hit = mine.find((p) => time >= p.from && time <= p.to) ?? mine[0]
  if (hit) return hit.source
  if (sector.activeRunways.some((r) => r.airport === airport && r.departure === departure && r.runway === runway)) return "rwy-file"
  return "detected"
}

interface DirRowProps {
  airport: string
  departure: boolean
  runway: string | undefined
  source: "detected" | "rwy-file" | "manual" | undefined
  choices: string[]
  overridden: boolean
  onOverride: (runway: string) => void
  onReset: () => void
}

function DirRow({ airport, departure, runway, source, choices, overridden, onOverride, onReset }: DirRowProps) {
  const dir = departure ? "Departure" : "Arrival"
  const options = runway && !choices.includes(runway) ? [runway, ...choices] : choices
  return (
    <div className="flex items-center gap-2">
      <span className="w-[4.5rem] shrink-0 text-xs text-muted-foreground">{dir}</span>
      <Select value={runway ?? NONE} onValueChange={(v) => v !== NONE && onOverride(v)}>
        <SelectTrigger size="sm" className="w-24 font-mono" aria-label={`${dir} runway for ${airport}`}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {runway === undefined && (
            <SelectItem value={NONE} disabled>
              No runway in use
            </SelectItem>
          )}
          {options.map((r) => (
            <SelectItem key={r} value={r} className="font-mono">
              {r}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {source ? (
        <Badge variant={source === "manual" ? "default" : "secondary"}>{SOURCE_LABEL[source]}</Badge>
      ) : (
        <Badge variant="outline">Unknown</Badge>
      )}
      {overridden && (
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="ghost" size="icon-sm" aria-label={`Reset ${dir.toLowerCase()} runway for ${airport} to detected`} onClick={onReset}>
              <RotateCcw />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Reset to detected</TooltipContent>
        </Tooltip>
      )}
    </div>
  )
}

/** What the airport cards need to show and override the runways in use. */
export interface RunwayControls {
  sector: SectorPackage
  periods: RunwayUsePeriod[]
  overrides: RunwayOverride[]
  /** Current playback time (log clock seconds). */
  time: number
  onOverride: (airport: string, departure: boolean, runway: string) => void
  onReset: (airport: string, departure: boolean) => void
}

/** Runways in use for one airport: departure and arrival with override, source and the detected timeline. */
export function AirportRunways({ airport, choices, c }: { airport: string; choices: string[]; c: RunwayControls }) {
  const { sector, periods, overrides, time, onOverride, onReset } = c
  const mine = periods.filter((p) => p.airport === airport).sort((a, b) => a.from - b.from || Number(b.departure) - Number(a.departure))
  return (
    <section aria-label={`${airport} runways in use`} className="space-y-1.5">
      <h4 className="text-xs font-[550]">Runways in use</h4>
      {[true, false].map((departure) => {
        const override = overrides.find((o) => o.airport === airport && o.departure === departure)
        const runway = runwayAt(periods, airport, departure, time, overrides, sector.activeRunways)
        return (
          <DirRow
            key={String(departure)}
            airport={airport}
            departure={departure}
            runway={runway}
            source={runwaySource(sector, periods, overrides, airport, departure, time, runway)}
            choices={choices}
            overridden={!!override}
            onOverride={(r) => onOverride(airport, departure, r)}
            onReset={() => onReset(airport, departure)}
          />
        )
      })}
      <details>
        <summary className="cursor-pointer text-xs text-muted-foreground">Timeline ({mine.length})</summary>
        {mine.length === 0 ? (
          <p className="pt-1 text-xs text-muted-foreground">No movements detected for this airport.</p>
        ) : (
          <ul className="tabular space-y-0.5 pt-1 text-xs">
            {mine.map((p, i) => (
              <li key={i} className="flex flex-wrap items-center gap-x-2">
                <span className="font-mono">
                  {formatClock(p.from)}–{formatClock(p.to)}
                </span>
                <span>
                  {p.departure ? "Dep" : "Arr"} <span className="font-mono">{p.runway}</span>
                </span>
                <span className="text-muted-foreground">
                  {SOURCE_LABEL[p.source]}
                  {p.movements ? ` · ${p.movements} movement${p.movements === 1 ? "" : "s"}` : ""}
                </span>
              </li>
            ))}
          </ul>
        )}
      </details>
    </section>
  )
}
