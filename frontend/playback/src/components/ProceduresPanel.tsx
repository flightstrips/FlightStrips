import { useId, useState } from "react"
import { ChevronRight, Filter } from "lucide-react"
import { Button } from "@/components/ui/button"
import { AirportRunways, type RunwayControls } from "@/components/RunwaysPanel"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import type { AirportProcedures, ProceduresPanelModel } from "@/hooks/use-procedure-display"
import { RUNWAY_IN_USE, toggleIdsFilter, toggleProcedureFilter } from "@/lib/procedure-panel"
import type { Procedure } from "@/sector/types"
import { formatCount } from "@/lib/format"

const KIND_LABEL = { SID: "SIDs", STAR: "STARs" } as const

function Group({ kind, m, airport, rows }: { kind: "SID" | "STAR"; m: ProceduresPanelModel; airport: string; rows: Procedure[] }) {
  const { prefs, filter, onChange, onFilterChange, counts } = m
  const idKey = kind === "SID" ? "sidIds" : "starIds"
  const filtered = filter[idKey] ?? []
  const shownIds = rows.filter((p) => !prefs.hidden.has(p.id)).map((p) => p.id)
  const linked = prefs.linkFilter
  const groupFiltered = shownIds.length > 0 && shownIds.every((id) => filtered.includes(id))
  const setHidden = (ids: string[], hide: boolean) => {
    const next = new Set(prefs.hidden)
    for (const id of ids) {
      if (hide) next.add(id)
      else next.delete(id)
    }
    onChange({ hiddenIds: [...next] })
  }
  return (
    <section aria-label={`${airport} ${KIND_LABEL[kind]}`} className="space-y-1">
      <div className="flex flex-wrap items-center justify-between gap-1">
        <h4 className="text-xs font-[550]">
          {KIND_LABEL[kind]} <span className="tabular font-normal text-muted-foreground">({rows.length})</span>
        </h4>
        <div className="flex items-center gap-1">
          <Button size="xs" variant="ghost" disabled={rows.length === 0} onClick={() => setHidden(rows.map((p) => p.id), false)}>
            Show all
          </Button>
          <Button size="xs" variant="ghost" disabled={rows.length === 0} onClick={() => setHidden(rows.map((p) => p.id), true)}>
            Hide all
          </Button>
          <Button
            size="xs"
            variant={groupFiltered ? "soft" : "outline"}
            aria-pressed={groupFiltered}
            disabled={linked || shownIds.length === 0}
            onClick={() => onFilterChange(toggleIdsFilter(filter, kind, shownIds))}
          >
            <Filter /> Filter to shown {KIND_LABEL[kind]}
          </Button>
        </div>
      </div>
      {rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">No {KIND_LABEL[kind]} for this runway.</p>
      ) : (
        <ul className="space-y-0.5">
          {rows.map((p) => {
            const on = filtered.includes(p.id)
            const n = counts.get(p.id) ?? 0
            return (
              <li key={p.id} className="flex items-center gap-2 rounded-md px-1.5 py-0.5 hover:bg-accent hover:[--muted-foreground:var(--ink-2)]">
                <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--blue)]"
                    checked={!prefs.hidden.has(p.id)}
                    onChange={() => setHidden([p.id], !prefs.hidden.has(p.id))}
                    aria-label={`Show ${kind} ${p.name} ${p.runway} on map`}
                  />
                  <span className="min-w-0 flex-1 truncate font-mono text-xs">{p.name}</span>
                  <span className="font-mono text-xs text-muted-foreground">{p.runway}</span>
                  <span className="tabular w-8 text-right text-xs text-muted-foreground" title="Aircraft assigned in this session">
                    {formatCount(n)}
                  </span>
                </label>
                <Button
                  size="icon-xs"
                  variant={on ? "soft" : "ghost"}
                  className="rounded-sm"
                  aria-pressed={on}
                  disabled={linked}
                  title="Filter traffic to this procedure"
                  aria-label={`Filter traffic to this procedure: ${kind} ${p.name} ${p.runway}`}
                  onClick={() => onFilterChange(toggleProcedureFilter(filter, p))}
                >
                  <Filter />
                </Button>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

function InUse({ dir, runway }: { dir: string; runway: string | undefined }) {
  return (
    <span className="whitespace-nowrap">
      <span className="text-muted-foreground">{dir}</span> <span className={runway ? "font-mono text-foreground" : "text-ink-off"}>{runway ?? "–"}</span>
    </span>
  )
}

function AirportSection({ m, a, runways, defaultOpen }: { m: ProceduresPanelModel; a: AirportProcedures; runways?: RunwayControls; defaultOpen: boolean }) {
  const { prefs, onChange } = m
  const [open, setOpen] = useState(defaultOpen)
  const id = useId()
  const sids = a.procedures.filter((p) => p.kind === "SID")
  const stars = a.procedures.filter((p) => p.kind === "STAR")
  const inUseLabel = [a.inUse.departure && `dep ${a.inUse.departure}`, a.inUse.arrival && `arr ${a.inUse.arrival}`].filter(Boolean).join(", ")
  const setAirportOn = (on: boolean) => {
    const rest = [...prefs.disabled].filter((x) => x !== a.airport)
    onChange({ disabledAirports: on ? rest : [...rest, a.airport] })
  }
  const setRunway = (runway: string) => onChange({ runways: { ...Object.fromEntries(prefs.runways), [a.airport]: runway } })
  const showProcedures = prefs.enabled && a.enabled
  return (
    <section aria-label={`${a.airport} procedures`} className="rounded-lg border bg-card">
      <div className="flex items-center gap-1.5 py-1 pr-2 pl-1">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={`${id}-body`}
          aria-label={`${open ? "Collapse" : "Expand"} ${a.airport}`}
          onClick={() => setOpen(!open)}
          className="flex min-w-0 flex-1 items-center gap-1.5 rounded-md py-1 pr-1 pl-0.5 text-left transition-colors duration-150 hover:bg-accent"
        >
          <ChevronRight className={`size-4 shrink-0 text-muted-foreground transition-transform ${open ? "rotate-90" : ""}`} aria-hidden="true" />
          <span className="font-mono text-sm font-medium">{a.airport}</span>
          <span className="tabular ml-auto flex min-w-0 gap-2 truncate text-xs" data-testid={`in-use-summary-${a.airport}`}>
            <InUse dir="Dep" runway={a.inUse.departure} />
            <InUse dir="Arr" runway={a.inUse.arrival} />
          </span>
        </button>
        {prefs.enabled && (
          <Switch checked={a.enabled} onCheckedChange={setAirportOn} aria-label={`${a.airport} procedures on map`} title="Procedures on map" />
        )}
      </div>
      {open && (
        <div id={`${id}-body`} className="space-y-3 border-t px-3 pt-2 pb-3">
          {runways && <AirportRunways airport={a.airport} choices={a.runways} c={runways} />}
          {prefs.enabled && (
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                <h4 className="text-xs font-[550]">Procedures</h4>
                <Select value={a.runway} onValueChange={setRunway} disabled={!a.enabled}>
                  <SelectTrigger size="sm" className="w-28 font-mono" aria-label={`${a.airport} runway`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={RUNWAY_IN_USE}>In use</SelectItem>
                    {a.runways.map((r) => (
                      <SelectItem key={r} value={r} className="font-mono">
                        {r}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              {!a.enabled ? (
                <p className="text-xs text-muted-foreground">Hidden on the map. Switch {a.airport} on to list its SIDs and STARs.</p>
              ) : (
                <>
                  {a.runway === RUNWAY_IN_USE && (
                    <p className="text-xs text-muted-foreground" data-testid={`in-use-note-${a.airport}`}>
                      {inUseLabel ? `Showing procedures for the runway in use: ${inUseLabel}.` : "No runway in use at this time; showing all active runways."}
                    </p>
                  )}
                  {prefs.sids && <Group kind="SID" m={m} airport={a.airport} rows={sids} />}
                  {prefs.stars && <Group kind="STAR" m={m} airport={a.airport} rows={stars} />}
                </>
              )}
            </div>
          )}
          {!showProcedures && !runways && <p className="text-xs text-muted-foreground">Procedures are hidden on the map.</p>}
        </div>
      )}
    </section>
  )
}

/**
 * The Configuration tab below the sector picker: map-wide procedure switches, then one collapsible card per active
 * airport holding its runways in use and its SIDs and STARs.
 */
export function ProceduresPanel({ model, runways }: { model: ProceduresPanelModel | undefined; runways?: RunwayControls }) {
  const id = useId()
  if (!model) {
    return (
      <section aria-label="Procedures" className="space-y-1">
        <h3 className="text-[12.5px] font-[450] text-muted-foreground">Airports</h3>
        <p className="text-xs text-muted-foreground">Attach a sector with SIDs and STARs to set runways and show procedures.</p>
      </section>
    )
  }
  const { prefs, airports, onChange } = model
  if (airports.length === 0) {
    return (
      <section aria-label="Procedures" className="space-y-1">
        <h3 className="text-[12.5px] font-[450] text-muted-foreground">Airports</h3>
        <p className="text-xs text-muted-foreground">No active runways detected in this recording</p>
      </section>
    )
  }
  return (
    <section aria-label="Procedures" className="space-y-4">
      <div className="space-y-2">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-[12.5px] font-[450] text-muted-foreground">Procedures on map</h3>
          <div className="flex items-center gap-2">
            <Label htmlFor={`${id}-on`} className="text-xs">
              Show on map
            </Label>
            <Switch id={`${id}-on`} checked={prefs.enabled} onCheckedChange={(on) => onChange({ enabled: on, enabledSet: true })} />
          </div>
        </div>
        {prefs.enabled && (
          <div className="space-y-2.5 rounded-xl border bg-card p-3">
            <div className="flex gap-4">
              {(["sids", "stars"] as const).map((k) => (
                <div key={k} className="flex items-center gap-2">
                  <Switch id={`${id}-${k}`} checked={prefs[k]} onCheckedChange={(on) => onChange({ [k]: on })} />
                  <Label htmlFor={`${id}-${k}`} className="text-xs">
                    {k === "sids" ? "SIDs" : "STARs"}
                  </Label>
                </div>
              ))}
            </div>
            {!prefs.sids && !prefs.stars && <p className="text-xs text-muted-foreground">Turn on SIDs and/or STARs to list procedures.</p>}
            <div className="flex items-center justify-between gap-2 border-t pt-2">
              <Label htmlFor={`${id}-link`} className="text-xs">
                Only show traffic on visible procedures
              </Label>
              <Switch id={`${id}-link`} checked={prefs.linkFilter} onCheckedChange={(on) => onChange({ linkFilter: on })} />
            </div>
            <p className="text-xs text-muted-foreground">
              SIDs are solid warm lines, STARs dashed cool lines. A selected aircraft&apos;s own procedure is always drawn.
              {prefs.linkFilter && " The traffic filter follows the checked procedures; per-procedure filter buttons are off while linked."}
            </p>
          </div>
        )}
      </div>

      <div className="space-y-2">
        <h3 className="text-[12.5px] font-[450] text-muted-foreground">
          Airports <span className="tabular">({airports.length})</span>
        </h3>
        <div className="space-y-1.5">
          {airports.map((a, i) => (
            <AirportSection key={a.airport} m={model} a={a} runways={runways} defaultOpen={i === 0} />
          ))}
        </div>
      </div>
    </section>
  )
}
