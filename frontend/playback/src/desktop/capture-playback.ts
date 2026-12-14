/**
 * Opening a desktop capture session for playback (RAD-02, PRD section 8).
 *
 *  detail (native)  +  radar log (esmedia fetch -> existing import worker -> IndexedDB cache keyed by the capture id)
 *      -> CapturePlayback: the Session the map shows, the engine range, the radar<->capture mapping and the audio timeline.
 *
 * A session with no log, or with a log that has no alignment yet, still opens: the engine then runs on capture time
 * [0, duration] with no aircraft, and `radarStatus` says what is missing so the UI can explain it.
 */
import { CAPTURE_TIME_MAPPING, coverageOf, engineRangeFor, mappingOf, type ClockMapping, type CoverageReport, type EngineRange } from "@/audio/clock-map"
import { timelineOf, type AudioTimeline } from "@/audio/types"
import { importRecording } from "@/core/importer"
import { loadSession, saveSession } from "@/core/storage"
import type { Session } from "@/lib/core-types"
import { firstReportTime } from "@/lib/track-index"
import { CAPTURE_CACHE_PREFIX, captureCacheId, isCaptureCacheId } from "./cache-id"
import type { DesktopBridge } from "./bridge"
import type { Manifest, RadarAlignment, SessionDetail } from "./types"

export { CAPTURE_CACHE_PREFIX, captureCacheId, isCaptureCacheId }

export type RadarStatus =
  | "awaiting-log" //     no log attached yet
  | "needs-alignment" //  log attached, date/zone/offset not confirmed yet
  | "aligned"
  | "load-failed" //      a log is attached but could not be read or parsed

export interface CapturePlayback {
  sessionId: string
  detail: SessionDetail
  /** What the map and engine show: the parsed radar log when aligned, otherwise an empty session on capture time. */
  session: Session
  /** The parsed log, even when it is not aligned yet (the alignment dialog needs its start time). */
  radar: Session | null
  radarStatus: RadarStatus
  radarError: string | null
  alignment: RadarAlignment | null
  /** Radar clock -> capture clock. Capture time itself when there is no alignment. */
  mapping: ClockMapping
  range: EngineRange
  /** Where the engine starts. */
  initialTime: number
  coverage: CoverageReport | null
  timeline: AudioTimeline
  /** Title for the session switcher. */
  name: string
  /** The radar cache could not be written (storage full): playback works, the log is re-read on the next open. */
  cacheWarning: string | null
}

export function captureName(m: Pick<Manifest, "controller" | "startedAtUtc">): string {
  const when = m.startedAtUtc.replace("T", " ").replace(/:\d\dZ$/, "Z").replace(/\.\d+Z$/, "Z")
  return `${m.controller || "Recording"} · ${when}`
}

/** A session with no aircraft: the engine and the map still need something to open. */
export function emptyCaptureSession(sessionId: string, name: string, durationMs: number): Session {
  return {
    id: captureCacheId(sessionId),
    name,
    importedAt: Date.now(),
    startTime: 0,
    endTime: Math.max(0, durationMs) / 1000,
    aircraftCount: 0,
    reportCount: 0,
    tracks: [],
    diagnostics: { totalMessages: 0, positionReports: 0, fastReports: 0, malformed: 0, unsupported: 0, warnings: [] },
  }
}

/** Pure: assemble the playback description from what native and the radar cache returned. */
export function buildPlayback(
  detail: SessionDetail,
  radar: Session | null,
  radarError: string | null,
  cacheWarning: string | null = null,
  /** Reuse the timeline when only the alignment changed, so the audio side does not reload anything. */
  reuseTimeline?: AudioTimeline,
): CapturePlayback {
  const m = detail.manifest
  const name = captureName(m)
  const stored = m.radar.alignment
  // An alignment that does not describe THIS log (a different log was attached since) must not be applied.
  const usable = !!radar && !!stored && Math.abs(stored.firstLogTimeSeconds - radar.startTime) < 0.5
  const alignment = usable ? stored : null
  let radarStatus: RadarStatus
  if (m.radar.state !== "attached") radarStatus = "awaiting-log"
  else if (radarError || !radar) radarStatus = "load-failed"
  else radarStatus = alignment ? "aligned" : "needs-alignment"

  const mapping = alignment ? mappingOf(alignment) : CAPTURE_TIME_MAPPING
  const aligned = radarStatus === "aligned" && !!radar && !!alignment
  const range = engineRangeFor(aligned ? mapping : null, aligned ? radar : null, m.durationMs)
  const session = aligned ? { ...radar!, id: captureCacheId(m.sessionId), name } : emptyCaptureSession(m.sessionId, name, m.durationMs)
  const first = aligned ? firstReportTime(radar!) : null
  const initialTime = Math.min(range.end, Math.max(range.start, first ?? range.start))
  return {
    sessionId: m.sessionId,
    detail,
    session,
    radar,
    radarStatus,
    radarError,
    alignment,
    mapping,
    range,
    initialTime,
    coverage: aligned ? coverageOf(mapping, radar!, m.durationMs) : null,
    timeline: reuseTimeline ?? timelineOf(detail),
    name,
    cacheWarning,
  }
}

/** The same session with a new alignment (after the dialog, or an offset nudge). Does not re-read the log. */
export function withAlignment(p: CapturePlayback, alignment: RadarAlignment | null): CapturePlayback {
  const detail: SessionDetail = { ...p.detail, manifest: { ...p.detail.manifest, radar: { ...p.detail.manifest.radar, alignment } } }
  return buildPlayback(detail, p.radar, p.radarError, p.cacheWarning, p.timeline)
}

// --- reading the radar snapshot ----------------------------------------------------------------

export interface FetchProgress {
  signal?: AbortSignal
  /** 0..1 */
  onProgress?: (fraction: number) => void
}

/** Largest range native answers in one response (IPC_CONTRACT section 5: 16 MiB). We ask for exactly that much. */
export const RADAR_RANGE_BYTES = 16 * 1024 * 1024

// `Content-Range: bytes 0-16777215/52428800`, or `bytes */0` (a 416 for an empty file).
function parseContentRange(h: string | null): { start: number; end: number; total: number } | { unsatisfiedTotal: number } | null {
  if (!h) return null
  const unsat = /^bytes \*\/(\d+)$/.exec(h.trim())
  if (unsat) return { unsatisfiedTotal: Number(unsat[1]) }
  const m = /^bytes (\d+)-(\d+)\/(\d+)$/.exec(h.trim())
  return m ? { start: Number(m[1]), end: Number(m[2]), total: Number(m[3]) } : null
}

/** Read one response body into parts, reporting the bytes as they arrive. */
async function readParts(res: Response, parts: Uint8Array<ArrayBuffer>[], onBytes: (n: number) => void): Promise<number> {
  if (!res.body) {
    const buf = new Uint8Array(await res.arrayBuffer())
    parts.push(buf)
    onBytes(buf.byteLength)
    return buf.byteLength
  }
  const reader = res.body.getReader()
  let n = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    parts.push(value as Uint8Array<ArrayBuffer>)
    n += value.byteLength
    onBytes(value.byteLength)
  }
  return n
}

/**
 * Read the radar snapshot from the `esmedia` protocol and return it as a File for the importer (which streams it from the
 * Blob inside its worker, so the log is never one JS string).
 *
 * Native answers a request WITHOUT `Range` from one whole in-memory read and refuses it above 512 MiB (413), and caps every
 * ranged answer at 16 MiB. So the snapshot is read as consecutive ranges of at most 16 MiB, each next one driven by the
 * `Content-Range` of the previous answer (a shorter answer is fine; the next range starts where it ended), and the Blob is
 * assembled from the parts. A server that ignores `Range` and answers 200 is read as a single body.
 */
export async function fetchRadarFile(url: string, opts: FetchProgress = {}): Promise<File> {
  const make = (parts: BlobPart[]) => new File(parts, "euroscope.txt", { type: "text/plain" })
  const parts: Uint8Array<ArrayBuffer>[] = []
  let offset = 0
  let total = -1
  for (;;) {
    const res = await fetch(url, { signal: opts.signal, headers: { Range: `bytes=${offset}-${offset + RADAR_RANGE_BYTES - 1}` } })
    if (res.status === 416) {
      // Nothing to read at this offset: only valid for an empty file (offset 0) or a file that ended exactly here.
      const cr = parseContentRange(res.headers.get("content-range"))
      const size = cr && "unsatisfiedTotal" in cr ? cr.unsatisfiedTotal : null
      if (size === offset) break
      throw new Error("The radar log could not be read from the recording (the range was refused).")
    }
    if (res.status === 200) {
      // The server ignored Range: this is the whole file (only valid as the first answer).
      if (offset !== 0) throw new Error("The radar log could not be read from the recording (unexpected reply).")
      const declared = Number(res.headers.get("content-length")) || 0
      let got = 0
      await readParts(res, parts, (n) => {
        got += n
        if (declared > 0) opts.onProgress?.(Math.min(1, got / declared))
      })
      break
    }
    if (res.status !== 206) throw new Error(`The radar log could not be read from the recording (HTTP ${res.status}).`)
    const cr = parseContentRange(res.headers.get("content-range"))
    if (!cr || "unsatisfiedTotal" in cr || cr.start !== offset || cr.end < cr.start) throw new Error("The radar log could not be read from the recording (bad range reply).")
    total = cr.total
    const want = cr.end - cr.start + 1
    const base = offset
    let inPart = 0
    const got = await readParts(res, parts, (n) => {
      inPart += n
      opts.onProgress?.(Math.min(1, (base + inPart) / Math.max(1, total)))
    })
    if (got !== want) throw new Error("The radar log could not be read from the recording (a part was cut short).")
    offset += got
    opts.onProgress?.(Math.min(1, offset / Math.max(1, total)))
    if (offset >= total) break
  }
  opts.onProgress?.(1)
  return make(parts)
}

export interface RadarDeps {
  loadCached: (id: string) => Promise<Session | undefined>
  saveCached: (s: Session) => Promise<void>
  fetchFile: (url: string, opts: FetchProgress) => Promise<File>
  importFile: (file: File, onProgress: (p: number) => void, signal?: AbortSignal) => Promise<Session>
}

export const defaultRadarDeps: RadarDeps = {
  loadCached: (id) => loadSession(id),
  saveCached: (s) => saveSession(s),
  fetchFile: fetchRadarFile,
  importFile: (file, onProgress, signal) => importRecording(file, onProgress, signal),
}

export interface LoadedRadar {
  session: Session
  fromCache: boolean
  cacheWarning: string | null
}

/**
 * The parsed radar log of a capture session: from the IndexedDB cache when present, otherwise fetched from the recording,
 * run through the existing import worker (parser untouched) and cached under the capture session id.
 */
export async function loadRadar(
  detail: SessionDetail,
  deps: RadarDeps = defaultRadarDeps,
  opts: FetchProgress = {},
): Promise<LoadedRadar> {
  const m = detail.manifest
  const id = captureCacheId(m.sessionId)
  try {
    const cached = await deps.loadCached(id)
    if (cached) return { session: cached, fromCache: true, cacheWarning: null }
  } catch {
    /* a damaged or unavailable cache is not fatal: read the log again */
  }
  const path = m.radar.path
  if (!path) throw new Error("This recording has no radar log.")
  // Download is the first third of the progress, parsing the rest.
  const file = await deps.fetchFile(detail.mediaBaseUrl + path, { signal: opts.signal, onProgress: (p) => opts.onProgress?.(p * 0.3) })
  const parsed = await deps.importFile(file, (p) => opts.onProgress?.(0.3 + p * 0.7), opts.signal)
  const session: Session = { ...parsed, id, name: captureName(m) }
  let cacheWarning: string | null = null
  try {
    await deps.saveCached(session)
  } catch (err) {
    cacheWarning = `The parsed radar log could not be cached (${err instanceof Error ? err.message : "storage error"}); it will be read again next time.`
  }
  return { session, fromCache: false, cacheWarning }
}

export interface PrepareOptions extends FetchProgress {
  deps?: RadarDeps
}

/** Load everything needed to open a capture session. Never rejects because of the radar log: that becomes `radarStatus`. */
export async function prepareCapturePlayback(bridge: DesktopBridge, sessionId: string, opts: PrepareOptions = {}): Promise<CapturePlayback> {
  const detail = await bridge.getSession(sessionId)
  const m = detail.manifest
  if (m.radar.state !== "attached" || !m.radar.path) return buildPlayback(detail, null, null)
  try {
    const loaded = await loadRadar(detail, opts.deps ?? defaultRadarDeps, opts)
    return buildPlayback(detail, loaded.session, null, loaded.cacheWarning)
  } catch (err) {
    if (opts.signal?.aborted) throw err
    return buildPlayback(detail, null, err instanceof Error ? err.message : "The radar log could not be read.")
  }
}
