import { afterEach, describe, expect, it, vi } from "vitest"
import { parseRecording, type RecordingWorkerResult } from "./parse"

afterEach(() => vi.unstubAllGlobals())

describe("server recording worker", () => {
  it("terminates parsing on cancellation and ignores a late worker result", async () => {
    const worker = { postMessage: vi.fn(), terminate: vi.fn(), onmessage: null as ((event: MessageEvent<RecordingWorkerResult>) => void) | null, onerror: null, onmessageerror: null }
    vi.stubGlobal("Worker", class { constructor() { return worker } })
    const controller = new AbortController()
    const blob = new Blob(["{}"])
    const result = parseRecording(blob, "recording", "account", controller.signal)
    expect(worker.postMessage).toHaveBeenCalledWith({ blob, id: "recording", accountKey: "account" })
    controller.abort()
    await expect(result).rejects.toMatchObject({ name: "AbortError" })
    expect(worker.terminate).toHaveBeenCalledOnce()
    worker.onmessage?.({ data: { type: "error", message: "late error" } } as MessageEvent<RecordingWorkerResult>)
    expect(worker.terminate).toHaveBeenCalledOnce()
  })

  it("decodes and transfers compact positions through the actual worker module", async () => {
    const posted: RecordingWorkerResult[] = []
    const transfer = vi.fn((message: RecordingWorkerResult) => { posted.push(message) })
    const fake = { postMessage: transfer, onmessage: null as ((event: { data: { blob: Blob; id: string; accountKey: string } }) => Promise<void>) | null }
    vi.stubGlobal("self", fake)
    await import("@/workers/serverRecordingWorker")
    const blob = await new Response(JSON.stringify({ version: 1, id: "recording", name: "EKDK_CTR", startedAt: 0, endedAt: 10000,
      events: [{ time: 5000, type: "position", callsign: "SAS123", data: { lat: 55, lon: 12, altitude: 10000, speed: 250, heading: 350 } }],
    })).blob()
    await fake.onmessage!({ data: { blob, id: "recording", accountKey: "account" } })
    const result = posted[0]
    expect(result.type).toBe("done")
    if (result.type !== "done") throw new Error("Expected worker success")
    expect(result.summary.serverRecording).toEqual({ id: "recording", accountKey: "account", startedAt: expect.any(Number) })
    expect(result.tracks[0].time).toBeInstanceOf(Float64Array)
    expect([...result.tracks[0].time]).toEqual([5])
    expect(transfer.mock.calls[0]).toHaveLength(2)
  })
})
