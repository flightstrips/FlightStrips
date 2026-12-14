import { useMemo, useState } from "react"
import { X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { NavPoint } from "@/sector/types"
import type { AircraftState } from "@/lib/core-types"
import { addEndpoint, resolveEndpoint, rulerDistance, type DistanceRuler } from "@/lib/distance-ruler"

interface RulerPanelProps {
  ruler: DistanceRuler
  navPoints?: NavPoint[]
  states: AircraftState[]
  onChange: (value: DistanceRuler | null) => void
}

export function RulerPanel({ ruler, navPoints, states, onChange }: RulerPanelProps) {
  const [query, setQuery] = useState("")
  const prefix = query.trim().toUpperCase()
  const matches = useMemo(() => prefix && navPoints
    ? navPoints.filter((nav) => nav.name.startsWith(prefix)).sort((first, second) => first.name.length - second.name.length).slice(0, 5)
    : [], [navPoints, prefix])
  const start = resolveEndpoint(ruler.start, states)
  const end = resolveEndpoint(ruler.end, states)
  const chooseFix = (nav: NavPoint) => {
    setQuery("")
    onChange(addEndpoint(ruler, nav))
  }
  return (
    <div className="pointer-events-auto flex max-w-full flex-wrap items-center justify-center gap-2 rounded-xl border border-line-strong bg-card py-1 pr-1 pl-3 text-sm">
      <span className="tabular">
        {(ruler.start && !start) || (ruler.end && !end) ? "Aircraft not present at this time"
          : start && end ? `${start.name ?? "Point 1"} to ${end.name ?? "Point 2"}: ${rulerDistance(start, end)}`
          : start ? `${start.name ?? "Point 1"}: select a second point or aircraft`
          : "Select two points, fixes or aircraft"}
      </span>
      {ruler.end && <span className="text-xs text-muted-foreground">Drag either endpoint to move it</span>}
      {!ruler.end && !!navPoints?.length && (
        <div className="relative">
          <Input className="h-7 w-36" aria-label="Find navaid or fix" placeholder="Navaid or fix" value={query}
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape") {
                event.preventDefault()
                onChange(null)
              } else if (event.key === "Enter" && matches.length === 1) chooseFix(matches[0])
            }} />
          {prefix && (
            <div className="absolute right-0 bottom-full mb-2 w-52 rounded-lg border bg-popover p-1 text-xs text-popover-foreground">
              {!matches.length && <span className="block p-2">No matching navaid or fix</span>}
              {matches.map((nav, index) => (
                <button key={index} className="block w-full rounded-md p-2 text-left hover:bg-accent" onClick={() => chooseFix(nav)}>
                  {nav.name} {nav.kind.toUpperCase()} &middot; {nav.lat.toFixed(2)}, {nav.lon.toFixed(2)}
                </button>
              ))}
            </div>
          )}
        </div>
      )}
      <Button size="icon-sm" variant="ghost" aria-label="Clear distance ruler" onClick={() => onChange(null)}><X /></Button>
    </div>
  )
}
