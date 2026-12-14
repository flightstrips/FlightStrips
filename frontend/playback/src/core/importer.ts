import type { ParseResult, Session } from './types'
import { abortError, blobChunks, parseByteChunks } from './parser'
import { expandSession } from './trackCodec'
import type { ImportStartMessage, ImportWorkerMessage } from '../workers/importMessages'

export type ImportErrorCode = 'empty' | 'not-a-recording' | 'worker' | 'read'

export class ImportError extends Error {
  readonly code: ImportErrorCode
  constructor(code: ImportErrorCode, message: string, cause?: unknown) {
    super(message, cause === undefined ? undefined : { cause })
    this.code = code
    this.name = 'ImportError'
  }
}

function sessionName(file: { name?: string }): string {
  const name = typeof file.name === 'string' ? file.name : ''
  return name.replace(/\.[^./\\]+$/, '') || name || 'Recording'
}

/** Validate a parse result and turn it into the public Session. */
function finalize(result: ParseResult): Session {
  if (result.headerCount === 0) {
    throw new ImportError(
      'not-a-recording',
      'No "[hh:mm:ss ...]" message headers were found, so this does not look like a EuroScope message log.',
    )
  }
  if (result.tracks.length === 0) {
    result.summary.diagnostics.warnings.push('No aircraft position reports (@N/@S/@Y or #ST) were found in this recording.')
  }
  return expandSession(result)
}

/**
 * Import a EuroScope message-log recording entirely in the browser.
 *
 * Runs in a module web worker (the file is streamed, never fully copied into JS strings). If Workers
 * are unavailable it falls back to parsing on the calling thread with the same code. `onProgress`
 * receives a fraction in [0,1]. Aborting rejects with an `AbortError` DOMException.
 */
export async function importRecording(
  file: File,
  onProgress?: (progress: number) => void,
  signal?: AbortSignal,
): Promise<Session> {
  if (signal?.aborted) throw abortError()
  if (file.size === 0) throw new ImportError('empty', 'The selected file is empty.')
  if (typeof Worker === 'undefined') return importRecordingInline(file, onProgress, signal)

  let worker: Worker
  try {
    worker = new Worker(new URL('../workers/importWorker.ts', import.meta.url), { type: 'module' })
  } catch {
    return importRecordingInline(file, onProgress, signal)
  }
  return new Promise<Session>((resolve, reject) => {
    let finished = false
    let gotMessage = false
    const finish = (fn: () => void) => {
      if (finished) return
      finished = true
      signal?.removeEventListener('abort', onAbort)
      worker.terminate()
      fn()
    }
    const onAbort = () => finish(() => reject(abortError()))
    signal?.addEventListener('abort', onAbort, { once: true })
    worker.onmessage = (ev: MessageEvent<ImportWorkerMessage>) => {
      gotMessage = true
      const m = ev.data
      if (m.type === 'progress') {
        if (!finished) onProgress?.(m.progress)
      } else if (m.type === 'done') {
        finish(() => {
          try {
            onProgress?.(1)
            resolve(finalize({ summary: m.summary, tracks: m.tracks, headerCount: m.headerCount }))
          } catch (err) {
            reject(err)
          }
        })
      } else if (m.type === 'error') {
        finish(() => reject(m.name === 'AbortError' ? abortError() : new ImportError('read', m.message)))
      }
    }
    worker.onerror = (ev: ErrorEvent) => {
      if (!gotMessage && !finished && !signal?.aborted) {
        // The worker script failed to load/start (no message ever arrived): parse on this thread instead.
        finish(() => {
          importRecordingInline(file, onProgress, signal).then(resolve, reject)
        })
        return
      }
      finish(() => reject(new ImportError('worker', ev.message || 'The import worker failed to start.', ev.error)))
    }
    worker.onmessageerror = () => {
      finish(() => reject(new ImportError('worker', 'The import worker sent an unreadable message.')))
    }
    const start: ImportStartMessage = { type: 'start', file, name: sessionName(file) }
    try {
      worker.postMessage(start)
    } catch (err) {
      finish(() => reject(new ImportError('worker', 'The file could not be handed to the import worker.', err)))
    }
  })
}

/** Same parser on the calling thread (fallback when Workers are unavailable; also used by tests). */
export async function importRecordingInline(
  file: Blob & { name?: string },
  onProgress?: (progress: number) => void,
  signal?: AbortSignal,
): Promise<Session> {
  if (signal?.aborted) throw abortError()
  if (file.size === 0) throw new ImportError('empty', 'The selected file is empty.')
  let result: ParseResult
  try {
    result = await parseByteChunks(blobChunks(file), {
      name: sessionName(file),
      totalBytes: file.size,
      onProgress,
      signal,
    })
  } catch (err) {
    if ((err as { name?: string })?.name === 'AbortError') throw err
    throw new ImportError('read', `The file could not be read: ${(err as Error)?.message ?? String(err)}`, err)
  }
  return finalize(result)
}
