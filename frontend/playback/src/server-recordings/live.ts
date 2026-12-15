import type { Session } from "@/core/types"
import { fetchRecordingJson, RecordingApiError } from "./api"
import { RecordingDecoder, sharedSession, validRecordingHeader } from "./decode"
import { recordingErrorMessage } from "./errors"

/** A recording being written is polled this often (the plugin uploads every few seconds). */
export const LIVE_POLL_MS = 5000
/** A recording whose plugin has stopped uploading without ending it may still resume; check it less often. */
export const STALE_POLL_MS = 30_000
export const MAX_RETRY_MS = 60_000
/**
 * Reads after the end: activity the server stored but still held back, or wrote just after the end, arrives on these.
 * The feed reads this many times more after it first sees the end, and for as long as the server reports `pending`.
 */
export const SETTLE_READS = 2
/** A recording found ended on open that ended longer ago than this is complete as loaded. */
export const SETTLED_AFTER_MS = 30_000
/**
 * An interrupted recording may resume when the plugin reconnects, so it is followed. One that has saved nothing for
 * this long is treated as finished and opens as a normal replay.
 */
export const STALE_INTERRUPTED_MS = 10 * 60_000
/** A live read that has not finished in this long (a stalled response body) fails and is retried. */
export const LIVE_REQUEST_TIMEOUT_MS = 30_000
/** Each consecutive timeout doubles the next read's deadline up to this, so a slow link can still finish a large page. */
export const LIVE_REQUEST_TIMEOUT_MAX_MS = 120_000

/** A live read that did not finish before its deadline. Its text suits a one-off open; a poll says it retries. */
export class LiveTimeoutError extends Error {
  constructor() { super("The recording server did not answer in time. Try opening the session again.") }
}

export interface LivePage {
  name: string
  startedAt: number
  endedAt: number | null
  controllerCallsign?: string
  /** How the recording reached the server ("plugin" or "upload"); the decoder ignores anything else. */
  source?: unknown
  status: "recording" | "complete" | "interrupted"
  capturedThrough: number
  events: unknown[]
  cursor: string
  more: boolean
  /** Stored activity inside the returned window is held back for now; absent from older backends. */
  pending?: boolean
  /** The server's clock when it read the page (Unix ms); absent from older backends. */
  serverTime?: number
}

export function decodeLivePage(value: unknown, expectedId: string): LivePage {
  if (!validRecordingHeader(value, expectedId) || !Array.isArray(value.events) || typeof value.cursor !== "string" || !value.cursor
    || typeof value.more !== "boolean" || !["recording", "complete", "interrupted"].includes(String(value.status))
    || (value.pending !== undefined && typeof value.pending !== "boolean")
    || (value.serverTime !== undefined && (typeof value.serverTime !== "number" || !Number.isFinite(value.serverTime)))
    || typeof value.capturedThrough !== "number" || !Number.isFinite(value.capturedThrough)) {
    throw new Error("The server returned an unreadable recording.")
  }
  return value as unknown as LivePage
}

export interface LiveFeedHandlers {
  /**
   * A newer snapshot of the session, or a new status. `ended`: the recording is complete and no further updates follow.
   * `status` is the server's: `interrupted` while the plugin has stopped uploading without ending the recording.
   */
  onUpdate: (session: Session, ended: boolean, status: LivePage["status"]) => void
  /** The recording was deleted, or replaced, on the server. Polling has stopped. */
  onGone: (message: string) => void
  /** null once updates arrive again after a failure. */
  onError?: (message: string | null) => void
}

export interface LiveFeedOptions {
  apiUrl: string
  id: string
  accountKey: string
  /** Another controller's recording, followed by an approved reviewer: every read names its owner. */
  owner?: string | null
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
  /** The server has reported the end. */
  private serverEnded = false
  /** Reads since the end was first reported; the feed is finished after SETTLE_READS more without `pending`. */
  private readsAfterEnd = 0
  private pending = false
  private endedAt: number | null = null
  private capturedThrough = 0
  private finished = false
  /** The recording had already ended when it was opened. */
  private endedAtOpen = false
  /** Pages applied to the decoder that no update has reported yet (a later page of the same read may fail). */
  private dirty = false
  private status: LivePage["status"] = "recording"
  private reportedStatus: LivePage["status"] = "recording"
  private handlers: LiveFeedHandlers | null = null
  private timer: ReturnType<typeof setTimeout> | null = null
  private request: AbortController | null = null
  private offVisible: (() => void) | null = null
  private failures = 0
  /** Consecutive reads that hit their deadline; each one doubles the next deadline. */
  private timeouts = 0
  private stopped = false
  /** Server clock minus this device's clock, from the last page; age checks use server time. */
  private clockOffset = 0
  private readonly options: LiveFeedOptions
  private readonly visibility: NonNullable<LiveFeedOptions["visibility"]>

  constructor(options: LiveFeedOptions) {
    this.options = options
    this.visibility = options.visibility ?? documentVisibility()
  }

  get isEnded(): boolean {
    return this.finished
  }

  private serverNow(): number {
    return Date.now() + this.clockOffset
  }

  /** One page, failing as retryable (not as stopped) when the response does not finish in time. */
  private async fetchPage(token: string, signal: AbortSignal): Promise<LivePage> {
    const request = new AbortController()
    const forward = () => request.abort()
    signal.addEventListener("abort", forward)
    let timedOut = false
    const deadline = Math.min(LIVE_REQUEST_TIMEOUT_MAX_MS, LIVE_REQUEST_TIMEOUT_MS * 2 ** this.timeouts)
    const timer = setTimeout(() => { timedOut = true; request.abort() }, deadline)
    try {
      // Unlike the library, live pages need no owner echo: recording ids are unique across owners, so a backend that ignores owner answers 404.
      const params = [
        this.options.owner ? `owner=${encodeURIComponent(this.options.owner)}` : "",
        this.cursor ? `cursor=${encodeURIComponent(this.cursor)}` : "",
      ].filter(Boolean)
      const query = params.length ? `?${params.join("&")}` : ""
      const page = decodeLivePage(await fetchRecordingJson(this.options.apiUrl, `/${encodeURIComponent(this.options.id)}/live${query}`, token, request.signal), this.options.id)
      this.timeouts = 0
      return page
    } catch (error) {
      if (timedOut && !signal.aborted) {
        // The same page is asked for again; give it longer in case the link is slow rather than stalled.
        this.timeouts++
        throw new LiveTimeoutError()
      }
      throw error
    } finally {
      clearTimeout(timer)
      signal.removeEventListener("abort", forward)
    }
  }

  /**
   * Reads every page available now. With `pauseWhenHidden`, a read that has more pages stops between pages once the
   * tab is hidden and returns false; the next poll continues from the last page applied.
   */
  private async read(signal: AbortSignal, pauseWhenHidden = false): Promise<boolean> {
    for (let pages = 0; ; pages++) {
      if (pages > 0 && pauseWhenHidden && this.visibility.hidden()) return false
      const token = await this.options.getToken()
      if (signal.aborted) throw new DOMException("Live updates stopped.", "AbortError")
      const page = await this.fetchPage(token, signal)
      if (signal.aborted) throw new DOMException("Live updates stopped.", "AbortError")
      if (page.serverTime !== undefined) this.clockOffset = page.serverTime - Date.now()
      this.decoder ??= new RecordingDecoder(page, this.options.id, this.options.accountKey)
      const end = this.decoder.end
      this.decoder.extend(page.endedAt, page.capturedThrough)
      this.decoder.append(page.events)
      // A quiet period still moves the end of the timeline.
      if (page.events.length > 0 || this.decoder.end !== end) this.dirty = true
      this.cursor = page.cursor
      this.capturedThrough = page.capturedThrough
      this.status = page.status
      this.pending = page.pending ?? false
      if (page.endedAt !== null) {
        this.serverEnded = true
        this.endedAt = page.endedAt
      }
      if (!page.more) break
    }
    if (this.serverEnded) {
      this.readsAfterEnd++
      if (this.readsAfterEnd > SETTLE_READS && !this.pending) this.finished = true
    }
    return true
  }

  /**
   * Interrupted for longer than STALE_INTERRUPTED_MS: the plugin is not coming back to it, and nothing on the server
   * ends it. Checked on open and after every read, so a recording abandoned while it is followed finishes the same way
   * as one opened after it was abandoned.
   */
  private finishIfAbandoned() {
    // Rows the server still holds back would be lost to this view; keep reading until they arrive.
    if (!this.serverEnded && !this.pending && this.status === "interrupted" && this.serverNow() - this.capturedThrough > STALE_INTERRUPTED_MS) this.finished = true
  }

  private snapshot(): Session {
    return sharedSession(this.decoder!.session(!this.finished), this.options.owner ?? null)
  }

  /** Everything saved so far. */
  async load(signal: AbortSignal): Promise<{ session: Session; ended: boolean }> {
    await this.read(signal)
    // A recording that ended a while ago has nothing left to settle.
    if (this.serverEnded && !this.pending && this.endedAt !== null && this.serverNow() - this.endedAt > SETTLED_AFTER_MS) this.finished = true
    this.finishIfAbandoned()
    this.endedAtOpen = this.serverEnded
    this.dirty = false
    this.reportedStatus = this.status
    return { session: this.snapshot(), ended: this.finished }
  }

  /** The recording had already ended when it was opened (it was only settling). */
  get endedWhenOpened(): boolean {
    return this.endedAtOpen
  }

  /** The server's status as last read. */
  get currentStatus(): LivePage["status"] {
    return this.status
  }

  /** Poll for new data until the recording ends or `stop` is called. */
  start(handlers: LiveFeedHandlers) {
    if (this.stopped || this.handlers) return
    this.handlers = handlers
    if (!this.finished) this.schedule(LIVE_POLL_MS)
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

  private nextDelay(): number {
    // Settling after the end: quickly at first, then less often while a long transaction holds rows back.
    if (this.serverEnded) return this.readsAfterEnd <= SETTLE_READS * 3 ? LIVE_POLL_MS : STALE_POLL_MS
    return this.status === "recording" ? LIVE_POLL_MS : STALE_POLL_MS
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
      const complete = await this.read(request.signal, true)
      if (this.stopped || request.signal.aborted) return
      if (complete) this.finishIfAbandoned()
      if (this.failures) this.handlers?.onError?.(null)
      this.failures = 0
      if (this.dirty || this.finished || this.status !== this.reportedStatus) {
        this.dirty = false
        this.reportedStatus = this.status
        this.handlers?.onUpdate(this.snapshot(), this.finished, this.status)
      }
      if (this.finished) return
      this.schedule(this.nextDelay())
    } catch (error) {
      if (this.stopped || request.signal.aborted) return
      if (error instanceof RecordingApiError && (error.status === 404 || error.status === 409 || error.status === 400)) {
        // 400: the server no longer understands the cursor (for example after an upgrade); retrying cannot help.
        const handlers = this.handlers
        this.stop()
        const owner = this.options.owner
        handlers?.onGone(error.status !== 404 ? "This session changed on the server. Open it again."
          : owner ? `This session is no longer shared with you, or CID ${owner} deleted it.` : "This session was deleted from the server.")
        return
      }
      this.failures++
      this.handlers?.onError?.(error instanceof LiveTimeoutError
        ? "The recording server did not answer in time. Retrying."
        : recordingErrorMessage(error, "Live updates are unavailable. Retrying."))
      this.schedule(Math.min(MAX_RETRY_MS, LIVE_POLL_MS * 2 ** this.failures))
    } finally {
      if (this.request === request) this.request = null
    }
  }
}
