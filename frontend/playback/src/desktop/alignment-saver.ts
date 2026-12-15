import type { DesktopBridge } from "./bridge"
import type { RadarAlignment } from "./types"

/** How long after the last fine-offset change it is written to native. */
export const OFFSET_SAVE_DELAY_MS = 500

interface Pending {
  sessionId: string
  alignment: RadarAlignment
  timer: ReturnType<typeof setTimeout>
}

/**
 * Every `set_radar_alignment` call of the open recording goes through here, one at a time and in the order it was asked for.
 *
 *  - A fine-offset nudge is debounced (`schedule`); an alignment confirmed in the dialog is written at once (`saveNow`).
 *  - `saveNow` DROPS a pending nudge for the same recording: it was computed from the previous alignment, and writing it
 *    after the confirmed one (it fires up to `OFFSET_SAVE_DELAY_MS` later) would silently put the old date or zone back.
 *  - Writes are chained, so two native commands for one session are never in flight together and cannot land out of order.
 */
export class AlignmentSaver {
  private pending: Pending | null = null
  private tail: Promise<unknown> = Promise.resolve()

  constructor(
    private readonly bridge: () => DesktopBridge | null,
    private readonly onError: (sessionId: string, err: unknown) => void,
  ) {}

  private write(sessionId: string, alignment: RadarAlignment): Promise<void> {
    const run = this.tail.then(() => {
      const b = this.bridge()
      if (!b) return undefined
      return b.setRadarAlignment(sessionId, alignment).then(() => undefined)
    })
    this.tail = run.catch(() => undefined)
    return run
  }

  /** Debounced write of a fine-offset change (replaces an earlier pending one for the same recording). */
  schedule(sessionId: string, alignment: RadarAlignment) {
    if (this.pending && this.pending.sessionId !== sessionId) this.flush()
    if (this.pending) clearTimeout(this.pending.timer)
    const timer = setTimeout(() => this.flush(), OFFSET_SAVE_DELAY_MS)
    this.pending = { sessionId, alignment, timer }
  }

  /** Write a pending nudge now (the app is closing the recording or the page). */
  flush(): Promise<void> {
    const p = this.pending
    if (!p) return this.tail.then(() => undefined)
    this.pending = null
    clearTimeout(p.timer)
    return this.write(p.sessionId, p.alignment).catch((err) => this.onError(p.sessionId, err))
  }

  /** Write a confirmed alignment now; rejects with native's error. Supersedes a pending nudge of the same recording. */
  saveNow(sessionId: string, alignment: RadarAlignment): Promise<void> {
    if (this.pending) {
      if (this.pending.sessionId === sessionId) {
        clearTimeout(this.pending.timer)
        this.pending = null
      } else void this.flush()
    }
    return this.write(sessionId, alignment)
  }

  /** The recording is gone (deleted): a nudge for it can only fail. */
  discard(sessionId: string) {
    if (this.pending?.sessionId !== sessionId) return
    clearTimeout(this.pending.timer)
    this.pending = null
  }
}
