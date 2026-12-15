import { act, render, renderHook, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import { DISCLOSURE_POINTS, missingSourceWarnings } from "./DisclosureDialog"
import { QuitDialog } from "./QuitDialog"
import { RecordPanel } from "./RecordPanel"
import { RecordingIndicator } from "./RecordingIndicator"
import { FakeBridge, idleStatus, readyStatus, idleSources } from "./fake-bridge"
import { useRecorder } from "./use-recorder"

// These drive Radix selects and dialogs with userEvent; under parallel load the heavier ones come close to the 5 s default. A longer limit changes no assertion.
vi.setConfig({ testTimeout: 30_000 })

function Harness({ bridge, recoverableCount, onOpenLibrary }: { bridge: FakeBridge; recoverableCount?: number; onOpenLibrary?: () => void }) {
  const recorder = useRecorder(bridge)
  return (
    <TooltipProvider>
      <RecordPanel bridge={bridge} recorder={recorder} open onOpenChange={() => {}} recoverableCount={recoverableCount} onOpenLibrary={onOpenLibrary} />
      <RecordingIndicator store={recorder.store} onClick={() => {}} />
    </TooltipProvider>
  )
}

async function chooseMic(user: ReturnType<typeof userEvent.setup>, name: RegExp) {
  await user.click(await screen.findByRole("combobox", { name: /microphone/i }))
  await user.click(await screen.findByRole("option", { name }))
}

const next = () => screen.getByRole("button", { name: "Next" })

/** Walks the guided setup to its last step: TrackAudio found, callsign and microphone chosen, no log. */
async function toStartStep(user: ReturnType<typeof userEvent.setup>) {
  await waitFor(() => expect(next()).toBeEnabled(), { timeout: 3000 }) // native reported the TrackAudio process
  await user.click(next())
  await user.type(await screen.findByLabelText("Your callsign"), "EKCH_APP")
  await chooseMic(user, /Headset/)
  await user.click(next())
  await screen.findByRole("button", { name: /choose log/i })
  await user.click(next())
  await screen.findByRole("button", { name: /start recording/i })
}

describe("RecordPanel (against the in-memory fake bridge)", () => {
  it("never enables Start while native says canStart=false, and says why", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    render(<Harness bridge={bridge} />)
    await toStartStep(user)
    // Let the last preflight answer first: its (fake) reply resets every source to ready, so a status injected before it
    // would be overwritten.
    await waitFor(() => expect(screen.getByRole("button", { name: /start recording/i })).toBeEnabled(), { timeout: 3000 })
    const sources = await screen.findByTestId("sources")
    act(() => bridge.setStatus({ canStart: false, sources: { ...idleSources(), rx: { state: "error", detail: "Windows refused per-process capture. Restart TrackAudio and press Retry." } } }))
    expect(await within(sources).findByText(/Windows refused per-process capture/)).toBeInTheDocument()
    expect(within(sources).getByTestId("source-RX audio (mixed TrackAudio output)")).toHaveAttribute("data-state", "error")
    expect(screen.getByRole("button", { name: /start recording/i })).toBeDisabled()
    expect(bridge.called("startRecording")).toHaveLength(0)
  })

  it("enables Start only when native reports canStart, then requires the disclosure before native is told to record", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    render(<Harness bridge={bridge} />)
    await toStartStep(user)
    // Native answers the preflight; until then Start stays disabled (the selection has not reached native).
    await waitFor(() => expect(screen.getByRole("button", { name: /start recording/i })).toBeEnabled(), { timeout: 3000 })
    expect(bridge.called("startPreflight").length).toBeGreaterThan(0)

    await user.click(screen.getByRole("button", { name: /start recording/i }))
    const dialog = await screen.findByTestId("disclosure-dialog")
    // Every statement the PRD requires is on screen.
    for (const point of DISCLOSURE_POINTS) expect(within(dialog).getByText(point)).toBeInTheDocument()
    expect(within(dialog).getByText(/not isolated pilot speech/)).toBeInTheDocument()
    expect(within(dialog).getByText(/only while TrackAudio reports your PTT/)).toBeInTheDocument()
    expect(within(dialog).getByText(/Nothing is uploaded/)).toBeInTheDocument()

    const accept = within(dialog).getByRole("button", { name: "Start recording" })
    expect(accept).toBeDisabled()
    expect(bridge.called("startRecording")).toHaveLength(0)
    await user.click(within(dialog).getByRole("checkbox"))
    await user.click(accept)
    await waitFor(() => expect(bridge.called("startRecording")).toHaveLength(1))
    // The value sent is the checkbox the user ticked, not a constant.
    expect(bridge.called("startRecording")[0].args).toEqual([true])
    // The recording indicator and the live section are views of the native status event.
    expect(await screen.findByTestId("recording-indicator")).toBeInTheDocument()
    expect(await screen.findByTestId("live-section")).toBeInTheDocument()
  })

  it("never picks a microphone on the user's behalf", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.setStatus(readyStatus())
    render(<Harness bridge={bridge} />)
    await waitFor(() => expect(next()).toBeEnabled(), { timeout: 3000 })
    await user.click(next())
    const trigger = await screen.findByRole("combobox", { name: /microphone/i })
    expect(trigger).toHaveTextContent(/Choose the microphone/)
    // canStart from native alone is not enough: no microphone, no way on to Start.
    await user.type(screen.getByLabelText("Your callsign"), "EKCH_APP")
    expect(next()).toBeDisabled()
    expect(screen.getByTestId("cannot-continue")).toHaveTextContent("Choose a microphone.")
  })

  it("asks which TrackAudio to record when more than one is running", async () => {
    const bridge = new FakeBridge()
    bridge.candidates = [
      { pid: 1, startTimeMs: 1, exePath: "C:\\TA1\\TrackAudio.exe", name: "TrackAudio.exe", childPids: [] },
      { pid: 2, startTimeMs: 2, exePath: "C:\\TA2\\TrackAudio.exe", name: "TrackAudio.exe", childPids: [] },
    ]
    render(<Harness bridge={bridge} />)
    expect(await screen.findByRole("combobox", { name: /TrackAudio process/i })).toBeInTheDocument()
    expect(screen.getByText(/never records system-wide audio/)).toBeInTheDocument()
  })

  it("guides through TrackAudio, you, the log and a final check, and Back keeps what was chosen", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    render(<Harness bridge={bridge} />)
    const steps = await screen.findByTestId("record-steps")
    expect(within(steps).getByRole("button", { name: /TrackAudio/ })).toHaveAttribute("aria-current", "step")
    expect(await screen.findByTestId("source-TrackAudio process")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: /start recording/i })).toBeNull()
    await toStartStep(user)
    expect(within(steps).getByRole("button", { name: /Start/ })).toHaveAttribute("aria-current", "step")
    expect(screen.getByTestId("sources")).toHaveTextContent("Disk space")
    expect(screen.getByText("EKCH_APP")).toBeInTheDocument()
    await user.click(screen.getByRole("button", { name: "Back" }))
    await user.click(screen.getByRole("button", { name: "Back" }))
    expect(screen.getByLabelText("Your callsign")).toHaveValue("EKCH_APP")
  })

  it("does not move past TrackAudio until native has found it", async () => {
    const bridge = new FakeBridge()
    bridge.sourceOverrides = { process: { state: "waiting", detail: "TrackAudio was not found. Start TrackAudio, then press Retry." } }
    render(<Harness bridge={bridge} />)
    await waitFor(() => expect(bridge.status.state).toBe("preflight"))
    expect(screen.getByRole("button", { name: "Next" })).toBeDisabled()
    expect(screen.getByTestId("cannot-continue")).toHaveTextContent(/Start TrackAudio/)
  })

  it("shows the unsupported-OS state and offers no Start", async () => {
    const bridge = new FakeBridge()
    bridge.environment = { ...bridge.environment, captureSupported: false, unsupportedReason: "Needs Windows 11 build 20348 or newer. This PC is on build 19045." }
    render(<Harness bridge={bridge} />)
    const alert = await screen.findByTestId("unsupported-os")
    expect(alert).toHaveTextContent(/build 19045/)
    expect(screen.queryByRole("button", { name: /start recording/i })).toBeNull()
    expect(bridge.called("startPreflight")).toHaveLength(0)
  })

  it("renders live PTT, RX callsigns, gaps and the stop button from the native status", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    bridge.setStatus(
      idleStatus({
        state: "degraded",
        sessionId: "s",
        elapsedMs: 3_725_000,
        controllerCallsign: "EKCH_APP",
        pttActive: true,
        txGateOpen: true,
        activeRx: [{ callsign: "SAS123", frequencyHz: 119_800_000 }],
        gapCount: 2,
      }),
    )
    render(<Harness bridge={bridge} />)
    expect(await screen.findByTestId("elapsed")).toHaveTextContent("1:02:05")
    expect(screen.getByText("PTT pressed")).toBeInTheDocument()
    expect(screen.getByTestId("active-rx")).toHaveTextContent("SAS123")
    expect(screen.getByText("RX (mixed)")).toBeInTheDocument()
    expect(within(screen.getByTestId("live-section")).getByText("2 gaps")).toBeInTheDocument()
    expect(screen.getByTestId("recording-indicator")).toHaveTextContent(/with gaps/i)
    await user.click(screen.getByRole("button", { name: "Stop recording" }))
    await waitFor(() => expect(bridge.called("stopRecording")).toHaveLength(1))
  })
})

describe("RecordPanel and a crashed session (native reports `recoverable` while idle)", () => {
  it("treats recoverable like idle: the setup form is there and recording can be prepared and started", async () => {
    const user = userEvent.setup()
    const onOpenLibrary = vi.fn()
    const bridge = new FakeBridge()
    bridge.setStatus(idleStatus({ state: "recoverable" }))
    render(<Harness bridge={bridge} onOpenLibrary={onOpenLibrary} />)
    await screen.findByTestId("recoverable-notice")
    await waitFor(() => expect(bridge.status.state).toBe("preflight"))
    // A notice, not a dead end (it survives the move from `recoverable` to `preflight`).
    const notice = screen.getByTestId("recoverable-notice")
    expect(notice).toHaveTextContent(/can be recovered/i)
    await user.click(within(notice).getByRole("button", { name: "Open Library" }))
    expect(onOpenLibrary).toHaveBeenCalled()

    // Not blocked: the setup, the preflight and Start are all available.
    await toStartStep(user)
    await waitFor(() => expect(screen.getByRole("button", { name: /start recording/i })).toBeEnabled(), { timeout: 3000 })
    expect(bridge.called("startPreflight").length).toBeGreaterThan(0)
    expect(screen.queryByTestId("recorder-result")).toBeNull()
  })

  it("keeps the notice while a crashed session exists even though the recorder has moved on to preflight", async () => {
    const bridge = new FakeBridge()
    render(<Harness bridge={bridge} recoverableCount={1} />)
    await waitFor(() => expect(bridge.status.state).toBe("preflight"))
    expect(await screen.findByTestId("recoverable-notice")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Next" })).toBeInTheDocument()
  })

  it("shows no notice when nothing needs recovering, and drops it once the Library says it was recovered", async () => {
    const bridge = new FakeBridge()
    const { rerender } = render(<Harness bridge={bridge} recoverableCount={1} />)
    expect(await screen.findByTestId("recoverable-notice")).toBeInTheDocument()
    rerender(<Harness bridge={bridge} recoverableCount={0} />)
    expect(screen.queryByTestId("recoverable-notice")).toBeNull()
  })
})

describe("RecordPanel when the SDK or voice is not ready (native still lets Start through)", () => {
  async function ready(bridge: FakeBridge) {
    const user = userEvent.setup()
    render(<Harness bridge={bridge} />)
    await toStartStep(user)
    await waitFor(() => expect(screen.getByRole("button", { name: /start recording/i })).toBeEnabled(), { timeout: 3000 })
    return user
  }

  it("warns before Start and again in the disclosure dialog, and still records when the user accepts", async () => {
    const bridge = new FakeBridge()
    bridge.sourceOverrides = { sdk: { state: "waiting", detail: null }, voice: { state: "waiting", detail: null } }
    const user = await ready(bridge)
    const warning = await screen.findByTestId("source-warning")
    expect(warning).toHaveTextContent(/SDK is not connected/)
    expect(warning).toHaveTextContent(/transmissions will NOT be saved/)
    expect(warning).toHaveTextContent(/no callsign or frequency information/)

    await user.click(screen.getByRole("button", { name: /start recording/i }))
    const dialog = await screen.findByTestId("disclosure-dialog")
    expect(within(dialog).getByTestId("disclosure-source-warning")).toHaveTextContent(/NOT be saved/)
    await user.click(within(dialog).getByRole("checkbox"))
    await user.click(within(dialog).getByRole("button", { name: "Start recording" }))
    await waitFor(() => expect(bridge.called("startRecording")).toHaveLength(1))
  })

  it("says what is lost when only voice is missing", async () => {
    const bridge = new FakeBridge()
    bridge.sourceOverrides = { voice: { state: "waiting", detail: null } }
    await ready(bridge)
    const warning = await screen.findByTestId("source-warning")
    expect(warning).toHaveTextContent(/not connected to voice/)
    expect(warning).not.toHaveTextContent(/SDK is not connected/)
  })

  it("shows no warning, in the panel or the dialog, when both are ready", async () => {
    const bridge = new FakeBridge()
    const user = await ready(bridge)
    expect(screen.queryByTestId("source-warning")).toBeNull()
    await user.click(screen.getByRole("button", { name: /start recording/i }))
    const dialog = await screen.findByTestId("disclosure-dialog")
    expect(within(dialog).queryByTestId("disclosure-source-warning")).toBeNull()
  })

  it("missingSourceWarnings is empty for ready sources and names each missing one", () => {
    const ok = { state: "ready" }
    expect(missingSourceWarnings({ sdk: ok, voice: ok })).toEqual([])
    expect(missingSourceWarnings(null)).toEqual([])
    expect(missingSourceWarnings({ sdk: { state: "lost" }, voice: ok })).toHaveLength(1)
    expect(missingSourceWarnings({ sdk: ok, voice: { state: "waiting" } })[0]).toMatch(/voice/)
    expect(missingSourceWarnings({ sdk: { state: "error" }, voice: { state: "error" } })).toHaveLength(2)
  })
})

describe("disclosure acceptance reaches native", () => {
  it("the fake (like native) rejects start_recording without an accepted disclosure", async () => {
    const bridge = new FakeBridge()
    bridge.setStatus(readyStatus())
    await expect(bridge.startRecording(false)).rejects.toMatchObject({ code: "invalid-argument" })
    expect(bridge.status.state).toBe("preflight")
    await expect(bridge.startRecording(true)).resolves.toMatchObject({ state: "recording" })
  })
})

describe("recorder status store", () => {
  it("a 5 Hz status stream never re-renders the component that owns the recorder", () => {
    const bridge = new FakeBridge()
    bridge.setStatus(idleStatus({ state: "completed" }))
    let renders = 0
    renderHook(() => {
      renders++
      return useRecorder(bridge)
    })
    const settled = renders
    // Native keeps emitting in completed and failed until the next preflight.
    act(() => {
      for (let i = 0; i < 50; i++) bridge.setStatus({ elapsedMs: i * 200 })
    })
    expect(renders).toBe(settled)
  })

  it("a component re-renders only when the value it selected changes", async () => {
    const { useRecorderSelector, selectState, selectIsRecording } = await import("./recorder-store")
    const bridge = new FakeBridge()
    bridge.setStatus(idleStatus({ state: "completed" }))
    const renders = { state: 0, recording: 0 }
    const { result } = renderHook(() => {
      const recorder = useRecorder(bridge)
      return recorder
    })
    renderHook(() => {
      renders.state++
      return useRecorderSelector(result.current.store, selectState)
    })
    renderHook(() => {
      renders.recording++
      return useRecorderSelector(result.current.store, selectIsRecording)
    })
    await waitFor(() => expect(result.current.store.getSnapshot().status?.state).toBe("completed"))
    const before = { ...renders }
    act(() => {
      for (let i = 0; i < 20; i++) bridge.setStatus({ elapsedMs: i })
    })
    expect(renders).toEqual(before) // same state, same recording flag: nothing re-rendered
    act(() => bridge.setStatus({ state: "recording" }))
    expect(renders.state).toBe(before.state + 1)
    expect(renders.recording).toBe(before.recording + 1)
    act(() => bridge.setStatus({ state: "degraded" }))
    expect(renders.state).toBe(before.state + 2)
    expect(renders.recording).toBe(before.recording + 1) // still recording: unchanged for this selector
  })
})

describe("QuitDialog", () => {
  it("offers stop-and-quit or cancel when quitting during a recording", async () => {
    const user = userEvent.setup()
    const bridge = new FakeBridge()
    render(<QuitDialog bridge={bridge} />)
    bridge.emitQuitRequested(true)
    const dialog = await screen.findByTestId("quit-dialog")
    await user.click(within(dialog).getByRole("button", { name: /keep recording/i }))
    expect(bridge.called("confirmQuit")[0].args).toEqual([false])

    bridge.emitQuitRequested(true)
    const again = await screen.findByTestId("quit-dialog")
    await user.click(within(again).getByRole("button", { name: /stop recording and quit/i }))
    expect(bridge.called("confirmQuit")[1].args).toEqual([true])
  })

  it("does not claim the window stays in the tray (a tray Quit shows the window first, and Cancel leaves it visible)", async () => {
    const bridge = new FakeBridge()
    render(<QuitDialog bridge={bridge} />)
    bridge.emitQuitRequested(true)
    const dialog = await screen.findByTestId("quit-dialog")
    expect(dialog).not.toHaveTextContent(/tray/i)
    expect(dialog).toHaveTextContent(/Keep recording leaves it running/)
  })

  it("renders nothing without a bridge", () => {
    render(<QuitDialog bridge={null} />)
    expect(screen.queryByTestId("quit-dialog")).toBeNull()
  })
})
