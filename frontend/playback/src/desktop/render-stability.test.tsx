import { render, renderHook } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import { TooltipProvider } from "@/components/ui/tooltip"
import { TransportBar } from "@/components/TransportBar"
import { TransmissionIndex } from "@/audio/transmission-index"
import { DEFAULT_GAINS } from "@/audio/types"
import { IDLE_AUDIO_STATUS } from "@/audio/use-audio-playback"
import type { AircraftState } from "@/lib/core-types"
import { PlaybackEngine, type EngineClock } from "@/lib/playback-engine"
import { alignment, detail, manifest } from "@/test/capture-fixtures"
import { makeSession } from "@/test/fixtures"
import { buildPlayback } from "./capture-playback"
import { sameSet, useCaptureAudioView } from "./use-capture-audio-view"

const clock: EngineClock = { now: () => 0, raf: () => 1, caf: () => {} }

// A recording aligned to a log that starts at engine second 1000 = capture 0, so engine 1021.5 is capture 21.5 s, where RX
// DLH9AB (21-24 s) and TX EKCH_APP (20-22 s) are both active.
const radar = makeSession({ id: "r", startTime: 1000, endTime: 1100 })
const d = detail({ manifest: manifest({ radar: { state: "attached", path: "radar/euroscope.txt", alignment: alignment({ firstLogTimeSeconds: 1000, firstLogTimeCaptureOffsetMs: 0 }) } }) })
const capture = buildPlayback(d, radar, null)
const source = { timeline: capture.timeline, mapping: capture.mapping, aligned: true }
const aircraft = (trackId: string, callsign: string) => ({ trackId, callsign }) as unknown as AircraftState
const setGains = () => {}
const select = () => {}

function viewArgs(index: TransmissionIndex, states: readonly AircraftState[], time = 1021.5) {
  return [source, { index, gains: DEFAULT_GAINS, setGains, status: IDLE_AUDIO_STATUS }, time, states, select] as const
}

describe("capture audio view keeps its identities across the 250 ms traffic updates", () => {
  it("talkingIds, findAircraft and the transport props are the same objects while their content is unchanged", () => {
    const index = new TransmissionIndex(d.transmissions, d.gaps, d.manifest.durationMs)
    const { result, rerender } = renderHook((p: { states: readonly AircraftState[]; time: number }) => useCaptureAudioView(...viewArgs(index, p.states, p.time)), {
      initialProps: { states: [aircraft("t1", "DLH9AB"), aircraft("t2", "SAS123")], time: 1021.5 },
    })
    const first = result.current
    expect(first.talkingIds).toEqual(new Set(["t1"]))
    expect(first.transportAudio).toBeDefined()

    // The controller publishes a NEW array (and the clock moves) four times a second; nothing the memoised pieces see changes.
    for (let i = 1; i <= 5; i++) rerender({ states: [aircraft("t1", "DLH9AB"), aircraft("t2", "SAS123")], time: 1021.5 + i * 0.25 })
    expect(result.current.talkingIds).toBe(first.talkingIds)
    expect(result.current.transportAudio).toBe(first.transportAudio)
    expect(result.current.transportAudio!.findAircraft).toBe(first.transportAudio!.findAircraft)
    expect(result.current.transportAudio!.onSelectAircraft).toBe(first.transportAudio!.onSelectAircraft)
  })

  it("starts a selected transmission early only when its audio is read from a server", () => {
    const index = new TransmissionIndex(d.transmissions, d.gaps, d.manifest.durationMs)
    const [, ...rest] = viewArgs(index, [])
    const lead = (timeline: typeof source.timeline) => renderHook(() => useCaptureAudioView({ ...source, timeline }, ...rest)).result.current.transportAudio!.seekLeadMs
    expect(lead(source.timeline)).toBe(0)
    expect(lead({ ...source.timeline, readMedia: async () => new ArrayBuffer(0) })).toBe(1000)
  })

  it("still looks aircraft up in the LATEST traffic, and replaces talkingIds only when its members change", () => {
    const index = new TransmissionIndex(d.transmissions, d.gaps, d.manifest.durationMs)
    const { result, rerender } = renderHook((p: { states: readonly AircraftState[] }) => useCaptureAudioView(...viewArgs(index, p.states)), {
      initialProps: { states: [aircraft("t2", "SAS123")] as readonly AircraftState[] },
    })
    const find = result.current.transportAudio!.findAircraft!
    expect(result.current.talkingIds).toBeUndefined() // DLH9AB is not on the radar yet
    expect(find("dlh9ab")).toBeUndefined()
    const before = result.current.talkingIds

    rerender({ states: [aircraft("t2", "SAS123"), aircraft("t1", "DLH9AB")] })
    expect(find("dlh9ab")).toBe("t1") // same function, fresh data
    expect(find("DLH9AB")).toBe("t1")
    expect(result.current.talkingIds).toEqual(new Set(["t1"]))
    expect(result.current.talkingIds).not.toBe(before)
    const now = result.current.talkingIds

    rerender({ states: [aircraft("t1", "DLH9AB"), aircraft("t2", "SAS123")] }) // reordered, same members
    expect(result.current.talkingIds).toBe(now)
    rerender({ states: [aircraft("t2", "SAS123")] }) // it left the radar
    expect(result.current.talkingIds).toBeUndefined()
  })

  it("sameSet compares members, not identity", () => {
    expect(sameSet(new Set(["a", "b"]), new Set(["b", "a"]))).toBe(true)
    expect(sameSet(new Set(["a"]), new Set(["a", "b"]))).toBe(false)
    expect(sameSet(undefined, undefined)).toBe(true)
    expect(sameSet(new Set(["a"]), undefined)).toBe(false)
  })
})

describe("transmission lanes in the transport bar", () => {
  function Harness({ index, states, time }: { index: TransmissionIndex; states: readonly AircraftState[]; time: number }) {
    const view = useCaptureAudioView(...viewArgs(index, states, time))
    return (
      <TooltipProvider>
        <TransportBar engine={engine} enabled audio={view.transportAudio} />
      </TooltipProvider>
    )
  }
  const engine = new PlaybackEngine(clock)
  engine.setRange(capture.range.start, capture.range.end, 1021.5)

  it("do not re-render when only the aircraft list or the clock changes, and do when their data changes", () => {
    const index = new TransmissionIndex(d.transmissions, d.gaps, d.manifest.durationMs)
    // Lanes call index.overlaps() once per render: the call count is the render count.
    const overlaps = vi.spyOn(index, "overlaps")
    const { rerender } = render(<Harness index={index} states={[aircraft("t2", "SAS123")]} time={1021.5} />)
    const initial = overlaps.mock.calls.length
    expect(initial).toBeGreaterThan(0)

    for (let i = 1; i <= 8; i++) rerender(<Harness index={index} states={[aircraft("t2", "SAS123"), aircraft(`t${i + 10}`, `ZZZ${i}`)]} time={1021.5 + i * 0.25} />)
    expect(overlaps.mock.calls.length).toBe(initial)

    // Control: a different index (another recording) does redraw them.
    const other = new TransmissionIndex(d.transmissions, d.gaps, d.manifest.durationMs)
    const otherOverlaps = vi.spyOn(other, "overlaps")
    rerender(<Harness index={other} states={[]} time={1021.5} />)
    expect(otherOverlaps.mock.calls.length).toBeGreaterThan(0)
  })
})
