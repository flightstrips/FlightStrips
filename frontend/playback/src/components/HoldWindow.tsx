import { memo, useCallback, useEffect, useRef, useState } from "react"
import { X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { levelGroups, type HoldAircraft, type HoldDefinition, type HoldSnapshot } from "@/lib/holds-api"
import { ENTRY_H, HOLD_COLUMNS, bandText, entryText, flLabel, layoutHold, ownLevelLabel, patternText, type LaidOutEntry } from "@/lib/hold-layout"
import { clampToViewport, saveHoldPosition, type WindowPos } from "@/lib/hold-positions"
import { useLevelSettings } from "@/hooks/use-level-settings"
import { useFocusReturn } from "@/hooks/use-focus-return"
import type { LevelSettings } from "@/lib/level"
import { cn } from "@/lib/utils"

export const HOLD_WINDOW_WIDTH = 480
const SCALE_W = "2.75rem"

export interface HoldWindowProps {
  fix: string
  snapshot: HoldSnapshot | undefined
  /** Used when the snapshot has no definitions (hold not active at this time). */
  fallbackDefinitions?: HoldDefinition[]
  selectedId: string | null
  onSelect: (trackId: string) => void
  onClose: () => void
  /** Called on pointer-down / focus so the layer can raise this window. */
  onRaise: () => void
  zIndex: number
  initialPos: WindowPos
}

function describe(a: HoldAircraft, settings: LevelSettings): string {
  const t = entryText(a, settings)
  const parts = [t.callsign, a.approachCleared ? "approach cleared" : `level ${t.level}`]
  if (a.vertical !== "level") parts.push(a.vertical === "descend" ? "descending" : "climbing")
  parts.push(`now ${ownLevelLabel(a, settings)}`)
  if (a.eat) parts.push(`EAT ${a.eat}`)
  if (a.conflict) parts.push("conflict: blocked levels overlap another aircraft")
  return parts.join(", ")
}

function Entry({ e, selected, onSelect }: { e: LaidOutEntry; selected: boolean; onSelect: (id: string) => void }) {
  const a = e.aircraft
  const settings = useLevelSettings()
  const t = entryText(a, settings)
  const banded = e.bandHigh !== e.bandLow
  return (
    <button
      type="button"
      data-testid={`hold-entry-${a.callsign}`}
      data-conflict={a.conflict ? "true" : undefined}
      aria-label={describe(a, settings)}
      aria-pressed={selected}
      onClick={() => onSelect(a.trackId)}
      className={cn(
        "tabular absolute inset-x-0 top-0 flex h-full items-center gap-1 px-1 text-left font-mono text-xs leading-none focus-visible:-outline-offset-2",
        a.conflict ? "text-warning" : "text-foreground",
        !banded && (a.conflict ? "border-y border-warning" : "border-y border-foreground/50"),
        selected ? "bg-primary/20 ring-1 ring-primary" : "hover:bg-accent/60",
      )}
    >
      <span className="min-w-0 flex-1 truncate font-[550]">{t.callsign}</span>
      <span className={cn("shrink-0", t.level === "APP" && "rounded-sm bg-foreground/15 px-0.5")}>{t.level}</span>
      <span className="w-2.5 shrink-0 text-center" aria-hidden="true">
        {t.arrow}
      </span>
      {t.eat && <span className="shrink-0 text-muted-foreground">{t.eat}</span>}
      {a.conflict && (
        <span className="shrink-0" aria-hidden="true">
          ⚠
        </span>
      )}
    </button>
  )
}

export const HoldWindow = memo(function HoldWindow({
  fix,
  snapshot,
  fallbackDefinitions,
  selectedId,
  onSelect,
  onClose,
  onRaise,
  zIndex,
  initialPos,
}: HoldWindowProps) {
  const levelSettings = useLevelSettings()
  const rootRef = useRef<HTMLDivElement>(null)
  useFocusReturn(rootRef, 'button[aria-label^="Holds"]')
  const [pos, setPos] = useState<WindowPos>(initialPos)
  const drag = useRef<{ dx: number; dy: number } | null>(null)
  const posRef = useRef(pos)
  posRef.current = pos

  const definitions = snapshot && snapshot.definitions.length > 0 ? snapshot.definitions : (fallbackDefinitions ?? [])
  const aircraft = snapshot?.aircraft ?? []
  const banded = definitions.filter((d) => d.minAlt !== undefined)
  const layout = layoutHold(definitions, aircraft, levelGroups)

  const clamp = useCallback((p: WindowPos): WindowPos => {
    const el = rootRef.current
    const w = el?.offsetWidth || HOLD_WINDOW_WIDTH
    // Only the title bar has to stay reachable when the window is taller than the viewport.
    const h = Math.min(el?.offsetHeight || 0, 40) || 40
    return clampToViewport(p, w, h, window.innerWidth, window.innerHeight)
  }, [])

  useEffect(() => {
    rootRef.current?.focus({ preventScroll: true })
    setPos((p) => clamp(p))
    const onResize = () => setPos((p) => clamp(p))
    window.addEventListener("resize", onResize)
    return () => window.removeEventListener("resize", onResize)
  }, [clamp])

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement).closest("button")) return
    drag.current = { dx: e.clientX - posRef.current.x, dy: e.clientY - posRef.current.y }
    e.currentTarget.setPointerCapture?.(e.pointerId)
    e.preventDefault()
  }
  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    setPos(clamp({ x: e.clientX - d.dx, y: e.clientY - d.dy }))
  }
  const endDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return
    drag.current = null
    e.currentTarget.releasePointerCapture?.(e.pointerId)
    saveHoldPosition(fix, posRef.current)
  }

  const heldCount = aircraft.filter((a) => a.column === "holding").length
  const conflicts = aircraft.filter((a) => a.conflict).length
  const title = `${fix} holding`
  const gridCols = `${SCALE_W} repeat(3, minmax(0, 1fr))`

  return (
    <div
      ref={rootRef}
      role="dialog"
      aria-modal="false"
      aria-label={title}
      tabIndex={-1}
      data-testid={`hold-window-${fix}`}
      onPointerDownCapture={onRaise}
      onFocusCapture={onRaise}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation()
          onClose()
        }
      }}
      style={{ left: pos.x, top: pos.y, width: `min(${HOLD_WINDOW_WIDTH}px, calc(100vw - 8px))`, zIndex }}
      className="pointer-events-auto fixed flex max-h-[min(80vh,720px)] flex-col overflow-hidden rounded-2xl border border-line-strong bg-card text-card-foreground"
    >
      <div
        className="flex cursor-grab touch-none items-center gap-2 border-b py-1.5 pr-2 pl-3.5 select-none active:cursor-grabbing"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
      >
        <h2 className="min-w-0 flex-1 truncate text-[13px] font-[550]">{title}</h2>
        <span className="tabular font-mono text-xs text-muted-foreground">
          {heldCount} holding · {aircraft.length} total
        </span>
        <Button variant="ghost" size="icon-xs" aria-label={`Close ${title}`} onClick={onClose}>
          <X />
        </Button>
      </div>

      <div className="scope-notation min-h-0 flex-1 overflow-y-auto overscroll-contain bg-card text-card-foreground">
        <div className="sticky top-0 z-10 grid border-b bg-card text-xs text-muted-foreground" style={{ gridTemplateColumns: gridCols }}>
          <div aria-hidden="true" />
          {HOLD_COLUMNS.map((c) => (
            <div key={c.key} className="truncate border-l px-1.5 py-1 text-center">
              {c.label}
            </div>
          ))}
        </div>

        <div className="relative grid" style={{ gridTemplateColumns: gridCols, height: layout.height }} data-testid={`hold-grid-${fix}`}>
          {/* Level grid and hold-definition shading span the full width, beneath the columns. */}
          <div className="pointer-events-none absolute inset-0" aria-hidden="true">
            {definitions.map((d) => {
              if (d.minAlt === undefined) return null
              const top = d.maxAlt !== undefined ? layout.yAtFeet(d.maxAlt) : 0
              return (
                <div
                  key={d.id}
                  data-testid="hold-band-shade"
                  className="absolute inset-x-0 bg-primary/10"
                  style={{ top, height: Math.max(2, layout.yAtFeet(d.minAlt) - top) }}
                />
              )
            })}
            {layout.levels.map((l) => (
              <div key={l} className="absolute inset-x-0 border-t border-border/60" style={{ top: layout.topOf(l) }} />
            ))}
          </div>

          <div className="relative" role="presentation">
            {layout.levels.map((l) => (
              <div
                key={l}
                data-testid={`level-${flLabel(l)}`}
                className="tabular absolute inset-x-0 pt-0.5 pr-1.5 text-right font-mono text-xs text-muted-foreground"
                style={{ top: layout.topOf(l), height: layout.rowHeight.get(l) }}
              >
                {flLabel(l, levelSettings)}
              </div>
            ))}
          </div>

          {HOLD_COLUMNS.map((c) => (
            <div key={c.key} className="relative border-l border-border/60" role="group" aria-label={c.label} data-testid={`hold-col-${c.key}`}>
              {layout.columns[c.key]
                .filter((e) => e.bandHigh !== e.bandLow)
                .map((e) => (
                  <div
                    key={`band-${e.aircraft.trackId}`}
                    data-testid={`hold-band-${e.aircraft.callsign}`}
                    data-conflict={e.aircraft.conflict ? "true" : undefined}
                    aria-hidden="true"
                    className={cn(
                      "pointer-events-none absolute border-2",
                      e.aircraft.conflict ? "border-warning bg-warning/15" : "border-primary bg-primary/5",
                    )}
                    style={{
                      top: layout.topOf(e.bandHigh) + 1,
                      height: Math.max(ENTRY_H - 2, layout.bottomOf(e.bandLow) - layout.topOf(e.bandHigh) - 2),
                      left: 1 + e.stack * 2,
                      right: 1 + e.stack * 2,
                    }}
                  />
                ))}
              {layout.columns[c.key].map((e) => (
                <div
                  key={e.aircraft.trackId}
                  className="absolute inset-x-0"
                  data-testid={`hold-slot-${e.aircraft.callsign}`}
                  data-level={flLabel(e.level)}
                  data-stack={e.stack}
                  style={{ top: layout.topOf(e.level) + e.stack * ENTRY_H, height: ENTRY_H }}
                >
                  <Entry e={e} selected={e.aircraft.trackId === selectedId} onSelect={onSelect} />
                </div>
              ))}
            </div>
          ))}
        </div>
      </div>

      <div className="space-y-0.5 border-t px-3.5 py-2 text-xs text-muted-foreground">
        {aircraft.length === 0 && <p>No aircraft in this hold at this time.</p>}
        <p className="tabular">
          {banded.length > 0 ? (
            <>
              Hold levels{" "}
              {banded.map((d, i) => (
                <span key={d.id}>
                  {i > 0 && ", "}
                  <span className="font-mono">{bandText(d)}</span>
                </span>
              ))}{" "}
              ft
            </>
          ) : definitions.length > 0 ? (
            <>
              Inbound{" "}
              {definitions.map((d, i) => (
                <span key={d.id}>
                  {i > 0 && ", "}
                  <span className="font-mono">{patternText(d)}</span>
                </span>
              ))}
            </>
          ) : (
            "No hold definition (attach a sector with holds for level bands)"
          )}
        </p>
        {conflicts > 0 && <p className="text-warning">{conflicts} with overlapping blocked levels.</p>}
      </div>
    </div>
  )
})
