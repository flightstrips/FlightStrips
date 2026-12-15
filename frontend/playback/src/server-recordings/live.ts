import type { Session } from "@/core/types"
import { fetchRecordingJson, RecordingApiError } from "./api"
import { RecordingDecoder, validRecordingHeader } from "./decode"
import { recordingErrorMessage } from "./errors"

/** A recording being written is polled this often (the plugin uploads every few seconds). */
export const LIVE_POLL_MS = 5000
/** A recording whose plugin has stopped uploading without ending it may still resume; check it less often. */
export const STALE_POLL_MS = 30_000
export const MAX_RETRY_MS = 60_000

export interface LivePage {
  name: string
  startedAt: number
  endedAt: number | null
  controllerCallsign?: string
  status: "recording" | "complete" | "interrupted"
  capturedThrough: number
  events: unknown[]
  cursor: string
  more: boolean
}

export function decodeLivePage(value: unknown, expectedId: string): LivePage {
  if (!validRecordingHeader(value, expectedId) || !Array.isArray(value.events) || typeof value.cursor !== "string" || !value.cursor
    || typeof value.more !== "boolean" || !["recording", "complete", "interrupted"].includes(String(value.status))
    || typeof value.capturedThrough !== "number" || !Number.isFinite(value.capturedThrough)) {
    throw new Error("The server returned an unreadable recording.")
  }
  return value as unknown as LivePage
}

export interface LiveFeedHandlers {
  /** A newer snapshot of the session. `ended`: the recording is complete and no further updates follow. */
  onUpdate: (session: Session, ended: boolean) => void
  /** The recording was deleted, or replaced, on the server. Polling has stopped. */
  onGone: (message: string) => void
  /** null once updates arrive again after a failure. */
  onError?: (message: string | null) => void
}

export interface LiveFeedOptions {
  apiUrl: string
  id: string
  accountKey: string
  getToken: () => Promise<string>
  /** Defaults to the document's visibility: a hidden tab does not poll. */
  visibility?: { hidden: () => boolean; onVisible: (callback: () => void) => () => void }
}

function documentVisibility(): NonNullable<LiveFeedOptions["visibility"]> {
  return {
    hidden: () => typeof document !== "undefined" && document.visibilityState === "hidden",
    onVisible: (callback) => {
      if (typeof document === "undefined") return () => {}
      const listener = () => { if (document.visibilityState !== "hidden") callback() }
      document.addEventListener("visibilitychange", listener)
      return () => document.removeEventListener("visibilitychange", listener)
    },
  }
}

/**
 * Follows a server recording while it is written: the first `load` reads everything saved so far, `start` then asks
 * for what was added since, every few seconds, until the recording ends. Each update is a new session snapshot.
 */
export class LiveRecordingFeed {
  private decoder: RecordingDecoder | null = null
  private cursor = ""
  private ended = false
  private status: LivePage["status"] = "recording"
  private handlers: LiveFeedHandlers | null = null
  private timer: ReturnType<typeof setTimeout> | null = null
  private request: AbortController | null = null
  private offVisible: (() => void) | null = null
  private failures = 0
  private stopped = false
  private readonly options: LiveFeedOptions
  private readonly visibility: NonNullable<LiveFeedOptions["visibility"]>

  constructor(options: LiveFeedOptions) {
    this.options = options
    this.visibility = options.visibility ?? documentVisibility()
  }

  get isEnded(): boolean {
    return this.ended
  }

  /** Reads every page available now. Returns whether anything changed. */
  private async read(signal: AbortSignal): Promise<boolean> {
    let changed = false
    for (;;) {
      const token = await this.options.getToken()
      if (signal.aborted) throw new DOMException("Live updates stopped.", "AbortError")
      const query = this.cursor ? `?cursor=${encodeURIComponent(this.cursor)}` : ""
      const page = decodeLivePage(await fetchRecordingJson(this.options.apiUrl, `/${encodeURIComponent(this.options.id)}/live${query}`, token, signal), this.options.id)
      if (signal.aborted) throw new DOMException("Live updates stopped.", "AbortError")
      this.decoder ??= new RecordingDecoder(page, this.options.id, this.options.accountKey)
      const end = this.decoder.end
      this.decoder.extend(page.endedAt, page.capturedThrough)
      this.decoder.append(page.events)
      // A quiet period still moves the end of the timeline.
      changed ||= page.events.length > 0 || this.decoder.end !== end || (page.endedAt !== null && !this.ended)
      this.cursor = page.cursor
      this.status = page.status
      this.ended = page.endedAt !== null
      if (!page.more) return changed
    }
  }

  private snapshot(): Session {
    return this.decoder!.session(!this.ended)
  }

  /** Everything saved so far. */
  async load(signal: AbortSignal): Promise<{ session: Session; ended: boolean }> {
    await this.read(signal)
    return { session: this.snapshot(), ended: this.ended }
  }

  /** Poll for new data until the recording ends or `stop` is called. */
  start(handlers: LiveFeedHandlers) {
    if (this.stopped || this.handlers) return
    this.handlers = handlers
    if (!this.ended) this.schedule(LIVE_POLL_MS)
  }

  stop() {
    this.stopped = true
    this.handlers = null
    if (this.timer !== null) clearTimeout(this.timer)
    this.timer = null
    this.offVisible?.()
    this.offVisible = null
    this.request?.abort()
    this.request = null
  }

  private schedule(delay: number) {
    if (this.stopped) return
    this.timer = setTimeout(() => {
      this.timer = null
      void this.poll()
    }, delay)
  }

  private async poll() {
    if (this.stopped) return
    if (this.visibility.hidden()) {
      // Catch up at once when the controller comes back to the tab.
      this.offVisible = this.visibility.onVisible(() => {
        this.offVisible?.()
        this.offVisible = null
        void this.poll()
      })
      return
    }
    const request = new AbortController()
    this.request = request
    try {
      const changed = await this.read(request.signal)
      if (this.stopped || request.signal.aborted) return
      if (this.failures) this.handlers?.onError?.(null)
      this.failures = 0
      if (changed) this.handlers?.onUpdate(this.snapshot(), this.ended)
      if (this.ended) return
      this.schedule(this.status === "recording" ? LIVE_POLL_MS : STALE_POLL_MS)
    } catch (error) {
      if (this.stopped || request.signal.aborted) return
      if (error instanceof RecordingApiError && (error.status === 404 || error.status === 409)) {
        const handlers = this.handlers
        this.stop()
        handlers?.onGone(error.status === 404 ? "This session was deleted from the server." : "This session changed on the server. Open it again.")
        return
      }
      this.failures++
      this.handlers?.onError?.(recordingErrorMessage(error, "Live updates are unavailable. Retrying."))
      this.schedule(Math.min(MAX_RETRY_MS, LIVE_POLL_MS * 2 ** this.failures))
    } finally {
      if (this.request === request) this.request = null
    }
  }
}
