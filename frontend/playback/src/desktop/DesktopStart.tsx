import { useState, type ReactNode } from "react"
import { AlertCircle, ArrowLeft, ChevronRight, Circle, FileText, Loader2, Package, Play, ShieldCheck, TriangleAlert } from "lucide-react"
import { EsPlaybackMark } from "@/components/EsPlaybackMark"
import { ImportPanel } from "@/components/ImportPanel"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { Skeleton } from "@/components/ui/skeleton"
import type { ImporterApi } from "@/hooks/use-importer"
import type { LibraryApi } from "@/hooks/use-library"
import { formatClock, formatCount, formatDateTime, formatDuration } from "@/lib/format"
import { cn } from "@/lib/utils"
import type { CapturePlayback } from "./capture-playback"
import { formatElapsed, formatStartedUtc } from "./format"
import { selectActiveStatus, useRecorderSelector, type RecorderStore } from "./recorder-store"
import type { SessionEntry } from "./types"
import type { CaptureLibraryApi } from "./use-capture-library"

const RECENT = 4

export type StartMode = "choose" | "playback"

interface Props {
  library: LibraryApi
  importer: ImporterApi
  captures: CaptureLibraryApi
  recorderStore: RecorderStore
  /** Crashed sessions waiting for Recover in the Library; undefined until known. */
  recoverableCount?: number
  /** Open the Record panel (it guides through TrackAudio, microphone and log). */
  onRecord: () => void
  onOpenSaved: (id: string) => void
  onOpenCapture: (playback: CapturePlayback) => void
  onOpenLibrary: () => void
  pickerRequested?: boolean
  onPickerHandled?: () => void
}

/**
 * The desktop start screen while nothing is open: choose Record or Play back. Record hands over to the Record panel;
 * Play back walks through choosing a recording, with what happens next spelled out.
 */
export function DesktopStart(props: Props) {
  const [mode, setMode] = useState<StartMode>("choose")
  return (
    <section
      aria-labelledby="start-title"
      data-testid="desktop-start"
      data-mode={mode}
      className="pointer-events-auto flex max-h-[calc(100%-1rem)] w-[min(34rem,100%)] flex-col overflow-hidden rounded-2xl border border-line-strong bg-card text-card-foreground"
    >
      <div className="flex h-[58px] shrink-0 items-center gap-3 border-b px-[18px]">
        <EsPlaybackMark />
        <h2 id="start-title" className="text-[15px] font-[550] tracking-[-0.01em]">
          {mode === "choose" ? "ESplayback" : "Play back a recording"}
        </h2>
      </div>
      {mode === "choose" ? <Choose {...props} onPlayback={() => setMode("playback")} /> : <Playback {...props} onBack={() => setMode("choose")} />}
    </section>
  )
}

function ChoiceCard({ icon, title, body, onClick, testId, children }: { icon: ReactNode; title: string; body: string; onClick: () => void; testId: string; children?: ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      data-testid={testId}
      className="group flex flex-col items-start gap-2 rounded-xl border bg-card p-4 text-left transition-colors duration-150 hover:bg-accent"
    >
      <span className="flex w-full items-center gap-2">
        {icon}
        <span className="flex-1 text-[15px] font-[550]">{title}</span>
        <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" aria-hidden="true" />
      </span>
      <span className="text-xs text-muted-foreground">{body}</span>
      {children}
    </button>
  )
}

function Choose({ recorderStore, recoverableCount, onRecord, onOpenLibrary, onPlayback }: Props & { onPlayback: () => void }) {
  const active = useRecorderSelector(recorderStore, selectActiveStatus)
  return (
    <div className="min-h-0 space-y-4 overflow-y-auto p-4">
      <p className="text-sm">What do you want to do?</p>
      <div className="grid gap-3 sm:grid-cols-2">
        <ChoiceCard
          testId="start-record"
          icon={<Circle className="size-4 shrink-0 fill-destructive text-destructive" aria-hidden="true" />}
          title={active ? "Recording" : "Record"}
          body={active ? "A session is being recorded. Open the recorder to see its sources or stop it." : "Record TrackAudio RX and your own transmissions while you control, next to your EuroScope log."}
          onClick={onRecord}
        >
          {active && <span className="tabular font-mono text-sm text-destructive">{formatElapsed(active.elapsedMs)}</span>}
        </ChoiceCard>
        <ChoiceCard
          testId="start-playback"
          icon={<Play className="size-4 shrink-0 text-ink-2" aria-hidden="true" />}
          title="Play back"
          body="Replay radar and radio from a recording made here, an .esplayback package or a EuroScope log."
          onClick={onPlayback}
        />
      </div>
      {!!recoverableCount && (
        <Alert role="status" data-testid="start-recoverable">
          <TriangleAlert />
          <AlertTitle>A recording was interrupted</AlertTitle>
          <AlertDescription>
            <p>ESplayback closed while recording. Recover it in the Library to keep what was saved.</p>
            <Button size="xs" variant="outline" className="mt-2" onClick={onOpenLibrary}>
              Open Library
            </Button>
          </AlertDescription>
        </Alert>
      )}
    </div>
  )
}

const STEPS = ["Choose a recording", "Line up radar and audio", "Play"] as const

function Steps() {
  return (
    <ol className="flex items-center gap-2 text-xs" aria-label="Steps">
      {STEPS.map((s, i) => (
        <li key={s} className={cn("flex items-center gap-1.5", i === 0 ? "font-medium text-foreground" : "text-muted-foreground")} aria-current={i === 0 ? "step" : undefined}>
          <span className={cn("flex size-[18px] items-center justify-center rounded-full border border-line-strong font-mono text-[11.5px]", i === 0 && "border-primary bg-primary text-primary-foreground")}>{i + 1}</span>
          {s}
          {i < STEPS.length - 1 && <ChevronRight className="size-3 text-muted-foreground" aria-hidden="true" />}
        </li>
      ))}
    </ol>
  )
}

function captureName(e: SessionEntry) {
  return `${e.controller || "Recording"} · ${formatStartedUtc(e.startedAtUtc)}`
}

function captureMeta(e: SessionEntry) {
  const radar = e.radarState === "awaiting-log" ? "no EuroScope log yet" : e.aligned ? "radar lined up" : "radar to line up"
  return [formatDuration(e.durationMs / 1000), e.hasRx ? "RX" : null, e.hasTx ? "TX" : null, radar].filter(Boolean).join(" · ")
}

function Row({ name, meta, onClick, disabled, loading, mono }: { name: string; meta: string; onClick: () => void; disabled: boolean; loading: boolean; mono?: boolean }) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label={`Open ${name}`}
      className="flex w-full items-center gap-2 rounded-xl border bg-card px-3.5 py-2.5 text-left transition-colors duration-150 hover:bg-accent disabled:text-ink-off"
    >
      <span className="min-w-0 flex-1">
        <span className={cn("block truncate text-sm font-medium", mono && "font-mono")}>{name}</span>
        <span className="tabular block truncate text-xs text-muted-foreground">{meta}</span>
      </span>
      {loading ? <Loader2 className="size-4 animate-spin text-muted-foreground" aria-label="Opening" /> : <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />}
    </button>
  )
}

function Playback({ library, importer, captures, onOpenSaved, onOpenCapture, onOpenLibrary, pickerRequested, onPickerHandled, onBack }: Props & { onBack: () => void }) {
  const entries = captures.entries
  const playable = entries?.filter((e) => e.status !== "recording" && e.status !== "failed" && e.status !== "recoverable") ?? []
  const recentCaptures = playable.slice(0, RECENT)
  const sessions = library.sessions
  const recentLogs = sessions?.slice(0, RECENT) ?? []
  const busy = captures.busy !== null
  const opening = library.openingId !== null
  const moreInLibrary = playable.length > RECENT || (sessions?.length ?? 0) > RECENT

  const openCapture = async (id: string) => {
    const p = await captures.open(id)
    if (p) onOpenCapture(p)
  }
  const importPackage = async () => {
    const p = await captures.importPackage()
    if (p) onOpenCapture(p)
  }

  return (
    <div className="min-h-0 space-y-4 overflow-y-auto p-4">
      <div className="flex items-center justify-between gap-2">
        <Button size="xs" variant="ghost" onClick={onBack} className="-ml-2">
          <ArrowLeft /> Back
        </Button>
      </div>
      <Steps />
      <p className="text-xs text-muted-foreground">
        Pick a recording below. A recording with audio and a EuroScope log asks you to confirm how the two line up; without a log it opens on the audio alone and you can attach the log afterwards.
      </p>

      {(library.openError || captures.error) && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Could not open the recording</AlertTitle>
          <AlertDescription>
            <p>{library.openError ?? captures.error}</p>
            <Button
              size="xs"
              variant="outline"
              className="mt-2"
              onClick={() => {
                library.clearOpenError()
                captures.clearError()
              }}
            >
              Dismiss
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {captures.busy && captures.progress !== null && (
        <div className="space-y-1" role="status">
          <p className="text-xs text-muted-foreground">Reading the radar log… {Math.round(captures.progress * 100)}%</p>
          <Progress value={Math.round(captures.progress * 100)} aria-label="Radar log progress" />
        </div>
      )}

      <section className="space-y-1.5" aria-labelledby="start-captures">
        <h3 id="start-captures" className="text-[12.5px] font-[450] text-muted-foreground">
          Recorded on this computer
        </h3>
        {entries === null ? (
          <Skeleton className="h-11 w-full" />
        ) : recentCaptures.length === 0 ? (
          <p className="rounded-xl border border-dashed border-line-strong px-3 py-2.5 text-xs text-muted-foreground">No audio recordings yet.</p>
        ) : (
          <ul className="space-y-1" aria-label="Recorded on this computer">
            {recentCaptures.map((e) => (
              <li key={e.sessionId}>
                <Row
                  mono
                  name={captureName(e)}
                  meta={captureMeta(e)}
                  onClick={() => void openCapture(e.sessionId)}
                  disabled={busy || opening}
                  loading={captures.busy?.sessionId === e.sessionId && captures.busy.action === "open"}
                />
              </li>
            ))}
          </ul>
        )}
      </section>

      {sessions === null ? (
        <Skeleton className="h-11 w-full" />
      ) : (
        recentLogs.length > 0 && (
          <section className="space-y-1.5" aria-labelledby="start-logs">
            <h3 id="start-logs" className="text-[12.5px] font-[450] text-muted-foreground">
              EuroScope logs opened before
            </h3>
            <ul className="space-y-1" aria-label="EuroScope logs opened before">
              {recentLogs.map((s) => (
                <li key={s.id}>
                  <Row
                    name={s.name}
                    meta={`${formatClock(s.startTime)}–${formatClock(s.endTime)} · ${formatDuration(s.endTime - s.startTime)} · ${formatCount(s.aircraftCount)} aircraft · ${formatDateTime(s.importedAt)}`}
                    onClick={() => onOpenSaved(s.id)}
                    disabled={busy || opening}
                    loading={library.openingId === s.id}
                  />
                </li>
              ))}
            </ul>
          </section>
        )
      )}

      <section className="space-y-2" aria-labelledby="start-other">
        <h3 id="start-other" className="text-[12.5px] font-[450] text-muted-foreground">
          Open a file
        </h3>
        <div className="grid gap-2 sm:grid-cols-2">
          <div className="flex flex-col gap-1 rounded-xl border p-3">
            <p className="flex items-center gap-1.5 text-sm font-medium">
              <FileText className="size-4 text-muted-foreground" aria-hidden="true" /> EuroScope log
            </p>
            <p className="text-xs text-muted-foreground">Radar only. A .txt session log, or drop it on the window.</p>
            <p className="flex items-center gap-1 text-xs text-muted-foreground">
              <ShieldCheck className="size-3.5 shrink-0" aria-hidden="true" /> Processed locally. Nothing is uploaded.
            </p>
            <div className="mt-auto pt-2">
              <ImportPanel importer={importer} pickerRequested={pickerRequested} onPickerHandled={onPickerHandled} buttonOnly />
            </div>
          </div>
          <div className="flex flex-col gap-1 rounded-xl border p-3">
            <p className="flex items-center gap-1.5 text-sm font-medium">
              <Package className="size-4 text-muted-foreground" aria-hidden="true" /> ESplayback package
            </p>
            <p className="text-xs text-muted-foreground">Audio and radar exported from ESplayback Desktop.</p>
            <div className="mt-auto flex justify-end pt-2">
              <Button size="sm" variant="outline" disabled={busy} onClick={() => void importPackage()}>
                {captures.busy?.action === "open" && !captures.busy.sessionId ? <Loader2 className="animate-spin" /> : <Package />} Import package
              </Button>
            </div>
          </div>
        </div>
      </section>

      <div className="flex items-center justify-between gap-2 border-t pt-3">
        <p className="text-xs text-muted-foreground">{moreInLibrary ? "More recordings are in the Library." : "Recovery, export and sector files live in the Library."}</p>
        <Button size="sm" variant="ghost" onClick={onOpenLibrary}>
          Open library
        </Button>
      </div>
    </div>
  )
}
