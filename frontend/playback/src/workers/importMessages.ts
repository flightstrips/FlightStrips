import type { CompactTrack, SessionSummary } from '../core/types'

/** main -> worker */
export interface ImportStartMessage {
  type: 'start'
  file: Blob
  name: string
}

/** worker -> main */
export type ImportWorkerMessage =
  | { type: 'progress'; progress: number }
  | { type: 'done'; summary: SessionSummary; tracks: CompactTrack[]; headerCount: number }
  | { type: 'error'; name: string; message: string }
