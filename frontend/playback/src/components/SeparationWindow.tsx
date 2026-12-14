import { memo, useCallback, useEffect, useRef, useState } from "react"
import { Info, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { clampToViewport, loadHoldPosition, saveHoldPosition, type WindowPos } from "@/lib/hold-positions"
import { formatDuration } from "@/lib/format"
import type { LiveSeparation, ManualPair } from "@/lib/separation-live"
import { horizontalRuleLabel, verticalRuleLabel } from "@/lib/separation-format"
import { cn } from "@/lib/utils"
import { useFocusReturn } from "@/hooks/use-focus-return"
import type { SepStatus } from "@/separation/types"

export const SEPARATION_WINDOW_WIDTH = 560
const POSITION_KEY = "separation"

export interface SeparationWindowProps {
  live: LiveSeparation
  onRemove: (trackId: string) => void
  onClear: () => void
  onClose: () => void
  /** Click on a callsign selects that aircraft. */
  onSelect?: (trackId: string) => void
  /** Bumped when the window is opened from its menu button: moves focus into it. 0 / unchanged = leave focus alone. */
  focusToken?: number
  /** Adds the currently selected aircraft to the set; undefined when none is selected or it is already in. */
  onAddSelected?: () => void
  /** One-step undo of an event click that replaced the manual set. */
  onRestorePrevious?: () => void
  /** Set members not in the current traffic (listed, not evaluated). */
  absent?: { id: string; callsign: string }[]
}

const STATUS_TEXT: Record<SepStatus, string> = { ok: "OK", close: "Close", infringement: "Infringement" }
const STATUS_CLASS: Record<SepStatus, string> = { ok: "text-ok", close: "text-warning", infringement: "text-destructive" }

function defaultPos(): WindowPos {
  const vw = typeof window === "undefined" ? 1280 : window.innerWidth
  return { x: Math.max(8, vw - SEPARATION_WINDOW_WIDTH - 72), y: 72 }
}

function cpaText(p: ManualPair): { text: string; infringing: boolean } | null {
  const c = p.cpa
  if (!c) return null
  if (c.inSeconds <= 0) return { text: "Diverging", infringing: false }
  const text = `CPA ${c.distanceNm.toFixed(1)} NM in ${formatDuration(c.inSeconds)}, ${Math.round(c.verticalFt / 100) * 100} ft`
  return { text, infringing: c.infringement }
}

const PairRow = memo(function PairRow({ p }: { p: ManualPair }) {
  const r = p.result
  const cpa = cpaText(p)
  const name = `${p.callsignA} and ${p.callsignB}`
  return (
    <tr data-testid={`sep-pair-${p.key}`} className="border-b align-top last:border-b-0">
      <th scope="row" className="px-3 py-2 text-left font-mono text-xs font-medium text-foreground">
        {p.callsignA}
        <span className="px-1 font-normal text-muted-foreground" aria-hidden="true">
          –
        </span>
        <span className="sr-only"> and </span>
        {p.callsignB}
      </th>
      {r ? (
        <>
          <td className="tabular px-3 py-2 font-mono text-xs" data-testid="sep-now">
            {r.distanceNm.toFixed(1)} NM / {Math.round(r.verticalFt)} ft
          </td>
          <td className="tabular px-3 py-2 font-mono text-xs text-muted-foreground" data-testid="sep-required">
            {horizontalRuleLabel({ horizontalRule: r.horizontalRule, requiredHorizontalNm: r.requiredHorizontalNm, wake: r.wake, finalRunway: r.finalRunway })} /{" "}
            {verticalRuleLabel(r.verticalRule, r.requiredVerticalFt)}
          </td>
          <td className="px-3 py-2 text-xs">
            <span className={cn("inline-flex items-center gap-1 font-[550]", STATUS_CLASS[r.status])} data-testid="sep-status" data-status={r.status}>
              {STATUS_TEXT[r.status]}
              {r.assumed && (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <button
                      type="button"
                      aria-label={`Assumptions for ${name}: ${r.assumptions.join("; ")}`}
                      className="rounded-sm text-muted-foreground"
                    >
                      <Info className="size-3" aria-hidden="true" />
                    </button>
                  </TooltipTrigger>
                  <TooltipContent side="top" className="max-w-64">
                    <ul>
                      {r.assumptions.map((a) => (
                        <li key={a}>{a}</li>
                      ))}
                    </ul>
                  </TooltipContent>
                </Tooltip>
              )}
            </span>
          </td>
          <td className="tabular px-3 py-2 font-mono text-xs" data-testid="sep-cpa">
            {cpa && (
              <span className={cn(cpa.infringing && "text-destructive")}>
                {cpa.text}
                {cpa.infringing && <span className="font-[550]"> infringement</span>}
              </span>
            )}
          </td>
        </>
      ) : (
        <td colSpan={4} className="px-3 py-2 text-xs text-muted-foreground" data-testid="sep-ground">
          Not airborne
        </td>
      )}
    </tr>
  )
})

/** Manual-mode window: every pair of the separation selection with distance, minima, status and CPA. */
export const SeparationWindow = memo(function SeparationWindow({ live, onRemove, onClear, onClose, onSelect, focusToken = 0, onAddSelected, onRestorePrevious, absent = [] }: SeparationWindowProps) {
  const rootRef = useRef<HTMLDivElement>(null)
  useFocusReturn(rootRef, 'button[aria-label^="Separation"]')
  const [pos, setPos] = useState<WindowPos>(() => loadHoldPosition(POSITION_KEY) ?? defaultPos())
  const drag = useRef<{ dx: number; dy: number } | null>(null)
  const posRef = useRef(pos)
  posRef.current = pos

  const clamp = useCallback((p: WindowPos): WindowPos => {
    const el = rootRef.current
    const w = el?.offsetWidth || SEPARATION_WINDOW_WIDTH
    const h = Math.min(el?.offsetHeight || 0, 40) || 40
    return clampToViewport(p, w, h, window.innerWidth, window.innerHeight)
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
    saveHoldPosition(POSITION_KEY, posRef.current)
  }

  const infringing = live.manual.filter((p) => p.result?.status === "infringement").length

  return (
    <div
      ref={rootRef}
      role="dialog"
      aria-modal="false"
      aria-label="Separation"
      tabIndex={-1}
      data-global-hotkeys="true"
      data-testid="separation-window"
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation()
          onClear()
        }
      }}
      style={{ left: pos.x, top: pos.y, width: `min(${SEPARATION_WINDOW_WIDTH}px, calc(100vw - 8px))` }}
      className="pointer-events-auto fixed z-30 flex max-h-[min(80vh,720px)] flex-col overflow-hidden rounded-2xl border border-line-strong bg-card text-card-foreground"
    >
      <div
        className="flex cursor-grab touch-none items-center gap-2 border-b py-1.5 pr-2 pl-3.5 select-none active:cursor-grabbing"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
      >
        <h2 className="min-w-0 flex-1 truncate text-[13px] font-[550]">Separation</h2>
        <span className="tabular font-mono text-xs text-muted-foreground" aria-live="polite">
          {live.members.length} aircraft{infringing > 0 ? ` · ${infringing} infringing` : ""}
        </span>
        <Button variant="ghost" size="icon-xs" aria-label="Close Separation" onClick={onClose}>
          <X />
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-1 border-b px-3 py-2" role="group" aria-label="Selected aircraft">
        {live.members.map((m) => (
          <span key={m.id} className="inline-flex h-6 items-center gap-0.5 rounded-full bg-chip pr-0.5 pl-2.5 font-mono text-xs text-foreground">
            <button
              type="button"
              className="hover:underline"
              onClick={() => onSelect?.(m.id)}
            >
              {m.callsign}
            </button>
            <Button variant="ghost" size="icon-xs" className="size-5 rounded-full" aria-label={`Remove ${m.callsign}`} onClick={() => onRemove(m.id)}>
              <X />
            </Button>
          </span>
        ))}
        {absent.map((m) => (
          <span key={m.id} className="inline-flex h-6 items-center gap-0.5 rounded-full border border-dashed border-line-strong pr-0.5 pl-2.5 font-mono text-xs text-muted-foreground">
            {m.callsign} (not in traffic)
            <Button variant="ghost" size="icon-xs" className="size-5 rounded-full" aria-label={`Remove ${m.callsign}`} onClick={() => onRemove(m.id)}>
              <X />
            </Button>
          </span>
        ))}
        <span className="ml-auto flex items-center gap-1">
          {onRestorePrevious && (
            <Button variant="outline" size="xs" onClick={onRestorePrevious}>
              Restore previous selection
            </Button>
          )}
          {onAddSelected && (
            <Button variant="outline" size="xs" onClick={onAddSelected}>
              Add selected aircraft
            </Button>
          )}
          <Button variant="outline" size="xs" onClick={onClear} disabled={live.members.length === 0 && absent.length === 0}>
            Clear
          </Button>
        </span>
      </div>

      <div className="min-h-0 flex-1 overflow-auto overscroll-contain">
        {live.manual.length === 0 ? (
          <p className="px-3.5 py-3 text-xs text-muted-foreground">Select two or more aircraft.</p>
        ) : (
          <table className="w-full border-collapse text-left">
            <thead className="sticky top-0 z-10 bg-card text-[12.5px] text-muted-foreground">
              <tr className="border-b">
                <th scope="col" className="px-3 py-1.5 font-[450]">Pair</th>
                <th scope="col" className="px-3 py-1.5 font-[450]">Now</th>
                <th scope="col" className="px-3 py-1.5 font-[450]">Required</th>
                <th scope="col" className="px-3 py-1.5 font-[450]">Status</th>
                <th scope="col" className="px-3 py-1.5 font-[450]">Next 5 min</th>
              </tr>
            </thead>
            <tbody>
              {live.manual.map((p) => (
                <PairRow key={p.key} p={p} />
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
})
