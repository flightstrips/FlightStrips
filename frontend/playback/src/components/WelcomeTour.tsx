import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react"
import { createPortal } from "react-dom"
import { Dialog as DialogPrimitive } from "radix-ui"
import { FileText, Map as MapIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { EsPlaybackMark } from "@/components/EsPlaybackMark"
import type { SidebarTab } from "@/components/SessionSidebar"
import { TOUR_STEPS, placeCallout, type Box } from "@/lib/welcome"
import { captureFocus, restoreFocus } from "@/lib/focus"
import { useRecordingAuth } from "@/server-recordings/auth"
import { ServerLibraryEntry, type ServerSection } from "@/server-recordings/ServerLibraryPanel"

export type WelcomePhase = "closed" | "intro" | "tour"

interface WelcomeTourProps {
  phase: WelcomePhase
  onPhaseChange: (phase: WelcomePhase) => void
  isDesktop: boolean
  /** Current sidebar tab; restored when the tour ends. */
  tab: SidebarTab
  onTabChange: (tab: SidebarTab) => void
  onOpenRecording: () => void
  onOpenServer?: (section: ServerSection) => void
  /** Called when the tour starts (e.g. to close the mobile sheet so map targets are visible). */
  onTourStart?: () => void
}

const FOCUSABLE = "button:not([disabled]), [href], input:not([disabled]), select, textarea, [tabindex]:not([tabindex='-1'])"
const PAD = 4

function measure(target: string | null, isDesktop: boolean): Box | null {
  if (!target) return null
  // On small screens the sidebar lives in a modal sheet that the tour does not open; centre the callout instead.
  if (target === "sidebar" && !isDesktop) return null
  const el = document.querySelector<HTMLElement>(`[data-tour="${target}"]`)
  if (!el) return null
  const r = el.getBoundingClientRect()
  if (r.width === 0 || r.height === 0) return null
  return { left: r.left, top: r.top, width: r.width, height: r.height }
}

export function WelcomeTour({ phase, onPhaseChange, isDesktop, tab, onTabChange, onOpenRecording, onOpenServer, onTourStart }: WelcomeTourProps) {
  const [step, setStep] = useState(0)
  const savedTab = useRef<SidebarTab>(tab)
  const returnFocus = useRef<HTMLElement | null>(null)
  const prevPhase = useRef<WelcomePhase>("closed")
  const phaseRef = useRef(phase)
  phaseRef.current = phase

  // Remember where focus was when the welcome opened; give it back when everything closes. On first load nothing has
  // focus, so it lands on the selected sidebar tab rather than the body.
  const giveBackFocus = useCallback(() => {
    const el = returnFocus.current
    returnFocus.current = null
    restoreFocus(el)
  }, [])
  useEffect(() => {
    const prev = prevPhase.current
    prevPhase.current = phase
    if (prev === "closed" && phase !== "closed") returnFocus.current = captureFocus()
    // The tour overlay is already unmounted here. The intro dialog still traps focus until it has animated out, so it
    // restores from onCloseAutoFocus instead.
    else if (prev === "tour" && phase === "closed") giveBackFocus()
  }, [phase, giveBackFocus])

  const startTour = () => {
    savedTab.current = tab
    setStep(0)
    onTourStart?.()
    onPhaseChange("tour")
  }

  const endTour = useCallback(() => {
    onTabChange(savedTab.current)
    onPhaseChange("closed")
  }, [onPhaseChange, onTabChange])

  return (
    <>
      <IntroDialog
        open={phase === "intro"}
        onSkip={() => onPhaseChange("closed")}
        onOpenRecording={onOpenRecording}
        onOpenServer={onOpenServer}
        onTour={startTour}
        onClosed={() => phaseRef.current === "closed" && giveBackFocus()}
      />
      {phase === "tour" && <TourOverlay step={step} onStep={setStep} isDesktop={isDesktop} onTabChange={onTabChange} onEnd={endTour} />}
    </>
  )
}

function IntroDialog({
  open,
  onSkip,
  onOpenRecording,
  onOpenServer,
  onTour,
  onClosed,
}: {
  open: boolean
  onSkip: () => void
  onOpenRecording: () => void
  onOpenServer?: (section: ServerSection) => void
  onTour: () => void
  /** After the dialog has released focus (its exit animation finished). */
  onClosed: () => void
}) {
  const recordingAuth = useRecordingAuth()
  return (
    <DialogPrimitive.Root open={open} onOpenChange={(o) => !o && onSkip()}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-50 bg-overlay data-open:animate-in data-open:fade-in-0 motion-reduce:animate-none" />
        <DialogPrimitive.Content
          data-testid="welcome-dialog"
          onCloseAutoFocus={(e) => {
            // Radix would focus its (absent) trigger; the tour decides where focus goes instead.
            e.preventDefault()
            onClosed()
          }}
          className="fixed top-1/2 left-1/2 z-50 w-[calc(100%-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-2xl border border-line-strong bg-card text-[13px] text-card-foreground outline-none data-open:animate-in data-open:fade-in-0 motion-reduce:animate-none"
        >
          <div className="flex h-[58px] items-center gap-3 border-b px-[18px]">
            <EsPlaybackMark />
            <DialogPrimitive.Title className="text-[15px] font-[550] tracking-[-0.01em]">Welcome to ESplayback</DialogPrimitive.Title>
          </div>
          <div className="space-y-4 p-[18px]">
            <DialogPrimitive.Description className="text-[13.5px] text-ink-2">
              Replay EuroScope session recordings in your browser. Your files are processed on this device and never uploaded.
            </DialogPrimitive.Description>
            <ul className="space-y-3">
              <li className="flex gap-3">
                <span className="grid size-8 shrink-0 place-items-center rounded-[9px] border">
                  <FileText className="size-4 text-ink-2" aria-hidden="true" />
                </span>
                <div>
                  <p className="font-medium">
                    Recording <span className="font-mono text-xs text-muted-foreground">.txt</span>
                  </p>
                  <p className="text-xs text-muted-foreground">{recordingAuth.configured ? "Open a session log stored on this device." : "Required. The session log from EuroScope."}</p>
                </div>
              </li>
              <li className="flex gap-3">
                <span className="grid size-8 shrink-0 place-items-center rounded-[9px] border">
                  <MapIcon className="size-4 text-ink-2" aria-hidden="true" />
                </span>
                <div>
                  <p className="font-medium">
                    Sector files <span className="font-mono text-xs text-muted-foreground">.sct .ese .rwy</span>
                  </p>
                  <p className="text-xs text-muted-foreground">Optional. Adds SIDs/STARs, runways and hold geometry.</p>
                </div>
              </li>
            </ul>
            {onOpenServer && <ServerLibraryEntry onOpenServer={(section) => { onSkip(); onOpenServer(section) }} />}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Button variant="ghost" size="sm" onClick={onSkip}>
                Skip
              </Button>
              <div className="flex gap-2">
                <Button variant="outline" size="sm" onClick={onTour}>
                  Show me around
                </Button>
                <Button size="sm" onClick={onOpenRecording}>
                  Open a recording
                </Button>
              </div>
            </div>
          </div>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  )
}

function TourOverlay({
  step,
  onStep,
  isDesktop,
  onTabChange,
  onEnd,
}: {
  step: number
  onStep: (n: number) => void
  isDesktop: boolean
  onTabChange: (tab: SidebarTab) => void
  onEnd: () => void
}) {
  const cur = TOUR_STEPS[step]
  const last = step === TOUR_STEPS.length - 1
  const titleId = useId()
  const bodyId = useId()
  const callout = useRef<HTMLDivElement>(null)
  const nextBtn = useRef<HTMLButtonElement>(null)
  const [box, setBox] = useState<Box | null>(null)
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null)

  const go = useCallback((n: number) => onStep(Math.max(0, Math.min(TOUR_STEPS.length - 1, n))), [onStep])
  const next = () => (last ? onEnd() : go(step + 1))
  const back = () => go(step - 1)

  // Show the sidebar tab this step describes.
  useEffect(() => {
    if (cur.tab) onTabChange(cur.tab)
  }, [cur, onTabChange])

  const reposition = useCallback(() => {
    const b = measure(cur.target, isDesktop)
    setBox(b)
    const el = callout.current
    if (!b || !el) return setPos(null)
    setPos(placeCallout(b, { width: el.offsetWidth, height: el.offsetHeight }, { width: window.innerWidth, height: window.innerHeight }))
  }, [cur, isDesktop])

  useLayoutEffect(() => {
    reposition()
    // The tab switch can land a frame later.
    const t = window.setTimeout(reposition, 120)
    window.addEventListener("resize", reposition)
    window.addEventListener("scroll", reposition, true)
    return () => {
      window.clearTimeout(t)
      window.removeEventListener("resize", reposition)
      window.removeEventListener("scroll", reposition, true)
    }
  }, [reposition])

  useEffect(() => {
    nextBtn.current?.focus()
  }, [step])

  // Esc skips, arrows navigate, Tab stays inside the callout. Registered in capture so app shortcuts never see these keys.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault()
        e.stopPropagation()
        onEnd()
      } else if (e.key === "ArrowRight") {
        e.preventDefault()
        e.stopPropagation()
        next()
      } else if (e.key === "ArrowLeft") {
        e.preventDefault()
        e.stopPropagation()
        if (step > 0) back()
      } else if (e.key === "Tab") {
        const items = Array.from(callout.current?.querySelectorAll<HTMLElement>(FOCUSABLE) ?? [])
        if (items.length === 0) return
        const first = items[0]
        const lastEl = items[items.length - 1]
        const active = document.activeElement
        if (!callout.current?.contains(active)) {
          e.preventDefault()
          first.focus()
        } else if (e.shiftKey && active === first) {
          e.preventDefault()
          lastEl.focus()
        } else if (!e.shiftKey && active === lastEl) {
          e.preventDefault()
          first.focus()
        }
      }
    }
    const onFocusIn = (e: FocusEvent) => {
      if (callout.current && e.target instanceof Node && !callout.current.contains(e.target)) nextBtn.current?.focus()
    }
    window.addEventListener("keydown", onKey, true)
    document.addEventListener("focusin", onFocusIn)
    return () => {
      window.removeEventListener("keydown", onKey, true)
      document.removeEventListener("focusin", onFocusIn)
    }
  })

  return createPortal(
    <div data-testid="tour-overlay" className="fixed inset-0 z-[60]">
      {/* Blocks interaction with the page behind the tour. */}
      <div className="absolute inset-0" aria-hidden="true" />
      {box ? (
        <div
          data-testid="tour-spotlight"
          aria-hidden="true"
          className="pointer-events-none absolute rounded-lg outline outline-2 outline-brand transition-[left,top,width,height] duration-150 motion-reduce:transition-none"
          style={{
            left: box.left - PAD,
            top: box.top - PAD,
            width: box.width + PAD * 2,
            height: box.height + PAD * 2,
            boxShadow: "0 0 0 100vmax var(--overlay)",
          }}
        />
      ) : (
        <div className="pointer-events-none absolute inset-0 bg-overlay" aria-hidden="true" />
      )}
      <div
        ref={callout}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={bodyId}
        data-testid="tour-callout"
        className="absolute w-80 max-w-[calc(100vw-1rem)] overflow-hidden rounded-2xl border border-line-strong bg-card text-[13px] text-card-foreground"
        style={pos ? { left: pos.left, top: pos.top } : { left: "50%", top: "50%", transform: "translate(-50%, -50%)" }}
      >
        <div className="flex items-center gap-2 px-4 pt-3.5">
          <h2 id={titleId} className="flex-1 text-[15px] font-[550] tracking-[-0.01em]">
            {cur.title}
          </h2>
          <span className="tabular font-mono text-xs text-muted-foreground">
            {step + 1} of {TOUR_STEPS.length}
          </span>
        </div>
        <p id={bodyId} className="px-4 pt-1.5 pb-3.5 text-[13.5px] text-ink-2">
          {cur.body}
        </p>
        <div className="flex items-center justify-between gap-2 border-t px-3 py-2.5">
          <Button variant="ghost" size="sm" onClick={onEnd}>
            Skip
          </Button>
          <div className="flex gap-2">
            <Button variant="outline" size="sm" onClick={back} disabled={step === 0}>
              Back
            </Button>
            <Button ref={nextBtn} size="sm" onClick={next}>
              {last ? "Done" : "Next"}
            </Button>
          </div>
        </div>
      </div>
    </div>,
    document.body,
  )
}
