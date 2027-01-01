import { describe, expect, it } from "vitest"
import { decodeAudio, timelineOfRecording } from "./audio"

const start = Date.UTC(2026, 11, 14, 18)
const clip = { id: `received-${start + 1000}`, stream: "received", startedAt: start + 1000, durationMs: 90_000 }
const heard = { direction: "received", callsign: "SAS123", frequencies: [118_105_000], startedAt: start + 1000, endedAt: start + 3000, endReason: "released" }

describe("radio audio of a server recording", () => {
  it("places clips and transmissions on the session's own timeline", () => {
    const read = async () => new ArrayBuffer(0)
    const audio = decodeAudio({
      version: 1,
      clips: [clip, { id: `transmitted-${start + 5000}`, stream: "transmitted", startedAt: start + 5000, durationMs: 2000 }],
      transmissions: [heard, { direction: "transmitted", frequencies: [], startedAt: start + 5000, endedAt: start + 7000, endReason: "link-lost" }],
    })
    const timeline = timelineOfRecording(audio, "open-1", start, "EKCH_A_APP", read)
    expect(timeline).toMatchObject({ sessionId: "open-1", gaps: [], readMedia: read, durationMs: Infinity })
    expect(timeline.chunks).toMatchObject([
      { stream: "rx", path: clip.id, startMs: 1000, durationMs: 90_000 },
      { stream: "tx", path: `transmitted-${start + 5000}`, startMs: 5000, durationMs: 2000 },
    ])
    expect(timeline.transmissions).toMatchObject([
      { id: "rx-0", direction: "RX", callsign: "SAS123", frequenciesHz: [118_105_000], startMs: 1000, endMs: 3000, endReason: "observed-end", uncertain: false },
      { id: "tx-1", direction: "TX", callsign: "EKCH_A_APP", frequenciesHz: [], startMs: 5000, endMs: 7000, endReason: "disconnect", uncertain: true },
    ])
  })

  it("has no place for audio from before the session, and starts a call that runs into it at its start", () => {
    const at = (startedAt: number, endedAt: number) => ({ ...heard, direction: "received" as const, startedAt, endedAt })
    const early = { ...clip, stream: "received" as const, startedAt: start - 5000, durationMs: 5000 }
    const timeline = timelineOfRecording({ clips: [early, { ...early, durationMs: 9000 }], transmissions: [at(start - 5000, start), at(start - 2000, start + 3000)] }, "open-1", start, null, undefined)
    expect(timeline.chunks).toMatchObject([{ startMs: -5000, durationMs: 9000 }]) // its sound keeps its own moment
    expect(timeline.transmissions).toMatchObject([{ startMs: 0, endMs: 3000 }])
  })

  it("leaves out entries it cannot read and keeps the rest", () => {
    const audio = decodeAudio({
      clips: [clip, null, { ...clip, id: "../other" }, { ...clip, durationMs: 0 }, { ...clip, stream: "other" }, { ...clip, startedAt: "1" }],
      transmissions: [heard, 5, { ...heard, endedAt: start }, { ...heard, frequencies: ["x"] }, { ...heard, callsign: 1 }, { ...heard, direction: "both" }],
    })
    expect(audio).toEqual({ clips: [clip], transmissions: [heard] })
  })

  it("refuses an answer that is not a list of audio", () => {
    for (const value of [null, [], "x", {}, { clips: [] }, { clips: {}, transmissions: [] }]) expect(() => decodeAudio(value)).toThrow("unreadable radio audio")
  })
})
