/// <reference lib="webworker" />
/**
 * Module web worker: scans a whole session for loss of separation off the main thread.
 * `start` runs a scan (replies `progress`, then `done` / `error`); `abort` cancels it (reply `error` named AbortError).
 */
import { expandTrack } from '../core/trackCodec'
import { createAerodromeFilter, createClassifier, withAerodromeExclusion } from '../separation/aerodrome'
import { buildFinalApproaches, createFinalResolver } from '../separation/finals'
import { scanSession } from '../separation/scan'
import { createAirspaceFilter } from '../separation/airspace'
import { createStatesAt } from '../separation/states'
import type { Session } from '../core/types'
import type { SeparationReply, SeparationRequest, SeparationStartMessage } from './separationMessages'

const ctx = self as unknown as {
  postMessage(message: SeparationReply): void
  onmessage: ((ev: MessageEvent<SeparationRequest>) => void) | null
}

const running = new Map<number, AbortController>()

async function run(msg: SeparationStartMessage) {
  const ac = new AbortController()
  running.set(msg.id, ac)
  try {
    const session = { ...msg.session, tracks: msg.tracks.map(expandTrack) } as unknown as Session
    const final = msg.finals ? createFinalResolver(buildFinalApproaches(msg.finals.runways, msg.context.elevations, msg.finals.config), msg.finals.config) : undefined
    const base = createStatesAt(session, { isAirborne: createClassifier(msg.context), interpolate: true, final })
    const statesAt = msg.aerodrome.enabled ? withAerodromeExclusion(base, createAerodromeFilter(msg.context.refs, msg.aerodrome)) : base
    const result = await scanSession(session, {
      statesAt,
      inAirspace: createAirspaceFilter(msg.airspace),
      stepSeconds: msg.stepSeconds ?? 5,
      margins: msg.margins,
      signal: ac.signal,
      onProgress: (fraction) => ctx.postMessage({ type: 'progress', id: msg.id, fraction }),
    })
    ctx.postMessage({ type: 'done', id: msg.id, result })
  } catch (err) {
    const e = err as { name?: string; message?: string }
    ctx.postMessage({ type: 'error', id: msg.id, name: e?.name ?? 'Error', message: e?.message ?? String(err) })
  } finally {
    running.delete(msg.id)
  }
}

ctx.onmessage = (ev) => {
  const msg = ev.data
  if (!msg) return
  if (msg.type === 'start') void run(msg)
  else if (msg.type === 'abort') running.get(msg.id)?.abort()
}
