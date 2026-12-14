/// <reference lib="webworker" />
/**
 * Module web worker: streams a recording through the parser off the main thread and transfers the
 * compact (typed-array) result back. Aborting is done by the importer terminating the worker.
 */
import { blobChunks, parseByteChunks } from '../core/parser'
import { transferablesOf } from '../core/trackCodec'
import type { ImportStartMessage, ImportWorkerMessage } from './importMessages'

const ctx = self as unknown as {
  postMessage(message: ImportWorkerMessage, transfer?: Transferable[]): void
  onmessage: ((ev: MessageEvent<ImportStartMessage>) => void) | null
}

ctx.onmessage = async (ev) => {
  const msg = ev.data
  if (!msg || msg.type !== 'start') return
  try {
    const result = await parseByteChunks(blobChunks(msg.file), {
      name: msg.name,
      totalBytes: msg.file.size,
      onProgress: (progress) => ctx.postMessage({ type: 'progress', progress }),
    })
    ctx.postMessage(
      { type: 'done', summary: result.summary, tracks: result.tracks, headerCount: result.headerCount },
      transferablesOf(result.tracks),
    )
  } catch (err) {
    const e = err as { name?: string; message?: string }
    ctx.postMessage({ type: 'error', name: e?.name ?? 'Error', message: e?.message ?? String(err) })
  }
}
