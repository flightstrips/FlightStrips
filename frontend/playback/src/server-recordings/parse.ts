import type { CompactTrack, Session, SessionSummary } from "@/core/types"
import { expandTrack } from "@/core/trackCodec"
import { decodeRecording } from "./decode"

export type RecordingWorkerResult =
  | { type: "done"; summary: SessionSummary; tracks: CompactTrack[] }
  | { type: "error"; message: string }

/** Large archives are decoded away from rendering; cancellation terminates the worker immediately. */
export async function parseRecording(blob: Blob, id: string, accountKey: string, signal: AbortSignal): Promise<Session> {
  const abort = () => new DOMException("Opening the recording was cancelled.", "AbortError")
  const inline = async () => {
    const text = await blob.text()
    if (signal.aborted) throw abort()
    return decodeRecording(JSON.parse(text), id, accountKey)
  }
  if (signal.aborted) throw abort()
  if (typeof Worker === "undefined") return inline()
  let worker: Worker
  try { worker = new Worker(new URL("../workers/serverRecordingWorker.ts", import.meta.url), { type: "module" }) }
  catch { return inline() }
  return new Promise<Session>((resolve, reject) => {
    let finished = false
    const finish = (action: () => void) => {
      if (finished) return
      finished = true
      worker.terminate()
      signal.removeEventListener("abort", cancel)
      action()
    }
    const cancel = () => finish(() => reject(abort()))
    signal.addEventListener("abort", cancel, { once: true })
    worker.onmessage = (event: MessageEvent<RecordingWorkerResult>) => {
      const data = event.data
      finish(() => {
        if (data.type === "error") reject(new Error(data.message))
        else {
          try { resolve({ ...data.summary, tracks: data.tracks.map(expandTrack) }) }
          catch { reject(new Error("The recording worker returned unreadable data.")) }
        }
      })
    }
    worker.onerror = () => finish(() => { inline().then(resolve, reject) })
    worker.onmessageerror = () => finish(() => reject(new Error("The recording worker returned unreadable data.")))
    try { worker.postMessage({ blob, id, accountKey }) }
    catch { finish(() => { inline().then(resolve, reject) }) }
  })
}
