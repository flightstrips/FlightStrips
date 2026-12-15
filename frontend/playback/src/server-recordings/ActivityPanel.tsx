import { useEffect, useMemo, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { Session } from "@/lib/core-types"
import { formatClock, formatCount } from "@/lib/format"

const PAGE_SIZE = 100

export function ActivityPanel({ events, time, onSeek }: {
  events: NonNullable<Session["activityEvents"]>
  time: number
  onSeek: (time: number) => void
}) {
  const [query, setQuery] = useState("")
  const [page, setPage] = useState(0)
  const [reveal, setReveal] = useState(0)
  const activeRow = useRef<HTMLLIElement | null>(null)
  useEffect(() => {
    if (reveal) activeRow.current?.scrollIntoView({ block: "nearest" })
  }, [reveal])
  const filtered = useMemo(() => {
    const text = query.trim().toLowerCase()
    return text ? events.filter((event) => `${event.callsign ?? ""} ${event.description}`.toLowerCase().includes(text)) : events
  }, [events, query])
  const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE))
  const currentPage = Math.min(page, pages - 1)
  let low = 0
  let high = filtered.length
  while (low < high) {
    const mid = (low + high) >>> 1
    if (filtered[mid].time <= time) low = mid + 1
    else high = mid
  }
  const active = low - 1
  return (
    <>
      <div className="space-y-2">
        <h2 className="text-[13.5px] font-medium">FlightStrips activity</h2>
        <Input aria-label="Search FlightStrips activity" placeholder="Callsign or activity" value={query} onChange={(event) => { setQuery(event.target.value); setPage(0) }} />
        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
          <span>{formatCount(filtered.length)} changes</span>
          <Button size="xs" variant="ghost" disabled={active < 0} onClick={() => { setPage(Math.floor(active / PAGE_SIZE)); setReveal((value) => value + 1) }}>At playhead</Button>
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {filtered.length === 0 ? <p className="py-6 text-center text-sm text-muted-foreground">{query ? "No matching activity." : "No FlightStrips activity was recorded."}</p> : (
          <ol aria-label="FlightStrips activity" className="divide-y">
            {filtered.slice(currentPage * PAGE_SIZE, (currentPage + 1) * PAGE_SIZE).map((event, index) => {
              const isActive = currentPage * PAGE_SIZE + index === active
              return (
                <li key={currentPage * PAGE_SIZE + index} ref={isActive ? activeRow : undefined}>
                  <button type="button" onClick={() => onSeek(event.time)} aria-label={`Jump to ${formatClock(event.time)}: ${event.callsign ? `${event.callsign} ` : ""}${event.description}`} aria-current={isActive ? "step" : undefined} className="flex w-full gap-3 rounded-md px-2 py-3 text-left transition-colors duration-150 hover:bg-accent aria-current:bg-accent">
                    <span className="tabular shrink-0 font-mono text-xs leading-5 text-muted-foreground">{formatClock(event.time)}</span>
                    <span className="min-w-0 text-[13px] leading-5 break-words">
                      {event.callsign && <span className="mr-1.5 font-medium">{event.callsign}</span>}{" "}{event.description}
                    </span>
                  </button>
                </li>
              )
            })}
          </ol>
        )}
      </div>
      {pages > 1 && (
        <div className="flex items-center justify-between gap-2 border-t pt-2">
          <Button size="xs" variant="ghost" disabled={currentPage === 0} onClick={() => setPage(currentPage - 1)}>Previous</Button>
          <span className="tabular text-xs text-muted-foreground">{currentPage + 1} / {pages}</span>
          <Button size="xs" variant="ghost" disabled={currentPage === pages - 1} onClick={() => setPage(currentPage + 1)}>Next</Button>
        </div>
      )}
    </>
  )
}
