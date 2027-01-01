import { act, cleanup, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import { TransportBar } from "@/components/TransportBar"
import { PlaybackEngine, type EngineClock } from "@/lib/playback-engine"
import { detail } from "@/test/capture-fixtures"
import { CAPTURE_TIME_MAPPING, mappingOf, type ClockMapping } from "./clock-map"
import type { SchedulerStatus } from "./scheduler"
import type { TransportAudioInput } from "./TransportAudio"
import { TransmissionIndex } from "./transmission-index"
import { DEFAULT_GAINS } from "./types"
import { IDLE_AUDIO_STATUS } from "./use-audio-playback"

const clock: EngineClock = { now: () => 0, raf: () => 1, caf: () => {} }
const d = detail()
const index = () => new TransmissionIndex(d.transmissions, d.gaps, d.manifest.durationMs)

function setup(opts: { time?: number; mapping?: ClockMapping; range?: [number, number]; status?: Partial<SchedulerStatus>; onGainsChange?: () => void; findAircraft?: (c: string) => string | undefined; onSelectAircraft?: (id: string) => void; rx?: boolean; tx?: boolean; seekLeadMs?: number; live?: boolean } = {}) {
  const mapping = opts.mapping ?? CAPTURE_TIME_MAPPING
  const engine = new PlaybackEngine(clock)
  const [start, end] = opts.range ?? [0, 180]
  engine.setRange(start, end, opts.time ?? start)
  if (opts.live) {
    engine.setLive(true)
    engine.goLive()
  }
  const audio: TransportAudioInput = {
    index: index(),
    mapping,
    gains: DEFAULT_GAINS,
    onGainsChange: opts.onGainsChange ?? (() => {}),
    status: { ...IDLE_AUDIO_STATUS, ...opts.status },
    hasRx: opts.rx ?? true,
    hasTx: opts.tx ?? true,
    seekLeadMs: opts.seekLeadMs,
    findAircraft: opts.findAircraft,
    onSelectAircraft: opts.onSelectAircraft,
  }
  render(
    <TooltipProvider>
      <TransportBar engine={engine} enabled audio={audio} />
    </TooltipProvider>,
  )
  return engine
}

describe("transport audio UI", () => {
  it("draws RX and TX lanes, marks overlaps, uncertain intervals and capture gaps", () => {
    setup()
    const lanes = screen.getByTestId("transmission-lanes")
    const intervals = within(lanes).getAllByTestId("lane-interval")
    expect(intervals.filter((i) => i.getAttribute("data-direction") === "RX")).toHaveLength(2)
    expect(intervals.filter((i) => i.getAttribute("data-direction") === "TX")).toHaveLength(1)
    expect(intervals.filter((i) => i.getAttribute("data-uncertain") === "true")).toHaveLength(1)
    expect(within(lanes).getAllByTestId("lane-overlap")).toHaveLength(1) // RX 21-24 s over TX 20-22 s
    expect(within(lanes).getAllByTestId("lane-gap")).toHaveLength(1) // distinct from silence, which draws nothing
  })

  it("shows who is active at the playhead, with RX labelled as mixed audio and the overlap flagged", () => {
    setup({ time: 21.5 })
    expect(screen.getByTestId("active-rx")).toHaveTextContent("RX (mixed)")
    expect(screen.getByTestId("active-rx")).toHaveTextContent("DLH9AB")
    expect(screen.getByTestId("active-tx")).toHaveTextContent("EKCH_APP")
    expect(screen.getByText("Overlap")).toBeInTheDocument()
  })

  it("distinguishes a capture gap from silence", () => {
    setup({ time: 101 })
    expect(screen.getByTestId("gap-indicator")).toHaveTextContent(/source-lost/)
  })

  it("shows no gap indicator and no one talking during plain silence", () => {
    setup({ time: 60 })
    expect(screen.queryByTestId("gap-indicator")).toBeNull()
    expect(screen.getByTestId("active-rx")).toHaveTextContent("none")
  })

  it("says so when the playhead is outside the recording", () => {
    // Radar clock 1000 s is the recording start; the engine range starts 30 s earlier.
    setup({ mapping: mappingOf({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 0 }), range: [970, 1200], time: 980 })
    expect(screen.getByText(/Outside the recording/)).toBeInTheDocument()
  })

  it("lists transmissions accessibly and clicking one seeks the radar clock to its start", async () => {
    const user = userEvent.setup()
    const engine = setup({ mapping: mappingOf({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: -10_000 }), range: [990, 1200], time: 990 })
    await user.click(screen.getByTestId("transmissions-button"))
    const list = await screen.findByRole("list", { name: "Transmissions" })
    const rows = within(list).getAllByRole("button")
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveAccessibleName(/RX \(mixed audio\) SAS123 119\.800/)
    await user.click(within(list).getByRole("button", { name: /TX \(your microphone\) EKCH_APP/ }))
    // capture 20 s at offset -10 s => log clock 1000 + (20 - (-10)) = 1030
    expect(engine.time).toBeCloseTo(1030, 5)
    expect(within(list).getByRole("button", { name: /DLH9AB.*uncertain/ })).toBeInTheDocument()
  })

  it("starts a little before the selected transmission when its audio must be fetched first", async () => {
    const user = userEvent.setup()
    const engine = setup({ seekLeadMs: 1000, time: 100 })
    await user.click(screen.getByTestId("transmissions-button"))
    const call = await screen.findByRole("button", { name: /TX \(your microphone\) EKCH_APP/ })
    await user.click(call)
    expect(engine.time).toBeCloseTo(20, 5) // paused: it is fetched before Play
    act(() => engine.play())
    await user.click(call)
    expect(engine.time).toBeCloseTo(19, 5)
  })

  it.each([["stalled", /radar clock stopped/], ["blocked", /Press Play again/]] as const)("says when audio is %s, but not while it waits for new data of a live session", (reason, text) => {
    setup({ status: { reason } })
    expect(screen.getByTestId("audio-note")).toHaveTextContent(text)
    cleanup()
    const engine = setup({ status: { reason }, live: true })
    expect(screen.queryByTestId("audio-note")).toBeNull()
    act(() => engine.seek(10))
    expect(screen.getByTestId("audio-note")).toBeInTheDocument()
  })

  it("the callsign/frequency filter narrows the list and never touches the audio gains", async () => {
    const user = userEvent.setup()
    const onGainsChange = vi.fn()
    setup({ onGainsChange })
    await user.click(screen.getByTestId("transmissions-button"))
    await user.type(await screen.findByPlaceholderText("Filter by callsign or frequency"), "dlh")
    const list = screen.getByRole("list", { name: "Transmissions" })
    expect(within(list).getAllByRole("button")).toHaveLength(1)
    expect(onGainsChange).not.toHaveBeenCalled()
  })

  it("mutes RX and TX independently", async () => {
    const user = userEvent.setup()
    const onGainsChange = vi.fn()
    setup({ onGainsChange })
    await user.click(screen.getByRole("button", { name: "Mute RX" }))
    expect(onGainsChange).toHaveBeenLastCalledWith({ rx: { ...DEFAULT_GAINS.rx, muted: true }, tx: DEFAULT_GAINS.tx })
    await user.click(screen.getByRole("button", { name: "Mute TX" }))
    expect(onGainsChange).toHaveBeenLastCalledWith({ rx: DEFAULT_GAINS.rx, tx: { ...DEFAULT_GAINS.tx, muted: true } })
  })

  it("explains muted-above-2x, pitch-shifted 2x and blocked audio", () => {
    setup({ status: { reason: "speed", rate: 5 } })
    expect(screen.getByTestId("audio-note")).toHaveTextContent(/muted above 2×/)
  })

  it("labels 2x as pitch shifted and unverified", () => {
    setup({ status: { reason: "playing", audible: true, rate: 2, pitchShifted: true } })
    expect(screen.getByTestId("audio-note")).toHaveTextContent(/pitch shifted and unverified/)
  })

  it("selects the aircraft whose callsign is transmitting when it is on the radar", async () => {
    const user = userEvent.setup()
    const onSelectAircraft = vi.fn()
    setup({ time: 14, findAircraft: (c) => (c === "SAS123" ? "track-1" : undefined), onSelectAircraft })
    await user.click(screen.getByRole("button", { name: /SAS123, on the radar/ }))
    expect(onSelectAircraft).toHaveBeenCalledWith("track-1")
  })

  it("a recording with only RX shows no TX controls", () => {
    setup({ tx: false })
    expect(screen.queryByRole("button", { name: /Mute TX/ })).toBeNull()
    expect(screen.queryByTestId("active-tx")).toBeNull()
  })
})

describe("TransportBar without audio", () => {
  it("renders none of the audio UI", () => {
    const engine = new PlaybackEngine(clock)
    engine.setRange(0, 100)
    render(
      <TooltipProvider>
        <TransportBar engine={engine} enabled />
      </TooltipProvider>,
    )
    expect(screen.queryByTestId("timeline-lanes")).toBeNull()
    expect(screen.queryByTestId("active-transmissions")).toBeNull()
    expect(screen.queryByRole("group", { name: "Radio audio" })).toBeNull()
  })
})
