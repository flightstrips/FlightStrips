import { useEffect, useRef, useState } from "react"
import { AlertCircle, FileText, ShieldCheck, Upload, X } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import type { ImporterApi } from "@/hooks/use-importer"
import { formatBytes } from "@/lib/format"

interface ImportPanelProps {
  importer: ImporterApi
  /** Open the file picker as soon as this panel is mounted (used by the welcome splash). */
  pickerRequested?: boolean
  onPickerHandled?: () => void
  /** Saved sessions exist: show a small Import button instead of the full drop area. */
  compact?: boolean
  /** Only the Import button (the caller states the privacy promise next to it). */
  buttonOnly?: boolean
}

export function ImportPanel({ importer, pickerRequested, onPickerHandled, compact = false, buttonOnly = false }: ImportPanelProps) {
  const { state, start, cancel, dismiss } = importer
  const input = useRef<HTMLInputElement>(null)
  const [rejected, setRejected] = useState<string | null>(null)
  const busy = state.status === "importing"

  useEffect(() => {
    if (!pickerRequested) return
    input.current?.click()
    onPickerHandled?.()
  }, [pickerRequested, onPickerHandled])

  const pick = (files: FileList | null) => {
    const file = files?.[0]
    if (!file) return
    if (!/\.(txt|log)$/i.test(file.name) && file.type && !file.type.startsWith("text/")) {
      setRejected(`“${file.name}” is not a text file. Choose an EuroScope session recording (.txt).`)
      return
    }
    setRejected(null)
    if (!start(file)) setRejected("An import is already running. Cancel it first to open another file.")
  }

  if (state.status === "importing") {
    const pct = Math.round(state.progress * 100)
    return (
      <section aria-label="Import in progress" className="space-y-2 rounded-lg border bg-card p-3">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="truncate text-sm font-medium" title={state.fileName}>
              {state.fileName}
            </p>
            <p className="text-xs text-muted-foreground">
              {state.cancelling ? "Cancelling…" : "Reading and calculating tracks in this browser"} · {formatBytes(state.size)}
            </p>
          </div>
          <Button size="sm" variant="outline" onClick={cancel} disabled={state.cancelling}>
            <X /> Cancel
          </Button>
        </div>
        <Progress value={pct} aria-label="Import progress" />
        <p className="tabular text-right text-xs text-muted-foreground" aria-live="polite">
          {pct}%
        </p>
      </section>
    )
  }

  const fileInput = (
    <input
      ref={input}
      type="file"
      accept=".txt,.log,text/plain"
      className="sr-only"
      aria-label="Session recording file"
      tabIndex={-1}
      onChange={(e) => {
        pick(e.target.files)
        e.target.value = "" // allow re-picking the same file after a failure
      }}
    />
  )

  return (
    <section aria-label="Import a recording" className="space-y-2">
      {/* One input for both layouts, so switching to compact never remounts it mid-pick. */}
      {fileInput}
      {buttonOnly ? (
        <div className="flex justify-end">
          <Button size="sm" variant="outline" onClick={() => input.current?.click()} disabled={busy}>
            <Upload /> Import log
          </Button>
        </div>
      ) : compact ? (
        <div className="flex items-center gap-2">
          <p className="flex min-w-0 flex-1 items-center gap-1 text-xs text-muted-foreground">
            <ShieldCheck className="size-3.5 shrink-0" aria-hidden="true" /> Processed locally. Nothing is uploaded.
          </p>
          <Button size="sm" variant="outline" onClick={() => input.current?.click()} disabled={busy}>
            <Upload /> Import recording
          </Button>
        </div>
      ) : (
        <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-line-strong px-4 py-5 text-center">
          <span className="grid size-12 place-items-center rounded-full border bg-muted">
            <FileText className="size-5 text-ink-2" aria-hidden="true" />
          </span>
          <div className="space-y-0.5">
            <p className="text-[15px] font-[550]">Open a session recording</p>
            <p className="text-xs text-muted-foreground">Drop an EuroScope .txt file anywhere in the window, or choose one.</p>
          </div>
          <Button size="sm" onClick={() => input.current?.click()} disabled={busy}>
            <Upload /> Choose file
          </Button>
          {/* The one place the privacy promise is made: where the file is chosen (PRODUCT.md). */}
          <p className="flex items-center gap-1 text-xs text-muted-foreground">
            <ShieldCheck className="size-3.5" aria-hidden="true" /> Processed locally. Nothing is uploaded.
          </p>
        </div>
      )}

      {rejected && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Unsupported file</AlertTitle>
          <AlertDescription>{rejected}</AlertDescription>
        </Alert>
      )}

      {state.status === "error" && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Import failed</AlertTitle>
          <AlertDescription>
            <p className="break-words">
              <span className="font-medium">{state.fileName}</span>: {state.message}
            </p>
            <Button size="xs" variant="outline" className="mt-2" onClick={dismiss}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {state.status === "cancelled" && (
        <Alert>
          <AlertCircle />
          <AlertTitle>Import cancelled</AlertTitle>
          <AlertDescription>
            <p>Nothing was opened or saved from {state.fileName}.</p>
            <Button size="xs" variant="outline" className="mt-2" onClick={dismiss}>
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}
    </section>
  )
}
