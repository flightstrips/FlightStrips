import { describe, expect, it } from "vitest"
import { TransmissionIndex, formatFrequency, matchesQuery } from "./transmission-index"
import type { Gap, Transmission } from "./types"

let n = 0
const tx = (over: Partial<Transmission>): Transmission => ({
  id: `x-${++n}`,
  direction: "RX",
  callsign: "SAS123",
  frequenciesHz: [119_800_000],
  startMs: 0,
  endMs: 1000,
  source: "trackaudio-sdk",
  audioTrack: "rx",
  attribution: "mixed",
  endReason: "observed-end",
  timingQuality: "event-arrival",
  uncertain: false,
  ...over,
})
const ptt = (over: Partial<Transmission>) => tx({ direction: "TX", audioTrack: "tx", attribution: "ptt-gated-microphone", callsign: "EKCH_APP", ...over })

describe("TransmissionIndex", () => {
  const rx1 = tx({ id: "rx-1", startMs: 1000, endMs: 5000 })
  const rx2 = tx({ id: "rx-2", callsign: "DLH9", startMs: 3000, endMs: 4000 }) // inside rx1: overlap
  const rx3 = tx({ id: "rx-3", callsign: "KLM2", startMs: 10_000, endMs: null }) // still open at the end
  const tx1 = ptt({ id: "tx-1", startMs: 4500, endMs: 6000 })
  const gaps: Gap[] = [{ stream: "rx", startMs: 7000, endMs: 8000, reason: "source-lost" }, { stream: "sdk", startMs: 20_000, endMs: null, reason: "sdk-disconnect" }]
  const idx = new TransmissionIndex([rx3, tx1, rx2, rx1], gaps, 30_000)

  it("sorts by start and closes open intervals at the session duration", () => {
    expect(idx.items.map((i) => i.t.id)).toEqual(["rx-1", "rx-2", "tx-1", "rx-3"])
    expect(idx.items[3].endMs).toBe(30_000)
  })

  it("activeAt returns who is transmitting at t, split by direction; the end instant is exclusive", () => {
    expect(idx.activeAt(500)).toEqual({ rx: [], tx: [], overlap: false })
    expect(idx.activeAt(1000).rx.map((t) => t.id)).toEqual(["rx-1"])
    const at = idx.activeAt(3500)
    expect(at.rx.map((t) => t.id)).toEqual(["rx-1", "rx-2"])
    expect(at.overlap).toBe(true)
    expect(idx.activeAt(4000).rx.map((t) => t.id)).toEqual(["rx-1"]) // rx-2 ended exactly at 4000
    const both = idx.activeAt(4700)
    expect(both.rx.map((t) => t.id)).toEqual(["rx-1"])
    expect(both.tx.map((t) => t.id)).toEqual(["tx-1"])
    expect(both.overlap).toBe(true) // RX and TX at once
    expect(idx.activeAt(5000).rx).toEqual([])
    expect(idx.activeAt(25_000).rx.map((t) => t.id)).toEqual(["rx-3"])
  })

  it("finds a long interval even when many short ones start after it", () => {
    const long = tx({ id: "long", startMs: 0, endMs: 100_000 })
    const shorts = Array.from({ length: 50 }, (_, i) => tx({ id: `s${i}`, startMs: 1000 + i * 10, endMs: 1005 + i * 10 }))
    const big = new TransmissionIndex([long, ...shorts], [], 100_000)
    expect(big.activeAt(90_000).rx.map((t) => t.id)).toEqual(["long"])
  })

  it("reports overlap ranges (merged) and the peak count", () => {
    expect(idx.overlaps()).toEqual([
      { startMs: 3000, endMs: 4000, count: 2 },
      { startMs: 4500, endMs: 5000, count: 2 },
    ])
  })

  it("lays overlapping intervals of one direction on separate rows", () => {
    const rx = idx.lane("RX")
    expect(rx.rows).toBe(2)
    expect(rx.items.map((i) => [i.t.id, i.row])).toEqual([["rx-1", 0], ["rx-2", 1], ["rx-3", 0]])
    expect(idx.lane("TX")).toMatchObject({ rows: 1 })
  })

  it("reports capture gaps separately from silence", () => {
    expect(idx.gapAt(7500)?.gap.reason).toBe("source-lost")
    expect(idx.gapAt(6500)).toBeUndefined() // silence, not a gap
    expect(idx.gapAt(8000)).toBeUndefined()
    expect(idx.gapAt(29_000)?.gap.stream).toBe("sdk") // open gap runs to the end
  })

  it("finds the next interval start", () => {
    expect(idx.nextStartAfter(1000)?.t.id).toBe("rx-2")
    expect(idx.nextStartAfter(10_000)).toBeUndefined()
  })

  it("an empty index is harmless", () => {
    const e = new TransmissionIndex([], [], 0)
    expect(e.isEmpty).toBe(true)
    expect(e.activeAt(0)).toEqual({ rx: [], tx: [], overlap: false })
    expect(e.overlaps()).toEqual([])
  })
})

describe("matchesQuery (metadata filter only)", () => {
  const t = tx({ callsign: "SAS123", frequenciesHz: [119_800_000, 121_500_000], activeTransmitters: ["SAS123", "NOZ941"] })
  it("matches callsign fragments, case-insensitively, including other active transmitters", () => {
    expect(matchesQuery(t, "sas")).toBe(true)
    expect(matchesQuery(t, "noz")).toBe(true)
    expect(matchesQuery(t, "klm")).toBe(false)
    expect(matchesQuery(t, "")).toBe(true)
  })
  it("matches frequencies as MHz or Hz", () => {
    expect(matchesQuery(t, "119.8")).toBe(true)
    expect(matchesQuery(t, "121.500")).toBe(true)
    expect(matchesQuery(t, "119800000")).toBe(true)
    expect(matchesQuery(t, "118.")).toBe(false)
    expect(formatFrequency(119_800_000)).toBe("119.800")
  })
})
