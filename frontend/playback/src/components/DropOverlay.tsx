import { FileText } from "lucide-react"

/** Full-window affordance while a file is dragged over the app. Never intercepts the pointer. */
export function DropOverlay({ active }: { active: boolean }) {
  if (!active) return null
  return (
    <div
      data-testid="drop-overlay"
      role="status"
      className="pointer-events-none fixed inset-0 z-[100] flex items-center justify-center bg-overlay p-6"
    >
      <div className="flex max-w-sm flex-col items-center gap-2 rounded-2xl border border-dashed border-ink-4 bg-card px-8 py-10 text-center">
        <span className="grid size-14 place-items-center rounded-full border bg-muted">
          <FileText className="size-6 text-ink-2" aria-hidden="true" />
        </span>
        <p className="text-[15px] font-[550]">Drop to import</p>
        <p className="text-[13px] text-muted-foreground">Release a EuroScope .txt recording, or sector files (.sct, .ese, .rwy, .zip), anywhere to import them. Nothing is uploaded.</p>
      </div>
    </div>
  )
}
