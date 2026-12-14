import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { alignment, detail, manifest, SESSION_ID } from "@/test/capture-fixtures"
import { AlignmentSaver, OFFSET_SAVE_DELAY_MS } from "./alignment-saver"
import { FakeBridge } from "./fake-bridge"

const OTHER = "11111111-1111-4111-8111-111111111111"

function setup() {
  const bridge = new FakeBridge()
  bridge.sessions.set(SESSION_ID, detail({ manifest: manifest() }))
  bridge.sessions.set(OTHER, detail({ manifest: manifest({ sessionId: OTHER }) }))
  const errors: unknown[] = []
  const saver = new AlignmentSaver(() => bridge, (_id, err) => errors.push(err))
  const writes = () => bridge.called("setRadarAlignment").map((c) => c.args as [string, { logDateUtc: string | null; manualOffsetMs: number }])
  return { bridge, saver, errors, writes }
}

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
})

describe("AlignmentSaver", () => {
  it("debounces fine-offset nudges into one write of the latest value", async () => {
    const { saver, writes } = setup()
    saver.schedule(SESSION_ID, alignment({ manualOffsetMs: 1000 }))
    await vi.advanceTimersByTimeAsync(300)
    saver.schedule(SESSION_ID, alignment({ manualOffsetMs: 2000 }))
    await vi.advanceTimersByTimeAsync(OFFSET_SAVE_DELAY_MS - 1)
    expect(writes()).toHaveLength(0)
    await vi.advanceTimersByTimeAsync(2)
    expect(writes()).toHaveLength(1)
    expect(writes()[0][1].manualOffsetMs).toBe(2000)
  })

  it("an alignment confirmed in the dialog is never overwritten by a nudge that was still waiting to be saved", async () => {
    const { saver, writes } = setup()
    // The user nudged the offset (computed from the OLD date) ...
    saver.schedule(SESSION_ID, alignment({ logDateUtc: "2026-12-03", manualOffsetMs: 1000 }))
    await vi.advanceTimersByTimeAsync(100)
    // ... and then confirmed a corrected date in the dialog before the debounce fired.
    await saver.saveNow(SESSION_ID, alignment({ logDateUtc: "2026-12-04", manualOffsetMs: 0 }))
    await vi.advanceTimersByTimeAsync(2000)
    expect(writes().map((w) => w[1].logDateUtc)).toEqual(["2026-12-04"]) // the stale nudge was dropped, not written afterwards
  })

  it("writes one recording's pending nudge before another recording's alignment", async () => {
    const { saver, writes } = setup()
    saver.schedule(SESSION_ID, alignment({ manualOffsetMs: 1000 }))
    await saver.saveNow(OTHER, alignment({ manualOffsetMs: 0 }))
    await vi.advanceTimersByTimeAsync(1000)
    expect(writes().map((w) => [w[0], w[1].manualOffsetMs])).toEqual([
      [SESSION_ID, 1000],
      [OTHER, 0],
    ])
  })

  it("never has two writes in flight: a second one starts only after the first settled", async () => {
    const { bridge, saver, writes } = setup()
    let release!: () => void
    const original = bridge.setRadarAlignment
    bridge.setRadarAlignment = (async (...args: Parameters<typeof original>) => {
      const r = await original(...args)
      if (writes().length === 1) await new Promise<void>((resolve) => (release = resolve)) // hold the first write
      return r
    }) as typeof original
    saver.schedule(SESSION_ID, alignment({ manualOffsetMs: 1000 }))
    void saver.flush()
    const second = saver.saveNow(SESSION_ID, alignment({ manualOffsetMs: 0 }))
    await vi.advanceTimersByTimeAsync(50)
    expect(writes()).toHaveLength(1) // the confirmed alignment waits for the nudge to land
    release()
    await second
    expect(writes().map((w) => w[1].manualOffsetMs)).toEqual([1000, 0])
  })

  it("reports a failed background write once and rejects a failed explicit one", async () => {
    const { bridge, saver, errors } = setup()
    bridge.failNext("setRadarAlignment", "io", "Disk is read-only.")
    saver.schedule(SESSION_ID, alignment({ manualOffsetMs: 1000 }))
    await vi.advanceTimersByTimeAsync(OFFSET_SAVE_DELAY_MS + 10)
    expect(errors).toHaveLength(1)
    bridge.failNext("setRadarAlignment", "io", "Disk is read-only.")
    await expect(saver.saveNow(SESSION_ID, alignment())).rejects.toMatchObject({ message: "Disk is read-only." })
    expect(errors).toHaveLength(1)
    // A failure does not wedge the queue.
    await expect(saver.saveNow(SESSION_ID, alignment())).resolves.toBeUndefined()
  })

  it("discard drops a nudge for a deleted recording instead of failing later", async () => {
    const { saver, writes, errors } = setup()
    saver.schedule(SESSION_ID, alignment({ manualOffsetMs: 1000 }))
    saver.discard(SESSION_ID)
    await vi.advanceTimersByTimeAsync(2000)
    expect(writes()).toHaveLength(0)
    expect(errors).toHaveLength(0)
  })
})
