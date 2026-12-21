/**
 * Sector occupancy per controller position, from the recorded track ownership and VATGlasses airspace.
 *
 * An aircraft counts for a position in a time bin when, at one of the bin's samples, the position tracked it (assumed)
 * or it was inside a VATGlasses volume that the position owned at that time and level. A volume belongs to the first
 * of its owners that is online (VATGlasses priority), and runway conditions follow the runway in use. Aircraft on the
 * ground (below MIN_AIRBORNE_KT) are not counted as inside airspace; they still count when assumed.
 *
 * Pure and deterministic. `occupancySteps` yields after each bin so the caller can spread the work over frames.
 */
import { controlAt } from "../control/control"
import { DEFAULT_STALE_SECONDS, lastPointAtOrBefore } from "../core/playback"
import type { AircraftTrack, Session } from "../core/types"
import { runwayConditionsHold, type Coverage, type Volume } from "../lib/vatglasses"

export const OCCUPANCY_SAMPLE_SECONDS = 30
export const MIN_AIRBORNE_KT = 50
const MIN_BIN_SECONDS = 120
const MAX_BINS = 240
/** Ownership still counts this long around the owner's presence (reports come about once a minute). */
const OWNER_GRACE_SECONDS = 60

/** Callsigns per category in one bin. Every aircraft is in at most one list. */
export interface OccupancyBin {
  /** Assumed while inside the position's airspace. */
  assumedIn: string[]
  /** Inside the position's airspace, never assumed there. */
  inOnly: string[]
  /** Assumed, never inside the position's airspace during the bin. */
  assumedOut: string[]
}

export interface PositionOccupancy {
  callsign: string
  bins: OccupancyBin[]
  /** Aircraft the position assumed at least once. */
  handled: number
  /** Sum over aircraft of the time the position had them assumed, seconds (sampled). */
  assumedSeconds: number
  /** Busiest bin; null when the position never had traffic. */
  peak: { count: number; bin: number } | null
  /** When the position was online (merged controller presence). Empty when not recorded. */
  online: { from: number; to: number }[]
  /** The position was matched to VATGlasses airspace. */
  airspace: boolean
  /** The FIR the position belongs to, for grouping (see `positionFirs`). */
  fir: string
}

export interface OccupancyResult {
  start: number
  end: number
  binSeconds: number
  binCount: number
  /** By position callsign. */
  positions: Map<string, PositionOccupancy>
  /** The recording has ownership (assume / transfer) data. */
  ownership: boolean
  /** Some position was matched to VATGlasses airspace. */
  airspace: boolean
}

export interface OccupancyInput {
  session: Pick<Session, "startTime" | "endTime" | "tracks" | "trackingEvents" | "assignments" | "clearedLevels" | "recorderCallsigns" | "controllerPresence">
  coverage?: Coverage
  /** Runway in use per airport at a time (keys: the airports of the coverage's runway conditions). */
  runwaysAt?: (time: number) => ReadonlyMap<string, string>
  /** Airport positions by ICAO code, to place stations without sectors in a FIR. */
  airports?: AirportLocations
}

/** ICAO -> [lat, lon, ...]. */
export type AirportLocations = Readonly<Record<string, readonly [number, number, ...unknown[]]>>

export const binCount = (bin: OccupancyBin) => bin.assumedIn.length + bin.inOnly.length + bin.assumedOut.length

export function occupancyBinSeconds(duration: number): number {
  return Math.max(MIN_BIN_SECONDS, Math.ceil(duration / MAX_BINS / 60) * 60)
}

/** Positions that never control traffic. */
export const isInformationPosition = (callsign: string) => /_ATIS$/i.test(callsign)
/** A controller station callsign (PREFIX_..._SUFFIX); pilots and observers are not. */
export const isControllerCallsign = (callsign: string) => callsign.includes("_") && !/_OBS$/i.test(callsign)

const ASSUMED = 1
const INSIDE = 2
const BOTH = 4

interface Grid {
  cells: Map<string, number[]>
  boxes: { minLon: number; minLat: number; maxLon: number; maxLat: number }[]
}

const cellKey = (lon: number, lat: number) => `${Math.floor(lon)},${Math.floor(lat)}`
const nearLongitude = (lon: number, ref: number) => lon + 360 * Math.round((ref - lon) / 360)

function buildGrid(volumes: readonly Volume[]): Grid {
  const cells = new Map<string, number[]>()
  const boxes = volumes.map((volume, index) => {
    let minLon = Infinity, minLat = Infinity, maxLon = -Infinity, maxLat = -Infinity
    for (const [lon, lat] of volume.ring) {
      minLon = Math.min(minLon, lon); maxLon = Math.max(maxLon, lon)
      minLat = Math.min(minLat, lat); maxLat = Math.max(maxLat, lat)
    }
    for (let x = Math.floor(minLon); x <= Math.floor(maxLon); x++) {
      for (let y = Math.floor(minLat); y <= Math.floor(maxLat); y++) {
        const key = `${((x + 180) % 360 + 360) % 360 - 180},${y}`
        const list = cells.get(key)
        if (list) list.push(index)
        else cells.set(key, [index])
      }
    }
    return { minLon, minLat, maxLon, maxLat }
  })
  return { cells, boxes }
}

/** Ray casting on a closed [lon, lat] ring. */
export function insideRing(ring: readonly [number, number][], lon: number, lat: number): boolean {
  const x = nearLongitude(lon, ring[0][0])
  let inside = false
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i]
    const [xj, yj] = ring[j]
    if ((yi > lat) !== (yj > lat) && x < ((xj - xi) * (lat - yi)) / (yj - yi) + xi) inside = !inside
  }
  return inside
}

/**
 * Stations owning the airspace at a point and flight level: the first online owner of every volume containing it, as
 * the online sectors layer draws them (overlapping volumes each count).
 */
function airspaceOwners(
  coverage: Coverage,
  grid: Grid,
  lon: number,
  lat: number,
  level: number,
  online: ReadonlyMap<string, string>,
  runways: ReadonlyMap<string, string>,
): Set<string> | undefined {
  const candidates = grid.cells.get(cellKey(lon, lat))
  if (!candidates) return undefined
  let owners: Set<string> | undefined
  for (const index of candidates) {
    const volume = coverage.volumes[index]
    if (level < volume.min || level > (volume.max ?? Infinity)) continue
    const box = grid.boxes[index]
    const x = nearLongitude(lon, volume.ring[0][0])
    if (x < box.minLon || x > box.maxLon || lat < box.minLat || lat > box.maxLat) continue
    const owner = volume.owners.find(id => online.has(id))
    if (!owner) continue
    if (!runwayConditionsHold(volume, runways, coverage.defaults)) continue
    if (!insideRing(volume.ring, lon, lat)) continue
    ;(owners ??= new Set()).add(online.get(owner)!)
  }
  return owners
}

function mergeRanges(ranges: { from: number; to: number }[]) {
  const sorted = [...ranges].sort((a, b) => a.from - b.from)
  const out: { from: number; to: number }[] = []
  for (const range of sorted) {
    const last = out.at(-1)
    if (last && range.from <= last.to) last.to = Math.max(last.to, range.to)
    else out.push({ ...range })
  }
  return out
}

interface Span {
  track: AircraftTrack
  start: number
  end: number
}

/** Computes occupancy, yielding the fraction done after each bin. The return value is the result. */
export function* occupancySteps({ session, coverage, runwaysAt, airports }: OccupancyInput): Generator<number, OccupancyResult> {
  const start = session.startTime
  const end = Math.max(start, session.endTime)
  const binSeconds = occupancyBinSeconds(end - start)
  const count = Math.max(1, Math.ceil((end - start) / binSeconds))
  const ownership = !!session.trackingEvents?.length
  const volumes = coverage?.volumes.length ? coverage : undefined
  const grid = volumes ? buildGrid(volumes.volumes) : undefined
  const noRunways = new Map<string, string>()

  const spans: Span[] = []
  for (const track of session.tracks) {
    if (!track.points.length) continue
    const last = track.points[track.points.length - 1].time + DEFAULT_STALE_SECONDS
    spans.push({ track, start: track.points[0].time, end: track.endTime !== undefined ? Math.min(track.endTime, last) : last })
  }
  spans.sort((a, b) => a.start - b.start)

  const presence = new Map<string, { from: number; to: number }[]>()
  for (const entry of session.controllerPresence ?? []) {
    const list = presence.get(entry.callsign) ?? []
    list.push({ from: entry.from, to: entry.to })
    presence.set(entry.callsign, list)
  }
  /** EuroScope releases a controller's aircraft when it logs off; a callsign without presence data keeps its tracks. */
  const ownerOnline = (owner: string, t: number) => {
    const ranges = presence.get(owner)
    return !ranges || ranges.some((range) => range.from - OWNER_GRACE_SECONDS <= t && t < range.to + OWNER_GRACE_SECONDS)
  }

  type Acc = { bins: OccupancyBin[]; handled: Set<string>; assumedSeconds: number }
  const acc = new Map<string, Acc>()
  const position = (callsign: string): Acc => {
    let entry = acc.get(callsign)
    if (!entry) {
      entry = { bins: Array.from({ length: count }, () => ({ assumedIn: [], inOnly: [], assumedOut: [] })), handled: new Set(), assumedSeconds: 0 }
      acc.set(callsign, entry)
    }
    return entry
  }

  for (let bin = 0; bin < count; bin++) {
    const binStart = start + bin * binSeconds
    const binEnd = Math.min(end, binStart + binSeconds)
    /** position -> aircraft callsign -> flags */
    const flags = new Map<string, Map<string, number>>()
    const mark = (pos: string, callsign: string, bits: number) => {
      let byAircraft = flags.get(pos)
      if (!byAircraft) flags.set(pos, (byAircraft = new Map()))
      byAircraft.set(callsign, (byAircraft.get(callsign) ?? 0) | bits)
    }
    for (let t = Math.min(binStart + OCCUPANCY_SAMPLE_SECONDS / 2, (binStart + binEnd) / 2); t < binEnd; t += OCCUPANCY_SAMPLE_SECONDS) {
      // The runway in use at this sample, and the part of the bin it stands for: the last sample also covers a remainder
      // shorter than a sample interval, so the weights always add up to the bin's length.
      const runways = runwaysAt?.(t) ?? noRunways
      const last = t + OCCUPANCY_SAMPLE_SECONDS >= binEnd
      const weight = (last ? binEnd : t + OCCUPANCY_SAMPLE_SECONDS / 2) - Math.max(t - OCCUPANCY_SAMPLE_SECONDS / 2, binStart)
      let online: Map<string, string> | undefined
      if (volumes) {
        online = new Map()
        for (const station of volumes.staffing) {
          if (station.from <= t && t < station.to) for (const id of station.positions) online.set(id, station.callsign)
        }
      }
      for (const span of spans) {
        if (span.start > t) break
        if (span.end <= t) continue
        const points = span.track.points
        const index = lastPointAtOrBefore(points, t)
        if (index < 0 || t - points[index].time > DEFAULT_STALE_SECONDS) continue
        const point = points[index]
        const callsign = span.track.callsign
        const controller = ownership ? controlAt(session, callsign, t)?.owner : undefined
        const owner = controller && ownerOnline(controller, t) ? controller : undefined
        let air: Set<string> | undefined
        if (volumes && grid && online?.size && point.speed >= MIN_AIRBORNE_KT) {
          const level = (point.pressureAltitude ?? point.altitude) / 100
          air = airspaceOwners(volumes, grid, point.lon, point.lat, level, online, runways)
        }
        if (owner) {
          mark(owner, callsign, air?.has(owner) ? ASSUMED | INSIDE | BOTH : ASSUMED)
          const entry = position(owner)
          entry.handled.add(callsign)
          entry.assumedSeconds += weight
        }
        for (const station of air ?? []) if (station !== owner) mark(station, callsign, INSIDE)
      }
    }
    for (const [pos, byAircraft] of flags) {
      const target = position(pos).bins[bin]
      for (const [callsign, bits] of byAircraft) {
        if (bits & BOTH) target.assumedIn.push(callsign)
        else if (bits & INSIDE) target.inOnly.push(callsign)
        else target.assumedOut.push(callsign)
      }
    }
    yield (bin + 1) / count
  }

  for (const callsign of presence.keys()) position(callsign)
  // The recording's own controller position, also before it tracked anything; observers and pilots are no positions.
  for (const callsign of session.recorderCallsigns ?? []) if (isControllerCallsign(callsign)) position(callsign)
  const firs = positionFirs([...acc.keys()], volumes, airports)
  // A station counts as matched only when it owns at least one volume, not just a VATGlasses position.
  const owned = new Set(volumes?.volumes.flatMap((volume) => volume.owners))
  const matched = new Set(volumes?.staffing.filter((station) => station.positions.some((id) => owned.has(id))).map((station) => station.callsign))

  const positions = new Map<string, PositionOccupancy>()
  for (const [callsign, entry] of acc) {
    if (isInformationPosition(callsign)) continue
    let peak: PositionOccupancy["peak"] = null
    entry.bins.forEach((bin, index) => {
      const value = binCount(bin)
      if (value > 0 && (!peak || value > peak.count)) peak = { count: value, bin: index }
    })
    positions.set(callsign, {
      callsign,
      bins: entry.bins,
      handled: entry.handled.size,
      assumedSeconds: entry.assumedSeconds,
      peak,
      online: mergeRanges(presence.get(callsign) ?? []),
      airspace: matched.has(callsign),
      fir: firs.get(callsign) ?? callsign.split("_")[0],
    })
  }
  return { start, end, binSeconds, binCount: count, positions, ownership, airspace: matched.size > 0 }
}

export function computeOccupancy(input: OccupancyInput): OccupancyResult {
  const steps = occupancySteps(input)
  for (;;) {
    const next = steps.next()
    if (next.done) return next.value
  }
}

/** Runs `occupancySteps` in slices of about `sliceMs`, giving the event loop a turn in between. */
export async function computeOccupancyAsync(
  input: OccupancyInput,
  { signal, onProgress, sliceMs = 12 }: { signal?: AbortSignal; onProgress?: (fraction: number) => void; sliceMs?: number } = {},
): Promise<OccupancyResult> {
  const steps = occupancySteps(input)
  let sliceStart = performance.now()
  for (;;) {
    signal?.throwIfAborted()
    const next = steps.next()
    if (next.done) return next.value
    if (performance.now() - sliceStart > sliceMs) {
      onProgress?.(next.value)
      await new Promise(resolve => setTimeout(resolve, 0))
      sliceStart = performance.now()
    }
  }
}

const byText = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0)
const prefixOf = (callsign: string) => callsign.split("_")[0]
const isEnRoute = (callsign: string) => /_(?:CTR|FSS)$/.test(callsign)
const country = (prefix: string) => (/^[A-Z]{4}$/.test(prefix) ? prefix.slice(0, 2) : undefined)

/**
 * The FIR of each position. An en-route (CTR or FSS) station's FIR is its callsign prefix. Any other station belongs
 * to the FIR whose en-route stations own VATGlasses sectors around its airport, or else around its own smallest sector
 * (any level; the FIR with the lowest such sector wins). Without that, it belongs to the only FIR seen with the same ICAO
 * country prefix, else to its country prefix, else to its own prefix.
 */
export function positionFirs(callsigns: readonly string[], coverage?: Coverage, airports?: AirportLocations): Map<string, string> {
  const firs = new Map<string, string>()
  for (const callsign of callsigns) if (isEnRoute(callsign)) firs.set(callsign, prefixOf(callsign))
  const names = new Set(firs.values())
  const ids = new Map<string, Set<string>>()
  for (const station of coverage?.staffing ?? []) {
    const set = ids.get(station.callsign) ?? new Set<string>()
    for (const id of station.positions) set.add(id)
    ids.set(station.callsign, set)
  }
  const owned = (callsign: string) => {
    const own = ids.get(callsign)
    return own ? (coverage?.volumes ?? []).filter(volume => volume.owners.some(id => own.has(id))) : []
  }
  const firVolumes = [...names].map(fir => ({ fir, volumes: callsigns.filter(callsign => firs.get(callsign) === fir).flatMap(owned) }))

  for (const callsign of callsigns) {
    if (firs.has(callsign)) continue
    const prefix = prefixOf(callsign)
    const code = country(prefix)
    let fir = names.has(prefix) ? prefix : undefined
    let point: [number, number] | undefined
    const airport = code ? airports?.[prefix] : undefined
    if (airport) point = [airport[1], airport[0]]
    else {
      const sector = owned(callsign).sort((a, b) => a.area - b.area)[0]
      const corners = sector?.ring.slice(0, -1) ?? []
      if (corners.length) point = [corners.reduce((sum, [x]) => sum + x, 0) / corners.length, corners.reduce((sum, [, y]) => sum + y, 0) / corners.length]
    }
    if (!fir && point) {
      const [lon, lat] = point
      const hits = firVolumes
        .map(entry => ({ fir: entry.fir, floor: Math.min(...entry.volumes.filter(volume => insideRing(volume.ring, lon, lat)).map(volume => volume.min)) }))
        .filter(hit => Number.isFinite(hit.floor))
        .sort((a, b) => Number(country(b.fir) === code) - Number(country(a.fir) === code) || a.floor - b.floor)
      fir = hits[0]?.fir
    }
    if (!fir && code) {
      const same = [...names].filter(name => name.startsWith(code))
      fir = same.length === 1 ? same[0] : code
    }
    firs.set(callsign, fir ?? prefix)
  }
  return firs
}

export interface PositionGroup {
  fir: string
  positions: PositionOccupancy[]
}

/** Positions for a picker: grouped per FIR, the recording's own FIR first and the rest alphabetically, callsigns alphabetically. */
export function groupedPositions(result: OccupancyResult, recorders: readonly string[] | undefined): PositionGroup[] {
  const groups = new Map<string, PositionOccupancy[]>()
  for (const position of result.positions.values()) {
    const list = groups.get(position.fir) ?? []
    list.push(position)
    groups.set(position.fir, list)
  }
  const own = defaultPosition(result, recorders)
  const ownFir = own && recorders?.includes(own) ? result.positions.get(own)?.fir : undefined
  const ownRank = (fir: string) => (fir === ownFir ? 0 : 1)
  return [...groups]
    .map(([fir, positions]) => ({ fir, positions: positions.sort((a, b) => byText(a.callsign, b.callsign)) }))
    .sort((a, b) => ownRank(a.fir) - ownRank(b.fir) || byText(a.fir, b.fir))
}

/**
 * The position to show first: the recording's own controller (the callsign that tracked aircraft longest when it used
 * several), else the one that handled most aircraft.
 */
export function defaultPosition(result: OccupancyResult, recorders: readonly string[] | undefined): string | undefined {
  const onlineSeconds = (position: PositionOccupancy) => position.online.reduce((sum, range) => sum + range.to - range.from, 0)
  const own = (recorders ?? []).map(callsign => result.positions.get(callsign)).filter(position => !!position)
  own.sort((a, b) => b.assumedSeconds - a.assumedSeconds || onlineSeconds(b) - onlineSeconds(a))
  if (own.length) return own[0].callsign
  let best: PositionOccupancy | undefined
  for (const position of result.positions.values()) {
    if (!best || position.handled > best.handled || (position.handled === best.handled && (position.peak?.count ?? 0) > (best.peak?.count ?? 0))) best = position
  }
  return best?.callsign
}

/** Positions sorted for a picker or a table: the recording's own first, then by aircraft handled. */
export function sortedPositions(result: OccupancyResult, recorders: readonly string[] | undefined): PositionOccupancy[] {
  const own = new Set(recorders)
  return [...result.positions.values()].sort((a, b) =>
    Number(own.has(b.callsign)) - Number(own.has(a.callsign)) || b.handled - a.handled || (b.peak?.count ?? 0) - (a.peak?.count ?? 0) || byText(a.callsign, b.callsign))
}
