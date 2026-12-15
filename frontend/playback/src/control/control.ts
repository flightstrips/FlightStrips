/**
 * Sector state, tracking controller and tactical assignments of an aircraft at any log time.
 *
 * Inputs: `session.trackingEvents`, `session.assignments`, `session.clearedLevels` (all parsed at import) and
 * `session.recorderCallsigns` ("us"). Pure and deterministic: one immutable timeline per callsign is built once
 * per session and then binary-searched, so scrubbing in any direction gives the same answer.
 *
 * States follow the TopSky manual (General, 5.1.1). Two of them depend on EuroScope's sector prediction, which is
 * not in the log, so they are approximated here (see CORE_NOTES.md "Control data"):
 *  - concerned: a replay knows the future, so an aircraft is concerned for CONCERNED_LOOKAHEAD_SECONDS before we
 *    take it over, and from the moment it is offered to us;
 *  - transferred (redundant): until the next controller passes it on, at most TRANSFERRED_HOLD_SECONDS.
 *
 * Assignments carry over a transfer as in EuroScope. A direct has no cancel message: it ends when replaced by a
 * heading or another direct, when our own state sync no longer includes it, or (tracks of other controllers, whose
 * syncs we do not receive) when the track changes hands.
 */
import type { Session } from '../core/types'
import type { ClearedLevelEvent } from '../holds/types'
import type { AssignmentEvent, ControlInfo, SectorState, TrackingEvent } from './types'

/** TopSky's boundary between notified and coordinated: the track enters the sector within 15 minutes. */
export const CONCERNED_LOOKAHEAD_SECONDS = 15 * 60
/** How long a transferred track stays "redundant" when the log gives no earlier end. */
export const TRANSFERRED_HOLD_SECONDS = 5 * 60

type SessionControl = Pick<Session, 'trackingEvents' | 'assignments' | 'clearedLevels' | 'recorderCallsigns'>

interface Timeline {
  times: number[]
  infos: (ControlInfo | undefined)[]
}

interface ControlIndex {
  assignments: AssignmentEvent[] | undefined
  cleared: ClearedLevelEvent[] | undefined
  recorders: string[] | undefined
  /** The recording client tracked (or was offered) at least one aircraft. */
  own: boolean
  byCallsign: Map<string, Timeline>
}

type Entry =
  | { time: number; tracking: TrackingEvent }
  | { time: number; assignment: AssignmentEvent }
  | { time: number; cleared: ClearedLevelEvent }

const cache = new WeakMap<TrackingEvent[], ControlIndex>()

function lastAtOrBefore(times: readonly number[], t: number): number {
  let lo = 0
  let hi = times.length - 1
  let ans = -1
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1
    if (times[mid] <= t) {
      ans = mid
      lo = mid + 1
    } else hi = mid - 1
  }
  return ans
}

function buildTimeline(entries: Entry[], own: ReadonlySet<string>, anyOwn: boolean): Timeline {
  const times: number[] = []
  const infos: (ControlInfo | undefined)[] = []
  /** Indices (into times) where the connection was reset, and times at which we started tracking. */
  const resets: number[] = []
  const ownStarts: number[] = []

  let owner: string | undefined
  let offer: string | undefined
  let transferredTo: string | undefined
  let transferredUntil = Infinity
  const a: Pick<ControlInfo, 'heading' | 'direct' | 'speed' | 'mach' | 'rate' | 'clearedLevel' | 'approach' | 'finalLevel'> = {}

  const snapshot = (time: number): ControlInfo | undefined => {
    const info: ControlInfo = {}
    if (anyOwn) {
      let state: SectorState = 'unconcerned'
      if (owner !== undefined && own.has(owner)) {
        state = 'assumed'
        if (offer !== undefined) {
          info.transfer = 'out'
          info.peer = offer
        }
      } else if (offer !== undefined && own.has(offer)) {
        state = 'concerned'
        info.transfer = 'in'
        if (owner !== undefined) info.peer = owner
      } else if (transferredTo !== undefined && owner === transferredTo && time < transferredUntil) {
        state = 'transferred'
        info.peer = transferredTo
      }
      info.state = state
    }
    if (owner !== undefined) info.owner = owner
    if (a.heading !== undefined) info.heading = a.heading
    if (a.direct !== undefined) info.direct = a.direct
    if (a.speed !== undefined) info.speed = a.speed
    if (a.mach !== undefined) info.mach = a.mach
    if (a.rate !== undefined) info.rate = a.rate
    if (a.clearedLevel !== undefined) info.clearedLevel = a.clearedLevel
    if (a.approach !== undefined) info.approach = a.approach
    if (a.finalLevel !== undefined) info.finalLevel = a.finalLevel
    return Object.keys(info).length > 0 ? info : undefined
  }

  const emit = (time: number) => {
    const info = snapshot(time)
    const n = times.length
    const prev = n > 0 ? infos[n - 1] : undefined
    if (info?.state === 'assumed' && prev?.state !== 'assumed') ownStarts.push(time)
    if (n > 0 && times[n - 1] === time) infos[n - 1] = info
    else {
      times.push(time)
      infos.push(info)
    }
  }

  const setOwner = (next: string | undefined) => {
    if (next === owner) return
    // We tracked it and someone else does now: transferred (redundant) for a while.
    if (owner !== undefined && own.has(owner) && next !== undefined && !own.has(next)) transferredTo = next
    else transferredTo = undefined
    owner = next
  }

  let i = 0
  while (i < entries.length) {
    const time = entries[i].time
    if (transferredTo !== undefined && transferredUntil < time) {
      emit(transferredUntil)
      transferredTo = undefined
    }
    let reset = false
    for (; i < entries.length && entries[i].time === time; i++) {
      const e = entries[i]
      if ('tracking' in e) {
        const ev = e.tracking
        const wasTransferred = transferredTo
        switch (ev.type) {
          case 'assume':
          case 'accept':
          case 'tracked':
            // A direct by another controller is taken to end when the track changes hands (see the parser).
            if (owner !== ev.by && !own.has(ev.by)) delete a.direct
            setOwner(ev.by)
            offer = undefined
            break
          case 'handoff':
            setOwner(ev.by)
            offer = ev.peer
            break
          case 'drop':
            setOwner(undefined)
            offer = undefined
            break
          case 'reset':
            setOwner(undefined)
            offer = undefined
            for (const k of Object.keys(a) as (keyof typeof a)[]) delete a[k]
            reset = true
            break
        }
        if (transferredTo !== undefined && transferredTo !== wasTransferred) transferredUntil = time + TRANSFERRED_HOLD_SECONDS
      } else if ('assignment' in e) {
        const ev = e.assignment
        if (ev.kind === 'direct') {
          if (ev.fix === undefined) delete a.direct
          else {
            a.direct = ev.fix
            delete a.heading
          }
        } else if (ev.value === null) delete a[ev.kind]
        else {
          a[ev.kind] = ev.value
          if (ev.kind === 'heading') delete a.direct
          else if (ev.kind === 'speed') delete a.mach
          else if (ev.kind === 'mach') delete a.speed
        }
      } else {
        const ev = e.cleared
        delete a.clearedLevel
        delete a.approach
        if (ev.altitude !== null) a.clearedLevel = ev.altitude
        else if (ev.approach) a.approach = ev.raw === 2 ? 'VA' : 'CA'
      }
    }
    emit(time)
    if (reset) resets.push(time)
  }
  if (transferredTo !== undefined && Number.isFinite(transferredUntil) && times[times.length - 1] < transferredUntil) emit(transferredUntil)

  // Hindsight: before each moment we start tracking it, the aircraft was inbound to us.
  for (const start of ownStarts) {
    let lower = start - CONCERNED_LOOKAHEAD_SECONDS
    for (const r of resets) if (r < start && r > lower) lower = r
    const before = lastAtOrBefore(times, lower)
    const active = before >= 0 ? infos[before] : undefined
    if (before < 0 || times[before] < lower) {
      // Nothing changes exactly at `lower`: open the concerned period there, carrying what was known.
      if (active === undefined || active.state === 'unconcerned') {
        times.splice(before + 1, 0, lower)
        infos.splice(before + 1, 0, { ...active, state: 'concerned' })
      }
    }
    for (let k = Math.max(0, before); k < times.length && times[k] < start; k++) {
      if (times[k] < lower) continue
      const info = infos[k]
      if (info === undefined) infos[k] = { state: 'concerned' }
      else if (info.state === 'unconcerned') infos[k] = { ...info, state: 'concerned' }
    }
  }
  return { times, infos }
}

function build(session: SessionControl, tracking: TrackingEvent[]): ControlIndex {
  const own = new Set(session.recorderCallsigns ?? [])
  const anyOwn = tracking.some((e) => own.has(e.by) || (e.peer !== undefined && own.has(e.peer)))
  const grouped = new Map<string, Entry[]>()
  const add = (callsign: string, entry: Entry) => {
    const l = grouped.get(callsign)
    if (l) l.push(entry)
    else grouped.set(callsign, [entry])
  }
  for (const e of tracking) add(e.callsign, { time: e.time, tracking: e })
  for (const e of session.assignments ?? []) add(e.callsign, { time: e.time, assignment: e })
  for (const e of session.clearedLevels ?? []) add(e.callsign, { time: e.time, cleared: e })
  const byCallsign = new Map<string, Timeline>()
  for (const [callsign, entries] of grouped) {
    // Each source is ascending by time; the stable sort keeps their file order within a second.
    entries.sort((x, y) => x.time - y.time)
    byCallsign.set(callsign, buildTimeline(entries, own, anyOwn))
  }
  return { assignments: session.assignments, cleared: session.clearedLevels, recorders: session.recorderCallsigns, own: anyOwn, byCallsign }
}

function indexOf(session: SessionControl): ControlIndex | undefined {
  const tracking = session.trackingEvents
  if (!tracking) return undefined
  let idx = cache.get(tracking)
  if (!idx || idx.assignments !== session.assignments || idx.cleared !== session.clearedLevels || idx.recorders !== session.recorderCallsigns) {
    idx = build(session, tracking)
    cache.set(tracking, idx)
  }
  return idx
}

/** Control information for `callsign` at log time `time`; undefined when nothing is known (or the session predates it). */
export function controlAt(session: SessionControl, callsign: string, time: number): ControlInfo | undefined {
  const line = indexOf(session)?.byCallsign.get(callsign)
  if (!line) return undefined
  const i = lastAtOrBefore(line.times, time)
  return i < 0 ? undefined : line.infos[i]
}

/** True when the recording client tracked (or was offered) at least one aircraft, i.e. sector states are meaningful. */
export function hasOwnControl(session: SessionControl): boolean {
  return indexOf(session)?.own ?? false
}

/** Shared state of an aircraft nothing is known about while the recording client was controlling. */
export const UNCONCERNED: ControlInfo = Object.freeze({ state: 'unconcerned' })
