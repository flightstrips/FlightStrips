/// <reference lib="webworker" />
import { compactTrack, transferablesOf } from "../core/trackCodec"
import { decodeRecording } from "../server-recordings/decode"
import type { RecordingWorkerResult } from "../server-recordings/parse"

const ctx = self as unknown as {
  postMessage(message: RecordingWorkerResult, transfer?: Transferable[]): void
  onmessage: ((event: MessageEvent<{ blob: Blob; id: string; accountKey: string }>) => void) | null
}

ctx.onmessage = async ({ data }) => {
  try {
    const { tracks, ...summary } = decodeRecording(JSON.parse(await data.blob.text()), data.id, data.accountKey)
    const compact = tracks.map(compactTrack)
    ctx.postMessage({ type: "done", summary, tracks: compact }, transferablesOf(compact))
  } catch (error) {
    ctx.postMessage({ type: "error", message: error instanceof Error ? error.message : "Could not read the recording." })
  }
}
