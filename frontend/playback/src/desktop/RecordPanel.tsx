import { useEffect, useState } from "react"
import { AlertCircle, Ban, CheckCircle2, CircleDashed, FolderOpen, Hourglass, Loader2, Mic, RefreshCw, TriangleAlert, XCircle } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { formatFrequency } from "@/audio/transmission-index"
import { cn } from "@/lib/utils"
import type { DesktopBridge } from "./bridge"
import { DisclosureDialog, missingSourceWarnings } from "./DisclosureDialog"
import { formatBytes, formatElapsed } from "./format"
import { isRecordingState, selectError, useRecorderSelector, useRecorderStatus } from "./recorder-store"
import type { RecorderStatus, SourceState, SourceStatus } from "./types"
import type { RecorderApi } from "./use-recorder"
import { processKey, useRecordSetup, type RecordSetup } from "./use-record-setup"

const SOURCE_ROWS: { key: keyof RecorderStatus["sources"]; label: string }[] = [
  { key: "process", label: "TrackAudio process" },
  { key: "sdk", label: "TrackAudio SDK (who is speaking)" },
  { key: "voice", label: "Voice connection" },
  { key: "rx", label: "RX audio (mixed TrackAudio output)" },
  { key: "mic", label: "Microphone (TX, PTT only)" },
  { key: "radarLog", label: "EuroScope log" },
  { key: "disk", label: "Disk space" },
]

const STATE_TEXT: Record<SourceState, string> = {
  ready: "Ready",
  waiting: "Waiting",
  lost: "Lost",
  error: "Error",
  unselected: "Not selected",
  unsupported: "Not supported",
}

function StateIcon({ state }: { state: SourceState }) {
  const cls = "size-4 shrink-0"
  switch (state) {
    case "ready":
      return <CheckCircle2 className={cn(cls, "text-ok")} aria-hidden="true" />
    case "waiting":
      return <Hourglass className={cn(cls, "text-muted-foreground")} aria-hidden="true" />
    case "lost":
      return <TriangleAlert className={cn(cls, "text-warning")} aria-hidden="true" />
    case "error":
      return <XCircle className={cn(cls, "text-destructive")} aria-hidden="true" />
    case "unsupported":
      return <Ban className={cn(cls, "text-destructive")} aria-hidden="true" />
    default:
      return <CircleDashed className={cn(cls, "text-muted-foreground")} aria-hidden="true" />
  }
}

function SourceRow({ label, source, fallbackDetail }: { label: string; source: SourceStatus; fallbackDetail?: string }) {
  const detail = source.detail ?? (source.state === "ready" ? null : fallbackDetail)
  return (
    <li className="flex items-start gap-2" data-testid={`source-${label}`} data-state={source.state}>
      <StateIcon state={source.state} />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-2">
          <span className="text-sm">{label}</span>
          <span className={cn("text-xs", source.state === "ready" ? "text-ok" : source.state === "error" || source.state === "unsupported" ? "text-destructive" : source.state === "lost" ? "text-warning" : "text-muted-foreground")}>
            {STATE_TEXT[source.state]}
          </span>
        </div>
        {detail && <p className="text-xs text-muted-foreground">{detail}</p>}
      </div>
    </li>
  )
}

function Level({ label, value }: { label: string; value: number | null }) {
  const pct = Math.round(Math.min(1, Math.max(0, value ?? 0)) * 100)
  return (
    <div className="flex items-center gap-2 text-xs">
      <span className="w-20 shrink-0 text-muted-foreground">{label}</span>
      <div role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} className="h-1.5 flex-1 overflow-hidden rounded-full bg-chip">
        <div className="h-full rounded-full bg-foreground transition-[width] duration-100" style={{ width: `${value === null ? 0 : pct}%` }} />
      </div>
    </div>
  )
}

export const RECORD_STEPS = ["TrackAudio", "You", "EuroScope log", "Start"] as const

function StepIndicator({ step, reachable, onStep }: { step: number; reachable: (i: number) => boolean; onStep: (i: number) => void }) {
  return (
    <ol className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs" aria-label="Steps" data-testid="record-steps">
      {RECORD_STEPS.map((label, i) => {
        const current = i === step
        const done = i < step
        return (
          <li key={label} className="flex items-center gap-2">
            <button
              type="button"
              disabled={!reachable(i) || current}
              onClick={() => onStep(i)}
              aria-current={current ? "step" : undefined}
              className={cn(
                "flex items-center gap-1.5 rounded-sm disabled:cursor-default",
                current ? "font-medium text-foreground" : "text-muted-foreground enabled:hover:text-foreground",
              )}
            >
              <span
                className={cn(
                  "flex size-[18px] items-center justify-center rounded-full border border-line-strong font-mono text-[11.5px]",
                  current && "border-primary bg-primary text-primary-foreground",
                  done && "border-primary text-primary",
                )}
              >
                {i + 1}
              </span>
              {label}
            </button>
            {i < RECORD_STEPS.length - 1 && <span className="h-px w-3 bg-border" aria-hidden="true" />}
          </li>
        )
      })}
    </ol>
  )
}

function SourceList({ status, keys }: { status: RecorderStatus; keys: (keyof RecorderStatus["sources"])[] }) {
  return (
    <ul className="space-y-2" data-testid="sources">
      {SOURCE_ROWS.filter((r) => keys.includes(r.key)).map((r) => (
        <SourceRow
          key={r.key}
          label={r.label}
          source={status.sources[r.key]}
          fallbackDetail={r.key === "radarLog" ? "No log selected: the session will be saved as awaiting a log." : undefined}
        />
      ))}
    </ul>
  )
}

function TrackAudioStep({ setup, status }: { setup: RecordSetup; status: RecorderStatus | null }) {
  const candidates = setup.candidates ?? []
  const ambiguous = candidates.length > 1
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">Start TrackAudio, turn on its SDK and connect to voice. ESplayback records only TrackAudio's own audio, never the whole computer.</p>
      {(ambiguous || (candidates.length === 0 && setup.candidates !== null)) && (
        <div className="space-y-1.5">
          <Label htmlFor="rec-process">TrackAudio process</Label>
          {ambiguous ? (
            <Select value={setup.selectedProcess} onValueChange={setup.setSelectedProcess}>
              <SelectTrigger id="rec-process" className="w-full">
                <SelectValue placeholder="Choose the TrackAudio you use…" />
              </SelectTrigger>
              <SelectContent>
                {candidates.map((c) => (
                  <SelectItem key={processKey(c)} value={processKey(c)}>
                    {c.name} (PID {c.pid}) · {c.exePath}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : (
            <p className="text-xs text-muted-foreground">TrackAudio was not found. Start TrackAudio, then press Retry.</p>
          )}
          {ambiguous && <p className="text-xs text-muted-foreground">More than one TrackAudio is running. ESplayback never records system-wide audio, so pick the one to capture.</p>}
        </div>
      )}
      {status && <SourceList status={status} keys={["process", "sdk", "voice", "rx"]} />}
    </div>
  )
}

function YouStep({ setup, status }: { setup: RecordSetup; status: RecorderStatus | null }) {
  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        <Label htmlFor="rec-callsign">Your callsign</Label>
        <Input id="rec-callsign" value={setup.callsign} placeholder="EKCH_APP" autoComplete="off" spellCheck={false} onChange={(e) => setup.setCallsign(e.target.value)} className="font-mono uppercase" />
        <p className="text-xs text-muted-foreground">The position you control. It is saved as the TX callsign.</p>
      </div>

      <div className="space-y-1.5">
        <Label htmlFor="rec-mic">Microphone</Label>
        <div className="flex gap-2">
          <Select value={setup.micId} onValueChange={setup.setMicId}>
            <SelectTrigger id="rec-mic" className="min-w-0 flex-1">
              <SelectValue placeholder="Choose the microphone you use in TrackAudio…" />
            </SelectTrigger>
            <SelectContent>
              {(setup.mics ?? []).map((m) => (
                <SelectItem key={m.id} value={m.id}>
                  {m.name}
                  {m.isDefault ? " (Windows default)" : ""}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button type="button" variant="outline" disabled={!setup.micId} onClick={() => void setup.toggleMicTest()} aria-pressed={setup.testing}>
            <Mic /> {setup.testing ? "Stop test" : "Test level"}
          </Button>
        </div>
        {setup.testing && <Level label="Mic level" value={status?.micLevel ?? null} />}
        <p className="text-xs text-muted-foreground">Nothing is recorded while testing; the meter only shows what the microphone hears. Your microphone is saved only while TrackAudio reports PTT.</p>
      </div>
    </div>
  )
}

function LogStep({ setup }: { setup: RecordSetup }) {
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">Optional. Choose the EuroScope session log you are writing now so the radar replays with the audio.</p>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" onClick={() => void setup.pickLog()}>
          <FolderOpen /> {setup.pickedLog ? "Choose another log…" : "Choose log…"}
        </Button>
        {setup.pickedLog && (
          <>
            <span className="min-w-0 truncate font-mono text-xs" title={setup.pickedLog.fileName}>
              {setup.pickedLog.fileName} · {formatBytes(setup.pickedLog.sizeBytes)}
            </span>
            <Button type="button" variant="ghost" size="xs" onClick={() => void setup.clearLog()}>
              Clear
            </Button>
          </>
        )}
      </div>
      {setup.pickedLog?.changing && (
        <p role="status" className="text-xs text-warning">
          This file is still being written. A stable copy is taken when you stop recording; finish the EuroScope session first if you can.
        </p>
      )}
      {!setup.pickedLog && <p className="text-xs text-muted-foreground">Without a log the recording is saved as “awaiting log”. You can attach one afterwards from the Library.</p>}
    </div>
  )
}

function LiveSection({ status }: { status: RecorderStatus }) {
  const ptt = status.pttActive === null ? "Unknown. The SDK is not connected, so the TX gate is closed." : status.pttActive ? "PTT pressed" : "Not transmitting"
  return (
    <section aria-label="Live recording" className="space-y-3" data-testid="live-section">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={status.state === "degraded" ? "warn" : "destructive"}>
          {status.state === "finalizing" ? "Finishing" : status.state === "degraded" ? "Recording with gaps" : "Recording"}
        </Badge>
        <span className="tabular font-mono text-lg" data-testid="elapsed">
          {formatElapsed(status.elapsedMs)}
        </span>
        {status.controllerCallsign && <span className="font-mono text-sm text-muted-foreground">{status.controllerCallsign}</span>}
        <span className="ml-auto text-xs text-muted-foreground">
          {status.gapCount} gap{status.gapCount === 1 ? "" : "s"}
        </span>
      </div>
      <dl className="grid grid-cols-[7rem_1fr] gap-x-3 gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">TX (PTT)</dt>
        <dd>
          {ptt}
          {status.txGateOpen && <span className="ml-2 text-xs text-ok">saving microphone audio</span>}
          {status.txFrequenciesHz && status.txFrequenciesHz.length > 0 && <span className="ml-2 font-mono text-xs text-muted-foreground">{status.txFrequenciesHz.map(formatFrequency).join(", ")}</span>}
        </dd>
        <dt className="text-muted-foreground">RX (mixed)</dt>
        <dd data-testid="active-rx">
          {status.activeRx.length === 0 ? (
            <span className="text-muted-foreground">No one reported speaking</span>
          ) : (
            <ul className="flex flex-wrap gap-x-3 font-mono">
              {status.activeRx.map((a, i) => (
                <li key={`${a.callsign}-${i}`}>
                  {a.callsign}
                  {a.frequencyHz ? <span className="text-xs text-muted-foreground"> {formatFrequency(a.frequencyHz)}</span> : null}
                </li>
              ))}
            </ul>
          )}
        </dd>
      </dl>
      <div className="space-y-1">
        <Level label="RX level" value={status.rxLevel} />
        <Level label="Mic (PTT only)" value={status.txGateOpen ? status.micLevel : null} />
      </div>
      <p className="text-xs text-muted-foreground">
        Disk: {formatBytes(status.disk.freeBytes)} free · about {formatBytes(status.disk.estimatedBytesPerHour)} per hour
        {status.disk.low && <span className="ml-2 font-medium text-destructive">Low disk space: recording will stop safely before the reserve is used.</span>}
      </p>
    </section>
  )
}

interface Props {
  bridge: DesktopBridge | null
  recorder: RecorderApi
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Open the Library (a finished session is listed there). */
  onOpenLibrary?: () => void
  /** Crashed sessions waiting for Recover in the Library; undefined until the Library is known. Never blocks recording. */
  recoverableCount?: number
}

/**
 * Record session panel (PRD sections 4 and 10). A pure view of native `RecorderStatus`: every row, every enabled state and
 * the Start button come from what native reports; the only local state is what the user has selected.
 */
export function RecordPanel({ bridge, recorder, open, onOpenChange, onOpenLibrary, recoverableCount }: Props) {
  const setup = useRecordSetup(bridge, recorder, open)
  // The full status changes at 5 Hz: only follow it while the panel is on screen.
  const status = useRecorderStatus(recorder.store, open)
  const recorderError = useRecorderSelector(recorder.store, selectError)
  const state = status?.state
  const [disclosure, setDisclosure] = useState(false)
  const [starting, setStarting] = useState(false)
  const [stopping, setStopping] = useState(false)
  const supported = setup.env?.captureSupported !== false
  const live = isRecordingState(state)
  const startable = state === "preflight" && !!status?.canStart && !setup.syncing && !!setup.micId && setup.callsign.trim() !== ""
  // Native lets a recording start without the SDK or voice; say what that costs before the user presses Start.
  const sourceWarnings = state === "preflight" && status?.canStart ? missingSourceWarnings(status.sources) : []
  // `recoverable` is native's idle: the form stays usable, with a notice. Once a preflight runs native reports `preflight`, so
  // the Library's own count is the authority; until it is known, remember that native said `recoverable` while the panel is open.
  const [sawRecoverable, setSawRecoverable] = useState(false)
  useEffect(() => {
    if (!open) setSawRecoverable(false)
    else if (state === "recoverable") setSawRecoverable(true)
  }, [open, state])
  const hasRecoverable = recoverableCount !== undefined ? recoverableCount > 0 : state === "recoverable" || sawRecoverable
  // The guided setup: TrackAudio, you, the log, then a last check with Start.
  const [step, setStep] = useState(0)
  const trackAudioReady = status?.sources.process.state === "ready"
  const youReady = !!setup.micId && setup.callsign.trim() !== ""
  const stepDone = [trackAudioReady, youReady, true]
  const reachable = (i: number) => stepDone.slice(0, i).every(Boolean)
  const nextBlocker = step === 0 && !trackAudioReady ? "Start TrackAudio, then press Retry." : step === 1 && !setup.micId ? "Choose a microphone." : step === 1 && !youReady ? "Enter your callsign." : null
  const whyNot = [
    ...(status?.cannotStartReasons ?? []),
    ...(state === "preflight" && !setup.micId ? ["Choose a microphone."] : []),
    ...(state === "preflight" && setup.callsign.trim() === "" ? ["Enter your callsign."] : []),
  ].filter((r, i, all) => all.indexOf(r) === i)

  const start = async (disclosureAccepted: boolean) => {
    setStarting(true)
    const s = await recorder.run((b) => b.startRecording(disclosureAccepted))
    setStarting(false)
    if (s) setDisclosure(false)
  }
  const stop = async () => {
    setStopping(true)
    await recorder.run((b) => b.stopRecording())
    setStopping(false)
  }
  const newRecording = async () => {
    setStep(0)
    await setup.prepareAgain()
  }
  const inSetup = !!bridge && !!setup.env && supported && !live && state !== "completed" && state !== "failed"

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="flex max-h-[min(46rem,calc(100dvh-2rem))] flex-col gap-0 p-0 sm:max-w-lg" data-testid="record-panel">
          <DialogHeader className="border-b px-4 py-3">
            <DialogTitle>Record session</DialogTitle>
            <DialogDescription>Capture TrackAudio radio audio next to your EuroScope log. Nothing is recorded until you press Start.</DialogDescription>
            {inSetup && (
              <div className="pt-2">
                <StepIndicator step={step} reachable={reachable} onStep={setStep} />
              </div>
            )}
          </DialogHeader>

          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
            {!bridge || !setup.env ? (
              <p className="flex items-center gap-2 text-sm text-muted-foreground" role="status">
                <Loader2 className="size-4 animate-spin" aria-hidden="true" /> Checking this computer…
              </p>
            ) : !supported ? (
              <Alert variant="destructive" data-testid="unsupported-os">
                <Ban />
                <AlertTitle>Recording is not available here</AlertTitle>
                <AlertDescription>
                  <p>{setup.env.unsupportedReason ?? "Recording needs Windows 11 (build 20348 or newer)."}</p>
                  <p className="mt-1">Playback of existing recordings and radar imports still work.</p>
                </AlertDescription>
              </Alert>
            ) : (
              <>
                {(recorderError || setup.error || status?.lastError) && (
                  <Alert variant="destructive" role="alert">
                    <AlertCircle />
                    <AlertTitle>Problem</AlertTitle>
                    <AlertDescription>
                      {[recorderError, setup.error, status?.lastError].filter(Boolean).map((m, i) => (
                        <p key={i}>{m}</p>
                      ))}
                    </AlertDescription>
                  </Alert>
                )}

                {live && status ? (
                  <LiveSection status={status} />
                ) : state === "completed" || state === "failed" ? (
                  <Alert role="status" variant={state === "completed" ? "default" : "destructive"} data-testid="recorder-result">
                    <AlertTitle>{state === "completed" ? "Recording saved" : "Recording failed"}</AlertTitle>
                    <AlertDescription>
                      <p>
                        {state === "completed"
                          ? "It is in your Library. Attach your EuroScope log there if you have not yet."
                          : (status?.lastError ?? "The recording could not be completed. Anything already saved is in the Library.")}
                      </p>
                      <div className="mt-2 flex gap-2">
                        {onOpenLibrary && (
                          <Button size="sm" variant="outline" onClick={onOpenLibrary}>
                            Open Library
                          </Button>
                        )}
                        <Button size="sm" variant="outline" onClick={() => void newRecording()}>
                          New recording
                        </Button>
                      </div>
                    </AlertDescription>
                  </Alert>
                ) : (
                  <>
                    {hasRecoverable && step === 0 && (
                      <Alert role="status" data-testid="recoverable-notice">
                        <TriangleAlert />
                        <AlertTitle>A recording can be recovered</AlertTitle>
                        <AlertDescription>
                          <p>ESplayback closed while recording. You can still record now; open the Library and choose Recover to keep what was saved.</p>
                          {onOpenLibrary && (
                            <Button size="xs" variant="outline" className="mt-2" onClick={onOpenLibrary}>
                              Open Library
                            </Button>
                          )}
                        </AlertDescription>
                      </Alert>
                    )}
                    {step === 0 && <TrackAudioStep setup={setup} status={status} />}
                    {step === 1 && <YouStep setup={setup} status={status} />}
                    {step === 2 && <LogStep setup={setup} />}
                  </>
                )}

                {sourceWarnings.length > 0 && (step === 0 || step === 3) && !live && (
                  <Alert role="status" data-testid="source-warning" className="border-warning/60">
                    <TriangleAlert />
                    <AlertTitle>Recording is allowed, but not everything will be saved</AlertTitle>
                    <AlertDescription>
                      {sourceWarnings.map((w) => (
                        <p key={w}>{w}</p>
                      ))}
                      <p>To save TX and callsigns, enable the SDK in TrackAudio and connect to voice, then press Retry.</p>
                    </AlertDescription>
                  </Alert>
                )}

                {inSetup && step === 3 && status && (
                  <section aria-label="Sources" className="space-y-2">
                    <h3 className="text-[12.5px] font-[450] text-muted-foreground">Check before you start</h3>
                    <dl className="grid grid-cols-[7rem_1fr] gap-x-3 gap-y-1 text-sm">
                      <dt className="text-muted-foreground">Callsign</dt>
                      <dd className="font-mono">{setup.callsign.trim().toUpperCase()}</dd>
                      <dt className="text-muted-foreground">Microphone</dt>
                      <dd className="truncate">{setup.mics?.find((m) => m.id === setup.micId)?.name ?? "None"}</dd>
                      <dt className="text-muted-foreground">EuroScope log</dt>
                      <dd className="truncate font-mono text-xs leading-5">{setup.pickedLog?.fileName ?? "None (attach later)"}</dd>
                    </dl>
                    <SourceList status={status} keys={SOURCE_ROWS.map((r) => r.key)} />
                  </section>
                )}
              </>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t px-4 py-3">
            {bridge && setup.env && (
              <>
                <Button variant="ghost" size="sm" onClick={() => void bridge.openRecordingsDir().catch(() => undefined)}>
                  <FolderOpen /> Recordings folder
                </Button>
                {supported && !live && (
                  <Button variant="ghost" size="sm" onClick={() => void setup.refresh()}>
                    <RefreshCw /> Retry
                  </Button>
                )}
              </>
            )}
            <div className="ml-auto flex items-center gap-2">
              {inSetup && step < 3 && nextBlocker && (
                <span className="max-w-[16rem] text-right text-xs text-muted-foreground" data-testid="cannot-continue">
                  {nextBlocker}
                </span>
              )}
              {inSetup && step === 3 && state === "preflight" && !startable && whyNot.length > 0 && (
                <span className="max-w-[16rem] text-right text-xs text-muted-foreground" data-testid="cannot-start">
                  {whyNot[0]}
                </span>
              )}
              {live ? (
                <Button variant="destructive" onClick={() => void stop()} disabled={stopping || state === "finalizing"}>
                  {stopping || state === "finalizing" ? "Finishing…" : "Stop recording"}
                </Button>
              ) : (
                inSetup && (
                  <>
                    {step > 0 && (
                      <Button variant="outline" onClick={() => setStep(step - 1)}>
                        Back
                      </Button>
                    )}
                    {step < 3 ? (
                      <Button onClick={() => setStep(step + 1)} disabled={!stepDone[step]}>
                        Next
                      </Button>
                    ) : (
                      <Button onClick={() => setDisclosure(true)} disabled={!startable}>
                        Start recording…
                      </Button>
                    )}
                  </>
                )
              )}
            </div>
          </div>
        </DialogContent>
      </Dialog>
      <DisclosureDialog
        open={disclosure && open}
        onOpenChange={setDisclosure}
        recordingsDir={setup.env?.recordingsDir ?? null}
        busy={starting}
        warnings={sourceWarnings}
        onAccept={(accepted) => void start(accepted)}
      />
    </>
  )
}
