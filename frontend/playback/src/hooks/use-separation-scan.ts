import { useEffect, useMemo, useRef, useState } from "react"
import type { Session } from "@/lib/core-types"
import { compactTrack } from "@/core/trackCodec"
import type { ScopedAirspaceVolume } from "@/separation/airspace"
import type { AerodromeSettings, SepContextData } from "@/separation/aerodrome"
import { finalConfigKey, type FinalConfig, type FinalRunwayInput } from "@/separation/finals"
import type { SepEvent, SepScanResult, SepWarningMargins } from "@/separation/types"
import { carryTrackIds } from "@/lib/track-identity"
import type { SeparationReply, SeparationRequest } from "@/workers/separationMessages"

export type ScanState =
  | { status: "idle" }
  | { status: "running"; progress: number }
  | { status: "done"; result: SepScanResult }
  | { status: "error"; message: string }

export const SCAN_IDLE: ScanState = { status: "idle" }

/** The part of a Worker the hook uses (lets tests inject a fake). */
export interface ScanWorkerLike {
  postMessage(message: SeparationRequest): void
  terminate(): void
  onmessage: ((ev: MessageEvent<SeparationReply>) => void) | null
  onerror: ((ev: ErrorEvent) => void) | null
}

export function createScanWorker(): ScanWorkerLike | null {
  if (typeof Worker === "undefined") return null
  return new Worker(new URL("../workers/separationWorker.ts", import.meta.url), { type: "module" }) as unknown as ScanWorkerLike
}

/** Results of finished scans, per session + settings (in memory; a few sessions deep). */
const CACHE_LIMIT = 6
const cache = new Map<string, SepScanResult>()
export function clearScanCache() {
  cache.clear()
}

export function scanKey(sessionId: string, contextKey: string, aerodrome: AerodromeSettings, finalKey = "fin:off"): string {
  return [sessionId, contextKey, aerodrome.enabled ? `ex:${aerodrome.aglFt}:${aerodrome.radiusNm}` : "ex:off", finalKey].join("|")
}

interface Options {
  session: Session | null
  /** Automatic mode on. */
  enabled: boolean
  /** Null while the inputs are still loading. */
  context: { data: SepContextData; key: string } | null
  aerodrome: AerodromeSettings
  margins: SepWarningMargins
  airspace?: { positionId: string; volumes: readonly ScopedAirspaceVolume[] }
  /** Reduced separation on final: sector runway ends + configuration. No runways (no sector) = rule off. */
  finals?: { runways: readonly FinalRunwayInput[]; config: FinalConfig }
  createWorker?: () => ScanWorkerLike | null
  stepSeconds?: number
  /**
   * Counts opens of a session (a reopen of the same recording counts too). A result kept on screen while a live
   * recording is scanned again belongs to one open and is released on the next.
   */
  openKey?: number
  /**
   * The session on screen, when the scanned one is a throttled snapshot of it. Event track ids are carried to its
   * tracks: a late radar report can rebuild a live session with other ids.
   */
  current?: Session | null
}

let nextId = 1
let nextPrivateRevision = 1

const slimRunway = (r: FinalRunwayInput): FinalRunwayInput => ({ airport: r.airport, designator: r.designator, lat: r.lat, lon: r.lon, opposite: r.opposite })

/** Runs `scanFullSession` in a module worker after a session opens and whenever the exclusion settings change. */
export function useSeparationScan({ session, enabled, context, aerodrome, margins, airspace, finals, createWorker = createScanWorker, stepSeconds = 5, openKey, current }: Options): ScanState {
  const [state, setState] = useState<{ key: string; value: ScanState; scanned: Session | null } | null>(null)
  const ex = aerodrome.enabled
  const agl = aerodrome.aglFt
  const radius = aerodrome.radiusNm
  const finalRunways = finals?.runways
  const finalKey = finals ? finalConfigKey(finals.config, (finalRunways?.length ?? 0) > 0) : "fin:off"
  // Server archives can grow between downloads. Private results belong only to this snapshot and this hook's lifetime.
  const privateRevision = useMemo(() => session?.serverRecording ? nextPrivateRevision++ : null, [session])
  const base = session && enabled && context
    ? JSON.stringify([scanKey(session.id, context.key, aerodrome, finalKey), stepSeconds, airspace?.positionId])
    : null
  const key = base && JSON.stringify([base, privateRevision])
  // A recording followed live is scanned again as it grows. The previous scan of the same open of the recording and the
  // same settings stays on screen until the new one finishes, instead of the list emptying on every rescan. It is
  // released when the session closes (sign-out included) or another session or open replaces it, so a private
  // recording's results are not kept after it.
  const previous = useRef<{ base: string; open: number | undefined; openKey: number | undefined; result: SepScanResult; scanned: Session } | null>(null)
  const open = session?.serverRecording?.open
  // The final snapshot of a recording that ended while followed carries no open number: it is still the same open.
  // `openKey` changes on every open, a download reopen included, which carries no open number at all.
  if (!base || !session?.serverRecording || (previous.current
    && (previous.current.base !== base || previous.current.openKey !== openKey
      || (open !== undefined && previous.current.open !== undefined && previous.current.open !== open)))) {
    previous.current = null
  }
  // The context's key is part of the scan key. Its data object is rebuilt whenever the session it was derived from
  // changes, which for a live recording is more often than the scan's own session: reading it through a ref keeps the
  // scan from restarting on every rebuild.
  const contextRef = useRef(context)
  contextRef.current = context

  useEffect(() => {
    const context = contextRef.current
    if (!key || !session || !context) {
      setState(null)
      return
    }
    const publish = (value: ScanState) => setState({ key, value, scanned: session })
    const hit = session.serverRecording ? undefined : cache.get(key)
    if (hit) {
      publish({ status: "done", result: hit })
      return
    }
    let created: ScanWorkerLike | null
    try {
      created = createWorker()
    } catch (err) {
      publish({ status: "error", message: err instanceof Error ? err.message : "The separation scan could not start" })
      return
    }
    if (!created) {
      publish(SCAN_IDLE)
      return
    }
    const worker: ScanWorkerLike = created
    const id = nextId++
    let live = true
    publish({ status: "running", progress: 0 })
    worker.onmessage = (ev) => {
      const m = ev.data
      if (!live || !m || m.id !== id) return
      if (m.type === "progress") publish({ status: "running", progress: m.fraction })
      else if (m.type === "done") {
        if (!session.serverRecording) {
          cache.set(key, m.result)
          while (cache.size > CACHE_LIMIT) cache.delete(cache.keys().next().value as string)
        }
        live = false
        publish({ status: "done", result: m.result })
        worker.terminate()
      } else if (m.type === "error") {
        live = false
        if (m.name !== "AbortError") publish({ status: "error", message: m.message })
        worker.terminate()
      }
    }
    worker.onerror = (ev) => {
      if (!live) return
      live = false
      publish({ status: "error", message: ev.message || "The separation scan failed" })
      worker.terminate()
    }
    worker.postMessage({
      type: "start",
      id,
      tracks: session.tracks.map(compactTrack),
      session: { startTime: session.startTime, endTime: session.endTime },
      context: context.data,
      aerodrome: { enabled: ex, aglFt: agl, radiusNm: radius },
      ...(airspace ? { airspace: airspace.volumes } : {}),
      ...(finals && finalKey !== "fin:off" ? { finals: { runways: finals.runways.map(slimRunway), config: finals.config } } : {}),
      margins: { horizontalNm: margins.horizontalNm, verticalFt: margins.verticalFt },
      stepSeconds,
    })
    return () => {
      if (live) {
        live = false
        worker.postMessage({ type: "abort", id })
        worker.terminate()
      }
    }
    // createWorker and the warning margins are intentionally not dependencies (events do not depend on the margins);
    // the context comes in through `key` (see contextRef).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, session, ex, agl, radius, airspace, finalKey, finalRunways, stepSeconds])

  const value = state && state.key === key ? state.value : SCAN_IDLE
  if (value.status === "done" && base && session?.serverRecording && state?.scanned) {
    previous.current = { base, open: open ?? previous.current?.open, openKey, result: value.result, scanned: state.scanned }
  }
  const kept = (value.status === "running" || value.status === "idle") && previous.current ? previous.current : null
  const shown = kept ? { result: kept.result, scanned: kept.scanned } : value.status === "done" && state?.scanned ? { result: value.result, scanned: state.scanned } : null
  const target = current ?? session
  const carried = useMemo(
    () => shown && target && shown.scanned !== target && target.serverRecording ? carryScanResult(shown.result, shown.scanned, target) : shown?.result ?? null,
    [shown?.result, shown?.scanned, target], // eslint-disable-line react-hooks/exhaustive-deps
  )
  if (kept && carried) return { status: "done", result: carried }
  if (value.status === "done" && carried) return carried === value.result ? value : { status: "done", result: carried }
  return value
}

/**
 * Events name the tracks of the snapshot that was scanned. After a rebuild the same id can name another connection of
 * that callsign, so each pair is carried to the same aircraft on screen; a pair whose aircraft is gone is dropped.
 */
function carryScanResult(result: SepScanResult, scanned: Session, target: Session): SepScanResult {
  const carry = carryTrackIds(scanned, target)
  let changed = false
  const events: SepEvent[] = []
  for (const event of result.events) {
    const a = carry(event.a)
    const b = carry(event.b)
    if (a === null || b === null) {
      changed = true
      continue
    }
    if (a !== event.a || b !== event.b) {
      changed = true
      events.push({ ...event, a, b })
    } else events.push(event)
  }
  return changed ? { ...result, events } : result
}
