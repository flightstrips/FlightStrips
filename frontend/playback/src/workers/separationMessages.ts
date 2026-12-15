import type { CompactTrack } from '../core/types'
import type { ScopedAirspaceVolume } from '../separation/airspace'
import type { AerodromeSettings, SepContextData } from '../separation/aerodrome'
import type { FinalConfig, FinalRunwayInput } from '../separation/finals'
import type { SepScanResult, SepWarningMargins } from '../separation/types'

/** main -> worker */
export interface SeparationStartMessage {
  type: 'start'
  /** Echoed in every reply so the main thread can ignore replies of a superseded scan. */
  id: number
  tracks: CompactTrack[]
  session: { startTime: number; endTime: number }
  context: SepContextData
  aerodrome: AerodromeSettings
  airspace?: readonly ScopedAirspaceVolume[]
  /** Reduced separation on final: sector runway ends + configuration (absent = rule off, e.g. no sector). */
  finals?: { runways: FinalRunwayInput[]; config: FinalConfig }
  margins: SepWarningMargins
  stepSeconds?: number
}
export interface SeparationAbortMessage {
  type: 'abort'
  id: number
}
export type SeparationRequest = SeparationStartMessage | SeparationAbortMessage

/** worker -> main */
export type SeparationReply =
  | { type: 'progress'; id: number; fraction: number }
  | { type: 'done'; id: number; result: SepScanResult }
  | { type: 'error'; id: number; name: string; message: string }
